package importer

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Every problem is listed at once: a missing site or room stopped the rest of its kind, and
// three of seven were listed.
func TestEveryProblemListed(t *testing.T) {
	s := openStore(t)
	d := &Document{Format: Format, Version: Version,
		Sites:       []Site{{Name: "A"}},
		Rooms:       []Room{{Site: "X", Name: "r1"}, {Site: "Y", Name: "r2"}, {Site: "A", Name: "fine"}},
		Racks:       []Rack{{Site: "A", Room: "nope1", Name: "k1"}, {Site: "A", Room: "nope2", Name: "k2"}, {Site: "A", Room: "fine", Name: "k3", HeightU: 500}},
		RoomObjects: []RoomObject{{Site: "A", Room: "nope3", Kind: "door", WMM: 1, DMM: 1}, {Site: "A", Room: "nope4", Kind: "door", WMM: 1, DMM: 1}},
	}
	r := run(t, s, d, Options{})
	keys := map[string]bool{}
	for _, p := range r.Problems {
		keys[p.Entity+" "+p.Key] = true
	}
	for _, want := range []string{"room X/r1", "room Y/r2", "rack A/nope1/k1", "rack A/nope2/k2", "rack A/fine/k3"} {
		if !keys[want] {
			t.Errorf("no problem with %s in %+v", want, r.Problems)
		}
	}
	objects := 0
	for _, p := range r.Problems {
		if p.Entity == "room_object" {
			objects++
		}
	}
	if r.Applied || objects != 2 {
		t.Fatalf("%d problems with floor objects of 2: %+v", objects, r.Problems)
	}
}

// A network or an address written another way than it is stored is the same one: found, not
// taken, in both modes.
func TestSameAddressWrittenAnotherWay(t *testing.T) {
	s := openStore(t)
	base := &Document{Format: Format, Version: Version,
		Prefixes:     []Prefix{{CIDR: "10.0.0.0/24", Name: "a"}, {CIDR: "2001:db8::/64", Name: "v6"}},
		Reservations: []Reservation{{Address: "2001:db8::1", Name: "gw"}}}
	if r := run(t, s, base, Options{}); !r.Applied {
		t.Fatalf("%+v", r.Problems)
	}
	again := &Document{Format: Format, Version: Version,
		Prefixes:     []Prefix{{CIDR: "10.0.0.1/24", Name: "a"}, {CIDR: "2001:DB8::/64", Name: "v6"}},
		Reservations: []Reservation{{Address: "2001:DB8::1", Name: "gw"}}}
	for _, mode := range []string{"create", "update"} {
		r := run(t, s, again, Options{Mode: mode})
		if !r.Applied || len(r.Problems) != 0 {
			t.Fatalf("%s: %+v", mode, r.Problems)
		}
		for _, entity := range []string{"prefix", "reservation"} {
			c := r.Counts[entity]
			if c == nil || c.Created != 0 || c.Updated != 0 {
				t.Fatalf("%s: %s %+v", mode, entity, c)
			}
		}
	}
}

// Two rows of one sheet with one name are both problems, and so are two devices of one name in
// a file: the second was dropped, or took the place of the first, without a word.
func TestOneNameTwice(t *testing.T) {
	tb, err := ReadTable(context.Background(), "x.csv", []byte("name,serial\nn1,AAA\nn2,CCC\nN1,BBB\n"), "")
	if err != nil {
		t.Fatal(err)
	}
	d, problems := FromTable(tb, GuessMapping(tb.Columns), Place{})
	if len(problems) != 2 || problems[0].Key != "row 2" || problems[1].Key != "row 4" ||
		!strings.Contains(problems[0].Message, "row 4") || !strings.Contains(problems[1].Message, "row 2") {
		t.Fatalf("%+v", problems)
	}
	if len(d.Devices) != 1 || d.Devices[0].Name != "n2" {
		t.Fatalf("%+v", d.Devices)
	}
	file := &Document{Format: Format, Version: Version, Devices: []Device{{Name: "n1", Serial: "AAA"}, {Name: "n2"}, {Name: "N1", Serial: "BBB"}}}
	for _, mode := range []string{"create", "update"} {
		r := run(t, openStore(t), file, Options{Mode: mode})
		if r.Applied || len(r.Problems) != 1 || r.Problems[0].Code != "duplicate" {
			t.Fatalf("%s: %+v", mode, r.Problems)
		}
	}
}

// An installation with a device mounted over another on purpose, as the API allows, goes into
// an empty one through its export, and the overlap is kept; a file that overlaps without
// saying so is still refused.
func TestForcedMountRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	base := &Document{Format: Format, Version: Version, Sites: []Site{{Name: "S"}}, Rooms: []Room{{Site: "S", Name: "R", WidthMM: 9000, DepthMM: 9000}},
		Racks:   []Rack{{Site: "S", Room: "R", Name: "K", XMM: ptr(int64(1200)), YMM: ptr(int64(1200))}},
		Devices: []Device{{Name: "a", Rack: "K", PositionU: ptr(int64(10)), HeightU: ptr(int64(2))}}}
	if r := run(t, s, base, Options{}); !r.Applied {
		t.Fatalf("%+v", r.Problems)
	}
	err := s.Write(ctx, func(tx *sql.Tx) error {
		rack, err := s.RackIDByName(ctx, tx, "", "", "K")
		if err != nil {
			return err
		}
		pos := int64(11)
		_, err = s.CreateDevice(ctx, tx, &model.DeviceInput{Name: "b", Kind: "server", Status: "active", RackID: &rack, PositionU: &pos, HeightU: 1,
			Face: "front", FullDepth: true, Bays: 1, Bay: 1, PDUPhases: 1, SSHPort: 22, BMCProtocol: "auto", BMCTLS: "pin", CollectEnabled: true, Tags: model.Tags{}}, true)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	// Through JSON, as a file goes.
	raw, err := json.Marshal(export(t, s))
	if err != nil {
		t.Fatal(err)
	}
	var file Document
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	marked := 0
	for _, v := range file.Devices {
		if v.Force {
			marked++
		}
	}
	if marked != 1 {
		t.Fatalf("%d devices marked: %s", marked, raw)
	}
	other := openStore(t)
	if r := run(t, other, &file, Options{}); !r.Applied {
		t.Fatalf("%+v", r.Problems)
	}
	// The same file read back where it came from changes nothing.
	if r := run(t, s, &file, Options{Mode: "update"}); !r.Applied || r.Counts["device"].Updated != 0 {
		t.Fatalf("%+v %+v", r.Problems, r.Counts["device"])
	}
	// Without the mark, the overlap is a problem.
	for i := range file.Devices {
		file.Devices[i].Force = false
	}
	if r := run(t, openStore(t), &file, Options{}); r.Applied || r.Problems[0].Code != "overlap" {
		t.Fatalf("%+v", r.Problems)
	}
}
