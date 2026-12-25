package api

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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

// atOnce is a connection whose other end makes a change the moment it sees the answer begin.
type atOnce struct {
	http.ResponseWriter
	seen   sync.Once
	change func()
}

func (w *atOnce) Flush() {
	w.ResponseWriter.(http.Flusher).Flush()
	w.seen.Do(w.change)
}

func (w *atOnce) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// A change made as soon as the stream is open is told. The answer's headers go out before the
// stream's own code runs, and what happened between the two was lost.
func TestEventStreamTellsFromItsFirstByte(t *testing.T) {
	e := newEnv(t)
	at := e.tokenOf(e.setup(), "viewer")
	h := e.ts.Config.Handler
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(&atOnce{ResponseWriter: w, change: func() { e.srv.events.Changed("site", 7) }}, r)
	}))
	// The stream ends before the server is closed, which waits for it.
	t.Cleanup(ts.Close)
	e.ts = ts
	lines := at.stream(t)
	told := time.After(5 * time.Second)
	for {
		select {
		case l := <-lines:
			if strings.HasPrefix(l, "data:") {
				if !strings.Contains(l, `"site"`) {
					t.Fatalf("told %q", l)
				}
				return
			}
		case <-told:
			t.Fatal("a change made as the stream began was not told")
		}
	}
}

// listen opens an event stream and returns the answer; the caller closes a stream that is open.
func (c *client) listen(t *testing.T) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("GET", c.e.ts.URL+"/events", nil)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

// One person has only so many event streams open, with their tokens counted in, and so has the
// server; a stream that ends gives its place back.
func TestEventStreamsHaveAMost(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	v, o := e.user(a, "vera", "viewer"), e.user(a, "otto", "operator")
	e.srv.streams.each, e.srv.streams.all = 2, 3
	refused := func(c *client, status int) {
		t.Helper()
		res := c.listen(t)
		var p struct{ Code string }
		json.NewDecoder(res.Body).Decode(&p)
		if res.StatusCode != status || p.Code != "too_many_streams" || res.Header.Get("Retry-After") == "" {
			t.Fatalf("status %d %s, Retry-After %q; want %d too_many_streams", res.StatusCode, p.Code, res.Header.Get("Retry-After"), status)
		}
	}
	opens := func(c *client) *http.Response {
		t.Helper()
		// The server sees a closed stream a moment after it was closed.
		for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			res := c.listen(t)
			if res.StatusCode == 200 {
				return res
			}
			if time.Now().After(end) {
				t.Fatalf("an event stream: status %d", res.StatusCode)
			}
		}
	}
	first := opens(v)
	opens(e.tokenOf(v, "viewer"))
	// A third of the same person, by page or by token.
	refused(v, http.StatusTooManyRequests)
	refused(e.tokenOf(v, "viewer"), http.StatusTooManyRequests)
	// Somebody else is let in, until the server has as many as it takes.
	opens(o)
	refused(a, http.StatusServiceUnavailable)
	// Only streams are refused; the pages go on.
	v.do("GET", "/sites", nil).want(t, 200)
	first.Body.Close()
	opens(a)
	refused(v, http.StatusServiceUnavailable)
}

// Somebody who is given another room hears of it at once, also when the stream was only just checked: their page went on
// showing the room of before until the next regular check.
func TestEventStreamEndsWithTheRoom(t *testing.T) {
	e := newEnv(t)
	e.srv.streamCheck = time.Hour
	a := e.setup()
	a.do("POST", "/sites", map[string]any{"name": "S"}).want(t, 201)
	for _, name := range []string{"R1", "R2"} {
		a.do("POST", "/rooms", map[string]any{"site_id": 1, "name": name, "width_mm": 6000, "depth_mm": 6000, "tile_mm": 600}).want(t, 201)
	}
	o := e.user(a, "hana", "operator")
	id := userID(t, a, "hana")
	in := func(room int) {
		t.Helper()
		got := a.do("GET", "/users/"+id, nil).want(t, 200).body
		a.do("PUT", "/users/"+id, map[string]any{"display_name": "", "role": "operator", "disabled": false, "everywhere": false, "places": []any{map[string]any{"room_id": room, "role": "operator"}}},
			"If-Match", `"`+itoa(int(got["version"].(float64)))+`"`).want(t, 200)
	}
	in(1)
	lines := o.stream(t)
	in(2)
	if data := ends(t, lines, 5*time.Second); len(data) > 0 {
		t.Errorf("told before it ended: %q", data)
	}
}
