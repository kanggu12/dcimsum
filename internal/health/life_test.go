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
