package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Every answer says that its Content-Type is what it is, and a drawing, which is a page when it is
// opened by itself, may run and load nothing. Everything that can be read is asked for, so that a
// drawing added later is held to it too.
func TestAnswersAreTakenAsDeclared(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	a.do("POST", "/sites", map[string]any{"name": "Main"}).want(t, 201)
	a.do("POST", "/rooms", map[string]any{"site_id": 1, "name": "Hall", "width_mm": 10000, "depth_mm": 8000}).want(t, 201)
	a.do("POST", "/racks", map[string]any{"room_id": 1, "name": "A01", "x_mm": 600, "y_mm": 600}).want(t, 201)
	a.do("POST", "/devices", map[string]any{"name": "node-1", "kind": "server", "rack_id": 1, "position_u": 1}).want(t, 201)
	a.do("PUT", "/rooms/1/picture", map[string]any{"file": pngOf(t, 50, 100)}).want(t, 200)
	tok := e.tokenOf(a, admin)
	// ask reads the headers only: the event stream has no end.
	ask := func(c *client, method, path string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(method, e.ts.URL+path, nil)
		if c.token != "" {
			req.Header.Set("Authorization", "Bearer "+c.token)
		}
		res, err := c.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if got := res.Header.Values("X-Content-Type-Options"); len(got) != 1 || got[0] != "nosniff" {
			t.Errorf("%s %s: %d with X-Content-Type-Options %q, want nosniff", method, path, res.StatusCode, got)
		}
		return res
	}
	drawings := map[string]bool{}
	for path, item := range e.srv.API().OpenAPI().Paths {
		if item.Get == nil {
			continue
		}
		res := ask(tok, "GET", pathParam.ReplaceAllString(path, "1"))
		if !strings.HasPrefix(res.Header.Get("Content-Type"), "image/svg+xml") {
			continue
		}
		drawings[path] = true
		policy := res.Header.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'none'", "style-src 'unsafe-inline'", "img-src data:"} {
			if !strings.Contains(policy, want) {
				t.Errorf("%s is a drawing with the policy %q, want %s in it", path, policy, want)
			}
		}
	}
	// Both were drawn: with nothing to draw there would have been nothing to hold to it.
	if !drawings["/racks/{id}/image"] || !drawings["/rooms/{id}/plan.svg"] {
		t.Errorf("the drawings seen: %v", drawings)
	}
	// Refusals, what no operation answers, and the description of the API.
	ask(e.client(), "GET", "/sites")
	ask(tok, "POST", "/sites")
	ask(tok, "GET", "/nothing-here")
	ask(tok, "DELETE", "/sites")
	ask(e.client(), "GET", "/openapi.json")
	// The readings for Prometheus have a handler of their own.
	m := httptest.NewServer(e.srv.Metrics())
	defer m.Close()
	req, _ := http.NewRequest("GET", m.URL, nil)
	req.Header.Set("Authorization", "Bearer "+tok.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("/metrics: %d with X-Content-Type-Options %q", res.StatusCode, res.Header.Get("X-Content-Type-Options"))
	}
}
