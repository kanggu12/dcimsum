package api

import (
	"fmt"
	"testing"
)

// A device named twice in a bulk edit is changed once: it conflicted with itself, the first
// change having moved its version on. Named at two versions, the list itself is wrong.
func TestBulkNamesADeviceTwice(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	d := a.do("POST", "/devices", map[string]any{"name": "n1", "kind": "server"}).want(t, 201)
	o := a.do("POST", "/devices", map[string]any{"name": "n2", "kind": "server"}).want(t, 201)
	one := map[string]any{"id": d.body["id"], "version": d.body["version"]}
	two := map[string]any{"id": o.body["id"], "version": o.body["version"]}
	r := a.do("POST", "/devices/bulk", map[string]any{"items": []any{one, two, one}, "set": map[string]any{"status": "offline"}}).want(t, 200)
	if items := r.body["items"].([]any); len(items) != 2 {
		t.Fatalf("%d results for two devices", len(items))
	}
	g := a.do("GET", fmt.Sprint("/devices/", d.body["id"]), nil).want(t, 200)
	if g.body["status"] != "offline" || fmt.Sprint(g.body["version"]) != "2" {
		t.Fatalf("after: %v version %v", g.body["status"], g.body["version"])
	}
	twice := []any{map[string]any{"id": d.body["id"], "version": 2}, map[string]any{"id": d.body["id"], "version": 1}}
	a.do("POST", "/devices/bulk", map[string]any{"items": twice, "set": map[string]any{"status": "active"}}).want(t, 422, "duplicate")
	a.do("POST", "/devices/reach/confirm", map[string]any{"items": twice}).want(t, 422, "duplicate")
}
