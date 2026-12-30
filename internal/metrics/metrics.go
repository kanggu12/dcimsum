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
	Group string `json:"group" enum:"cpu,load,pressure,cpu_throttle,memory,memory_errors,oom,filesystem,network,port_errors,disk,pci_errors,gpu,gpu_memory,gpu_temp,gpu_power,gpu_clock,gpu_limit,power,outlet,temperature,fan,battery,ups,cooling,bank,humidity"`
	// PerPart says that a device has several, told apart by a label: a port, a mount, a sensor.
	PerPart bool `json:"per_part,omitempty"`
	// Counted is a metric whose readings are how many there were since the reading before: a graph
	// adds them up over a step. A step without one had none.
	Counted bool `json:"counted,omitempty" doc:"Its readings are how many there were since the reading before, so they are added up over a step: read the sum of a line, not its average. A time without a reading had none."`
	// States are the names of a metric that is a state and not an amount: its value is a place in
	// this list, the worst last, and the highest of a step is what the step is.
	States []string `json:"states,omitempty" doc:"The names of the values of a state, from 0 on, the worst last: read the max of a line, not its average."`
}

// The states of gpu.limit: what holds a GPU's clock under what it was asked for. That it rests, or
// that somebody set its clock, is no such thing.
const (
	LimitNone = iota
	LimitPower
	LimitHeat
	LimitHardware
)

// All is every metric, in the order the pages show their graphs.
var All = []Metric{
	{Key: "cpu.busy", Unit: "percent", Group: "cpu"},
	{Key: "cpu.iowait", Unit: "percent", Group: "cpu"},
	{Key: "load.1m", Group: "load"},
	// How much of the time something waited for a processor, for memory or for a disk.
	{Key: "pressure.cpu", Unit: "percent", Group: "pressure"},
	{Key: "pressure.memory", Unit: "percent", Group: "pressure"},
	{Key: "pressure.io", Unit: "percent", Group: "pressure"},
	// How often a processor was slowed down for its heat.
	{Key: "cpu.throttled", Group: "cpu_throttle", PerPart: true, Counted: true},
	{Key: "memory.used", Unit: "percent", Group: "memory"},
	{Key: "memory.swap", Unit: "percent", Group: "memory"},
	// Errors of the memory, by module, and the processes killed because it was all taken.
	{Key: "memory.corrected", Group: "memory_errors", PerPart: true, Counted: true},
	{Key: "memory.uncorrected", Group: "memory_errors", PerPart: true, Counted: true},
	{Key: "memory.oom", Group: "oom", Counted: true},
	{Key: "filesystem.used", Unit: "percent", Group: "filesystem", PerPart: true},
	{Key: "net.rx", Unit: "bytes_per_sec", Group: "network", PerPart: true},
	{Key: "net.tx", Unit: "bytes_per_sec", Group: "network", PerPart: true},
	// Errors and dropped packets of a port, both ways together.
	{Key: "net.errors", Group: "port_errors", PerPart: true, Counted: true},
	{Key: "net.drops", Group: "port_errors", PerPart: true, Counted: true},
	{Key: "disk.read", Unit: "bytes_per_sec", Group: "disk", PerPart: true},
	{Key: "disk.write", Unit: "bytes_per_sec", Group: "disk", PerPart: true},
	// Errors on the way to a PCI device, of either kind.
	{Key: "pci.errors", Group: "pci_errors", PerPart: true, Counted: true},
	{Key: "gpu.busy", Unit: "percent", Group: "gpu", PerPart: true},
	{Key: "gpu.memory", Unit: "percent", Group: "gpu_memory", PerPart: true},
	{Key: "gpu.temp", Unit: "celsius", Group: "gpu_temp", PerPart: true},
	{Key: "gpu.power", Unit: "watts", Group: "gpu_power", PerPart: true},
	{Key: "gpu.clock", Unit: "mhz", Group: "gpu_clock", PerPart: true},
	{Key: "gpu.limit", Group: "gpu_limit", PerPart: true, States: []string{"none", "power", "heat", "hardware"}},
	{Key: "power.draw", Unit: "watts", Group: "power"},
	// What each outlet of a PDU gives, where the PDU measures them one by one.
	{Key: "outlet.power", Unit: "watts", Group: "outlet", PerPart: true},
	// What each phase and breaker of a PDU carries of what it may, and in amps where that is not known.
	{Key: "pdu.load", Unit: "percent", Group: "bank", PerPart: true},
	{Key: "pdu.current", Unit: "amps", Group: "bank", PerPart: true},
	{Key: "temp.inlet", Unit: "celsius", Group: "temperature"},
	{Key: "temp.cpu", Unit: "celsius", Group: "temperature"},
	{Key: "temp.sensor", Unit: "celsius", Group: "temperature", PerPart: true},
	// The relative humidity at the sensors of the room.
	{Key: "humidity", Unit: "percent", Group: "humidity", PerPart: true},
	{Key: "fan.speed", Unit: "", Group: "fan", PerPart: true},
	// A BMC that gives a fan's speed as a share of its most.
	{Key: "fan.duty", Unit: "percent", Group: "fan", PerPart: true},
	// A UPS: how full its battery is, how long that lasts, whether it runs on it, and what it gives.
	{Key: "ups.charge", Unit: "percent", Group: "battery"},
	{Key: "ups.runtime", Unit: "seconds", Group: "battery"},
	{Key: "ups.battery", Group: "battery", States: []string{"mains", "battery"}},
	{Key: "ups.load", Unit: "percent", Group: "ups"},
	{Key: "ups.output", Unit: "watts", Group: "ups"},
	{Key: "ups.input", Unit: "watts", Group: "ups"},
	// A cooling unit: the air it gives and takes back, that in front of the racks, its fans, and the
	// heat it takes away.
	{Key: "cooling.supply", Unit: "celsius", Group: "cooling"},
	{Key: "cooling.return", Unit: "celsius", Group: "cooling"},
	{Key: "cooling.inlet", Unit: "celsius", Group: "cooling"},
	{Key: "cooling.fan", Unit: "percent", Group: "cooling"},
	{Key: "cooling.output", Unit: "watts", Group: "cooling"},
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

// Most is the largest number that is taken for one, in readings and in facts alike. What stands for "no value" in some
// firmware is the largest that its type holds: added up it is more than a float has, which no JSON can say, and one device
// had the pages of everybody stay empty.
const Most = 1e20

// Is says whether a number is one: neither past Most nor none at all.
func Is(v float64) bool { return math.Abs(v) <= Most }

// maxReadings is the most numbers of one run that are kept: the traffic of a switch of a thousand
// ports, at two a port.
const maxReadings = 2000

// From reads the numbers out of a run's facts.
func From(facts map[string]any) []Reading {
	var out []Reading
	add := func(metric, label string, v float64) {
		if !Is(v) || len(out) >= maxReadings {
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
	one("pressure.cpu", "pressure.cpu_percent")
	one("pressure.memory", "pressure.memory_percent")
	one("pressure.io", "pressure.io_percent")
	// Counts take room only where there were some, as those of the ports do.
	some := func(metric, label string, v any) {
		if n, _ := number(v); n > 0 {
			add(metric, label, n)
		}
	}
	for _, p := range rows(facts["cpu.throttling"]) {
		some("cpu.throttled", text(p["package"]), p["new_times"])
	}
	for _, m := range rows(facts["memory.errors"]) {
		some("memory.corrected", text(m["module"]), m["new_corrected"])
		some("memory.uncorrected", text(m["module"]), m["new_uncorrected"])
	}
	some("memory.oom", "", facts["memory.new_oom_kills"])
	for _, p := range rows(facts["pci.errors"]) {
		corrected, _ := number(p["new_corrected"])
		others, _ := number(p["new_uncorrected"])
		some("pci.errors", text(p["slot"]), corrected+others)
	}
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
		// A card that does not tell its clock has 0 there, and nothing holds it back or lets it go.
		if v, _ := number(g["clock_mhz"]); v > 0 {
			add("gpu.clock", label, v)
			add("gpu.limit", label, limitOf(words(g["limited_by"])))
		}
	}
	one("power.draw", "bmc.power_watts")
	// What the machine says of itself: the store leaves it out for one whose BMC says it.
	one("power.draw", "system.power_watts")
	one("power.draw", "pdu.power_watts")
	for _, o := range rows(facts["pdu.outlets"]) {
		if w, ok := number(o["power_watts"]); ok {
			add("outlet.power", text(o["outlet"]), w)
		}
	}
	for _, l := range rows(facts["pdu.loads"]) {
		if p, ok := number(l["load_percent"]); ok {
			add("pdu.load", text(l["name"]), p)
		} else if a, ok := number(l["current_amps"]); ok {
			add("pdu.current", text(l["name"]), a)
		}
	}
	one("temp.inlet", "bmc.inlet_temp_c")
	one("temp.cpu", "cpu.temperature_c")
	one("ups.charge", "ups.charge_pct")
	one("ups.runtime", "ups.runtime_seconds")
	if on, ok := facts["ups.on_battery"].(bool); ok {
		v := 0.0
		if on {
			v = 1
		}
		add("ups.battery", "", v)
	}
	one("ups.load", "ups.load_pct")
	one("ups.output", "ups.output_watts")
	one("ups.input", "ups.input_watts")
	one("cooling.supply", "cooling.supply_c")
	one("cooling.return", "cooling.return_c")
	one("cooling.inlet", "cooling.inlet_c")
	one("cooling.fan", "cooling.fan_pct")
	one("cooling.output", "cooling.output_watts")
	for _, s := range rows(facts["env.sensors"]) {
		if v, ok := number(s["value"]); ok {
			switch text(s["kind"]) {
			case "temperature":
				add("temp.sensor", text(s["name"]), v)
			case "humidity":
				add("humidity", text(s["name"]), v)
			}
		}
	}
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
		// Only where there were some: a port without an error takes no room for saying so.
		if n, _ := number(p["new_errors"]); n > 0 {
			add("net.errors", text(p["name"]), n)
		}
		if n, _ := number(p["new_dropped"]); n > 0 {
			add("net.drops", text(p["name"]), n)
		}
	}
	return out
}

// limitOf is the state of gpu.limit of the reasons a GPU gives, the worst of them.
func limitOf(by []string) float64 {
	worst := LimitNone
	for _, w := range by {
		switch w {
		case "power":
			worst = max(worst, LimitPower)
		case "heat":
			worst = max(worst, LimitHeat)
		case "hardware":
			worst = max(worst, LimitHardware)
		}
	}
	return float64(worst)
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

// words are the words of a list in a row, before it is stored and after.
func words(v any) (out []string) {
	list, _ := v.([]any)
	for _, x := range list {
		out = append(out, text(x))
	}
	return out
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

// EachValue reads what Pack wrote. A row that was cut short gives what it has, and one of an older release may have a number
// that is none.
func EachValue(b []byte, f func(id uint64, v float32)) {
	for len(b) > 0 {
		id, n := binary.Uvarint(b)
		if n <= 0 || len(b) < n+4 {
			return
		}
		if v := math.Float32frombits(binary.LittleEndian.Uint32(b[n:])); Is(float64(v)) {
			f(id, v)
		}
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
		// Their sum may be more than one of them.
		if s := (Span{uint32(count), at(0), at(1), at(2)}); Is(float64(s.Min)) && Is(float64(s.Max)) && !math.IsNaN(float64(s.Sum)) && !math.IsInf(float64(s.Sum), 0) {
			f(id, s)
		}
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
