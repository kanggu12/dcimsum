// Package metrics is the list of readings kept over time, for the graphs: which they are, how
// they are read out of the facts of a run, and how they are packed for the store.
//
// A run of a server gives about fifty of them every five minutes. Kept as one row each, a
// thousand servers would add fourteen million rows a day; packed, a run is one row of a few
// hundred bytes.
package metrics

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"sort"
	"strconv"
)

// Metric is one kind of reading.
type Metric struct {
	Key  string `json:"key"`
	Unit string `json:"unit,omitempty"`
	// Group is the graph it belongs on.
	Group string `json:"group" enum:"cpu,load,memory,filesystem,network,disk,gpu,gpu_memory,gpu_temp,gpu_power,power,temperature,fan"`
	// PerPart says that a device has several, told apart by a label: a port, a mount, a sensor.
	PerPart bool `json:"per_part,omitempty"`
}

// All is every metric, in the order the pages show their graphs.
var All = []Metric{
	{Key: "cpu.busy", Unit: "percent", Group: "cpu"},
	{Key: "cpu.iowait", Unit: "percent", Group: "cpu"},
	{Key: "load.1m", Group: "load"},
	{Key: "memory.used", Unit: "percent", Group: "memory"},
	{Key: "memory.swap", Unit: "percent", Group: "memory"},
	{Key: "filesystem.used", Unit: "percent", Group: "filesystem", PerPart: true},
	{Key: "net.rx", Unit: "bytes_per_sec", Group: "network", PerPart: true},
	{Key: "net.tx", Unit: "bytes_per_sec", Group: "network", PerPart: true},
	{Key: "disk.read", Unit: "bytes_per_sec", Group: "disk", PerPart: true},
	{Key: "disk.write", Unit: "bytes_per_sec", Group: "disk", PerPart: true},
	{Key: "gpu.busy", Unit: "percent", Group: "gpu", PerPart: true},
	{Key: "gpu.memory", Unit: "percent", Group: "gpu_memory", PerPart: true},
	{Key: "gpu.temp", Unit: "celsius", Group: "gpu_temp", PerPart: true},
	{Key: "gpu.power", Unit: "watts", Group: "gpu_power", PerPart: true},
	{Key: "power.draw", Unit: "watts", Group: "power"},
	{Key: "temp.inlet", Unit: "celsius", Group: "temperature"},
	{Key: "temp.cpu", Unit: "celsius", Group: "temperature"},
	{Key: "temp.sensor", Unit: "celsius", Group: "temperature", PerPart: true},
	{Key: "fan.speed", Unit: "", Group: "fan", PerPart: true},
	// A BMC that gives a fan's speed as a share of its most.
	{Key: "fan.duty", Unit: "percent", Group: "fan", PerPart: true},
}

// Lookup is the metric with a key.
func Lookup(key string) (Metric, bool) {
	for _, m := range All {
		if m.Key == key {
			return m, true
		}
	}
	return Metric{}, false
}

// Series names one line of a graph: a metric, and the part of the device it is of.
type Series struct {
	Metric string
	Label  string
}

// Reading is one number of a run.
type Reading struct {
	Series
	Value float64
}

// maxReadings is the most numbers of one run that are kept: the traffic of a switch of a thousand
// ports, at two a port.
const maxReadings = 2000

// From reads the numbers out of a run's facts.
func From(facts map[string]any) []Reading {
	var out []Reading
	add := func(metric, label string, v float64) {
		if math.IsNaN(v) || math.IsInf(v, 0) || len(out) >= maxReadings {
			return
		}
		out = append(out, Reading{Series{metric, label}, v})
	}
	one := func(metric, key string) {
		if v, ok := number(facts[key]); ok {
			add(metric, "", v)
		}
	}
	share := func(metric, label string, part, whole any) {
		p, ok := number(part)
		w, ok2 := number(whole)
		if ok && ok2 && w > 0 {
			add(metric, label, 100*p/w)
		}
	}
	one("cpu.busy", "cpu.busy_percent")
	one("cpu.iowait", "cpu.iowait_percent")
	one("load.1m", "load.avg_1m")
	share("memory.used", "", facts["memory.used_bytes"], facts["memory.total_bytes"])
	share("memory.swap", "", facts["memory.swap_used_bytes"], facts["memory.swap_bytes"])
	for _, f := range rows(facts["storage.filesystems"]) {
		used, _ := number(f["used_bytes"])
		free, _ := number(f["available_bytes"])
		share("filesystem.used", text(f["mount"]), used, used+free)
	}
	for _, d := range rows(facts["storage.io"]) {
		r, _ := number(d["read_bytes_per_sec"])
		w, _ := number(d["write_bytes_per_sec"])
		add("disk.read", text(d["name"]), r)
		add("disk.write", text(d["name"]), w)
	}
	for _, g := range rows(facts["gpu.state"]) {
		i, _ := number(g["index"])
		label := strconv.Itoa(int(i))
		for m, k := range map[string]string{"gpu.busy": "busy_percent", "gpu.temp": "temperature_c", "gpu.power": "power_watts"} {
			if v, ok := number(g[k]); ok {
				add(m, label, v)
			}
		}
		share("gpu.memory", label, g["memory_used_bytes"], g["memory_total_bytes"])
	}
	one("power.draw", "bmc.power_watts")
	one("power.draw", "pdu.power_watts")
	one("temp.inlet", "bmc.inlet_temp_c")
	one("temp.cpu", "cpu.temperature_c")
	for _, s := range append(rows(facts["bmc.sensors"]), rows(facts["snmp.sensors"])...) {
		v, ok := number(s["value"])
		if !ok {
			continue
		}
		// Voltages and currents hardly move and there are dozens: the sensor table has them.
		switch text(s["kind"]) {
		case "temperature":
			add("temp.sensor", text(s["name"]), v)
		case "fan":
			if text(s["unit"]) == "percent" {
				add("fan.duty", text(s["name"]), v)
			} else {
				add("fan.speed", text(s["name"]), v)
			}
		}
	}
	// The ports come last: a switch with more of them than are kept still has its sensors.
	for _, p := range rows(facts["net.traffic"]) {
		rx, _ := number(p["rx_bytes_per_sec"])
		tx, _ := number(p["tx_bytes_per_sec"])
		add("net.rx", text(p["name"]), rx)
		add("net.tx", text(p["name"]), tx)
	}
	return out
}

func text(v any) string { s, _ := v.(string); return s }

// number reads the kinds of number a fact may hold before it is stored, and JSON's after.
func number(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case *float64:
		if n != nil {
			return *n, true
		}
	}
	return 0, false
}

// rows are the rows of a table fact.
func rows(v any) []map[string]any {
	list, _ := v.([]any)
	if m, ok := v.([]map[string]any); ok {
		return m
	}
	out := make([]map[string]any, 0, len(list))
	for _, r := range list {
		if m, ok := r.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// Values are the numbers of one run by the id the store gives each series.
type Values map[uint64]float32

// Pack writes them one after the other: the id as a varint, the number in four bytes.
func Pack(v Values) []byte {
	b := make([]byte, 0, len(v)*6)
	for _, id := range ids(v) {
		b = binary.AppendUvarint(b, id)
		b = binary.LittleEndian.AppendUint32(b, math.Float32bits(v[id]))
	}
	return b
}

// EachValue reads what Pack wrote. A row that was cut short gives what it has.
func EachValue(b []byte, f func(id uint64, v float32)) {
	for len(b) > 0 {
		id, n := binary.Uvarint(b)
		if n <= 0 || len(b) < n+4 {
			return
		}
		f(id, math.Float32frombits(binary.LittleEndian.Uint32(b[n:])))
		b = b[n+4:]
	}
}

// Span is the readings of a series over a time, as one: how many, the lowest, the highest, and
// their sum for the average.
type Span struct {
	N             uint32
	Min, Max, Sum float32
}

// Add takes one more reading in.
func (s Span) Add(v float32) Span { return s.Join(Span{1, v, v, v}) }

// Join is two spans as one.
func (s Span) Join(o Span) Span {
	if s.N == 0 {
		return o
	}
	if o.N == 0 {
		return s
	}
	return Span{s.N + o.N, min(s.Min, o.Min), max(s.Max, o.Max), s.Sum + o.Sum}
}

// Avg is the average.
func (s Span) Avg() float64 {
	if s.N == 0 {
		return 0
	}
	return float64(s.Sum) / float64(s.N)
}

// Spans are the spans of one hour by series.
type Spans map[uint64]Span

// PackSpans writes the spans of an hour.
func PackSpans(v Spans) []byte {
	b := make([]byte, 0, len(v)*15)
	for _, id := range ids(v) {
		s := v[id]
		b = binary.AppendUvarint(b, id)
		b = binary.AppendUvarint(b, uint64(s.N))
		for _, f := range []float32{s.Min, s.Max, s.Sum} {
			b = binary.LittleEndian.AppendUint32(b, math.Float32bits(f))
		}
	}
	return b
}

// EachSpan reads what PackSpans wrote.
func EachSpan(b []byte, f func(id uint64, s Span)) {
	for len(b) > 0 {
		id, n := binary.Uvarint(b)
		if n <= 0 {
			return
		}
		b = b[n:]
		count, n := binary.Uvarint(b)
		if n <= 0 || len(b) < n+12 {
			return
		}
		at := func(i int) float32 { return math.Float32frombits(binary.LittleEndian.Uint32(b[n+4*i:])) }
		f(id, Span{uint32(count), at(0), at(1), at(2)})
		b = b[n+12:]
	}
}

// ids are a map's ids in order, so that the same readings pack the same.
func ids[T any](m map[uint64]T) []uint64 {
	out := make([]uint64, 0, len(m))
	for id := range m {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
