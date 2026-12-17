package api

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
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
