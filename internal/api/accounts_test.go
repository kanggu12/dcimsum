package api

import (
	"testing"
	"time"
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
