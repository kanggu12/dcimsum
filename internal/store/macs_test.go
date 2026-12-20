package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/facts"
	"github.com/kanggu12/dcimsum/internal/model"
)

// ran stores a run of a device that saw what is given.
func ran(t *testing.T, s *Store, id int64, source, outcome string, obs *Observation) {
	t.Helper()
	ctx := context.Background()
	if obs != nil {
		obs.Owned = func(k string) bool { return facts.OwnedBy(source, k) }
		obs.Partial = obs.Partial || outcome == "partial"
	}
	write(t, s, func(tx *sql.Tx) error {
		run, err := s.StartRun(ctx, tx, id, source, "full", nil)
		if err != nil {
			return err
		}
		class := ""
		if outcome == "failed" {
			class = "timeout"
		}
		return s.FinishRun(ctx, tx, run, id, source, obs, outcome, class, "", 10)
	})
}

// add makes a device.
func add(t *testing.T, s *Store, name, kind string, change func(in *model.DeviceInput)) int64 {
	t.Helper()
	in := device(name)
	in.Kind = kind
	if change != nil {
		change(&in)
	}
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) { id, err = s.CreateDevice(context.Background(), tx, &in, false); return })
	return id
}

// nic is a row of net.interfaces, as much of it as the store looks at.
func nic(name, kind, master, mac string) map[string]any {
	return map[string]any{"name": name, "kind": kind, "master": master, "mac": mac}
}

// host stores what SSH sees of a server with these interfaces.
func host(t *testing.T, s *Store, id int64, nics ...map[string]any) {
	t.Helper()
	var list []any
	var addrs []model.ObservedAddress
	for _, n := range nics {
		list = append(list, n)
		addrs = append(addrs, model.ObservedAddress{Interface: n["name"].(string), MAC: n["mac"].(string)})
	}
	ran(t, s, id, "ssh", "ok", &Observation{Facts: map[string]any{"net.interfaces": list}, Addresses: addrs})
}

// learns stores what SNMP sees of a switch: "Eth1=aa,bb Eth2=cc" are the addresses at its ports.
func learns(t *testing.T, s *Store, id int64, ports string, more func(obs *Observation)) {
	t.Helper()
	obs := &Observation{Facts: map[string]any{"switch.macs": []any{}}, MACs: []model.ObservedMAC{}}
	for _, p := range strings.Fields(ports) {
		port, list, _ := strings.Cut(p, "=")
		for m := range strings.SplitSeq(list, ",") {
			obs.MACs = append(obs.MACs, model.ObservedMAC{Port: port, MAC: mac(m), VLAN: 10})
		}
	}
	if more != nil {
		more(obs)
	}
	ran(t, s, id, "snmp", "ok", obs)
}

// mac writes the letters of a test as an address.
func mac(s string) string { return fmt.Sprintf("02:00:00:00:%x:%x", s[0], s[1]) }

// where is the links in words.
func where(t *testing.T, s *Store, device int64) string {
	t.Helper()
	links, err := s.MACLinks(context.Background(), s.Read(), device)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range links {
		out = append(out, fmt.Sprintf("%s %s: %s %s", l.SwitchName, l.Port, l.DeviceName, strings.Join(l.Interfaces, "+")))
	}
	return strings.Join(out, "; ")
}

func TestMACLinks(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	leaf, spine := add(t, s, "leaf", "switch", nil), add(t, s, "spine", "switch", nil)
	web, db, vm, bonded := add(t, s, "web", "server", nil), add(t, s, "db", "server", nil), add(t, s, "vm", "server", nil), add(t, s, "bonded", "server", nil)
	host(t, s, web, nic("eno1", "", "", mac("w1")), nic("eno2", "", "", mac("w2")), nic("eno1.10", "vlan", "", mac("w1")))
	host(t, s, db, nic("eno1", "", "br0", mac("d1")), nic("br0", "bridge", "", mac("d1")))
	host(t, s, vm, nic("ens3", "", "", mac("v1")))
	host(t, s, bonded, nic("eno1", "", "bond0", mac("b1")), nic("eno2", "", "bond0", mac("b2")), nic("bond0", "bond", "", mac("b1")))
	ran(t, s, db, "redfish", "ok", &Observation{Facts: map[string]any{"bmc.mac": strings.ToUpper(mac("m1"))}})

	// The spine sees everything behind one port; the leaf sees each where it is. A stranger is
	// behind the port of db, as the virtual machines on it are.
	learns(t, s, leaf, "Eth1=w1 Eth2=d1,xx Eth3=b1 Eth4=m1 Eth9=zz", nil)
	learns(t, s, spine, "Eth1=w1,d1,xx,b1,m1 Eth2=w2", nil)
	if got, want := where(t, s, 0), "leaf Eth1: web eno1; leaf Eth2: db eno1; leaf Eth3: bonded eno1+eno2; leaf Eth4: db bmc; spine Eth2: web eno2"; got != want {
		t.Errorf("links %q\nwant  %q", got, want)
	}
	// Asked for one device, from either side, the answer is the same part of it.
	if got := where(t, s, web); got != "leaf Eth1: web eno1; spine Eth2: web eno2" {
		t.Errorf("links of web: %q", got)
	}
	if got := where(t, s, spine); got != "spine Eth2: web eno2" {
		t.Errorf("links of spine: %q", got)
	}

	// Two devices on record behind a port: a switch nobody recorded, or a virtual machine. Which
	// of them is plugged in is not known.
	learns(t, s, leaf, "Eth1=w1,v1 Eth2=d1", nil)
	if got := where(t, s, vm); got != "" {
		t.Errorf("a port with two devices: %q", got)
	}
	// An address two devices have tells neither apart.
	host(t, s, vm, nic("ens3", "", "", mac("d1")))
	if got := where(t, s, db); strings.Contains(got, "eno1") {
		t.Errorf("an address of two devices: %q", got)
	}
	host(t, s, vm, nic("ens3", "", "", mac("v1")))

	// LLDP names a neighbor at the port: it says more than this can.
	learns(t, s, leaf, "Eth1=w1 Eth2=d1", func(obs *Observation) {
		obs.Neighbors = []model.ObservedNeighbor{{LocalPort: "Eth1", SystemName: "web", PortID: "eno1"}, {LocalPort: "Eth2", ChassisID: mac("d1")}}
	})
	if got := where(t, s, leaf); got != "leaf Eth2: db eno1" {
		t.Errorf("beside LLDP: %q", got)
	}
	// A reading replaces the one before, and one without a table keeps it.
	ran(t, s, leaf, "snmp", "ok", &Observation{Facts: map[string]any{"uptime.seconds": 5}, Partial: true})
	if list, err := s.ListMACs(ctx, s.Read(), leaf, "eth2"); err != nil || len(list) != 1 || list[0].MAC != mac("d1") {
		t.Errorf("addresses: %v %v", list, err)
	}
	learns(t, s, leaf, "Eth10=w1 Eth2=d1", nil)
	list, err := s.ListMACs(ctx, s.Read(), leaf, "")
	if err != nil || len(list) != 2 || list[0].Port != "Eth2" || list[0].OwnerID == nil || *list[0].OwnerID != db || list[0].OwnerName != "db" || list[0].Interface != "eno1" {
		t.Errorf("addresses: %+v %v", list, err)
	}
}

// TestLearnedPorts is the table of ports and the proposed cables with what the MAC table says: less
// than LLDP, and told so.
func TestLearnedPorts(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	leaf := add(t, s, "leaf", "switch", nil)
	web, db, bonded := add(t, s, "web", "server", nil), add(t, s, "db", "server", nil), add(t, s, "bonded", "server", nil)
	host(t, s, web, nic("eno1", "", "", mac("w1")))
	host(t, s, db, nic("eno1", "", "", mac("d1")))
	host(t, s, bonded, nic("eno1", "", "bond0", mac("b1")), nic("eno2", "", "bond0", mac("b2")), nic("bond0", "bond", "", mac("b1")))
	learns(t, s, leaf, "Eth1=w1 Eth2=d1 Eth3=b1", nil)
	write(t, s, func(tx *sql.Tx) error {
		_, err := s.CreateCable(ctx, tx, &model.CableInput{Kind: "copper", Status: "connected", A: model.CableEnd{DeviceID: db, Port: "eno1"}, B: &model.CableEnd{DeviceID: leaf, Port: "Ethernet7"}})
		return err
	})
	ports := func(id int64) string {
		t.Helper()
		d, err := s.GetDevice(ctx, s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		list, err := s.DevicePorts(ctx, s.Read(), d, "", false)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range list {
			at := p.Port + " " + p.State
			for _, n := range p.Seen {
				at += " " + n.By + " " + n.DeviceName + ":" + n.Port
			}
			out = append(out, at)
		}
		return strings.Join(out, "; ")
	}
	if got, want := ports(leaf), "Eth1 learned mac web:eno1; Eth2 learned mac db:eno1; Eth3 learned mac bonded:; Ethernet7 unseen"; got != want {
		t.Errorf("ports of the switch %q\nwant %q", got, want)
	}
	// The cable on record is not called wrong by it.
	if got, want := ports(db), "eno1 unseen mac leaf:Eth2"; got != want {
		t.Errorf("ports of db %q, want %q", got, want)
	}
	if got, want := ports(bonded), "eno1, eno2 learned mac leaf:Eth3"; got != want {
		t.Errorf("ports of bonded %q, want %q", got, want)
	}
	links, err := s.CableLinks(ctx, s.Read(), 0)
	if err != nil {
		t.Fatal(err)
	}
	// Not for db, which has a cable, nor for the bond, of which either port may be the one.
	if got := told(links); got != "web eno1 - leaf Eth1; " || links[0].By != "mac" {
		t.Errorf("links: %q %v", got, links)
	}
	// LLDP sees the same link from the server: it is told once, by LLDP.
	ran(t, s, web, "ssh", "ok", &Observation{Facts: map[string]any{"lldp.neighbors": []any{}}, Partial: true, Neighbors: []model.ObservedNeighbor{{LocalPort: "eno1", SystemName: "leaf", PortID: "Ethernet1"}}})
	if links, _ = s.CableLinks(ctx, s.Read(), 0); len(links) != 1 || links[0].By != "lldp" {
		t.Errorf("links beside LLDP: %v", links)
	}
	if got := ports(web); got != "eno1 unrecorded own leaf:Ethernet1" {
		t.Errorf("ports of web beside LLDP: %q", got)
	}
}

// TestCableByItsAddress records the cable a MAC table told of: from then on the table says that it
// is right, on both of its ends.
func TestCableByItsAddress(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	leaf, web := add(t, s, "leaf", "switch", nil), add(t, s, "web", "server", nil)
	host(t, s, web, nic("eno1", "", "", mac("w1")))
	learns(t, s, leaf, "Eth1=w1", nil)
	links, err := s.CableLinks(ctx, s.Read(), 0)
	if err != nil || len(links) != 1 {
		t.Fatalf("links %v, %v", links, err)
	}
	write(t, s, func(tx *sql.Tx) error {
		_, err := s.CreateCable(ctx, tx, &model.CableInput{Kind: "copper", Status: "connected", A: links[0].A, B: &links[0].B})
		return err
	})
	for _, id := range []int64{leaf, web} {
		d, err := s.GetDevice(ctx, s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		list, err := s.DevicePorts(ctx, s.Read(), d, "", false)
		if err != nil || len(list) != 1 || list[0].State != "matches" {
			t.Errorf("ports of %s: %+v, %v", d.Name, list, err)
		}
	}
	if links, _ = s.CableLinks(ctx, s.Read(), 0); len(links) != 0 {
		t.Errorf("still proposed: %v", links)
	}
}

// TestSSHBeforeSNMP is a switch read both ways: its operating system is believed while it answers,
// and SNMP takes over when it no longer does.
func TestSSHBeforeSNMP(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id := add(t, s, "leaf", "switch", func(in *model.DeviceInput) { in.HostIP, in.SNMPEnabled = ptr("192.0.2.10"), true })
	source := func(key string) string {
		t.Helper()
		list, err := s.ListFacts(ctx, s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range list {
			if f.Key == key {
				return f.Source + " " + string(f.Value)
			}
		}
		return ""
	}
	snmp := func() *Observation {
		return &Observation{
			Facts:     map[string]any{"net.interfaces": []any{nic("Ethernet1", "", "", mac("l1"))}, "lldp.neighbors": []any{}, "snmp.location": "Row A", "os.hostname": "leaf"},
			Addresses: []model.ObservedAddress{{Interface: "Ethernet1", MAC: mac("l1")}}, Neighbors: []model.ObservedNeighbor{{LocalPort: "Ethernet1", SystemName: "web"}},
			Missing: map[string]string{"system.serial": "unsupported"},
		}
	}
	ran(t, s, id, "ssh", "ok", &Observation{Facts: map[string]any{"net.interfaces": []any{nic("swp1", "", "", mac("l1"))}, "os.hostname": "leaf", "system.serial": "S1"},
		Missing: map[string]string{"lldp.neighbors": "not_installed"}, Addresses: []model.ObservedAddress{{Interface: "swp1", MAC: mac("l1")}}})
	ran(t, s, id, "snmp", "ok", snmp())
	if got := source("net.interfaces"); !strings.HasPrefix(got, "ssh ") || !strings.Contains(got, "swp1") {
		t.Errorf("the ports are from %s", got)
	}
	// What SSH could not tell comes from SNMP, and is missing no more; what SNMP could not is there.
	if got := source("lldp.neighbors"); got != "snmp []" {
		t.Errorf("the neighbors are from %s", got)
	}
	if got := source("snmp.location"); got != `snmp "Row A"` {
		t.Errorf("the location: %s", got)
	}
	if m, _ := s.ListMissing(ctx, s.Read(), id); len(m) != 0 {
		t.Errorf("missing: %v", m)
	}
	names := func() (out []string) {
		rows, err := s.Read().QueryContext(ctx, "SELECT interface FROM observed_addresses WHERE device_id = ?", id)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var n string
			_ = rows.Scan(&n)
			out = append(out, n)
		}
		return out
	}
	if got := names(); !slices.Equal(got, []string{"swp1"}) {
		t.Errorf("the index of addresses has %v", got)
	}
	changes := func() int {
		list, _ := s.ListFactChanges(ctx, s.Read(), id, "", 0, 200)
		return len(list)
	}
	before := changes()
	ran(t, s, id, "ssh", "ok", &Observation{Facts: map[string]any{"net.interfaces": []any{nic("swp1", "", "", mac("l1"))}, "os.hostname": "leaf", "system.serial": "S1"},
		Missing: map[string]string{"lldp.neighbors": "not_installed"}, Addresses: []model.ObservedAddress{{Interface: "swp1", MAC: mac("l1")}}})
	ran(t, s, id, "snmp", "ok", snmp())
	if n := changes(); n != before {
		t.Errorf("reading both ways again makes %d lines of history", n-before)
	}
	if m, _ := s.ListMissing(ctx, s.Read(), id); len(m) != 0 {
		t.Errorf("missing after a second round: %v", m)
	}

	// SSH fails: SNMP tells the ports from here on. What both say alike is no change.
	ran(t, s, id, "ssh", "failed", nil)
	ran(t, s, id, "snmp", "ok", snmp())
	if got := source("net.interfaces"); !strings.HasPrefix(got, "snmp ") || !strings.Contains(got, "Ethernet1") {
		t.Errorf("after SSH failed the ports are from %s", got)
	}
	if n := changes(); n != before+1 {
		t.Errorf("SNMP taking over makes %d lines of history", n-before)
	}
	if got := source("system.serial"); got != `ssh "S1"` {
		t.Errorf("what only SSH told: %s", got)
	}
	d, err := s.GetDevice(ctx, s.Read(), id)
	if err != nil || d.Observed.LastSNMP != "ok" || d.Observed.LastSSH != "failed" {
		t.Errorf("last runs: %+v %v", d.Observed, err)
	}
	runs, err := s.ListRuns(ctx, s.Read(), RunFilter{DeviceID: id, Last: true})
	if err != nil || len(runs) != 2 {
		t.Errorf("the last runs of each way: %v %v", runs, err)
	}
	if runs, _ = s.ListRuns(ctx, s.Read(), RunFilter{DeviceID: id, Source: "snmp"}); len(runs) != 3 {
		t.Errorf("runs over SNMP: %d", len(runs))
	}
}

// TestSNMPHealth is when a device that does not answer SNMP is a fault, and how bad a one.
func TestSNMPHealth(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	level := func(id int64) string {
		t.Helper()
		d, err := s.GetDevice(ctx, s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		return d.Health
	}
	id := add(t, s, "leaf", "switch", func(in *model.DeviceInput) { in.HostIP, in.SNMPEnabled = ptr("192.0.2.10"), true })
	// It never answered: the community may be wrong.
	ran(t, s, id, "snmp", "failed", nil)
	ran(t, s, id, "snmp", "failed", nil)
	if got := level(id); got != "warning" {
		t.Errorf("never answered: %s", got)
	}
	ran(t, s, id, "snmp", "ok", &Observation{Facts: map[string]any{"uptime.seconds": 5}})
	if got := level(id); got != "ok" {
		t.Errorf("answers: %s", got)
	}
	ran(t, s, id, "snmp", "failed", nil)
	if got := level(id); got != "warning" {
		t.Errorf("one failure: %s", got)
	}
	ran(t, s, id, "snmp", "failed", nil)
	if got := level(id); got != "critical" {
		t.Errorf("two failures of the only way: %s", got)
	}

	// A port that is turned off is not a lost link, and a sensor past its limit is a fault.
	pdu := add(t, s, "pdu", "pdu", func(in *model.DeviceInput) { in.SNMPEnabled, in.SNMPAddress = true, ptr("192.0.2.20") })
	ran(t, s, pdu, "snmp", "ok", &Observation{Facts: map[string]any{"snmp.sensors": []any{map[string]any{"name": "Phase 1 current", "kind": "current", "value": 15.5, "unit": "amps", "status": "critical"}}}})
	issues, _, err := s.ListIssues(ctx, s.Read(), IssueFilter{DeviceID: pdu})
	if err != nil || len(issues) != 1 || issues[0].Code != "sensor" || issues[0].Subject != "Phase 1 current" {
		t.Errorf("issues of the PDU: %+v %v", issues, err)
	}
}
