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

func TestCableCommands(t *testing.T) {
	signedIn(t)
	want(t, []string{"cables"}, "A END", "B END", "cn001 eth0")
	list := jsonItems(t, "cables", "--device", "leaf-a01")
	if len(list) == 0 {
		t.Fatal("leaf-a01 has no cable")
	}
	for _, c := range list {
		a, b := c["a"].(map[string]any), c["b"].(map[string]any)
		if a["device_name"] != "leaf-a01" && b["device_name"] != "leaf-a01" {
			t.Errorf("a cable of leaf-a01 is at neither end: %v", c)
		}
	}
	// Every port a cable of it is in has its row, with the other end.
	if ports := jsonItems(t, "ports", "LEAF-A01"); len(ports) != len(list) {
		t.Errorf("%d ports, %d cables", len(ports), len(list))
	}
	out := want(t, []string{"ports", "leaf-a01"}, "CABLE ON RECORD", "LLDP SEES")
	port := strings.Fields(strings.Split(out, "\n")[1])[0]
	if one := jsonItems(t, "ports", "leaf-a01", port); len(one) != 1 || one[0]["port"] != port {
		t.Errorf("port %s: %v", port, one)
	}
	wantError(t, []string{"ports", "no-such-device"}, "no device")
	wantError(t, []string{"ports"}, "give the device")
	// Nothing has been collected here, so LLDP has seen no link.
	if l := jsonItems(t, "links"); len(l) != 0 {
		t.Errorf("links: %v", l)
	}
	want(t, []string{"links", "--record"}, "Recorded 0 cables.")
}
