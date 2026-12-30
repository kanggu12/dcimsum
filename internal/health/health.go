// Package health finds what is wrong with a device now, from what collection saw of it last: a
// fault the BMC reports, a disk that is failing or full, a service that does not run, a machine
// that does not answer. It is a pure function, so every rule here is tested with plain values and
// no database.
//
// The result is one list of faults for a device, which the device's page, the lists, the racks,
// the plan and the front page all show. Before there was one, the light beside a device's name
// was green while its BMC said that a power supply had failed.
package health

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Levels of a fault. Critical is something that is down or about to take something with it;
// warning is something to look at before it becomes that.
const (
	Warning  = "warning"
	Critical = "critical"
)

// Codes name what kind of fault it is. The pages have words for each.
const (
	// NoSSH, NoBMC and NoSNMP: the last run by that way failed. Detail is the class of the failure.
	NoSSH  = "ssh"
	NoBMC  = "bmc"
	NoSNMP = "snmp"
	// PoweredOff: the device is recorded as in use and its BMC says it is off.
	PoweredOff = "power_off"
	// BMCHealth: the BMC calls the machine unwell and gives no sensor or part for it.
	BMCHealth = "bmc_health"
	Sensor    = "sensor"
	PSU       = "psu"
	Drive     = "drive"
	Array     = "array"
	// RAIDController: the battery or capacitor of its cache, or the controller as a whole.
	RAIDController = "raid_controller"
	// Filesystem, Memory, Inlet and GPUTemp are readings past a limit of the settings.
	Filesystem = "filesystem"
	// FilesystemFilling: a file system that will be full within the days of a setting, going on as it did over the
	// last week. Subject is where it is mounted, Value the days left and Limit the setting.
	FilesystemFilling = "filesystem.filling"
	Memory            = "memory"
	Inlet             = "inlet"
	GPUTemp           = "gpu_temp"
	// GPULost: the machine has the GPU on its bus and the driver no longer sees it.
	GPULost = "gpu_lost"
	GPUECC  = "gpu_ecc"
	GPULink = "gpu_link"
	Service = "service"
	// Link: a port with a cable in it, recorded or seen before, that is down.
	Link = "link"
	// IBPort: an InfiniBand port whose cable is live and that no subnet manager has set up.
	IBPort = "ib_port"
	Clock  = "clock"
	// Certificate: one a service here answers with that has run out or is about to.
	Certificate = "certificate"
	// BMCLog: the BMC wrote in its log, in the last day, that the hardware reports an error of its own or that the
	// system stopped. Subject is the part it names, or the kind of part (signs.Kinds) where it names none, Detail its words
	// and Value how often.
	BMCLog = "bmc.log"
	// KernelLog: the same of the kernel. Its words are not for everybody, and are no part of the issue.
	KernelLog = "kernel.hardware"
	// Module and GPUFault: the BMC calls a memory module or a GPU unwell. Subject is its name there.
	Module   = "dimm"
	GPUFault = "gpu_fault"
	// OtherMachine: what the BMC says of the machine it is in, and what the machine says of itself, are of two
	// machines: an order to this BMC would reach another one. Subject is the serial number the BMC gives.
	OtherMachine = "bmc.other_machine"
	// MountHung: the server of a file system does not answer, and what touches it waits. Subject is the mount.
	MountHung = "filesystem.hung"
	// ToolStuck: a command that a read ran hangs in the kernel, as what it asks does not answer. Subject is the command.
	ToolStuck = "tool.stuck"
	// PCILink: the link of a disk controller, a network card or the like came up with fewer lanes than card and slot
	// have. Subject is the device's address, Value the lanes there are and Detail "x" and those there could be.
	PCILink = "pci_link"
	// ClusterNode: a cluster says that its node here is down, or short of something. Subject is the
	// cluster.
	ClusterNode = "cluster_node"
	// ClusterAlert: an alert of a Prometheus fires for the device. Subject is the alert's name.
	ClusterAlert = "cluster_alert"
	// PowerSingleSource: a device has two power cords or more and all of them come through one part
	// of the chain of power, which takes all of its power with it. Subject is that part's name,
	// Detail its level (source, panel, circuit or pdu) and Value the number of cords.
	PowerSingleSource = "power.single_source"
	// PowerFailoverOver: a part of the chain would carry more than its rating if another part
	// failed. It is said on each PDU that the part feeds, and on the UPS of a source. Subject is the
	// part's name, Value the percent of its rating and Detail the name of the part whose failure
	// that is.
	PowerFailoverOver = "power.failover_over"
)

// Codes is every kind that a device can have, in the order a list shows faults of the same level. Those of a
// rack, of a room and of the installation are in own.go.
var Codes = []string{NoSSH, NoBMC, NoSNMP, Smoke, OtherMachine, LeakDetected, PowerBatteryLow, PoweredOff, PowerOver, BankOver, PowerOnBattery, UPSLoad, ClusterNode, ClusterAlert, CoolingAlarm, BatteryReplace, SelfTest, Drive, Array, RAIDController, PSU, GPULost, GPUFault, GPUECC, Module, BMCLog, KernelLog, ToolStuck, Sensor, BMCHealth, Inlet, GPUTemp, PowerFailoverOver, MountHung, Filesystem, FilesystemFilling, Memory, Link, IBPort, GPULink, PCILink, PowerSingleSource, Service, Certificate, Clock, ReturnDue, WarrantyEnding, EndOfSupport, Firmware}

// ChainCodes are the codes found from the chain of power as a whole, by the store's own check of
// it, and not from what was read of one device: a device's own check leaves them as they are.
var ChainCodes = []string{PowerSingleSource, PowerFailoverOver, PowerOver}

// ApartCodes are all those that a device's own check leaves as they are: the chain's, and what is found from a
// week of readings and not from the last one.
var ApartCodes = append(slices.Clone(ChainCodes), FilesystemFilling)

// Limits are where a reading becomes a fault.
type Limits struct {
	DiskWarning, DiskCritical float64
	// DiskFullDays is within how many days a file system has to be full to be an issue already; 0 for never.
	DiskFullDays                float64
	MemoryWarning               float64
	InletWarning, InletCritical float64
	GPUWarning, GPUCritical     float64
	// CertificateDays is how long before a certificate runs out it is said.
	CertificateDays float64
	// WarrantyDays is how long before a warranty ends it is said (life.go).
	WarrantyDays float64
	// UPSWarning and UPSCritical are for the load of a UPS, in percent.
	UPSWarning, UPSCritical float64
	// BankWarning and BankCritical are for the load of a phase or a breaker of a PDU, in percent of its
	// rating.
	BankWarning, BankCritical float64
	// RecoverPercent and RecoverC are how far under its limit a reading has to be before the fault is over: one
	// that goes up and down at the limit was a new fault every few minutes.
	RecoverPercent, RecoverC float64
}

// DefaultLimits are the limits of an installation that set none. 32 degrees is the top of
// ASHRAE's allowable range for class A1 equipment, 40 that of class A3.
var DefaultLimits = Limits{DiskWarning: 90, DiskCritical: 97, DiskFullDays: 7, MemoryWarning: 95, InletWarning: 32, InletCritical: 40, GPUWarning: 85, GPUCritical: 92, CertificateDays: 14, WarrantyDays: 90,
	UPSWarning: 80, UPSCritical: 100, BankWarning: 80, BankCritical: 100, RecoverPercent: 2, RecoverC: 2}

// Run is how the last run by one way ended.
type Run struct {
	Outcome string
	Class   string
}

// Silent is whether nothing answered: a refused sign-in is a machine that is up.
func (r Run) Silent() bool {
	return r.Outcome == "failed" && (r.Class == "unreachable" || r.Class == "timeout")
}

// Input is what is known of a device.
type Input struct {
	// Status is the device's recorded status: a machine recorded as offline is not at fault for
	// being off.
	Status string
	// Collected says that the schedule collects from it.
	Collected bool
	// SSH, BMC and SNMP are the last runs by each way the device has; nil for a way it has not, or
	// that was never tried.
	SSH, BMC, SNMP *Run
	// SNMPAnswered says that the device has answered SNMP before.
	SNMPAnswered bool
	// TurnedOff says that it was turned off from here and has not been seen on since: being off
	// is then what someone wanted, and so is not answering.
	TurnedOff bool
	// Starting says that it is being turned on or restarted from here, or was a moment ago: it
	// takes minutes to answer again.
	Starting bool
	// BMCRestarting is the same for its BMC.
	BMCRestarting bool
	// Facts are the last seen values as JSON, by key.
	Facts map[string]json.RawMessage
	// Nodes are what clusters say of it: those whose word is an issue.
	Nodes []model.DeviceNode
	// Wired are the ports with a cable recorded.
	Wired []string
	// Silent are the ways, by the code of their failure, whose last two runs both got no answer: twice in a row
	// weighs more than once. Whether the fault is open already says nothing of that, as it is looked at again
	// after the run of any other way.
	Silent map[string]bool
	// GPUsGone says that the driver listed no GPU in more than one run since it was first found to.
	GPUsGone bool
	// Open are the levels of the faults found before, by Key: a reading that went past its limit has to come
	// back some way before the fault is over.
	Open   map[string]string
	Limits Limits
	// Now is the time certificates are held against.
	Now time.Time
	// Life is what is on record of how long it is looked after (life.go).
	Life Life
	// Firmware is what has another version than the wanted one, where that is to be an issue (life.go).
	Firmware []Off
	// Log are the errors of the hardware in the logs of its BMC and of its kernel, of the last day, the newest first.
	Log []LogLine
}

// LogLine is an entry of one of the two logs of a machine.
type LogLine struct {
	// Source is bmc or os. Kind, Part and Level are what its words are a sign of (signs).
	Source, Kind, Part, Level string
	Message                   string
}

// Issue is one fault.
type Issue struct {
	Code string
	// Subject is what has the fault, where a device has several of the kind: the sensor's name,
	// the mount point, the port.
	Subject string
	Level   string
	// Value and Unit are the reading, when the fault is one, and Limit what it went past.
	Value *float64
	Limit *float64
	Unit  string
	// Detail is what else there is to say: the class of a failure, a service's description.
	Detail string
	// Part is the part of the chain of power that Subject names, and Other the one that Detail names. Who does not see
	// one of them is told of the fault without its name.
	Part, Other Part
}

// Part is a part of the chain of power: its level (source, panel, circuit or pdu) and its id there.
type Part struct {
	Level string
	ID    int64
}

// Short is what a fault is about in as much text as an index of every database takes. A file system can have a
// path of 4,096 bytes; a long one keeps its beginning and gets a sum of the whole, so that two that begin
// alike stay two.
func Short(s string) string {
	const most = 300
	if len(s) <= most {
		return s
	}
	sum := sha256.Sum256([]byte(s))
	return strings.ToValidUTF8(s[:most-20], "") + "... " + hex.EncodeToString(sum[:8])
}

// Key tells faults of a device apart.
func (i Issue) Key() string { return i.Code + "\x00" + i.Subject }

// Facts are the facts the rules read, so that the store reads no others.
var Facts = []string{"bmc.health", "bmc.power_state", "bmc.sensors", "snmp.sensors", "bmc.psus", "bmc.drives", "bmc.inlet_temp_c",
	"storage.filesystems", "storage.disks", "storage.smart", "storage.arrays", "storage.raid_controllers", "storage.raid_arrays", "storage.raid_disks", "memory.total_bytes", "memory.used_bytes", "gpu.state", "gpu.count", "gpu.devices",
	"pci.devices", "services.failed", "tls.certificates", "net.interfaces", "switch.ports", "ib.ports", "time.synchronized", "time.offset_seconds",
	"bmc.dimms", "bmc.gpus", "system.stuck", "storage.hung_mounts", "pci.links", "system.serial", "system.uuid", "system.bmc_mac", "bmc.system.serial", "bmc.system.uuid", "bmc.mac", "bmc.nics"}

// maxOfKind is the most faults of one kind kept for a device: a machine with sixty failed
// services has one problem, not sixty.
const maxOfKind = 12

// Check finds the faults.
func Check(in Input) []Issue {
	c := &checker{in: in, seen: map[string]bool{}}
	c.reach()
	c.hardware()
	c.logs()
	c.identity()
	c.readings()
	c.gpus()
	c.ports()
	c.system()
	c.clusters()
	c.life()
	c.firmware()
	c.plant()
	slices.SortStableFunc(c.out, compare)
	// Cut after the sorting, so that the ones left out are the least of their kind: the one critical
	// sensor after twelve warnings was not there, and the device looked less ill than it was.
	kind := map[string]int{}
	return slices.DeleteFunc(c.out, func(i Issue) bool {
		kind[i.Code]++
		return kind[i.Code] > maxOfKind
	})
}

// compare puts critical faults first, then those of the same level in the order of Codes.
func compare(a, b Issue) int {
	if a.Level != b.Level {
		if a.Level == Critical {
			return -1
		}
		return 1
	}
	if x, y := slices.Index(Codes, a.Code), slices.Index(Codes, b.Code); x != y {
		return x - y
	}
	return strings.Compare(a.Subject, b.Subject)
}

type checker struct {
	in   Input
	out  []Issue
	seen map[string]bool
}

func (c *checker) add(i Issue) {
	if c.seen[i.Key()] {
		// Told twice, as by two alert servers, it is as bad as the worse of them says.
		if at := slices.IndexFunc(c.out, func(x Issue) bool { return x.Key() == i.Key() }); i.Level == Critical && c.out[at].Level != Critical {
			c.out[at] = i
		}
		return
	}
	c.seen[i.Key()] = true
	c.out = append(c.out, i)
}

// read decodes a fact, false when it is not there.
func (c *checker) read(key string, into any) bool {
	v, ok := c.in.Facts[key]
	return ok && json.Unmarshal(v, into) == nil
}

func (c *checker) rows(key string) []map[string]any {
	var rows []map[string]any
	c.read(key, &rows)
	return rows
}

func text(m map[string]any, k string) string { s, _ := m[k].(string); return s }
func num(m map[string]any, k string) float64 { n, _ := m[k].(float64); return n }

// inUse tells whether the device should be up: the statuses for one that is not there yet, is
// being set up, or is on its way out, say that it may not be.
func (c *checker) inUse() bool { return c.in.Status == "active" || c.in.Status == "failed" }

// silent tells whether a way has not answered twice in a row, or not at all because the machine is
// off: the load, the memory and the temperatures it gave last say nothing of now. Once is a
// network that hiccuped, and no reason to close a fault and open it again five minutes later. A
// full disk is as full as it was, and so stays.
func (c *checker) silent(code string, run *Run) bool {
	if run == nil || run.Outcome != "failed" {
		return false
	}
	var state string
	off := code == NoSSH && (c.in.TurnedOff || c.read("bmc.power_state", &state) && state == "off")
	return off || c.twice(code)
}

// twice is whether a way got no answer twice in a row. What was critical for it stays so while it fails: the run
// before the last may have been deleted since, as the short ones are after a day.
func (c *checker) twice(code string) bool {
	return c.in.Silent[code] || c.in.Open[Issue{Code: code}.Key()] == Critical
}

// starting is whether a fault is only that of a machine that was told to start or to restart, which is off and
// silent for a while. One that was a fault before stays one until it is over: closed as soon as someone tried, it was
// told as resolved, and the machine that did not start was a new fault ten minutes later.
func (c *checker) starting(i Issue) bool {
	return c.in.Starting && c.in.Open[i.Key()] == ""
}

// reach is whether the device answers.
func (c *checker) reach() {
	if !c.in.Collected || !c.inUse() {
		return
	}
	var state string
	c.read("bmc.power_state", &state)
	for _, w := range []struct {
		code string
		run  *Run
	}{{NoSSH, c.in.SSH}, {NoBMC, c.in.BMC}, {NoSNMP, c.in.SNMP}} {
		if w.run == nil || w.run.Outcome != "failed" || w.run.Class == "reach_unconfirmed" {
			// What waits for an admin was never tried: nothing is known to be wrong.
			continue
		}
		silent := w.run.Silent()
		if silent && (w.code != NoBMC && (c.in.TurnedOff || c.starting(Issue{Code: w.code})) || w.code == NoBMC && c.in.BMCRestarting) {
			continue
		}
		i := Issue{Code: w.code, Level: Warning, Detail: w.run.Class}
		// A server that does not answer twice in a row is down, or as good as. Once is a
		// network that hiccuped, and a refused sign-in is a machine that is up.
		// The same of a switch or PDU that SNMP is the only way to. Not of one that never answered:
		// over SNMP a wrong community gets silence too.
		if silent && c.twice(w.code) && (w.code == NoSSH || w.code == NoSNMP && c.in.SNMPAnswered && c.in.SSH == nil && c.in.BMC == nil) {
			i.Level = Critical
		}
		c.add(i)
	}
	if c.in.Status == "active" && !c.in.TurnedOff && !c.starting(Issue{Code: PoweredOff}) && state == "off" {
		c.add(Issue{Code: PoweredOff, Level: Critical})
	}
}

// clusters are the nodes that are down and the alerts that fire. A node that someone set aside is as
// they want it, and is no fault while it works; one that is down besides is only worth a look.
func (c *checker) clusters() {
	if !c.inUse() {
		return
	}
	for _, n := range c.in.Nodes {
		if n.State == model.NodeDown || n.State != model.NodeFiring && len(n.About.Pressure) > 0 {
			// Turned off or restarted from here, it cannot answer its cluster either.
			if n.State == model.NodeDown && (c.in.TurnedOff || c.starting(Issue{Code: ClusterNode, Subject: n.Cluster})) {
				continue
			}
			i := Issue{Code: ClusterNode, Subject: n.Cluster, Level: Warning, Detail: n.Says}
			if n.Reason != "" {
				i.Detail += ": " + n.Reason
			}
			if n.State == model.NodeDown && !n.About.Drained {
				i.Level = Critical
			}
			c.add(i)
		}
		// One issue for all alerts of one name, as for a full disk and another full disk, told by the
		// worst of them, which is the first.
		named := map[string]int{}
		for _, a := range n.About.Alerts {
			named[a.Name]++
		}
		for _, a := range n.About.Alerts {
			// An info is for looking at.
			if a.Level == "" {
				continue
			}
			i := Issue{Code: ClusterAlert, Subject: a.Name, Level: a.Level, Detail: a.Summary}
			if more := named[a.Name] - 1; more > 0 {
				i.Detail = strings.TrimSpace(fmt.Sprintf("%s (+%d)", a.Summary, more))
			}
			c.add(i)
		}
	}
}

// levelOf is the level for the words BMCs and disks use.
func levelOf(status string) string {
	switch status {
	case "warning":
		return Warning
	case "critical":
		return Critical
	}
	return ""
}

// hardware is what the parts say of themselves.
func (c *checker) hardware() {
	named := false
	for _, s := range append(c.rows("bmc.sensors"), c.rows("snmp.sensors")...) {
		if l := levelOf(text(s, "status")); l != "" {
			named = true
			i := Issue{Code: Sensor, Subject: text(s, "name"), Level: l, Unit: text(s, "unit")}
			if v, ok := s["value"].(float64); ok {
				i.Value = &v
			}
			c.add(i)
		}
	}
	for _, p := range c.rows("bmc.psus") {
		if l := levelOf(text(p, "state")); l != "" {
			named = true
			c.add(Issue{Code: PSU, Subject: text(p, "name"), Level: l})
		}
	}
	for _, m := range c.rows("bmc.dimms") {
		if l := levelOf(text(m, "health")); l != "" {
			named = true
			c.add(Issue{Code: Module, Subject: text(m, "name"), Level: l, Detail: text(m, "part_number")})
		}
	}
	for _, g := range c.rows("bmc.gpus") {
		if l := levelOf(text(g, "health")); l != "" {
			named = true
			c.add(Issue{Code: GPUFault, Subject: text(g, "name"), Level: l, Detail: text(g, "model")})
		}
	}
	// One disk is one fault, also when the operating system, the RAID controller and the BMC all say
	// it: the serial tells that they speak of the same one. The name of the first of them stays, with
	// what it says, at the worst of the levels.
	serial := map[string]string{}
	for _, d := range c.rows("storage.disks") {
		serial[text(d, "name")] = text(d, "serial")
	}
	type disk struct {
		serial string
		issue  Issue
	}
	var disks []disk
	say := func(serial string, i Issue) {
		for n := range disks {
			if sameDisk(disks[n].serial, serial) {
				if i.Level == Critical {
					disks[n].issue.Level = Critical
				}
				return
			}
		}
		disks = append(disks, disk{serial, i})
	}
	for _, d := range c.rows("storage.smart") {
		i := Issue{Code: Drive, Subject: text(d, "name"), Level: Warning}
		switch {
		case text(d, "health") == "critical":
			i.Level, i.Detail = Critical, "smart"
		case num(d, "pending") > 0:
			// Sectors the disk could not read and waits to write again.
			v := num(d, "pending")
			i.Value, i.Detail = &v, "pending"
		case num(d, "wear_percent") >= 90:
			v := num(d, "wear_percent")
			i.Value, i.Unit, i.Detail = &v, "percent", "wear"
		default:
			continue
		}
		say(serial[i.Subject], i)
	}
	// The controllers that a fault below says more of than they do themselves.
	said := map[string]bool{}
	of := func(part string) {
		controller, _, _ := strings.Cut(part, "/")
		said[controller], named = true, true
	}
	for _, d := range c.rows("storage.raid_disks") {
		if l := levelOf(text(d, "health")); l != "" {
			i := Issue{Code: Drive, Subject: text(d, "name"), Level: l, Detail: text(d, "state")}
			if l == Warning {
				// It works, and says itself that it will not for long.
				i.Detail = "predicted"
			}
			of(i.Subject)
			say(text(d, "serial"), i)
		}
	}
	for _, d := range c.rows("bmc.drives") {
		if l := levelOf(text(d, "health")); l != "" {
			named = true
			say(text(d, "serial"), Issue{Code: Drive, Subject: text(d, "name"), Level: l, Detail: text(d, "model")})
		}
	}
	for _, d := range disks {
		c.add(d.issue)
	}
	for _, a := range append(c.rows("storage.arrays"), c.rows("storage.raid_arrays")...) {
		i := Issue{Code: Array, Subject: text(a, "name"), Detail: text(a, "state")}
		switch i.Detail {
		case "degraded", "inactive", "failed":
			i.Level = Critical
		case "rebuilding":
			v := num(a, "rebuild_percent")
			i.Level, i.Value, i.Unit = Warning, &v, "percent"
		default:
			// In a state that is not known here nothing is said of it, and what its controller or the
			// BMC says stands.
			continue
		}
		if strings.Contains(i.Subject, "/") {
			of(i.Subject)
		}
		c.add(i)
	}
	for _, r := range c.rows("storage.raid_controllers") {
		i := Issue{Code: RAIDController, Subject: text(r, "name"), Level: Warning}
		switch b := text(r, "battery"); {
		case b == "failed" || b == "degraded":
			// Writes are no longer kept in the cache, or are lost with the power.
			i.Detail = "battery_" + b
		case levelOf(text(r, "health")) != "" && !said[i.Subject]:
			i.Level, i.Detail = levelOf(text(r, "health")), "health"
		default:
			continue
		}
		named = true
		c.add(i)
	}
	// The BMC's word for the whole machine, when nothing above says which part it means.
	var h string
	if c.read("bmc.health", &h) && !named {
		if l := levelOf(h); l != "" {
			c.add(Issue{Code: BMCHealth, Level: l})
		}
	}
}

// sameDisk tells whether two serials are of one disk: a BMC gives the first part of the serial some SAS
// disks have, and pads others. One that is missing is like no other.
func sameDisk(a, b string) bool {
	a, b = strings.ToLower(strings.TrimSpace(a)), strings.ToLower(strings.TrimSpace(b))
	if len(a) > len(b) {
		a, b = b, a
	}
	return a != "" && (a == b || len(a) >= 8 && strings.HasPrefix(b, a))
}

// Past is the level of a reading against two limits, and the limit it is past; a limit of 0 is none. was is the
// level it had until now, empty for none: that one holds until the reading is as far as back under its limit.
func Past(v, warn, crit, back float64, was string) (level string, limit float64) {
	switch {
	case crit > 0 && (v >= crit || was == Critical && v > crit-back):
		return Critical, crit
	case warn > 0 && (v >= warn || was != "" && v > warn-back):
		return Warning, warn
	}
	return "", 0
}

// reading adds the fault of a reading that is past its limits.
func (c *checker) reading(i Issue, v, warn, crit, back float64) {
	level, limit := Past(v, warn, crit, back, c.in.Open[Issue{Code: i.Code, Subject: Short(i.Subject)}.Key()])
	if level == "" {
		return
	}
	i.Level, i.Value, i.Limit = level, &v, &limit
	c.add(i)
}

// fixedFS are filesystems that are full by design: images mounted to be read.
var fixedFS = map[string]bool{"squashfs": true, "iso9660": true, "udf": true, "erofs": true, "cramfs": true}

// readings are the numbers that went past a limit.
func (c *checker) readings() {
	l := c.in.Limits
	for _, f := range c.rows("storage.filesystems") {
		used, free := num(f, "used_bytes"), num(f, "available_bytes")
		if fixedFS[text(f, "fstype")] || used+free <= 0 {
			continue
		}
		// As df works it out: of what users can have, without the part kept for root.
		pct := 100 * used / (used + free)
		c.reading(Issue{Code: Filesystem, Subject: text(f, "mount"), Unit: "percent"}, pct, l.DiskWarning, l.DiskCritical, l.RecoverPercent)
	}
	var used, total float64
	if !c.silent(NoSSH, c.in.SSH) && c.read("memory.used_bytes", &used) && c.read("memory.total_bytes", &total) && total > 0 {
		c.reading(Issue{Code: Memory, Unit: "percent"}, 100*used/total, l.MemoryWarning, 0, l.RecoverPercent)
	}
	var inlet float64
	if !c.silent(NoBMC, c.in.BMC) && c.read("bmc.inlet_temp_c", &inlet) {
		c.reading(Issue{Code: Inlet, Unit: "celsius"}, inlet, l.InletWarning, l.InletCritical, l.RecoverC)
	}
}

// gpus are NVIDIA's, as nvidia-smi and the PCI bus have them.
func (c *checker) gpus() {
	state := c.rows("gpu.state")
	for _, g := range state {
		name := fmt.Sprintf("GPU %d", int(num(g, "index")))
		if t := num(g, "temperature_c"); t > 0 && !c.silent(NoSSH, c.in.SSH) {
			c.reading(Issue{Code: GPUTemp, Subject: name, Unit: "celsius"}, t, c.in.Limits.GPUWarning, c.in.Limits.GPUCritical, c.in.Limits.RecoverC)
		}
		if e := num(g, "ecc_errors"); e > 0 {
			c.add(Issue{Code: GPUECC, Subject: name, Level: Critical, Value: &e})
		}
		if w, full := num(g, "pcie_width"), num(g, "pcie_width_max"); w > 0 && full > w {
			c.add(Issue{Code: GPULink, Subject: name, Level: Warning, Value: &w, Detail: fmt.Sprintf("x%d", int(full))})
		}
	}
	// Cards on the bus that the driver does not list. Where it lists none they count when it did
	// before (gpu.count is what it said last): a driver that was never installed is no fault, and
	// the facts say so, but one that stopped answering takes every card with it.
	var onBus []string
	for _, d := range c.rows("pci.devices") {
		if text(d, "vendor_id") == "10de" && strings.HasPrefix(text(d, "class_id"), "03") {
			onBus = append(onBus, text(d, "slot"))
		}
	}
	var before float64
	c.read("gpu.count", &before)
	v := float64(len(onBus) - len(state))
	switch i := (Issue{Code: GPULost, Level: Critical, Value: &v}); {
	case len(onBus) <= len(state):
	case len(state) > 0:
		// Which: whoever goes to the machine has to know the card to pull.
		i.Detail = strings.Join(c.unlisted(onBus, state), ", ")
		c.add(i)
	case before > 0:
		// Once may be a command that took too long.
		if !c.in.GPUsGone && c.in.Open[i.Key()] != Critical {
			i.Level = Warning
		}
		c.add(i)
	}
}

// unlisted are the slots on the bus of the cards the driver does not list, or none when it cannot
// be told of every card it lists in which slot it is.
func (c *checker) unlisted(onBus []string, state []map[string]any) []string {
	slots := map[string]string{}
	for _, g := range c.rows("gpu.devices") {
		slots[text(g, "uuid")] = text(g, "pci_slot")
	}
	listed := map[string]bool{}
	for _, g := range state {
		s := slots[text(g, "uuid")]
		if !slices.Contains(onBus, s) {
			return nil
		}
		listed[s] = true
	}
	var out []string
	for _, s := range onBus {
		if s != "" && !listed[s] {
			out = append(out, s)
		}
	}
	return out
}

// linkKinds are the classes of PCI devices whose bandwidth somebody bought: storage, network and accelerators. Of
// NVIDIA's cards their driver says it (GPULink).
var linkKinds = []string{"01", "02", "03", "12"}

// ports are links that should be up.
func (c *checker) ports() {
	class := map[string]map[string]any{}
	for _, d := range c.rows("pci.devices") {
		class[text(d, "slot")] = d
	}
	for _, l := range c.rows("pci.links") {
		d := class[text(l, "slot")]
		if now, full := num(l, "width"), num(l, "width_max"); d != nil && now > 0 && now < full && text(d, "vendor_id") != "10de" && slices.Contains(linkKinds, text(d, "class_id")[:min(2, len(text(d, "class_id")))]) {
			c.add(Issue{Code: PCILink, Subject: text(l, "slot"), Level: Warning, Value: &now, Detail: fmt.Sprintf("x%d", int(full))})
		}
	}
	// A switch's port that someone turned off is down on purpose.
	off := map[string]bool{}
	for _, p := range c.rows("switch.ports") {
		off[text(p, "port")] = text(p, "admin_state") == "down"
	}
	for _, p := range c.rows("net.interfaces") {
		name := text(p, "name")
		if off[name] {
			continue
		}
		if strings.EqualFold(text(p, "state"), "down") && slices.Contains(c.in.Wired, name) {
			c.add(Issue{Code: Link, Subject: name, Level: Warning})
		}
	}
	for _, p := range c.rows("ib.ports") {
		// The cable is live and the port is not: no subnet manager answers on that fabric.
		if text(p, "physical_state") == "LinkUp" && text(p, "state") != "Active" && text(p, "link_layer") != "Ethernet" {
			c.add(Issue{Code: IBPort, Subject: text(p, "port"), Level: Warning, Detail: text(p, "state")})
		}
	}
}

// system is the operating system's own troubles.
func (c *checker) system() {
	var stuck []string
	if c.read("system.stuck", &stuck) && !c.silent(NoSSH, c.in.SSH) {
		for _, tool := range stuck {
			i := Issue{Code: ToolStuck, Subject: tool, Level: Warning}
			if tool == "nvidia-smi" {
				// Every job on the GPUs hangs with it.
				i.Level = Critical
			}
			c.add(i)
		}
	}
	var hung []string
	if c.read("storage.hung_mounts", &hung) && !c.silent(NoSSH, c.in.SSH) {
		for _, mount := range hung {
			i := Issue{Code: MountHung, Subject: mount, Level: Critical}
			// Whose server to look at.
			for _, f := range c.rows("storage.filesystems") {
				if text(f, "mount") == mount {
					i.Detail = text(f, "source")
				}
			}
			c.add(i)
		}
	}
	for _, s := range c.rows("services.failed") {
		i := Issue{Code: Service, Subject: text(s, "name"), Level: Warning, Detail: text(s, "description")}
		// systemd gives a service without a description its name as one.
		if i.Detail == i.Subject {
			i.Detail = ""
		}
		c.add(i)
	}
	for _, t := range c.rows("tls.certificates") {
		from, e1 := time.Parse(time.RFC3339, text(t, "issued"))
		to, e2 := time.Parse(time.RFC3339, text(t, "expires"))
		if e1 != nil || e2 != nil || c.in.Now.IsZero() {
			continue
		}
		left := to.Sub(c.in.Now)
		// Begun days count, so that the last one is a day left and not none.
		days := math.Ceil(left.Hours() / 24)
		switch {
		case left <= 0:
			c.add(Issue{Code: Certificate, Subject: text(t, "endpoint"), Level: Warning, Detail: "expired"})
		case days <= c.in.Limits.CertificateDays && left < to.Sub(from)/4:
			// One made for a week is renewed within it: that it has days left is not a fault.
			c.add(Issue{Code: Certificate, Subject: text(t, "endpoint"), Level: Warning, Value: &days, Detail: "soon"})
		}
	}
	var off float64
	if c.read("time.offset_seconds", &off) && (off >= 1 || off <= -1) {
		c.add(Issue{Code: Clock, Level: Warning, Value: &off, Unit: "seconds"})
		return
	}
	var synced bool
	if c.read("time.synchronized", &synced) && !synced {
		c.add(Issue{Code: Clock, Level: Warning})
	}
}

// Worst is the state of a device in one word from its faults: critical, warning, or ok when there
// are none and something is known of it. A device nothing is known of is unknown, not ok. One that
// is recorded as failed is critical whether or not anything is read of it: someone has seen it.
func Worst(levels []string, known, failed bool) string {
	switch {
	case failed, slices.Contains(levels, Critical):
		return Critical
	case slices.Contains(levels, Warning):
		return Warning
	case known:
		return "ok"
	}
	return "unknown"
}
