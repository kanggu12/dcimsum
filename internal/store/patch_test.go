package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

func TestPanelPort(t *testing.T) {
	for _, c := range []struct {
		in    string
		pairs int64
		want  string
		mate  string
	}{
		{"F3", 24, "F3", "R3"},
		{"r3", 24, "R3", "F3"},
		{"front 12", 24, "F12", "R12"},
		{"Rear-1", 24, "R1", "F1"},
		{"back 2", 24, "R2", "F2"},
		{"앞 5", 24, "F5", "R5"},
		{"뒤5", 24, "R5", "F5"},
		// A bare number does not say which of the two ports it is.
		{"3", 24, "", ""},
		{"F25", 24, "", ""},
		{"F0", 24, "", ""},
		{"Ethernet1", 24, "", ""},
		{"", 24, "", ""},
	} {
		got, err := cleanPanelPort(c.in, c.pairs)
		if (err == nil) != (c.want != "") || got != c.want {
			t.Errorf("%q: %q %v, want %q", c.in, got, err, c.want)
		}
		mate, ok := matePort(c.in, c.pairs)
		if ok != (c.mate != "") || mate != c.mate {
			t.Errorf("%q: mate %q, want %q", c.in, mate, c.mate)
		}
	}
	if got := panelPorts(2); strings.Join(got, " ") != "F1 F2 R1 R2" {
		t.Errorf("ports of a panel of 2: %v", got)
	}
}

// patchSite is a server and a switch in two rooms with a patch panel in each, the server cabled to
// the switch through both: cn01 eth0 to pp-a F3, pp-a R3 to pp-b R3, pp-b F3 to leaf-01 Ethernet7.
func patchSite(t *testing.T, s *Store) (map[string]int64, []int64) {
	t.Helper()
	ctx := context.Background()
	ids := map[string]int64{}
	kinds := map[string]string{"cn01": "server", "leaf-01": "switch", "pp-a": "patch_panel", "pp-b": "patch_panel"}
	for _, n := range []string{"cn01", "leaf-01", "pp-a", "pp-b"} {
		ids[n] = add(t, s, n, kinds[n], func(in *model.DeviceInput) {
			if kinds[n] == "patch_panel" {
				in.PanelPorts = ptr(int64(24))
			}
		})
	}
	var cables []int64
	length := 2.5
	for _, c := range [][4]any{{"cn01", "eth0", "pp-a", "front 3"}, {"pp-a", "R3", "pp-b", "r3"}, {"pp-b", "F3", "leaf-01", "Ethernet7"}} {
		write(t, s, func(tx *sql.Tx) error {
			id, err := s.CreateCable(ctx, tx, &model.CableInput{Kind: "fiber", Status: "connected", LengthM: &length,
				A: model.CableEnd{DeviceID: ids[c[0].(string)], Port: c[1].(string)}, B: &model.CableEnd{DeviceID: ids[c[2].(string)], Port: c[3].(string)}})
			cables = append(cables, id)
			return err
		})
	}
	return ids, cables
}

// ends writes a way as its ends and why it stops, as "cn01 eth0 > pp-a F3 | pp-a R3 > ...".
func ends(t *model.Trace) string {
	var b strings.Builder
	b.WriteString(t.Start + ": ")
	for i, h := range t.Hops {
		if i > 0 {
			b.WriteString(" | ")
		}
		at := func(e *model.CableEnd) string {
			if e == nil {
				return "?"
			}
			return e.DeviceName + " " + e.Port
		}
		b.WriteString(at(h.From) + " > " + at(h.To))
	}
	b.WriteString(" :" + t.End)
	return b.String()
}

func TestTrace(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	ids, cables := patchSite(t, s)
	whole := "device: cn01 eth0 > pp-a F3 | pp-a R3 > pp-b R3 | pp-b F3 > leaf-01 Ethernet7 :device"
	// The ports of a panel are stored in one form, whatever they were written as.
	c, err := s.GetCable(ctx, s.Read(), cables[0])
	if err != nil || c.B.Port != "F3" {
		t.Fatalf("stored as %+v %v", c.B, err)
	}
	// From any of the three cables, the whole way, from its first end.
	for _, id := range cables {
		tr, err := s.TraceCable(ctx, s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		if got := ends(tr); got != whole {
			t.Errorf("cable %d: %s", id, got)
		}
		if tr.LengthM == nil || *tr.LengthM != 7.5 {
			t.Errorf("length %v", tr.LengthM)
		}
	}
	// From the switch's port, the other way round; from a panel's port, through it.
	tr, err := s.TraceFrom(ctx, s.Read(), ids["leaf-01"], "eth7")
	if err != nil || ends(tr) != "device: leaf-01 Ethernet7 > pp-b F3 | pp-b R3 > pp-a R3 | pp-a F3 > cn01 eth0 :device" {
		t.Fatalf("from the switch: %s %v", ends(tr), err)
	}
	if tr, err := s.TraceFrom(ctx, s.Read(), ids["pp-a"], "rear 3"); err != nil || len(tr.Hops) != 3 {
		t.Fatalf("from a panel: %v", err)
	}
	// A panel's port with no cable leads out of the other port of its pair; neither is no way.
	if tr, err := s.TraceFrom(ctx, s.Read(), ids["pp-a"], "F4"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an empty pair: %v %v", tr, err)
	}
	if _, err := s.TraceFrom(ctx, s.Read(), ids["cn01"], "eth9"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an empty port: %v", err)
	}

	// Taken out of the middle, the way stops at the panels, each side loose.
	write(t, s, func(tx *sql.Tx) error { return s.DeleteCable(ctx, tx, cables[1], 1) })
	tr, err = s.TraceFrom(ctx, s.Read(), ids["cn01"], "eth0")
	if err != nil || ends(tr) != "device: cn01 eth0 > pp-a F3 :loose" {
		t.Fatalf("broken: %s %v", ends(tr), err)
	}
	if tr, err = s.TraceFrom(ctx, s.Read(), ids["pp-a"], "R3"); err != nil || ends(tr) != "loose: pp-a F3 > cn01 eth0 :device" {
		t.Fatalf("from the loose port: %s %v", ends(tr), err)
	}
	// A cable whose other end is not on record ends the way open, and a way open at its start is
	// turned round so that the open end comes last.
	var open int64
	write(t, s, func(tx *sql.Tx) (err error) {
		open, err = s.CreateCable(ctx, tx, &model.CableInput{Kind: "fiber", Status: "connected", A: model.CableEnd{DeviceID: ids["pp-b"], Port: "R3"}})
		return err
	})
	if tr, err = s.TraceCable(ctx, s.Read(), open); err != nil || ends(tr) != "device: leaf-01 Ethernet7 > pp-b F3 | pp-b R3 > ? :open" {
		t.Fatalf("open: %s %v", ends(tr), err)
	}
	// A loop of panels comes back to a cable it went through, and stops there.
	write(t, s, func(tx *sql.Tx) error {
		if err := s.DeleteCable(ctx, tx, open, 1); err != nil {
			return err
		}
		_, err := s.CreateCable(ctx, tx, &model.CableInput{Kind: "fiber", Status: "connected", A: model.CableEnd{DeviceID: ids["pp-b"], Port: "R3"}, B: &model.CableEnd{DeviceID: ids["pp-a"], Port: "R3"}})
		if err != nil {
			return err
		}
		// pp-a F3 to pp-b F3 closes the ring where the server and the switch were.
		if err := s.DeleteCable(ctx, tx, cables[0], 1); err != nil {
			return err
		}
		if err := s.DeleteCable(ctx, tx, cables[2], 1); err != nil {
			return err
		}
		_, err = s.CreateCable(ctx, tx, &model.CableInput{Kind: "fiber", Status: "connected", A: model.CableEnd{DeviceID: ids["pp-a"], Port: "F3"}, B: &model.CableEnd{DeviceID: ids["pp-b"], Port: "F3"}})
		return err
	})
	if tr, err = s.TraceFrom(ctx, s.Read(), ids["pp-a"], "F3"); err != nil || tr.Start != model.TraceLoop && tr.End != model.TraceLoop || len(tr.Hops) != 2 {
		t.Fatalf("a loop: %s %v", ends(tr), err)
	}
}

func TestPanelPorts(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	ids, cables := patchSite(t, s)
	// A port of a paired panel is one of its pairs.
	err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := s.CreateCable(ctx, tx, &model.CableInput{Kind: "copper", Status: "connected", A: model.CableEnd{DeviceID: ids["cn01"], Port: "eth1"}, B: &model.CableEnd{DeviceID: ids["pp-a"], Port: "25"}})
		return err
	})
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Field != "b.port" || !strings.Contains(fe.Detail, "F1 to F24") {
		t.Fatalf("not a port of the panel: %v", err)
	}
	// Front 3 and F3 are one port: a second cable in it is refused.
	err = s.Write(ctx, func(tx *sql.Tx) error {
		_, err := s.CreateCable(ctx, tx, &model.CableInput{Kind: "copper", Status: "connected", A: model.CableEnd{DeviceID: ids["cn01"], Port: "eth1"}, B: &model.CableEnd{DeviceID: ids["pp-a"], Port: "f 3"}})
		return err
	})
	if !errors.As(err, &fe) || fe.Code != "taken" || len(fe.Blockers) != 1 || fe.Blockers[0].ID != cables[0] {
		t.Fatalf("a taken pair: %v", err)
	}
	// Fewer pairs than a cable needs is refused, naming the cable.
	update := func(id int64, change func(in *model.DeviceInput)) error {
		return s.Write(ctx, func(tx *sql.Tx) error {
			v, err := s.GetStoredDevice(ctx, tx, id)
			if err != nil {
				return err
			}
			in := v.DeviceInput
			change(&in)
			return s.UpdateDevice(ctx, tx, id, v.Version, &in, false)
		})
	}
	err = update(ids["pp-a"], func(in *model.DeviceInput) { in.PanelPorts = ptr(int64(2)) })
	if !errors.As(err, &fe) || fe.Field != "panel_ports" || len(fe.Blockers) != 1 {
		t.Fatalf("fewer pairs than the cables: %v", err)
	}
	// Only a patch panel has pairs.
	err = update(ids["cn01"], func(in *model.DeviceInput) { in.PanelPorts = ptr(int64(2)) })
	if !errors.As(err, &fe) || fe.Field != "panel_ports" {
		t.Fatalf("pairs on a server: %v", err)
	}
	// Without its pairs, a panel stops the way; given them again, its ports in other spellings are
	// stored in the one form.
	if err := update(ids["pp-b"], func(in *model.DeviceInput) { in.PanelPorts = nil }); err != nil {
		t.Fatal(err)
	}
	tr, err := s.TraceFrom(ctx, s.Read(), ids["cn01"], "eth0")
	if err != nil || tr.End != model.TraceUnpaired || len(tr.Hops) != 2 {
		t.Fatalf("an unpaired panel: %s %v", ends(tr), err)
	}
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE cable_ends SET port = 'rear 3' WHERE device_id = ? AND port = 'R3'", ids["pp-b"])
		return err
	})
	if err := update(ids["pp-b"], func(in *model.DeviceInput) { in.PanelPorts = ptr(int64(12)) }); err != nil {
		t.Fatal(err)
	}
	if c, err := s.GetCable(ctx, s.Read(), cables[1]); err != nil || c.B.Port != "R3" {
		t.Fatalf("renamed: %+v %v", c.B, err)
	}
	// The ports of a panel are all there, the empty ones too.
	d := get(t, s, ids["pp-b"])
	ports, err := s.DevicePorts(ctx, s.Read(), d, "", true)
	if err != nil || len(ports) != 24 {
		t.Fatalf("%d ports %v", len(ports), err)
	}
}

// LLDP sees through a patch panel: the neighbor a server sees is held against the device at the
// far end of the way, and not against the panel its cable is plugged into.
func TestDriftThroughPanels(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	ids, cables := patchSite(t, s)
	sees(t, s, ids["cn01"], "ok", model.ObservedNeighbor{LocalPort: "eth0", SystemName: "leaf-01", PortID: "Ethernet7"})
	count := func() int {
		t.Helper()
		var n int
		if err := s.Read().QueryRowContext(ctx, "SELECT count(*) FROM drift_items WHERE device_id = ? AND kind = 'cable'", ids["cn01"]).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(); n != 0 {
		t.Fatalf("the far end is what LLDP sees, and it is drift: %d", n)
	}
	d := get(t, s, ids["cn01"])
	ports, err := s.DevicePorts(ctx, s.Read(), d, "eth0", false)
	if err != nil || len(ports) != 1 || ports[0].Far == nil || ports[0].Far.DeviceName != "leaf-01" || ports[0].State != "matches" {
		t.Fatalf("the port: %+v %v", ports, err)
	}
	// Moved to another port of the switch at the far side, the server's drift says so at once.
	write(t, s, func(tx *sql.Tx) error {
		c, err := s.GetCable(ctx, tx, cables[2])
		if err != nil {
			return err
		}
		in := c.CableInput
		in.B.Port = "Ethernet8"
		return s.UpdateCable(ctx, tx, c.ID, c.Version, &in)
	})
	if n := count(); n != 1 {
		t.Fatalf("a cable moved at the far side: %d", n)
	}
	// Without the panel's pairs, the panel is what is on record, and LLDP disagrees with it.
	write(t, s, func(tx *sql.Tx) error {
		v, err := s.GetStoredDevice(ctx, tx, ids["pp-a"])
		if err != nil {
			return err
		}
		in := v.DeviceInput
		in.PanelPorts = nil
		return s.UpdateDevice(ctx, tx, v.ID, v.Version, &in, false)
	})
	var recorded string
	if err := s.Read().QueryRowContext(ctx, "SELECT recorded FROM drift_items WHERE device_id = ? AND kind = 'cable'", ids["cn01"]).Scan(&recorded); err != nil || !strings.Contains(recorded, "pp-a") {
		t.Fatalf("an unpaired panel: %q %v", recorded, err)
	}
	// Deleting the panel leaves the server with no cable, and no drift about one.
	write(t, s, func(tx *sql.Tx) error {
		v, err := s.GetStoredDevice(ctx, tx, ids["pp-a"])
		if err != nil {
			return err
		}
		return s.DeleteDevice(ctx, tx, v.ID, v.Version, true)
	})
	if n := count(); n != 0 {
		t.Fatalf("after the panel went: %d", n)
	}
}
