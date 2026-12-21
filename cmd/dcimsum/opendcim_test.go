package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/importer/opendcimtest"
)

// An openDCIM from the command line: stored, tried, previewed, taken in, changed and forgotten.
func TestOpenDCIMCommand(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	t.Setenv("OPENDCIM_SECRET", "")
	base := server(t)
	o := opendcimtest.Serve(t, opendcimtest.Basic)
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", base); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	says := func(want []string, args ...string) string {
		t.Helper()
		out, errs, code := cli(t, "", args...)
		if code != 0 {
			t.Fatalf("%q: %d %s %s", args, code, out, errs)
		}
		for _, w := range want {
			if !strings.Contains(out+errs, w) {
				t.Errorf("%q does not say %q:\n%.3000s%s", args, w, out, errs)
			}
		}
		return out + errs
	}
	fails := func(want string, args ...string) {
		t.Helper()
		if out, errs, code := cli(t, "", args...); code != 1 || !strings.Contains(errs, "dcimsum: ") || !strings.Contains(errs, want) {
			t.Errorf("%q: %d %.3000s %s, want %q", args, code, out, errs, want)
		}
	}

	says([]string{"0 openDCIMs"}, "opendcim", "list")
	fails("--address", "opendcim", "add", "North")
	fails("OPENDCIM_SECRET", "opendcim", "add", "North", "--address", o.URL, "--user", opendcimtest.User)
	file := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(file, []byte(opendcimtest.Password+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	add := []string{"opendcim", "add", "North", "--address", o.URL, "--user", opendcimtest.User, "--secret-file", file}
	fails("", append(add, "--insecure", "maybe")...)
	fails("", append(add, "--weights", "stone")...)
	says([]string{"North is stored"}, add...)
	fails("already has this name", add...)
	out := says([]string{"North", "basic", "reader", "yes", "lb"}, "opendcim", "list")
	if strings.Contains(out, opendcimtest.Password) {
		t.Fatalf("the password is shown: %s", out)
	}
	says([]string{"Signed in to North as reader: 2 data centers."}, "opendcim", "try", "north")

	// The second device of a label stops the import, and is left out when asked.
	fails("1 problems; nothing was stored", "opendcim", "preview", "North")
	says([]string{"openDCIM North: 2 data centers, 2 zones, 6 cabinets, 19 devices, 7 connections, 10 power connections",
		"left out device NRTH-R660-01 (id 14)", "note cabinet A03 (id 3)", "A dry run: nothing was stored."}, "opendcim", "preview", "North", "--skip-problems")
	says([]string{"device"}, "opendcim", "import", "North", "--skip-problems")
	says([]string{"NRTH-SW01", "A01"}, "devices", "NRTH-SW01")
	says([]string{`"applied": true`}, "opendcim", "import", "North", "--skip-problems", "--update", "--json")

	// Another user needs the password again; a wrong one is said to be wrong.
	fails("has to be given again", "opendcim", "set", "North", "--user", "dcim")
	wrong := filepath.Join(t.TempDir(), "wrong")
	if err := os.WriteFile(wrong, []byte("not it"), 0o600); err != nil {
		t.Fatal(err)
	}
	says([]string{"North was changed"}, "opendcim", "set", "North", "--secret-file", wrong, "--weights", "kg")
	fails("refused the user name and password", "opendcim", "try", "North")
	fails("no openDCIM \"South\" is stored", "opendcim", "try", "South")
	says([]string{"North is forgotten."}, "opendcim", "remove", "North", "--yes")
	says([]string{"0 openDCIMs"}, "opendcim", "list")
}
