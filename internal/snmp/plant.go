package snmp

import (
	"slices"

	"github.com/gosnmp/gosnmp"
)

// UPSes and cooling units: what keeps the racks powered and cool. A UPS is read by the standard
// list of RFC 1628 (UPS-MIB), which the management cards of most makers answer. A cooling unit is
// read by APC's list for its InRow units (PowerNet-MIB, airIRRC); one of another maker gives what
// the standard sensors have.
//
// Both are asked only of a device recorded as one, so that a switch or a server is asked nothing
// more than before.

// UPS-MIB, mib-2 33. upsBattery is 2, upsInput 3, upsOutput 4 and upsAlarm 6 of upsObjects.
const (
	upsObjects = ".1.3.6.1.2.1.33.1."
	// upsBatteryStatus: unknown(1), batteryNormal(2), batteryLow(3), batteryDepleted(4).
	upsBatteryStatus = upsObjects + "2.1.0"
	// upsSecondsOnBattery is 0 when the unit is not on battery.
	upsSecondsOnBattery = upsObjects + "2.2.0"
	upsMinutesRemaining = upsObjects + "2.3.0"
	upsChargeRemaining  = upsObjects + "2.4.0"
	// upsInputTable, by line: column 3 is upsInputVoltage in volts.
	upsInputLines = upsObjects + "3.3.1."
	// upsOutputSource: other(1), none(2), normal(3), bypass(4), battery(5), booster(6), reducer(7).
	upsOutputSource = upsObjects + "4.1.0"
	// upsOutputTable, by line: 2 upsOutputVoltage in volts, 4 upsOutputPower in watts and 5
	// upsOutputPercentLoad.
	upsOutputLines = upsObjects + "4.4.1."
	// upsAlarmsPresent is how many alarms the unit has now.
	upsAlarmsPresent = upsObjects + "6.1.0"
)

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
)

// upsKeys and coolingKeys are the facts of each, for saying why one is not there.
var (
	upsKeys     = []string{"ups.output_source", "ups.on_battery", "ups.battery_status", "ups.seconds_on_battery", "ups.runtime_seconds", "ups.charge_pct", "ups.input_volts", "ups.output_volts", "ups.output_watts", "ups.load_pct", "ups.alarms"}
	coolingKeys = []string{"cooling.mode", "cooling.supply_c", "cooling.return_c", "cooling.inlet_c", "cooling.fan_pct", "cooling.output_watts", "cooling.leak", "cooling.alarms"}
)

// upsSources and upsBatteries are the words for the numbers of upsOutputSource and
// upsBatteryStatus.
var (
	upsSources   = map[int64]string{1: "other", 2: "none", 3: "normal", 4: "bypass", 5: "battery", 6: "booster", 7: "reducer"}
	upsBatteries = map[int64]string{1: "unknown", 2: "normal", 3: "low", 4: "depleted"}
	inRowModes   = map[int64]string{1: "standby", 2: "on", 3: "idle"}
)

// ups reads a UPS.
func (r *run) ups() error {
	if r.t.Kind != "ups" {
		return nil
	}
	got, err := r.get(upsBatteryStatus, upsSecondsOnBattery, upsMinutesRemaining, upsChargeRemaining, upsOutputSource, upsAlarmsPresent)
	if err != nil || len(got) == 0 {
		return r.miss(err, upsKeys...)
	}
	f := r.res.Facts
	if v, ok := got[upsOutputSource]; ok {
		f["ups.output_source"] = upsSources[number(v)]
	}
	if v, ok := got[upsBatteryStatus]; ok {
		f["ups.battery_status"] = upsBatteries[number(v)]
	}
	seconds, on := got[upsSecondsOnBattery]
	if on {
		f["ups.seconds_on_battery"] = float64(number(seconds))
	}
	// On battery is what the output says it comes from. A unit that gives no source says it by the
	// time it has been on battery, which is 0 while it is not.
	if v, ok := got[upsOutputSource]; ok {
		f["ups.on_battery"] = number(v) == 5
	} else if on {
		f["ups.on_battery"] = number(seconds) > 0
	}
	// Below 0 is a card that cannot tell, and is not a time.
	if v, ok := got[upsMinutesRemaining]; ok && number(v) >= 0 {
		f["ups.runtime_seconds"] = float64(number(v) * 60)
	}
	if v, ok := got[upsChargeRemaining]; ok && number(v) >= 0 && number(v) <= 100 {
		f["ups.charge_pct"] = float64(number(v))
	}
	if v, ok := got[upsAlarmsPresent]; ok {
		f["ups.alarms"] = number(v)
	}
	// The lines: the lowest voltage is the one that sags first, the highest load the one that is
	// full first, and the power is that of all of them.
	in, err := r.table(upsInputLines, 3)
	if err != nil {
		return r.miss(err, upsKeys...)
	}
	if v := lowest(in, 3); v != nil {
		f["ups.input_volts"] = *v
	}
	out, err := r.table(upsOutputLines, 2, 4, 5)
	if err != nil {
		return r.miss(err, upsKeys...)
	}
	if v := lowest(out, 2); v != nil {
		f["ups.output_volts"] = *v
	}
	var watts, load *float64
	for _, line := range out {
		if v, ok := line[4]; ok {
			watts = plus(watts, float64(number(v)))
		}
		if v, ok := line[5]; ok {
			load = most(load, float64(number(v)))
		}
	}
	if watts != nil {
		f["ups.output_watts"] = *watts
	}
	if load != nil {
		f["ups.load_pct"] = *load
	}
	return r.miss(nil, upsKeys...)
}

// lowest is the least value of a column over the lines, and nil when no line has one. A line
// that reads 0 is one the unit does not have.
func lowest(lines map[uint32]map[int]gosnmp.SnmpPDU, column int) *float64 {
	var out *float64
	for _, line := range lines {
		if v, ok := line[column]; ok && number(v) > 0 {
			n := float64(number(v))
			if out == nil || n < *out {
				out = &n
			}
		}
	}
	return out
}

// cooling reads a cooling unit.
func (r *run) cooling() error {
	if r.t.Kind != "cooling" {
		return nil
	}
	got, err := r.get(inRowMode, inRowCoolOutput, inRowInlet, inRowSupply, inRowReturn, inRowFan, inRowLeak, inRowModel, inRowSerial)
	if err != nil || len(got) == 0 {
		return r.miss(err, coolingKeys...)
	}
	// The unit says its model and serial number in its own branch, as APC's older PDUs do, since
	// it has no ENTITY-MIB.
	r.identify("APC", text(got[inRowModel]), text(got[inRowSerial]), "")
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
	alarms, err := r.table(inRowAlarms, 3, 2)
	if err != nil {
		return r.miss(err, coolingKeys...)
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
	return r.miss(nil, coolingKeys...)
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
