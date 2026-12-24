package snmp

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"

	"github.com/gosnmp/gosnmp"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// The objects by which each maker's PDU switches an outlet, and which outlets it has: beside those of
// APC and Raritan (outlets.go says them), Vertiv's Geist and Liebert, Eaton, Server Technology,
// CyberPower, Panduit, Enlogic and Tripp Lite. An outlet is named here as the reading names it, so that
// the one that is switched is the one on the page.

// told is what is set for an order: the column, to which the outlet's row is added, and the number.
type told struct {
	command string
	value   int64
}

// switchList is one maker's objects for switching an outlet.
type switchList struct {
	maker string
	// on, off and cycle are the orders. Most lists have one column for all three, and some one for each.
	on, off, cycle told
	// state is the column of the state, whose numbers for on and off are isOn and isOff; the others are of
	// an outlet that is about to change.
	state string
	isOn  []int64
	isOff []int64
	// delay is the column of how long a cycle keeps it off, in seconds, or a single value for all outlets
	// where one is true; empty for a list that does not have it.
	delay string
	one   bool
}

// delayOf is where the wait off of an outlet is.
func (l switchList) delayOf(row string) string {
	if l.one || l.delay == "" {
		return l.delay
	}
	return l.delay + row
}

// orders are three orders that have one column.
func orders(command string, on, off, cycle int64) (a, b, c told) {
	return told{command, on}, told{command, off}, told{command, cycle}
}

// oneColumn makes the list of a maker with one column for the orders.
func oneColumn(maker, command string, on, off, cycle int64, state string, isOn, isOff []int64, delay string) switchList {
	l := switchList{maker: maker, state: state, isOn: isOn, isOff: isOff, delay: delay}
	l.on, l.off, l.cycle = orders(command, on, off, cycle)
	return l
}

var (
	apcSwitch    = oneColumn("APC", apc+"26.9.2.4.1.5.", 1, 2, 3, apcSwitched+"5.", []int64{2}, []int64{1}, apc+"26.9.2.1.1.7.")
	apcOldSwitch = oneColumn("APC", apc+"12.3.3.1.1.4.", 1, 2, 3, apcOldOutlets+"4.", []int64{1}, []int64{2}, apc+"12.3.4.1.1.6.")
	raritanSet   = oneColumn("Raritan", raritan+"4.1.2.1.2.", 1, 0, 2, raritanSwitch+".", []int64{7}, []int64{8}, raritan+"3.5.3.1.12.")
	// pduOutletSwitchControl: on(2), off(4), reboot(6). pduOutletSwitchRebootHoldDelay is the wait.
	geistSet = oneColumn("Vertiv", geistSwitch+"6.", 2, 4, 6, geistSwitch+"4.", []int64{1}, []int64{2}, geistSwitch+"11.")
	// lgpPduRcpEntryControl: off(0), on(1), cycle-power(2). lgpPduRcpEntryPwrOnDelay is how long it waits
	// before it is on again.
	liebertSet = oneColumn("Vertiv", liebertOutlet+"100.", 1, 0, 2, liebertOutlet+"95.", []int64{2}, []int64{1}, liebertOutlet+"90.")
	// outletControlOnCmd, outletControlOffCmd and outletControlRebootCmd take the seconds until it is
	// done, 0 being now. outletControlRebootOffTime is the wait.
	eatonSet = switchList{maker: "Eaton", on: told{epduControl + "4.", 0}, off: told{epduControl + "3.", 0}, cycle: told{epduControl + "5.", 0}, state: epduControl + "2.", isOn: []int64{1}, isOff: []int64{0}, delay: epduControl + "8."}
	// outletControlAction: on(1), off(2), reboot(3). systemOutletRebootDelay is one for all outlets.
	sentry3Set = func() switchList {
		l := oneColumn("Server Technology", sentry3Outlet+"11.", 1, 2, 3, sentry3Outlet+"5.", []int64{1}, []int64{0}, sentry3+"1.14.0")
		l.one = true
		return l
	}()
	// st4OutletControlAction, with the same numbers, and st4OutletRebootDelay.
	sentry4Set = func() switchList {
		l := oneColumn("Server Technology", sentry4+"8.5.1.2.", 1, 2, 3, sentry4OutletSays+"1.", []int64{1}, []int64{2}, sentry4+"8.1.11.0")
		l.one = true
		return l
	}()
	// ePDU2OutletSwitchedControlCommand and ePDUOutletControlOutletCommand: immediateOn(1),
	// immediateOff(2), immediateReboot(3), with the wait in the RebootDuration of each list.
	cpsSet    = oneColumn("CyberPower", cpsNew+"6.1.5.1.5.", 1, 2, 3, cpsSwitched+"5.", []int64{1}, []int64{2}, cpsNew+"6.1.2.1.7.")
	cpsOldSet = oneColumn("CyberPower", cpsOld+"3.3.1.1.4.", 1, 2, 3, cpsOld+"3.5.1.1.4.", []int64{1}, []int64{2}, cpsOld+"3.4.1.1.6.")
	// pdug5OutletControlOnCmd, OffCmd and RebootCmd take seconds, as Eaton's; RebootOffTime is the wait.
	panduitSet = switchList{maker: "Panduit", on: told{panduitControl + "3.", 0}, off: told{panduitControl + "2.", 0}, cycle: told{panduitControl + "4.", 0}, state: panduitControl + "1.", isOn: []int64{2}, isOff: []int64{1}, delay: panduitControl + "7."}
	// pduOutletSwitchedControlCommand: immediateOff(1), immediateOn(2), immediateReboot(5), and
	// pduOutletSwitchedConfigRebootDuration.
	enlogicSet = oneColumn("Enlogic", enlogic+"5.5.1.4.", 2, 1, 5, enlogicSwitched+"4.", []int64{1}, []int64{0}, enlogic+"5.2.1.6.")
	// tlpPduOutletCommand: turnOff(1), turnOn(2), cycle(3). The list does not say how long a cycle takes.
	trippSet = oneColumn("Tripp Lite", trippOutlet+"6.", 2, 1, 3, trippOutlet+"4.", []int64{2}, []int64{1}, "")
)

// switchable is a PDU's outlets that can be switched: the row of each by its name, in the spelling
// that compares (outletKey).
type switchable struct {
	list switchList
	rows map[string]string
}

// stateOf is the word for a state, empty for one that is neither.
func (s *switchable) stateOf(v gosnmp.SnmpPDU) string {
	if v.Value == nil {
		return ""
	}
	switch n := number(v); {
	case slices.Contains(s.list.isOn, n):
		return OutletOn
	case slices.Contains(s.list.isOff, n):
		return OutletOff
	}
	return ""
}

// switchFinder finds the outlets that a PDU of one maker switches; nil when it is none of that maker's.
type switchFinder struct {
	object, tree string
	find         func(r *run) (*switchable, error)
}

// switchFinders are those of all makers, in the order they are tried where the number does not say.
var switchFinders = []switchFinder{
	{"1.3.6.1.4.1.318", apc + "26", func(r *run) (*switchable, error) { return apcSwitchable(r.client) }},
	{"1.3.6.1.4.1.318", apc + "12", func(r *run) (*switchable, error) { return oldSwitchable(r.client, apcOldSwitch) }},
	{"1.3.6.1.4.1.13742", raritan + "4", func(r *run) (*switchable, error) { return raritanSwitchable(r.client) }},
	{"1.3.6.1.4.1.21239", geistPDU + "3.5", func(r *run) (*switchable, error) {
		return r.switchRows(geistSet, geistSwitch, []int{4}, func(c *cells) (string, bool) { return join(c.ix), true })
	}},
	{"1.3.6.1.4.1.476", liebertPDU + "50", func(r *run) (*switchable, error) {
		// Receptacles that are only measured have capabilities without control: measurement-and-control(3),
		// control-only(4), current-measurement-and-control(6).
		return r.switchRows(liebertSet, liebertOutlet, []int{95, 25, 50}, func(c *cells) (string, bool) {
			return cmp.Or(c.text(25), join(c.ix)), slices.Contains([]int64{3, 4, 6}, c.state(50))
		})
	}},
	{"1.3.6.1.4.1.534", epdu + "6", eatonSwitchable},
	{"1.3.6.1.4.1.1718.4", sentry4 + "8", func(r *run) (*switchable, error) {
		// st4OutletCapabilities: switched is the first bit.
		return r.switchRows(sentry4Set, sentry4Outlet, []int{2, 5}, func(c *cells) (string, bool) {
			return cmp.Or(c.text(2), join(c.ix)), c.bit(5, 0)
		})
	}},
	{"1.3.6.1.4.1.1718.3", sentry3 + "2.3", func(r *run) (*switchable, error) {
		// outletCapabilities: powerControl is the third bit.
		return r.switchRows(sentry3Set, sentry3Outlet, []int{2, 4}, func(c *cells) (string, bool) {
			return cmp.Or(c.text(2), join(c.ix)), c.bit(4, 2)
		})
	}},
	{"1.3.6.1.4.1.3808", cpsNew + "6", cpsSwitchable},
	{"1.3.6.1.4.1.3808", cpsOld + "3", func(r *run) (*switchable, error) { return oldSwitchable(r.client, cpsOldSet) }},
	{"1.3.6.1.4.1.19536", panduit + "5", func(r *run) (*switchable, error) {
		units, err := r.grid(panduitUnit, 7)
		if err != nil {
			return nil, err
		}
		// pdug5OutletControlSwitchable: switchable(1).
		return r.switchRows(panduitSet, panduitControl, []int{1, 8}, func(c *cells) (string, bool) {
			return chained(len(units), c) + fmt.Sprint(c.ix[len(c.ix)-1]), c.state(8) != 2
		})
	}},
	{"1.3.6.1.4.1.38446", enlogic + "5", func(r *run) (*switchable, error) {
		units, err := r.grid(enlogicUnit, 4)
		if err != nil {
			return nil, err
		}
		return r.switchRows(enlogicSet, enlogicSwitched, []int{4, 2}, func(c *cells) (string, bool) {
			n := int64(c.ix[len(c.ix)-1])
			if at := c.state(2); at > 0 {
				n = at
			}
			return chained(len(units), c) + fmt.Sprint(n), true
		})
	}},
	{"1.3.6.1.4.1.850", tripp + "3.2.3.3", func(r *run) (*switchable, error) {
		// tlpPduOutletControllable: true(1).
		return r.switchRows(trippSet, trippOutlet, []int{4, 5}, func(c *cells) (string, bool) {
			return fmt.Sprint(c.ix[len(c.ix)-1]), c.state(5) == 1
		})
	}},
}

// bit tells whether a bit is set in a column of the type BITS, whose first bit is the highest of the
// first byte.
func (c *cells) bit(column, n int) bool {
	b, _ := c.at[column].Value.([]byte)
	return n/8 < len(b) && b[n/8]&(0x80>>(n%8)) != 0
}

// switchRows makes the outlets of a PDU out of a table: name gives the name of a row's outlet, and
// whether it can be switched.
func (r *run) switchRows(l switchList, entry string, columns []int, name func(c *cells) (string, bool)) (*switchable, error) {
	rows, err := r.grid(entry, columns...)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	s := &switchable{list: l, rows: map[string]string{}}
	for _, c := range rows {
		if n, ok := name(c); ok {
			s.rows[outletKey(n)] = join(c.ix)
		}
	}
	if len(s.rows) == 0 {
		return nil, errMeasuresOnly
	}
	return s, nil
}

// errMeasuresOnly is a PDU that is known and switches nothing.
var errMeasuresOnly = collect.Errorf(collect.Unsupported, "the PDU measures its outlets and does not switch them")

// findSwitchable reads which outlets a PDU switches, in the list of its maker. id is its sysObjectID.
func findSwitchable(c *client, id string) (*switchable, error) {
	r := &run{client: c, t: collect.SNMPTarget{Kind: "pdu"}, res: &collect.Result{Facts: map[string]any{"snmp.object_id": id}, Missing: map[string]string{}}}
	var found *switchable
	lists := make([]list, len(switchFinders))
	for i, f := range switchFinders {
		lists[i] = list{f.object, f.tree, func(r *run) (bool, error) {
			s, err := f.find(r)
			found = s
			return s != nil, err
		}}
	}
	if _, err := r.byLists("switch", lists, true); err != nil {
		return nil, err
	}
	if found == nil {
		return nil, collect.Errorf(collect.Unsupported, "the PDU switches no outlets in the lists dcimsum knows: those of APC, Raritan, Vertiv, Eaton, Server Technology, CyberPower, Panduit, Enlogic and Tripp Lite")
	}
	return found, nil
}

// apcSwitchable is the outlets of an APC PDU with rPDU2.
func apcSwitchable(c *client) (*switchable, error) {
	units := 0
	if err := c.column(apcStatus+"2", maxOutlets, func([]uint32, gosnmp.SnmpPDU) { units++ }); err != nil || units == 0 {
		return nil, err
	}
	s := &switchable{list: apcSwitch, rows: map[string]string{}}
	modules := map[uint32]uint32{}
	if err := c.column(apcSwitched+"2", maxOutlets, func(ix []uint32, v gosnmp.SnmpPDU) { modules[ix[0]] = uint32(number0(v)) }); err != nil {
		return nil, err
	}
	if err := c.column(apcSwitched+"4", maxOutlets, func(ix []uint32, v gosnmp.SnmpPDU) {
		s.rows[outletKey(unitName(units, modules[ix[0]], strconv.FormatInt(number0(v), 10)))] = strconv.FormatUint(uint64(ix[0]), 10)
	}); err != nil || len(s.rows) == 0 {
		return nil, err
	}
	return s, nil
}

// oldSwitchable is the outlets of a PDU with the list that APC's had before rPDU2, or one of that shape:
// they are numbered by the row.
func oldSwitchable(c *client, l switchList) (*switchable, error) {
	s := &switchable{list: l, rows: map[string]string{}}
	if err := c.column(l.state[:len(l.state)-1], maxOutlets, func(ix []uint32, _ gosnmp.SnmpPDU) {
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
		name := cmp.Or(tags[p], strconv.FormatUint(uint64(ix[1]), 10))
		s.rows[outletKey(unitName(len(units), ix[0], name))] = fmt.Sprintf("%d.%d", ix[0], ix[1])
	}); err != nil {
		return nil, err
	}
	if len(s.rows) == 0 {
		return nil, errMeasuresOnly
	}
	return s, nil
}

// eatonSwitchable is an ePDU's outlets, by what is printed at them.
func eatonSwitchable(r *run) (*switchable, error) {
	units, err := r.grid(epduUnit, 4)
	if err != nil {
		return nil, err
	}
	list, err := r.grid(epduOutlet, 3, 2, 6)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	names := byNumber(list)
	// outletControlSwitchable: switchable(1), notSwitchable(2).
	return r.switchRows(eatonSet, epduControl, []int{2, 9}, func(c *cells) (string, bool) {
		n := names[join(c.ix)]
		if n == nil || c.state(9) == 2 {
			return "", false
		}
		name := epduOutletName(n)
		if len(units) > 1 {
			name = fmt.Sprintf("Unit %d %s", c.ix[0]+1, name)
		}
		return name, true
	})
}

// cpsSwitchable is the outlets of a CyberPower PDU with the newer list.
func cpsSwitchable(r *run) (*switchable, error) {
	devices, err := r.grid(cpsDevice, 4)
	if err != nil {
		return nil, err
	}
	s, err := r.switchRows(cpsSet, cpsSwitched, []int{5, 2, 3}, func(c *cells) (string, bool) {
		name := join(c.ix)
		if n := c.state(3); n > 0 {
			name = fmt.Sprint(n)
		}
		if len(devices) > 1 {
			name = fmt.Sprintf("Unit %d %s", c.state(2), name)
		}
		return name, true
	})
	return s, err
}
