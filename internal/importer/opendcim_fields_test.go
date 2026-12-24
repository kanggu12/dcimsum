package importer

import (
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/importer/opendcimtest"
	"github.com/kanggu12/dcimsum/internal/model"
)

// The custom attributes of openDCIM 26.01, as it answered them (testdata/opendcim/attributes.json): each goes into the
// field here that has its name, as what that field is, and one that there is none for into a field of text.
func TestOpenDCIMAttributes(t *testing.T) {
	labels := []string{"Cost Center", "Leased", "Installed", "Grade", "Rent", "Nothing"}
	b, err := os.ReadFile(filepath.Join("testdata", "opendcim", "attributes.json"))
	if err != nil {
		t.Fatal(err)
	}
	o := opendcimtest.Serve(t, opendcimtest.Basic)
	o.Set("/api/v1/device?"+url.Values{"attributes": {deviceAttributes + "," + strings.Join(labels, ",")}}.Encode(), b)
	src := OpenDCIMSource{URL: o.URL, Auth: OpenDCIMBasic, User: opendcimtest.User, Secret: opendcimtest.Password, ThisHost: true,
		// What is a secret of openDCIM's own is not asked for, whoever types it in.
		Attributes: append([]string{"SNMPCommunity", "v3AuthPassphrase", "APIPassword", "a,b", " Cost Center "}, labels...),
		Fields: []model.CustomField{
			{CustomFieldInput: model.CustomFieldInput{Key: "leased", Name: "On lease", Kind: "boolean", Targets: model.Tags{"device"}}},
			{CustomFieldInput: model.CustomFieldInput{Key: "put_in", Name: "installed", Kind: "date", Targets: model.Tags{"device", "rack"}}},
			{CustomFieldInput: model.CustomFieldInput{Key: "grade", Name: "Grade", Kind: "choice", Choices: model.Tags{"Public", "Secret"}, Targets: model.Tags{"device"}}},
			{CustomFieldInput: model.CustomFieldInput{Key: "rent", Name: "Rent per month", Kind: "number", Targets: model.Tags{"device"}}},
		}}
	read, err := ReadOpenDCIM(t.Context(), src)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, f := range read.Document.Fields {
		keys = append(keys, f.Key+" "+f.Kind)
	}
	if want := []string{"cost_center text", "leased boolean", "put_in date", "grade choice", "rent number"}; !slices.Equal(keys, want) {
		t.Errorf("the fields are %q, not %q", keys, want)
	}
	at := slices.IndexFunc(read.Document.Devices, func(v Device) bool { return strings.EqualFold(v.Name, "nrth-r660-02") })
	if want := (model.FieldValues{"cost_center": "CC-4711", "leased": true, "put_in": "2025-03-31", "rent": 120.5}); !reflect.DeepEqual(read.Document.Devices[at].Fields, want) {
		t.Errorf("the values are %v, not %v", read.Document.Devices[at].Fields, want)
	}
	notes := map[string]string{}
	for _, n := range read.Notes {
		if strings.HasPrefix(n.Code, "attribute_") {
			notes[n.Code] = n.Key + ": " + n.Message
		}
	}
	if !strings.Contains(notes["attribute_none"], "Nothing") || !strings.Contains(notes["attribute_unread"], `"Internal"`) {
		t.Errorf("the notes are %q", notes)
	}
	if res := run(t, openStore(t), read.Document, Options{Mode: "create", Partly: true}); res.Counts["custom_field"].Created != 5 {
		t.Errorf("%+v", res)
	}
}
