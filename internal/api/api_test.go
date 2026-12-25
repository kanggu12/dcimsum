package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/backup"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/netboxes"
	"github.com/kanggu12/dcimsum/internal/settings"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// env is a server on a new database.
type env struct {
	t   *testing.T
	srv *Server
	ts  *httptest.Server
	st  *store.Store
}

const testCode = "k7m2-x9qd-4hrt-0bvn-c3ws"

// A plan's save tells every open page of each thing it moved, not only of the room: a page that
// shows the floor objects listens for room_object events and missed a move saved with the plan.
func TestLayoutTellsWhatMoved(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	a.do("POST", "/sites", map[string]any{"name": "Main"}).want(t, 201)
	a.do("POST", "/rooms", map[string]any{"site_id": 1, "name": "Hall", "width_mm": 10000, "depth_mm": 8000}).want(t, 201)
	a.do("POST", "/racks", map[string]any{"room_id": 1, "name": "A01", "x_mm": 0, "y_mm": 0}).want(t, 201)
	a.do("POST", "/room-objects", map[string]any{"room_id": 1, "kind": "column", "x_mm": 3000, "y_mm": 3000, "w_mm": 600, "d_mm": 600}).want(t, 201)
	got, stop := e.srv.events.Subscribe()
	defer stop()
	moves := []map[string]any{
		{"entity": "rack", "id": 1, "version": 1, "x_mm": 1200, "y_mm": 0, "rotation": 0},
		{"entity": "room_object", "id": 1, "version": 1, "x_mm": 1200, "y_mm": 4200, "rotation": 0},
	}
	a.do("POST", "/rooms/1/layout", map[string]any{"moves": moves}).want(t, 200)
	seen := map[string]bool{}
	for len(got) > 0 {
		ev := <-got
		seen[fmt.Sprintf("%s %d", ev.Entity, ev.ID)] = true
	}
	for _, want := range []string{"room 1", "rack 1", "room_object 1"} {
		if !seen[want] {
			t.Errorf("no event for %s after the plan was saved; heard %v", want, seen)
		}
	}
}

// The page of all rooms asks for the floor objects of every room at once, the plan for its own.
func TestRoomObjectsOfEveryRoom(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	a.do("POST", "/sites", map[string]any{"name": "Main"}).want(t, 201)
	for i, name := range []string{"Hall A", "Hall B"} {
		a.do("POST", "/rooms", map[string]any{"site_id": 1, "name": name, "width_mm": 10000, "depth_mm": 8000}).want(t, 201)
		a.do("POST", "/room-objects", map[string]any{"room_id": i + 1, "kind": "column", "x_mm": 3000, "y_mm": 3000, "w_mm": 600, "d_mm": 600}).want(t, 201)
	}
	for path, want := range map[string]int{"/room-objects": 2, "/room-objects?room_id=2": 1} {
		if items := a.do("GET", path, nil).want(t, 200).body["items"].([]any); len(items) != want {
			t.Errorf("%s: %d objects, want %d", path, len(items), want)
		}
	}
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	return newEnvOn(t, dir, storetest.Where(t, filepath.Join(dir, "dcimsum.db")))
}

// newEnvOn is one whose database is at the address given.
func newEnvOn(t *testing.T, dir, where string) *env {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, where)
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
	srv, h := New(Config{Version: "test", SetupCode: testCode}, Deps{Store: st, Vault: v, Jobs: jm, Events: ev, Settings: sc, Log: log,
		NetBoxes: netboxes.New(netboxes.Options{Store: st, Vault: v, Jobs: jm, Events: ev, Log: log, ThisHost: true}),
		Backups:  backup.NewKeeper(st, dir, "--data "+dir, sc, log, func() {})})
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return &env{t: t, srv: srv, ts: ts, st: st}
}

// client is a browser or a script talking to the server.
type client struct {
	e     *env
	http  *http.Client
	csrf  string
	token string
}

func (e *env) client() *client {
	jar, _ := cookiejar.New(nil)
	return &client{e: e, http: &http.Client{Jar: jar}}
}

// reply is an answer.
type reply struct {
	status int
	header http.Header
	body   map[string]any
	raw    []byte
}

// do sends a request; headers are name, value pairs.
func (c *client) do(method, path string, body any, headers ...string) reply {
	c.e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.e.ts.URL+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	r := reply{status: res.StatusCode, header: res.Header, raw: raw}
	json.Unmarshal(raw, &r.body)
	return r
}

// want fails the test unless the answer has a status and, when given, a code.
func (r reply) want(t *testing.T, status int, code ...string) reply {
	t.Helper()
	if r.status != status {
		t.Fatalf("status %d, want %d: %s", r.status, status, r.raw)
	}
	if len(code) > 0 && r.body["code"] != code[0] {
		t.Fatalf("code %v, want %s: %s", r.body["code"], code[0], r.raw)
	}
	return r
}

// setup makes the first admin and finishes setup; the client is signed in as that admin.
func (e *env) setup() *client {
	c := e.client()
	r := c.do("POST", "/setup/admin", map[string]any{"code": testCode, "username": "admin", "password": "correct horse battery"}).want(e.t, 200)
	c.csrf = r.body["csrf"].(string)
	c.do("PUT", "/setup/install", map[string]any{"name": "Lab", "timezone": "Asia/Seoul"}).want(e.t, 200)
	c.do("POST", "/setup/finish", map[string]any{"start": "empty"}).want(e.t, 200)
	return c
}

// user makes a user with a role and returns a client signed in as them.
func (e *env) user(adminC *client, name, role string) *client {
	adminC.do("POST", "/users", map[string]any{"username": name, "password": "a long password", "role": role}).want(e.t, 201)
	c := e.client()
	r := c.do("POST", "/auth/login", map[string]any{"username": name, "password": "a long password"}).want(e.t, 200)
	c.csrf = r.body["csrf"].(string)
	return c
}

// TestPublicOperationsAreExactlyListed: every operation says what role it needs, and the ones
// that need none are exactly the listed ones. The earlier tool let anyone make an admin token
// because its open paths were matched by prefix.
func TestPublicOperationsAreExactlyListed(t *testing.T) {
	e := newEnv(t)
	var open []string
	for path, item := range e.srv.API().OpenAPI().Paths {
		for _, o := range []*huma.Operation{item.Get, item.Put, item.Post, item.Delete, item.Patch, item.Head, item.Options} {
			if o == nil {
				continue
			}
			role, _ := o.Metadata["role"].(string)
			if !slices.Contains([]string{public, viewer, operator, admin}, role) {
				t.Errorf("%s %s has no access rule", o.Method, path)
			}
			if role == public {
				open = append(open, o.OperationID)
			}
		}
	}
	slices.Sort(open)
	want := []string{"finishOpenID", "finishSAML", "getHealth", "getInfo", "getSAMLMetadata", "getSetup", "linkGateway", "login", "readCalendar", "setupAdmin", "startOpenID", "startSAML", "takeSAML"}
	if !slices.Equal(open, want) {
		t.Fatalf("public operations are %v, want %v", open, want)
	}
	// And they really answer without signing in, while one that is not public does not.
	c := e.client()
	c.do("GET", "/info", nil).want(t, 200)
	c.do("GET", "/health", nil).want(t, 200)
	c.do("GET", "/setup", nil).want(t, 200)
	c.do("GET", "/devices", nil).want(t, 401, "unauthorized")
	c.do("POST", "/tokens", map[string]any{"name": "x", "scope": "admin"}).want(t, 401)
}

func TestSetup(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	if r := c.do("GET", "/setup", nil).want(t, 200); r.body["step"] != "admin" || r.body["code_required"] != true {
		t.Fatalf("a new installation: %s", r.raw)
	}
	// A wrong code makes nobody admin.
	c.do("POST", "/setup/admin", map[string]any{"code": "guess", "username": "admin", "password": "correct horse battery"}).want(t, 422, "setup_code")
	// A short password is refused before anything is made.
	c.do("POST", "/setup/admin", map[string]any{"code": testCode, "username": "admin", "password": "short"}).want(t, 422, "weak")
	// The code as typed off a console: upper case, spaces for dashes, an O for the zero.
	r := c.do("POST", "/setup/admin", map[string]any{"code": "K7M2 X9QD 4HRT OBVN C3WS", "username": "admin", "password": "correct horse battery"}).want(t, 200)
	c.csrf = r.body["csrf"].(string)
	// The code does not work twice.
	e.client().do("POST", "/setup/admin", map[string]any{"code": testCode, "username": "evil", "password": "correct horse battery"}).want(t, 410, "setup_done")
	// The steps go on from where they are.
	if r := c.do("GET", "/setup", nil).want(t, 200); r.body["step"] != "install" {
		t.Fatalf("after the admin: %s", r.raw)
	}
	c.do("PUT", "/setup/install", map[string]any{"name": "Lab", "timezone": "Mars/Base"}).want(t, 422)
	c.do("PUT", "/setup/install", map[string]any{"name": "Lab", "timezone": "Asia/Seoul"}).want(t, 200)
	c.do("POST", "/setup/finish", map[string]any{"start": "empty"}).want(t, 200)
	if r := c.do("GET", "/info", nil).want(t, 200); r.body["name"] != "Lab" || r.body["setup_done"] != true {
		t.Fatalf("info after setup: %s", r.raw)
	}
	c.do("POST", "/setup/finish", map[string]any{"start": "empty"}).want(t, 410, "setup_done")
}

func TestRolesAndCSRF(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	v := e.user(a, "val", "viewer")
	o := e.user(a, "otto", "operator")
	site := map[string]any{"name": "Main"}
	v.do("GET", "/sites", nil).want(t, 200)
	v.do("POST", "/sites", site).want(t, 403, "forbidden")
	o.do("POST", "/sites", site).want(t, 201)
	// Deleting a site is for admins.
	o.do("DELETE", "/sites/1", nil, "If-Match", `"1"`).want(t, 403)
	o.do("GET", "/users", nil).want(t, 403)
	// A write with the cookie but without the CSRF header is refused.
	saved := o.csrf
	o.csrf = ""
	o.do("POST", "/sites", map[string]any{"name": "Other"}).want(t, 403, "csrf")
	o.csrf = "wrong"
	o.do("POST", "/sites", map[string]any{"name": "Other"}).want(t, 403, "csrf")
	o.csrf = saved
	// Reading needs no CSRF header.
	o.csrf = ""
	o.do("GET", "/sites", nil).want(t, 200)
}

func TestTokens(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	o := e.user(a, "otto", "operator")
	// No more rights than the maker.
	o.do("POST", "/tokens", map[string]any{"name": "too much", "scope": "admin"}).want(t, 422, "too_high")
	r := o.do("POST", "/tokens", map[string]any{"name": "script", "scope": "operator"}).want(t, 201)
	text := r.body["text"].(string)
	if !strings.HasPrefix(text, "dcs_") {
		t.Fatalf("token text %q", text)
	}
	tok := e.client()
	tok.token = text
	// A token needs no CSRF header and no cookie.
	tok.do("POST", "/sites", map[string]any{"name": "By script"}).want(t, 201)
	// A token cannot make tokens or change the password.
	tok.do("POST", "/tokens", map[string]any{"name": "more", "scope": "viewer"}).want(t, 403)
	tok.do("PUT", "/auth/password", map[string]any{"current": "a long password", "new": "another long one"}).want(t, 403)
	// When the maker becomes a viewer, the token is a viewer's token at once.
	users := a.do("GET", "/users", nil).want(t, 200).body["items"].([]any)
	var otto map[string]any
	for _, u := range users {
		if u.(map[string]any)["username"] == "otto" {
			otto = u.(map[string]any)
		}
	}
	id := itoa(int(otto["id"].(float64)))
	a.do("PUT", "/users/"+id, map[string]any{"display_name": "", "role": "viewer", "disabled": false}, "If-Match", `"`+itoa(int(otto["version"].(float64)))+`"`).want(t, 200)
	tok.do("POST", "/sites", map[string]any{"name": "Not any more"}).want(t, 403)
	tok.do("GET", "/sites", nil).want(t, 200)
	// A revoked token is told so.
	tid := itoa(int(r.body["token"].(map[string]any)["id"].(float64)))
	o.do("DELETE", "/tokens/"+tid, nil).want(t, 204)
	tok.do("GET", "/sites", nil).want(t, 401)
	// A made-up token is refused the same way as an unknown one.
	tok.token = "dcs_abcdefghij_" + strings.Repeat("A", 43)
	tok.do("GET", "/sites", nil).want(t, 401)
}

func TestVersionsAndConflicts(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	r := a.do("POST", "/sites", map[string]any{"name": "Main"}).want(t, 201)
	if r.header.Get("ETag") != `"1"` {
		t.Fatalf("ETag %q", r.header.Get("ETag"))
	}
	// No If-Match: 428, not a silent overwrite.
	a.do("PUT", "/sites/1", map[string]any{"name": "Main", "description": "x"}).want(t, 428, "precondition_required")
	a.do("PUT", "/sites/1", map[string]any{"name": "Main", "description": "x"}, "If-Match", `"1"`).want(t, 200)
	// From the old version: 409 with the thing as it is now.
	r = a.do("PUT", "/sites/1", map[string]any{"name": "Main", "description": "y"}, "If-Match", `"1"`).want(t, 409, "version_conflict")
	if cur := r.body["current"].(map[string]any); cur["description"] != "x" || cur["version"].(float64) != 2 {
		t.Fatalf("current: %v", cur)
	}
	// A name in use: 409 naming the field.
	r = a.do("POST", "/sites", map[string]any{"name": "main"}).want(t, 409, "taken")
	if f := r.body["fields"].([]any)[0].(map[string]any); f["field"] != "name" {
		t.Fatalf("fields: %v", r.body["fields"])
	}
	// A site with a room is not deleted, and the room is named.
	a.do("POST", "/rooms", map[string]any{"site_id": 1, "name": "Hall", "width_mm": 10000, "depth_mm": 8000}).want(t, 201)
	r = a.do("DELETE", "/sites/1", nil, "If-Match", `"2"`).want(t, 409, "in_use")
	if b := r.body["blockers"].([]any)[0].(map[string]any); b["name"] != "Hall" {
		t.Fatalf("blockers: %v", r.body["blockers"])
	}
	// A field that is not in the input is refused, so that a typo is not silently ignored.
	a.do("POST", "/sites", map[string]any{"name": "B", "descripton": "typo"}).want(t, 422, "invalid")
	// Every change is in the audit log, with who made it.
	audit := a.do("GET", "/audit?entity=site", nil).want(t, 200).body["items"].([]any)
	if len(audit) != 2 || audit[0].(map[string]any)["actor"] != "admin" {
		t.Fatalf("audit: %v", audit)
	}
}

func TestLoginLimit(t *testing.T) {
	e := newEnv(t)
	e.setup()
	c := e.client()
	bad := map[string]any{"username": "admin", "password": "not the password"}
	c.do("POST", "/auth/login", bad).want(t, 401, "bad_login")
	c.do("POST", "/auth/login", bad).want(t, 401, "bad_login")
	r := c.do("POST", "/auth/login", bad).want(t, 429, "too_many_attempts")
	if r.header.Get("Retry-After") == "" {
		t.Fatal("no Retry-After")
	}
	// Even the right password waits.
	c.do("POST", "/auth/login", map[string]any{"username": "admin", "password": "correct horse battery"}).want(t, 429)
	// An unknown user gets the same answer as a wrong password.
	e.client().do("POST", "/auth/login", map[string]any{"username": "nobody", "password": "whatever it is"}).want(t, 401, "bad_login")
}

func TestLastAdmin(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	me := a.do("GET", "/auth/me", nil).want(t, 200)
	ver := me.header.Get("ETag")
	a.do("PUT", "/users/1", map[string]any{"display_name": "", "role": "operator", "disabled": false}, "If-Match", ver).want(t, 409, "last_admin")
	a.do("DELETE", "/users/1", nil, "If-Match", ver).want(t, 409, "self")
}

// A device's on-by-default switches turned off stay off, on create and on replace; left out,
// they are on.
func TestDeviceSwitchesStayOff(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	off := map[string]any{"name": "pdu1", "kind": "pdu", "full_depth": false, "collect_enabled": false}
	r := a.do("POST", "/devices", off).want(t, 201)
	if r.body["full_depth"] != false || r.body["collect_enabled"] != false {
		t.Fatalf("false became true: %s", r.raw)
	}
	off["description"] = "rear"
	r = a.do("PUT", fmt.Sprintf("/devices/%v", r.body["id"]), off, "If-Match", r.header.Get("ETag")).want(t, 200)
	if r.body["full_depth"] != false || r.body["collect_enabled"] != false {
		t.Fatalf("false became true on replace: %s", r.raw)
	}
	delete(off, "full_depth")
	r = a.do("PUT", fmt.Sprintf("/devices/%v", r.body["id"]), off, "If-Match", r.header.Get("ETag")).want(t, 200)
	if r.body["full_depth"] != true || r.body["collect_enabled"] != false {
		t.Fatalf("left out on replace: %s", r.raw)
	}
}

// A device of no height keeps it through the API, alone and in a batch, and says so when read;
// with the height left out it is 1 unit high.
func TestDeviceOfNoHeight(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	pdu := map[string]any{"name": "pdu1", "kind": "pdu", "height_u": 0}
	r := a.do("POST", "/devices", pdu).want(t, 201)
	path := fmt.Sprintf("/devices/%v", r.body["id"])
	if r.body["height_u"] != float64(0) {
		t.Fatalf("made with no height: %s", r.raw)
	}
	// It stands along the rack and is in no unit: one that is sent is not kept.
	a.do("POST", "/sites", map[string]any{"name": "Main"}).want(t, 201)
	a.do("POST", "/rooms", map[string]any{"site_id": 1, "name": "Hall", "width_mm": 10000, "depth_mm": 8000}).want(t, 201)
	a.do("POST", "/racks", map[string]any{"room_id": 1, "name": "A01", "x_mm": 0, "y_mm": 0}).want(t, 201)
	stood := a.do("POST", "/devices", map[string]any{"name": "pdu0", "kind": "pdu", "height_u": 0, "rack_id": 1, "position_u": 5}).want(t, 201)
	if stood.body["position_u"] != nil || stood.body["rack_id"] != float64(1) {
		t.Fatalf("a unit for a device of no height: %s", stood.raw)
	}
	pdu["description"] = "left side"
	r = a.do("PUT", path, pdu, "If-Match", r.header.Get("ETag")).want(t, 200)
	if r.body["height_u"] != float64(0) {
		t.Fatalf("replaced with no height: %s", r.raw)
	}
	a.do("POST", "/devices/batch", map[string]any{"items": []map[string]any{{"name": "pdu2", "kind": "pdu", "height_u": 0}, {"name": "pdu3", "kind": "pdu"}}}).want(t, 201)
	for name, want := range map[string]float64{"pdu2": 0, "pdu3": 1} {
		got := a.do("GET", "/devices?q="+name, nil).want(t, 200)
		if d := got.body["items"].([]any)[0].(map[string]any); d["height_u"] != want {
			t.Fatalf("%s is %v units high, not %v", name, d["height_u"], want)
		}
	}
}

// Devices are deleted together or not at all, and their cables only when told to.
func TestDeleteManyDevices(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	made := a.do("POST", "/devices/batch", map[string]any{"items": []map[string]any{{"name": "n1", "kind": "server"}, {"name": "n2", "kind": "server"}, {"name": "n3", "kind": "server"}}}).want(t, 201)
	item := func(i int) map[string]any {
		d := made.body["items"].([]any)[i].(map[string]any)
		return map[string]any{"id": d["id"], "version": d["version"]}
	}
	left := func(want int) {
		t.Helper()
		if n := len(a.do("GET", "/devices", nil).want(t, 200).body["items"].([]any)); n != want {
			t.Fatalf("%d devices left, not %d", n, want)
		}
	}
	id := func(i int) any { return item(i)["id"] }
	a.do("POST", "/cables", map[string]any{"a": map[string]any{"device_id": id(0), "port": "eth0"}, "b": map[string]any{"device_id": id(1), "port": "eth0"}}).want(t, 201)
	// One cable between two of them is named once.
	r := a.do("POST", "/devices/delete", map[string]any{"items": []any{item(0), item(1), item(2)}}).want(t, 409, "in_use")
	if n := len(r.body["blockers"].([]any)); n != 1 {
		t.Fatalf("%d in the way: %s", n, r.raw)
	}
	old := item(2)
	old["version"] = 99
	a.do("POST", "/devices/delete", map[string]any{"items": []any{item(0), old}, "with_cables": true}).want(t, 409, "version_conflict")
	left(3)
	a.do("POST", "/devices/delete", map[string]any{"items": []any{item(0), item(1), item(0)}, "with_cables": true}).want(t, 204)
	left(1)
	if n := len(a.do("GET", "/cables", nil).want(t, 200).body["items"].([]any)); n != 0 {
		t.Fatalf("%d cables left", n)
	}
	// The log names them, and has each as it was.
	log := a.do("GET", "/audit?action=device.delete", nil).want(t, 200)
	entry := log.body["items"].([]any)[0].(map[string]any)
	full := a.do("GET", fmt.Sprintf("/audit/%v", entry["id"]), nil).want(t, 200)
	if b, _ := full.body["before"].([]any); len(b) != 2 || !strings.Contains(string(full.raw), `"n2"`) {
		t.Fatalf("the log: %s", full.raw)
	}
}

// The same private address can be two machines behind two different jump hosts; reached the
// same way, it is one.
func TestSameAddressBehindTwoPaths(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	cred := a.do("POST", "/credentials", map[string]any{"name": "jump", "kind": "ssh_password", "username": "ops", "secret": "pw"}).want(t, 201)
	cid := cred.body["id"]
	p1 := a.do("POST", "/access-paths", map[string]any{"name": "east", "hops": []map[string]any{{"host": "198.51.100.1", "credential_id": cid}}}).want(t, 201)
	p2 := a.do("POST", "/access-paths", map[string]any{"name": "west", "hops": []map[string]any{{"host": "198.51.100.2", "credential_id": cid}}}).want(t, 201)
	a.do("POST", "/devices", map[string]any{"name": "east-node", "kind": "server", "host_ip": "10.0.0.5", "access_path_id": p1.body["id"]}).want(t, 201)
	a.do("POST", "/devices", map[string]any{"name": "west-node", "kind": "server", "host_ip": "10.0.0.5", "access_path_id": p2.body["id"]}).want(t, 201)
	a.do("POST", "/devices", map[string]any{"name": "here", "kind": "server", "host_ip": "10.0.0.5"}).want(t, 201)
	r := a.do("POST", "/devices", map[string]any{"name": "east-again", "kind": "server", "host_ip": "10.0.0.5", "access_path_id": p1.body["id"]}).want(t, 409, "taken")
	if r.body["field"] != "host_ip" && !strings.Contains(string(r.raw), "host_ip") {
		t.Fatalf("the field taken: %s", r.raw)
	}
	a.do("POST", "/devices", map[string]any{"name": "here-again", "kind": "server", "host_ip": "10.0.0.5"}).want(t, 409, "taken")
	// A device says the names of both its paths: the operating system's and the BMC's.
	both := a.do("POST", "/devices", map[string]any{"name": "split", "kind": "server", "host_ip": "10.0.0.6", "access_path_id": p1.body["id"],
		"bmc_address": "10.1.0.6", "bmc_access_path_id": p2.body["id"]}).want(t, 201)
	got := a.do("GET", fmt.Sprintf("/devices/%v", both.body["id"]), nil).want(t, 200)
	if got.body["access_path_name"] != "east" || got.body["bmc_access_path_name"] != "west" {
		t.Fatalf("path names: %s", got.raw)
	}
}

func TestDevicesAndLayout(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	a.do("POST", "/sites", map[string]any{"name": "Main"}).want(t, 201)
	a.do("POST", "/rooms", map[string]any{"site_id": 1, "name": "Hall", "width_mm": 10000, "depth_mm": 8000}).want(t, 201)
	a.do("POST", "/racks", map[string]any{"room_id": 1, "name": "A01", "x_mm": 0, "y_mm": 0}).want(t, 201)
	a.do("POST", "/racks", map[string]any{"room_id": 1, "name": "A02", "x_mm": 600, "y_mm": 0}).want(t, 201)
	d := map[string]any{"name": "node1", "kind": "server", "rack_id": 1, "position_u": 10, "height_u": 2}
	r := a.do("POST", "/devices", d).want(t, 201)
	if r.body["rack_name"] != "A01" || r.body["status"] != "active" || r.body["bmc_tls"] != "pin" {
		t.Fatalf("defaults: %s", r.raw)
	}
	if r.body["full_depth"] != true || r.body["collect_enabled"] != true {
		t.Fatalf("left out, full depth and collection are on: %s", r.raw)
	}
	d["name"] = "node2"
	d["position_u"] = 11
	r = a.do("POST", "/devices", d).want(t, 409, "overlap")
	if r.body["blockers"].([]any)[0].(map[string]any)["name"] != "node1" {
		t.Fatalf("overlap blockers: %s", r.raw)
	}
	a.do("POST", "/devices?force=true", d).want(t, 201)
	if r := a.do("GET", "/devices?rack=1&sort=-name", nil).want(t, 200); r.body["total"].(float64) != 2 || r.body["items"].([]any)[0].(map[string]any)["name"] != "node2" {
		t.Fatalf("list: %s", r.raw)
	}
	// A plan saves all moves or none.
	moves := []map[string]any{
		{"entity": "rack", "id": 1, "version": 1, "x_mm": 1200, "y_mm": 0, "rotation": 90},
		{"entity": "rack", "id": 2, "version": 9, "x_mm": 1800, "y_mm": 0, "rotation": 0},
	}
	a.do("POST", "/rooms/1/layout", map[string]any{"moves": moves}).want(t, 409, "version_conflict")
	if r := a.do("GET", "/racks/1", nil).want(t, 200); r.body["x_mm"].(float64) != 0 {
		t.Fatalf("a failed plan save moved a rack: %s", r.raw)
	}
	moves[1]["version"] = 1
	r = a.do("POST", "/rooms/1/layout", map[string]any{"moves": moves}).want(t, 200)
	if racks := r.body["racks"].([]any); racks[0].(map[string]any)["rotation"].(float64) != 90 {
		t.Fatalf("layout: %s", r.raw)
	}
	// The saved plan's record is named by its room and holds each thing moved.
	rec := a.do("GET", "/audit?limit=1", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)
	if rec["action"] != "room.layout" || rec["summary"] != "Hall" || rec["items"] != float64(2) {
		t.Fatalf("layout record: %v", rec)
	}
	// A bulk edit tried first changes nothing, then changes all.
	bulk := map[string]any{"items": []map[string]any{{"id": 1, "version": 1}, {"id": 2, "version": 1}},
		"set": map[string]any{"status": "offline", "tags_add": []string{"gpu"}}, "dry_run": true}
	r = a.do("POST", "/devices/bulk", bulk).want(t, 200)
	if len(r.body["items"].([]any)) != 2 {
		t.Fatalf("dry run: %s", r.raw)
	}
	if r := a.do("GET", "/devices/1", nil).want(t, 200); r.body["status"] != "active" {
		t.Fatal("a dry run changed a device")
	}
	bulk["dry_run"] = false
	a.do("POST", "/devices/bulk", bulk).want(t, 200)
	if r := a.do("GET", "/devices?tag=gpu&status=offline", nil).want(t, 200); r.body["total"].(float64) != 2 {
		t.Fatalf("after bulk: %s", r.raw)
	}
	// What many of one model weigh is given once, and 0 takes it away again.
	for _, kg := range []float64{28.6, 0} {
		items := []map[string]any{}
		for _, d := range a.do("GET", "/devices?tag=gpu", nil).want(t, 200).body["items"].([]any) {
			items = append(items, map[string]any{"id": d.(map[string]any)["id"], "version": d.(map[string]any)["version"]})
		}
		a.do("POST", "/devices/bulk", map[string]any{"items": items, "set": map[string]any{"weight_kg": kg}}).want(t, 200)
		got := a.do("GET", "/devices/1", nil).want(t, 200).body["weight_kg"]
		if kg > 0 && got != kg || kg == 0 && got != nil {
			t.Errorf("a weight of %v for many is %v", kg, got)
		}
	}
	// A device weighs something, and no more than a lorry does.
	for _, kg := range []float64{0, -1, 10001} {
		a.do("POST", "/devices", map[string]any{"name": "odd", "kind": "server", "weight_kg": kg}).want(t, 422, "invalid")
	}
}

func TestCredentials(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	r := a.do("POST", "/credentials", map[string]any{"name": "root pw", "kind": "ssh_password", "username": "root", "secret": "hunter2hunter2"}).want(t, 201)
	if r.body["has_secret"] != true || strings.Contains(string(r.raw), "hunter2") {
		t.Fatalf("credential answer: %s", r.raw)
	}
	// Not a private key: said at once.
	a.do("POST", "/credentials", map[string]any{"name": "key", "kind": "ssh_key", "username": "root", "secret": "not a key"}).want(t, 422)
	// The secret is not in the audit log either.
	audit := a.do("GET", "/audit?entity=credential", nil).want(t, 200)
	if strings.Contains(string(audit.raw), "hunter2") {
		t.Fatal("a secret is in the audit log")
	}
	// Replacing without a secret keeps the stored one.
	a.do("PUT", "/credentials/1", map[string]any{"name": "root password", "kind": "ssh_password", "username": "root"}, "If-Match", `"1"`).want(t, 200)
	sealed, err := e.st.CredentialSecret(context.Background(), e.st.Read(), 1)
	if err != nil || len(sealed) == 0 {
		t.Fatalf("the secret was dropped: %v", err)
	}
	got, err := e.srv.vault.OpenSecret(1, sealed)
	if err != nil || got.Secret != "hunter2hunter2" {
		t.Fatalf("stored secret %+v, %v", got, err)
	}
}

// TestOpenAPIIsCurrent: api/openapi.json, which the web client is generated from, is what the
// server declares. Write it again with scripts/gen-api.sh.
func TestOpenAPIIsCurrent(t *testing.T) {
	got, err := Describe()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("..", "..", "api", "openapi.json")
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v; write it with scripts/gen-api.sh", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("api/openapi.json is not what the server declares; write it again with scripts/gen-api.sh")
	}
}

// The description is served to anyone, signed in or not, as it is checked in: a script can read
// it before it has a token, and the README points people at it.
func TestOpenAPIIsServed(t *testing.T) {
	e := newEnv(t)
	r := e.client().do("GET", "/openapi.json", nil).want(t, 200)
	want, err := Describe()
	if err != nil {
		t.Fatal(err)
	}
	var got, exp any
	if err := json.Unmarshal(r.raw, &got); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	json.Unmarshal(want, &exp)
	if !reflect.DeepEqual(got, exp) {
		t.Fatal("GET /openapi.json is not the description the server declares")
	}
}

// A credential refused three times in a row on a device is listed as paused there, for the
// device page to say why the schedule stopped.
func TestPausedCredentials(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	cred := a.do("POST", "/credentials", map[string]any{"name": "ops", "kind": "ssh_password", "username": "ops", "secret": "pw"}).want(t, 201)
	dev := a.do("POST", "/devices", map[string]any{"name": "node", "kind": "server", "host_ip": "192.0.2.10"}).want(t, 201)
	id, cid := int64(dev.body["id"].(float64)), int64(cred.body["id"].(float64))
	path := fmt.Sprintf("/devices/%d/credentials", id)
	strike := func() {
		err := e.st.Write(context.Background(), func(tx *sql.Tx) error {
			_, err := e.st.AddAuthStrike(context.Background(), tx, id, cid)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	strike()
	strike()
	if r := a.do("GET", path, nil).want(t, 200); len(r.body["paused"].([]any)) != 0 {
		t.Fatalf("paused after two: %s", r.raw)
	}
	strike()
	r := a.do("GET", path, nil).want(t, 200)
	p := r.body["paused"].([]any)
	if len(p) != 1 || p[0].(map[string]any)["name"] != "ops" || p[0].(map[string]any)["failures"].(float64) != 3 {
		t.Fatalf("paused: %s", r.raw)
	}
}

// A sign-in with the old password that is under way while the password is changed does not
// leave a session behind: changing a password ends the others' sessions, these too.
func TestSignInWhilePasswordChanges(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	old := "correct horse battery"
	for i := range 6 {
		next := "another long one " + itoa(i)
		var mu sync.Mutex
		var in []*client
		var wg sync.WaitGroup
		for range 3 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				c := e.client()
				r := c.do("POST", "/auth/login", map[string]any{"username": "admin", "password": old})
				if r.status == 200 {
					mu.Lock()
					in = append(in, c)
					mu.Unlock()
				}
			}()
		}
		a.do("PUT", "/auth/password", map[string]any{"current": old, "new": next}).want(t, 204)
		wg.Wait()
		for _, c := range in {
			c.do("GET", "/auth/me", nil).want(t, 401)
		}
		old = next
	}
}
