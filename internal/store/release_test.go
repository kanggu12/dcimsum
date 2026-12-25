package store

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// What becomes of a database that a release in use made, with the example data center in it and
// what the release collected from the example's machines. test/upgrade.sh builds the release and
// this build, and gives their binaries; without them the test is left out.

// running is a dcimsum binary serving a data folder, and the way to ask it.
type running struct {
	t      *testing.T
	cmd    *exec.Cmd
	base   string
	client *http.Client
	csrf   string
	log    bytes.Buffer
}

// serve starts a binary on a data folder, with the database at where when it is on a server, and
// waits until it answers. The cookies are kept from one binary to the next, as a browser does.
func serve(t *testing.T, binary, dir, where string, jar http.CookieJar) *running {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	r := &running{t: t, base: "http://" + addr + "/api/v1", client: &http.Client{Jar: jar, Timeout: time.Minute}}
	r.cmd = exec.Command(binary, "serve", "--data", dir, "--listen", addr)
	// dcimsum refuses a setting of its own it does not know, and the tests' are not its.
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "DCIMSUM_") {
			r.cmd.Env = append(r.cmd.Env, kv)
		}
	}
	// where is the database's address already: asked for again by it, storetest would make
	// another database for it.
	if storetest.Server() {
		r.cmd.Env = append(r.cmd.Env, "DCIMSUM_DATABASE_URL="+where)
	}
	r.cmd.Stdout, r.cmd.Stderr = &r.log, &r.log
	if err := r.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if r.cmd.ProcessState == nil {
			r.cmd.Process.Kill()
			r.cmd.Wait()
		}
	})
	for range 300 {
		if res, err := http.Get(r.base + "/health"); err == nil {
			res.Body.Close()
			return r
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("%s did not answer:\n%s", binary, r.log.String())
	return nil
}

// call sends a request with a body of JSON, and reads the answer's into out.
func (r *running) call(method, path string, body, out any) {
	r.t.Helper()
	var in io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		in = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, r.base+path, in)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", r.csrf)
	res, err := r.client.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer res.Body.Close()
	got, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 300 {
		r.t.Fatalf("%s %s: %d %s\n%s", method, path, res.StatusCode, got, r.log.String())
	}
	if out != nil {
		if err := json.Unmarshal(got, out); err != nil {
			r.t.Fatalf("%s %s: %v", method, path, err)
		}
	}
}

// signIn reads the token that guards the writes of the session the cookies have.
func (r *running) signIn() {
	r.t.Helper()
	var me struct{ CSRF string }
	r.call(http.MethodGet, "/auth/me", nil, &me)
	r.csrf = me.CSRF
}

// stop ends the server as a service manager does, and waits for it.
func (r *running) stop() {
	r.t.Helper()
	r.cmd.Process.Signal(syscall.SIGTERM)
	if err := r.cmd.Wait(); err != nil {
		r.t.Fatalf("it did not stop cleanly: %v\n%s", err, r.log.String())
	}
}

// total is how many things a list has.
func (r *running) total(path string) int64 {
	r.t.Helper()
	var page struct{ Total int64 }
	r.call(http.MethodGet, path, nil, &page)
	return page.Total
}

func TestUpgradeFromRelease(t *testing.T) {
	release, build := os.Getenv("DCIMSUM_RELEASE_BINARY"), os.Getenv("DCIMSUM_BINARY")
	if release == "" || build == "" {
		t.Skip("test/upgrade.sh gives the binaries of a release and of this build")
	}
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "data")
	where := storetest.Where(t, filepath.Join(dir, "dcimsum.db"))
	jar, _ := cookiejar.New(nil)

	// The release set up as a person would, starting with the example, and left to collect from
	// its machines for a while.
	old := serve(t, release, dir, where, jar)
	code, err := os.ReadFile(filepath.Join(dir, "setup-code"))
	if err != nil {
		t.Fatal(err)
	}
	old.call(http.MethodPost, "/setup/admin", map[string]string{"code": strings.TrimSpace(string(code)), "username": "admin", "password": "correct horse battery"}, nil)
	old.signIn()
	old.call(http.MethodPut, "/setup/install", map[string]string{"name": "Upgrade", "timezone": "Asia/Seoul"}, nil)
	old.call(http.MethodPost, "/setup/finish", map[string]string{"start": "example"}, nil)
	time.Sleep(8 * time.Second)
	devices, racks, cables := old.total("/devices?limit=1"), old.total("/racks"), old.total("/cables?limit=1")
	old.stop()
	if devices < 50 || racks < 10 || cables < 10 {
		t.Fatalf("the example of the release: %d devices, %d racks, %d cables", devices, racks, cables)
	}

	// Every row of every table it had, before and after this build's migrations.
	s, err := OpenAsIs(ctx, where)
	if err != nil {
		t.Fatal(err)
	}
	was, _ := s.SchemaVersion(ctx)
	had := schemaOf(t, s)
	before := everything(t, s, had)
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	now, _ := s.SchemaVersion(ctx)
	after := everything(t, s, had)
	s.Close()
	delete(before, "meta")
	delete(after, "meta")
	if now <= was {
		t.Errorf("the schema was %d and is %d", was, now)
	}
	for table, rows := range before {
		if !reflect.DeepEqual(rows, after[table]) {
			t.Errorf("%s: %d rows were, %d are, and not the same", table, len(rows), len(after[table]))
		}
	}
	for _, table := range []string{"facts", "runs", "audit", "example_items"} {
		if len(before[table]) == 0 {
			t.Errorf("the release left nothing in %s to keep", table)
		}
	}
	t.Logf("schema %d to %d, %d tables, %d devices, %d facts", was, now, len(before), len(before["devices"]), len(before["facts"]))

	// This build serves what the release left, in the same session, and the example still goes as
	// a whole, made by the release as it was.
	cur := serve(t, build, dir, where, jar)
	cur.signIn()
	if n := cur.total("/devices?limit=1"); n != devices {
		t.Errorf("%d devices, the release had %d", n, devices)
	}
	var w struct{ Months []struct{ Devices int64 } }
	cur.call(http.MethodGet, "/warranties", nil, &w)
	// The example of a release that had spare parts has some.
	if n := cur.total("/spares"); n != int64(len(before["spares"])) || len(w.Months) != 12 {
		t.Errorf("the new parts: %+v", w)
	}
	cur.call(http.MethodPost, "/example/remove", nil, nil)
	if n := cur.total("/devices?limit=1"); n != 0 {
		t.Errorf("%d devices after the example was taken out", n)
	}
	cur.stop()
}
