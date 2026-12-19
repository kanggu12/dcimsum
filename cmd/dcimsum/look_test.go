package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// signedIn is a server with the example data and a saved sign-in as its administrator.
func signedIn(t *testing.T) {
	t.Helper()
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", server(t)); code != 0 {
		t.Fatalf("sign in: %d %s", code, errs)
	}
}

// want runs a command that must end well and holds its output against words that must be in it.
func want(t *testing.T, args []string, words ...string) string {
	t.Helper()
	out, errs, code := cli(t, "", args...)
	if code != 0 {
		t.Fatalf("%q: exit %d: %s", args, code, errs)
	}
	for _, w := range words {
		if !strings.Contains(out, w) {
			t.Errorf("%q does not say %q:\n%.1500s", args, w, out)
		}
	}
	return out
}

// wantError runs a command that must fail and say why.
func wantError(t *testing.T, args []string, why string) {
	t.Helper()
	if out, errs, code := cli(t, "", args...); code != 1 || !strings.Contains(errs, why) {
		t.Errorf("%q: exit %d, %q %q; want it to fail with %q", args, code, out, errs, why)
	}
}

// jsonItems is the array a command prints with --json.
func jsonItems(t *testing.T, args ...string) []map[string]any {
	t.Helper()
	var list []map[string]any
	out := want(t, append(args, "--json"))
	if err := json.Unmarshal([]byte(out), &list); err != nil || list == nil {
		t.Fatalf("%q --json is not an array: %v\n%.300s", args, err, out)
	}
	return list
}

func TestNetworkCommands(t *testing.T) {
	signedIn(t)
	want(t, []string{"networks"}, "198.51.100.0/24", "100 hosts", "198.51.100.1", "Management and BMC")
	if n := jsonItems(t, "networks"); len(n) != 2 || n[0]["first_free"] != nil {
		t.Errorf("networks: %v", n)
	}
	// The network is found by any address in it, and its addresses by who has them.
	out := want(t, []string{"addresses", "198.51.100.7/24", "cn001"}, "cn001 (host)")
	if strings.Contains(out, "cn002") {
		t.Errorf("a search for cn001 lists cn002:\n%s", out)
	}
	want(t, []string{"addresses", "198.51.100.0/24"}, "Load balancer VIP (reserved)", "Hosts (gateway)")
	// The gateway is taken, so the next one is the first free.
	if out := want(t, []string{"addresses", "198.51.100.0/24", "--free"}); out != "198.51.100.2\n" {
		t.Errorf("the first free address: %q", out)
	}
	wantError(t, []string{"addresses", "203.0.113.0/24"}, "no network")
	wantError(t, []string{"addresses"}, "give the network")
}
