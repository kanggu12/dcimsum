package snmp

import (
	"fmt"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/snmp/agent"
)

// makerDevices are the pretend devices of internal/snmp/agent, one of each maker, with what is to be read of
// each: single facts, and rows of tables by the table and the row's name. What the objects are is in the
// makers' MIBs: VERTIV-V5-MIB, LIEBERT-GP-PDU-MIB and its like, EATON-EPDU-MIB 6.0, XUPS-MIB, Sentry3-MIB,
// Sentry4-MIB, CPS-MIB 2.11, PANDUIT-MIB, ENLOGIC-PDU-MIB, TRIPPLITE-PRODUCTS, Stulz-WIB8000-MIB,
// RITTAL-CMC-III-MIB, NetBotz50-MIB, SPAGENT-MIB and PowerNet-MIB 4.5.8.
var makerDevices = []struct {
	name, kind string
	values     func() *agent.Values
	facts      map[string]any
	rows       map[string]map[string]map[string]any
	// short is the most questions that a short reading may take.
	short int
}{
	{"Vertiv Geist PDU", "pdu", func() *agent.Values { return agent.Geist("pdu-geist", "LSX24000401") },
		map[string]any{"system.manufacturer": "Vertiv", "system.product": "EX-GU2-8", "system.serial": "LSX24000401", "snmp.firmware": "5.10.4", "pdu.power_watts": 3100.0, "pdu.current_amps": 4.3},
		map[string]map[string]map[string]any{
			"pdu.loads":   {"Phase B": {"kind": "phase", "current_amps": 4.2, "voltage": 230.2, "power_watts": 1020.0}, "Circuit 2": {"kind": "breaker", "current_amps": 3.0}},
			"pdu.outlets": {"7": {"name": "cn07", "state": "on", "current_amps": 3.5, "power_watts": 700.0}, "8": {"state": "off", "power_watts": 0.0}},
			// The device is set to Fahrenheit: 74.3 degrees are 23.5 in Celsius.
			"env.sensors": {"Cold aisle temperature": {"probe": "Cold aisle", "value": 23.5}, "Cold aisle humidity": {"value": 44.0}, "Front door": {"kind": "door", "state": "closed"}, "Rear door": {"state": "open", "status": "ok"}, "Under the floor": {"kind": "water", "state": "dry"}},
		}, 6},
	{"Vertiv MPH2 PDU", "pdu", func() *agent.Values { return agent.LiebertRack("pdu-mph2", "LSX24000402") },
		map[string]any{"system.manufacturer": "Vertiv", "system.product": "EX-MPH2", "system.serial": "LSX24000402", "pdu.power_watts": 2100.0, "pdu.current_amps": 9.31},
		map[string]map[string]map[string]any{
			"pdu.loads":   {"L1": {"rated_amps": 32.0, "voltage": 230.4, "load_percent": 29.1}, "Branch 1-2": {"kind": "breaker", "current_amps": 6.2, "rated_amps": 16.0, "load_percent": 38.8, "power_watts": 1400.0}},
			"pdu.outlets": {"1-1-3": {"name": "srv13", "state": "on", "power_watts": 300.0}, "1-2-3": {"state": "off"}},
			"env.sensors": {"Rack top": {"kind": "temperature", "value": 26.2}, "Drip tray": {"kind": "water", "state": "dry"}},
		}, 5},
	{"Eaton ePDUs in a chain", "pdu", func() *agent.Values { return agent.Eaton("pdu-eaton", "LSX2400041") },
		map[string]any{"system.manufacturer": "Eaton", "system.product": "EX-EMA", "system.serial": "LSX24000410", "snmp.firmware": "05.01.0002", "pdu.power_watts": 3100.0, "pdu.current_amps": 2.3},
		map[string]map[string]map[string]any{
			"pdu.loads":   {"Unit 2 L3": {"kind": "phase", "current_amps": 2.3, "rated_amps": 16.0, "voltage": 230.0, "status": "ok"}, "Unit 2 Section C": {"kind": "breaker", "current_amps": 17.2, "load_percent": 107.5, "status": "critical"}},
			"pdu.outlets": {"Unit 1 A2": {"name": "gpu02", "state": "on", "current_amps": 1.0, "power_watts": 220.0}},
			"env.sensors": {"Unit 1 Rack inlet temperature": {"value": 21.5, "status": "ok"}, "Unit 1 Rack inlet humidity": {"value": 45.5}},
		}, 8},
	{"Server Technology Sentry3", "pdu", func() *agent.Values { return agent.Sentry3("pdu-sentry3", "LSX24000420") },
		map[string]any{"system.manufacturer": "Server Technology", "system.product": "EX-CWG", "system.serial": "LSX24000420", "snmp.firmware": "7.1f", "pdu.power_watts": 1480.0, "pdu.current_amps": 6.4},
		map[string]map[string]map[string]any{
			"pdu.loads":   {"Input AB": {"kind": "phase", "current_amps": 6.4, "rated_amps": 30.0, "voltage": 208.0, "load_percent": 21.3, "status": "ok"}},
			"pdu.outlets": {"AB2": {"name": "db22", "state": "on", "current_amps": 2.0, "power_watts": nil}},
			"env.sensors": {"Rack front temperature": {"value": 22.0, "status": "ok"}, "Under the rack": {"kind": "water", "state": "dry"}},
		}, 4},
	{"Server Technology Sentry4", "pdu", func() *agent.Values { return agent.Sentry4("pdu-sentry4", "LSX24000421") },
		map[string]any{"system.manufacturer": "Server Technology", "system.product": "EX-PRO2", "snmp.firmware": "8.0n", "pdu.power_watts": 5200.0, "pdu.current_amps": 14.3},
		map[string]map[string]map[string]any{
			"pdu.loads":   {"Input AA": {"kind": "input", "power_watts": 5200.0, "load_percent": 48.1}, "AA:L2": {"kind": "phase", "current_amps": 14.2, "rated_amps": 30.0, "voltage": 208.0}, "AA:BR3": {"kind": "breaker", "current_amps": 16.5, "rated_amps": 20.0, "status": "warning"}},
			"pdu.outlets": {"AA2": {"name": "sw2", "state": "on", "current_amps": 3.0, "power_watts": 600.0}},
			"env.sensors": {"Rack front": {"kind": "temperature", "value": 22.9, "status": "ok"}, "Rack humidity": {"kind": "humidity", "value": 38.0}},
		}, 5},
	{"CyberPower PDU", "pdu", func() *agent.Values { return agent.CyberPower("pdu-cps", "LSX24000430") },
		map[string]any{"system.manufacturer": "CyberPower", "system.product": "EX-PDU81", "system.serial": "LSX24000430", "pdu.power_watts": 1610.0, "pdu.current_amps": 7.1},
		map[string]map[string]map[string]any{
			"pdu.loads":   {"Phase 1": {"current_amps": 7.1, "rated_amps": 16.0, "voltage": 229.0, "load_percent": 44.4}, "Bank 2": {"kind": "breaker", "current_amps": 3.2, "rated_amps": 10.0}},
			"pdu.outlets": {"3": {"name": "Outlet3", "state": "on", "current_amps": 0.3, "power_watts": 60.0}},
			"env.sensors": {"Rack sensor temperature": {"value": 23.0}, "Rack door": {"kind": "contact", "state": "alarm", "status": "warning"}},
		}, 4},
	{"Panduit PDU", "pdu", func() *agent.Values { return agent.Panduit("pdu-panduit", "LSX24000440") },
		map[string]any{"system.manufacturer": "Panduit", "system.product": "EX-P24", "snmp.firmware": "3.3.6", "pdu.power_watts": 1350.0, "pdu.current_amps": 6.04},
		map[string]map[string]map[string]any{
			"pdu.loads":   {"L1": {"kind": "phase", "rated_amps": 32.0, "voltage": 229.8}, "B2": {"kind": "breaker", "current_amps": 6.0, "rated_amps": 16.0, "load_percent": 37.5}},
			"pdu.outlets": {"2": {"name": "OUTLET 2", "state": "on", "current_amps": 2.0, "power_watts": 440.0}},
			"env.sensors": {"Cold aisle temperature": {"value": 23.0}, "Rope": {"kind": "water", "state": "wet", "status": "critical"}},
		}, 4},
	{"Enlogic PDU", "pdu", func() *agent.Values { return agent.Enlogic("pdu-enlogic", "LSX24000441") },
		map[string]any{"system.manufacturer": "Enlogic", "system.product": "EX-EN", "system.serial": "LSX24000441", "pdu.power_watts": 1180.0, "pdu.current_amps": 2.03},
		map[string]map[string]map[string]any{
			"pdu.loads":   {"L3": {"rated_amps": 16.0, "voltage": 230.0, "power_watts": 393.0}, "Breaker B1": {"kind": "breaker", "current_amps": 2.01}},
			"pdu.outlets": {"4": {"state": "on", "current_amps": 2.0, "power_watts": 440.0}},
			"env.sensors": {"Front door": {"kind": "door", "state": "open"}, "Rack top": {"value": 31.4, "status": "warning"}},
		}, 4},
	{"Tripp Lite PDU", "pdu", func() *agent.Values { return agent.TrippLite("pdu-tripp") },
		map[string]any{"system.manufacturer": "Tripp Lite", "system.product": "EX-PDUMV", "pdu.power_watts": 1840.0, "pdu.current_amps": 9.1},
		map[string]map[string]map[string]any{
			"pdu.loads":   {"L1": {"rated_amps": 24.0, "voltage": 207.0, "load_percent": 37.9}, "Circuit 2": {"kind": "breaker", "current_amps": 4.55, "rated_amps": 16.0}},
			"pdu.outlets": {"3": {"name": "Load 3", "state": "on", "current_amps": 3.0, "power_watts": 600.0}},
		}, 3},
	{"Rittal PDU", "pdu", func() *agent.Values { return agent.RittalPDU("pdu-rittal", "LSX24000450") },
		map[string]any{"system.manufacturer": "Rittal", "system.product": "PDU-Controller", "system.serial": "LSX24000450", "pdu.power_watts": 2747.0, "pdu.current_amps": 5.5},
		map[string]map[string]map[string]any{
			"pdu.loads":   {"L3": {"kind": "phase", "current_amps": 5.5, "voltage": 229.2, "power_watts": 915.0}, "Fuse L3_1": {"kind": "breaker", "status": "critical"}},
			"pdu.outlets": {"4": {"state": "off", "current_amps": 1.2, "power_watts": 270.0}},
		}, 5},
	{"Vertiv cooling unit", "cooling", func() *agent.Values { return agent.LiebertCooling("crac-1", "LSX24000460", true) },
		map[string]any{"system.manufacturer": "Vertiv", "system.product": "EX-CRV", "system.serial": "LSX24000460", "cooling.mode": "on", "cooling.supply_c": 17.0, "cooling.return_c": 25.0, "cooling.humidity_pct": 46.0, "cooling.fan_pct": 65.0, "cooling.leak": true},
		map[string]map[string]map[string]any{"cooling.alarms": {"Check air filter": {"code": int64(78)}, "Water under floor": {"code": int64(14)}}}, 4},
	{"Stulz units behind a card", "cooling", func() *agent.Values { return agent.Stulz("crac-stulz") },
		map[string]any{"system.manufacturer": "Stulz", "cooling.mode": "on", "cooling.supply_c": 18.1, "cooling.return_c": 25.1, "cooling.humidity_pct": 42.0, "cooling.fan_pct": 80.0},
		map[string]map[string]map[string]any{
			"cooling.units":  {"CRAC-1": {"mode": "on", "supply_c": 18.1, "fan_pct": 80.0, "status": "ok"}, "CRAC-2": {"mode": "standby", "status": "warning"}},
			"cooling.alarms": {"CRAC-2: general error": {}},
		}, 3},
	{"Rittal LCP", "cooling", func() *agent.Values { return agent.RittalCooler("lcp-1", "LSX24000461") },
		map[string]any{"system.manufacturer": "Rittal", "system.product": "CMCIII-PU LCP", "cooling.mode": "on", "cooling.supply_c": 18.9, "cooling.return_c": 24.4, "cooling.fan_pct": 17.0, "cooling.output_watts": 1705.0, "cooling.leak": false},
		map[string]map[string]map[string]any{"cooling.alarms": {"Fans.Current Speed.Fan2: Alarm": {}}}, 3},
	{"APC UPS without the standard list", "ups", func() *agent.Values { return agent.APCUPS("ups-apc", "LSX24000470") },
		map[string]any{"system.manufacturer": "APC", "system.product": "EX Smart-UPS", "ups.on_battery": false, "ups.output_source": "normal", "ups.battery_status": "normal", "ups.charge_pct": 100.0, "ups.runtime_seconds": 4560.0, "ups.load_pct": 22.0, "ups.output_watts": 610.0,
			"ups.input_volts": 231.0, "ups.output_volts": 230.0, "ups.temperature_c": 27.0, "ups.battery_replace": false, "ups.self_test": "passed", "ups.self_test_on": "11/02/2026"},
		map[string]map[string]map[string]any{"env.sensors": {"UPS room temperature": {"value": 22.0, "status": "ok"}, "UPS room humidity": {"value": 45.0}}}, 3},
	{"Eaton UPS", "ups", func() *agent.Values { return agent.EatonUPS("ups-eaton", "LSX24000471") },
		map[string]any{"system.manufacturer": "Eaton", "system.product": "EX-9PX", "ups.on_battery": false, "ups.charge_pct": 97.0, "ups.runtime_seconds": 1860.0, "ups.load_pct": 27.0, "ups.output_watts": 2400.0, "ups.input_watts": 2550.0, "ups.input_volts": 230.0, "ups.output_volts": 230.0, "ups.alarms": int64(0),
			"ups.temperature_c": 26.0, "ups.battery_replace": false, "ups.self_test": "passed"},
		map[string]map[string]map[string]any{"env.sensors": {"Battery room temperature": {"value": 24.3, "status": "ok"}, "Battery room humidity": {"value": 39.1}}}, 4},
	{"Vertiv UPS that is worn", "ups", func() *agent.Values { return agent.LiebertUPS("ups-vertiv", "LSX24000472", true) },
		map[string]any{"system.manufacturer": "Vertiv", "system.product": "EX-GXT", "ups.on_battery": false, "ups.output_source": "normal", "ups.battery_status": "normal", "ups.charge_pct": 99.0, "ups.runtime_seconds": 2370.0, "ups.output_watts": 4000.0, "ups.temperature_c": 21.3,
			"ups.battery_replace": true, "ups.self_test": "failed"}, nil, 3},
	{"CyberPower UPS on its battery", "ups", func() *agent.Values { return agent.CyberPowerUPS("ups-cps", "LSX24000473") },
		map[string]any{"system.manufacturer": "CyberPower", "ups.on_battery": true, "ups.output_source": "battery", "ups.battery_status": "low", "ups.seconds_on_battery": 120.0, "ups.runtime_seconds": 600.0, "ups.charge_pct": 38.0, "ups.battery_replace": true, "ups.temperature_c": 31.0}, nil, 3},
	{"APC NetBotz", "sensor", func() *agent.Values { return agent.NetBotz("room-1", "LSX24000480") },
		map[string]any{"system.manufacturer": "APC", "system.product": "EX NetBotz 750", "system.serial": "LSX24000480"},
		map[string]map[string]map[string]any{"env.sensors": {"Cold aisle A temperature": {"value": 27.2, "status": "warning"}, "Cold aisle A humidity": {"value": 41.0}, "Raised floor": {"kind": "water", "state": "dry"}, "Hall door": {"kind": "door", "state": "open", "status": "ok"}}}, 2},
	{"AKCP sensorProbe with water", "sensor", func() *agent.Values { return agent.AKCP("room-2", true) },
		map[string]any{"system.manufacturer": "AKCP", "system.product": "sensorProbe8"},
		map[string]map[string]map[string]any{"env.sensors": {"Rack top": {"value": 29.1, "status": "warning", "upper_warning": 28.0, "upper_critical": 32.0, "lower_warning": 15.0}, "Rack top humidity": {"value": 42.0}, "Raised floor": {"kind": "water", "state": "wet", "status": "critical"}}}, 3},
	{"AKCP sensorProbe+", "sensor", func() *agent.Values { return agent.AKCPPlus("room-3") },
		map[string]any{"system.product": "SPX+"},
		map[string]map[string]map[string]any{"env.sensors": {"Cold aisle": {"kind": "temperature", "value": 25.0}, "Hall door": {"kind": "door", "state": "open"}, "Ceiling": {"kind": "smoke", "state": "clear"}}}, 2},
	{"Vertiv Geist Watchdog", "sensor", func() *agent.Values { return agent.GeistWatchdog("room-4") },
		map[string]any{"system.manufacturer": "Vertiv", "system.product": "Watchdog 100"},
		map[string]map[string]map[string]any{"env.sensors": {"Room temperature": {"value": 23.8}, "Room humidity": {"value": 41.0}, "Rack top": {"value": 27.1}}}, 2},
	{"Rittal CMC III", "sensor", func() *agent.Values { return agent.RittalMonitor("room-5", "LSX24000481") },
		map[string]any{"system.manufacturer": "Rittal", "system.product": "CMCIII-PU"},
		map[string]map[string]map[string]any{"env.sensors": {"Rack 1": {"kind": "temperature", "value": 24.1, "status": "ok"}, "Rack 1 humidity": {"value": 46.0}, "Front door": {"kind": "door", "state": "open", "status": "ok"}, "Raised floor": {"kind": "water", "state": "dry"}, "Ceiling": {"kind": "smoke", "state": "smoke", "status": "critical"}}}, 3},
}

// Each maker's device is read by its own list, whole, with a serial number and the rows as they are.
func TestMakers(t *testing.T) {
	for _, d := range makerDevices {
		t.Run(d.name, func(t *testing.T) {
			t.Parallel()
			res, err := read(t, recorded(t, d.kind, d.values(), nil))
			if err != nil {
				t.Fatal(err)
			}
			has(t, res.Facts, d.facts)
			for table, rows := range d.rows {
				for name, want := range rows {
					has(t, at(t, res, table, name), want)
				}
			}
		})
	}
}

// What is not there says nothing: a probe that was pulled out, and the neutral, which no breaker watches.
func TestMakersLeaveOutWhatIsNotThere(t *testing.T) {
	for _, c := range []struct {
		values *agent.Values
		kind   string
		table  string
		names  []string
	}{
		{agent.Geist("a", "1"), "pdu", "env.sensors", []string{"Pulled out temperature", "Pulled out humidity"}},
		{agent.Sentry4("a", "1"), "pdu", "env.sensors", []string{"Unplugged"}},
		{agent.Eaton("a", "1"), "pdu", "pdu.loads", []string{"Unit 1 Cluster"}},
		{agent.Panduit("a", "1"), "pdu", "pdu.loads", []string{"00"}},
		{agent.AKCP("a", false), "sensor", "env.sensors", []string{"Temperature2 Description"}},
		// The unit's own temperature and an input with nothing on it are no sensors of the room.
		{agent.RittalMonitor("a", "1"), "sensor", "env.sensors", []string{"Sys Temp", "Input 1"}},
	} {
		res, err := read(t, recorded(t, c.kind, c.values, nil))
		if err != nil {
			t.Fatal(err)
		}
		rows, _ := res.Facts[c.table].([]any)
		if len(rows) == 0 {
			t.Errorf("%s is empty", c.table)
		}
		for _, r := range rows {
			for _, n := range c.names {
				if r.(map[string]any)["name"] == n {
					t.Errorf("%s has %s: %v", c.table, n, r)
				}
			}
		}
	}
}

// A PDU sold under another name has that name's number and the list of who made it: it is asked once which
// of the lists it has, and read by that one.
func TestAPDUUnderAnotherNameIsFound(t *testing.T) {
	v := agent.Eaton("pdu-x", "LSX2400049").OID("1.3.6.1.2.1.1.2.0", "1.3.6.1.4.1.32473.77")
	res, err := read(t, recorded(t, "pdu", v, nil))
	if err != nil {
		t.Fatal(err)
	}
	has(t, res.Facts, map[string]any{"pdu.power_watts": 3100.0, "system.product": "EX-EMA"})
}

// Every maker's outlets switch by the objects it has for it, and each is read back. An outlet is named as
// the page names it.
func TestSwitchOutletsOfEveryMaker(t *testing.T) {
	for _, c := range []struct {
		name, outlet string
		values       *agent.Values
		// not is an outlet that is only measured.
		not string
	}{
		{"Vertiv Geist", "7", agent.Geist("a", "1"), ""},
		{"Vertiv MPH2", "1-1-2", agent.LiebertRack("a", "1"), ""},
		{"Eaton", "Unit 2 A3", agent.Eaton("a", "1"), ""},
		{"Sentry3", "AB2", agent.Sentry3("a", "1"), ""},
		{"Sentry4", "AA3", agent.Sentry4("a", "1"), "AA1"},
		{"CyberPower", "5", agent.CyberPower("a", "1"), ""},
		{"Panduit", "2", agent.Panduit("a", "1"), ""},
		{"Enlogic", "4", agent.Enlogic("a", "1"), ""},
		{"Tripp Lite", "1", agent.TrippLite("a"), "4"},
	} {
		t.Run(c.name, func(t *testing.T) {
			sw := &agent.Switched{Second: 10_000_000}
			write, reading := writable(t, c.values, sw, nil)
			said := func() any {
				reading.Kind = "pdu"
				res, err := read(t, reading)
				if err != nil {
					t.Fatal(err)
				}
				return at(t, res, "pdu.outlets", c.outlet)["state"]
			}
			if s := said(); s != "on" {
				t.Fatalf("before: %v", s)
			}
			for _, o := range []struct{ order, before, after string }{{OutletCycle, OutletOn, OutletOn}, {OutletOff, OutletOn, OutletOff}, {OutletOn, OutletOff, OutletOn}} {
				got, err := switchOutlets(t, write, reading, o.order, c.outlet)
				if err != nil || got[0].Err != nil || got[0].Before != o.before || got[0].After != o.after {
					t.Fatalf("%s: %+v %v", o.order, got, err)
				}
				if s := said(); s != o.after {
					t.Errorf("after %s the page would say %v", o.order, s)
				}
			}
			if sw.Taken() != 3 {
				t.Errorf("%d orders taken for 3", sw.Taken())
			}
			if c.not == "" {
				return
			}
			got, err := switchOutlets(t, write, reading, OutletOff, c.not)
			if err != nil || got[0].Err == nil || got[0].Err.Class != collect.NotConfigured || got[0].Sent {
				t.Errorf("an outlet that is only measured: %+v %v", got, err)
			}
		})
	}
}

// Some of CyberPower's PDUs do not say of a load whether it is the phase or a bank under it. The list has the phases
// before the banks, so the first is the phase, and its watts are not counted once more for the bank that they go through.
func TestLoadsThatDoNotSayWhatTheyAre(t *testing.T) {
	const l = "1.3.6.1.4.1.3808.1.1.3."
	v := agent.NewValues().Text("1.3.6.1.2.1.1.1.0", "Rack PDU").OID("1.3.6.1.2.1.1.2.0", "1.3.6.1.4.1.3808.1.1.3").Ticks("1.3.6.1.2.1.1.3.0", 6000).Text("1.3.6.1.2.1.1.5.0", "pdu")
	v.Text(l+"1.5.0", "EX-PDU 8").Text(l+"1.6.0", "LSX24000440")
	for i, w := range []int64{310, 310} {
		row := fmt.Sprint(i + 1)
		v.Int(l+"2.3.1.1.2."+row, 14).Int(l+"2.3.1.1.6."+row, 2300).Int(l+"2.3.1.1.7."+row, w)
	}
	target := serve(t, &agent.Agent{Community: "c", Values: v})
	target.Kind = "pdu"
	res, err := read(t, target)
	if err != nil {
		t.Fatal(err)
	}
	has(t, res.Facts, map[string]any{"pdu.power_watts": 310.0, "pdu.current_amps": 1.4})
	has(t, at(t, res, "pdu.loads", "Phase 1"), map[string]any{"kind": "phase", "power_watts": 310.0})
	has(t, at(t, res, "pdu.loads", "Bank 1"), map[string]any{"kind": "breaker", "power_watts": 310.0})
}
