package example

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
)

// What the machines of the example have written in their logs, and what their hardware counted.

// The machines whose logs tell of a fault: a memory module that needs correcting more and more, and a disk whose
// link came up with half of its lanes.
const (
	badModule   = "cn036"
	badModuleAt = "CPU2_DIMM_B1"
	narrowDisk  = "cn011"
)

// today is the last time the clock was at an hour of the day: an entry of the example has the same time however
// often it is read, and is never more than a day old.
func today(at time.Time, hour, minute int) time.Time {
	t := at.UTC().Truncate(24 * time.Hour).Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
	if t.After(at) {
		t = t.Add(-24 * time.Hour)
	}
	return t
}

// bmcLog is the event log of a machine's BMC, the newest entry first.
func (m machine) bmcLog(at time.Time) []bmc.Event {
	var log []bmc.Event
	add := func(id string, t time.Time, severity, message, sensor string) {
		log = append(log, bmc.Event{ID: id, Time: t.UTC(), Severity: severity, Message: message, Sensor: sensor})
	}
	// days is so many days before the last time it was that hour.
	days := func(n, hour, minute int) time.Time {
		return today(at, hour, minute).Add(-time.Duration(n) * 24 * time.Hour)
	}
	switch m.name {
	case deadPSU:
		add("14", days(0, 3, 12), "critical", "Power supply redundancy is lost.", "PS Redundancy")
		add("13", days(0, 3, 12), "critical", "Power supply 2 failed.", "PS2 Status")
		add("12", days(6, 9, 40), "warning", "The power input for power supply 2 is outside of its range.", "PS2 Status")
	case dyingDisk:
		add("19", days(1, 14, 5), "critical", "Fault detected on drive 1 in disk drive bay 1.", "Drive 1")
	case failedRAID:
		add("16", days(0, 5, 47), "critical", "Fault detected on drive 3 in disk drive bay 1.", "Drive 3")
	case recordedBad:
		add("23", days(2, 11, 20), "critical", "CPU 1 has an internal error (IERR).", "CPU1 Status")
	case warmInlet:
		add("9", days(0, 13, 25), "warning", "The system board Inlet temperature is greater than the upper warning threshold.", "Inlet Temp")
	case badModule:
		add("33", days(0, 6, 58), "warning", "Correctable memory error rate exceeded for DIMM_B1.", "DIMM B1")
		add("32", days(2, 22, 31), "info", "Correctable memory error logged for DIMM_B1.", "DIMM B1")
		add("31", days(9, 4, 2), "info", "Correctable memory error logged for DIMM_B1.", "DIMM B1")
	case lostGPU:
		add("41", days(0, 2, 36), "critical", "A bus fatal error was detected on a component at bus 145 device 0 function 0.", "PCIe Slot 6")
	}
	started := m.booted(at)
	add("2", started, "info", "The system started.", "")
	add("1", started.Add(-9*time.Minute), "info", "The system was turned on.", "")
	return log
}

// kernelLog are the errors a machine's kernel wrote, the newest first.
func (m machine) kernelLog(at time.Time) []any {
	out := []any{}
	add := func(t time.Time, message string) {
		s := t.UTC().Format("2006-01-02T15:04:05-0700")
		out = append(out, row{"entry": s + " " + message, "time": s, "message": message})
	}
	switch m.name {
	case dyingDisk:
		// It fails to read the same place each hour.
		for h := range 3 {
			add(at.Truncate(time.Hour).Add(-time.Duration(h)*time.Hour), "critical medium error, dev nvme1n1, sector 1893044224 op 0x0:(READ)")
		}
	case lostGPU:
		add(today(at, 2, 36), "NVRM: Xid (PCI:0000:91:00): 79, GPU has fallen off the bus.")
	case badModule:
		add(today(at, 6, 57), "EDAC MC1: 1 CE memory read error on "+badModuleAt+" (channel:1 slot:0 page:0x5f3a2 offset:0x40)")
	}
	return out
}

// counted are what the hardware counted itself, how long things waited, and what is known of the BMC from inside.
func (m machine) counted(f map[string]any, at time.Time) {
	busy := m.busy(at)
	// The nearer the processors are to all of their time, the more wait for one.
	f["pressure.cpu_percent"] = round(100*math.Pow(busy, 5)*(0.5+0.5*wander(m.seed, ofWait+10, at, 7*time.Minute)), 1)
	stall := 3.2 * wander(m.seed, ofWait+20, at, 9*time.Minute) * busy
	if m.name == dyingDisk {
		stall += 11
	}
	f["pressure.io_percent"] = round(stall, 1)
	f["pressure.memory_percent"] = round(0.4*wander(m.seed, ofWait+30, at, 13*time.Minute)*busy, 1)
	f["memory.new_oom_kills"] = int64(0)
	f["system.stuck"] = []any{}
	f["storage.hung_mounts"] = []any{}
	hours := int64(at.Sub(m.booted(at)).Hours())
	var modules []any
	for i := range 4 {
		name := fmt.Sprintf("CPU%d_DIMM_%c1", i/2+1, 'A'+i%2)
		all, fresh := int64(0), int64(0)
		if m.name == badModule && name == badModuleAt {
			fresh = int64(18 * math.Pow(wander(m.seed, ofMemory+40, at, 90*time.Minute), 3))
			all = 41*hours + fresh
		}
		modules = append(modules, row{"module": name, "corrected": all, "uncorrected": int64(0), "new_corrected": fresh, "new_uncorrected": int64(0)})
	}
	f["memory.errors"] = modules
	hot := int64(0)
	if m.name == warmInlet && busy > 0.6 {
		hot = int64(6 * wander(m.seed, ofFan+80, at, 40*time.Minute))
	}
	f["cpu.throttling"] = []any{row{"package": "0", "times": hot + hours/9, "new_times": hot}, row{"package": "1", "times": hours / 11, "new_times": int64(0)}}
	f["pci.errors"] = []any{}
	if m.name == badCable {
		f["pci.errors"] = []any{row{"slot": "0000:31:00.0", "corrected": 3 * hours, "nonfatal": int64(0), "fatal": int64(0), "new_corrected": int64(2 * wander(m.seed, ofNet+90, at, 2*time.Hour)), "new_uncorrected": int64(0)}}
	}
}

// links are the links of a machine's PCI devices.
func (m machine) links(f map[string]any) {
	out := []any{}
	pci, _ := f["pci.devices"].([]any)
	for _, d := range pci {
		p := d.(row)
		class, _ := p["class_id"].(string)
		width, speed := 0, "32 GT/s"
		switch {
		case class == "0108":
			width = 4
		case class == "0200" || class == "0207":
			width, speed = 16, "16 GT/s"
		case class == "0302":
			width = 16
		default:
			continue
		}
		now := width
		if m.name == narrowDisk && class == "0108" {
			now = 2
		}
		out = append(out, row{"slot": p["slot"], "width": now, "width_max": width, "speed": speed, "speed_max": speed})
	}
	f["pci.links"] = out
}

// modules are the memory modules and the GPUs as the BMC lists them.
func (m machine) modules(f map[string]any) {
	filled := 16
	if m.kind == "storage" {
		filled = 8
	}
	each := m.memory / int64(filled)
	var dimms []any
	for i := range filled {
		name := "DIMM " + string(rune('A'+i/8)) + strconv.Itoa(i%8+1)
		health := "ok"
		if m.name == badModule && name == "DIMM B1" {
			health = "warning"
		}
		dimms = append(dimms, row{"name": name, "size_bytes": each, "type": "DDR5", "manufacturer": "Example Memory", "part_number": "EM5-" + strconv.Itoa(int(each/gib)) + "G", "serial": m.serial("EM", int64(i)), "health": health, "state": "enabled"})
	}
	f["bmc.dimms"] = dimms
	if m.gpus == 0 {
		return
	}
	var gpus []any
	for i := range m.gpus {
		health := "ok"
		if m.name == lostGPU && i == 5 {
			health = "critical"
		}
		gpus = append(gpus, row{"name": "GPU_SXM_" + strconv.Itoa(i+1), "model": "EX-G80 80GB", "manufacturer": "Example", "serial": m.serial("EG", int64(i)), "health": health, "state": "enabled"})
	}
	f["bmc.gpus"] = gpus
}

// firmware is the version of a BMC's own firmware and of the machine's: most have the newest, and some were passed over.
func (m machine) firmware() (own, bios string) {
	own, bios = "1.21.4", "2.4.1"
	switch r := unit(m.seed, ofSerial, 900); {
	case r > 0.9:
		own, bios = "1.17.0", "2.2.0"
	case r > 0.72:
		own = "1.20.1"
	}
	return own, bios
}

// logOf hands on a BMC's log as a read of it does.
func (m machine) logOf(at time.Time) []collect.Event { return bmc.Handed(m.bmcLog(at), 0) }
