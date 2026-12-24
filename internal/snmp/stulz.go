package snmp

import (
	"cmp"
	"strings"

	"github.com/gosnmp/gosnmp"

	"github.com/kanggu12/dcimsum/internal/hw/bmc"
)

// Stulz's cooling units, through the WIB 8000 card (Stulz-WIB8000-MIB, enterprise 29462). One card
// answers for all the units on its bus: a row is of a bus, a unit and a module of it. Temperatures and
// humidities are in tenths.

const (
	stulz = ".1.3.6.1.4.1.29462.10."
	// unitsettingName, by bus and unit.
	stulzName = stulz + "1.1.6.1.1.393221"
	// infoValAirunitTemperature: unitAirTemperature 1170, unitReturnAirTemperature 1192 and
	// unitSupplyAirTemperature 1193. infoValAirunitHumidity: unitHumidity 1171, unitReturnAirHumidity 1194.
	stulzAir       = stulz + "2.1.1.1.1.1.1.1.1.1170"
	stulzReturn    = stulz + "2.1.1.1.1.1.1.1.1.1192"
	stulzSupply    = stulz + "2.1.1.1.1.1.1.1.1.1193"
	stulzHumidity  = stulz + "2.1.1.1.1.2.1.1.1171"
	stulzReturnHum = stulz + "2.1.1.1.1.2.1.1.1194"
	// fan1Speed in percent, unitOnOff (0 or 1), and what is wrong: busalarm and generalError (0 or 1).
	stulzFan   = stulz + "2.1.1.2.4.1.1.6932"
	stulzOn    = stulz + "2.1.4.1.1.1.1013"
	stulzBus   = stulz + "2.1.4.1.1.1.10"
	stulzError = stulz + "2.1.4.2.1.1.8"
)

// stulzUnits reads the units behind a card, and tells whether this is one.
func (r *run) stulzUnits() (bool, error) {
	type unit struct {
		name                          string
		supply, back, humidity, speed *float64
		on, wrong, silent             bool
	}
	by := map[string]*unit{}
	var order []*unit
	at := func(ix []uint32) *unit {
		if len(ix) < 2 {
			return nil
		}
		k := join(ix[:2])
		if by[k] == nil {
			by[k] = &unit{name: "Unit " + k, on: true}
			order = append(order, by[k])
		}
		return by[k]
	}
	for i, c := range []struct {
		oid string
		f   func(u *unit, v gosnmp.SnmpPDU)
	}{
		{stulzName, func(u *unit, v gosnmp.SnmpPDU) { u.name = cmp.Or(text(v), u.name) }},
		{stulzSupply, func(u *unit, v gosnmp.SnmpPDU) { u.supply = signed(v, 0.1) }},
		{stulzReturn, func(u *unit, v gosnmp.SnmpPDU) { u.back = signed(v, 0.1) }},
		{stulzAir, func(u *unit, v gosnmp.SnmpPDU) {
			// What the unit controls by, for one that has no sensor for the air it takes back.
			if u.back == nil {
				u.back = signed(v, 0.1)
			}
		}},
		{stulzReturnHum, func(u *unit, v gosnmp.SnmpPDU) { u.humidity = amount(v, 0.1) }},
		{stulzHumidity, func(u *unit, v gosnmp.SnmpPDU) {
			if u.humidity == nil {
				u.humidity = amount(v, 0.1)
			}
		}},
		{stulzFan, func(u *unit, v gosnmp.SnmpPDU) { u.speed = amount(v, 1) }},
		{stulzOn, func(u *unit, v gosnmp.SnmpPDU) { u.on = number(v) != 0 }},
		{stulzError, func(u *unit, v gosnmp.SnmpPDU) { u.wrong = number(v) != 0 }},
		{stulzBus, func(u *unit, v gosnmp.SnmpPDU) { u.silent = number(v) != 0 }},
	} {
		if err := r.readColumn(c.oid, i == 0, 4096, func(ix []uint32, v gosnmp.SnmpPDU) {
			if u := at(ix); u != nil {
				c.f(u, v)
			}
		}); err != nil {
			return len(order) > 0, err
		}
		if i == 0 && len(order) == 0 {
			return false, nil
		}
	}
	var rows []any
	alarms := []any{}
	seen, told := map[string]int{}, map[string]int{}
	var supply, back, humidity, speed *float64
	mode := "standby"
	for _, u := range order {
		name := uniq(seen, strings.TrimSpace(u.name))
		m, status := "on", bmc.OK
		if !u.on {
			m = "standby"
		} else {
			mode = "on"
		}
		if u.wrong {
			status = bmc.Warning
			alarms = append(alarms, row{"alarm": uniq(told, name+": general error"), "code": int64(8)})
		}
		if u.silent {
			status = bmc.Warning
			alarms = append(alarms, row{"alarm": uniq(told, name+": no answer on the bus"), "code": int64(10)})
		}
		rows = append(rows, row{"name": name, "mode": m, "supply_c": opt(u.supply, 1), "return_c": opt(u.back, 1), "humidity_pct": opt(u.humidity, 1), "fan_pct": opt(u.speed, 1), "status": status})
		if u.on {
			// Of several units, what is said of them together is the warmest and the fastest of those that run.
			supply, back, humidity, speed = more(supply, u.supply), more(back, u.back), more(humidity, u.humidity), more(speed, u.speed)
		}
	}
	r.sayNumber("cooling.supply_c", supply, 1)
	r.sayNumber("cooling.return_c", back, 1)
	r.sayNumber("cooling.humidity_pct", humidity, 1)
	r.sayNumber("cooling.fan_pct", speed, 1)
	r.say("cooling.mode", mode)
	r.res.Facts["cooling.alarms"] = alarms
	if len(rows) > 1 {
		r.setRows("cooling.units", rows)
	}
	r.identify("Stulz", "WIB 8000", "", "")
	return true, nil
}

// more is the greater of two numbers, either of which may not be there.
func more(a, b *float64) *float64 {
	if b == nil {
		return a
	}
	return most(a, *b)
}
