package example

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// How the machines are doing: the facts that move, by the same keys and in the same form as a
// real run gives them.

type row = map[string]any

// busy is the share of its processors a machine uses, from 0 to 1.
func (m machine) busy(at time.Time) float64 {
	jitter := 0.06 * (wander(m.seed, ofBusy, at, 11*time.Minute) - 0.5)
	switch m.kind {
	case "switch":
		return clamp(0.08+jitter/2, 0.01, 1)
	case "storage":
		// The whole cluster reads and writes: more by day.
		return clamp(0.26+0.12*day(at)+0.2*(wander(m.seed, ofJobs, at, 50*time.Minute)-0.5)+jitter, 0.02, 1)
	case "gpu":
		// The GPUs do the work; the processors feed them.
		return clamp(0.34*m.work(at)+jitter, 0.01, 1)
	}
	return clamp(m.work(at)+jitter, 0.01, 0.995)
}

// gpuBusy is how busy one GPU is, from 0 to 1. Some jobs leave a few of them alone.
func (m machine) gpuBusy(i int, at time.Time) float64 {
	w := m.work(at)
	job := (at.Unix() + int64(unit(m.seed, ofJobs, -1)*jobLength.Seconds())) / int64(jobLength.Seconds())
	if w < 0.1 || (unit(m.seed, ofGPU, job) > 0.75 && i >= m.gpus/2 && m.name != hotGPU) {
		return 0
	}
	return clamp(0.86+0.14*wander(m.seed, ofGPU+int64(100+i), at, 7*time.Minute), 0, 1)
}

// inlet is the air going in, in degrees: warmer by day and higher up in a rack.
func (m machine) inlet(at time.Time) float64 {
	v := 21.4 + 1.1*day(at) + 2.4*unit(m.seed, ofInlet, 0) + 0.9*(wander(m.seed, ofInlet, at, 35*time.Minute)-0.5)
	if m.name == warmInlet {
		v += 12.4
	}
	return v
}

// moved is what goes in and out of a machine's network port, in bytes a second.
func (m machine) moved(at time.Time) (rx, tx float64) {
	in, out := wander(m.seed, ofNet, at, 13*time.Minute), wander(m.seed, ofNet+50, at, 17*time.Minute)
	w := m.work(at)
	switch m.kind {
	case "storage":
		w = 0.4 + 0.3*day(at)
		return 2.2e9 * w * (0.4 + in), 2.9e9 * w * (0.4 + out)
	case "gpu":
		return 18e3 + 1.6e9*w*w*(0.3+in), 12e3 + 0.5e9*w*w*(0.3+out)
	}
	return 15e3 + 310e6*w*w*(0.2+in), 11e3 + 190e6*w*w*(0.2+out)
}

// uplinks are a leaf switch's ports to the spines.
func uplink(port string) bool { return port == "Ethernet49" || port == "Ethernet50" }

// portMoved is what goes in and out of a switch's port: what the machine at the other end sends
// comes in.
func (w *World) portMoved(m machine, port string, at time.Time) (rx, tx float64) {
	if n := len(w.behind[port]); m.name == managementSwitch && n > 0 {
		return w.bmcTalk(m, port, n, at)
	}
	peer, ok := w.peers[m.name][port]
	if !ok {
		return 0, 0
	}
	if peer.port == bmcPort {
		return w.bmcTalk(m, port, 1, at)
	}
	if uplink(port) {
		// Half of what the leaf's own machines move goes by each spine.
		for p, e := range w.peers[m.name] {
			if !uplink(p) {
				in, out := w.kinds[e.device].moved(at)
				rx, tx = rx+in/2, tx+out/2
			}
		}
		return rx, tx
	}
	other := w.kinds[peer.device]
	if other.kind == "switch" {
		// A spine's port is the far end of a leaf's uplink.
		in, out := w.portMoved(other, peer.port, at)
		return out, in
	}
	in, out := other.moved(at)
	return out, in
}

// bmcTalk is what the BMCs at a port of the management switch say and are asked: very little.
func (w *World) bmcTalk(m machine, port string, n int, at time.Time) (rx, tx float64) {
	of := ofNet + int64(len(port)*100) + int64(port[len(port)-1])
	return float64(n) * (3100 + 2600*wander(m.seed, of, at, 5*time.Minute)), float64(n) * (900 + 700*wander(m.seed, of+1000, at, 5*time.Minute))
}

// portsOf are the machine's ports with a cable, in order.
func (w *World) portsOf(m machine) []string {
	var out []string
	for p := range w.peers[m.name] {
		out = append(out, p)
	}
	if m.name == managementSwitch {
		for p := range w.behind {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		// Ethernet2 comes before Ethernet10.
		if len(a) != len(b) {
			return len(a) - len(b)
		}
		return strings.Compare(a, b)
	})
	return out
}

// down tells whether a port has lost its link: the broken one, and its other end.
func (w *World) down(m machine, port string) bool {
	return m.name == deadPort || w.peers[m.name][port].device == deadPort
}

// booted is when a machine was last started: weeks ago, another day for each.
func (m machine) booted(at time.Time) time.Time {
	if !m.started.IsZero() {
		return m.started
	}
	// Each is started anew every hundred days or so, for its updates, and stays up in between: the start does not move
	// with the day somebody looks.
	every := int64(80*86400 + 60*86400*unit(m.seed, ofClock, 1))
	shift := int64(unit(m.seed, ofClock, 2) * float64(every))
	return time.Unix((at.Unix()-shift)/every*every+shift, 0)
}

// disk is a disk as the system names it.
type disk struct {
	name  string
	size  int64
	flash bool
}

func (m machine) disks() []disk {
	const tb = 1_000_000_000_000
	out := []disk{{"nvme0n1", 1_920_383_410_176, true}}
	switch m.kind {
	case "storage":
		out = append(out, disk{"nvme1n1", 1_920_383_410_176, true})
		for i := range m.drives {
			out = append(out, disk{"sd" + string(rune('a'+i)), 20 * tb, false})
		}
	case "gpu":
		for i := 1; i < m.drives; i++ {
			out = append(out, disk{fmt.Sprintf("nvme%dn1", i), 7_681_501_126_656, true})
		}
	case "compute":
		if m.raided() {
			// What its controller makes of four disks.
			return append(out, disk{"sda", 3 * 1_919_816_826_880, true})
		}
		out = append(out, disk{"nvme1n1", 3_840_755_982_336, true})
	}
	return out
}

// mount is a filesystem: its size, and the share of it taken.
type mount struct {
	path, source, kind string
	size               int64
	used               float64
}

func (m machine) mounts(at time.Time) []mount {
	out := []mount{
		{"/", "/dev/nvme0n1p2", "ext4", 1_887_000_000_000, 0.09 + 0.22*unit(m.seed, ofDisk, 1)},
		{"/boot/efi", "/dev/nvme0n1p1", "vfat", 1_072_000_000, 0.006},
	}
	switch m.kind {
	case "switch":
		return []mount{{"/", "/dev/sda1", "ext4", 110_000_000_000, 0.18 + 0.1*unit(m.seed, ofDisk, 1)}}
	case "storage":
		pool := 0.58 + 0.22*unit(m.seed, ofDisk, 2) + 0.004*day(at)
		if m.name == fillingDisk {
			// Half a percent a day, until somebody makes room after eight weeks.
			const span = 56 * 86400
			pool = 0.6 + 0.28*float64(at.Unix()%span)/span + 0.002*day(at)
		}
		out = append(out, mount{"/var/lib/pool", "/dev/mapper/meta-state", "ext4", 1_610_000_000_000, 0.07 + 0.05*unit(m.seed, ofDisk, 3)},
			mount{"/srv/pool", "/dev/md0", "xfs", 390_000_000_000_000, pool})
	default:
		// Scratch fills as jobs write to it and is emptied when one ends.
		used := 0.2 + 0.45*unit(m.seed, ofDisk, 2) + 0.08*wander(m.seed, ofDisk, at, 4*time.Hour)
		if m.name == fullDisk {
			used = 0.925 + 0.02*wander(m.seed, ofDisk, at, 9*time.Hour)
		}
		source, size := "/dev/nvme1n1", int64(3_838_000_000_000)
		switch {
		case m.raided():
			source, size = "/dev/sda", 5_756_000_000_000
		case m.kind == "gpu":
			// As big as the disk under it: a GPU machine's data disks are 7.68 TB.
			size = 7_675_000_000_000
		}
		out = append(out, mount{"/scratch", source, "xfs", size, used})
	}
	return out
}

// gpuID is a GPU's name for itself.
func (m machine) gpuID(i int) string {
	x, y := mix(m.seed, ofSerial, int64(i)), mix(m.seed, ofSerial, int64(i+1000))
	return fmt.Sprintf("GPU-%08x-%04x-%04x-%04x-%012x", x>>32, (x>>16)&0xffff, x&0xffff, y>>48, y&0xffffffffffff)
}

const gpuMemory = 80 * gib

// seenGPUs are the GPUs the driver lists: one has dropped off the bus of a machine.
func (m machine) seenGPUs() []int {
	var out []int
	for i := range m.gpus {
		if m.name == lostGPU && i == 5 {
			continue
		}
		out = append(out, i)
	}
	return out
}

func (m machine) gpuTemp(i int, at time.Time) float64 {
	t := m.inlet(at) + 9 + 34*m.gpuBusy(i, at) + 5*unit(m.seed, ofGPUTemp, int64(i)) + 3*wander(m.seed, ofGPUTemp+int64(100+i), at, 9*time.Minute)
	if m.name == hotGPU && i == 6 {
		// Its fan or its paste: hotter than the others at the same work (gpuBusy keeps it busy).
		t = 86.4 + 2*wander(m.seed, ofGPUTemp, at, 12*time.Minute)
	}
	return math.Round(t)
}

func (m machine) gpuWatts(i int, at time.Time) float64 {
	b := m.gpuBusy(i, at)
	return round(68+(560+60*unit(m.seed, ofGPU, int64(i)))*b, 1)
}

// What a GPU of the example may draw, and the clocks its processors run at: the highest, that at its
// power limit, and that of a card with nothing to do.
const gpuLimit, gpuClockMax, gpuClockBusy, gpuClockRest = 700.0, 1980.0, 1755.0, 345.0

// gpuLimited is what holds a GPU's clock down: the hot one its heat, and one near its power limit
// that.
func (m machine) gpuLimited(i int, at time.Time) []any {
	switch {
	case m.name == hotGPU && i == 6:
		return []any{"heat"}
	case m.gpuWatts(i, at) > 0.93*gpuLimit:
		return []any{"power"}
	}
	return []any{}
}

// gpuClock is the clock of a GPU's processors, in megahertz.
func (m machine) gpuClock(i int, at time.Time) int64 {
	if m.gpuBusy(i, at) == 0 {
		return gpuClockRest
	}
	c := gpuClockBusy + 180*wander(m.seed, ofGPU+int64(500+i), at, 14*time.Minute)
	for _, why := range m.gpuLimited(i, at) {
		if why == "heat" {
			// So hot that it runs at two thirds.
			c *= 0.66
		} else {
			c -= 120
		}
	}
	// In steps of 15, as the clocks of a card go.
	return int64(c/15) * 15
}

// badCableRate is about how many errors the port with the bad cable counts in five minutes, while it
// does.
const badCableRate = 60.0

// portErrors is how many errors a port has counted since the machine started, and how many of them in
// the five minutes before at.
func (m machine) portErrors(port string, at time.Time) (all, fresh int64) {
	if m.name != badCable || port != "eth0" {
		return 0, 0
	}
	in := func(at time.Time) int64 {
		// Errors come while somebody works at the cables, or the cable moves in the air: not all day.
		w := wander(m.seed, ofNet+80, at, 5*time.Hour)
		if w < 0.72 {
			return 0
		}
		return int64(badCableRate * (w - 0.72) / 0.28 * (0.5 + unit(m.seed, ofNet+81, at.Unix()/300)))
	}
	fresh = in(at)
	// The count itself only has to grow with the time.
	return 9*int64(at.Sub(m.booted(at)).Hours()) + fresh, fresh
}

// sshState is how a machine is doing as its operating system says.
func (w *World) sshState(m machine, at time.Time) map[string]any {
	busy := m.busy(at)
	load := busy * float64(m.cores)
	used := 0.06 + 0.02*unit(m.seed, ofMemory, 0)
	switch m.kind {
	case "compute", "gpu":
		used += m.work(at) * (0.28 + 0.42*wander(m.seed, ofMemory, at, 2*time.Hour))
	case "storage":
		used += 0.4 + 0.1*wander(m.seed, ofMemory, at, 6*time.Hour)
	default:
		used += 0.12
	}
	offset := 0.0004 * (wander(m.seed, ofClock, at, time.Hour) - 0.5)
	if m.name == lateClock {
		offset = 3.2 + 0.1*wander(m.seed, ofClock, at, 5*time.Hour)
	}
	f := map[string]any{
		"uptime.seconds":         int64(at.Sub(m.booted(at)).Seconds()),
		"load.avg_1m":            round(load*(0.95+0.1*wander(m.seed, ofBusy+90, at, 6*time.Minute)), 2),
		"load.avg_5m":            round(load, 2),
		"load.avg_15m":           round(m.busy(at.Add(-8*time.Minute))*float64(m.cores), 2),
		"cpu.busy_percent":       round(100*busy, 1),
		"cpu.iowait_percent":     round(2.4*wander(m.seed, ofWait, at, 9*time.Minute)*busy, 1),
		"cpu.temperature_c":      round(m.cpuTemp(0, at), 0),
		"memory.total_bytes":     m.memory - m.memory/64,
		"memory.used_bytes":      int64(used * float64(m.memory)),
		"memory.swap_bytes":      int64(8 * gib),
		"memory.swap_used_bytes": int64(0),
		"time.synchronized":      m.name != lateClock,
		"time.offset_seconds":    round(offset, 6),
	}
	f["sessions.signed_in"] = m.sessions(at)
	if m.kind != "switch" {
		m.counted(f, at)
	}
	fs, net, io := []any{}, []any{}, []any{}
	for _, x := range m.mounts(at) {
		taken := int64(float64(x.size) * x.used)
		fs = append(fs, row{"mount": x.path, "source": x.source, "fstype": x.kind, "size_bytes": x.size, "used_bytes": taken, "available_bytes": x.size - taken})
	}
	f["storage.filesystems"] = fs
	line := func(name string, rx, tx float64) {
		// The errors of a bad cable are in no other port.
		all, fresh := m.portErrors(name, at)
		net = append(net, row{"name": name, "rx_bytes_per_sec": math.Round(rx), "tx_bytes_per_sec": math.Round(tx),
			"rx_errors": all, "tx_errors": 0, "rx_dropped": 0, "tx_dropped": 0, "new_errors": fresh, "new_dropped": 0})
	}
	if m.kind == "switch" {
		for _, p := range w.portsOf(m) {
			rx, tx := w.portMoved(m, p, at)
			if w.down(m, p) {
				rx, tx = 0, 0
			}
			line(p, rx, tx)
		}
	} else {
		rx, tx := m.moved(at)
		if m.name == deadPort {
			rx, tx = 0, 0
		}
		line("eth0", rx, tx)
		// The second port goes to the network of the BMCs and the installer: next to nothing.
		line("eth1", 2100+900*wander(m.seed, ofNet+60, at, 5*time.Minute), 1400+600*wander(m.seed, ofNet+61, at, 5*time.Minute))
	}
	f["net.traffic"] = net
	for i, d := range m.disks() {
		share := busy * (0.3 + wander(m.seed, ofDisk+int64(200+i), at, 8*time.Minute))
		read, write := 2e4+5e8*share, 4e4+3.2e8*share
		if !d.flash {
			read, write = 1e5+2.1e8*share, 1e5+1.4e8*share
		}
		pct := clamp(130*share, 0.1, 100)
		if i == 0 {
			// The disk with the system on it: logs, and little else, and as little of its time.
			read, write, pct = 4e3, 3e5+2e5*share, clamp(0.4+3*share, 0.1, 100)
		}
		io = append(io, row{"name": d.name, "read_bytes_per_sec": math.Round(read), "write_bytes_per_sec": math.Round(write), "busy_percent": round(pct, 1)})
	}
	f["storage.io"] = io
	if m.gpus > 0 {
		var g []any
		for _, i := range m.seenGPUs() {
			b := m.gpuBusy(i, at)
			mem := 0.006
			if b > 0 {
				mem = 0.62 + 0.3*unit(m.seed, ofGPU+7, int64(i)) + 0.05*wander(m.seed, ofGPU+int64(300+i), at, time.Hour)
			}
			width := 16
			if m.name == narrowGPU && i == 2 {
				width = 8
			}
			g = append(g, row{"index": i, "uuid": m.gpuID(i), "name": "EX-G80 80GB", "busy_percent": math.Round(100 * b),
				"memory_used_bytes": int64(mem * gpuMemory), "memory_total_bytes": int64(gpuMemory), "temperature_c": m.gpuTemp(i, at), "power_watts": m.gpuWatts(i, at),
				"pcie_gen": 5, "pcie_width": width, "pcie_width_max": 16, "ecc_errors": 0,
				"power_limit_watts": gpuLimit, "clock_mhz": m.gpuClock(i, at), "clock_max_mhz": int64(gpuClockMax), "limited_by": m.gpuLimited(i, at)})
		}
		f["gpu.state"] = g
	}
	return f
}

// sessions are who is signed in: on some of the machines that compute, somebody who looks after a
// job.
func (m machine) sessions(at time.Time) []any {
	out := []any{}
	if m.kind != "compute" && m.kind != "gpu" {
		return out
	}
	// Who it is changes by the half day.
	half := at.Truncate(12 * time.Hour)
	n := int(3.3*unit(m.seed, ofJobs, half.Unix())) - 1
	for i := range max(n, 0) {
		since := half.Add(-time.Duration(1+40*unit(m.seed, ofJobs, half.Unix()+int64(1+i))) * time.Hour)
		out = append(out, row{"session": strconv.Itoa(412 + 37*i), "user": "user" + strconv.Itoa(1+(i+int(m.seed%4))%5), "terminal": "pts/" + strconv.Itoa(i),
			"from": "203.0.113." + strconv.Itoa(20+int(m.seed%60)+i), "since": since.UTC().Format(time.RFC3339), "service": "sshd"})
	}
	return out
}

func (m machine) cpuTemp(socket int, at time.Time) float64 {
	return m.inlet(at) + 14 + 38*m.busy(at) + 4*unit(m.seed, ofFan, int64(40+socket)) + 2*wander(m.seed, ofFan+int64(60+socket), at, 8*time.Minute)
}

// watts is what the whole machine draws.
func (m machine) watts(at time.Time) float64 {
	if m.off() {
		return 0
	}
	w := m.idleWatts + (m.fullWatts-m.idleWatts)*m.busy(at) + 12*unit(m.seed, ofFan, 9)
	for i := range m.gpus {
		w += m.gpuWatts(i, at)
	}
	return math.Round(w)
}

// sensor is a row of the BMC's sensors.
func sensor(name, kind string, value any, unit string, limits ...any) row {
	r := row{"name": name, "kind": kind, "value": value, "unit": unit, "status": "ok",
		"lower_critical": nil, "lower_warning": nil, "upper_warning": nil, "upper_critical": nil}
	for i, k := range []string{"lower_critical", "lower_warning", "upper_warning", "upper_critical"} {
		if i < len(limits) {
			r[k] = limits[i]
		}
	}
	return r
}

// bmcState is how a machine is doing as its BMC says. A BMC answers with its machine off.
func (w *World) bmcState(m machine, at time.Time) map[string]any {
	off := m.off()
	state, total := "on", m.watts(at)
	if off {
		// What the BMC itself and the standby supplies draw.
		state, total = "off", 11
	}
	inlet := round(m.inlet(at), 1)
	sensors := []any{sensor("Inlet Temp", "temperature", inlet, "celsius", nil, nil, 38.0, 43.0)}
	if !off {
		sensors = append(sensors, sensor("Exhaust Temp", "temperature", round(m.inlet(at)+9+9*m.busy(at), 1), "celsius", nil, nil, 65.0, 70.0))
		for i := range 2 {
			sensors = append(sensors, sensor(fmt.Sprintf("CPU%d Temp", i+1), "temperature", round(m.cpuTemp(i, at), 0), "celsius", nil, nil, 88.0, 95.0))
		}
		// The fans follow the heat.
		heat := m.busy(at)
		if m.gpus > 0 {
			heat = m.work(at)
		}
		for i := range 6 {
			rpm := 4100 + 6200*heat*heat + 260*wander(m.seed, ofFan+int64(i), at, 6*time.Minute)
			sensors = append(sensors, sensor("FAN"+strconv.Itoa(i+1), "fan", math.Round(rpm/60)*60, "rpm", 500.0, 800.0))
		}
		sensors = append(sensors,
			sensor("12V", "voltage", round(12.02+0.12*wander(m.seed, ofFan+20, at, 20*time.Minute), 2), "volts", 10.8, 11.2, 12.8, 13.2),
			sensor("3.3V", "voltage", round(3.29+0.04*wander(m.seed, ofFan+21, at, 20*time.Minute), 2), "volts", 2.97, 3.07, 3.53, 3.63))
	}
	supply := 1600.0
	if m.gpus > 0 {
		supply = 3000
	}
	count := 2
	if m.gpus > 0 {
		count = 4
	}
	working := count
	if m.name == deadPSU {
		working--
	}
	var psus []any
	for i := range count {
		st, in := "ok", round(total/float64(working), 0)
		if m.name == deadPSU && i == 1 {
			st, in = "critical", 0
		}
		psus = append(psus, row{"name": "PSU" + strconv.Itoa(i+1), "state": st, "capacity_watts": supply, "input_watts": in,
			"model": "EXP-" + strconv.Itoa(int(supply)), "serial": fmt.Sprintf("EXP%07d", mix(m.seed, ofSerial, int64(500+i))%10_000_000)})
	}
	// What a BMC says of the machine is the worst of its parts.
	health := "ok"
	switch m.name {
	case deadPSU, lostGPU:
		health = "critical"
	case badModule:
		health = "warning"
	}
	f := map[string]any{
		"bmc.power_state": state, "bmc.power_watts": total, "bmc.inlet_temp_c": inlet, "bmc.health": health,
		"bmc.sensors": sensors, "bmc.psus": psus,
	}
	return f
}
