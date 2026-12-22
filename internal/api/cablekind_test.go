package api

import (
	"fmt"
	"testing"
)

// A cable written without its kind is a power cable when it goes into an outlet: left at copper it
// fed nothing, and the server was missing from the chain of power.
func TestCableKindByItsEnds(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	for _, d := range [][2]string{{"srv", "server"}, {"pdu-1", "pdu"}, {"ups-1", "ups"}, {"sw-1", "switch"}} {
		a.do("POST", "/devices", map[string]any{"name": d[0], "kind": d[1]}).want(t, 201)
	}
	const srv, pdu, ups, sw = 1, 2, 3, 4
	end := func(device int, port string) map[string]any { return map[string]any{"device_id": device, "port": port} }
	for _, c := range []struct {
		body map[string]any
		kind string
	}{
		{map[string]any{"a": end(srv, "PSU1"), "b": end(pdu, "3")}, "power"},
		{map[string]any{"a": end(ups, "Outlet 2"), "b": end(srv, "PSU2")}, "power"},
		{map[string]any{"a": end(srv, "eno1"), "b": end(sw, "1")}, "copper"},
		// The PDU's own network port is no outlet, and a kind that was said stays.
		{map[string]any{"a": end(pdu, "eth0"), "b": end(sw, "2")}, "copper"},
		{map[string]any{"kind": "other", "a": end(pdu, "7")}, "other"},
	} {
		if got := a.do("POST", "/cables", c.body).want(t, 201).body["kind"]; got != c.kind {
			t.Errorf("%v is %v, not %s", c.body, got, c.kind)
		}
	}
	if cords := a.do("GET", fmt.Sprintf("/devices/%d/feeds", srv), nil).want(t, 200).body["cords"].([]any); len(cords) != 2 {
		t.Errorf("the server's feeds: %v", cords)
	}
	// A step that connects one takes it the same way when it is planned.
	a.do("POST", "/work-orders", map[string]any{"title": "Cords"}).want(t, 201)
	step := a.do("POST", "/work-orders/1/steps", map[string]any{"kind": "connect", "cable": map[string]any{"a": end(srv, "PSU3"), "b": end(pdu, "4")}}).want(t, 201).body
	if k := step["cable"].(map[string]any)["kind"]; k != "power" {
		t.Errorf("the step plans a cable of %v", k)
	}
}
