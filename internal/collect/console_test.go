package collect

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// noTerm is a console nothing comes out of.
type noTerm struct{ io.ReadWriteCloser }

func (noTerm) Resize(int, int) error       { return nil }
func (noTerm) Break(context.Context) error { return nil }

// shells and serials are the two sides with consoles: they note what they were given.
type shells struct {
	*fakeSSH
	got []SSHTarget
	old []bool
	err error
}

func (s *shells) Shell(_ context.Context, t SSHTarget, keys HostKeys, _ Size, old bool) (Terminal, error) {
	if keys == nil {
		return nil, errors.New("no host keys")
	}
	s.got, s.old = append(s.got, t), append(s.old, old)
	if s.err != nil {
		return nil, s.err
	}
	return noTerm{}, nil
}

type serials struct {
	*fakeBMC
	got   []BMCTarget
	force []bool
	err   error
}

func (s *serials) Serial(_ context.Context, t BMCTarget, force bool) (Terminal, error) {
	s.got, s.force = append(s.got, t), append(s.force, force)
	if s.err != nil {
		return nil, s.err
	}
	return noTerm{}, nil
}

func (s *serials) Ways(address, _ string) ([]Way, error) {
	return []Way{{Host: address, Port: 443}}, nil
}

func newConsoleEnv(t *testing.T) (*env, *shells, *serials) {
	e := newEnv(t)
	sh, se := &shells{fakeSSH: e.ssh}, &serials{fakeBMC: e.bmc}
	e.m.ssh, e.m.bmc = sh, se
	return e, sh, se
}

func TestConsoleTargets(t *testing.T) {
	e, sh, se := newConsoleEnv(t)
	jump := e.cred("jump", "ssh_password", "hop", "none", vault.Secret{Secret: "over"})
	path := e.path("through", jump)
	dev := e.device("n1", func(d *model.DeviceInput) {
		d.HostIP, d.BMCAddress, d.BMCProtocol = ptr("192.0.2.10"), ptr("192.0.2.20"), "auto"
		d.AccessPathID, d.BMCAccessPathID = &path, &path
	})
	e.give(dev, "ssh", e.cred("root", "ssh_password", "collector", "none", vault.Secret{Secret: "s3"}))
	e.give(dev, "bmc", e.cred("bmc", "bmc", "ops", "none", vault.Secret{Secret: "b4"}))
	open := func(ask ConsoleAsk) string {
		t.Helper()
		ask.Device = dev
		_, account, err := e.m.Console(e.ctx, ask)
		if err != nil {
			t.Fatalf("%+v: %v", ask, err)
		}
		return account
	}
	if a := open(ConsoleAsk{Kind: ConsoleSSH}); a != "collector" {
		t.Errorf("signed in as %q", a)
	}
	if g := sh.got[0]; g.Address != "192.0.2.10" || g.Auth.Password != "s3" || len(g.Hops) != 1 || sh.old[0] {
		t.Errorf("the shell went to %+v", g)
	}
	if a := open(ConsoleAsk{Kind: ConsoleSerial, Force: true, Way: SerialIPMI}); a != "ops" || se.got[0].Address != "192.0.2.20" || se.got[0].Password != "b4" || !se.force[0] {
		t.Errorf("the serial port went to %+v as %q", se.got[0], a)
	}
	if a := open(ConsoleAsk{Kind: ConsoleBMC}); a != "ops" {
		t.Errorf("signed in to the BMC as %q", a)
	}
	if g := sh.got[1]; g.Address != "192.0.2.20" || g.Port != 22 || g.Auth.Password != "b4" || len(g.Hops) != 1 || !sh.old[1] {
		t.Errorf("the BMC's shell went to %+v", g)
	}
	// With an account of one's own nothing of the stored credential goes along.
	if a := open(ConsoleAsk{Kind: ConsoleSSH, Account: &Auth{Username: "lee", Password: "mine"}}); a != "lee" {
		t.Errorf("signed in as %q", a)
	}
	if g := sh.got[2]; g.Auth.Username != "lee" || g.Auth.Password != "mine" || len(g.Auth.PrivateKey) > 0 || len(g.Hops) != 1 {
		t.Errorf("an own account went as %+v", g)
	}
	open(ConsoleAsk{Kind: ConsoleSerial, Way: SerialIPMI, Account: &Auth{Username: "lee", Password: "mine"}})
	if g := se.got[1]; g.Username != "lee" || g.Password != "mine" {
		t.Errorf("an own account went to the BMC as %+v", g)
	}
}

// Many BMCs take no SSH from the account that Redfish uses. It is refused for a person who tries, and
// collection goes on with it.
func TestConsoleOfBMCDoesNotPauseCollection(t *testing.T) {
	e, sh, _ := newConsoleEnv(t)
	dev := e.device("n1", func(d *model.DeviceInput) { d.BMCAddress, d.BMCProtocol = ptr("192.0.2.20"), "auto" })
	cred := e.cred("bmc", "bmc", "ops", "none", vault.Secret{Secret: "b4"})
	e.give(dev, "bmc", cred)
	sh.err = Errorf(AuthFailed, "refused")
	for range AuthStrikes + 1 {
		if _, _, err := e.m.Console(e.ctx, ConsoleAsk{Device: dev, Kind: ConsoleBMC}); ClassOf(err) != AuthFailed {
			t.Fatal(err)
		}
	}
	if e.m.isPaused(dev, cred, nil) {
		t.Error("the credential of the BMC is paused")
	}
}

// Nothing is sent to a device that has no address, or one no admin has confirmed, and a credential
// that is refused rests as it does when collecting.
func TestConsoleRefusedBeforeSending(t *testing.T) {
	e, sh, se := newConsoleEnv(t)
	cred := e.cred("root", "ssh_password", "collector", "none", vault.Secret{Secret: "s3"})
	n := 10
	where := func(d *model.DeviceInput) {
		n++
		d.HostIP, d.BMCAddress, d.BMCProtocol = ptr(fmt.Sprintf("192.0.2.%d", n)), ptr(fmt.Sprintf("192.0.2.%d", n+100)), "auto"
	}
	bare, held, good, nokey := e.device("bare", nil), e.device("held", where), e.device("good", where), e.device("nokey", where)
	for _, d := range []int64{bare, held, good} {
		e.give(d, "ssh", cred)
	}
	e.sql("UPDATE devices SET reach_unconfirmed = 1, reach_changed_by = 'lee' WHERE id = ?", held)
	own := &Auth{Username: "lee", Password: "mine"}
	for _, c := range []struct {
		device int64
		kind   string
		as     *Auth
		want   string
	}{
		{bare, ConsoleSSH, nil, NotConfigured},
		{bare, ConsoleSSH, own, NotConfigured},
		{bare, ConsoleSerial, own, NotConfigured},
		{held, ConsoleSSH, nil, ReachUnconfirmed},
		{held, ConsoleSerial, own, ReachUnconfirmed},
		{nokey, ConsoleSSH, nil, NotConfigured},
	} {
		if _, _, err := e.m.Console(e.ctx, ConsoleAsk{Device: c.device, Kind: c.kind, Account: c.as}); ClassOf(err) != c.want {
			t.Errorf("device %d, %s: %v, want %s", c.device, c.kind, err, c.want)
		}
	}
	if len(sh.got)+len(se.got) != 0 {
		t.Errorf("%d consoles were asked for all the same", len(sh.got)+len(se.got))
	}
	if _, _, err := e.m.Console(e.ctx, ConsoleAsk{Device: 999, Kind: ConsoleSSH}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a device that is not there: %v", err)
	}
	// What is typed wrong says nothing about the stored credential.
	sh.err = Errorf(AuthFailed, "refused")
	for range AuthStrikes + 1 {
		if _, _, err := e.m.Console(e.ctx, ConsoleAsk{Device: good, Kind: ConsoleSSH, Account: own}); ClassOf(err) != AuthFailed {
			t.Errorf("a wrong password of one's own: %v", err)
		}
	}
	for range AuthStrikes {
		if _, _, err := e.m.Console(e.ctx, ConsoleAsk{Device: good, Kind: ConsoleSSH}); ClassOf(err) != AuthFailed {
			t.Errorf("a refused credential: %v", err)
		}
	}
	asked := len(sh.got)
	if _, _, err := e.m.Console(e.ctx, ConsoleAsk{Device: good, Kind: ConsoleSSH}); ClassOf(err) != Paused || len(sh.got) != asked {
		t.Errorf("after %d refusals: %v, and %d more sign-ins", AuthStrikes, err, len(sh.got)-asked)
	}
}
