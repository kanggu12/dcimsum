package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A place is found from the command line, reserved in the same command, and filled a week later with one more; the
// reservation is over then.
func TestSpaceAndReserve(t *testing.T) {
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

	out := ok("space", "--count", "8", "--height", "2", "--watts", "800", "--weight", "25", "--room", "Hall A")
	if !strings.Contains(out, "UNITS LEFT") || !strings.Contains(out, "ONE SIDE FAILS") || strings.Contains(out, "N01") {
		t.Errorf("%s", out)
	}
	// The example's own reservations take B04 to U16: those come over them.
	if !strings.Contains(out, "17-32") {
		t.Errorf("the units of B04 that are reserved: %s", out)
	}
	if out := ok("space", "--count", "30", "--height", "2", "--why"); !strings.Contains(out, "No rack takes them all.") || !strings.Contains(out, "WHY NOT ALL") || !strings.Contains(out, "60 units") {
		t.Errorf("%s", out)
	}
	if out := ok("space", "--count", "30", "--height", "2", "--spread", "--room", "Hall A"); strings.Contains(out, "No place for") || strings.Count(out, "Hall A") < 2 {
		t.Errorf("%s", out)
	}
	var found struct {
		Racks []struct {
			Name string `json:"rack_name"`
		} `json:"racks"`
		Wish struct {
			HeightU int `json:"height_u"`
		} `json:"wish"`
	}
	if json.Unmarshal([]byte(ok("space", "--model", "EX-4400G", "--json")), &found) != nil || found.Wish.HeightU != 4 || len(found.Racks) == 0 {
		t.Errorf("%+v", found)
	}
	refused("give --reserve", "space", "--first", "x01")
	refused("there is no place for all of them", "space", "--count", "30", "--height", "2", "--reserve", "Too many")

	// Reserved with the search, in one command.
	out = ok("space", "--count", "4", "--height", "2", "--watts", "500", "--room", "Hall B", "--reserve", "Mail servers", "--first", "mail01", "--until", "2031-01-31", "--for", "Office IT")
	if !strings.Contains(out, "Mail servers") || !strings.Contains(out, "Office IT") || !strings.Contains(out, "2031-01-31") || !strings.Contains(out, "2.0") {
		t.Errorf("%s", out)
	}
	if out := ok("reserve", "mail"); !strings.Contains(out, "Mail servers") || strings.Contains(out, "Render farm") {
		t.Errorf("%s", out)
	}
	if out := ok("reserve", "list", "--over"); !strings.Contains(out, "Backup storage") || !strings.Contains(out, "(over)") || strings.Contains(out, "Mail") {
		t.Errorf("%s", out)
	}
	if out := ok("racks", "B04"); !strings.Contains(out, "RESERVED") || !strings.Contains(out, "16") {
		t.Errorf("%s", out)
	}
	if out := ok("rack", "B04"); !strings.Contains(out, "Reserved: U1-16 for Render farm by Media team until ") {
		t.Errorf("%s", out)
	}
	// One comes first, the others later: the reservation gets smaller, and ends.
	if out := ok("reserve", "fill", "Mail servers", "--count", "1", "--status", "planned"); !strings.Contains(out, "Added 1 device") || !strings.Contains(out, "3 more are to come") {
		t.Errorf("%s", out)
	}
	if out := ok("reserve", "fill", "Mail servers", "--status", "planned"); !strings.Contains(out, "Added 3 devices") {
		t.Errorf("%s", out)
	}
	if out := ok("devices", "mail0"); strings.Count(out, "mail0") != 4 {
		t.Errorf("%s", out)
	}
	refused("nothing is reserved for", "reserve", "end", "Mail servers")

	// By hand: units given, moved, with another number of devices, and let go.
	ok("reserve", "add", "Tape library", "--rack", "B08", "--u", "10", "--units", "6", "--watts", "300")
	refused("reserved", "reserve", "add", "Other", "--rack", "B08", "--u", "12")
	if out := ok("reserve", "set", "tape library", "--rack", "B07", "--u", "1", "--until", "2031-03-31", "--note", "On the ship"); !strings.Contains(out, "B07") || !strings.Contains(out, "1-6") || !strings.Contains(out, "0.3") {
		t.Errorf("%s", out)
	}
	if out := ok("reserve", "set", "Render farm", "--count", "4"); !strings.Contains(out, "1-8") || !strings.Contains(out, "2.2") {
		t.Errorf("half as many: %s", out)
	}
	ok("reserve", "set", "Tape library", "--until", "none")
	file := filepath.Join(t.TempDir(), "held.json")
	ok("reserve", "export", "--out", file)
	if b, err := os.ReadFile(file); err != nil || !strings.Contains(string(b), `"rack_reservations"`) || !strings.Contains(string(b), "Tape library") {
		t.Errorf("%s %v", b, err)
	}
	refused(".csv, .xlsx or .json", "reserve", "export", "--out", "held.txt")
	if out := ok("reserve", "end", "Tape library"); !strings.Contains(out, "B07 U1-6 is free again") {
		t.Errorf("%s", out)
	}
	if out := ok("search", "render01"); !strings.Contains(out, "reservation") {
		t.Errorf("%s", out)
	}
}
