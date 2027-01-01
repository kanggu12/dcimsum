package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// How dependable the example's machines were, from the command line: as a table, as a file and of one room; and a target
// that is given and taken away.
func TestReliabilityCommands(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", serverOf(t, nil, true)); code != 0 {
		t.Fatalf("sign in: %d %s", code, errs)
	}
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
	has(ok("reliability"), "AVAILABILITY", "MTTR", "MTBF", "everything", "Example campus/Hall A", "team Platform", "The longest outages:")
	has(ok("reliability", "target", "hall b", "99.99%"), "The target of Example campus/Hall B is 99.99% now.")
	has(ok("reliability", "target", "Network", "99.5"), "The target of Network is 99.5% now.")
	has(ok("reliability", "targets"), "room", "Hall B", "99.99%", "team", "Network")
	out := ok("reliability", "--days", "90", "--room", "Hall B", "--level", "all")
	has(out, "Hall B", "99.99%")
	if strings.Contains(out, "Hall A") {
		t.Errorf("%s", out)
	}
	has(ok("reliability", "--days", "90", "--csv"), "kind,site,name,devices,availability,target", "room,Example campus,Hall A,")
	has(ok("reliability", "--days", "90", "--csv", "--sheet", "outages"), "device,room,rack,issue,from,to", "leaf-a04")
	has(ok("reliability", "--team", "Platform", "--json"), `"availability":`, `"rules": {`)
	file := filepath.Join(t.TempDir(), "devices.xlsx")
	ok("reliability", "--days", "90", "--sheet", "devices", "--out", file)
	if b, err := os.ReadFile(file); err != nil || !strings.HasPrefix(string(b), "PK") {
		t.Errorf("%.20q %v", b, err)
	}
	has(ok("reliability", "target", "Hall B", "none"), "has no target of its own now")
	ok("reliability", "target", "Network", "none")

	for want, args := range map[string][]string{
		"name a place and its target":  {"reliability", "target", "Hall B"},
		"is not a share under 100":     {"reliability", "target", "Hall B", "100"},
		"no site, room or team":        {"reliability", "target", "Hall Q", "99"},
		"give --month or --days":       {"reliability", "--month", "2026-01", "--days", "3"},
		"give one of --site":           {"reliability", "--site", "Example campus", "--room", "Hall B"},
		"takes targets or target":      {"reliability", "goals"},
		"give --json, or --csv":        {"reliability", "--json", "--csv"},
		"That month has not begun":     {"reliability", "--month", "2199-01"},
		"Give the last of the months":  {"reliability", "--months", "3"},
		"expected value to be one of ": {"reliability", "--level", "warning"},
	} {
		if _, errs, code := cli(t, "", args...); code == 0 || !strings.Contains(errs, want) {
			t.Errorf("%q: exit %d, no %q in %s", args, code, want, errs)
		}
	}
}
