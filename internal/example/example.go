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
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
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
	// orders are what the machines were told since the server started.
	orders orders
}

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
		Devices []struct{ Name, Kind, Model string } `json:"devices"`
		Cables  []struct {
			Kind string
			A, B struct{ Device, Port string }
		} `json:"cables"`
	}
	if err := json.Unmarshal(file, &doc); err != nil {
		return nil, fmt.Errorf("the example data: %w", err)
	}
	w := &World{made: made, peers: map[string]map[string]end{}, kinds: map[string]machine{}, orders: orders{told: map[int64]*told{}, pace: time.Second}}
	for _, d := range doc.Devices {
		w.kinds[d.Name] = machineOf(d.Name, d.Kind, d.Model)
	}
	join := func(from, to end) {
		if w.peers[from.device] == nil {
			w.peers[from.device] = map[string]end{}
		}
		w.peers[from.device][from.port] = to
	}
	for _, c := range doc.Cables {
		// One whose other end is not on record leads to no machine, and a power cord carries no
		// traffic: the power supplies of a switch were listed as busy ports of it.
		if c.B.Device == "" || c.Kind == "power" {
			continue
		}
		a, b := end{c.A.Device, c.A.Port}, end{c.B.Device, c.B.Port}
		join(a, b)
		join(b, a)
	}
	return w, nil
}

// Covers tells whether a device is one of these machines: the example made it, it is of a kind
// that can answer, and each address it has leads nowhere. One given a real address since is a
// real device, and is collected from like any other.
func (w *World) Covers(ctx context.Context, d *model.Device) bool {
	return Answers(d) && w.made(ctx, d.ID)
}

// Answers is Covers without asking who made the device, for the moment it is made.
func Answers(d *model.Device) bool {
	if d.Kind != "server" && d.Kind != "storage" && d.Kind != "switch" {
		return false
	}
	any := false
	for _, a := range []*string{d.HostIP, d.BMCAddress} {
		if a == nil || *a == "" {
			continue
		}
		ip, err := netip.ParseAddr(*a)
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

// Read is what a machine says over SSH or through its BMC at a time.
func (w *World) Read(d *model.Device, source string, scope collect.Scope, at time.Time) (*collect.Result, error) {
	m := w.machineAt(d, at)
	if source == collect.SourceSSH && m.silent() {
		return nil, collect.Errorf(collect.Unreachable, "ssh: no answer from %s", text(d.HostIP))
	}
	if source == collect.SourceBMC && m.bmcAway {
		return nil, collect.Errorf(collect.Unreachable, "no answer from %s", text(d.BMCAddress))
	}
	res := &collect.Result{Missing: map[string]string{}, SudoUsed: source == collect.SourceSSH && m.kind != "switch"}
	if source == collect.SourceSSH {
		res.Facts = w.sshState(m, at)
		if scope == collect.Full {
			w.sshInventory(m, d, at, res)
		}
	} else {
		res.Facts = w.bmcState(m, at)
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
	if source == collect.SourceSSH {
		if m.silent() {
			return nil
		}
		return w.sshState(m, at)
	}
	return w.bmcState(m, at)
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
	oldCert     = "st02"
)

// off tells whether the machine has no power.
func (m machine) off() bool { return m.isOff }

// silent tells whether the machine does not answer over SSH.
func (m machine) silent() bool { return m.isOff || m.hangs || m.starting }

// machine is what a device of the example is made of.
type machine struct {
	name string
	// kind is compute, gpu, storage or switch.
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
	case kind == "storage":
		m.kind, m.cores, m.memory, m.drives, m.idleWatts, m.fullWatts = "storage", 32, 256*gib, 24, 380, 620
	case strings.HasSuffix(modelName, "G"):
		m.kind, m.cores, m.memory, m.gpus, m.drives, m.idleWatts, m.fullWatts = "gpu", 96, 1024*gib, 8, 4, 780, 1650
	}
	return m
}
