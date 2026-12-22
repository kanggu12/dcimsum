package collect

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// A credential that is not stored goes to the device's own address by the device's own way, and only there.
func TestTryCredential(t *testing.T) {
	e, snmp := snmpEnv(t)
	jump := e.cred("jump", "ssh_password", "hop", "none", vault.Secret{Secret: "over"})
	path := e.path("through", jump)
	dev := e.device("n1", func(d *model.DeviceInput) {
		d.HostIP, d.BMCAddress, d.BMCProtocol, d.AccessPathID = ptr("192.0.2.10"), ptr("192.0.2.20"), "auto", &path
		d.SNMPEnabled, d.SNMPAddress = true, ptr("192.0.2.30")
	})
	old := e.cred("root", "ssh_password", "root", "none", vault.Secret{Secret: "old"})
	e.give(dev, "ssh", old)

	cred := func(kind, user, sudo string) *model.Credential {
		c := &model.Credential{Kind: kind, Username: user, Sudo: sudo}
		c.Name = "typed"
		return c
	}
	try := func(c *model.Credential, sec vault.Secret) *Tried {
		t.Helper()
		r, err := e.m.TryCredential(e.ctx, dev, c, sec)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := try(cred("ssh_password", "root", "password"), vault.Secret{Secret: "new"}); !r.OK || r.Source != "ssh" || r.Sudo != "ok" {
		t.Errorf("%+v", r)
	}
	if g := e.ssh.calls()[0]; g.Address != "192.0.2.10" || g.Auth.Password != "new" || g.Sudo != "password" || g.Scope != Status || len(g.Hops) != 1 || g.Hops[0].Auth.Password != "over" {
		t.Errorf("it went to %+v", g)
	}
	// Signed in with sudo refused is a sign-in all the same, and says so.
	e.ssh.set(func(context.Context, SSHTarget) (*Result, error) {
		return &Result{Facts: map[string]any{"ssh.sudo": "refused"}}, Errorf(Permission, "sudo was refused and nothing else could be read")
	})
	if r := try(cred("ssh_password", "root", "password"), vault.Secret{Secret: "new"}); !r.OK || r.Sudo != "refused" {
		t.Errorf("%+v", r)
	}
	// Refused again and again, neither it nor the one the device has is paused for it.
	e.ssh.set(func(context.Context, SSHTarget) (*Result, error) { return nil, Errorf(AuthFailed, "refused") })
	for range AuthStrikes + 1 {
		if r := try(cred("ssh_password", "root", "none"), vault.Secret{Secret: "wrong"}); r.OK || r.Error != AuthFailed {
			t.Errorf("%+v", r)
		}
	}
	if e.m.isPaused(dev, old, nil) || e.m.isPaused(dev, 0, nil) {
		t.Error("a credential is paused for a try")
	}
	if r := try(cred("bmc", "ops", ""), vault.Secret{Secret: "b"}); !r.OK || e.bmc.targets[0].Address != "192.0.2.20" || e.bmc.targets[0].Password != "b" || e.bmc.scopes[0] != Who {
		t.Errorf("%+v, %+v", r, e.bmc.targets)
	}
	if r := try(cred("snmp_v2c", "", ""), vault.Secret{Secret: "public"}); !r.OK || r.Source != "snmp" || snmp.knocked[0].Community != "public" || snmp.knocked[0].Address != "192.0.2.30" {
		t.Errorf("%+v, %+v", r, snmp.knocked)
	}
	if r := try(cred("ssh_password", "root", "none"), vault.Secret{}); r.OK || r.Error != NotConfigured {
		t.Errorf("without a password: %+v", r)
	}

	// Nothing goes to a device whose way in no admin confirmed, or that has none.
	n := len(e.ssh.calls())
	e.sql("UPDATE devices SET reach_unconfirmed = 1, reach_changed_by = 'lee' WHERE id = ?", dev)
	if _, err := e.m.TryCredential(e.ctx, dev, cred("ssh_password", "root", "none"), vault.Secret{Secret: "x"}); ClassOf(err) != ReachUnconfirmed {
		t.Errorf("unconfirmed: %v", err)
	}
	if _, err := e.m.TryCredential(e.ctx, 9999, cred("ssh_password", "root", "none"), vault.Secret{Secret: "x"}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("no device: %v", err)
	}
	if len(e.ssh.calls()) != n {
		t.Error("something was sent")
	}
}

// slowStore is a secret store that knows a secret only once it was fetched.
type slowStore struct {
	e       *env
	known   map[int64]string
	fetched []string
	fail    error
}

func (s *slowStore) Secret(_ context.Context, _ store.Querier, c *model.Credential) (vault.Secret, bool, error) {
	if s.fail != nil && len(s.fetched) > 0 {
		return vault.Secret{}, false, s.fail
	}
	v, ok := s.known[c.ID]
	return vault.Secret{Secret: v}, ok, nil
}

func (s *slowStore) Fetch(ctx context.Context, c *model.Credential) {
	s.fetched = append(s.fetched, c.Name)
	// Every reader is free while a store is asked: one that is slow must not hold the pages up.
	if s.e.s.Read().Stats().InUse != 0 {
		s.e.t.Errorf("%s was fetched with a reader taken", c.Name)
	}
	s.known[c.ID] = "of " + c.Name
}

// The secrets of a device and of the hosts before it that are in a store are fetched with no reader taken,
// and one that cannot be had is not the device's fault.
func TestSecretsElsewhere(t *testing.T) {
	e := newEnv(t)
	st := &slowStore{e: e, known: map[int64]string{}}
	e.m.SetSecrets(st)
	jump := e.cred("jump", "ssh_password", "hop", "none", vault.Secret{})
	root := e.cred("root", "ssh_password", "root", "none", vault.Secret{})
	e.sql("INSERT INTO secret_stores (id, name, url, auth, created_at, updated_at) VALUES (1, 'Vault', 'https://vault.example', 'token', 0, 0)")
	e.sql("UPDATE credentials SET store_id = 1, store_path = 'secret/x', store_field = 'password'")
	path := e.path("through", jump)
	dev := e.device("n1", func(d *model.DeviceInput) { d.HostIP, d.AccessPathID = ptr("192.0.2.10"), &path })
	e.give(dev, "ssh", root)
	w, err := e.m.wayTo(e.ctx, dev, SourceSSH)
	if err != nil || w.err != nil {
		t.Fatal(err, w.err)
	}
	if g := w.ssh.target; g.Auth.Password != "of root" || g.Hops[0].Auth.Password != "of jump" || len(st.fetched) != 2 {
		t.Errorf("%+v after fetching %v", g, st.fetched)
	}
	st.known, st.fetched, st.fail = map[int64]string{}, nil, Errorf(SecretStore, "the store does not answer")
	if w, err = e.m.wayTo(e.ctx, dev, SourceSSH); err != nil || ClassOf(w.err) != SecretStore {
		t.Errorf("%v, %v", err, w.err)
	}
	for range AuthStrikes + 1 {
		e.m.countAuth(dev, w.err, false, root, nil)
	}
	if e.m.isPaused(dev, root, nil) {
		t.Error("the credential is paused for what the store did")
	}
}

// A device that refused a sign-in once is left alone by the short reads, until its credential has another
// secret: a password that is changed on the device and in its store a little later is used at once.
func TestScheduleAfterANewSecret(t *testing.T) {
	e := newEnv(t)
	cred := e.cred("root", "ssh_password", "root", "none", vault.Secret{Secret: "old"})
	dev := e.device("n1", func(d *model.DeviceInput) { d.HostIP = ptr("192.0.2.10") })
	e.give(dev, "ssh", cred)
	if out := e.m.collectOne(e.ctx, dev, SourceSSH, Full, nil, false, false); out != OutcomeOK {
		t.Fatal(out)
	}
	e.ssh.set(func(context.Context, SSHTarget) (*Result, error) { return nil, Errorf(AuthFailed, "refused") })
	if out := e.m.collectOne(e.ctx, dev, SourceSSH, Status, nil, false, false); out != OutcomeFailed {
		t.Fatal(out)
	}
	n := len(e.ssh.calls())
	// Ten minutes later, by the clock of the schedule.
	e.m.now = func() time.Time { return time.Now().Add(10 * time.Minute) }
	e.m.schedule(e.ctx)
	e.m.wg.Wait()
	if got := len(e.ssh.calls()); got != n {
		t.Fatalf("it was asked again with the secret that it refused: %d", got-n)
	}
	e.sql("UPDATE credentials SET secret_at = ? WHERE id = ?", time.Now().Add(time.Second).UnixMilli(), cred)
	e.ssh.set(nil)
	e.m.schedule(e.ctx)
	e.m.wg.Wait()
	if got := len(e.ssh.calls()); got != n+1 {
		t.Fatalf("%d calls after the change", got-n)
	}
}
