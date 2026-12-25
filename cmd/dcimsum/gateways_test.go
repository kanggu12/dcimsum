package main

import (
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
	has(out, "Added Busan, and an access path of that name", "dcimsum gateway --server http", "--token-file gateway.token --insecure")
	if !regexp.MustCompile(`(?m)^  dcg_[a-z2-7]{10}_[A-Za-z0-9_-]{43}$`).MatchString(out) {
		t.Errorf("no token in:\n%s", out)
	}
	has(ok("gateways"), "GATEWAY", "Busan", "never connected")
	has(ok("gateways", "--json"), `"keep_reading": false`, `"has_token": true`)
	wantError(t, []string{"gateways", "add", "busan"}, "already")

	// Into a file, which is not written over and is for its owner alone.
	file := filepath.Join(t.TempDir(), "gateway.token")
	if out := ok("gateways", "token", "BUSAN", "--out", file); strings.Contains(out, "dcg_") {
		t.Errorf("the token is on the screen as well: %s", out)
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
	// The devices behind it are found by it and by its path, which has the name that the gateway had.
	c, err := loadClient()
	if err != nil {
		t.Fatal(err)
	}
	path, err := pathNamed(c, "Busan")
	if err != nil {
		t.Fatal(err)
	}
	var dev struct{ ID, Version int64 }
	if _, err := c.do("POST", "/devices", map[string]any{"name": "far-1", "kind": "server", "host_ip": "10.20.0.4", "access_path_id": path}, &dev); err != nil {
		t.Fatal(err)
	}
	for _, by := range []string{"--gateway=busan 2", "--access-path=busan"} {
		if out := ok("devices", by, "--json"); strings.Count(out, `"name": "far-1"`) != 1 {
			t.Errorf("%s: %s", by, out)
		}
	}
	has(ok("devices", "--gateway", "Busan 2"), "far-1")
	wantError(t, []string{"devices", "--gateway", "Ulsan"}, "there is no gateway")
	wantError(t, []string{"gateways", "remove", "busan 2", "--yes"}, "still begin at this gateway")
	wantError(t, []string{"gateways", "remove", "busan 2", "--yes"}, "in the way: access path Busan")
	if _, err := c.ask("DELETE", "/devices/"+strconv.FormatInt(dev.ID, 10), dev.Version, nil, nil); err != nil {
		t.Fatal(err)
	}
	has(ok("gateways", "remove", "busan 2", "--yes"), "Deleted Busan 2.")
	if _, err := pathNamed(c, "Busan"); err == nil {
		t.Error("the path that was made with it is left")
	}
	has(ok("gateways", "add", "Alone", "--no-path"), "Added Alone.")
	wantError(t, []string{"gateways", "remove", "alone"}, "nobody answered")
	has(ok("gateways", "remove", "alone", "--yes"), "Deleted Alone.")
	wantError(t, []string{"gateways", "token", "alone"}, "there is no gateway")
}
