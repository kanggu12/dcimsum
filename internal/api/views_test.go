package api

import (
	"fmt"
	"strings"
	"testing"
)

// TestViews: a view is one's own until it is shared; then everybody has it, and only who saved it and
// an admin change it.
func TestViews(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	o, v := e.user(a, "otto", "operator"), e.user(a, "vera", "viewer")
	names := func(c *client, page string) string {
		var out []string
		for _, it := range c.do("GET", "/views?page="+page, nil).want(t, 200).body["items"].([]any) {
			m := it.(map[string]any)
			out = append(out, fmt.Sprintf("%v by %v", m["name"], m["owner"]))
		}
		return strings.Join(out, ", ")
	}

	// The same filters are the same text, whatever order they were pressed in, without the page number.
	r := o.do("POST", "/views", map[string]any{"page": "devices", "name": " GPU servers ", "query": "?sort=-gpu&offset=50&q=gpu&kind=server&status="}).want(t, 201)
	if r.body["query"] != "kind=server&q=gpu&sort=-gpu" || r.body["name"] != "GPU servers" || r.body["shared"] != false {
		t.Fatalf("stored as %s", r.raw)
	}
	path, tag := fmt.Sprintf("/views/%v", r.body["id"]), r.header.Get("ETag")
	v.do("POST", "/views", map[string]any{"page": "issues", "name": "Mine", "query": "level=critical"}).want(t, 201)

	// Somebody else's own view is not there for anybody, not for an admin either.
	if got := names(o, "devices"); got != "GPU servers by otto" {
		t.Errorf("otto has %q", got)
	}
	for _, c := range []*client{v, a} {
		if got := names(c, ""); strings.Contains(got, "otto") {
			t.Errorf("another has %q", got)
		}
		c.do("GET", path, nil).want(t, 404)
		c.do("DELETE", path, nil, "If-Match", tag).want(t, 404)
	}

	// Shared, it is in everybody's list; a viewer puts nothing there.
	body := map[string]any{"page": "devices", "name": "GPU servers", "query": "kind=server&q=gpu", "shared": true}
	o.do("PUT", path, body).want(t, 428)
	tag = o.do("PUT", path, body, "If-Match", tag).want(t, 200).header.Get("ETag")
	if got := names(v, "devices"); got != "GPU servers by otto" {
		t.Errorf("vera has %q", got)
	}
	v.do("PUT", path, body, "If-Match", tag).want(t, 403)
	v.do("DELETE", path, nil, "If-Match", tag).want(t, 403)
	v.do("POST", "/views", body).want(t, 403)
	// Two people may call theirs the same, one person may not.
	v.do("POST", "/views", map[string]any{"page": "devices", "name": "GPU servers", "query": "q=gpu"}).want(t, 201)
	if r := v.do("POST", "/views", map[string]any{"page": "devices", "name": "gpu SERVERS", "query": "q=gpu"}).want(t, 409, "taken"); !strings.Contains(string(r.raw), `"field":"name"`) {
		t.Errorf("a name taken: %s", r.raw)
	}

	// An admin renames a shared view, and takes it out of everybody's list: then it is its owner's.
	body["name"] = "GPU"
	tag = a.do("PUT", path, body, "If-Match", tag).want(t, 200).header.Get("ETag")
	body["shared"] = false
	if r := a.do("PUT", path, body, "If-Match", tag).want(t, 200); r.body["owner"] != "otto" || r.body["shared"] != false {
		t.Errorf("not shared any more: %s", r.raw)
	}
	a.do("GET", path, nil).want(t, 404)
	o.do("GET", path, nil).want(t, 200)

	// What is no filter is refused in words.
	for q, code := range map[string]string{"offset=50": "required", "?": "required", "q=%zz": "invalid", "q=a#b": "invalid", "q=a b": "invalid"} {
		o.do("POST", "/views", map[string]any{"page": "devices", "name": "x", "query": q}).want(t, 422, code)
	}
	o.do("POST", "/views", map[string]any{"page": "users", "name": "x", "query": "q=a"}).want(t, 422)

	// The log has each change, for admins: what one looks for is nobody else's business.
	if log := string(a.do("GET", "/audit?entity=view", nil).want(t, 200).raw); !strings.Contains(log, "view.create") || !strings.Contains(log, "view.update") {
		t.Errorf("the log says %s", log)
	}
	if n := len(o.do("GET", "/audit?entity=view", nil).want(t, 200).body["items"].([]any)); n != 0 {
		t.Errorf("an operator sees %d entries about views", n)
	}

	// With the account go the views of its own, and the shared ones become those of the admin who deletes
	// it: everybody has them in their list. The admin has one of that name already.
	a.do("POST", "/views", map[string]any{"page": "devices", "name": "gpu", "query": "q=a"}).want(t, 201)
	o.do("POST", "/views", map[string]any{"page": "devices", "name": "mine", "query": "q=a"}).want(t, 201)
	o.do("PUT", path, map[string]any{"page": "devices", "name": "GPU", "query": "q=gpu", "shared": true}, "If-Match", o.do("GET", path, nil).header.Get("ETag")).want(t, 200)
	var id, version any
	for _, it := range a.do("GET", "/users", nil).want(t, 200).body["items"].([]any) {
		if m := it.(map[string]any); m["username"] == "otto" {
			id, version = m["id"], m["version"]
		}
	}
	a.do("DELETE", fmt.Sprintf("/users/%v", id), nil, "If-Match", fmt.Sprintf(`"%v"`, version)).want(t, 204)
	if got := names(v, "devices"); got != "GPU servers by vera, GPU (otto) by admin" {
		t.Errorf("after the account vera has %q", got)
	}
}

// TestTooManyViews: one person cannot fill the table.
func TestTooManyViews(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	for i := range 200 {
		a.do("POST", "/views", map[string]any{"page": "devices", "name": fmt.Sprint("v", i), "query": "q=a"}).want(t, 201)
	}
	a.do("POST", "/views", map[string]any{"page": "devices", "name": "one more", "query": "q=a"}).want(t, 422, "too_many")
	e.user(a, "vera", "viewer").do("POST", "/views", map[string]any{"page": "devices", "name": "v1", "query": "q=a"}).want(t, 201)
}
