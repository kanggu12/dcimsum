package api

import (
	"fmt"
	"testing"

	"github.com/kanggu12/dcimsum/examples"
)

// The example's planned work order can be done to its end as it comes: its new device is made
// from what the step holds, which the example writes past the API's defaults.
func TestExampleWorkGoesThrough(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.Example = examples.Example
	c := e.client()
	r := c.do("POST", "/setup/admin", map[string]any{"code": testCode, "username": "admin", "password": "correct horse battery"}).want(t, 200)
	c.csrf = r.body["csrf"].(string)
	c.do("PUT", "/setup/install", map[string]any{"name": "Lab", "timezone": "UTC"}).want(t, 200)
	c.do("POST", "/setup/finish", map[string]any{"start": "example"}).want(t, 200)

	// The planned one is the first, as those to be done come first.
	list := c.do("GET", "/work-orders?open=true", nil).want(t, 200).body["items"].([]any)
	if len(list) != 1 {
		t.Fatalf("%d open work orders", len(list))
	}
	id := list[0].(map[string]any)["id"]
	for _, s := range steps(t, c, id) {
		if ch := s["changes"]; ch != nil && len(ch.([]any)) > 0 {
			t.Fatalf("step %v has changes before anything changed: %v", s["seq"], ch)
		}
		done(c, id, s["id"], fmt.Sprintf(`"%v"`, s["version"]), nil).want(t, 200)
	}
	w := c.do("GET", fmt.Sprintf("/work-orders/%v", id), nil).want(t, 200)
	if w.body["state"] != "done" || w.body["steps_done"].(float64) != 3 {
		t.Fatalf("%s", w.raw)
	}
	found := c.do("GET", "/devices?q=gpu09", nil).want(t, 200).body["items"].([]any)
	if len(found) != 1 {
		t.Fatalf("%d devices gpu09", len(found))
	}
	g := found[0].(map[string]any)
	if g["rack_name"] != "A08" || g["position_u"].(float64) != 17 || g["status"] != "staged" || g["bmc_protocol"] != "auto" || g["ssh_port"].(float64) != 22 {
		t.Fatalf("gpu09 is %v", g)
	}
}
