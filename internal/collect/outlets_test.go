package collect

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// pdus stands in for PDUs over SNMP: outlets on or off by PDU address and outlet, and how each PDU
// takes an order. The switching itself, over SNMP and against the lab's agent, is tested in the
// snmp package; here it is what an order makes of the answers.
type pdus struct {
	fakeSNMP
	mu sync.Mutex
	// state is "addr/outlet" -> on or off.
	state map[string]string
	// how is the answer of a PDU by its address: "" takes the order, "silent" does not answer at
	// all, "refuses" says no to the write credential, "readonly" answers it and refuses every order
	// as a community that only reads does, "stuck" takes it and does not change, "half" takes the
	// first outlet and then stops answering, "once" takes one order and then stops answering.
	how map[string]string
	// lacks are the outlets, as "addr/outlet", that a PDU does not switch.
	lacks map[string]bool
	// prepared are the PDUs made ready, as "addr order outlet,outlet".
	prepared []string
	// asked are the orders sent as "addr order outlet,outlet" and the community they came with.
	asked []string
}

func (p *pdus) PrepareOutlets(_ context.Context, write, read SNMPTarget, outlets []string, order string) (PreparedOutlets, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.prepared = append(p.prepared, write.Address+" "+order+" "+strings.Join(outlets, ","))
	switch p.how[write.Address] {
	case "silent", "gone":
		return nil, Errorf(Unreachable, "the PDU does not answer")
	case "refuses":
		return nil, Errorf(AuthFailed, "the PDU answers the read credential and not this one")
	}
	f := &pduOrder{p: p, write: write, read: read, order: order}
	for _, o := range outlets {
		r := OutletResult{Outlet: o, Before: p.state[write.Address+"/"+o]}
		if p.lacks[write.Address+"/"+o] {
			r.Err = Errorf(NotConfigured, "the PDU has no outlet %s that it switches", o)
		}
		f.outlets = append(f.outlets, r)
	}
	return f, nil
}

// pduOrder is a PDU of pdus made ready for an order.
type pduOrder struct {
	p           *pdus
	write, read SNMPTarget
	order       string
	outlets     []OutletResult
}

func (f *pduOrder) Outlets() []OutletResult { return slices.Clone(f.outlets) }

func (f *pduOrder) Close() {}

func (f *pduOrder) Switch(context.Context) ([]OutletResult, error) {
	p := f.p
	p.mu.Lock()
	defer p.mu.Unlock()
	addr, how := f.write.Address, p.how[f.write.Address]
	names := make([]string, len(f.outlets))
	for i, r := range f.outlets {
		names[i] = r.Outlet
	}
	p.asked = append(p.asked, addr+" "+f.order+" "+strings.Join(names, ",")+" "+f.write.Community+"/"+f.read.Community)
	want := map[string]string{OutletOn: "on", OutletOff: "off", OutletCycle: "on"}[f.order]
	out := slices.Clone(f.outlets)
	for i := range out {
		r := &out[i]
		key := addr + "/" + r.Outlet
		switch {
		case r.Err != nil:
		case how == "half" && i > 0:
			r.Err = Errorf(Unreachable, "the PDU did not answer the order; whether it took it is not known")
		case how == "readonly":
			r.Err = Errorf(Permission, "the PDU does not let this credential switch the outlet")
		case how == "stuck":
			r.Sent, r.After = true, r.Before
			r.Err = Errorf(NotSeen, "the PDU took the order, and the outlet is %s", r.Before)
		case f.order != OutletCycle && r.Before == want:
			r.After = r.Before
		default:
			r.Sent, r.After = true, want
			p.state[key] = want
		}
	}
	if how == "half" || how == "once" {
		p.how[addr] = "gone"
	}
	return out, nil
}

// outletEnv is a power environment with two PDUs, each with a read and a write credential.
type outletEnv struct {
	*powerEnv
	p          *pdus
	pduA, pduB int64
	// readCred and writeCred are the PDUs' credentials for reading and for switching.
	readCred, writeCred int64
}

func newOutletEnv(t *testing.T) *outletEnv {
	e := &outletEnv{powerEnv: newPowerEnv(t), p: &pdus{state: map[string]string{}, how: map[string]string{}, lacks: map[string]bool{}}}
	e.m.SetSNMP(e.p)
	e.readCred = e.env.cred("pdu-read", "snmp_v2c", "", "none", vault.Secret{Secret: "public-ish"})
	e.writeCred = e.env.cred("pdu-write", "snmp_v2c", "", "none", vault.Secret{Secret: "private-ish"})
	e.pduA = e.pdu("pdu-a", "192.0.2.41")
	e.pduB = e.pdu("pdu-b", "192.0.2.42")
	return e
}

// pdu adds a PDU with SNMP turned on and both credentials, its 8 outlets on.
func (e *outletEnv) pdu(name, addr string) int64 {
	id := e.device(name, func(d *model.DeviceInput) {
		d.Kind, d.HostIP, d.SNMPEnabled, d.PDUOutlets = "pdu", ptr(addr), true, ptr(int64(8))
	})
	e.give(id, "snmp", e.readCred)
	e.give(id, PurposeSNMPWrite, e.writeCred)
	for i := 1; i <= 8; i++ {
		e.p.state[addr+"/"+strconv.Itoa(i)] = "on"
	}
	return id
}

// cord plugs a device's inlet into an outlet of a PDU.
func (e *outletEnv) cord(dev int64, inlet string, pdu int64, outlet string) {
	e.t.Helper()
	e.write(func(tx *sql.Tx) error {
		_, err := e.s.CreateCable(e.ctx, tx, &model.CableInput{Kind: "power", Status: "connected", A: model.CableEnd{DeviceID: dev, Port: inlet}, B: &model.CableEnd{DeviceID: pdu, Port: outlet}})
		return err
	})
}

// plain is a device without a BMC.
func (e *outletEnv) plain(name string) int64 {
	return e.device(name, nil)
}

func via(action string) Order {
	return Order{Action: action, Options: model.PowerOptions{Via: model.ViaOutlets}}
}

// A device without a BMC on two PDUs is switched by both, each outlet read back, and the order's
// record and steps say so; the write credential goes to the PDU, the read one beside it.
func TestOutletOrders(t *testing.T) {
	e := newOutletEnv(t)
	dev := e.plain("st01")
	e.cord(dev, "PSU1", e.pduA, "3")
	e.cord(dev, "PSU2", e.pduB, "3")

	job := e.start(via(OrderForceOff), dev)
	e.wait(job)
	a := e.actions(job)["st01"]
	if a.State != PowerConfirmed || a.Via != model.ViaOutlets || a.Source != "snmp" || a.PowerBefore != "on" || a.PowerAfter != "off" || a.SentAt == nil {
		t.Fatalf("%+v", a)
	}
	steps := e.steps(job)
	want := []string{"outlet_off pdu-a/3 done", "read_back pdu-a/3 done", "outlet_off pdu-b/3 done", "read_back pdu-b/3 done"}
	if !slices.Equal(steps, want) {
		t.Errorf("steps %q", steps)
	}
	if e.p.state["192.0.2.41/3"] != "off" || e.p.state["192.0.2.42/3"] != "off" || e.p.state["192.0.2.41/4"] != "on" {
		t.Errorf("%v", e.p.state)
	}
	for _, asked := range e.p.asked {
		if !strings.HasSuffix(asked, " private-ish/public-ish") {
			t.Errorf("the credentials: %s", asked)
		}
	}

	// Off already: nothing is sent, and the order says so.
	a = e.order(via(OrderForceOff), dev)["st01"]
	if a.State != PowerAlready || a.SentAt != nil {
		t.Errorf("%+v", a)
	}
	// On and a cycle.
	if a = e.order(via(OrderOn), dev)["st01"]; a.State != PowerConfirmed || a.PowerAfter != "on" {
		t.Errorf("%+v", a)
	}
	if a = e.order(via(OrderForceRestart), dev)["st01"]; a.State != PowerConfirmed {
		t.Errorf("%+v", a)
	}
	// Both PDUs at once, in no order.
	last := e.p.asked[len(e.p.asked)-2:]
	slices.Sort(last)
	if !strings.HasPrefix(last[0], "192.0.2.41 cycle 3 ") || !strings.HasPrefix(last[1], "192.0.2.42 cycle 3 ") {
		t.Errorf("the last orders %q", last)
	}
}

// What can go wrong with a PDU, and what the order then says: one that does not answer, one that
// refuses the write credential, one whose outlet does not change, one that stops answering half
// way and so keeps the outlet it switched off; and a device with no cord on record, a PDU without
// a write credential, an order outlets do not take.
func TestOutletFailures(t *testing.T) {
	e := newOutletEnv(t)
	dev := e.plain("st01")
	e.cord(dev, "PSU1", e.pduA, "3")
	e.cord(dev, "PSU2", e.pduA, "4")
	other := e.plain("st02")
	e.cord(other, "PSU1", e.pduB, "5")

	for _, c := range []struct {
		how, class string
		sent       bool
		steps      []string
	}{
		{"silent", Unreachable, false, []string{"outlet_off pdu-a failed"}},
		{"refuses", AuthFailed, false, []string{"outlet_off pdu-a refused"}},
		{"stuck", NotSeen, true, []string{"outlet_off pdu-a/3 done", "read_back pdu-a/3 failed", "outlet_off pdu-a/4 done", "read_back pdu-a/4 failed"}},
		{"half", HalfSwitched, true, []string{"outlet_off pdu-a/3 done", "read_back pdu-a/3 done", "outlet_off pdu-a/4 failed", "outlet_on pdu-a failed"}},
	} {
		e.p.how["192.0.2.41"] = c.how
		for k := range e.p.state {
			e.p.state[k] = "on"
		}
		job := e.start(via(OrderForceOff), dev)
		e.wait(job)
		a := e.actions(job)["st01"]
		if a.State != PowerFailed || a.ErrorClass != c.class || (a.SentAt != nil) != c.sent {
			t.Errorf("%s: %+v", c.how, a)
		}
		if got := e.steps(job); !slices.Equal(got, c.steps) {
			t.Errorf("%s: steps %q", c.how, got)
		}
	}
	e.p.how["192.0.2.41"] = ""

	// No cord: nothing to switch.
	lone := e.plain("st03")
	if a := e.order(via(OrderOn), lone)["st03"]; a.State != PowerFailed || a.ErrorClass != NotConfigured || !strings.Contains(a.ErrorDetail, "no power cable") {
		t.Errorf("%+v", a)
	}
	// A PDU without a credential for switching: nothing goes to any PDU of the device.
	e.give(e.pduB, PurposeSNMPWrite, 0)
	e.cord(dev, "PSU3", e.pduB, "6")
	before := len(e.p.asked)
	job := e.start(via(OrderForceOff), dev)
	e.wait(job)
	if a := e.actions(job)["st01"]; a.State != PowerFailed || a.ErrorClass != NotConfigured || !strings.Contains(a.ErrorDetail, "snmp_write") || a.SentAt != nil {
		t.Errorf("%+v", a)
	}
	if len(e.p.asked) != before {
		t.Errorf("a PDU was asked: %q", e.p.asked[before:])
	}
	// Outlets take no shutdown.
	if _, err := e.m.Power(e.ctx, []int64{other}, via(OrderShutdown), nil, "kim", nil); err == nil {
		t.Error("a shutdown through outlets was taken")
	}
}

// A device on two PDUs is switched by both or by neither. Every PDU is made ready first, its outlets
// found and read, and when one cannot be, the other is sent nothing. When one refuses the order
// itself after the other took it, what went off is switched on again; what cannot be is named, and
// an on that came through one PDU only stays on and is named.
func TestOutletOrdersAcrossPDUs(t *testing.T) {
	e := newOutletEnv(t)
	dev := e.plain("st01")
	e.cord(dev, "PSU1", e.pduA, "3")
	e.cord(dev, "PSU2", e.pduB, "3")
	// reset puts every outlet in state and has pdu-b answer as how.
	reset := func(state, how string) {
		for k := range e.p.state {
			e.p.state[k] = state
		}
		e.p.how["192.0.2.41"], e.p.how["192.0.2.42"] = "", how
	}
	// order gives st01 the order and returns its end and steps.
	order := func(action string) (model.PowerAction, []string) {
		t.Helper()
		job := e.start(via(action), dev)
		e.wait(job)
		return e.actions(job)["st01"], e.steps(job)
	}

	// pdu-b refuses the credential, does not answer, or has no outlet 3 that it switches: pdu-a is
	// made ready and let go, and nothing is sent to either.
	for _, c := range []struct{ how, class, step string }{
		{"refuses", AuthFailed, "outlet_off pdu-b refused"},
		{"silent", Unreachable, "outlet_off pdu-b failed"},
		{"lacks", NotConfigured, "outlet_off pdu-b/3 refused"},
	} {
		reset("on", c.how)
		e.p.lacks["192.0.2.42/3"] = c.how == "lacks"
		prepared, asked := len(e.p.prepared), len(e.p.asked)
		a, steps := order(OrderForceOff)
		if a.State != PowerFailed || a.ErrorClass != c.class || a.SentAt != nil || !strings.Contains(a.ErrorDetail, "nothing was switched") {
			t.Errorf("%s: %+v", c.how, a)
		}
		if !slices.Equal(steps, []string{c.step}) {
			t.Errorf("%s: steps %q", c.how, steps)
		}
		if len(e.p.prepared) != prepared+2 || len(e.p.asked) != asked || e.p.state["192.0.2.41/3"] != "on" {
			t.Errorf("%s: made ready %q, sent %q, pdu-a/3 %s", c.how, e.p.prepared[prepared:], e.p.asked[asked:], e.p.state["192.0.2.41/3"])
		}
	}
	e.p.lacks["192.0.2.42/3"] = false

	// pdu-b was given the credential that only reads as the one that writes: it is made ready and
	// refuses the order. pdu-a/3 went off, and is switched on again.
	reset("on", "readonly")
	a, steps := order(OrderForceOff)
	if a.State != PowerFailed || a.ErrorClass != Permission || a.PowerAfter != "on" || !strings.Contains(a.ErrorDetail, "switched back on: pdu-a/3") {
		t.Errorf("switched back: %+v", a)
	}
	if want := []string{"outlet_off pdu-a/3 done", "read_back pdu-a/3 done", "outlet_off pdu-b/3 refused", "outlet_on pdu-a/3 done"}; !slices.Equal(steps, want) {
		t.Errorf("switched back: steps %q", steps)
	}
	if e.p.state["192.0.2.41/3"] != "on" || e.p.state["192.0.2.42/3"] != "on" {
		t.Errorf("switched back: %v", e.p.state)
	}
	// And pdu-a stops answering after the order: its outlet stays off, and the order says which.
	reset("on", "readonly")
	e.p.how["192.0.2.41"] = "once"
	a, steps = order(OrderForceOff)
	if a.State != PowerFailed || a.ErrorClass != HalfSwitched || !strings.HasPrefix(a.ErrorDetail, "not switched back on: pdu-a/3; ") {
		t.Errorf("left off: %+v", a)
	}
	if !slices.Contains(steps, "outlet_on pdu-a failed") || e.p.state["192.0.2.41/3"] != "off" {
		t.Errorf("left off: steps %q, %v", steps, e.p.state)
	}
	// A cycle: pdu-a/3 came on again by itself, and the machine kept pdu-b's power all along.
	reset("on", "readonly")
	if a, _ = order(OrderForceRestart); a.State != PowerFailed || a.ErrorClass != Permission || !strings.Contains(a.ErrorDetail, "only pdu-a/3 went off and on again") {
		t.Errorf("cycle: %+v", a)
	}
	// On through pdu-a only: the machine runs, and stays on; the order names what came on.
	reset("off", "readonly")
	if a, _ = order(OrderOn); a.State != PowerFailed || a.ErrorClass != HalfSwitched || !strings.HasPrefix(a.ErrorDetail, "switched on: pdu-a/3; ") || e.p.state["192.0.2.41/3"] != "on" {
		t.Errorf("on: %+v %v", a, e.p.state)
	}
}

// Two devices' cables on record in one outlet of a PDU, as 7 and Outlet 7: records from a device
// made a PDU before that was refused. An order through the outlets of one would cut the other, so
// it is refused with the other named, and the list of outlets says so before.
func TestOutletSharedOnRecord(t *testing.T) {
	e := newOutletEnv(t)
	pc := e.device("pdu-c", func(d *model.DeviceInput) {
		d.Kind, d.HostIP, d.SNMPEnabled = "other", ptr("192.0.2.43"), true
	})
	a, b := e.plain("st01"), e.plain("st02")
	e.cord(a, "PSU1", pc, "7")
	e.cord(b, "PSU1", pc, "Outlet 7")
	e.cord(a, "PSU2", e.pduA, "3")
	e.write(func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE devices SET kind = 'pdu' WHERE id = ?", pc)
		return err
	})
	e.give(pc, "snmp", e.readCred)
	e.give(pc, PurposeSNMPWrite, e.writeCred)

	job := e.start(via(OrderForceOff), a)
	e.wait(job)
	act := e.actions(job)["st01"]
	if act.State != PowerFailed || act.ErrorClass != NotConfigured || act.SentAt != nil || !strings.Contains(act.ErrorDetail, "st02 PSU1 is on record in pdu-c outlet Outlet 7 too") {
		t.Errorf("%+v", act)
	}
	if len(e.p.prepared)+len(e.p.asked) != 0 || e.p.state["192.0.2.41/3"] != "on" {
		t.Errorf("a PDU was asked: %q %q", e.p.prepared, e.p.asked)
	}
	list, err := e.s.PowerOutlets(e.ctx, e.s.Read(), []int64{a})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.m.Switchable(e.ctx, list); err != nil || len(list) != 2 {
		t.Fatalf("%+v %v", list, err)
	}
	for _, o := range list {
		if shared := o.PDUName == "pdu-c"; o.Switchable == shared || shared && (!strings.Contains(o.Why, "st02 PSU1") || o.WhyCode != model.SwitchShared || o.SharedWith != "st02 PSU1") {
			t.Errorf("%+v", o)
		}
	}
}

// The outlets are read again after the nodes emptied: a cord moved to another outlet meanwhile
// would have the order cut whatever is plugged there now, so nothing is switched.
func TestOutletsChangedDuringDrain(t *testing.T) {
	e := newOutletEnv(t)
	c := newCluster()
	e.m.SetWorkload(c)
	e.m.powerTimes.drainPoll, e.m.powerTimes.drainUnit = 5*time.Millisecond, time.Millisecond
	dev := e.plain("st01")
	e.cord(dev, "PSU1", e.pduA, "3")
	c.node(dev, "st01")
	c.left["st01"] = []int64{2, 0}
	// While the node empties, someone moves the cord to outlet 4 on record.
	c.onLook = func() {
		e.write(func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE cable_ends SET port = '4' WHERE device_id = ? AND port = '3'", e.pduA)
			return err
		})
	}
	o := via(OrderForceOff)
	o.Options.Drain, o.Options.DrainWait = true, 200
	job := e.start(o, dev)
	e.wait(job)
	a := e.actions(job)["st01"]
	if a.State != PowerFailed || a.ErrorClass != NotConfigured || a.SentAt != nil || !strings.Contains(a.ErrorDetail, "pdu-a/3 before, pdu-a/4 now") {
		t.Errorf("%+v", a)
	}
	if len(e.p.asked) != 0 || e.p.state["192.0.2.41/3"] != "on" || e.p.state["192.0.2.41/4"] != "on" {
		t.Errorf("switched: %q %v", e.p.asked, e.p.state)
	}
	// The node was taken out for nothing, and goes back into work.
	if steps := e.steps(job); !slices.Contains(steps, "outlet_off  refused") || !slices.Contains(steps, "put_back hpc/st01 done") || c.out["st01"] {
		t.Errorf("steps %q, out of work %v", steps, c.out["st01"])
	}
}

// One outlet of a PDU, from its own page: only that outlet, and the PDU stays on in the record.
func TestOneOutlet(t *testing.T) {
	e := newOutletEnv(t)
	dev := e.plain("st01")
	e.cord(dev, "PSU1", e.pduA, "3")
	o := Order{Action: OrderForceOff, Options: model.PowerOptions{Via: model.ViaOutlet, Outlet: "7"}}
	a := e.order(o, e.pduA)["pdu-a"]
	if a.State != PowerConfirmed || a.Outlet != "7" || e.p.state["192.0.2.41/7"] != "off" || e.p.state["192.0.2.41/3"] != "on" {
		t.Fatalf("%+v %v", a, e.p.state)
	}
	var off sql.NullInt64
	if err := e.s.Read().QueryRow("SELECT turned_off_at FROM device_now WHERE device_id = ?", e.pduA).Scan(&off); err != nil && err != sql.ErrNoRows {
		t.Fatal(err)
	}
	if off.Valid {
		t.Error("the PDU is on record as turned off")
	}
	// An outlet of a device that is no PDU, and two PDUs at once, are refused.
	if a := e.order(Order{Action: OrderOn, Options: model.PowerOptions{Via: model.ViaOutlet, Outlet: "1"}}, dev)["st01"]; a.State != PowerFailed || a.ErrorClass != NotConfigured {
		t.Errorf("%+v", a)
	}
	if _, err := e.m.Power(e.ctx, []int64{e.pduA, e.pduB}, o, nil, "kim", nil); err == nil {
		t.Error("one outlet of two PDUs was taken")
	}
	// Drain or put back with one outlet: the PDU has no nodes, and the device in the outlet would
	// be cut while it runs work. Nothing is switched.
	for _, opt := range []model.PowerOptions{
		{Via: model.ViaOutlet, Outlet: "3", Drain: true, DrainWait: 60},
		{Via: model.ViaOutlet, Outlet: "3", PutBack: true},
	} {
		action := map[bool]string{true: OrderForceOff, false: OrderForceRestart}[opt.Drain]
		job := e.start(Order{Action: action, Options: opt}, e.pduA)
		e.wait(job)
		if a := e.actions(job)["pdu-a"]; a.State != PowerFailed || a.ErrorClass != NotConfigured || a.SentAt != nil || !strings.Contains(a.ErrorDetail, "order the device itself") {
			t.Errorf("%+v: %+v", opt, a)
		}
	}
	if e.p.state["192.0.2.41/3"] != "on" {
		t.Error("outlet 3 was switched")
	}
	// Whether outlets can be switched, from the record.
	list, err := e.s.PowerOutlets(e.ctx, e.s.Read(), []int64{dev})
	if err != nil || len(list) != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	if err := e.m.Switchable(e.ctx, list); err != nil || !list[0].Switchable {
		t.Errorf("%+v %v", list, err)
	}
	e.give(e.pduA, PurposeSNMPWrite, 0)
	if err := e.m.Switchable(e.ctx, list); err != nil || list[0].Switchable || !strings.Contains(list[0].Why, "snmp_write") || list[0].WhyCode != model.SwitchNoWriteCredential {
		t.Errorf("%+v %v", list, err)
	}
	// What is wrong of the PDU is a code of its own, which a page has words for.
	pdu, err := e.s.GetDevice(e.ctx, e.s.Read(), e.pduA)
	if err != nil {
		t.Fatal(err)
	}
	quiet := *pdu
	quiet.SNMPEnabled = false
	if code, why := e.m.CanSwitch(e.ctx, &quiet); code != model.SwitchNoSNMP || why == "" {
		t.Errorf("with SNMP off: %s %s", code, why)
	}
	waits := *pdu
	waits.ReachUnconfirmed = true
	if code, _ := e.m.CanSwitch(e.ctx, &waits); code != model.SwitchUnconfirmed {
		t.Errorf("not confirmed: %s", code)
	}
}

// Outlets of a PDU are switched by one order at a time: while one switches outlets of pdu-a, another
// that would is refused before anything is sent, whichever way each reaches it, and an order on
// pdu-b alone goes ahead.
func TestOutletOrdersOnePerPDU(t *testing.T) {
	e := newOutletEnv(t)
	dev := e.plain("st01")
	e.cord(dev, "PSU1", e.pduA, "3")
	both := e.plain("st02")
	e.cord(both, "PSU1", e.pduA, "4")
	e.cord(both, "PSU2", e.pduB, "4")
	other := e.plain("st03")
	e.cord(other, "PSU1", e.pduB, "5")
	// going leaves an order open on a device, as one being carried out is.
	going := func(device int64, way, outlet string) func() {
		e.write(func(tx *sql.Tx) error {
			_, err := tx.Exec("INSERT INTO power_actions (device_id, action, boot_device, boot_always, actor, created_at, via, outlet, drain, drain_wait, put_back) VALUES (?, 'force_off', '', ?, 'kim', 1, ?, ?, ?, 0, ?)", device, false, way, outlet, false, false)
			return err
		})
		return func() {
			e.write(func(tx *sql.Tx) error {
				_, err := tx.Exec("UPDATE power_actions SET finished_at = 2, state = 'confirmed' WHERE finished_at IS NULL")
				return err
			})
		}
	}
	refused := func(what string, ids []int64, o Order, names ...string) {
		t.Helper()
		var busy *store.PowerBusyError
		if _, err := e.m.Power(e.ctx, ids, o, nil, "kim", nil); !errors.As(err, &busy) || !slices.Equal(busy.Names, names) {
			t.Errorf("%s: %v", what, err)
		}
	}
	one := Order{Action: OrderOn, Options: model.PowerOptions{Via: model.ViaOutlet, Outlet: "2"}}

	done := going(e.pduA, model.ViaOutlet, "7")
	refused("a device on the PDU", []int64{dev}, via(OrderOn), "pdu-a")
	refused("a device on it and another", []int64{both}, via(OrderForceOff), "pdu-a")
	if a := e.order(via(OrderForceOff), other)["st03"]; a.State != PowerConfirmed {
		t.Errorf("another PDU: %+v", a)
	}
	done()

	done = going(dev, model.ViaOutlets, "")
	refused("another outlet of the PDU", []int64{e.pduA}, one, "pdu-a")
	refused("a device on both", []int64{both}, via(OrderOn), "pdu-a")
	done()
	// A BMC order going on does not switch outlets. Outlet 2 is on, so nothing needs sending.
	done = going(dev, model.ViaBMC, "")
	if a := e.order(one, e.pduA)["pdu-a"]; a.State != PowerAlready {
		t.Errorf("after a BMC order: %+v", a)
	}
	done()
}

// The nodes of a device are taken out of work before its outlets go off, and put back after they
// come on again.
func TestOutletsWithNodes(t *testing.T) {
	e := newOutletEnv(t)
	c := newCluster()
	e.m.SetWorkload(c)
	e.m.powerTimes.drainPoll, e.m.powerTimes.answerWait, e.m.powerTimes.answerPoll = 5*time.Millisecond, 100*time.Millisecond, 5*time.Millisecond
	e.m.powerTimes.drainUnit = time.Millisecond
	dev := e.plain("st01")
	e.cord(dev, "PSU1", e.pduA, "3")
	c.node(dev, "st01")
	// The machine starts again with each order a PDU is sent.
	c.seen = func(int) NodeSeen {
		e.p.mu.Lock()
		defer e.p.mu.Unlock()
		return NodeSeen{Answers: true, Boot: strconv.Itoa(len(e.p.asked))}
	}
	o := via(OrderForceRestart)
	o.Options.Drain, o.Options.DrainWait, o.Options.PutBack = true, 200, true
	job := e.start(o, dev)
	e.wait(job)
	if a := e.actions(job)["st01"]; a.State != PowerConfirmed {
		t.Fatalf("%+v", a)
	}
	steps := e.steps(job)
	if len(steps) < 3 || steps[0] != "drain hpc/st01 done" || !slices.Contains(steps, "outlet_cycle pdu-a/3 done") || steps[len(steps)-1] != "put_back hpc/st01 done" {
		t.Errorf("steps %q", steps)
	}
	// Switched on with a power supply that had power all along, the machine does not start again,
	// and its node goes back as soon as it answers.
	two := e.plain("st02")
	e.cord(two, "PSU1", e.pduA, "5")
	e.cord(two, "PSU2", e.pduB, "5")
	e.p.mu.Lock()
	e.p.state["192.0.2.42/5"] = "off"
	e.p.mu.Unlock()
	c.node(two, "st02")
	c.out["st02"] = true
	c.seen = func(int) NodeSeen { return NodeSeen{Answers: true, Boot: "2026-12-01T08:00:00"} }
	on := via(OrderOn)
	on.Options.PutBack = true
	job = e.start(on, two)
	e.wait(job)
	if steps := e.steps(job); e.actions(job)["st02"].State != PowerConfirmed || !slices.Contains(steps, "put_back hpc/st02 done") {
		t.Errorf("%+v, steps %q", e.actions(job)["st02"], steps)
	}
	// With every supply off before, it starts, and the same cluster has it wait.
	e.p.mu.Lock()
	e.p.state["192.0.2.41/5"], e.p.state["192.0.2.42/5"] = "off", "off"
	e.p.mu.Unlock()
	c.out["st02"] = true
	job = e.start(on, two)
	e.wait(job)
	if steps := e.steps(job); !slices.Contains(steps, "put_back hpc/st02 timeout") || !c.out["st02"] {
		t.Errorf("steps %q", steps)
	}
}
