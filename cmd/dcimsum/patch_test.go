package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The example's uplinks of leaf-a01 to leaf-a04 run through a panel in each hall: followed and
// labeled from the command line.
func TestTraceAndLabelCommands(t *testing.T) {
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

	out := ok("trace", "leaf-a01", "Eth49")
	for _, want := range []string{"leaf-a01 Ethernet49", "patch-a01 F1", "through R1", "patch-n04 R1", "through F1", "spine1 Ethernet1", "3 cables, 17 m", "starts at a device's port and ends at a device's port"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	// By the trunk between the halls, the same way.
	if out := ok("trace", "--cable", "t-a01-n04-1"); !strings.Contains(out, "leaf-a01 Ethernet49") || !strings.Contains(out, "spine1 Ethernet1") {
		t.Errorf("by the trunk:\n%s", out)
	}
	if out := ok("trace", "spine1", "Ethernet1", "--json"); !strings.Contains(out, `"start": "device"`) || !strings.Contains(out, `"device_name": "spine1"`) {
		t.Errorf("as JSON:\n%s", out)
	}
	// A panel of its own, with its pairs; a server has none.
	ok("add", "pp-x", "--kind", "patch_panel", "--pairs", "12")
	if out := ok("device", "pp-x", "--json"); !strings.Contains(out, `"panel_ports": 12`) {
		t.Errorf("the pairs of a panel added:\n%s", out)
	}
	refused("paired ports", "add", "cn-x", "--pairs", "12")
	refused("No cable is plugged into this port", "trace", "leaf-a01", "Ethernet48")
	refused("give a device and its port, or a cable", "trace", "leaf-a01")
	refused(`no cable is numbered or labeled "nothing"`, "trace", "--cable", "nothing")

	// Labels of both ends of two cables (one named twice), of a rack and of a device, with codes, on
	// sheets.
	file := filepath.Join(t.TempDir(), "labels.html")
	ok("labels", "--cable", "A01-49", "--cable", "A02-49", "--cable", "a01-49", "--rack", "A01", "--device", "leaf-a01", "--qr", "--sheet", "--size", "62x29", "--out", file)
	page, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	// The far end's line is wrapped on the label, at the space between its two parts.
	if got := string(page); strings.Count(got, "<svg xmlns") != 6 || !strings.Contains(got, "size: A4") || !strings.Contains(got, "<path") || !strings.Contains(got, ">to A01 U41</text>") || !strings.Contains(got, ">patch-a01 F1</text>") {
		t.Errorf("the page:\n%s", got)
	}
	refused("give the cables, racks or devices to label", "labels", "--out", file)
	refused("--size is width x height", "labels", "--rack", "A01", "--size", "5x5", "--out", file)
	refused("--out takes a file that ends in .html or .zpl", "labels", "--rack", "A01", "--out", "labels.pdf")
	refused("say what each name is", "labels", "A01", "--out", file)
}
