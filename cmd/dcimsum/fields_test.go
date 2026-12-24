package main

import (
	"strings"
	"testing"
)

// The custom fields from the command line, with the example's: what there is, one more, the devices and racks by it,
// and its way out again.
func TestFieldCommands(t *testing.T) {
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
	has(ok("fields"), "cost_center", "Security level", "Public, Internal, Confidential", "device, rack")
	ok("fields", "add", "team", "--name", "Team", "--kind", "choice", "--choice", "Ops", "--choice", "Research", "--for", "devices,racks")
	ok("fields", "add", "rent", "--name", "Rent", "--kind", "number", "--unit", "USD")
	wantError(t, []string{"fields", "add", "rent", "--name", "Other"}, "has the key")
	wantError(t, []string{"fields", "add", "Not a key"}, "key")

	has(ok("set", "cn001", "cn002", "--field", "team=ops", "--field", "Rent=1,200 usd"), "Changed 2 devices")
	has(ok("device", "cn001"), "Team", "Ops", "1200 USD", "Cost center", "CC-1200")
	out := ok("devices", "--field", "team=Ops", "--field", "rent>=1000")
	has(out, "cn001", "cn002")
	if strings.Contains(out, "cn003") {
		t.Errorf("one that has neither is listed:\n%s", out)
	}
	has(ok("set-racks", "A01", "--field", "team=Research"), "Changed 1 rack")
	has(ok("rack", "A01"), "Team: Research", "Cost center: CC-1000")
	has(ok("racks", "--field", "team=Research"), "A01")
	has(ok("add", "extra-1", "--status", "staged", "--field", "team=Research", "--count", "2"), "extra-2")
	for want, args := range map[string][]string{
		"there is no custom field \"nope\"": {"set", "cn001", "--field", "nope=1"},
		"Team takes one of: Ops, Research":  {"set", "cn001", "--field", "team=Sales"},
		"takes a key, = and a value":        {"set", "cn001", "--field", "team"},
		"Rent takes a number":               {"set", "cn001", "--field", "rent=a lot"},
	} {
		wantError(t, args, want)
	}
	// A choice with another name, and one that goes.
	has(ok("fields", "set", "team", "--rename", "Ops=Operations", "--choice", "Sales"), "Changed Team")
	has(ok("devices", "--field", "team=Operations"), "cn001")
	wantError(t, []string{"fields", "set", "team", "--drop", "Operations"}, "--with-values")
	ok("fields", "set", "team", "--drop", "Operations", "--with-values")
	if out := ok("devices", "--field", "team=Research"); !strings.Contains(out, "extra-1") || strings.Contains(out, "cn001") {
		t.Errorf("%s", out)
	}
	ok("set", "cn001", "--field", "rent=")
	if out := ok("device", "cn001"); strings.Contains(out, "USD") {
		t.Errorf("a value that was taken away is there:\n%s", out)
	}
	has(ok("fields", "order", "rent"), "Rent, Cost center")
	wantError(t, []string{"fields", "remove", "rent"}, "1 device has a value")
	has(ok("fields", "remove", "rent", "--with-values"), "Removed Rent")
	if out := ok("fields", "--json"); strings.Contains(out, `"rent"`) || !strings.Contains(out, `"team"`) {
		t.Errorf("%s", out)
	}
}
