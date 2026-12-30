// Package hwparts lists what a device is made of, from what was collected of it: the parts that are sent back when they
// fail, and the disks that are erased before a device leaves. It asks the device nothing.
package hwparts

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

// The kinds of parts. Device is the machine itself, and Other what has no name here.
const (
	Device = "device"
	Power  = "power_supply"
	Disk   = "disk"
	Memory = "memory"
	CPU    = "cpu"
	GPU    = "gpu"
	NIC    = "nic"
	RAID   = "raid"
	Fan    = "fan"
	Board  = "board"
	Module = "module"
	Other  = "other"
)

// Kinds are all of them, in the order a list has them.
var Kinds = []string{Device, Power, Disk, Memory, GPU, NIC, CPU, RAID, Fan, Board, Module, Other}

// Part is one part of a device.
type Part struct {
	Kind string `json:"kind" enum:"device,power_supply,disk,memory,gpu,nic,cpu,raid,fan,board,module,other"`
	// Slot is where it is, in the device's own words.
	Slot         string `json:"slot" doc:"Where in the device it is, in the device's own words: PSU 2, DIMM A3, sda."`
	Manufacturer string `json:"manufacturer"`
	Model        string `json:"model"`
	PartNumber   string `json:"part_number"`
	Serial       string `json:"serial"`
	Firmware     string `json:"firmware"`
	SizeBytes    int64  `json:"size_bytes" doc:"How much a disk or a memory module holds; 0 when that is not known."`
	Media        string `json:"media" enum:"hdd,ssd," doc:"hdd or ssd for a disk; empty when that is not known."`
	// Bad is a part that the device itself says is not well.
	Bad bool `json:"bad" doc:"The device says that it is not well."`
	// Says is what the device says of it, in its own word.
	Says string `json:"says" doc:"What the device says of it, in its own word: Critical, failed, degraded."`
}

// row is one row of a table that was collected.
type row map[string]any

func (r row) text(key string) string {
	switch v := r[key].(type) {
	case string:
		return tidy(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

func (r row) number(key string) int64 {
	v, _ := r[key].(float64)
	return int64(v)
}

// nothing are the words that firmware puts where it knows nothing.
var nothing = []string{"n/a", "na", "none", "unknown", "not specified", "not available", "not provided", "no asset information", "to be filled by o.e.m.", "default string", "0x00000000", "00000000", "no dimm", "empty", "[n/a]", "[not supported]"}

func tidy(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if slices.Contains(nothing, strings.ToLower(s)) {
		return ""
	}
	return s
}

// good are the words of a part that is well, or of which nothing is said.
var good = []string{"", "ok", "good", "enabled", "online", "present", "optimal", "spare", "unused", "jbod", "standby", "normal", "up", "rebuilding", "copying", "standbyspare", "quiesced", "updating"}

func says(r row, keys ...string) (word string, bad bool) {
	for _, k := range keys {
		w := r.text(k)
		if !slices.Contains(good, strings.ToLower(w)) {
			return w, true
		}
	}
	return "", false
}

// remote are the ways to a disk that is not in the machine, and virtual what a made-up one is called.
var remote = []string{"fc", "iscsi", "fcoe", "rbd", "nbd", "virtio", "vmbus", "xen"}
var virtual = []string{"virtual disk", "qemu", "vmware", "msft", "logical volume", "logical_volume", "perc ", "lsi mr", "megaraid", "raid", "mr9", "iscsi", "drbd"}

// Of lists the parts of a device from its facts, by key. Those that two ways tell of are there once, with what either of
// them knows, and the parts that are not well come first.
func Of(facts map[string]json.RawMessage) []Part {
	rows := func(key string) []row {
		var out []row
		// What is no table is as good as none.
		_ = json.Unmarshal(facts[key], &out)
		return out
	}
	word := func(key string) string {
		var s string
		_ = json.Unmarshal(facts[key], &s)
		return tidy(s)
	}
	var l list

	for _, r := range rows("bmc.psus") {
		w, bad := says(r, "state")
		if strings.EqualFold(w, "absent") {
			continue
		}
		l.add(Part{Kind: Power, Slot: r.text("name"), Model: r.text("model"), Serial: r.text("serial"), Says: w, Bad: bad})
	}

	// Disks: as the system names them, those behind a controller as that names them, and as the BMC does.
	arrays := map[string]bool{}
	for _, r := range rows("storage.raid_arrays") {
		arrays[strings.TrimPrefix(r.text("device"), "/dev/")] = true
	}
	health := map[string]row{}
	for _, r := range rows("storage.smart") {
		health[r.text("name")] = r
	}
	for _, r := range rows("storage.disks") {
		name, vendor, m := r.text("name"), r.text("vendor"), r.text("model")
		whole := strings.ToLower(vendor + " " + m)
		if arrays[name] || slices.Contains(remote, strings.ToLower(r.text("transport"))) || slices.ContainsFunc(virtual, func(v string) bool { return strings.Contains(whole, v) }) {
			continue
		}
		if v := strings.ToLower(vendor); v == "ata" || v == "nvme" {
			vendor = ""
		}
		media := ""
		if spins, ok := r["rotational"].(bool); ok {
			media = map[bool]string{true: "hdd", false: "ssd"}[spins]
		}
		w, bad := says(health[name], "health")
		l.add(Part{Kind: Disk, Slot: name, Manufacturer: vendor, Model: m, Serial: r.text("serial"), Firmware: r.text("revision"), SizeBytes: r.number("size_bytes"), Media: media, Says: w, Bad: bad})
	}
	for _, r := range rows("storage.raid_disks") {
		w, bad := says(r, "health", "state")
		l.add(Part{Kind: Disk, Slot: r.text("name"), Model: r.text("model"), Serial: r.text("serial"), SizeBytes: r.number("size_bytes"), Media: media(r.text("media")), Says: w, Bad: bad})
	}
	for _, r := range rows("bmc.drives") {
		w, bad := says(r, "health")
		l.add(Part{Kind: Disk, Slot: r.text("name"), Model: r.text("model"), Serial: r.text("serial"), SizeBytes: r.number("capacity_bytes"), Media: media(r.text("media")), Says: w, Bad: bad})
	}

	for _, r := range rows("memory.dimms") {
		if r.number("size_bytes") == 0 {
			// An empty slot.
			continue
		}
		slot := r.text("slot")
		if slot == "" {
			slot = r.text("locator")
		}
		l.add(Part{Kind: Memory, Slot: slot, Manufacturer: r.text("manufacturer"), PartNumber: r.text("part_number"), Serial: r.text("serial"), SizeBytes: r.number("size_bytes")})
	}
	for _, r := range rows("bmc.dimms") {
		if r.number("size_bytes") == 0 {
			continue
		}
		w, bad := says(r, "health", "state")
		l.add(Part{Kind: Memory, Slot: r.text("name"), Manufacturer: r.text("manufacturer"), PartNumber: r.text("part_number"), Serial: r.text("serial"), SizeBytes: r.number("size_bytes"), Says: w, Bad: bad})
	}

	for _, r := range rows("gpu.devices") {
		maker, m := "", r.text("name")
		if name, ok := strings.CutPrefix(m, "NVIDIA "); ok {
			maker, m = "NVIDIA", name
		}
		l.add(Part{Kind: GPU, Slot: "GPU " + r.text("index"), Manufacturer: maker, Model: m, Serial: r.text("serial"), Firmware: r.text("vbios_version")})
	}
	for _, r := range rows("bmc.gpus") {
		w, bad := says(r, "health", "state")
		l.add(Part{Kind: GPU, Slot: r.text("name"), Manufacturer: r.text("manufacturer"), Model: r.text("model"), Serial: r.text("serial"), Says: w, Bad: bad})
	}

	for _, r := range rows("storage.raid_controllers") {
		w, bad := says(r, "health")
		l.add(Part{Kind: RAID, Slot: r.text("name"), Model: r.text("model"), Serial: r.text("serial"), Firmware: r.text("firmware"), Says: w, Bad: bad})
	}
	for _, r := range rows("cpu.packages") {
		l.add(Part{Kind: CPU, Slot: r.text("socket"), Model: firstOf(r.text("model"), r.text("version"), word("cpu.model"))})
	}

	// The parts of a switch, by what it calls them.
	kinds := map[string]string{"power_supply": Power, "fan": Fan, "module": Module, "port": Module, "stack": Module, "chassis": Module, "other": Other}
	chassis := 0
	for _, r := range rows("snmp.parts") {
		if r.text("class") == "chassis" {
			chassis++
		}
	}
	for _, r := range rows("snmp.parts") {
		if r.text("class") == "chassis" && chassis == 1 {
			// The device itself. The members of a stack are parts of it.
			continue
		}
		kind, ok := kinds[r.text("class")]
		if !ok {
			kind = Other
		}
		l.add(Part{Kind: kind, Slot: r.text("name"), Model: r.text("model"), Serial: r.text("serial"), Firmware: r.text("firmware")})
	}
	if s := firstOf(word("baseboard.serial"), word("bmc.board.serial")); s != "" {
		l.add(Part{Kind: Board, Slot: "", Manufacturer: word("baseboard.manufacturer"), Model: word("baseboard.product"), Serial: s})
	}

	slices.SortStableFunc(l, func(a, b Part) int {
		if a.Bad != b.Bad {
			return map[bool]int{true: -1, false: 1}[a.Bad]
		}
		return slices.Index(Kinds, a.Kind) - slices.Index(Kinds, b.Kind)
	})
	return l
}

func media(s string) string {
	switch strings.ToLower(s) {
	case "hdd":
		return "hdd"
	case "ssd", "nvme":
		return "ssd"
	}
	return ""
}

type list []Part

// add puts a part on the list, or adds what it says to the one that is there already with its serial number.
func (l *list) add(p Part) {
	if p.Model == "" && p.Serial == "" && p.PartNumber == "" {
		return
	}
	if p.Serial != "" {
		for i := range *l {
			if q := &(*l)[i]; q.Kind == p.Kind && Same(q.Serial, p.Serial) {
				q.Manufacturer, q.Model, q.PartNumber = firstOf(q.Manufacturer, p.Manufacturer), firstOf(q.Model, p.Model), firstOf(q.PartNumber, p.PartNumber)
				q.Firmware, q.Media, q.Says = firstOf(q.Firmware, p.Firmware), firstOf(q.Media, p.Media), firstOf(q.Says, p.Says)
				q.SizeBytes, q.Bad = max(q.SizeBytes, p.SizeBytes), q.Bad || p.Bad
				// The system calls a disk sda and the BMC Bay 3, which is what stands on the machine.
				if (p.Kind == Disk || p.Kind == GPU) && p.Slot != "" && p.Slot != q.Slot && !strings.Contains(q.Slot, "(") {
					q.Slot += " (" + p.Slot + ")"
				}
				return
			}
		}
	}
	*l = append(*l, p)
}

// Same is whether two serial numbers are of the same part: written large or small, with spaces, or with zeros or a
// maker's letters in front that one way of reading leaves out.
func Same(a, b string) bool {
	a, b = plain(a), plain(b)
	if a == "" || b == "" {
		return false
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	return a == b || len(a) >= 8 && strings.HasSuffix(b, a)
}

func plain(s string) string {
	return strings.TrimLeft(strings.ToUpper(strings.NewReplacer(" ", "", "-", "", "_", "", ".", "").Replace(s)), "0")
}

func firstOf(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}
