package importer

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/examples"
	"github.com/kanggu12/dcimsum/internal/importer/netboxtest"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// The days of a sheet, as people and spreadsheets write them.
func TestDayOf(t *testing.T) {
	for s, want := range map[string]string{
		"2027-03-31": "2027-03-31", " 2027/3/31 ": "2027-03-31", "2027.03.31": "2027-03-31", "2027. 3. 31.": "2027-03-31",
		"20270331": "2027-03-31", "2024-02-29": "2024-02-29",
		// What a workbook stores for a day cell: 46477 is 2027-03-31 (Excel counts from 1899-12-30).
		"46477": "2027-03-31", "46477.5": "2027-03-31",
	} {
		if got, ok := dayOf(s); !ok || got != want {
			t.Errorf("%q: %q %v, want %s", s, got, ok, want)
		}
	}
	for _, s := range []string{"03/31/2027", "31.03.2027", "2027-02-30", "2023-02-29", "2027-13-01", "27-03-31", "soon", "", "0", "-5", "99999999", "2027-03"} {
		if got, ok := dayOf(s); ok {
			t.Errorf("%q is read as %s", s, got)
		}
	}
}

// A sheet's columns of warranty and support, in English and in Korean; a day that is none is said
// with its row, and the rest of the row goes in.
func TestTableLife(t *testing.T) {
	tbl := &Table{Columns: []string{"별명", "구매일", "보증 만료일", "유지보수 계약", "계약 번호"}, FirstRow: 2, Rows: [][]string{
		{"a", "2023.09.18", "2028-09-17", "Example Systems next business day", "ESC-23-0918"},
		{"b", "", "03/31/2027", "", ""},
	}}
	m := GuessMapping(tbl.Columns)
	for _, f := range []string{"bought_on", "warranty_ends", "support_contract", "support_number"} {
		if _, ok := m[f]; !ok {
			t.Errorf("no column for %s: %v", f, m)
		}
	}
	d, problems := FromTable(tbl, m, Place{})
	if len(problems) != 1 || problems[0].Field != "warranty_ends" || problems[0].Key != "row 3" || !strings.Contains(problems[0].Message, "2027-03-31") {
		t.Errorf("%+v", problems)
	}
	a, b := d.Devices[0], d.Devices[1]
	if a.BoughtOn != "2023-09-18" || a.WarrantyEnds != "2028-09-17" || a.SupportContract != "Example Systems next business day" || a.SupportNumber != "ESC-23-0918" || !a.Has["warranty_ends"] {
		t.Errorf("%+v", a)
	}
	if b.WarrantyEnds != "" || b.Has["warranty_ends"] {
		t.Errorf("%+v", b)
	}
}

// The file of an installation carries the days of its devices and models and its spare parts, and
// another installation takes them in as they were.
func TestLifeTravels(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	d := sample()
	d.Devices[0].BoughtOn, d.Devices[0].WarrantyEnds, d.Devices[0].SupportContract, d.Devices[0].SupportNumber = "2024-11-04", "2029-11-03", "Next business day", "ESC-1"
	d.Devices[0].Manufacturer, d.Devices[0].Model = "Example", "EX-2200"
	d.Models = []Model{{Manufacturer: "Example", Model: "EX-2200", EndOfSale: "2026-09-30", EndOfSupport: "2029-09-30"}, {Model: "Nothing kept"}}
	d.Spares = []Spare{{Site: "North", Room: "Hall A", Name: "Power supply", PartNumber: "PS-1", Quantity: 1, Minimum: 2, Location: "Shelf 1"}}
	if res := run(t, s, d, Options{Mode: "create"}); !res.Applied {
		t.Fatalf("%+v", res.Problems)
	}
	out, err := Export(ctx, s, s.Read(), time.Unix(0, 0), ExportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// As a file, and into another installation.
	if err := json.Unmarshal([]byte(asJSON(t, out)), out); err != nil {
		t.Fatal(err)
	}
	if len(out.Models) != 1 || out.Models[0].EndOfSupport != "2029-09-30" || len(out.Spares) != 1 || out.Spares[0].Minimum != 2 {
		t.Fatalf("models %+v, spares %+v", out.Models, out.Spares)
	}
	other := openStore(t)
	if res := run(t, other, out, Options{Mode: "create"}); !res.Applied {
		t.Fatalf("%+v", res.Problems)
	}
	devs, _, err := other.ListDevices(ctx, other.Read(), store.DeviceFilter{Q: d.Devices[0].Name})
	if err != nil || len(devs) != 1 {
		t.Fatalf("%v %v", devs, err)
	}
	if v := devs[0]; v.WarrantyEnds == nil || *v.WarrantyEnds != "2029-11-03" || v.BoughtOn == nil || v.SupportNumber != "ESC-1" || v.EndOfSupport == nil || *v.EndOfSupport != "2029-09-30" {
		t.Errorf("%+v", v.DeviceLife)
	}
	spares, err := other.ListSpares(ctx, other.Read(), store.SpareFilter{})
	if err != nil || len(spares) != 1 || !spares[0].Low || spares[0].RoomName != "Hall A" {
		t.Errorf("%+v %v", spares, err)
	}
	// Taken in again, nothing changes; a day that is none is refused with its model.
	updated := func(r *Result, k string) int {
		if c := r.Counts[k]; c != nil {
			return c.Updated
		}
		return 0
	}
	if res := run(t, other, out, Options{Mode: "update"}); !res.Applied || updated(res, "device_model") != 0 || updated(res, "spare") != 0 || updated(res, "device") != 0 {
		t.Errorf("%+v", res.Counts)
	}
	out.Models[0].EndOfSupport = "2029-02-30"
	if res := run(t, other, out, Options{Mode: "update"}); res.Applied || len(res.Problems) != 1 || res.Problems[0].Field != "end_of_support" {
		t.Errorf("%+v", res.Problems)
	}
}

// The example's days move with the day it is loaded: a warranty that ends six weeks after the day it
// was written ends six weeks after today.
func TestExampleDaysMove(t *testing.T) {
	var d Document
	if err := json.Unmarshal(examples.Example, &d); err != nil {
		t.Fatal(err)
	}
	written := d.ExportedAt[:10]
	at := func(d *Document, name string) *Device {
		for i := range d.Devices {
			if d.Devices[i].Name == name {
				return &d.Devices[i]
			}
		}
		t.Fatalf("no %s", name)
		return nil
	}
	before := at(&d, "st01").WarrantyEnds
	n, _ := model.DaysBetween(written, before)
	d.MoveDaysTo("2030-01-01")
	after := at(&d, "st01").WarrantyEnds
	if m, _ := model.DaysBetween("2030-01-01", after); m != n || n < 1 || n > 90 {
		t.Errorf("%s days before, %s after: %d and %d", before, after, n, m)
	}
	// One model of the example is out of support on the day it is loaded, and one spare part runs low.
	var past, low int
	for _, m := range d.Models {
		if m.EndOfSupport != "" && m.EndOfSupport < "2030-01-01" {
			past++
		}
	}
	for _, p := range d.Spares {
		if p.Quantity < p.Minimum {
			low++
		}
	}
	if past != 1 || low != 1 {
		t.Errorf("%d models out of support, %d parts low", past, low)
	}
	// A file with no day of its own moves nothing.
	d.ExportedAt = ""
	d.MoveDaysTo("2040-01-01")
	if at(&d, "st01").WarrantyEnds != after {
		t.Error("moved without a day")
	}
}

// The example loaded and taken out again takes its models' days and spare parts with it.
func TestRemoveExampleLife(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	e := loadExample(t, s)
	models, _ := s.ListStoredModels(ctx, s.Read())
	spares, _ := s.ListSpares(ctx, s.Read(), store.SpareFilter{})
	var names []string
	for _, m := range models {
		names = append(names, m.Model)
	}
	slices.Sort(names)
	if strings.Join(names, ",") != "EN-2400,EN-4800,EP-0U-24,EX-1100,EX-2200,EX-4400G,EX-S60" || len(spares) != 6 {
		t.Fatalf("models %v, %d spare parts", names, len(spares))
	}
	if wants, _ := s.ListFirmwareWants(ctx, s.Read()); len(wants) != 1 {
		t.Fatalf("baselines %+v", wants)
	}
	if res := removeExample(t, s, e); !res.Applied {
		t.Fatalf("%+v", res.Problems)
	}
	models, _ = s.ListStoredModels(ctx, s.Read())
	spares, _ = s.ListSpares(ctx, s.Read(), store.SpareFilter{})
	wants, _ := s.ListFirmwareWants(ctx, s.Read())
	if len(models) != 0 || len(spares) != 0 || len(wants) != 0 {
		t.Errorf("left: %+v %+v %+v", models, spares, wants)
	}
}

// NetBox keeps the day a device type is no longer supported (DeviceType.end_of_life, a date field
// NetBox 4.7 added in its pull request 22634, answered as 2027-06-30 or null): it becomes the end of
// support of the model, beside the height, the depth and the part number that the type has.
func TestNetBoxEndOfLife(t *testing.T) {
	ctx := context.Background()
	url := changed(t, func(path string, o map[string]any) {
		if path == "/api/dcim/device-types/" && o["slug"] == "thinksystem-sr630" {
			o["end_of_life"] = "2027-06-30"
		}
	})
	read, err := ReadNetBox(ctx, NetBoxSource{ThisHost: true, URL: url, Token: netboxtest.Token, PageSize: netboxtest.PageSize})
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, m := range read.Document.Models {
		if m.EndOfSupport != "" {
			said = append(said, m.Manufacturer+" "+m.Model+" "+m.EndOfSupport)
		}
	}
	if len(read.Document.Models) != 16 || strings.Join(said, ",") != "Lenovo ThinkSystem SR630 2027-06-30" {
		t.Fatalf("%d models, with days %v", len(read.Document.Models), said)
	}
	s := openStore(t)
	if res := run(t, s, read.Document, Options{}); !res.Applied || len(res.Problems) != 0 {
		t.Fatalf("%s", asJSON(t, res.Problems))
	}
	// The types its devices are of are models with what NetBox has of them; that of no device is not.
	models, err := s.ListStoredModels(ctx, s.Read())
	if err != nil {
		t.Fatal(err)
	}
	var is []string
	for _, m := range models {
		days := ""
		if m.EndOfSupport != nil {
			days = " " + *m.EndOfSupport
		}
		is = append(is, fmt.Sprintf("%s %s %dU %v%s", m.Manufacturer, strings.TrimSpace(m.Model+" "+m.PartNumber), *m.HeightU, *m.FullDepth, days))
	}
	want := []string{"Generic 48-Pair Fiber Panel 2U false", "Panduit 48-Port Patch Panel 2U false", "APC AP7901 AP7901B 1U false", "Cisco C9200-48P C9200-48P 1U true", "Juniper EX9214 16U true",
		"Lenovo Flex system 8721W3X 10U true", "APC Half-U cable shelf 1U false", "Cisco ISR 1111-8P C1111-8P 1U false", "Juniper QFX5100-48T-6Q 1U true", "Juniper QFX5110-48S-4C 1U true", "Lenovo ThinkSystem SR630 1U true 2027-06-30"}
	if strings.Join(is, "|") != strings.Join(want, "|") {
		t.Errorf("the models are\n%q, want\n%q", is, want)
	}
	// The server of that type shows the day of its model.
	devs, _, err := s.ListDevices(ctx, s.Read(), store.DeviceFilter{Q: "dmi01-akron-srv01"})
	if err != nil || len(devs) != 1 || devs[0].EndOfSupport == nil || *devs[0].EndOfSupport != "2027-06-30" {
		t.Errorf("%+v %v", devs, err)
	}
}
