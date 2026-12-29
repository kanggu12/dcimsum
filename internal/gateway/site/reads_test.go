package site

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/gateway"
	"github.com/kanggu12/dcimsum/internal/hw"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/snmp"
	"github.com/kanggu12/dcimsum/internal/snmp/agent"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
	"github.com/kanggu12/dcimsum/internal/udptest"
)

// pdu is a PDU on this machine, and how it is read.
func pdu(t *testing.T, id int64, change func(a *agent.Agent)) (*agent.Agent, collect.SNMPTarget) {
	t.Helper()
	a := &agent.Agent{Values: agent.APC("pdu", "LSX24000302", 1200, 52), Community: "lab-community"}
	if change != nil {
		change(a)
	}
	pc := udptest.Listen(t)
	go a.Serve(pc)
	return a, collect.SNMPTarget{DeviceID: id, Name: "pdu", Kind: "pdu", Address: "127.0.0.1", Port: pc.LocalAddr().(*net.UDPAddr).Port, Community: "lab-community"}
}

// A reading made at the gateway comes to the same as one made from here, and one over the way does too.
func TestReadsThere(t *testing.T) {
	f := newFront(t, nil)
	f.run(f.site(nil))
	until(t, "the gateway is connected", f.linked)
	_, target := pdu(t, 1, nil)
	want, err := snmp.New().Read(t.Context(), target)
	if err != nil {
		t.Fatal(err)
	}
	if want.Facts["pdu.power_watts"] == nil || len(want.Facts) < 5 {
		t.Fatalf("%v", want.Facts)
	}
	g := f.hub.Gateway(f.id, "Busan")
	there := target
	there.Gateway = g
	got, err := snmp.New().Read(t.Context(), there)
	if err != nil {
		t.Fatal(err)
	}
	way := *g
	way.Reader = nil
	there.Gateway = &way
	over, err := snmp.New().Read(t.Context(), there)
	if err != nil {
		t.Fatal(err)
	}
	for name, res := range map[string]*collect.Result{"at the gateway": got, "over the way": over} {
		for k, v := range want.Facts {
			if k == "os.uptime_seconds" || k == "os.boot_time" {
				continue
			}
			// As they are stored: a number that is whole comes back as one.
			is, _ := json.Marshal(res.Facts[k])
			if should, _ := json.Marshal(v); !bytes.Equal(is, should) {
				t.Errorf("%s: %s is %s and not %s", name, k, is, should)
			}
		}
		if len(res.Facts) != len(want.Facts) || !reflect.DeepEqual(res.Missing, want.Missing) || len(res.Raw) == 0 {
			t.Errorf("%s: %d facts of %d, missing %v", name, len(res.Facts), len(want.Facts), res.Missing)
		}
	}

	// Its failures come through as they are.
	wrong := target
	wrong.Gateway, wrong.Address = g, "192.0.2.77"
	if _, err := snmp.New().Read(t.Context(), wrong); collect.ClassOf(err) != collect.GatewayRefused || !strings.Contains(err.Error(), "the gateway Busan does not go to ") || !strings.Contains(err.Error(), "private networks") {
		t.Errorf("an address the gateway does not go to: %v (%s)", err, collect.ClassOf(err))
	}
	wrong.Gateway = &way
	if _, err := snmp.New().Read(t.Context(), wrong); collect.ClassOf(err) != collect.GatewayRefused {
		t.Errorf("the same over the way: %v (%s)", err, collect.ClassOf(err))
	}
	wrong.Address, wrong.Port = "127.0.0.1", 9
	for name, g := range map[string]*collect.Gateway{"at the gateway": g, "over the way": &way} {
		wrong.Gateway = g
		if _, err := snmp.New().Read(t.Context(), wrong); collect.ClassOf(err) != collect.Unreachable {
			t.Errorf("a port that nothing listens on, %s: %v (%s)", name, err, collect.ClassOf(err))
		}
	}
	gone := f.hub.Gateway(999, "Daegu")
	there.Gateway = gone
	if _, err := snmp.New().Read(t.Context(), there); collect.ClassOf(err) != collect.GatewayOffline {
		t.Errorf("a gateway that is not there: %v (%s)", err, collect.ClassOf(err))
	}
	// Whoever does not wait any more ends the reading at the gateway too.
	slow, target2 := pdu(t, 2, func(a *agent.Agent) { a.Lag = 100 * time.Millisecond })
	target2.Gateway = g
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	began := time.Now()
	if _, err := snmp.New().Read(ctx, target2); err == nil || time.Since(began) > 2*time.Second {
		t.Errorf("after %s: %v", time.Since(began), err)
	}
	time.Sleep(300 * time.Millisecond)
	n := slow.Asked()
	time.Sleep(500 * time.Millisecond)
	if slow.Asked() > n {
		t.Errorf("asked on, %d questions and then %d", n, slow.Asked())
	}
}

// The failures of IPMI through a gateway have the classes that the schedule looks at: a gateway that is away or does not
// go there says nothing of the BMC.
func TestIPMIFailures(t *testing.T) {
	f := newFront(t, nil)
	f.run(f.site(nil))
	until(t, "the gateway is connected", f.linked)
	for _, protocol := range []string{"ipmi", "auto", "redfish"} {
		for _, reader := range []bool{true, false} {
			read := func(id int64, address string) error {
				g := f.hub.Gateway(id, "Busan")
				if !reader {
					g.Reader = nil
				}
				target := collect.BMCTarget{DeviceID: 1, Address: address, Protocol: protocol, Username: "admin", Password: "secret", Dial: g.Dial, Gateway: g, TLS: "insecure"}
				ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
				defer cancel()
				_, _, err := hw.NewReader(storetest.Log(t)).Read(ctx, target, collect.Status)
				return err
			}
			if err := read(999, "127.0.0.1"); collect.ClassOf(err) != collect.GatewayOffline {
				t.Errorf("%s, at the gateway %v: one that is not there: %v (%s)", protocol, reader, err, collect.ClassOf(err))
			}
			if err := read(f.id, "192.0.2.77"); collect.ClassOf(err) != collect.GatewayRefused {
				t.Errorf("%s, at the gateway %v: an address it does not go to: %v (%s)", protocol, reader, err, collect.ClassOf(err))
			}
			if strings.Contains(errText(read(f.id, "192.0.2.77")), "secret") {
				t.Error("the password is in the words")
			}
		}
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// notes is a server that says what the gateways go on with, and takes note of what they read.
type notes struct {
	mu    sync.Mutex
	defs  []model.SNMPDefinition
	items []collect.KeepItem
	// never is a device whose readings cannot be stored.
	never int64
	// tried are when it was asked to store something.
	tried []time.Time
	got   map[collect.Side][]collect.Kept
	fails int
	hub   *gateway.Hub
	// planned counts the plans, each of which takes takes, or until hold is closed.
	planned int
	takes   time.Duration
	hold    chan struct{}
	// unfilled counts the readings that were taken while their device could be read from here.
	unfilled int
	streams  []string
}

func (n *notes) PlanFor(_ context.Context, id int64, ssh bool) (*collect.KeepPlan, error) {
	n.mu.Lock()
	n.planned++
	takes, hold := n.takes, n.hold
	n.mu.Unlock()
	time.Sleep(takes)
	if hold != nil {
		<-hold
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return &collect.KeepPlan{Gateway: id, TimeoutSec: 20, Items: slices.Clone(n.items), Definitions: n.defs}, nil
}

func (n *notes) TakeKept(_ context.Context, id int64, stream string, side collect.Side, list []collect.Kept, last bool) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.tried = append(n.tried, time.Now())
	if side.Device == n.never {
		return errors.New("this device has a fault in the database")
	}
	if n.fails > 0 {
		n.fails--
		return errors.New("the database is away")
	}
	if !n.hub.Filling(id, side) {
		n.unfilled++
	}
	n.streams = append(n.streams, stream)
	n.got[side] = append(n.got[side], list...)
	return nil
}

func (n *notes) of(side collect.Side) []collect.Kept {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.got[side])
}

// While the line is cut the devices are read on at their interval, and all of it is handed over once, in its order, when
// it is back; also when the server could not store it at the first try.
func TestReadsOn(t *testing.T) {
	n := &notes{got: map[collect.Side][]collect.Kept{}, fails: 2}
	var a *agent.Agent
	var dev, dumb int64
	f := newFront(t, func(f *front) {
		n.hub = f.hub
		f.hub.SetKeeper(n)
		dumb, dev = f.behind()
		var target, silent collect.SNMPTarget
		a, target = pdu(t, dev, nil)
		_, silent = pdu(t, dumb, func(a *agent.Agent) { a.Community = "another" })
		// It is read by what somebody wrote for it, whose watts are twice those that the maker's list has.
		target.Picked = 5
		n.defs = []model.SNMPDefinition{{Meta: model.Meta{ID: 5}, SNMPDefinitionInput: model.SNMPDefinitionInput{Entries: []model.SNMPEntry{{Fact: "pdu.power_watts", OID: "1.3.6.1.4.1.318.1.1.26.4.3.1.5.1", Scale: 20}}}}}
		for _, one := range []collect.SNMPTarget{target, silent} {
			n.items = append(n.items, collect.KeepItem{Side: collect.Side{Device: one.DeviceID, Source: collect.SourceSNMP}, EverySec: 1, SNMP: &one, Definitions: []int64{5}})
		}
	})
	dir := t.TempDir()
	s := f.site(func(s *site) {
		kept := logAt(t, dir)
		s.kept, s.keep.kept, s.keep.look = kept, kept, 20*time.Millisecond
	})
	f.run(s)
	until(t, "the gateway is connected", f.linked)
	until(t, "it knows what to go on with", func() bool { s.keep.mu.Lock(); defer s.keep.mu.Unlock(); return len(s.keep.items) == 2 })
	time.Sleep(1200 * time.Millisecond)
	if a.Asked() != 0 {
		t.Errorf("it reads while the server does: %d questions", a.Asked())
	}
	side := collect.Side{Device: dev, Source: collect.SourceSNMP}
	f.hub.Did(f.id, side)
	cut := time.Now()
	f.line.close()
	until(t, "the server knows", func() bool { return !f.linked() })
	until(t, "there are some readings", func() bool { return s.kept.state().Waiting >= 6 })
	if len(files(t, dir)) == 0 {
		t.Error("nothing is written down")
	}
	f.line.open()
	until(t, "the gateway is back", f.linked)
	// Before the first try to store it, that is: when that cannot be done, the devices are read meanwhile.
	if n.mu.Lock(); !f.hub.Filling(f.id, side) && len(n.tried) == 0 {
		t.Error("the device can be read before what came earlier is stored")
	}
	n.mu.Unlock()
	until(t, "all are handed over", func() bool { return s.kept.state().Waiting == 0 && f.state().Waiting == 0 && f.state().HandedAt != nil })
	got := n.of(side)
	if len(got) < 3 {
		t.Fatalf("%d readings", len(got))
	}
	for i, k := range got {
		if k.Run != "snmp" || k.Result == nil || fmt.Sprint(k.Result.Facts["pdu.power_watts"]) != "2400" || k.Class != "" {
			t.Errorf("reading %d: %+v", i, k)
		}
		if k.From < cut.UnixMilli() || i > 0 && (k.N <= got[i-1].N || k.From-got[i-1].From < 900 || k.From-got[i-1].From > 2500) {
			t.Errorf("reading %d (number %d) is of %s after the cut", i, k.N, time.UnixMilli(k.From).Sub(cut))
		}
	}
	for _, k := range n.of(collect.Side{Device: dumb, Source: collect.SourceSNMP}) {
		if k.Result != nil || k.Class != collect.Unreachable {
			t.Errorf("a device that does not answer: %+v", k)
		}
	}
	n.mu.Lock()
	early := 0
	for _, at := range n.tried {
		if at.Sub(n.tried[0]) < time.Second {
			early++
		}
	}
	// One that could not be stored does not hold up the other device, and is tried again after a rest.
	if len(n.tried) < 4 || early > 2 {
		t.Errorf("%d tries, %d of them within a second", len(n.tried), early)
	}
	n.mu.Unlock()
	if n.unfilled > 0 || slices.Compact(n.streams)[0] != s.kept.stream {
		t.Errorf("%d were taken while the device could be read; %v", n.unfilled, n.streams)
	}
	until(t, "the devices can be read", func() bool { return !f.hub.Filling(f.id, side) && len(f.hub.FillingDevices()) == 0 })
	if len(files(t, dir)) != 0 {
		t.Errorf("%v are left", files(t, dir))
	}
	if st := f.state(); st.HandedOver < 6 || st.HandedAt == nil {
		t.Errorf("%+v", st)
	}
	// It ends with the server's own readings again.
	asked := a.Asked()
	time.Sleep(1500 * time.Millisecond)
	if a.Asked() > asked+5 {
		t.Errorf("it reads on: %d questions and then %d", asked, a.Asked())
	}
}

// Of two programs with one token the first alone goes on, as two would ask every device twice.
func TestOnlyTheFirstReadsOn(t *testing.T) {
	_, target := pdu(t, 7, nil)
	n := &notes{got: map[collect.Side][]collect.Kept{}, items: []collect.KeepItem{{Side: collect.Side{Device: 7, Source: collect.SourceSNMP}, EverySec: 1, SNMP: &target}}}
	f := newFront(t, func(f *front) { n.hub = f.hub; f.hub.SetKeeper(n) })
	one, two := f.site(nil), f.site(nil)
	stop := f.run(one)
	has := func(s *site) int { s.keep.mu.Lock(); defer s.keep.mu.Unlock(); return len(s.keep.items) }
	until(t, "the first knows what to go on with", func() bool { return has(one) == 1 })
	f.run(two)
	until(t, "both are connected", func() bool { return f.state().Links == 2 })
	time.Sleep(200 * time.Millisecond)
	if has(two) != 0 {
		t.Error("the second goes on too")
	}
	stop()
	until(t, "the second does once the first is gone", func() bool { return has(two) == 1 })
}

// A sign-in that is refused again and again is not tried on for as long as the line is cut: the account would be locked.
func TestStopsAfterRefusals(t *testing.T) {
	a, target := pdu(t, 7, func(a *agent.Agent) {
		a.Community, a.Users = "", []agent.User{{Name: "labreader", Auth: "sha256", AuthPassword: "right-password"}}
	})
	target.Community, target.User = "", &collect.SNMPUser{Name: "labreader", AuthProtocol: "sha256", AuthPassword: "wrong-password"}
	k := newKeeper(NewPolicy(nil), logAt(t, ""), storetest.Log(t))
	k.policy.lets = func(ip netip.Addr) bool { return ip.IsLoopback() }
	k.look = 5 * time.Millisecond
	k.give(&collect.KeepPlan{TimeoutSec: 5, Items: []collect.KeepItem{{Side: collect.Side{Device: 7, Source: collect.SourceSNMP}, EverySec: 1, SNMP: &target}}})
	ctx, cancel := context.WithCancel(t.Context())
	defer k.close()
	defer cancel()
	k.linked(false)
	go k.run(ctx)
	until(t, "it was refused as often as is borne", func() bool { return k.kept.state().Waiting >= collect.AuthStrikes })
	asked := a.Asked()
	time.Sleep(2500 * time.Millisecond)
	if a.Asked() != asked || k.kept.state().Waiting != collect.AuthStrikes {
		t.Errorf("it goes on: %d readings, %d questions after %d", k.kept.state().Waiting, a.Asked(), asked)
	}
}

// The time between two readings is counted from when one was due and not from when it was looked for, which is always a
// little later: a graph with a step for each has none that is empty.
func TestKeepsTime(t *testing.T) {
	k := newKeeper(NewPolicy(nil), logAt(t, ""), storetest.Log(t))
	side := collect.Side{Device: 7, Source: collect.SourceSNMP}
	k.give(&collect.KeepPlan{Items: []collect.KeepItem{{Side: side, EverySec: 60, SNMP: &collect.SNMPTarget{}}}})
	start := time.Now()
	k.cut = start
	k.did(side, start)
	seen := map[int]bool{}
	for now := start; now.Before(start.Add(time.Hour)); now = now.Add(7 * time.Second) {
		for _, it := range k.due(now) {
			it.busy = false
			seen[int(now.Sub(start)/time.Minute)] = true
		}
	}
	if len(seen) != 59 {
		t.Errorf("read in %d minutes of the 59 after the first", len(seen))
	}
	// After a rest, as of a machine that slept, once and not for each time that was missed.
	n := 0
	for now := start.Add(3 * time.Hour); now.Before(start.Add(3*time.Hour + 50*time.Second)); now = now.Add(time.Second) {
		for _, it := range k.due(now) {
			it.busy = false
			n++
		}
	}
	if n != 1 {
		t.Errorf("read %d times at once", n)
	}
}

// Working out what a gateway goes on with takes seconds with some thousand devices behind it: the hub looks after its
// connections meanwhile, and does not do it over and over while somebody changes the devices one after the other.
func TestPlansAreNoBurden(t *testing.T) {
	n := &notes{got: map[collect.Side][]collect.Kept{}, hold: make(chan struct{})}
	f := newFront(t, func(f *front) { n.hub = f.hub; f.hub.SetKeeper(n) })
	f.run(f.site(nil))
	calls := func() int { n.mu.Lock(); defer n.mu.Unlock(); return n.planned }
	until(t, "a plan is worked out", func() bool { return calls() == 1 })
	other := f.hub.Gateway(f.id, "Busan")
	c, err := other.Dial(t.Context(), "tcp", echo(t))
	if err != nil {
		t.Fatal(err)
	}
	until(t, "that a connection is open is written down meanwhile", func() bool { return f.state().Connections == 1 })
	c.Close()
	n.mu.Lock()
	n.takes = 200 * time.Millisecond
	close(n.hold)
	n.hold = nil
	n.mu.Unlock()
	was := calls()
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if err := f.st.Write(t.Context(), func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE gateways SET version = version + 1")
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if got := calls() - was; got < 1 || got > 3 {
		t.Errorf("worked out %d times in two seconds, at 0.2 seconds each", got)
	}
}

// A device that does not answer all in the time that there is leaves what it did answer, also when it is read at the
// gateway: that has to end before the server does, for the way back.
func TestPartialAtTheGateway(t *testing.T) {
	f := newFront(t, nil)
	f.run(f.site(nil))
	until(t, "the gateway is connected", f.linked)
	read := func(g *collect.Gateway, id int64) *collect.Result {
		t.Helper()
		_, target := pdu(t, id, func(a *agent.Agent) { a.Lag = 150 * time.Millisecond })
		target.Gateway, target.Scope = g, collect.Full
		ctx, cancel := context.WithTimeout(t.Context(), 2500*time.Millisecond)
		defer cancel()
		res, err := snmp.New().Read(ctx, target)
		if res == nil || !res.Partial || collect.ClassOf(err) != collect.Timeout {
			t.Errorf("a partial result: %v, with %v (%s)", res != nil && res.Partial, err, collect.ClassOf(err))
			return &collect.Result{}
		}
		return res
	}
	if here := read(nil, 11); len(here.Facts) == 0 {
		t.Fatal("nothing is read from here in that time either")
	}
	if there := read(f.hub.Gateway(f.id, "Busan"), 12); len(there.Facts) == 0 {
		t.Error("nothing of what was read there arrived")
	}
}

// pausing is a server that looks at something before it stores.
type pausing struct {
	*notes
	before func(side collect.Side)
}

func (p pausing) TakeKept(ctx context.Context, id int64, stream string, side collect.Side, list []collect.Kept, last bool) error {
	p.before(side)
	return p.notes.TakeKept(ctx, id, stream, side, list, last)
}

// After more than a day some of what is handed over gets too old meanwhile. That is passed over, and the rest goes on: a
// device is not read before what came earlier is stored. So it is when the line breaks once more, or the server is
// started again, in between, and when the gateway is back before the server is done with what came over the line before.
func TestTooOldWhileHandingOver(t *testing.T) {
	for _, name := range []string{"in one go", "the line is cut in between", "the line is back while the server still stores", "the server is started again in between"} {
		cut, again, early := strings.HasPrefix(name, "the line is cut"), strings.HasPrefix(name, "the server"), strings.HasPrefix(name, "the line is back")
		t.Run(name, func(t *testing.T) {
			n := &notes{got: map[collect.Side][]collect.Kept{}}
			var s *site
			var once sync.Once
			var f *front
			first := make(chan struct{})
			begin := func(f *front) {
				n.mu.Lock()
				n.hub = f.hub
				n.mu.Unlock()
				f.hub.SetKeeper(pausing{n, func(collect.Side) {
					once.Do(func() {
						// It took so long that the oldest of the last device are of more than a day ago by now.
						s.kept.mu.Lock()
						s.kept.age = 22 * time.Hour
						s.kept.mu.Unlock()
						s.kept.state()
						if early {
							f.line.close()
							for end := time.Now().Add(20 * time.Second); f.linked() && time.Now().Before(end); time.Sleep(time.Millisecond) {
							}
							f.line.open()
							for end := time.Now().Add(20 * time.Second); !f.linked() && time.Now().Before(end); time.Sleep(time.Millisecond) {
							}
						}
						close(first)
						if cut {
							f.line.close()
						}
					})
				}})
			}
			f = newFront(t, begin)
			said := &saying{Handler: storeLog(t).Handler()}
			s = f.site(func(s *site) { s.o.Log = slog.New(said) })
			// More than goes onto the line before the first of it is stored.
			big := make([]byte, 30<<10)
			dev, last := f.behind()
			sides := []collect.Side{{Device: dev, Source: collect.SourceSNMP}, {Device: last, Source: collect.SourceSNMP}}
			now := time.Now()
			const each = 100
			for d, side := range sides {
				for i := range each {
					at := now.Add(-time.Hour)
					if d == 1 && i%2 == 0 {
						at = now.Add(-23 * time.Hour)
					}
					rand.Read(big)
					if err := s.kept.add(collect.Kept{Side: side, Run: "snmp", From: at.UnixMilli(), TookMS: 1, Result: &collect.Result{Facts: map[string]any{"snmp.location": base64.StdEncoding.EncodeToString(big)}}}); err != nil {
						t.Fatal(err)
					}
				}
			}
			f.run(s)
			<-first
			if cut {
				until(t, "the server knows", func() bool { return !f.linked() })
				f.line.open()
				until(t, "the gateway is back", f.linked)
			}
			if again {
				f.stop()
				f.begin(begin)
				until(t, "the gateway is back", f.linked)
			}
			for end := time.Now().Add(30 * time.Second); s.kept.state().Waiting > 0 && time.Now().Before(end); time.Sleep(time.Millisecond) {
				if !f.hub.Filling(f.id, sides[1]) && len(n.of(sides[1])) == 0 {
					t.Error("the last device can be read before what came earlier is stored")
					break
				}
			}
			until(t, "all are gone from the gateway", func() bool { return s.kept.state().Waiting == 0 })
			for d, want := range []int{each, each / 2} {
				numbers := map[int64]bool{}
				for _, k := range n.of(sides[d]) {
					numbers[k.N] = true
				}
				if len(numbers) != want {
					t.Errorf("device %d: %d readings and not %d", d, len(numbers), want)
				}
			}
			if said.warned("cannot be handed over") {
				t.Error("what is only too old is said to be a fault")
			}
		})
	}
}

// saying notes what is logged as a warning.
type saying struct {
	slog.Handler
	mu   sync.Mutex
	said []string
}

func (s *saying) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelWarn {
		s.mu.Lock()
		s.said = append(s.said, r.Message)
		s.mu.Unlock()
	}
	return s.Handler.Handle(ctx, r)
}

func (s *saying) warned(of string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.said, func(m string) bool { return strings.Contains(m, of) })
}
