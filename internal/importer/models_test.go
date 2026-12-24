package importer

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// What was entered of a model goes with the file, and a file of before that has only its days leaves the
// rest as it is.
func TestModelsTravel(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	d := sample()
	whole := Model{Manufacturer: "Example", Model: "EN-48", EndOfSale: "2026-09-30", Kind: "switch", PartNumber: "EN-48-F", HeightU: ptr(int64(1)), FullDepth: ptr(false), WeightKG: ptr(10.2), MaxWatts: ptr(int64(350)),
		PowerInlets: ptr(int64(2)), Airflow: "front-to-rear", Ports: []model.ModelPorts{{Group: "network", Names: "Ethernet1/[1-48]", Type: "10gbase-t"}, {Group: "console", Names: "Console"}},
		LibraryManufacturer: "Arista", LibraryModel: "DCS-7050S-52-F"}
	d.Models = []Model{whole, {Model: "Nothing said"}}
	if res := run(t, s, d, Options{Mode: "create"}); !res.Applied || res.Counts["device_model"].Created != 1 {
		t.Fatalf("%+v %+v", res.Problems, res.Counts["device_model"])
	}
	out := export(t, s)
	if got, want := asJSON(t, out.Models), asJSON(t, []Model{whole}); got != want {
		t.Fatalf("exported %s, want %s", got, want)
	}
	var again Document
	if err := json.Unmarshal([]byte(asJSON(t, out)), &again); err != nil {
		t.Fatal(err)
	}
	other := openStore(t)
	if res := run(t, other, &again, Options{Mode: "create"}); !res.Applied {
		t.Fatalf("%+v", res.Problems)
	}
	if got := asJSON(t, export(t, other).Models); got != asJSON(t, []Model{whole}) {
		t.Errorf("in another installation: %s", got)
	}
	// A file of 0.7.4: the days and nothing else.
	old := &Document{Format: Format, Version: Version, Models: []Model{{Manufacturer: "example", Model: "en-48", EndOfSupport: "2031-01-31"}}}
	if res := run(t, other, old, Options{Mode: "update"}); !res.Applied || res.Counts["device_model"].Updated != 1 {
		t.Fatalf("%+v", res)
	}
	m, err := other.ListStoredModels(ctx, other.Read())
	if err != nil || len(m) != 1 || m[0].EndOfSale != nil || *m[0].EndOfSupport != "2031-01-31" || m[0].WeightKG == nil || *m[0].WeightKG != 10.2 || len(m[0].Ports) != 2 {
		t.Errorf("%s %v", asJSON(t, m), err)
	}
	// One with ports that are none is refused with its field.
	old.Models[0].Ports = []model.ModelPorts{{Group: "network", Names: "Eth[9-1]"}}
	if res := run(t, other, old, Options{Mode: "update"}); res.Applied || len(res.Problems) != 1 || res.Problems[0].Field != "ports[0].names" {
		t.Errorf("%+v", res.Problems)
	}
}

func sheetOf(t *testing.T, csv string) *Document {
	t.Helper()
	tbl, err := ReadTable(context.Background(), "list.csv", []byte(csv), "")
	if err != nil {
		t.Fatal(err)
	}
	d, problems := FromTable(tbl, GuessMapping(tbl.Columns), Place{Site: "North", Room: "Hall A"})
	if len(problems) != 0 {
		t.Fatalf("%+v", problems)
	}
	return d
}

// A new device of a sheet gets what the sheet does not say from its model, by the name that the sheet has
// for it, and the result says so. What the sheet says stays, and so does a device that is there.
func TestSheetFillsFromTheModel(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	if res := run(t, s, sample(), Options{}); !res.Applied {
		t.Fatalf("%+v", res.Problems)
	}
	d := sheetOf(t, "name,vendor,model,rack,u,height,weight,psus\n"+
		"r1,Dell Inc.,PowerEdge R760,A01,10,,,\n"+
		"r2,Dell,PowerEdge R760,A01,12,,31.5,4\n"+
		// Its two units would not fit under r2, nor those of r1 under it: they are one unit high, as before.
		"r3,Dell,PowerEdge R760,A01,11,1,,\n"+
		"r4,Dell,PowerEdge R760,A01,20,,,\n"+
		"r5,Dell,PowerEdge R760,A01,21,,,\n"+
		"sw,Cisco Systems,N9K-C93180YC-FX,A01,30,,,\n"+
		// A PDU that the sheet has in a unit is not one along the side.
		"pdu,APC,AP8941,A01,40,,,\n"+
		"guess,Dell,R640,A01,35,,,\n"+
		"cn01,Dell,PowerEdge R760,,,,,\n")
	res := run(t, s, d, Options{Mode: "create"})
	if len(res.Problems) != 0 {
		t.Fatalf("%+v", res.Problems)
	}
	is := func(name string) string {
		t.Helper()
		id, err := s.DeviceIDByName(ctx, s.Read(), name)
		if err != nil {
			t.Fatal(err)
		}
		d, err := s.GetDevice(ctx, s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		kg, inlets, outlets := "-", "-", ""
		if d.WeightKG != nil {
			kg = fmt.Sprint(*d.WeightKG)
		}
		if d.PowerInlets != nil {
			inlets = fmt.Sprint(*d.PowerInlets)
		}
		if d.PDUOutlets != nil {
			outlets = fmt.Sprintf(" %d outlets", *d.PDUOutlets)
		}
		return fmt.Sprintf("%s %dU %skg %s inlets%s", d.Kind, d.HeightU, kg, inlets, outlets)
	}
	for name, want := range map[string]string{
		"r1": "server 1U 25.1kg 2 inlets", "r2": "server 2U 31.5kg 4 inlets", "r3": "server 1U 25.1kg 2 inlets", "r4": "server 1U 25.1kg 2 inlets", "r5": "server 2U 25.1kg 2 inlets",
		"sw": "switch 1U 7.9kg 2 inlets", "pdu": "pdu 1U 7.64kg 1 inlets 24 outlets", "guess": "server 1U -kg - inlets", "cn01": "server 2U 32.45kg - inlets",
	} {
		if got := is(name); got != want {
			t.Errorf("%s is a %s, want %s", name, got, want)
		}
	}
	var said []string
	for _, f := range res.Filled {
		said = append(said, fmt.Sprintf("%d %s %s: %s", f.Devices, f.Manufacturer, f.Model, strings.Join(f.Fields, " ")))
	}
	want := "1 Dell Inc. PowerEdge R760: weight_kg power_inlets|4 Dell PowerEdge R760: height_u weight_kg power_inlets|1 Cisco Systems N9K-C93180YC-FX: kind weight_kg power_inlets|1 APC AP8941: kind full_depth weight_kg power_inlets pdu_outlets"
	if got := strings.Join(said, "|"); got != want {
		t.Errorf("filled %s, want %s", got, want)
	}
}

// A file of dcimsum's own is taken in as it is: a device it has no weight of has none.
func TestOwnFileFillsNothing(t *testing.T) {
	s := openStore(t)
	d := sample()
	d.Devices[1].Manufacturer, d.Devices[1].Model = "Dell", "PowerEdge R760"
	res := run(t, s, d, Options{})
	if !res.Applied || len(res.Filled) != 0 {
		t.Fatalf("%+v %+v", res.Problems, res.Filled)
	}
	list, _, err := s.ListDevices(context.Background(), s.Read(), store.DeviceFilter{Q: "cn02"})
	if err != nil || len(list) != 1 || list[0].WeightKG != nil || list[0].PowerInlets != nil {
		t.Errorf("%+v %v", list, err)
	}
}

// The list of models as a sheet, an unknown height left empty.
func TestWriteModels(t *testing.T) {
	s := openStore(t)
	d := sample()
	d.Devices[1].Manufacturer, d.Devices[1].Model = "Dell", "PowerEdge R640"
	d.Models = []Model{{Manufacturer: "Example", Model: "EX-1", MaxWatts: ptr(int64(500))}}
	if res := run(t, s, d, Options{}); !res.Applied {
		t.Fatalf("%+v", res.Problems)
	}
	list, err := s.DeviceModels(context.Background(), s.Read(), false)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := WriteModels(&b, "csv", list); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(b.String()), "\n")
	if len(lines) != 3 || !strings.Contains(lines[1], "Dell,PowerEdge R640,,server,1,1,29,750,,2,") || !strings.Contains(lines[2], "Example,EX-1,,,0,,,500,") {
		t.Errorf("%s", b.String())
	}
	if err := WriteModels(&b, "xlsx", list); err != nil {
		t.Fatal(err)
	}
}
