package collect

import (
	"context"
	"database/sql"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// movingEnv has a device that moves between two places, "a" and "b": its addresses and the
// credentials it gets change together, in one write. Everything of place a has an a in it.
type movingEnv struct {
	*powerEnv
	snmp  *fakeSNMP
	dev   int64
	creds map[string]map[string]int64
}

func newMovingEnv(t *testing.T) *movingEnv {
	t.Helper()
	e := &movingEnv{powerEnv: newPowerEnv(t), snmp: &fakeSNMP{}, creds: map[string]map[string]int64{}}
	e.m.SetSNMP(e.snmp)
	e.dev = e.device("node", func(d *model.DeviceInput) {
		d.BMCAddress, d.BMCProtocol, d.SNMPEnabled = ptr("-"), "redfish", true
	})
	for _, at := range []string{"a", "b"} {
		e.creds[at] = map[string]int64{
			"ssh":  e.cred(at+" ssh", "ssh_password", "user-"+at, "none", vault.Secret{Secret: "pw"}),
			"bmc":  e.cred(at+" bmc", "bmc", "user-"+at, "none", vault.Secret{Secret: "pw"}),
			"snmp": e.cred(at+" snmp", "snmp_v2c", "", "none", vault.Secret{Secret: "user-" + at}),
		}
		e.p.boxes[at+".bmc.example"] = &box{power: PowerOff, actions: allOrders(), boot: BootNone, light: "off", lastReset: "t0"}
	}
	e.move("a")
	return e
}

// cred is the one that env makes; powerEnv has a field of that name.
func (e *movingEnv) cred(name, kind, user, sudo string, sec vault.Secret) int64 {
	return e.env.cred(name, kind, user, sudo, sec)
}

// move changes the device's addresses and credentials to those of a place, as an admin does.
func (e *movingEnv) move(to string) {
	ctx := store.AsSystem(context.Background(), "test")
	err := e.s.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE devices SET host_ip = ?, bmc_address = ?, snmp_address = ? WHERE id = ?", to+".host.example", to+".bmc.example", to+".snmp.example", e.dev); err != nil {
			return err
		}
		for purpose, c := range e.creds[to] {
			if err := e.s.SetDeviceCredential(ctx, tx, e.dev, purpose, c); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		e.t.Error(err)
	}
}

// sent are the addresses something was sent to so far, each with the credential it got.
func (e *movingEnv) sent() [][2]string {
	var out [][2]string
	for _, t := range e.ssh.calls() {
		out = append(out, [2]string{t.Address, t.Auth.Username})
	}
	e.p.fakeBMC.mu.Lock()
	for _, t := range e.p.targets {
		out = append(out, [2]string{t.Address, t.Username})
	}
	e.p.fakeBMC.mu.Unlock()
	e.snmp.mu.Lock()
	for _, t := range append(e.snmp.targets[:len(e.snmp.targets):len(e.snmp.targets)], e.snmp.knocked...) {
		out = append(out, [2]string{t.Address, t.Community})
	}
	e.snmp.mu.Unlock()
	return out
}

// ofOnePlace fails the test when an address got the credential of the other place.
func (e *movingEnv) ofOnePlace() {
	e.t.Helper()
	for _, s := range e.sent() {
		if place, _, _ := strings.Cut(s[0], "."); s[1] != "user-"+place {
			e.t.Fatalf("%s was sent the credential of %s", s[0], s[1])
		}
	}
}

// mover moves the device at the moment a run has read it and asks whether it is one of the
// example, and answers that it is not.
type mover struct {
	Standin
	move func()
}

func (m mover) Covers(context.Context, *model.Device) bool { m.move(); return false }

// TestRunDuringAMove: a device is given another address and another credential while a run on it
// begins. What the run sends goes to the place the credential is for. A run once read the address
// first and the credential after the change, and sent the new one to the old address.
func TestRunDuringAMove(t *testing.T) {
	e := newMovingEnv(t)
	e.m.SetStandin(mover{move: func() { e.move("b") }})
	for _, source := range Sources {
		e.move("a")
		if out := e.m.collectOne(e.ctx, e.dev, source, Full, nil, true, true); out != OutcomeOK {
			t.Fatalf("%s: %s", source, out)
		}
	}
	if n := len(e.sent()); n != len(Sources) {
		t.Fatalf("%d runs sent something, want %d", n, len(Sources))
	}
	e.move("a")
	if _, err := e.m.Knock(e.ctx, e.dev); err != nil {
		t.Fatal(err)
	}
	e.ofOnePlace()
	// An order to the BMC is under the same rule.
	e.move("a")
	e.p.signIns = nil
	if a := e.order(Order{Action: OrderOn}, e.dev)["node"]; a.State != PowerConfirmed {
		t.Fatalf("the order: %+v", a)
	}
	if len(e.p.signIns) == 0 {
		t.Fatal("no order was signed in for")
	}
	for _, s := range e.p.signIns {
		if place, _, _ := strings.Cut(s.Address, "."); s.Username != "user-"+place {
			t.Fatalf("an order signed in to %s as %s", s.Address, s.Username)
		}
	}
}

// TestRunsWhileMoving reads a device over and over while it moves back and forth, for the moments
// that no hook reaches: between any two of the reads a run begins with.
func TestRunsWhileMoving(t *testing.T) {
	e := newMovingEnv(t)
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		for !stop.Load() {
			e.move("b")
			e.move("a")
		}
	}()
	seen := map[string]bool{}
	for end := time.Now().Add(1500 * time.Millisecond); time.Now().Before(end); {
		for _, source := range Sources {
			w, err := e.m.wayTo(e.ctx, e.dev, source)
			if err != nil || w.err != nil {
				t.Fatal(err, w.err)
			}
			address, user := w.snmp.Address, w.snmp.Community
			switch source {
			case SourceSSH:
				address, user = w.ssh.target.Address, w.ssh.target.Auth.Username
			case SourceBMC:
				address, user = w.bmc.target.Address, w.bmc.target.Username
			}
			place, _, _ := strings.Cut(address, ".")
			seen[place] = true
			if user != "user-"+place {
				stop.Store(true)
				<-done
				t.Fatalf("%s: %s would be sent the credential of %s", source, address, user)
			}
		}
	}
	stop.Store(true)
	<-done
	if !seen["a"] || !seen["b"] {
		t.Fatalf("the device was seen at %v only", seen)
	}
}
