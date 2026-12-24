package api

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// byField are the things of a list in an answer, by their ids or by another field of theirs.
func byField(r reply, list, field string) map[any]map[string]any {
	out := map[any]map[string]any{}
	items, _ := r.body[list].([]any)
	for _, it := range items {
		m := it.(map[string]any)
		out[m[field]] = m
	}
	return out
}

// Somebody of some places is told of what is theirs what is so: a unit, an address or a circuit that something elsewhere
// takes is not free, and a sum that is not all of theirs is not given as if it was.
func TestNarrowNumbers(t *testing.T) {
	w := newWorld(t)
	// The source of the cage feeds a panel in the hall as well, and a PDU of the far room hangs on a circuit of the hall.
	panel := w.make("/power/panels", map[string]any{"room_id": w.id["hall"], "source_id": w.id["source cage"], "name": "P2", "volts": 400, "amps": 100})
	lent := w.make("/power/circuits", map[string]any{"panel_id": panel, "name": "lent", "volts": 230, "amps": 32})
	w.a.do("PUT", fmt.Sprintf("/devices/%d/circuit", w.id["far pdu"]), map[string]any{"circuit_id": lent}).fine(t)
	hall := &person{name: "the hall", rooms: []string{"hall"}}
	w.sign(hall, operator, false, []map[string]any{{"room_id": w.id["hall"], "role": "operator"}})
	red := &person{name: "Red", team: "Red"}
	for i := range w.words {
		// Their rack stands in it.
		if w.words[i].what == "the room hall" {
			w.words[i].at.shown = append(w.words[i].at.shown, "Red")
		}
	}
	w.things["rooms"][0].at.shown = append(w.things["rooms"][0].at.shown, "Red")
	w.sign(red, operator, false, nil)

	// How many have a value of a field: of those they see the whole of.
	for _, p := range []struct {
		who     *client
		devices string
		racks   any
	}{{w.a, "/devices?field=note_of_ours!=", 5.0}, {hall.c, "/devices?field=note_of_ours!=", 2.0}, {red.c, "/devices?field=note_of_ours!=", 1.0}} {
		n := p.who.do("GET", p.devices, nil).want(t, 200).body["total"]
		if f := p.who.do("GET", "/fields?counts=true", nil).want(t, 200).body["items"].([]any)[0].(map[string]any); f["devices"] != n || f["racks"] != p.racks {
			t.Errorf("the values of a field: %v, with %v devices and %v racks", f, n, p.racks)
		}
	}
	node := func(p *client, level string, id int64) map[string]any {
		t.Helper()
		for _, n := range p.do("GET", "/power", nil).want(t, 200).body["nodes"].([]any) {
			if m := n.(map[string]any); m["level"] == level && m["id"] == float64(id) {
				return m
			}
		}
		return nil
	}
	// The panel that feeds the hall alone is told whole, with the source above it.
	all, theirs := node(w.a, "panel", w.id["panel hall"]), node(hall.c, "panel", w.id["panel hall"])
	if all["load_w"] != 300.0 || theirs["load_w"] != all["load_w"] || theirs["known"] != true || theirs["partial"] != nil || theirs["rated_w"] != all["rated_w"] {
		t.Errorf("the panel of the hall: %v, and for all %v", theirs, all)
	}
	// So it is with a UPS that they do not see, in no rack or in one elsewhere: what hangs on it is theirs all the same.
	for i, ups := range []map[string]any{nil, {"name": "a ups of nobody", "kind": "ups"}, {"name": "a ups elsewhere", "kind": "ups", "rack_id": w.id["distant"], "position_u": 30}} {
		if ups != nil {
			at := fmt.Sprintf("/power/sources/%d", w.id["source hall"])
			was := w.a.do("GET", at, nil).want(t, 200)
			w.a.do("PUT", at, map[string]any{"name": was.body["name"], "description": was.body["description"], "kind": "ups", "rated_w": 40000, "device_id": w.make("/devices", ups)}, "If-Match", was.header.Get("ETag")).want(t, 200)
		}
		if n := node(hall.c, "source", w.id["source hall"]); n["load_w"] != 300.0 || n["rated_w"] != 40000.0 || n["partial"] != nil || n["ups"] != nil {
			t.Errorf("the source of the hall, with UPS %d: %v", i, n)
		}
	}
	// Another device that is plugged into that UPS straight has a part of it.
	at := fmt.Sprintf("/power/sources/%d", w.id["source hall"])
	ups := w.a.do("GET", at, nil).want(t, 200).body["device_id"]
	straight := w.make("/cables", map[string]any{"kind": "power", "a": map[string]any{"device_id": ups, "port": "1"}, "b": map[string]any{"device_id": w.id["far away"], "port": "PSU9"}})
	if n, s := node(hall.c, "source", w.id["source hall"]), hall.c.do("GET", at, nil).want(t, 200).body; n["rated_w"] != nil || n["partial"] != true || s["rated_w"] != nil {
		t.Errorf("a UPS with a device of others in it: %v %v", n, s)
	}
	w.a.do("DELETE", fmt.Sprintf("/cables/%d", straight), nil, "If-Match", `"1"`).want(t, 204)
	// Of what feeds others as well they are told that it does.
	for _, p := range []struct {
		level string
		id    int64
		rated any
	}{{"panel", panel, node(w.a, "panel", panel)["rated_w"]}, {"circuit", lent, node(w.a, "circuit", lent)["rated_w"]}, {"source", w.id["source cage"], nil}} {
		if n := node(hall.c, p.level, p.id); n["load_w"] != 0.0 || n["known"] != false || n["partial"] != true || n["rated_w"] != p.rated || n["devices"] != 0.0 || n["worst_w"] != nil {
			t.Errorf("a %s that feeds others too: %v", p.level, n)
		}
		if n := node(w.a, p.level, p.id); n["load_w"] == 0.0 {
			t.Errorf("nothing on the %s: %v", p.level, n)
		}
	}
	if n := node(hall.c, "circuit", w.id["circuit far"]); n != nil {
		t.Errorf("a circuit elsewhere: %v", n)
	}
	sources := byField(hall.c.do("GET", "/power/sources", nil).want(t, 200), "items", "id")
	if a, b := sources[float64(w.id["source hall"])], sources[float64(w.id["source cage"])]; a["rated_w"] != 40000.0 || a["device_id"] != nil || a["device_name"] != nil && a["device_name"] != "" || b["rated_w"] != nil || b["name"] == "" || len(sources) != 2 {
		t.Errorf("the sources: %v", sources)
	}
	circuits := byField(hall.c.do("GET", "/power/circuits", nil).want(t, 200), "items", "id")
	if c := circuits[float64(lent)]; c["others"] != 1.0 || len(c["pdus"].([]any)) != 0 {
		t.Errorf("the circuit that is lent: %v", c)
	}
	// A failure of it takes their devices, and nobody else's.
	if r := hall.c.do("GET", fmt.Sprintf("/power/failure?level=source&id=%d", w.id["source hall"]), nil).want(t, 200); len(r.body["dark"].([]any)) != 1 {
		t.Errorf("when the source of the hall fails: %s", r.raw)
	}
	if r := hall.c.do("GET", fmt.Sprintf("/power/failure?level=panel&id=%d", panel), nil).want(t, 200); len(r.body["dark"].([]any)) != 0 || len(r.body["racks"].([]any)) != 0 {
		t.Errorf("when the panel that is lent fails: %s", r.raw)
	}
	// Where the power of a device of Red comes from, in the rack of somebody else: from something there.
	w.make("/cables", map[string]any{"kind": "power", "a": map[string]any{"device_id": w.id["pdu of blue"], "port": "9"}, "b": map[string]any{"device_id": w.id["red at blue"], "port": "PSU1"}})
	feeds := red.c.do("GET", fmt.Sprintf("/devices/%d/feeds", w.id["red at blue"]), nil).want(t, 200)
	w.look(red, "the feeds", feeds)
	cord := feeds.body["cords"].([]any)[0].(map[string]any)
	if pdu, _ := cord["pdu"].(map[string]any); pdu["level"] != "pdu" || pdu["name"] != "" || pdu["id"] != 0.0 || cord["outlet"] != nil {
		t.Errorf("a cord to a PDU of others: %v", cord)
	}

	// The rack of Red with a device of Blue in it.
	w.a.do("POST", "/devices/move", map[string]any{"items": []any{map[string]any{"id": w.id["blue in shared"], "version": w.one("SELECT version FROM devices WHERE id = ?", w.id["blue in shared"]), "rack_id": w.id["red"], "position_u": 10}}}).fine(t)
	w.put("UPDATE racks SET power_budget_w = 5000, max_weight_kg = 900 WHERE id = ?", w.id["red"])
	rack := red.c.do("GET", fmt.Sprintf("/racks/%d", w.id["red"]), nil).want(t, 200).body
	if taken := rack["taken"].([]any); len(taken) != 1 || taken[0].(map[string]any)["position_u"] != 10.0 || rack["used_u"] != 2.0 {
		t.Errorf("the rack of Red: %v", rack)
	}
	// The front page counts the units as the list of racks does, and says of everything no more than they see.
	for _, p := range []*client{w.a, hall.c, red.c} {
		units, total, devices := 0.0, 0.0, 0.0
		for _, r := range p.do("GET", "/racks", nil).want(t, 200).body["items"].([]any) {
			m := r.(map[string]any)
			units, total, devices = units+m["used_u"].(float64), total+m["height_u"].(float64), devices+m["devices"].(float64)
		}
		o := p.do("GET", "/overview", nil).want(t, 200).body
		if o["units_used"] != units || o["units_total"] != total || o["devices"].(float64) != devices+o["unplaced"].(float64) {
			t.Errorf("the front page: %v of %v units and %v devices, where the racks have %v of %v and %v", o["units_used"], o["units_total"], o["devices"], units, total, devices)
		}
	}
	space := red.c.do("GET", fmt.Sprintf("/space?height_u=1&count=40&rack=%d", w.id["red"]), nil).want(t, 200)
	if n := byField(space, "refused", "rack_id")[float64(w.id["red"])]; len(space.body["racks"].([]any)) != 0 || n["takes"] != 39.0 {
		t.Errorf("40 devices for a rack of 42 units with two devices, one of them of others, and a reserved unit: %s", space.raw)
	}
	one := red.c.do("GET", "/space?height_u=1&power_w=1&weight_kg=1", nil).want(t, 200)
	w.look(red, "the space", one)
	if got := byField(one, "racks", "rack_id"); len(got) > 1 || len(got) == 1 && got[float64(w.id["red"])] == nil {
		t.Errorf("racks that are not theirs: %s", one.raw)
	}
	for _, r := range append(one.body["racks"].([]any), byField(one, "refused", "rack_id")) {
		if m, ok := r.(map[string]any); ok && m["rack_id"] == float64(w.id["red"]) {
			if m["power"].(map[string]any)["unknown"] != 1.0 || m["weight"].(map[string]any)["unknown"] != 1.0 {
				t.Errorf("a device of others is in the sums: %v", m)
			}
		}
	}
	if n := byField(red.c.do("GET", "/power", nil).want(t, 200), "racks", "rack_id")[float64(w.id["red"])]; n["others"] != 1.0 || n["budget_w"] != 5000.0 || n["left_w"] != nil || n["load_w"] != 300.0 {
		t.Errorf("the power of the rack: %v", n)
	}
	// Over that device nobody of Red puts one, whatever they say; over one of their own they may.
	add := func(unit int, rack int64, query string) reply {
		return red.c.do("POST", "/devices"+query, map[string]any{"name": fmt.Sprintf("red%d", unit), "kind": "server", "team_id": w.id["Red"], "rack_id": rack, "position_u": unit})
	}
	for _, query := range []string{"", "?force=true"} {
		w.look(red, "a unit that is taken", add(10, w.id["red"], query).want(t, 409, "overlap"))
	}
	add(1, w.id["red"], "?force=true").want(t, 201)
	// That one of theirs stands in the rack of Blue gives them no room there for another, and no other units for that one:
	// it stays where it is.
	add(20, w.id["blue"], "").want(t, 403, "other_place")
	mine := red.c.do("GET", fmt.Sprintf("/devices/%d", w.id["red at blue"]), nil).want(t, 200)
	to := func(id, unit any) reply {
		return red.c.do("POST", "/devices/move", map[string]any{"items": []any{map[string]any{"id": w.id["red at blue"], "version": w.one("SELECT version FROM devices WHERE id = ?", w.id["red at blue"]), "rack_id": id, "position_u": unit}}})
	}
	to(mine.body["rack_id"], 5).want(t, 403)
	to(mine.body["rack_id"], mine.body["position_u"]).want(t, 200)
	to(w.id["shared"], 20).want(t, 403, "other_place")
	// Nor does a rack of theirs in a room give them the floor for one more, or that of another room which they see by its name.
	stand := func(room string) map[string]any {
		return map[string]any{"room_id": w.id[room], "name": "another", "team_id": w.id["Red"], "x_mm": 0, "y_mm": 0}
	}
	for _, room := range []string{"hall", "cage"} {
		red.c.do("POST", "/racks", stand(room)).want(t, 403, "other_place")
	}
	red.c.do("POST", "/racks", stand("far")).want(t, 422, "not_found")
	red.c.do("POST", fmt.Sprintf("/racks/%d/copy", w.id["red"]), map[string]any{"name": "another"}).want(t, 403, "other_place")
	tag := red.c.do("GET", fmt.Sprintf("/racks/%d", w.id["red"]), nil).header.Get("ETag")
	red.c.do("PUT", fmt.Sprintf("/racks/%d", w.id["red"]), stand("cage"), "If-Match", tag).want(t, 403, "other_place")
	red.c.do("PUT", fmt.Sprintf("/racks/%d", w.id["red"]), stand("hall"), "If-Match", tag).want(t, 403)
	same := stand("hall")
	for k, v := range red.c.do("GET", fmt.Sprintf("/racks/%d", w.id["red"]), nil).body {
		if slices.Contains([]string{"x_mm", "y_mm", "rotation", "width_mm", "depth_mm", "height_u", "row_label", "locked"}, k) {
			same[k] = v
		}
	}
	red.c.do("PUT", fmt.Sprintf("/racks/%d", w.id["red"]), same, "If-Match", tag).want(t, 200)
	to(w.id["red"], 20).want(t, 200)
	// Now that nothing of theirs is in it, the rack of Blue is not there for them.
	to(w.id["blue"], 5).want(t, 422, "not_found")

	// Its picture has the units, without a name.
	picture := red.c.do("GET", fmt.Sprintf("/racks/%d/image?face=front", w.id["red"]), nil).want(t, 200)
	if w.look(red, "the picture", picture); !strings.Contains(string(picture.raw), "Another team") {
		t.Error("the picture of the rack does not say that units are taken")
	}

	// Addresses: of the device in the hall 10.70.1.7, and one of the cage in the same network.
	net := float64(0)
	for id, p := range byField(hall.c.do("GET", "/prefixes", nil).want(t, 200), "items", "id") {
		if p["cidr"] == "10.70.0.0/16" {
			net = id.(float64)
		}
	}
	used := byField(hall.c.do("GET", fmt.Sprintf("/prefixes/%.0f/addresses", net), nil).want(t, 200), "items", "address")
	own, other := used[fmt.Sprintf("10.70.%d.7", 1)], used[fmt.Sprintf("10.70.%d.7", 5)]
	if own == nil || own["uses"].([]any)[0].(map[string]any)["kind"] != "host" {
		t.Errorf("their own address: %v", own)
	}
	if uses, _ := other["uses"].([]any); len(uses) != 1 || uses[0].(map[string]any)["kind"] != "elsewhere" || len(uses[0].(map[string]any)) != 1 {
		t.Errorf("an address elsewhere: %v", other)
	}
	if n, m := len(used), len(byField(w.a.do("GET", fmt.Sprintf("/prefixes/%.0f/addresses", net), nil).want(t, 200), "items", "address")); n != m {
		t.Errorf("%d addresses in use, and %d for one who sees everything", n, m)
	}

	// Which credential their device is signed in to with: the name of it, and only of their own.
	w.put("INSERT INTO device_credentials (device_id, purpose, credential_id) VALUES (?, 'ssh', 1)", w.id["in the hall"])
	if r := hall.c.do("GET", fmt.Sprintf("/devices/%d/credentials", w.id["in the hall"]), nil).want(t, 200); len(r.body["items"].([]any)) != 1 {
		t.Errorf("the credentials of their device: %s", r.raw)
	}
	hall.c.do("GET", fmt.Sprintf("/devices/%d/credentials", w.id["of blue"]), nil).want(t, 404)
}
