package collect

import (
	"maps"
	"math"
	"sort"
)

// Counters are what the kernel has counted since it started: processor time, bytes through each
// network port and each disk. Two readings of them make a rate.
type Counters struct {
	// Uptime is the kernel's own clock in seconds, for the time between two readings: the
	// server's clock and the machine's need not agree.
	Uptime float64
	// CPU is the processors' time by what it went to, in ticks over all of them.
	CPU CPUTicks
	// Net and Disk are by the name of the port and the disk; nil where they were not read. A
	// switch has no disks to tell of.
	Net  map[string]NetCount
	Disk map[string]DiskCount
	// Stall is the time in microseconds in which at least one process waited for a processor, for memory or
	// for a disk, by which of the three; nil on a kernel that does not count it.
	Stall map[string]float64
	// OOM is how many processes the kernel killed because the memory was all taken; nil where it was not read.
	OOM *float64
	// Memory are the errors of each memory module, PCI those on the way to each PCI device and Throttle how
	// often each processor was slowed down for its heat. They are nil on a machine without such counters.
	Memory   map[string]MemoryCount
	PCI      map[string]PCICount
	Throttle map[string]float64
}

// MemoryCount is what a memory controller counted of one module: errors that were corrected, and errors that
// were not and took what was in that memory with them.
type MemoryCount struct{ Corrected, Uncorrected float64 }

// PCICount is what the kernel counted of one PCI device: errors the link corrected by itself, those that lost
// one request, and those after which the link says nothing that can be trusted.
type PCICount struct{ Corrected, NonFatal, Fatal float64 }

// CPUTicks is the first line of /proc/stat, added up into what the pages tell apart.
type CPUTicks struct {
	Total, Idle, IOWait float64
}

// NetCount is what went through one network port.
type NetCount struct {
	RxBytes, TxBytes, RxErrors, TxErrors, RxDropped, TxDropped float64
}

// DiskCount is what went through one disk; BusyMS is the time it had something to do.
type DiskCount struct {
	ReadBytes, WriteBytes, BusyMS float64
}

// atStart are the counters as they were when the machine started: all of the same names, and none counted.
func (c *Counters) atStart() *Counters {
	z := &Counters{Net: map[string]NetCount{}, Disk: map[string]DiskCount{}, Stall: map[string]float64{}, OOM: new(float64), Memory: c.Memory, PCI: c.PCI, Throttle: c.Throttle}
	for k := range c.Net {
		z.Net[k] = NetCount{}
	}
	for k := range c.Disk {
		z.Disk[k] = DiskCount{}
	}
	for k := range c.Stall {
		z.Stall[k] = 0
	}
	return z
}

// RateKeys are the facts Rates gives.
var RateKeys = []string{"cpu.busy_percent", "cpu.iowait_percent", "net.traffic", "storage.io", "pressure.cpu_percent", "pressure.memory_percent", "pressure.io_percent", "memory.new_oom_kills"}

// CountKeys are the facts Counts gives: what the hardware counted itself, with how many there were since the
// reading before.
var CountKeys = []string{"memory.errors", "pci.errors", "cpu.throttling"}

// Rates works out how busy a machine was between two readings of its counters. It gives nothing
// when the second is not later than the first: the machine started again between them, and its
// counters with it.
func Rates(a, b *Counters) map[string]any {
	if a == nil || b == nil || b.Uptime <= a.Uptime {
		return nil
	}
	secs := b.Uptime - a.Uptime
	out := map[string]any{}
	if total := b.CPU.Total - a.CPU.Total; total > 0 {
		idle, wait := b.CPU.Idle-a.CPU.Idle, b.CPU.IOWait-a.CPU.IOWait
		// The kernel takes idle and iowait back by a tick now and then.
		out["cpu.busy_percent"] = round1(clamp(100*(total-idle-wait)/total, 0, 100))
		out["cpu.iowait_percent"] = round1(clamp(100*wait/total, 0, 100))
	}
	// A counter that went back is a port or disk that was taken out and put in again: it
	// counts from zero, and says nothing of the time between, not even that nothing went through.
	per := func(x, y float64) float64 { return math.Round((y - x) / secs) }
	net := []any{}
	for _, name := range keysOf(b.Net) {
		y := b.Net[name]
		x, ok := a.Net[name]
		if !ok || y.RxBytes < x.RxBytes || y.TxBytes < x.TxBytes {
			continue
		}
		net = append(net, map[string]any{
			"name": name, "rx_bytes_per_sec": per(x.RxBytes, y.RxBytes), "tx_bytes_per_sec": per(x.TxBytes, y.TxBytes),
			"rx_errors": int64(y.RxErrors), "tx_errors": int64(y.TxErrors), "rx_dropped": int64(y.RxDropped), "tx_dropped": int64(y.TxDropped),
			"new_errors": since(x.RxErrors, y.RxErrors) + since(x.TxErrors, y.TxErrors), "new_dropped": since(x.RxDropped, y.RxDropped) + since(x.TxDropped, y.TxDropped),
		})
	}
	if b.Net != nil {
		out["net.traffic"] = net
	}
	disk := []any{}
	for _, name := range keysOf(b.Disk) {
		y := b.Disk[name]
		x, ok := a.Disk[name]
		if !ok || y.ReadBytes < x.ReadBytes || y.WriteBytes < x.WriteBytes {
			continue
		}
		busy := 0.0
		if y.BusyMS > x.BusyMS {
			busy = round1(clamp((y.BusyMS-x.BusyMS)/(secs*10), 0, 100))
		}
		disk = append(disk, map[string]any{
			"name": name, "read_bytes_per_sec": per(x.ReadBytes, y.ReadBytes), "write_bytes_per_sec": per(x.WriteBytes, y.WriteBytes), "busy_percent": busy,
		})
	}
	if b.Disk != nil {
		out["storage.io"] = disk
	}
	for _, what := range keysOf(b.Stall) {
		if x, ok := a.Stall[what]; ok && b.Stall[what] >= x {
			out["pressure."+what+"_percent"] = round1(clamp(100*(b.Stall[what]-x)/(secs*1e6), 0, 100))
		}
	}
	if a.OOM != nil && b.OOM != nil {
		out["memory.new_oom_kills"] = since(*a.OOM, *b.OOM)
	}
	maps.Copy(out, Counts(a, b))
	return out
}

// Counts are the tables of what the hardware counted by the reading b, each row with how many there were since
// the reading a. A part that a did not have, or that began to count again, has none new: when they came is not
// known.
func Counts(a, b *Counters) map[string]any {
	out := map[string]any{}
	if b.Memory != nil {
		rows := []any{}
		for _, name := range keysOf(b.Memory) {
			y := b.Memory[name]
			x, ok := a.Memory[name]
			if !ok {
				x = y
			}
			rows = append(rows, map[string]any{"module": name, "corrected": int64(y.Corrected), "uncorrected": int64(y.Uncorrected),
				"new_corrected": since(x.Corrected, y.Corrected), "new_uncorrected": since(x.Uncorrected, y.Uncorrected)})
		}
		out["memory.errors"] = rows
	}
	if b.PCI != nil {
		rows := []any{}
		for _, slot := range keysOf(b.PCI) {
			y := b.PCI[slot]
			// Only devices that had an error are read: one that was not there had none.
			x := a.PCI[slot]
			if a.PCI == nil {
				x = y
			}
			rows = append(rows, map[string]any{"slot": slot, "corrected": int64(y.Corrected), "nonfatal": int64(y.NonFatal), "fatal": int64(y.Fatal),
				"new_corrected": since(x.Corrected, y.Corrected), "new_uncorrected": since(x.NonFatal, y.NonFatal) + since(x.Fatal, y.Fatal)})
		}
		out["pci.errors"] = rows
	}
	if b.Throttle != nil {
		rows := []any{}
		for _, name := range keysOf(b.Throttle) {
			y := b.Throttle[name]
			x, ok := a.Throttle[name]
			if !ok {
				x = y
			}
			rows = append(rows, map[string]any{"package": name, "times": int64(y), "new_times": since(x, y)})
		}
		out["cpu.throttling"] = rows
	}
	return out
}

// since is how many a counter counted from one reading to the next: none when it went back, as one
// that began again does.
func since(x, y float64) int64 { return int64(max(0, y-x)) }

func clamp(v, lo, hi float64) float64 { return min(max(v, lo), hi) }

// round1 keeps one decimal: more is noise in a share of a busy machine.
func round1(v float64) float64 { return math.Round(v*10) / 10 }

// keysOf is a map's names in order, so that the same machine gives the same table twice.
func keysOf[T any](m map[string]T) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
