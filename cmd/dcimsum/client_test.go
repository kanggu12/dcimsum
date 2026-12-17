package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/kanggu12/dcimsum/examples"
	"github.com/kanggu12/dcimsum/internal/api"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/settings"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

const setupCode = "client-test-code-0123456789"

// server is a set-up server with the example data, as dcimsum serve mounts the API.
func server(t *testing.T) string {
	t.Helper()
	return serverWith(t, nil)
}

// fakeCollector stands in for collection in a test server: it keeps what it was asked to collect
// from and reaches no device.
type fakeCollector struct {
	mu      sync.Mutex
	ids     []int64
	sources []string
}

func (f *fakeCollector) CollectNow(_ context.Context, ids []int64, sources []string, _ *int64, _ string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ids, f.sources = ids, sources
	return 1, nil
}

// asked is what the last collection was asked for.
func (f *fakeCollector) asked() ([]int64, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ids, f.sources
}

// serverWith is server with a collector; with none, the API says collection is not running.
func serverWith(t *testing.T, col api.Collector) string {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(dir, "dcimsum.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	v, err := vault.Load(filepath.Join(dir, "secret.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	ev := events.New()
	jm, err := jobs.New(ctx, st, ev, log)
	if err != nil {
		t.Fatal(err)
	}
	sc, err := settings.NewCache(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	_, h := api.New(api.Config{Version: "test", SetupCode: setupCode, Example: examples.Example},
		api.Deps{Store: st, Vault: v, Jobs: jm, Events: ev, Settings: sc, Log: log, Collector: col})
	mux := http.NewServeMux()
	mux.Handle("/api/v1/", http.StripPrefix("/api/v1", h))
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	c, err := newAPIClient(ts.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	var me struct {
		CSRF string `json:"csrf"`
	}
	if _, err := c.do("POST", "/setup/admin", map[string]any{"code": setupCode, "username": "admin", "password": "correct horse battery"}, &me); err != nil {
		t.Fatal(err)
	}
	c.csrf = me.CSRF
	if _, err := c.do("PUT", "/setup/install", map[string]any{"name": "Lab", "timezone": "UTC"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.do("POST", "/setup/finish", map[string]any{"start": "example"}, nil); err != nil {
		t.Fatal(err)
	}
	return ts.URL
}

// ownConfig points the saved sign-in at a folder of the test, not the user's: HOME for macOS,
// XDG_CONFIG_HOME for Linux and APPDATA for Windows, each where os.UserConfigDir looks. A run
// on a person's own machine then leaves their sign-in as it was.
func ownConfig(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	// A system whose folder is found some other way fails here, before anything is written.
	if p, err := clientConfigPath(); err != nil || !strings.HasPrefix(p, home+string(filepath.Separator)) {
		t.Fatalf("the saved sign-in would go to %q (%v), outside %s", p, err, home)
	}
}

// cli runs the command line with stdin and gives back what it printed and its exit status.
func cli(t *testing.T, stdin string, args ...string) (string, string, int) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(args, strings.NewReader(stdin), &out, &errb)
	return out.String(), errb.String(), code
}

func TestClientCommands(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	url := server(t)

	if _, errs, code := cli(t, "", "devices"); code != 1 || !strings.Contains(errs, "not signed in") {
		t.Fatalf("%d %s", code, errs)
	}
	if _, errs, code := cli(t, "wrong password\n", "login", "--user", "admin", url); code != 1 || !strings.Contains(errs, "dcimsum:") {
		t.Fatalf("a wrong password signed in: %d %s", code, errs)
	}
	out, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", url)
	if code != 0 || !strings.Contains(out, "Signed in as admin (admin)") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	// The token is for this user only. Windows has no mode bits (Go reports 0666 for a file that
	// is not read-only); there the user's own AppData keeps it from others.
	p, _ := clientConfigPath()
	if fi, err := os.Stat(p); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Fatalf("the saved sign-in: %v %v", fi, err)
	}

	out, errs, code = cli(t, "", "devices", "--status", "failed")
	if code != 0 || !strings.Contains(out, "cn007") || !strings.Contains(errs, "1 devices") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	out, _, code = cli(t, "", "devices", "--json")
	var list []map[string]any
	if code != 0 || json.Unmarshal([]byte(out), &list) != nil || len(list) < 100 {
		t.Fatalf("%d %.200s", code, out)
	}

	// Export, then import the same file: everything exists, so everything is skipped.
	file := filepath.Join(t.TempDir(), "inventory.json")
	if _, errs, code := cli(t, "", "export", "--out", file); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	out, errs, code = cli(t, "", "import", file)
	if code != 0 || !strings.Contains(out, "Stored.") || !strings.Contains(out, "device") {
		t.Fatalf("%d %s %s", code, out, errs)
	}

	// A sheet that names a rack nobody has: refused with a non-zero status, then a dry run
	// that makes it.
	sheet := filepath.Join(t.TempDir(), "new.csv")
	os.WriteFile(sheet, []byte("Hostname,Cabinet,U\nnew01,Z1,1\n"), 0o600)
	out, errs, code = cli(t, "", "import", "--map", "name=Hostname", "--map", "rack=Cabinet", sheet)
	if code != 1 || !strings.Contains(out, "rack") || !strings.Contains(errs, "nothing was stored") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	out, errs, code = cli(t, "", "import", "--map", "name=Hostname", "--map", "rack=Cabinet", "--create-missing", "--room", "Hall A", "--dry-run", sheet)
	if code != 0 || !strings.Contains(out, "A dry run") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if _, errs, code := cli(t, "", "import", "--map", "name=Nope", sheet); code != 1 || !strings.Contains(errs, "no column") {
		t.Fatalf("%d %s", code, errs)
	}

	if _, errs, code := cli(t, "", "collect", "no-such-device"); code != 1 || !strings.Contains(errs, "no device") {
		t.Fatalf("%d %s", code, errs)
	}

	// The example the server started with: first what would go, then all of it. The device the
	// sheet above would have added was a dry run, so nothing is in the way.
	out, errs, code = cli(t, "", "remove-example", "--dry-run")
	if code != 0 || !strings.Contains(out, "A dry run") || !strings.Contains(out, "device") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	out, errs, code = cli(t, "", "remove-example")
	if code != 0 || !strings.Contains(out, "The example is deleted.") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if out, _, code := cli(t, "", "remove-example"); code != 0 || !strings.Contains(out, "nothing of the example left") {
		t.Fatalf("%d %s", code, out)
	}

	// Signing out revokes the token: the same token no longer works.
	b, _ := os.ReadFile(p)
	var cfg clientConfig
	json.Unmarshal(b, &cfg)
	if out, _, code := cli(t, "", "logout"); code != 0 || !strings.Contains(out, "Signed out.") {
		t.Fatalf("%d %s", code, out)
	}
	t.Setenv("DCIMSUM_SERVER", url)
	t.Setenv("DCIMSUM_TOKEN", cfg.Token)
	if _, errs, code := cli(t, "", "devices"); code != 1 || !strings.Contains(strings.ToLower(errs), "sign in") && !strings.Contains(errs, "token") {
		t.Fatalf("a revoked token still works: %d %s", code, errs)
	}
}
