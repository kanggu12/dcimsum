package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Parts that go back to their maker and devices that leave, from the command line, on the example.
func TestLeavingCommands(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", serverOf(t, &fakeCollector{}, true)); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	ok := func(args ...string) string {
		t.Helper()
		out, errs, code := cli(t, "", args...)
		if code != 0 {
			t.Fatalf("%q: exit %d: %s", args, code, errs)
		}
		return out
	}
	has := func(out string, words ...string) {
		t.Helper()
		for _, w := range words {
			if !strings.Contains(out, w) {
				t.Errorf("no %q in\n%s", w, out)
			}
		}
	}

	var parts []struct{ Kind, Serial, Model string }
	if err := json.Unmarshal([]byte(ok("rma", "parts", "st01", "--json")), &parts); err != nil || len(parts) == 0 {
		t.Fatalf("%v, %d parts", err, len(parts))
	}
	var disk, disk2 string
	for _, p := range parts {
		if p.Kind == "disk" && p.Serial != "" {
			disk, disk2 = p.Serial, disk
		}
	}
	has(ok("rma", "parts", "st01"), "PART NUMBER", disk)
	ok("spares", "add", "SSD for returns", "--room", "Hall A", "--quantity", "2")
	made := ok("rma", "add", "st01", "--vendor", "Example Storage", "--serial", strings.ToLower(disk), "--fault", "Predicted to fail", "--spare", "SSD for returns", "--ship-to", "1 Example Street\nExample City", "--contact", "Kim", "--evidence", "media error on sector 7")
	has(made, "Example Storage #", "st01 disk", disk)
	id := regexp.MustCompile(`#\d+`).FindString(made)
	has(ok("spares", "SSD for returns"), " 1 ")
	has(ok("rma", "step", id, "requested", "--case", "SR-12"), "SR-12: requested. Next: approved.")
	has(ok("rma", "step", "sr-12", "approved", "--number", "R-12", "--due", "2020-01-31", "--note", "Agreed"), "Next: received.")
	has(ok("rma", "--late"), "R-12", "2020-01-31 (late)")
	has(ok("rma", "sheet", "R-12"), "Example Storage", "SR-12", "advance replacement", disk, "Predicted to fail", "media error on sector 7", "1 Example Street\n                 Example City", "Stands at", "Warranty until")
	sheet := filepath.Join(t.TempDir(), "r12.csv")
	ok("rma", "sheet", "R-12", "--out", sheet)
	if b, err := os.ReadFile(sheet); err != nil || !strings.Contains(string(b), "media error on sector 7") || !strings.Contains(string(b), "ship_to") {
		t.Errorf("the statement as a file: %v\n%s", err, b)
	}
	has(ok("rma", "step", "R-12", "received", "--new-serial", "NEW-1", "--put-spares"), "Next: sent.")
	ok("rma", "note", "R-12", "Packed", "it")
	has(ok("rma", "show", "R-12"), "NEW-1", "Packed it", "Agreed", "Sent", "next")
	has(ok("rma", "step", "R-12", "sent", "--tracking", "T-1"), "Next: closed.")
	has(ok("rma", "step", "R-12", "closed", "--outcome", "replaced"), "closed.")
	if out := ok("rma", "--open", "R-12"); strings.Contains(out, "R-12") {
		t.Errorf("a closed one among the open: %s", out)
	}
	wantError(t, []string{"rma", "--open", "--closed"}, "one of them")
	wantError(t, []string{"rma", "show", "R-13"}, "R-13")
	wantError(t, []string{"rma", "step", "R-12", "eaten"}, "step")
	ok("rma", "delete", "R-12")

	has(ok("disposals", "add", "st01", "st02", "--way", "sold", "--on", "2027-05-31", "--to", "Example Recycling"), "st01 is to leave", "st02")
	wantError(t, []string{"disposals", "add", "st01"}, "to leave already")
	has(ok("disposals", "--open", "st01"), "2027-05-31", "0/", "sold")
	if disk2 != "" {
		has(ok("disposals", "erase", "st01", "--how", "removed", "--disk", disk2), "1 disk of st01: removed.")
	}
	has(ok("disposals", "erase", "ST01", "--how", "crypto", "--by", "Kim", "--on", "2026-12-30", "--certificate", "C-7"), "st01: crypto.")
	wantError(t, []string{"disposals", "erase", "st01", "--how", "wiped", "--disk", "nope"}, "nope")
	has(ok("disposals", "show", "st01"), "Example Recycling", "crypto", "C-7", disk)
	// Nobody answers: nothing is done.
	wantError(t, []string{"disposals", "finish", "st01"}, "nothing was done")
	has(ok("devices", "st01"), "st01")
	has(ok("disposals", "finish", "st01", "--document", "D-1", "--yes"), "st01 left on")
	if out := ok("devices", "st01"); strings.Contains(out, "st01") {
		t.Errorf("the device is still there: %s", out)
	}
	has(ok("disposals", "--done", disk), "st01")
	has(ok("disposals", "--from", "2020-01-01", disk), "st01")
	if out := ok("disposals", "--to", "2020-01-01", disk); strings.Contains(out, "st01") {
		t.Errorf("it left years ago: %s", out)
	}
	wantError(t, []string{"disposals", "--disks"}, "--out")
	ok("disposals", "--done", "--disks", "--out", sheet, disk)
	if b, err := os.ReadFile(sheet); err != nil || !strings.Contains(string(b), "C-7") {
		t.Errorf("the disks as a file: %v\n%s", err, b)
	}
	ok("disposals", "finish", "st02", "--keep")
	has(ok("devices", "st02"), "st02")
	ok("disposals", "delete", "st02")
}
