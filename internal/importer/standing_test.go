package importer

import "testing"

// A device of no height that a file has at a unit, or in a bay, is kept without either (a PDU that
// stands along the rack). The same file read again changes nothing: the unit it names was compared
// with none on every import, one "updated" and one line in the audit log each time.
func TestNoHeightIsNoChangeAtTheNextImport(t *testing.T) {
	s := openStore(t)
	d := &Document{Format: Format, Version: Version, Sites: []Site{{Name: "HQ"}}, Rooms: []Room{{Site: "HQ", Name: "Hall A"}},
		Racks: []Rack{{Site: "HQ", Room: "Hall A", Name: "A01"}},
		Devices: []Device{
			{Name: "strip", Kind: "pdu", Site: "HQ", Room: "Hall A", Rack: "A01", HeightU: ptr(int64(0)), PositionU: ptr(int64(12))},
			{Name: "node", Site: "HQ", Room: "Hall A", Rack: "A01", HeightU: ptr(int64(0)), Bays: 2, Bay: 2},
		}}
	if res := run(t, s, d, Options{}); !res.Applied || res.Counts["device"].Created != 2 {
		t.Fatalf("%s", asJSON(t, res))
	}
	for _, v := range export(t, s).Devices {
		if v.PositionU != nil || v.Bay > 1 {
			t.Errorf("%s stands at a unit: %s", v.Name, asJSON(t, v))
		}
	}
	if res := run(t, s, d, Options{Mode: "update"}); !res.Applied || res.Counts["device"].Updated != 0 || res.Counts["device"].Unchanged != 2 {
		t.Errorf("the same file again: %s", asJSON(t, res.Counts))
	}
}
