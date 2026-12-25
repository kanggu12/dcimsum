package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// A gateway from the command line: added with its path and token, listed, changed and taken away.
func TestGatewaysCommands(t *testing.T) {
	signedIn(t)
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
	out := ok("gateways", "add", "Busan", "--description", "the hall by the sea")
	// The ways of the page to start it: a container, a service and by hand. sudo on Red Hat does not look where dcimsum is.
	has(out, "Added Busan, and an access path of that name", "docker run -d --name dcimsum-gateway --restart unless-stopped", `-e DCIMSUM_GATEWAY_TOKEN="$(cat gateway.token)" -v dcimsum-gateway:/data`,
		"ghcr.io/kanggu12/dcimsum:latest gateway --server http", "sudo /usr/local/bin/dcimsum gateway install --server http", "\n  dcimsum gateway --server http", "--insecure --token-file gateway.token")
	if strings.Contains(out, "docker rm") || strings.Count(out, "dcg_") != 1 {
		t.Errorf("a container that there is not is taken away, or the token is there twice:\n%s", out)
	}
	if !regexp.MustCompile(`(?m)^  dcg_[a-z2-7]{10}_[A-Za-z0-9_-]{43}$`).MatchString(out) {
		t.Errorf("no token in:\n%s", out)
	}
	has(ok("gateways"), "GATEWAY", "Busan", "never connected")
	has(ok("gateways", "--json"), `"keep_reading": false`, `"has_token": true`)
	wantError(t, []string{"gateways", "add", "busan"}, "already")

	// Into a file, which is not written over and is for its owner alone.
	file := filepath.Join(t.TempDir(), "gateway.token")
	if out := ok("gateways", "token", "BUSAN", "--out", file); strings.Contains(out, "dcg_") || !strings.Contains(out, "docker rm -f dcimsum-gateway\n") {
		// The container with the token before has the name.
		t.Errorf("the token is on the screen as well, or the container before is in the way: %s", out)
	}
	if b, err := os.ReadFile(file); err != nil || !strings.HasPrefix(string(b), "dcg_") {
		t.Errorf("%q %v", b, err)
	}
	if st, err := os.Stat(file); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", st.Mode(), err)
	}
	wantError(t, []string{"gateways", "add", "Daegu", "--out", file}, "is there already")
	if strings.Contains(ok("gateways"), "Daegu") {
		t.Error("Daegu was added though its token had nowhere to go")
	}

	has(ok("gateways", "set", "busan", "--keep-reading", "--name", "Busan 2"), "Changed Busan 2.")
	has(ok("gateways", "list", "--json"), `"keep_reading": true`, `"description": "the hall by the sea"`)
	wantError(t, []string{"gateways", "set", "busan 2"}, "say what to change")
	// The devices behind it are found by it and by its path, which was made with it and has its new name.
	c, err := loadClient()
	if err != nil {
		t.Fatal(err)
	}
	path, err := pathNamed(c, "Busan 2")
	if err != nil {
		t.Fatal(err)
	}
	var dev struct{ ID, Version int64 }
	if _, err := c.do("POST", "/devices", map[string]any{"name": "far-1", "kind": "server", "host_ip": "10.20.0.4", "access_path_id": path}, &dev); err != nil {
		t.Fatal(err)
	}
	for _, by := range []string{"--gateway=busan 2", "--access-path=busan 2"} {
		if out := ok("devices", by, "--json"); strings.Count(out, `"name": "far-1"`) != 1 {
			t.Errorf("%s: %s", by, out)
		}
	}
	has(ok("devices", "--gateway", "Busan 2"), "far-1")
	wantError(t, []string{"devices", "--gateway", "Ulsan"}, "there is no gateway")
	wantError(t, []string{"gateways", "remove", "busan 2", "--yes"}, "still begin at this gateway")
	wantError(t, []string{"gateways", "remove", "busan 2", "--yes"}, "in the way: access path Busan 2")
	if _, err := c.ask("DELETE", "/devices/"+strconv.FormatInt(dev.ID, 10), dev.Version, nil, nil); err != nil {
		t.Fatal(err)
	}
	has(ok("gateways", "remove", "busan 2", "--yes"), "Deleted Busan 2.")
	if _, err := pathNamed(c, "Busan 2"); err == nil {
		t.Error("the path that was made with it is left")
	}
	has(ok("gateways", "add", "Alone", "--no-path"), "Added Alone.")
	wantError(t, []string{"gateways", "remove", "alone"}, "nobody answered")
	has(ok("gateways", "remove", "alone", "--yes"), "Deleted Alone.")
	wantError(t, []string{"gateways", "token", "alone"}, "there is no gateway")
}

// Where the server says what it is and where people open it, the commands are of that version and to that address.
func TestStartGateway(t *testing.T) {
	out := startGateway("https://dcim.example.com", "v0.10.0", false, nil)
	for _, want := range []string{"ghcr.io/kanggu12/dcimsum:0.10.0 gateway --server https://dcim.example.com\n",
		// The program is where the service's line looks for it only when it was installed as root.
		"/releases/download/v0.10.0/dcimsum-0.10.0-linux-installer.sh | sudo sh\n  sudo /usr/local/bin/", "dcimsum gateway install --server https://dcim.example.com --token-file gateway.token\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "--insecure") || strings.Contains(out, "docker rm") || strings.Contains(out, "--allow") {
		t.Error(out)
	}
	// One that was held to some networks is held to them in each of the three; the private ones need no word.
	if out := startGateway("https://dcim.example.com", "v0.10.0", true, []string{"10.40.0.0/16", "10.41.0.0/16"}); strings.Count(out, " --allow 10.40.0.0/16 --allow 10.41.0.0/16") != 3 {
		t.Error(out)
	}
	if out := startGateway("https://dcim.example.com", "v0.10.0", true, []string{"10.40.0.0/16", "x;reboot"}); strings.Contains(out, "reboot") || !strings.Contains(out, "--allow NETWORK") {
		t.Error(out)
	}
	if out := startGateway("https://dcim.example.com", "v0.10.0", true, []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7"}); strings.Contains(out, "--allow") {
		t.Error(out)
	}
	for _, version := range []string{"dev", "0.10.0-rc1", "dev-1234567", ""} {
		if out := startGateway("https://dcim.example.com", version, false, nil); !strings.Contains(out, "dcimsum:latest ") {
			t.Errorf("%q: %s", version, out)
		}
	}
}

// Two programs with one token are both on the list, and one that is not connected has nothing said of it.
func TestGatewayNotes(t *testing.T) {
	var g gateway
	if err := json.Unmarshal([]byte(`{"name":"Busan","linked":true,"programs":[{"host":"gw-1","address":"198.51.100.7"},{"host":"gw-2","address":"198.51.100.8"}]}`), &g); err != nil {
		t.Fatal(err)
	}
	if got := g.notes(); got != "2 programs with its token: gw-1 198.51.100.7, gw-2 198.51.100.8" {
		t.Errorf("%q", got)
	}
	g.Programs = g.Programs[:1]
	if got := g.notes(); got != "" {
		t.Errorf("%q", got)
	}
}
