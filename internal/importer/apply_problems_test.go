package importer

import (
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
