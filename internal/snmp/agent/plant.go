package agent

import "fmt"

// The UPS and the cooling unit of the tests and the lab, in a file of their own. Their numbers are
// made up and laid out as the lists say (UPS-MIB of RFC 1628, APC's PowerNet-MIB); the tests in
// internal/snmp name the object of each.

// UPS is a UPS of three phases, as a management card that answers UPS-MIB has it.
type UPS struct {
	// Name is its system name; UPS-MIB has no serial number.
	Name string
	// OnBattery is the utility gone: the output comes from the battery, which has run that long.
	OnBattery bool
	Seconds   int64
	// Charge is the battery's charge in percent and Minutes how long it would last.
	Charge, Minutes int64
	// Low is the unit saying that the battery is low.
	Low bool
	// Watts is the power out of each of the three lines.
	Watts int64
}

// Values are the UPS's answers.
func (u UPS) Values() *Values {
	v := NewValues()
	v.Text("1.3.6.1.2.1.1.1.0", "Example UPS Network Management Card").OID("1.3.6.1.2.1.1.2.0", "1.3.6.1.4.1.32473.3.1").Ticks("1.3.6.1.2.1.1.3.0", 864000*100).Text("1.3.6.1.2.1.1.5.0", u.Name)
	m := "1.3.6.1.2.1.33.1."
	// upsIdent: manufacturer, model, software and name.
	v.Text(m+"1.1.0", "Example Power").Text(m+"1.2.0", "EX-UPS 120K").Text(m+"1.3.0", "3.2.1").Text(m+"1.5.0", u.Name)
	battery, source, seconds := int64(2), int64(3), int64(0)
	if u.Low {
		battery = 3
	}
	if u.OnBattery {
		source, seconds = 5, u.Seconds
	}
	v.Int(m+"2.1.0", battery).Int(m+"2.2.0", seconds).Int(m+"2.3.0", u.Minutes).Int(m+"2.4.0", u.Charge).Int(m+"2.5.0", 4320).Int(m+"2.7.0", 24)
	v.Int(m+"3.1.0", 0).Int(m+"3.2.0", 3)
	for l := int64(1); l <= 3; l++ {
		// Into it goes what comes out and a twentieth more, which it loses.
		volts, watts := int64(230), u.Watts+u.Watts/20
		if u.OnBattery {
			volts, watts = 0, 0
		}
		in := func(col int) string { return fmt.Sprintf("%s3.3.1.%d.%d", m, col, l) }
		v.Int(in(1), l).Int(in(2), 500).Int(in(3), volts).Int(in(4), watts/230*10).Int(in(5), watts)
	}
	v.Int(m+"4.1.0", source).Int(m+"4.2.0", 500).Int(m+"4.3.0", 3)
	for l := int64(1); l <= 3; l++ {
		out := func(col int) string { return fmt.Sprintf("%s4.4.1.%d.%d", m, col, l) }
		v.Int(out(1), l).Int(out(2), 229+l).Int(out(3), u.Watts/230*10).Int(out(4), u.Watts).Int(out(5), u.Watts*100/40000+l)
	}
	alarms := int64(0)
	if u.OnBattery {
		alarms = 1
	}
	v.Gauge(m+"6.1.0", uint64(alarms))
	return v
}

// InRow is a cooling unit between racks, as APC's InRow RC units answer.
type InRow struct {
	Name, Serial string
	// Leak is water under the unit.
	Leak bool
	// Alarms are the descriptions of the alarms it has now.
	Alarms []string
}

// Values are the unit's answers.
func (c InRow) Values() *Values {
	v := NewValues()
	v.Text("1.3.6.1.2.1.1.1.0", "APC Web/SNMP Management Card (MB:v4.0.4 PF:v6.5.6 PN:apc_hw05_aos_656.bin AF1:v6.5.6 AN1:apc_hw05_acrc_656.bin MN:ACRC301S)").OID("1.3.6.1.2.1.1.2.0", "1.3.6.1.4.1.318.1.3.14.6")
	v.Ticks("1.3.6.1.2.1.1.3.0", 864000*100).Text("1.3.6.1.2.1.1.5.0", c.Name)
	s := "1.3.6.1.4.1.318.1.1.13.3.2.2."
	// airIRRCUnitIdent: name, model and serial.
	v.Text(s+"1.2.0", c.Name).Text(s+"1.4.0", "ACRC301S").Text(s+"1.5.0", c.Serial)
	leak := int64(1)
	if c.Leak {
		leak = 2
	}
	// airIRRCUnitStatus: on, 6.2 kW out, inlet 23.4, supply 18.5 and return 31.2 degrees in the
	// metric columns and Fahrenheit in the others, fans at 62.5 percent.
	for n, x := range map[int]int64{1: 2, 2: 62, 3: 70, 6: 741, 7: 234, 8: 653, 9: 185, 10: 882, 11: 312, 16: 625, 27: leak} {
		v.Int(fmt.Sprintf("%s2.%d.0", s, n), x)
	}
	a := "1.3.6.1.4.1.318.1.1.13.3.1."
	v.Int(a+"1.0", int64(len(c.Alarms)))
	for i, text := range c.Alarms {
		v.Int(fmt.Sprintf("%s2.1.1.%d", a, i+1), int64(i+1)).Int(fmt.Sprintf("%s2.1.2.%d", a, i+1), int64(1100+i)).Text(fmt.Sprintf("%s2.1.3.%d", a, i+1), text)
	}
	return v
}
