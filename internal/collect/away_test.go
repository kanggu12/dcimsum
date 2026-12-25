package collect

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// gates are gateways whose connections a test turns on and off.
type gates struct {
	mu      sync.Mutex
	linked  bool
	back    time.Time
	away    time.Duration
	filling map[Side]bool
	did     []Side
	// lost says of a reading that is made that the gateway was lost during it.
	lost bool
	// since is since when connections go through the program that they go through.
	since time.Time
}

func (g *gates) Since(int64) time.Time { g.mu.Lock(); defer g.mu.Unlock(); return g.since }

func (g *gates) Gateway(id int64, name string) *Gateway {
	return &Gateway{ID: id, Name: name, Watch: func() func() bool {
		return func() bool { g.mu.Lock(); defer g.mu.Unlock(); return g.lost || !g.linked }
	}}
}

func (g *gates) Linked(int64) (bool, time.Time, time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.linked, g.back, g.away
}

func (g *gates) Filling(_ int64, s Side) bool { g.mu.Lock(); defer g.mu.Unlock(); return g.filling[s] }
func (g *gates) Did(_ int64, s Side)          { g.mu.Lock(); defer g.mu.Unlock(); g.did = append(g.did, s) }
func (g *gates) set(f func(g *gates))         { g.mu.Lock(); defer g.mu.Unlock(); f(g) }

// behind makes a gateway with an access path that begins at it, and hops behind that.
func (e *env) behind(name string, hops ...model.Hop) (gateway, path int64) {
	e.t.Helper()
	e.write(func(tx *sql.Tx) (err error) {
		if gateway, err = e.s.CreateGateway(e.ctx, tx, &model.GatewayInput{Name: name}); err != nil {
			return err
		}
		if hops == nil {
			hops = []model.Hop{}
		}
		path, err = e.s.CreateAccessPath(e.ctx, tx, &model.AccessPathInput{Name: "by " + name, GatewayID: &gateway, Hops: hops})
		return err
	})
	return gateway, path
}

// farEnv is an environment with a gateway, a server and a PDU behind it, and a switch that is reached straight.
func farEnv(t *testing.T) (e *env, f *fakeSNMP, g *gates, gateway, server, pdu, near int64) {
	e, f = snmpEnv(t)
	g = &gates{linked: true, filling: map[Side]bool{}}
	e.m.SetGateways(g)
	gateway, path := e.behind("Busan")
	ssh := e.cred("ops", "ssh_password", "ops", "none", vault.Secret{Secret: "ssh-secret"})
	bmc := e.cred("bmc", "bmc", "admin", "none", vault.Secret{Secret: "bmc-secret"})
	snmp := e.cred("pdus", "snmp_v2c", "", "none", vault.Secret{Secret: "the-community"})
	server = e.device("far-1", func(d *model.DeviceInput) {
		d.HostIP, d.BMCAddress, d.BMCProtocol, d.AccessPathID, d.BMCAccessPathID = ptr("10.20.0.4"), ptr("10.20.1.4"), "auto", &path, &path
	})
	pdu = e.device("far-pdu", func(d *model.DeviceInput) {
		d.Kind, d.SNMPEnabled, d.SNMPAddress, d.AccessPathID = "pdu", true, ptr("10.20.2.4"), &path
	})
	near = e.device("near-switch", onSNMP)
	e.give(server, "ssh", ssh)
	e.give(server, "bmc", bmc)
	e.give(pdu, "snmp", snmp)
	e.give(near, "snmp", snmp)
	return e, f, g, gateway, server, pdu, near
}

func (e *env) tick() {
	e.m.schedule(e.ctx)
	e.m.wg.Wait()
}

func (e *env) issues(dev int64) []string {
	e.t.Helper()
	list, _, err := e.s.ListIssues(e.ctx, e.s.Read(), store.IssueFilter{DeviceID: dev, Limit: 100})
	if err != nil {
		e.t.Fatal(err)
	}
	var out []string
	for _, i := range list {
		out = append(out, i.Code)
	}
	return out
}

// While a gateway is away nothing behind it is read, and nothing is said of it: neither a run nor a fault.
func TestQuietWhileAway(t *testing.T) {
	e, f, g, _, server, pdu, near := farEnv(t)
	now := time.Now()
	e.m.now = func() time.Time { return now }
	g.set(func(g *gates) { g.linked = false })
	e.tick()
	if c := f.calls(); len(c) != 1 || c[0].DeviceID != near || len(e.ssh.calls()) != 0 || len(e.bmc.targets) != 0 {
		t.Fatalf("read while the gateway is away: %+v, %d over SSH, %d BMCs", c, len(e.ssh.calls()), len(e.bmc.targets))
	}
	if len(e.runs(server)) != 0 || len(e.runs(pdu)) != 0 {
		t.Errorf("runs of what was not read: %+v", e.runs(server))
	}
	g.set(func(g *gates) { g.linked = true })
	e.tick()
	if len(f.calls()) != 2 || len(e.ssh.calls()) != 1 || len(e.bmc.targets) != 1 {
		t.Fatalf("not read once the gateway is there: %d %d %d", len(f.calls()), len(e.ssh.calls()), len(e.bmc.targets))
	}
	if to := e.ssh.calls()[0]; to.Gateway == nil || to.Gateway.Name != "Busan" || len(to.Hops) != 0 {
		t.Errorf("%+v", to)
	}
	if to := e.bmc.targets[0]; to.Gateway == nil {
		t.Errorf("%+v", to)
	}
	slices.SortFunc(g.did, func(a, b Side) int { return int(a.Device - b.Device) })
	if len(g.did) != 3 {
		t.Errorf("the gateway was told of %v", g.did)
	}

	// The gateway is lost under readings that go on: they say nothing of the devices, and are due again.
	before := e.device2(server)
	runs := len(e.runs(server)) + len(e.runs(pdu))
	now = now.Add(7 * time.Hour)
	g.set(func(g *gates) { g.lost = true })
	broke := &Error{Class: Timeout, Detail: "no answer"}
	e.ssh.fn = func(context.Context, SSHTarget) (*Result, error) { return nil, broke }
	e.bmc.fn = func(BMCTarget, Scope) (*Result, error) { return nil, broke }
	f.fn = func(t SNMPTarget) (*Result, error) {
		if t.DeviceID == near {
			return &Result{Facts: map[string]any{"snmp.location": "Row A"}}, nil
		}
		return nil, broke
	}
	e.tick()
	if n := len(e.runs(server)) + len(e.runs(pdu)); n != runs {
		t.Errorf("%d runs, not %d", n, runs)
	}
	if after := e.device2(server); after.Health != before.Health || after.Observed.LastSSH != before.Observed.LastSSH || after.Observed.LastBMC != before.Observed.LastBMC {
		t.Errorf("%+v and then %+v", before.Observed, after.Observed)
	}
	if len(e.issues(server)) != 0 || len(e.issues(pdu)) != 0 {
		t.Errorf("faults: %v %v", e.issues(server), e.issues(pdu))
	}
	calls := len(e.ssh.calls())
	g.set(func(g *gates) { g.lost = false })
	e.ssh.fn, e.bmc.fn, f.fn = nil, nil, nil
	e.tick()
	if len(e.ssh.calls()) != calls+1 {
		t.Error("the reading that broke off is not made again")
	}

	// The same failures with the gateway there are the devices' own.
	now = now.Add(7 * time.Hour)
	e.ssh.fn = func(context.Context, SSHTarget) (*Result, error) { return nil, broke }
	e.tick()
	if r := e.runs(server); !slices.ContainsFunc(r, func(r model.Run) bool { return r.ErrorClass == Timeout }) {
		t.Errorf("%+v", r)
	}
}

func (e *env) device2(id int64) *model.Device {
	e.t.Helper()
	d, err := e.s.GetDevice(e.ctx, e.s.Read(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	return d
}

// Whoever asks for a reading while the gateway is away is told so, and that is no fault of the device.
func TestAskedWhileAway(t *testing.T) {
	e, f, g, _, server, pdu, _ := farEnv(t)
	e.collect([]int64{server, pdu})
	before := e.device2(server)
	g.set(func(g *gates) { g.linked = false })
	away := &Error{Class: GatewayOffline, Detail: "the gateway Busan is not connected"}
	e.ssh.fn = func(context.Context, SSHTarget) (*Result, error) { return nil, away }
	e.bmc.fn = func(BMCTarget, Scope) (*Result, error) { return nil, away }
	f.fn = func(SNMPTarget) (*Result, error) { return nil, away }
	e.collect([]int64{server, pdu})
	for _, dev := range []int64{server, pdu} {
		if r := e.runs(dev)[0]; r.ErrorClass != GatewayOffline || *r.Outcome != OutcomeFailed {
			t.Errorf("%+v", r)
		}
		if n := e.issues(dev); len(n) != 0 {
			t.Errorf("faults %v", n)
		}
	}
	after := e.device2(server)
	if after.Health != before.Health || after.Observed.LastSSH != before.Observed.LastSSH || after.Observed.LastSSHAt == nil || *after.Observed.LastSSHAt != *before.Observed.LastSSHAt || after.Observed.LastSSHError != "" {
		t.Errorf("%+v and then %+v", before.Observed, after.Observed)
	}
	// And the schedule goes on as soon as the gateway is there.
	g.set(func(g *gates) { g.linked = true })
	e.ssh.fn, e.bmc.fn, f.fn = nil, nil, nil
	calls := len(e.ssh.calls())
	now := time.Now().Add(10 * time.Minute)
	e.m.now = func() time.Time { return now }
	e.tick()
	if len(e.ssh.calls()) != calls+1 {
		t.Error("the schedule leaves it alone")
	}
}

// What a gateway read while it was away is stored before anything is read anew, and then the devices have their turns
// over some minutes, those of a gateway that was gone for a moment at once.
func TestTurnsAfterAway(t *testing.T) {
	e, f := snmpEnv(t)
	now := time.Now()
	e.m.now = func() time.Time { return now }
	g := &gates{linked: true, back: now, away: time.Hour, filling: map[Side]bool{}}
	e.m.SetGateways(g)
	_, path := e.behind("Busan")
	c := e.cred("pdus", "snmp_v2c", "", "none", vault.Secret{Secret: "the-community"})
	var devs []int64
	for i := range 40 {
		id := e.device("far-"+itoa(int64(i)), func(d *model.DeviceInput) {
			d.Kind, d.SNMPEnabled, d.SNMPAddress, d.AccessPathID = "pdu", true, ptr("10.20.2."+string(rune('1'+i%9))), &path
		})
		e.give(id, "snmp", c)
		devs = append(devs, id)
	}
	held := Side{devs[0], SourceSNMP}
	g.filling[held] = true
	e.tick()
	at := len(f.calls())
	if at > 12 {
		t.Errorf("%d of 40 at once", at)
	}
	read := func(scope Scope) map[int64]bool {
		seen := map[int64]bool{}
		for _, c := range f.calls() {
			if c.Scope <= scope {
				seen[c.DeviceID] = true
			}
		}
		return seen
	}
	now = now.Add(150 * time.Second)
	e.tick()
	if n := len(read(Status)); n < 12 || n > 32 {
		t.Errorf("%d of 40 after half of the time of the short readings", n)
	}
	now = now.Add(150 * time.Second)
	e.tick()
	if n, full := len(read(Status)), len(read(Full)); n != 39 || full < 8 || full > 34 {
		t.Errorf("%d of 40 after all of it, and %d in full", n, full)
	}
	now = now.Add(5 * time.Minute)
	e.tick()
	if seen := read(Full); len(seen) != 39 || seen[devs[0]] {
		t.Errorf("%d of 40 in full after all of it, the one that is still being filled among them: %v", len(seen), seen[devs[0]])
	}
	g.set(func(g *gates) { g.filling = map[Side]bool{} })
	e.tick()
	if c := f.calls(); c[len(c)-1].DeviceID != devs[0] {
		t.Error("the last one is not read")
	}

	// A gateway that was started again has missed little.
	n := len(f.calls())
	now = now.Add(7 * time.Hour)
	g.set(func(g *gates) { g.back, g.away = now, 20*time.Second })
	e.tick()
	if got := len(f.calls()) - n; got != 40 {
		t.Errorf("%d of 40 after a moment", got)
	}
}

// What a gateway is given to go on with: SNMP and IPMI in any case, SSH and Redfish when that is turned on for it, and
// with those the keys that are trusted on the way there and no others.
func TestPlanFor(t *testing.T) {
	e, _, _, gateway, server, pdu, near := farEnv(t)
	jump := e.cred("jump", "ssh_password", "jump", "none", vault.Secret{Secret: "jump-secret"})
	other, _ := e.behind("Seoul")
	var path int64
	e.write(func(tx *sql.Tx) (err error) {
		path, err = e.s.CreateAccessPath(e.ctx, tx, &model.AccessPathInput{Name: "inner", GatewayID: &gateway, Hops: []model.Hop{{Host: "10.20.0.1", CredentialID: jump}}})
		return err
	})
	ops, admin := e.creds(server)
	inner := e.device("inner-1", func(d *model.DeviceInput) {
		d.HostIP, d.BMCAddress, d.BMCProtocol, d.AccessPathID, d.BMCAccessPathID = ptr("10.99.0.4"), ptr("10.99.1.4"), "redfish", &path, &path
	})
	e.give(inner, "ssh", ops)
	e.give(inner, "bmc", admin)
	key := []byte("the key of a host")
	far := model.Chain(gateway, nil)
	e.write(func(tx *sql.Tx) error {
		return errors.Join(
			e.s.TrustHostKey(e.ctx, tx, far, "10.20.0.4", 22, "ssh-ed25519", "SHA256:one", key),
			e.s.TrustHostKey(e.ctx, tx, far+">10.20.0.1:22", "10.99.0.4", 22, "ssh-ed25519", "SHA256:two", key),
			e.s.TrustHostKey(e.ctx, tx, far, "10.20.0.1", 22, "ssh-ed25519", "SHA256:three", key),
			// The same addresses on other ways.
			e.s.TrustHostKey(e.ctx, tx, "", "10.20.0.4", 22, "ssh-ed25519", "SHA256:four", key),
			e.s.TrustHostKey(e.ctx, tx, model.Chain(other, nil), "10.20.0.4", 22, "ssh-ed25519", "SHA256:five", key),
			e.s.TrustTLSPin(e.ctx, tx, far, "10.20.1.4", 443, "aa", "bmc"),
			e.s.TrustTLSPin(e.ctx, tx, "", "10.20.1.4", 443, "bb", "bmc"))
	})
	sides := func(p *KeepPlan) (out []Side) {
		for _, i := range p.Items {
			out = append(out, i.Side)
		}
		return out
	}
	plan, err := e.m.PlanFor(e.ctx, gateway, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := sides(plan); !slices.Equal(got, []Side{{pdu, SourceSNMP}}) || len(plan.Keys) != 0 || len(plan.Pins) != 0 {
		t.Fatalf("%v, %d keys, %d pins", got, len(plan.Keys), len(plan.Pins))
	}
	if it := plan.Items[0]; it.SNMP.Community != "the-community" || it.SNMP.Address != "10.20.2.4" || it.SNMP.Scope != Status || it.EverySec != 60*DefaultSNMPStatusInterval {
		t.Errorf("%+v %+v", it, it.SNMP)
	}
	// Its BMC answered over IPMI the last time.
	e.bmc.source = "ipmi"
	e.collect([]int64{server}, "bmc")
	if plan, err = e.m.PlanFor(e.ctx, gateway, false); err != nil {
		t.Fatal(err)
	}
	if got := sides(plan); !slices.Equal(got, []Side{{server, SourceBMC}, {pdu, SourceSNMP}}) || !plan.Items[0].OverIPMI || plan.Items[0].BMC.Password != "bmc-secret" {
		t.Fatalf("%v", got)
	}
	// With SSH and Redfish.
	if plan, err = e.m.PlanFor(e.ctx, gateway, true); err != nil {
		t.Fatal(err)
	}
	if got := sides(plan); len(got) != 5 || !slices.Contains(got, Side{inner, SourceBMC}) || !slices.Contains(got, Side{inner, SourceSSH}) || slices.Contains(got, Side{near, SourceSNMP}) {
		t.Fatalf("%v", got)
	}
	var vias []string
	for _, k := range plan.Keys {
		if !bytes.Equal(k.Key, key) {
			t.Errorf("another key: %+v", k)
		}
		vias = append(vias, k.Via)
	}
	if slices.Sort(vias); !slices.Equal(vias, []string{far, far, far + ">10.20.0.1:22"}) {
		t.Errorf("keys of %q", vias)
	}
	if len(plan.Pins) != 1 || plan.Pins[0].Fingerprint != "aa" {
		t.Errorf("%+v", plan.Pins)
	}
	i := slices.IndexFunc(plan.Items, func(i KeepItem) bool { return i.Side == Side{inner, SourceSSH} })
	if it := plan.Items[i]; it.SSH.Auth.Password != "ssh-secret" || len(it.SSH.Hops) != 1 || it.SSH.Hops[0].Auth.Password != "jump-secret" || it.SSH.Scope != Status {
		t.Errorf("%+v", it.SSH)
	}
	// What people wrote for devices that no maker's list fits is in it once, and each device knows which it is read by.
	second := e.device("pdu-2", func(d *model.DeviceInput) {
		onSNMP(d)
		d.Kind, d.HostIP, d.AccessPathID = "pdu", ptr("10.20.2.5"), &path
	})
	first, err := e.s.GetDevice(e.ctx, e.s.Read(), pdu)
	if err != nil {
		t.Fatal(err)
	}
	e.write(func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE devices SET access_path_id = ? WHERE id = ?", first.AccessPathID, second)
		return err
	})
	e.give(second, "snmp", e.cred("more pdus", "snmp_v2c", "", "none", vault.Secret{Secret: "the-community"}))
	entries := []model.SNMPEntry{{Fact: "pdu.power_watts", OID: "1.3.6.1.4.1.32473.1.0"}}
	e.write(func(tx *sql.Tx) error {
		_, err := e.s.CreateSNMPDefinition(e.ctx, tx, &model.SNMPDefinitionInput{Name: "Example PDU", ObjectID: "1.3.6.1.4.1.32473", Entries: entries})
		return err
	})
	if plan, err = e.m.PlanFor(e.ctx, gateway, false); err != nil {
		t.Fatal(err)
	}
	read := 0
	for _, it := range plan.Items {
		if it.SNMP == nil {
			continue
		}
		read++
		if d := plan.DefinitionsOf(&it); it.SNMP.Definitions != nil || len(d) != 1 || !slices.EqualFunc(d[0].Entries, entries, func(a, b model.SNMPEntry) bool { return a.Fact == b.Fact && a.OID == b.OID }) {
			t.Errorf("%+v %+v", it, d)
		}
	}
	if read != 2 || len(plan.Definitions) != 1 {
		t.Errorf("%d devices, %d definitions", read, len(plan.Definitions))
	}
	// Another gateway goes on with none of them, and one with the schedule off with nothing.
	if plan, err = e.m.PlanFor(e.ctx, other, true); err != nil || len(plan.Items) != 0 {
		t.Errorf("%v %v", sides(plan), err)
	}
	e.set[SettingEnabled] = 0
	if plan, err = e.m.PlanFor(e.ctx, gateway, true); err != nil || len(plan.Items) != 0 {
		t.Errorf("%v %v", sides(plan), err)
	}
	delete(e.set, SettingEnabled)
	// A sign-in that was refused is not tried on where nobody sees it.
	e.ssh.fn = func(context.Context, SSHTarget) (*Result, error) { return nil, Errorf(AuthFailed, "refused") }
	e.collect([]int64{server}, "ssh")
	if plan, err = e.m.PlanFor(e.ctx, gateway, true); err != nil || slices.Contains(sides(plan), Side{server, SourceSSH}) {
		t.Errorf("%v %v", sides(plan), err)
	}
}

// creds are the SSH and the BMC credential of a device.
func (e *env) creds(dev int64) (ssh, bmc int64) {
	e.t.Helper()
	c, err := e.s.ResolveCredentials(e.ctx, e.s.Read(), dev)
	if err != nil {
		e.t.Fatal(err)
	}
	return c["ssh"].CredentialID, c["bmc"].CredentialID
}

// late are readings of a PDU of the last minutes, one each minute, the first with number n.
func late(n int64, side Side, minutes int, watts func(i int) float64) []Kept {
	from := time.Now().Add(-time.Duration(minutes) * time.Minute)
	var out []Kept
	for i := range minutes {
		out = append(out, Kept{N: n + int64(i), Side: side, Run: "snmp", From: from.Add(time.Duration(i) * time.Minute).UnixMilli(), TookMS: 40,
			Result: &Result{Facts: map[string]any{"pdu.power_watts": watts(i)}, Missing: map[string]string{}}})
	}
	return out
}

// Readings of the time a gateway was cut off are in the graphs at their times, once, and only of a device that is behind
// it.
func TestTakeKept(t *testing.T) {
	e, _, _, gateway, _, pdu, near := farEnv(t)
	side := Side{pdu, SourceSNMP}
	list := late(5, side, 10, func(i int) float64 { return 1000 + float64(i) })
	for range 2 {
		// The second time as after a connection that broke before the gateway was told.
		if err := e.m.TakeKept(e.ctx, gateway, "0123456789abcdef", side, list, true); err != nil {
			t.Fatal(err)
		}
	}
	runs := e.runs(pdu)
	if len(runs) != 10 {
		t.Fatalf("%d runs", len(runs))
	}
	for i, r := range runs {
		k := list[len(list)-1-i]
		if int64(r.StartedAt) != k.From || r.FinishedAt == nil || int64(*r.FinishedAt) != k.From+40 || *r.Outcome != OutcomeOK || r.Source != "snmp" || r.Scope != "status" {
			t.Errorf("run %d: %+v", i, r)
		}
	}
	g, err := e.s.DeviceGraph(e.ctx, e.s.Read(), pdu, model.Millis(list[0].From), model.Now(), 60_000, []string{"power.draw"})
	if err != nil || len(g.Lines) != 1 {
		t.Fatalf("%+v %v", g, err)
	}
	var drawn []float64
	for _, v := range g.Lines[0].Avg {
		if v != nil {
			drawn = append(drawn, *v)
		}
	}
	if len(drawn) != 10 || drawn[0] != 1000 || drawn[9] != 1009 {
		t.Errorf("the graph has %v", drawn)
	}
	if d := e.device2(pdu); d.Observed.LastSNMP != OutcomeOK || d.Observed.LastSNMPAt == nil || int64(*d.Observed.LastSNMPAt) != list[9].From+40 {
		t.Errorf("%+v", d.Observed)
	}
	// Of a device that is not behind it nobody takes a word from it.
	if err := e.m.TakeKept(e.ctx, gateway, "0123456789abcdef", Side{near, SourceSNMP}, late(20, Side{near, SourceSNMP}, 3, func(int) float64 { return 1 }), true); err != nil {
		t.Fatal(err)
	}
	if err := e.m.TakeKept(e.ctx, gateway, "0123456789abcdef", Side{9999, SourceSNMP}, late(30, Side{9999, SourceSNMP}, 3, func(int) float64 { return 1 }), true); err != nil {
		t.Fatal(err)
	}
	if len(e.runs(near)) != 0 {
		t.Error("a device that is not behind the gateway was written to")
	}
	seoul, _ := e.behind("Seoul")
	if err := e.m.TakeKept(e.ctx, seoul, "fedcba9876543210", side, late(1, side, 3, func(int) float64 { return 1 }), true); err != nil {
		t.Fatal(err)
	}
	if n := len(e.runs(pdu)); n != 10 {
		t.Errorf("a gateway wrote to a device behind another one: %d runs", n)
	}
	// Nor of a way of reading that is another's.
	odd := late(40, side, 1, func(int) float64 { return 1 })
	odd[0].Run = "ssh"
	if err := e.m.TakeKept(e.ctx, gateway, "0123456789abcdef", side, odd, true); err != nil || len(e.runs(pdu)) != 10 {
		t.Errorf("a reading over SSH is taken for one over SNMP: %d runs, %v", len(e.runs(pdu)), err)
	}
	// The schedule goes on from the last of them.
	now := time.Now()
	e.m.now = func() time.Time { return now }
	if e.m.due(runKey{pdu, SourceSNMP}, e.device2(pdu).Observed.LastSNMPAt, 5*time.Minute, now) {
		t.Error("it is due though it was read a minute ago")
	}
}

// Refused sign-ins of that time count as those from here do, and pause the credential.
func TestTakeKeptRefused(t *testing.T) {
	e, f, _, gateway, _, pdu, _ := farEnv(t)
	side := Side{pdu, SourceSNMP}
	list := late(1, side, AuthStrikes, func(int) float64 { return 1 })
	for i := range list {
		list[i].Result, list[i].Class, list[i].Detail = nil, AuthFailed, "the device refused the community"
	}
	if err := e.m.TakeKept(e.ctx, gateway, "0123456789abcdef", side, list, true); err != nil {
		t.Fatal(err)
	}
	if r := e.runs(pdu); len(r) != AuthStrikes || r[0].ErrorClass != AuthFailed || *r[0].Outcome != OutcomeFailed {
		t.Errorf("%+v", r)
	}
	now := time.Now().Add(7 * time.Hour)
	e.m.now = func() time.Time { return now }
	e.tick()
	for _, c := range f.calls() {
		if c.DeviceID == pdu {
			t.Error("the refused credential is tried on")
		}
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// The serial port of a machine behind a gateway is opened over IPMI, whose UDP the gateway passes on, and over SSH where
// there is a jump host behind that.
func TestSerialWayBehindAGateway(t *testing.T) {
	e, _, _, gateway, server, _, _ := farEnv(t)
	if d := e.device2(server); d.BMCBehindHosts || SerialWay(d, "") != SerialIPMI {
		t.Errorf("behind a gateway alone it is %s", SerialWay(d, ""))
	}
	jump := e.cred("jump", "ssh_password", "jump", "none", vault.Secret{Secret: "jump-secret"})
	var path int64
	e.write(func(tx *sql.Tx) (err error) {
		path, err = e.s.CreateAccessPath(e.ctx, tx, &model.AccessPathInput{Name: "inner", GatewayID: &gateway, Hops: []model.Hop{{Host: "10.20.0.1", CredentialID: jump}}})
		return err
	})
	inner := e.device("inner-1", func(d *model.DeviceInput) {
		d.BMCAddress, d.BMCProtocol, d.BMCAccessPathID = ptr("10.99.1.4"), "auto", &path
	})
	if d := e.device2(inner); !d.BMCBehindHosts || SerialWay(d, "") != SerialSSH {
		t.Errorf("behind a jump host it is %s", SerialWay(d, ""))
	}
}

// Whoever tries the connection while the gateway goes away hears of the gateway, and not that the device does not answer;
// and how long it took is told.
func TestKnockWhileLost(t *testing.T) {
	e, f, g, _, _, pdu, _ := farEnv(t)
	f.knock = &Error{Class: Timeout, Detail: "no answer"}
	state := func() ConnCheck {
		t.Helper()
		c, err := e.m.Knock(e.ctx, pdu)
		if err != nil || len(c) != 1 {
			t.Fatal(c, err)
		}
		return c[0]
	}
	if c := state(); c.State != KnockNoAnswer || c.Gateway != "Busan" {
		t.Errorf("%+v", c)
	}
	g.set(func(g *gates) { g.lost = true })
	if c := state(); c.State != KnockGatewayOffline || !strings.Contains(c.Detail, "Busan") {
		t.Errorf("%+v", c)
	}
	f.knock, f.takes = nil, 30*time.Millisecond
	if c := state(); c.State != KnockOpen || c.TookMS < 30 {
		t.Errorf("%+v", c)
	}
}

// A device that the gateway went on reading has missed nothing: it is read at its own time again, and the graph has no gap
// after the cut either.
func TestNoGapAfterAway(t *testing.T) {
	e, f, g, gateway, _, first, _ := farEnv(t)
	now := time.Now()
	e.m.now = func() time.Time { return now }
	e.set[SettingSNMPStatusInterval] = 1
	// One whose turn among those that were not read is a late one.
	like, pdu := e.device2(first), first
	c, _ := e.s.ResolveCredentials(e.ctx, e.s.Read(), first)
	for i := 0; (Side{pdu, SourceSNMP}).Turn(5*time.Minute) < 4*time.Minute; i++ {
		pdu = e.device("late-"+itoa(int64(i)), func(d *model.DeviceInput) {
			d.Kind, d.SNMPEnabled, d.SNMPAddress, d.AccessPathID = "pdu", true, ptr("10.20.2.4"), like.AccessPathID
		})
		e.give(pdu, "snmp", c["snmp"].CredentialID)
	}
	side := Side{pdu, SourceSNMP}
	g.set(func(g *gates) { g.back, g.away = now, 10*time.Minute })
	if err := e.m.TakeKept(e.ctx, gateway, "0123456789abcdef", side, late(1, side, 10, func(int) float64 { return 1000 }), true); err != nil {
		t.Fatal(err)
	}
	read := func() (n int) {
		for _, c := range f.calls() {
			if c.DeviceID == pdu && c.Scope == Status {
				n++
			}
		}
		return n
	}
	for range 3 {
		n := read()
		now = now.Add(time.Minute)
		e.tick()
		if read() != n+1 {
			t.Errorf("not read in the minute that ends %s after the gateway is back", now.Sub(g.back))
		}
	}
	// One that was not read meanwhile waits for its turn, and no longer than it would at any time.
	e.sql("DELETE FROM runs")
	e.m.mu.Lock()
	delete(e.m.started, runKey{pdu, SourceSNMP})
	e.m.mu.Unlock()
	g.set(func(g *gates) { g.back = now })
	n := read()
	now = now.Add(time.Minute)
	e.tick()
	if read() != n+1 {
		t.Error("one that is read every minute waits longer than that for its turn")
	}
}

// Whoever has the token of a gateway may send anything: what is no reading is refused or stored as far as it goes, and
// the server goes on.
func TestTakeKeptOfAnything(t *testing.T) {
	e, _, _, gateway, server, pdu, _ := farEnv(t)
	now := time.Now().UnixMilli()
	side := Side{pdu, SourceSNMP}
	stored := 0
	for i, k := range []Kept{
		{Run: "snmp"},
		{Run: "snmp", Result: &Result{}},
		{Run: "", Result: &Result{}},
		{Run: "nonsense", Class: "nonsense"},
		{Run: "snmp", Class: "nonsense", Detail: strings.Repeat("x", 1<<20)},
		{Run: "snmp", TookMS: -5, Class: Timeout},
		{Run: "snmp", TookMS: 1 << 62, Class: Timeout},
		{Run: "snmp", From: -1 << 62, Class: Timeout},
		{Run: "snmp", From: 1 << 62, Class: Timeout},
		{Run: "snmp", Hop: 1 << 30, Class: AuthFailed},
		{Run: "snmp", Result: &Result{Facts: map[string]any{"pdu.power_watts": "a lot", "env.sensors": 7, "pdu.loads": []any{nil, 1, "x", map[string]any{"name": 3}}, "net.interfaces": map[string]any{"a": nil}, "no.such.fact": []any{}}}},
	} {
		k.N, k.Side = int64(i+1), side
		if k.From == 0 {
			k.From = now
		}
		if err := e.m.TakeKept(e.ctx, gateway, "0123456789abcdef", side, []Kept{k}, true); err == nil {
			stored++
		}
	}
	if stored < 4 {
		t.Errorf("%d of them are stored", stored)
	}
	// One of long ago would have every hour since added up again.
	old := Kept{N: 100, Side: side, Run: "snmp", From: time.Now().Add(-90 * 24 * time.Hour).UnixMilli(), Result: &Result{Facts: map[string]any{"pdu.power_watts": 5.0}}}
	if err := e.m.TakeKept(e.ctx, gateway, "0123456789abcdef", side, []Kept{old}, true); err != nil {
		t.Error(err)
	}
	if g, err := e.s.DeviceGraph(e.ctx, e.s.Read(), pdu, model.Millis(old.From)-1000, model.Millis(old.From)+3600_000, 60_000, nil); err != nil || len(g.Lines) != 0 {
		t.Errorf("%+v %v", g.Lines, err)
	}
	// None is of a time to come.
	for _, r := range e.runs(pdu) {
		if r.FinishedAt == nil || r.FinishedAt.Time().After(time.Now().Add(time.Second)) || r.FinishedAt.Time().Before(time.Now().Add(-48*time.Hour)) {
			t.Errorf("a run that ended at %v", r.FinishedAt)
		}
	}
	if d := e.device2(server); d.Health == "critical" {
		t.Errorf("%+v", d.Issues)
	}
}

// Of what a gateway sends the facts that there are of such a device are stored, and no names of its own making, which
// would fill the disk one after the other.
func TestOnlyFactsThatThereAre(t *testing.T) {
	e, _, _, gateway, _, pdu, _ := farEnv(t)
	side := Side{pdu, SourceSNMP}
	res := &Result{Facts: map[string]any{"pdu.power_watts": 5.0, "bmc.power_watts": 7.0}, Missing: map[string]string{"pdu.outlets": "unsupported", "no.such.fact": "error"}, Raw: make([]byte, 9<<20)}
	for i := range 20_000 {
		res.Facts["no.such.fact."+itoa(int64(i))] = i
		res.Addresses = append(res.Addresses, model.ObservedAddress{Interface: "eth" + itoa(int64(i)), Address: "10.0.0.1/8"})
	}
	if err := e.m.TakeKept(e.ctx, gateway, "0123456789abcdef", side, []Kept{{N: 1, Side: side, Run: "snmp", From: time.Now().UnixMilli(), Result: res}}, true); err != nil {
		t.Fatal(err)
	}
	facts, err := e.s.ListFacts(e.ctx, e.s.Read(), pdu)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 1 || facts[0].Key != "pdu.power_watts" {
		t.Errorf("%d facts", len(facts))
	}
	if len(res.Missing) != 1 || len(res.Addresses) > 10_000 || res.Raw != nil {
		t.Errorf("%v missing, %d addresses, %d bytes of raw output", res.Missing, len(res.Addresses), len(res.Raw))
	}
}

// A device that the gateway did not go to is asked again as soon as connections go through another program, or the same one
// was started with other networks, and not only once its next full reading is due; until then it is one fault.
func TestRefusedForAMoment(t *testing.T) {
	e, _, g, _, server, _, _ := farEnv(t)
	now := time.Now()
	e.m.now = func() time.Time { return now }
	g.set(func(g *gates) { g.since = now.Add(-time.Hour) })
	good := func(context.Context, SSHTarget) (*Result, error) {
		return &Result{Facts: map[string]any{"os.name": "x"}}, nil
	}
	// minutes lets time pass, for the store too, until the device was read once more.
	minutes := func(most int) int {
		n := len(e.ssh.calls())
		for i := 1; i <= most; i++ {
			now = now.Add(time.Minute)
			e.tick()
			if len(e.ssh.calls()) > n {
				return i
			}
		}
		return most + 1
	}
	// at has the runs of the store be as of the clock of the test.
	at := func() {
		e.sql("UPDATE runs SET started_at = ?, finished_at = ? WHERE id = (SELECT max(id) FROM (SELECT id FROM runs WHERE device_id = ? AND source = 'ssh') r)", now.UnixMilli(), now.UnixMilli(), server)
	}
	e.ssh.fn = good
	e.tick()
	at()
	e.ssh.fn = func(context.Context, SSHTarget) (*Result, error) {
		return nil, Errorf(GatewayRefused, "the gateway Busan does not go to 10.20.0.4")
	}
	minutes(10)
	at()
	if r := e.runs(server); r[0].ErrorClass != GatewayRefused && r[1].ErrorClass != GatewayRefused {
		t.Fatalf("%+v", r[:2])
	}
	if got := e.issues(server); !slices.Contains(got, "ssh") {
		t.Errorf("nobody is told: %v", got)
	}
	// It stays so while nothing changes, but is looked at now and then all the same.
	e.ssh.fn = good
	if n := minutes(20); n <= 20 {
		t.Errorf("asked again after %d minutes though the gateway is the same", n)
	}
	if n := minutes(15); n > 15 {
		t.Error("not asked for more than half an hour")
	}
	// And once more, with the first program back in between.
	e.ssh.fn = func(context.Context, SSHTarget) (*Result, error) {
		return nil, Errorf(GatewayRefused, "the gateway Busan does not go to 10.20.0.4")
	}
	at()
	minutes(10)
	at()
	e.ssh.fn = good
	g.set(func(g *gates) { g.since = now.Add(time.Second) })
	if n := minutes(10); n > 6 {
		t.Errorf("asked again after %d minutes", n)
	}
}

// No host can have the name that a gateway has in a chain: what is behind both would share its keys.
func TestChainOfAGatewayIsNoHosts(t *testing.T) {
	host, gate := Chain(Path{Hops: []Hop{{Address: "gateway", Port: 3}}}), Chain(Path{Gateway: &Gateway{ID: 3}})
	if host == gate {
		t.Errorf("both are %q", host)
	}
	if got := Chain(Path{Gateway: &Gateway{ID: 3}, Hops: []Hop{{Address: "10.0.0.1"}, {Address: "fd00::1", Port: 2222}}}); got != gate+">10.0.0.1:22>[fd00::1]:2222" {
		t.Error(got)
	}
}

// A device that waited for an admin to confirm how it is reached is read as soon as one did, with a gateway on the way and
// without: its last full reading went well, and the next one is hours away.
func TestReadOnceItIsConfirmed(t *testing.T) {
	e, f, _, _, server, pdu, near := farEnv(t)
	now := time.Now()
	e.m.now = func() time.Time { return now }
	e.ssh.fn = func(context.Context, SSHTarget) (*Result, error) {
		return &Result{Facts: map[string]any{"os.name": "x"}}, nil
	}
	// at has the runs since the last time be as of the clock of the test.
	var seen int64
	at := func() {
		e.sql("UPDATE runs SET started_at = ?, finished_at = ? WHERE id > ?", now.UnixMilli(), now.UnixMilli(), seen)
		if err := e.s.Read().QueryRowContext(e.ctx, "SELECT max(id) FROM runs").Scan(&seen); err != nil {
			t.Fatal(err)
		}
	}
	asked := func() int { return len(e.ssh.calls()) + len(f.calls()) }
	e.tick()
	at()
	e.sql("UPDATE devices SET reach_unconfirmed = 1, reach_changed_by = 'olive' WHERE id IN (?, ?, ?)", server, pdu, near)
	for range 12 {
		now = now.Add(time.Minute)
		e.tick()
		at()
	}
	for _, id := range []int64{server, pdu, near} {
		if r := e.runs(id); r[0].ErrorClass != ReachUnconfirmed {
			t.Fatalf("%d: %+v", id, r[0])
		}
	}
	was := asked()
	e.sql("UPDATE devices SET reach_unconfirmed = 0, reach_changed_by = ''")
	now = now.Add(time.Minute)
	e.tick()
	if got := asked() - was; got != 3 {
		t.Errorf("%d of 3 devices are read at the next look", got)
	}
	// Once, and then as they come round.
	at()
	now = now.Add(time.Minute)
	e.tick()
	if got := asked() - was; got != 3 {
		t.Errorf("%d readings a minute later", got)
	}
}

// A connection that is tried through a gateway names it whatever comes of it: a name is looked up there and not here, and
// what one does next is done there.
func TestKnockNamesTheGateway(t *testing.T) {
	e, f, g, gateway, server, pdu, near := farEnv(t)
	check := func(dev int64, state string) {
		t.Helper()
		all, err := e.m.Knock(e.ctx, dev)
		if err != nil || len(all) == 0 {
			t.Fatal(all, err)
		}
		for _, c := range all {
			if c.State != state || c.Gateway != "Busan" {
				t.Errorf("%+v, want %s", c, state)
			}
		}
	}
	for state, err := range map[string]error{
		KnockOpen: nil, KnockRefused: syscall.ECONNREFUSED, KnockNoAnswer: Errorf(Timeout, "no answer"), KnockNoRoute: Errorf(Protocol, "no route"), KnockNoName: &net.DNSError{Err: "no such host", Name: "pdu.example"},
		KnockGatewayOffline: Errorf(GatewayOffline, "the gateway Busan is not connected"), KnockGatewayRefused: Errorf(GatewayRefused, "the gateway Busan does not go to 10.20.2.4"),
		KnockGatewayItself: Errorf(GatewayItself, "the gateway Busan does not go to 10.20.2.4: it is the gateway itself"),
	} {
		f.knock = err
		check(pdu, state)
	}
	f.knock = nil
	// A server that has no connection to gateways knows which one it is all the same.
	e.m.SetGateways(nil)
	check(server, KnockGatewayOffline)
	check(pdu, KnockGatewayOffline)
	e.m.SetGateways(g)
	if all, err := e.m.Knock(e.ctx, near); err != nil || all[0].Gateway != "" {
		t.Errorf("%+v %v", all, err)
	}
	_ = gateway
}

// A BMC that is read over IPMI goes on being read while the line is cut, also when the last try of it was in vain: what
// did not answer is not known to speak Redfish by that.
func TestPlanAfterAFailure(t *testing.T) {
	e, _, g, gateway, server, _, _ := farEnv(t)
	planned := func(when string) {
		t.Helper()
		p, err := e.m.PlanFor(e.ctx, gateway, false)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(p.Items, func(i KeepItem) bool { return i.Side == Side{server, SourceBMC} && i.OverIPMI }) {
			t.Errorf("%s: the BMC is not read on", when)
		}
	}
	e.bmc.source = "ipmi"
	e.collect([]int64{server}, "bmc")
	planned("read over IPMI")
	// Where neither answers it is the first of the two that is said to have failed.
	e.bmc.source, e.bmc.fn = "redfish", func(BMCTarget, Scope) (*Result, error) { return nil, Errorf(Unreachable, "no answer") }
	e.collect([]int64{server}, "bmc")
	planned("it did not answer once")
	g.set(func(g *gates) { g.linked = false })
	e.bmc.fn = func(BMCTarget, Scope) (*Result, error) {
		return nil, Errorf(GatewayOffline, "the gateway is not connected")
	}
	e.collect([]int64{server}, "bmc")
	g.set(func(g *gates) { g.linked = true })
	planned("somebody asked for it while the gateway was away")
}

// A short reading does not ask a machine what it draws where its BMC says so. That it does not say it is no news, also of
// one that a gateway made while the line was cut.
func TestWattsAfterACut(t *testing.T) {
	e, _, _, gateway, server, _, _ := farEnv(t)
	e.bmc.fn = func(BMCTarget, Scope) (*Result, error) {
		return &Result{Facts: map[string]any{"bmc.power_state": "on", "bmc.power_watts": 310.0}, Missing: map[string]string{}}, nil
	}
	e.ssh.set(func(context.Context, SSHTarget) (*Result, error) {
		return &Result{Facts: map[string]any{"os.hostname": "far-1", "system.power_watts": 300.0}, Missing: map[string]string{}}, nil
	})
	told := func(when string) {
		t.Helper()
		if told, missing, err := e.s.Tells(e.ctx, e.s.Read(), server, "system.power_watts"); err != nil || !told || missing != "" {
			t.Errorf("%s: what the machine draws is there: %v, missing as %q (%v)", when, told, missing, err)
		}
	}
	e.collect([]int64{server})
	told("after a full reading")
	plan, err := e.m.PlanFor(e.ctx, gateway, true)
	if err != nil {
		t.Fatal(err)
	}
	side := Side{server, SourceSSH}
	if i := slices.IndexFunc(plan.Items, func(i KeepItem) bool { return i.Side == side }); i < 0 || !plan.Items[i].SSH.NoWatts {
		t.Fatalf("the gateway asks for what the machine draws: %+v", plan.Items)
	}
	if err := e.m.TakeKept(e.ctx, gateway, "0123456789abcdef", side, []Kept{{N: 1, Side: side, Run: "ssh", From: time.Now().UnixMilli() + 500, TookMS: 1,
		Result: &Result{Facts: map[string]any{"cpu.busy_percent": 5.0}, Missing: map[string]string{"system.power_watts": Unsupported, "gpu.devices": Unsupported}}}}, true); err != nil {
		t.Fatal(err)
	}
	told("after one that a gateway made while the line was cut")
}
