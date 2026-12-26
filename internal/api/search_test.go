package api

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
)

// What is written on a breaker, a cable, a box or a job sheet finds it: typed into the search of the
// page none of them did.
func TestSearch(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	workPlace(t, a)
	made := func(path string, body map[string]any) string {
		t.Helper()
		return fmt.Sprint(a.do("POST", path, body).want(t, 201).body["id"])
	}
	made("/power/sources", map[string]any{"name": "UPS-A", "side": "A"})
	made("/power/panels", map[string]any{"room_id": 1, "source_id": 1, "name": "PP-A1", "volts": 400, "amps": 125})
	for _, n := range []string{"A1-02", "A1-021", "A1-03"} {
		made("/power/circuits", map[string]any{"panel_id": 1, "name": n, "breaker": "CB" + n[len(n)-1:], "volts": 230, "amps": 16})
	}
	made("/cables", map[string]any{"kind": "fiber", "label": "T-A01-N04-1", "a": map[string]any{"device_id": 1, "port": "eno2"}, "b": map[string]any{"device_id": 2, "port": "Ethernet2"}})
	made("/cables", map[string]any{"kind": "copper", "a": map[string]any{"device_id": 1, "port": "eno7"}, "b": map[string]any{"device_id": 2, "port": "Ethernet12"}})
	made("/spares", map[string]any{"room_id": 1, "name": "Power supply 1600 W", "part_number": "EX-PSU-1600", "quantity": 4})
	order := made("/work-orders", map[string]any{"title": "New servers", "state": "planned"})
	plan := func(body map[string]any) { t.Helper(); made("/work-orders/"+order+"/steps", body) }
	plan(map[string]any{"kind": "install", "device": map[string]any{"name": "gpu\"09", "kind": "server", "rack_id": 2, "position_u": 4}})
	plan(map[string]any{"kind": "connect", "cable": map[string]any{"kind": "copper", "a": map[string]any{"device_id": 1, "port": "eno3"}, "b": map[string]any{"device_id": 2, "port": "Ethernet3"}}})
	made("/work-orders", map[string]any{"title": "Swap the fans of web9", "state": "done"})

	find := func(q, more string) string {
		t.Helper()
		r := a.do("GET", "/search?q="+url.QueryEscape(q)+more, nil).want(t, 200)
		var out []string
		for _, x := range r.body["items"].([]any) {
			m := x.(map[string]any)
			s := fmt.Sprintf("%v %v", m["entity"], m["name"])
			for _, k := range []string{"detail", "where", "state"} {
				if v, ok := m[k]; ok {
					s += fmt.Sprintf(" [%v]", v)
				}
			}
			out = append(out, s)
		}
		return strings.Join(out, "; ") + fmt.Sprint(r.body["more"])
	}
	for _, c := range []struct{ q, more, want string }{
		// A circuit by its name, the one named just so first; with its panel, as people say it; by its breaker.
		{"a1-02", "", "power_circuit A1-02 [PP-A1] [Hall]; power_circuit A1-021 [PP-A1] [Hall][]"},
		{"PP-A1 a1-03", "", "power_circuit A1-03 [PP-A1] [Hall][]"},
		{"cb3", "", "power_circuit A1-03 [PP-A1] [Hall][]"},
		// A panel alone is the panel, not all of its circuits.
		{"PP-A1", "", "power_panel PP-A1 [UPS-A] [Hall][]"},
		{"ups-a", "", "power_source UPS-A[]"},
		{"t-a01-n04", "", "cable T-A01-N04-1 [web1 eno2 - sw1 Ethernet2][]"},
		// One without a label is known by its number.
		{"#1", "", "cable #1 [web1 eno1 - sw1 Ethernet1][]"},
		// One in a port, by the device and the port as somebody in front of it asks, the port that is just so first;
		// a device alone, or a port alone, is not all of its cables.
		{"sw1 ethernet1", "", "cable #1 [web1 eno1 - sw1 Ethernet1]; cable #3 [web1 eno7 - sw1 Ethernet12][]"},
		{"ethernet2 SW1", "", "cable T-A01-N04-1 [web1 eno2 - sw1 Ethernet2][]"},
		{"ethernet1", "", "[]"},
		{"sw1", "&kind=cable", "[]"},
		{"sw1 eno1", "&kind=cable", "[]"},
		{"ex-psu", "", "spare Power supply 1600 W [EX-PSU-1600] [Hall][]"},
		{"hall", "&kind=room", "room Hall [Main][]"},
		// A work order by its title, by the device it puts in, which is on no record yet, and by one that a cable
		// of it goes to; the one still to be done before the one that is.
		{"new serv", "", "work_order New servers [planned][]"},
		{"gpu\"09", "", "work_order New servers [gpu\"09] [planned][]"},
		{"web", "&kind=work_order", "work_order New servers [web1 eno3 - sw1 Ethernet3] [planned]; work_order Swap the fans of web9 [done][]"},
		{"sw1", "&kind=device,work_order", "device sw1 [A01 U40]; work_order New servers [web1 eno3 - sw1 Ethernet3] [planned][]"},
		// Of more than are asked for, the kind says so.
		{"a1", "&kind=power_circuit&limit=2", "power_circuit A1-02 [PP-A1] [Hall]; power_circuit A1-03 [PP-A1] [Hall][power_circuit]"},
		// The words of a plan's own JSON are no names, and a sign of LIKE is a letter.
		{"position_u", "", "[]"},
		{"%", "", "[]"},
	} {
		if got := find(c.q, c.more); got != c.want {
			t.Errorf("%q%s:\n got %s\nwant %s", c.q, c.more, got, c.want)
		}
	}
	a.do("GET", "/search", nil).want(t, 422)
	a.do("GET", "/search?q=x&kind=user", nil).want(t, 422)
}
