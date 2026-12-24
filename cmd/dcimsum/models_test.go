package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The models of the example and of the library from the command line: what is known, what is entered, and
// putting it into the devices.
func TestModelCommands(t *testing.T) {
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
	has := func(out string, wants ...string) {
		t.Helper()
		for _, w := range wants {
			if !strings.Contains(out, w) {
				t.Errorf("no %q in:\n%s", w, out)
			}
		}
	}

	// The library, by a few letters, and one model of it that no device here is of.
	has(ok("models", "--library", "r760"), "PowerEdge R760", "25.1 kg", "PowerEdge R760xs")
	has(ok("model", "PowerEdge R640", "--maker", "Dell Inc."), "0 devices", "29 kg", "from the library", "750 W", "network Gig-E [1-4]", "1000base-t")
	has(ok("model", "R640", "--maker", "Dell"), "It may be one of these", "Dell/PowerEdge R640")
	wantError(t, []string{"models", "--library"}, "a few letters")

	// What is entered stays when something else of it is.
	ok("set-model", "EX-1100", "--weight", "17.5", "--ports", "network:Port [1-2]=1000base-t", "--inlets", "2")
	ok("set-model", "ex-1100", "--watts", "450")
	has(ok("model", "EX-1100", "--maker", "Example Systems"), "1 device", "17.5 kg", "entered here", "450 W", "network Port [1-2]")
	ok("set-model", "ex-1100", "--watts", "none")
	if out := ok("model", "EX-1100", "--maker", "Example Systems"); strings.Contains(out, "450 W") || !strings.Contains(out, "17.5 kg") {
		t.Errorf("%s", out)
	}
	for want, args := range map[string][]string{
		"is not a number, nor none":       {"--weight", "heavy"},
		"does not say what the ports are": {"--ports", "eth[1-4]"},
		"a slash between them":            {"--library", "PowerEdge R760"},
		"library_model":                   {"--library", "Dell/PowerEdge R9999"},
		"ports[0].names":                  {"--ports", "network:Port [4-1]"},
		"full, half or none":              {"--depth", "deep"},
	} {
		wantError(t, append([]string{"set-model", "EX-1100"}, args...), want)
	}

	// The device of it has no weight on record: shown, asked for, and put in.
	has(ok("models", "ex-1100", "--gaps"), "1 no weight, 1 no inlets")
	has(ok("fill-model", "EX-1100", "--dry-run"), "bastion", "weight none to 17.5", "inlets none to 2", "1 device would change")
	wantError(t, []string{"fill-model", "EX-1100"}, "nobody answered")
	if _, errs, code := cli(t, "n\n", "fill-model", "EX-1100"); code != 1 || !strings.Contains(errs, "nothing was done") {
		t.Errorf("%d %s", code, errs)
	}
	if out, errs, code := cli(t, "y\n", "fill-model", "EX-1100", "--weight"); code != 0 || !strings.Contains(out, "Changed 1 device.") {
		t.Errorf("%d %s %s", code, out, errs)
	}
	has(ok("models", "ex-1100"), "1 no inlets")
	if out := ok("fill-model", "EX-1100", "--weight"); !strings.Contains(out, "Nothing to put in.") {
		t.Errorf("%s", out)
	}

	// A new device takes from its model what is not given.
	ok("add", "r760-1", "--model", "PowerEdge R760", "--manufacturer", "Dell", "--weight", "31")
	has(ok("device", "r760-1", "--json"), `"height_u": 2`, `"weight_kg": 31`, `"power_inlets": 2`)
	// The one cord of a PDU is no power inlet of it.
	ok("add", "pdu-1", "--model", "AP8941", "--manufacturer", "APC")
	has(ok("device", "pdu-1", "--json"), `"kind": "pdu"`, `"pdu_outlets": 24`, `"power_inlets": null`)

	file := filepath.Join(t.TempDir(), "models.csv")
	ok("models", "--out", file)
	if b, err := os.ReadFile(file); err != nil || !strings.Contains(string(b), "Example Systems,EX-1100") {
		t.Errorf("%s %v", b, err)
	}

	// Forgotten, with its days; the devices stay as they are.
	ok("set-model", "EX-1100", "--remove")
	has(ok("models", "ex-1100"), "EX-1100", "17.5 kg")
	wantError(t, []string{"set-model", "EX-1100", "--remove"}, "nothing was entered")
}
