package agent

import (
	"strings"
	"sync"
	"time"
)

// Setting values, as a PDU switches its outlets when it is told to: the community or user that may
// write, a SET that is refused, one that is taken and does nothing, and outlets that take their time.

// Error statuses of SNMP (RFC 3416) that a SET is answered with.
const (
	GenErr       = 5
	NoAccess     = 6
	WrongType    = 7
	WrongValue   = 10
	NoCreation   = 11
	NotWritable  = 17
	AuthzRefused = 16
)

// Cell is a value as a SET sends it: its type, and the number or the bytes in it.
type Cell struct {
	Tag   byte
	Int   int64
	Bytes []byte
}

// IsInt tells a value of the type INTEGER.
func (c Cell) IsInt() bool { return c.Tag == tagInteger }

// set carries out a SET: every value is answered as it came, and the first one that is refused
// ends it, with its status and its place (counted from 1).
func (a *Agent) set(q question, values *Values, write bool, add func(oid, []byte) bool) (status, index int64) {
	for i, o := range q.names {
		add(o, q.cells[i])
	}
	if !write {
		// A community or user that may read: SNMP answers that it has no access.
		return NoAccess, 1
	}
	for i, o := range q.names {
		tag, content, _, err := next(q.cells[i])
		if err != nil {
			return WrongType, int64(i + 1)
		}
		c := Cell{Tag: tag, Bytes: content}
		if tag == tagInteger {
			c.Int = readInt(content)
		}
		st := NotWritable
		if a.Set != nil {
			st = a.Set(values, o.String(), c)
		}
		if st != 0 {
			return int64(st), int64(i + 1)
		}
	}
	return 0, 0
}

// Number is the number at a name, and whether there is one.
func (v *Values) Number(name string) (int64, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	cell, ok := v.cells[parse(name).String()]
	if !ok {
		return 0, false
	}
	tag, content, _, err := next(cell)
	if err != nil || tag == tagString || tag == tagOID {
		return 0, false
	}
	return readInt(content), true
}

// Switched is a PDU whose outlets switch when they are told to, in the list of its maker: APC's
// PowerNet-MIB (rPDU2OutletSwitchedControlCommand, and rPDUOutletControlOutletCommand of the units
// before) and Raritan's PDU2-MIB (switchingOperation). Its Set goes into Agent.Set.
type Switched struct {
	// Second is the PDU's second, for the wait of a cycle; tests make it shorter. Lag is how long an
	// outlet takes to change after the order.
	Second, Lag time.Duration
	// Refuse answers every SET with this status instead of taking it; 0 takes them.
	Refuse int
	// Stuck takes every order and switches nothing, as a relay that is welded.
	Stuck bool

	mu    sync.Mutex
	taken int
}

// Taken is how many orders it took.
func (s *Switched) Taken() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.taken
}

// An outlet's list: where its order goes, its state and the wait of its cycle, with the numbers of
// each.
type switchList struct {
	command, state, delay string
	on, off, cycle        int64
	isOn, isOff           int64
}

var switchLists = []switchList{
	// rPDU2OutletSwitchedControlCommand: immediateOn(1), immediateOff(2), immediateReboot(3);
	// rPDU2OutletSwitchedStatusState: off(1), on(2); rPDU2OutletSwitchedConfigRebootDuration.
	{"1.3.6.1.4.1.318.1.1.26.9.2.4.1.5.", "1.3.6.1.4.1.318.1.1.26.9.2.3.1.5.", "1.3.6.1.4.1.318.1.1.26.9.2.1.1.7.", 1, 2, 3, 2, 1},
	// rPDUOutletControlOutletCommand, the same numbers; rPDUOutletStatusOutletState: on(1),
	// off(2); rPDUOutletConfigRebootDuration.
	{"1.3.6.1.4.1.318.1.1.12.3.3.1.1.4.", "1.3.6.1.4.1.318.1.1.12.3.5.1.1.4.", "1.3.6.1.4.1.318.1.1.12.3.4.1.1.6.", 1, 2, 3, 1, 2},
	// switchingOperation: off(0), on(1), cycle(2); outletSwitchingState: on(7), off(8);
	// outletPowerCyclingPowerOffPeriod.
	{"1.3.6.1.4.1.13742.6.4.1.2.1.2.", "1.3.6.1.4.1.13742.6.4.1.2.1.3.", "1.3.6.1.4.1.13742.6.3.5.3.1.12.", 1, 0, 2, 7, 8},
	// Vertiv Geist: pduOutletSwitchControl with on(2), off(4) and reboot(6), pduOutletSwitchState with on(1)
	// and off(2). Vertiv MPH2: lgpPduRcpEntryControl with off(0), on(1) and cycle-power(2),
	// lgpPduRcpEntryPwrState with off(1) and on(2).
	{"1.3.6.1.4.1.21239.5.2.3.5.1.6.", "1.3.6.1.4.1.21239.5.2.3.5.1.4.", "1.3.6.1.4.1.21239.5.2.3.5.1.11.", 2, 4, 6, 1, 2},
	{"1.3.6.1.4.1.476.1.42.3.8.50.20.1.100.", "1.3.6.1.4.1.476.1.42.3.8.50.20.1.95.", "1.3.6.1.4.1.476.1.42.3.8.50.20.1.90.", 1, 0, 2, 2, 1},
	// Server Technology: outletControlAction and st4OutletControlAction with on(1), off(2) and reboot(3).
	{"1.3.6.1.4.1.1718.3.2.3.1.11.", "1.3.6.1.4.1.1718.3.2.3.1.5.", "", 1, 2, 3, 1, 0},
	{"1.3.6.1.4.1.1718.4.1.8.5.1.2.", "1.3.6.1.4.1.1718.4.1.8.3.1.1.", "", 1, 2, 3, 1, 2},
	// CyberPower: ePDU2OutletSwitchedControlCommand, as APC's. Enlogic: pduOutletSwitchedControlCommand with
	// off(1), on(2) and reboot(5). Tripp Lite: tlpPduOutletCommand with off(1), on(2) and cycle(3).
	{"1.3.6.1.4.1.3808.1.1.6.6.1.5.1.5.", "1.3.6.1.4.1.3808.1.1.6.6.1.4.1.5.", "1.3.6.1.4.1.3808.1.1.6.6.1.2.1.7.", 1, 2, 3, 1, 2},
	{"1.3.6.1.4.1.38446.1.5.5.1.4.", "1.3.6.1.4.1.38446.1.5.4.1.4.", "1.3.6.1.4.1.38446.1.5.2.1.6.", 2, 1, 5, 1, 0},
	{"1.3.6.1.4.1.850.1.1.3.2.3.3.1.1.6.", "1.3.6.1.4.1.850.1.1.3.2.3.3.1.1.4.", "", 2, 1, 3, 2, 1},
}

// timedLists are of the makers that have an object for each order, which is set to the seconds until it is
// done: Eaton's outletControlOnCmd, OffCmd and RebootCmd, and Panduit's.
var timedLists = []struct {
	on, off, cycle, state, delay string
	isOn, isOff                  int64
}{
	{"1.3.6.1.4.1.534.6.6.7.6.6.1.4.", "1.3.6.1.4.1.534.6.6.7.6.6.1.3.", "1.3.6.1.4.1.534.6.6.7.6.6.1.5.", "1.3.6.1.4.1.534.6.6.7.6.6.1.2.", "1.3.6.1.4.1.534.6.6.7.6.6.1.8.", 1, 0},
	{"1.3.6.1.4.1.19536.10.1.5.2.1.3.", "1.3.6.1.4.1.19536.10.1.5.2.1.2.", "1.3.6.1.4.1.19536.10.1.5.2.1.4.", "1.3.6.1.4.1.19536.10.1.5.2.1.1.", "1.3.6.1.4.1.19536.10.1.5.2.1.7.", 2, 1},
}

// Set takes an order to an outlet.
func (s *Switched) Set(v *Values, name string, c Cell) int {
	for _, t := range timedLists {
		for i, command := range []string{t.on, t.off, t.cycle} {
			if row, ok := strings.CutPrefix(name, command); ok {
				// The same as an order by a number, once the seconds are over; only 0 is known here.
				if !c.IsInt() {
					return WrongType
				}
				if c.Int != 0 {
					return WrongValue
				}
				return s.order(v, switchList{command, t.state, t.delay, 0, 1, 2, t.isOn, t.isOff}, row, Cell{Tag: tagInteger, Int: int64(i)})
			}
		}
	}
	for _, l := range switchLists {
		row, ok := strings.CutPrefix(name, l.command)
		if !ok {
			continue
		}
		return s.order(v, l, row, c)
	}
	return NotWritable
}

// order switches the outlet of a row, as c says in the numbers of a list.
func (s *Switched) order(v *Values, l switchList, row string, c Cell) int {
	if _, there := v.Number(l.state + row); !there {
		return NoCreation
	}
	if !c.IsInt() {
		return WrongType
	}
	if c.Int != l.on && c.Int != l.off && c.Int != l.cycle {
		return WrongValue
	}
	if s.Refuse != 0 {
		return s.Refuse
	}
	s.mu.Lock()
	s.taken++
	s.mu.Unlock()
	if s.Stuck {
		return 0
	}
	state := l.state + row
	after := func(d time.Duration, n int64) {
		if d <= 0 {
			v.Int(state, n)
			return
		}
		time.AfterFunc(d, func() { v.Int(state, n) })
	}
	switch c.Int {
	case l.on:
		after(s.Lag, l.isOn)
	case l.off:
		after(s.Lag, l.isOff)
	default:
		// Off at once, and on again once the outlet's wait is over: five seconds unless it is set.
		wait, ok := v.Number(l.delay + row)
		if !ok || wait <= 0 {
			wait = 5
		}
		after(s.Lag, l.isOff)
		after(s.Lag+time.Duration(wait)*s.Second, l.isOn)
	}
	return 0
}
