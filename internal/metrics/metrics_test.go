package metrics

import (
	"math"
	"testing"
)

// Every metric the facts give is in the list, so that the pages know its unit and its graph.
func TestFromGivesKnownMetrics(t *testing.T) {
	f := map[string]any{
		"cpu.busy_percent": 42.5, "cpu.iowait_percent": 1.0, "load.avg_1m": 3.25, "cpu.temperature_c": 60.0,
		"memory.used_bytes": int64(48 << 30), "memory.total_bytes": int64(64 << 30), "memory.swap_used_bytes": int64(0), "memory.swap_bytes": int64(0),
		"storage.filesystems": []any{map[string]any{"mount": "/", "used_bytes": int64(90), "available_bytes": int64(10)}},
		"net.traffic":         []any{map[string]any{"name": "eno1", "rx_bytes_per_sec": 10.0, "tx_bytes_per_sec": 20.0}},
		"storage.io":          []any{map[string]any{"name": "sda", "read_bytes_per_sec": 1.0, "write_bytes_per_sec": 2.0}},
		"gpu.state":           []any{map[string]any{"index": int64(3), "busy_percent": 99.0, "temperature_c": 70.0, "power_watts": 400.0, "memory_used_bytes": int64(1), "memory_total_bytes": int64(4)}},
		"bmc.power_watts":     512.0, "bmc.inlet_temp_c": 24.0,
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
	for s, v := range map[Series]float64{{"memory.used", ""}: 75, {"filesystem.used", "/"}: 90, {"gpu.memory", "3"}: 25, {"gpu.busy", "3"}: 99, {"net.tx", "eno1"}: 20, {"fan.speed", "Fan 1"}: 5400, {"fan.duty", "Fan 2"}: 45, {"temp.sensor", "CPU1 Temp"}: 55, {"power.draw", ""}: 512} {
		if got[s] != v {
			t.Errorf("%v is %v, want %v", s, got[s], v)
		}
	}
	// A machine with no swap has no share of it in use, and a voltage is not kept.
	if _, ok := got[Series{"memory.swap", ""}]; ok || len(got) != 19 {
		t.Errorf("%d readings: %v", len(got), got)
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
