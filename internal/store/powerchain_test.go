package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
)

// chainFixture is two sources, A and B, each with a panel, a circuit of 230 V 16 A and a PDU of the
// same rating, in one rack, with four servers: two with a cord on each PDU, one with both cords on
// PDU A, and one with a single cord on PDU B.
type chainFixture struct {
	room, rack                 int64
	srcA, srcB                 int64
	panelA, panelB             int64
	circA, circB               int64
	pduA, pduB                 int64
	both1, both2, onA, singleB int64
}

func newChainFixture(t *testing.T, s *Store) *chainFixture {
	t.Helper()
	ctx := context.Background()
	f := &chainFixture{}
	_, f.room, f.rack = fixture(t, s)
	write(t, s, func(tx *sql.Tx) (err error) {
		rated := int64(20000)
		if f.srcA, err = s.CreatePowerSource(ctx, tx, &model.PowerSourceInput{Name: "UPS-A", Kind: "ups", Side: " A ", RatedW: &rated}); err != nil {
			return err
		}
		if f.srcB, err = s.CreatePowerSource(ctx, tx, &model.PowerSourceInput{Name: "UPS-B", Kind: "ups", Side: "B", RatedW: &rated}); err != nil {
			return err
		}
		if f.panelA, err = s.CreatePowerPanel(ctx, tx, &model.PowerPanelInput{RoomID: f.room, SourceID: &f.srcA, Name: "PP-A", Phases: 3}); err != nil {
			return err
		}
		if f.panelB, err = s.CreatePowerPanel(ctx, tx, &model.PowerPanelInput{RoomID: f.room, SourceID: &f.srcB, Name: "PP-B", Phases: 3}); err != nil {
			return err
		}
		if f.circA, err = s.CreatePowerCircuit(ctx, tx, &model.PowerCircuitInput{PanelID: f.panelA, Name: "A-1", Breaker: " 1 ", Volts: 230, Amps: 16, Phases: 1}); err != nil {
			return err
		}
		f.circB, err = s.CreatePowerCircuit(ctx, tx, &model.PowerCircuitInput{PanelID: f.panelB, Name: "B-1", Breaker: "1", Volts: 230, Amps: 16, Phases: 1})
		return err
	})
	pdu := func(name string, circuit int64) int64 {
		in := device(name)
		volts, amps := int64(230), int64(16)
		in.Kind, in.RackID, in.HeightU, in.PDUVolts, in.PDUAmps = "pdu", &f.rack, 0, &volts, &amps
		var id int64
		write(t, s, func(tx *sql.Tx) (err error) {
			if id, err = s.CreateDevice(ctx, tx, &in, false); err != nil {
				return err
			}
			return s.SetPDUCircuit(ctx, tx, id, &circuit)
		})
		return id
	}
	f.pduA, f.pduB = pdu("pdu-a", f.circA), pdu("pdu-b", f.circB)
	f.both1, f.both2 = mount(t, s, f.rack, "both1", 1, 1, 1, 1), mount(t, s, f.rack, "both2", 2, 1, 1, 1)
	f.onA, f.singleB = mount(t, s, f.rack, "on-a", 3, 1, 1, 1), mount(t, s, f.rack, "single-b", 4, 1, 1, 1)
	plugIn(t, s, f.both1, "psu1", f.pduA, "1")
	plugIn(t, s, f.both1, "psu2", f.pduB, "1")
	plugIn(t, s, f.both2, "psu1", f.pduA, "2")
	plugIn(t, s, f.both2, "psu2", f.pduB, "2")
	plugIn(t, s, f.onA, "psu1", f.pduA, "3")
	plugIn(t, s, f.onA, "psu2", f.pduA, "4")
	plugIn(t, s, f.singleB, "psu1", f.pduB, "3")
	draws(t, s, map[int64]float64{f.both1: 1000, f.both2: 1000, f.onA: 600, f.singleB: 400})
	return f
}

// plugIn records a power cable from a device's port to an outlet of a PDU.
func plugIn(t *testing.T, s *Store, dev int64, port string, pdu int64, outlet string) int64 {
	t.Helper()
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) {
		id, err = s.CreateCable(context.Background(), tx, &model.CableInput{Kind: "power", Status: "connected", A: model.CableEnd{DeviceID: dev, Port: port}, B: &model.CableEnd{DeviceID: pdu, Port: outlet}})
		return err
	})
	return id
}

// draws has the BMCs of devices say what they draw, just now.
func draws(t *testing.T, s *Store, watts map[int64]float64) {
	t.Helper()
	write(t, s, func(tx *sql.Tx) error {
		for id, w := range watts {
			if _, err := tx.Exec(`INSERT INTO facts (device_id, key, value, source, run_id, observed_at, changed_at) VALUES (?, 'bmc.power_watts', ?, 'redfish', 1, 1, 1)
				ON CONFLICT (device_id, key) DO UPDATE SET value = excluded.value`, id, itoa(int(w))); err != nil {
				return err
			}
			if _, err := tx.Exec("INSERT INTO device_now (device_id, bmc_ok, bmc_seen_at, power_from, power_ok, power_seen_at, power_watts) VALUES (?, 1, ?, 'bmc', 1, ?, ?) ON CONFLICT (device_id) DO UPDATE SET bmc_ok = 1, bmc_seen_at = excluded.bmc_seen_at, power_from = 'bmc', power_ok = 1, power_seen_at = excluded.power_seen_at, power_watts = excluded.power_watts", id, model.Now(), model.Now(), w); err != nil {
				return err
			}
		}
		return nil
	})
}

// nodeOf is a part of a chain by its level and id.
func nodeOf(c *model.PowerChain, level string, id int64) *model.PowerNode {
	for i := range c.Nodes {
		if c.Nodes[i].Level == level && c.Nodes[i].ID == id {
			return &c.Nodes[i]
		}
	}
	return nil
}

func TestPowerChainRecords(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	f := newChainFixture(t, s)
	src, err := s.GetPowerSource(ctx, s.Read(), f.srcA)
	if err != nil || src.Side != "A" || src.Panels != 1 || src.Version != 1 {
		t.Fatalf("%+v %v", src, err)
	}
	c, err := s.GetPowerCircuit(ctx, s.Read(), f.circA)
	if err != nil || c.Breaker != "1" || c.PanelName != "PP-A" || c.SourceName != "UPS-A" || c.RoomID != f.room || len(c.PDUs) != 1 || c.PDUs[0].Name != "pdu-a" {
		t.Fatalf("%+v %v", c, err)
	}
	// Names are unique where they are looked for: a source in all, a panel in its room, a circuit in
	// its panel.
	var fe *FieldError
	err = s.Write(ctx, func(tx *sql.Tx) error {
		_, err := s.CreatePowerSource(ctx, tx, &model.PowerSourceInput{Name: "ups-a", Kind: "ups"})
		return err
	})
	if !errors.As(err, &fe) || fe.Field != "name" {
		t.Fatalf("a second UPS-A: %v", err)
	}
	err = s.Write(ctx, func(tx *sql.Tx) error {
		_, err := s.CreatePowerCircuit(ctx, tx, &model.PowerCircuitInput{PanelID: f.panelA, Name: "a-1", Volts: 230, Amps: 16, Phases: 1})
		return err
	})
	if !errors.As(err, &fe) || fe.Field != "name" {
		t.Fatalf("a second A-1: %v", err)
	}
	// Only what feeds devices from its outlets is plugged into a circuit.
	err = s.Write(ctx, func(tx *sql.Tx) error { return s.SetPDUCircuit(ctx, tx, f.both1, &f.circA) })
	if !errors.As(err, &fe) || fe.Field != "circuit_id" {
		t.Fatalf("a server on a circuit: %v", err)
	}
	missing := int64(999)
	err = s.Write(ctx, func(tx *sql.Tx) error { return s.SetPDUCircuit(ctx, tx, f.pduA, &missing) })
	if !errors.As(err, &fe) || fe.Code != "not_found" {
		t.Fatalf("a circuit that is not there: %v", err)
	}
	// A room with a panel in it stays.
	room, _ := s.GetRoom(ctx, s.Read(), f.room)
	err = s.Write(ctx, func(tx *sql.Tx) error { return s.DeleteRoom(ctx, tx, f.room, room.Version) })
	var iu *InUseError
	if !errors.As(err, &iu) {
		t.Fatalf("a room with panels: %v", err)
	}
	// A source that goes leaves its panels; a panel that goes takes its circuits, and its PDUs stay
	// on none.
	write(t, s, func(tx *sql.Tx) error { return s.DeletePowerSource(ctx, tx, f.srcA, src.Version) })
	if p, err := s.GetPowerPanel(ctx, s.Read(), f.panelA); err != nil || p.SourceID != nil || p.Circuits != 1 {
		t.Fatalf("%+v %v", p, err)
	}
	p, _ := s.GetPowerPanel(ctx, s.Read(), f.panelA)
	write(t, s, func(tx *sql.Tx) error { return s.DeletePowerPanel(ctx, tx, f.panelA, p.Version) })
	if _, err := s.GetPowerCircuit(ctx, s.Read(), f.circA); err != ErrNotFound {
		t.Fatalf("the circuit of a deleted panel: %v", err)
	}
	if on, err := s.PDUCircuit(ctx, s.Read(), f.pduA); err != nil || on != nil {
		t.Fatalf("pdu-a is on %v, %v", on, err)
	}
	// A device that goes takes its place on a circuit with it.
	d, _ := s.GetDevice(ctx, s.Read(), f.pduB)
	write(t, s, func(tx *sql.Tx) error { return s.DeleteDevice(ctx, tx, f.pduB, d.Version, true) })
	if c, err := s.GetPowerCircuit(ctx, s.Read(), f.circB); err != nil || len(c.PDUs) != 0 {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestPowerChainLoads(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	f := newChainFixture(t, s)
	c, err := s.PowerChain(ctx, s.Read(), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	// PDU A carries half of each of both1 and both2 and all of on-a; B the other halves and single-b.
	a, b := nodeOf(c, "pdu", f.pduA), nodeOf(c, "pdu", f.pduB)
	if a == nil || a.LoadW != 1600 || a.Devices != 3 || a.Read != 3 || *a.RatedW != 3680 || a.Side != "A" || *a.ParentID != f.circA || a.Measured {
		t.Fatalf("pdu-a %+v", a)
	}
	if b.LoadW != 1400 || b.Devices != 3 {
		t.Fatalf("pdu-b %+v", b)
	}
	// Above the PDUs the same; when A fails, B takes all of both1 and both2.
	if src := nodeOf(c, "source", f.srcB); src.LoadW != 1400 || *src.WorstW != 2400 || src.WorstIf.Name != "UPS-A" || src.Devices != 3 {
		t.Fatalf("UPS-B %+v %+v", src, src.WorstIf)
	}
	if c.OneSource != 1 || c.Unplugged != 0 || len(c.Racks) != 1 || *c.Racks[0].LoadW != 3000 || c.Racks[0].LeftW != nil {
		t.Fatalf("%+v", c)
	}
	// Each of both1's cords comes another way, and on-a's both through PDU A.
	feeds, err := s.DeviceFeeds(ctx, s.Read(), f.both1)
	if err != nil || len(feeds.Cords) != 2 || feeds.Shared != nil || feeds.Cords[0].Source.Name != "UPS-A" || feeds.Cords[1].Circuit.Name != "B-1" || feeds.Cords[1].Outlet != "1" || feeds.Cords[1].Side != "B" {
		t.Fatalf("%+v %v", feeds, err)
	}
	if feeds, err := s.DeviceFeeds(ctx, s.Read(), f.onA); err != nil || feeds.Shared == nil || feeds.Shared.Level != "pdu" || feeds.Shared.Name != "pdu-a" {
		t.Fatalf("%+v %v", feeds, err)
	}
	// UPS-A fails: on-a goes dark, both1 and both2 are left on B, and B carries their whole draw.
	out, err := s.PowerFailure(ctx, s.Read(), "source", f.srcA)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Dark) != 1 || out.Dark[0].Name != "on-a" || out.Dark[0].Left != 0 || len(out.OneWay) != 2 || out.OneWay[0].Name != "both1" || out.OneWay[0].Left != 1 {
		t.Fatalf("%+v", out)
	}
	if len(out.Racks) != 1 || out.Racks[0].Dark != 1 || out.Racks[0].OneWay != 2 {
		t.Fatalf("%+v", out.Racks)
	}
	moved := map[string]model.PowerShift{}
	for _, l := range out.Loads {
		moved[l.Level+" "+l.Name] = l
	}
	if l := moved["pdu pdu-b"]; l.BeforeW != 1400 || l.AfterW != 2400 || len(out.Loads) != 4 {
		t.Fatalf("%+v", out.Loads)
	}
	// The circuit of B fails: single-b goes dark, and the panel of A carries both1 and both2 alone.
	out, err = s.PowerFailure(ctx, s.Read(), "circuit", f.circB)
	if err != nil || len(out.Dark) != 1 || out.Dark[0].Name != "single-b" || len(out.OneWay) != 2 {
		t.Fatalf("%+v %v", out, err)
	}
	for _, l := range out.Loads {
		if l.Level == "panel" && l.ID == f.panelB && l.AfterW != 0 || l.Level == "panel" && l.ID == f.panelA && l.AfterW != 2600 {
			t.Fatalf("%+v", out.Loads)
		}
	}
	if _, err := s.PowerFailure(ctx, s.Read(), "circuit", 999); err != ErrNotFound {
		t.Fatalf("a circuit that is not there: %v", err)
	}
	// A PDU that measures itself carries what it measures, and what moves onto it is added.
	ran(t, s, f.pduB, "snmp", "ok", &Observation{Facts: map[string]any{"pdu.power_watts": 1500.0}})
	if c, err = s.PowerChain(ctx, s.Read(), 0, 0); err != nil || nodeOf(c, "pdu", f.pduB).LoadW != 1500 || !nodeOf(c, "pdu", f.pduB).Measured || nodeOf(c, "circuit", f.circB).LoadW != 1500 {
		t.Fatalf("%+v %v", nodeOf(c, "pdu", f.pduB), err)
	}
	// A rack's own: only its PDUs and what is above them.
	if c, err = s.PowerChain(ctx, s.Read(), 0, f.rack); err != nil || len(c.Nodes) != 8 {
		t.Fatalf("%+v %v", c, err)
	}
}

// Before anything is read the parts carry what nobody knows, and so does a rack with devices in it; an
// empty rack has all of its budget left.
func TestPowerChainUnread(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	f := newChainFixture(t, s)
	write(t, s, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM device_now"); err != nil {
			return err
		}
		budget := int64(6000)
		if _, err := tx.Exec("UPDATE racks SET power_budget_w = ?", budget); err != nil {
			return err
		}
		_, err := s.CreateRack(ctx, tx, &model.RackInput{RoomID: f.room, Name: "Z9", XMM: 6000, YMM: 6000, WidthMM: 600, DepthMM: 1000, HeightU: 42, Status: "active", PowerBudgetW: &budget})
		return err
	})
	c, err := s.PowerChain(ctx, s.Read(), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range c.Nodes {
		if n.Known || n.LoadW != 0 {
			t.Fatalf("%s %s with nothing read: known %v, %v W", n.Level, n.Name, n.Known, n.LoadW)
		}
	}
	for _, r := range c.Racks {
		if empty := r.RackName == "Z9"; empty && (r.LeftW == nil || *r.LeftW != 6000 || r.LoadW == nil) || !empty && (r.LeftW != nil || r.LoadW != nil) {
			t.Fatalf("%+v", r)
		}
	}
	// One device that says what it draws makes its PDUs and all above them known, and only those.
	draws(t, s, map[int64]float64{f.onA: 600})
	if c, err = s.PowerChain(ctx, s.Read(), 0, 0); err != nil || !nodeOf(c, "source", f.srcA).Known || !nodeOf(c, "pdu", f.pduA).Known || nodeOf(c, "pdu", f.pduB).Known || nodeOf(c, "source", f.srcB).Known {
		t.Fatalf("%+v %v", c, err)
	}
}

// The faults of the chain: a device whose cords all come through one part, and a part that would
// go over its rating when its partner fails. Each is said once, stays through the device's own
// check, and goes when it is put right.
func TestPowerChainIssues(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	f := newChainFixture(t, s)
	open := func() map[string][]model.Issue {
		t.Helper()
		out := map[string][]model.Issue{}
		list, _, err := s.ListIssues(ctx, s.Read(), IssueFilter{})
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range list {
			if i.Code == health.PowerSingleSource || i.Code == health.PowerFailoverOver {
				out[i.DeviceName] = append(out[i.DeviceName], i)
			}
		}
		return out
	}
	if _, err := s.RecheckPower(ctx); err != nil {
		t.Fatal(err)
	}
	got := open()
	if len(got) != 1 || len(got["on-a"]) != 1 || got["on-a"][0].Subject != "pdu-a" || got["on-a"][0].Detail != "pdu" || *got["on-a"][0].Value != 2 {
		t.Fatalf("%+v", got)
	}
	// More load on B: with A gone, PDU B would carry 2400 + 2000 W of its 3680.
	draws(t, s, map[int64]float64{f.both1: 2000, f.both2: 2000})
	changed, err := s.RecheckPower(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got = open()
	if len(got["pdu-a"]) != 2 || len(got["pdu-b"]) != 2 || len(changed) != 2 {
		t.Fatalf("%v %+v", changed, got)
	}
	for _, i := range got["pdu-b"] {
		// PDU B with 2400 + 2000 of 3680 W, and so its circuit, as both are rated alike; UPS-A is the
		// first part whose failure it is.
		if i.Code != health.PowerFailoverOver || *i.Value != 120 || i.Unit != "percent" || i.Detail != "UPS-A" || i.Subject != "pdu-b" && i.Subject != "B-1" {
			t.Fatalf("%+v", i)
		}
	}
	// PDU A with 2600 + 2000 W when B fails.
	for _, i := range got["pdu-a"] {
		if *i.Value != 125 || i.Detail != "UPS-B" {
			t.Fatalf("%+v", i)
		}
	}
	// The device's own check leaves them be.
	write(t, s, func(tx *sql.Tx) error { return recomputeIssues(ctx, tx, f.onA) })
	if len(open()["on-a"]) != 1 {
		t.Fatal("the device's own check closed the fault of the chain")
	}
	// A second recheck changes nothing.
	if changed, err := s.RecheckPower(ctx); err != nil || len(changed) != 0 {
		t.Fatalf("%v %v", changed, err)
	}
	// on-a gets its second cord on B, and the draw goes back down.
	var cable int64
	write(t, s, func(tx *sql.Tx) error {
		return tx.QueryRow("SELECT cable_id FROM cable_ends WHERE device_id = ? AND port = 'psu2'", f.onA).Scan(&cable)
	})
	c, _ := s.GetCable(ctx, s.Read(), cable)
	in := c.CableInput
	in.B = &model.CableEnd{DeviceID: f.pduB, Port: "4"}
	write(t, s, func(tx *sql.Tx) error { return s.UpdateCable(ctx, tx, cable, c.Version, &in) })
	draws(t, s, map[int64]float64{f.both1: 1000, f.both2: 1000})
	write(t, s, func(tx *sql.Tx) error { _, err := s.RecheckPowerIn(ctx, tx); return err })
	if got := open(); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	// A device that is not in use has no fault of its power.
	d, _ := s.GetDevice(ctx, s.Read(), f.singleB)
	plugIn(t, s, f.singleB, "psu2", f.pduB, "5")
	in2 := d.DeviceInput
	in2.Status = "offline"
	write(t, s, func(tx *sql.Tx) error { return s.UpdateDevice(ctx, tx, f.singleB, d.Version, &in2, true) })
	if _, err := s.RecheckPower(ctx); err != nil || len(open()) != 0 {
		t.Fatalf("%+v %v", open(), err)
	}
}

// Circuits of other phases than the panel's last one have the voltage of the panel for them.
func TestCircuitsOfOtherPhases(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, _ := fixture(t, s)
	var panel int64
	add := func(name string, shape CircuitShape) *model.PowerCircuit {
		t.Helper()
		var ids []int64
		write(t, s, func(tx *sql.Tx) (err error) {
			ids, err = s.AddCircuits(ctx, tx, panel, []string{name}, nil, shape)
			return err
		})
		c, err := s.GetPowerCircuit(ctx, s.Read(), ids[0])
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	write(t, s, func(tx *sql.Tx) (err error) {
		volts := int64(400)
		panel, err = s.CreatePowerPanel(ctx, tx, &model.PowerPanelInput{RoomID: room, Name: "PP", Volts: &volts, Phases: 3})
		return err
	})
	for _, c := range []struct {
		name  string
		shape CircuitShape
		volts int64
	}{{"1", CircuitShape{Amps: 32}, 230}, {"2", CircuitShape{Phases: 3}, 400}, {"3", CircuitShape{}, 400}, {"4", CircuitShape{Phases: 1}, 230}, {"5", CircuitShape{Phases: 3, Volts: 208}, 208}} {
		if got := add(c.name, c.shape); got.Volts != c.volts || got.Amps != 32 {
			t.Errorf("circuit %s: %d V, %d A, want %d V", c.name, got.Volts, got.Amps, c.volts)
		}
	}
}
