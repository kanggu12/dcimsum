package collect

import (
	"context"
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
	// Force takes a serial port from the program that has it.
	Force bool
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
		}
		return nil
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
	// Opening has the time a collection run has; the console itself lasts as long as it is used.
	ctx, cancel := m.budget(ctx)
	defer cancel()
	err = m.guard(d.ID, func() (err error) {
		switch ask.Kind {
		case ConsoleSSH:
			t, err = m.shell(ctx, ssh.target, ask.Size, false)
		case ConsoleSerial:
			so, ok := m.bmc.(SerialOpener)
			if !ok {
				return Errorf(Unsupported, "this server cannot open serial consoles")
			}
			t, err = so.Serial(ctx, bmc.target, ask.Force)
		case ConsoleBMC:
			var at *SSHTarget
			if at, err = m.bmcShell(bmc); err == nil {
				t, err = m.shell(ctx, *at, ask.Size, true)
			}
		default:
			err = Errorf(Internal, "no console of the kind %s", ask.Kind)
		}
		return err
	})
	// The BMC's command line is asked over SSH for the account that Redfish or IPMI uses. Many BMCs have
	// no SSH for it, and that says nothing about the credential, which collection would stop using.
	if ask.Account == nil && ask.Kind != ConsoleBMC {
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

// bmcShell is the SSH side of a BMC: its host on port 22, with the account its other side has.
func (m *Manager) bmcShell(t *bmcTarget) (*SSHTarget, error) {
	finder, ok := m.bmc.(WayFinder)
	if !ok {
		return nil, Errorf(Unsupported, "this server cannot reach BMCs")
	}
	ways, err := finder.Ways(t.target.Address, t.target.Protocol)
	if err != nil || len(ways) == 0 {
		return nil, Errorf(NotConfigured, "the BMC address of %s is not an address", t.target.Name)
	}
	return &SSHTarget{DeviceID: t.target.DeviceID, Name: t.target.Name, Address: ways[0].Host, Port: 22, Hops: t.hops,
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
