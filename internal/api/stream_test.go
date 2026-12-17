package api

import (
	"bufio"
	"net/http"
	"strings"
	"testing"
	"time"
)

// stream opens the event stream as c and returns its lines as they come. The channel closes
// when the server ends the stream.
func (c *client) stream(t *testing.T) <-chan string {
	t.Helper()
	req, _ := http.NewRequest("GET", c.e.ts.URL+"/events", nil)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 200 {
		t.Fatalf("the event stream: status %d", res.StatusCode)
	}
	// Closing the body ends the reader below when the test is over.
	t.Cleanup(func() { res.Body.Close() })
	lines := make(chan string, 100)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
	}()
	// The first line is the greeting: the stream is open.
	if l := <-lines; !strings.Contains(l, "hello") {
		t.Fatalf("the event stream began with %q", l)
	}
	return lines
}

// ends waits for the server to end a stream and returns the events it sent before.
func ends(t *testing.T, lines <-chan string, within time.Duration) []string {
	t.Helper()
	var data []string
	deadline := time.After(within)
	for {
		select {
		case l, ok := <-lines:
			if !ok {
				return data
			}
			if strings.HasPrefix(l, "data:") {
				data = append(data, l)
			}
		case <-deadline:
			t.Fatalf("the stream is still open after %s", within)
		}
	}
}

// An open event stream ends when what let it in ends: a page left open must not go on hearing
// of every change after its user was signed out, disabled or had the token revoked.
func TestEventStreamEndsWithTheSignIn(t *testing.T) {
	e := newEnv(t)
	e.srv.streamCheck = 50 * time.Millisecond
	a := e.setup()

	// Signed out.
	v := e.user(a, "vera", "viewer")
	lines := v.stream(t)
	v.do("POST", "/auth/logout", nil).want(t, 204)
	ends(t, lines, 5*time.Second)

	// The token's user disabled.
	v = e.client()
	r := v.do("POST", "/auth/login", map[string]any{"username": "vera", "password": "a long password"}).want(t, 200)
	v.csrf = r.body["csrf"].(string)
	vt := e.tokenOf(v, "viewer")
	lines = vt.stream(t)
	id := userID(t, a, "vera")
	got := a.do("GET", "/users/"+id, nil).want(t, 200).body
	a.do("PUT", "/users/"+id, map[string]any{"display_name": "", "role": "viewer", "disabled": true}, "If-Match", `"`+itoa(int(got["version"].(float64)))+`"`).want(t, 200)
	ends(t, lines, 5*time.Second)

	// The token revoked.
	at := e.tokenOf(a, "admin")
	lines = at.stream(t)
	tokens := a.do("GET", "/tokens", nil).want(t, 200).body["items"].([]any)
	a.do("DELETE", "/tokens/"+itoa(int(tokens[0].(map[string]any)["id"].(float64))), nil).want(t, 204)
	ends(t, lines, 5*time.Second)
}

// A stream is checked before it tells of a change as well: between two regular checks a
// revoked token hears nothing more.
func TestEventStreamChecksBeforeTelling(t *testing.T) {
	e := newEnv(t)
	e.srv.streamCheck = time.Hour
	a := e.setup()
	at := e.tokenOf(a, "admin")
	lines := at.stream(t)
	// While the token holds, a change is told.
	a.do("POST", "/sites", map[string]any{"name": "first"}).want(t, 201)
	told := time.After(5 * time.Second)
	for heard := false; !heard; {
		select {
		case l := <-lines:
			heard = strings.HasPrefix(l, "data:")
		case <-told:
			t.Fatal("a change was not told")
		}
	}
	// Past the second in which a check is not repeated, and with what was told before read,
	// the token is revoked and a change made.
	time.Sleep(1100 * time.Millisecond)
	for len(lines) > 0 {
		<-lines
	}
	tokens := a.do("GET", "/tokens", nil).want(t, 200).body["items"].([]any)
	a.do("DELETE", "/tokens/"+itoa(int(tokens[0].(map[string]any)["id"].(float64))), nil).want(t, 204)
	a.do("POST", "/sites", map[string]any{"name": "second"}).want(t, 201)
	if data := ends(t, lines, 5*time.Second); len(data) > 0 {
		t.Fatalf("a revoked token was told %q", data)
	}
}
