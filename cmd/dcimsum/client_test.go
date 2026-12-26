package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/kanggu12/dcimsum/examples"
	"github.com/kanggu12/dcimsum/internal/alerts"
	"github.com/kanggu12/dcimsum/internal/api"
	"github.com/kanggu12/dcimsum/internal/clusters"
	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/collect/sshx"
	"github.com/kanggu12/dcimsum/internal/discover"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/example"
	"github.com/kanggu12/dcimsum/internal/hw"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/netboxes"
	"github.com/kanggu12/dcimsum/internal/secretstore"
	"github.com/kanggu12/dcimsum/internal/settings"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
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
	// refuse has a device take no credential.
	refuse bool
}

func (f *fakeCollector) CollectNow(_ context.Context, ids []int64, sources []string, _ *int64, _ string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ids, f.sources = ids, sources
	return 1, nil
}

func (f *fakeCollector) Knock(context.Context, int64) ([]collect.ConnCheck, error) {
	return []collect.ConnCheck{
		{Source: "ssh", Address: "192.0.2.1:22", Via: []string{"jump.example"}, State: "open", TookMS: 4, Says: "SSH-2.0-OpenSSH_9.6"},
		{Source: "redfish", Address: "192.0.2.2:443", Via: []string{}, State: "no_answer", TookMS: 5000},
	}, nil
}

// Power, TryCredential and BMCNow are for tests with a manager of their own.
func (f *fakeCollector) TryCredential(context.Context, int64, *model.Credential, vault.Secret) (*collect.Tried, error) {
	if f.refuse {
		return &collect.Tried{Source: "ssh", Error: collect.AuthFailed, Detail: "refused", TookMS: 40}, nil
	}
	return &collect.Tried{OK: true, Source: "ssh", TookMS: 40}, nil
}

func (f *fakeCollector) Power(context.Context, []int64, collect.Order, *int64, string, func(*sql.Tx, int64) error) (int64, error) {
	return 0, errors.New("the fake collector takes no orders")
}

func (f *fakeCollector) BMCNow(context.Context, *model.Device) (string, *collect.BMCState, error) {
	return "", nil, errors.New("the fake collector has no BMC")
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
	return serverOf(t, col, false)
}

// serverOf is serverWith whose example devices also say how they are, when living.
func serverOf(t *testing.T, col api.Collector, living bool) string {
	t.Helper()
	return serverFor(t, living, func(*store.Store, *vault.Vault, *jobs.Manager, *events.Broker, *example.World) api.Collector {
		return col
	})
}

// serverFor is serverOf with a collector made from the server's own parts.
func serverFor(t *testing.T, living bool, collector func(*store.Store, *vault.Vault, *jobs.Manager, *events.Broker, *example.World) api.Collector) string {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(ctx, storetest.Where(t, filepath.Join(dir, "dcimsum.db")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	v, err := vault.Load(filepath.Join(dir, "secret.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	log := storetest.Log(t)
	ev := events.New()
	jm, err := jobs.New(ctx, st, ev, log)
	if err != nil {
		t.Fatal(err)
	}
	sc, err := settings.NewCache(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	var world *example.World
	if living {
		if world, err = example.New(examples.Example, st.MadeByExample); err != nil {
			t.Fatal(err)
		}
	}
	// Scans are real here; the tests look only at the loopback of their container.
	bmcs := hw.NewReader(log)
	access := collect.New(st, v, jm, ev, sshx.New(), bmcs, func(_ string, def int) int { return def })
	// Alerts go to this machine, where a test's own receiver is. The queue stands still, as with
	// --no-collect: only tests are sent.
	alerter := alerts.New(alerts.Options{Store: st, Vault: v, Settings: sc, Log: log, Sender: &alerts.Sender{ThisHost: true}})
	// Clusters are read when that is asked for, also on this machine, where a test's own are.
	reader := clusters.Options{Store: st, Vault: v, Log: log, ThisHost: true}
	if world != nil {
		world.Know(st)
		reader.Standin = world
	}
	stores := secretstore.New(secretstore.Options{Store: st, Vault: v, Events: ev, Log: log, ThisHost: true})
	_, h := api.New(api.Config{AllowThisHost: true, Version: "test", SetupCode: setupCode, Example: examples.Example, Machines: world},
		api.Deps{Store: st, Vault: v, Jobs: jm, Events: ev, Settings: sc, Log: log, Collector: collector(st, v, jm, ev, world), Alerts: alerter, Clusters: clusters.New(reader), Stores: stores,
			NetBoxes: netboxes.New(netboxes.Options{Store: st, Vault: v, Jobs: jm, Events: ev, Log: log, ThisHost: true}),
			Scans:    discover.New(st, jm, ev, access, bmcs, log)})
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

// ownConfig points the saved sign-in at a folder of the test, not the user's, where
// os.UserConfigDir looks. A run on a person's own machine then leaves their sign-in as it was.
func ownConfig(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	// A folder that is found some other way fails here, before anything is written.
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
	// The token is for this user only.
	p, _ := clientConfigPath()
	if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != 0o600 {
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
	// The row that is wrong is left out and said, the rest would go in, and so is the column that
	// nothing is read from.
	os.WriteFile(sheet, []byte("장비명,랙,유닛,담당자\nnew01,Z1,1-2,kim\nnew02,Z1,맨 위,kim\n"), 0o600)
	out, errs, code = cli(t, "", "import", "--create-missing", "--room", "Hall A", "--dry-run", "--skip-problems", sheet)
	if code != 0 || !strings.Contains(out, `left out row 3: "맨 위" is not a unit number`) || !strings.Contains(out, "A dry run") || !strings.Contains(errs, "Not taken in: 담당자") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if _, errs, code := cli(t, "", "import", "--skip-problems", file); code != 1 || !strings.Contains(errs, "for a sheet") {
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

// collect --all asks for the devices the schedule collects from, as its help says: collection on
// and not planned. Collecting by hand also clears a credential's refusals, so asking for every
// device would try a paused password on devices nobody meant to reach.
func TestCollectAllTakesWhatTheScheduleTakes(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	col := &fakeCollector{}
	url := serverWith(t, col)
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", url); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	c, err := loadClient()
	if err != nil {
		t.Fatal(err)
	}
	// Collection on for two active devices and a planned one; the example has it off for all.
	var page struct {
		Items []struct {
			ID      int64  `json:"id"`
			Name    string `json:"name"`
			Version int64  `json:"version"`
		} `json:"items"`
	}
	if _, err := c.do("GET", "/devices?limit=500", nil, &page); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"cn001": true, "cn002": true}
	var items []map[string]int64
	byID := map[int64]string{}
	for _, d := range page.Items {
		byID[d.ID] = d.Name
		if want[d.Name] || d.Name == "cn-new1" {
			items = append(items, map[string]int64{"id": d.ID, "version": d.Version})
		}
	}
	if len(items) != 3 {
		t.Fatalf("the example has %d of cn001, cn002 and cn-new1", len(items))
	}
	if _, err := c.do("POST", "/devices/bulk", map[string]any{"items": items, "set": map[string]any{"collect_enabled": true}}, nil); err != nil {
		t.Fatal(err)
	}

	out, errs, code := cli(t, "", "collect", "--all")
	ids, _ := col.asked()
	got := map[string]bool{}
	for _, id := range ids {
		got[byID[id]] = true
	}
	if code != 0 || len(ids) != 2 || !got["cn001"] || !got["cn002"] || !strings.Contains(out, "Collecting from 2 devices") {
		t.Fatalf("collect --all: %d %s %s; asked for %d devices: %v", code, out, errs, len(ids), got)
	}
	// Named, a device is collected from whatever its settings: that is what naming it is for.
	if _, errs, code := cli(t, "", "collect", "cn-new2"); code != 0 {
		t.Fatalf("collect cn-new2: %d %s", code, errs)
	}
	if ids, _ := col.asked(); len(ids) != 1 || byID[ids[0]] != "cn-new2" {
		t.Fatalf("collect cn-new2 asked for %v", ids)
	}
}

// A saved sign-in that is already there, readable by others, is not where the new token goes:
// os.WriteFile keeps the mode of a file that exists, and the token was left 0644.
func TestLoginSavesTheTokenForTheUserOnly(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	url := server(t)
	p, _ := clientConfigPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", url); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	fi, err := os.Stat(p)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the saved sign-in with a token in it: %v %v", fi.Mode(), err)
	}
	if b, _ := os.ReadFile(p); !strings.Contains(string(b), `"token": "dcs_`) {
		t.Fatalf("no token saved: %s", b)
	}
	// Nothing is left beside it.
	if left, _ := os.ReadDir(filepath.Dir(p)); len(left) != 1 {
		t.Fatalf("files beside the saved sign-in: %v", left)
	}
}

// The saved token goes to the server it was made on and to no other; a file that is not JSON is
// said to be that; a device is named in any case and collected from once; and what is written to
// with --out stays what it is.
func TestClientEdges(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	col := &fakeCollector{}
	url := serverWith(t, col)
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", url); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	asked := false
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked = true }))
	defer other.Close()
	t.Setenv("DCIMSUM_SERVER", other.URL)
	if _, errs, code := cli(t, "", "devices"); code != 1 || asked || !strings.Contains(errs, "DCIMSUM_TOKEN") {
		t.Fatalf("the saved token went to another server: %v, %d %s", asked, code, errs)
	}
	// The same server written with a slash is the same server.
	t.Setenv("DCIMSUM_SERVER", url+"/")
	if _, errs, code := cli(t, "", "devices"); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	t.Setenv("DCIMSUM_SERVER", "")

	out, errs, code := cli(t, "", "collect", "cn007", "CN007", "cn008")
	ids, _ := col.asked()
	if code != 0 || len(ids) != 2 || !strings.Contains(out, "from 2 devices") {
		t.Fatalf("%d %s %s %v", code, out, errs, ids)
	}

	dir := t.TempDir()
	for text, want := range map[string]string{"": "it is empty", "{\n\"sites\": [\n}": "line 3", "not json": "line 1"} {
		file := filepath.Join(dir, "bad.json")
		os.WriteFile(file, []byte(text), 0o600)
		if _, errs, code := cli(t, "", "import", file); code != 1 || !strings.Contains(errs, want) || strings.Contains(errs, "MarshalJSON") {
			t.Fatalf("%q: %d %s", text, code, errs)
		}
	}
	// With a byte order mark, as some editors save it.
	whole := filepath.Join(dir, "whole.json")
	if _, errs, code := cli(t, "", "export", "--out", whole); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	b, _ := os.ReadFile(whole)
	os.WriteFile(whole, append([]byte("\xef\xbb\xbf"), b...), 0o600)
	if _, errs, code := cli(t, "", "import", whole); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}

	// A link stays a link, and what it leads to is written.
	link := filepath.Join(dir, "latest.json")
	if err := os.Symlink(whole, link); err != nil {
		t.Fatal(err)
	}
	if _, errs, code := cli(t, "", "export", "--out", link); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the link was replaced: %v %v", fi, err)
	}
	if now, _ := os.ReadFile(whole); !bytes.Equal(now, b) && bytes.HasPrefix(now, []byte("\xef\xbb\xbf")) {
		t.Fatal("what the link leads to was not written")
	}
	// A device is written to, not replaced. A link to one, so that a failure replaces the link.
	null := filepath.Join(dir, "null")
	if err := os.Symlink("/dev/null", null); err != nil {
		t.Fatal(err)
	}
	if _, errs, code := cli(t, "", "export", "--out", null); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	if fi, err := os.Stat(null); err != nil || fi.Mode()&os.ModeDevice == 0 {
		t.Fatalf("the device was replaced: %v %v", fi, err)
	}
}

// A server that sends elsewhere does not get the token there, nor the password of a sign-in.
func TestClientFollowsNoRedirect(t *testing.T) {
	ownConfig(t)
	var got []string
	there := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.Header.Get("Authorization")+string(b))
	}))
	defer there.Close()
	here := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, there.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer here.Close()
	t.Setenv("DCIMSUM_SERVER", here.URL)
	t.Setenv("DCIMSUM_TOKEN", "dcs_secret")
	if _, errs, code := cli(t, "", "devices"); code != 1 || !strings.Contains(errs, "sends to another address") {
		t.Errorf("%d %s", code, errs)
	}
	if _, errs, code := cli(t, "hunter2\n", "login", "--user", "admin", here.URL); code != 1 {
		t.Errorf("%d %s", code, errs)
	}
	if len(got) != 0 {
		t.Errorf("sent on: %q", got)
	}
}

// What is saved does not go through a link someone left under a name it could be known to use.
func TestSaveToIgnoresAPlantedLink(t *testing.T) {
	dir := t.TempDir()
	other, dst := filepath.Join(dir, "other"), filepath.Join(dir, "list.csv")
	if err := os.WriteFile(other, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, dst+".part"); err != nil {
		t.Fatal(err)
	}
	err := saveTo(dst, io.Discard, func(w io.Writer) error { _, err := io.WriteString(w, "list"); return err })
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(other); string(b) != "mine" {
		t.Errorf("the file the link leads to holds %q", b)
	}
	if b, _ := os.ReadFile(dst); string(b) != "list" {
		t.Errorf("%q", b)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".list*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

// full is a disk without room.
type full struct{}

func (full) Write([]byte) (int, error) { return 0, errors.New("no space left on device") }

// What could not be printed is not done, whatever the command: a script that keeps the output in a file is told.
func TestNoRoomForTheOutput(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"help"}, {"licenses"}} {
		var errs bytes.Buffer
		if code := run(args, strings.NewReader(""), full{}, &errs); code != 1 || !strings.Contains(errs.String(), "no space left") {
			t.Errorf("%v: %d %s", args, code, errs.String())
		}
	}
}
