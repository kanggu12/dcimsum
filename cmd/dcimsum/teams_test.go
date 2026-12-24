package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The teams of the example, from the command line: looked at, changed, given racks and devices, and taken away.
func TestTeamsCommands(t *testing.T) {
	signedIn(t)
	ok := func(args ...string) string {
		t.Helper()
		out, errs, code := cli(t, "", args...)
		if code != 0 {
			t.Fatalf("%q: exit %d: %s", args, code, errs)
		}
		return out
	}
	has := func(out string, wants ...string) {
		t.Helper()
		for _, w := range wants {
			if !strings.Contains(out, w) {
				t.Errorf("no %q in:\n%s", w, out)
			}
		}
	}
	has(ok("teams"), "Platform", "AI research", "NET", "UNITS TAKEN")
	has(ok("teams", "show", "ai research"), "The GPU racks", "2 of its own with 84 units")
	has(ok("devices", "--team", "AI research"), "gpu01", "cn-new1")
	if out := ok("devices", "--team", "AI research"); strings.Contains(out, "leaf-a07") {
		t.Errorf("a device in its rack that is of another team: %s", out)
	}
	has(ok("racks", "--team", "none"), "B01")
	has(ok("racks", "--team", "network"), "N01", "TEAM")
	has(ok("rack", "A07"), "Team: AI research")
	wantError(t, []string{"devices", "--team", "Nobody"}, `there is no team "Nobody"`)

	has(ok("teams", "add", "Storage", "--mark", "STO"), "Storage is added")
	has(ok("teams", "give", "storage", "--rack", "B0*", "--room", "Hall A", "--device", "spine1"), "8 racks and 1 device are of Storage now")
	has(ok("racks", "--team", "storage"), "B01", "B08")
	has(ok("teams", "set", "storage", "--name", "Disks", "--member", "admin", "--place", "Hall B=operator", "--place", "Example campus"), "Disks is changed")
	has(ok("teams", "show", "disks"), "admin (admin)", "Example campus/Hall B (operator)", "Example campus (viewer)", "STO")
	has(ok("teams", "set", "disks", "--drop-place", "hall b", "--drop-member", "admin", "--mark", ""), "changed")
	if out := ok("teams", "show", "disks"); strings.Contains(out, "Hall B") || strings.Contains(out, "admin") || strings.Contains(out, "STO") {
		t.Errorf("after they were taken away: %s", out)
	}
	has(ok("set", "gpu01", "--team", "disks"), "Changed 1 device")
	has(ok("devices", "--team", "disks"), "gpu01", "st01", "spine1")
	ok("set", "gpu01", "--team", "none")
	has(ok("teams", "give", "none", "--rack", "B01", "--rack", "B02"), "2 racks and 0 devices are of no team now")
	for want, args := range map[string][]string{
		"name what to give it":   {"teams", "give", "disks"},
		`there is no rack "Z9"`:  {"teams", "give", "disks", "--rack", "Z9"},
		"say what to change":     {"teams", "set", "disks"},
		`there is no user "who"`: {"teams", "set", "disks", "--member", "who"},
		"viewer or operator":     {"teams", "set", "disks", "--place", "Hall B=admin"},
		"is given no place":      {"teams", "set", "disks", "--drop-place", "Hall B"},
		"teams takes list, show": {"teams", "lits"},
	} {
		wantError(t, args, want)
	}

	// What they drew in a month, as a table and as a spreadsheet.
	has(ok("teams", "usage"), "TEAM", "KWH", "Platform")
	file := filepath.Join(t.TempDir(), "use.csv")
	ok("teams", "usage", "--month", "2026-01", "--out", file)
	if b, err := os.ReadFile(file); err != nil || !strings.Contains(string(b), "Platform") {
		t.Errorf("%s %v", b, err)
	}
	has(ok("teams", "delete", "disks"), "Disks is deleted")
	if out := ok("racks", "--team", "none"); !strings.Contains(out, "B08") {
		t.Errorf("a rack went with its team: %s", out)
	}
}
