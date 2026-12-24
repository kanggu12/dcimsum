package snmp

import (
	"cmp"
	"fmt"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
)

// Vertiv's Geist PDUs and monitors (VERTIV-V5-MIB, enterprise 21239). The PDUs with an upgradable
// controller have their list under 21239.5.2, and the Watchdog monitors theirs under 21239.5.1, with the
// same sensors in it. A temperature is in the unit that someone set on the device.

const (
	geistPDU      = ".1.3.6.1.4.1.21239.5.2."
	geistWatchdog = ".1.3.6.1.4.1.21239.5.1."

	// deviceInfo: 1 productTitle, 2 productVersion, 7 temperatureUnits (fahrenheit(0), celsius(1)),
	// 8 productModelNumber and 10 productSerialNumber.
	geistTitle   = "1.1.0"
	geistVersion = "1.2.0"
	geistDegrees = "1.7.0"
	geistModel   = "1.8.0"
	geistSerial  = "1.10.0"

	geistMain    = geistPDU + "3.1.1."
	geistPhase   = geistPDU + "3.2.1."
	geistBreaker = geistPDU + "3.3.1."
	geistLine    = geistPDU + "3.4.1."
	geistSwitch  = geistPDU + "3.5.1."
	geistOutlet  = geistPDU + "3.6.1."
)

// geistInfo reads what the device is, and the unit of its temperatures.
func (r *run) geistInfo(list string) (fahrenheit bool, err error) {
	got, err := r.fixed(list+geistTitle, list+geistVersion, list+geistDegrees, list+geistModel, list+geistSerial)
	if err != nil {
		return false, err
	}
	if r.t.Scope != collect.Status {
		r.identify("Vertiv", cmp.Or(text(got[list+geistModel]), text(got[list+geistTitle])), text(got[list+geistSerial]), text(got[list+geistVersion]))
	}
	v, ok := numeric(got[list+geistDegrees])
	return ok && v == 0, nil
}

// geistPDU reads a PDU, and tells whether this is one.
func (r *run) geistPDU() (bool, error) {
	// pduMainTable: 9 pduTotalRealPower in watts.
	if err := r.look(geistMain, geistPhase, geistLine, geistBreaker, geistSwitch, geistOutlet); err != nil {
		return false, err
	}
	main, err := r.grid(geistMain, 9)
	if err != nil {
		return false, err
	}
	// pduPhaseTable: 3 pduPhaseLabel, 4 pduPhaseVoltage in tenths of a volt, 8 pduPhaseCurrent in
	// hundredths of an amp and 12 pduPhaseRealPower in watts.
	phases, err := r.grid(geistPhase, 8, still(2), still(3), 4, 12)
	if err != nil || len(main)+len(phases) == 0 {
		return len(main) > 0, err
	}
	// pduLineTable: the current in each wire, which is what the breaker of the room carries. In a delta it
	// is more than that of the phases.
	lines, err := r.grid(geistLine, 4, still(2), still(3))
	if err != nil {
		return true, err
	}
	// pduBreakerTable: 3 pduBreakerLabel, 4 pduBreakerCurrent, 12 pduBreakerRealPower where measured. The
	// list has no rating of a breaker.
	breakers, err := r.grid(geistBreaker, 4, still(2), still(3), 12)
	if err != nil {
		return true, err
	}
	var loads []load
	var watts *float64
	for _, m := range main {
		if w := m.amount(9, 1); w != nil {
			watts = plus(watts, *w)
		}
	}
	// label is the name someone gave a part, or the one it came with.
	label := func(c *cells, kind string) string {
		return cmp.Or(c.text(3), c.text(2), fmt.Sprintf("%s %s", kind, join(c.ix)))
	}
	var fromPhases *float64
	for _, p := range phases {
		l := load{name: label(p, "Phase"), kind: loadPhase, amps: p.amount(8, 0.01), volts: p.amount(4, 0.1), watts: p.amount(12, 1)}
		if l.watts != nil {
			fromPhases = plus(fromPhases, *l.watts)
		}
		loads = append(loads, l)
	}
	for _, p := range lines {
		// A unit that does not measure its lines has them all at 0.
		if a := p.amount(4, 0.01); a != nil && *a > 0 {
			loads = append(loads, load{name: label(p, "Line"), kind: loadPhase, amps: a})
		}
	}
	for _, b := range breakers {
		loads = append(loads, load{name: label(b, "Circuit"), kind: loadBreaker, amps: b.amount(4, 0.01), watts: b.amount(12, 1)})
	}
	if watts == nil {
		// Units that measure the phases only.
		watts = fromPhases
	}
	r.setLoads(loads)
	r.total(watts, greatest(loads, loadPhase, loadBreaker))
	fahrenheit, err := r.geistInfo(geistPDU)
	if err != nil {
		return true, err
	}
	if err := r.geistSensors(geistPDU, fahrenheit); err != nil {
		return true, err
	}
	return true, r.geistOutlets()
}

// geistStates are the words for pduOutletSwitchState: on(1), off(2), on2off(3), off2on(4), rebootOn(5),
// rebootOff(6). One that is about to be switched is still as it was.
var geistStates = map[int64]string{1: "on", 2: "off", 3: "on", 4: "off", 5: "on", 6: "off"}

// geistOutlets reads the outlets: those that switch and those that are measured, which are the same
// ones on a unit that does both.
func (r *run) geistOutlets() error {
	switched, err := r.grid(geistSwitch, 4, still(3))
	if err != nil {
		return err
	}
	// pduOutletMeterTable: 3 the label, 8 the current in hundredths of an amp, 12 the watts.
	metered, err := r.grid(geistOutlet, 8, still(3), 12)
	if err != nil {
		return err
	}
	all := map[string]*outlet{}
	var order []*outlet
	at := func(c *cells) *outlet {
		k := join(c.ix)
		if all[k] == nil {
			all[k] = &outlet{number: k, name: c.text(3)}
			order = append(order, all[k])
		}
		return all[k]
	}
	for _, c := range switched {
		at(c).state = geistStates[c.state(4)]
	}
	for _, c := range metered {
		o := at(c)
		o.amps, o.watts = c.amount(8, 0.01), c.amount(12, 1)
	}
	r.outlets(order)
	return nil
}

// geistSensors reads the sensors plugged into a PDU or a monitor. Each kind of sensor has a table of
// its own, the same in both lists; column 3 is its label and 4 whether it is there (0 is not).
func (r *run) geistSensors(list string, fahrenheit bool) error {
	if err := r.look(list+"2.1.", list+"4.1.", list+"5.1.", list+"8.1.", list+"9.1.", list+"11.1.", list+"12.1.", list+"13.1."); err != nil {
		return err
	}
	// table reads one and calls f for each sensor that is there.
	table := func(entry string, columns []int, f func(c *cells, name string)) error {
		rows, err := r.grid(list+entry, append([]int{4, still(3)}, columns...)...)
		if err != nil {
			return err
		}
		for _, c := range rows {
			if c.state(4) != 0 {
				f(c, cmp.Or(c.text(3), fmt.Sprintf("Sensor %s", join(c.ix))))
			}
		}
		return nil
	}
	temp := func(c *cells, column int) *float64 { return celsius(c.signed(column, 0.1), fahrenheit) }
	if list == geistWatchdog {
		// internalTable: the monitor's own sensors.
		if err := table("2.1.", []int{5, 6, 7}, func(c *cells, name string) {
			r.feels(name, "temperature", roomTemperature, temp(c, 5), "")
			r.feels(name, "humidity", roomHumidity, c.amount(6, 1), "")
			r.feels(name, "dew point", roomDewPoint, temp(c, 7), "")
		}); err != nil {
			return err
		}
	}
	for _, t := range []struct {
		entry   string
		columns []int
		f       func(c *cells, name string)
	}{
		// tempSensorTable: 5 the temperature.
		{"4.1.", []int{5}, func(c *cells, name string) { r.feels(name, "", roomTemperature, temp(c, 5), "") }},
		// airFlowSensorTable: 5 temperature, 6 airflow from 0 to 100, 7 humidity, 8 dew point.
		{"5.1.", []int{5, 6, 7, 8}, func(c *cells, name string) {
			r.feels(name, "temperature", roomTemperature, temp(c, 5), "")
			r.feels(name, "humidity", roomHumidity, c.amount(7, 1), "")
			r.feels(name, "airflow", roomAirflow, c.amount(6, 1), "")
			r.feels(name, "dew point", roomDewPoint, temp(c, 8), "")
		}},
		// thdSensorTable: 5 temperature, 6 humidity, 7 dew point.
		{"9.1.", []int{5, 6, 7}, func(c *cells, name string) {
			r.feels(name, "temperature", roomTemperature, temp(c, 5), "")
			r.feels(name, "humidity", roomHumidity, c.amount(6, 1), "")
			r.feels(name, "dew point", roomDewPoint, temp(c, 7), "")
		}},
		// t3hdSensorTable: one temperature and humidity inside, and two more temperatures on wires. In
		// the PDU's list 6 and 7 are those inside; 9 and 12 whether the wires are plugged in, 10 and 13
		// their labels, 11 and 14 their temperatures.
		{"8.1.", []int{6, 7, 8, 9, still(10), 11, 12, still(13), 14}, func(c *cells, name string) {
			r.feels(name, "temperature", roomTemperature, temp(c, 6), "")
			r.feels(name, "humidity", roomHumidity, c.amount(7, 1), "")
			r.feels(name, "dew point", roomDewPoint, temp(c, 8), "")
			for i, at := range []int{9, 12} {
				if c.state(at) == 1 {
					r.feels(cmp.Or(c.text(at+1), fmt.Sprintf("%s %c", name, 'A'+i)), "", roomTemperature, temp(c, at+2), "")
				}
			}
		}},
	} {
		if err := table(t.entry, t.columns, t.f); err != nil {
			return err
		}
	}
	if list == geistWatchdog {
		// The rest is in the newer list alone.
		return nil
	}
	// humiditySensorTable: 5 the humidity.
	if err := table("12.1.", []int{5}, func(c *cells, name string) { r.feels(name, "", roomHumidity, c.amount(5, 1), "") }); err != nil {
		return err
	}
	// sn2dSensorTable: two door switches, 5 and 8 their labels, 6 and 9 their states: open(1), closed(2).
	if err := table("13.1.", []int{still(5), 6, still(8), 9}, func(c *cells, name string) {
		for i, at := range []int{5, 8} {
			if s := c.state(at + 1); s == 1 || s == 2 {
				r.finds(cmp.Or(c.text(at), fmt.Sprintf("%s door %d", name, i+1)), "", roomDoor, s == 1, "")
			}
		}
	}); err != nil {
		return err
	}
	// a2dSensorTable: a contact or a voltage. 7 is what it is there for: door(1), flood(3), wscLeak(4),
	// wscFault(5), smoke(6), customBinary(10); 6 is the word for how it is now.
	return table("11.1.", []int{6, still(7)}, func(c *cells, name string) {
		if kind := map[int64]string{1: roomDoor, 3: roomWater, 4: roomWater, 5: roomContact, 6: roomSmoke, 10: roomContact}[c.state(7)]; kind != "" {
			r.says(name, "", kind, c.text(6), bmc.Warning)
		}
	})
}
