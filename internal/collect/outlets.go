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

// OutletSwitcher switches outlets of a PDU and reads them back, in two steps: PrepareOutlets
// reaches the PDU, finds the outlets among those it switches and reads their states, and the
// PreparedOutlets it gives send the order. write reaches the PDU with the credential that may
// set, read with the one that reads, to tell a refused credential from a PDU that does not
// answer. The SNMP reader is one.
type OutletSwitcher interface {
	PrepareOutlets(ctx context.Context, write, read SNMPTarget, outlets []string, order string) (PreparedOutlets, error)
}

// PreparedOutlets is a PDU ready to be sent an order, with nothing sent yet. Switch or Close is
// called, once.
type PreparedOutlets interface {
	// Outlets are the outlets as they were read: the state of each before, its wait off in a
	// cycle, and in Err why the PDU cannot switch one.
	Outlets() []OutletResult
	// Switch sends the order and reads the outlets back; the error is a PDU that could not be
	// told anything at all.
	Switch(ctx context.Context) ([]OutletResult, error)
	// Close lets the PDU go with nothing sent.
	Close()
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
		// Another device's cable in one of these outlets, however it spells the outlet, would
		// lose its power too, and nothing would name it: the records are put right first.
		shared, err := m.store.OutletSharers(ctx, q, cords)
		if err != nil {
			return nil, &Error{Class: Internal, Detail: "reading the power cables", Err: err}
		}
		if len(shared) > 0 {
			return nil, Errorf(NotConfigured, "%s; switching would cut them too, so put the power cables right first; nothing was switched", sharedWords(shared))
		}
	}
	for _, g := range groups {
		g.standin, g.write, g.read, g.err = m.reachPDU(ctx, q, g.pdu)
	}
	return groups, nil
}

// sharedWords names the other devices' cables in the outlets of a device's own, in a sentence.
func sharedWords(shared []store.OutletSharer) string {
	var why []string
	for _, x := range shared {
		why = append(why, fmt.Sprintf("%s %s is on record in %s outlet %s too, where %s %s is", x.Device, x.Port, x.Cord.PDUName, x.Outlet, x.Cord.DeviceName, x.Cord.DevicePort))
	}
	return joinWhy(why)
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

// CanSwitch says why an order cannot switch the outlets of a PDU, as one of model.Switch* and in a
// sentence, from what is on record: the PDU is not asked. Both are empty when it can.
func (m *Manager) CanSwitch(ctx context.Context, pdu *model.Device) (code, why string) {
	if pdu.Kind != "pdu" {
		return model.SwitchUnsupported, pdu.Name + " is not a PDU"
	}
	if _, _, _, err := m.reachPDU(ctx, m.store.Read(), pdu); err != nil {
		return switchCode(err), err.Error()
	}
	return "", ""
}

// switchCode is why a PDU cannot be reached for an order, as one of model.Switch*.
func switchCode(err error) string {
	var e *Error
	if errors.As(err, &e) && e.Missing != "" {
		return e.Missing
	}
	switch ClassOf(err) {
	case NoUDP:
		return model.SwitchNoUDP
	case ReachUnconfirmed:
		return model.SwitchUnconfirmed
	case Unsupported:
		return model.SwitchUnsupported
	}
	return model.SwitchOther
}

// Switchable says of each outlet whether an order can switch it, as CanSwitch does of its PDU.
func (m *Manager) Switchable(ctx context.Context, list []model.PowerOutlet) error {
	why := map[int64][2]string{}
	for i := range list {
		o := &list[i]
		w, ok := why[o.PDUID]
		if !ok {
			pdu, err := m.store.GetDevice(ctx, m.store.Read(), o.PDUID)
			if err != nil {
				return err
			}
			w[0], w[1] = m.CanSwitch(ctx, pdu)
			why[o.PDUID] = w
		}
		o.Switchable, o.WhyCode, o.Why = w[0] == "", w[0], w[1]
	}
	// An outlet where another device's cable is on record too is refused by an order, and is
	// said so here first.
	shared, err := m.store.OutletSharers(ctx, m.store.Read(), list)
	if err != nil {
		return err
	}
	for _, x := range shared {
		for i := range list {
			if o := &list[i]; o.Switchable && o.DeviceID == x.Cord.DeviceID && o.PDUID == x.Cord.PDUID && o.Outlet == x.Cord.Outlet {
				o.Switchable, o.WhyCode, o.SharedWith = false, model.SwitchShared, x.Device+" "+x.Port
				o.Why = o.SharedWith + " is on record in this outlet too"
			}
		}
	}
	return nil
}

// standinPrepared is a PDU of the example made ready for an order: there is nothing to reach, and
// it switches in memory when told.
type standinPrepared struct {
	so      StandinOutlets
	pdu     *model.Device
	outlets []string
	order   string
}

// Outlets are the outlets by their names only: the example's PDUs say the rest as they switch.
func (p *standinPrepared) Outlets() []OutletResult {
	out := make([]OutletResult, len(p.outlets))
	for i, o := range p.outlets {
		out[i].Outlet = o
	}
	return out
}

// Switch switches the outlets in memory.
func (p *standinPrepared) Switch(ctx context.Context) ([]OutletResult, error) {
	return p.so.SwitchOutlets(ctx, p.pdu, p.outlets, p.order)
}

// Close has nothing to let go.
func (p *standinPrepared) Close() {}

// snmpTurn waits for a turn inside the limit on devices talked to over SNMP at once; done gives
// it back.
func (m *Manager) snmpTurn(ctx context.Context) (done func(), err error) {
	if err := m.snmpLimit.acquire(ctx, func() int { return m.setting(SettingSNMPConcurrency, DefaultSNMPConcurrency) }); err != nil {
		return nil, &Error{Class: Timeout, Detail: "stopped while waiting for a turn", Err: err}
	}
	return m.snmpLimit.release, nil
}

// preparePDU makes one PDU ready to be sent the order for outlets: reached with the credential for
// writing, the outlets found among those it switches, and their states read. The turn is given
// back before the order is sent, as the other PDUs of the order wait for theirs meanwhile.
func (m *Manager) preparePDU(ctx context.Context, g *pduOutlets, outlets []string, order string) (PreparedOutlets, error) {
	if g.standin != nil {
		return &standinPrepared{so: g.standin, pdu: g.pdu, outlets: outlets, order: order}, nil
	}
	done, err := m.snmpTurn(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	var p PreparedOutlets
	err = m.guard(g.pdu.ID, func() (err error) {
		p, err = m.snmp.(OutletSwitcher).PrepareOutlets(ctx, g.write, g.read, outlets, order)
		return err
	})
	return p, err
}

// switchPrepared sends a PDU that was made ready its order, in a turn of its own.
func (m *Manager) switchPrepared(ctx context.Context, g *pduOutlets, p PreparedOutlets) ([]OutletResult, error) {
	if g.standin == nil {
		done, err := m.snmpTurn(ctx)
		if err != nil {
			// Stopped while waiting: nothing went to this PDU.
			p.Close()
			return nil, err
		}
		defer done()
	}
	var res []OutletResult
	err := m.guard(g.pdu.ID, func() (err error) {
		res, err = p.Switch(ctx)
		return err
	})
	return res, err
}

// prepareAll makes every PDU of an order ready at once, and gives them back only when each one is:
// it took the credential for writing, it switches outlets, and every outlet of the order is among
// them. Otherwise they are all let go with nothing sent, a step says why of each that was not
// ready, and the error is the order's failure: a device whose outlets on one PDU went off while
// another PDU refused would run on its other cords, with no spare, and not be off.
func (m *Manager) prepareAll(ctx context.Context, s *stepper, groups []*pduOutlets, order string) ([]PreparedOutlets, error) {
	prep := make([]PreparedOutlets, len(groups))
	errs := make([]error, len(groups))
	var wg sync.WaitGroup
	for i, g := range groups {
		wg.Add(1)
		go func() {
			defer wg.Done()
			prep[i], errs[i] = m.preparePDU(ctx, g, g.outlets, order)
		}()
	}
	wg.Wait()
	var first error
	var why []string
	for i, g := range groups {
		if errs[i] != nil {
			// The PDU as a whole: it does not answer, refuses the credential, or switches nothing.
			s.step(ctx, stepOf(order), g.pdu.Name, stateOf(errs[i]), errs[i].Error())
			first = cmp.Or(first, errs[i])
			why = append(why, g.pdu.Name+": "+errs[i].Error())
			continue
		}
		// An outlet of the order that the PDU does not switch.
		for _, r := range prep[i].Outlets() {
			if r.Err != nil {
				target := g.pdu.Name + "/" + r.Outlet
				s.step(ctx, stepOf(order), target, stateOf(r.Err), r.Err.Error())
				first = cmp.Or[error](first, r.Err)
				why = append(why, target+": "+r.Err.Error())
			}
		}
	}
	if first == nil {
		return prep, nil
	}
	closeAll(prep)
	return nil, &Error{Class: ClassOf(first), Detail: joinWhy(why) + "; nothing was switched"}
}

// closeAll lets PDUs that were made ready go, with nothing sent.
func closeAll(prep []PreparedOutlets) {
	for _, p := range prep {
		if p != nil {
			p.Close()
		}
	}
}

// joinWhy is reasons in one sentence, the first three and how many more.
func joinWhy(why []string) string {
	if len(why) > 3 {
		why = append(why[:3:3], fmt.Sprintf("and %d more", len(why)-3))
	}
	return strings.Join(why, "; ")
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
// says so, then every PDU made ready, then the order to all of them at once, and each outlet read
// back. Nothing is sent unless every PDU was made ready. The PDUs are given the order together, so
// that the outlets of a device on two of them are off at the same time in a cycle, for as long as
// the shorter of their waits off.
func (m *Manager) throughOutlets(ctx context.Context, a *model.PowerAction) (out outcome, _ *model.Device, _ []*pduOutlets) {
	if err := m.store.Write(ctx, func(tx *sql.Tx) error { return m.store.RunPowerAction(ctx, tx, a.ID) }); err != nil {
		return fail(&Error{Class: Internal, Detail: "writing the order down", Err: err}), nil, nil
	}
	m.changed(a)
	order := outletOrder(a.Action)
	if order == "" {
		return fail(Errorf(Unsupported, "an outlet is switched on, off, or off and on again; it takes no other order")), nil, nil
	}
	// One outlet's order is the PDU's, a node of no cluster: a drain would find nothing to take
	// out of work and cut a node that still runs. The API refuses it; this is the same rule where
	// the outlet is switched.
	if a.Via == model.ViaOutlet && (a.Drain || a.PutBack) {
		return fail(Errorf(NotConfigured, "one outlet of a PDU is switched without taking nodes out of work or putting them back: order the device itself through its outlets to drain it first; nothing was switched")), nil, nil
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
	// Whichever way it ends, an order that switched nothing puts back the nodes it took out.
	defer func() { out = w.giveBack(ctx, out) }()
	if a.Drain && endsWork(a.Action) {
		// The PDUs are made ready once before the nodes are taken out of work, so that one that
		// cannot take the order is found before the nodes empty for nothing; and let go, as the
		// wait can take hours.
		prep, err := m.prepareAll(ctx, s, groups, order)
		if err != nil {
			return fail(err), d, nil
		}
		closeAll(prep)
		// takeOut keeps in took the nodes it took out, also those before one that failed.
		if err := w.takeOut(ctx); err != nil {
			return fail(err), d, nil
		}
		// The wait can take a day, and the power cables are records that anyone who may write
		// changes, as a technician may move a cord meanwhile: the outlets are read again, and an
		// order whose outlets are not those it read before the wait switches nothing.
		again, err := m.outletsOf(ctx, d, a)
		if err != nil {
			return fail(err), d, nil
		}
		if was, now := outletList(groups), outletList(again); was != now {
			err := Errorf(NotConfigured, "the power cables changed while the nodes emptied: %s before, %s now; nothing was switched", was, now)
			s.step(ctx, stepOf(order), "", model.StepRefused, err.Detail)
			return fail(err), d, nil
		}
		// The PDUs as they are now, with the credentials they have now.
		groups = again
		for _, g := range groups {
			if g.err != nil {
				s.step(ctx, stepOf(order), g.pdu.Name, stateOf(g.err), g.err.Error())
				return fail(g.err), d, nil
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return fail(err), d, nil
	}
	// The nodes to put back are looked at before any PDU is held or told anything.
	w.lookBefore(ctx)
	// Every PDU ready, or none is sent anything.
	prep, err := m.prepareAll(ctx, s, groups, order)
	if err != nil {
		return fail(err), d, nil
	}
	a.Source = SourceOutlets
	if err := m.store.Write(ctx, func(tx *sql.Tx) error { return m.store.SendPowerAction(ctx, tx, a) }); err != nil {
		// Not written down, not sent.
		closeAll(prep)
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
			results[i], errs[i] = m.switchPrepared(ctx, g, prep[i])
		}()
	}
	wg.Wait()
	out, switched := m.outletOutcome(ctx, s, groups, results, errs, order)
	if out.state == PowerFailed && len(switched) > 0 && ctx.Err() == nil {
		// Some outlets of the device were switched and others not.
		out = m.leftSwitched(ctx, s, groups, results, order, switched, out)
	}
	if !anySent(results) {
		// No PDU was sent anything, as all were as asked or none took it: the order did not go
		// out after all.
		a.SentAt = nil
	}
	if a.PutBack && startsAgain(a.Action) && (out.state == PowerConfirmed || out.state == PowerAlready) && ctx.Err() == nil {
		w.putBack(ctx, w.took, startedAgain(results, order, out))
	}
	return out, d, groups
}

// startedAgain tells whether an outlet order that was done started its machine: a cycle that went
// out does, and so does switching on a machine none of whose outlets was on before. One that had
// an outlet on already ran on it all along, as a machine with two power supplies does.
func startedAgain(results [][]OutletResult, order string, out outcome) bool {
	if out.state != PowerConfirmed || !anySent(results) {
		// Nothing went out, or not as asked.
		return false
	}
	if order != OutletOn {
		// A cycle took the power of every outlet of the device away.
		return true
	}
	for _, rs := range results {
		for _, r := range rs {
			if r.Before == OutletOn {
				// It had power from this outlet before the order.
				return false
			}
		}
	}
	return true
}

// outletList is the outlets of an order as PDU/outlet, in the order outletsOf gives them, to tell
// whether two readings of them are the same.
func outletList(groups []*pduOutlets) string {
	var list []string
	for _, g := range groups {
		for _, o := range g.outlets {
			list = append(list, g.pdu.Name+"/"+o)
		}
	}
	return strings.Join(list, ", ")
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
// switched are the outlets, as PDU/outlet, that the order switched as it asked.
func (m *Manager) outletOutcome(ctx context.Context, s *stepper, groups []*pduOutlets, results [][]OutletResult, errs []error, order string) (outcome, []string) {
	var before, after, switched []string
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
			} else if r.Sent {
				switched = append(switched, target)
			}
		}
	}
	out := outcome{before: powerOf(before), after: powerOf(after)}
	switch {
	case first != nil:
		out.state, out.class = PowerFailed, ClassOf(first)
		out.detail = joinWhy(why)
	case !sent:
		out.state = PowerAlready
	default:
		out.state = PowerConfirmed
	}
	return out, switched
}

// leftSwitched is the end of an order that switched some outlets of a device and not the others.
// What an off or a cycle left off is switched on again, as the device was before: it runs on its
// other cords, with no spare while one is off, and it is not off nor restarted. An on is left as
// it is: the machine runs now, and cutting it again would end what it started. Whatever is left
// switched is named in the detail, with a class of its own.
func (m *Manager) leftSwitched(ctx context.Context, s *stepper, groups []*pduOutlets, results [][]OutletResult, order string, switched []string, out outcome) outcome {
	if order == OutletOn {
		out.class = HalfSwitched
		out.detail = "switched on: " + strings.Join(switched, ", ") + "; " + out.detail
		return out
	}
	var back, left, after []string
	for i, g := range groups {
		// The outlets of this PDU that went off, or may have: those the order went out to that
		// were not read back on.
		var off []string
		for _, r := range results[i] {
			if r.Sent && r.After != OutletOn {
				off = append(off, r.Outlet)
				continue
			}
			after = append(after, cmp.Or(r.After, r.Before))
		}
		if len(off) == 0 {
			continue
		}
		p, err := m.preparePDU(ctx, g, off, OutletOn)
		var res []OutletResult
		if err == nil {
			res, err = m.switchPrepared(ctx, g, p)
		}
		if err != nil {
			s.step(ctx, model.StepOutletOn, g.pdu.Name, stateOf(err), "switching back on what the order switched off: "+err.Error())
			for _, o := range off {
				left = append(left, g.pdu.Name+"/"+o)
			}
			continue
		}
		for _, r := range res {
			target := g.pdu.Name + "/" + r.Outlet
			switch {
			case r.Err == nil && r.After == OutletOn:
				state := model.StepDone
				if !r.Sent {
					state = model.StepAlready
				}
				s.step(ctx, model.StepOutletOn, target, state, "switched back on, as the order did not switch every outlet of "+s.device)
				back = append(back, target)
			case r.Err != nil:
				s.step(ctx, model.StepOutletOn, target, stateOf(r.Err), "switching back on: "+r.Err.Error())
				left = append(left, target)
			default:
				s.step(ctx, model.StepOutletOn, target, model.StepFailed, "switching back on: "+readDetail(r))
				left = append(left, target)
			}
			after = append(after, r.After)
		}
	}
	out.after = powerOf(after)
	switch {
	case len(left) > 0:
		// Still switched, or not known: the device is not as it was, and the detail says where.
		out.class = HalfSwitched
		out.detail = "not switched back on: " + strings.Join(left, ", ") + "; " + out.detail
	case len(back) > 0:
		out.detail += "; switched back on: " + strings.Join(back, ", ")
	default:
		// A cycle whose outlets came on again by themselves: the machine kept the power of the
		// others, and did not restart.
		out.detail += "; only " + strings.Join(switched, ", ") + " went off and on again"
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
