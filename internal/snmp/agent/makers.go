package agent

import (
	"fmt"
	"strconv"
)

// One device of each maker whose list is read beside APC's, Raritan's and the standard ones. Their names,
// serial numbers and readings are made up; the objects are laid out as the makers' MIBs have them, and the
// tests in internal/snmp name each.

// device begins a device: what it says it is.
func device(object, descr, name string) *Values {
	return NewValues().Text("1.3.6.1.2.1.1.1.0", descr).OID("1.3.6.1.2.1.1.2.0", object).Ticks("1.3.6.1.2.1.1.3.0", 864000*100).Text("1.3.6.1.2.1.1.5.0", name)
}

// row sets the columns of one row of a table: a number, a text, or a name in the tree.
func (v *Values) row(entry, row string, columns map[int]any) *Values {
	for c, x := range columns {
		name := entry + strconv.Itoa(c) + "." + row
		switch x := x.(type) {
		case int:
			v.Int(name, int64(x))
		case string:
			v.Text(name, x)
		case tree:
			v.OID(name, string(x))
		}
	}
	return v
}

// tree is a value that is a name in the tree.
type tree string

const enterprises = "1.3.6.1.4.1."

// Geist is a Vertiv Geist PDU: three phases, six breakers of which two are empty, eight outlets that are
// switched and measured, the last of them off, a temperature and humidity sensor in Fahrenheit, two doors
// and a water sensor.
func Geist(name, serial string) *Values {
	v := device(enterprises+"21239.42.1.32", "Geist rack PDU", name)
	g := enterprises + "21239.5.2."
	v.Text(g+"1.1.0", "Geist rPDU").Text(g+"1.2.0", "5.10.4").Int(g+"1.7.0", 0).Text(g+"1.8.0", "EX-GU2-8").Text(g+"1.10.0", serial)
	v.row(g+"3.1.1.", "1", map[int]any{4: "rPDU", 9: 3100, 10: 3200})
	for p := 1; p <= 3; p++ {
		l := string(rune('@' + p))
		v.row(g+"3.2.1.", strconv.Itoa(p), map[int]any{2: "Phase " + l, 3: "Phase " + l, 4: 2300 + p, 8: 400 + 10*p, 12: 1000 + 10*p})
		v.row(g+"3.4.1.", strconv.Itoa(p), map[int]any{2: "Line " + l, 3: "Line " + l, 4: 0})
	}
	for b := 1; b <= 6; b++ {
		v.row(g+"3.3.1.", strconv.Itoa(b), map[int]any{2: fmt.Sprintf("Circuit %d", b), 3: fmt.Sprintf("Circuit %d", b), 4: max(0, 500-100*b)})
	}
	for o := 1; o <= 8; o++ {
		state, amps := 1, 50*o
		if o == 8 {
			state, amps = 2, 0
		}
		v.row(g+"3.5.1.", strconv.Itoa(o), map[int]any{2: fmt.Sprintf("Outlet %d", o), 3: fmt.Sprintf("cn%02d", o), 4: state, 11: 1})
		v.row(g+"3.6.1.", strconv.Itoa(o), map[int]any{2: fmt.Sprintf("Outlet %d", o), 3: fmt.Sprintf("cn%02d", o), 8: amps, 12: amps * 2})
	}
	v.row(g+"9.1.", "1", map[int]any{3: "Cold aisle", 4: 1, 5: 743, 6: 44, 7: 507})
	v.row(g+"9.1.", "2", map[int]any{3: "Pulled out", 4: 0, 5: 0, 6: 0, 7: 0})
	v.row(g+"13.1.", "1", map[int]any{3: "Doors", 4: 1, 5: "Front door", 6: 2, 8: "Rear door", 9: 1})
	return v.row(g+"11.1.", "1", map[int]any{3: "Under the floor", 4: 1, 5: 0, 6: "No Leak", 7: 4})
}

// GeistWatchdog is a Vertiv Geist Watchdog: its own sensors in Celsius, and one on a wire.
func GeistWatchdog(name string) *Values {
	v := device(enterprises+"21239.42.1.1", "Geist Watchdog 100", name)
	g := enterprises + "21239.5.1."
	v.Text(g+"1.1.0", "Watchdog 100").Text(g+"1.2.0", "3.4.0").Int(g+"1.7.0", 1)
	v.row(g+"2.1.", "1", map[int]any{3: "Room", 4: 1, 5: 238, 6: 41, 7: 98})
	return v.row(g+"4.1.", "1", map[int]any{3: "Rack top", 4: 1, 5: 271})
}

// LiebertRack is a Vertiv MPH2 PDU: one line, two branches and six receptacles, with a leak and a
// temperature sensor.
func LiebertRack(name, serial string) *Values {
	v := device(enterprises+"476.1.42", "Liebert MPH2", name)
	l := enterprises + "476.1.42.3.8."
	v.row(l+"30.20.1.", "1.1", map[int]any{20: "EX-MPH2", 35: 320, 55: serial, 60: "0.4.6", 65: 2100})
	v.row(l+"30.40.1.", "1.1.1", map[int]any{15: 1, 19: 2304, 21: 93, 22: 931, 63: 2100})
	for b := 1; b <= 2; b++ {
		v.row(l+"40.20.1.", fmt.Sprintf("1.%d", b), map[int]any{8: "", 20: fmt.Sprintf("1-%d", b), 75: 160, 115: 700 * b, 130: 310 * b})
		for o := 1; o <= 3; o++ {
			state, watts := 2, 100*o
			if b == 2 && o == 3 {
				state, watts = 1, 0
			}
			v.row(l+"50.20.1.", fmt.Sprintf("1.%d.%d", b, o), map[int]any{10: fmt.Sprintf("srv%d%d", b, o), 25: fmt.Sprintf("1-%d-%d", b, o), 50: 3, 61: watts / 2, 65: watts, 90: 5, 95: state})
		}
	}
	v.row(l+"60.15.1.", "1.1", map[int]any{10: 1, 15: "S1", 20: "Rack top", 70: 262})
	return v.row(l+"60.15.1.", "2.1", map[int]any{10: 6, 15: "S2", 20: "Drip tray", 165: 1})
}

// LiebertCooling is a Vertiv cooling unit that answers with the tables of its card: running, with the air
// filter to be changed, and water under the floor where leak says so.
func LiebertCooling(name, serial string, leak bool) *Values {
	v := device(enterprises+"476.1.42", "Liebert cooling unit", name)
	e := enterprises + "476.1.42.3.4."
	for i, t := range [][2]int{{1, 24}, {3, 17}, {2, 25}} {
		v.row(e+"1.3.3.1.", strconv.Itoa(i+1), map[int]any{2: tree(fmt.Sprintf("%s1.1.%d", e, t[0])), 3: t[1]})
	}
	v.row(e+"2.2.3.1.", "1", map[int]any{2: tree(e + "2.1.2"), 3: 46})
	v.Int(e+"3.1.0", 1).Int(e+"3.2.0", 1).Int(e+"3.9.0", 40).Int(e+"3.16.0", 65)
	c := enterprises + "476.1.42.3.2."
	v.row(c+"3.1.", "7", map[int]any{1: 7, 2: tree(c + "1.78")})
	if leak {
		v.row(c+"3.1.", "9", map[int]any{1: 9, 2: tree(c + "1.14")})
	}
	d := enterprises + "476.1.42.2.4.2.1."
	return v.row(d, "1", map[int]any{4: "EX-CRV", 7: serial})
}

// LiebertUPS is a Vertiv UPS whose card answers with points: on the utility, with the battery to be
// replaced and the last test failed where worn says so.
func LiebertUPS(name, serial string, worn bool) *Values {
	v := device(enterprises+"476.1.42", "Liebert UPS", name)
	p := enterprises + "476.1.42.3.9."
	v.Int(p+"10.0", 9)
	points := map[int][2]string{4150: {"39.5", "min"}, 4153: {"99", "%"}, 4156: {"21.3", "deg C"}, 4208: {"4", "kW"}, 4240: {"EX-GXT", ""}, 4244: {serial, ""}, 4871: {"Normal", ""}, 4872: {"Normal", ""}, 6181: {"Passed", ""}}
	event := "Inactive Event"
	if worn {
		points[6181], event = [2]string{"Failed", ""}, "Active Warning"
	}
	for n, x := range points {
		v.Text(fmt.Sprintf("%s20.1.20.1.2.1.%d", p, n), x[0]).Text(fmt.Sprintf("%s20.1.30.1.2.1.%d", p, n), x[1])
	}
	return v.Text(p+"20.1.20.1.2.100.6182", event)
}

// Eaton is two Eaton ePDUs of three phases in a chain, with a breaker that is overloaded in the second, four
// outlets each, and a probe on the first.
func Eaton(name, serial string) *Values {
	v := device(enterprises+"534.6.6.7", "Eaton ePDU MA", name)
	e := enterprises + "534.6.6.7."
	for u := range 2 {
		at := strconv.Itoa(u)
		v.row(e+"1.2.1.", at, map[int]any{2: "ePDU MA", 3: "EX-EMA", 4: fmt.Sprintf("%s%d", serial, u), 5: "05.01.0002", 9: u})
		v.row(e+"3.5.1.", at+".1", map[int]any{4: 1500 + 100*u})
		for p := 1; p <= 3; p++ {
			i := fmt.Sprintf("%d.1.%d", u, p)
			v.row(e+"3.2.1.", i, map[int]any{2: p + 1, 3: 230000 + p})
			v.row(e+"3.3.1.", i, map[int]any{2: p + 2, 3: 16000, 4: 2000 + 100*p, 5: 0, 12: fmt.Sprintf("L%d", p)})
			v.row(e+"3.4.1.", i, map[int]any{2: p, 4: 500 + u})
		}
		for g := 1; g <= 3; g++ {
			i := fmt.Sprintf("%d.%d", u, g)
			amps, state := 2000*g, 0
			if u == 1 && g == 3 {
				amps, state = 17200, 4
			}
			v.row(e+"5.1.1.", i, map[int]any{3: fmt.Sprintf("Section %c", '@'+g), 4: 1, 5: 1})
			v.row(e+"5.4.1.", i, map[int]any{2: 16000, 3: amps, 4: state})
			v.row(e+"5.5.1.", i, map[int]any{3: amps * 230 / 1000})
		}
		// A group that someone made, which no breaker is of.
		v.row(e+"5.1.1.", at+".4", map[int]any{3: "Cluster", 4: 5, 5: 0})
		for o := 1; o <= 4; o++ {
			i := fmt.Sprintf("%d.%d", u, o)
			v.row(e+"6.1.1.", i, map[int]any{2: strconv.Itoa(o), 3: fmt.Sprintf("gpu%d%d", u, o), 6: fmt.Sprintf("A%d", o)})
			v.row(e+"6.4.1.", i, map[int]any{3: 500 * o})
			v.row(e+"6.5.1.", i, map[int]any{3: 110 * o})
			v.row(e+"6.6.1.", i, map[int]any{2: 1, 3: -1, 4: -1, 5: -1, 8: 2, 9: 1})
		}
	}
	v.row(e+"7.1.1.", "0.1", map[int]any{2: "Rack inlet", 3: 1, 4: 215, 5: 0})
	v.row(e+"7.1.1.", "1.1", map[int]any{2: "", 3: 0, 4: -2731, 5: 0})
	return v.row(e+"7.2.1.", "0.1", map[int]any{2: "Rack inlet", 3: 1, 4: 455, 5: 0})
}

// EatonUPS is an Eaton UPS whose card has XUPS-MIB and nothing of the standard list, with a sensor.
func EatonUPS(name, serial string) *Values {
	v := device(enterprises+"534.1", "Eaton 9PX", name)
	x := enterprises + "534.1."
	v.Text(x+"1.2.0", "EX-9PX").Text(x+"1.3.0", "1.20").Text(x+"1.6.0", serial).Int(x+"2.1.0", 1860).Int(x+"2.4.0", 97).Int(x+"2.7.0", 2)
	for l := 1; l <= 3; l++ {
		v.row(x+"3.4.1.", strconv.Itoa(l), map[int]any{2: 229 + l, 4: 850}).row(x+"4.4.1.", strconv.Itoa(l), map[int]any{2: 230, 4: 800})
	}
	v.Int(x+"4.1.0", 27).Int(x+"4.5.0", 3).Int(x+"6.1.0", 26).Gauge(x+"7.1.0", 0).Int(x+"8.2.0", 2)
	s := enterprises + "534.6.8.1."
	v.Int(s+"2.5.0", 1).row(s+"2.2.1.", "1.1", map[int]any{1: "Battery room"}).row(s+"2.3.1.", "1.1", map[int]any{1: 0, 3: 243, 4: 2})
	return v.row(s+"3.2.1.", "1.1", map[int]any{1: "Battery room"}).row(s+"3.3.1.", "1.1", map[int]any{1: 0, 3: 391, 4: 2})
}

// Sentry3 is a Server Technology PDU with the older list: two inputs, six outlets, a sensor in Fahrenheit
// and water.
func Sentry3(name, serial string) *Values {
	v := device(enterprises+"1718.3", "Sentry Switched CDU", name)
	s := enterprises + "1718.3."
	v.Text(s+"1.1.0", "Sentry Switched CDU Version 7.1f").Int(s+"1.6.0", 1480).Int(s+"1.14.0", 5)
	v.row(s+"2.1.1.", "1", map[int]any{6: serial, 7: "EX-CWG"})
	for i := 1; i <= 2; i++ {
		id := "A" + string(rune('@'+i))
		v.row(s+"2.2.1.", fmt.Sprintf("1.%d", i), map[int]any{2: id, 3: "TowerA_Infeed" + id[1:], 6: 0, 7: 320 * i, 10: 30, 11: 2080, 12: 740})
		for o := 1; o <= 3; o++ {
			v.row(s+"2.3.1.", fmt.Sprintf("1.%d.%d", i, o), map[int]any{2: fmt.Sprintf("%s%d", id, o), 3: fmt.Sprintf("db%d%d", i, o), 4: "\x20", 5: 1, 7: 100 * o, 14: -1})
		}
	}
	v.row(s+"2.4.1.", "1", map[int]any{5: "Under the rack", 6: 0})
	v.row(s+"2.5.1.", "1.1", map[int]any{3: "Rack front", 4: 0, 5: 0, 6: 716, 9: 0, 10: 47, 13: 1})
	return v.row(s+"2.5.1.", "1.2", map[int]any{3: "", 4: 1, 5: 1, 6: -1, 9: 1, 10: -1, 13: 1})
}

// Sentry4 is a Server Technology PDU of the PRO series: a cord with three lines, a branch that is at its
// warning, and six outlets of which the first is only measured.
func Sentry4(name, serial string) *Values {
	v := device(enterprises+"1718.4", "Sentry Switched PDU", name)
	s := enterprises + "1718.4.1."
	v.Text(s+"1.1.3.0", "Version 8.0n").row(s+"2.2.1.", "1", map[int]any{4: serial, 5: "EX-PRO2"}).Int(s+"8.1.11.0", 5).Int(s+"9.1.10.0", 0)
	v.row(s+"3.2.1.", "1.1", map[int]any{2: "AA", 3: "Master_Cord_A", 10: 30, 12: 10807}).row(s+"3.3.1.", "1.1", map[int]any{3: 5200, 4: 0, 7: 481})
	for l := 1; l <= 3; l++ {
		i := fmt.Sprintf("1.1.%d", l)
		v.row(s+"4.2.1.", i, map[int]any{4: fmt.Sprintf("AA:L%d", l), 6: 30}).row(s+"4.3.1.", i, map[int]any{3: 1400 + 10*l, 4: 0}).row(s+"5.3.1.", i, map[int]any{3: 2080})
		status, amps := 0, 600
		if l == 3 {
			status, amps = 16, 1650
		}
		v.row(s+"7.2.1.", i, map[int]any{4: fmt.Sprintf("AA:BR%d", l), 6: 20}).row(s+"7.3.1.", i, map[int]any{3: amps, 4: status})
	}
	for o := 1; o <= 6; o++ {
		i, able := fmt.Sprintf("1.1.%d", o), "\x80"
		if o == 1 {
			able = "\x00"
		}
		v.row(s+"8.2.1.", i, map[int]any{2: fmt.Sprintf("AA%d", o), 3: fmt.Sprintf("sw%d", o), 5: able}).row(s+"8.3.1.", i, map[int]any{1: 1, 3: 150 * o, 7: 300 * o})
	}
	v.row(s+"9.2.1.", "1.1", map[int]any{2: "A1", 3: "Rack front"}).row(s+"9.3.1.", "1.1", map[int]any{1: 229, 2: 0})
	v.row(s+"9.2.1.", "1.2", map[int]any{2: "A2", 3: "Unplugged"}).row(s+"9.3.1.", "1.2", map[int]any{1: -410, 2: 7})
	return v.row(s+"10.2.1.", "1.1", map[int]any{2: "A1", 3: "Rack humidity"}).row(s+"10.3.1.", "1.1", map[int]any{1: 38, 2: 0})
}

// CyberPower is a CyberPower PDU with the newer list: one phase, two banks and eight outlets.
func CyberPower(name, serial string) *Values {
	v := device(enterprises+"3808.1.1.6", "CPS Power Distributed Unit", name)
	c := enterprises + "3808.1.1.6."
	v.row(c+"2.2.1.", "1", map[int]any{7: "1.3.4", 9: "EX-PDU81", 10: serial}).row(c+"3.3.1.", "1", map[int]any{2: 1, 4: 16, 10: 10}).row(c+"3.4.1.", "1", map[int]any{2: 1, 4: 1, 18: 1610})
	v.row(c+"4.4.1.", "1", map[int]any{2: 1, 3: 1, 4: 1, 5: 71, 6: 2290, 7: 1610})
	for b := 1; b <= 2; b++ {
		v.row(c+"5.4.1.", strconv.Itoa(b), map[int]any{2: 1, 3: b, 4: 1, 5: 30 + b})
	}
	for o := 1; o <= 8; o++ {
		i := strconv.Itoa(o)
		v.row(c+"6.1.2.1.", i, map[int]any{7: 2}).row(c+"6.1.4.1.", i, map[int]any{2: 1, 3: o, 4: "Outlet" + i, 5: 1}).row(c+"6.2.4.1.", i, map[int]any{2: 1, 3: o, 4: "Outlet" + i, 6: o, 7: 20 * o})
	}
	e := enterprises + "3808.1.1.4."
	v.Text(e+"1.1.0", "Rack sensor").Int(e+"2.1.0", 734).Int(e+"2.6.0", 230).Int(e+"3.1.0", 39)
	return v.row(e+"4.2.1.", "1", map[int]any{2: "Rack door", 3: 2})
}

// CyberPowerUPS is a CyberPower UPS on its battery, with that battery to be replaced.
func CyberPowerUPS(name, serial string) *Values {
	v := device(enterprises+"3808.1.1.1", "UPS SNMP Card", name)
	u := enterprises + "3808.1.1.1."
	v.Text(u+"1.1.1.0", "EX-PR2200").Text(u+"1.2.1.0", "1.17").Text(u+"1.2.3.0", serial).Int(u+"2.1.1.0", 3).Ticks(u+"2.1.2.0", 12000).Gauge(u+"2.2.1.0", 38).Gauge(u+"2.2.3.0", 31)
	v.Ticks(u+"2.2.4.0", 60000).Int(u+"2.2.5.0", 2).Gauge(u+"3.2.1.0", 0).Int(u+"4.1.1.0", 3).Gauge(u+"4.2.1.0", 2300).Gauge(u+"4.2.3.0", 41)
	return v.Gauge(u+"4.2.5.0", 820).Int(u+"7.2.3.0", 1)
}

// APCUPS is an APC UPS whose card has PowerNet-MIB alone, with a probe.
func APCUPS(name, serial string) *Values {
	v := device(enterprises+"318.1.3.27", "APC Web/SNMP Management Card", name)
	u := enterprises + "318.1.1.1."
	v.Text(u+"1.1.1.0", "EX Smart-UPS").Text(u+"1.2.1.0", "09.8").Text(u+"1.2.3.0", serial).Int(u+"2.1.1.0", 2).Ticks(u+"2.1.2.0", 0).Gauge(u+"2.2.1.0", 100).Gauge(u+"2.2.2.0", 27)
	v.Ticks(u+"2.2.3.0", 456000).Int(u+"2.2.4.0", 1).Gauge(u+"3.2.1.0", 231).Int(u+"4.1.1.0", 2).Gauge(u+"4.2.1.0", 230).Gauge(u+"4.2.3.0", 22).Int(u+"4.2.8.0", 610)
	v.Int(u+"7.2.3.0", 1).Text(u+"7.2.4.0", "11/02/2026")
	p := enterprises + "318.1.1.25.1.2.1."
	return v.row(p, "1.1", map[int]any{3: "UPS room", 6: 22, 7: 45, 9: 1, 10: 2})
}

// Panduit is a Panduit G5 PDU: one phase, two breakers, and four outlets, with a leak on a rope.
func Panduit(name, serial string) *Values {
	v := device(enterprises+"19536.10.1", "Panduit G5 PDU", name)
	p := enterprises + "19536.10.1."
	v.row(p+"1.2.1.", "1", map[int]any{5: "3.3.6", 7: "EX-P24", 8: serial}).row(p+"2.1.1.", "1", map[int]any{5: 1350})
	v.row(p+"3.1.1.", "1.1", map[int]any{2: "L1", 3: 5, 5: 2298, 11: 3200, 12: 604, 13: 1, 20: 1350})
	for b := 1; b <= 2; b++ {
		v.row(p+"3.1.1.", fmt.Sprintf("1.%d", b+1), map[int]any{2: fmt.Sprintf("B%d", b), 3: 2, 5: 2298, 11: 1600, 12: 300 * b, 13: 1, 20: 675})
	}
	v.row(p+"3.1.1.", "1.4", map[int]any{2: "00", 3: 0, 5: 0, 11: 0, 12: 0, 13: 0, 20: 0})
	for o := 1; o <= 4; o++ {
		i := fmt.Sprintf("1.%d", o)
		v.row(p+"5.1.1.", i, map[int]any{2: fmt.Sprintf("OUTLET %d", o), 5: 100 * o, 13: 220 * o}).row(p+"5.2.1.", i, map[int]any{1: 2, 2: -1, 3: -1, 4: -1, 7: 5, 8: 1})
	}
	v.row(p+"4.1.1.", "1", map[int]any{1: 1}).row(p+"4.2.1.", "1.1", map[int]any{2: "Cold aisle", 3: 2, 4: 23, 5: 1})
	return v.row(p+"4.7.1.", "1.1", map[int]any{2: "Rope", 3: 2, 4: 2})
}

// Enlogic is an Enlogic PDU: three phases, three breakers, four outlets, and a door.
func Enlogic(name, serial string) *Values {
	v := device(enterprises+"38446.1", "Enlogic PDU", name)
	e := enterprises + "38446.1."
	v.row(e+"1.2.1.", "1", map[int]any{10: "EX-EN", 11: serial, 13: "2.0.4"}).row(e+"2.3.1.", "1", map[int]any{11: "16A"}).row(e+"2.4.1.", "1", map[int]any{4: 1180})
	for i := 1; i <= 3; i++ {
		at := fmt.Sprintf("1.%d", i)
		v.row(e+"3.4.1.", at, map[int]any{3: 5, 5: 200 + i, 6: 230, 7: 390 + i}).row(e+"4.4.1.", at, map[int]any{3: fmt.Sprintf("B%d", i), 4: 5, 5: 200 + i})
	}
	for o := 1; o <= 4; o++ {
		at := fmt.Sprintf("1.%d", o)
		v.row(e+"5.2.1.", at, map[int]any{6: 5}).row(e+"5.4.1.", at, map[int]any{2: o, 3: fmt.Sprintf("OUTLET %d", o), 4: 1}).row(e+"5.9.1.", at, map[int]any{2: o, 3: fmt.Sprintf("OUTLET %d", o), 5: 50 * o, 6: 110 * o})
	}
	v.row(e+"6.2.1.", "1.1", map[int]any{2: "Front door", 6: 3, 7: 0}).row(e+"6.4.1.", "1.1", map[int]any{4: 2, 5: 1, 6: 1, 8: 0})
	return v.row(e+"6.2.1.", "1.2", map[int]any{2: "Rack top", 6: 1, 7: 1}).row(e+"6.4.1.", "1.2", map[int]any{4: 2, 5: 5, 6: 31, 8: 314})
}

// TrippLite is a Tripp Lite PDU: one phase, two circuits and four outlets, one of which cannot be switched.
func TrippLite(name string) *Values {
	v := device(enterprises+"850.1.1.1", "PDU card", name)
	t := enterprises + "850.1.1."
	v.row(t+"1.2.1.", "1", map[int]any{4: "TRIPP LITE", 5: "EX-PDUMV"}).row(t+"3.2.3.1.1.1.", "1", map[int]any{10: 24}).row(t+"3.2.3.1.2.1.", "1.1", map[int]any{4: 2070, 7: 910, 8: 1840})
	for c := 1; c <= 2; c++ {
		v.row(t+"3.2.3.4.1.1.", fmt.Sprintf("1.%d", c), map[int]any{4: 455, 5: 1600, 8: 920})
	}
	for o := 1; o <= 4; o++ {
		can := 1
		if o == 4 {
			can = 2
		}
		v.row(t+"3.2.3.3.1.1.", fmt.Sprintf("1.%d", o), map[int]any{2: fmt.Sprintf("Load %d", o), 3: "", 4: 2, 5: can, 8: 100 * o, 9: 200 * o})
	}
	return v
}

// Stulz is a WIB 8000 card with two cooling units on its bus, the second standing by with an error.
func Stulz(name string) *Values {
	v := device(enterprises+"29462.10", "Stulz WIB8000", name)
	s := enterprises + "29462.10."
	for u := 1; u <= 2; u++ {
		at := fmt.Sprintf(".1.%d.1", u)
		v.Text(fmt.Sprintf("%s1.1.6.1.1.393221.1.%d", s, u), fmt.Sprintf("CRAC-%d         ", u))
		for oid, n := range map[string]int64{
			"2.1.1.1.1.1.1.1.1.1192": 250 + int64(u), "2.1.1.1.1.1.1.1.1.1193": 180 + int64(u), "2.1.1.1.1.2.1.1.1194": 420, "2.1.1.2.4.1.1.6932": int64(80 * (2 - u)),
			"2.1.4.1.1.1.1013": int64(2 - u), "2.1.4.1.1.1.10": 0, "2.1.4.2.1.1.8": int64(u - 1),
		} {
			v.Int(s+oid+at, n)
		}
	}
	return v
}

// variables are what a Rittal CMC III has: a list of names, values as text and how good each is.
func (v *Values) variables(dev int, list [][3]any) *Values {
	c := enterprises + "2606.7.4.2.2.1."
	for i, x := range list {
		at := fmt.Sprintf("%d.%d", dev, i+1)
		v.row(c, at, map[int]any{3: x[0], 10: x[1], 14: x[2]})
	}
	return v
}

// cmc begins a device with a CMC III in it. The first device in each is the unit itself, whose own
// temperature and voltages are no sensors of the room.
func cmc(descr, name, serial, model string) *Values {
	v := device(enterprises+"2606.7", descr, name)
	c := enterprises + "2606.7."
	return v.Text(c+"2.4.0", "V3.17.10").Text(c+"2.6.0", serial).Text(c+"4.1.2.1.2.1", model)
}

// RittalMonitor is a CMC III with a door, a leak sensor and smoke.
func RittalMonitor(name, serial string) *Values {
	v := cmc("Rittal CMC III PU", name, serial, "CMCIII-PU")
	v.variables(1, [][3]any{
		{"Temperature.DescName", "Rack 1", 2}, {"Temperature.Value", "24.10 degree C", 2}, {"Temperature.SetPtHighAlarm", "40.0 degree C", 2}, {"Temperature.Status", "OK", 2},
		{"System.Temperature.DescName", "Sys Temp", 2}, {"System.Temperature.Value", "41.20 degree C", 2}, {"System.Temperature.Status", "OK", 2},
		{"Input 1.DescName", "Input 1", 2}, {"Input 1.Value", "0", 2}, {"Input 1.Status", "Off", 5},
	})
	v.variables(2, [][3]any{{"Access.DescName", "Front door", 2}, {"Access.Value", "1", 2}, {"Access.Status", "Open", 2}})
	v.variables(3, [][3]any{{"Leakage.DescName", "Raised floor", 2}, {"Leakage.Status", "OK", 2}})
	return v.variables(4, [][3]any{{"Smoke.DescName", "Ceiling", 2}, {"Smoke.Value", "0", 2}, {"Smoke.Status", "Alarm", 4}, {"Humidity.DescName", "Rack 1 humidity", 2}, {"Humidity.Value", "46 %", 2}, {"Humidity.Status", "OK", 2}})
}

// RittalPDU is a Rittal rack PDU with a CMC III controller: three phases, a fuse that is gone and four
// sockets.
func RittalPDU(name, serial string) *Values {
	v := cmc("Rittal PDU", name, serial, "PDU-Controller")
	list := [][3]any{{"Total.Power.Active.DescName", "Power Active", 2}, {"Total.Power.Active.Value", "2747 W", 2}, {"Total.Power.Active.Status", "OK", 2}}
	for p := 1; p <= 3; p++ {
		at, q, said := fmt.Sprintf("Phase L%d.", p), 2, "OK"
		if p == 3 {
			q, said = 4, "Alarm"
		}
		list = append(list, [3]any{at + "Voltage.Value", "229.2 V", 2}, [3]any{at + "Current.Value", fmt.Sprintf("%d.50 A", p+2), 2}, [3]any{at + "Current.Status", "OK", 2}, [3]any{at + "Power.Active.Value", "915 W", 2},
			[3]any{at + "Fuses.Fuse 1.DescName", fmt.Sprintf("Fuse L%d_1", p), 2}, [3]any{at + "Fuses.Fuse 1.Status", said, q})
	}
	for o := 1; o <= 4; o++ {
		at := fmt.Sprintf("Sockets.Socket %02d.", o)
		list = append(list, [3]any{at + "General.DescName", fmt.Sprintf("Socket %02d", o), 2}, [3]any{at + "General.Status", map[bool]string{true: "On", false: "Off"}[o < 4], 5}, [3]any{at + "Current.Value", "1.20 A", 2}, [3]any{at + "Power.Active.Value", "270 W", 2})
	}
	return v.variables(1, list)
}

// RittalCooler is a Rittal liquid cooling package between racks, which takes 1.7 kW away.
func RittalCooler(name, serial string) *Values {
	v := cmc("Rittal LCP", name, serial, "CMCIII-PU LCP")
	return v.variables(2, [][3]any{
		{"Air Temp.Server In.Average.Value", "18.90 degree C", 2}, {"Air Temp.Server In.Average.Status", "OK", 2}, {"Air Temp.Server Out.Average.Value", "24.40 degree C", 2}, {"Air Temp.Server Out.Average.Status", "OK", 2},
		{"Fans.Current Speed.Fan1.Value", "17 %", 2}, {"Fans.Current Speed.Fan1.Status", "OK", 2}, {"Fans.Current Speed.Fan2.Value", "0 %", 4}, {"Fans.Current Speed.Fan2.Status", "Alarm", 4},
		{"Cooling Capacity.Value", "1705 W", 2}, {"Cooling Capacity.Status", "OK", 2}, {"Leakage Sensor.DescName", "Leakage", 2}, {"Leakage Sensor.Status", "OK", 2},
	})
}

// NetBotz is an APC NetBotz of version 5: temperature and humidity in the cold aisle, a leak, and a door.
func NetBotz(name, serial string) *Values {
	v := device(enterprises+"52674.500", "Schneider Electric NetBotz 750", name)
	n := enterprises + "52674.500.4."
	v.row(enterprises+"318.1.4.2.2.1.", "1", map[int]any{2: "EX NetBotz 750", 3: serial, 4: "5.6.0"})
	v.row(n+"1.1.1.", "6795", map[int]any{2: 27, 3: 2, 4: "Cold aisle A", 7: "27.2"}).row(n+"1.2.1.", "6797", map[int]any{2: 41, 3: 0, 4: "Cold aisle A", 7: "41.0"})
	return v.row(n+"2.13.1.", "6158", map[int]any{2: 0, 3: 0, 4: "Raised floor"}).row(n+"2.2.1.", "6160", map[int]any{2: 0, 3: 0, 4: "Hall door"})
}

// AKCP is a sensorProbe with a temperature that is too high, a humidity, and a water sensor that found some
// where wet says so.
func AKCP(name string, wet bool) *Values {
	v := device(enterprises+"3854.1", "SensorProbe", name)
	a := enterprises + "3854.1."
	v.Text(a+"1.8.0", "sensorProbe8")
	for i := range 2 {
		on := map[bool]int{true: 1, false: 2}[i == 0]
		v.row(a+"2.2.1.16.1.", strconv.Itoa(i), map[int]any{1: map[bool]string{true: "Rack top", false: "Temperature2 Description"}[i == 0], 3: 29, 4: 3, 5: on, 7: 28, 8: 32, 9: 15, 10: 5, 12: 1, 14: 291})
		v.row(a+"2.2.1.17.1.", strconv.Itoa(i), map[int]any{1: "Rack top humidity", 3: 42, 4: 2, 5: on, 7: 75, 8: 85, 9: 15, 10: 10})
	}
	state := 2
	if wet {
		state = 4
	}
	return v.row(a+"2.2.1.18.1.", "3", map[int]any{1: "Raised floor", 3: state, 4: 1, 9: 4})
}

// AKCPPlus is a sensorProbe+, which has all of its sensors in one table: a temperature in Fahrenheit, a
// door, and smoke.
func AKCPPlus(name string) *Values {
	v := device(enterprises+"3854.3", "sensorProbeX+", name)
	c := enterprises + "3854.3.5.1.1."
	v.Text(enterprises+"3854.1.1.8.0", "SPX+")
	v.row(c, "0.0.0.1", map[int]any{2: "Cold aisle", 3: 1, 4: 77, 5: "F", 6: 2}).row(c, "0.0.1.0", map[int]any{2: "Hall door", 3: 11, 4: 0, 5: "", 6: 4})
	return v.row(c, "0.0.2.0", map[int]any{2: "Ceiling", 3: 21, 4: 0, 5: "", 6: 2})
}

// Undescribed is a PDU of a maker that no list here is of, for the devices that a person describes: watts of
// three phases in tenths, a table of outlets, and a probe in Fahrenheit.
func Undescribed(name string) *Values {
	v := device(enterprises+"32473.9.1", "Example rack PDU", name)
	e := enterprises + "32473.9.2."
	v.Text(e+"1.0", "EX-PDU 24").Text(e+"2.0", "LSX24000999").Int(e+"5.0", 752)
	for p := 1; p <= 3; p++ {
		v.row(e+"3.1.", strconv.Itoa(p), map[int]any{2: 5000 + 100*p, 3: 2200 + 100*p, 4: 16})
	}
	for o := 1; o <= 6; o++ {
		v.row(e+"4.1.", strconv.Itoa(o), map[int]any{2: fmt.Sprintf("srv%d", o), 3: map[bool]int{true: 1, false: 2}[o < 6], 4: 100 * o})
	}
	return v
}

// LabDevice is one of the devices that the lab's container "makers" answers as, each at a port of its own.
type LabDevice struct {
	Port       int
	Name, Kind string
	Values     func(name, serial string) *Values
}

// Lab are those devices, one of each maker, from port 1161 on (lab/README.md).
var Lab = []LabDevice{
	{1161, "geist", "pdu", Geist},
	{1162, "mph2", "pdu", LiebertRack},
	{1163, "epdu", "pdu", Eaton},
	{1164, "sentry3", "pdu", Sentry3},
	{1165, "sentry4", "pdu", Sentry4},
	{1166, "cyberpower", "pdu", CyberPower},
	{1167, "panduit", "pdu", Panduit},
	{1168, "enlogic", "pdu", Enlogic},
	{1169, "tripplite", "pdu", func(name, _ string) *Values { return TrippLite(name) }},
	{1170, "rittal-pdu", "pdu", RittalPDU},
	{1171, "apc-ups", "ups", APCUPS},
	{1172, "eaton-ups", "ups", EatonUPS},
	{1173, "vertiv-ups", "ups", func(name, serial string) *Values { return LiebertUPS(name, serial, true) }},
	{1174, "cyberpower-ups", "ups", CyberPowerUPS},
	{1175, "vertiv-crac", "cooling", func(name, serial string) *Values { return LiebertCooling(name, serial, false) }},
	{1176, "stulz", "cooling", func(name, _ string) *Values { return Stulz(name) }},
	{1177, "rittal-lcp", "cooling", RittalCooler},
	{1178, "netbotz", "sensor", NetBotz},
	{1179, "akcp", "sensor", func(name, _ string) *Values { return AKCP(name, false) }},
	{1180, "akcp-plus", "sensor", func(name, _ string) *Values { return AKCPPlus(name) }},
	{1181, "watchdog", "sensor", func(name, _ string) *Values { return GeistWatchdog(name) }},
	{1182, "cmc", "sensor", RittalMonitor},
	{1183, "undescribed", "pdu", func(name, _ string) *Values { return Undescribed(name) }},
}

// Serial is the serial number of a device of the lab.
func (d LabDevice) Serial() string { return fmt.Sprintf("LSX2400%04d", d.Port) }
