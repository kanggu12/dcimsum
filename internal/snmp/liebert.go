package snmp

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"

	"github.com/gosnmp/gosnmp"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
)

// Vertiv's Liebert equipment (LIEBERT-GP MIBs, enterprise 476.1.42): the MPH and MPX rack PDUs, the
// cooling units, and the UPSes (ups.go). Its cards answer in one of two ways, and many in both: older
// ones have tables for each kind of value, and newer ones a list of points, each with a number of its
// own that means the same on every device, a value as text and a unit.

const (
	liebert = ".1.3.6.1.4.1.476.1.42.3."

	// lgpFlexibleBasicTable: 20 lgpFlexibleEntryValue and 30 lgpFlexibleEntryUnitsOfMeasure of a point. In
	// its name are the module, 1 of a device alone, the kind of data, and the point's number; 1 are the
	// measurements in degrees Celsius, and 100 the events.
	liebertFlexible = liebert + "9."
	liebertPoint    = liebertFlexible + "20.1.20.1.2.1."
	liebertUnit     = liebertFlexible + "20.1.30.1.2.1."
	liebertEvent    = liebertFlexible + "20.1.20.1.2.100."

	// lgpEnvTemperatureTableDegC: 2 which temperature it is, as a name in the tree, 3 the value. The same of
	// the humidity.
	liebertTemperature = liebert + "4.1.3.3.1."
	liebertHumidity    = liebert + "4.2.2.3.1."
	// lgpEnvState: 1 the system (on(1), off(2), standby(3)), 2 the cooling (on(1), off(2)), 9 its capacity
	// and 16 that of the fans, in percent.
	liebertSystem   = liebert + "4.3.1.0"
	liebertCooling  = liebert + "4.3.2.0"
	liebertCapacity = liebert + "4.3.9.0"
	liebertFans     = liebert + "4.3.16.0"
	// lgpConditionsTable: 2 what is wrong now, as a name in the tree under lgpConditionsWellKnown.
	liebertConditions = liebert + "2.3.1.2"
	liebertWellKnown  = liebert + "2.1"
	// lgpAgentDeviceModel and lgpAgentDeviceSerialNumber, of what the card is in.
	liebertModel  = ".1.3.6.1.4.1.476.1.42.2.4.2.1.4"
	liebertSerial = ".1.3.6.1.4.1.476.1.42.2.4.2.1.7"
)

// point is the value of one of the points, with a number where it has one.
type point struct {
	text, unit string
	value      *float64
}

// watts is the number of a point that is a power, by its unit: a small unit has it in watts and a large
// one in kilowatts.
func (p point) watts() *float64 {
	if strings.EqualFold(p.unit, "kW") {
		return scaled(p.value, 1000)
	}
	return p.value
}

// pointOf reads a point's value. What the unit does not have is there as "No Support".
func pointOf(value, unit string) point {
	switch strings.ToLower(value) {
	case "no support", "unavailable", "not specified", "not available":
		return point{}
	}
	p := point{text: value, unit: unit}
	if v, err := strconv.ParseFloat(value, 64); err == nil {
		p.value = &v
	}
	return p
}

// points reads some of the points, by their numbers.
func (r *run) points(numbers ...int) (map[int]point, error) {
	var values, units []string
	for _, n := range numbers {
		values, units = append(values, liebertPoint+strconv.Itoa(n)), append(units, liebertUnit+strconv.Itoa(n))
	}
	out := map[int]point{}
	got, err := r.get(values...)
	if err != nil || len(got) == 0 {
		return out, err
	}
	unit, err := r.fixed(units...)
	for i, n := range numbers {
		if v := text(got[values[i]]); v != "" {
			out[n] = pointOf(v, text(unit[units[i]]))
		}
	}
	return out, err
}

// event tells whether an event is active; nil when the device does not have it.
func (r *run) event(number int) (*bool, error) {
	oid := liebertEvent + strconv.Itoa(number)
	got, err := r.get(oid)
	if err != nil {
		return nil, err
	}
	word := strings.ToLower(text(got[oid]))
	if word == "" {
		return nil, nil
	}
	on := !strings.HasPrefix(word, "inactive") && !strings.HasPrefix(word, "normal")
	return &on, nil
}

// liebertWrong are the words for the conditions of a cooling unit that are named by one number under
// lgpConditionsWellKnown.
var liebertWrong = map[uint32]string{
	1: "High temperature", 2: "Low temperature", 3: "High humidity", 4: "Low humidity", 5: "Loss of airflow", 6: "Loss of airflow 1", 7: "Compressor high head pressure", 8: "Compressor 1 high head pressure",
	9: "Compressor 1 overload", 10: "Compressor 1 short cycle", 11: "Compressor 1 low suction pressure", 14: "Water under floor", 15: "Humidifier problem", 16: "Low water in humidifier", 17: "Smoke detected", 18: "Low water flow",
	19: "Lost power", 21: "Local alarm", 23: "Compressor low pressure", 24: "Compressor 1 low pressure", 25: "Faulty sensor", 26: "Service cooling", 27: "Service humidifier", 32: "Emergency shutdown", 44: "Fan 1 failure",
	56: "External communication failure", 78: "Check air filter", 130: "Compressor pump down failure", 133: "Humidifier failure", 134: "Run hours exceeded", 142: "High temperature", 152: "Loss of water flow", 153: "Condensate pump high water", 154: "General alarm", 159: "Call service", 178: "Fire alarm",
}

// Conditions that are water where there should be none, and smoke.
const (
	liebertWaterUnderFloor = 14
	liebertSmoke           = 17
)

// liebertCoolingUnit reads a cooling unit, and tells whether this is one.
func (r *run) liebertCoolingUnit() (bool, error) {
	if err := r.look(liebertTemperature, liebertHumidity); err != nil {
		return false, err
	}
	temperatures, err := r.grid(liebertTemperature, 3, still(2))
	if err != nil {
		return false, err
	}
	got, err := r.get(liebertSystem, liebertCooling, liebertCapacity, liebertFans)
	if err != nil {
		return len(temperatures) > 0, err
	}
	// What each value is of stands in the row, as a name under lgpEnvTemperatureWellKnown: the last number
	// is 1 for what the unit controls by, 2 for the air it takes back and 3 for the air it gives.
	which := func(c *cells) uint32 {
		id, _ := c.at[2].Value.(string)
		for _, root := range []string{liebert + "4.1.1", liebert + "4.2.1"} {
			if ix, ok := under(root, id); ok && len(ix) == 1 {
				return ix[0]
			}
		}
		return 0
	}
	var control *float64
	for _, t := range temperatures {
		switch v := t.signed(3, 1); which(t) {
		case 1:
			control = v
		case 2:
			r.sayNumber("cooling.return_c", v, 1)
		case 3:
			r.sayNumber("cooling.supply_c", v, 1)
		}
	}
	// A unit without a sensor of its own for the air it takes back controls by that air.
	r.sayNumber("cooling.return_c", control, 1)
	humidities, err := r.grid(liebertHumidity, 3, still(2))
	if err != nil {
		return true, err
	}
	for _, want := range []uint32{2, 1} {
		for _, h := range humidities {
			if which(h) == want {
				r.sayNumber("cooling.humidity_pct", h.amount(3, 1), 1)
			}
		}
	}
	r.sayNumber("cooling.fan_pct", amount(got[liebertFans], 1), 1)
	switch {
	case number0(got[liebertSystem]) == 2, number0(got[liebertSystem]) == 3:
		r.say("cooling.mode", "standby")
	case number0(got[liebertCooling]) == 2:
		r.say("cooling.mode", "idle")
	case number0(got[liebertSystem]) == 1:
		r.say("cooling.mode", "on")
	}
	// Newer cards have the same in their points alone.
	if len(temperatures) == 0 && got[liebertSystem].Value == nil {
		found, err := r.liebertPoints()
		if err != nil || !found {
			return found, err
		}
	}
	return true, r.liebertAlarms()
}

// liebertLabels are the labels of the points that say what a cooling unit does, as its card writes them.
var liebertLabels = map[string]string{
	"supply air temperature": "cooling.supply_c", "return air temperature": "cooling.return_c", "return humidity": "cooling.humidity_pct", "return air humidity": "cooling.humidity_pct",
	"fan speed": "cooling.fan_pct", "rack inlet temperature": "cooling.inlet_c", "remote air temperature": "cooling.inlet_c",
}

// liebertPoints reads a cooling unit by the labels of its card's points, and tells whether it has any.
func (r *run) liebertPoints() (bool, error) {
	list := liebertFlexible + "20.1."
	labels := map[string]string{}
	any := false
	if err := r.readColumn(list+"10", true, 2048, func(ix []uint32, v gosnmp.SnmpPDU) {
		any = true
		// The group with degrees Celsius; the one with Fahrenheit has the same labels.
		if key := liebertLabels[strings.ToLower(text(v))]; key != "" && len(ix) >= 4 && ix[2] == 1 {
			if _, ok := labels[key]; !ok {
				labels[key] = join(ix)
			}
		}
	}); err != nil || !any {
		return any, err
	}
	var ask []string
	for _, at := range labels {
		ask = append(ask, list+"20."+at)
	}
	got, err := r.get(ask...)
	if err != nil {
		return true, err
	}
	for key, at := range labels {
		r.sayNumber(key, pointOf(text(got[list+"20."+at]), "").value, 1)
	}
	return true, nil
}

// liebertAlarms reads what is wrong with a cooling unit now, and what it is.
func (r *run) liebertAlarms() error {
	rows := []any{}
	seen := map[string]int{}
	leak := false
	if err := r.fresh(liebertConditions, 256, func(_ []uint32, v gosnmp.SnmpPDU) {
		id, _ := v.Value.(string)
		ix, ok := under(liebertWellKnown, id)
		if !ok || len(ix) == 0 {
			return
		}
		leak = leak || ix[0] == liebertWaterUnderFloor
		if ix[0] == liebertSmoke {
			r.finds("Smoke sensor", "", roomSmoke, true, "")
		}
		words := liebertWrong[ix[0]]
		if words == "" || len(ix) > 1 {
			words = cmp.Or(words, "Condition") + " " + join(ix)
		}
		rows = append(rows, row{"alarm": uniq(seen, words), "code": int64(ix[0])})
	}); err != nil {
		return err
	}
	r.res.Facts["cooling.alarms"] = rows
	if leak {
		r.res.Facts["cooling.leak"] = true
	}
	if r.t.Scope == collect.Status {
		return nil
	}
	model, serial := "", ""
	for at, into := range map[string]*string{liebertModel: &model, liebertSerial: &serial} {
		if err := r.column(at, 16, func(_ []uint32, v gosnmp.SnmpPDU) { *into = cmp.Or(*into, text(v)) }); err != nil {
			return err
		}
	}
	r.identify("Vertiv", model, serial, "")
	return nil
}

// LIEBERT-GP-PDU-MIB. A PDU has an input module (Ps) with its lines, branches of receptacles (Rb) and the
// receptacles (Rcp) in them. Currents are in tenths or hundredths of an amp.
const (
	liebertPDU = liebert + "8."
	// lgpPduPsTable: 20 the model, 35 the rated current in tenths, 55 the serial number, 60 the firmware, 65
	// the watts of all.
	liebertInput = liebertPDU + "30.20.1."
	// lgpPduPsLineTable: 15 which line, 19 the voltage in tenths, 21 the current in tenths, 37 the share of
	// the rating from which it is an alarm, 39 how much of that is used, 63 the watts.
	liebertLine = liebertPDU + "30.40.1."
	// lgpPduRbTable: 8 the label someone gave it, 20 its own, 75 the rated current in tenths, 115 the watts,
	// 130 the current in hundredths.
	liebertBranch = liebertPDU + "40.20.1."
	// lgpPduRcpTable: 10 the label someone gave it, 25 its own (1-A-3), 61 the current in hundredths, 65 the
	// watts, 95 the state (off(1), on(2), off-pending-on-delay(3)).
	liebertOutlet = liebertPDU + "50.20.1."
	// lgpPduAuxMeasTable: 10 the type (temperature(1), humidity(2), door-closure(3), contact-closure(4),
	// differential-pressure(5), leak-detection(6)), 15 its own label, 20 the one someone gave it, 70 the
	// temperature in tenths of a degree Celsius, 95 the humidity in tenths, 120 the door (open(1),
	// closed(2)), 130 the contact, 140 the pressure in tenths of a pascal, 165 the leak (no-leak-detected(1),
	// leak-detected(2)).
	liebertAux = liebertPDU + "60.15.1."
)

// liebertStates are the words for lgpPduRcpEntryPwrState.
var liebertStates = map[int64]string{1: "off", 2: "on", 3: "off"}

// liebertRack reads a rack PDU, and tells whether this is one.
func (r *run) liebertRack() (bool, error) {
	if err := r.look(liebertInput, liebertLine, liebertBranch, liebertOutlet, liebertAux); err != nil {
		return false, err
	}
	inputs, err := r.grid(liebertInput, 65, still(20), still(35), still(55), still(60))
	if err != nil || len(inputs) == 0 {
		return false, err
	}
	// Several PDUs may be linked behind one card, each with the first number of its rows.
	unit := func(c *cells) string {
		if len(inputs) < 2 {
			return ""
		}
		return fmt.Sprintf("Unit %d ", c.ix[0])
	}
	rated := map[uint32]*float64{}
	var watts *float64
	for _, i := range inputs {
		if w := i.amount(65, 1); w != nil {
			watts = plus(watts, *w)
		}
		rated[i.ix[0]] = i.amount(35, 0.1)
	}
	lines, err := r.grid(liebertLine, 21, still(15), 19, 22, 63)
	if err != nil {
		return true, err
	}
	var loads []load
	for _, l := range lines {
		at := load{name: fmt.Sprintf("%sL%d", unit(l), max(l.state(15), 1)), kind: loadPhase, amps: l.amount(21, 0.1), rated: rated[l.ix[0]], volts: l.amount(19, 0.1), watts: l.amount(63, 1)}
		if a := l.amount(22, 0.01); a != nil {
			at.amps = a
		}
		loads = append(loads, at)
	}
	branches, err := r.grid(liebertBranch, 130, still(8), still(20), still(75), 115)
	if err != nil {
		return true, err
	}
	for _, b := range branches {
		loads = append(loads, load{name: "Branch " + cmp.Or(b.text(20), b.text(8), join(b.ix)), kind: loadBreaker, amps: b.amount(130, 0.01), rated: b.amount(75, 0.1), watts: b.amount(115, 1)})
	}
	r.setLoads(loads)
	r.total(watts, greatest(loads, loadPhase, loadBreaker))
	if r.t.Scope != collect.Status {
		r.identify("Vertiv", inputs[0].text(20), inputs[0].text(55), inputs[0].text(60))
	}
	if err := r.liebertProbes(); err != nil {
		return true, err
	}
	list, err := r.grid(liebertOutlet, 95, still(10), still(25), 61, 65)
	if err != nil {
		return true, err
	}
	var out []*outlet
	for _, o := range list {
		out = append(out, &outlet{number: cmp.Or(o.text(25), join(o.ix)), name: o.text(10), state: liebertStates[o.state(95)], amps: o.amount(61, 0.01), watts: o.amount(65, 1)})
	}
	r.outlets(out)
	return true, nil
}

// liebertProbes reads the sensors plugged into a PDU.
func (r *run) liebertProbes() error {
	list, err := r.grid(liebertAux, still(10), still(15), still(20), 70, 95, 120, 130, 140, 165)
	if err != nil {
		return err
	}
	for _, p := range list {
		name := cmp.Or(p.text(20), p.text(15), "Sensor "+join(p.ix))
		switch p.state(10) {
		case 1:
			r.feels(name, "", roomTemperature, p.signed(70, 0.1), "")
		case 2:
			r.feels(name, "", roomHumidity, p.amount(95, 0.1), "")
		case 3:
			if s := p.state(120); s == 1 || s == 2 {
				r.finds(name, "", roomDoor, s == 1, "")
			}
		case 4:
			if s := p.state(130); s == 1 || s == 2 {
				// Which of the two is the good one is for whoever wired it.
				at := r.finds(name, "", roomContact, false, "")
				at.state, at.Status = map[int64]string{1: stateOpen, 2: stateClosed}[s], bmc.Unknown
			}
		case 5:
			r.feels(name, "", roomPressure, p.signed(140, 0.1), "")
		case 6:
			if s := p.state(165); s == 1 || s == 2 {
				r.finds(name, "", roomWater, s == 2, "")
			}
		}
	}
	return nil
}
