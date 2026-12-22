package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// lldpSite is a switch that is not collected from and servers plugged into it whose LLDP sees it
// under its full name, one under the name of its place, known by its chassis.
func lldpSite(t *testing.T, s *Store) map[string]int64 {
	t.Helper()
	ctx := context.Background()
	ids := map[string]int64{}
	write(t, s, func(tx *sql.Tx) error {
		for _, n := range []string{"leaf-01", "A01 U42", "cn01", "cn02", "cn03"} {
			in := device(n)
			if n == "leaf-01" || n == "A01 U42" {
				in.Kind = "switch"
			}
			id, err := s.CreateDevice(ctx, tx, &in, false)
			if err != nil {
				return err
			}
			ids[n] = id
		}
		return nil
	})
	return ids
}

// sees stores what a device's LLDP saw as a collection that went well, or did not, would.
func sees(t *testing.T, s *Store, id int64, outcome string, ns ...model.ObservedNeighbor) {
	t.Helper()
	write(t, s, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM observed_neighbors WHERE device_id = ?", id); err != nil {
			return err
		}
		for _, n := range ns {
			if _, err := tx.Exec(`INSERT INTO observed_neighbors (device_id, local_port, chassis_id, system_name, port_id, port_descr, mgmt_address, source) VALUES (?, ?, ?, ?, ?, ?, ?, 'ssh')`,
				id, n.LocalPort, n.ChassisID, n.SystemName, n.PortID, n.PortDescr, n.MgmtAddress); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`INSERT INTO runs (device_id, source, started_at, finished_at, outcome, duration_ms) VALUES (?, 'ssh', 1, 2, ?, 1)`, id, outcome); err != nil {
			return err
		}
		// How the device is now, which FinishRun keeps with each run.
		if err := s.noteSeen(context.Background(), tx, id, "ssh", outcome != "failed", &Observation{}, model.Now()); err != nil {
			return err
		}
		return RecomputeDrift(context.Background(), tx, id)
	})
}

// told is the links in words.
func told(links []CableLink) string {
	var b strings.Builder
	for _, l := range links {
		fmt.Fprintf(&b, "%s %s - %s %s", l.A.DeviceName, l.A.Port, l.B.DeviceName, l.B.Port)
		if l.Both {
			b.WriteString(" both")
		}
		if l.CableID != 0 {
			fmt.Fprintf(&b, " cable %d", l.CableID)
		}
		b.WriteString("; ")
	}
	return b.String()
}

func TestCableLinks(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	ids := lldpSite(t, s)
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO observed_addresses (device_id, interface, address, mac, source) VALUES (?, 'mgmt0', '192.0.2.42/24', 'aa:bb:cc:00:00:42', 'ssh')", ids["A01 U42"])
		return err
	})
	links := func(device int64) string {
		t.Helper()
		l, err := s.CableLinks(ctx, s.Read(), device)
		if err != nil {
			t.Fatal(err)
		}
		return told(l)
	}
	sees(t, s, ids["cn02"], "ok", model.ObservedNeighbor{LocalPort: "eth0", SystemName: "leaf-01.example.net", PortID: "Ethernet10"})
	sees(t, s, ids["cn01"], "ok",
		model.ObservedNeighbor{LocalPort: "eth0", SystemName: "leaf-01.example.net", PortID: "Ethernet2"},
		// The other switch goes by another name on record: its chassis says which it is.
		model.ObservedNeighbor{LocalPort: "eth1", SystemName: "core", ChassisID: "AA:BB:CC:00:00:42", PortID: "Ethernet1"},
		// Nothing on record is this one.
		model.ObservedNeighbor{LocalPort: "eth2", SystemName: "stranger", PortID: "1"})
	if got, want := links(0), "cn01 eth0 - leaf-01 Ethernet2; cn01 eth1 - A01 U42 Ethernet1; cn02 eth0 - leaf-01 Ethernet10; "; got != want {
		t.Fatalf("links %q\nwant  %q", got, want)
	}
	if got := links(ids["cn02"]); got != "cn02 eth0 - leaf-01 Ethernet10; " {
		t.Fatalf("links of cn02: %q", got)
	}

	// Seen from the switch as well, in its own spelling: one link, told as before.
	sees(t, s, ids["leaf-01"], "ok", model.ObservedNeighbor{LocalPort: "Eth2", SystemName: "cn01", PortID: "aa:bb:cc:00:00:01", PortDescr: "eth0"})
	if got := links(ids["cn01"]); got != "cn01 eth0 - leaf-01 Eth2 both; cn01 eth1 - A01 U42 Ethernet1; " {
		t.Fatalf("seen from both sides: %q", got)
	}

	// A device whose last collection failed says nothing new.
	sees(t, s, ids["cn02"], "failed", model.ObservedNeighbor{LocalPort: "eth0", SystemName: "leaf-01", PortID: "Ethernet10"})
	if got := links(ids["cn02"]); got != "" {
		t.Fatalf("after a failed run: %q", got)
	}

	// A cable on record with one end is the one the link completes; a whole one ends the link.
	var open int64
	write(t, s, func(tx *sql.Tx) (err error) {
		open, err = s.CreateCable(ctx, tx, &model.CableInput{Kind: "dac", Status: "connected", Label: "L1", A: model.CableEnd{DeviceID: ids["leaf-01"], Port: "ethernet2"}})
		return err
	})
	if got := links(ids["leaf-01"]); got != fmt.Sprintf("cn01 eth0 - leaf-01 Eth2 both cable %d; ", open) {
		t.Fatalf("with a cable of one end: %q", got)
	}
	var id int64
	var was *model.Cable
	write(t, s, func(tx *sql.Tx) (err error) {
		id, was, err = s.ConnectPorts(ctx, tx, &model.CableInput{Kind: "copper", Status: "connected",
			A: model.CableEnd{DeviceID: ids["cn01"], Port: "eth0"}, B: &model.CableEnd{DeviceID: ids["leaf-01"], Port: "Ethernet2"}})
		return err
	})
	c, err := s.GetCable(ctx, s.Read(), id)
	if err != nil || id != open || was == nil || was.B != nil || c.B == nil || c.B.DeviceName != "cn01" || c.Kind != "dac" || c.Label != "L1" {
		t.Fatalf("completed: %+v %+v %v", c, was, err)
	}
	if got := links(ids["leaf-01"]); got != "" {
		t.Fatalf("a whole cable is on record: %q", got)
	}
	// Another cable into a port that has a whole one is refused.
	err = s.Write(ctx, func(tx *sql.Tx) error {
		_, _, err := s.ConnectPorts(ctx, tx, &model.CableInput{Kind: "copper", Status: "connected",
			A: model.CableEnd{DeviceID: ids["cn03"], Port: "eth0"}, B: &model.CableEnd{DeviceID: ids["leaf-01"], Port: "Ethernet2"}})
		return err
	})
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Code != "taken" || fe.Field != "b.port" {
		t.Fatalf("a taken port: %v", err)
	}
}

// A device that is renamed is named so in what the devices at the other ends of its cables disagree
// with.
func TestRenameTellsThePeers(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	ids := lldpSite(t, s)
	write(t, s, func(tx *sql.Tx) error {
		_, err := s.CreateCable(ctx, tx, &model.CableInput{Kind: "copper", Status: "connected", A: model.CableEnd{DeviceID: ids["cn01"], Port: "eth0"}, B: &model.CableEnd{DeviceID: ids["cn02"], Port: "eth0"}})
		return err
	})
	sees(t, s, ids["cn01"], "ok", model.ObservedNeighbor{LocalPort: "eth0", SystemName: "leaf-01", PortID: "Ethernet2"})
	recorded := func() string {
		t.Helper()
		var v string
		if err := s.Read().QueryRowContext(ctx, "SELECT recorded FROM drift_items WHERE device_id = ? AND kind = 'cable'", ids["cn01"]).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if got := recorded(); !strings.Contains(got, "cn02") {
		t.Fatalf("on record %q", got)
	}
	write(t, s, func(tx *sql.Tx) error {
		v, err := s.GetStoredDevice(ctx, tx, ids["cn02"])
		if err != nil {
			return err
		}
		v.Name = "cn02-new"
		return s.UpdateDevice(ctx, tx, v.ID, v.Version, &v.DeviceInput, false)
	})
	if got := recorded(); !strings.Contains(got, "cn02-new") {
		t.Errorf("after the rename, on record %q", got)
	}
}

// Two servers that both say they are in one port of a switch are not guessed between, unless the
// switch itself says which it is.
func TestCableLinksLeaveOutWhatIsNotSettled(t *testing.T) {
	s := open(t)
	ids := lldpSite(t, s)
	at := model.ObservedNeighbor{LocalPort: "eth0", SystemName: "leaf-01", PortID: "Ethernet5"}
	sees(t, s, ids["cn01"], "ok", at)
	sees(t, s, ids["cn02"], "ok", at)
	l, err := s.CableLinks(context.Background(), s.Read(), 0)
	if err != nil || len(l) != 0 {
		t.Fatalf("%v %v", l, err)
	}
	sees(t, s, ids["leaf-01"], "ok", model.ObservedNeighbor{LocalPort: "Ethernet5", SystemName: "cn02", PortDescr: "eth0"})
	if l, _ = s.CableLinks(context.Background(), s.Read(), 0); told(l) != "cn02 eth0 - leaf-01 Ethernet5 both; " {
		t.Fatalf("%v", told(l))
	}
}

// A switch nobody collects from has its ports from the devices plugged into it, beside the cables
// on record, in the order a person counts them.
func TestDevicePorts(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	ids := lldpSite(t, s)
	sees(t, s, ids["cn01"], "ok", model.ObservedNeighbor{LocalPort: "eth0", SystemName: "leaf-01", PortID: "Eth2"})
	sees(t, s, ids["cn02"], "ok", model.ObservedNeighbor{LocalPort: "eth0", SystemName: "leaf-01", PortID: "Ethernet10"})
	sees(t, s, ids["cn03"], "failed", model.ObservedNeighbor{LocalPort: "eth0", SystemName: "leaf-01", PortID: "Ethernet12"})
	write(t, s, func(tx *sql.Tx) error {
		for port, to := range map[string]string{"Ethernet2": "cn01", "Ethernet10": "cn03", "Ethernet11": ""} {
			in := model.CableInput{Kind: "dac", Status: "connected", A: model.CableEnd{DeviceID: ids["leaf-01"], Port: port}}
			if to != "" {
				in.B = &model.CableEnd{DeviceID: ids[to], Port: "eth" + map[string]string{"cn01": "0", "cn03": "7"}[to]}
			}
			if _, err := s.CreateCable(ctx, tx, &in); err != nil {
				return err
			}
		}
		return nil
	})
	ports := func(name, port string) string {
		t.Helper()
		d, err := s.GetDevice(ctx, s.Read(), ids[name])
		if err != nil {
			t.Fatal(err)
		}
		l, err := s.DevicePorts(ctx, s.Read(), d, port, false)
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		for _, p := range l {
			fmt.Fprintf(&b, "%s %s", p.Port, p.State)
			if p.Peer != nil {
				b.WriteString(" cable " + p.Peer.DeviceName)
			}
			for _, x := range p.Seen {
				b.WriteString(" " + x.By + " " + x.DeviceName + " " + x.Port)
				if x.Stale {
					b.WriteString(" stale")
				}
			}
			b.WriteString("; ")
		}
		return b.String()
	}
	want := "Ethernet2 matches cable cn01 peer cn01 eth0; Ethernet10 differs cable cn03 peer cn02 eth0; Ethernet11 unseen; Ethernet12 unrecorded peer cn03 eth0 stale; "
	if got := ports("leaf-01", ""); got != want {
		t.Fatalf("leaf-01: %q\nwant     %q", got, want)
	}
	if got := ports("leaf-01", "eth10"); got != "Ethernet10 differs cable cn03 peer cn02 eth0; " {
		t.Fatalf("one port: %q", got)
	}
	// From the server's side: its own LLDP, against the same cable.
	if got := ports("cn01", ""); got != "eth0 matches cable leaf-01 own leaf-01 Eth2; " {
		t.Fatalf("cn01: %q", got)
	}
	if got := ports("cn02", ""); got != "eth0 unrecorded own leaf-01 Ethernet10; " {
		t.Fatalf("cn02: %q", got)
	}
	// The switch collected from as well: what both see is said once, in each one's own words.
	sees(t, s, ids["leaf-01"], "ok", model.ObservedNeighbor{LocalPort: "Eth1/2", SystemName: "x"}, model.ObservedNeighbor{LocalPort: "Eth10", SystemName: "cn02.example.net", PortID: "02:00:00:00:00:02", PortDescr: "eth0"})
	if got := ports("leaf-01", "Ethernet10"); got != "Ethernet10 differs cable cn03 both cn02 eth0; " {
		t.Fatalf("seen from both: %q", got)
	}
}

// Asked for, the ports with nothing at them are told of too: the next cable goes into one of those.
func TestFreePorts(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	ids := lldpSite(t, s)
	sees(t, s, ids["cn01"], "ok", model.ObservedNeighbor{LocalPort: "eth0", SystemName: "leaf-01", PortID: "Eth2"})
	var pdu int64
	write(t, s, func(tx *sql.Tx) error {
		fact := func(id int64, key, value string) error {
			_, err := tx.ExecContext(ctx, "INSERT INTO facts (device_id, key, value, source, run_id, observed_at, changed_at) VALUES (?, ?, ?, 'ssh', 1, 1, 1)", id, key, value)
			return err
		}
		for id, f := range map[int64][2]string{
			// A switch lists what has no socket among its ports too, and says what each is elsewhere.
			ids["leaf-01"]: {"switch.ports", `[{"port":"Ethernet1"},{"port":"Ethernet2"},{"port":"Port-Channel1"},{"port":"Vlan10"}]`},
			// Linux gives an InfiniBand port a kind, as it does the ones made on it.
			ids["cn01"]: {"net.interfaces", `[{"name":"eth0","kind":""},{"name":"eth1","kind":""},{"name":"bond0","kind":"bond"},{"name":"ib0","kind":"ipoib"},{"name":"ib0.8001","kind":"ipoib"}]`},
		} {
			if err := fact(id, f[0], f[1]); err != nil {
				return err
			}
		}
		if err := fact(ids["leaf-01"], "net.interfaces", `[{"name":"Ethernet1","kind":""},{"name":"Port-Channel1","kind":"bond"},{"name":"Vlan10","kind":"vlan"}]`); err != nil {
			return err
		}
		in := device("pdu-a")
		in.Kind, in.PDUOutlets = "pdu", ptr(int64(3))
		var err error
		if pdu, err = s.CreateDevice(ctx, tx, &in, false); err != nil {
			return err
		}
		_, err = s.CreateCable(ctx, tx, &model.CableInput{Kind: "power", Status: "connected", A: model.CableEnd{DeviceID: pdu, Port: "Outlet 2"}, B: &model.CableEnd{DeviceID: ids["cn01"], Port: "PSU 1"}})
		return err
	})
	for id, want := range map[int64]string{
		ids["leaf-01"]: "Eth2 unrecorded, Ethernet1 free",
		ids["cn01"]:    "eth0 unrecorded, eth1 free, ib0 free, PSU 1 unseen",
		// Outlet 2 is the PDU's 2, which is not free as well.
		pdu: "1 free, 3 free, Outlet 2 unseen",
	} {
		d, err := s.GetDevice(ctx, s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		l, err := s.DevicePorts(ctx, s.Read(), d, "", true)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, p := range l {
			got = append(got, p.Port+" "+p.State)
		}
		if strings.Join(got, ", ") != want {
			t.Errorf("%s: %q, want %q", d.Name, got, want)
		}
	}
}

// Who sees a device is found by index, not by reading every neighbor of the installation.
func TestSeenByUsesTheIndexes(t *testing.T) {
	s := open(t)
	for _, where := range []string{"short_name IN ('leaf-01')", "chassis_key IN ('aa')", "mgmt_address IN ('192.0.2.1')"} {
		p := plan(t, s, []recorded{{sql: "SELECT id FROM observed_neighbors WHERE " + where}})
		if !strings.Contains(p, "SEARCH observed_neighbors") {
			t.Errorf("%s: %s", where, p)
		}
	}
}

func TestNaturalCompare(t *testing.T) {
	order := []string{"", "Eth1", "eth2", "Eth10", "eth10/1", "eth10/2", "Ethernet1", "swp9", "swp09a", "swp10"}
	for i := range order {
		for j := range order {
			got := naturalCompare(order[i], order[j])
			if (got < 0) != (i < j) || (got == 0) != (i == j) {
				t.Errorf("%q against %q: %d", order[i], order[j], got)
			}
		}
	}
}
