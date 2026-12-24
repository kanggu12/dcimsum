package snmp

import (
	"cmp"
	"fmt"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
)

// Rack PDUs of the makers whose lists are short: Panduit, Enlogic and Tripp Lite. CyberPower's are at the
// end, as they have the shape of APC's.

// Panduit's SmartZone G5 (PANDUIT-MIB, enterprise 19536.10.1). Every row begins with the number of the
// unit in a chain. Currents are in hundredths of an amp and voltages in tenths of a volt.
const (
	panduit = ".1.3.6.1.4.1.19536.10.1."
	// pdug5UnitTable: 5 the firmware, 7 the part number, 8 the serial number. pdug5InputTable: 5 the watts.
	panduitUnit  = panduit + "1.2.1."
	panduitInput = panduit + "2.1.1."
	// pdug5GroupTable, the phases and the breakers: 2 the name, 3 the type (breaker1pole(2) to
	// breaker3pole(4), outletSection(5), which has no breaker), 5 the voltage, 11 the rating, 12 the current,
	// 13 its state (good(1), lowWarning(2), lowCritical(3), highWarning(4), highCritical(5), cbOff(6)), 20
	// the watts.
	panduitGroup = panduit + "3.1.1."
	// pdug5OutletTable: 2 the name, 5 the current, 13 the watts. pdug5OutletControlTable: 1 the state
	// (off(1), on(2), pendingOff(3), pendingOn(4)).
	panduitOutlet  = panduit + "5.1.1."
	panduitControl = panduit + "5.2.1."
	// pdug5EnvironmentTable: 1 the scale (celsius(1), fahrenheit(2)). The tables of the probes have the name in
	// 2, whether it is there in 3 (connected(2)), and the value or the state in 4.
	panduitProbe = panduit + "4."
)

// panduitStates are the words for the state of a value, and panduitLoads those for a current, of which
// too little is no fault.
var (
	panduitStates = map[int64]string{1: bmc.OK, 2: bmc.Warning, 3: bmc.Critical, 4: bmc.Warning, 5: bmc.Critical}
	panduitLoads  = map[int64]string{1: bmc.OK, 2: bmc.OK, 3: bmc.OK, 4: bmc.Warning, 5: bmc.Critical, 6: bmc.Critical}
)

// chained names a unit of a chain, by the first number of its rows; nothing where there is one.
func chained(units int, c *cells) string {
	if units < 2 {
		return ""
	}
	return fmt.Sprintf("Unit %d ", c.ix[0])
}

// panduitPDU reads a Panduit PDU, and tells whether this is one.
func (r *run) panduitPDU() (bool, error) {
	if err := r.look(panduitUnit, panduitInput, panduitGroup, panduitOutlet, panduitControl, panduitProbe+"1.1.", panduitProbe+"2.1.", panduitProbe+"3.1.", panduitProbe+"4.1.", panduitProbe+"5.1.", panduitProbe+"6.1.", panduitProbe+"7.1."); err != nil {
		return false, err
	}
	units, err := r.grid(panduitUnit, still(7), still(5), still(8))
	if err != nil || len(units) == 0 {
		return false, err
	}
	inputs, err := r.grid(panduitInput, 5)
	if err != nil {
		return true, err
	}
	var watts *float64
	for _, i := range inputs {
		if w := i.amount(5, 1); w != nil {
			watts = plus(watts, *w)
		}
	}
	groups, err := r.grid(panduitGroup, 12, still(2), still(3), 5, still(11), 13, 20)
	if err != nil {
		return true, err
	}
	var loads []load
	for _, g := range groups {
		l := load{name: chained(len(units), g) + cmp.Or(g.text(2), join(g.ix)), kind: loadBreaker, amps: g.amount(12, 0.01), rated: g.amount(11, 0.01), volts: g.amount(5, 0.1), watts: g.amount(20, 1), status: panduitLoads[g.state(13)]}
		switch g.state(3) {
		case 2, 3, 4:
		case 5:
			l.kind = loadPhase
		default:
			// A row for a group that this model does not have.
			continue
		}
		loads = append(loads, l)
	}
	r.setLoads(loads)
	r.total(watts, greatest(loads, loadPhase, loadBreaker))
	if r.t.Scope != collect.Status {
		r.identify("Panduit", units[0].text(7), units[0].text(8), units[0].text(5))
	}
	if err := r.panduitProbes(len(units)); err != nil {
		return true, err
	}
	list, err := r.grid(panduitOutlet, 5, still(2), 13)
	if err != nil {
		return true, err
	}
	states, err := r.grid(panduitControl, 1)
	if err != nil {
		return true, err
	}
	at := byNumber(states)
	var out []*outlet
	for _, o := range list {
		out = append(out, &outlet{number: chained(len(units), o) + fmt.Sprint(o.ix[len(o.ix)-1]), name: o.text(2), state: map[int64]string{1: "off", 2: "on", 3: "on", 4: "off"}[at[join(o.ix)].state(1)], amps: o.amount(5, 0.01), watts: o.amount(13, 1)})
	}
	r.outlets(out)
	return true, nil
}

// panduitProbes reads the probes plugged into the PDU, each kind of which has a table.
func (r *run) panduitProbes(units int) error {
	scales, err := r.grid(panduitProbe+"1.1.", still(1))
	if err != nil || len(scales) == 0 {
		return err
	}
	fahrenheit := map[uint32]bool{}
	for _, s := range scales {
		fahrenheit[s.ix[0]] = s.state(1) == 2
	}
	for _, t := range []struct {
		table, kind string
		columns     []int
	}{
		{"2.1.", roomTemperature, []int{3, still(2), 4, 5}}, {"3.1.", roomHumidity, []int{3, still(2), 4, 5}}, {"4.1.", roomDoor, []int{3, still(2), 4}}, {"5.1.", roomContact, []int{3, still(2), 4}}, {"6.1.", roomWater, []int{3, still(2), 4}}, {"7.1.", roomWater, []int{3, still(2), 4}},
	} {
		rows, err := r.grid(panduitProbe+t.table, t.columns...)
		if err != nil {
			return err
		}
		for _, p := range rows {
			if p.state(3) != 2 {
				continue
			}
			name := chained(units, p) + cmp.Or(p.text(2), fmt.Sprintf("Probe %d", p.ix[len(p.ix)-1]))
			switch t.kind {
			case roomTemperature:
				r.feels(name, "temperature", t.kind, celsius(p.signed(4, 1), fahrenheit[p.ix[0]]), panduitStates[p.state(5)])
			case roomHumidity:
				r.feels(name, "humidity", t.kind, p.amount(4, 1), panduitStates[p.state(5)])
			case roomDoor:
				// doorOpen(1), doorClosed(2).
				if s := p.state(4); s == 1 || s == 2 {
					r.finds(name, "", t.kind, s == 1, "")
				}
			default:
				// good(1) and alarmed(2), noleak(1) and leak(2).
				if s := p.state(4); s == 1 || s == 2 {
					r.finds(name, "", t.kind, s == 2, bmc.Warning)
				}
			}
		}
	}
	return nil
}

// Enlogic's PDUs (ENLOGIC-PDU-MIB, enterprise 38446.1). Currents are in hundredths of an amp, voltages in
// volts.
const (
	enlogic = ".1.3.6.1.4.1.38446.1."
	// pduNamePlateTable: 10 the model, 11 the serial number, 13 the firmware. pduUnitStatusTable: 4 the
	// watts. pduUnitPropertiesTable: 11 the rated current, as text.
	enlogicPlate  = enlogic + "1.2.1."
	enlogicUnit   = enlogic + "2.4.1."
	enlogicRating = enlogic + "2.3.1."
	// pduInputPhaseStatusTable: 3 the state of the current (upperCritical(1), upperWarning(2),
	// lowerWarning(3), lowerCritical(4), normal(5)), 5 the current, 6 the voltage, 7 the watts.
	enlogicPhase = enlogic + "3.4.1."
	// pduCircuitBreakerStatusTable: 3 the label, 4 the state, 5 the current.
	enlogicBreaker = enlogic + "4.4.1."
	// pduOutletSwitchedStatusTable: 2 the number, 3 the name, 4 the state (off(0), on(1)).
	// pduOutletMeteredStatusTable: 2 the number, 3 the name, 5 the current, 6 the watts.
	enlogicSwitched = enlogic + "5.4.1."
	enlogicMetered  = enlogic + "5.9.1."
	// pduExternalSensorNamePlateTable: 2 the name, 6 the type, 7 the unit (degreeC(1), degreeF(2)).
	// pduExternalSensorStatusTable: 4 whether it is there (commsOk(2)), 5 the state, 6 the value, 8 the
	// value in tenths.
	enlogicProbe     = enlogic + "6.2.1."
	enlogicProbeSays = enlogic + "6.4.1."
)

// enlogicLoads are the words for the state of a current, of which too little is no fault, and
// enlogicStates those of a sensor: alarmed(1), normal(2), belowLowerCritical(3), belowLowerWarning(4),
// aboveUpperWarning(5), aboveUpperCritical(6).
var (
	enlogicLoads  = map[int64]string{1: bmc.Critical, 2: bmc.Warning, 3: bmc.OK, 4: bmc.OK, 5: bmc.OK}
	enlogicStates = map[int64]string{1: bmc.Warning, 2: bmc.OK, 3: bmc.Critical, 4: bmc.Warning, 5: bmc.Warning, 6: bmc.Critical}
	// enlogicKinds are the types of a sensor: temperature(1), humidity(2), doorSwitch(3), dryContact(4),
	// spotFluid(5), ropeFluid(6), smoke(7), airVelocity(9).
	enlogicKinds = map[int64]string{1: roomTemperature, 2: roomHumidity, 3: roomDoor, 4: roomContact, 5: roomWater, 6: roomWater, 7: roomSmoke, 9: roomAirflow}
)

// enlogicPDU reads an Enlogic PDU, and tells whether this is one.
func (r *run) enlogicPDU() (bool, error) {
	if err := r.look(enlogicUnit, enlogicRating, enlogicPhase, enlogicBreaker, enlogicSwitched, enlogicMetered, enlogicProbe, enlogicProbeSays); err != nil {
		return false, err
	}
	units, err := r.grid(enlogicUnit, 4)
	if err != nil || len(units) == 0 {
		return false, err
	}
	var watts *float64
	for _, u := range units {
		if w := u.amount(4, 1); w != nil {
			watts = plus(watts, *w)
		}
	}
	ratings, err := r.grid(enlogicRating, still(11))
	if err != nil {
		return true, err
	}
	rated := map[uint32]*float64{}
	for _, u := range ratings {
		rated[u.ix[0]] = leading(u.text(11))
	}
	phases, err := r.grid(enlogicPhase, 5, 3, 6, 7)
	if err != nil {
		return true, err
	}
	var loads []load
	for _, p := range phases {
		loads = append(loads, load{name: chained(len(units), p) + fmt.Sprintf("L%d", p.ix[len(p.ix)-1]), kind: loadPhase, amps: p.amount(5, 0.01), rated: rated[p.ix[0]], volts: p.amount(6, 1), watts: p.amount(7, 1), status: enlogicLoads[p.state(3)]})
	}
	breakers, err := r.grid(enlogicBreaker, 5, still(3), 4)
	if err != nil {
		return true, err
	}
	for _, b := range breakers {
		loads = append(loads, load{name: chained(len(units), b) + "Breaker " + cmp.Or(b.text(3), fmt.Sprint(b.ix[len(b.ix)-1])), kind: loadBreaker, amps: b.amount(5, 0.01), status: enlogicLoads[b.state(4)]})
	}
	r.setLoads(loads)
	r.total(watts, greatest(loads, loadPhase, loadBreaker))
	if r.t.Scope != collect.Status {
		plates, err := r.grid(enlogicPlate, 11, 10, 13)
		if err != nil {
			return true, err
		}
		if len(plates) > 0 {
			r.identify("Enlogic", plates[0].text(10), plates[0].text(11), plates[0].text(13))
		}
	}
	if err := r.enlogicProbes(len(units)); err != nil {
		return true, err
	}
	switched, err := r.grid(enlogicSwitched, 4, still(2), still(3))
	if err != nil {
		return true, err
	}
	metered, err := r.grid(enlogicMetered, 5, still(2), still(3), 6)
	if err != nil {
		return true, err
	}
	all := map[string]*outlet{}
	var out []*outlet
	for i, rows := range [][]*cells{switched, metered} {
		for _, c := range rows {
			k := join(c.ix)
			if all[k] == nil {
				number := c.ix[len(c.ix)-1]
				if n := c.state(2); n > 0 {
					number = uint32(n)
				}
				all[k] = &outlet{number: chained(len(units), c) + fmt.Sprint(number), name: c.text(3)}
				out = append(out, all[k])
			}
			if i == 0 {
				all[k].state = map[int64]string{0: "off", 1: "on"}[c.state(4)]
			} else {
				all[k].amps, all[k].watts = c.amount(5, 0.01), c.amount(6, 1)
			}
		}
	}
	r.outlets(out)
	return true, nil
}

// enlogicProbes reads the sensors plugged into the PDU.
func (r *run) enlogicProbes(units int) error {
	says, err := r.grid(enlogicProbeSays, 4, 5, 6, 8)
	if err != nil || len(says) == 0 {
		return err
	}
	plates, err := r.grid(enlogicProbe, still(6), still(2), still(7))
	if err != nil {
		return err
	}
	at := byNumber(plates)
	for _, s := range says {
		p := at[join(s.ix)]
		kind, status := enlogicKinds[p.state(6)], enlogicStates[s.state(5)]
		if s.state(4) != 2 || kind == "" || status == "" {
			continue
		}
		name := chained(units, s) + cmp.Or(p.text(2), fmt.Sprintf("Sensor %d", s.ix[len(s.ix)-1]))
		if _, two := twoStates[kind]; two {
			r.finds(name, "", kind, status != bmc.OK, status)
			continue
		}
		v := s.signed(6, 1)
		if fine := s.signed(8, 0.1); fine != nil && kind == roomTemperature {
			v = fine
		}
		r.feels(name, "", kind, celsius(v, kind == roomTemperature && p.state(7) == 2), status)
	}
	return nil
}

// Tripp Lite's PDUs with a LX or WEBCARD card (TRIPPLITE-PRODUCTS, enterprise 850.1.1). The first number of
// a row is that of the device behind the card.
const (
	tripp = ".1.3.6.1.4.1.850.1.1."
	// tlpDeviceTable: 4 the maker, 5 the model. tlpDeviceIdentTable: 2 the firmware, 6 the serial number.
	trippDevice = tripp + "1.2.1."
	// tlpPduInputTable: 10 the most a phase may carry, in amps.
	trippInput = tripp + "3.2.3.1.1.1."
	// tlpPduInputPhaseTable: 4 the voltage in tenths, 7 the current in hundredths, 8 the watts.
	trippPhase = tripp + "3.2.3.1.2.1."
	// tlpPduOutletTable: 2 the name, 3 what someone wrote is in it, 4 the state (off(1), on(2)), 8 the
	// current in hundredths, 9 the watts.
	trippOutlet = tripp + "3.2.3.3.1.1."
	// tlpPduCircuitTable: 4 the current and 5 the most it may be, in hundredths, 8 the watts.
	trippCircuit = tripp + "3.2.3.4.1.1."
	// tlpEnvTemperatureTable: 1 the temperature in tenths of a degree Celsius, 3 whether it is in alarm
	// (true(1)). tlpEnvHumidityTable: 1 the humidity, 2 whether it is in alarm. tlpEnvInputContactTable: 2 the
	// name, 5 whether it is in alarm.
	trippTemperature = tripp + "3.3.3.1.1."
	trippHumidity    = tripp + "3.3.3.2.1."
	trippContact     = tripp + "3.3.3.3.1."
)

// trippPDU reads a Tripp Lite PDU, and tells whether this is one.
func (r *run) trippPDU() (bool, error) {
	if err := r.look(trippPhase, trippCircuit, trippInput, trippOutlet, trippTemperature, trippHumidity, trippContact); err != nil {
		return false, err
	}
	phases, err := r.grid(trippPhase, 4, 7, 8)
	if err != nil {
		return false, err
	}
	circuits, err := r.grid(trippCircuit, 4, still(5), 8)
	if err != nil || len(phases)+len(circuits) == 0 {
		return len(phases) > 0, err
	}
	inputs, err := r.grid(trippInput, still(10))
	if err != nil {
		return true, err
	}
	rated := map[uint32]*float64{}
	for _, i := range inputs {
		rated[i.ix[0]] = i.amount(10, 1)
	}
	var watts, fromCircuits *float64
	var loads []load
	for _, p := range phases {
		l := load{name: fmt.Sprintf("L%d", p.ix[len(p.ix)-1]), kind: loadPhase, amps: p.amount(7, 0.01), rated: rated[p.ix[0]], volts: p.amount(4, 0.1), watts: p.amount(8, 1)}
		if l.watts != nil {
			watts = plus(watts, *l.watts)
		}
		loads = append(loads, l)
	}
	for _, c := range circuits {
		l := load{name: fmt.Sprintf("Circuit %d", c.ix[len(c.ix)-1]), kind: loadBreaker, amps: c.amount(4, 0.01), rated: c.amount(5, 0.01), watts: c.amount(8, 1)}
		if l.watts != nil {
			fromCircuits = plus(fromCircuits, *l.watts)
		}
		loads = append(loads, l)
	}
	if watts == nil {
		watts = fromCircuits
	}
	r.setLoads(loads)
	r.total(watts, greatest(loads, loadPhase, loadBreaker))
	if r.t.Scope != collect.Status {
		devices, err := r.grid(trippDevice, 5, 4)
		if err != nil {
			return true, err
		}
		if len(devices) > 0 {
			r.identify("Tripp Lite", devices[0].text(5), "", "")
		}
	}
	if err := r.trippProbes(); err != nil {
		return true, err
	}
	list, err := r.grid(trippOutlet, 4, still(2), still(3), 8, 9)
	if err != nil {
		return true, err
	}
	var out []*outlet
	for _, o := range list {
		out = append(out, &outlet{number: fmt.Sprint(o.ix[len(o.ix)-1]), name: cmp.Or(o.text(3), o.text(2)), state: map[int64]string{1: "off", 2: "on"}[o.state(4)], amps: o.amount(8, 0.01), watts: o.amount(9, 1)})
	}
	r.outlets(out)
	return true, nil
}

// trippProbes reads the sensors plugged into a Tripp Lite card.
func (r *run) trippProbes() error {
	alarm := func(c *cells, column int) string {
		return map[int64]string{1: bmc.Warning, 2: bmc.OK}[c.state(column)]
	}
	temperatures, err := r.grid(trippTemperature, 1, 3)
	if err != nil {
		return err
	}
	for _, t := range temperatures {
		r.feels("Sensor "+join(t.ix), "temperature", roomTemperature, t.signed(1, 0.1), alarm(t, 3))
	}
	humidities, err := r.grid(trippHumidity, 1, 2)
	if err != nil {
		return err
	}
	for _, h := range humidities {
		r.feels("Sensor "+join(h.ix), "humidity", roomHumidity, h.amount(1, 1), alarm(h, 2))
	}
	contacts, err := r.grid(trippContact, 5, still(2))
	if err != nil {
		return err
	}
	for _, c := range contacts {
		if a := alarm(c, 5); a != "" {
			r.finds(cmp.Or(c.text(2), "Contact "+join(c.ix)), "", roomContact, a != bmc.OK, a)
		}
	}
	return nil
}

// CyberPower's PDUs (CPS-MIB, enterprise 3808). The newer ones have a list like APC's rPDU2, with several
// units in a chain, and all have one of the shape that APC's had before.
const (
	cpsNew = ".1.3.6.1.4.1.3808.1.1.6."
	cpsOld = ".1.3.6.1.4.1.3808.1.1.3."
	// ePDU2IdentTable: 7 the firmware, 9 the model, 10 the serial number.
	cpsIdent = cpsNew + "2.2.1."
	// ePDU2DeviceInfoTable: 4 the rating of the PDU in amps, 10 that of its breakers.
	cpsInfo = cpsNew + "3.3.1."
	// ePDU2DeviceStatusTable: 2 the unit, 4 the state of its load, 18 the watts.
	cpsDevice = cpsNew + "3.4.1."
	// ePDU2PhaseStatusTable: 2 the unit, 3 the phase, 4 the state (normal(1), lowLoad(2), nearOverload(3),
	// overload(4)), 5 the current in tenths, 6 the voltage in tenths, 7 the watts. ePDU2BankStatusTable has the
	// same up to 5.
	cpsPhase = cpsNew + "4.4.1."
	cpsBank  = cpsNew + "5.4.1."
	// ePDU2OutletSwitchedStatusTable: 2 the unit, 3 the outlet, 4 its name, 5 the state (on(1), off(2)).
	// ePDU2OutletMeteredStatusTable: 2 to 4 the same, 6 the current in tenths, 7 the watts.
	cpsSwitched = cpsNew + "6.1.4.1."
	cpsMetered  = cpsNew + "6.2.4.1."
	// environmentSensor: 2.1 the temperature in tenths of a degree Fahrenheit, 2.6 the same in Celsius, 3.1
	// the humidity; envirContactTable: 2 the name, 3 contactNormal(1) or contactAbnormal(2).
	// environmentSensor2, for several: envir2IdentTable 3 the name; envir2TempUnit (celsius(1),
	// fahrenheit(2)); envir2TemperatureTable 3 and envir2HumidityTable 3 in hundredths; envir2ContactTable 4
	// the name, 5 the state.
	cpsRoomOld = ".1.3.6.1.4.1.3808.1.1.4."
	cpsRoomNew = ".1.3.6.1.4.1.3808.1.1.8."
)

// cpsPDU reads a CyberPower PDU, and tells whether this is one.
func (r *run) cpsPDU() (bool, error) {
	if err := r.look(cpsDevice, cpsPhase, cpsBank, cpsInfo, cpsSwitched, cpsMetered); err != nil {
		return false, err
	}
	devices, err := r.grid(cpsDevice, 4, still(2), 18)
	if err != nil {
		return false, err
	}
	phases, err := r.grid(cpsPhase, 5, still(2), still(3), 4, 6, 7)
	if err != nil {
		return len(devices) > 0, err
	}
	if len(devices) > 0 && len(phases) > 0 {
		if err := r.cpsLoads(devices, phases); err != nil {
			return true, err
		}
	} else if found, err := r.oldPDU(cpsOld, "CyberPower"); err != nil || !found {
		return found, err
	}
	if err := r.cpsRoom(); err != nil {
		return true, err
	}
	switched, err := r.grid(cpsSwitched, 5, still(2), still(3), still(4))
	if err != nil {
		return true, err
	}
	metered, err := r.grid(cpsMetered, 6, still(2), still(3), still(4), 7)
	if err != nil {
		return true, err
	}
	all := map[string]*outlet{}
	var out []*outlet
	for i, rows := range [][]*cells{switched, metered} {
		for _, c := range rows {
			k := join(c.ix)
			if all[k] == nil {
				number, unit := k, ""
				if n := c.state(3); n > 0 {
					number = fmt.Sprint(n)
				}
				if len(devices) > 1 {
					unit = fmt.Sprintf("Unit %d ", c.state(2))
				}
				all[k] = &outlet{number: unit + number, name: c.text(4)}
				out = append(out, all[k])
			}
			if i == 0 {
				all[k].state = map[int64]string{1: "on", 2: "off"}[c.state(5)]
			} else {
				all[k].amps, all[k].watts = c.amount(6, 0.1), c.amount(7, 1)
			}
		}
	}
	if len(out) > 0 {
		r.outlets(out)
	}
	return true, nil
}

// cpsLoads stores the loads of a unit with the newer list, and what it is.
func (r *run) cpsLoads(devices, phases []*cells) error {
	info, err := r.grid(cpsInfo, still(4), still(2), still(10))
	if err != nil {
		return err
	}
	rated, breaker := map[int64]*float64{}, map[int64]*float64{}
	for _, i := range info {
		rated[i.state(2)], breaker[i.state(2)] = i.amount(4, 1), i.amount(10, 1)
	}
	banks, err := r.grid(cpsBank, 5, still(2), still(3), 4)
	if err != nil {
		return err
	}
	unit := func(c *cells) string {
		if len(devices) < 2 {
			return ""
		}
		return fmt.Sprintf("Unit %d ", c.state(2))
	}
	var watts *float64
	for _, d := range devices {
		if w := d.amount(18, 1); w != nil {
			watts = plus(watts, *w)
		}
	}
	var loads []load
	for _, p := range phases {
		loads = append(loads, load{name: unit(p) + fmt.Sprintf("Phase %d", p.state(3)), kind: loadPhase, amps: p.amount(5, 0.1), rated: rated[p.state(2)], volts: p.amount(6, 0.1), watts: p.amount(7, 1), status: apcLoad[p.state(4)]})
	}
	for _, b := range banks {
		loads = append(loads, load{name: unit(b) + fmt.Sprintf("Bank %d", b.state(3)), kind: loadBreaker, amps: b.amount(5, 0.1), rated: breaker[b.state(2)], status: apcLoad[b.state(4)]})
	}
	r.setLoads(loads)
	r.total(watts, greatest(loads, loadPhase, loadBreaker))
	if r.t.Scope == collect.Status {
		return nil
	}
	ident, err := r.grid(cpsIdent, 9, 7, 10)
	if err != nil || len(ident) == 0 {
		return err
	}
	r.identify("CyberPower", ident[0].text(9), ident[0].text(10), ident[0].text(7))
	return nil
}

// cpsRoom reads the sensor plugged into a CyberPower PDU or UPS, or several.
func (r *run) cpsRoom() error {
	if err := r.look(cpsRoomNew+"1.2.1.", cpsRoomNew+"2.3.1.", cpsRoomNew+"3.2.1.", cpsRoomNew+"4.2.1.", cpsRoomOld+"4.2.1."); err != nil {
		return err
	}
	names, err := r.grid(cpsRoomNew+"1.2.1.", still(3))
	if err != nil {
		return err
	}
	if len(names) > 0 {
		got, err := r.fixed(cpsRoomNew + "2.2.0")
		if err != nil {
			return err
		}
		temperatures, err := r.grid(cpsRoomNew+"2.3.1.", 3)
		if err != nil {
			return err
		}
		humidities, err := r.grid(cpsRoomNew+"3.2.1.", 3)
		if err != nil {
			return err
		}
		t, h := byNumber(temperatures), byNumber(humidities)
		for _, n := range names {
			k := join(n.ix)
			name := cmp.Or(n.text(3), "Sensor "+k)
			r.feels(name, "temperature", roomTemperature, celsius(t[k].signed(3, 0.01), number0(got[cpsRoomNew+"2.2.0"]) == 2), "")
			r.feels(name, "humidity", roomHumidity, h[k].amount(3, 0.01), "")
		}
		return r.cpsContacts(cpsRoomNew+"4.2.1.", 4, 5)
	}
	got, err := r.get(cpsRoomOld+"1.1.0", cpsRoomOld+"2.1.0", cpsRoomOld+"2.6.0", cpsRoomOld+"3.1.0")
	if err != nil || len(got) == 0 {
		return err
	}
	name := cmp.Or(text(got[cpsRoomOld+"1.1.0"]), "Sensor")
	t := signed(got[cpsRoomOld+"2.6.0"], 0.1)
	if t == nil {
		t = celsius(signed(got[cpsRoomOld+"2.1.0"], 0.1), true)
	}
	// 0 of both is a card with no sensor plugged in.
	h := amount(got[cpsRoomOld+"3.1.0"], 1)
	if h == nil || *h == 0 {
		return nil
	}
	r.feels(name, "temperature", roomTemperature, t, "")
	r.feels(name, "humidity", roomHumidity, h, "")
	return r.cpsContacts(cpsRoomOld+"4.2.1.", 2, 3)
}

// cpsContacts reads the contacts of a sensor: contactNormal(1), contactAbnormal(2).
func (r *run) cpsContacts(entry string, name, state int) error {
	rows, err := r.grid(entry, state, still(name))
	if err != nil {
		return err
	}
	for _, c := range rows {
		if s := c.state(state); s == 1 || s == 2 {
			r.finds(cmp.Or(c.text(name), "Contact "+join(c.ix)), "", roomContact, s == 2, bmc.Warning)
		}
	}
	return nil
}
