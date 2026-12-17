package main

import (
	"encoding/json"
	"flag"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// parseFlags reads flags before, between and after the other arguments, as flag reads them
// otherwise: a value after its flag whatever it looks like, everything after "--" as an argument.
func TestParseFlags(t *testing.T) {
	for _, c := range []struct {
		args   []string
		rest   []string
		status string
		json   bool
		days   int
		err    string
	}{
		{args: []string{"cn", "--status", "planned", "--json"}, rest: []string{"cn"}, status: "planned", json: true},
		{args: []string{"--status=planned", "cn", "-json", "a b"}, rest: []string{"cn", "a b"}, status: "planned", json: true},
		{args: []string{"cn", "--json=false", "--days", "3"}, rest: []string{"cn"}, days: 3},
		// After "--", flags are words; a "--" that is a flag's value is that value.
		{args: []string{"cn", "--", "--json"}, rest: []string{"cn", "--json"}},
		{args: []string{"--status", "--", "x", "--days", "2"}, rest: []string{"x"}, status: "--", days: 2},
		// A value that looks like a flag is still the value.
		{args: []string{"--status", "-json", "x"}, rest: []string{"x"}, status: "-json"},
		// "-" is an argument, as with flag.
		{args: []string{"-", "--json"}, rest: []string{"-"}, json: true},
		{args: []string{"x", "--nope"}, err: "not defined: -nope"},
		{args: []string{"x", "--status"}, err: "needs an argument: -status"},
		{args: []string{"--days", "many"}, err: "invalid value"},
	} {
		fs := flag.NewFlagSet("test", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		status := fs.String("status", "", "")
		asJSON := fs.Bool("json", false, "")
		days := fs.Int("days", 0, "")
		rest, err := parseFlags(fs, c.args)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%q: error %v, want %q", c.args, err, c.err)
			}
			continue
		}
		if err != nil || !slices.Equal(rest, c.rest) || *status != c.status || *asJSON != c.json || *days != c.days {
			t.Errorf("%q: rest %q status %q json %v days %d, %v; want %q %q %v %d", c.args, rest, *status, *asJSON, *days, err,
				c.rest, c.status, c.json, c.days)
		}
	}
}

// Every command as the usage writes it, with its flags after the names, does what it does with
// the flags first. Go's flag package stops at the first name: the flags after it were taken as
// names or dropped, and "dcimsum devices cn --status planned" listed 0 devices with no error.
func TestFlagsAfterNames(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	col := &fakeCollector{}
	url := serverWith(t, col)

	// dcimsum login URL [--user NAME] [--days N]
	out, errs, code := cli(t, "correct horse battery\n", "login", url, "--user", "admin", "--days", "1")
	if code != 0 || !strings.Contains(out, "Signed in as admin (admin)") {
		t.Fatalf("login URL --user NAME: %d %s %s", code, out, errs)
	}

	// dcimsum devices [TEXT] [--status S] [--json]: the example's four planned cn-new devices,
	// with the flags first and as the usage writes them.
	names := func(args ...string) []string {
		t.Helper()
		out, errs, code := cli(t, "", args...)
		var list []device
		if code != 0 || json.Unmarshal([]byte(out), &list) != nil {
			t.Fatalf("%q: %d %.300s %s", args, code, out, errs)
		}
		var n []string
		for _, d := range list {
			n = append(n, d.Name)
		}
		return n
	}
	first := names("devices", "--status", "planned", "--json", "cn")
	after := names("devices", "cn", "--status", "planned", "--json")
	if len(first) != 4 || !slices.Equal(first, after) {
		t.Fatalf("devices cn --status planned --json: %q, with the flags first %q", after, first)
	}

	// dcimsum collect NAME... [--only ssh|bmc]
	out, errs, code = cli(t, "", "collect", "cn001", "cn002", "--only", "ssh")
	ids, sources := col.asked()
	if code != 0 || len(ids) != 2 || !slices.Equal(sources, []string{"ssh"}) {
		t.Fatalf("collect NAME NAME --only ssh: %d %s %s; asked for %v %v", code, out, errs, ids, sources)
	}

	// dcimsum export [--out FILE], then dcimsum import FILE [--update] [--dry-run]
	file := filepath.Join(t.TempDir(), "inventory.json")
	if _, errs, code := cli(t, "", "export", "--out", file); code != 0 {
		t.Fatalf("export --out FILE: %d %s", code, errs)
	}
	out, errs, code = cli(t, "", "import", file, "--update", "--dry-run")
	if code != 0 || !strings.Contains(out, "A dry run") {
		t.Fatalf("import FILE --update --dry-run: %d %s %s", code, out, errs)
	}
	// A sheet with its flags after the file.
	sheet := filepath.Join(t.TempDir(), "new.csv")
	if err := os.WriteFile(sheet, []byte("Hostname,Cabinet,U\nnew01,Z1,1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errs, code = cli(t, "", "import", sheet, "--map", "name=Hostname", "--map", "rack=Cabinet", "--create-missing", "--room", "Hall A", "--dry-run")
	if code != 0 || !strings.Contains(out, "A dry run") {
		t.Fatalf("import SHEET --map ... --dry-run: %d %s %s", code, out, errs)
	}

	// A word a command does not take is refused, not passed over with the flags after it. Before,
	// "remove-example all --dry-run" deleted the example: --dry-run was never read.
	for _, args := range [][]string{
		{"remove-example", "all", "--dry-run"},
		{"export", "all", "--out", file},
		{"logout", "now"},
	} {
		if out, errs, code := cli(t, "", args...); code != 1 || !strings.Contains(errs, `"`+args[1]+`"`) {
			t.Errorf("%q: %d %s %s", args, code, out, errs)
		}
	}
	if out, errs, code := cli(t, "", "remove-example", "--dry-run"); code != 0 || !strings.Contains(out, "device") {
		t.Fatalf("the example is not all there: %d %s %s", code, out, errs)
	}
	// Still signed in: "logout now" did nothing.
	if _, errs, code := cli(t, "", "devices", "cn001"); code != 0 {
		t.Fatalf("signed out by a refused command: %d %s", code, errs)
	}

	// The commands on a data folder: a word they do not take is refused too, not read as the end
	// of the flags with the default folder used instead of the one given.
	data := t.TempDir()
	for _, args := range [][]string{
		{"backup", "now", "--data", data},
		{"admin", "forget-secrets", "now", "--data", data},
		{"admin", "reset-password", "admin", "now", "--data", data},
	} {
		if out, errs, code := cli(t, "", args...); code != 1 || !strings.Contains(errs, `"now"`) {
			t.Errorf("%q: %d %s %s", args, code, out, errs)
		}
	}
}
