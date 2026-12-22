package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The commands for racks do over the API what the rack pages do: list, show, add a row, move,
// change many, copy, and read a PDU.
func TestRackCommands(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	col := &fakeCollector{}
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", serverWith(t, col)); code != 0 {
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
	if out := ok("racks", "a0", "--room", "hall a"); !strings.Contains(out, "A01") || strings.Contains(out, "B01") || !strings.Contains(out, "21 of 42") {
		t.Errorf("%s", out)
	}
	var racks []map[string]any
	if json.Unmarshal([]byte(ok("racks", "--json")), &racks) != nil || len(racks) < 10 || racks[0]["stats"] == nil {
		t.Errorf("%v", racks)
	}
	// The wall has a column for each rack and the sign of what is wrong. Nothing was read of the
	// devices here, so only the one recorded as failed has a sign of its own.
	if out := ok("wall", "--room", "Hall A"); !strings.Contains(out, " 42 ") || !strings.Contains(out, "A01 A02 A03") || !strings.Contains(out, "XXX") || !strings.Contains(out, "???") || strings.Contains(out, "N01") {
		t.Errorf("%s", out)
	}
	refused("--by is", "wall", "--by", "colour")
	if out := ok("rack-metrics", "--room", "Hall A"); !strings.Contains(out, "HIGHEST") {
		t.Errorf("%s", out)
	}
	if out := ok("rack-metrics", "A01", "--measure", "power"); !strings.Contains(out, "DEVICE") {
		t.Errorf("each device of a rack: %s", out)
	}
	if out := ok("rack-metrics", "--measure", "power", "--csv"); !strings.Contains(out, "time,room,rack,watts") {
		t.Errorf("%.300s", out)
	}
	refused("--measure is", "rack-metrics", "--measure", "noise")
	refused(`no rack "Z9"`, "rack", "Z9")
	if out := ok("rack", "a06"); !strings.Contains(out, "2/4") || !strings.Contains(out, "Uplinks") || !strings.Contains(out, "spine1") {
		t.Errorf("%s", out)
	}
	svg := filepath.Join(t.TempDir(), "a06.svg")
	ok("rack", "A06", "--image", svg, "--lang", "ko")
	if b, _ := os.ReadFile(svg); !strings.HasPrefix(string(b), "<svg") || !strings.Contains(string(b), "cn054") {
		t.Errorf("%.100s", b)
	}

	// Eight nodes, four to a chassis, then the same again in one's way.
	if out := ok("add", "nx01", "--count", "8", "--rack", "A06", "--u", "20", "--height", "2", "--bays", "4"); !strings.Contains(out, "nx01 to nx08") {
		t.Errorf("%s", out)
	}
	if out := ok("rack", "A06"); !strings.Contains(out, "22-23") || !strings.Contains(out, "4/4") {
		t.Errorf("%s", out)
	}
	// The refusal names what is there.
	refused("in the way: nx01, nx02", "add", "ny01", "--count", "2", "--rack", "A06", "--u", "21")
	refused("another device takes these units", "add", "ny01", "--count", "2", "--rack", "A06", "--u", "21")
	// Of a model there is, as that one is mounted: four nodes side by side in two units.
	ok("add", "nz1", "--rack", "B03", "--u", "30", "--model", "ex-2200n4", "--count", "2")
	// The addresses count on as the names do, over the end of a network of 256.
	ok("add", "na1", "--count", "3", "--host-ip", "203.0.113.254", "--bmc", "2001:db8::9")
	if out := ok("device", "na3", "--json"); !strings.Contains(out, `"203.0.114.0"`) || !strings.Contains(out, `"2001:db8::b"`) {
		t.Errorf("the third device's addresses: %s", out)
	}
	refused("is not an IP address", "add", "nb1", "--host-ip", "here")
	refused("no 2 addresses", "add", "nb1", "--count", "2", "--bmc", "255.255.255.255")
	if out := ok("rack", "B03"); !strings.Contains(out, "30-31") || !strings.Contains(out, "2/4") {
		t.Errorf("%s", out)
	}
	ok("set", "nz1", "nz2", "--tag", "gone")
	ok("move", "nz1", "nz2", "--out")
	// Moved together, refused over another, and over it when forced; then out of the rack.
	ok("move", "nx01", "nx02", "--rack", "A01", "--u", "30", "--bay", "1/2")
	if out := ok("rack", "A01"); !strings.Contains(out, "30-31") || !strings.Contains(out, "2/2") {
		t.Errorf("%s", out)
	}
	refused("another device takes these units", "move", "nx03", "--rack", "A01", "--u", "30", "--bay", "1/1")
	ok("move", "nx03", "--rack", "A01", "--u", "30", "--bay", "1/1", "--force")
	ok("move", "nx03", "--out")
	refused("--rack, or --out", "move", "nx03")
	refused("not which bay of how many", "move", "nx03", "--rack", "A01", "--bay", "5/4")

	if out := ok("set", "nx01", "nx02", "--status", "staged", "--tag", "new", "--role", "compute", "--dry-run"); !strings.Contains(out, "staged") || !strings.Contains(out, "A dry run") {
		t.Errorf("%s", out)
	}
	ok("set", "nx01", "nx02", "--status", "staged", "--tag", "new")
	if out := ok("devices", "new", "--status", "staged"); !strings.Contains(out, "nx01") || !strings.Contains(out, "nx02") {
		t.Errorf("%s", out)
	}
	refused("say what to change", "set", "nx01")

	// A weight for many at once, what a rack holds of its limit, and the word when that is too much.
	ok("set", "nx01", "nx02", "--weight", "12.5")
	if out := ok("device", "nx01"); !strings.Contains(out, "12.5 kg") {
		t.Errorf("%s", out)
	}
	ok("set-racks", "A01", "--max-weight", "350.5")
	// Ten servers of 28.6, a switch of 10.2, two power strips of 5.9, a patch panel of 1.5 and the
	// two nodes.
	if out := ok("rack", "A01"); !strings.Contains(out, "Weight: 334.5 of 350.5 kg\n") {
		t.Errorf("%s", out)
	}
	if out := ok("racks", "A01"); !strings.Contains(out, "KG") || !strings.Contains(out, "334.5 of 350.5") {
		t.Errorf("%s", out)
	}
	if out := ok("add", "heavy1", "--rack", "A01", "--u", "35", "--weight", "18"); !strings.Contains(out, "A01 holds 352.5 of 350.5 kg.") {
		t.Errorf("%s", out)
	}
	// Of a model there is, it weighs what the others of it do.
	if out := ok("add", "heavy2", "--rack", "B04", "--model", "ex-2200"); strings.Contains(out, "holds") {
		t.Errorf("%s", out)
	}
	if out := ok("rack", "B04"); !strings.Contains(out, "28.6") {
		t.Errorf("%s", out)
	}
	ok("set", "heavy1", "--weight", "0")
	if out := ok("rack", "A01"); !strings.Contains(out, "Weight: 334.5 of 350.5 kg, without 1 device that has no weight recorded") {
		t.Errorf("%s", out)
	}
	if out := ok("move", "heavy2", "--rack", "B01"); !strings.Contains(out, "B01 holds 342.1 of 300 kg.") {
		t.Errorf("%s", out)
	}

	if out := ok("copy-rack", "B03", "B09", "--devices"); !strings.Contains(out, "B09 is in Hall A with 4 devices") {
		t.Errorf("%s", out)
	}
	if out := ok("rack", "B09"); !strings.Contains(out, "cn-new1-b09") {
		t.Errorf("%s", out)
	}
	if out := ok("pdu", "pdu-a01-a"); !strings.Contains(out, "rated 7.4 kW") || !strings.Contains(out, "leaf-a01") {
		t.Errorf("%s", out)
	}
	if out := ok("add-racks", "E01", "--room", "Hall A", "--count", "2", "--height", "24"); !strings.Contains(out, "E01 to E02") {
		t.Errorf("%s", out)
	}
	if out := ok("racks", "E0"); !strings.Contains(out, "E01") || !strings.Contains(out, "of 24") {
		t.Errorf("%s", out)
	}
	refused("--room", "add-racks", "E03")

	// Deleted only once how many they are is typed, and not while one has cables unless told to.
	if out, errs, code := cli(t, "y\n", "delete", "nx07", "nx08"); code != 1 || !strings.Contains(errs, "nx07\n  nx08") || !strings.Contains(errs, "nothing was done") {
		t.Fatalf("exit %d, %q, %q", code, out, errs)
	}
	if out, errs, code := cli(t, "2\n", "delete", "nx07", "nx08"); code != 0 || !strings.Contains(out, "Deleted 2 devices") {
		t.Fatalf("exit %d, %q, %q", code, out, errs)
	}
	refused(`no device "nx07"`, "delete", "nx07", "--yes")
	refused("the devices have cables", "delete", "nx06", "leaf-a01", "--yes")
	if out := ok("devices", "nx06"); !strings.Contains(out, "nx06") {
		t.Errorf("one of two was deleted: %s", out)
	}
	ok("delete", "nx06", "leaf-a01", "--with-cables", "--yes")

	// The devices of a rack that the schedule takes: none of a rack that is all planned.
	refused("collection is on for no device in the rack", "collect", "--rack", "B09")
	ok("collect", "--rack", "A01")
	if ids, _ := col.asked(); len(ids) != 2 {
		t.Errorf("asked for %v", ids)
	}
}

func TestNamesFrom(t *testing.T) {
	for _, c := range []struct {
		first string
		n     int
		want  []string
	}{
		{"cn008", 3, []string{"cn008", "cn009", "cn010"}},
		{"rack2-node9.lab", 2, []string{"rack2-node9.lab", "rack2-node10.lab"}},
		{"web", 2, []string{"web-01", "web-02"}},
		{"web", 1, []string{"web"}},
	} {
		if got := namesFrom(c.first, c.n); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v", c.first, got)
		}
	}
	for _, c := range [][4]string{{"pdu-a01-a", "A01", "A02", "pdu-a02-a"}, {"LEAF-A01", "A01", "A02", "LEAF-A02"}, {"cn001", "A01", "A02", "cn001-a02"}} {
		if got := copyName(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("the copy of %s is %s", c[0], got)
		}
	}
}

// Each way to look at the wall gives a device its letter, the worse of two in one unit is the one
// seen, and racks that do not fit beside each other stand under the first ones.
func TestWallLetters(t *testing.T) {
	n := func(v float64) *float64 { return &v }
	racks := []rackRow{{ID: 1, Name: "A01", RoomID: 1, RoomName: "Hall", HeightU: 4}, {ID: 2, Name: "A02", RoomID: 1, RoomName: "Hall", HeightU: 3}}
	devices := []wallDevice{
		{RackID: 1, U: 1, H: 2, Health: "ok", Watts: n(800), InletC: n(24), Busy: n(95)},
		{RackID: 1, U: 4, H: 1, Health: "warning", Watts: n(100), InletC: n(44.9), Busy: n(0)},
		{RackID: 2, U: 2, H: 1, Health: "ok"},
		{RackID: 2, U: 2, H: 1, Health: "critical"},
	}
	for by, want := range map[string]string{
		"health": "Hall\n  4 !!!\n  3 ... ...\n  2 === XXX\n  1 === ...\n    A01 A02\n",
		"busy":   "Hall\n  4 000\n  3 ... ...\n  2 999 ???\n  1 999 ...\n    A01 A02\n",
		"power":  "Hall\n  4 222\n  3 ... ...\n  2 999 ???\n  1 999 ...\n    A01 A02\n",
		"inlet":  "Hall\n  4 999\n  3 ... ...\n  2 333 ???\n  1 333 ...\n    A01 A02\n",
	} {
		var b strings.Builder
		drawWall(&b, racks, devices, by, wallSigns[by], 100)
		if got, _, _ := strings.Cut(b.String(), "\n\n"); got+"\n" != want {
			t.Errorf("%s:\n%s", by, b.String())
		}
	}
	var b strings.Builder
	drawWall(&b, racks, devices, "health", wallSigns["health"], 9)
	if strings.Contains(b.String(), "A01 A02") || strings.Index(b.String(), "A02") < strings.Index(b.String(), "A01") {
		t.Errorf("narrow:\n%s", b.String())
	}
}

// A rack's power and weight against its limit: a limit with nothing read is said with a dash, and
// one past it is marked.
func TestOfLimit(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	for _, c := range []struct {
		r    rackRow
		want string
	}{
		{rackRow{}, ""},
		{rackRow{WeightKG: f(18.5)}, "18.5"},
		{rackRow{MaxWeightKG: f(600)}, "- of 600"},
		{rackRow{WeightKG: f(18.5), MaxWeightKG: f(600)}, "18.5 of 600"},
		{rackRow{WeightKG: f(313.5), MaxWeightKG: f(300)}, "313.5 of 300 (over)"},
	} {
		if got := over(c.r.weight(), c.r.overWeight()); got != c.want {
			t.Errorf("%+v: %q, want %q", c.r, got, c.want)
		}
	}
	if got := ofLimit(nil, 12000, kw); got != "- of 12.0" {
		t.Errorf("no reading: %q", got)
	}
	if got := over(ofLimit(f(19200), 12000, kw), true); got != "19.2 of 12.0 (over)" {
		t.Errorf("over: %q", got)
	}
}
