package importer

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

// A cooling unit on the plan comes in tied to the device it stands for, goes out with its name,
// and comes back the same; one that names a device of another kind, or none there is, is a
// problem of its own and the rest goes in.
func TestRoomObjectDeviceRoundTrip(t *testing.T) {
	d := sample()
	d.RoomObjects[0].Device = "crah-1"
	d.RoomObjects = append(d.RoomObjects,
		RoomObject{Site: "North", Room: "Hall A", Kind: "ups", Label: "UPS-A", XMM: 9000, YMM: 7800, WMM: 900, DMM: 900, Device: "ups-a"})
	d.Devices = append(d.Devices, Device{Name: "crah-1", Kind: "cooling"}, Device{Name: "ups-a", Kind: "ups"})
	a := openStore(t)
	res := run(t, a, d, Options{})
	if !res.Applied || len(res.Problems) != 0 || res.Counts["room_object"].Created != 2 {
		t.Fatalf("%s", asJSON(t, res))
	}
	first := export(t, a)
	ties := map[string]string{}
	for _, o := range first.RoomObjects {
		ties[o.Label] = o.Device
	}
	if ties["CRAH 1"] != "crah-1" || ties["UPS-A"] != "ups-a" {
		t.Fatalf("%s", asJSON(t, first.RoomObjects))
	}
	var again Document
	if err := json.Unmarshal([]byte(asJSON(t, first)), &again); err != nil {
		t.Fatal(err)
	}
	b := openStore(t)
	if res := run(t, b, &again, Options{}); !res.Applied || len(res.Problems) != 0 {
		t.Fatalf("%s", asJSON(t, res))
	}
	if got, want := asJSON(t, export(t, b).RoomObjects), asJSON(t, first.RoomObjects); got != want {
		t.Fatalf("the second export differs:\n%s\nfirst:\n%s", got, want)
	}
	// A second import leaves the objects as they are.
	if res := run(t, b, &again, Options{Mode: "update"}); res.Counts["room_object"].Created+res.Counts["room_object"].Updated != 0 {
		t.Fatalf("%s", asJSON(t, res.Counts))
	}

	// The wrong kind, and a name of nothing.
	bad := sample()
	bad.RoomObjects[0].Device = "ups-a"
	bad.RoomObjects = append(bad.RoomObjects, RoomObject{Site: "North", Room: "Hall A", Kind: "ups", Label: "UPS-B", XMM: 9900, YMM: 7800, WMM: 900, DMM: 900, Device: "ups-x"})
	bad.Devices = append(bad.Devices, Device{Name: "ups-a", Kind: "ups"})
	c := openStore(t)
	res = run(t, c, bad, Options{})
	fields := map[string]string{}
	for _, p := range res.Problems {
		fields[p.Key] = p.Field + " " + p.Code
	}
	if len(res.Problems) != 2 || fields["North/Hall A cooling at 0,0"] != "device_id invalid" || fields["North/Hall A ups at 9900,7800"] != "device not_found" {
		t.Fatalf("%s", asJSON(t, res))
	}
}

// A UPS that is drawn on the plans of two rooms goes out with either of them, with what names it.
func TestUnitOfTwoRooms(t *testing.T) {
	d := sample()
	d.Rooms = append(d.Rooms, Room{Site: "North", Name: "Hall B", WidthMM: 6000, DepthMM: 6000, TileMM: 600})
	for _, room := range []string{"Hall A", "Hall B"} {
		d.RoomObjects = append(d.RoomObjects, RoomObject{Site: "North", Room: room, Kind: "ups", Label: "UPS-A", XMM: 4800, YMM: 4800, WMM: 900, DMM: 900, Device: "ups-a"})
	}
	d.Devices = append(d.Devices, Device{Name: "ups-a", Kind: "ups"})
	s := openStore(t)
	if res := run(t, s, d, Options{}); !res.Applied || len(res.Problems) != 0 {
		t.Fatalf("%s", asJSON(t, res))
	}
	rooms, err := s.ListRooms(context.Background(), s.Read(), 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rooms {
		one, err := Export(context.Background(), s, s.Read(), time.Unix(0, 0), ExportOptions{RoomID: r.ID})
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, v := range one.Devices {
			if v.Name == "ups-a" {
				n++
			}
		}
		want := 1
		if r.SiteName == "South" {
			// Another room of the name, on whose plan it is not.
			want = 0
		}
		if n != want {
			t.Errorf("the file of %s has it %d times, want %d", r.Name, n, want)
		}
		if res := run(t, openStore(t), one, Options{}); !res.Applied || len(res.Problems) != 0 {
			t.Errorf("the file of %s does not go into another installation: %s", r.Name, asJSON(t, res))
		}
	}
}
