package collect

import (
	"context"
	"errors"
	"io"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// KVMWay is how a BMC serves its graphical console: "vnc" on a TCP port, or "websocket" at /kvm/0
// of its HTTPS server as OpenBMC does, on Port or the port Redfish uses when it is 0.
type KVMWay struct {
	Kind string
	Port int
}

// GraphicalOpener connects to a BMC's graphical console and signs in to it. What it gives is past
// the sign-in of RFB, VNC's protocol: the BMC waits for the viewer's ClientInit.
type GraphicalOpener interface {
	Graphical(ctx context.Context, t BMCTarget, way KVMWay) (io.ReadWriteCloser, error)
}

// StandinGraphical is a Standin whose machines have a screen.
type StandinGraphical interface {
	Graphical(d *model.Device) (io.ReadWriteCloser, error)
}

// GraphicalAsk is what graphical console somebody wants.
type GraphicalAsk struct {
	Device int64
	Way    KVMWay
	// Password signs in to VNC with a password of the person's own in the place of the device's
	// credential, for the BMCs whose VNC has a password of its own. It is used once and not kept,
	// and is for VNC only: a websocket signs in with an account.
	Password string
}

// The ports of VNC on BMCs. An iDRAC has its own viewer at the usual one, and VNC beside it once that is
// turned on (iDRAC9 User's Guide, "iDRAC port information").
const (
	vncPort      = 5900
	vncPortIDRAC = 5901
)

// VNCPort is where the BMC of a device has VNC when nobody says.
func VNCPort(ctx context.Context, st *store.Store, q store.Querier, d *model.Device) (int, error) {
	makers, err := bmcMakers(ctx, st, q, d)
	if err != nil {
		return 0, err
	}
	if o, ok := serialOrderOf(makers...); ok && o.maker == "dell" {
		return vncPortIDRAC, nil
	}
	return vncPort, nil
}

// Graphical opens a device's graphical console through its BMC, on the same terms as a console:
// the address and credential are read at one moment, through the access path of the BMC, never to
// an address no admin has confirmed. It says which account it signed in with, empty for a password
// of the person's own.
func (m *Manager) Graphical(ctx context.Context, ask GraphicalAsk) (conn io.ReadWriteCloser, account string, err error) {
	var d *model.Device
	var bmc *bmcTarget
	var reach error
	err = m.atOnce(ctx, func(q store.Querier) (err error) {
		if d, err = m.store.GetDevice(ctx, q, ask.Device); err != nil {
			return err
		}
		if d.ReachUnconfirmed || m.standin != nil && m.standin.Covers(ctx, d) {
			return nil
		}
		if ask.Password != "" {
			// The BMC's address and access path, with the password in the place of its credential.
			bmc, reach = m.resolveBMCAs(ctx, q, d, &Auth{Password: ask.Password})
		} else {
			bmc, reach = m.resolveBMC(ctx, q, d)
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
		sg, ok := m.standin.(StandinGraphical)
		if !ok {
			return nil, "", Errorf(Unsupported, "%s is a machine of the example, which has no screen", d.Name)
		}
		conn, err = sg.Graphical(d)
		return conn, "admin", err
	}
	if d.ReachUnconfirmed {
		return nil, "", unconfirmed(d)
	}
	if d.BMCProtocol == "none" {
		return nil, "", Errorf(NotConfigured, "%s is set to have no BMC", d.Name)
	}
	if reach != nil {
		return nil, "", reach
	}
	if m.isPaused(d.ID, bmc.credential, bmc.hopCredentials) {
		return nil, "", Errorf(Paused, "%s refused the credential %d times in a row; collect from it once the credential is right", d.Name, AuthStrikes)
	}
	opener, ok := m.bmc.(GraphicalOpener)
	if !ok {
		return nil, "", Errorf(Unsupported, "this server cannot open graphical consoles")
	}
	t := bmc.target
	account = t.Username
	// Opening has the time a collection run has; the console itself lasts as long as it is used.
	ctx, cancel := m.budget(ctx)
	defer cancel()
	err = m.guard(d.ID, func() (err error) {
		conn, err = opener.Graphical(ctx, t, ask.Way)
		return err
	})
	// A VNC password is the KVM's own and says nothing about the credential collection uses; a
	// refusal on the way is a jump host's, whose credential is dcimsum's.
	if ask.Password == "" && ask.Way.Kind == "websocket" {
		m.countAuth(d.ID, err, err == nil, bmc.credential, bmc.hopCredentials)
	} else if len(bmc.hopCredentials) > 0 {
		var he *HopError
		if errors.As(err, &he) {
			m.countAuth(d.ID, err, false, bmc.hopCredentials[0], bmc.hopCredentials)
		}
	}
	if err != nil {
		return nil, "", err
	}
	return conn, account, nil
}
