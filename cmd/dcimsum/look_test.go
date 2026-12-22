package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	want(t, []string{"servers"}, "one server")
	if n := jsonItems(t, "servers"); len(n) != 0 {
		t.Errorf("servers: %v", n)
	}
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
	want(t, []string{"cables"}, "RACK", "DEVICE", "PORT", "LENGTH", "cn001")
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
	out := want(t, []string{"ports", "leaf-a01"}, "CABLE ON RECORD", "SEEN THERE")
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

// The devices go out as a spreadsheet and as hosts, narrowed by room, role, kind, status and tag
// as the list is.
func TestExportFormats(t *testing.T) {
	signedIn(t)
	if list := jsonItems(t, "devices", "--kind", "switch"); len(list) == 0 || list[0]["kind"] != "switch" {
		t.Errorf("switches: %v", list)
	}
	out := want(t, []string{"export", "--format", "csv", "--kind", "switch"}, "name,kind,role", "leaf-a01,switch")
	if strings.Contains(out, "cn001") {
		t.Errorf("a server among the switches:\n%.500s", out)
	}
	out = want(t, []string{"export", "--format", "ssh-config", "--role", "compute", "--room", "HALL A"}, "Host cn001\n  HostName 198.51.100.11\n")
	if strings.Contains(out, "Host leaf-a01") {
		t.Errorf("a switch among the compute nodes:\n%.500s", out)
	}
	want(t, []string{"export", "--format", "ansible"}, "all:\n  hosts:\n", "    kind_server:\n")

	file := filepath.Join(t.TempDir(), "devices.xlsx")
	if _, errs, code := cli(t, "", "export", "--format", "xlsx", "--out", file); code != 0 || !strings.Contains(errs, "Wrote") {
		t.Fatalf("a workbook: %d %s", code, errs)
	}
	if b, err := os.ReadFile(file); err != nil || !strings.HasPrefix(string(b), "PK") {
		t.Errorf("the workbook: %v", err)
	}
	wantError(t, []string{"export", "--format", "xlsx"}, "--out")
	wantError(t, []string{"export", "--format", "pdf"}, "not a format")
	wantError(t, []string{"export", "--role", "compute"}, "whole inventory")
	wantError(t, []string{"export", "--format", "csv", "--no-pictures"}, "json")
	wantError(t, []string{"export", "--format", "csv", "--room", "Nowhere"}, "no room is named")
}

// Text of many lines keeps its lines and tabs and loses what a terminal acts on.
func TestVisibleText(t *testing.T) {
	if got := visibleText("\ufeffa\tb\r\n\x1b[2Jc\n"); got != "\ufeffa\tb\r\n\\x1b[2Jc\n" {
		t.Errorf("%q", got)
	}
}

func TestAccessCommands(t *testing.T) {
	signedIn(t)
	c, err := loadClient()
	if err != nil {
		t.Fatal(err)
	}
	post := func(path string, body any) int64 {
		t.Helper()
		var made struct {
			ID int64 `json:"id"`
		}
		if _, err := c.do("POST", path, body, &made); err != nil {
			t.Fatal(err)
		}
		return made.ID
	}
	wide := post("/credentials", map[string]any{"name": "wide", "kind": "ssh_password", "username": "root", "secret": "made-up-password"})
	narrow := post("/credentials", map[string]any{"name": "narrow", "kind": "ssh_password", "username": "ops", "secret": "made-up-password"})
	want(t, []string{"rules"}, "RULE")
	all := post("/credential-rules", map[string]any{"purpose": "ssh", "match": "all", "credential_id": wide, "priority": 1})
	post("/credential-rules", map[string]any{"purpose": "ssh", "match": "name_glob", "value": "cn001", "credential_id": narrow, "priority": 5})
	// The example has three of its own.
	if n := jsonItems(t, "rules"); len(n) != 5 {
		t.Fatalf("rules: %v", n)
	}
	want(t, []string{"rules"}, "cn001", "narrow", "name_glob")
	want(t, []string{"rules", fmt.Sprint(all)}, "a rule before this one", "this rule", "wide")
	want(t, []string{"rules", fmt.Sprint(all), "--json"}, `"matched"`)
	wantError(t, []string{"rules", "99"}, "there is no rule")

	want(t, []string{"credentials"}, "wide", "narrow", "ssh_password")
	if n := jsonItems(t, "credentials", "--paused"); len(n) != 0 {
		t.Errorf("paused: %v", n)
	}
	want(t, []string{"credentials", "--release", "WIDE"}, "wide is used again on 0 devices.")
	want(t, []string{"credentials", "--release", "wide", "--device", "cn001"}, "0 devices")
	wantError(t, []string{"credentials", "--release", "none"}, "there is no credential")
	wantError(t, []string{"credentials", "--device", "cn001"}, "goes with --release")
}

func TestCableMapCommand(t *testing.T) {
	signedIn(t)
	out := want(t, []string{"cable-map", "--room", "hall a"}, "NOT AS LLDP SEES", "leaf-a01", "Hall A, ")
	// A switch is one line for each rack, not one for each cable.
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n")[1:] {
		f := strings.Fields(line)
		key := strings.Join(f[:4], " ")
		if seen[key] {
			t.Errorf("twice: %s", line)
		}
		seen[key] = true
	}
	want(t, []string{"cable-map", "--device", "cn001"}, "leaf-a01")
	var m map[string][]map[string]any
	if err := json.Unmarshal([]byte(want(t, []string{"cable-map", "--device", "cn001", "--json"})), &m); err != nil || len(m["devices"]) < 2 || len(m["cables"]) == 0 {
		t.Errorf("--json: %v %v", err, m)
	}
	wantError(t, []string{"cable-map"}, "one of the two")
	wantError(t, []string{"cable-map", "--room", "nowhere"}, "no room is named")
}

func TestDriftCommand(t *testing.T) {
	signedIn(t)
	c, err := loadClient()
	if err != nil {
		t.Fatal(err)
	}
	// One machine recorded twice, in the example's first rack and in none.
	var racks page
	if _, err := c.do("GET", "/racks?limit=1", nil, &racks); err != nil || len(racks.Items) == 0 {
		t.Fatalf("no rack: %v", err)
	}
	rack, err := readAs[struct {
		ID int64 `json:"id"`
	}](racks.Items[:1])
	if err != nil {
		t.Fatal(err)
	}
	for name, where := range map[string]any{"twin-1": rack[0].ID, "twin-2": nil} {
		if _, err := c.do("POST", "/devices", map[string]any{"name": name, "kind": "server", "recorded_serial": "TWIN-7", "rack_id": where}, nil); err != nil {
			t.Fatal(err)
		}
	}
	want(t, []string{"drift", "--duplicates"}, "SAYS SO", "serial", "TWIN-7", "twin-2", "Hall A, ", "record")
	if g := jsonItems(t, "drift", "--duplicates"); len(g) != 1 || len(g[0]["devices"].([]any)) != 2 {
		t.Errorf("duplicates: %v", g)
	}
	want(t, []string{"drift", "--outliers"}, "THE GROUP HAS")
	want(t, []string{"drift"}, "RECORD", "SEEN")
	wantError(t, []string{"drift", "--outliers", "--duplicates"}, "not both")
	if s := said(503.4 * (1 << 30)); s != "503 GiB" {
		t.Errorf("memory is written %q", s)
	}
}

func TestAuditCommand(t *testing.T) {
	signedIn(t)
	c, err := loadClient()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"audited-1", "audited-2"} {
		if _, err := c.do("POST", "/devices", map[string]any{"name": name, "kind": "server"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	out := want(t, []string{"audit", "audited"}, "WHO", "device.create", "audited-1", "audited-2")
	if strings.Index(out, "audited-2") > strings.Index(out, "audited-1") {
		t.Errorf("the newest is not first:\n%s", out)
	}
	if l := jsonItems(t, "audit", "--action", "create", "--entity", "device", "--since", "1h", "audited-1"); len(l) != 1 {
		t.Errorf("one device made in the last hour: %v", l)
	}
	if l := jsonItems(t, "audit", "--limit", "1"); len(l) != 1 {
		t.Errorf("--limit 1 gave %d", len(l))
	}
	// An entry made with a token names the token after the person.
	who, _, _ := strings.Cut(fmt.Sprint(jsonItems(t, "audit", "audited-1")[0]["actor"]), " (")
	if l := jsonItems(t, "audit", "--user", strings.ToUpper(who), "audited"); len(l) != 2 {
		t.Errorf("what %s did: %v", who, l)
	}
	wantError(t, []string{"audit", "--user", "nobody"}, "nobody named")
	wantError(t, []string{"audit", "--since", "soon"}, "--since takes")
	wantError(t, []string{"audit", "--limit", "0"}, "--limit")
}

func TestSinceTime(t *testing.T) {
	now := time.Date(2026, 12, 19, 15, 0, 0, 0, time.Local)
	for s, want := range map[string]time.Time{
		"7d":         now.AddDate(0, 0, -7),
		"12h":        now.Add(-12 * time.Hour),
		"2026-12-01": time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local),
		"-1d":        {},
		"d":          {},
		"":           {},
	} {
		if got, err := sinceTime(s, now); !got.Equal(want) || (err != nil) != want.IsZero() {
			t.Errorf("%q: %v, %v", s, got, err)
		}
	}
}
