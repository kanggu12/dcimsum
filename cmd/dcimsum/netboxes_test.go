package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/importer/netboxtest"
)

// A NetBox followed from the command line: added, previewed, run, changed and no longer followed.
func TestNetBoxCommand(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	t.Setenv("NETBOX_TOKEN", "")
	base := server(t)
	nb := netboxtest.Serve(t)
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
		return out
	}
	fails := func(want string, args ...string) {
		t.Helper()
		if out, errs, code := cli(t, "", args...); code != 1 || !strings.Contains(errs, "dcimsum: ") || !strings.Contains(errs, want) {
			t.Errorf("%q: %d %.3000s %s, want %q", args, code, out, errs, want)
		}
	}

	says([]string{"0 NetBoxes"}, "netbox", "list")
	fails("--address", "netbox", "add", "Main")
	fails("NETBOX_TOKEN", "netbox", "add", "Main", "--address", nb.URL)
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte(netboxtest.Token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	add := []string{"netbox", "add", "Main", "--address", nb.URL, "--token-file", file, "--every", "never"}
	for _, wrong := range [][]string{{"--every", "8d"}, {"--every", "0h"}, {"--every", "daily"}, {"--partly", "maybe"}, {"--differences", "mine"}} {
		fails("", append(add, wrong...)...)
	}
	says([]string{"NetBox 4.7.7", "created device dmi01-akron-srv01", "refused netbox device (id 74): name: it has no name", "A preview: nothing was stored."}, append(add, "--dry-run")...)
	says([]string{"0 NetBoxes"}, "netbox", "list")
	says([]string{"Main is followed, read when someone asks (dcimsum netbox run)."}, add...)
	fails("has not been read yet", "netbox", "report", "main")
	fails("already has this name", add...)

	// With a problem and not partly, the run stores nothing and the command fails.
	says([]string{"Main was changed"}, "netbox", "set", "main", "--partly", "no")
	fails("93 things refused, so nothing was stored", "netbox", "run", "Main")
	says([]string{"Main was changed, read every 1d."}, "netbox", "set", "Main", "--partly", "yes", "--every", "24h")
	says([]string{"created device dmi01-akron-srv01"}, "netbox", "run", "MAIN")
	says([]string{"203.0.113.10"}, "devices", "dmi01-akron-srv01")

	nb.Change(t, "dcim/devices", func(list []map[string]any) []map[string]any {
		for _, d := range list {
			if d["name"] == "dmi01-akron-srv01" {
				d["serial"] = "SN-1"
			}
		}
		return slices.DeleteFunc(list, func(d map[string]any) bool { return d["name"] == "dmi01-akron-spare01" })
	})
	out := says([]string{"updated device dmi01-akron-srv01: serial", "to SN-1", "gone from NetBox since"}, "netbox", "preview", "Main")
	if strings.Contains(out, "created ") {
		t.Errorf("%s", out)
	}
	says([]string{"updated device dmi01-akron-srv01"}, "netbox", "run", "Main")
	says([]string{"Main", nb.URL, "1d", "keep", "partly", "1 updated, 93 refused, 1 gone"}, "netbox", "list")
	says([]string{"refused", "admin", "93 refused", "3 runs"}, "netbox", "runs", "Main")
	var runs []struct{ ID int64 }
	if err := json.Unmarshal([]byte(says(nil, "netbox", "runs", "Main", "--json")), &runs); err != nil || len(runs) != 3 {
		t.Fatalf("%v %v", runs, err)
	}
	fails("so nothing was stored", "netbox", "report", "Main", "--run", "1")
	var report struct {
		Report netboxReport `json:"report"`
	}
	if err := json.Unmarshal([]byte(says(nil, "netbox", "report", "Main", "--json")), &report); err != nil || report.Report.ChangesTotal != 1 || report.Report.GoneTotal != 1 {
		t.Errorf("%+v %v", report, err)
	}
	says([]string{"Boxes was changed"}, "netbox", "set", "Main", "--name", "Boxes", "--differences", "netbox")
	says([]string{"A preview"}, "netbox", "set", "Boxes", "--differences", "add", "--dry-run")
	fails("token", "netbox", "set", "Boxes", "--address", "http://netbox.example.net")

	// A NetBox that refuses the token.
	nb.Auth = "Bearer other"
	fails("could not be read: auth", "netbox", "run", "Boxes")
	says([]string{"failed", "auth"}, "netbox", "list")

	fails("nobody answered", "netbox", "remove", "Boxes")
	if out, errs, code := cli(t, "y\n", "netbox", "remove", "Boxes"); code != 0 || out != "Boxes is not followed any more.\n" {
		t.Errorf("%d %s %s", code, out, errs)
	}
	says([]string{"203.0.113.10"}, "devices", "dmi01-akron-srv01")
	fails("is followed", "netbox", "run", "Boxes")
	for _, args := range [][]string{{}, {"nothing"}, {"run"}, {"run", "a", "b"}, {"add"}} {
		fails("", append([]string{"netbox"}, args...)...)
	}
	if out, _, code := cli(t, "", "netbox", "-h"); code != 0 || out != netboxUsage {
		t.Errorf("the usage: %d %s", code, out)
	}
}
