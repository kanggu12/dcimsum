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
		{"restore", "x.db", "now", "--data", data},
		{"admin", "forget-secrets", "now", "--data", data},
		{"admin", "reset-password", "admin", "now", "--data", data},
	} {
		if out, errs, code := cli(t, "", args...); code != 1 || !strings.Contains(errs, `"now"`) {
			t.Errorf("%q: %d %s %s", args, code, out, errs)
		}
	}
}

// Each command's -h is its help, with the words it takes as well as its flags, and the
// commands that take nothing refuse a word after them instead of passing over it.
func TestEveryCommandsHelp(t *testing.T) {
	// The words each command's help starts with; serve's comes from the config package.
	for _, c := range []struct {
		args []string
		line string
	}{
		{[]string{"serve", "-h"}, "Usage: dcimsum serve [flags]"},
		{[]string{"backup", "-h"}, "Usage: dcimsum backup [flags]"},
		{[]string{"restore", "-h"}, "Usage: dcimsum restore FILE [flags]"},
		{[]string{"admin", "reset-password", "-h"}, "Usage: dcimsum admin reset-password USER [flags]"},
		{[]string{"admin", "forget-secrets", "-h"}, "Usage: dcimsum admin forget-secrets [flags]"},
		{[]string{"service", "install", "-h"}, "Usage: dcimsum service install [flags]"},
		{[]string{"service", "remove", "-h"}, "Usage: dcimsum service remove [flags]"},
		{[]string{"setup", "-h"}, "Usage: dcimsum setup [flags]"},
		{[]string{"login", "-h"}, "Usage: dcimsum login URL [flags]"},
		{[]string{"logout", "-h"}, "Usage: dcimsum logout [flags]"},
		{[]string{"devices", "-h"}, "Usage: dcimsum devices [TEXT] [flags]"},
		{[]string{"discover", "-h"}, "Usage: dcimsum discover ADDRESSES... | --networks | --last [flags]"},
		{[]string{"rooms", "-h"}, "Usage: dcimsum rooms [flags]"},
		{[]string{"set-room", "-h"}, "Usage: dcimsum set-room ROOM [flags]"},
		{[]string{"room-picture", "-h"}, "Usage: dcimsum room-picture ROOM [FILE] [flags]"},
		{[]string{"plan", "-h"}, "Usage: dcimsum plan ROOM [flags]"},
		{[]string{"set-racks", "-h"}, "Usage: dcimsum set-racks NAME... [flags]"},
		{[]string{"photos", "-h"}, "Usage: dcimsum photos [TEXT] [flags]"},
		{[]string{"add-photos", "-h"}, "Usage: dcimsum add-photos FILE... --rack NAME | --device NAME [flags]"},
		{[]string{"set-photo", "-h"}, "Usage: dcimsum set-photo ID --caption TEXT | --delete [flags]"},
		{[]string{"add-pictures", "-h"}, "Usage: dcimsum add-pictures FILE... [flags]"},
		{[]string{"cables", "-h"}, "Usage: dcimsum cables [TEXT] [flags]"},
		{[]string{"cable-map", "-h"}, "Usage: dcimsum cable-map --room ROOM | --device NAME [flags]"},
		{[]string{"collect", "-h"}, "Usage: dcimsum collect NAME... | --rack R | --all [flags]"},
		{[]string{"racks", "-h"}, "Usage: dcimsum racks [TEXT] [flags]"},
		{[]string{"rack", "-h"}, "Usage: dcimsum rack NAME [flags]"},
		{[]string{"wall", "-h"}, "Usage: dcimsum wall [flags]"},
		{[]string{"rack-metrics", "-h"}, "Usage: dcimsum rack-metrics [RACK] [flags]"},
		{[]string{"add", "-h"}, "Usage: dcimsum add NAME [flags]"},
		{[]string{"move", "-h"}, "Usage: dcimsum move NAME... --rack R | --out [flags]"},
		{[]string{"add-racks", "-h"}, "Usage: dcimsum add-racks NAME --room R [flags]"},
		{[]string{"delete", "-h"}, "Usage: dcimsum delete NAME... [flags]"},
		{[]string{"set", "-h"}, "Usage: dcimsum set NAME... | --rack R [flags]"},
		{[]string{"copy-rack", "-h"}, "Usage: dcimsum copy-rack NAME NEW [flags]"},
		{[]string{"pdu", "-h"}, "Usage: dcimsum pdu NAME [flags]"},
		{[]string{"power-chain", "-h"}, "Usage: dcimsum power-chain show [flags]"},
		{[]string{"power-chain", "fail", "-h"}, "Usage: dcimsum power-chain fail source|panel|circuit|pdu NAME [flags]"},
		{[]string{"power-chain", "add", "-h"}, "Usage: dcimsum power-chain add source|panel|circuit NAME [flags]"},
		{[]string{"power-chain", "plug", "-h"}, "Usage: dcimsum power-chain plug PDU CIRCUIT | PDU --out [flags]"},
		{[]string{"ports", "-h"}, "Usage: dcimsum ports NAME [PORT] [flags]"},
		{[]string{"links", "-h"}, "Usage: dcimsum links [TEXT] [flags]"},
		{[]string{"macs", "-h"}, "Usage: dcimsum macs NAME [TEXT] [flags]"},
		{[]string{"networks", "-h"}, "Usage: dcimsum networks [flags]"},
		{[]string{"addresses", "-h"}, "Usage: dcimsum addresses NETWORK [TEXT] [flags]"},
		{[]string{"device", "-h"}, "Usage: dcimsum device NAME [flags]"},
		{[]string{"drift", "-h"}, "Usage: dcimsum drift [flags]"},
		{[]string{"audit", "-h"}, "Usage: dcimsum audit [TEXT] [flags]"},
		{[]string{"credentials", "-h"}, "Usage: dcimsum credentials [flags]"},
		{[]string{"rules", "-h"}, "Usage: dcimsum rules [RULE] [flags]"},
		{[]string{"export", "-h"}, "Usage: dcimsum export [flags]"},
		{[]string{"import", "-h"}, "Usage: dcimsum import FILE [flags]"},
		{[]string{"import-netbox", "-h"}, "Usage: dcimsum import-netbox URL [flags]"},
		{[]string{"remove-example", "-h"}, "Usage: dcimsum remove-example [flags]"},
		{[]string{"version", "-h"}, "Usage: dcimsum version"},
		{[]string{"openapi", "--help"}, "Usage: dcimsum openapi"},
		{[]string{"licenses", "-h"}, "Usage: dcimsum licenses"},
	} {
		var out, errOut strings.Builder
		code := run(c.args, strings.NewReader(""), &out, &errOut)
		// Help is not a mistake: it ends well, and says no "dcimsum:" error.
		if code != 0 || strings.Contains(errOut.String(), "dcimsum:") {
			t.Errorf("%q: exit %d, %q", c.args, code, errOut.String())
		}
		if !strings.HasPrefix(errOut.String(), c.line+"\n") {
			t.Errorf("%q: the help starts %q, not %q", c.args, firstLine(errOut.String()), c.line)
		}
	}
	// admin on its own has no flags: its help is the admin part of the usage, as "dcimsum -h"
	// writes the usage, on standard output.
	for _, h := range []string{"-h", "--help", "help"} {
		var out, errOut strings.Builder
		if code := run([]string{"admin", h}, strings.NewReader(""), &out, &errOut); code != 0 || errOut.Len() > 0 {
			t.Errorf("admin %s: exit %d, %q", h, code, errOut.String())
		}
		if !strings.Contains(out.String(), "dcimsum admin reset-password USER") || !strings.Contains(out.String(), "dcimsum admin forget-secrets") {
			t.Errorf("admin %s wrote %q", h, out.String())
		}
	}
	// A word after version, openapi or licenses was passed over, and the command did something else
	// than was asked; now it is refused, and nothing is printed on standard output.
	for _, cmd := range []string{"version", "openapi", "licenses"} {
		var out, errOut strings.Builder
		code := run([]string{cmd, "--json"}, strings.NewReader(""), &out, &errOut)
		if code == 0 || out.Len() > 0 || !strings.Contains(errOut.String(), `"--json" is one more word`) {
			t.Errorf("%s --json: exit %d, out %d bytes, %q", cmd, code, out.Len(), errOut.String())
		}
	}
}

// firstLine is the line a text starts with, for a message.
func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}
