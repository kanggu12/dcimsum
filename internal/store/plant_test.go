package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// snmpSays has a device say facts over SNMP just now, or, with ok false, go silent after it said
// them.
func snmpSays(t *testing.T, s *Store, id int64, ok bool, facts map[string]string) {
	t.Helper()
	write(t, s, func(tx *sql.Tx) error {
		now := model.Now()
		for k, v := range facts {
			if _, err := tx.Exec(`INSERT INTO facts (device_id, key, value, source, run_id, observed_at, changed_at) VALUES (?, ?, ?, 'snmp', 1, ?, ?)
				ON CONFLICT (device_id, key) DO UPDATE SET value = excluded.value, observed_at = excluded.observed_at`, id, k, v, now, now); err != nil {
				return err
			}
		}
		flag := 0
		if ok {
			flag = 1
		}
		_, err := tx.Exec("INSERT INTO device_now (device_id, snmp_ok, snmp_seen_at) VALUES (?, ?, ?) ON CONFLICT (device_id) DO UPDATE SET snmp_ok = excluded.snmp_ok, snmp_seen_at = excluded.snmp_seen_at", id, flag, now)
		return err
	})
}

// plantUnit makes a device of a kind that stands in no rack.
func plantUnit(t *testing.T, s *Store, name, kind string) int64 {
	t.Helper()
	in := device(name)
	in.Kind, in.HeightU = kind, 0
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) {
		id, err = s.CreateDevice(context.Background(), tx, &in, false)
		return err
	})
	return id
}

func TestRoomObjectStandsForADevice(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, _ := fixture(t, s)
	crah := plantUnit(t, s, "crah-1", "cooling")
	ups := plantUnit(t, s, "ups-a", "ups")
	object := func(kind string, device *int64) model.RoomObjectInput {
		return model.RoomObjectInput{RoomID: room, Kind: kind, Label: "CRAH 1", XMM: 0, YMM: 1800, WMM: 900, DMM: 1800, TextSize: "normal", DeviceID: device}
	}
	refused := func(in model.RoomObjectInput, code string) {
		t.Helper()
		err := s.Write(ctx, func(tx *sql.Tx) error {
			_, err := s.CreateRoomObject(ctx, tx, &in)
			return err
		})
		var fe *FieldError
		if !errors.As(err, &fe) || fe.Field != "device_id" || fe.Code != code {
			t.Fatalf("%s: %v", in.Kind, err)
		}
	}
	// A cooling unit on the plan stands for a cooling unit, not for a UPS, and a column for none.
	refused(object("cooling", &ups), "invalid")
	refused(object("column", &crah), "invalid")
	refused(object("cooling", ptr(int64(9999))), "not_found")
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) {
		in := object("cooling", &crah)
		id, err = s.CreateRoomObject(ctx, tx, &in)
		return err
	})
	got, err := s.GetRoomObject(ctx, s.Read(), id)
	if err != nil || got.DeviceID == nil || *got.DeviceID != crah {
		t.Fatalf("%+v %v", got, err)
	}
	// A plan saved over it keeps it, as the move starts from what is stored.
	write(t, s, func(tx *sql.Tx) error {
		in := got.RoomObjectInput
		in.XMM = 600
		return s.UpdateRoomObject(ctx, tx, id, got.Version, &in)
	})
	if got, _ = s.GetRoomObject(ctx, s.Read(), id); got.DeviceID == nil || got.XMM != 600 {
		t.Fatalf("%+v", got)
	}
	// The device gone, the object stays and stands for nothing.
	write(t, s, func(tx *sql.Tx) error { return s.DeleteDevice(ctx, tx, crah, 1, false) })
	if got, err = s.GetRoomObject(ctx, s.Read(), id); err != nil || got.DeviceID != nil {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestPlantSaysWhatTheUnitsSay(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	f := newChainFixture(t, s)
	ups := plantUnit(t, s, "ups-a", "ups")
	crah := plantUnit(t, s, "crah-1", "cooling")
	silent := plantUnit(t, s, "crah-2", "cooling")
	write(t, s, func(tx *sql.Tx) error {
		src, err := s.GetPowerSource(ctx, tx, f.srcA)
		if err != nil {
			return err
		}
		in := src.PowerSourceInput
		in.DeviceID = &ups
		if err := s.UpdatePowerSource(ctx, tx, f.srcA, src.Version, &in); err != nil {
			return err
		}
		for _, o := range []model.RoomObjectInput{
			{RoomID: f.room, Kind: "cooling", Label: "CRAH 1", XMM: 0, YMM: 1800, WMM: 900, DMM: 1800, TextSize: "normal", DeviceID: &crah},
			{RoomID: f.room, Kind: "cooling", Label: "CRAH 2", XMM: 11100, YMM: 1800, WMM: 900, DMM: 1800, TextSize: "normal", DeviceID: &silent},
		} {
			if _, err := s.CreateRoomObject(ctx, tx, &o); err != nil {
				return err
			}
		}
		return nil
	})
	snmpSays(t, s, ups, true, map[string]string{"ups.on_battery": "true", "ups.charge_pct": "64", "ups.runtime_seconds": "1080", "ups.load_pct": "37", "ups.output_source": `"battery"`})
	snmpSays(t, s, crah, true, map[string]string{"cooling.mode": `"on"`, "cooling.supply_c": "18.5", "cooling.return_c": "31.2", "cooling.leak": "false",
		"cooling.alarms": `[{"alarm":"Air filter clogged","code":1201}]`})
	snmpSays(t, s, silent, false, map[string]string{"cooling.supply_c": "19"})

	// The source shows what its UPS says.
	c, err := s.PowerChain(ctx, s.Read(), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	a, b := nodeOf(c, "source", f.srcA), nodeOf(c, "source", f.srcB)
	if a.UPS == nil || a.UPS.DeviceName != "ups-a" || a.UPS.OnBattery == nil || !*a.UPS.OnBattery || *a.UPS.ChargePct != 64 || *a.UPS.MinutesLeft != 18 || a.UPS.Status != "battery" || a.UPS.At == nil {
		t.Fatalf("%+v", a.UPS)
	}
	if b.UPS != nil {
		t.Fatalf("a source with no device: %+v", b.UPS)
	}

	list, err := s.Plant(ctx, s.Read(), f.room)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]model.PlantUnit{}
	for _, u := range list.Items {
		by[u.Name] = u
	}
	// The UPS is in no rack and stands for no object: it is in no room, and left out of one.
	if len(list.Items) != 2 || by["crah-1"].Cooling == nil || by["crah-2"].Cooling == nil {
		t.Fatalf("%+v", list.Items)
	}
	one := by["crah-1"]
	if *one.Cooling.SupplyC != 18.5 || *one.Cooling.ReturnC != 31.2 || *one.Cooling.Leak || one.Cooling.Mode != "on" || len(one.Cooling.Alarms) != 1 || one.Cooling.Alarms[0] != "Air filter clogged" ||
		one.RoomID == nil || *one.RoomID != f.room || len(one.Objects) != 1 {
		t.Fatalf("%+v %+v", one, one.Cooling)
	}
	// What a unit said before it went silent is not how it is doing now.
	if two := by["crah-2"]; two.Cooling.At != nil || two.Cooling.SupplyC != nil {
		t.Fatalf("%+v", two.Cooling)
	}
	all, err := s.Plant(ctx, s.Read(), 0)
	if err != nil || len(all.Items) != 3 {
		t.Fatalf("%+v %v", all, err)
	}
	for _, u := range all.Items {
		if u.Name == "ups-a" && (u.UPS == nil || len(u.Sources) != 1 || u.Sources[0].Name != "UPS-A" || u.Kind != "ups") {
			t.Fatalf("%+v", u)
		}
	}
}

// A cooling unit that stands on the floor, in no rack, is of the room whose plan it is drawn on: a
// channel for the room is told of its leak, a quiet time of the room covers it, and the lists of the
// room have it.
func TestFloorUnitIsOfItsRoom(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, _ := fixture(t, s)
	crah := plantUnit(t, s, "crah-1", "cooling")
	write(t, s, func(tx *sql.Tx) error {
		if _, err := s.CreateRoomObject(ctx, tx, &model.RoomObjectInput{RoomID: room, Kind: "cooling", Label: "CRAH 1", YMM: 1800, WMM: 900, DMM: 1800, TextSize: "normal", DeviceID: &crah}); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT INTO issues (device_id, code, subject, level, opened_at) VALUES (?, 'leak.detected', '', 'critical', 1)", crah)
		return err
	})
	id := channel(t, s, func(f *model.AlertChannelFields) { f.RoomIDs = []int64{room} })
	told := func() int {
		t.Helper()
		c, err := s.GetAlertChannel(ctx, s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		news, err := s.AlertsDue(ctx, s.Read(), c, model.Now())
		if err != nil {
			t.Fatal(err)
		}
		return len(news.Opened)
	}
	if n := told(); n != 1 {
		t.Errorf("the channel of the room is told of %d faults, want the leak", n)
	}
	list, _, err := s.ListIssues(ctx, s.Read(), IssueFilter{RoomID: room})
	if err != nil || len(list) != 1 || list[0].RoomName == "" || list[0].RackID != nil {
		t.Errorf("the faults of the room: %+v %v", list, err)
	}
	devs, _, err := s.ListDevices(ctx, s.Read(), DeviceFilter{RoomID: room, Kind: []string{"cooling"}})
	if err != nil || len(devs) != 1 || devs[0].RoomID == nil || *devs[0].RoomID != room || devs[0].RoomName == "" {
		t.Errorf("the units of the room: %+v %v", devs, err)
	}
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO drift_items (device_id, kind, field, recorded, observed, since) VALUES (?, 'identity', 'serial', 'S1', 'S2', 1)", crah)
		return err
	})
	if items, n, err := s.ListDriftPage(ctx, s.Read(), DriftFilter{RoomID: room, Limit: 50}); err != nil || n != 1 || len(items) != 1 {
		t.Errorf("what differs in the room: %+v %d %v", items, n, err)
	}
	all, err := s.AllDeviceMetrics(ctx, s.Read())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range all {
		if d.ID == crah && (d.Room == "" || d.Site == "" || d.Rack != "") {
			t.Errorf("its place in the metrics: %+v", d)
		}
	}
	write(t, s, func(tx *sql.Tx) error {
		_, err := s.CreateQuietTime(ctx, tx, &model.QuietTimeInput{RoomID: &room, EndsAt: model.Now() + 3600_000}, "someone")
		return err
	})
	if n := told(); n != 0 {
		t.Errorf("told of %d faults in a quiet time of the room", n)
	}
	if q, err := s.ListQuietTimes(ctx, s.Read(), QuietFilter{DeviceID: crah}); err != nil || len(q) != 1 {
		t.Errorf("the quiet times that cover the unit: %+v %v", q, err)
	}
}

// Drawing a device on a plan gives it no credential: a rule for the room is for what stands in its
// racks. An operator draws, and nothing would have an admin look at where the secret then goes.
func TestDrawnUnitGetsNoCredential(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, _ := fixture(t, s)
	unit := plantUnit(t, s, "crah-1", "cooling")
	write(t, s, func(tx *sql.Tx) error {
		cred, err := s.CreateCredential(ctx, tx, &model.CredentialInput{Name: "Hall", Kind: "ssh_password", Username: "root", Sudo: "none"})
		if err != nil {
			return err
		}
		_, err = s.CreateCredentialRule(ctx, tx, &model.CredentialRuleInput{Purpose: "ssh", CredentialID: cred, Match: "room", Value: strconv.FormatInt(room, 10), Priority: 10})
		return err
	})
	gets := func() int {
		t.Helper()
		m, err := s.ResolveCredentials(ctx, s.Read(), unit)
		if err != nil {
			t.Fatal(err)
		}
		return len(m)
	}
	write(t, s, func(tx *sql.Tx) error {
		_, err := s.CreateRoomObject(WithWriter(ctx, Writer{Name: "olive"}), tx, &model.RoomObjectInput{RoomID: room, Kind: "cooling", Label: "CRAH 1", YMM: 1800, WMM: 900, DMM: 1800, TextSize: "normal", DeviceID: &unit})
		return err
	})
	if d, err := s.GetDevice(ctx, s.Read(), unit); err != nil || d.RoomID == nil {
		t.Fatalf("it is not of the room: %+v, %v", d, err)
	}
	if n := gets(); n != 0 {
		t.Errorf("it gets %d credentials for being drawn", n)
	}
}
