package api

import "testing"

// A database that cannot be read is the server's fault: a person who is signed in is not told
// to sign in again, which would lose the page they are on.
func TestUnreadableDatabaseIsNotSignedOut(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	a.do("GET", "/auth/me", nil).want(t, 200)
	e.st.Close()
	if r := a.do("GET", "/auth/me", nil); r.status != 500 && r.status != 503 {
		t.Fatalf("status %d: %v", r.status, r.body)
	}
}
