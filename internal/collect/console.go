package collect

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// The consoles a device can have.
const (
	// ConsoleSSH is a shell on the device itself.
	ConsoleSSH = "ssh"
	// ConsoleSerial is the machine's serial port as its BMC passes it on (IPMI's Serial over LAN):
	// what it prints while it starts, and a way in when its network is gone.
	ConsoleSerial = "serial"
	// ConsoleBMC is the BMC's own command line, over SSH.
	ConsoleBMC = "bmc"
)

// Terminal is a console that is open. Read gives what it prints and Write types into it; Close ends
// it, also from another goroutine while one reads.
type Terminal interface {
	io.ReadWriteCloser
	// Resize tells the other side how large the window is. A serial port has no size and ignores it.
	Resize(cols, rows int) error
	// Break sends a serial break, which a kernel takes as the start of a SysRq order.
	Break(ctx context.Context) error
}

// Resumer is a Terminal that ends when the other side stops answering, with the class Unreachable,
// and can then be opened again: what is behind it goes on by itself, as a machine does behind its
// serial port. Resume tries once. Busy says that the port may still be held for the terminal that
// broke, and InUse that somebody else has it by now, who keeps it.
type Resumer interface {
	Resume(ctx context.Context) (Terminal, error)
}

// Checker is a Terminal that can be told to find out now whether the other side is still there.
type Checker interface{ Check() }

// Size is a terminal's, in characters.
type Size struct{ Cols, Rows int }

// Sheller opens shells over SSH; the SSH side that collects can do it too. old lets the server be
// one that speaks only what SSH left behind years ago, as BMCs do.
type Sheller interface {
	Shell(ctx context.Context, t SSHTarget, keys HostKeys, size Size, old bool) (Terminal, error)
}

// SerialOpener opens a machine's serial port through its BMC. force ends the session that another
// program has on it, as a BMC has one.
type SerialOpener interface {
	Serial(ctx context.Context, t BMCTarget, force bool) (Terminal, error)
}

// StandinConsole is a Standin whose machines have consoles.
type StandinConsole interface {
	Console(d *model.Device, kind string, account string, size Size) (Terminal, error)
}

// InUse is the class of a serial port that another program holds.
const InUse = "in_use"

// ConsoleAsk is what console somebody wants.
type ConsoleAsk struct {
	Device int64
	Kind   string
	Size   Size
	// Force takes a serial port from the program that has it, over IPMI.
	Force bool
	// Way is how a serial port is reached, SerialIPMI or SerialSSH; empty takes the one that goes
	// (SerialWay).
	Way string
	// Account signs in with a name and password of the person's own in the place of the device's
	// credential. It is used for this one sign-in and not kept.
	Account *Auth
}

// Console opens a console on a device. It says which account it signed in with. The device's
// address and credential are read at one moment and under the same rules as collection: nothing
// goes to an address that no admin has confirmed, nor to one whose key has changed.
func (m *Manager) Console(ctx context.Context, ask ConsoleAsk) (t Terminal, account string, err error) {
	var d *model.Device
	var ssh *sshTarget
	var bmc *bmcTarget
	var makers []string
	var reach error
	err = m.atOnce(ctx, func(q store.Querier) (err error) {
		if d, err = m.store.GetDevice(ctx, q, ask.Device); err != nil {
			return err
		}
		if d.ReachUnconfirmed || m.standin != nil && m.standin.Covers(ctx, d) {
			return nil
		}
		if ask.Kind == ConsoleSSH {
			ssh, reach = m.resolveSSHAs(ctx, q, d, ask.Account)
		} else {
			bmc, reach = m.resolveBMCAs(ctx, q, d, ask.Account)
			makers, err = bmcMakers(ctx, m.store, q, d)
		}
		return err
	})
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			err = &Error{Class: Internal, Detail: "reading the device", Err: err}
		}
		return nil, "", err
	}
	if m.standin != nil && m.standin.Covers(ctx, d) {
		sc, ok := m.standin.(StandinConsole)
		if !ok {
			return nil, "", Errorf(Unsupported, "%s is a machine of the example, which has no console", d.Name)
		}
		account = "admin"
		if ask.Account != nil {
			account = ask.Account.Username
		}
		t, err = sc.Console(d, ask.Kind, account, ask.Size)
		return t, account, err
	}
	if d.ReachUnconfirmed {
		return nil, "", unconfirmed(d)
	}
	if ask.Kind != ConsoleSSH && d.BMCProtocol == "none" {
		return nil, "", Errorf(NotConfigured, "%s is set to have no BMC", d.Name)
	}
	if reach != nil {
		return nil, "", reach
	}
	var credential int64
	var hops []int64
	if ssh != nil {
		credential, hops, account = ssh.credential, ssh.hopCredentials, ssh.target.Auth.Username
	} else {
		credential, hops, account = bmc.credential, bmc.hopCredentials, bmc.target.Username
	}
	// As for an order: a credential that was refused too often rests until somebody collects by
	// hand. With an account of the person's own only the jump hosts' credentials count.
	if m.isPaused(d.ID, credential, hops) {
		return nil, "", Errorf(Paused, "%s refused the credential %d times in a row; collect from it once the credential is right", d.Name, AuthStrikes)
	}
	overSSH := ask.Kind == ConsoleSerial && SerialWay(d, ask.Way) == SerialSSH
	// Opening has the time a collection run has; the console itself lasts as long as it is used.
	ctx, cancel := m.budget(ctx)
	defer cancel()
	err = m.guard(d.ID, func() (err error) {
		switch ask.Kind {
		case ConsoleSSH:
			t, err = m.shell(ctx, ssh.target, ask.Size, false)
		case ConsoleSerial:
			if overSSH {
				t, err = m.serialShell(ctx, d, bmc, makers, ask.Size)
				break
			}
			so, ok := m.bmc.(SerialOpener)
			if !ok {
				return Errorf(Unsupported, "this server cannot open serial consoles")
			}
			t, err = so.Serial(ctx, bmc.target, ask.Force)
		case ConsoleBMC:
			var at *SSHTarget
			if at, err = m.bmcShell(bmc, bmcSSHPort(d, sshPort)); err == nil {
				t, err = m.shell(ctx, *at, ask.Size, true)
			}
		default:
			err = Errorf(Internal, "no console of the kind %s", ask.Kind)
		}
		return err
	})
	// The BMC's command line is asked over SSH for the account that Redfish or IPMI uses. Many BMCs have
	// no SSH for it, and that says nothing about the credential, which collection would stop using.
	if ask.Account == nil && ask.Kind != ConsoleBMC && !overSSH {
		m.countAuth(d.ID, err, err == nil, credential, hops)
	} else if len(hops) > 0 {
		// A refusal may be a jump host's, which has a credential of dcimsum's.
		var he *HopError
		if errors.As(err, &he) {
			m.countAuth(d.ID, err, false, hops[0], hops)
		}
	}
	if err != nil {
		return nil, "", err
	}
	return t, account, nil
}

// shell opens a shell with the SSH side.
func (m *Manager) shell(ctx context.Context, t SSHTarget, size Size, old bool) (Terminal, error) {
	sh, ok := m.ssh.(Sheller)
	if !ok {
		return nil, Errorf(Unsupported, "this server cannot open shells")
	}
	return sh.Shell(ctx, t, m.keys, size, old)
}

// sshPort is where a BMC has its command line when the record names no other port.
const sshPort = 22

// bmcSSHPort is the port the record names for the BMC's command line, or the usual one.
func bmcSSHPort(d *model.Device, usual int) int {
	if d.BMCSSHPort != nil {
		return int(*d.BMCSSHPort)
	}
	return usual
}

// bmcMakers are the names of who made a BMC, the nearest first: what it said of itself when it was
// read, what the machine did, and what is on record. Its model comes before its maker: OpenBMC names itself
// there alone, and names no maker or that of the machine it runs on.
func bmcMakers(ctx context.Context, st *store.Store, q store.Querier, d *model.Device) ([]string, error) {
	facts, err := st.ListFacts(ctx, q, d.ID)
	if err != nil {
		return nil, err
	}
	said := func(key string) (v string) {
		for _, f := range facts {
			if f.Key == key {
				// Not a text, it says nothing.
				_ = json.Unmarshal(f.Value, &v)
			}
		}
		return v
	}
	return []string{said("bmc.model"), said("bmc.vendor"), said("bmc.system.manufacturer"), said("system.manufacturer"), d.RecordedManufacturer}, nil
}

// serialShell opens a machine's serial port with the command line of its BMC.
func (m *Manager) serialShell(ctx context.Context, d *model.Device, bmc *bmcTarget, makers []string, size Size) (Terminal, error) {
	order, ok := serialOrderOf(makers...)
	if !ok {
		return nil, Errorf(SerialUnknown, "dcimsum does not know how this BMC opens the serial port over SSH; it knows iDRAC, iLO, XClarity and OpenBMC")
	}
	at, err := m.bmcShell(bmc, bmcSSHPort(d, order.port))
	if err != nil {
		return nil, err
	}
	return openSSHSerial(ctx, order, func(ctx context.Context) (Terminal, error) { return m.shell(ctx, *at, size, true) })
}

// bmcShell is the SSH side of a BMC: its host on a port, with the account its other side has.
func (m *Manager) bmcShell(t *bmcTarget, port int) (*SSHTarget, error) {
	finder, ok := m.bmc.(WayFinder)
	if !ok {
		return nil, Errorf(Unsupported, "this server cannot reach BMCs")
	}
	ways, err := finder.Ways(t.target.Address, t.target.Protocol)
	if err != nil || len(ways) == 0 {
		return nil, Errorf(NotConfigured, "the BMC address of %s is not an address", t.target.Name)
	}
	return &SSHTarget{DeviceID: t.target.DeviceID, Name: t.target.Name, Address: ways[0].Host, Port: port, Gateway: t.path.Gateway, Hops: t.path.Hops,
		Auth: Auth{Username: t.target.Username, Password: t.target.Password}, Sudo: "none"}, nil
}

// resolveSSHAs is resolveSSH with an account in the place of the device's credential, when there
// is one: a device that has no credential can be signed in to all the same.
func (m *Manager) resolveSSHAs(ctx context.Context, q store.Querier, d *model.Device, as *Auth) (*sshTarget, error) {
	if as == nil {
		return m.resolveSSH(ctx, q, d)
	}
	if d.HostIP == nil || strings.TrimSpace(*d.HostIP) == "" {
		return nil, Errorf(NotConfigured, "%s has no host_ip to connect to", d.Name)
	}
	return m.sshWith(ctx, q, d, 0, *as, "none")
}

// resolveBMCAs is the same for a BMC.
func (m *Manager) resolveBMCAs(ctx context.Context, q store.Querier, d *model.Device, as *Auth) (*bmcTarget, error) {
	if as == nil {
		return m.resolveBMC(ctx, q, d)
	}
	if d.BMCAddress == nil || strings.TrimSpace(*d.BMCAddress) == "" {
		return nil, Errorf(NotConfigured, "%s has no bmc_address", d.Name)
	}
	return m.bmcWith(ctx, q, d, 0, *as)
}
