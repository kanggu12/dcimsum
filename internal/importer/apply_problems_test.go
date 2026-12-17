package importer

import (
	"context"
	"strings"
	"testing"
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
