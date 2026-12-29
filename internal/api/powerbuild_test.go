package api

import (
	"fmt"
	"strings"
	"testing"
)

// feedsOf is what a build says of each rack, on a line: the circuit when it was made, and the PDU with a plus when it was.
func feedsOf(r reply) string {
	var out []string
	for _, v := range r.body["racks"].([]any) {
		rack := v.(map[string]any)
		line := rack["rack_name"].(string)
		for _, f := range rack["feeds"].([]any) {
			feed := f.(map[string]any)
			line += fmt.Sprintf(" %v:", feed["side"])
			if c, ok := feed["circuit"].(map[string]any); ok {
				line += c["name"].(string)
			}
			if p, ok := feed["pdu"].(map[string]any); ok {
				line += "/" + p["name"].(string)
			}
			if feed["new_pdu"] == true {
				line += "+"
			}
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// A room's chain is made in one go, and again when racks have come: what is there is used and left as it is.
func TestBuildPower(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	planOf(a)
	sides := []map[string]any{{"side": "A", "source": "UPS-A", "rated_w": 80000, "panel": "PDP-A"}, {"side": "B", "source": "UPS-B", "panel": "PDP-B"}}
	body := func(more map[string]any) map[string]any {
		v := map[string]any{"room_id": 1, "sides": sides, "volts": 220, "amps": 32, "outlets": 24}
		for k, x := range more {
			v[k] = x
		}
		return v
	}
	count := func(path string) int {
		t.Helper()
		return len(a.do("GET", path, nil).want(t, 200).body["items"].([]any))
	}
	// A dry run says all of it and leaves nothing behind.
	r := a.do("POST", "/power/build", body(map[string]any{"dry_run": true})).want(t, 200)
	want := "A01 A:A01/A01-PDU-A+ B:A01/A01-PDU-B+\nA02 A:A02/A02-PDU-A+ B:A02/A02-PDU-B+"
	if feedsOf(r) != want || r.body["circuits"] != float64(4) || r.body["pdus"] != float64(4) || len(r.body["sources"].([]any)) != 2 || len(r.body["panels"].([]any)) != 2 {
		t.Fatalf("%s\n%v", feedsOf(r), r.body)
	}
	if n := count("/power/sources") + count("/power/panels") + count("/power/circuits") + count("/devices"); n != 0 {
		t.Fatalf("a dry run left %d records", n)
	}
	r = a.do("POST", "/power/build", body(nil)).want(t, 200)
	if feedsOf(r) != want {
		t.Fatal(feedsOf(r))
	}
	pdu := a.do("GET", "/devices?q=A02-PDU-B", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)
	if pdu["kind"] != "pdu" || pdu["height_u"] != float64(0) || pdu["stand_side"] != "right" || pdu["pdu_volts"] != float64(220) || pdu["pdu_amps"] != float64(32) || pdu["pdu_outlets"] != float64(24) || pdu["rack_name"] != "A02" {
		t.Fatalf("%v", pdu)
	}
	// The whole chain hangs together: from the source down to the PDU.
	feeds := a.do("GET", "/power", nil).want(t, 200).body
	if feeds["unplugged"] != float64(0) || len(feeds["nodes"].([]any)) != 12 {
		t.Fatalf("%v", feeds)
	}
	if n := count("/audit?entity=power_circuit&limit=10"); n != 4 {
		t.Fatalf("%d entries of the audit log", n)
	}
	// Again: nothing is made twice.
	r = a.do("POST", "/power/build", body(nil)).want(t, 200)
	if feedsOf(r) != "A01 A:/A01-PDU-A B:/A01-PDU-B\nA02 A:/A02-PDU-A B:/A02-PDU-B" || r.body["circuits"] != float64(0) || r.body["pdus"] != float64(0) {
		t.Fatalf("%s\n%v", feedsOf(r), r.body)
	}
	// A rack that came with PDUs of its own keeps them: each goes to the side its name ends in, and the other to what is left.
	a.do("POST", "/racks", map[string]any{"room_id": 1, "name": "A03", "x_mm": 1200, "y_mm": 0, "width_mm": 600, "depth_mm": 1200, "height_u": 42}).want(t, 201)
	for _, name := range []string{"strip 9 b", "strip 1"} {
		a.do("POST", "/devices", map[string]any{"name": name, "kind": "pdu", "rack_id": 3, "height_u": 0}).want(t, 201)
	}
	// And one that stands in another room does not have the name taken from it.
	a.do("POST", "/devices", map[string]any{"name": "a04-pdu-a", "kind": "pdu"}).want(t, 201)
	a.do("POST", "/racks", map[string]any{"room_id": 1, "name": "A04", "x_mm": 1800, "y_mm": 0, "width_mm": 600, "depth_mm": 1200, "height_u": 42}).want(t, 201)
	r = a.do("POST", "/power/build", body(map[string]any{"rack_ids": []int64{4, 3}})).want(t, 200)
	if feedsOf(r) != "A03 A:A03/strip 1 B:A03/strip 9 b\nA04 A:A04/A04-PDU-A-2+ B:A04/A04-PDU-B+" || r.body["plugged"] != float64(2) {
		t.Fatalf("%s\n%v", feedsOf(r), r.body)
	}
	// One side alone, and no PDUs: the circuits, and a rack that has two feeds gets no third.
	a.do("POST", "/racks", map[string]any{"room_id": 1, "name": "A05", "x_mm": 2400, "y_mm": 0, "width_mm": 600, "depth_mm": 1200, "height_u": 42}).want(t, 201)
	r = a.do("POST", "/power/build", map[string]any{"room_id": 1, "sides": []map[string]any{{"source": "Mains", "source_kind": "utility", "panel": "MDP"}}, "volts": 380, "amps": 63, "phases": 3, "no_pdus": true}).want(t, 200)
	if feedsOf(r) != "A01\nA02\nA03\nA04\nA05 :A05" {
		t.Fatal(feedsOf(r))
	}
}

// What cannot be is refused with the field it is about, and nothing of the rest is made.
func TestBuildPowerRefuses(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	planOf(a)
	a.do("POST", "/rooms", map[string]any{"site_id": 1, "name": "Empty", "width_mm": 10000, "depth_mm": 8000}).want(t, 201)
	a.do("POST", "/power/sources", map[string]any{"name": "UPS-A"}).want(t, 201)
	a.do("POST", "/power/panels", map[string]any{"room_id": 1, "source_id": 1, "name": "PP-1"}).want(t, 201)
	a.do("POST", "/power/panels", map[string]any{"room_id": 1, "name": "PP-9"}).want(t, 201)
	side := func(source, panel string) map[string]any { return map[string]any{"source": source, "panel": panel} }
	for _, c := range []struct {
		room  int
		racks []int64
		sides []map[string]any
		field string
	}{
		{2, nil, []map[string]any{side("UPS-A", "PP-1")}, "room_id"},
		{1, []int64{1, 7}, []map[string]any{side("UPS-A", "PP-1")}, "rack_ids[1]"},
		{1, nil, []map[string]any{side("UPS-A", "PP-1"), side("UPS-B", "pp-1")}, "sides[1].panel"},
		{1, nil, []map[string]any{side("UPS-A", "PP-9")}, "sides[0].panel"},
		{1, nil, []map[string]any{side("UPS-A", "PP-1"), side("ups-a", "PP-1")}, "sides[1].panel"},
		{1, nil, []map[string]any{side(" ", "PP-1")}, "sides[0].source"},
	} {
		body := map[string]any{"room_id": c.room, "sides": c.sides, "volts": 220, "amps": 32}
		if c.racks != nil {
			body["rack_ids"] = c.racks
		}
		r := a.do("POST", "/power/build", body)
		f, _ := r.body["fields"].([]any)
		if r.status < 400 || r.status >= 500 || len(f) == 0 || f[0].(map[string]any)["field"] != c.field {
			t.Errorf("%s: %d %v", c.field, r.status, r.body)
		}
	}
	if n := len(a.do("GET", "/power/circuits", nil).want(t, 200).body["items"].([]any)); n != 0 {
		t.Fatalf("%d circuits", n)
	}
	if n := len(a.do("GET", "/power/sources", nil).want(t, 200).body["items"].([]any)); n != 1 {
		t.Fatalf("%d sources", n)
	}
	e.user(a, "vera", "viewer").do("POST", "/power/build", map[string]any{"room_id": 1, "sides": []map[string]any{side("UPS-A", "PP-1")}, "volts": 220, "amps": 32}).want(t, 403)
}
