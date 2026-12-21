package snmp

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gosnmp/gosnmp"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// Switching the outlets of a PDU: on, off, and off then on again. This is the one place where
// dcimsum sets anything over SNMP, with the credential for writing, and only when someone gives the
// order. Each maker has its own objects for it:
//
//   - APC, PowerNet-MIB 4.5.8: rPDU2OutletSwitchedControlCommand (1.3.6.1.4.1.318.1.1.26.9.2.4.1.5)
//     with immediateOn(1), immediateOff(2) and immediateReboot(3), whose wait off is
//     rPDU2OutletSwitchedConfigRebootDuration (26.9.2.1.1.7); the state is
//     rPDU2OutletSwitchedStatusState (26.9.2.3.1.5), off(1) and on(2). The units from before rPDU2:
//     rPDUOutletControlOutletCommand (12.3.3.1.1.4) with the same numbers, the wait in
//     rPDUOutletConfigRebootDuration (12.3.4.1.1.6), the state in rPDUOutletStatusOutletState
//     (12.3.5.1.1.4), on(1) and off(2).
//   - Raritan, PDU2-MIB 202410070000Z: switchingOperation (1.3.6.1.4.1.13742.6.4.1.2.1.2) with off(0),
//     on(1) and cycle(2), whose wait off is outletPowerCyclingPowerOffPeriod (6.3.5.3.1.12); the
//     state is outletSwitchingState (6.4.1.2.1.3), on(7) and off(8).
//
// The off and on of a cycle is left to the PDU, which waits as long as it was set to for each outlet:
// were dcimsum to send the two halves itself, a server stopped in between would leave the outlet off.

// The orders to outlets, as the collector names them.
const (
	OutletOn    = collect.OutletOn
	OutletOff   = collect.OutletOff
	OutletCycle = collect.OutletCycle
)

// OutletResult is what became of one outlet (collect.OutletResult).
type OutletResult = collect.OutletResult

// PrepareOutlets is PrepareOutlets with the times of real PDUs, for the collector's orders.
func (r *Reader) PrepareOutlets(ctx context.Context, write, read collect.SNMPTarget, outlets []string, order string) (collect.PreparedOutlets, error) {
	p, err := PrepareOutlets(ctx, write, read, outlets, order, r.outletTimes())
	if err != nil {
		// A nil *Prepared in the interface would not be nil to the caller.
		return nil, err
	}
	return p, nil
}

// outletTimes are the reader's waits of switching: those of real PDUs, unless a test set others.
func (r *Reader) outletTimes() OutletTimes {
	if r.Times != nil {
		return *r.Times
	}
	return DefaultOutletTimes
}

// OutletTimes are the waits of switching; the tests make them shorter.
type OutletTimes struct {
	// Look is the time between two readings of the states, and Settle how long an outlet has to
	// change after the order, besides the wait of a cycle.
	Look, Settle time.Duration
	// Second is the PDU's second, for the wait of a cycle.
	Second time.Duration
}

// DefaultOutletTimes are those of real PDUs: a relay switches within a second, and some units take
// a few to report it.
var DefaultOutletTimes = OutletTimes{Look: 500 * time.Millisecond, Settle: 15 * time.Second, Second: time.Second}

// maxCycleWait is the longest wait off that is waited for, which PDU2-MIB allows.
const maxCycleWait = 3600

// switchList is one maker's objects for switching an outlet.
type switchList struct {
	maker                 string
	command, state, delay string
	on, off, cycle        int64
	isOn, isOff           int64
}

var (
	apcSwitch    = switchList{"APC", apc + "26.9.2.4.1.5.", apcSwitched + "5.", apc + "26.9.2.1.1.7.", 1, 2, 3, 2, 1}
	apcOldSwitch = switchList{"APC", apc + "12.3.3.1.1.4.", apcOldOutlets + "4.", apc + "12.3.4.1.1.6.", 1, 2, 3, 1, 2}
	raritanSet   = switchList{"Raritan", raritan + "4.1.2.1.2.", raritanSwitch + ".", raritan + "3.5.3.1.12.", 1, 0, 2, 7, 8}
)

// switchable is a PDU's outlets that can be switched: the row of each by its name, in the spelling
// that compares (outletKey).
type switchable struct {
	list switchList
	rows map[string]string
}

// stateOf is the word for a state, empty for one that is neither.
func (s *switchable) stateOf(v gosnmp.SnmpPDU) string {
	switch number0(v) {
	case s.list.isOn:
		return OutletOn
	case s.list.isOff:
		return OutletOff
	}
	return ""
}

// outletKey is an outlet's name in the one spelling that compares: 7, outlet 7 and Outlet-07 are one,
// as the store has it for the cables in them.
func outletKey(s string) string {
	s = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "outlet")
	return strings.TrimLeft(s, " #_-0")
}

// unitName puts the number of a linked unit before an outlet's, as the reading names them.
func unitName(units int, unit uint32, name string) string {
	if units < 2 {
		return name
	}
	return fmt.Sprintf("Unit %d %s", unit, name)
}

// findSwitchable reads which outlets a PDU switches, in the list of its maker.
func findSwitchable(c *client, enterprise uint32) (*switchable, error) {
	tries := []func(*client) (*switchable, error){apcSwitchable, raritanSwitchable}
	if enterprise == enterpriseRaritan {
		tries[0], tries[1] = tries[1], tries[0]
	}
	for _, try := range tries {
		s, err := try(c)
		if err != nil || s != nil {
			return s, err
		}
	}
	return nil, collect.Errorf(collect.Unsupported, "the PDU switches no outlets in the lists dcimsum knows: APC's PowerNet-MIB and Raritan's PDU2-MIB")
}

// apcSwitchable is an APC PDU's outlets, rPDU2's or those from before.
func apcSwitchable(c *client) (*switchable, error) {
	units := 0
	if err := c.column(apcStatus+"2", maxOutlets, func([]uint32, gosnmp.SnmpPDU) { units++ }); err != nil {
		return nil, err
	}
	s := &switchable{list: apcSwitch, rows: map[string]string{}}
	modules := map[uint32]uint32{}
	if err := c.column(apcSwitched+"2", maxOutlets, func(ix []uint32, v gosnmp.SnmpPDU) { modules[ix[0]] = uint32(number0(v)) }); err != nil {
		return nil, err
	}
	if err := c.column(apcSwitched+"4", maxOutlets, func(ix []uint32, v gosnmp.SnmpPDU) {
		s.rows[outletKey(unitName(units, modules[ix[0]], strconv.FormatInt(number0(v), 10)))] = strconv.FormatUint(uint64(ix[0]), 10)
	}); err != nil {
		return nil, err
	}
	if len(s.rows) > 0 {
		return s, nil
	}
	// The units from before rPDU2 number their outlets by the row.
	s.list = apcOldSwitch
	if err := c.column(apcOldOutlets+"4", maxOutlets, func(ix []uint32, _ gosnmp.SnmpPDU) {
		s.rows[strconv.FormatUint(uint64(ix[0]), 10)] = strconv.FormatUint(uint64(ix[0]), 10)
	}); err != nil || len(s.rows) == 0 {
		return nil, err
	}
	return s, nil
}

// raritanSwitchable is a Raritan PDU's outlets: those with a switching state, by their label.
func raritanSwitchable(c *client) (*switchable, error) {
	tags := map[raritanPart]string{}
	units := map[uint32]bool{}
	if err := c.column(raritanOutletTag, maxOutlets, func(ix []uint32, v gosnmp.SnmpPDU) {
		if len(ix) == 2 {
			tags[raritanPart{ix[0], ix[1]}] = text(v)
			units[ix[0]] = true
		}
	}); err != nil || len(tags) == 0 {
		return nil, err
	}
	s := &switchable{list: raritanSet, rows: map[string]string{}}
	if err := c.column(raritanSwitch, maxOutlets, func(ix []uint32, _ gosnmp.SnmpPDU) {
		if len(ix) != 2 {
			return
		}
		p := raritanPart{ix[0], ix[1]}
		name := tags[p]
		if name == "" {
			name = strconv.FormatUint(uint64(ix[1]), 10)
		}
		s.rows[outletKey(unitName(len(units), ix[0], name))] = fmt.Sprintf("%d.%d", ix[0], ix[1])
	}); err != nil {
		return nil, err
	}
	if len(s.rows) == 0 {
		return nil, collect.Errorf(collect.Unsupported, "the PDU measures its outlets and does not switch them")
	}
	return s, nil
}

// setStatus is a refusal of a SET in words, with its class.
func setStatus(status gosnmp.SNMPError) *collect.Error {
	switch status {
	case gosnmp.NoAccess, gosnmp.NotWritable, gosnmp.AuthorizationError, gosnmp.ReadOnly, gosnmp.NoCreation:
		return collect.Errorf(collect.Permission, "the PDU does not let this credential switch the outlet (%s): it needs one that may write", status)
	}
	return collect.Errorf(collect.Refused, "the PDU refused the order (%s)", status)
}

// Prepared is a PDU made ready for an order: dialed with the credential for writing, the rows of
// the outlets found among those it switches, and their states read, with nothing set yet. Switch
// sends the order, Close ends it without; one of the two is called, once. An order to a device on
// several PDUs prepares them all first, so that one that cannot take it is found before any other
// is switched.
type Prepared struct {
	c   *client
	end func()
	s   *switchable
	// rows are the outlets' rows, in the order of results; empty for one the PDU does not switch.
	rows    []string
	results []OutletResult
	// order is on, off or cycle; want the state it leaves the outlets in, value what is set.
	order, want string
	value       int64
	// waitOff is the longest wait off of the outlets in a cycle, which reading back waits out.
	waitOff time.Duration
	times   OutletTimes
}

// PrepareOutlets dials a PDU as write reaches it, finds the outlets among those it switches, and
// reads their states and their waits off: all an order needs before it is sent. read is the PDU as
// it is read, to tell a write credential that is not taken from a PDU that does not answer. A PDU
// that answers nothing at all, or switches nothing, is an error; an outlet it does not switch has
// its Err in Outlets.
func PrepareOutlets(ctx context.Context, write, read collect.SNMPTarget, outlets []string, order string, times OutletTimes) (*Prepared, error) {
	if order != OutletOn && order != OutletOff && order != OutletCycle {
		return nil, collect.Errorf(collect.Internal, "no such order to an outlet: %s", order)
	}
	c, end, err := dial(ctx, write)
	if err != nil {
		return nil, err
	}
	// The connection stays open for Switch when all went well, and is closed on any way out
	// before that.
	ready := false
	defer func() {
		if !ready {
			end()
		}
	}()
	got, err := c.get(sysObjectID)
	if err != nil {
		return nil, refusedOrSilent(ctx, err, c, read)
	}
	// The maker, from where the PDU's own object sits under the enterprises.
	var enterprise uint32
	if id, _ := got[sysObjectID].Value.(string); id != "" {
		if ix, ok := under(".1.3.6.1.4.1", id); ok {
			enterprise = ix[0]
		}
	}
	s, err := findSwitchable(c, enterprise)
	if err != nil {
		return nil, failure(err, c.conn)
	}
	p := &Prepared{c: c, end: end, s: s, results: make([]OutletResult, len(outlets)), order: order, times: times}
	var states, delays []string
	for i, name := range outlets {
		p.results[i].Outlet = name
		// The row of the outlet, in the spelling that compares; one the PDU does not switch
		// is named and has no row.
		row, ok := s.rows[outletKey(name)]
		if !ok {
			p.results[i].Err = collect.Errorf(collect.NotConfigured, "the PDU has no outlet %s that it switches", name)
		}
		p.rows = append(p.rows, row)
		if ok {
			states, delays = append(states, s.list.state+row), append(delays, s.list.delay+row)
		}
	}
	// The states before, and the waits off of a cycle, in one question.
	now, err := c.get(append(states, delays...)...)
	if err != nil {
		return nil, failure(err, c.conn)
	}
	p.want = map[string]string{OutletOn: OutletOn, OutletOff: OutletOff, OutletCycle: OutletOn}[order]
	p.value = map[string]int64{OutletOn: s.list.on, OutletOff: s.list.off, OutletCycle: s.list.cycle}[order]
	for i, r := range p.results {
		if r.Err != nil {
			continue
		}
		p.results[i].Before = s.stateOf(now["."+strings.TrimPrefix(s.list.state+p.rows[i], ".")])
		if order == OutletCycle {
			wait := number0(now["."+strings.TrimPrefix(s.list.delay+p.rows[i], ".")])
			if wait <= 0 || wait > maxCycleWait {
				// Not said: APC's least, which is also Raritan's usual.
				wait = 5
			}
			p.results[i].Wait = time.Duration(wait) * times.Second
			p.waitOff = max(p.waitOff, p.results[i].Wait)
		}
	}
	ready = true
	return p, nil
}

// Outlets are the outlets as they were read: the state of each before the order, its wait off in a
// cycle, and why one cannot be switched.
func (p *Prepared) Outlets() []OutletResult {
	return slices.Clone(p.results)
}

// Close ends the connection, with nothing sent.
func (p *Prepared) Close() {
	if p.end != nil {
		p.end()
		p.end = nil
	}
}

// Switch sends the order to the outlets the PDU switches and reads them back, then ends the
// connection. ctx is the one the PDU was prepared with. Each outlet has its result; the error is
// always nil here, and is there for the stand-ins of the collector, which may stop halfway.
func (p *Prepared) Switch(ctx context.Context) ([]OutletResult, error) {
	defer p.Close()
	c, s, rows, results := p.c, p.s, p.rows, p.results
	// The orders, one outlet at a time: a PDU that stops answering halfway has had those before.
	// A cycle is sent once: sent again, it would start the outlet's wait over or switch it twice.
	retries := c.g.Retries
	if p.order == OutletCycle {
		c.g.Retries = 0
	}
	stopped := false
	for i, r := range results {
		switch {
		case r.Err != nil:
			continue
		case stopped:
			results[i].Err = collect.Errorf(collect.Unreachable, "not sent: the PDU stopped answering before")
			continue
		case p.order != OutletCycle && r.Before == p.want:
			results[i].After = r.Before
			continue
		}
		res, err := c.ask(func() (*gosnmp.SnmpPacket, error) {
			return c.g.Set([]gosnmp.SnmpPDU{{Name: s.list.command + rows[i], Type: gosnmp.Integer, Value: int(p.value)}})
		})
		switch {
		case err != nil && lost(err):
			// It may have taken the order and lost the answer: what is read back says.
			results[i].Sent, stopped = true, true
			results[i].Err = collect.Errorf(collect.Unreachable, "the PDU did not answer the order; whether it took it is not known")
		case err != nil:
			results[i].Err = failure(err, c.conn)
			stopped = results[i].Err.Class == collect.AuthFailed || ctx.Err() != nil
		case res.Error != gosnmp.NoError:
			results[i].Err = setStatus(res.Error)
		default:
			results[i].Sent = true
		}
	}
	c.g.Retries = retries
	readBack(ctx, c, s, rows, results, p.order, p.want, p.times.Settle+p.waitOff, p.times.Look)
	return results, nil
}

// SwitchOutlets switches outlets of a PDU and reads them back, as write reaches it: PrepareOutlets
// and Switch at once, for one PDU on its own. A PDU that answers nothing at all is an error;
// otherwise each outlet has its result.
func SwitchOutlets(ctx context.Context, write, read collect.SNMPTarget, outlets []string, order string, times OutletTimes) ([]OutletResult, error) {
	p, err := PrepareOutlets(ctx, write, read, outlets, order, times)
	if err != nil {
		return nil, err
	}
	return p.Switch(ctx)
}

// readBack reads the states of the outlets that were sent an order until each is as it was asked,
// or until the time is up. A cycle has to be seen off before it is on again, unless it was off.
func readBack(ctx context.Context, c *client, s *switchable, rows []string, results []OutletResult, order, want string, limit, look time.Duration) {
	var sent []int
	for i, r := range results {
		if r.Sent {
			sent = append(sent, i)
		}
	}
	if len(sent) == 0 {
		return
	}
	// The PDU did not answer an order: one look, which shows whether it took it.
	if c.silent {
		c.silent = false
	}
	seenOff := map[int]bool{}
	start := time.Now()
	for {
		names := make([]string, len(sent))
		for j, i := range sent {
			names[j] = s.list.state + rows[i]
		}
		got, err := c.get(names...)
		if err == nil {
			for _, i := range sent {
				results[i].After = s.stateOf(got["."+strings.TrimPrefix(s.list.state+rows[i], ".")])
				if results[i].After == OutletOff {
					seenOff[i] = true
				}
			}
		}
		done := err == nil
		for _, i := range sent {
			r := &results[i]
			if r.After != want || order == OutletCycle && !seenOff[i] && r.Before != OutletOff {
				done = false
			}
		}
		if done || time.Since(start) >= limit || ctx.Err() != nil || err != nil && lost(err) && !c.alive() {
			for _, i := range sent {
				r := &results[i]
				switch {
				case r.After == want && (order != OutletCycle || seenOff[i] || r.Before == OutletOff):
					// As asked, whatever the PDU said of the order.
					r.Err = nil
				case err != nil:
					r.After = ""
					r.Err = collect.Errorf(collect.Unreachable, "the order went out, and the PDU did not answer after it: the outlet's state is not known")
				case order == OutletCycle && r.After == OutletOn:
					r.Err = collect.Errorf(collect.NotSeen, "the PDU took the order, and the outlet was not seen off")
				default:
					r.Err = collect.Errorf(collect.NotSeen, "the PDU took the order, and the outlet is %s after %s", cmpOr(r.After, "in no state it says"), limit.Round(time.Second))
				}
			}
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(look):
		}
	}
}

// cmpOr is the first of two words that is not empty.
func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// refusedOrSilent says why a PDU did not answer the write credential: when it answers the read one,
// it does not take the write one; when it answers neither, it does not answer.
func refusedOrSilent(ctx context.Context, err error, c *client, read collect.SNMPTarget) error {
	why := failure(err, c.conn)
	if why.Class != collect.Unreachable || read.Address == "" {
		return why
	}
	r, end, rerr := dial(ctx, read)
	if rerr != nil {
		return why
	}
	defer end()
	if _, rerr := r.get(sysUpTime); rerr == nil {
		return collect.Errorf(collect.AuthFailed, "the PDU answers the credential for reading and not the one for writing: the community or the user is another")
	}
	return why
}
