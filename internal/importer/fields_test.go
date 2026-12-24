package importer

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// ownFields are fields of each kind, as a file has them.
func ownFields() []FieldDefinition {
	both := model.Tags{model.OfDevice, model.OfRack}
	return []FieldDefinition{
		{CustomFieldInput: model.CustomFieldInput{Key: "cost_center", Name: "Cost center", Kind: "text", Targets: both}},
		{CustomFieldInput: model.CustomFieldInput{Key: "contract", Name: "계약 번호", Kind: "text", Targets: model.Tags{model.OfDevice}}},
		{CustomFieldInput: model.CustomFieldInput{Key: "grade", Name: "보안 등급", Kind: "choice", Choices: model.Tags{"공개", "대외비"}, Targets: both}},
		{CustomFieldInput: model.CustomFieldInput{Key: "installed", Name: "Installed on", Kind: "date", Targets: both}},
		{CustomFieldInput: model.CustomFieldInput{Key: "lease", Name: "Lease per month", Kind: "number", Unit: "USD", Targets: model.Tags{model.OfDevice}}},
		{CustomFieldInput: model.CustomFieldInput{Key: "leased", Name: "Leased", Kind: "boolean", Targets: model.Tags{model.OfDevice}}},
	}
}

// customOf are the fields that an installation has.
func customOf(t *testing.T, s *store.Store) []model.CustomField {
	t.Helper()
	list, err := s.ListCustomFields(context.Background(), s.Read(), false)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// fieldsOfDevice are the values of a device by its name.
func fieldsOfDevice(t *testing.T, s *store.Store, name string) model.FieldValues {
	t.Helper()
	id, err := s.DeviceIDByName(context.Background(), s.Read(), name)
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.GetDevice(context.Background(), s.Read(), id)
	if err != nil {
		t.Fatal(err)
	}
	return d.Fields
}

// A file carries the fields and the values of racks and devices, and another installation has them as they were.
func TestFieldsTravel(t *testing.T) {
	s := openStore(t)
	d := sample()
	d.Fields = ownFields()
	d.Devices[0].Fields = model.FieldValues{"cost_center": "CC-1", "grade": "대외비", "installed": "2025-02-03", "lease": 120.5, "leased": true}
	d.Racks[0].Fields = model.FieldValues{"cost_center": "CC-2"}
	if res := run(t, s, d, Options{Mode: "create"}); !res.Applied || res.Counts["custom_field"].Created != 6 {
		t.Fatalf("%+v", res)
	}
	out := export(t, s)
	if len(out.Fields) != 6 || out.Fields[2].Key != "grade" || !reflect.DeepEqual(out.Fields[2].Choices, model.Tags{"공개", "대외비"}) {
		t.Errorf("the file has the fields %+v", out.Fields)
	}
	var again Document
	if err := json.Unmarshal([]byte(asJSON(t, out)), &again); err != nil {
		t.Fatal(err)
	}
	other := openStore(t)
	if res := run(t, other, &again, Options{Mode: "create"}); !res.Applied {
		t.Fatalf("%+v", res.Problems)
	}
	if got := fieldsOfDevice(t, other, d.Devices[0].Name); !reflect.DeepEqual(got, d.Devices[0].Fields) {
		t.Errorf("the values are %v, not %v", got, d.Devices[0].Fields)
	}
	// The same file once more changes nothing.
	if res := run(t, other, &again, Options{Mode: "update"}); !res.Applied || res.Counts["device"].Updated != 0 || res.Counts["rack"].Updated != 0 || res.Counts["custom_field"].Updated != 0 {
		t.Errorf("%+v", res.Counts)
	}
	// A file that names one value changes that one, and null takes one away.
	one := &Document{Format: Format, Version: Version, Devices: []Device{{Name: d.Devices[0].Name, Has: map[string]bool{"name": true, "fields": true}, Fields: model.FieldValues{"cost_center": "CC-9", "lease": nil}}}}
	if res := run(t, other, one, Options{Mode: "update"}); !res.Applied {
		t.Fatalf("%+v", res.Problems)
	}
	if got := fieldsOfDevice(t, other, d.Devices[0].Name); got["cost_center"] != "CC-9" || got["lease"] != nil || got["grade"] != "대외비" {
		t.Errorf("after a file with two fields: %v", got)
	}
}

// A field that is here already stays what it is: it gets the choices that only the file has, and takes the values that
// can be read as its own.
func TestFieldsThatAreHere(t *testing.T) {
	s := openStore(t)
	have := &Document{Format: Format, Version: Version, Fields: []FieldDefinition{
		{CustomFieldInput: model.CustomFieldInput{Key: "grade", Name: "Grade", Kind: "choice", Choices: model.Tags{"공개"}, Targets: model.Tags{"device"}}},
		{CustomFieldInput: model.CustomFieldInput{Key: "lease", Name: "Rent", Kind: "text", Targets: model.Tags{"device"}}},
		{CustomFieldInput: model.CustomFieldInput{Key: "cost_center", Name: "Center", Kind: "number", Targets: model.Tags{"device"}}},
	}}
	if res := run(t, s, have, Options{Mode: "create"}); !res.Applied {
		t.Fatalf("%+v", res.Problems)
	}
	d := sample()
	d.Fields = ownFields()
	d.Devices[0].Fields = model.FieldValues{"grade": "대외비", "lease": 120.5, "cost_center": "4711"}
	if res := run(t, s, d, Options{Mode: "create"}); !res.Applied {
		t.Fatalf("%+v", res.Problems)
	}
	list := customOf(t, s)
	if list[0].Name != "Grade" || !reflect.DeepEqual(list[0].Choices, model.Tags{"공개", "대외비"}) || !reflect.DeepEqual(list[0].Targets, model.Tags{"device", "rack"}) || list[1].Kind != "text" {
		t.Errorf("the fields that were here: %+v", list[:2])
	}
	if got := fieldsOfDevice(t, s, d.Devices[0].Name); !reflect.DeepEqual(got, model.FieldValues{"grade": "대외비", "lease": "120.5", "cost_center": 4711.0}) {
		t.Errorf("the values are %v", got)
	}
	// One that cannot be read is named with the device and the field, and nothing goes in.
	d.Devices[0].Fields = model.FieldValues{"cost_center": "CC-1", "nowhere": "x"}
	res := run(t, s, d, Options{Mode: "update"})
	if res.Applied || len(res.Problems) != 2 || res.Problems[0].Field != "fields.cost_center" || res.Problems[0].Value != "CC-1" || res.Problems[1].Field != "fields.nowhere" || res.Problems[1].Code != "not_found" {
		t.Errorf("%+v", res.Problems)
	}
}

// The columns of an exported sheet are taken back as they are, and those that have the name of a field are found by it.
func TestFieldsOfASheet(t *testing.T) {
	s := openStore(t)
	d := sample()
	d.Fields = ownFields()
	values := model.FieldValues{"cost_center": "=1+1", "contract": "A-7", "grade": "공개", "installed": "2025-02-03", "lease": 1200.5, "leased": false}
	d.Devices[0].Fields = values
	if res := run(t, s, d, Options{Mode: "create"}); !res.Applied {
		t.Fatalf("%+v", res.Problems)
	}
	custom := customOf(t, s)
	devs, _, err := s.ListDevices(context.Background(), s.Read(), store.DeviceFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"csv", "xlsx"} {
		var b bytes.Buffer
		if err := WriteDevices(&b, format, devs, nil, custom...); err != nil {
			t.Fatal(err)
		}
		tab, err := ReadTable(context.Background(), "x."+format, b.Bytes(), "")
		if err != nil {
			t.Fatal(err)
		}
		if at := slices.Index(tab.Columns, "field.cost_center"); at < 0 || tab.Columns[at-1] != "description" || tab.Columns[at+6] != "seen_hostname" {
			t.Errorf("%s: the columns are %q", format, tab.Columns)
		}
		m := GuessMapping(tab.Columns, custom...)
		back, problems := FromTable(tab, m, Place{}, custom...)
		if len(problems) > 0 {
			t.Errorf("%s: %+v", format, problems)
		}
		at := slices.IndexFunc(back.Devices, func(v Device) bool { return v.Name == d.Devices[0].Name })
		if !reflect.DeepEqual(back.Devices[at].Fields, values) {
			t.Errorf("%s: %v came back, not %v", format, back.Devices[at].Fields, values)
		}
	}
	// As people have it, with a column that another field is looked for by as well.
	tab := &Table{Columns: []string{"별명", "계약 번호", "Installed on", "보안등급", "lease per month", "Leased", "support_contract", "보증"}, FirstRow: 2, Rows: [][]string{
		{"a", "K-1", "2025.3.4", "대외비", "1,200 USD", "예", "Example", "2028-01-01"}, {"b", "K-2", "soon", "비밀", "a lot", "perhaps"}, {"c"}}}
	m := GuessMapping(tab.Columns, custom...)
	if m["field.contract"] != 1 || m.Has("support_number") || m["field.grade"] != 3 || m["support_contract"] != 6 || m["warranty_ends"] != 7 {
		t.Errorf("the columns fill %v", m)
	}
	back, problems := FromTable(tab, m, Place{}, custom...)
	if want := (model.FieldValues{"contract": "K-1", "installed": "2025-03-04", "grade": "대외비", "lease": 1200.0, "leased": true}); !reflect.DeepEqual(back.Devices[0].Fields, want) {
		t.Errorf("the first row has %v, not %v", back.Devices[0].Fields, want)
	}
	var said []string
	for _, p := range problems {
		said = append(said, p.Key+" "+p.Field+" "+p.Code+" "+p.Value)
	}
	slices.Sort(said)
	if want := []string{"row 3 fields.grade invalid 비밀", "row 3 fields.installed invalid soon", "row 3 fields.lease not_number a lot", "row 3 fields.leased invalid perhaps"}; !slices.Equal(said, want) {
		t.Errorf("the problems are %q", said)
	}
	if back.Devices[2].Fields != nil {
		t.Errorf("a row with nothing in it says %v", back.Devices[2].Fields)
	}
	// Without any field there is no trace of them.
	var plain bytes.Buffer
	if err := WriteDevices(&plain, "csv", devs, nil); err != nil || strings.Contains(plain.String(), "field.") {
		t.Errorf("a sheet without fields has %.300s (%v)", plain.String(), err)
	}
}

// withCustom gives the small NetBox custom fields, in the form that NetBox 4.7 answers them (testdata/netbox).
func withCustom(nb *netboxData) {
	field := func(id int64, name, label, kind string, set int64, of ...string) nbCustomField {
		f := nbCustomField{ID: id, Name: name, Label: label, Type: nbChoice{kind}, ObjectTypes: of, Weight: 100, Status: &nbChoice{"active"}}
		if set != 0 {
			f.ChoiceSet = &nbRef{ID: set}
		}
		return f
	}
	nb.fields = []nbCustomField{field(1, "Cost_Center", "Cost center", "text", 0, "dcim.device", "dcim.rack"), field(2, "env", "", "select", 4, "dcim.device"),
		field(3, "vlan_group", "VLANs", "text", 0, "ipam.vlan"), field(4, "leased", "", "boolean", 0, "dcim.device")}
	nb.choices = []nbChoiceSet{{ID: 4, Extra: [][]string{{"prod", "Production"}, {"test", "Test"}}}}
	nb.racks[0].Custom = map[string]json.RawMessage{"Cost_Center": json.RawMessage(`"CC-1"`)}
	set(nb, 0, `{"Cost_Center": "CC-2", "env": {"value": "prod", "label": "Production"}, "leased": false}`)
	set(nb, 1, `{"Cost_Center": null, "env": "test", "leased": null}`)
}

// set gives a device of the NetBox other values.
func set(nb *netboxData, i int, values string) {
	nb.devices[i].Custom = nil
	if err := json.Unmarshal([]byte(values), &nb.devices[i].Custom); err != nil {
		panic(err)
	}
}

// A NetBox that is followed fills each field by itself: what a person changed here stays, and what NetBox changes or
// empties goes along.
func TestFollowCustomFields(t *testing.T) {
	nb := small()
	withCustom(nb)
	f := follow(t, nb)
	f.good()
	if got := customOf(t, f.st); len(got) != 3 || got[0].Key != "cost_center" || got[0].Name != "Cost center" || got[1].Key != "env" || !slices.Equal(got[1].Choices, []string{"Production", "Test"}) {
		t.Fatalf("the fields are %+v", got)
	}
	f.want("cn01", said(f.device("cn01").Fields), "cost_center=CC-2", "env=Production", "leased=false")
	f.want("cn02", said(f.device("cn02").Fields), "env=Test")
	if _, updated, _ := counted(f.good()); updated != 0 {
		t.Errorf("a second run changes %d things", updated)
	}
	// A person changes one here, and NetBox changes that and another.
	f.edit("cn01", func(in *model.DeviceInput) { in.Fields = in.Fields.With(model.FieldValues{"cost_center": "CC-77"}) })
	set(nb, 0, `{"Cost_Center": "CC-3", "env": {"value": "test", "label": "Test"}, "leased": null}`)
	f.good()
	f.want("cn01", said(f.device("cn01").Fields), "cost_center=CC-77", "env=Test")
	f.want("what is kept", f.kept(), "device cn01 fields.cost_center CC-77|CC-3")
	// NetBox has another choice, and one that was renamed here is not added again.
	f.write(func(tx *sql.Tx) error {
		c := customOf(t, f.st)[1]
		in := &model.CustomFieldWrite{CustomFieldInput: c.CustomFieldInput, Renamed: map[string]string{"Production": "Live"}}
		in.Choices = model.Tags{"Live", "Test"}
		_, err := f.st.UpdateCustomField(context.Background(), tx, c.ID, c.Version, in, false)
		return err
	})
	nb.choices[0].Extra = append(nb.choices[0].Extra, []string{"dr", "Recovery"})
	set(nb, 1, `{"env": {"value": "dr", "label": "Recovery"}}`)
	f.good()
	if got := customOf(t, f.st)[1].Choices; !slices.Equal(got, []string{"Live", "Test", "Recovery"}) {
		t.Errorf("the choices are %q", got)
	}
	f.want("cn02", said(f.device("cn02").Fields), "env=Recovery")
	// One that a person deletes here does not come back with the next run.
	f.write(func(tx *sql.Tx) error {
		c := customOf(t, f.st)[0]
		_, err := f.st.DeleteCustomField(context.Background(), tx, c.ID, c.Version, true)
		return err
	})
	set(nb, 0, `{"Cost_Center": "CC-4", "env": {"value": "test", "label": "Test"}}`)
	f.good()
	if got := customOf(t, f.st); len(got) != 2 {
		t.Errorf("the field that was deleted here is back: %+v", got)
	}
	f.want("cn01", said(f.device("cn01").Fields), "env=Test")
}

// changeField writes the definition of a custom field anew, with what values go with it.
func (f *followed) changeField(key string, do func(in *model.CustomFieldWrite)) {
	f.t.Helper()
	f.write(func(tx *sql.Tx) error {
		for _, c := range customOf(f.t, f.st) {
			if c.Key == key {
				in := &model.CustomFieldWrite{CustomFieldInput: c.CustomFieldInput}
				do(in)
				_, err := f.st.UpdateCustomField(context.Background(), tx, c.ID, c.Version, in, true)
				return err
			}
		}
		return fmt.Errorf("no field %s", key)
	})
}

// unfit are the notes of a run on what was left out.
func unfit(res *Result) []string {
	out := []string{}
	for _, n := range res.Unfit {
		out = append(out, n.Code+" "+n.Key+": "+n.Message)
	}
	return out
}

// What people make of a field here does not keep a device from following its NetBox, which knows nothing of it: a choice
// by its old name is the choice that got another one, and a value that the field does not take any more is left out.
func TestFollowChangedCustomFields(t *testing.T) {
	for _, whole := range []bool{false, true} {
		nb := small()
		withCustom(nb)
		f := follow(t, nb)
		f.whole = whole
		f.good()

		f.changeField("env", func(in *model.CustomFieldWrite) {
			in.Renamed, in.Choices = map[string]string{"Production": "Live"}, model.Tags{"Live", "Test"}
		})
		nb.devices[0].Description = "first"
		// A device that was not in it yet has the old name too.
		set(nb, 1, `{"env": {"value": "prod", "label": "Production"}}`)
		f.want("left out", unfit(f.good()))
		f.want("cn01", append(said(f.device("cn01").Fields), f.device("cn01").Description), "cost_center=CC-2", "env=Live", "leased=false", "first")
		f.want("cn02", said(f.device("cn02").Fields), "env=Live")
		if _, updated, _ := counted(f.good()); updated != 0 {
			t.Errorf("a run after it changes %d things", updated)
		}
		// What a person picks here instead is theirs, as with any other field.
		f.edit("cn02", func(in *model.DeviceInput) { in.Fields = in.Fields.With(model.FieldValues{"env": "Test"}) })
		f.good()
		f.want("cn02", said(f.device("cn02").Fields), "env=Test")

		// The choice goes, and with it the value of cn01. NetBox still has it.
		f.changeField("env", func(in *model.CustomFieldWrite) { in.Choices = model.Tags{"Test"} })
		nb.devices[0].Description = "second"
		f.want("left out", unfit(f.good()), "field_unfit custom field env: it takes one of: Test, and cn01, cn02 has \"Production\"; the value is left out")
		f.want("cn01", append(said(f.device("cn01").Fields), f.device("cn01").Description), "cost_center=CC-2", "leased=false", "second")
		f.want("cn02", said(f.device("cn02").Fields), "env=Test")

		// Devices do not have the cost center any more, and it does not come back to them.
		f.changeField("cost_center", func(in *model.CustomFieldWrite) { in.Targets = model.Tags{"rack"} })
		nb.devices[0].Description = "third"
		f.good()
		f.want("cn01", append(said(f.device("cn01").Fields), f.device("cn01").Description), "leased=false", "third")
	}
}

// What was left out is told by every run while it is, and comes once the field takes it: also to a device that never had
// it, and to devices that the field was taken from for a while. What somebody picked meanwhile stays theirs.
func TestFollowCustomFieldsTakenAgain(t *testing.T) {
	const left = `field_unfit custom field env: it takes one of: Test, and cn01, cn02 has "Production"; the value is left out`
	for _, wins := range []bool{false, true} {
		nb := small()
		withCustom(nb)
		set(nb, 1, `{"env": {"value": "prod", "label": "Production"}}`)
		set(nb, 2, `{"env": {"value": "prod", "label": "Production"}}`)
		f := follow(t, nb)
		f.good()
		f.changeField("env", func(in *model.CustomFieldWrite) { in.Choices = model.Tags{"Test"} })
		f.edit("cn03", func(in *model.DeviceInput) { in.Fields = in.Fields.With(model.FieldValues{"env": "Test"}) })
		f.add(24, "cn04", 30)
		set(nb, 3, `{"env": {"value": "prod", "label": "Production"}}`)
		for range 3 {
			f.want("left out", unfit(f.good()), strings.Replace(left, "cn01, cn02 has", "cn01, cn02, cn03 and 1 more has", 1))
		}
		f.changeField("env", func(in *model.CustomFieldWrite) { in.Choices = model.Tags{"Test", "Production"} })
		f.wins = wins
		f.want("left out", unfit(f.good()))
		f.want("cn01", said(f.device("cn01").Fields), "cost_center=CC-2", "env=Production", "leased=false")
		f.want("cn02", said(f.device("cn02").Fields), "env=Production")
		f.want("cn03", said(f.device("cn03").Fields), map[bool]string{false: "env=Test", true: "env=Production"}[wins])
		f.want("cn04", said(f.device("cn04").Fields), "env=Production")

		f.wins = false
		f.changeField("cost_center", func(in *model.CustomFieldWrite) { in.Targets = model.Tags{"rack"} })
		f.good()
		f.changeField("cost_center", func(in *model.CustomFieldWrite) { in.Targets = model.Tags{"device", "rack"} })
		f.good()
		f.want("cn01", said(f.device("cn01").Fields), "cost_center=CC-2", "env=Production", "leased=false")
		if _, updated, _ := counted(f.good()); updated != 0 {
			t.Errorf("a run after it changes %d things", updated)
		}
	}
}

// A field that is here already can be of another kind, and an installation can have as many as there can be: a NetBox
// that was followed before it had custom fields is followed still.
func TestFollowOtherCustomFields(t *testing.T) {
	nb := small()
	f := follow(t, nb)
	f.whole = true
	f.good()
	f.write(func(tx *sql.Tx) error {
		_, err := f.st.CreateCustomField(context.Background(), tx, &model.CustomFieldWrite{CustomFieldInput: model.CustomFieldInput{Key: "f1", Name: "Rent", Kind: "number", Targets: model.Tags{"device"}, Choices: model.Tags{}}})
		return err
	})
	for i := range 70 {
		nb.fields = append(nb.fields, nbCustomField{ID: int64(i + 1), Name: fmt.Sprintf("f%d", i), Type: nbChoice{Value: "text"}, ObjectTypes: []string{"dcim.device"}})
	}
	nb.fields = append(nb.fields, nbCustomField{ID: 99, Name: "rent", Type: nbChoice{Value: "text"}, ObjectTypes: []string{"dcim.device"}, Weight: -1})
	set(nb, 0, `{"f0": "a", "f1": "none", "f69": "b", "rent": "c"}`)
	nb.devices[0].Description = "still follows"
	res := f.good()
	f.want("cn01", append(said(f.device("cn01").Fields), f.device("cn01").Description), "f0=a", "still follows")
	codes := map[string]int{}
	for _, n := range res.Unfit {
		codes[n.Code]++
	}
	if codes["field_too_many"] != 10 || codes["field_taken"] != 1 || codes["field_unfit"] != 1 || len(customOf(t, f.st)) != model.MaxCustomFields {
		t.Errorf("%v, with %d fields: %v", codes, len(customOf(t, f.st)), unfit(res))
	}
	// Emptied there, the value goes from the field that took it, and the others are as they were.
	set(nb, 0, `{"f1": "12"}`)
	f.good()
	f.want("cn01", said(f.device("cn01").Fields), "f1=12")
	set(nb, 0, `{"f1": "none again"}`)
	f.good()
	f.want("cn01", said(f.device("cn01").Fields), "f1=12")
	set(nb, 0, `{}`)
	f.good()
	f.want("cn01", said(f.device("cn01").Fields))
}

// What NetBox hides from its own pages is not shown here, to people who may only look.
func TestFollowHiddenCustomField(t *testing.T) {
	nb := small()
	withCustom(nb)
	f := follow(t, nb)
	f.good()
	f.want("cn01", said(f.device("cn01").Fields), "cost_center=CC-2", "env=Production", "leased=false")
	nb.fields[0].Visible = &nbChoice{"hidden"}
	nb.fields[1].Visible = &nbChoice{"if-set"}
	f.good()
	f.want("cn01", said(f.device("cn01").Fields), "env=Production", "leased=false")
}

// said are values as text, by their keys.
func said(v model.FieldValues) []string {
	out := []string{}
	for _, k := range sortedNames(v) {
		out = append(out, k+"="+model.FieldString(v[k]))
	}
	return out
}

// Every type of custom field that NetBox 4.7.7 has, as it answered them (testdata/netbox/custom_fields.json).
func TestNetBoxCustomFields(t *testing.T) {
	b, err := os.ReadFile("testdata/netbox/custom_fields.json")
	if err != nil {
		t.Fatal(err)
	}
	var lists struct {
		Racks   []nbRack        `json:"dcim/racks"`
		Devices []nbDevice      `json:"dcim/devices"`
		Fields  []nbCustomField `json:"extras/custom-fields"`
		Choices []nbChoiceSet   `json:"extras/custom-field-choice-sets"`
	}
	if err := json.Unmarshal(b, &lists); err != nil {
		t.Fatal(err)
	}
	site := nbRef{ID: lists.Racks[0].Site.ID, Name: "North campus"}
	nb := &netboxData{version: "4.7.7", sites: []nbSite{{ID: site.ID, Name: site.Name}}, locations: []nbLocation{{ID: lists.Racks[0].Location.ID, Name: "Hall A", Site: site}},
		racks: lists.Racks, devices: lists.Devices, fields: lists.Fields, choices: lists.Choices}
	for i := range nb.devices {
		if r := nb.devices[i].Role; r != nil && len(nb.roles) == 0 {
			nb.roles = []nbRole{{ID: r.ID, Name: r.Name, Slug: r.Slug}}
		}
	}
	read := nb.convert()
	var fields []string
	for _, f := range read.Document.Fields {
		fields = append(fields, f.Key+" "+f.Kind+" "+f.Name+" "+strings.Join(f.Targets, "+"))
	}
	want := []string{"cost_center text Cost center device+rack", "contract_notes text contract_notes device", "lease_months number Lease (months) device", "monthly_cost number monthly_cost device",
		"leased boolean leased device", "installed_on date Installed on device+rack", "last_audit text last_audit device", "runbook link Runbook device", "console text Console device",
		"grade choice Security grade device+rack", "airport choice Nearest airport device", "teams text teams device", "spare_rack text spare_rack device", "sites_served text sites_served device", "raw text raw device"}
	if !slices.Equal(fields, want) {
		t.Errorf("the fields are\n%s\nnot\n%s", strings.Join(fields, "\n"), strings.Join(want, "\n"))
	}
	all := model.FieldValues{"cost_center": "CC-4711", "contract_notes": "Example Systems\nnext business day", "lease_months": 36.0, "monthly_cost": 120.5, "leased": true, "installed_on": "2024-05-06",
		"last_audit": "2026-03-04T05:06:07Z", "runbook": "https://wiki.example.com/cn01", "console": "ssh://console.example.com", "grade": "Secret", "airport": "ICN (Incheon International Airport, KR)",
		"teams": "Operations, Network", "spare_rack": "A01", "sites_served": "North campus", "raw": `{"a":[1,2]}`}
	got := read.Document.Devices[0].Fields
	// Its spaces are the file's.
	got["raw"] = strings.Join(strings.Fields(got["raw"].(string)), "")
	if !reflect.DeepEqual(got, all) {
		t.Errorf("the values are %v, not %v", got, all)
	}
	if v := read.Document.Devices[1].Fields; !reflect.DeepEqual(v, model.FieldValues{"leased": false, "lease_months": 0.0}) {
		t.Errorf("no and nothing at all are %v", v)
	}
	if v := read.Document.Racks[0].Fields; !reflect.DeepEqual(v, model.FieldValues{"cost_center": "CC-4711", "installed_on": "2024-05-06", "grade": "Internal"}) {
		t.Errorf("the rack has %v", v)
	}
	s := openStore(t)
	if res := run(t, s, read.Document, Options{Mode: "create", CreateMissing: true}); !res.Applied || res.Counts["custom_field"].Created != 15 {
		t.Errorf("%+v", res)
	}
	if fieldsOfDevice(t, s, "cn03") != nil {
		t.Error("a device without values has some")
	}
	// A token that may not read what the fields are: everything else comes, and it is said.
	nb.fields, nb.choices, nb.fieldsRefused = nil, nil, true
	if read = nb.convert(); len(read.Document.Devices) != 3 || read.Document.Devices[0].Fields != nil || !slices.ContainsFunc(read.Notes, func(n Note) bool { return n.Code == "fields_refused" }) {
		t.Errorf("%+v", read.Notes)
	}
}
