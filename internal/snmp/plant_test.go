package snmp

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/snmp/agent"
)

// The UPS answers as RFC 1628 lays out UPS-MIB (mib-2 33): upsBatteryStatus 33.1.2.1,
// upsSecondsOnBattery 2.2, upsEstimatedMinutesRemaining 2.3, upsEstimatedChargeRemaining 2.4, the
// upsInputTable 3.3 with upsInputVoltage and upsInputTruePower in columns 3 and 5, upsOutputSource 4.1, the upsOutputTable 4.4
// with upsOutputVoltage, upsOutputPower and upsOutputPercentLoad in columns 2, 4 and 5, and
// upsAlarmsPresent 6.1. The cooling unit answers as APC's PowerNet-MIB lays out airIRRCUnitStatus
// (enterprises 318.1.1.13.3.2.2.2): OperateMode 1, CoolOutput 2, RackInletTempMetric 7,
// SupplyAirTempMetric 9, ReturnAirTempMetric 11, FanSpeed 16 and LeakSensor 27, and
// airIRAlarmConditionsTable (318.1.1.13.3.1.2) with airIREventCode and airIRAlarmDescription in
// columns 2 and 3. The numbers of the objects are those of the MIB files as LibreNMS keeps them
// (mibs/UPS-MIB and mibs/apc/PowerNet-MIB).

// recorded is a pretend device read as a device recorded as kind.
func recorded(t *testing.T, kind string, v *agent.Values, fault func(n int, name string, rows int) agent.Fault) collect.SNMPTarget {
	t.Helper()
	target := serve(t, &agent.Agent{Community: "c", Values: v, Fault: fault})
	target.Kind = kind
	return target
}

func TestUPS(t *testing.T) {
	t.Run("on the utility", func(t *testing.T) {
		res, err := read(t, recorded(t, "ups", agent.UPS{Name: "ups-a", Charge: 100, Minutes: 42, Watts: 12000}.Values(), nil))
		if err != nil {
			t.Fatal(err)
		}
		has(t, res.Facts, map[string]any{
			"ups.output_source": "normal", "ups.on_battery": false, "ups.battery_status": "normal", "ups.seconds_on_battery": 0.0,
			"ups.runtime_seconds": 2520.0, "ups.charge_pct": 100.0, "ups.input_volts": 230.0, "ups.output_volts": 230.0,
			"ups.output_watts": 36000.0, "ups.input_watts": 37800.0, "ups.load_pct": 33.0, "ups.alarms": int64(0), "ups.temperature_c": 24.0,
		})
		// Every fact that the standard list has is there. Whether the battery is to be replaced and how the last
		// test went is in the makers' lists.
		for _, k := range upsKeys {
			if why, ok := res.Missing[k]; ok && !slices.Contains([]string{"ups.battery_replace", "ups.self_test", "ups.self_test_on"}, k) {
				t.Errorf("%s is missing: %s", k, why)
			}
		}
	})
	t.Run("on battery and low", func(t *testing.T) {
		res, err := read(t, recorded(t, "ups", agent.UPS{Name: "ups-b", OnBattery: true, Seconds: 312, Charge: 18, Minutes: 4, Low: true, Watts: 9000}.Values(), nil))
		if err != nil {
			t.Fatal(err)
		}
		has(t, res.Facts, map[string]any{"ups.output_source": "battery", "ups.on_battery": true, "ups.battery_status": "low", "ups.seconds_on_battery": 312.0, "ups.runtime_seconds": 240.0, "ups.charge_pct": 18.0, "ups.alarms": int64(1)})
		// The lines in read 0 with the utility gone, which is no line at all.
		for _, k := range []string{"ups.input_volts", "ups.input_watts"} {
			if _, ok := res.Facts[k]; ok || res.Missing[k] != unsupported {
				t.Errorf("%s %v, missing %q", k, res.Facts[k], res.Missing[k])
			}
		}
	})
	t.Run("one that cannot tell how long", func(t *testing.T) {
		res, err := read(t, recorded(t, "ups", agent.UPS{Name: "ups-f", Charge: 60, Minutes: -1, Watts: 1000}.Values(), nil))
		if err != nil {
			t.Fatal(err)
		}
		if v, ok := res.Facts["ups.runtime_seconds"]; ok {
			t.Errorf("it lasts %v seconds", v)
		}
		has(t, res.Facts, map[string]any{"ups.charge_pct": 60.0})
	})
	t.Run("a device that is no UPS", func(t *testing.T) {
		// Recorded as one, it says nothing of a UPS, and each of the facts is one it does not have.
		res, err := read(t, recorded(t, "ups", agent.PlainPDU("ups-c"), nil))
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range upsKeys {
			if res.Missing[k] != unsupported {
				t.Errorf("%s: %q", k, res.Missing[k])
			}
		}
	})
	t.Run("a switch is not asked", func(t *testing.T) {
		var mu sync.Mutex
		var asked []string
		res, err := read(t, recorded(t, "switch", agent.UPS{Name: "ups-d", Charge: 90, Minutes: 30, Watts: 1000}.Values(), func(n int, name string, rows int) agent.Fault {
			mu.Lock()
			defer mu.Unlock()
			asked = append(asked, name)
			return agent.Fine
		}))
		if err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		defer mu.Unlock()
		for _, name := range asked {
			if strings.HasPrefix(name, "1.3.6.1.2.1.33.") {
				t.Errorf("asked %s", name)
			}
		}
		if _, ok := res.Facts["ups.charge_pct"]; ok {
			t.Error("read as a UPS")
		}
	})
	t.Run("silent halfway", func(t *testing.T) {
		// It answers the battery and stops at the table of the lines out: what it said is kept, the
		// run is partial, and the rest is not known.
		res, err := read(t, recorded(t, "ups", agent.UPS{Name: "ups-e", Charge: 77, Minutes: 20, Watts: 1000}.Values(), func(n int, name string, rows int) agent.Fault {
			if strings.Contains(name, "1.3.6.1.2.1.33.1.4.4") {
				return agent.Silent
			}
			return agent.Fine
		}))
		if class(err) != collect.Timeout || res == nil || !res.Partial {
			t.Fatalf("%v, %+v", err, res)
		}
		has(t, res.Facts, map[string]any{"ups.charge_pct": 77.0, "ups.input_volts": 230.0})
		if res.Missing["ups.load_pct"] != failed {
			t.Errorf("load %q", res.Missing["ups.load_pct"])
		}
	})
}

func TestCooling(t *testing.T) {
	t.Run("APC InRow", func(t *testing.T) {
		res, err := read(t, recorded(t, "cooling", agent.InRow{Name: "crac-a1", Serial: "JK0001"}.Values(), nil))
		if err != nil {
			t.Fatal(err)
		}
		has(t, res.Facts, map[string]any{
			"system.manufacturer": "APC", "system.product": "ACRC301S", "system.serial": "JK0001", "cooling.mode": "on", "cooling.inlet_c": 23.4, "cooling.supply_c": 18.5, "cooling.return_c": 31.2,
			"cooling.fan_pct": 62.5, "cooling.output_watts": 6200.0, "cooling.leak": false, "cooling.alarms": []any{},
		})
	})
	t.Run("a leak and two alarms", func(t *testing.T) {
		res, err := read(t, recorded(t, "cooling", agent.InRow{Name: "crac-a2", Leak: true, Alarms: []string{"Water detected", "Filter clogged"}}.Values(), nil))
		if err != nil {
			t.Fatal(err)
		}
		has(t, res.Facts, map[string]any{"cooling.leak": true})
		has(t, at(t, res, "cooling.alarms", "Water detected"), map[string]any{"code": int64(1100)})
		has(t, at(t, res, "cooling.alarms", "Filter clogged"), map[string]any{"code": int64(1101)})
	})
	t.Run("refused", func(t *testing.T) {
		// The unit refuses to walk its list of alarms: the reading is partial, what it said of its
		// state is kept, and the alarms are not known, which is not the same as none.
		res, err := read(t, recorded(t, "cooling", agent.InRow{Name: "crac-a3", Alarms: []string{"Water detected"}}.Values(), func(n int, name string, rows int) agent.Fault {
			if strings.Contains(name, "318.1.1.13.3.1.2") {
				return agent.Refuse
			}
			return agent.Fine
		}))
		if err == nil || res == nil || !res.Partial {
			t.Fatalf("%v, %+v", err, res)
		}
		has(t, res.Facts, map[string]any{"cooling.supply_c": 18.5, "cooling.leak": false})
		if _, ok := res.Facts["cooling.alarms"]; ok || res.Missing["cooling.alarms"] != failed {
			t.Errorf("alarms %v, missing %q", res.Facts["cooling.alarms"], res.Missing["cooling.alarms"])
		}
	})
	t.Run("a refused question of its state", func(t *testing.T) {
		// An agent that answers a question of single values with an error gives nothing for them,
		// as one that does not have them: none of the facts of a cooling unit is there.
		res, err := read(t, recorded(t, "cooling", agent.InRow{Name: "crac-a4"}.Values(), func(n int, name string, rows int) agent.Fault {
			if strings.Contains(name, "318.1.1.13.3.2.2.2") {
				return agent.Refuse
			}
			return agent.Fine
		}))
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range coolingKeys {
			if res.Missing[k] != unsupported {
				t.Errorf("%s: %q", k, res.Missing[k])
			}
		}
	})
}
