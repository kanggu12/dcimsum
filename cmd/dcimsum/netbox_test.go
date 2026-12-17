package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/importer/netboxtest"
)

// import-netbox has the server read a NetBox: with problems it stores nothing and says so in its
// exit status, with --skip-problems the rest goes in beside the example's devices.
func TestImportNetBoxCommand(t *testing.T) {
	// The saved sign-in goes in a folder of this test, not the user's.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	t.Setenv("NETBOX_TOKEN", "")
	url := server(t)
	nb := netboxtest.Serve(t)
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", url); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}

	if _, errs, code := cli(t, "", "import-netbox", nb.URL); code != 1 || !strings.Contains(errs, "NETBOX_TOKEN") {
		t.Fatalf("%d %s", code, errs)
	}
	if _, errs, code := cli(t, "", "import-netbox", "--token", netboxtest.Token); code != 1 || !strings.Contains(errs, "give the NetBox's address") {
		t.Fatalf("%d %s", code, errs)
	}
	// The demo NetBox has devices with no name: every problem is printed, nothing is stored.
	out, errs, code := cli(t, "", "import-netbox", nb.URL, "--token", netboxtest.Token)
	if code != 1 || !strings.Contains(out, "netbox device (id 74): name: it has no name") || !strings.Contains(errs, "93 problems; nothing was stored") ||
		!strings.Contains(errs, "NetBox 4.7.7: 24 sites") || !strings.Contains(out, "note device dmi01-akron-shelf01 (id 108)") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	// The token from the environment, the address after the flags.
	t.Setenv("NETBOX_TOKEN", netboxtest.Token)
	out, errs, code = cli(t, "", "import-netbox", "--skip-problems", "--dry-run", nb.URL)
	if code != 0 || !strings.Contains(out, "A dry run") || !strings.Contains(out, "left out cable (id 1): side A is circuit termination") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	out, errs, code = cli(t, "", "import-netbox", nb.URL, "--skip-problems")
	if code != 0 || !strings.Contains(out, "Stored.") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	out, errs, code = cli(t, "", "devices", "dmi01-akron-srv01")
	if code != 0 || !strings.Contains(out, "203.0.113.10") || !strings.Contains(out, "Comms closet") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	// A token NetBox refuses is the server's answer, on the token.
	t.Setenv("NETBOX_TOKEN", "nbt_wrong.wrongwrongwrong")
	if _, errs, code := cli(t, "", "import-netbox", nb.URL); code != 1 || !strings.Contains(errs, "refused the token") {
		t.Fatalf("%d %s", code, errs)
	}
}
