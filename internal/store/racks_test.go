package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// mount adds a device at a unit of a rack, in a bay of bays.
func mount(t *testing.T, s *Store, rack int64, name string, pos, h, bays, bay int64) int64 {
	t.Helper()
	in := device(name)
	in.RackID, in.PositionU, in.HeightU, in.Bays, in.Bay = &rack, &pos, h, bays, bay
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) {
		id, err = s.CreateDevice(context.Background(), tx, &in, false)
		return err
	})
	return id
}

// The nodes of a chassis share their units, however the width is split, and a device of another
// split is refused where it meets one of them.
func TestBays(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	for i := range int64(4) {
		mount(t, s, rack, "node"+itoa(int(i+1)), 10, 2, 4, i+1)
	}
	// Three across above, two of them; a half fits beside none of the thirds it meets.
	mount(t, s, rack, "third1", 12, 1, 3, 1)
	mount(t, s, rack, "third2", 12, 1, 3, 2)
	for _, c := range []struct {
		pos, bays, bay int64
		in             []string
	}{
		{11, 1, 1, []string{"node1", "node2", "node3", "node4"}},
		{10, 2, 2, []string{"node3", "node4"}},
		{11, 3, 2, []string{"node2", "node3"}},
		{12, 2, 2, []string{"third2"}},
		{12, 3, 3, nil},
		{12, 6, 5, nil},
	} {
		in := device("new")
		in.RackID, in.PositionU, in.Bays, in.Bay = &rack, &c.pos, c.bays, c.bay
		none := errors.New("not kept")
		err := s.Write(ctx, func(tx *sql.Tx) error {
			if _, err := s.CreateDevice(ctx, tx, &in, false); err != nil {
				return err
			}
			return none
		})
		var fe *FieldError
		if c.in == nil {
			if !errors.Is(err, none) {
				t.Errorf("bay %d of %d at unit %d: %v", c.bay, c.bays, c.pos, err)
			}
			continue
		}
		if !errors.As(err, &fe) || fe.Code != "overlap" || len(fe.Blockers) != len(c.in) {
			t.Errorf("bay %d of %d at unit %d: %v", c.bay, c.bays, c.pos, err)
			continue
		}
		for i, b := range fe.Blockers {
			if b.Name != c.in[i] {
				t.Errorf("bay %d of %d at unit %d is blocked by %s, want %s", c.bay, c.bays, c.pos, b.Name, c.in[i])
			}
		}
	}
	// A bay past the last is refused, in a rack or in none.
	in := device("odd")
	in.Bays, in.Bay = 2, 3
	var fe *FieldError
	if err := s.Write(ctx, func(tx *sql.Tx) error { _, err := s.CreateDevice(ctx, tx, &in, false); return err }); !errors.As(err, &fe) || fe.Field != "bay" {
		t.Errorf("bay 3 of 2: %v", err)
	}
	// A unit shared by four nodes is one unit used.
	if r, _ := s.GetRack(ctx, s.Read(), rack); r.UsedU != 3 {
		t.Errorf("%d units used", r.UsedU)
	}
}

// Devices move together: two may trade places, and one that ends up over another stops them all.
func TestMoveDevices(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, rack := fixture(t, s)
	var other int64
	write(t, s, func(tx *sql.Tx) (err error) {
		other, err = s.CreateRack(ctx, tx, &model.RackInput{RoomID: room, Name: "A02", XMM: 600, WidthMM: 600, DepthMM: 1200, HeightU: 20, Status: "active", Tags: model.Tags{}})
		return err
	})
	a, b, c := mount(t, s, rack, "a", 1, 2, 1, 1), mount(t, s, rack, "b", 3, 2, 1, 1), mount(t, s, rack, "c", 10, 1, 1, 1)
	to := func(id, version, rack, pos int64) Move {
		return Move{ID: id, Version: version, RackID: &rack, PositionU: &pos, Face: "front", Bays: 1, Bay: 1}
	}
	where := func(id int64) int64 {
		d, err := s.GetDevice(ctx, s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		if d.RackID == nil || d.PositionU == nil {
			return 0
		}
		return *d.RackID*100 + *d.PositionU
	}
	write(t, s, func(tx *sql.Tx) error {
		return s.MoveDevices(ctx, tx, []Move{to(a, 1, rack, 3), to(b, 1, rack, 1)}, false)
	})
	if where(a) != rack*100+3 || where(b) != rack*100+1 {
		t.Fatalf("after the trade: %d and %d", where(a), where(b))
	}
	// The second of two does not fit: neither moves, and the error is about the second.
	err := s.Write(ctx, func(tx *sql.Tx) error {
		return s.MoveDevices(ctx, tx, []Move{to(a, 2, other, 5), to(b, 2, rack, 10)}, false)
	})
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Code != "overlap" || fe.Field != "items[1].position_u" || len(fe.Blockers) != 1 || fe.Blockers[0].ID != c {
		t.Fatalf("over another device: %+v", err)
	}
	if where(a) != rack*100+3 {
		t.Fatalf("a refused move moved a device to %d", where(a))
	}
	// Above the top of a lower rack, refused even when forced.
	err = s.Write(ctx, func(tx *sql.Tx) error { return s.MoveDevices(ctx, tx, []Move{to(a, 2, other, 20)}, true) })
	if !errors.As(err, &fe) || fe.Code != "out_of_rack" || fe.Field != "items[0].position_u" {
		t.Fatalf("out of the rack: %v", err)
	}
	// Forced over another, it may then stay there while others of the same move go on.
	write(t, s, func(tx *sql.Tx) error { return s.MoveDevices(ctx, tx, []Move{to(b, 2, rack, 10)}, true) })
	write(t, s, func(tx *sql.Tx) error {
		return s.MoveDevices(ctx, tx, []Move{to(b, 3, rack, 10), to(a, 2, other, 1)}, false)
	})
	if where(a) != other*100+1 || where(b) != rack*100+10 {
		t.Fatalf("%d and %d", where(a), where(b))
	}
	// Out of every rack.
	write(t, s, func(tx *sql.Tx) error {
		return s.MoveDevices(ctx, tx, []Move{{ID: a, Version: 3, Face: "front", Bays: 1, Bay: 1}}, false)
	})
	if where(a) != 0 {
		t.Fatalf("still at %d", where(a))
	}
}

// Many devices are added or none is, and one in the way of another of the list is said to be.
func TestCreateDevices(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	mount(t, s, rack, "there", 5, 1, 1, 1)
	list := func(pos ...int64) []model.DeviceInput {
		out := make([]model.DeviceInput, len(pos))
		for i, p := range pos {
			out[i] = device("n" + itoa(i+1))
			out[i].RackID, out[i].PositionU = &rack, &pos[i]
			_ = p
		}
		return out
	}
	var fe *FieldError
	err := s.Write(ctx, func(tx *sql.Tx) error { _, err := s.CreateDevices(ctx, tx, list(1, 2, 2), false); return err })
	if !errors.As(err, &fe) || fe.Field != "items[2].position_u" || fe.Blockers[0].Name != "n2" || fe.Blockers[0].ID != 0 {
		t.Fatalf("two of the list in one unit: %+v", err)
	}
	err = s.Write(ctx, func(tx *sql.Tx) error { _, err := s.CreateDevices(ctx, tx, list(1, 5), false); return err })
	if !errors.As(err, &fe) || fe.Field != "items[1].position_u" || fe.Blockers[0].ID == 0 {
		t.Fatalf("over a device there: %+v", err)
	}
	if _, total, _ := s.ListDevices(ctx, s.Read(), DeviceFilter{}); total != 1 {
		t.Fatalf("%d devices after two refused lists", total)
	}
	write(t, s, func(tx *sql.Tx) error { _, err := s.CreateDevices(ctx, tx, list(1, 2, 3), false); return err })
	if r, _ := s.GetRack(ctx, s.Read(), rack); r.UsedU != 4 {
		t.Fatalf("%d units used", r.UsedU)
	}
}

// A copy of a rack stands in the nearest free place and holds planned devices of the same places,
// without what says which machine the first ones are.
func TestCopyRack(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, rack := fixture(t, s)
	write(t, s, func(tx *sql.Tx) error {
		// The place next to it is taken, by a thing that is not a rack. A zone only marks the floor.
		if _, err := s.CreateRoomObject(ctx, tx, &model.RoomObjectInput{RoomID: room, Kind: "zone", WMM: 12000, DMM: 9000}); err != nil {
			return err
		}
		_, err := s.CreateRoomObject(ctx, tx, &model.RoomObjectInput{RoomID: room, Kind: "column", XMM: 700, YMM: 100, WMM: 300, DMM: 300})
		return err
	})
	pos, ip := int64(7), "198.51.100.7"
	in := device("web-a01")
	in.RackID, in.PositionU, in.Bays, in.Bay, in.HostIP, in.RecordedSerial, in.RecordedModel = &rack, &pos, 2, 2, &ip, "S1", "M1"
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) { id, err = s.CreateDevice(ctx, tx, &in, false); return err })
	var made int64
	var ids []int64
	write(t, s, func(tx *sql.Tx) (err error) {
		made, ids, err = s.CopyRack(ctx, tx, rack, "A02", []DeviceCopy{{ID: id, Name: "web-a02"}})
		return err
	})
	r, err := s.GetRack(ctx, s.Read(), made)
	if err != nil {
		t.Fatal(err)
	}
	if r.XMM != 1200 || r.YMM != 0 || r.Name != "A02" || r.Devices != 1 {
		t.Fatalf("%+v", r)
	}
	d, err := s.GetDevice(ctx, s.Read(), ids[0])
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != "planned" || *d.PositionU != 7 || d.Bays != 2 || d.Bay != 2 || d.RecordedModel != "M1" || d.HostIP != nil || d.RecordedSerial != "" {
		t.Fatalf("%+v", d.DeviceInput)
	}
	// A room with no place left says so, and the copy is not made.
	write(t, s, func(tx *sql.Tx) error {
		_, err := s.CreateRoomObject(ctx, tx, &model.RoomObjectInput{RoomID: room, Kind: "wall", WMM: 12000, DMM: 9000})
		return err
	})
	var fe *FieldError
	err = s.Write(ctx, func(tx *sql.Tx) error { _, _, err := s.CopyRack(ctx, tx, rack, "A03", nil); return err })
	if !errors.As(err, &fe) || fe.Code != "no_place" {
		t.Fatalf("a full room: %v", err)
	}
}

// The load of a PDU is its devices' power by their cords, and all of it when it is alone.
func TestPDULoad(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	pdu := func(name string) int64 {
		in := device(name)
		volts, amps, n := int64(400), int64(32), int64(24)
		in.Kind, in.RackID, in.HeightU, in.PDUVolts, in.PDUAmps, in.PDUPhases, in.PDUOutlets = "pdu", &rack, 0, &volts, &amps, 3, &n
		var id int64
		write(t, s, func(tx *sql.Tx) (err error) { id, err = s.CreateDevice(ctx, tx, &in, false); return err })
		return id
	}
	a, b := pdu("pdu-a"), pdu("pdu-b")
	two, one := mount(t, s, rack, "two", 1, 1, 1, 1), mount(t, s, rack, "one", 2, 1, 1, 1)
	plug := func(dev int64, port string, pdu int64, outlet string) {
		write(t, s, func(tx *sql.Tx) error {
			_, err := s.CreateCable(ctx, tx, &model.CableInput{Kind: "power", Status: "connected", A: model.CableEnd{DeviceID: dev, Port: port}, B: &model.CableEnd{DeviceID: pdu, Port: outlet}})
			return err
		})
	}
	plug(two, "psu1", a, "10")
	plug(two, "psu2", b, "2")
	plug(one, "psu1", a, "9")
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO facts (device_id, key, value, source, run_id, observed_at, changed_at) VALUES (?, 'bmc.power_watts', '400', 'redfish', 1, 1, 1), (?, 'bmc.power_watts', '100', 'redfish', 1, 1, 1)`, two, one)
		if err != nil {
			return err
		}
		// Both BMCs answered just now: the watts of one that no longer answers are not added.
		_, err = tx.Exec("INSERT INTO device_now (device_id, power_from, power_ok, power_seen_at, power_watts) VALUES (?, 'bmc', 1, ?, 400), (?, 'bmc', 1, ?, 100) ON CONFLICT (device_id) DO UPDATE SET power_from = 'bmc', power_ok = 1, power_seen_at = excluded.power_seen_at, power_watts = excluded.power_watts", two, model.Now(), one, model.Now())
		return err
	})
	v, err := s.PDULoad(ctx, s.Read(), a)
	if err != nil {
		t.Fatal(err)
	}
	if v.LoadW != 300 || v.AloneW != 500 || v.Read != 2 || *v.RatedW != 22170 || *v.Count != 24 {
		t.Fatalf("%+v rated %v", v, *v.RatedW)
	}
	if len(v.Outlets) != 2 || v.Outlets[0].Port != "9" || v.Outlets[1].Cords != 2 {
		t.Fatalf("%+v", v.Outlets)
	}
	if v.MeasuredW != nil || v.MeasuredAt != nil {
		t.Fatalf("a PDU that is not read measures %+v", v)
	}
	// What the PDU says itself, with its own names for the outlets.
	row := func(outlet, state string, watts any) map[string]any {
		return map[string]any{"outlet": outlet, "name": "", "state": state, "current_amps": nil, "power_watts": watts}
	}
	ran(t, s, a, "snmp", "ok", &Observation{Facts: map[string]any{"pdu.power_watts": 512.5, "pdu.current_amps": 1.4, "pdu.outlets": []any{row("Outlet 09", "on", 310), row("10", "off", nil), row("11", "on", 5)}}})
	if v, err = s.PDULoad(ctx, s.Read(), a); err != nil || v.MeasuredW == nil || *v.MeasuredW != 512.5 || *v.MeasuredA != 1.4 || v.MeasuredAt == nil ||
		*v.Outlets[0].MeasuredW != 310 || v.Outlets[0].State != "on" || v.Outlets[1].MeasuredW != nil || v.Outlets[1].State != "off" {
		t.Fatalf("measured: %+v %v", v, err)
	}
	// The next time it leaves its outlets out: what they drew before is not what they draw now.
	time.Sleep(2 * time.Millisecond)
	ran(t, s, a, "snmp", "partial", &Observation{Facts: map[string]any{"pdu.power_watts": 498.0}})
	if v, err = s.PDULoad(ctx, s.Read(), a); err != nil || v.MeasuredW == nil || *v.MeasuredW != 498 || v.MeasuredA != nil || v.Outlets[0].MeasuredW != nil || v.Outlets[0].State != "" {
		t.Fatalf("measured without the outlets: %+v %v", v, err)
	}
	stale := func() bool {
		t.Helper()
		d, err := s.GetDevice(ctx, s.Read(), a)
		if err != nil {
			t.Fatal(err)
		}
		return d.Observed.SNMPStale
	}
	if stale() {
		t.Error("a PDU that answers is stale")
	}
	ran(t, s, a, "snmp", "failed", nil)
	if v, err = s.PDULoad(ctx, s.Read(), a); err != nil || v.MeasuredW != nil || v.Outlets[0].State != "" || !stale() {
		t.Fatalf("a PDU that no longer answers measures %+v %v", v, err)
	}
	// It is the draw of the devices that the rack adds up, and not that of the PDU again.
	st, err := s.RackStatsOf(ctx, s.Read(), 0)
	if err != nil || *st[rack].PowerW != 500 || st[rack].PowerRead != 2 || st[rack].InletMaxC != nil {
		t.Fatalf("%+v %v", st[rack], err)
	}
}

// The uplinks of a rack are the ports joined to something outside it, a cable and what LLDP saw
// at its port as one line.
func TestRackUplinks(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, rack := fixture(t, s)
	var other int64
	write(t, s, func(tx *sql.Tx) (err error) {
		other, err = s.CreateRack(ctx, tx, &model.RackInput{RoomID: room, Name: "A02", XMM: 600, WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active", Tags: model.Tags{}})
		return err
	})
	leaf, srv := mount(t, s, rack, "leaf-01", 42, 1, 1, 1), mount(t, s, rack, "web-01", 1, 1, 1, 1)
	spine, spine2 := mount(t, s, other, "spine-01", 42, 1, 1, 1), mount(t, s, other, "spine-02", 41, 1, 1, 1)
	cable := func(kind string, a int64, ap string, b int64, bp string) {
		write(t, s, func(tx *sql.Tx) error {
			_, err := s.CreateCable(ctx, tx, &model.CableInput{Kind: kind, Status: "connected", A: model.CableEnd{DeviceID: a, Port: ap}, B: &model.CableEnd{DeviceID: b, Port: bp}})
			return err
		})
	}
	cable("dac", srv, "eth0", leaf, "Ethernet1")
	cable("fiber", leaf, "Ethernet49", spine, "Ethernet1")
	cable("fiber", spine, "Ethernet2", leaf, "Ethernet50")
	cable("power", srv, "psu1", spine2, "odd")
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO observed_neighbors (device_id, local_port, chassis_id, system_name, port_id, port_descr, mgmt_address, source) VALUES
			(?, 'eth0', '', 'leaf-01', 'Ethernet1', '', '', 'ssh'),
			(?, 'eth1', '', 'spine-02.example.net', 'Ethernet7', '', '', 'ssh'),
			(?, 'Eth49', '', 'spine-01', 'Ethernet1', '', '', 'ssh'),
			(?, 'Ethernet50', '', 'spine-02', 'Ethernet2', '', '', 'ssh'),
			(?, 'eth2', '', 'db-01', '52:54:00:12:34:56', 'ens1f0', '', 'ssh')`, srv, srv, leaf, leaf, srv)
		return err
	})
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO facts (device_id, key, value, source, run_id, observed_at, changed_at) VALUES (?, 'net.interfaces', '[{"name":"eth1","state":"up","speed_mbps":25000}]', 'ssh', 1, 1, 1)`, srv)
		return err
	})
	v, err := s.RackUplinks(ctx, s.Read(), rack)
	if err != nil {
		t.Fatal(err)
	}
	if len(v) != 4 {
		t.Fatalf("%+v", v)
	}
	// lldpd on Linux gives the hardware address as the id of a port, and its name as the description.
	if u := v[3]; u.PeerName != "db-01" || u.PeerPort != "ens1f0" {
		t.Errorf("the link to a Linux host: %+v", u)
	}
	if u := v[0]; u.Port != "Ethernet49" || u.PeerName != "spine-01" || !u.Seen || u.SeenPeer != "" || u.CableID == nil || u.PeerRack != "A02" {
		t.Errorf("the cable LLDP agrees with: %+v", u)
	}
	if u := v[1]; u.Port != "Ethernet50" || u.PeerPort != "Ethernet2" || !u.Seen || u.SeenPeer != "spine-02" {
		t.Errorf("the cable LLDP disagrees with: %+v", u)
	}
	if u := v[2]; u.DeviceName != "web-01" || u.PeerName != "spine-02" || u.CableID != nil || u.State != "up" || *u.SpeedMbps != 25000 {
		t.Errorf("the link only LLDP saw: %+v", u)
	}
}

// A model is offered as most of its devices are mounted, whatever the case it was typed in.
func TestDeviceModels(t *testing.T) {
	st := open(t)
	write(t, st, func(tx *sql.Tx) error {
		for i, m := range []model.DeviceModel{
			{Manufacturer: "Dell", Model: "R760", HeightU: 2, FullDepth: true, Bays: 1},
			{Manufacturer: "Dell", Model: "R760", HeightU: 2, FullDepth: true, Bays: 1},
			{Manufacturer: "dell", Model: "r760", HeightU: 1, Bays: 2},
			{Model: "N4", HeightU: 2, FullDepth: true, Bays: 4},
			{HeightU: 1, FullDepth: true, Bays: 1},
		} {
			in := device(fmt.Sprintf("m%d", i))
			in.RecordedManufacturer, in.RecordedModel, in.HeightU, in.FullDepth, in.Bays = m.Manufacturer, m.Model, m.HeightU, m.FullDepth, m.Bays
			if _, err := st.CreateDevice(t.Context(), tx, &in, false); err != nil {
				return err
			}
		}
		return nil
	})
	got, err := st.DeviceModels(t.Context(), st.Read(), false)
	if err != nil {
		t.Fatal(err)
	}
	var is []string
	for _, m := range got {
		is = append(is, fmt.Sprintf("%s|%s|%s %dU %v %d of %d", m.Manufacturer, m.Model, m.Kind, m.HeightU, m.FullDepth, m.Bays, m.Devices))
	}
	if want := []string{"Dell|R760|server 2U true 1 of 3", "|N4|server 2U true 4 of 1"}; !slices.Equal(is, want) {
		t.Fatalf("%v, want %v", is, want)
	}
}

// A rack says what its devices weigh together, how many of them have no weight, and whether that is
// more than it may hold.
func TestRackWeight(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	_, _, rack := fixture(t, s)
	limit := func(kg *float64) {
		write(t, s, func(tx *sql.Tx) error {
			r, err := s.GetRack(ctx, tx, rack)
			if err != nil {
				return err
			}
			r.MaxWeightKG = kg
			return s.UpdateRack(ctx, tx, rack, r.Version, &r.RackInput)
		})
	}
	add := func(name string, u int64, kg *float64) {
		write(t, s, func(tx *sql.Tx) error {
			in := device(name)
			in.RackID, in.PositionU, in.WeightKG, in.RecordedModel = &rack, &u, kg, "R760"
			_, err := s.CreateDevice(ctx, tx, &in, false)
			return err
		})
	}
	over := func() int64 {
		o, err := s.GetOverview(ctx, s.Read())
		if err != nil {
			t.Fatal(err)
		}
		return o.OverWeight
	}
	kg := func(v float64) *float64 { return &v }
	look := func(want *float64, without int64) {
		t.Helper()
		r, err := s.GetRack(ctx, s.Read(), rack)
		if err != nil {
			t.Fatal(err)
		}
		if r.Unweighed != without || (r.WeightKG == nil) != (want == nil) || want != nil && *r.WeightKG != *want {
			t.Errorf("%v kg and %d without, want %v and %d", r.WeightKG, r.Unweighed, want, without)
		}
	}
	look(nil, 0)
	add("plain", 1, nil)
	look(nil, 1)
	// Three times 0.1 is a hair over 0.3 in a computer, and is not over a limit of 0.3 kg.
	limit(kg(0.3))
	for i := range int64(3) {
		add(fmt.Sprintf("light-%d", i), 2+i, kg(0.1))
	}
	look(kg(0.3), 1)
	if n := over(); n != 0 {
		t.Errorf("%d racks over at their limit", n)
	}
	add("heavy", 10, kg(0.001))
	if n := over(); n != 1 {
		t.Errorf("%d racks over, a gram over the limit", n)
	}
	limit(nil)
	if n := over(); n != 0 {
		t.Errorf("%d racks over without a limit", n)
	}
	// A new one of the model is offered the weight that most of them have.
	models, err := s.DeviceModels(ctx, s.Read(), false)
	if err != nil || len(models) != 1 || models[0].WeightKG == nil || *models[0].WeightKG != 0.1 {
		t.Errorf("%+v, %v", models, err)
	}
	// And a copy of the rack weighs the same.
	write(t, s, func(tx *sql.Tx) error {
		list, _, err := s.ListDevices(ctx, tx, DeviceFilter{RackID: rack, Limit: 10})
		if err != nil {
			return err
		}
		copies := []DeviceCopy{}
		for _, d := range list {
			copies = append(copies, DeviceCopy{ID: d.ID, Name: d.Name + "-b"})
		}
		id, _, err := s.CopyRack(ctx, tx, rack, "A02", copies)
		if err != nil {
			return err
		}
		r, err := s.GetRack(ctx, tx, id)
		if err != nil || r.WeightKG == nil || *r.WeightKG != 0.301 {
			return fmt.Errorf("the copy weighs %v, %w", r.WeightKG, err)
		}
		return nil
	})
}

// The places beside a rack come each once, all of them, and never a nearer one after a further one;
// and the first of a very large room are there at once.
func TestNearestPlaces(t *testing.T) {
	const along, off = 23, 4
	seen := map[[2]int64]bool{}
	last := int64(-1)
	abs := func(n int64) int64 { return max(n, -n) }
	for a, o := range nearest(along, off) {
		far := abs(a) + 10*abs(o)
		if far < last || abs(a) > along || abs(o) > off || seen[[2]int64{a, o}] {
			t.Fatalf("%d along and %d off comes after one %d away", a, o, last)
		}
		last, seen[[2]int64{a, o}] = far, true
	}
	if want := (2*along + 1) * (2*off + 1); len(seen) != want {
		t.Errorf("%d places, want %d", len(seen), want)
	}
	first := [][2]int64{}
	for a, o := range nearest(10_000_000, 10_000_000) {
		if first = append(first, [2]int64{a, o}); len(first) == 5 {
			break
		}
	}
	if first[0] != [2]int64{0, 0} || !slices.Contains(first, [2]int64{1, 0}) || !slices.Contains(first, [2]int64{-1, 0}) {
		t.Errorf("%v", first)
	}
}

// A port is held to what a name is: with a line break or a control character in it, its label is no
// picture and its backup goes into no MySQL.
func TestPortsShowWhatTheyAre(t *testing.T) {
	s := open(t)
	ids := lldpSite(t, s)
	for _, port := range []string{"eth0\nx", "eth\u0001", "eth\u202e0"} {
		err := s.Write(context.Background(), func(tx *sql.Tx) error {
			_, err := s.CreateCable(context.Background(), tx, &model.CableInput{Kind: "copper", Status: "connected", A: model.CableEnd{DeviceID: ids["cn01"], Port: port}})
			return err
		})
		var fe *FieldError
		if !errors.As(err, &fe) || fe.Field != "a.port" {
			t.Errorf("%q: %v", port, err)
		}
	}
}
