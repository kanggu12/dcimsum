package health

import (
	"strconv"
	"testing"
)

// The issues of a device's warranty, model and returns come from the record and the day alone.
func TestLife(t *testing.T) {
	for _, c := range []struct {
		name, status string
		life         Life
		want         string
	}{
		{"ninety days left", "active", Life{Today: "2027-01-01", WarrantyEnds: "2027-04-01"}, "warning life.warranty_ending 90"},
		{"ninety-one", "active", Life{Today: "2027-01-01", WarrantyEnds: "2027-04-02"}, ""},
		{"its last day", "active", Life{Today: "2027-04-01", WarrantyEnds: "2027-04-01"}, "warning life.warranty_ending 0"},
		{"ended", "active", Life{Today: "2027-04-02", WarrantyEnds: "2027-04-01"}, ""},
		{"a leap day between", "active", Life{Today: "2028-02-28", WarrantyEnds: "2028-03-01"}, "warning life.warranty_ending 2"},
		{"planned", "planned", Life{Today: "2027-04-01", WarrantyEnds: "2027-04-01"}, ""},
		{"being taken out", "decommissioning", Life{Today: "2027-06-01", Model: "Example EX-1100", SupportEnds: "2026-06-30"}, ""},
		{"offline still has them", "offline", Life{Today: "2027-06-01", Model: "Example EX-1100", SupportEnds: "2026-06-30"}, "warning life.end_of_support Example EX-1100"},
		{"the last day of support", "active", Life{Today: "2026-06-30", Model: "Example EX-1100", SupportEnds: "2026-06-30"}, ""},
		{"no day today", "active", Life{WarrantyEnds: "2027-04-01", SupportEnds: "2026-06-30"}, ""},
		{"not a day", "active", Life{Today: "2027-01-01", WarrantyEnds: "someday"}, ""},
		{"four days to send a part back", "active", Life{Today: "2027-01-01", Returns: []Return{{"R-1", "2027-01-05"}}}, ""},
		{"three days", "active", Life{Today: "2027-01-02", Returns: []Return{{"R-1", "2027-01-05"}}}, "warning life.rma_return 3 R-1"},
		{"the last day to send it", "active", Life{Today: "2027-01-05", Returns: []Return{{"R-1", "2027-01-05"}}}, "warning life.rma_return 0 R-1"},
		{"a day late", "active", Life{Today: "2027-01-06", Returns: []Return{{"R-1", "2027-01-05"}}}, "critical life.rma_return -1 R-1"},
		{"late for a device being taken out", "decommissioning", Life{Today: "2027-01-06", Returns: []Return{{"R-1", "2027-01-05"}}}, "critical life.rma_return -1 R-1"},
	} {
		in := Input{Status: c.status, Limits: DefaultLimits, Life: c.life}
		got := ""
		for _, i := range Check(in) {
			if i.Code != WarrantyEnding && i.Code != EndOfSupport && i.Code != ReturnDue {
				continue
			}
			got = i.Level + " " + i.Code
			if i.Value != nil {
				got += " " + strconv.FormatFloat(*i.Value, 'f', -1, 64)
			}
			if i.Subject != "" {
				got += " " + i.Subject
			}
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A version that is not the wanted one is an issue of what has it, with both versions in it.
func TestFirmwareOff(t *testing.T) {
	in := Input{Status: "active", Limits: DefaultLimits, Firmware: []Off{
		{Subject: "BIOS", Have: []string{"2.9.4"}, Want: "2.14.1", Newer: true},
		{Subject: "GOODDISK 7T", Have: []string{"GDC5602Q", "GDC5702Q"}, Want: "GDC7202Q"},
		{Have: []string{"9.3(8)"}, Want: "10.2(3)F"},
	}}
	want := map[string]struct {
		detail, have, want string
		newer              bool
	}{
		"BIOS":        {"2.9.4, wanted 2.14.1 or later", "2.9.4", "2.14.1", true},
		"GOODDISK 7T": {"GDC5602Q, GDC5702Q, wanted GDC7202Q", "GDC5602Q, GDC5702Q", "GDC7202Q", false},
		"":            {"9.3(8), wanted 10.2(3)F", "9.3(8)", "10.2(3)F", false},
	}
	found := Check(in)
	if len(found) != len(want) {
		t.Fatalf("%+v", found)
	}
	for _, i := range found {
		w := want[i.Subject]
		if i.Code != Firmware || i.Level != Warning || i.Detail != w.detail {
			t.Errorf("%+v", i)
		}
		if have, wanted, newer := CutFirmware(i.Detail); have != w.have || wanted != w.want || newer != w.newer {
			t.Errorf("%q is cut into %q, %q and %v", i.Detail, have, wanted, newer)
		}
	}
	for _, status := range []string{"planned", "decommissioning"} {
		in.Status = status
		if found := Check(in); len(found) != 0 {
			t.Errorf("%s: %+v", status, found)
		}
	}
	// One that an older or a newer dcimsum wrote in another way is shown as it is.
	if have, wanted, _ := CutFirmware("2.9.4"); have != "2.9.4" || wanted != "" {
		t.Errorf("%q %q", have, wanted)
	}
}
