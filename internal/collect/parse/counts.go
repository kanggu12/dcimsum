package parse

import (
	"bytes"
	"maps"
	"net"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// What the hardware counts itself, which a BMC writes in its log as well: memory errors, processors slowed
// down for their heat, errors on the way to PCI devices. And the BMC as the machine sees it from inside.

// reFile is a line of grep -H on files of sysfs, "0000:3b:00.0/current_link_speed:16.0 GT/s PCIe": the name of
// the file is the first word between a slash and a colon, whatever the folder and the value have in them.
var reFile = regexp.MustCompile(`^(.*?/[A-Za-z0-9_]+):(.*)$`)

// eachFile reads such lines.
func eachFile(out []byte, f func(file, value string)) {
	for _, line := range lines(out) {
		if m := reFile.FindStringSubmatch(line); m != nil {
			f(m[1], strings.TrimSpace(m[2]))
		}
	}
}

// maxModules is the most memory modules and PCI devices whose errors are kept.
const maxModules = 256

// parseCounts reads the counters the hardware keeps, and gives them with none new: how many there were since
// the run before this one is worked out by the manager, which has that run's.
func parseCounts(r *run) {
	c := r.res.Counters
	if c == nil {
		// Without the clock beside them the counters of two runs cannot be held against each other.
		c = &collect.Counters{}
	}
	if s, ok := r.ok("edac"); ok {
		c.Memory = memoryCounts(s.Out)
	}
	if s, ok := r.ok("throttle"); ok {
		c.Throttle = throttleCounts(s.Out)
	}
	if s, ok := r.ok("aer"); ok {
		c.PCI = pciCounts(s.Out)
	}
	for k, v := range collect.Counts(c, c) {
		r.set(k, v)
	}
	r.fail([]string{"memory.errors"}, "edac")
	r.fail([]string{"cpu.throttling"}, "throttle")
	r.fail([]string{"pci.errors"}, "aer")
}

// reController is the memory controller in the name of one of its files.
var reController = regexp.MustCompile(`^mc(\d+)/`)

// memoryCounts reads the memory controllers' counters, by module. Where the driver knows no modules, the
// controller stands in for them; nil for a machine whose memory controller has no driver.
func memoryCounts(out []byte) map[string]collect.MemoryCount {
	type module struct {
		label string
		collect.MemoryCount
	}
	modules, whole := map[string]*module{}, map[string]*module{}
	at := func(of map[string]*module, k string) *module {
		if of[k] == nil {
			of[k] = &module{}
		}
		return of[k]
	}
	eachFile(out, func(file, v string) {
		dir, name := path.Split(file)
		dir = strings.TrimSuffix(dir, "/")
		of := modules
		if !strings.Contains(dir, "/") {
			of = whole
		}
		switch name {
		case "dimm_label":
			at(of, dir).label = v
		case "dimm_ce_count", "ce_count":
			at(of, dir).Corrected = atof(v)
		case "dimm_ue_count", "ue_count":
			at(of, dir).Uncorrected = atof(v)
		}
	})
	if len(modules) == 0 && len(whole) == 0 {
		return nil
	}
	got := map[string]collect.MemoryCount{}
	seen := map[string]int{}
	add := func(label string, c collect.MemoryCount) {
		if len(got) < maxModules {
			got[uniq(seen, label)] = c
		}
	}
	// What the modules of a controller had, to see what it counted that no module can be blamed for.
	sum := map[string]collect.MemoryCount{}
	for _, k := range slices.Sorted(maps.Keys(modules)) {
		m := modules[k]
		label := m.label
		if label == "" {
			label = strings.ReplaceAll(k, "/", " ")
		}
		add(label, m.MemoryCount)
		if c := reController.FindString(k); c != "" {
			c = strings.TrimSuffix(c, "/")
			t := sum[c]
			sum[c] = collect.MemoryCount{Corrected: t.Corrected + m.Corrected, Uncorrected: t.Uncorrected + m.Uncorrected}
		}
	}
	for _, k := range slices.Sorted(maps.Keys(whole)) {
		t := sum[k]
		rest := collect.MemoryCount{Corrected: max(0, whole[k].Corrected-t.Corrected), Uncorrected: max(0, whole[k].Uncorrected-t.Uncorrected)}
		if _, has := sum[k]; !has || rest.Corrected > 0 || rest.Uncorrected > 0 {
			add(k, rest)
		}
	}
	return got
}

// throttleCounts reads how often each processor package was slowed down for its heat. Every thread of a
// package counts it for itself, and not all of them see each time: the one that saw the most is right.
func throttleCounts(out []byte) map[string]float64 {
	pkg, times := map[string]string{}, map[string]float64{}
	eachFile(out, func(file, v string) {
		cpu, _, _ := strings.Cut(file, "/")
		switch path.Base(file) {
		case "physical_package_id":
			pkg[cpu] = v
		case "package_throttle_count":
			times[cpu] = atof(v)
		}
	})
	if len(times) == 0 {
		return nil
	}
	got := map[string]float64{}
	for cpu, n := range times {
		p := pkg[cpu]
		if p == "" || p == "-1" {
			p = "0"
		}
		got[p] = max(got[p], n)
	}
	return got
}

// pciCounts reads the errors of the PCI devices that had any. It is empty and not nil where none had one: the
// kernel counts them, or has nothing to say either way.
func pciCounts(out []byte) map[string]collect.PCICount {
	got := map[string]collect.PCICount{}
	eachFile(out, func(file, v string) {
		slot := path.Dir(file)
		f := strings.Fields(v)
		if len(f) != 2 || !isInt(f[1]) || len(got) >= maxModules && got[slot] == (collect.PCICount{}) {
			return
		}
		c := got[slot]
		switch path.Base(file) {
		case "aer_dev_correctable":
			c.Corrected = atof(f[1])
		case "aer_dev_nonfatal":
			c.NonFatal = atof(f[1])
		case "aer_dev_fatal":
			c.Fatal = atof(f[1])
		}
		got[slot] = c
	})
	return got
}

// parsePowerMeter reads what the machine draws, where its firmware tells the kernel.
func parsePowerMeter(r *run) {
	s, ok := r.ok("power-meter")
	if !ok {
		r.fail([]string{"system.power_watts"}, "power-meter")
		return
	}
	watts, why := 0.0, Unsupported
	if bytes.Contains(s.Out, []byte("/name:power_meter")) {
		// It has a meter, whose firmware could not say.
		why = Failed
	}
	for _, line := range hwmonLines(s.Out, "power_meter") {
		_, value, _ := strings.Cut(line, " ")
		// More than one is one for each of several supplies or nodes; none draws more than a hundred kilowatts.
		if v := atof(value) / 1e6; v > 0 && v < 1e5 {
			watts += v
		}
	}
	if watts > 0 {
		r.set("system.power_watts", watts)
		return
	}
	r.miss(why, false, "system.power_watts")
}

// pciLink is how wide and how fast a PCI link is, and could be.
type pciLink struct{ width, widthMax, speed, speedMax string }

// reParent is the end of the way to a PCI device in sysfs: the bridge it is plugged into, and itself.
var reParent = regexp.MustCompile(`/([0-9a-f]{4,}:[0-9a-f]{2}:[0-9a-f]{2}\.[0-7])/([0-9a-f]{4,}:[0-9a-f]{2}:[0-9a-f]{2}\.[0-7])$`)

// parseLinks reads the links of the PCI devices that have one. The most a link can be is the least of what the
// card and the slot can: a card of sixteen lanes in a slot of eight is as wide as it gets.
func parseLinks(r *run) {
	s, ok := r.ok("pci-links")
	if !ok {
		r.fail([]string{"pci.links"}, "pci-links")
		return
	}
	links, parent := map[string]*pciLink{}, map[string]string{}
	eachFile(s.Out, func(file, v string) {
		slot := path.Dir(file)
		l := links[slot]
		if l == nil {
			l = &pciLink{}
			links[slot] = l
		}
		switch path.Base(file) {
		case "current_link_width":
			l.width = v
		case "max_link_width":
			l.widthMax = v
		case "current_link_speed":
			l.speed = v
		case "max_link_speed":
			l.speedMax = v
		}
	})
	for _, line := range lines(s.Out) {
		if _, to, ok := strings.Cut(line, " -> "); ok {
			if m := reParent.FindStringSubmatch(strings.TrimSpace(to)); m != nil {
				parent[m[2]] = m[1]
			}
		}
	}
	rows := table{}
	for _, slot := range slices.Sorted(maps.Keys(links)) {
		l := links[slot]
		// A link of no lanes is that of a device on the board, or of one that sleeps; 255 is one that is gone.
		if atoi(l.width) == 0 || atoi(l.width) > 32 || atoi(l.widthMax) == 0 || atoi(l.widthMax) > 32 {
			continue
		}
		most := atoi(l.widthMax)
		if p := links[parent[slot]]; p != nil && atoi(p.widthMax) > 0 {
			most = min(most, atoi(p.widthMax))
		}
		rows = append(rows, row{"slot": slot, "width": atoi(l.width), "width_max": most, "speed": gigatransfers(l.speed), "speed_max": gigatransfers(l.speedMax)})
	}
	r.set("pci.links", []any(rows))
}

// gigatransfers is a link's speed as sysfs writes it, "16.0 GT/s PCIe" or "16 GT/s", without the words.
func gigatransfers(v string) string {
	n, _, ok := strings.Cut(v, " GT/s")
	if !ok || !isNum(n) {
		return ""
	}
	return strings.TrimSuffix(n, ".0") + " GT/s"
}

// parseOwnBMC reads the BMC as the machine sees it from inside: that there is one, its firmware, and with root
// its address and MAC.
func parseOwnBMC(r *run) {
	keys := []string{"system.bmc_firmware", "system.bmc_ip", "system.bmc_mac"}
	if s, ok := r.ok("ipmi-sys"); ok {
		eachFile(s.Out, func(file, v string) {
			if path.Base(file) == "firmware_revision" && !r.has("system.bmc_firmware") {
				r.set("system.bmc_firmware", v)
			}
		})
	}
	if s, ok := r.ok("ipmi-lan"); ok {
		f := keyValues(s.Out, ":")
		if ip := net.ParseIP(f["IP Address"]); ip != nil && !ip.IsUnspecified() {
			r.set("system.bmc_ip", ip.String())
		}
		if hw, err := net.ParseMAC(f["MAC Address"]); err == nil && strings.Trim(f["MAC Address"], "0:") != "" {
			r.set("system.bmc_mac", hw.String())
		}
	}
	if s, ok := r.ok("ipmi-sel"); ok {
		r.res.BMCEvents = selEvents(s.Out)
	}
	if as := r.meta["root"]; as != "root" && as != "sudo" && r.has("system.bmc_firmware") {
		// There is a BMC, and its address needs root.
		r.miss(NeedsRoot, false, keys...)
		return
	}
	r.fail(keys, "ipmi-lan", "ipmi-sys")
}

// selTimes are how versions of ipmitool write the day and the time of an entry of the log.
var selTimes = []string{"01/02/2006 15:04:05", "01/02/06 15:04:05"}

// selSeverity is how bad a limit is that a sensor went past, which over the network the event itself says.
func selSeverity(event string, over bool) string {
	e := strings.ToLower(event)
	switch {
	case over:
		return ""
	case strings.Contains(e, "non-critical"):
		return "warning"
	case strings.Contains(e, "critical going"), strings.Contains(e, "non-recoverable"):
		return "critical"
	}
	return ""
}

// selEvents reads the lines of ipmitool sel elist:
//
//	1a | 12/24/2026 | 03:12:01 | Memory DIMM_A3 | Uncorrectable ECC | Asserted
//	1b | 12/24/26 | 03:12:07 UTC | Power Supply PS2 Status | Power Supply AC lost | Asserted
//	 1 |  Pre-Init  |0000000004| Power Unit #0x01 | Power off/down | Asserted
func selEvents(out []byte) []collect.Event {
	var events []collect.Event
	for _, line := range lines(out) {
		f := strings.Split(line, "|")
		if len(f) < 5 {
			continue
		}
		for i := range f {
			f[i] = strings.TrimSpace(f[i])
		}
		at := time.Time{}
		for _, form := range selTimes {
			if t, err := time.Parse(form, f[1]+" "+strings.TrimSuffix(f[2], " UTC")); err == nil {
				at = t
				break
			}
		}
		msg := f[4]
		if len(f) > 5 && f[5] == "Deasserted" {
			// The end of something, and not that it happened again.
			msg += " (deasserted)"
		}
		if len(f) > 6 && f[6] != "" {
			msg += ", " + f[6]
		}
		// ipmitool writes the number of an entry in hex.
		id, err := strconv.ParseUint(f[0], 16, 16)
		if err != nil {
			continue
		}
		events = append(events, collect.Event{ID: strconv.FormatUint(id, 10), At: at, Severity: selSeverity(f[4], len(f) > 5 && f[5] == "Deasserted"), Sensor: f[3], Message: msg, Ref: collect.SELRef(uint16(id), at)})
	}
	return events
}
