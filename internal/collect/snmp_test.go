package collect

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// fakeSNMP stands in for the SNMP side.
type fakeSNMP struct {
	mu      sync.Mutex
	targets []SNMPTarget
	knocked []SNMPTarget
	fn      func(t SNMPTarget) (*Result, error)
	knock   error
	// takes is how long the device takes over its answer to a knock.
	takes time.Duration
}

func (f *fakeSNMP) Read(_ context.Context, t SNMPTarget) (*Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.targets = append(f.targets, t)
	if f.fn != nil {
		return f.fn(t)
	}
	return &Result{Facts: map[string]any{"snmp.location": "Row A"}, Missing: map[string]string{}, MACs: []model.ObservedMAC{{Port: "Eth1", MAC: "02:00:00:00:00:01"}}}, nil
}

func (f *fakeSNMP) Knock(_ context.Context, t SNMPTarget) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.knocked = append(f.knocked, t)
	time.Sleep(f.takes)
	return f.knock
}

func (f *fakeSNMP) calls() []SNMPTarget {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]SNMPTarget(nil), f.targets...)
}

// snmpEnv is an environment with an SNMP side.
func snmpEnv(t *testing.T) (*env, *fakeSNMP) {
	e, f := newEnv(t), &fakeSNMP{}
	e.m.SetSNMP(f)
	return e, f
}

// path makes an access path of one host.
func (e *env) path(name string, cred int64) int64 {
	e.t.Helper()
	var id int64
	e.write(func(tx *sql.Tx) (err error) {
		id, err = e.s.CreateAccessPath(e.ctx, tx, &model.AccessPathInput{Name: name, Hops: []model.Hop{{Host: "jump.example", CredentialID: cred}}})
		return err
	})
	return id
}

// sql runs a statement.
func (e *env) sql(query string, args ...any) {
	e.t.Helper()
	e.write(func(tx *sql.Tx) error {
		_, err := tx.Exec(query, args...)
		return err
	})
}

// onSNMP turns SNMP on for a device at its host address.
func onSNMP(d *model.DeviceInput) {
	d.Kind, d.HostIP, d.SNMPEnabled = "switch", ptr("192.0.2.10"), true
}

func TestSNMPTargets(t *testing.T) {
	e, f := snmpEnv(t)
	v2 := e.cred("switches", "snmp_v2c", "", "none", vault.Secret{Secret: "the-community"})
	leaf := e.device("leaf", onSNMP)
	e.give(leaf, "snmp", v2)
	// Without a way named, the switch is read over SNMP, and its host address brings no SSH run
	// that could only fail.
	e.collect([]int64{leaf})
	c := f.calls()
	if len(c) != 1 || c[0].Address != "192.0.2.10" || c[0].Port != 161 || c[0].Community != "the-community" || c[0].User != nil || c[0].Scope != Full || c[0].Kind != "switch" {
		t.Fatalf("targets: %+v", c)
	}
	if r := e.runs(leaf); len(r) != 1 || r[0].Source != "snmp" || *r[0].Outcome != OutcomeOK {
		t.Fatalf("runs: %+v", r)
	}
	// Asked for by name, SSH says what it lacks.
	e.collect([]int64{leaf}, "ssh")
	if r := e.runs(leaf)[0]; r.Source != "ssh" || r.ErrorClass != NotConfigured {
		t.Errorf("SSH by name: %+v", r)
	}
	if d, err := e.s.GetDevice(e.ctx, e.s.Read(), leaf); err != nil || d.Health != "ok" {
		t.Errorf("a switch read over SNMP is %s for having no SSH credential: %v", d.Health, err)
	}

	// Version 3 with both passwords, at an address and a port of its own.
	v3 := e.cred("reader", "snmp_v3", "reader", "none", vault.Secret{Secret: "sign", Passphrase: "encrypt"})
	e.sql("UPDATE credentials SET auth_protocol = 'sha256', priv_protocol = 'aes' WHERE id = ?", v3)
	pdu := e.device("pdu", func(d *model.DeviceInput) {
		d.Kind, d.SNMPEnabled, d.SNMPAddress = "pdu", true, ptr("[2001:db8::7]:1161")
	})
	e.give(pdu, "snmp", v3)
	e.collect([]int64{pdu})
	c = f.calls()[1:]
	if len(c) != 1 || c[0].Address != "2001:db8::7" || c[0].Port != 1161 || c[0].Community != "" || c[0].User == nil ||
		*c[0].User != (SNMPUser{Name: "reader", AuthProtocol: "sha256", AuthPassword: "sign", PrivProtocol: "aes", PrivPassword: "encrypt"}) {
		t.Fatalf("version 3: %+v", c)
	}
}

// TestSNMPAlone is which devices with an address for SNMP are read over SSH as well, where a rule gives every device a
// credential for it: a PDU that takes no SSH was a critical fault from its first reading on. One that has a credential of
// its own is, and so is one that was read over SSH before, as it was with the versions that asked them all.
func TestSNMPAlone(t *testing.T) {
	e, f := snmpEnv(t)
	now := time.Now()
	e.m.now = func() time.Time { return now }
	v2 := e.cred("switches", "snmp_v2c", "", "none", vault.Secret{Secret: "the-community"})
	ops := e.cred("ops", "ssh_password", "ops", "none", vault.Secret{Secret: "pw"})
	e.write(func(tx *sql.Tx) error {
		for purpose, id := range map[string]int64{"snmp": v2, "ssh": ops} {
			if _, err := e.s.CreateCredentialRule(e.ctx, tx, &model.CredentialRuleInput{CredentialID: id, Purpose: purpose, Match: "all"}); err != nil {
				return err
			}
		}
		return nil
	})
	at := 0
	add := func(kind string) int64 {
		at++
		return e.device(fmt.Sprintf("%s-%d", kind, at), func(d *model.DeviceInput) {
			d.Kind, d.HostIP, d.SNMPEnabled = kind, ptr(fmt.Sprintf("192.0.2.%d", at)), true
		})
	}
	// asked is over what a device is read, by hand and by the schedule.
	asked := func(id int64) string {
		t.Helper()
		d, err := e.s.GetDevice(e.ctx, e.s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		var ways [2]string
		for i, read := range []func(){func() { e.collect([]int64{id}) }, func() { now = now.Add(7 * time.Hour); e.m.schedule(e.ctx); e.m.wg.Wait() }} {
			ssh, snmp := len(e.ssh.calls()), len(f.calls())
			read()
			for _, c := range e.ssh.calls()[ssh:] {
				if c.Address == *d.HostIP {
					ways[i] = "ssh "
				}
			}
			for _, c := range f.calls()[snmp:] {
				if c.Address == *d.HostIP {
					ways[i] += "snmp"
				}
			}
		}
		if ways[0] != ways[1] {
			t.Errorf("%s: by hand over %q, by the schedule over %q", d.Name, ways[0], ways[1])
		}
		return ways[0]
	}
	for kind, want := range map[string]string{"pdu": "snmp", "ups": "snmp", "cooling": "snmp", "sensor": "snmp", "switch": "snmp", "server": "ssh snmp", "storage": "ssh snmp"} {
		if got := asked(add(kind)); got != want {
			t.Errorf("a %s is read over %q, want %q", kind, got, want)
		}
	}
	own := add("switch")
	e.give(own, "ssh", ops)
	if got := asked(own); got != "ssh snmp" {
		t.Errorf("one with a credential of its own is read over %q", got)
	}

	// The pages give one device a credential by a rule that names it.
	aimed := add("pdu")
	aim := func(name string) {
		e.write(func(tx *sql.Tx) error {
			_, err := e.s.CreateCredentialRule(e.ctx, tx, &model.CredentialRuleInput{CredentialID: ops, Purpose: "ssh", Match: "name_glob", Value: name, Priority: 5})
			return err
		})
	}
	aim("pdu-*")
	if got := asked(aimed); got != "snmp" {
		t.Errorf("one that a rule for all of its name fits is read over %q", got)
	}
	aim(fmt.Sprintf("pdu-%d", at))
	e.sql("UPDATE credential_rules SET priority = 9 WHERE value = ?", fmt.Sprintf("pdu-%d", at))
	if got := asked(aimed); got != "ssh snmp" {
		t.Errorf("one that a rule names is read over %q", got)
	}

	// What an earlier version did: a switch that it signed in to, and a PDU that it could not.
	unreachable := func(context.Context, SSHTarget) (*Result, error) {
		return nil, Errorf(Unreachable, "connection refused")
	}
	was := func(id int64) {
		e.sql("UPDATE devices SET kind = 'server' WHERE id = ?", id)
		e.collect([]int64{id})
		e.collect([]int64{id})
	}
	leaf, pdu := add("switch"), add("pdu")
	was(leaf)
	e.ssh.set(unreachable)
	was(pdu)
	if d, err := e.s.GetDevice(e.ctx, e.s.Read(), pdu); err != nil || d.Health != "critical" || d.Observed.LastSSH != OutcomeFailed {
		t.Fatalf("before: %s, last over SSH %q, %v", d.Health, d.Observed.LastSSH, err)
	}
	e.ssh.set(nil)
	e.sql("UPDATE devices SET kind = 'switch' WHERE id = ?", leaf)
	e.sql("UPDATE devices SET kind = 'pdu' WHERE id = ?", pdu)
	if got := asked(leaf); got != "ssh snmp" {
		t.Errorf("a switch that was read over SSH is read over %q", got)
	}
	if got := asked(pdu); got != "snmp" {
		t.Errorf("a PDU that never answered over SSH is read over %q", got)
	}
	if d, err := e.s.GetDevice(e.ctx, e.s.Read(), pdu); err != nil || d.Health != "ok" || d.Observed.LastSSH != "" || d.Observed.LastSSHAt != nil {
		t.Errorf("its fault stays: %s, last over SSH %q, %v", d.Health, d.Observed.LastSSH, err)
	}
	// The one that was read goes on being a fault when it stops.
	e.ssh.set(unreachable)
	e.collect([]int64{leaf})
	if d, err := e.s.GetDevice(e.ctx, e.s.Read(), leaf); err != nil || d.Observed.LastSSH != OutcomeFailed || d.Health == "ok" {
		t.Errorf("a switch that stopped answering over SSH is %s, last %q, %v", d.Health, d.Observed.LastSSH, err)
	}
}

// TestSNMPNotReached is every reason for which nothing is sent.
func TestSNMPNotReached(t *testing.T) {
	e, f := snmpEnv(t)
	v2 := e.cred("switches", "snmp_v2c", "", "none", vault.Secret{Secret: "the-community"})
	empty := e.cred("empty", "snmp_v2c", "", "none", vault.Secret{})
	ssh := e.cred("ops", "ssh_password", "ops", "none", vault.Secret{Secret: "pw"})
	jump := e.path("jump", ssh)
	for i, c := range []struct {
		name, class, says string
		cred              int64
		change            func(d *model.DeviceInput)
	}{
		{"off", NotConfigured, "not turned on", v2, func(d *model.DeviceInput) { d.SNMPEnabled = false }},
		{"no-address", NotConfigured, "no address", v2, func(d *model.DeviceInput) { d.HostIP = nil }},
		{"no-credential", NotConfigured, "no SNMP credential", 0, nil},
		{"no-secret", NotConfigured, "no secret", empty, nil},
		{"wrong-kind", NotConfigured, "not snmp_v2c or snmp_v3", ssh, nil},
		{"behind-a-jump-host", NoUDP, "does not pass on UDP", v2, func(d *model.DeviceInput) { d.AccessPathID = &jump }},
		{"bad-port", NotConfigured, "is not an address", v2, nil},
	} {
		id := e.device(c.name, func(d *model.DeviceInput) {
			onSNMP(d)
			d.HostIP = ptr(fmt.Sprintf("192.0.2.%d", 20+i))
			if c.change != nil {
				c.change(d)
			}
		})
		if c.name == "wrong-kind" {
			e.misgive(id, "snmp", c.cred)
		} else {
			e.give(id, "snmp", c.cred)
		}
		if c.name == "bad-port" {
			// No form or file can save one, so it is written behind the store's back.
			e.sql("UPDATE devices SET snmp_address = '192.0.2.10:99999' WHERE id = ?", id)
		}
		e.collect([]int64{id}, "snmp")
		if r := e.runs(id); len(r) != 1 || r[0].Source != "snmp" || *r[0].Outcome != OutcomeFailed || r[0].ErrorClass != c.class || !strings.Contains(r[0].ErrorDetail, c.says) {
			t.Errorf("%s: %+v", c.name, r)
		}
	}
	if n := len(f.calls()); n != 0 {
		t.Fatalf("%d devices were asked", n)
	}
	// Behind a jump host with an address this server reaches itself, it is asked there.
	id := e.device("management", func(d *model.DeviceInput) {
		onSNMP(d)
		d.AccessPathID, d.SNMPAddress = &jump, ptr("198.51.100.10")
	})
	e.give(id, "snmp", v2)
	e.collect([]int64{id}, "snmp")
	if c := f.calls(); len(c) != 1 || c[0].Address != "198.51.100.10" {
		t.Errorf("an address of its own: %+v", c)
	}
	// A switch whose address someone who is no admin changed gets no community.
	e.sql("UPDATE devices SET reach_unconfirmed = 1 WHERE id = ?", id)
	e.collect([]int64{id}, "snmp")
	if r := e.runs(id)[0]; r.ErrorClass != ReachUnconfirmed || len(f.calls()) != 1 {
		t.Errorf("unconfirmed: %+v", r)
	}
}

// TestSNMPSchedule is when the schedule reads a switch, in short and in full, and that a refused
// user is left alone after three times.
func TestSNMPSchedule(t *testing.T) {
	e, f := snmpEnv(t)
	now := time.Now()
	e.m.now = func() time.Time { return now }
	v3 := e.cred("reader", "snmp_v3", "reader", "none", vault.Secret{})
	id := e.device("leaf", onSNMP)
	e.give(id, "snmp", v3)
	tick := func() []SNMPTarget {
		t.Helper()
		before := len(f.calls())
		e.m.schedule(e.ctx)
		e.m.wg.Wait()
		return f.calls()[before:]
	}
	if c := tick(); len(c) != 1 || c[0].Scope != Full {
		t.Fatalf("the first run: %+v", c)
	}
	now = now.Add(time.Minute)
	if c := tick(); len(c) != 0 {
		t.Fatalf("a minute later: %+v", c)
	}
	now = now.Add(5 * time.Minute)
	if c := tick(); len(c) != 1 || c[0].Scope != Status {
		t.Fatalf("after five minutes: %+v", c)
	}
	now = now.Add(6 * time.Hour)
	if c := tick(); len(c) != 1 || c[0].Scope != Full {
		t.Fatalf("after six hours: %+v", c)
	}
	// Refused: three times, and then no more until a person asks.
	f.mu.Lock()
	f.fn = func(SNMPTarget) (*Result, error) {
		return nil, Errorf(AuthFailed, "the device does not know this user")
	}
	f.mu.Unlock()
	n := 0
	for range 8 {
		now = now.Add(7 * time.Hour)
		n += len(tick())
	}
	if n != AuthStrikes {
		t.Errorf("a refused user was tried %d times", n)
	}
	before := len(f.calls())
	e.collect([]int64{id}, "snmp")
	if len(f.calls()) != before+1 {
		t.Error("asking by hand does not try the credential again")
	}
}

// TestSNMPRates is the traffic between two readings, and that the first one after a start takes
// nothing away.
func TestSNMPRates(t *testing.T) {
	e, f := snmpEnv(t)
	id := e.device("leaf", onSNMP)
	e.give(id, "snmp", e.cred("switches", "snmp_v2c", "", "none", vault.Secret{Secret: "c"}))
	up := 1000.0
	f.fn = func(SNMPTarget) (*Result, error) {
		return &Result{Facts: map[string]any{"uptime.seconds": int64(up)}, Missing: map[string]string{},
			Counters: &Counters{Uptime: up, Net: map[string]NetCount{"Eth1": {RxBytes: up * 100, TxBytes: up * 7}}}}, nil
	}
	traffic := func() string {
		t.Helper()
		list, err := e.s.ListFacts(e.ctx, e.s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range list {
			if v.Key == "storage.io" || v.Key == "cpu.busy_percent" {
				t.Errorf("a switch has %s", v.Key)
			}
			if v.Key == "net.traffic" {
				return string(v.Value)
			}
		}
		return ""
	}
	e.collect([]int64{id})
	if got := traffic(); got != "" {
		t.Errorf("traffic from one reading: %s", got)
	}
	up += 300
	e.collect([]int64{id})
	got := traffic()
	if !strings.Contains(got, `"rx_bytes_per_sec":100`) || !strings.Contains(got, `"tx_bytes_per_sec":7`) {
		t.Errorf("traffic: %s", got)
	}
	// The server starts again: the counters of before are gone, and what they gave is not.
	e.m.counters = map[runKey]*Counters{}
	up += 300
	e.collect([]int64{id})
	if traffic() != got {
		t.Errorf("after a start: %s", traffic())
	}
}

func TestKnockSNMP(t *testing.T) {
	e, f := snmpEnv(t)
	e.m.ssh = nil
	v2 := e.cred("switches", "snmp_v2c", "", "none", vault.Secret{Secret: "c"})
	jump := e.path("jump", e.cred("ops", "ssh_password", "ops", "none", vault.Secret{Secret: "pw"}))
	at := func(id int64) ConnCheck {
		t.Helper()
		list, err := e.m.Knock(e.ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range list {
			if c.Source == SourceSNMP {
				return c
			}
		}
		t.Fatalf("no SNMP in %+v", list)
		return ConnCheck{}
	}
	pdu := e.device("pdu", func(d *model.DeviceInput) { d.SNMPEnabled, d.SNMPAddress = true, ptr("198.51.100.20") })
	e.give(pdu, "snmp", v2)
	if c := at(pdu); c.State != KnockOpen || c.Address != "198.51.100.20:161" || f.knocked[0].Community != "c" {
		t.Errorf("answers: %+v %+v", c, f.knocked)
	}
	f.knock = Errorf(Unreachable, "no answer to SNMP")
	if c := at(pdu); c.State != KnockNoAnswer {
		t.Errorf("silent: %+v", c)
	}
	// Refused: something is there.
	f.knock = Errorf(AuthFailed, "the device does not know this user")
	if c := at(pdu); c.State != KnockOpen || c.Detail == "" {
		t.Errorf("refused: %+v", c)
	}
	// Without a credential the question is the one anybody may ask.
	e.give(pdu, "snmp", 0)
	at(pdu)
	if last := f.knocked[len(f.knocked)-1]; last.Community != "" || last.User != nil {
		t.Errorf("without a credential: %+v", last)
	}
	leaf := e.device("leaf", func(d *model.DeviceInput) { onSNMP(d); d.AccessPathID = &jump })
	n := len(f.knocked)
	if c := at(leaf); c.State != KnockNoWay || len(f.knocked) != n || len(c.Via) != 1 {
		t.Errorf("behind a jump host: %+v", c)
	}
}
