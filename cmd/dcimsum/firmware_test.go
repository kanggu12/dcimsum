package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The versions of the firmware, the baseline of a model and the devices off it, from the command line.
func TestFirmwareCommands(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", serverWith(t, &fakeCollector{})); code != 0 {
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
	refused := func(want string, args ...string) {
		t.Helper()
		if out, errs, code := cli(t, "", args...); code != 1 || !strings.Contains(errs, want) {
			t.Fatalf("%q: exit %d, %q, %q", args, code, out, errs)
		}
	}

	// The example wants one, of a model that nothing was read of here yet.
	if out := ok("firmware", "ex-2200"); !strings.Contains(out, "EX-2200") || !strings.Contains(out, "1.21.4+") {
		t.Errorf("%s", out)
	}
	if out := ok("firmware", "list", "--part", "disk"); strings.Contains(out, "EX-2200") {
		t.Errorf("the disks: %s", out)
	}
	// Another version, and what was said before stays.
	if out := ok("firmware", "want", "ex-2200", "1.22.0", "--part", "bmc", "--exact"); !strings.Contains(out, "1.22.0 is wanted") {
		t.Errorf("%s", out)
	}
	var list []firmwareModel
	if err := json.Unmarshal([]byte(ok("firmware", "--part", "bmc", "--json")), &list); err != nil || len(list) != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	if w := list[0].Want; w == nil || w.Firmware != "1.22.0" || w.Rule != "exact" || w.Tell || !strings.Contains(w.Note, "fans") {
		t.Errorf("%+v", w)
	}
	if out := ok("firmware", "want", "EX-2200", "1.22.0", "--part", "bmc", "--exact=false", "--tell", "--note", ""); !strings.Contains(out, "or a newer one") {
		t.Errorf("%s", out)
	}
	if out := ok("firmware", "devices", "--differ"); strings.Contains(out, "yes") {
		t.Errorf("devices that nothing was read of: %s", out)
	}
	to := filepath.Join(t.TempDir(), "firmware.csv")
	ok("firmware", "--out", to)
	if b, err := os.ReadFile(to); err != nil || !strings.Contains(string(b), "EX-2200") || !strings.Contains(string(b), "1.22.0") {
		t.Errorf("%s %v", b, err)
	}

	refused("--part", "firmware", "want", "EX-2200", "1.22.0")
	refused("name one model and the version", "firmware", "want", "EX-2200", "--part", "bmc")
	// An empty name, as a script has it whose variable was not set, is no model.
	refused("name one model", "firmware", "forget", "", "--part", "bmc")
	refused("no bmc of the model", "firmware", "forget", "EX-2201", "--part", "bmc")
	if out := ok("firmware", "forget", "EX-2200", "--part", "bmc"); !strings.Contains(out, "no baseline any more") {
		t.Errorf("%s", out)
	}
	if out := ok("firmware", "ex-2200"); strings.Contains(out, "1.22.0") {
		t.Errorf("after it was forgotten: %s", out)
	}
	if out := ok("firmware", "-h"); !strings.Contains(out, "firmware forget") {
		t.Errorf("%s", out)
	}
}
