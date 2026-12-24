package snmp

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/gosnmp/gosnmp"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// Cooling units, each maker's by its own list: APC's InRow units (PowerNet-MIB), Vertiv's and Liebert's
// (liebert.go), Stulz's (stulz.go) and Rittal's liquid cooling packages (rittal.go). One of another maker
// is read by a definition that a person wrote (define.go), and gives what the standard sensors have.
//
// They are asked only of a device recorded as one, so that a switch or a server is asked nothing more
// than before.

// PowerNet-MIB, airConditioners 13 of APC's hardware: airIR is 3 of it, airIRAlarms 1 of airIR, and
// airIRRCUnitStatus is airIRRC 2, airIRRCUnit 2, then 2.
const (
	// airIRRCUnitIdent: 4 airIRRCUnitIdentModelNumber, 5 airIRRCUnitIdentSerialNumber.
	inRowModel  = apc + "13.3.2.2.1.4.0"
	inRowSerial = apc + "13.3.2.2.1.5.0"
	// airIRRCUnitStatus has one value of each, of the unit that answers.
	inRowStatus = apc + "13.3.2.2.2."
	// airIRRCUnitStatusOperateMode: standby(1), on(2), idle(3).
	inRowMode = inRowStatus + "1.0"
	// airIRRCUnitStatusCoolOutput, in tenths of kilowatts.
	inRowCoolOutput = inRowStatus + "2.0"
	// The temperatures in tenths of degrees Celsius: airIRRCUnitStatusRackInletTempMetric,
	// airIRRCUnitStatusSupplyAirTempMetric and airIRRCUnitStatusReturnAirTempMetric.
	inRowInlet  = inRowStatus + "7.0"
	inRowSupply = inRowStatus + "9.0"
	inRowReturn = inRowStatus + "11.0"
	// airIRRCUnitStatusFanSpeed, in tenths of a percent.
	inRowFan = inRowStatus + "16.0"
	// airIRRCUnitStatusLeakSensor: no-leak(1), leak(2).
	inRowLeak = inRowStatus + "27.0"
	// airIRAlarmConditionsTable: 2 airIREventCode, 3 airIRAlarmDescription.
	inRowAlarms = apc + "13.3.1.2.1."

	// The units that came later have a list of values with a label, a unit and a scale each
	// (coolingUnitStatusAnalogTable: 2 the label, 3 the value, 4 the unit, 5 what to divide it by), and of
	// states with a word each (coolingUnitStatusDiscreteTable and coolingUnitExtendedDiscreteTable: 2 the
	// label, 3 the word). coolingUnitAboutTable: 2 a label, 3 what the unit is.
	apcUnitValues = apc + "27.1.4.1.2.1."
	apcUnitStates = apc + "27.1.4.2.2.1."
	apcUnitMore   = apc + "27.1.6.2.2.1."
	apcUnitAbout  = apc + "27.1.3.2.1."
)

// coolingKeys are the facts of a cooling unit, for saying why one is not there.
var (
	coolingKeys = []string{"cooling.mode", "cooling.supply_c", "cooling.return_c", "cooling.inlet_c", "cooling.fan_pct", "cooling.output_watts", "cooling.humidity_pct", "cooling.leak", "cooling.alarms"}
)

// inRowModes are the words for airIRRCUnitStatusOperateMode.
var inRowModes = map[int64]string{1: "standby", 2: "on", 3: "idle"}

// coolingLists are the lists of cooling units.
var coolingLists = []list{
	{"1.3.6.1.4.1.318", apc + "13.3.2.2.2", (*run).inRow},
	{"1.3.6.1.4.1.318", apc + "27.1", (*run).apcCoolingUnit},
	{"1.3.6.1.4.1.476", liebert + "4", (*run).liebertCoolingUnit},
	{"1.3.6.1.4.1.29462", strings.TrimSuffix(stulz, "."), (*run).stulzUnits},
	{"1.3.6.1.4.1.2606.7", cmc + "4", (*run).cmcCooling},
}

// cooling reads a cooling unit.
func (r *run) cooling() error {
	if r.t.Kind != "cooling" {
		return nil
	}
	_, err := r.byLists("cooling", coolingLists, true)
	return r.miss(err, coolingKeys...)
}

// inRow reads an APC InRow unit, and tells whether this is one.
func (r *run) inRow() (bool, error) {
	got, err := r.get(inRowMode, inRowCoolOutput, inRowInlet, inRowSupply, inRowReturn, inRowFan, inRowLeak)
	if err != nil || len(got) == 0 {
		return false, err
	}
	what, err := r.fixed(inRowModel, inRowSerial)
	if err != nil {
		return true, err
	}
	// The unit says its model and serial number in its own branch, as APC's older PDUs do, since
	// it has no ENTITY-MIB.
	r.identify("APC", text(what[inRowModel]), text(what[inRowSerial]), "")
	f := r.res.Facts
	if v, ok := got[inRowMode]; ok {
		f["cooling.mode"] = inRowModes[number(v)]
	}
	// -1 is the unit saying that it does not measure it, as on APC's PDUs.
	for oid, key := range map[string]string{inRowInlet: "cooling.inlet_c", inRowSupply: "cooling.supply_c", inRowReturn: "cooling.return_c"} {
		if n, ok := apcValue(got[oid], 0.1); ok {
			f[key] = round(n, 1)
		}
	}
	if n, ok := apcValue(got[inRowFan], 0.1); ok {
		f["cooling.fan_pct"] = round(n, 1)
	}
	if n, ok := apcValue(got[inRowCoolOutput], 100); ok {
		f["cooling.output_watts"] = round(n, 0)
	}
	if v, ok := got[inRowLeak]; ok {
		f["cooling.leak"] = number(v) == 2
	}
	alarms, err := r.alarmTable(inRowAlarms, 3, 2)
	if err != nil {
		return true, err
	}
	var rows []any
	seen := map[string]int{}
	for _, i := range sortedRows(alarms) {
		a := alarms[i]
		rows = append(rows, row{"alarm": uniq(seen, text(a[3])), "code": number0(a[2])})
	}
	// No alarm is a fact as well: the list is empty, and the ones there were are gone.
	if rows == nil {
		rows = []any{}
	}
	f["cooling.alarms"] = rows
	return true, nil
}

// apcUnitLabels are the labels of the values that are kept, by the fact each is. A unit has some of them
// for the group it runs in as well, which begin with Group and are left.
var apcUnitLabels = map[string]string{
	"supply air temperature": "cooling.supply_c", "supply temperature": "cooling.supply_c", "return air temperature": "cooling.return_c", "return temperature": "cooling.return_c", "room temperature": "cooling.return_c",
	"unit maximum rack inlet temperature": "cooling.inlet_c", "maximum rack inlet temperature": "cooling.inlet_c", "cool output": "cooling.output_watts", "humidity": "cooling.humidity_pct",
	"fan speed": "cooling.fan_pct", "commanded evap. fan speed": "cooling.fan_pct",
}

// apcUnitModes are the words of the state of a unit, as it writes them, for those of a cooling unit.
var apcUnitModes = map[string]string{"on": "on", "active": "on", "cooling": "on", "idle": "idle", "no demand": "idle", "standby": "standby", "off": "standby", "maintenance": "standby"}

// apcUnitValues reads the list of values: the labels, units and scales of all, and of the values those that are
// kept. The list has up to a hundred, most of them hours that a part has run.
func (r *run) apcUnitValues() ([]*cells, error) {
	rows, err := r.grid(apcUnitValues, still(2), still(4), still(5))
	if err != nil {
		return nil, err
	}
	at := byNumber(rows)
	return rows, r.pick(apcUnitValues+"3", maxOutlets, func(ix []uint32) (bool, bool) {
		c := at[join(ix)]
		return apcUnitLabels[strings.ToLower(c.text(2))] != "" && !strings.EqualFold(c.text(4), "F"), true
	}, func(ix []uint32, v gosnmp.SnmpPDU) { at[join(ix)].at[3] = v })
}

// apcCoolingUnit reads an APC cooling unit by the list with labels, and tells whether this has it.
func (r *run) apcCoolingUnit() (bool, error) {
	values, err := r.apcUnitValues()
	if err != nil || len(values) == 0 {
		return false, err
	}
	for _, v := range values {
		n, div := v.signed(3, 1), v.amount(5, 1)
		key, unit := apcUnitLabels[strings.ToLower(v.text(2))], strings.ToLower(v.text(4))
		if key == "" || n == nil || unit == "f" {
			// Every temperature is there in both scales.
			continue
		}
		if div != nil && *div > 0 {
			*n /= *div
		}
		if unit == "kw" {
			*n *= 1000
		}
		r.sayNumber(key, n, 1)
	}
	states, err := r.grid(apcUnitStates, still(2), 3)
	if err != nil {
		return true, err
	}
	more, err := r.grid(apcUnitMore, still(2), 3)
	if err != nil {
		return true, err
	}
	alarms := []any{}
	seen := map[string]int{}
	for _, s := range append(states, more...) {
		label, word := s.text(2), strings.ToLower(s.text(3))
		switch l := strings.ToLower(label); {
		case l == "operating mode", l == "mode", l == "unit state":
			if m := apcUnitModes[word]; m != "" {
				r.say("cooling.mode", m)
			}
		case strings.HasPrefix(l, "leak detector"), l == "condensate pan full":
			// Any one of its detectors is enough; one that is not there says nothing.
			if word != "" {
				had, _ := r.res.Facts["cooling.leak"].(bool)
				r.res.Facts["cooling.leak"] = had || word == "leak detected" || word == "yes"
			}
		case l == "air filter clogged" && word == "yes", l == "low suction pressure" && word == "yes", l == "airflow good" && word == "no":
			alarms = append(alarms, row{"alarm": uniq(seen, label), "code": int64(0)})
		case strings.HasPrefix(l, "smoke"):
			r.finds("Smoke sensor", "", roomSmoke, word == "yes", "")
		}
	}
	list, err := r.alarmTable(inRowAlarms, 3, 2)
	if err != nil {
		return true, err
	}
	for _, i := range sortedRows(list) {
		alarms = append(alarms, row{"alarm": uniq(seen, text(list[i][3])), "code": number0(list[i][2])})
	}
	r.res.Facts["cooling.alarms"] = alarms
	if r.t.Scope == collect.Status {
		return true, nil
	}
	about, err := r.grid(apcUnitAbout, 2, 3)
	if err != nil {
		return true, err
	}
	what := map[string]string{}
	for _, a := range about {
		what[strings.ToLower(a.text(2))] = a.text(3)
	}
	r.identify("APC", cmp.Or(what["model number"], what["model"]), what["serial number"], cmp.Or(what["firmware revision"], what["firmware"]))
	return true, nil
}

// alarmTable reads a table whose rows come and go: it is walked in every reading.
func (r *run) alarmTable(root string, columns ...int) (map[uint32]map[int]gosnmp.SnmpPDU, error) {
	out := map[uint32]map[int]gosnmp.SnmpPDU{}
	for _, c := range columns {
		if err := r.fresh(root+strconv.Itoa(c), 256, func(ix []uint32, v gosnmp.SnmpPDU) {
			if out[ix[0]] == nil {
				out[ix[0]] = map[int]gosnmp.SnmpPDU{}
			}
			out[ix[0]][c] = v
		}); err != nil || len(out) == 0 {
			return out, err
		}
	}
	return out, nil
}

// sortedRows are the numbers of a table's rows, in order.
func sortedRows[V any](t map[uint32]V) []uint32 {
	out := make([]uint32, 0, len(t))
	for i := range t {
		out = append(out, i)
	}
	slices.Sort(out)
	return out
}
