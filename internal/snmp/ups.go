package snmp

import (
	"cmp"
	"slices"
	"strings"

	"github.com/gosnmp/gosnmp"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// UPSes. One is read by the standard list of RFC 1628 (UPS-MIB), which the management cards of most
// makers answer, and then by the list of its maker for what that one leaves out: a battery to replace,
// the temperature inside, the last test it made of itself, and everything on a card that has the
// maker's list alone. What the standard list said stays.

// UPS-MIB, mib-2 33. upsBattery is 2, upsInput 3, upsOutput 4, upsAlarm 6 and upsTest 7 of upsObjects.
const (
	upsObjects = ".1.3.6.1.2.1.33.1."
	// upsBatteryStatus: unknown(1), batteryNormal(2), batteryLow(3), batteryDepleted(4).
	upsBatteryStatus = upsObjects + "2.1.0"
	// upsSecondsOnBattery is 0 when the unit is not on battery.
	upsSecondsOnBattery = upsObjects + "2.2.0"
	upsMinutesRemaining = upsObjects + "2.3.0"
	upsChargeRemaining  = upsObjects + "2.4.0"
	// upsBatteryTemperature is in degrees Celsius.
	upsBatteryTemperature = upsObjects + "2.7.0"
	// upsInputTable, by line: 3 upsInputVoltage in volts and 5 upsInputTruePower in watts.
	upsInputLines = upsObjects + "3.3.1."
	// upsOutputSource: other(1), none(2), normal(3), bypass(4), battery(5), booster(6), reducer(7).
	upsOutputSource = upsObjects + "4.1.0"
	// upsOutputTable, by line: 2 upsOutputVoltage in volts, 4 upsOutputPower in watts and 5
	// upsOutputPercentLoad.
	upsOutputLines = upsObjects + "4.4.1."
	// upsAlarmsPresent is how many alarms the unit has now, and upsAlarmTable which: column 2 is the name of
	// one, upsAlarmBatteryBad among them.
	upsAlarmsPresent = upsObjects + "6.1.0"
	upsAlarmDescr    = upsObjects + "6.2.1.2"
	upsBatteryBad    = upsObjects + "6.3.1"
	// upsTestResultsSummary: donePass(1), doneWarning(2), doneError(3), aborted(4), inProgress(5),
	// noTestsInitiated(6).
	upsTestResults = upsObjects + "7.3.0"
)

// upsKeys are the facts of a UPS, for saying why one is not there.
var upsKeys = []string{"ups.output_source", "ups.on_battery", "ups.battery_status", "ups.seconds_on_battery", "ups.runtime_seconds", "ups.charge_pct", "ups.input_volts", "ups.output_volts", "ups.output_watts", "ups.input_watts", "ups.load_pct", "ups.alarms",
	"ups.battery_replace", "ups.temperature_c", "ups.self_test", "ups.self_test_on"}

// The words for the numbers of upsOutputSource, upsBatteryStatus and upsTestResultsSummary.
var (
	upsSources   = map[int64]string{1: "other", 2: "none", 3: "normal", 4: "bypass", 5: "battery", 6: "booster", 7: "reducer"}
	upsBatteries = map[int64]string{1: "unknown", 2: "normal", 3: "low", 4: "depleted"}
	upsTests     = map[int64]string{1: "passed", 2: "warning", 3: "failed", 4: "aborted", 5: "running", 6: "none"}
)

// place is where a maker's list has a value: the object, and what to multiply it by.
type place struct {
	oid   string
	scale float64
}

// upsList is one maker's list of a UPS. What a list does not have is left empty.
type upsList struct {
	object, tree            string
	maker                   string
	model, serial, firmware string
	// source is the state of the output, with the word for each of its numbers, and battery that of the
	// battery.
	source    string
	sources   map[int64]string
	battery   string
	batteries map[int64]string
	// since is how long it has been on battery, left how long that would last, both in seconds.
	since, left  place
	charge, load place
	in, out      place
	watts        place
	alarms       string
	// inside is the temperature in the unit. replace is what says that its battery is to be replaced, by
	// being yes. test is the result of its last test and tested the day of it.
	inside  place
	replace string
	yes     int64
	test    string
	tests   map[int64]string
	tested  string
	// lines are tables with a value for each line: of the volts and watts in, and of the volts, watts and load out.
	inLines, inWatts, outVolts, outWatts, outLoad string
}

// The numbers of upsBasicOutputStatus that APC's list and CyberPower's have (upsBaseOutputStatus), in
// the words of the standard list.
var (
	apcSources = map[int64]string{1: "other", 2: "normal", 3: "battery", 4: "booster", 5: "none", 6: "bypass", 7: "none", 8: "none", 9: "bypass", 10: "bypass", 11: "none", 12: "reducer", 13: "normal", 14: "normal", 15: "battery", 16: "bypass", 17: "bypass", 18: "normal"}
	cpsSources = map[int64]string{1: "other", 2: "normal", 3: "battery", 4: "booster", 5: "none", 6: "none", 7: "none", 8: "normal", 9: "bypass", 10: "reducer", 11: "normal"}
	// upsAdvTestDiagnosticsResults: ok(1), failed(2), invalidTest(3), testInProgress(4).
	apcTests = map[int64]string{1: "passed", 2: "failed", 3: "aborted", 4: "running"}
)

const (
	apcUPS = apc + "1."
	cpsUPS = ".1.3.6.1.4.1.3808.1.1.1."
	xups   = ".1.3.6.1.4.1.534.1."
	mgUPS  = ".1.3.6.1.4.1.705.1."
)

// upsLists are the makers' lists: APC's PowerNet-MIB, CyberPower's CPS-MIB, which is laid out as that one
// is, Eaton's XUPS-MIB and the MG-SNMP-UPS-MIB of its cards that came from MGE. Vertiv's is read by
// liebertUPS.
var upsLists = []upsList{
	{
		object: "1.3.6.1.4.1.318", tree: apcUPS + "1", maker: "APC", model: apcUPS + "1.1.1.0", firmware: apcUPS + "1.2.1.0", serial: apcUPS + "1.2.3.0",
		source: apcUPS + "4.1.1.0", sources: apcSources, battery: apcUPS + "2.1.1.0", batteries: map[int64]string{1: "unknown", 2: "normal", 3: "low", 4: "depleted", 5: "unknown"},
		// Times are in hundredths of a second.
		since: place{apcUPS + "2.1.2.0", 0.01}, left: place{apcUPS + "2.2.3.0", 0.01}, charge: place{apcUPS + "2.2.1.0", 1}, load: place{apcUPS + "4.2.3.0", 1},
		in: place{apcUPS + "3.2.1.0", 1}, out: place{apcUPS + "4.2.1.0", 1}, watts: place{apcUPS + "4.2.8.0", 1},
		inside: place{apcUPS + "2.2.2.0", 1}, replace: apcUPS + "2.2.4.0", yes: 2, test: apcUPS + "7.2.3.0", tests: apcTests, tested: apcUPS + "7.2.4.0",
	},
	{
		object: "1.3.6.1.4.1.3808", tree: cpsUPS + "1", maker: "CyberPower", model: cpsUPS + "1.1.1.0", firmware: cpsUPS + "1.2.1.0", serial: cpsUPS + "1.2.3.0",
		source: cpsUPS + "4.1.1.0", sources: cpsSources, battery: cpsUPS + "2.1.1.0", batteries: map[int64]string{1: "unknown", 2: "normal", 3: "low", 4: "unknown"},
		since: place{cpsUPS + "2.1.2.0", 0.01}, left: place{cpsUPS + "2.2.4.0", 0.01}, charge: place{cpsUPS + "2.2.1.0", 1}, load: place{cpsUPS + "4.2.3.0", 1},
		in: place{cpsUPS + "3.2.1.0", 0.1}, out: place{cpsUPS + "4.2.1.0", 0.1}, watts: place{cpsUPS + "4.2.5.0", 1},
		inside: place{cpsUPS + "2.2.3.0", 1}, replace: cpsUPS + "2.2.5.0", yes: 2, test: cpsUPS + "7.2.3.0", tests: apcTests,
	},
	{
		object: "1.3.6.1.4.1.534", tree: xups + "2", maker: "Eaton", model: xups + "1.2.0", serial: xups + "1.6.0", firmware: xups + "1.3.0",
		// xupsOutputSource has the numbers of the standard list, and more: parallelCapacity(8),
		// parallelRedundant(9), highEfficiencyMode(10), maintenanceBypass(11), essMode(12).
		source: xups + "4.5.0", sources: map[int64]string{1: "other", 2: "none", 3: "normal", 4: "bypass", 5: "battery", 6: "booster", 7: "reducer", 8: "normal", 9: "normal", 10: "normal", 11: "bypass", 12: "normal"},
		left: place{xups + "2.1.0", 1}, charge: place{xups + "2.4.0", 1}, load: place{xups + "4.1.0", 1}, alarms: xups + "7.1.0",
		inside: place{xups + "6.1.0", 1}, replace: xups + "2.7.0", yes: 1,
		// xupsTestBatteryStatus: unknown(1), passed(2), failed(3), inProgress(4), notSupported(5),
		// inhibited(6), scheduled(7).
		test: xups + "8.2.0", tests: map[int64]string{1: "none", 2: "passed", 3: "failed", 4: "running", 6: "none", 7: "none"},
		inLines: xups + "3.4.1.2", inWatts: xups + "3.4.1.4", outVolts: xups + "4.4.1.2", outWatts: xups + "4.4.1.4",
	},
	{
		object: "1.3.6.1.4.1.705", tree: mgUPS + "5", maker: "Eaton", model: mgUPS + "1.1.0", serial: mgUPS + "1.7.0", firmware: mgUPS + "1.4.0",
		// Voltages and loads of this list are in the tables of its lines, in tenths of a volt and in percent.
		left: place{mgUPS + "5.1.0", 1}, charge: place{mgUPS + "5.2.0", 1}, inside: place{mgUPS + "5.7.0", 1}, replace: mgUPS + "5.11.0", yes: 1,
		// upsmgTestDiagResult: success(1), failed(2), none(3).
		test: mgUPS + "10.3.0", tests: map[int64]string{1: "passed", 2: "failed", 3: "none"}, outLoad: mgUPS + "7.2.1.4",
	},
}

// ups reads a UPS.
func (r *run) ups() error {
	if r.t.Kind != "ups" {
		return nil
	}
	if err := r.standardUPS(); err != nil {
		return r.miss(err, upsKeys...)
	}
	lists := []list{{"1.3.6.1.4.1.476", liebertFlexible + "10", (*run).liebertUPS}}
	for _, l := range upsLists {
		lists = append(lists, list{l.object, l.tree, func(r *run) (bool, error) { return r.makersUPS(l) }})
	}
	if _, err := r.byLists("ups", lists, true); err != nil {
		return r.miss(err, upsKeys...)
	}
	// The probes plugged into its card, by the maker of the card.
	if room := upsRooms[r.enterprise]; room != nil {
		if err := room(r); err != nil {
			return r.miss(err, upsKeys...)
		}
	}
	return r.miss(nil, upsKeys...)
}

// upsRooms read the sensors of the room that a UPS's card has, by the maker's number.
var upsRooms = map[uint32]func(r *run) error{
	enterpriseAPC: func(r *run) error { _, err := r.apcRoom(); return err },
	534:           (*run).eatonRoom,
	705:           (*run).eatonRoom,
	3808:          (*run).cpsRoom,
}

const (
	// xupsEnvRemoteTemp and xupsEnvRemoteHumidity, of the older probe on a wire.
	xupsRemoteTemperature = xups + "6.5.0"
	xupsRemoteHumidity    = xups + "6.6.0"
	// EATON-SENSOR-MIB, of the newer ones. temperatureTable 2.2: 1 the name; temperatureValueTable 2.3: 1 the
	// alarm (good(0), lowWarning(1), lowCritical(2), highWarning(3), highCritical(4)), 3 the value in
	// tenths, 4 whether it is there (communicationOK(2)); temperatureUnit: tenthOfDegKelvin(0),
	// tenthOfDegCelsius(1), tenthOfDegFarhenheit(2). The humidity in 3 and the digital inputs in 4 are laid
	// out the same.
	empTemperature = ".1.3.6.1.4.1.534.6.8.1.2."
	empHumidity    = ".1.3.6.1.4.1.534.6.8.1.3."
)

// eatonRoom reads the probes of an Eaton UPS's card.
func (r *run) eatonRoom() error {
	before := len(r.probes)
	for _, t := range []struct{ list, more, kind string }{{empTemperature, "temperature", roomTemperature}, {empHumidity, "humidity", roomHumidity}} {
		values, err := r.grid(t.list+"3.1.", 3, 1, 4)
		if err != nil {
			return err
		}
		if len(values) == 0 {
			continue
		}
		names, err := r.grid(t.list+"2.1.", still(1))
		if err != nil {
			return err
		}
		got, err := r.fixed(empTemperature + "5.0")
		if err != nil {
			return err
		}
		at := byNumber(names)
		for _, v := range values {
			if s := v.state(4); s != -1 && s != 2 {
				continue
			}
			n := v.signed(3, 0.1)
			if t.kind == roomTemperature && n != nil {
				switch number0(got[empTemperature+"5.0"]) {
				case 0:
					n = ptr(*n - 273.15)
				case 2:
					n = celsius(n, true)
				}
			}
			r.feels(cmp.Or(at[join(v.ix)].text(1), "Probe "+join(v.ix)), t.more, t.kind, n, epduStates[v.state(1)])
		}
	}
	if len(r.probes) > before {
		return nil
	}
	got, err := r.get(xupsRemoteTemperature, xupsRemoteHumidity)
	if err != nil {
		return err
	}
	if t := amount(got[xupsRemoteTemperature], 1); t != nil && *t > 0 {
		r.feels("Probe", "temperature", roomTemperature, t, "")
	}
	if h := amount(got[xupsRemoteHumidity], 1); h != nil && *h > 0 {
		r.feels("Probe", "humidity", roomHumidity, h, "")
	}
	return nil
}

// say stores a fact that nothing before has said.
func (r *run) say(key string, v any) {
	if _, ok := r.res.Facts[key]; !ok {
		r.res.Facts[key] = v
	}
}

// sayNumber is say for a number that may not be there, kept with d decimals.
func (r *run) sayNumber(key string, v *float64, d int) {
	if v != nil {
		r.say(key, round(*v, d))
	}
}

// standardUPS reads UPS-MIB.
func (r *run) standardUPS() error {
	got, err := r.get(upsBatteryStatus, upsSecondsOnBattery, upsMinutesRemaining, upsChargeRemaining, upsOutputSource, upsAlarmsPresent, upsBatteryTemperature, upsTestResults)
	if err != nil || len(got) == 0 {
		return err
	}
	f := r.res.Facts
	if w := upsSources[number0(got[upsOutputSource])]; w != "" {
		f["ups.output_source"] = w
	}
	if w := upsBatteries[number0(got[upsBatteryStatus])]; w != "" {
		f["ups.battery_status"] = w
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
	r.sayNumber("ups.runtime_seconds", amount(got[upsMinutesRemaining], 60), 0)
	if v := amount(got[upsChargeRemaining], 1); v != nil && *v <= 100 {
		f["ups.charge_pct"] = *v
	}
	// 0 is what cards without a sensor for it answer.
	if v := amount(got[upsBatteryTemperature], 1); v != nil && *v > 0 && *v < 150 {
		f["ups.temperature_c"] = *v
	}
	if w := upsTests[number0(got[upsTestResults])]; w != "" {
		f["ups.self_test"] = w
	}
	if v, ok := got[upsAlarmsPresent]; ok {
		n := number(v)
		f["ups.alarms"] = n
		if n > 0 {
			// Which they are, for the one that says the battery is bad.
			if err := r.fresh(upsAlarmDescr, 256, func(_ []uint32, v gosnmp.SnmpPDU) {
				if name, _ := v.Value.(string); strings.TrimPrefix(name, ".") == strings.TrimPrefix(upsBatteryBad, ".") {
					f["ups.battery_replace"] = true
				}
			}); err != nil {
				return err
			}
		}
	}
	// The lines: the lowest voltage is the one that sags first, the highest load the one that is
	// full first, and the power is that of all of them.
	in, err := r.table(upsInputLines, 3, 5)
	if err != nil {
		return err
	}
	if v := lowest(in, 3); v != nil {
		f["ups.input_volts"] = *v
	}
	// What it takes in is its output and its own losses. Many cards have the column and nothing in it, so 0 is
	// not a power, also not on battery.
	var taken *float64
	for _, line := range in {
		if v, ok := line[5]; ok && number(v) > 0 {
			taken = plus(taken, float64(number(v)))
		}
	}
	if taken != nil {
		f["ups.input_watts"] = *taken
	}
	out, err := r.table(upsOutputLines, 2, 4, 5)
	if err != nil {
		return err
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
	return nil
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

// maxRuntime is the longest time on battery that is believed: cards that cannot tell answer the most
// that a number holds.
const maxRuntime = 30 * 24 * 3600

// makersUPS reads what a maker's list has, and tells whether the device has the list.
func (r *run) makersUPS(l upsList) (bool, error) {
	what, err := r.fixed(filled(l.model, l.serial, l.firmware)...)
	if err != nil {
		return false, err
	}
	got, err := r.get(filled(l.source, l.battery, l.since.oid, l.left.oid, l.charge.oid, l.load.oid, l.in.oid, l.out.oid, l.watts.oid, l.alarms, l.inside.oid, l.replace, l.test, l.tested)...)
	if err != nil || len(got) == 0 {
		return false, err
	}
	at := func(p place) *float64 { return amount(got[p.oid], p.scale) }
	if r.t.Scope != collect.Status {
		r.identify(l.maker, text(what[l.model]), text(what[l.serial]), text(what[l.firmware]))
	}
	if w := l.sources[number0(got[l.source])]; w != "" {
		r.say("ups.output_source", w)
		r.say("ups.on_battery", w == "battery")
	}
	if w := l.batteries[number0(got[l.battery])]; w != "" {
		r.say("ups.battery_status", w)
	}
	r.sayNumber("ups.seconds_on_battery", at(l.since), 0)
	if v := at(l.left); v != nil && *v < maxRuntime {
		r.sayNumber("ups.runtime_seconds", v, 0)
	}
	for _, p := range []struct {
		key string
		at  place
	}{{"ups.charge_pct", l.charge}, {"ups.load_pct", l.load}, {"ups.output_watts", l.watts}} {
		if v := at(p.at); v != nil && *v > 0 && r.res.Facts[p.key] == 0.0 {
			// Some cards have a row for it in the standard list and nothing in it.
			r.res.Facts[p.key] = round(*v, 1)
		}
		r.sayNumber(p.key, at(p.at), 1)
	}
	for key, p := range map[string]place{"ups.input_volts": l.in, "ups.output_volts": l.out, "ups.temperature_c": l.inside} {
		// 0 is one that is not measured, or has nothing on it.
		if v := at(p); v != nil && *v > 0 {
			r.sayNumber(key, v, 1)
		}
	}
	if v := amount(got[l.alarms], 1); v != nil {
		r.say("ups.alarms", int64(*v))
	}
	if v := amount(got[l.replace], 1); v != nil && int64(*v) == l.yes {
		// Whatever said that it is good before: this is the maker's own word.
		r.res.Facts["ups.battery_replace"] = true
	} else if v != nil {
		r.say("ups.battery_replace", false)
	}
	if w := l.tests[number0(got[l.test])]; w != "" {
		if had, _ := r.res.Facts["ups.self_test"].(string); had == "" || had == "none" {
			r.res.Facts["ups.self_test"] = w
		}
	}
	if day := text(got[l.tested]); day != "" && !strings.EqualFold(day, "unknown") {
		r.say("ups.self_test_on", day)
	}
	return true, r.upsLines(l)
}

// filled are the places of a list that has them.
func filled(oids ...string) []string {
	return slices.DeleteFunc(oids, func(oid string) bool { return oid == "" })
}

// upsLines reads the tables of a maker's list that have a value for each line, for what is not known yet.
func (r *run) upsLines(l upsList) error {
	for _, t := range []struct {
		key, oid string
		join     func(have *float64, v float64) *float64
	}{
		{"ups.input_volts", l.inLines, least}, {"ups.input_watts", l.inWatts, plusSome}, {"ups.output_volts", l.outVolts, least}, {"ups.output_watts", l.outWatts, plus}, {"ups.load_pct", l.outLoad, most},
	} {
		if _, ok := r.res.Facts[t.key]; ok || t.oid == "" {
			continue
		}
		var out *float64
		if err := r.column(t.oid, 64, func(_ []uint32, v gosnmp.SnmpPDU) {
			if n := amount(v, 1); n != nil {
				out = t.join(out, *n)
			}
		}); err != nil {
			return err
		}
		r.sayNumber(t.key, out, 1)
	}
	return nil
}

// plusSome is the sum of a number that may not be there and another that is more than 0.
func plusSome(a *float64, v float64) *float64 {
	if v <= 0 {
		return a
	}
	return plus(a, v)
}

// least is the smaller of a number that may not be there and another that is more than 0.
func least(a *float64, v float64) *float64 {
	if v <= 0 || a != nil && *a <= v {
		return a
	}
	return &v
}

// liebertUPS reads a Vertiv or Liebert UPS by the points of its card's list (liebert.go).
func (r *run) liebertUPS() (bool, error) {
	p, err := r.points(4150, 4153, 4156, 4208, 4240, 4244, 4871, 4872, 6181)
	if err != nil || len(p) == 0 {
		return false, err
	}
	if r.t.Scope != collect.Status {
		r.identify("Vertiv", p[4240].text, p[4244].text, "")
	}
	// UPS Output Source and UPS Battery Status are words, the ones that the standard list has.
	if w := strings.ToLower(p[4872].text); w != "" {
		w = cmp.Or(map[string]string{"off": "none", "maintenance bypass": "bypass", "eco mode": "normal"}[w], w)
		r.say("ups.output_source", w)
		r.say("ups.on_battery", w == "battery")
	}
	if w := strings.ToLower(p[4871].text); w == "normal" || w == "low" || w == "depleted" {
		r.say("ups.battery_status", w)
	}
	// Battery Time Remaining in minutes, Battery Percentage Charge, Battery Temperature in degrees
	// Celsius, and System Output Power in watts or kilowatts, as its unit says.
	r.sayNumber("ups.runtime_seconds", scaled(p[4150].value, 60), 0)
	r.sayNumber("ups.charge_pct", p[4153].value, 1)
	r.sayNumber("ups.temperature_c", p[4156].value, 1)
	r.sayNumber("ups.output_watts", p[4208].watts(), 0)
	switch w := strings.ToLower(p[6181].text); {
	case strings.HasPrefix(w, "pass"):
		r.say("ups.self_test", "passed")
	case strings.HasPrefix(w, "fail"):
		r.say("ups.self_test", "failed")
	case strings.Contains(w, "progress"):
		r.say("ups.self_test", "running")
	}
	// The events are in a group of their own, each with whether it is active now: 6182 is Replace Battery.
	replace, err := r.event(6182)
	if err != nil {
		return true, err
	}
	if replace != nil {
		r.say("ups.battery_replace", *replace)
	}
	return true, nil
}

// scaled is a number that may not be there times another.
func scaled(v *float64, by float64) *float64 {
	if v == nil {
		return nil
	}
	x := *v * by
	return &x
}
