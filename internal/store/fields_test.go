package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// customField adds a field, and gives its id.
func customField(t *testing.T, s *Store, key, kind string, change ...func(*model.CustomFieldWrite)) int64 {
	t.Helper()
	in := &model.CustomFieldWrite{CustomFieldInput: model.CustomFieldInput{Key: key, Name: strings.ReplaceAll(key, "_", " "), Kind: kind, Targets: model.Tags{model.OfDevice, model.OfRack}}}
	for _, c := range change {
		c(in)
	}
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) { id, err = s.CreateCustomField(context.Background(), tx, in); return err })
	return id
}

// ofGrades makes a field a choice of three grades, from open to secret.
func ofGrades(in *model.CustomFieldWrite) { in.Choices = model.Tags{"Public", "Internal", "Secret"} }

// withFields adds a device that has values.
func withFields(t *testing.T, s *Store, name string, v model.FieldValues) int64 {
	t.Helper()
	in := device(name)
	in.Fields = v
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) {
		id, err = s.CreateDevice(context.Background(), tx, &in, false)
		return err
	})
	return id
}

// change writes a device again with what set says.
func change(s *Store, id int64, set func(*model.DeviceInput)) error {
	ctx := context.Background()
	return s.Write(ctx, func(tx *sql.Tx) error {
		d, err := s.GetStoredDevice(ctx, tx, id)
		if err != nil {
			return err
		}
		in := d.DeviceInput
		set(&in)
		return s.UpdateDevice(ctx, tx, id, d.Version, &in, false)
	})
}

// fieldsAre fails when a device has other values than those said.
func fieldsAre(t *testing.T, s *Store, id int64, want model.FieldValues) {
	t.Helper()
	d, err := s.GetDevice(context.Background(), s.Read(), id)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Fields) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(d.Fields, want) {
		t.Errorf("the fields are %#v, not %#v", d.Fields, want)
	}
}

func TestTheValuesOfADevice(t *testing.T) {
	s := open(t)
	customField(t, s, "cost_center", model.FieldText)
	customField(t, s, "power_kw", model.FieldNumber, func(in *model.CustomFieldWrite) { in.Unit = "kW" })
	customField(t, s, "installed", model.FieldDate)
	customField(t, s, "grade", model.FieldChoice, ofGrades)
	customField(t, s, "leased", model.FieldBoolean)
	customField(t, s, "contract", model.FieldLink)
	all := model.FieldValues{"cost_center": "CC-4711", "power_kw": 1.25, "installed": "2026-03-31", "grade": "Internal", "leased": false, "contract": "https://contracts.example.com/7"}
	id := withFields(t, s, "web1", all.With(model.FieldValues{"cost_center": "  CC-4711 ", "grade": "internal"}))
	fieldsAre(t, s, id, all)

	// A write that says nothing of the fields leaves them, as that of a script from before there were any.
	if err := change(s, id, func(in *model.DeviceInput) { in.Fields, in.Description = nil, "moved" }); err != nil {
		t.Fatal(err)
	}
	fieldsAre(t, s, id, all)
	// One that says some has these and no others; null and an empty text are none.
	if err := change(s, id, func(in *model.DeviceInput) {
		in.Fields = model.FieldValues{"cost_center": "CC-1", "power_kw": 0.0, "grade": nil, "contract": " "}
	}); err != nil {
		t.Fatal(err)
	}
	fieldsAre(t, s, id, model.FieldValues{"cost_center": "CC-1", "power_kw": 0.0})
	if err := change(s, id, func(in *model.DeviceInput) { in.Fields = model.FieldValues{} }); err != nil {
		t.Fatal(err)
	}
	fieldsAre(t, s, id, nil)

	for _, c := range []struct {
		name  string
		in    model.FieldValues
		field string
		code  string
	}{
		{"a key that no field has", model.FieldValues{"nope": "x"}, "fields.nope", "not_found"},
		{"text for a number", model.FieldValues{"power_kw": "a lot"}, "fields.power_kw", "invalid"},
		{"a number too large", model.FieldValues{"power_kw": 1e18}, "fields.power_kw", "invalid"},
		{"a day that is not one", model.FieldValues{"installed": "2026-02-30"}, "fields.installed", "invalid"},
		{"no choice", model.FieldValues{"grade": "Top secret"}, "fields.grade", "invalid"},
		{"a word for yes", model.FieldValues{"leased": "yes"}, "fields.leased", "invalid"},
		{"a script for a link", model.FieldValues{"contract": "javascript:alert(1)"}, "fields.contract", "invalid"},
		{"text past its length", model.FieldValues{"cost_center": strings.Repeat("가", 2001)}, "fields.cost_center", "invalid"},
		{"a list", model.FieldValues{"cost_center": []any{"a"}}, "fields.cost_center", "invalid"},
	} {
		err := change(s, id, func(in *model.DeviceInput) { in.Fields = c.in })
		var fe *FieldError
		if !errors.As(err, &fe) || fe.Field != c.field || fe.Code != c.code {
			t.Errorf("%s: %v, not %s of %s", c.name, err, c.code, c.field)
		}
	}
	// The longest there can be goes in, whatever the index of the database takes.
	long := strings.Repeat("한글", 1000)
	if err := change(s, id, func(in *model.DeviceInput) { in.Fields = model.FieldValues{"cost_center": long} }); err != nil {
		t.Fatal(err)
	}
	fieldsAre(t, s, id, model.FieldValues{"cost_center": long})
	// They go with the device.
	write(t, s, func(tx *sql.Tx) error {
		d, err := s.GetStoredDevice(context.Background(), tx, id)
		if err != nil {
			return err
		}
		return s.DeleteDevice(context.Background(), tx, id, d.Version, false)
	})
	var n int
	if err := s.Read().QueryRowContext(context.Background(), "SELECT count(*) FROM field_values").Scan(&n); err != nil || n != 0 {
		t.Errorf("%d values are left of a device that is gone (%v)", n, err)
	}
}

func TestTheValuesOfARack(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, rack := fixture(t, s)
	customField(t, s, "owner", model.FieldText, func(in *model.CustomFieldWrite) { in.Targets = model.Tags{model.OfRack} })
	customField(t, s, "seat", model.FieldText, func(in *model.CustomFieldWrite) { in.Targets = model.Tags{model.OfDevice} })
	r, err := s.GetRack(ctx, s.Read(), rack)
	if err != nil {
		t.Fatal(err)
	}
	in := r.RackInput
	in.Fields = model.FieldValues{"owner": "Research"}
	write(t, s, func(tx *sql.Tx) error { return s.UpdateRack(ctx, tx, rack, r.Version, &in) })
	list, err := s.ListRacks(ctx, s.Read(), RackFilter{RoomID: room, Fields: []FieldFilter{{Key: "owner", Op: "=", Value: "research"}}})
	if err != nil || len(list) != 1 || list[0].Fields["owner"] != "Research" {
		t.Fatalf("the racks of Research are %v (%v)", list, err)
	}
	if list, err = s.ListRacks(ctx, s.Read(), RackFilter{Q: "resear"}); err != nil || len(list) != 1 {
		t.Errorf("a search for the owner finds %d racks (%v)", len(list), err)
	}
	// A field of devices is none of racks, and the other way round.
	in.Fields = model.FieldValues{"seat": "x"}
	err = s.Write(ctx, func(tx *sql.Tx) error { return s.UpdateRack(ctx, tx, rack, r.Version+1, &in) })
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Field != "fields.seat" {
		t.Errorf("a rack took a field of devices: %v", err)
	}
	// Racks that are added beside it, or copied from it, have none of its values.
	write(t, s, func(tx *sql.Tx) error {
		if _, err := s.AddRacks(ctx, tx, room, []string{"A02"}, RackShape{}); err != nil {
			return err
		}
		_, _, err := s.CopyRack(ctx, tx, rack, "A03", nil)
		return err
	})
	if list, err = s.ListRacks(ctx, s.Read(), RackFilter{RoomID: room, Fields: []FieldFilter{{Key: "owner", Op: "=", Value: ""}}}); err != nil || len(list) != 2 {
		t.Errorf("%d racks have no owner, not 2 (%v)", len(list), err)
	}
}

func TestAListByCustomFields(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	customField(t, s, "team", model.FieldText)
	customField(t, s, "kw", model.FieldNumber)
	customField(t, s, "installed", model.FieldDate)
	customField(t, s, "grade", model.FieldChoice, ofGrades)
	customField(t, s, "leased", model.FieldBoolean)
	withFields(t, s, "a", model.FieldValues{"team": "Ops 100%", "kw": 9.0, "installed": "2025-12-01", "grade": "Secret", "leased": true})
	withFields(t, s, "b", model.FieldValues{"team": "ops-2", "kw": 10.0, "installed": "2026-01-01", "grade": "Internal", "leased": false})
	withFields(t, s, "c", model.FieldValues{"team": "Research", "kw": 1.5, "installed": "2026-06-30", "grade": "Public"})
	withFields(t, s, "d", nil)
	names := func(f DeviceFilter) string {
		t.Helper()
		f.Limit = 50
		list, total, err := s.ListDevices(ctx, s.Read(), f)
		if err != nil {
			t.Fatal(err)
		}
		if int(total) != len(list) {
			t.Errorf("%d are counted of %d", total, len(list))
		}
		var out []string
		for _, d := range list {
			out = append(out, d.Name)
		}
		return strings.Join(out, " ")
	}
	for filter, want := range map[string]string{
		"team=OPS-2": "b", "team~ops": "a b", "team~0%": "a", "team!=research": "a b d", "team=": "d", "team!=": "a b c",
		"kw=10": "b", "kw>=9": "a b", "kw<=9": "a c", "kw=1,5": "c", "installed>=2026-01-01": "b c", "installed<=2025-12-31": "a",
		"grade=secret": "a", "grade!=Secret": "b c d", "leased=yes": "a", "leased=false": "b",
	} {
		f, err := ParseFieldFilter(filter)
		if err != nil {
			t.Errorf("%s: %v", filter, err)
			continue
		}
		if got := names(DeviceFilter{Fields: []FieldFilter{f}}); got != want {
			t.Errorf("%s: %q, not %q", filter, got, want)
		}
	}
	if got := names(DeviceFilter{Kind: []string{"server"}, Fields: []FieldFilter{{"team", "~", "ops"}, {"kw", ">=", "10"}}}); got != "b" {
		t.Errorf("two at once and a kind: %q", got)
	}
	// Numbers by their size, a choice in the order it was given, and one with none last either way.
	for sort, want := range map[string]string{
		"field.team": "a b c d", "-field.team": "c b a d", "field.kw": "c a b d", "-field.kw": "b a c d", "field.installed": "a b c d",
		"field.grade": "c b a d", "-field.grade": "a b c d", "-field.leased": "a b c d", "field.gone": "a b c d",
	} {
		if got := names(DeviceFilter{Sort: sort}); got != want {
			t.Errorf("sorted by %s: %q, not %q", sort, got, want)
		}
	}
	if got := names(DeviceFilter{Q: "resea"}); got != "c" {
		t.Errorf("a search finds %q", got)
	}
	for _, bad := range []string{"team", "=x", "kw~1", "kw=a lot", "team>=a", "grade=None", "gone=1", "team<a"} {
		f, err := ParseFieldFilter(bad)
		if err == nil {
			_, _, err = s.ListDevices(ctx, s.Read(), DeviceFilter{Fields: []FieldFilter{f}})
		}
		var fe *FieldError
		if !errors.As(err, &fe) || fe.Field != "field" {
			t.Errorf("%s is taken: %v", bad, err)
		}
	}
}

func TestAChoiceThatIsCalledOtherwise(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	id := customField(t, s, "grade", model.FieldChoice, ofGrades)
	a, b := withFields(t, s, "a", model.FieldValues{"grade": "Public"}), withFields(t, s, "b", model.FieldValues{"grade": "Internal"})
	c := withFields(t, s, "c", model.FieldValues{"grade": "Secret"})
	write(t, s, func(tx *sql.Tx) error {
		r, err := s.GetRack(ctx, tx, rack)
		if err != nil {
			return err
		}
		r.Fields = model.FieldValues{"grade": "Secret"}
		return s.UpdateRack(ctx, tx, rack, r.Version, &r.RackInput)
	})
	put := func(withValues bool, choices model.Tags, renamed map[string]string) (*FieldTouched, error) {
		var touched *FieldTouched
		err := s.Write(ctx, func(tx *sql.Tx) error {
			f, err := s.GetCustomField(ctx, tx, id)
			if err != nil {
				return err
			}
			in := &model.CustomFieldWrite{CustomFieldInput: f.CustomFieldInput, Renamed: renamed}
			in.Choices = choices
			touched, err = s.UpdateCustomField(ctx, tx, id, f.Version, in, withValues)
			return err
		})
		return touched, err
	}
	versionOf := func(id int64) int64 {
		d, err := s.GetStoredDevice(ctx, s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		return d.Version
	}
	// Two trade their names, and one goes to the front of the list.
	before := []int64{versionOf(a), versionOf(b), versionOf(c)}
	touched, err := put(false, model.Tags{"Secret", "Public", "Internal"}, map[string]string{"Public": "Internal", "Internal": "Public"})
	if err != nil {
		t.Fatal(err)
	}
	fieldsAre(t, s, a, model.FieldValues{"grade": "Internal"})
	fieldsAre(t, s, b, model.FieldValues{"grade": "Public"})
	fieldsAre(t, s, c, model.FieldValues{"grade": "Secret"})
	if got := []int64{versionOf(a), versionOf(b), versionOf(c)}; !slices.Equal(got, []int64{before[0] + 1, before[1] + 1, before[2]}) || len(touched.Devices) != 2 || len(touched.Racks) != 0 {
		t.Errorf("the versions are %v after %v, and %v changed", got, before, touched)
	}
	if list, _, err := s.ListDevices(ctx, s.Read(), DeviceFilter{Sort: "field.grade"}); err != nil || list[0].ID != c || list[1].ID != b {
		t.Errorf("the list is not in the new order of the choices (%v)", err)
	}
	// One that is left out takes values away, and only when that is said.
	_, err = put(false, model.Tags{"Public", "Internal"}, nil)
	var iu *InUseError
	if !errors.As(err, &iu) || !strings.Contains(iu.Detail, "1 device and 1 rack") {
		t.Errorf("a choice in use is left out: %v", err)
	}
	if touched, err = put(true, model.Tags{"Public", "Internal"}, nil); err != nil || len(touched.Devices) != 1 || len(touched.Racks) != 1 {
		t.Errorf("%v changed (%v)", touched, err)
	}
	fieldsAre(t, s, c, nil)
	// Two become one.
	if _, err = put(false, model.Tags{"Internal"}, map[string]string{"Public": "Internal"}); err != nil {
		t.Fatal(err)
	}
	fieldsAre(t, s, a, model.FieldValues{"grade": "Internal"})
	fieldsAre(t, s, b, model.FieldValues{"grade": "Internal"})
	f, err := s.GetCustomField(ctx, s.Read(), id)
	if err != nil || len(f.Uses) != 1 || f.Uses[0].Devices != 2 || *f.Devices != 2 || *f.Racks != 0 {
		t.Errorf("the uses are %+v (%v)", f, err)
	}
	if _, err := put(true, model.Tags{"x", "X"}, nil); err == nil {
		t.Error("a choice is in the list twice")
	}
}

func TestADefinitionWithValues(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id := customField(t, s, "team", model.FieldText)
	dev := withFields(t, s, "a", model.FieldValues{"team": "Ops"})
	was, err := s.GetStoredDevice(ctx, s.Read(), dev)
	if err != nil {
		t.Fatal(err)
	}
	update := func(set func(*model.CustomFieldWrite), withValues bool) error {
		return s.Write(ctx, func(tx *sql.Tx) error {
			f, err := s.GetCustomField(ctx, tx, id)
			if err != nil {
				return err
			}
			in := &model.CustomFieldWrite{CustomFieldInput: f.CustomFieldInput}
			set(in)
			_, err = s.UpdateCustomField(ctx, tx, id, f.Version, in, withValues)
			return err
		})
	}
	var fe *FieldError
	var iu *InUseError
	if err := update(func(in *model.CustomFieldWrite) { in.Key = "squad" }, true); !errors.As(err, &fe) || fe.Field != "key" {
		t.Errorf("the key changed: %v", err)
	}
	if err := update(func(in *model.CustomFieldWrite) { in.Kind = model.FieldNumber }, true); !errors.As(err, &fe) || fe.Field != "kind" {
		t.Errorf("the kind changed with values there: %v", err)
	}
	if err := update(func(in *model.CustomFieldWrite) { in.Targets = model.Tags{model.OfRack} }, false); !errors.As(err, &iu) {
		t.Errorf("devices lost a field that one has a value in: %v", err)
	}
	if err := update(func(in *model.CustomFieldWrite) { in.Name = "Team that runs it" }, false); err != nil {
		t.Fatal(err)
	}
	remove := func(withValues bool) error {
		return s.Write(ctx, func(tx *sql.Tx) error {
			f, err := s.GetCustomField(ctx, tx, id)
			if err != nil {
				return err
			}
			_, err = s.DeleteCustomField(ctx, tx, id, f.Version, withValues)
			return err
		})
	}
	if err := remove(false); !errors.As(err, &iu) || !strings.HasPrefix(iu.Detail, "1 device ") {
		t.Errorf("a field with a value is deleted: %v", err)
	}
	fieldsAre(t, s, dev, model.FieldValues{"team": "Ops"})
	if err := remove(true); err != nil {
		t.Fatal(err)
	}
	fieldsAre(t, s, dev, nil)
	// Whoever had the device open before is told that it changed.
	if now, err := s.GetStoredDevice(ctx, s.Read(), dev); err != nil || now.Version != was.Version+1 {
		t.Errorf("the device is at version %d after %d (%v)", now.Version, was.Version, err)
	}
}

func TestHowManyFieldsThereCanBe(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	var ids []int64
	for i := range model.MaxCustomFields {
		ids = append(ids, customField(t, s, fmt.Sprintf("field_%d", i), model.FieldText))
	}
	err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := s.CreateCustomField(ctx, tx, &model.CustomFieldWrite{CustomFieldInput: model.CustomFieldInput{Key: "more", Name: "More", Kind: "text", Targets: model.Tags{"rack"}}})
		return err
	})
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Code != "too_many" {
		t.Errorf("one more than there can be: %v", err)
	}
	slices.Reverse(ids)
	write(t, s, func(tx *sql.Tx) error { return s.OrderCustomFields(ctx, tx, ids) })
	list, err := s.ListCustomFields(ctx, s.Read(), true)
	if err != nil || list[0].ID != ids[0] || list[59].ID != ids[59] || *list[0].Devices != 0 {
		t.Errorf("the fields are not in the order they were put in (%v)", err)
	}
	if err := s.Write(ctx, func(tx *sql.Tx) error { return s.OrderCustomFields(ctx, tx, ids[1:]) }); !errors.As(err, &fe) {
		t.Errorf("an order that lacks one is taken: %v", err)
	}
	// One name in any case, and one key.
	for _, c := range []model.CustomFieldInput{{Key: "other", Name: "FIELD 1"}, {Key: "field_1", Name: "Other"}} {
		c.Kind, c.Targets = "text", model.Tags{"device"}
		err := s.Write(ctx, func(tx *sql.Tx) error {
			if _, err := s.DeleteCustomField(ctx, tx, ids[0], 1, false); err != nil {
				return err
			}
			_, err := s.CreateCustomField(ctx, tx, &model.CustomFieldWrite{CustomFieldInput: c})
			return err
		})
		if !errors.As(err, &fe) || fe.Code != "taken" || fe.Field != map[bool]string{true: "name", false: "key"}[c.Key == "other"] {
			t.Errorf("%s, %s: %v", c.Key, c.Name, err)
		}
	}
}

// TestTwoAtTheSameDevice: a value is written at the version of its device, as every field of it.
func TestTwoAtTheSameDevice(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	customField(t, s, "team", model.FieldText)
	id := withFields(t, s, "a", model.FieldValues{"team": "Ops"})
	d, err := s.GetStoredDevice(ctx, s.Read(), id)
	if err != nil {
		t.Fatal(err)
	}
	put := func(team string) error {
		in := d.DeviceInput
		in.Fields = model.FieldValues{"team": team}
		return s.Write(ctx, func(tx *sql.Tx) error { return s.UpdateDevice(ctx, tx, id, d.Version, &in, false) })
	}
	if err := put("Research"); err != nil {
		t.Fatal(err)
	}
	var ve *VersionError
	if err := put("Sales"); !errors.As(err, &ve) {
		t.Errorf("the second write from the same version: %v", err)
	}
	fieldsAre(t, s, id, model.FieldValues{"team": "Research"})
}

// TestComparedByCustomFields: each field is a line of its own, in the order of the fields, and a difference in it is one.
func TestComparedByCustomFields(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	customField(t, s, "team", model.FieldText)
	customField(t, s, "leased", model.FieldBoolean)
	customField(t, s, "kw", model.FieldNumber)
	customField(t, s, "unused", model.FieldText)
	a := withFields(t, s, "a", model.FieldValues{"team": "Ops", "leased": false, "kw": 2.0})
	b := withFields(t, s, "b", model.FieldValues{"team": "Ops", "leased": true})
	got, err := s.Compare(ctx, s.Read(), []int64{a, b}, true)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, r := range got.Rows {
		if strings.HasPrefix(r.Key, "record.fields.") {
			lines = append(lines, fmt.Sprint(strings.TrimPrefix(r.Key, "record.fields."), " ", r.Differs, " ", r.Cells[0].Value, " ", r.Cells[1].Value))
		}
	}
	if want := []string{"team false Ops Ops", "leased true false true", "kw true 2 <nil>"}; !slices.Equal(lines, want) {
		t.Errorf("the lines are %q, not %q", lines, want)
	}
}

// TestChannelsByCustomFields: the team that a machine is of decides which channel tells of it. A device that says none
// is of the team of its rack.
func TestChannelsByCustomFields(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	team := customField(t, s, "team", model.FieldChoice, func(in *model.CustomFieldWrite) { in.Choices = model.Tags{"Ops", "Research", "Sales"} })
	customField(t, s, "leased", model.FieldBoolean)
	put := func(id int64, v model.FieldValues, rack *int64) {
		t.Helper()
		if err := change(s, id, func(in *model.DeviceInput) { in.Fields, in.RackID = v, rack }); err != nil {
			t.Fatal(err)
		}
	}
	ops, runOps := watched(t, s, "ops-1")
	own, runOwn := watched(t, s, "own-1")
	none, runNone := watched(t, s, "none-1")
	put(ops, model.FieldValues{"team": "Ops", "leased": true}, nil)
	put(own, nil, &rack)
	put(none, nil, nil)
	write(t, s, func(tx *sql.Tx) error {
		r, err := s.GetRack(ctx, tx, rack)
		if err != nil {
			return err
		}
		r.Fields = model.FieldValues{"team": "Research"}
		return s.UpdateRack(ctx, tx, rack, r.Version, &r.RackInput)
	})
	channels := map[string]int64{}
	for name, with := range map[string]func(*model.AlertChannelFields){
		"ops":      func(c *model.AlertChannelFields) { c.Only.Fields = []string{"team= ops"} },
		"research": func(c *model.AlertChannelFields) { c.Only.Fields = []string{"team=Research", "team=Sales"} },
		"leased":   func(c *model.AlertChannelFields) { c.Only.Fields = []string{"team=Ops", "leased=yes"} },
		"rented":   func(c *model.AlertChannelFields) { c.Only.Fields = []string{"team=Research", "leased=yes"} },
		"nobody":   func(c *model.AlertChannelFields) { c.Only.Fields = []string{"team="} },
		"rest":     func(c *model.AlertChannelFields) { c.Except.Fields = []string{"team=Ops", "leased=true"} },
	} {
		channels[name] = channel(t, s, func(c *model.AlertChannelFields) { c.Name = name; with(c) })
	}
	for _, run := range []func(source, scope, outcome, class string, facts map[string]any){runOps, runOwn, runNone} {
		run("ssh", "full", "ok", "", filled(97))
	}
	for name, want := range map[string][]string{"ops": {"ops-1"}, "research": {"own-1"}, "leased": {"ops-1"}, "rented": nil, "nobody": {"none-1"}, "rest": {"none-1", "own-1"}} {
		var got []string
		for _, i := range due(t, s, channels[name], model.Now()).Opened {
			got = append(got, i.DeviceName)
		}
		if slices.Sort(got); !slices.Equal(got, want) {
			t.Errorf("%s is told of %q, not of %q", name, got, want)
		}
	}
	update := func(choices model.Tags, renamed map[string]string) error {
		return s.Write(ctx, func(tx *sql.Tx) error {
			f, err := s.GetCustomField(ctx, tx, team)
			if err != nil {
				return err
			}
			in := &model.CustomFieldWrite{CustomFieldInput: f.CustomFieldInput, Renamed: renamed}
			in.Choices = choices
			_, err = s.UpdateCustomField(ctx, tx, team, f.Version, in, true)
			return err
		})
	}
	// With another name the channel goes on as before.
	if err := update(model.Tags{"Operations", "Research", "Sales"}, map[string]string{"Ops": "Operations"}); err != nil {
		t.Fatal(err)
	}
	c, err := s.GetAlertChannel(ctx, s.Read(), channels["ops"])
	if err != nil || !slices.Equal(c.Only.Fields, []string{"team=Operations"}) {
		t.Errorf("the channel picks by %q (%v)", c.Only.Fields, err)
	}
	if n := len(due(t, s, channels["ops"], model.Now()).Opened); n != 1 {
		t.Errorf("it is told of %d", n)
	}
	// A choice or a field that a channel picks by does not go from under it, whatever is said of its values.
	var iu *InUseError
	if err := update(model.Tags{"Operations", "Research"}, nil); !errors.As(err, &iu) || len(iu.Blockers) != 1 || iu.Blockers[0].Name != "research" {
		t.Errorf("a choice of a channel is left out: %v", err)
	}
	err = s.Write(ctx, func(tx *sql.Tx) error {
		f, err := s.GetCustomField(ctx, tx, team)
		if err != nil {
			return err
		}
		_, err = s.DeleteCustomField(ctx, tx, team, f.Version, true)
		return err
	})
	if !errors.As(err, &iu) || len(iu.Blockers) != 6 {
		t.Errorf("a field of channels is deleted: %v", err)
	}
	// A condition that is none is refused.
	for _, bad := range []string{"team", "team>=a", "team=Nobody", "gone=1"} {
		in := c.AlertChannelFields
		in.Name, in.Only.Fields = "bad", []string{bad}
		err := s.Write(ctx, func(tx *sql.Tx) error { _, err := s.CreateAlertChannel(ctx, tx, &in, false); return err })
		var fe *FieldError
		if !errors.As(err, &fe) || fe.Field != "only.fields" {
			t.Errorf("%s is taken: %v", bad, err)
		}
	}
}

// What a choice was called before is kept, for files and other DCIMs that still say so, until another choice takes the
// name.
func TestTheNamesThatChoicesHad(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	id := customField(t, s, "stage", model.FieldChoice, func(in *model.CustomFieldWrite) { in.Choices = model.Tags{"Production", "Test", "Spare"} })
	change := func(renamed map[string]string, choices ...string) model.Former {
		t.Helper()
		write(t, s, func(tx *sql.Tx) error {
			f, err := s.GetCustomField(ctx, tx, id)
			if err != nil {
				return err
			}
			in := &model.CustomFieldWrite{CustomFieldInput: f.CustomFieldInput, Renamed: renamed}
			in.Choices = choices
			_, err = s.UpdateCustomField(ctx, tx, id, f.Version, in, true)
			return err
		})
		f, err := s.GetCustomField(ctx, s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		return f.Former
	}
	want := func(got model.Former, want map[string]string) {
		t.Helper()
		if !maps.Equal(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	}
	want(change(map[string]string{"Production": "Live"}, "Live", "Test", "Spare"), map[string]string{"Production": "Live"})
	want(change(map[string]string{"Live": "In use"}, "In use", "Test", "Spare"), map[string]string{"Production": "In use", "Live": "In use"})
	// Two that trade their names have them, and no others.
	want(change(map[string]string{"Test": "Spare", "Spare": "Test"}, "In use", "Spare", "Test"), map[string]string{"Production": "In use", "Live": "In use"})
	// A new choice by an old name is that one, in any case, and what a choice that is gone was called means nothing.
	want(change(nil, "In use", "Spare", "Test", "live"), map[string]string{"Production": "In use"})
	want(change(nil, "Spare", "Test"), map[string]string{})
	f := model.Former{"Production": "Live"}
	for in, out := range map[any]any{"Production": "Live", " production ": "Live", "Test": "Test", 3.0: 3.0, true: true} {
		if got := f.Now(in); got != out {
			t.Errorf("%v is %v now, want %v", in, got, out)
		}
	}
}
