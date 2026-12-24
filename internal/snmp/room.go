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

// Units that watch the room: APC's NetBotz and environmental monitors, AKCP's sensorProbe and
// securityProbe, Vertiv's Geist Watchdog (vertiv.go) and Rittal's CMC III (rittal.go). They have the
// sensors for a purpose, and what they say is told as sensors of the unit, by the names people gave
// them. The same lists are in the cards of some UPSes, whose probes are read with them.

const (
	// NetBotz of version 5 (NetBotz50-MIB) and of those before (NETBOTZV2-MIB). Every kind of sensor has a
	// table under 4 of the same shape: 2 the value, 3 the error status of the sensor, 4 its label, 7 the
	// value as text.
	netBotz5 = ".1.3.6.1.4.1.52674.500."
	// What a card of APC's says it is in: 2 the model, 3 the serial number, 4 the firmware.
	apcModules = ".1.3.6.1.4.1.318.1.4.2.2.1."
	netBotz2   = ".1.3.6.1.4.1.5528.100."

	// APC's cards (PowerNet-MIB). uioSensorStatusTable of the ones with universal ports: 3 the name, 6 the
	// temperature in degrees Celsius, 7 the humidity, 9 the alarm (uioNormal(1), uioWarning(2),
	// uioCritical(3)), 10 whether it is there (commsOK(2)). uioInputContactStatusTable: 3 the name, 6 the
	// alarm, 7 whether it is there.
	uioSensor  = apc + "25.1.2.1."
	uioContact = apc + "25.2.2.1."
	// iemStatusProbesTable: 2 the name, 3 whether it is there (connected(2)), 4 the temperature, 5 its unit
	// (celsius(1), fahrenheit(2)), 6 the humidity. iemStatusContactsTable: 2 the name, 3 noFault(1),
	// fault(2), disabled(3).
	iemProbe   = apc + "10.2.3.2.1."
	iemContact = apc + "10.2.3.4.1."
	// emsProbeStatusTable: 2 the name, 3 the temperature, 6 the humidity, 10 whether it is there
	// (commsEstablished(2)), 11 the alarms as bits. emsStatusSysTempUnits: celsius(1), fahrenheit(2).
	emsProbe = apc + "10.3.13.1.1."
	emsUnits = apc + "10.3.12.11.0"
	// emsIdentProductNumber, emsIdentSerialNumber and emsIdentFirmwareRev.
	emsModel    = apc + "10.3.1.2.0"
	emsSerial   = apc + "10.3.1.6.0"
	emsFirmware = apc + "10.3.1.3.0"
	// memSensorsStatusTable: 3 the name, 5 the temperature, 6 the humidity, 7 whether it is there
	// (commsOK(2)), 8 the alarm (memNormal(1), memWarning(2), memCritical(3)), 9 the temperature in tenths.
	// memInputsStatusTable: 3 the name, 7 the alarm, 8 whether it is there. memSensorsStatusSysTempUnits:
	// celsius(1), fahrenheit(2).
	memSensor = apc + "10.4.2.3.1."
	memUnits  = apc + "10.4.2.1.0"
	memInput  = apc + "10.4.3.2.1."
	// wirelessSensorStatusTable: 3 the name, 5 the temperature in tenths, 8 the humidity, 11 whether it is
	// there (active(1)), 23 the alarms as bits.
	apcWireless = apc + "10.5.1.1.1."

	// AKCP (SPAGENT-MIB). sensorProbeTempTable, sensorProbeHumidityTable and sensorProbeSwitchTable of the
	// sensorProbe: 1 the description, 3 the value, 4 its state, 5 whether it is there (online(1)); of the
	// switches 3 is the state, 4 whether it is there and 9 what is plugged in.
	akcpTemperature = ".1.3.6.1.4.1.3854.1.2.2.1.16.1."
	akcpHumidity    = ".1.3.6.1.4.1.3854.1.2.2.1.17.1."
	akcpSwitch      = ".1.3.6.1.4.1.3854.1.2.2.1.18.1."
	// commonTable of the sensorProbe+ and the securityProbe: 2 the description, 3 the type, 4 the value, 5
	// its unit, 6 its state.
	akcpCommon = ".1.3.6.1.4.1.3854.3.5.1.1."
	// spProductName.
	akcpProduct = ".1.3.6.1.4.1.3854.1.1.8.0"
)

// roomLists are the lists of the units that watch the room.
var roomLists = []list{
	{"1.3.6.1.4.1.52674", netBotz5 + "4", (*run).netBotzV5},
	{"1.3.6.1.4.1.5528", netBotz2 + "4", (*run).netBotzV2},
	{"1.3.6.1.4.1.318", apc + "10", (*run).apcRoom},
	{"1.3.6.1.4.1.318", apc + "25", (*run).apcRoom},
	{"1.3.6.1.4.1.3854", ".1.3.6.1.4.1.3854", (*run).akcp},
	{"1.3.6.1.4.1.21239", strings.TrimSuffix(geistWatchdog, "."), (*run).geistMonitor},
	{"1.3.6.1.4.1.21239", strings.TrimSuffix(geistPDU, ".") + ".1", (*run).geistMonitor5},
	{"1.3.6.1.4.1.2606.7", cmc + "4", (*run).cmcSensors},
}

// room reads a unit that watches the room.
func (r *run) room() error {
	if r.t.Kind != "sensor" {
		return nil
	}
	_, err := r.byLists("room", roomLists, true)
	if err != nil {
		return r.miss(err, "env.sensors")
	}
	if len(r.probes) == 0 {
		return r.miss(nil, "env.sensors")
	}
	return nil
}

// akcpStates are the words for the state of an AKCP sensor: normal(2), highWarning(3), highCritical(4),
// lowWarning(5), lowCritical(6), sensorError(7).
var akcpStates = map[int64]string{2: bmc.OK, 3: bmc.Warning, 4: bmc.Critical, 5: bmc.Warning, 6: bmc.Critical, 7: bmc.Warning}

// alarmed are the words for the alarm of a sensor of APC's cards: normal(1), warning(2), critical(3).
var alarmed = map[int64]string{1: bmc.OK, 2: bmc.Warning, 3: bmc.Critical}

// netBotzStates are the words for ErrorStatus: normal(0), info(1), warning(2), error(3), critical(4),
// failure(5).
var netBotzStates = map[int64]string{0: bmc.OK, 1: bmc.OK, 2: bmc.Warning, 3: bmc.Critical, 4: bmc.Critical, 5: bmc.Critical}

func (r *run) netBotzV5() (bool, error) { return r.netBotz(netBotz5) }
func (r *run) netBotzV2() (bool, error) { return r.netBotz(netBotz2) }

// netBotz reads a NetBotz, and tells whether this is one.
func (r *run) netBotz(list string) (bool, error) {
	found := false
	var tables []string
	for _, t := range []string{"1.1", "1.2", "1.3", "1.5", "2.2", "2.17", "2.13", "2.12", "2.3", "2.11", "2.1"} {
		tables = append(tables, list+"4."+t+".1.")
	}
	if err := r.look(tables...); err != nil {
		return false, err
	}
	for _, t := range []struct {
		// table is the kind of sensor under 4, and what the kind here.
		table, kind string
		// on is the value of one with two states in which it found what it is there to find.
		on int64
	}{
		{"1.1", roomTemperature, 0}, {"1.2", roomHumidity, 0}, {"1.3", roomDewPoint, 0}, {"1.5", roomAirflow, 0},
		{"2.2", roomDoor, 0}, {"2.17", roomDoor, 0}, {"2.13", roomWater, 1}, {"2.12", roomSmoke, 1}, {"2.3", roomMotion, 1}, {"2.11", roomVibration, 1}, {"2.1", roomContact, -2},
	} {
		rows, err := r.grid(list+"4."+t.table+".1.", still(4), 3, map[bool]int{true: 2, false: 7}[len(twoStates[t.kind][0]) > 0])
		if err != nil {
			return found, err
		}
		for _, c := range rows {
			found = true
			name := cmp.Or(c.text(4), "Sensor "+join(c.ix))
			status := netBotzStates[c.state(3)]
			if _, two := twoStates[t.kind]; !two {
				// The text has the tenths, which the number has on some versions and not on others.
				v := amountOrBelow(c.text(7))
				if v == nil {
					continue
				}
				more := map[string]string{roomTemperature: "temperature", roomHumidity: "humidity", roomDewPoint: "dew point", roomAirflow: "airflow"}[t.kind]
				r.feels(name, more, t.kind, v, status)
				continue
			}
			switch v := c.state(2); {
			case v == -1:
				// Not plugged in.
			case t.kind == roomContact:
				// Which of open and closed is the good one is set on the unit, whose error status says it.
				at := r.finds(name, "", t.kind, false, "")
				at.state, at.Status = map[int64]string{0: stateOpen, 1: stateClosed}[v], cmp.Or(status, bmc.Unknown)
			default:
				r.finds(name, "", t.kind, v == t.on, status)
			}
		}
	}
	if !found || r.t.Scope == collect.Status {
		return found, nil
	}
	modules, err := r.grid(apcModules, 2, 3, 4)
	if err != nil {
		return true, err
	}
	model, serial, firmware := "NetBotz", "", ""
	if len(modules) > 0 {
		model, serial, firmware = cmp.Or(modules[0].text(2), model), modules[0].text(3), modules[0].text(4)
	}
	r.identify("APC", model, serial, firmware)
	return true, nil
}

// amountOrBelow is a text as a number, which may be below zero; nil for one that is none.
func amountOrBelow(s string) *float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return nil
	}
	return &v
}

// apcRoom reads the probes and contacts of an APC card, whichever of its lists they are in, and tells
// whether it has any.
func (r *run) apcRoom() (bool, error) {
	before := len(r.probes)
	if err := r.look(uioSensor, uioContact, iemProbe, iemContact, emsProbe, memSensor, memInput, apcWireless); err != nil {
		return false, err
	}
	got, err := r.fixed(emsUnits, memUnits)
	if err != nil {
		return false, err
	}
	// climate adds the two readings of a probe. -1 is one that it does not have.
	climate := func(name string, t, h *float64, status string) {
		if t != nil && *t > -100 {
			r.feels(name, "temperature", roomTemperature, t, status)
		}
		if h != nil && *h > 0 {
			r.feels(name, "humidity", roomHumidity, h, status)
		}
	}
	type table struct {
		entry   string
		columns []int
		f       func(c *cells)
	}
	name := func(c *cells, column int) string {
		return cmp.Or(bmc.Clean(c.text(column)), "Sensor "+join(c.ix))
	}
	for _, t := range []table{
		{uioSensor, []int{10, still(3), 6, 7, 9}, func(c *cells) {
			if c.state(10) == 2 {
				climate(name(c, 3), notMinusOne(c.signed(6, 1)), c.amount(7, 1), alarmed[c.state(9)])
			}
		}},
		{uioContact, []int{7, still(3), 6}, func(c *cells) {
			if a := alarmed[c.state(6)]; c.state(7) == 2 && a != "" {
				r.finds(name(c, 3), "", roomContact, a != bmc.OK, a)
			}
		}},
		{iemProbe, []int{3, still(2), 4, still(5), 6}, func(c *cells) {
			if c.state(3) == 2 {
				climate(name(c, 2), celsius(notMinusOne(c.signed(4, 1)), c.state(5) == 2), c.amount(6, 1), "")
			}
		}},
		{iemContact, []int{3, still(2)}, func(c *cells) {
			// A contact that nobody named and that has no fault is a clamp with nothing in it.
			if s := c.state(3); s == 2 || s == 1 && !strings.EqualFold(c.text(2), "unknown") && c.text(2) != "" {
				r.finds(name(c, 2), "", roomContact, s == 2, bmc.Warning)
			}
		}},
		{emsProbe, []int{10, still(2), 3, 6, 11}, func(c *cells) {
			if c.state(10) == 2 {
				status := bmc.OK
				if c.state(11) > 0 {
					status = bmc.Warning
				}
				climate(name(c, 2), celsius(notMinusOne(c.signed(3, 1)), number0(got[emsUnits]) == 2), c.amount(6, 1), status)
			}
		}},
		{memSensor, []int{7, still(3), 5, 6, 8, 9}, func(c *cells) {
			if c.state(7) == 2 {
				t := notMinusOne(c.signed(5, 1))
				if fine := c.signed(9, 0.1); t != nil && fine != nil && *fine != -0.1 {
					t = fine
				}
				climate(name(c, 3), celsius(t, number0(got[memUnits]) == 2), c.amount(6, 1), alarmed[c.state(8)])
			}
		}},
		{memInput, []int{8, still(3), 7}, func(c *cells) {
			if a := alarmed[c.state(7)]; c.state(8) == 2 && a != "" {
				r.finds(name(c, 3), "", roomContact, a != bmc.OK, a)
			}
		}},
		{apcWireless, []int{11, still(3), 5, 8, 23}, func(c *cells) {
			if c.state(11) == 1 {
				status := bmc.OK
				if c.state(23) > 0 {
					status = bmc.Warning
				}
				climate(name(c, 3), celsius(c.signed(5, 0.1), number0(got[emsUnits]) == 2), c.amount(8, 1), status)
			}
		}},
	} {
		rows, err := r.grid(t.entry, t.columns...)
		if err != nil {
			return len(r.probes) > before, err
		}
		for _, c := range rows {
			t.f(c)
		}
		if t.entry == emsProbe && len(r.probes) > before {
			// The next table has the same probes again.
			r.none[memSensor] = true
		}
	}
	if r.t.Kind == "sensor" && len(r.probes) > before && r.t.Scope != collect.Status {
		ident, err := r.get(emsModel, emsSerial, emsFirmware)
		if err != nil {
			return true, err
		}
		r.identify("APC", text(ident[emsModel]), text(ident[emsSerial]), text(ident[emsFirmware]))
	}
	return len(r.probes) > before, nil
}

// notMinusOne is a temperature in whole degrees that is not -1, by which a card says that it has none.
func notMinusOne(v *float64) *float64 {
	if v == nil || *v == -1 {
		return nil
	}
	return v
}

// akcpSwitches are the kinds of what is plugged into a switch port of a sensorProbe: water(4),
// security(6), dryContact(10), motion(14).
var akcpSwitches = map[int64]string{4: roomWater, 6: roomDoor, 10: roomContact, 14: roomMotion}

// akcpTypes are the kinds of commonType: temperature(1), humidity(2), temperature-dual(3), airflow(6),
// io(7), drycontact(8), motion(9), water(10), security(11), thermocouple(20), smoke(21),
// drycontact-array(22), temperature-array(23), waterrope(24), five-drycontacts(31).
var akcpTypes = map[int64]string{
	1: roomTemperature, 2: roomHumidity, 3: roomTemperature, 6: roomAirflow, 7: roomContact, 8: roomContact, 9: roomMotion, 10: roomWater, 11: roomDoor, 20: roomTemperature, 21: roomSmoke,
	22: roomContact, 23: roomTemperature, 24: roomWater, 31: roomContact,
}

// akcp reads an AKCP unit, and tells whether this is one.
func (r *run) akcp() (bool, error) {
	if err := r.look(akcpCommon, akcpTemperature, akcpHumidity, akcpSwitch); err != nil {
		return false, err
	}
	got, err := r.fixed(akcpProduct)
	if err != nil {
		return false, err
	}
	if r.t.Scope != collect.Status {
		r.identify("AKCP", text(got[akcpProduct]), "", "")
	}
	found := false
	// The newer units have all of their sensors in one table.
	rows, err := r.grid(akcpCommon, 6, still(2), still(3), 4, still(5))
	if err != nil {
		return false, err
	}
	for _, c := range rows {
		found = true
		kind, status := akcpTypes[c.state(3)], akcpStates[c.state(6)]
		if kind == "" || status == "" {
			// A voltage, a relay, or a sensor without a state, which is one that is not there now.
			continue
		}
		name := cmp.Or(c.text(2), "Sensor "+join(c.ix))
		if _, two := twoStates[kind]; two {
			r.finds(name, "", kind, status != bmc.OK, status)
			continue
		}
		r.feels(name, "", kind, celsius(c.signed(4, 1), kind == roomTemperature && strings.HasPrefix(strings.ToUpper(strings.TrimLeft(c.text(5), "\u00b0\uFFFD ")), "F")), status)
	}
	// sensorProbeTempTable: 12 the unit (fahr(0), celsius(1)), 14 the temperature in tenths.
	rows, err = r.grid(akcpTemperature, 5, still(1), 3, 4, still(7), still(8), still(9), still(10), still(12), 14)
	if err != nil {
		return found, err
	}
	for _, c := range rows {
		found = true
		if c.state(5) != 1 {
			continue
		}
		f := c.state(12) == 0
		v := c.signed(3, 1)
		if fine := c.signed(14, 0.1); fine != nil && v != nil && *fine-*v < 1.01 && *v-*fine < 1.01 {
			// The one with tenths, where the unit keeps it.
			v = fine
		}
		at := r.feels(cmp.Or(c.text(1), fmt.Sprintf("Temperature %d", c.ix[len(c.ix)-1]+1)), "", roomTemperature, celsius(v, f), akcpStates[c.state(4)])
		at.limits(celsius(c.signed(10, 1), f), celsius(c.signed(9, 1), f), celsius(c.signed(7, 1), f), celsius(c.signed(8, 1), f))
	}
	rows, err = r.grid(akcpHumidity, 5, still(1), 3, 4, still(7), still(8), still(9), still(10))
	if err != nil {
		return found, err
	}
	for _, c := range rows {
		found = true
		if c.state(5) == 1 {
			at := r.feels(cmp.Or(c.text(1), fmt.Sprintf("Humidity %d", c.ix[len(c.ix)-1]+1)), "", roomHumidity, c.amount(3, 1), akcpStates[c.state(4)])
			at.limits(c.amount(10, 1), c.amount(9, 1), c.amount(7, 1), c.amount(8, 1))
		}
	}
	rows, err = r.grid(akcpSwitch, 4, still(1), 3, still(9))
	if err != nil {
		return found, err
	}
	for _, c := range rows {
		found = true
		kind, status := akcpSwitches[c.state(9)], akcpStates[c.state(3)]
		if c.state(4) == 1 && kind != "" && status != "" {
			r.finds(cmp.Or(c.text(1), fmt.Sprintf("Input %d", c.ix[len(c.ix)-1]+1)), "", kind, status != bmc.OK, status)
		}
	}
	return found, nil
}

// geistMonitor reads a Watchdog, and tells whether this is one.
func (r *run) geistMonitor() (bool, error) { return r.geistRoom(geistWatchdog) }

// geistMonitor5 reads one with the newer controller, which has its sensors in the list of the PDUs.
func (r *run) geistMonitor5() (bool, error) { return r.geistRoom(geistPDU) }

func (r *run) geistRoom(list string) (bool, error) {
	before := len(r.probes)
	fahrenheit, err := r.geistInfo(list)
	if err != nil {
		return false, err
	}
	err = r.geistSensors(list, fahrenheit)
	return len(r.probes) > before, err
}

// asText is a value as a person would write it, for the page that looks around in a device.
func asText(v gosnmp.SnmpPDU) string {
	switch x := v.Value.(type) {
	case nil:
		return ""
	case []byte:
		if printable(x) {
			return text(v)
		}
		if len(x) > 64 {
			return fmt.Sprintf("% x ...", x[:64])
		}
		return fmt.Sprintf("% x", x)
	case string:
		return strings.TrimPrefix(x, ".")
	case float32, float64:
		return fmt.Sprint(x)
	}
	return gosnmp.ToBigInt(v.Value).String()
}
