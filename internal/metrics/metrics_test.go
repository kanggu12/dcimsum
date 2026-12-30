package metrics

import (
	"maps"
	"math"
	"testing"
)

// Every metric the facts give is in the list, so that the pages know its unit and its graph.
func TestFromGivesKnownMetrics(t *testing.T) {
	f := map[string]any{
		"cpu.busy_percent": 42.5, "cpu.iowait_percent": 1.0, "load.avg_1m": 3.25, "cpu.temperature_c": 60.0,
		"memory.used_bytes": int64(48 << 30), "memory.total_bytes": int64(64 << 30), "memory.swap_used_bytes": int64(0), "memory.swap_bytes": int64(0),
		"storage.filesystems": []any{map[string]any{"mount": "/", "used_bytes": int64(90), "available_bytes": int64(10)}},
		"net.traffic":         []any{map[string]any{"name": "eno1", "rx_bytes_per_sec": 10.0, "tx_bytes_per_sec": 20.0, "new_errors": int64(7), "new_dropped": int64(0)}},
		"storage.io":          []any{map[string]any{"name": "sda", "read_bytes_per_sec": 1.0, "write_bytes_per_sec": 2.0}},
		"gpu.state":           []any{map[string]any{"index": int64(3), "busy_percent": 99.0, "temperature_c": 70.0, "power_watts": 400.0, "memory_used_bytes": int64(1), "memory_total_bytes": int64(4), "clock_mhz": 1200.0, "limited_by": []any{"power", "heat", "sync"}}},
		"ups.charge_pct":      96.0, "ups.on_battery": true, "ups.load_pct": 41.0, "ups.runtime_seconds": 1500.0, "ups.output_watts": 49000.0, "ups.input_watts": 51000.0,
		"cooling.supply_c": 18.5, "cooling.return_c": 29.0, "cooling.inlet_c": 22.0, "cooling.fan_pct": 60.0, "cooling.output_watts": 21000.0,
		"bmc.power_watts": 512.0, "bmc.inlet_temp_c": 24.0,
		// The third is one the PDU does not measure.
		"pdu.outlets": []any{map[string]any{"outlet": "1", "power_watts": 210.5}, map[string]any{"outlet": "2", "power_watts": 0.0}, map[string]any{"outlet": "3", "power_watts": nil}},
		"bmc.sensors": []any{
			map[string]any{"name": "Fan 1", "kind": "fan", "value": 5400.0},
			map[string]any{"name": "Fan 2", "kind": "fan", "unit": "percent", "value": 45.0},
			map[string]any{"name": "CPU1 Temp", "kind": "temperature", "value": 55.0},
			map[string]any{"name": "12V", "kind": "voltage", "value": 12.1},
			map[string]any{"name": "No reading", "kind": "temperature", "value": nil},
		},
	}
	got := map[Series]float64{}
	for _, r := range From(f) {
		if _, ok := Lookup(r.Metric); !ok {
			t.Errorf("%s is not in the list", r.Metric)
		}
		got[r.Series] = r.Value
	}
	for s, v := range map[Series]float64{{"memory.used", ""}: 75, {"filesystem.used", "/"}: 90, {"gpu.memory", "3"}: 25, {"gpu.busy", "3"}: 99, {"net.tx", "eno1"}: 20, {"fan.speed", "Fan 1"}: 5400, {"fan.duty", "Fan 2"}: 45, {"temp.sensor", "CPU1 Temp"}: 55, {"power.draw", ""}: 512,
		{"net.errors", "eno1"}: 7, {"gpu.clock", "3"}: 1200, {"gpu.limit", "3"}: LimitHeat, {"ups.battery", ""}: 1, {"ups.input", ""}: 51000, {"ups.charge", ""}: 96, {"cooling.return", ""}: 29, {"outlet.power", "1"}: 210.5} {
		if got[s] != v {
			t.Errorf("%v is %v, want %v", s, got[s], v)
		}
	}
	// A machine with no swap has no share of it in use, and a voltage is not kept.
	if _, ok := got[Series{"memory.swap", ""}]; ok || len(got) != 35 {
		t.Errorf("%d readings: %v", len(got), got)
	}
}

// What the graphs read as a state names every value it can have, and a count has no unit.
func TestStatesAndCounts(t *testing.T) {
	m, _ := Lookup("gpu.limit")
	if len(m.States) != LimitHardware+1 || m.States[LimitHeat] != "heat" {
		t.Errorf("the states of gpu.limit are %v", m.States)
	}
	for _, m := range All {
		if m.Counted && (m.Unit != "" || m.States != nil) {
			t.Errorf("%s is counted and has the unit %q and the states %v", m.Key, m.Unit, m.States)
		}
	}
	// A card that does not tell its clock has no state, and one that only waits for the others is not
	// held back.
	for _, c := range []struct {
		clock float64
		by    []any
		want  float64
		ok    bool
	}{{0, []any{}, 0, false}, {345, []any{}, LimitNone, true}, {1700, []any{"sync", "setting"}, LimitNone, true}, {1700, []any{"power"}, LimitPower, true}} {
		got := map[Series]float64{}
		for _, r := range From(map[string]any{"gpu.state": []any{map[string]any{"index": 0, "clock_mhz": c.clock, "limited_by": c.by}}}) {
			got[r.Series] = r.Value
		}
		if v, ok := got[Series{"gpu.limit", "0"}]; ok != c.ok || v != c.want {
			t.Errorf("held back by %v: %v, %v", c.by, v, ok)
		}
	}
}

func TestPack(t *testing.T) {
	v := Values{1: 0, 127: -12.5, 128: 3e9, 70000: float32(math.Pi)}
	got := Values{}
	EachValue(Pack(v), func(id uint64, x float32) { got[id] = x })
	if len(got) != len(v) {
		t.Fatalf("%v", got)
	}
	for id, x := range v {
		if got[id] != x {
			t.Errorf("%d: %v, want %v", id, got[id], x)
		}
	}
	// A row that was cut short gives what is whole and does not read past its end.
	b := Pack(v)
	n := 0
	EachValue(b[:len(b)-2], func(uint64, float32) { n++ })
	if n != 3 {
		t.Errorf("%d readings of a cut row", n)
	}
}

func TestSpans(t *testing.T) {
	var s Span
	for _, v := range []float32{4, -2, 10} {
		s = s.Add(v)
	}
	if s.N != 3 || s.Min != -2 || s.Max != 10 || s.Avg() != 4 {
		t.Fatalf("%+v", s)
	}
	in := Spans{9: s, 300: {N: 1, Min: 1, Max: 1, Sum: 1}}
	got := Spans{}
	EachSpan(PackSpans(in), func(id uint64, sp Span) { got[id] = sp })
	if got[9] != s || got[300] != in[300] || len(got) != 2 {
		t.Fatalf("%v", got)
	}
	n := 0
	EachSpan(PackSpans(in)[:20], func(uint64, Span) { n++ })
	if n != 1 {
		t.Errorf("%d spans of a cut row", n)
	}
}

// A phase or a breaker of a PDU is kept as the share of what it may carry, and in amps where that is not known;
// of the sensors of a room the warmth and the humidity.
func TestPartsOfAPDUAndSensorsOfARoom(t *testing.T) {
	got := map[Series]float64{}
	for _, r := range From(map[string]any{
		"pdu.loads": []any{map[string]any{"name": "Breaker 1", "load_percent": 42.5, "current_amps": 6.8}, map[string]any{"name": "Phase 1", "current_amps": 3.2}, map[string]any{"name": "Phase 2"}},
		"env.sensors": []any{map[string]any{"name": "Cold aisle temperature", "kind": "temperature", "value": 22.5}, map[string]any{"name": "Cold aisle humidity", "kind": "humidity", "value": 45.0},
			map[string]any{"name": "Floor", "kind": "water", "state": "dry"}, map[string]any{"name": "Flow", "kind": "airflow", "value": 12.0}},
	}) {
		got[r.Series] = r.Value
	}
	want := map[Series]float64{{"pdu.load", "Breaker 1"}: 42.5, {"pdu.current", "Phase 1"}: 3.2, {"temp.sensor", "Cold aisle temperature"}: 22.5, {"humidity", "Cold aisle humidity"}: 45}
	if !maps.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}
