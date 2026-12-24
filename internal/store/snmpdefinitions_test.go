package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// A definition keeps what each object is, names the devices it was picked for, and counts those that it fits
// by what they say they are. A device is picked by one definition at a time.
func TestSNMPDefinitions(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	a, b, c := plantUnit(t, s, "pdu-a", "pdu"), plantUnit(t, s, "pdu-b", "pdu"), plantUnit(t, s, "room-1", "sensor")
	snmpSays(t, s, a, true, map[string]string{"snmp.object_id": `"1.3.6.1.4.1.32473.9.1"`})
	snmpSays(t, s, b, true, map[string]string{"snmp.object_id": `"1.3.6.1.4.1.32473.9.2"`})
	entries := []model.SNMPEntry{{Fact: "outlet.state", OID: "1.3.6.1.4.1.32473.9.2.4.1.3", States: map[string]string{"1": "on", "2": "off"}}, {Fact: "pdu.power_watts", OID: ".1.3.6.1.4.1.32473.9.2.3.0", Scale: 0.1}}
	create := func(in model.SNMPDefinitionInput) (id int64) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) (err error) {
			id, err = s.CreateSNMPDefinition(ctx, tx, &in)
			return err
		})
		return id
	}
	wide := create(model.SNMPDefinitionInput{Name: "Example PDU", ObjectID: ".1.3.6.1.4.1.32473.9", Entries: entries, DeviceIDs: []int64{c}})
	near := create(model.SNMPDefinitionInput{Name: "Example PDU 2", ObjectID: "1.3.6.1.4.1.32473.9.2", Entries: entries[:1]})
	d, err := s.GetSNMPDefinition(ctx, s.Read(), wide)
	if err != nil || d.ObjectID != "1.3.6.1.4.1.32473.9" || len(d.Entries) != 2 || d.Entries[1].OID != "1.3.6.1.4.1.32473.9.2.3.0" || d.Entries[0].States["2"] != "off" || d.Entries[1].Scale != 0.1 {
		t.Fatalf("%+v %v", d, err)
	}
	// pdu-b is nearer to the other one, and room-1 was picked.
	if d.Fits != 1 || len(d.Devices) != 1 || d.Devices[0].Name != "room-1" || !slices.Equal(d.DeviceIDs, []int64{c}) {
		t.Errorf("fits %d, picked %+v", d.Fits, d.Devices)
	}
	for id, want := range map[int64]struct {
		n      int
		picked int64
	}{a: {2, 0}, c: {1, wide}} {
		list, picked, err := s.SNMPDefinitionsFor(ctx, s.Read(), id)
		if err != nil || len(list) != want.n || picked != want.picked {
			t.Errorf("device %d: %d definitions, picked %d, %v", id, len(list), picked, err)
		}
	}
	// Picked by another one, a device leaves the one it had.
	in := model.SNMPDefinitionInput{Name: "Example PDU 2", ObjectID: "", Entries: entries, DeviceIDs: []int64{c, b}}
	write(t, s, func(tx *sql.Tx) error { return s.UpdateSNMPDefinition(ctx, tx, near, 1, &in) })
	list, err := s.ListSNMPDefinitions(ctx, s.Read())
	if err != nil || len(list) != 2 || len(list[0].Devices) != 0 || len(list[1].Devices) != 2 || list[0].Fits != 1 || list[1].Fits != 0 {
		t.Errorf("%+v %v", list, err)
	}
	// From an older version, by a name that is taken, and of a device that is not there it is refused.
	var stale *VersionError
	if err := s.Write(ctx, func(tx *sql.Tx) error { return s.UpdateSNMPDefinition(ctx, tx, near, 1, &in) }); !errors.As(err, &stale) {
		t.Errorf("an old version: %v", err)
	}
	var field *FieldError
	twice := model.SNMPDefinitionInput{Name: "example pdu", Entries: entries}
	if err := s.Write(ctx, func(tx *sql.Tx) error { _, err := s.CreateSNMPDefinition(ctx, tx, &twice); return err }); err == nil {
		t.Error("two of one name")
	}
	gone := model.SNMPDefinitionInput{Name: "Third", Entries: entries, DeviceIDs: []int64{9999}}
	if err := s.Write(ctx, func(tx *sql.Tx) error { _, err := s.CreateSNMPDefinition(ctx, tx, &gone); return err }); !errors.As(err, &field) || field.Field != "device_ids[0]" {
		t.Errorf("a device that is not there: %v", err)
	}
	// Deleted, it lets go of its devices, and so does a device that is deleted.
	write(t, s, func(tx *sql.Tx) error { return s.DeleteSNMPDefinition(ctx, tx, near, 2) })
	if list, picked, err := s.SNMPDefinitionsFor(ctx, s.Read(), c); err != nil || picked != 0 || len(list) != 1 {
		t.Errorf("after: %+v %d %v", list, picked, err)
	}
}

// A sensor on the plan stands for a device of its own, or for one of the probes that are plugged into a PDU, and
// the plan says what it reads.
func TestSensorsOnThePlan(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, _ := fixture(t, s)
	box, pdu, crac, sw := plantUnit(t, s, "room-1", "sensor"), plantUnit(t, s, "pdu-a", "pdu"), plantUnit(t, s, "crac-1", "cooling"), plantUnit(t, s, "leaf-1", "switch")
	put := func(kind string, device int64, probe string) error {
		in := model.RoomObjectInput{RoomID: room, Kind: kind, Label: "S", XMM: 100, YMM: 100, WMM: 100, DMM: 100, TextSize: "normal", DeviceID: &device, Probe: probe}
		return s.Write(ctx, func(tx *sql.Tx) error { _, err := s.CreateRoomObject(ctx, tx, &in); return err })
	}
	for _, d := range []int64{box, pdu, crac} {
		if err := put("sensor", d, "Cold aisle"); err != nil {
			t.Errorf("device %d: %v", d, err)
		}
	}
	var field *FieldError
	if err := put("sensor", sw, ""); !errors.As(err, &field) || field.Field != "device_id" {
		t.Errorf("a switch: %v", err)
	}
	if err := put("cooling", crac, "Cold aisle"); !errors.As(err, &field) || field.Field != "probe" {
		t.Errorf("a probe of a cooling unit on the plan: %v", err)
	}
	snmpSays(t, s, pdu, true, map[string]string{"env.sensors": `[{"name":"Cold aisle temperature","probe":"Cold aisle","kind":"temperature","value":24.5,"unit":"celsius","state":"","status":"warning"},{"name":"Floor","probe":"Floor","kind":"water","value":null,"unit":"","state":"wet","status":"critical"}]`})
	p, err := s.Plant(ctx, s.Read(), room)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, u := range p.Items {
		kinds[u.Name] = u.Kind
		if u.Name != "pdu-a" {
			continue
		}
		if len(u.Sensors) != 2 || *u.Sensors[0].Value != 24.5 || u.Sensors[0].Status != "warning" || u.Sensors[1].State != "wet" || len(u.Objects) != 1 {
			t.Errorf("%+v", u)
		}
	}
	if kinds["room-1"] != "sensor" || kinds["pdu-a"] != "pdu" || kinds["crac-1"] != "cooling" || len(kinds) != 3 {
		t.Errorf("%v", kinds)
	}
	// A PDU that is recorded as another kind of what has sensors keeps its place on the plan, and one that becomes a
	// server lets go of it.
	for _, c := range []struct {
		kind string
		lost int
	}{{"pdu", 0}, {"ups", 0}, {"server", 1}} {
		lost, err := s.TiesLost(ctx, s.Read(), pdu, c.kind)
		if err != nil || len(lost.Objects) != c.lost {
			t.Errorf("as a %s it loses %+v, %v", c.kind, lost, err)
		}
	}
}
