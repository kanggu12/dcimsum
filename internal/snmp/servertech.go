package snmp

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
)

// Server Technology's rack PDUs: Sentry3-MIB (enterprise 1718.3) of those with firmware 5 to 7, and
// Sentry4-MIB (1718.4) of the PRO series. The names of the parts are the PDU's own: AA is the first
// input of the first unit, and AA5 the fifth outlet on it. Values that are not measured are -1.

// Sentry3-MIB.
const (
	sentry3 = ".1.3.6.1.4.1.1718.3."
	// systemVersion and systemTotalPower, in watts.
	sentry3Version = sentry3 + "1.1.0"
	sentry3Power   = sentry3 + "1.6.0"
	// towerTable: 6 towerProductSN, 7 towerModelNumber.
	sentry3Tower = sentry3 + "2.1.1."
	// infeedTable: 2 infeedID, 3 infeedName, 6 infeedLoadStatus, 7 infeedLoadValue in hundredths of an
	// amp, 10 infeedCapacity in amps, 11 infeedVoltage in tenths of a volt, 12 infeedPower in watts.
	sentry3Infeed = sentry3 + "2.2.1."
	// branchTable: 2 branchID, 6 branchLoadStatus, 7 branchLoadValue, 9 branchCapacity.
	sentry3Branch = sentry3 + "2.7.1."
	// outletTable: 2 outletID, 3 outletName, 5 outletStatus, 7 outletLoadValue in hundredths of an amp,
	// 10 outletControlState, 14 outletPower in watts.
	sentry3Outlet = sentry3 + "2.3.1."
	// envMonTable: 5 envMonWaterSensorName, 6 envMonWaterSensorStatus (normal(0), alarm(1), noComm(2)).
	sentry3Water = sentry3 + "2.4.1."
	// tempHumidSensorTable: 3 the name, 4 whether it is there (found(0)), 5 the state of the temperature,
	// 6 the temperature in tenths, 9 the state of the humidity, 10 the humidity, 13 the scale of the
	// temperature (celsius(0), fahrenheit(1)).
	sentry3Climate = sentry3 + "2.5.1."
	// contactClosureTable: 3 the name, 4 the state (normal(0), alarm(1), noComm(2)).
	sentry3Contact = sentry3 + "2.6.1."
)

// sentry3Loads are the words for the state of a load: normal(0), notOn(1), loadLow(3), loadHigh(4),
// overLoad(5). A low load is no fault.
var sentry3Loads = map[int64]string{0: bmc.OK, 1: bmc.OK, 3: bmc.OK, 4: bmc.Warning, 5: bmc.Critical}

// sentry3Climates are those of a temperature and a humidity: normal(0), low(3), high(4).
var sentry3Climates = map[int64]string{0: bmc.OK, 3: bmc.Warning, 4: bmc.Warning}

// sentry3States are the words for outletStatus: off(0), on(1), offWait(2), onWait(3), offError(4),
// onError(5), offFuse(8), onFuse(9). One that waits is as it was, and one in error is what it is.
var sentry3States = map[int64]string{0: "off", 1: "on", 2: "off", 3: "on", 4: "off", 5: "on", 8: "off", 9: "on"}

// sentry3PDU reads a PDU with Sentry3-MIB, and tells whether this is one.
func (r *run) sentry3PDU() (bool, error) {
	if err := r.look(sentry3Infeed, sentry3Branch, sentry3Climate, sentry3Water, sentry3Contact, sentry3Outlet); err != nil {
		return false, err
	}
	feeds, err := r.grid(sentry3Infeed, 7, still(2), still(3), 6, still(10), 11, 12)
	if err != nil || len(feeds) == 0 {
		return false, err
	}
	got, err := r.get(sentry3Power)
	if err != nil {
		return true, err
	}
	watts := amount(got[sentry3Power], 1)
	var fromFeeds *float64
	var loads []load
	for _, f := range feeds {
		if strings.HasSuffix(strings.ToLower(f.text(3)), "neutral") {
			// The neutral of a unit with three phases is in the list too, and no breaker watches it.
			continue
		}
		l := load{name: "Input " + cmp.Or(f.text(2), join(f.ix)), kind: loadPhase, amps: f.amount(7, 0.01), rated: f.amount(10, 1), volts: f.amount(11, 0.1), watts: f.amount(12, 1), status: sentry3Loads[f.state(6)]}
		if l.watts != nil {
			fromFeeds = plus(fromFeeds, *l.watts)
		}
		loads = append(loads, l)
	}
	if watts == nil {
		watts = fromFeeds
	}
	branches, err := r.grid(sentry3Branch, 7, still(2), 6, still(9))
	if err != nil {
		return true, err
	}
	for _, b := range branches {
		loads = append(loads, load{name: "Branch " + cmp.Or(b.text(2), join(b.ix)), kind: loadBreaker, amps: b.amount(7, 0.01), rated: b.amount(9, 1), status: sentry3Loads[b.state(6)]})
	}
	r.setLoads(loads)
	r.total(watts, greatest(loads, loadPhase))
	if r.t.Scope != collect.Status {
		towers, err := r.grid(sentry3Tower, 7, 6)
		if err != nil {
			return true, err
		}
		got, err := r.get(sentry3Version)
		if err != nil {
			return true, err
		}
		model, serial := "", ""
		if len(towers) > 0 {
			model, serial = towers[0].text(7), towers[0].text(6)
		}
		// Sentry Switched CDU Version 7.1f
		_, version, _ := strings.Cut(text(got[sentry3Version]), "Version ")
		r.identify("Server Technology", model, serial, version)
	}
	climates, err := r.grid(sentry3Climate, 4, still(3), 5, 6, 9, 10, still(13))
	if err != nil {
		return true, err
	}
	for _, c := range climates {
		if c.state(4) != 0 {
			continue
		}
		name := cmp.Or(c.text(3), "Sensor "+join(c.ix))
		// -1 is one that does not say, in either scale.
		if t := c.signed(6, 0.1); t != nil && *t != -0.1 {
			r.feels(name, "temperature", roomTemperature, celsius(t, c.state(13) == 1), sentry3Climates[c.state(5)])
		}
		r.feels(name, "humidity", roomHumidity, c.amount(10, 1), sentry3Climates[c.state(9)])
	}
	for _, t := range []struct {
		entry       string
		state, name int
		kind, word  string
	}{{sentry3Water, 6, 5, roomWater, "Water"}, {sentry3Contact, 4, 3, roomContact, "Contact"}} {
		rows, err := r.grid(t.entry, t.state, still(t.name))
		if err != nil {
			return true, err
		}
		for _, c := range rows {
			if s := c.state(t.state); s == 0 || s == 1 {
				r.finds(cmp.Or(c.text(t.name), t.word+" "+join(c.ix)), "", t.kind, s == 1, bmc.Warning)
			}
		}
	}
	list, err := r.grid(sentry3Outlet, still(2), still(3), 5, 7, 14)
	if err != nil {
		return true, err
	}
	var out []*outlet
	for _, o := range list {
		out = append(out, &outlet{number: cmp.Or(o.text(2), join(o.ix)), name: o.text(3), state: sentry3States[o.state(5)], amps: o.amount(7, 0.01), watts: o.amount(14, 1)})
	}
	r.outlets(out)
	return true, nil
}

// Sentry4-MIB. Every kind of part has a table of what it is (2), one of what it measures (3) and one of
// its limits (4). The states are of the type DeviceStatus, the same for all.
const (
	sentry4 = ".1.3.6.1.4.1.1718.4.1."
	// st4SystemFirmwareVersion.
	sentry4Version = sentry4 + "1.1.3.0"
	// st4UnitConfigTable: 4 st4UnitProductSN, 5 st4UnitModel.
	sentry4Unit = sentry4 + "2.2.1."
	// st4InputCordConfigTable: 2 the ID, 3 the name, 10 the rating in amps, 12 in volt-amps.
	// st4InputCordMonitorTable: 3 the watts, 4 their state, 7 the share of the rating in tenths of a percent.
	sentry4Cord     = sentry4 + "3.2.1."
	sentry4CordSays = sentry4 + "3.3.1."
	// st4LineConfigTable: 4 the label, 6 the rating. st4LineMonitorTable: 3 the current in hundredths of an
	// amp, 4 its state.
	sentry4Line     = sentry4 + "4.2.1."
	sentry4LineSays = sentry4 + "4.3.1."
	// st4PhaseMonitorTable: 3 the voltage in tenths of a volt.
	sentry4PhaseSays = sentry4 + "5.3.1."
	// st4BranchConfigTable: 4 the label, 6 the rating. st4BranchMonitorTable: 3 the current, 4 its state.
	sentry4Branch     = sentry4 + "7.2.1."
	sentry4BranchSays = sentry4 + "7.3.1."
	// st4OutletConfigTable: 2 the ID, 3 the name. st4OutletMonitorTable: 1 the state (on(1), off(2)), 3 the
	// current, 7 the watts.
	sentry4Outlet     = sentry4 + "8.2.1."
	sentry4OutletSays = sentry4 + "8.3.1."
	// st4TempSensorScale: celsius(0), fahrenheit(1).
	sentry4Scale = sentry4 + "9.1.10.0"
)

// sentry4States are the words for DeviceStatus: normal(0), and the alarms from 11 on. Those between are
// of a part that is not there or cannot be read now.
var sentry4States = map[int64]string{0: bmc.OK, 11: bmc.Critical, 12: bmc.Critical, 13: bmc.Critical, 14: bmc.Critical, 15: bmc.Warning, 16: bmc.Warning, 17: bmc.Critical, 18: bmc.Critical, 19: bmc.Warning, 20: bmc.Critical}

// sentry4Loads is the word for the state of a load, of which too little is no fault.
func sentry4Loads(state int64) string {
	switch state {
	case 14, 15, 19:
		return bmc.OK
	}
	return sentry4States[state]
}

// sentry4PDU reads a PDU with Sentry4-MIB, and tells whether this is one.
func (r *run) sentry4PDU() (bool, error) {
	if err := r.look(sentry4CordSays, sentry4Cord, sentry4LineSays, sentry4Line, sentry4PhaseSays, sentry4BranchSays, sentry4Branch, sentry4Outlet, sentry4OutletSays, sentry4+"9.2.1.", sentry4+"10.2.1.", sentry4+"11.2.1.", sentry4+"12.2.1."); err != nil {
		return false, err
	}
	cords, err := r.grid(sentry4CordSays, 3, 4, 7)
	if err != nil || len(cords) == 0 {
		return false, err
	}
	config, err := r.grid(sentry4Cord, still(2), still(10))
	if err != nil {
		return true, err
	}
	lines, err := r.grid(sentry4LineSays, 3, 4)
	if err != nil {
		return true, err
	}
	names, err := r.grid(sentry4Line, still(4), still(6))
	if err != nil {
		return true, err
	}
	phases, err := r.grid(sentry4PhaseSays, 3)
	if err != nil {
		return true, err
	}
	cord, line, volts := byNumber(config), byNumber(names), byNumber(phases)
	var watts *float64
	var loads []load
	for _, c := range cords {
		w := c.amount(3, 1)
		if w != nil {
			watts = plus(watts, *w)
		}
		loads = append(loads, load{name: "Input " + cmp.Or(cord[join(c.ix)].text(2), join(c.ix)), kind: loadInput, watts: w, percent: c.amount(7, 0.1), status: sentry4Loads(c.state(4))})
	}
	for _, l := range lines {
		k := join(l.ix)
		at := load{name: cmp.Or(line[k].text(4), "Line "+k), kind: loadPhase, amps: l.amount(3, 0.01), rated: line[k].amount(6, 1), volts: volts[k].amount(3, 0.1), status: sentry4Loads(l.state(4))}
		if at.rated == nil && len(l.ix) == 3 {
			// Firmware without the ratings of the lines has that of the cord, which each of them may carry.
			at.rated = cord[join(l.ix[:2])].amount(10, 1)
		}
		loads = append(loads, at)
	}
	branches, err := r.grid(sentry4BranchSays, 3, 4)
	if err != nil {
		return true, err
	}
	labels, err := r.grid(sentry4Branch, still(4), still(6))
	if err != nil {
		return true, err
	}
	branch := byNumber(labels)
	for _, b := range branches {
		k := join(b.ix)
		loads = append(loads, load{name: cmp.Or(branch[k].text(4), "Branch "+k), kind: loadBreaker, amps: b.amount(3, 0.01), rated: branch[k].amount(6, 1), status: sentry4Loads(b.state(4))})
	}
	r.setLoads(loads)
	r.total(watts, greatest(loads, loadPhase))
	got, err := r.fixed(sentry4Version, sentry4Scale)
	if err != nil {
		return true, err
	}
	if r.t.Scope != collect.Status {
		units, err := r.grid(sentry4Unit, 5, 4)
		if err != nil {
			return true, err
		}
		model, serial := "", ""
		if len(units) > 0 {
			model, serial = units[0].text(5), units[0].text(4)
		}
		r.identify("Server Technology", model, serial, strings.TrimPrefix(text(got[sentry4Version]), "Version "))
	}
	if err := r.sentry4Probes(number0(got[sentry4Scale]) == 1); err != nil {
		return true, err
	}
	list, err := r.grid(sentry4Outlet, still(2), still(3))
	if err != nil || len(list) == 0 {
		return true, err
	}
	says, err := r.grid(sentry4OutletSays, 1, 3, 7)
	if err != nil {
		return true, err
	}
	at := byNumber(says)
	var out []*outlet
	for _, o := range list {
		s := at[join(o.ix)]
		out = append(out, &outlet{number: cmp.Or(o.text(2), join(o.ix)), name: o.text(3), state: map[int64]string{1: "on", 2: "off"}[s.state(1)], amps: s.amount(3, 0.01), watts: s.amount(7, 1)})
	}
	r.outlets(out)
	return true, nil
}

// sentry4Probes reads the sensors. Each kind has a table of names and one of what it says: the
// temperature (9) and humidity (10) with a value in 1 and its state in 2, and water (11) and contacts (12)
// with a state in 1.
func (r *run) sentry4Probes(fahrenheit bool) error {
	for _, t := range []struct {
		branch string
		state  int
		f      func(c *cells, name, status string)
	}{
		{"9.", 2, func(c *cells, name, status string) {
			// The least it can say, 41 below zero, is one that does not measure.
			if v := c.signed(1, 0.1); v != nil && *v > -41 {
				r.feels(name, "", roomTemperature, celsius(v, fahrenheit), status)
			}
		}},
		{"10.", 2, func(c *cells, name, status string) { r.feels(name, "", roomHumidity, c.amount(1, 1), status) }},
		{"11.", 1, func(c *cells, name, status string) { r.finds(name, "", roomWater, status != bmc.OK, status) }},
		{"12.", 1, func(c *cells, name, status string) { r.finds(name, "", roomContact, status != bmc.OK, bmc.Warning) }},
	} {
		names, err := r.grid(sentry4+t.branch+"2.1.", still(3), still(2))
		if err != nil {
			return err
		}
		if len(names) == 0 {
			continue
		}
		says, err := r.grid(sentry4+t.branch+"3.1.", 1, 2)
		if err != nil {
			return err
		}
		at := byNumber(says)
		for _, n := range names {
			c := at[join(n.ix)]
			status := sentry4States[c.state(t.state)]
			if status == "" {
				// Not found, lost or not read now.
				continue
			}
			t.f(c, cmp.Or(n.text(3), fmt.Sprintf("Sensor %s", cmp.Or(n.text(2), join(n.ix)))), status)
		}
	}
	return nil
}
