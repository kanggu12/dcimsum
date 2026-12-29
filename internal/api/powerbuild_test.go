package api

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/store"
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

// abSides are two sides with a source and a panel each.
func abSides() []map[string]any {
	return []map[string]any{{"side": "A", "source": "UPS-A", "panel": "PDP-A"}, {"side": "B", "source": "UPS-B", "panel": "PDP-B"}}
}

// A build is run again when something changed in the room, and finds what is there whatever way it came to be there.
func TestBuildPowerAgain(t *testing.T) {
	build := func(more map[string]any) map[string]any {
		v := map[string]any{"room_id": 1, "sides": abSides(), "volts": 230, "amps": 16, "rack_ids": []int64{1}}
		for k, x := range more {
			v[k] = x
		}
		return v
	}
	type env struct {
		*client
		t *testing.T
	}
	fresh := func(t *testing.T) env {
		a := newEnv(t).setup()
		planOf(a)
		return env{a, t}
	}
	run := func(e env, more map[string]any, want string) reply {
		e.t.Helper()
		r := e.do("POST", "/power/build", build(more)).want(e.t, 200)
		if got := feedsOf(r); got != want {
			e.t.Fatalf("%s\nnot\n%s", got, want)
		}
		return r
	}
	made := func(e env, r reply, circuits, pdus, plugged int) {
		e.t.Helper()
		if r.body["circuits"] != float64(circuits) || r.body["pdus"] != float64(pdus) || r.body["plugged"] != float64(plugged) {
			e.t.Fatalf("%v circuits, %v PDUs, %v plugged in", r.body["circuits"], r.body["pdus"], r.body["plugged"])
		}
	}
	device := func(e env, more map[string]any) any {
		v := map[string]any{"kind": "pdu", "rack_id": 1, "height_u": 0}
		for k, x := range more {
			v[k] = x
		}
		return e.do("POST", "/devices", v).want(e.t, 201).body["id"]
	}
	idOf := func(e env, name string) any {
		return e.do("GET", "/devices?q="+name, nil).want(e.t, 200).body["items"].([]any)[0].(map[string]any)["id"]
	}
	plug := func(e env, device, circuit any) {
		e.do("PUT", fmt.Sprintf("/devices/%v/circuit", device), map[string]any{"circuit_id": circuit}).want(e.t, 204)
	}

	t.Run("circuits without PDUs are made once, and get their PDUs later", func(t *testing.T) {
		e := fresh(t)
		bare := map[string]any{"no_pdus": true}
		made(e, run(e, bare, "A01 A:A01 B:A01"), 2, 0, 0)
		made(e, run(e, bare, "A01 A:A01 B:A01"), 0, 0, 0)
		// The new PDUs are of what the circuits give, and not of what is asked for now.
		made(e, run(e, map[string]any{"amps": 32}, "A01 A:A01/A01-PDU-A+ B:A01/A01-PDU-B+"), 0, 2, 0)
		if d := e.do("GET", "/devices?q=A01-PDU-A", nil).want(t, 200).body["items"].([]any)[0].(map[string]any); d["pdu_amps"] != float64(16) {
			t.Fatalf("%v A", d["pdu_amps"])
		}
	})
	t.Run("two PDUs of one side are one way", func(t *testing.T) {
		e := fresh(t)
		run(e, map[string]any{"sides": abSides()[:1]}, "A01 A:A01/A01-PDU-A+")
		plug(e, device(e, map[string]any{"name": "second"}), e.do("POST", "/power/circuits", map[string]any{"panel_id": 1, "name": "x", "volts": 230, "amps": 16}).want(t, 201).body["id"])
		run(e, nil, "A01 A:/A01-PDU-A B:A01/A01-PDU-B+")
	})
	t.Run("a UPS in the rack is a feed", func(t *testing.T) {
		e := fresh(t)
		one := map[string]any{"sides": abSides()[:1]}
		run(e, map[string]any{"sides": abSides()[:1], "no_pdus": true}, "A01 A:A01")
		plug(e, device(e, map[string]any{"name": "rack-ups", "kind": "ups", "position_u": 1, "height_u": 2}), 1)
		made(e, run(e, one, "A01 A:/rack-ups"), 0, 0, 0)
	})
	t.Run("one source with a panel for each side", func(t *testing.T) {
		e := fresh(t)
		sides := map[string]any{"sides": []map[string]any{{"side": "A", "source": "UPS-1", "panel": "PP-A"}, {"side": "B", "source": "UPS-1", "panel": "PP-B"}}}
		r := run(e, sides, "A01 A:A01/A01-PDU-A+ B:A01/A01-PDU-B+")
		// The answer counts what hangs on what was made.
		if s, p := r.body["sources"].([]any), r.body["panels"].([]any); len(s) != 1 || s[0].(map[string]any)["panels"] != float64(2) || len(p) != 2 || p[0].(map[string]any)["circuits"] != float64(1) {
			t.Fatalf("%v\n%v", s, p)
		}
		plug(e, idOf(e, "A01-PDU-A"), nil)
		made(e, run(e, sides, "A01 A:A01/A01-PDU-A B:/A01-PDU-B"), 0, 0, 1)
	})
	t.Run("a number after the side's word is no other word", func(t *testing.T) {
		e := fresh(t)
		device(e, map[string]any{"name": "A01-PDU-A-2"})
		device(e, map[string]any{"name": "A01-PDU-B-2"})
		run(e, map[string]any{"sides": abSides()[1:]}, "A01 B:A01/A01-PDU-B-2")
	})
	t.Run("what is on its way out is not plugged in", func(t *testing.T) {
		e := fresh(t)
		device(e, map[string]any{"name": "old", "status": "decommissioning"})
		device(e, map[string]any{"name": "broken", "status": "failed"})
		run(e, map[string]any{"sides": abSides()[:1]}, "A01 A:A01/A01-PDU-A+")
	})
	t.Run("a panel of the same source is the same side, whatever the source's word is", func(t *testing.T) {
		for _, word := range []string{"", "A", "1"} {
			e := fresh(t)
			source := e.do("POST", "/power/sources", map[string]any{"name": "UPS-A", "side": word}).want(t, 201).body["id"]
			panel := e.do("POST", "/power/panels", map[string]any{"room_id": 1, "source_id": source, "name": "OLD-A"}).want(t, 201).body["id"]
			plug(e, device(e, map[string]any{"name": "strip"}), e.do("POST", "/power/circuits", map[string]any{"panel_id": panel, "name": "7", "volts": 230, "amps": 16}).want(t, 201).body["id"])
			run(e, nil, "A01 A:/strip B:A01/A01-PDU-B+")
		}
	})
	t.Run("a circuit that was counted on is found again", func(t *testing.T) {
		e := fresh(t)
		one := abSides()[:1]
		run(e, map[string]any{"sides": one}, "A01 A:A01/A01-PDU-A+")
		// The rack is called otherwise from now on, and another one has its name.
		body := map[string]any{"room_id": 1, "x_mm": 1200, "y_mm": 6000, "width_mm": 600, "depth_mm": 1200, "height_u": 42}
		named := func(name string) map[string]any { body["name"] = name; return body }
		e.do("PUT", "/racks/1", named("B07"), "If-Match", e.do("GET", "/racks/1", nil).header.Get("ETag")).want(t, 200)
		body["x_mm"] = 3000
		id := int64(e.do("POST", "/racks", named("A01")).want(t, 201).body["id"].(float64))
		bare := map[string]any{"sides": one, "no_pdus": true, "rack_ids": []int64{id}}
		made(e, run(e, bare, "A01 A:A01-2"), 1, 0, 0)
		made(e, run(e, bare, "A01 A:A01-2"), 0, 0, 0)
		made(e, run(e, map[string]any{"sides": one, "rack_ids": []int64{id}}, "A01 A:A01-2/A01-PDU-A-2+"), 0, 1, 0)
	})
	t.Run("a side of more words than one", func(t *testing.T) {
		for _, w := range [][2]string{{"Feed-A", "Feed-B"}, {"UPS A", "UPS B"}} {
			e := fresh(t)
			device(e, map[string]any{"name": "A01-PDU-" + w[1]})
			run(e, map[string]any{"sides": []map[string]any{{"side": w[0], "source": "U1", "panel": "P1"}, {"side": w[1], "source": "U2", "panel": "P2"}}},
				fmt.Sprintf("A01 %[1]s:A01/A01-PDU-%[1]s+ %[2]s:A01/A01-PDU-%[2]s", w[0], w[1]))
		}
	})
	t.Run("a PDU behind a UPS is plugged in", func(t *testing.T) {
		e := fresh(t)
		run(e, map[string]any{"sides": abSides()[:1], "no_pdus": true}, "A01 A:A01")
		ups := device(e, map[string]any{"name": "rack-ups", "kind": "ups", "position_u": 1, "height_u": 2})
		plug(e, ups, 1)
		strip := device(e, map[string]any{"name": "strip"})
		e.do("POST", "/cables", map[string]any{"kind": "power", "a": map[string]any{"device_id": strip, "port": "IN"}, "b": map[string]any{"device_id": ups, "port": "1"}}).want(t, 201)
		run(e, nil, "A01 A:/rack-ups B:A01/A01-PDU-B+")
	})
	t.Run("a PDU that others hang on is plugged in", func(t *testing.T) {
		// Of the main strip hang a UPS and a second strip, and of that a third: one circuit feeds them all. A cable that is only
		// planned feeds nothing.
		e := fresh(t)
		cable := func(from, to any, port, status string) {
			e.do("POST", "/cables", map[string]any{"kind": "power", "status": status, "a": map[string]any{"device_id": to, "port": "IN-" + port}, "b": map[string]any{"device_id": from, "port": port}}).want(t, 201)
		}
		main := device(e, map[string]any{"name": "main strip"})
		second, third := device(e, map[string]any{"name": "second"}), device(e, map[string]any{"name": "third"})
		cable(main, device(e, map[string]any{"name": "rack-ups", "kind": "ups", "position_u": 1, "height_u": 2}), "1", "connected")
		cable(main, second, "2", "connected")
		cable(second, third, "3", "connected")
		made(e, run(e, map[string]any{"sides": abSides()[:1]}, "A01 A:A01/main strip"), 1, 0, 1)
		run(e, nil, "A01 A:/main strip B:A01/A01-PDU-B+")

		e = fresh(t)
		one, two := device(e, map[string]any{"name": "one"}), device(e, map[string]any{"name": "two"})
		plug(e, one, e.do("POST", "/power/circuits", map[string]any{"panel_id": e.do("POST", "/power/panels", map[string]any{"room_id": 1, "name": "P"}).want(t, 201).body["id"], "name": "x", "volts": 230, "amps": 16}).want(t, 201).body["id"])
		cable(one, two, "1", "planned")
		made(e, run(e, nil, "A01 A:A01/two"), 1, 0, 1)
	})
	t.Run("a circuit does not get the name of another rack", func(t *testing.T) {
		e := fresh(t)
		one := map[string]any{"sides": abSides()[:1], "no_pdus": true, "rack_ids": nil}
		body := map[string]any{"room_id": 1, "name": "A01-2", "x_mm": 3000, "y_mm": 6000, "width_mm": 600, "depth_mm": 1200, "height_u": 42}
		e.do("POST", "/racks", body).want(t, 201)
		source := e.do("POST", "/power/sources", map[string]any{"name": "UPS-A", "side": "A"}).want(t, 201).body["id"]
		panel := e.do("POST", "/power/panels", map[string]any{"room_id": 1, "source_id": source, "name": "PDP-A"}).want(t, 201).body["id"]
		// The circuit of the first rack's name feeds something that is in no rack.
		plug(e, device(e, map[string]any{"name": "elsewhere", "rack_id": nil}), e.do("POST", "/power/circuits", map[string]any{"panel_id": panel, "name": "A01", "volts": 230, "amps": 16}).want(t, 201).body["id"])
		first := feedsOf(e.do("POST", "/power/build", build(one)).want(t, 200))
		if !strings.Contains(first, "A01 A:A01-3") || !strings.Contains(first, "A01-2 A:A01-2") {
			t.Fatal(first)
		}
		if r := e.do("POST", "/power/build", build(one)).want(t, 200); r.body["circuits"] != float64(0) || feedsOf(r) != first {
			t.Fatalf("%v more circuits, %s", r.body["circuits"], feedsOf(r))
		}
	})
	t.Run("two panels of one source are one way", func(t *testing.T) {
		for _, word := range []string{"", "X"} {
			e := fresh(t)
			source := e.do("POST", "/power/sources", map[string]any{"name": "UPS-X", "side": word}).want(t, 201).body["id"]
			for _, n := range []string{"1", "2"} {
				panel := e.do("POST", "/power/panels", map[string]any{"room_id": 1, "source_id": source, "name": "X" + n}).want(t, 201).body["id"]
				plug(e, device(e, map[string]any{"name": "strip " + n}), e.do("POST", "/power/circuits", map[string]any{"panel_id": panel, "name": n, "volts": 230, "amps": 16}).want(t, 201).body["id"])
			}
			run(e, nil, "A01 A:A01/A01-PDU-A+")
		}
	})
	t.Run("a new PDU is not failed because its rack is", func(t *testing.T) {
		for of, want := range map[string]string{"failed": "active", "planned": "planned"} {
			e := fresh(t)
			e.do("PUT", "/racks/1", map[string]any{"room_id": 1, "name": "A01", "status": of, "x_mm": 1200, "y_mm": 6000, "width_mm": 600, "depth_mm": 1200, "height_u": 42}, "If-Match", e.do("GET", "/racks/1", nil).header.Get("ETag")).want(t, 200)
			run(e, nil, "A01 A:A01/A01-PDU-A+ B:A01/A01-PDU-B+")
			if got := e.do("GET", "/devices?q=A01-PDU-A", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)["status"]; got != want {
				t.Errorf("in a rack that is %s: %v", of, got)
			}
		}
	})
	t.Run("nothing is made for racks that are fed", func(t *testing.T) {
		e := fresh(t)
		run(e, nil, "A01 A:A01/A01-PDU-A+ B:A01/A01-PDU-B+")
		run(e, map[string]any{"sides": []map[string]any{{"side": "1", "source": "UPS-1", "panel": "PDP-1"}, {"side": "2", "source": "UPS-2", "panel": "PDP-2"}}}, "A01")
		if n := len(e.do("GET", "/power/sources", nil).want(t, 200).body["items"].([]any)); n != 2 {
			t.Fatalf("%d sources", n)
		}
		// An empty list is no way to say all of them.
		e.do("POST", "/power/build", build(map[string]any{"rack_ids": []int64{}})).want(t, 422)
	})
}

// Somebody with the role in one room builds in it with the sources that are there, as often as they like.
func TestBuildPowerInOneRoom(t *testing.T) {
	w := newWorld(t)
	for _, p := range []struct {
		name string
		all  bool
	}{{"one room", false}, {"sees all", true}} {
		who := &person{name: p.name, rooms: []string{"hall"}}
		role := "operator"
		if p.all {
			role = "viewer"
		}
		w.sign(who, role, p.all, []map[string]any{{"room_id": w.id["hall"], "role": "operator"}})
		build := func(dry bool, source, panel string) reply {
			return who.c.do("POST", "/power/build", map[string]any{"room_id": w.id["hall"], "sides": []any{map[string]any{"side": "Z", "source": source, "panel": panel}}, "volts": 230, "amps": 16, "dry_run": dry})
		}
		for range 2 {
			build(true, w.sourceOf("hall"), "PZ").want(t, 200)
			build(false, w.sourceOf("hall"), "PZ").want(t, 200)
		}
	}
	// A source that they do not see is answered as one that is not there.
	w.a.do("POST", "/racks", map[string]any{"room_id": w.id["hall"], "name": "unfed", "x_mm": 9000, "y_mm": 9000, "width_mm": 600, "depth_mm": 600, "height_u": 42})
	who := &person{name: "one room again", rooms: []string{"hall"}}
	w.sign(who, "operator", false, []map[string]any{{"room_id": w.id["hall"], "role": "operator"}})
	var said []string
	for _, source := range []string{w.sourceOf("far"), "nothing like it"} {
		r := who.c.do("POST", "/power/build", map[string]any{"room_id": w.id["hall"], "sides": []any{map[string]any{"side": "Y", "source": source, "panel": "PY"}, map[string]any{"side": "X", "source": source, "panel": "PX"}}, "volts": 230, "amps": 16, "dry_run": true})
		said = append(said, fmt.Sprint(r.status, strings.ReplaceAll(fmt.Sprint(r.body["detail"]), source, "")))
	}
	if said[0] != said[1] || !strings.HasPrefix(said[0], "403") {
		t.Fatalf("%q", said)
	}
}

// MySQL takes names for one that differ to a program, as a full-width letter and a plain one: the PDU of such a rack has
// the name of a device that is there, and the refusal says which.
func TestBuildPowerNamesWhoIsInTheWay(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	a.do("POST", "/sites", map[string]any{"name": "HQ"}).want(t, 201)
	a.do("POST", "/rooms", map[string]any{"site_id": 1, "name": "Hall", "width_mm": 10000, "depth_mm": 8000}).want(t, 201)
	a.do("POST", "/racks", map[string]any{"room_id": 1, "name": "\uff2101", "x_mm": 0, "y_mm": 0, "width_mm": 600, "depth_mm": 1200, "height_u": 42}).want(t, 201)
	a.do("POST", "/devices", map[string]any{"name": "A01-PDU-A", "kind": "pdu"}).want(t, 201)
	r := a.do("POST", "/power/build", map[string]any{"room_id": 1, "sides": abSides(), "volts": 220, "amps": 32})
	if k := e.st.Kind(); k != store.MySQL && k != store.MariaDB {
		r.want(t, 200)
		return
	}
	r.want(t, 409)
	if by, _ := r.body["blockers"].([]any); len(by) != 1 || by[0].(map[string]any)["name"] != "A01-PDU-A" {
		t.Fatalf("what is in the way: %v", r.body)
	}
}
