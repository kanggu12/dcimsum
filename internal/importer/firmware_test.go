package importer

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

// The file of an installation carries its baselines, and another installation takes them in as they were.
func TestFirmwareTravels(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	d := sample()
	d.Firmware = []Firmware{
		{Part: "disk", Model: "GOODDISK 7T", Version: "GDC7202Q", Rule: "exact", Tell: true, Note: "with the fix", URL: "https://example.com/disk"},
		{Part: "bios", Manufacturer: " Dell Inc. ", Model: "PowerEdge R760", Version: " 2.14.1 "},
	}
	if res := run(t, s, d, Options{Mode: "create"}); !res.Applied || res.Counts["firmware_want"].Created != 2 {
		t.Fatalf("%+v %+v", res.Problems, res.Counts)
	}
	out, err := Export(ctx, s, s.Read(), time.Unix(0, 0), ExportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var file Document
	if err := json.Unmarshal([]byte(asJSON(t, out)), &file); err != nil {
		t.Fatal(err)
	}
	want := []Firmware{{Part: "bios", Manufacturer: "Dell Inc.", Model: "PowerEdge R760", Version: "2.14.1", Rule: "least"}, d.Firmware[0]}
	if !reflect.DeepEqual(file.Firmware, want) {
		t.Fatalf("%+v", file.Firmware)
	}
	other := openStore(t)
	if res := run(t, other, &file, Options{Mode: "create"}); !res.Applied {
		t.Fatalf("%+v", res.Problems)
	}
	if list, err := other.ListFirmwareWants(ctx, other.Read()); err != nil || len(list) != 2 {
		t.Errorf("%+v %v", list, err)
	}
	// Again, nothing changes. In another spelling of the maker it is the same model, and another version is taken over.
	if res := run(t, other, &file, Options{Mode: "update"}); !res.Applied || res.Counts["firmware_want"].Updated != 0 {
		t.Errorf("%+v %+v", res.Problems, res.Counts["firmware_want"])
	}
	file.Firmware[0].Manufacturer, file.Firmware[0].Version = "DELL", "2.15.0"
	if res := run(t, other, &file, Options{Mode: "update"}); !res.Applied || res.Counts["firmware_want"].Updated != 1 || res.Counts["firmware_want"].Created != 0 {
		t.Errorf("%+v %+v", res.Problems, res.Counts["firmware_want"])
	}
	// What is no version, and no part, is refused with its name.
	file.Firmware[0].Version, file.Firmware[1].Part = "unknown", "cpu"
	if res := run(t, other, &file, Options{Mode: "update"}); res.Applied || len(res.Problems) != 2 || res.Problems[0].Key != "bios DELL PowerEdge R760" || res.Problems[0].Field != "firmware" || res.Problems[1].Field != "part" {
		t.Errorf("%+v", res.Problems)
	}
	// Of a room without such a model there is none in the file.
	rooms, err := s.ListRooms(ctx, s.Read(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if out, err = Export(ctx, s, s.Read(), time.Unix(0, 0), ExportOptions{RoomID: rooms[0].ID}); err != nil || len(out.Firmware) != 0 {
		t.Errorf("%+v %v", out.Firmware, err)
	}
}
