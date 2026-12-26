package api

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// userID is the id of a user, by name.
func userID(t *testing.T, a *client, name string) string {
	t.Helper()
	for _, u := range a.do("GET", "/users", nil).want(t, 200).body["items"].([]any) {
		if u.(map[string]any)["username"] == name {
			return itoa(int(u.(map[string]any)["id"].(float64)))
		}
	}
	t.Fatalf("no user %s", name)
	return ""
}

// tokenOf makes a token from a signed-in client and returns a client that uses it.
func (e *env) tokenOf(c *client, scope string) *client {
	e.t.Helper()
	r := c.do("POST", "/tokens", map[string]any{"name": "script " + itoa(int(time.Now().UnixNano()%1e6)), "scope": scope}).want(e.t, 201)
	tok := e.client()
	tok.token = r.body["text"].(string)
	return tok
}

// An admin's token does not manage users: a leaked token would otherwise set its owner's
// password, lock the owner out, and make a new admin.
func TestTokenCannotManageUsers(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	tok := e.tokenOf(a, "admin")
	tok.do("GET", "/users", nil).want(t, 200)
	me := userID(t, a, "admin")
	tok.do("PUT", "/users/"+me+"/password", map[string]any{"password": "attacker chosen pw"}).want(t, 403, "forbidden")
	tok.do("POST", "/users", map[string]any{"username": "backdoor", "password": "another long pw", "role": "admin"}).want(t, 403, "forbidden")
	a.do("POST", "/users", map[string]any{"username": "otto", "password": "a long password", "role": "operator"}).want(t, 201)
	otto := userID(t, a, "otto")
	cur := a.do("GET", "/users/"+otto, nil).want(t, 200)
	tok.do("PUT", "/users/"+otto, map[string]any{"display_name": "", "role": "admin", "disabled": false}, "If-Match", cur.header.Get("ETag")).want(t, 403, "forbidden")
	tok.do("PUT", "/users/"+otto, map[string]any{"display_name": "", "role": "operator", "disabled": true}, "If-Match", cur.header.Get("ETag")).want(t, 403, "forbidden")
	tok.do("DELETE", "/users/"+otto, nil, "If-Match", cur.header.Get("ETag")).want(t, 403, "forbidden")
	// The owner's own session still works, and the password is the owner's.
	a.do("GET", "/auth/me", nil).want(t, 200)
	e.client().do("POST", "/auth/login", map[string]any{"username": "admin", "password": "correct horse battery"}).want(t, 200)
}

// A new password, the user's own or one an admin set, revokes the user's tokens: whoever had
// the old password may have made one.
func TestNewPasswordRevokesTokens(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	v := e.user(a, "val", "operator")
	tok := e.tokenOf(v, "operator")
	tok.do("GET", "/sites", nil).want(t, 200)
	v.do("PUT", "/auth/password", map[string]any{"current": "a long password", "new": "a brand new password"}).want(t, 204)
	tok.do("GET", "/sites", nil).want(t, 401)
	// The session that changed it goes on.
	v.do("GET", "/sites", nil).want(t, 200)
	tok = e.tokenOf(v, "operator")
	a.do("PUT", "/users/"+userID(t, a, "val")+"/password", map[string]any{"password": "admin reset password"}).want(t, 204)
	tok.do("POST", "/sites", map[string]any{"name": "still-in"}).want(t, 401)
	// The tokens show as revoked on the tokens page.
	for _, it := range a.do("GET", "/tokens?all=true", nil).want(t, 200).body["items"].([]any) {
		if it.(map[string]any)["revoked_at"] == nil {
			t.Fatalf("a token is still live: %v", it)
		}
	}
}

// The bulk edit's audit entry names every device it changed, as each was before and after.
func TestBulkAuditNamesEachDevice(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	var items []map[string]any
	for _, n := range []string{"web1", "web2"} {
		d := a.do("POST", "/devices", map[string]any{"name": n, "kind": "server"}).want(t, 201)
		items = append(items, map[string]any{"id": d.body["id"], "version": d.body["version"]})
	}
	a.do("POST", "/devices/bulk", map[string]any{"items": items, "set": map[string]any{"collect_enabled": false}}).want(t, 200)
	id := a.do("GET", "/audit?limit=1", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)["id"]
	full := a.do("GET", fmt.Sprintf("/audit/%v", id), nil).want(t, 200)
	before, _ := full.body["before"].([]any)
	after, _ := full.body["after"].([]any)
	if len(before) != 2 || len(after) != 2 {
		t.Fatalf("the entry does not list the devices: %s", full.raw)
	}
	for i, n := range []string{"web1", "web2"} {
		b, a := before[i].(map[string]any), after[i].(map[string]any)
		if b["name"] != n || b["id"] != items[i]["id"] || b["collect_enabled"] != true || a["collect_enabled"] != false {
			t.Fatalf("device %d: before %v after %v", i, b, a)
		}
	}
}

// sessionCookie is the Set-Cookie of the session in an answer, empty when there is none.
func sessionCookie(r reply) string {
	for _, c := range r.header.Values("Set-Cookie") {
		if strings.HasPrefix(c, SessionCookie+"=") {
			return c
		}
	}
	return ""
}

// A session kept alive by use has its cookie kept alive too, and no session lives past 30 days
// from its sign-in however it is used.
func TestSessionCookieFollowsTheSession(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	// Ten minutes since it was last used: this use keeps it alive, and the browser is told.
	setSessions(t, e, "last_seen_at", time.Now().Add(-10*time.Minute))
	r := a.do("GET", "/sites", nil).want(t, 200)
	if c := sessionCookie(r); !strings.Contains(c, "Max-Age=604800") {
		t.Fatalf("the cookie was not sent again with the session's new life: %q", c)
	}
	// Used every day since a sign-in 31 days ago: over.
	setSessions(t, e, "created_at", time.Now().Add(-31*24*time.Hour))
	a.do("GET", "/sites", nil).want(t, 401)
	// Signing out answers with the end of the cookie only, not with a renewed one.
	c := e.client()
	r = c.do("POST", "/auth/login", map[string]any{"username": "admin", "password": "correct horse battery"}).want(t, 200)
	c.csrf = r.body["csrf"].(string)
	setSessions(t, e, "last_seen_at", time.Now().Add(-10*time.Minute))
	out := c.do("POST", "/auth/logout", nil).want(t, 204)
	if v := out.header.Values("Set-Cookie"); len(v) != 1 || !strings.Contains(v[0], "Max-Age=0") {
		t.Fatalf("signing out set %q", v)
	}
}

// setSessions sets a time column of every session.
func setSessions(t *testing.T, e *env, column string, at time.Time) {
	t.Helper()
	err := e.st.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE sessions SET "+column+" = ?", model.Millis(at.UnixMilli()))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The name of an account with characters in it that do not show is no name of it: a database server
// may find the account by one, and the limit would count each for itself.
func TestGuessesUnderOtherSpellings(t *testing.T) {
	e := newEnv(t)
	e.setup()
	for _, mark := range []string{"\x00", "\x01", "\u200b"} {
		e.client().do("POST", "/auth/login", map[string]any{"username": "admin" + mark, "password": "correct horse battery"}).want(t, 401)
	}
	e.client().do("POST", "/auth/login", map[string]any{"username": "Admin", "password": "correct horse battery"}).want(t, 200)
}

// Guessing the current password from a stolen session waits like guessing at the sign-in.
func TestCurrentPasswordGuessesWait(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	v := e.user(a, "val", "viewer")
	codes := map[int]int{}
	for i := range 6 {
		codes[v.do("PUT", "/auth/password", map[string]any{"current": fmt.Sprintf("guess number %d", i), "new": "whatever long one"}).status]++
	}
	if codes[429] == 0 {
		t.Fatalf("six wrong current passwords: %v", codes)
	}
	// The right one waits its turn too.
	r := v.do("PUT", "/auth/password", map[string]any{"current": "a long password", "new": "whatever long one"}).want(t, 429, "too_many_attempts")
	if r.header.Get("Retry-After") == "" {
		t.Fatal("no Retry-After")
	}
}

// Behind a trusted proxy, the address the proxy writes is read with or without a port, and a
// value that is no address does not become the proxy's address.
func TestForwardedFor(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")}
	a := e.setup()
	for i, c := range []struct{ header, want string }{
		{"203.0.113.5", "203.0.113.5"},
		{"203.0.113.6:5678", "203.0.113.6"},
		{"[2001:db8::7]:5678", "2001:db8::7"},
		{"198.51.100.1, 203.0.113.8:80", "203.0.113.8"},
		{"unknown", "unknown"},
	} {
		a.do("POST", "/sites", map[string]any{"name": "site" + itoa(i)}, "X-Forwarded-For", c.header).want(t, 201)
		got := a.do("GET", "/audit?limit=1", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)["ip"]
		if got != c.want {
			t.Errorf("X-Forwarded-For %q: the audit log says %v, want %s", c.header, got, c.want)
		}
	}
	// Some proxies add a line of their own under the one the client sent, and only theirs counts.
	req, _ := http.NewRequest("GET", e.ts.URL+"/api/v1/info", nil)
	req.Header.Add("X-Forwarded-For", "198.51.100.1")
	req.Header.Add("X-Forwarded-For", "203.0.113.9")
	req.RemoteAddr = "127.0.0.1:4000"
	if got := e.srv.clientIP(humago.NewContext(&huma.Operation{}, req, httptest.NewRecorder())); got != "203.0.113.9" {
		t.Errorf("of two X-Forwarded-For lines the address is %s", got)
	}
	// Without the header, the request is the proxy's own.
	a.do("POST", "/sites", map[string]any{"name": "from-the-proxy"}).want(t, 201)
	if got := a.do("GET", "/audit?limit=1", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)["ip"]; got != "127.0.0.1" {
		t.Errorf("without X-Forwarded-For the audit log says %v", got)
	}
}

// Served over TLS by dcimsum itself, the session cookie is sent only over TLS, with or without
// a public URL.
func TestCookieSecureOverTLS(t *testing.T) {
	e := newEnv(t)
	ts := httptest.NewTLSServer(e.ts.Config.Handler)
	defer ts.Close()
	e.ts = ts
	c := e.client()
	c.http = ts.Client()
	c.http.Jar, _ = cookiejar.New(nil)
	r := c.do("POST", "/setup/admin", map[string]any{"code": testCode, "username": "admin", "password": "correct horse battery"}).want(t, 200)
	if ck := sessionCookie(r); !strings.Contains(ck, "Secure") {
		t.Fatalf("the cookie over TLS is not Secure: %q", ck)
	}
	r = c.do("POST", "/auth/login", map[string]any{"username": "admin", "password": "correct horse battery"}).want(t, 200)
	if ck := sessionCookie(r); !strings.Contains(ck, "Secure") {
		t.Fatalf("the sign-in cookie over TLS is not Secure: %q", ck)
	}
	// Plain http: Secure only when the public URL says a proxy in front serves https.
	e = newEnv(t)
	e.setup()
	login := map[string]any{"username": "admin", "password": "correct horse battery"}
	if ck := sessionCookie(e.client().do("POST", "/auth/login", login).want(t, 200)); strings.Contains(ck, "Secure") {
		t.Fatalf("a cookie over plain http is Secure: %q", ck)
	}
	e.srv.cfg.PublicURL = "https://dcimsum.example"
	if ck := sessionCookie(e.client().do("POST", "/auth/login", login).want(t, 200)); !strings.Contains(ck, "Secure") {
		t.Fatalf("behind an https proxy the cookie is not Secure: %q", ck)
	}
}

// Signing in and out is in the audit log; a failed sign-in is not (it is in the server log).
// Picking a device's credential says which it was before.
func TestAuditOfSignInsAndCredentials(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	c := e.client()
	c.do("POST", "/auth/login", map[string]any{"username": "admin", "password": "wrong password!"}).want(t, 401)
	r := c.do("POST", "/auth/login", map[string]any{"username": "admin", "password": "correct horse battery"}).want(t, 200)
	c.csrf = r.body["csrf"].(string)
	c.do("POST", "/auth/logout", nil).want(t, 204)
	var actions []string
	for _, it := range a.do("GET", "/audit?entity=user", nil).want(t, 200).body["items"].([]any) {
		actions = append(actions, it.(map[string]any)["action"].(string))
	}
	if got := strings.Join(actions, " "); got != "user.logout user.login user.setup" {
		t.Fatalf("audit of sign-ins: %s", got)
	}
	cr := a.do("POST", "/credentials", map[string]any{"name": "one", "kind": "ssh_password", "username": "root", "secret": "pw one is long"}).want(t, 201)
	cr2 := a.do("POST", "/credentials", map[string]any{"name": "two", "kind": "ssh_password", "username": "root", "secret": "pw two is long"}).want(t, 201)
	d := a.do("POST", "/devices", map[string]any{"name": "web1", "kind": "server"}).want(t, 201)
	path := fmt.Sprintf("/devices/%v/credentials/ssh", d.body["id"])
	a.do("PUT", path, map[string]any{"credential_id": cr.body["id"]}).want(t, 204)
	a.do("PUT", path, map[string]any{"credential_id": cr2.body["id"]}).want(t, 204)
	id := a.do("GET", "/audit?limit=1", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)["id"]
	full := a.do("GET", fmt.Sprintf("/audit/%v", id), nil).want(t, 200)
	if b, _ := full.body["before"].(map[string]any); b == nil || b["ssh"] != cr.body["id"] {
		t.Fatalf("the change does not say what was before: %s", full.raw)
	}

	// Many at once: only those that change are told of, and 0 has them follow the rules again.
	d2 := a.do("POST", "/devices", map[string]any{"name": "web2", "kind": "server"}).want(t, 201)
	both := []any{d.body["id"], d2.body["id"], d.body["id"]}
	many := func(credential any, changed float64) {
		t.Helper()
		if r := a.do("POST", "/devices/credentials", map[string]any{"device_ids": both, "purpose": "ssh", "credential_id": credential}).want(t, 200); r.body["changed"] != changed {
			t.Fatalf("%v changed, not %v", r.body["changed"], changed)
		}
	}
	via := func(id any) string {
		for _, it := range a.do("GET", fmt.Sprintf("/devices/%v/credentials", id), nil).want(t, 200).body["items"].([]any) {
			if m := it.(map[string]any); m["purpose"] == "ssh" {
				return fmt.Sprint(m["via"], " ", m["name"])
			}
		}
		return "none"
	}
	many(cr2.body["id"], 1)
	if got := via(d2.body["id"]); got != "device two" {
		t.Errorf("the second device has %s", got)
	}
	many(0, 2)
	if got := via(d.body["id"]); got != "none" {
		t.Errorf("following the rules, of which there is none, it has %s", got)
	}
	many(0, 0)
	last := a.do("GET", "/audit?limit=1", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)
	if last["action"] != "device.credential" || last["summary"] != "2 devices: web1, web2 ssh" {
		t.Errorf("the log has %v", last)
	}
	a.do("POST", "/devices/credentials", map[string]any{"device_ids": both, "purpose": "ssh", "credential_id": 999}).want(t, 422)
	a.do("POST", "/devices/credentials", map[string]any{"device_ids": []any{999}, "purpose": "ssh", "credential_id": 0}).want(t, 404)
}

// Stopping a job is in the audit log; a job that is not running is not stopped and leaves no
// entry.
func TestCancelJobIsAudited(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	release := make(chan struct{})
	defer close(release)
	id, err := e.srv.jobs.Start(context.Background(), jobs.Spec{Kind: "collect", Actor: "test"}, func(ctx context.Context, _ *jobs.Job) (any, error) {
		select {
		case <-ctx.Done():
		case <-release:
		}
		return nil, ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	path := "/jobs/" + itoa(int(id)) + "/cancel"
	a.do("POST", path, nil).want(t, 202)
	entries := a.do("GET", "/audit?entity=job", nil).want(t, 200).body["items"].([]any)
	if len(entries) != 1 || entries[0].(map[string]any)["action"] != "job.cancel" {
		t.Fatalf("the audit log after a cancel: %v", entries)
	}
	if !eventually(func() bool { return e.srv.jobs.Running() == 0 }) {
		t.Fatal("the stopped job is still running")
	}
	a.do("POST", path, nil).want(t, 409, "not_running")
	if n := len(a.do("GET", "/audit?entity=job", nil).want(t, 200).body["items"].([]any)); n != 1 {
		t.Fatalf("a cancel of a job that is not running left %d entries", n)
	}
}

// A cancel whose audit entry is not committed stops nothing: the job is stopped after the
// commit, not before it. The commit fails here on a foreign key that SQLite checks only then.
func TestCancelStopsNothingWithoutItsEntry(t *testing.T) {
	// The commit that fails is made with a trigger of SQLite's.
	storetest.OnlySQLite(t)
	e := newEnv(t)
	a := e.setup()
	release := make(chan struct{})
	defer close(release)
	id, err := e.srv.jobs.Start(context.Background(), jobs.Spec{Kind: "collect", Actor: "test"}, func(ctx context.Context, _ *jobs.Job) (any, error) {
		select {
		case <-ctx.Done():
		case <-release:
		}
		return nil, ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	// Each entry about a job writes a row whose foreign key fails at the commit.
	ddl := func(stmts ...string) {
		t.Helper()
		if err := e.st.Write(context.Background(), func(tx *sql.Tx) error {
			for _, q := range stmts {
				if _, err := tx.Exec(q); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	ddl(`CREATE TABLE commit_breaker (user_id INTEGER REFERENCES users (id) DEFERRABLE INITIALLY DEFERRED)`,
		`CREATE TRIGGER break_commit AFTER INSERT ON audit WHEN NEW.entity = 'job' BEGIN INSERT INTO commit_breaker VALUES (-1); END`)
	path := "/jobs/" + itoa(int(id)) + "/cancel"
	a.do("POST", path, nil).want(t, 500)
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if e.srv.jobs.Running() == 0 {
			t.Fatal("the job was stopped, and the audit log does not say by whom")
		}
	}
	if n := len(a.do("GET", "/audit?entity=job", nil).want(t, 200).body["items"].([]any)); n != 0 {
		t.Fatalf("%d entries of a cancel that failed", n)
	}
	// With the commit working again, the cancel stops the job.
	ddl(`DROP TRIGGER break_commit`)
	a.do("POST", path, nil).want(t, 202)
	if !eventually(func() bool { return e.srv.jobs.Running() == 0 }) {
		t.Fatal("the job was not stopped")
	}
}

// An operator reads the audit log of the inventory, not the entries about users and tokens.
func TestAuditHidesAccountsFromOperators(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	o := e.user(a, "otto", "operator")
	a.do("POST", "/tokens", map[string]any{"name": "deploy-key", "scope": "admin"}).want(t, 201)
	o.do("POST", "/sites", map[string]any{"name": "Main"}).want(t, 201)
	seen := map[string]bool{}
	for _, it := range o.do("GET", "/audit", nil).want(t, 200).body["items"].([]any) {
		seen[it.(map[string]any)["entity"].(string)] = true
	}
	if seen["user"] || seen["token"] || !seen["site"] {
		t.Fatalf("an operator sees entities %v", seen)
	}
	if n := len(o.do("GET", "/audit?entity=token", nil).want(t, 200).body["items"].([]any)); n != 0 {
		t.Fatalf("an operator sees %d token entries", n)
	}
	var tokenEntry any
	for _, it := range a.do("GET", "/audit?entity=token", nil).want(t, 200).body["items"].([]any) {
		tokenEntry = it.(map[string]any)["id"]
	}
	o.do("GET", fmt.Sprintf("/audit/%v", tokenEntry), nil).want(t, 404)
	a.do("GET", fmt.Sprintf("/audit/%v", tokenEntry), nil).want(t, 200)
	// Someone whose only entry is a sign-in is not among the actors an operator sees.
	e.user(a, "vera", "viewer")
	actors := func(c *client) string {
		var names []string
		for _, it := range c.do("GET", "/audit/actors", nil).want(t, 200).body["items"].([]any) {
			names = append(names, it.(map[string]any)["name"].(string))
		}
		return strings.Join(names, " ")
	}
	if got := actors(o); strings.Contains(got, "vera") {
		t.Fatalf("an operator sees among the actors: %s", got)
	}
	if got := actors(a); !strings.Contains(got, "vera") {
		t.Fatalf("an admin sees among the actors: %s", got)
	}
}

// A request with a body says it is JSON: a body without a Content-Type, which a page of another
// site can send without asking, is refused.
func TestBodyMustBeJSON(t *testing.T) {
	e := newEnv(t)
	e.setup()
	body := `{"username":"admin","password":"correct horse battery"}`
	for _, ct := range []string{"", "text/plain", "application/x-www-form-urlencoded"} {
		req, _ := http.NewRequest("POST", e.ts.URL+"/auth/login", strings.NewReader(body))
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != http.StatusUnsupportedMediaType || res.Header.Get("Set-Cookie") != "" || !strings.Contains(string(raw), `"code":"unsupported_media_type"`) {
			t.Errorf("a sign-in with Content-Type %q: %d, cookie %q, %s", ct, res.StatusCode, res.Header.Get("Set-Cookie"), raw)
		}
	}
	for _, ct := range []string{"application/json", "application/json; charset=utf-8", "application/merge-patch+json"} {
		req, _ := http.NewRequest("POST", e.ts.URL+"/auth/login", strings.NewReader(body))
		req.Header.Set("Content-Type", ct)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Errorf("a sign-in with Content-Type %q: %d", ct, res.StatusCode)
		}
	}
}

// A body of unknown length (chunked) that turns out empty is no body: a program that posts
// nothing that way sends no Content-Type either. One with something in it is still refused.
func TestEmptyChunkedBodyNeedsNoContentType(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	post := func(path, body string) int {
		t.Helper()
		req, _ := http.NewRequest("POST", e.ts.URL+path, nil)
		// A reader of no known length, and a length of -1: the client sends it chunked, and
		// the server sees a length of -1.
		req.Body, req.ContentLength = io.NopCloser(io.MultiReader(strings.NewReader(body))), -1
		req.Header.Set("X-CSRF-Token", a.csrf)
		res, err := a.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if got := post("/auth/login", `{"username":"admin","password":"correct horse battery"}`); got != http.StatusUnsupportedMediaType {
		t.Fatalf("a chunked body with no Content-Type: %d", got)
	}
	if got := post("/auth/logout", ""); got/100 != 2 {
		t.Fatalf("an empty chunked body with no Content-Type: %d", got)
	}
}
