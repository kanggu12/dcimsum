package firmware

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The kinds of parts that have firmware of their own. System is that of a device that is one part: a switch, a PDU or a
// UPS.
const (
	BIOS   = "bios"
	BMC    = "bmc"
	System = "system"
	RAID   = "raid"
	Disk   = "disk"
	NIC    = "nic"
	GPU    = "gpu"
)

// Kinds are all of them, in the order a list has them.
var Kinds = []string{BIOS, BMC, System, NIC, GPU, RAID, Disk}

// OfDevice is whether the model of a kind of part is that of the device it is in. The firmware of a server's board is made
// for that server, and that of a disk for the disk.
func OfDevice(kind string) bool { return kind == BIOS || kind == BMC || kind == System }

// Part is one part of a device and the firmware on it.
type Part struct {
	// Source is the way that told it: ssh, bmc or snmp.
	Source string
	Kind   string
	// Slot is what the part is called in its device, as sda or mlx5_0. Empty for one that a device has one of.
	Slot string
	// Manufacturer and Model are those of the part. They are empty for one of the device's own model (OfDevice).
	Manufacturer, Model string
	Version             string
}

// Fact is what was read of a device last under one key.
type Fact struct {
	Value json.RawMessage
	// Source is the way that told it, and Seen when, in milliseconds.
	Source string
	Seen   int64
}

// Keys are the facts that parts are found in.
var Keys = []string{"bios.version", "bios.vendor", "bios.date", "bmc.bios.version", "bmc.firmware", "system.bmc_firmware", "snmp.firmware", "snmp.parts",
	"storage.disks", "storage.raid_controllers", "storage.raid_arrays", "gpu.devices", "ib.ports"}

// Of finds the parts of a device in what was read of it. A part that two ways tell of is there once. since is the time
// before which what a way told is old: the other way goes first then.
func Of(facts map[string]Fact, since int64) []Part {
	f := reading(facts)
	var out []Part
	add := func(source, kind, slot, maker, model, version string) {
		version = Tidy(version)
		if !Told(version) {
			return
		}
		// A slot is there once, as the store keeps a part by it.
		if slices.ContainsFunc(out, func(p Part) bool { return p.Kind == kind && p.Slot == slot }) {
			return
		}
		out = append(out, Part{Source: source, Kind: kind, Slot: slot, Manufacturer: strings.TrimSpace(maker), Model: strings.TrimSpace(model), Version: version})
	}

	// The BIOS as the machine tells it, and as its BMC does. An HPE server tells only the family of its BIOS and the day it
	// came out, and the BMC the version as well.
	own, bmc := f.word("bios.version"), f.word("bmc.bios.version")
	if vendor := strings.ToUpper(f.word("bios.vendor").text); own.text != "" && (vendor == "HP" || vendor == "HPE") && reCoded.MatchString(own.text) {
		if day := f.word("bios.date").text; day != "" {
			own.text += " (" + day + ")"
		}
	}
	v := first(own, bmc, since)
	if v == own && reCoded.MatchString(strings.Split(own.text, " ")[0]) {
		if c, ok := Compare(own.text, bmc.text); ok && c == 0 || strings.HasPrefix(bmc.text, own.text+" ") {
			v = bmc
		}
	}
	add(v.source, BIOS, "", "", "", v.text)

	// The BMC knows its own version whole. The machine sees two numbers of it.
	v = first(f.word("bmc.firmware"), f.word("system.bmc_firmware"), since)
	add(v.source, BMC, "", "", "", v.text)

	// A switch, a PDU or a UPS. The members of a stack each have their own.
	v = f.word("snmp.firmware")
	var members []map[string]any
	same := false
	for _, r := range f.rows("snmp.parts") {
		if text(r, "class") == "chassis" && Told(text(r, "firmware")) {
			members = append(members, r)
			same = same || Tidy(text(r, "firmware")) == Tidy(v.text)
		}
	}
	if len(members) > 1 && same {
		for _, r := range members {
			add(v.source, System, text(r, "name"), "", "", text(r, "firmware"))
		}
	} else {
		add(v.source, System, "", "", "", v.text)
	}

	// The adapters of InfiniBand and RDMA. The interfaces of others do not tell their firmware.
	from := facts["ib.ports"].Source
	seen := map[string]uint64{}
	for _, r := range f.rows("ib.ports") {
		kind, version := text(r, "ca_type"), text(r, "firmware")
		if !Told(kind) || virtual[kind] {
			continue
		}
		// A card with two ports is two adapters to the system, whose numbers follow each other.
		id, _ := strconv.ParseUint(strings.TrimPrefix(text(r, "node_guid"), "0x"), 16, 64)
		card := kind + "\x00" + version
		if last, ok := seen[card]; ok && id != 0 && id == last+1 {
			continue
		}
		seen[card] = id
		maker, model := "", kind
		if name, ok := adapters[kind]; ok {
			maker, model = "NVIDIA", name
		}
		add(from, NIC, text(r, "ca"), maker, model, version)
	}

	// nvidia-smi writes the maker in front of the name since a few years, and is asked for NVIDIA's cards alone.
	from = facts["gpu.devices"].Source
	for _, r := range f.rows("gpu.devices") {
		maker, model := "", text(r, "name")
		if name, ok := strings.CutPrefix(model, "NVIDIA "); ok {
			maker, model = "NVIDIA", name
		} else if reNVIDIA.MatchString(model) {
			maker = "NVIDIA"
		}
		if Told(model) {
			add(from, GPU, text(r, "index"), maker, model, text(r, "vbios_version"))
		}
	}

	from = facts["storage.raid_controllers"].Source
	for _, r := range f.rows("storage.raid_controllers") {
		if Told(text(r, "model")) {
			add(from, RAID, text(r, "name"), "", text(r, "model"), text(r, "firmware"))
		}
	}

	// The disks that are disks: an array of a controller has the firmware of the controller, and the disk of a virtual
	// machine or one on the network none of its own.
	from = facts["storage.disks"].Source
	arrays := map[string]bool{}
	for _, r := range f.rows("storage.raid_arrays") {
		arrays[strings.TrimPrefix(text(r, "device"), "/dev/")] = true
	}
	serials := map[string]bool{}
	for _, r := range f.rows("storage.disks") {
		name, vendor, model, serial := text(r, "name"), text(r, "vendor"), text(r, "model"), text(r, "serial")
		if !Told(model) || arrays[name] || remote[strings.ToLower(text(r, "transport"))] || reNoDisk.MatchString(strings.TrimSpace(vendor+" "+model)) {
			continue
		}
		// One disk that is reached by two paths is there twice.
		if key := model + "\x00" + serial; serial != "" {
			if serials[key] {
				continue
			}
			serials[key] = true
		}
		// ATA and NVMe are how a disk is reached, not who made it.
		if v := strings.ToLower(vendor); v == "ata" || v == "nvme" {
			vendor = ""
		}
		add(from, Disk, name, vendor, model, text(r, "revision"))
	}
	return out
}

// reading reads the facts of a device.
type reading map[string]Fact

// word is a fact that is one text, with where it is from.
type word struct {
	text, source string
	seen         int64
}

func (f reading) word(key string) word {
	v := f[key]
	var s string
	// One that is no text is as good as none.
	if json.Unmarshal(v.Value, &s) != nil || !Told(s) {
		return word{}
	}
	return word{Tidy(s), v.Source, v.Seen}
}

// rows are those of a fact that is a table.
func (f reading) rows(key string) []map[string]any {
	var out []map[string]any
	if json.Unmarshal(f[key].Value, &out) != nil {
		return nil
	}
	return out
}

// text is a column of a row, numbers as they are written.
func text(r map[string]any, column string) string {
	switch v := r[column].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

// first is what one way told, or what the other did when the first told nothing, or nothing since a time and the other has.
func first(a, b word, since int64) word {
	if a.text == "" || b.text != "" && a.seen < since && b.seen > a.seen {
		return b
	}
	return a
}

// adapters are the names of the chips of NVIDIA, formerly Mellanox, by what their driver calls them.
var adapters = map[string]string{
	"MT4099": "ConnectX-3", "MT4103": "ConnectX-3 Pro", "MT4113": "Connect-IB", "MT4115": "ConnectX-4", "MT4117": "ConnectX-4 Lx",
	"MT4119": "ConnectX-5", "MT4121": "ConnectX-5 Ex", "MT4123": "ConnectX-6", "MT4125": "ConnectX-6 Dx", "MT4127": "ConnectX-6 Lx",
	"MT4129": "ConnectX-7", "MT4131": "ConnectX-8", "MT41682": "BlueField", "MT41686": "BlueField-2", "MT41692": "BlueField-3",
}

// virtual are the shares of such a chip that are given to virtual machines: no parts of their own.
var virtual = map[string]bool{"MT4100": true, "MT4104": true, "MT4114": true, "MT4116": true, "MT4118": true, "MT4120": true, "MT4122": true, "MT4124": true, "MT4126": true}

// remote are the ways to a disk that is not in the machine, or that somebody plugged in.
var remote = map[string]bool{"usb": true, "iscsi": true, "fc": true, "fcoe": true, "nvme-tcp": true, "nvme-rdma": true, "nvme-fc": true}

var (
	// reNVIDIA is a card of NVIDIA by a name from before the driver wrote the maker in front.
	reNVIDIA = regexp.MustCompile(`^(Tesla|Quadro|GeForce|GRID|TITAN|RTX|[A-Z]{1,2}\d)`)
	// reNoDisk is what stands for a disk and is none: the arrays of RAID controllers by the names that they give them, and
	// the disks of virtual machines.
	reNoDisk = regexp.MustCompile(`(?i)\b(PERC|MR\d{4}|SMC\d{4}|MegaRAID|ServeRAID|LOGICAL VOLUME|RAID ?\d*|DELLBOSS|Virtual|QEMU|VMware|VBOX|VirtIO|LIO-ORG|SCST_\w+|Elastic Block Store|PersistentDisk)\b`)
)
