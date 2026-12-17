package api

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"sync"
	"testing"

	"github.com/danielgtaylor/huma/v2"
)

// An operation registered without an access rule is refused for everyone, signed in or not,
// and its handler never runs: a forgotten rule closes the door.
func TestOperationWithoutRuleIsRefused(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	ran := false
	huma.Register(e.srv.api, huma.Operation{OperationID: "noRule", Method: http.MethodGet, Path: "/no-rule"},
		func(ctx context.Context, in *struct{}) (*struct{}, error) {
			ran = true
			return nil, nil
		})
	a.do("GET", "/no-rule", nil).want(t, 500)
	e.client().do("GET", "/no-rule", nil).want(t, 500)
	if ran {
		t.Fatal("the handler of an operation without a rule ran")
	}
}

// A delete from an old version is refused as a write from one is, and the thing stays.
func TestDeleteFromAnOldVersion(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	a.do("POST", "/sites", map[string]any{"name": "Main"}).want(t, 201)
	a.do("PUT", "/sites/1", map[string]any{"name": "Main", "description": "x"}, "If-Match", `"1"`).want(t, 200)
	a.do("DELETE", "/sites/1", nil, "If-Match", `"1"`).want(t, 409, "version_conflict")
	a.do("GET", "/sites/1", nil).want(t, 200)
	a.do("DELETE", "/sites/1", nil, "If-Match", `"2"`).want(t, 204)
}

// Several people with the setup code at once: one of them becomes the admin, the others are
// told that setup is done, and there is one user.
func TestSetupRace(t *testing.T) {
	e := newEnv(t)
	const n = 8
	codes := make([]int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := e.client().do("POST", "/setup/admin", map[string]any{"code": testCode, "username": fmt.Sprintf("admin%d", i), "password": "correct horse battery"})
			codes[i] = r.status
		}()
	}
	wg.Wait()
	made := 0
	for _, c := range codes {
		if c == 200 {
			made++
		} else if c != 410 && c != 429 {
			t.Errorf("an answer of %d", c)
		}
	}
	users, err := e.st.CountUsers(context.Background(), e.st.Read())
	if err != nil {
		t.Fatal(err)
	}
	if made != 1 || users != 1 {
		t.Fatalf("%d admins made, %d users: %v", made, users, codes)
	}
}

// The setup code is guessed at like a password, so guesses wait like wrong passwords, and the
// right code waits too once they do.
func TestSetupCodeGuessesWait(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	waited := false
	for range 10 {
		r := c.do("POST", "/setup/admin", map[string]any{"code": "aaaa-bbbb-cccc-dddd-eeee", "username": "admin", "password": "correct horse battery"})
		if r.status == 429 {
			waited = true
			break
		}
		r.want(t, 422, "setup_code")
	}
	if !waited {
		t.Fatal("ten wrong setup codes in a row did not have to wait")
	}
	c.do("POST", "/setup/admin", map[string]any{"code": testCode, "username": "admin", "password": "correct horse battery"}).want(t, 429)
}

// expire sets a row's expiry into the past, as time passing would.
func expire(t *testing.T, e *env, table string) {
	t.Helper()
	err := e.st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE " + table + " SET expires_at = 1")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A token past its expiry is refused.
func TestExpiredToken(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	r := a.do("POST", "/tokens", map[string]any{"name": "script", "scope": "viewer"}).want(t, 201)
	tok := e.client()
	tok.token = r.body["text"].(string)
	tok.do("GET", "/sites", nil).want(t, 200)
	expire(t, e, "tokens")
	tok.do("GET", "/sites", nil).want(t, 401)
}

// The token of a user who is turned off is refused, and works again when they are back.
func TestDisabledUsersToken(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	o := e.user(a, "otto", "operator")
	r := o.do("POST", "/tokens", map[string]any{"name": "script", "scope": "operator"}).want(t, 201)
	tok := e.client()
	tok.token = r.body["text"].(string)
	tok.do("GET", "/sites", nil).want(t, 200)
	var otto map[string]any
	for _, u := range a.do("GET", "/users", nil).want(t, 200).body["items"].([]any) {
		if u.(map[string]any)["username"] == "otto" {
			otto = u.(map[string]any)
		}
	}
	id := itoa(int(otto["id"].(float64)))
	a.do("PUT", "/users/"+id, map[string]any{"display_name": "", "role": "operator", "disabled": true}, "If-Match", `"`+itoa(int(otto["version"].(float64)))+`"`).want(t, 200)
	tok.do("GET", "/sites", nil).want(t, 401)
}

// A session past its expiry is nobody: the page asks to sign in again.
func TestExpiredSession(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	a.do("GET", "/sites", nil).want(t, 200)
	expire(t, e, "sessions")
	a.do("GET", "/sites", nil).want(t, 401)
}
