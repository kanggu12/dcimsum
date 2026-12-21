package importer

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"strconv"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/examples"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// loadExample loads the example into s as the first run does: each thing recorded as it is made,
// and the versions kept at the end.
func loadExample(t *testing.T, s *store.Store) Env {
	t.Helper()
	ctx := context.Background()
	var d Document
	if err := json.Unmarshal(examples.Example, &d); err != nil {
		t.Fatal(err)
	}
	var audits int
	e := env(s, &audits)
	audit := e.Audit
	e.Audit = func(tx *sql.Tx, entity, action string, id int64, summary string, before, after any) error {
		if action == "create" {
			if err := s.AddExampleItem(ctx, tx, entity, id); err != nil {
				return err
			}
		}
		return audit(tx, entity, action, id, summary, before, after)
	}
	e.Finish = func(tx *sql.Tx) error { return s.SealExampleItems(ctx, tx) }
	err := s.Write(ctx, func(tx *sql.Tx) error {
		r, err := Apply(ctx, e, tx, &d, Options{})
		if err == nil && !r.Applied {
			err = fmt.Errorf("%+v", r.Problems)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	// Every thing it recorded has its version kept: one at 0 is read as never changed, and goes
	// with the example whatever someone did to it. A kind the example gains and SealExampleItems
	// has no table for is caught here.
	items, err := s.ExampleItems(ctx, s.Read())
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Version == 0 {
			t.Fatalf("the example's %s %d was recorded without its version", it.Entity, it.ID)
		}
	}
	return e
}

// removeExample removes what s recorded of the example, keeping the write only when it went.
func removeExample(t *testing.T, s *store.Store, e Env) *Result {
	t.Helper()
	ctx := context.Background()
	recorded, err := s.ExampleItems(ctx, s.Read())
	if err != nil {
		t.Fatal(err)
	}
	items := make([]Item, len(recorded))
	for i, it := range recorded {
		items[i] = Item{Entity: it.Entity, ID: it.ID, Version: it.Version}
	}
	var res *Result
	err = s.Write(ctx, func(tx *sql.Tx) error {
		var err error
		if res, err = Remove(ctx, e, tx, items); err != nil {
			return err
		}
		if !res.Applied {
			return errRollback
		}
		return nil
	})
	if err != nil && !errors.Is(err, errRollback) {
		t.Fatal(err)
	}
	return res
}

// The example comes out whole when nobody touched it.
func TestRemoveUntouchedExample(t *testing.T) {
	s := openStore(t)
	e := loadExample(t, s)
	res := removeExample(t, s, e)
	if !res.Applied || len(res.Problems) != 0 {
		t.Fatalf("%+v", res.Problems)
	}
	devs, n, err := s.ListDevices(context.Background(), s.Read(), store.DeviceFilter{Limit: 1})
	if err != nil || n != 0 {
		t.Fatalf("%d devices left (%v), %v", n, devs, err)
	}
}

// What someone made in and around the example, and an example device they took over, stop the
// removal, each said, and nothing goes: a floor object drawn in an example room, an address set
// aside for an example device, a credential of their own given to one, a rule for an example
// room, a device renamed and readdressed, a spare part taken out, a model given its end of
// support, and a check being done at an example rack.
func TestRemoveExampleKeepsWhatIsNotItsOwn(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	e := loadExample(t, s)
	var hall, renamed int64
	write := func(fn func(tx *sql.Tx) error) {
		t.Helper()
		if err := s.Write(ctx, fn); err != nil {
			t.Fatal(err)
		}
	}
	write(func(tx *sql.Tx) (err error) {
		if hall, err = s.RoomIDByName(ctx, tx, "", "Hall A"); err != nil {
			return err
		}
		if _, err = s.CreateRoomObject(ctx, tx, &model.RoomObjectInput{RoomID: hall, Kind: "cooling", Label: "my own CRAH", XMM: 100, YMM: 100, WMM: 900, DMM: 900}); err != nil {
			return err
		}
		var file bytes.Buffer
		if err := png.Encode(&file, image.NewGray(image.Rect(0, 0, 4, 4))); err != nil {
			return err
		}
		if err := s.CreateRoomPicture(ctx, tx, hall, file.Bytes(), &model.RoomPictureInput{WidthMM: 5000, Opacity: 50}); err != nil {
			return err
		}
		mine, err := s.CreateCredential(ctx, tx, &model.CredentialInput{Name: "mine", Kind: "bmc", Sudo: "none"})
		if err != nil {
			return err
		}
		if _, err = s.CreateCredentialRule(ctx, tx, &model.CredentialRuleInput{CredentialID: mine, Purpose: "bmc", Match: "room", Value: strconv.FormatInt(hall, 10), Priority: 9}); err != nil {
			return err
		}
		devs, _, err := s.ListDevices(ctx, tx, store.DeviceFilter{Limit: 3})
		if err != nil {
			return err
		}
		if _, err = s.CreateReservation(ctx, tx, &model.IPReservationInput{Address: "203.0.113.250", Name: "my gateway", DeviceID: &devs[0].ID}); err != nil {
			return err
		}
		if err := s.SetDeviceCredential(ctx, tx, devs[1].ID, "bmc", mine); err != nil {
			return err
		}
		// A photo of one of its racks, and one of one of its devices.
		for _, of := range []store.NewPhoto{{RackID: devs[0].RackID}, {DeviceID: &devs[0].ID}} {
			of.Data = file.Bytes()
			if _, err := s.CreatePhoto(ctx, tx, &of); err != nil {
				return err
			}
		}
		d := devs[2]
		in := d.DeviceInput
		in.Name = "my-real-db01"
		ip := "203.0.113.251"
		in.HostIP = &ip
		renamed = d.ID
		return s.UpdateDevice(ctx, tx, d.ID, d.Version, &in, false)
	})
	// The spares page and the models are used for real: one power supply taken out for a device
	// of their own, and the day the maker gave for the end of support written down.
	var spare, kept int64
	write(func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, "SELECT id FROM spares WHERE name = 'Power supply 1600 W'").Scan(&spare); err != nil {
			return err
		}
		if err := s.MoveSpare(ctx, tx, spare, -1, nil); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, "SELECT id FROM device_models WHERE model = 'EN-2400'").Scan(&kept); err != nil {
			return err
		}
		m, err := s.GetStoredModel(ctx, tx, kept)
		if err != nil {
			return err
		}
		in := m.DeviceModelInput
		day := "2030-01-31"
		in.EndOfSupport = &day
		return s.UpdateStoredModel(ctx, tx, kept, m.Version, &in)
	})
	// A check of rack A01 being done here: the rack would take it and its marks along. One of A02
	// that was ended goes with its rack, as the record of a rack that is not kept.
	write(func(tx *sql.Tx) error {
		var a01, a02 int64
		if err := tx.QueryRowContext(ctx, "SELECT id FROM racks WHERE name = 'A01'").Scan(&a01); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, "SELECT id FROM racks WHERE name = 'A02'").Scan(&a02); err != nil {
			return err
		}
		if _, _, err := s.StartCheck(ctx, tx, a01, "someone"); err != nil {
			return err
		}
		check, _, err := s.StartCheck(ctx, tx, a02, "someone")
		if err != nil {
			return err
		}
		return s.EndCheck(ctx, tx, check, "as_recorded", "someone")
	})
	res := removeExample(t, s, e)
	if res.Applied {
		t.Fatal("the example went with someone's own things")
	}
	for _, want := range []Problem{
		{Entity: "room_object", Key: "cooling my own CRAH", Code: "in_use", Message: "Hall A"},
		{Entity: "room_picture", Key: "Hall A", Code: "in_use", Message: "under the plan"},
		{Entity: "photo", Code: "in_use", Message: "of the example's rack"},
		{Entity: "photo", Code: "in_use", Message: "of the example's device"},
		{Entity: "reservation", Key: "203.0.113.250", Code: "in_use", Message: "set aside for the example's device"},
		{Entity: "device", Code: "in_use", Message: "credential mine for bmc"},
		{Entity: "device", Key: "my-real-db01", Code: "changed"},
		{Entity: "room", Key: "Hall A", Code: "in_use", Message: "credential rules name this room"},
		{Entity: "spare", Key: "Power supply 1600 W", Code: "changed"},
		{Entity: "device_model", Key: "EN-2400", Code: "changed"},
		{Entity: "rack_check", Key: "A01", Code: "in_use", Message: "someone is checking the example's rack A01"},
	} {
		found := false
		for _, p := range res.Problems {
			found = found || (p.Entity == want.Entity && strings.Contains(p.Key, want.Key) && p.Code == want.Code && strings.Contains(p.Message, want.Message))
		}
		if !found {
			t.Errorf("no problem like %+v in %+v", want, res.Problems)
		}
	}
	// The renamed device is still the example's, and is counted with what stays: a page that
	// says how much of the example is there counted it as gone.
	items, err := s.ExampleItems(ctx, s.Read())
	if err != nil {
		t.Fatal(err)
	}
	made := 0
	for _, it := range items {
		if it.Entity == "device" {
			made++
		}
	}
	if c := res.Counts["device"]; c == nil || c.Deleted+c.Skipped != made || c.Skipped == 0 {
		t.Errorf("devices counted %+v, the example made %d", c, made)
	}
	// Nothing went.
	if _, err := s.GetDevice(ctx, s.Read(), renamed); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.ExampleItems(ctx, s.Read()); len(n) == 0 {
		t.Fatal("the record of the example went")
	}
}
