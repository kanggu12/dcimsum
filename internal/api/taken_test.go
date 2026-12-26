package api

import (
	"fmt"
	"testing"
)

// A device that is refused for a name or an address another one has says which one that is, with what it takes to
// go to it: "already in use" sent people looking for it by hand. Who does not see that one is told of no more than that.
func TestWhoHasIt(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	site := a.do("POST", "/sites", map[string]any{"name": "Main"}).want(t, 201).body["id"]
	rack := func(room string) any {
		t.Helper()
		id := a.do("POST", "/rooms", map[string]any{"site_id": site, "name": room, "width_mm": 6000, "depth_mm": 6000}).want(t, 201).body["id"]
		return a.do("POST", "/racks", map[string]any{"room_id": id, "name": "A01", "x_mm": 0, "y_mm": 0}).want(t, 201).body["id"]
	}
	near, far := rack("Near"), rack("Far")
	add := func(name string, more map[string]any) reply {
		in := map[string]any{"name": name, "kind": "server"}
		for k, v := range more {
			in[k] = v
		}
		return a.do("POST", "/devices", in)
	}
	add("web1", map[string]any{"rack_id": near, "position_u": 1, "host_ip": "192.0.2.10", "bmc_address": "192.0.2.110"}).want(t, 201)
	add("db1", map[string]any{"rack_id": far, "position_u": 1, "host_ip": "192.0.2.20", "bmc_address": "192.0.2.120"}).want(t, 201)
	two := add("web2", map[string]any{"rack_id": near, "position_u": 3}).want(t, 201)

	by := func(r reply) string {
		t.Helper()
		r.want(t, 409, "taken")
		field := r.body["fields"].([]any)[0].(map[string]any)["field"]
		way, _ := r.body["blockers"].([]any)
		if len(way) != 1 {
			return fmt.Sprintf("%v: %d in the way", field, len(way))
		}
		one := way[0].(map[string]any)
		return fmt.Sprintf("%v: %v %v %v", field, one["entity"], one["id"], one["name"])
	}
	for _, c := range []struct {
		field, value, want string
	}{
		{"name", " WEB1 ", "name: device 1 web1"},
		{"host_ip", "192.0.2.10", "host_ip: device 1 web1"},
		{"bmc_address", "192.0.2.110", "bmc_address: device 1 web1"},
	} {
		if got := by(add("web9", map[string]any{c.field: c.value})); got != c.want {
			t.Errorf("a new device with the %s of another: %s", c.field, got)
		}
		in := map[string]any{"name": "web2", "kind": "server", "rack_id": near, "position_u": 3}
		in[c.field] = c.value
		if got := by(a.do("PUT", fmt.Sprintf("/devices/%v", two.body["id"]), in, "If-Match", `"1"`)); got != c.want {
			t.Errorf("a device given the %s of another: %s", c.field, got)
		}
	}
	// Its own are its own.
	a.do("PUT", "/devices/1", map[string]any{"name": "Web1", "kind": "server", "rack_id": near, "position_u": 1, "host_ip": "192.0.2.10", "bmc_address": "192.0.2.110"}, "If-Match", `"1"`).want(t, 200)

	// Somebody of one room, for a device of the other.
	a.do("POST", "/users", map[string]any{"username": "rita", "password": "a long password", "role": "operator", "everywhere": false, "places": []any{map[string]any{"room_id": 1, "role": "operator"}}}).want(t, 201)
	r := e.client()
	r.csrf = r.do("POST", "/auth/login", map[string]any{"username": "rita", "password": "a long password"}).want(t, 200).body["csrf"].(string)
	got := r.do("PUT", fmt.Sprintf("/devices/%v", two.body["id"]), map[string]any{"name": "web2", "kind": "server", "rack_id": near, "position_u": 3, "host_ip": "192.0.2.20"}, "If-Match", `"1"`).want(t, 409, "taken")
	if way := got.body["blockers"].([]any)[0].(map[string]any); way["unseen"] != true || way["name"] != "" || way["id"] != float64(0) {
		t.Errorf("whose address it is, for who does not see that device: %s", got.raw)
	}
}
