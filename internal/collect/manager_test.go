package collect

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// fakeSSH stands in for the SSH side: it records the targets it was given and answers with fn.
type fakeSSH struct {
	mu        sync.Mutex
	targets   []SSHTarget
	fn        func(ctx context.Context, t SSHTarget) (*Result, error)
	active    int
	maxActive int
	forgot    int
	dialHops  [][]Hop
}

func (f *fakeSSH) Collect(ctx context.Context, t SSHTarget, keys HostKeys) (*Result, error) {
	f.mu.Lock()
	f.targets = append(f.targets, t)
	f.active++
	f.maxActive = max(f.maxActive, f.active)
	fn := f.fn
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.active--
		f.mu.Unlock()
	}()
	if keys == nil {
		return nil, Errorf(Internal, "no host keys")
	}
	if fn == nil {
		return okResult("host-" + t.Name), nil
	}
	return fn(ctx, t)
}

func (f *fakeSSH) ForgetFailures() {
	f.mu.Lock()
	f.forgot++
	f.mu.Unlock()
}

func (f *fakeSSH) Dialer(p Path, _ HostKeys) Dialer {
	f.mu.Lock()
	f.dialHops = append(f.dialHops, p.Hops)
	f.mu.Unlock()
	return func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("not in tests") }
}

func (f *fakeSSH) set(fn func(ctx context.Context, t SSHTarget) (*Result, error)) {
	f.mu.Lock()
	f.fn = fn
	f.mu.Unlock()
}

func (f *fakeSSH) calls() []SSHTarget {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]SSHTarget(nil), f.targets...)
}

// fullOf are the calls that read everything.
func fullOf(calls []SSHTarget) []SSHTarget {
	var out []SSHTarget
	for _, c := range calls {
		if c.Scope == Full {
			out = append(out, c)
		}
	}
	return out
}

// okResult is what a good SSH run gives.
func okResult(host string) *Result {
	return &Result{Facts: map[string]any{"os.hostname": host, "ssh.sudo": "root"}, Missing: map[string]string{},
		Addresses: []model.ObservedAddress{{Interface: "eth0", Address: "192.0.2.10/24", MAC: "02:00:00:00:00:01"}}}
}

// fakeBMC stands in for the BMC side.
type fakeBMC struct {
	mu      sync.Mutex
	targets []BMCTarget
	scopes  []Scope
	source  string
	fn      func(t BMCTarget, scope Scope) (*Result, error)
}

func (f *fakeBMC) Read(_ context.Context, t BMCTarget, scope Scope) (string, *Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.targets = append(f.targets, t)
	f.scopes = append(f.scopes, scope)
	if f.fn != nil {
		r, err := f.fn(t, scope)
		return f.source, r, err
	}
	r := &Result{Facts: map[string]any{"bmc.power_state": "on"}, Missing: map[string]string{}}
	if scope == Full {
		r.Facts["bmc.system.serial"] = "SN-1"
	}
	return f.source, r, nil
}

// env is a manager on a fresh database.
type env struct {
	t     *testing.T
	ctx   context.Context
	s     *store.Store
	v     *vault.Vault
	ev    *events.Broker
	ssh   *fakeSSH
	bmc   *fakeBMC
	m     *Manager
	set   map[string]int
	setMu sync.Mutex
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	dir := t.TempDir()
	s, err := store.Open(ctx, storetest.Where(t, filepath.Join(dir, "dcimsum.db")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	v, err := vault.Load(filepath.Join(dir, "secret.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	ev := events.New()
	j, err := jobs.New(ctx, s, ev, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, ctx: ctx, s: s, v: v, ev: ev, ssh: &fakeSSH{}, bmc: &fakeBMC{source: "redfish"}, set: map[string]int{}}
	e.m = New(s, v, j, ev, e.ssh, e.bmc, func(key string, def int) int {
		e.setMu.Lock()
		defer e.setMu.Unlock()
		if v, ok := e.set[key]; ok {
			return v
		}
		return def
	})
	e.m.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	return e
}

// write runs a change.
func (e *env) write(fn func(tx *sql.Tx) error) {
	e.t.Helper()
	if err := e.s.Write(e.ctx, fn); err != nil {
		e.t.Fatal(err)
	}
}

// cred makes a credential with a secret (empty for none).
func (e *env) cred(name, kind, user, sudo string, sec vault.Secret) int64 {
	e.t.Helper()
	var id int64
	e.write(func(tx *sql.Tx) (err error) {
		id, err = e.s.CreateCredential(e.ctx, tx, &model.CredentialInput{Name: name, Kind: kind, Username: user, Sudo: sudo})
		if err != nil || sec.Secret == "" {
			return err
		}
		sealed, err := e.v.SealSecret(id, sec)
		if err != nil {
			return err
		}
		return e.s.SetCredentialSecret(e.ctx, tx, id, sealed)
	})
	return id
}

// device makes a device; change sets its fields.
func (e *env) device(name string, change func(d *model.DeviceInput)) int64 {
	e.t.Helper()
	in := model.DeviceInput{Name: name, Kind: "server", Status: "active", HeightU: 1, Face: "front", FullDepth: true, Bays: 1, Bay: 1, PDUPhases: 1,
		SSHPort: 22, BMCProtocol: "none", BMCTLS: "pin", CollectEnabled: true, Tags: model.Tags{}}
	if change != nil {
		change(&in)
	}
	var id int64
	// Made as an admin would make it: its address is confirmed.
	ctx := store.AsSystem(e.ctx, "test")
	e.write(func(tx *sql.Tx) (err error) { id, err = e.s.CreateDevice(ctx, tx, &in, false); return })
	return id
}

// give sets a device's credential for a purpose.
func (e *env) give(dev int64, purpose string, cred int64) {
	e.t.Helper()
	e.write(func(tx *sql.Tx) error { return e.s.SetDeviceCredential(e.ctx, tx, dev, purpose, cred) })
}

// misgive gives a device one of a kind that is not for the purpose. The store takes none by now, and an older one did: it is
// written behind its back.
func (e *env) misgive(dev int64, purpose string, cred int64) {
	e.t.Helper()
	e.sql("DELETE FROM device_credentials WHERE device_id = ? AND purpose = ?", dev, purpose)
	e.sql("INSERT INTO device_credentials (device_id, purpose, credential_id) VALUES (?, ?, ?)", dev, purpose, cred)
}

// runs are a device's runs, newest first.
func (e *env) runs(dev int64) []model.Run {
	e.t.Helper()
	r, err := e.s.ListRuns(e.ctx, e.s.Read(), store.RunFilter{DeviceID: dev, Limit: 100})
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

// wait waits for a job to end and returns it.
func (e *env) wait(id int64) *model.Job {
	e.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		j, err := e.s.GetJob(e.ctx, e.s.Read(), id)
		if err != nil {
			e.t.Fatal(err)
		}
		if j.State != "queued" && j.State != "running" {
			return j
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.t.Fatal("the job did not end")
	return nil
}

// collect runs CollectNow and waits for it.
func (e *env) collect(ids []int64, sources ...string) *model.Job {
	e.t.Helper()
	id, err := e.m.CollectNow(e.ctx, ids, sources, nil, "test")
	if err != nil {
		e.t.Fatal(err)
	}
	return e.wait(id)
}

func ptr[T any](v T) *T { return &v }

// TestResolveAndStore resolves a device behind two jump hosts with a key credential, collects,
// and stores the run, its facts, the credentials' use and an event.
func TestResolveAndStore(t *testing.T) {
	e := newEnv(t)
	key := e.cred("ops key", "ssh_key", "ops", "password", vault.Secret{Secret: "-----BEGIN OPENSSH PRIVATE KEY-----\nexample\n", Passphrase: "pp"})
	j1 := e.cred("jump one", "ssh_password", "jumper", "none", vault.Secret{Secret: "j1pw"})
	j2 := e.cred("jump two", "ssh_password", "jumper", "none", vault.Secret{Secret: "j2pw"})
	var path int64
	e.write(func(tx *sql.Tx) (err error) {
		path, err = e.s.CreateAccessPath(e.ctx, tx, &model.AccessPathInput{Name: "lab", Hops: []model.Hop{
			{Host: "jump1.example", Port: 2222, CredentialID: j1}, {Host: "jump2.example", CredentialID: j2}}})
		return
	})
	dev := e.device("node1", func(d *model.DeviceInput) {
		d.HostIP = ptr("192.0.2.10")
		d.SSHPort = 2200
		d.AccessPathID = &path
	})
	e.give(dev, "ssh", key)
	sub, stop := e.ev.Subscribe()
	defer stop()

	j := e.collect([]int64{dev}, "ssh")
	if j.State != "done" || j.Done != 1 || j.Failed != 0 {
		t.Fatalf("job %+v", j)
	}
	calls := e.ssh.calls()
	if len(calls) != 1 {
		t.Fatalf("calls %d", len(calls))
	}
	tg := calls[0]
	if tg.Address != "192.0.2.10" || tg.Port != 2200 || tg.Sudo != "password" || tg.Auth.Username != "ops" ||
		!strings.HasPrefix(string(tg.Auth.PrivateKey), "-----BEGIN") || string(tg.Auth.Passphrase) != "pp" || tg.Auth.Password != "" {
		t.Fatalf("target %+v", tg)
	}
	if len(tg.Hops) != 2 || tg.Hops[0].Address != "jump1.example" || tg.Hops[0].Port != 2222 || tg.Hops[0].Auth.Password != "j1pw" ||
		tg.Hops[1].Port != 22 || tg.Hops[1].Auth.Password != "j2pw" {
		t.Fatalf("hops %+v", tg.Hops)
	}
	runs := e.runs(dev)
	if len(runs) != 1 || runs[0].Source != "ssh" || runs[0].Outcome == nil || *runs[0].Outcome != OutcomeOK || runs[0].JobID == nil {
		t.Fatalf("runs %+v", runs)
	}
	fs, _ := e.s.ListFacts(e.ctx, e.s.Read(), dev)
	found := false
	for _, f := range fs {
		found = found || (f.Key == "os.hostname" && strings.Contains(string(f.Value), "host-node1"))
	}
	if !found {
		t.Fatalf("facts %+v", fs)
	}
	for _, c := range []int64{key, j1, j2} {
		got, _ := e.s.GetCredential(e.ctx, e.s.Read(), c)
		if got.LastUsedAt == nil {
			t.Errorf("credential %s not marked used", got.Name)
		}
	}
	changed := false
	for !changed {
		select {
		case ev := <-sub:
			changed = ev.Type == "changed" && ev.Entity == "device" && ev.ID == dev
			if changed && !ev.Read {
				t.Error("the event does not say that the device was read")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("no change event for the device")
		}
	}
}

// TestNotConfigured: what is missing is named, and nothing is attempted.
func TestNotConfigured(t *testing.T) {
	e := newEnv(t)
	bmcCred := e.cred("bmc", "bmc", "admin", "none", vault.Secret{Secret: "pw"})
	empty := e.cred("empty", "ssh_password", "ops", "none", vault.Secret{})
	nouser := e.cred("nouser", "ssh_password", "", "none", vault.Secret{Secret: "pw"})
	noIP := e.device("no-ip", nil)
	noCred := e.device("no-cred", func(d *model.DeviceInput) { d.HostIP = ptr("192.0.2.1") })
	wrongKind := e.device("wrong-kind", func(d *model.DeviceInput) { d.HostIP = ptr("192.0.2.2") })
	e.misgive(wrongKind, "ssh", bmcCred)
	noSecret := e.device("no-secret", func(d *model.DeviceInput) { d.HostIP = ptr("192.0.2.3") })
	e.give(noSecret, "ssh", empty)
	noUser := e.device("no-user", func(d *model.DeviceInput) { d.HostIP = ptr("192.0.2.4") })
	e.give(noUser, "ssh", nouser)
	j := e.collect([]int64{noIP, noCred, wrongKind, noSecret, noUser}, "ssh")
	if j.Failed != 5 {
		t.Fatalf("job %+v", j)
	}
	for dev, want := range map[int64]string{noIP: "has no host_ip", noCred: "has no SSH credential", wrongKind: "is a bmc credential",
		noSecret: "credential empty has no secret", noUser: "credential nouser has no username"} {
		r := e.runs(dev)
		if len(r) != 1 || r[0].ErrorClass != NotConfigured || !strings.Contains(r[0].ErrorDetail, want) {
			t.Errorf("device %d: runs %+v, want %q", dev, r, want)
		}
	}
	if len(e.ssh.calls()) != 0 {
		t.Fatal("collected from a device that was not configured")
	}
}

// A collection asked for without naming the ways reads each device the ways it has: a BMC-only
// device gets no failed SSH run, and a device with neither address gets no run at all.
func TestCollectNowTheWaysADeviceHas(t *testing.T) {
	e := newEnv(t)
	bmcOnly := e.device("bmc-only", func(d *model.DeviceInput) { d.BMCAddress = ptr("192.0.2.30"); d.BMCProtocol = "redfish" })
	e.give(bmcOnly, "bmc", e.cred("bmc", "bmc", "admin", "none", vault.Secret{Secret: "pw"}))
	bare := e.device("bare", nil)
	j := e.collect([]int64{bmcOnly, bare})
	if j.Failed != 0 {
		t.Fatalf("job %+v", j)
	}
	if r := e.runs(bmcOnly); len(r) != 1 || r[0].Source != "redfish" {
		t.Fatalf("runs of the BMC-only device: %+v", r)
	}
	if r := e.runs(bare); len(r) != 0 {
		t.Fatalf("runs of a device with no address: %+v", r)
	}
	if len(e.ssh.calls()) != 0 {
		t.Fatal("collected over SSH from a device with no host address")
	}
}

// TestAuthStrikes: three auth failures in a row pause a device and credential; an unreachable
// device does not count; asking for a collection now clears the pause.
func TestAuthStrikes(t *testing.T) {
	e := newEnv(t)
	c := e.cred("ops", "ssh_password", "ops", "none", vault.Secret{Secret: "pw"})
	dev := e.device("node", func(d *model.DeviceInput) { d.HostIP = ptr("192.0.2.10") })
	e.give(dev, "ssh", c)
	sub, stop := e.ev.Subscribe()
	defer stop()
	fail := func(class string) {
		e.ssh.set(func(context.Context, SSHTarget) (*Result, error) { return nil, Errorf(class, "x") })
		if out := e.m.collectOne(e.ctx, dev, SourceSSH, Full, nil, false, false); out != OutcomeFailed {
			t.Fatalf("outcome %s", out)
		}
		for len(sub) > 0 {
			if ev := <-sub; ev.Read {
				t.Error("a device that did not answer was told as read")
			}
		}
	}
	fail(AuthFailed)
	fail(AuthFailed)
	fail(Unreachable)
	fail(AuthFailed)
	// Paused: the schedule starts no run, not even a failed one.
	if out := e.m.collectOne(e.ctx, dev, SourceSSH, Full, nil, false, false); out != OutcomeSkipped {
		t.Fatalf("paused device ran: %s", out)
	}
	if n := len(e.runs(dev)); n != 4 {
		t.Fatalf("%d runs", n)
	}
	e.ssh.set(nil)
	j := e.collect([]int64{dev}, "ssh")
	e.ssh.mu.Lock()
	forgot := e.ssh.forgot
	e.ssh.mu.Unlock()
	if j.Failed != 0 || forgot != 1 {
		t.Fatalf("job %+v, forgot %d", j, forgot)
	}
	if out := e.m.collectOne(e.ctx, dev, SourceSSH, Full, nil, false, false); out != OutcomeOK {
		t.Fatalf("after collect now: %s", out)
	}

	// A jump host's refusal counts against the jump host's credential.
	jc := e.cred("jump", "ssh_password", "j", "none", vault.Secret{Secret: "pw"})
	var path int64
	e.write(func(tx *sql.Tx) (err error) {
		path, err = e.s.CreateAccessPath(e.ctx, tx, &model.AccessPathInput{Name: "p", Hops: []model.Hop{{Host: "jump.example", CredentialID: jc}}})
		return
	})
	behind := e.device("behind", func(d *model.DeviceInput) { d.HostIP = ptr("192.0.2.11"); d.AccessPathID = &path })
	e.give(behind, "ssh", c)
	e.ssh.set(func(context.Context, SSHTarget) (*Result, error) {
		return nil, &HopError{Hop: 0, Address: "jump.example", Err: Errorf(AuthFailed, "refused")}
	})
	for i := 0; i < AuthStrikes; i++ {
		e.m.collectOne(e.ctx, behind, SourceSSH, Full, nil, false, false)
	}
	if !e.m.isPaused(behind, 0, []int64{jc}) || e.m.isPaused(behind, c, nil) {
		t.Fatal("the jump host's credential is not the one paused")
	}
	// A restart keeps the pause: a new manager on the same store does not try the refused
	// credential again by itself.
	again := New(e.s, e.v, nil, nil, e.ssh, e.bmc, nil)
	again.log = e.m.log
	if out := again.collectOne(e.ctx, behind, SourceSSH, Full, nil, false, false); out != OutcomeSkipped {
		t.Fatalf("after a restart the paused credential ran: %s", out)
	}
}

// TestPartial: a run that returns facts and an error is partial, and its facts are stored.
func TestPartial(t *testing.T) {
	e := newEnv(t)
	c := e.cred("ops", "ssh_password", "ops", "none", vault.Secret{Secret: "pw"})
	dev := e.device("node", func(d *model.DeviceInput) { d.HostIP = ptr("192.0.2.10") })
	e.give(dev, "ssh", c)
	e.ssh.set(func(context.Context, SSHTarget) (*Result, error) {
		r := okResult("half")
		r.Partial = true
		return r, Errorf(Timeout, "the device did not finish in time")
	})
	if out := e.m.collectOne(e.ctx, dev, SourceSSH, Full, nil, true, false); out != OutcomePartial {
		t.Fatalf("outcome %s", out)
	}
	r := e.runs(dev)[0]
	if *r.Outcome != OutcomePartial || r.ErrorClass != Timeout {
		t.Fatalf("run %+v", r)
	}
	fs, _ := e.s.ListFacts(e.ctx, e.s.Read(), dev)
	if len(fs) == 0 {
		t.Fatal("a partial run's facts were not stored")
	}
}

// TestConcurrency: never more devices at once than the setting says.
func TestConcurrency(t *testing.T) {
	e := newEnv(t)
	e.set[SettingSSHConcurrency] = 3
	c := e.cred("ops", "ssh_password", "ops", "none", vault.Secret{Secret: "pw"})
	var ids []int64
	for i := 0; i < 12; i++ {
		d := e.device(fmt.Sprintf("n%d", i), func(d *model.DeviceInput) { d.HostIP = ptr(fmt.Sprintf("192.0.2.%d", 20+i)) })
		e.give(d, "ssh", c)
		ids = append(ids, d)
	}
	e.ssh.set(func(_ context.Context, t SSHTarget) (*Result, error) {
		time.Sleep(40 * time.Millisecond)
		return okResult(t.Name), nil
	})
	j := e.collect(ids, "ssh")
	if j.Done != 12 || j.Failed != 0 {
		t.Fatalf("job %+v", j)
	}
	e.ssh.mu.Lock()
	most := e.ssh.maxActive
	e.ssh.mu.Unlock()
	if most > 3 || most < 2 {
		t.Fatalf("%d at once", most)
	}
}

// TestOneRunAtATime: a scheduled run of a device that is being collected is skipped; a person's
// request waits for it.
func TestOneRunAtATime(t *testing.T) {
	e := newEnv(t)
	c := e.cred("ops", "ssh_password", "ops", "none", vault.Secret{Secret: "pw"})
	dev := e.device("node", func(d *model.DeviceInput) { d.HostIP = ptr("192.0.2.10") })
	e.give(dev, "ssh", c)
	gate := make(chan struct{})
	entered := make(chan struct{}, 4)
	e.ssh.set(func(_ context.Context, t SSHTarget) (*Result, error) {
		entered <- struct{}{}
		<-gate
		return okResult(t.Name), nil
	})
	first := make(chan string)
	go func() { first <- e.m.collectOne(e.ctx, dev, SourceSSH, Full, nil, false, false) }()
	<-entered
	if out := e.m.collectOne(e.ctx, dev, SourceSSH, Full, nil, false, false); out != OutcomeSkipped {
		t.Fatalf("a second scheduled run: %s", out)
	}
	second := make(chan string)
	go func() { second <- e.m.collectOne(e.ctx, dev, SourceSSH, Full, nil, true, false) }()
	select {
	case <-entered:
		t.Fatal("a requested run started while another was going on")
	case <-time.After(100 * time.Millisecond):
	}
	close(gate)
	if <-first != OutcomeOK || <-second != OutcomeOK {
		t.Fatal("runs failed")
	}
}

// TestSchedule starts what is due and nothing else.
func TestSchedule(t *testing.T) {
	e := newEnv(t)
	// The store writes the real time on runs, so the test's clock starts at it.
	now := time.Now()
	e.m.now = func() time.Time { return now }
	c := e.cred("ops", "ssh_password", "ops", "none", vault.Secret{Secret: "pw"})
	b := e.cred("bmc", "bmc", "admin", "none", vault.Secret{Secret: "pw"})
	due := e.device("due", func(d *model.DeviceInput) { d.HostIP = ptr("192.0.2.1") })
	off := e.device("off", func(d *model.DeviceInput) { d.HostIP = ptr("192.0.2.2"); d.CollectEnabled = false })
	planned := e.device("planned", func(d *model.DeviceInput) { d.HostIP = ptr("192.0.2.3"); d.Status = "planned" })
	fast := e.device("fast", func(d *model.DeviceInput) { d.HostIP = ptr("192.0.2.4"); d.CollectIntervalMin = ptr(int64(10)) })
	withBMC := e.device("bmc", func(d *model.DeviceInput) { d.BMCAddress = ptr("192.0.2.100"); d.BMCProtocol = "auto" })
	for _, d := range []int64{due, off, planned, fast} {
		e.give(d, "ssh", c)
	}
	e.give(withBMC, "bmc", b)
	tick := func() {
		e.m.schedule(e.ctx)
		e.m.wg.Wait()
	}
	names := func() map[string]int {
		n := map[string]int{}
		for _, c := range fullOf(e.ssh.calls()) {
			n[c.Name]++
		}
		return n
	}
	// With the schedule turned off on the settings page, nothing starts by itself.
	e.setMu.Lock()
	e.set[SettingEnabled] = 0
	e.setMu.Unlock()
	tick()
	if n := names(); len(n) != 0 {
		t.Fatalf("collected with the schedule off: %v", n)
	}
	e.setMu.Lock()
	delete(e.set, SettingEnabled)
	e.setMu.Unlock()
	tick()
	if n := names(); n["due"] != 1 || n["fast"] != 1 || n["off"] != 0 || n["planned"] != 0 {
		t.Fatalf("first tick %v", n)
	}
	// The same moment again: nothing new.
	tick()
	if n := names(); n["due"] != 1 || n["fast"] != 1 {
		t.Fatalf("second tick %v", n)
	}
	// 11 minutes on: only the device with its own short interval.
	now = now.Add(11 * time.Minute)
	tick()
	if n := names(); n["due"] != 1 || n["fast"] != 2 {
		t.Fatalf("11 minutes on %v", n)
	}
	// The other one had a short read instead.
	if c := e.ssh.calls(); len(c) != 4 || c[2].Scope == c[3].Scope {
		t.Fatalf("11 minutes on: %+v", c)
	}
	// Six hours on: the rest.
	now = now.Add(6 * time.Hour)
	tick()
	if n := names(); n["due"] != 2 {
		t.Fatalf("6 hours on %v", n)
	}
	// The BMC: read in full first (never read), then status reads, which keep the inventory.
	e.bmc.mu.Lock()
	scopes := append([]Scope(nil), e.bmc.scopes...)
	e.bmc.mu.Unlock()
	if len(scopes) < 3 || scopes[0] != Full || scopes[1] != Status {
		t.Fatalf("bmc scopes %v", scopes)
	}
	fs, _ := e.s.ListFacts(e.ctx, e.s.Read(), withBMC)
	serial := false
	for _, f := range fs {
		serial = serial || f.Key == "bmc.system.serial"
	}
	if !serial {
		t.Fatalf("a status read deleted the inventory: %+v", fs)
	}
	if r := e.runs(withBMC); len(r) == 0 || r[0].Source != "redfish" {
		t.Fatalf("bmc runs %+v", r)
	}
}

// A device whose address someone who is not an admin chose is not reached by the schedule, by
// SSH or by its BMC, and each run is stored with why; once an admin confirms it, it is reached.
func TestScheduleSkipsUnconfirmedReach(t *testing.T) {
	e := newEnv(t)
	now := time.Now()
	e.m.now = func() time.Time { return now }
	c := e.cred("ops", "ssh_password", "ops", "none", vault.Secret{Secret: "pw"})
	b := e.cred("bmc", "bmc", "admin", "none", vault.Secret{Secret: "pw"})
	e.write(func(tx *sql.Tx) error {
		if _, err := e.s.CreateCredentialRule(e.ctx, tx, &model.CredentialRuleInput{CredentialID: c, Purpose: "ssh", Match: "all"}); err != nil {
			return err
		}
		_, err := e.s.CreateCredentialRule(e.ctx, tx, &model.CredentialRuleInput{CredentialID: b, Purpose: "bmc", Match: "all"})
		return err
	})
	in := model.DeviceInput{Name: "bait", Kind: "server", Status: "active", HeightU: 1, Face: "front", FullDepth: true, Bays: 1, Bay: 1, PDUPhases: 1,
		HostIP: ptr("192.0.2.66"), SSHPort: 22, BMCAddress: ptr("192.0.2.67"), BMCProtocol: "auto", BMCTLS: "pin", CollectEnabled: true, Tags: model.Tags{}}
	var dev int64
	byOperator := store.WithWriter(e.ctx, store.Writer{Name: "otto"})
	e.write(func(tx *sql.Tx) (err error) { dev, err = e.s.CreateDevice(byOperator, tx, &in, false); return })
	e.m.schedule(e.ctx)
	e.m.wg.Wait()
	if n := len(e.ssh.calls()); n != 0 {
		t.Fatalf("the schedule reached an unconfirmed address over SSH %d times", n)
	}
	e.bmc.mu.Lock()
	bmcCalls := len(e.bmc.targets)
	e.bmc.mu.Unlock()
	if bmcCalls != 0 {
		t.Fatalf("the schedule read an unconfirmed BMC %d times", bmcCalls)
	}
	runs := e.runs(dev)
	if len(runs) != 2 {
		t.Fatalf("runs %+v", runs)
	}
	for _, r := range runs {
		if r.ErrorClass != ReachUnconfirmed || *r.Outcome != OutcomeFailed || !strings.Contains(r.ErrorDetail, "otto") {
			t.Fatalf("run %+v", r)
		}
	}
	// A write that says nothing of who made it is not trusted either.
	in.Name, in.HostIP, in.BMCAddress = "nobody", ptr("192.0.2.68"), nil
	var anon int64
	e.write(func(tx *sql.Tx) (err error) { anon, err = e.s.CreateDevice(e.ctx, tx, &in, false); return })
	if d, _ := e.s.GetDevice(e.ctx, e.s.Read(), anon); !d.ReachUnconfirmed {
		t.Fatalf("a write without a writer is confirmed: %+v", d)
	}
	// The admin confirms; the next tick reaches the device both ways.
	d, _ := e.s.GetDevice(e.ctx, e.s.Read(), dev)
	if !errors.Is(e.s.Write(e.ctx, func(tx *sql.Tx) error { return e.s.ConfirmReach(e.ctx, tx, dev, d.Version) }), store.ErrNotAdmin) {
		t.Fatal("a confirmation without an admin was taken")
	}
	e.write(func(tx *sql.Tx) error { return e.s.ConfirmReach(store.AsSystem(e.ctx, "test"), tx, dev, d.Version) })
	now = now.Add(7 * time.Hour)
	e.m.schedule(e.ctx)
	e.m.wg.Wait()
	e.bmc.mu.Lock()
	bmcCalls = len(e.bmc.targets)
	e.bmc.mu.Unlock()
	if len(e.ssh.calls()) != 1 || bmcCalls != 1 {
		t.Fatalf("after the confirmation: %d SSH, %d BMC", len(e.ssh.calls()), bmcCalls)
	}
}

// TestBMC resolves a BMC behind a jump host, and records an auto run under what answered.
func TestBMC(t *testing.T) {
	e := newEnv(t)
	e.bmc.source = "ipmi"
	b := e.cred("bmc", "bmc", "admin", "none", vault.Secret{Secret: "bmcpw"})
	jc := e.cred("jump", "ssh_password", "j", "none", vault.Secret{Secret: "jpw"})
	var path int64
	e.write(func(tx *sql.Tx) (err error) {
		path, err = e.s.CreateAccessPath(e.ctx, tx, &model.AccessPathInput{Name: "p", Hops: []model.Hop{{Host: "jump.example", CredentialID: jc}}})
		return
	})
	dev := e.device("node", func(d *model.DeviceInput) {
		d.BMCAddress = ptr("192.0.2.200")
		d.BMCProtocol = "auto"
		d.BMCAccessPathID = &path
	})
	e.give(dev, "bmc", b)
	j := e.collect([]int64{dev}, "bmc")
	if j.Failed != 0 {
		t.Fatalf("job %+v", j)
	}
	e.bmc.mu.Lock()
	tg := e.bmc.targets[0]
	e.bmc.mu.Unlock()
	if tg.Address != "192.0.2.200" || tg.Protocol != "auto" || tg.TLS != "pin" || tg.Username != "admin" || tg.Password != "bmcpw" ||
		tg.Dial == nil || tg.Pins == nil {
		t.Fatalf("target %+v", tg)
	}
	e.ssh.mu.Lock()
	hops := e.ssh.dialHops
	e.ssh.mu.Unlock()
	if len(hops) != 1 || hops[0][0].Address != "jump.example" || hops[0][0].Auth.Password != "jpw" {
		t.Fatalf("dial hops %+v", hops)
	}
	if r := e.runs(dev); len(r) != 1 || r[0].Source != "ipmi" || *r[0].Outcome != OutcomeOK {
		t.Fatalf("runs %+v", r)
	}
	// A BMC credential of the wrong kind is named.
	ssh := e.cred("sshcred", "ssh_password", "ops", "none", vault.Secret{Secret: "pw"})
	e.misgive(dev, "bmc", ssh)
	e.collect([]int64{dev}, "bmc")
	if r := e.runs(dev)[0]; r.ErrorClass != NotConfigured || !strings.Contains(r.ErrorDetail, "not bmc") || r.Source != "redfish" {
		t.Fatalf("run %+v", r)
	}
}

// TestCollectNowArgs refuses what it cannot do.
func TestCollectNowArgs(t *testing.T) {
	e := newEnv(t)
	if _, err := e.m.CollectNow(e.ctx, []int64{1}, []string{"telnet"}, nil, "t"); err == nil {
		t.Fatal("an unknown source was taken")
	}
	if _, err := e.m.CollectNow(e.ctx, nil, nil, nil, "t"); err == nil {
		t.Fatal("no devices was taken")
	}
	// A device that does not exist refuses the others too, and no job is made.
	dev := e.device("node", nil)
	if _, err := e.m.CollectNow(e.ctx, []int64{dev, 999}, nil, nil, "t"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a device that does not exist: %v", err)
	}
	if js, err := e.s.ListJobs(e.ctx, e.s.Read(), 0, 10); err != nil || len(js) != 0 {
		t.Fatalf("jobs %+v, %v", js, err)
	}
	// One deleted while its job waits fails its step without a run.
	if out := e.m.collectOne(e.ctx, 999, SourceSSH, Full, nil, true, true); out != OutcomeFailed {
		t.Fatalf("a deleted device: %s", out)
	}
}

// TestStartStop runs the schedule in the background and stops it.
func TestStartStop(t *testing.T) {
	e := newEnv(t)
	e.m.tick = 20 * time.Millisecond
	c := e.cred("ops", "ssh_password", "ops", "none", vault.Secret{Secret: "pw"})
	dev := e.device("node", func(d *model.DeviceInput) { d.HostIP = ptr("192.0.2.10") })
	e.give(dev, "ssh", c)
	e.m.Start(e.ctx)
	deadline := time.Now().Add(5 * time.Second)
	for len(e.runs(dev)) == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	e.m.Stop()
	if r := e.runs(dev); len(r) != 1 || r[0].FinishedAt == nil {
		t.Fatalf("runs %+v", r)
	}
}
