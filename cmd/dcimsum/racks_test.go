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
