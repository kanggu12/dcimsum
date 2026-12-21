package collect

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Orders through the outlets of PDUs: a device without a BMC is switched by every outlet its power
// cables go to, a device with one can be too, and a PDU's own outlet can be switched alone. The PDU
// is reached over SNMP with a credential for writing (the purpose snmp_write), apart from the one
// that reads it.

// The orders to outlets.
const (
	OutletOn    = "on"
	OutletOff   = "off"
	OutletCycle = "cycle"
)

// SourceOutlets is the source of an order that went through outlets.
const SourceOutlets = "snmp"

// OutletResult is what became of one outlet.
type OutletResult struct {
	// Outlet is the outlet as it was asked for.
	Outlet string
	// Before and After are its state, on or off, before the order and at the end; empty when the
	// PDU did not say.
	Before, After string
	// Sent is that the order went out to the PDU.
	Sent bool
	// Wait is how long the PDU keeps it off in a cycle.
	Wait time.Duration
	// Err is why it is not as it was asked to be; nil when it is.
	Err *Error
}

// OutletSwitcher switches outlets of a PDU and reads them back: write reaches the PDU with the
// credential that may set, read with the one that reads, to tell a refused credential from a PDU
// that does not answer. The SNMP reader is one.
type OutletSwitcher interface {
	SwitchOutlets(ctx context.Context, write, read SNMPTarget, outlets []string, order string) ([]OutletResult, error)
}

// StandinOutlets switches the outlets of a PDU of the example, in memory.
type StandinOutlets interface {
	SwitchOutlets(ctx context.Context, pdu *model.Device, outlets []string, order string) ([]OutletResult, error)
}

// OutletOrders are the orders that outlets carry out: on, off, and off then on again. An outlet
// cannot ask an operating system to shut down, nor set a boot device.
var OutletOrders = []string{OrderOn, OrderForceOff, OrderForceRestart}

// outletOrder is what an order does to outlets.
func outletOrder(action string) string {
	switch action {
	case OrderOn:
		return OutletOn
	case OrderForceOff:
		return OutletOff
	case OrderForceRestart:
		return OutletCycle
	}
	return ""
}

// stepOf is the step that an order to outlets writes for each.
func stepOf(order string) string {
	return map[string]string{OutletOn: model.StepOutletOn, OutletOff: model.StepOutletOff, OutletCycle: model.StepOutletCycle}[order]
}

// pduOutlets are the outlets of one PDU that an order switches, and how the PDU is reached.
type pduOutlets struct {
	pdu     *model.Device
	outlets []string
	// standin switches a PDU of the example; write and read reach a real one otherwise.
	standin     StandinOutlets
	write, read SNMPTarget
	// err is why the PDU cannot be reached, found before anything is switched.
	err error
}

// outletsOf finds the outlets an order switches, grouped by PDU in the order of their names: those
// that the device's power cables go to, or the one outlet of a PDU named in the order.
func (m *Manager) outletsOf(ctx context.Context, d *model.Device, a *model.PowerAction) ([]*pduOutlets, error) {
	q := m.store.Read()
	var groups []*pduOutlets
	if a.Via == model.ViaOutlet {
		if d.Kind != "pdu" {
			return nil, Errorf(NotConfigured, "%s is not a PDU, and has no outlets of its own", d.Name)
		}
		groups = []*pduOutlets{{pdu: d, outlets: []string{a.Outlet}}}
	} else {
		cords, err := m.store.PowerOutlets(ctx, q, []int64{d.ID})
		if err != nil {
			return nil, &Error{Class: Internal, Detail: "reading the power cables", Err: err}
		}
		at := map[int64]*pduOutlets{}
		for _, c := range cords {
			g := at[c.PDUID]
			if g == nil {
				pdu, err := m.store.GetDevice(ctx, q, c.PDUID)
				if err != nil {
					return nil, &Error{Class: Internal, Detail: "reading the PDU " + c.PDUName, Err: err}
				}
				g = &pduOutlets{pdu: pdu}
				at[c.PDUID] = g
				groups = append(groups, g)
			}
			if !slices.Contains(g.outlets, c.Outlet) {
				g.outlets = append(g.outlets, c.Outlet)
			}
		}
		if len(groups) == 0 {
			return nil, Errorf(NotConfigured, "%s has no power cable on record that goes to an outlet of a PDU", d.Name)
		}
	}
	for _, g := range groups {
		g.standin, g.write, g.read, g.err = m.reachPDU(ctx, q, g.pdu)
	}
	return groups, nil
}

// reachPDU works out how an order reaches a PDU: in memory for one of the example, or over SNMP
// with its credential for writing beside the one for reading.
func (m *Manager) reachPDU(ctx context.Context, q store.Querier, pdu *model.Device) (StandinOutlets, SNMPTarget, SNMPTarget, error) {
	if m.standin != nil && m.standin.Covers(ctx, pdu) {
		if so, ok := m.standin.(StandinOutlets); ok {
			return so, SNMPTarget{}, SNMPTarget{}, nil
		}
		return nil, SNMPTarget{}, SNMPTarget{}, Errorf(Unsupported, "%s is a PDU of the example, which switches nothing", pdu.Name)
	}
	if pdu.ReachUnconfirmed {
		return nil, SNMPTarget{}, SNMPTarget{}, unconfirmed(pdu)
	}
	if _, ok := m.snmp.(OutletSwitcher); !ok {
		return nil, SNMPTarget{}, SNMPTarget{}, Errorf(Unsupported, "this server cannot switch the outlets of PDUs")
	}
	read, _, err := m.resolveSNMP(ctx, q, pdu)
	if err != nil {
		return nil, SNMPTarget{}, SNMPTarget{}, err
	}
	write, _, err := m.resolveSNMPAs(ctx, q, pdu, PurposeSNMPWrite)
	if err != nil {
		return nil, SNMPTarget{}, SNMPTarget{}, err
	}
	return nil, write, read, nil
}

// CanSwitch says whether an order can switch the outlets of a PDU, and why not, from what is on
// record: the PDU is not asked.
func (m *Manager) CanSwitch(ctx context.Context, pdu *model.Device) (bool, string) {
	if pdu.Kind != "pdu" {
		return false, pdu.Name + " is not a PDU"
	}
	if _, _, _, err := m.reachPDU(ctx, m.store.Read(), pdu); err != nil {
		return false, err.Error()
	}
	return true, ""
}

// Switchable says of each outlet whether an order can switch it, as CanSwitch does of its PDU.
func (m *Manager) Switchable(ctx context.Context, list []model.PowerOutlet) error {
	why := map[int64]string{}
	for i := range list {
		o := &list[i]
		w, ok := why[o.PDUID]
		if !ok {
			pdu, err := m.store.GetDevice(ctx, m.store.Read(), o.PDUID)
			if err != nil {
				return err
			}
			_, w = m.CanSwitch(ctx, pdu)
			why[o.PDUID] = w
		}
		o.Switchable, o.Why = w == "", w
	}
	return nil
}

// switchPDU gives one PDU the order for its outlets, inside the limit on devices talked to over
// SNMP at once.
func (m *Manager) switchPDU(ctx context.Context, g *pduOutlets, order string) ([]OutletResult, error) {
	if g.standin != nil {
		return g.standin.SwitchOutlets(ctx, g.pdu, g.outlets, order)
	}
	if err := m.snmpLimit.acquire(ctx, func() int { return m.setting(SettingSNMPConcurrency, DefaultSNMPConcurrency) }); err != nil {
		return nil, &Error{Class: Timeout, Detail: "stopped while waiting for a turn", Err: err}
	}
	defer m.snmpLimit.release()
	var res []OutletResult
	err := m.guard(g.pdu.ID, func() (err error) {
		res, err = m.snmp.(OutletSwitcher).SwitchOutlets(ctx, g.write, g.read, g.outlets, order)
		return err
	})
	return res, err
}

// carryOutOutlets does an order through outlets and writes how it went.
func (m *Manager) carryOutOutlets(ctx context.Context, a *model.PowerAction) {
	var out outcome
	var d *model.Device
	var groups []*pduOutlets
	err := m.guard(a.DeviceID, func() error {
		out, d, groups = m.throughOutlets(ctx, a)
		return nil
	})
	if err != nil {
		out = fail(err)
	}
	if ctx.Err() != nil {
		out = stopped(ctx, a, out)
	}
	a.State, a.PowerBefore, a.PowerAfter, a.ErrorClass, a.ErrorDetail = out.state, out.before, out.after, out.class, out.detail
	a.Source = SourceOutlets
	m.endPower(a)
	if a.SentAt == nil || ctx.Err() != nil {
		return
	}
	// The PDUs are read again at once, so that their pages show their outlets as they are now; and
	// the device's BMC, where it has one, says whether the machine is on.
	for _, g := range groups {
		m.collectOne(ctx, g.pdu.ID, SourceSNMP, Status, a.JobID, true, true)
	}
	if d != nil && a.Via == model.ViaOutlets && hasWay(d, SourceBMC) {
		m.collectOne(ctx, a.DeviceID, SourceBMC, Status, a.JobID, true, true)
	}
}

// throughOutlets carries an order out through outlets: the nodes out of work first where the order
// says so, then the order to every PDU at once, and each outlet read back. The PDUs are given the
// order together, so that the outlets of a device on two of them are off at the same time in a
// cycle, for as long as the shorter of their waits off.
func (m *Manager) throughOutlets(ctx context.Context, a *model.PowerAction) (outcome, *model.Device, []*pduOutlets) {
	if err := m.store.Write(ctx, func(tx *sql.Tx) error { return m.store.RunPowerAction(ctx, tx, a.ID) }); err != nil {
		return fail(&Error{Class: Internal, Detail: "writing the order down", Err: err}), nil, nil
	}
	m.changed(a)
	order := outletOrder(a.Action)
	if order == "" {
		return fail(Errorf(Unsupported, "an outlet is switched on, off, or off and on again; it takes no other order")), nil, nil
	}
	d, err := m.store.GetDevice(ctx, m.store.Read(), a.DeviceID)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			err = &Error{Class: Internal, Detail: "reading the device", Err: err}
		}
		return fail(err), nil, nil
	}
	groups, err := m.outletsOf(ctx, d, a)
	if err != nil {
		return fail(err), d, nil
	}
	s := &stepper{m: m, a: a, device: d.Name}
	// A PDU that cannot be reached stops the order before anything is switched: half of a device's
	// outlets off would leave it on its other cords.
	for _, g := range groups {
		if g.err != nil {
			s.step(ctx, stepOf(order), g.pdu.Name, stateOf(g.err), g.err.Error())
			return fail(g.err), d, nil
		}
	}
	w := &work{hand: &hand{m: m, d: d}, a: a}
	if a.Drain && endsWork(a.Action) {
		nodes, _ := w.nodesNow(ctx)
		if err := w.takeOut(ctx); err != nil {
			return fail(err), d, nil
		}
		w.took = nodes
	}
	if err := ctx.Err(); err != nil {
		return fail(err), d, nil
	}
	a.Source = SourceOutlets
	if err := m.store.Write(ctx, func(tx *sql.Tx) error { return m.store.SendPowerAction(ctx, tx, a) }); err != nil {
		// Not written down, not sent.
		return fail(&Error{Class: Internal, Detail: "writing the order down", Err: err}), d, nil
	}
	m.changed(a)
	results := make([][]OutletResult, len(groups))
	errs := make([]error, len(groups))
	var wg sync.WaitGroup
	for i, g := range groups {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = m.switchPDU(ctx, g, order)
		}()
	}
	wg.Wait()
	out := m.outletOutcome(ctx, s, groups, results, errs, order)
	if !anySent(results) {
		// No PDU was sent anything, as all were as asked or none took it: the order did not go
		// out after all.
		a.SentAt = nil
	}
	if a.PutBack && startsAgain(a.Action) && (out.state == PowerConfirmed || out.state == PowerAlready) && ctx.Err() == nil {
		w.putBack(ctx, w.took)
	}
	return out, d, groups
}

// anySent tells whether any outlet was sent the order.
func anySent(results [][]OutletResult) bool {
	for _, rs := range results {
		for _, r := range rs {
			if r.Sent {
				return true
			}
		}
	}
	return false
}

// outletOutcome writes a step for each outlet, the order and its reading back, and says how the
// order ended: as asked when every outlet is, and a failure with the first reason otherwise.
func (m *Manager) outletOutcome(ctx context.Context, s *stepper, groups []*pduOutlets, results [][]OutletResult, errs []error, order string) outcome {
	var before, after []string
	var first error
	var why []string
	sent := false
	for i, g := range groups {
		if errs[i] != nil {
			s.step(ctx, stepOf(order), g.pdu.Name, stateOf(errs[i]), errs[i].Error())
			first = cmp.Or(first, errs[i])
			why = append(why, g.pdu.Name+": "+errs[i].Error())
			continue
		}
		for _, r := range results[i] {
			target := g.pdu.Name + "/" + r.Outlet
			switch {
			case r.Sent:
				sent = true
				detail := ""
				if r.Wait > 0 {
					detail = "the PDU keeps it off for " + seconds(r.Wait)
				}
				s.step(ctx, stepOf(order), target, model.StepDone, detail)
			case r.Err == nil:
				s.step(ctx, stepOf(order), target, model.StepAlready, "it was "+r.Before+" already")
			default:
				s.step(ctx, stepOf(order), target, stateOf(r.Err), r.Err.Error())
			}
			// What was sent is read back: as asked, or why not.
			if r.Sent {
				state, detail := model.StepDone, readDetail(r)
				if r.Err != nil {
					state, detail = stateOf(r.Err), r.Err.Error()
				}
				s.step(ctx, model.StepReadBack, target, state, detail)
			}
			before, after = append(before, r.Before), append(after, r.After)
			if r.Err != nil {
				first = cmp.Or[error](first, r.Err)
				why = append(why, target+": "+r.Err.Error())
			}
		}
	}
	out := outcome{before: powerOf(before), after: powerOf(after)}
	switch {
	case first != nil:
		out.state, out.class = PowerFailed, ClassOf(first)
		if len(why) > 3 {
			why = append(why[:3], fmt.Sprintf("and %d more", len(why)-3))
		}
		out.detail = strings.Join(why, "; ")
	case !sent:
		out.state = PowerAlready
	default:
		out.state = PowerConfirmed
	}
	return out
}

// readDetail is what reading an outlet back found, in words.
func readDetail(r OutletResult) string {
	if r.Before == "" || r.Before == r.After {
		return "it is " + cmp.Or(r.After, "in no state the PDU says")
	}
	return "it was " + r.Before + " and is " + r.After
}

// powerOf is the power of a device from the states of its outlets: on while any is on, off when all
// are, and empty when the PDUs did not say.
func powerOf(states []string) string {
	known := 0
	for _, st := range states {
		if st == OutletOn {
			return "on"
		}
		if st == OutletOff {
			known++
		}
	}
	if known > 0 && known == len(states) {
		return "off"
	}
	return ""
}
