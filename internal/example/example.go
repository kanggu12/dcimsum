// Package example makes up what the machines of the example installation say of themselves, so
// that someone who starts with the example sees a server room at work: loads that rise and fall,
// graphs, a few faults, and records that do not agree with what is there.
//
// The machines do not exist. Their addresses are from the ranges kept for documentation, which
// lead nowhere, so nothing is sent to them: the collector asks this package in their place.
// Every number comes from the device's name and the time, and from nothing else: the same device
// at the same time always says the same, which makes pictures and tests repeatable.
package example

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/facts"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// World is the machines of the example and the cables between them.
type World struct {
	// made tells whether a device is one the example created: a device of the person's own is
	// never answered for, whatever its address.
	made func(ctx context.Context, id int64) bool
	// peers are the other ends of each device's cables by port name.
	peers map[string]map[string]end
	// kinds are the kind and model of each device, for the traffic of the one at the other end.
	kinds map[string]machine
	// outlets are the machines in the outlets of each PDU by the outlet's name, with their inlet.
	outlets map[string]map[string]end
	// behind are the machines whose BMCs are behind a port of the management switch, by way of a
	// small switch nobody recorded.
	behind map[string][]string
	// orders are what the machines were told since the server started.
	orders orders
	// out are the nodes of its clusters that dcimsum took out of work (drain.go).
	out outOfWork
	// st is the installation it is in, for the clusters; nil until Know.
	st *store.Store
	// closeStep and farStep are the time between two readings of the weeks that Load makes up, and rest is called
	// between them where Fill does that part of it (Later).
	closeStep, farStep time.Duration
	rest               func()
}

// unrecorded are cables no one has put on record, and that LLDP does not tell of either: what is
// at their ends is known only from the MAC addresses the switches have learned.
var unrecorded = func() map[end]end {
	out := map[end]end{}
	for i := range 6 {
		name := "st0" + strconv.Itoa(i+1)
		out[end{name, "eth0"}] = end{"leaf-a0" + strconv.Itoa(7+i/3), "Ethernet" + strconv.Itoa(21+i%3)}
		out[end{name, bmcPort}] = end{managementSwitch, "Ethernet" + strconv.Itoa(17+i)}
	}
	return out
}()

const (
	// bmcPort is the port of a machine's BMC.
	bmcPort          = "bmc"
	managementSwitch = "mgmt-sw"
)

// end is one end of a cable.
type end struct{ device, port string }

// documentation are the ranges of addresses kept for examples (RFC 5737 and RFC 3849).
var documentation = []netip.Prefix{
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("2001:db8::/32"),
}

// New reads the machines and cables from the example's file. made says which devices it created.
func New(file []byte, made func(ctx context.Context, id int64) bool) (*World, error) {
	var doc struct {
		Devices []struct{ Name, Kind, Model, Rack string } `json:"devices"`
		Cables  []struct {
			Kind string
			A, B struct{ Device, Port string }
		} `json:"cables"`
	}
	if err := json.Unmarshal(file, &doc); err != nil {
		return nil, fmt.Errorf("the example data: %w", err)
	}
	w := &World{made: made, peers: map[string]map[string]end{}, kinds: map[string]machine{}, outlets: map[string]map[string]end{}, behind: map[string][]string{},
		orders: orders{told: map[int64]*told{}, pace: time.Second}, closeStep: closeStep, farStep: farStep}
	racks := map[string][]string{}
	for _, d := range doc.Devices {
		w.kinds[d.Name] = machineOf(d.Name, d.Kind, d.Model)
		racks[d.Rack] = append(racks[d.Rack], d.Name)
	}
	join := func(from, to end) {
		if w.peers[from.device] == nil {
			w.peers[from.device] = map[string]end{}
		}
		w.peers[from.device][from.port] = to
	}
	// A patch panel passes the link on: what is plugged into its front port 3 sees what is plugged
	// into its rear port 3, as LLDP does through a real one. Its own ports see nothing.
	panels := map[string]bool{}
	for _, d := range doc.Devices {
		panels[d.Name] = d.Kind == "patch_panel"
	}
	wired := map[end]end{}
	for _, c := range doc.Cables {
		// One whose other end is not on record leads to no machine.
		if c.B.Device == "" {
			continue
		}
		a, b := end{c.A.Device, c.A.Port}, end{c.B.Device, c.B.Port}
		// A power cord carries no traffic: the power supplies of a switch were listed as busy
		// ports of it.
		if c.Kind == "power" {
			w.plug(a, b)
			continue
		}
		wired[a], wired[b] = b, a
	}
	beyond := func(e end) (end, bool) {
		// No more panels in a row than there are cables: a loop of them leads nowhere.
		for range len(wired) + 1 {
			if !panels[e.device] {
				return e, true
			}
			next, ok := wired[end{e.device, mate(e.port)}]
			if !ok {
				return end{}, false
			}
			e = next
		}
		return end{}, false
	}
	for a, b := range wired {
		if panels[a.device] {
			continue
		}
		if far, ok := beyond(b); ok {
			join(a, far)
		}
	}
	for a, b := range unrecorded {
		if _, ok := w.kinds[a.device]; ok {
			join(a, b)
			join(b, a)
		}
	}
	w.wire(racks)
	return w, nil
}

// mate is the other port of a patch panel's pair: R3 for F3, F3 for R3.
func mate(port string) string {
	switch {
	case strings.HasPrefix(port, "F"):
		return "R" + port[1:]
	case strings.HasPrefix(port, "R"):
		return "F" + port[1:]
	}
	return ""
}

// Covers tells whether a device is one of these machines: the example made it, it is of a kind
// that can answer, and each address it has leads nowhere. One given a real address since is a
// real device, and is collected from like any other.
func (w *World) Covers(ctx context.Context, d *model.Device) bool {
	return Answers(d) && w.made(ctx, d.ID)
}

// Answers is Covers without asking who made the device, for the moment it is made.
func Answers(d *model.Device) bool {
	// A PDU, a UPS and a cooling unit say something over SNMP only.
	if d.Kind != "server" && d.Kind != "storage" && d.Kind != "switch" && (!snmpOnly(d.Kind) || !d.SNMPEnabled) {
		return false
	}
	any := false
	for _, a := range []*string{d.HostIP, d.BMCAddress, d.SNMPAddress} {
		if a == nil || *a == "" {
			continue
		}
		ip, err := netip.ParseAddr(*a)
		if at, aerr := netip.ParseAddrPort(*a); aerr == nil && a == d.SNMPAddress {
			ip, err = at.Addr(), nil
		}
		if err != nil || !forExamples(ip) {
			return false
		}
		any = true
	}
	return any
}

func forExamples(ip netip.Addr) bool {
	for _, p := range documentation {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// noAnswer says that nothing answered, at the address when there is one.
func noAnswer(address *string) string {
	if a := text(address); a != "" {
		return "no answer from " + a
	}
	return "no answer"
}

// Read is what a machine says over SSH, through its BMC or over SNMP at a time.
func (w *World) Read(d *model.Device, source string, scope collect.Scope, at time.Time) (*collect.Result, error) {
	m := w.machineAt(d, at)
	if source != collect.SourceBMC && m.silent() || source != collect.SourceSNMP && snmpOnly(m.kind) {
		return nil, collect.Errorf(collect.Unreachable, "%s: %s", source, noAnswer(d.HostIP))
	}
	if source == collect.SourceBMC && m.bmcAway {
		return nil, collect.Errorf(collect.Unreachable, "%s", noAnswer(d.BMCAddress))
	}
	res := &collect.Result{Missing: map[string]string{}, SudoUsed: source == collect.SourceSSH && m.kind != "switch"}
	switch source {
	case collect.SourceSNMP:
		w.overSNMP(m, d, at, scope, res)
	case collect.SourceSSH:
		res.Facts = w.sshState(m, at)
		if scope == collect.Full {
			w.sshInventory(m, d, at, res)
		}
	default:
		res.Facts = w.bmcState(m, at)
		res.Events = m.logOf(at)
		if scope == collect.Full {
			w.bmcInventory(m, d, at, res)
		}
	}
	// The raw output says what it is, so that nobody takes it for a machine's own words.
	raw, err := json.MarshalIndent(res.Facts, "", "  ")
	if err != nil {
		return nil, err
	}
	res.Raw = []byte("# Example data. This machine does not exist: dcimsum made these readings up.\n" + string(raw) + "\n")
	return res, nil
}

// Facts are the readings of a machine at a time and nothing else of it, for the graphs of the
// time before the example was loaded; nil when the machine said nothing then.
func (w *World) Facts(d *model.Device, source string, at time.Time) map[string]any {
	m := w.machineAt(d, at)
	switch {
	case source == collect.SourceBMC:
		return w.bmcState(m, at)
	case m.silent():
		return nil
	case source == collect.SourceSSH:
		return w.sshState(m, at)
	}
	f := w.snmpState(m, at)
	if has(d, collect.SourceSSH) {
		// What both can tell is told over SSH, as the collector has it.
		for _, k := range facts.Shared() {
			delete(f, k)
		}
	}
	return f
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// The faults of the example, by the machine that has them: enough for every page to have
// something to show, and few enough for the rest to read as healthy.
const (
	fullDisk    = "cn005"
	recordedBad = "cn007"
	deadService = "cn012"
	wrongCable  = "cn015"
	hung        = "cn019"
	offline     = "cn023"
	deadPSU     = "cn017"
	dyingDisk   = "cn009"
	otherSerial = "cn041"
	lateClock   = "cn044"
	warmInlet   = "cn050"
	deadPort    = "cn046"
	lostGPU     = "gpu03"
	hotGPU      = "gpu05"
	otherName   = "gpu06"
	narrowGPU   = "gpu07"
	rebuilding  = "st03"
	stoppedFan  = "spine2"
	oldCert     = "st02"
	failedRAID  = "cn027"
	oldBattery  = "cn033"
	badCable    = "cn021"
	fillingDisk = "st01"
)

// raided tells whether a machine's data is behind a RAID controller.
func (m machine) raided() bool { return m.name == failedRAID || m.name == oldBattery }

// off tells whether the machine has no power.
func (m machine) off() bool { return m.isOff }

// silent tells whether the machine does not answer over SSH.
func (m machine) silent() bool { return m.isOff || m.hangs || m.starting }

// machine is what a device of the example is made of.
type machine struct {
	name string
	// kind is compute, gpu, storage, switch, pdu, ups or cooling.
	kind string
	seed uint64
	// The sizes the readings are shares of.
	cores  int
	memory int64
	gpus   int
	drives int
	// What it draws with nothing to do and with everything at work, without its GPUs.
	idleWatts, fullWatts float64
	// isOff and hangs are how the machine was found, until it is told something; started is
	// when it was last told to start, starting whether it still does, and bmcAway whether its
	// BMC does.
	isOff, hangs, starting, bmcAway bool
	started                         time.Time
}

const gib = 1 << 30

// machineOf is the machine with a name, a kind and a model. A device someone renamed is another
// machine of the same make.
func machineOf(name, kind, modelName string) machine {
	m := machine{name: name, kind: "compute", seed: seedOf(name), cores: 64, memory: 512 * gib, drives: 2, idleWatts: 215, fullWatts: 760,
		isOff: name == recordedBad || name == offline, hangs: name == hung}
	switch {
	case kind == "switch":
		m.kind, m.cores, m.memory, m.drives, m.idleWatts, m.fullWatts = "switch", 4, 16*gib, 1, 140, 190
	case snmpOnly(kind):
		m.kind, m.cores, m.memory, m.drives, m.idleWatts, m.fullWatts = kind, 0, 0, 0, 0, 0
	case kind == "storage":
		m.kind, m.cores, m.memory, m.drives, m.idleWatts, m.fullWatts = "storage", 32, 256*gib, 24, 380, 620
	case strings.HasSuffix(modelName, "G"):
		m.kind, m.cores, m.memory, m.gpus, m.drives, m.idleWatts, m.fullWatts = "gpu", 96, 1024*gib, 8, 4, 780, 1650
	}
	return m
}
