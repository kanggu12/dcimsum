package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
)

// person adds a user, and gives a context of writes that the user makes.
func person(t *testing.T, s *Store, name string) (int64, context.Context) {
	t.Helper()
	ctx := context.Background()
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) {
		id, err = insertID(ctx, tx, "INSERT INTO users (username, display_name, role, password_hash, created_at, updated_at) VALUES (?, ?, 'operator', 'x', 1, 1)", strings.ToLower(name), name)
		return err
	})
	return id, WithWriter(ctx, Writer{Name: strings.ToLower(name), UserID: id})
}

// hold is a reservation of units, for a number of devices.
func hold(rack int64, name string, unit, high, devices, each int64) model.RackReservationInput {
	return model.RackReservationInput{RackID: rack, Name: name, PositionU: unit, HeightU: high, Face: "front", FullDepth: true, Devices: devices, DeviceU: each, DeviceBays: 1, Kind: "server"}
}

// reserve stores a reservation in the name of ctx's writer.
func reserve(t *testing.T, ctx context.Context, s *Store, in model.RackReservationInput) int64 {
	t.Helper()
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) { id, err = s.CreateRackReservation(ctx, tx, &in, false); return })
	return id
}

// kept is a reservation as it is now, nil once it is over.
func kept(t *testing.T, s *Store, id int64) *model.RackReservation {
	t.Helper()
	r, err := s.GetRackReservation(context.Background(), s.Read(), id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// at is a device for a unit of a rack.
func at(rack int64, name string, unit, high int64) model.DeviceInput {
	in := device(name)
	in.RackID, in.PositionU, in.HeightU = &rack, &unit, high
	return in
}

// refused is the code that a write was refused with, "" when it went through.
func refused(t *testing.T, err error) (string, *FieldError) {
	t.Helper()
	if err == nil {
		return "", nil
	}
	var fe *FieldError
	if !errors.As(err, &fe) {
		t.Fatalf("no field error: %v", err)
	}
	return fe.Code, fe
}

// The units that somebody reserved are refused to everybody else, with whose they are; whoever insists puts a device
// there all the same, and the reservation stays and says what is left of it.
func TestReservedUnitsAreRefused(t *testing.T) {
	s := open(t)
	_, _, rack := fixture(t, s)
	_, mina := person(t, s, "Mina")
	_, olive := person(t, s, "Olive")
	in := hold(rack, "GPU batch", 5, 8, 4, 2)
	in.Until, in.PowerW, in.WeightKG = ptr("2031-01-10"), ptr(int64(3200)), ptr(100.0)
	id := reserve(t, mina, s, in)
	r := kept(t, s, id)
	if r.KeptBy != "Mina" || r.RackName != "A01" || r.RoomName != "Hall A" || r.OpenU != 8 || r.Over {
		t.Fatalf("%+v", r)
	}

	put := func(ctx context.Context, d model.DeviceInput, force bool) error {
		return s.Write(ctx, func(tx *sql.Tx) error { _, err := s.CreateDevice(ctx, tx, &d, force); return err })
	}
	code, fe := refused(t, put(olive, at(rack, "web1", 12, 1), false))
	if code != "reserved" || fe.Field != "position_u" || len(fe.Blockers) != 1 || fe.Blockers[0] != (Ref{Entity: "rack_reservation", ID: id, Name: "GPU batch", By: "Mina"}) {
		t.Fatalf("%q %+v", code, fe)
	}
	for _, word := range []string{"U5-U12", "GPU batch", "Mina", "2031-01-10"} {
		if !strings.Contains(fe.Detail, word) {
			t.Errorf("%q does not say %s", fe.Detail, word)
		}
	}
	// A write that nobody is named for is not the one who reserved them either.
	if code, _ := refused(t, put(context.Background(), at(rack, "web1", 5, 1), false)); code != "reserved" {
		t.Errorf("a write of nobody: %q", code)
	}
	if code, _ := refused(t, put(olive, at(rack, "beside", 13, 1), false)); code != "" {
		t.Errorf("a unit above it: %q", code)
	}
	// A device that is there already is not moved into them either.
	other := mount(t, s, rack, "db1", 30, 1, 1, 1)
	move := func(ctx context.Context, force bool) error {
		return s.Write(ctx, func(tx *sql.Tx) error {
			return s.MoveDevices(ctx, tx, []Move{{ID: other, Version: 1, RackID: &rack, PositionU: ptr(int64(12)), Face: "front", Bays: 1, Bay: 1}}, force)
		})
	}
	if code, fe := refused(t, move(olive, false)); code != "reserved" || fe.Field != "items[0].position_u" {
		t.Errorf("a move into them: %q %+v", code, fe)
	}
	if err := move(olive, true); err != nil {
		t.Fatal(err)
	}
	if r = kept(t, s, id); r == nil || r.HeightU != 8 || r.OpenU != 7 || r.Devices != 4 {
		t.Fatalf("after someone took a unit all the same: %+v", r)
	}
	// What is reserved counts toward what is left of the rack: the unit taken is counted once, as used.
	k, err := s.GetRack(context.Background(), s.Read(), rack)
	if err != nil || k.UsedU != 2 || k.ReservedU != 7 || k.Reservations != 1 || k.ReservedW != 2800 || k.ReservedKG != 87.5 {
		t.Errorf("%+v %v", k, err)
	}
	// The save of a device that stays where it is asks nothing.
	write(t, s, func(tx *sql.Tx) error {
		d, err := s.GetDevice(olive, tx, other)
		if err != nil {
			return err
		}
		d.Description = "in the way"
		return s.UpdateDevice(olive, tx, other, d.Version, &d.DeviceInput, false)
	})
}

// The devices of the one who reserved units go into them one by one, from either end: the reservation gets smaller,
// counts on, and ends with the last of them. The audit log says so.
func TestReservationFillsUp(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	_, mina := person(t, s, "Mina")
	in := hold(rack, "Web tier", 1, 8, 4, 2)
	in.DeviceName, in.PowerW, in.WeightKG = "web1", ptr(int64(3200)), ptr(100.0)
	id := reserve(t, mina, s, in)
	put := func(name string, unit int64) {
		t.Helper()
		d := at(rack, name, unit, 2)
		if err := s.Write(mina, func(tx *sql.Tx) error { _, err := s.CreateDevice(mina, tx, &d, false); return err }); err != nil {
			t.Fatal(err)
		}
	}
	put("web1", 1)
	if r := kept(t, s, id); r == nil || r.PositionU != 3 || r.HeightU != 6 || r.Devices != 3 || r.DeviceName != "web2" || *r.PowerW != 2400 || *r.WeightKG != 75 || r.OpenU != 6 {
		t.Fatalf("after the first: %+v", r)
	}
	// The third one comes before the second: the name to go on from stays.
	put("web3", 7)
	if r := kept(t, s, id); r == nil || r.PositionU != 3 || r.HeightU != 4 || r.Devices != 2 || r.DeviceName != "web2" {
		t.Fatalf("after one at the top: %+v", r)
	}
	put("web2", 3)
	if r := kept(t, s, id); r == nil || r.PositionU != 5 || r.HeightU != 2 || r.Devices != 1 || r.DeviceName != "web4" {
		t.Fatalf("after the second, with web3 there already: %+v", r)
	}
	put("web4", 5)
	if r := kept(t, s, id); r != nil {
		t.Fatalf("after the last: %+v", r)
	}
	entries, err := s.ListAudit(ctx, s.Read(), AuditFilter{Entity: "rack_reservation", Limit: 10})
	if err != nil || len(entries) != 4 || entries[0].Action != "rack_reservation.filled" || entries[0].Actor != "mina" || entries[0].Summary != "Web tier (A01 U5-U6)" {
		t.Errorf("%+v %v", entries, err)
	}
}

// Devices named to come for a reservation go in whoever stores them. As many as it is for end it, also when they went
// to other units of its rack; with fewer the rest stays reserved.
func TestDevicesThatNameTheirReservation(t *testing.T) {
	s := open(t)
	_, _, rack := fixture(t, s)
	_, mina := person(t, s, "Mina")
	_, olive := person(t, s, "Olive")
	store := func(ids []int64, devs ...model.DeviceInput) error {
		return s.Write(olive, func(tx *sql.Tx) error {
			return s.StoreFor(olive, tx, ids, func(ctx context.Context) error {
				_, err := s.CreateDevices(ctx, tx, devs, false)
				return err
			}, func(r int64) int64 { return int64(len(devs)) })
		})
	}
	id := reserve(t, mina, s, hold(rack, "Batch", 1, 4, 4, 1))
	if err := store([]int64{id}, at(rack, "a1", 1, 1), at(rack, "a2", 2, 1)); err != nil {
		t.Fatal(err)
	}
	if r := kept(t, s, id); r == nil || r.PositionU != 3 || r.HeightU != 2 || r.Devices != 2 {
		t.Fatalf("two of four came: %+v", r)
	}
	// The other two go elsewhere in the rack.
	if err := store([]int64{id}, at(rack, "a3", 20, 1), at(rack, "a4", 21, 1)); err != nil {
		t.Fatal(err)
	}
	if r := kept(t, s, id); r != nil {
		t.Fatalf("all of them came: %+v", r)
	}
	// One that is over by now is passed over, and its units are free.
	if err := store([]int64{id}, at(rack, "a5", 3, 1)); err != nil {
		t.Fatal(err)
	}
}

// Units are reserved once, inside their rack and with room for the devices they are for; a rack is not deleted or made
// lower under them.
func TestReservationRules(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, rack := fixture(t, s)
	_, mina := person(t, s, "Mina")
	mount(t, s, rack, "db1", 30, 2, 1, 1)
	first := reserve(t, mina, s, hold(rack, "First", 10, 4, 0, 0))
	for _, c := range []struct {
		name  string
		in    model.RackReservationInput
		code  string
		field string
	}{
		{"units of another reservation, one's own too", hold(rack, "x", 13, 2, 0, 0), "reserved", "position_u"},
		{"units with a device in them", hold(rack, "x", 28, 3, 0, 0), "overlap", "position_u"},
		{"over the top of the rack", hold(rack, "x", 40, 4, 0, 0), "out_of_rack", "height_u"},
		{"fewer units than its devices need", hold(rack, "x", 1, 5, 3, 2), "invalid", "devices"},
		{"no such rack", hold(rack+99, "x", 1, 5, 0, 0), "not_found", "rack_id"},
		{"a day that is none", func() model.RackReservationInput {
			v := hold(rack, "x", 1, 1, 0, 0)
			v.Until = ptr("2031-02-30")
			return v
		}(), "invalid", "until"},
	} {
		err := s.Write(mina, func(tx *sql.Tx) error { _, err := s.CreateRackReservation(mina, tx, &c.in, false); return err })
		if code, fe := refused(t, err); code != c.code || fe.Field != c.field {
			t.Errorf("%s: %q %+v", c.name, code, fe)
		}
	}
	// Four nodes side by side need the units of one row each time.
	nodes := hold(rack, "nodes", 1, 4, 8, 2)
	nodes.DeviceBays = 4
	reserve(t, mina, s, nodes)
	// The rear alone is free behind a shallow reservation of the front.
	front, rear := hold(rack, "front", 20, 1, 0, 0), hold(rack, "rear", 20, 1, 0, 0)
	front.FullDepth, rear.FullDepth, rear.Face = false, false, "rear"
	reserve(t, mina, s, front)
	reserve(t, mina, s, rear)

	r := kept(t, s, first)
	err := s.Write(ctx, func(tx *sql.Tx) error {
		k, err := s.GetRack(ctx, tx, rack)
		if err != nil {
			return err
		}
		k.HeightU = 31
		if err := s.UpdateRack(ctx, tx, rack, k.Version, &k.RackInput); err != nil {
			return err
		}
		// The devices end at 31 and a reservation at 20: a rack of 19 units would lose both, and says the first.
		k.HeightU = 12
		return s.UpdateRack(ctx, tx, rack, k.Version+1, &k.RackInput)
	})
	if code, _ := refused(t, err); code != "too_short" {
		t.Errorf("a rack made lower than what is reserved: %q", code)
	}
	var empty int64
	write(t, s, func(tx *sql.Tx) (err error) {
		empty, err = s.CreateRack(ctx, tx, &model.RackInput{RoomID: room, Name: "A02", XMM: 600, WidthMM: 600, DepthMM: 1200, HeightU: 20, Status: "active", Tags: model.Tags{}})
		return err
	})
	moved := r.RackReservationInput
	moved.RackID, moved.PositionU = empty, 17
	write(t, s, func(tx *sql.Tx) error { return s.UpdateRackReservation(ctx, tx, first, r.Version, &moved) })
	if r = kept(t, s, first); r.RackName != "A02" || r.UserID == nil || r.KeptBy != "Mina" {
		t.Errorf("moved by someone else, it is another's: %+v", r)
	}
	var iu *InUseError
	err = s.Write(ctx, func(tx *sql.Tx) error { return s.DeleteRack(ctx, tx, empty, 1) })
	if !errors.As(err, &iu) || len(iu.Blockers) != 1 || iu.Blockers[0].Entity != "rack_reservation" {
		t.Errorf("a rack with units reserved: %v", err)
	}
	err = s.Write(ctx, func(tx *sql.Tx) error {
		k, err := s.GetRack(ctx, tx, empty)
		if err != nil {
			return err
		}
		k.HeightU = 19
		return s.UpdateRack(ctx, tx, empty, k.Version, &k.RackInput)
	})
	if code, fe := refused(t, err); code != "too_short" || !strings.Contains(fe.Detail, "20") {
		t.Errorf("lower than what is reserved: %q %+v", code, fe)
	}
}

// A reservation whose day has passed is an issue of its rack at once, still holds its units, and is none any more when
// it is extended or let go.
func TestReservationOver(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	_, mina := person(t, s, "Mina")
	today, err := s.Today(ctx)
	if err != nil {
		t.Fatal(err)
	}
	issues := func() []model.Issue {
		t.Helper()
		list, _, err := s.ListIssues(ctx, s.Read(), IssueFilter{Code: model.ReservationOver})
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	last := hold(rack, "Its last day", 1, 1, 0, 0)
	last.Until = &today
	reserve(t, mina, s, last)
	if n := issues(); len(n) != 0 {
		t.Fatalf("on its last day: %+v", n)
	}
	late := hold(rack, "Late", 5, 2, 0, 0)
	late.Until = ptr(dayAfter(today, -3))
	id := reserve(t, mina, s, late)
	n := issues()
	if len(n) != 1 || n[0].Subject != "Late" || n[0].RackID == nil || *n[0].RackID != rack || n[0].Value == nil || *n[0].Value != 3 || n[0].Detail != *late.Until || n[0].Level != health.Warning {
		t.Fatalf("%+v", n)
	}
	// The look at everything once a minute finds the same.
	if changed, err := s.Rewatch(ctx, Watched{}); err != nil || changed {
		t.Errorf("found otherwise a minute later: %v %v", changed, err)
	}
	k, err := s.GetRack(ctx, s.Read(), rack)
	if err != nil || k.OwnHealth != "warning" || len(k.OwnIssues) != 1 || k.OwnIssues[0] != model.ReservationOver {
		t.Errorf("%q %v %v", k.OwnHealth, k.OwnIssues, err)
	}
	d := at(rack, "web1", 5, 1)
	if code, _ := refused(t, s.Write(ctx, func(tx *sql.Tx) error { _, err := s.CreateDevice(ctx, tx, &d, false); return err })); code != "reserved" {
		t.Errorf("its units after its day: %q", code)
	}
	r := kept(t, s, id)
	if !r.Over {
		t.Error("it is not said to be over")
	}
	r.Until = ptr(dayAfter(today, 7))
	write(t, s, func(tx *sql.Tx) error {
		return s.UpdateRackReservation(ctx, tx, id, r.Version, &r.RackReservationInput)
	})
	if n := issues(); len(n) != 0 {
		t.Errorf("extended: %+v", n)
	}
}

// The device of a step comes for the reservation of whoever planned it, whoever marks the step done, and a reservation
// made after the step was planned is said before.
func TestStepsIntoReservedUnits(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	_, mina := person(t, s, "Mina")
	mine := reserve(t, mina, s, hold(rack, "Batch", 1, 2, 2, 1))
	var order int64
	step := func(name string, unit int64) int64 {
		t.Helper()
		d := at(rack, name, unit, 1)
		var id int64
		write(t, s, func(tx *sql.Tx) (err error) {
			id, err = s.AddWorkStep(mina, tx, order, &model.WorkStepInput{Kind: "install", Device: &d})
			return
		})
		return id
	}
	write(t, s, func(tx *sql.Tx) (err error) {
		order, err = s.CreateWorkOrder(mina, tx, &model.WorkOrderInput{Title: "Rack them", Kind: "install", State: "planned"}, "mina")
		return err
	})
	in, out := step("n1", 1), step("n2", 10)
	if ids, err := s.StepReservations(ctx, s.Read(), in); err != nil || len(ids) != 1 || ids[0] != mine {
		t.Errorf("%v %v", ids, err)
	}
	reserve(t, mina, s, hold(rack, "Later", 9, 3, 0, 0))
	for id, want := range map[int64]string{in: "", out: "units_reserved"} {
		st, err := s.GetWorkStep(ctx, s.Read(), order, id)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		if len(st.Changes) > 0 {
			got = st.Changes[0].Code
		}
		if got != want {
			t.Errorf("step %d: %+v, want %q", id, st.Changes, want)
		}
	}
}

// TestAMoveInItsRackIsAnArrival: a device from other units of the same rack is one of those that were to come.
func TestAMoveInItsRackIsAnArrival(t *testing.T) {
	s := open(t)
	_, _, rack := fixture(t, s)
	_, mina := person(t, s, "Mina")
	var dev int64
	in := at(rack, "n1", 1, 1)
	write(t, s, func(tx *sql.Tx) (err error) { dev, err = s.CreateDevice(mina, tx, &in, false); return })
	id := reserve(t, mina, s, hold(rack, "batch", 10, 2, 2, 1))
	write(t, s, func(tx *sql.Tx) error {
		d, err := s.GetDevice(mina, tx, dev)
		if err != nil {
			return err
		}
		return s.UpdateDevice(mina, tx, dev, d.Version, &model.DeviceInput{Name: d.Name, Kind: d.Kind, Status: d.Status, RackID: &rack, PositionU: ptr(int64(10)), HeightU: 1, Face: "front", FullDepth: true, Bays: 1, Bay: 1, PDUPhases: 1, SSHPort: 22, BMCProtocol: "none", BMCTLS: "pin", Tags: model.Tags{}}, false)
	})
	r := kept(t, s, id)
	if r.PositionU != 11 || r.HeightU != 1 || r.Devices != 1 {
		t.Errorf("U%d, %d units for %d devices are left", r.PositionU, r.HeightU, r.Devices)
	}
	// Its days alone are changed.
	to := r.RackReservationInput
	to.Until = ptr("2031-01-01")
	if err := s.Write(mina, func(tx *sql.Tx) error { return s.UpdateRackReservation(mina, tx, id, r.Version, &to) }); err != nil {
		t.Errorf("it cannot be kept for longer: %v", err)
	}
}

// TestATallerDeviceTakesTheRoomOfTwo: a device higher than those that were planned leaves room for fewer.
func TestATallerDeviceTakesTheRoomOfTwo(t *testing.T) {
	s := open(t)
	_, _, rack := fixture(t, s)
	_, mina := person(t, s, "Mina")
	id := reserve(t, mina, s, hold(rack, "batch", 5, 4, 4, 1))
	in := at(rack, "tall", 5, 2)
	write(t, s, func(tx *sql.Tx) error { _, err := s.CreateDevice(mina, tx, &in, false); return err })
	r := kept(t, s, id)
	if r.HeightU != 2 || r.Devices != 2 {
		t.Errorf("%d units for %d devices are left", r.HeightU, r.Devices)
	}
	to := r.RackReservationInput
	to.Until = ptr("2031-01-01")
	if err := s.Write(mina, func(tx *sql.Tx) error { return s.UpdateRackReservation(mina, tx, id, r.Version, &to) }); err != nil {
		t.Errorf("it cannot be kept for longer: %v", err)
	}
}

// TestATallDeviceInTheMiddle: what is left are the units that are free, and not all from the first of them to the last.
func TestATallDeviceInTheMiddle(t *testing.T) {
	s := open(t)
	_, _, rack := fixture(t, s)
	_, mina := person(t, s, "Mina")
	id := reserve(t, mina, s, hold(rack, "batch", 1, 4, 4, 1))
	in := at(rack, "tall", 2, 2)
	write(t, s, func(tx *sql.Tx) error { _, err := s.CreateDevice(mina, tx, &in, false); return err })
	if r := kept(t, s, id); r.HeightU != 4 || r.Devices != 2 {
		t.Errorf("%d units for %d devices are left, want 4 for 2", r.HeightU, r.Devices)
	}
}

// TestAnUncountedReservationKeepsTheRest: one that does not say for how many devices it is ends with its last unit.
func TestAnUncountedReservationKeepsTheRest(t *testing.T) {
	s := open(t)
	_, _, rack := fixture(t, s)
	_, mina := person(t, s, "Mina")
	for _, named := range []bool{false, true} {
		unit := int64(1)
		if named {
			unit = 21
		}
		id := reserve(t, mina, s, hold(rack, fmt.Sprint("storage ", named), unit, 10, 0, 0))
		in := at(rack, fmt.Sprint("d", named), unit, 2)
		write(t, s, func(tx *sql.Tx) error {
			put := func(ctx context.Context) error { _, err := s.CreateDevice(ctx, tx, &in, false); return err }
			if !named {
				return put(mina)
			}
			return s.StoreFor(mina, tx, []int64{id}, put, func(int64) int64 { return 1 })
		})
		if r := kept(t, s, id); r == nil || r.HeightU != 8 {
			t.Errorf("named %v: 8 of 10 units should be left: %+v", named, r)
		}
	}
}
