package api

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// These are the ways to what is not theirs that do not lead through a list or a path: an id in the body of a request that
// is refused, the words of a refusal, what is left of a thing that was deleted, and a change that takes something from one
// place to another.

// who is the people of a world by their names, with one more of the team Red.
func (w *world) who(role string) map[string]*person {
	of := map[string]*person{}
	for _, p := range w.people(role) {
		of[p.name] = p
	}
	of["red"] = &person{name: "red", team: "Red"}
	w.sign(of["red"], role, false, nil)
	return of
}

// alike checks that two requests get the same answer, but for the ids in them.
func alike(t *testing.T, what string, a, b reply) {
	t.Helper()
	if a.status != b.status || plainIDs(a.raw) != plainIDs(b.raw) {
		t.Errorf("%s is told apart: %d %s, and %d %s", what, a.status, a.raw, b.status, b.raw)
	}
}

// gone deletes a device as an admin.
func (w *world) gone(table, key string) {
	w.t.Helper()
	at := fmt.Sprintf("/%s/%d", table, w.id[key])
	query := ""
	if table == "devices" {
		query = "?with_cables=true"
	}
	w.a.do("DELETE", at+query, nil, "If-Match", w.a.do("GET", at, nil).fine(w.t).header.Get("ETag")).fine(w.t)
}

// A copy of a rack takes along the devices of that rack: one that stands elsewhere is not there for who does not see it.
func TestNarrowCopyOfARack(t *testing.T) {
	w := newWorld(t)
	p := w.who(operator)["one room"]
	ask := func(device int64) reply {
		return p.c.do("POST", fmt.Sprintf("/racks/%d/copy", w.id["open"]), map[string]any{"name": "Copy", "devices": []any{map[string]any{"id": device, "name": "x"}}})
	}
	never := ask(888888).want(t, 422, "not_found")
	for _, key := range []string{"far away", "of blue", "in no rack"} {
		r := ask(w.id[key])
		w.look(p, "a copy with the device "+key, r)
		alike(t, "the device "+key, r, never)
	}
	// One of theirs from another rack is named as what it is.
	if r := ask(w.id["of red"]).want(t, 422, "invalid"); !strings.Contains(string(r.raw), w.wordOf("the device of red")) {
		t.Errorf("a device of their own that stands in another rack: %s", r.raw)
	}
}

// What a fault of the power names of a part in another place, and what that part carries, is left out for them.
func TestNarrowPowerIssues(t *testing.T) {
	w := newWorld(t)
	p := w.who(operator)["one room"]
	// Both cords of the switch in the hall come from the PDU of Blue in the cage, and the PDU of the hall feeds a server
	// there: when the source of the cage fails, that of the hall would carry too much.
	for i, port := range []string{"PSU1", "PSU2"} {
		w.make("/cables", map[string]any{"kind": "power", "a": map[string]any{"device_id": w.id["pdu of blue"], "port": fmt.Sprint(20 + i)}, "b": map[string]any{"device_id": w.id["core"], "port": port}})
	}
	w.make("/cables", map[string]any{"kind": "power", "a": map[string]any{"device_id": w.id["pdu"], "port": "21"}, "b": map[string]any{"device_id": w.id["of blue"], "port": "PSU9"}})
	w.put("UPDATE power_sources SET rated_w = 500 WHERE id = ?", w.id["source hall"])
	w.put("UPDATE device_now SET power_watts = 600, power_ok = 1, power_from = 'bmc', power_seen_at = ? WHERE device_id IN (?, ?, ?)", model.Now(), w.id["of blue"], w.id["in the hall"], w.id["core"])
	if _, err := w.e.st.RecheckPower(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.put("INSERT INTO tickets (id, channel_id, kind, ref, ticket_key, url, title, state, phase, created_at) VALUES (8, 1, 'jira', 'r8', 'OPS-8', 'https://jira.example.com/browse/OPS-8', ?, 'Open', 'new', 1)", "all from "+w.wordOf("the device pdu of blue"))
	w.link(8, w.one("SELECT id FROM issues WHERE code = 'power.single_source' AND device_id = ?", w.id["core"]))
	find := func(c *client, device, code string) map[string]any {
		t.Helper()
		for _, i := range c.do("GET", fmt.Sprintf("/issues?device=%d", w.id[device]), nil).want(t, 200).body["items"].([]any) {
			if m := i.(map[string]any); m["code"] == code {
				return m
			}
		}
		t.Fatalf("no %s of the device %s", code, device)
		return nil
	}
	if i := find(w.a, "core", "power.single_source"); i["subject"] != w.wordOf("the device pdu of blue") {
		t.Errorf("the one way of the switch, for an admin: %v", i)
	}
	if i := find(p.c, "core", "power.single_source"); i["subject"] != "" || i["value"] != 2.0 {
		t.Errorf("the one way of the switch: %v", i)
	}
	all, theirs := find(w.a, "pdu", "power.failover_over"), find(p.c, "pdu", "power.failover_over")
	if all["detail"] == "" || all["value"] == nil {
		t.Errorf("what fails, for an admin: %v", all)
	}
	// Their own source has its name, and by how much it would be over is of others as well.
	if theirs["subject"] != w.wordOf("a source") && theirs["subject"] == "" || theirs["detail"] != "" || theirs["value"] != nil {
		t.Errorf("what fails: %v", theirs)
	}
	for _, path := range []string{"/issues", "/issues?q=power", "/wall", "/overview", "/issues/graph", fmt.Sprintf("/devices/%d", w.id["core"]), fmt.Sprintf("/devices/%d", w.id["pdu"]),
		fmt.Sprintf("/devices/%d/feeds", w.id["core"]), fmt.Sprintf("/devices/%d/timeline", w.id["core"]), fmt.Sprintf("/devices/%d/timeline", w.id["pdu"])} {
		w.look(p, path, p.c.do("GET", path, nil).want(t, 200))
	}
	// Of what is all theirs they have the numbers too.
	w.put("UPDATE power_sources SET rated_w = 100 WHERE id = ?", w.id["source hall"])
	w.put("DELETE FROM cables WHERE id IN (SELECT cable_id FROM cable_ends WHERE device_id = ? AND port = '21')", w.id["pdu"])
	if _, err := w.e.st.RecheckPower(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, i := range p.c.do("GET", "/issues?code=power.over", nil).want(t, 200).body["items"].([]any) {
		if m := i.(map[string]any); m["value"] == nil || m["subject"] == "" {
			t.Errorf("a part of their own that is over: %v", m)
		}
	}
}

// A work order of what was deleted is its maker's and of who is to do it, and of those who see everything.
func TestNarrowWorkOfWhatIsGone(t *testing.T) {
	w := newWorld(t)
	of := w.who(operator)
	stranger, blue := of["one room"], of["a team"]
	owner := at{team: "Blue"}
	device := w.make("/devices", map[string]any{"name": w.word("a device of Blue in no rack", owner), "kind": "server", "team_id": w.id["Blue"]})
	w.id["loose"] = device
	order := blue.c.do("POST", "/work-orders", map[string]any{"title": w.word("the order for it", owner), "notes": w.word("its notes", owner)}).want(t, 201)
	at1 := fmt.Sprintf("/work-orders/%v", order.body["id"])
	step := blue.c.do("POST", at1+"/steps", map[string]any{"kind": "remove", "device_id": device, "text": w.word("the step", owner)}).want(t, 201)
	// Its words alone: by whoever has the order, and for the others it is not there.
	words := fmt.Sprintf("%s/steps/%v/text", at1, step.body["id"])
	stranger.c.do("PUT", words, map[string]any{"text": "taken over"}, "If-Match", step.header.Get("ETag")).want(t, 404)
	blue.c.do("PUT", words, map[string]any{"text": w.word("the step, ticked", owner)}, "If-Match", step.header.Get("ETag")).want(t, 200)
	// A rack of the far room that was cleared and is deleted then, with the order that cleared it, for somebody of the hall.
	far := at{room: "far"}
	w.id["to go"] = w.make("/racks", map[string]any{"room_id": w.id["far"], "name": w.word("a rack to go", far), "x_mm": 6000, "y_mm": 6000})
	other := w.make("/work-orders", map[string]any{"title": w.word("clear the rack", far)})
	at2 := fmt.Sprintf("/work-orders/%d", other)
	w.a.do("POST", at2+"/steps", map[string]any{"kind": "install", "device": map[string]any{"name": "later", "kind": "server", "rack_id": w.id["to go"], "position_u": 2}}).want(t, 201)
	never := stranger.c.do("GET", "/work-orders/888888", nil)
	for _, when := range []string{"while they are there", "after they were deleted"} {
		for _, path := range []string{at1, at2} {
			alike(t, "the order "+path+" "+when, stranger.c.do("GET", path, nil), never)
			stranger.c.do("PUT", path, map[string]any{"title": "taken over"}, "If-Match", `"2"`).want(t, 404)
			stranger.c.do("DELETE", path, nil, "If-Match", `"2"`).want(t, 404)
			w.a.do("GET", path, nil).want(t, 200)
		}
		for _, path := range []string{"/work-orders", "/work-orders?limit=100", "/audit?entity=work_order", "/search?q=zq&kind=work_order"} {
			w.look(stranger, path+" "+when, stranger.c.do("GET", path, nil))
		}
		blue.c.do("GET", at1, nil).want(t, 200)
		if when == "while they are there" {
			w.gone("devices", "loose")
			w.gone("racks", "to go")
		}
	}
	// Whoever is to do it keeps it as well.
	tag := w.a.do("GET", at2, nil).header.Get("ETag")
	w.a.do("PUT", at2, map[string]any{"title": "clear the rack", "assignee_id": stranger.id}, "If-Match", tag).want(t, 200)
	stranger.c.do("GET", at2, nil).want(t, 200)
}

// A network says which of its addresses something elsewhere has, and not which addresses there are elsewhere.
func TestNarrowWideNetworks(t *testing.T) {
	w := newWorld(t)
	p := w.who(operator)["one site"]
	w.make("/devices", map[string]any{"name": "bmc of the far room", "kind": "server", "rack_id": w.id["distant"], "position_u": 30, "host_ip": "10.200.5.5", "bmc_address": "10.201.6.6"})
	w.make("/reservations", map[string]any{"address": "172.20.1.9", "name": "vip", "device_id": w.id["far away"]})
	w.make("/reservations", map[string]any{"address": "10.72.4.4", "name": "nobody's in the network of the far site"})
	// They write down what they want for their site, and whether a network of another one is in it is not said: one could
	// halve the ranges until it is found.
	made := map[string]float64{}
	for _, cidr := range []string{"10.0.0.0/8", "0.0.0.0/0", "10.72.0.0/15", "10.72.4.0/24", "10.200.0.0/15", "10.200.5.5/32", "172.16.0.0/12"} {
		r := p.c.do("POST", "/prefixes", map[string]any{"cidr": cidr, "site_id": w.id["near"], "name": "of their making"}).want(t, 201)
		w.look(p, "a network "+cidr, r)
		made[cidr] = r.body["id"].(float64)
	}
	addresses := func(id any) string {
		return string(p.c.do("GET", fmt.Sprintf("/prefixes/%v/addresses?limit=1000", id), nil).want(t, 200).raw)
	}
	// None of them says which addresses others have, but for those in a network that was given to their site.
	hidden := []string{"10.200.5.5", "10.201.6.6", "172.20.1.9", "10.72.4.4"}
	for cidr, id := range made {
		text := addresses(id)
		for _, a := range hidden {
			if strings.Contains(text, `"address":"`+a+`"`) {
				t.Errorf("%s tells of %s", cidr, a)
			}
		}
	}
	for _, cidr := range []string{"10.72.4.0/24", "10.200.0.0/15", "172.16.0.0/12"} {
		if n := p.c.do("GET", fmt.Sprintf("/prefixes/%v", made[cidr]), nil).want(t, 200).body["used"]; n != 0.0 {
			t.Errorf("%s has %v addresses in use", cidr, n)
		}
	}
	// The first free address is one that nobody has all the same, as it would be refused for a device.
	if r := p.c.do("GET", fmt.Sprintf("/prefixes/%v/addresses", made["10.200.5.5/32"]), nil).want(t, 200); r.body["first_free"] != "" {
		t.Errorf("an address that something has is offered: %s", r.raw)
	}
	// One that an admin gave to their site says it, by what is not said; also a smaller one that they make in it. Given
	// another range by them, it is of their making.
	given := w.make("/prefixes", map[string]any{"cidr": "10.201.0.0/16", "site_id": w.id["near"], "name": "given to them"})
	within := p.c.do("POST", "/prefixes", map[string]any{"cidr": "10.201.6.0/24", "site_id": w.id["near"], "name": "a part of it"}).want(t, 201)
	for _, id := range []any{given, within.body["id"]} {
		if text := addresses(id); !strings.Contains(text, `"address":"10.201.6.6","uses":[{"kind":"elsewhere"}]`) {
			t.Errorf("an address in a network that was given to their site: %s", text)
		}
	}
	at := fmt.Sprintf("/prefixes/%d", given)
	p.c.do("PUT", at, map[string]any{"cidr": "10.201.0.0/16", "site_id": w.id["near"], "name": "renamed"}, "If-Match", `"1"`).want(t, 200)
	if !strings.Contains(addresses(given), "10.201.6.6") {
		t.Error("another name made it another network")
	}
	p.c.do("PUT", at, map[string]any{"cidr": "10.200.0.0/14", "site_id": w.id["near"], "name": "wider"}, "If-Match", `"2"`).want(t, 200)
	if text := addresses(given); strings.Contains(text, "10.201.6.6") || strings.Contains(text, "10.200.5.5") {
		t.Errorf("a range of their own making tells of what others have: %s", text)
	}
	// What is in use in their own site is, by whomever: in the cage stands a device that who has the hall alone does not see.
	q := w.who(operator)["one room"]
	near := w.one("SELECT id FROM prefixes WHERE cidr = '10.70.0.0/16'")
	taken := w.one("SELECT count(*) FROM devices WHERE id = ? AND host_ip = '10.70.5.7'", w.id["of blue"])
	g := q.c.do("GET", fmt.Sprintf("/prefixes/%d/addresses?limit=1000", near), nil).want(t, 200)
	if taken != 1 || !strings.Contains(string(g.raw), `"address":"10.70.5.7","uses":[{"kind":"elsewhere"}]`) {
		t.Errorf("an address that a device in the cage has: %d %s", taken, g.raw)
	}
}

// What an object on the plan stands for is a device of theirs, or it is none that is there.
func TestNarrowObjectOfADevice(t *testing.T) {
	w := newWorld(t)
	of := w.who(operator)
	p := of["one room"]
	unit := w.make("/devices", map[string]any{"name": w.word("a cooling unit of Blue", at{team: "Blue"}), "kind": "cooling", "team_id": w.id["Blue"], "host_ip": "10.70.99.1"})
	ask := func(device any) map[string]any {
		return map[string]any{"room_id": w.id["hall"], "kind": "cooling", "device_id": device, "x_mm": 1, "y_mm": 1, "w_mm": 100, "d_mm": 100}
	}
	layout := func(device any) map[string]any { return map[string]any{"add_objects": []any{ask(device)}} }
	never, neverLaid := p.c.do("POST", "/room-objects", ask(888888)).want(t, 422, "not_found"), p.c.do("POST", fmt.Sprintf("/rooms/%d/layout", w.id["hall"]), layout(888888))
	for _, device := range []int64{unit, w.id["far away"], w.id["far pdu"]} {
		r := p.c.do("POST", "/room-objects", ask(device))
		w.look(p, "an object that stands for what is not theirs", r)
		alike(t, "an object that stands for what is not theirs", r, never)
		alike(t, "the same in a plan", p.c.do("POST", fmt.Sprintf("/rooms/%d/layout", w.id["hall"]), layout(device)), neverLaid)
	}
	// One that an admin has drawn there is of the room, as its rack would be, and can be moved about in it.
	drawn := w.a.do("POST", "/room-objects", ask(unit)).want(t, 201)
	at := fmt.Sprintf("/room-objects/%v", drawn.body["id"])
	body := ask(unit)
	body["x_mm"] = 700
	p.c.do("PUT", at, body, "If-Match", drawn.header.Get("ETag")).want(t, 200)
	if d := p.c.do("GET", fmt.Sprintf("/devices/%d", unit), nil).want(t, 200); d.body["room_id"] != float64(w.id["hall"]) {
		t.Errorf("the cooling unit that stands in the hall: %s", d.raw)
	}
	of["a team and a room"].c.do("GET", fmt.Sprintf("/devices/%d", unit), nil).want(t, 200)
	of["red"].c.do("GET", fmt.Sprintf("/devices/%d", unit), nil).want(t, 404)
}

// That a device of theirs stands in a rack of others gives them its units there and no more.
func TestNarrowDeviceInARackOfOthers(t *testing.T) {
	w := newWorld(t)
	p := w.who(operator)["red"]
	id := w.id["red at blue"]
	path := fmt.Sprintf("/devices/%d", id)
	kept := func() int64 {
		return w.one("SELECT count(*) FROM rack_reservations WHERE rack_id = ?", w.id["blue"])
	}
	before := kept()
	move := func(more map[string]any, unit int) reply {
		body := map[string]any{"items": []any{map[string]any{"id": id, "version": p.c.do("GET", path, nil).fine(t).body["version"], "rack_id": w.id["blue"], "position_u": unit}}}
		for k, v := range more {
			body[k] = v
		}
		return p.c.do("POST", "/devices/move", body)
	}
	for _, more := range []map[string]any{nil, {"force": true}, {"reservations": []int64{w.id["units blue"]}}} {
		for _, unit := range []int{25, 40} {
			r := move(more, unit).want(t, 403)
			w.look(p, fmt.Sprintf("a move to U%d with %v", unit, more), r)
		}
	}
	// A reservation that they do not see is not there for them.
	alike(t, "a reservation of Blue", move(map[string]any{"reservations": []int64{w.id["units blue"]}}, 3), move(map[string]any{"reservations": []int64{888888}}, 3))
	save := func(query string, unit, height int) reply {
		d := p.c.do("GET", path, nil).fine(t)
		return p.c.do("PUT", path+query, map[string]any{"name": d.body["name"], "kind": "server", "rack_id": w.id["blue"], "position_u": unit, "height_u": height, "team_id": w.id["Red"]}, "If-Match", d.header.Get("ETag"))
	}
	for _, query := range []string{"", "?force=true"} {
		w.look(p, "a device that grows", save(query, 3, 28).want(t, 403))
		w.look(p, "a device on units that are reserved", save(query, 40, 1).want(t, 403))
	}
	r := p.c.do("POST", "/devices/bulk", map[string]any{"items": []any{map[string]any{"id": id, "version": p.c.do("GET", path, nil).body["version"]}}, "set": map[string]any{"status": "staged"}})
	r.want(t, 200)
	save("", 3, 1).want(t, 200)
	if n := kept(); n != before {
		t.Errorf("%d reservations of Blue are left of %d", n, before)
	}
	// A reservation there is refused without a word of the one that is.
	for _, unit := range []int{12, 40} {
		w.look(p, "a reservation in the rack of Blue", p.c.do("POST", "/rack-reservations", map[string]any{"rack_id": w.id["blue"], "name": "mine", "position_u": unit}).want(t, 403))
	}
}

// A room goes to another site by the word of who is an operator of both.
func TestNarrowRoomToAnotherSite(t *testing.T) {
	w := newWorld(t)
	for _, places := range [][]map[string]any{
		{{"room_id": w.id["hall"], "role": "operator"}, {"site_id": w.id["away"], "role": "viewer"}},
		{{"room_id": w.id["hall"], "role": "operator"}, {"site_id": w.id["away"], "role": "operator"}},
		{{"site_id": w.id["near"], "role": "operator"}, {"site_id": w.id["away"], "role": "viewer"}},
		{{"site_id": w.id["near"], "role": "operator"}, {"site_id": w.id["away"], "role": "operator"}},
	} {
		p := &person{name: "one of two sites", rooms: []string{"hall", "far", "away", "near", "cage"}}
		w.sign(p, viewer, false, places)
		tag := p.c.do("GET", fmt.Sprintf("/rooms/%d", w.id["hall"]), nil).fine(t).header.Get("ETag")
		save := func(site, name string) reply {
			return p.c.do("PUT", fmt.Sprintf("/rooms/%d", w.id["hall"]), map[string]any{"site_id": w.id[site], "name": name, "width_mm": 12000, "depth_mm": 9000}, "If-Match", tag)
		}
		if places[0]["site_id"] != nil && places[1]["role"] == "operator" {
			save("away", "moved").want(t, 200)
			continue
		}
		save("away", "moved").want(t, 403)
		save("near", w.wordOf("the room hall")).want(t, 200)
	}
}

// The line of the log about a part or a cable of theirs that somebody else wrote calls it as it is now: what it said then
// can name another place.
func TestNarrowAuditSummaries(t *testing.T) {
	w := newWorld(t)
	p := w.who(operator)["one room"]
	far := at{room: "far"}
	w.a.do("POST", fmt.Sprintf("/spares/%d/take", w.id["spare hall"]), map[string]any{"count": 2, "device_id": w.id["far away"], "note": w.word("why it was taken", far)}).fine(t)
	w.a.do("POST", fmt.Sprintf("/spares/%d/take", w.id["spare hall"]), map[string]any{"count": 1, "device_id": w.id["in the hall"], "note": "a note that they may read"}).fine(t)
	// A cable that went to the far room and is brought back into the hall, a window that was of the far room, and units that
	// were reserved in a rack there.
	id := w.make("/cables", map[string]any{"kind": "copper", "a": map[string]any{"device_id": w.id["core"], "port": "q1"}, "b": map[string]any{"device_id": w.id["far away"], "port": "q1"}})
	put := func(path string, body map[string]any) {
		t.Helper()
		w.a.do("PUT", path, body, "If-Match", w.a.do("GET", path, nil).fine(t).header.Get("ETag")).fine(t)
	}
	put(fmt.Sprintf("/cables/%d", id), map[string]any{"kind": "copper", "a": map[string]any{"device_id": w.id["core"], "port": "q1"}, "b": map[string]any{"device_id": w.id["in the hall"], "port": "q2"}})
	put(fmt.Sprintf("/quiet-times/%d", w.id["quiet far away"]), map[string]any{"device_id": w.id["core"], "ends_at": soon(), "reason": "of the hall now"})
	put(fmt.Sprintf("/rack-reservations/%d", w.id["units distant"]), map[string]any{"rack_id": w.id["open"], "name": "of the hall now", "position_u": 38})
	put(fmt.Sprintf("/power/circuits/%d", w.id["circuit far"]), map[string]any{"panel_id": w.id["panel hall"], "name": "of the hall now", "volts": 230, "amps": 16})
	// All that is said of them is of the hall now.
	for table, key := range map[string]string{"quiet_times": "quiet far away", "rack_reservations": "units distant", "power_circuits": "circuit far"} {
		for i := range w.things[table] {
			if k := &w.things[table][i]; k.id == w.id[key] {
				k.at = at{room: "hall"}
			}
		}
	}
	names := map[string]string{}
	for _, entity := range []string{"", "spare", "cable", "quiet_time", "rack_reservation", "power_circuit", "rack_check"} {
		path := "/audit?limit=1000&entity=" + entity
		r := p.c.do("GET", path, nil).want(t, 200)
		w.look(p, path, r)
		for _, e := range r.body["items"].([]any) {
			m := e.(map[string]any)
			if m["summary"] == "" {
				t.Errorf("an entry with no name: %v", m)
			}
			// The newest of each.
			if k := fmt.Sprint(m["entity"]); names[k] == "" {
				names[k] = m["summary"].(string)
			}
		}
	}
	for entity, want := range map[string]string{"spare": w.wordOf("a spare part"), "cable": w.wordOf("the device core") + ":q1", "rack_reservation": "of the hall now", "power_circuit": "of the hall now", "rack_check": w.wordOf("the rack red")} {
		if !strings.Contains(names[entity], want) {
			t.Errorf("an entry about a %s says %q, and not %q", entity, names[entity], want)
		}
	}
	w.look(p, "the log by a word", p.c.do("GET", "/audit?q="+w.wordOf("the device far away"), nil).want(t, 200))
	if n := len(p.c.do("GET", "/audit?q="+w.wordOf("the device far away"), nil).body["items"].([]any)); n != 0 {
		t.Errorf("%d entries are found by the name of a device in the far room", n)
	}
	// How many went where: into a device elsewhere, which is not named, and into one of theirs.
	moves := p.c.do("GET", "/spares/moves", nil).want(t, 200)
	w.look(p, "the moves of spare parts", moves)
	list := moves.body["items"].([]any)
	if first, last := list[0].(map[string]any), list[len(list)-1].(map[string]any); first["count"] != 1.0 || first["device_id"] != float64(w.id["in the hall"]) || first["note"] == "" || last["count"] != 2.0 || last["device_id"] != nil || last["note"] != nil {
		t.Errorf("the moves of spare parts: %s", moves.raw)
	}
}

// A maintenance window of several things can be made one of a single thing by whoever has all of them.
func TestNarrowQuietOfSeveralToOne(t *testing.T) {
	w := newWorld(t)
	p := w.who(operator)["one room"]
	ends := map[string]any{"ends_at": soon(), "reason": "x"}
	with := func(kv ...any) map[string]any {
		out := map[string]any{"ends_at": ends["ends_at"], "reason": "x"}
		for i := 0; i < len(kv); i += 2 {
			out[kv[i].(string)] = kv[i+1]
		}
		return out
	}
	r := p.c.do("POST", "/quiet-times", with("device_ids", []int64{w.id["in the hall"], w.id["core"]})).want(t, 201)
	path := fmt.Sprintf("/quiet-times/%v", r.body["id"])
	for _, body := range []map[string]any{with("rack_id", w.id["open"]), with("device_ids", []int64{w.id["core"], w.id["pdu"]}), with("device_id", w.id["core"]), with("room_id", w.id["hall"])} {
		r = p.c.do("PUT", path, body, "If-Match", r.header.Get("ETag")).want(t, 200)
	}
	p.c.do("PUT", path, with("rack_id", w.id["distant"]), "If-Match", r.header.Get("ETag")).want(t, 422, "not_found")
	p.c.do("PUT", path, with(), "If-Match", r.header.Get("ETag")).want(t, 403)
}

// What a port is on record to lead to beyond a patch panel is told to who sees that device as well.
func TestNarrowDriftBeyondAPanel(t *testing.T) {
	w := newWorld(t)
	p := w.who(operator)["one room"]
	panel := w.make("/devices", map[string]any{"name": "patch hall", "kind": "patch_panel", "panel_ports": 24, "rack_id": w.id["open"], "position_u": 20})
	w.keep("devices", "", panel, at{room: "hall"}, true)
	drift := func(port, beyond string, i int) {
		w.make("/cables", map[string]any{"kind": "copper", "a": map[string]any{"device_id": w.id["core"], "port": port}, "b": map[string]any{"device_id": panel, "port": fmt.Sprintf("F%d", i)}})
		w.make("/cables", map[string]any{"kind": "copper", "a": map[string]any{"device_id": panel, "port": fmt.Sprintf("R%d", i)}, "b": map[string]any{"device_id": w.id[beyond], "port": fmt.Sprintf("eth%d", 4+i)}})
		// The switch sees a server of the hall there.
		w.put("INSERT INTO observed_neighbors (device_id, local_port, chassis_id, system_name, port_id, mgmt_address, source) SELECT ?, ?, '', d.name, 'eth0', d.host_ip, 'ssh' FROM devices d WHERE d.id = ?", w.id["core"], port, w.id["in the hall"])
	}
	drift("Eth1/20", "far away", 1)
	drift("Eth1/21", "of red", 2)
	d := w.a.do("GET", fmt.Sprintf("/devices/%d", w.id["core"]), nil).fine(t)
	w.a.do("PUT", fmt.Sprintf("/devices/%d", w.id["core"]), map[string]any{"name": d.body["name"], "kind": "switch", "rack_id": d.body["rack_id"], "position_u": d.body["position_u"], "recorded_hostname": "again", "host_ip": d.body["host_ip"]}, "If-Match", d.header.Get("ETag")).fine(t)
	items := func(c *client) map[string]string {
		out := map[string]string{}
		for _, i := range c.do("GET", "/drift", nil).want(t, 200).body["items"].([]any) {
			if m := i.(map[string]any); m["device_id"] == float64(w.id["core"]) {
				out[fmt.Sprint(m["field"])] = fmt.Sprint(m["recorded"])
			}
		}
		return out
	}
	if all := items(w.a); !strings.Contains(all["Eth1/20"], w.wordOf("the device far away")) || !strings.Contains(all["Eth1/21"], w.wordOf("the device of red")) {
		t.Fatalf("what does not match, for an admin: %v", all)
	}
	if theirs := items(p.c); theirs["Eth1/20"] != "" || !strings.Contains(theirs["Eth1/21"], w.wordOf("the device of red")) {
		t.Errorf("what does not match: %v", theirs)
	}
	for _, path := range []string{"/drift", fmt.Sprintf("/devices/%d", w.id["core"]), fmt.Sprintf("/devices/%d/ports", w.id["core"]), fmt.Sprintf("/devices/%d/trace?port=Eth1/20", w.id["core"]), "/cables", fmt.Sprintf("/cables/map?room_id=%d", w.id["hall"])} {
		w.look(p, path, p.c.do("GET", path, nil).want(t, 200))
	}
}

// A ticket that was about faults in two places has no title for who sees one of them, also when the other fault is gone.
func TestNarrowTicketOfWhatIsGone(t *testing.T) {
	w := newWorld(t)
	p := w.who(operator)["one room"]
	issue := func(d string) int64 {
		return w.one("SELECT min(id) FROM issues WHERE closed_at IS NULL AND device_id = ?", w.id[d])
	}
	ticket := func(id int, title string, issues ...int64) {
		w.put("INSERT INTO tickets (id, channel_id, kind, ref, ticket_key, url, title, state, phase, created_at) VALUES (?, 1, 'jira', ?, ?, 'https://jira.example.com', ?, 'Open', 'new', 1)", id, fmt.Sprint("r", id), fmt.Sprint("OPS-", id), title)
		for _, i := range issues {
			w.link(int64(id), i)
		}
	}
	ticket(7, "a rack switch went: "+w.wordOf("the device far away"), issue("in the hall"), issue("far away"))
	ticket(9, "of the hall alone", issue("core"))
	path := fmt.Sprintf("/issues?device=%d", w.id["in the hall"])
	w.look(p, "the issue", p.c.do("GET", path, nil).want(t, 200))
	w.gone("devices", "far away")
	r := p.c.do("GET", path, nil).want(t, 200)
	w.look(p, "the issue after the far device was deleted", r)
	if !strings.Contains(string(r.raw), "OPS-7") {
		t.Errorf("the ticket of their own fault: %s", r.raw)
	}
	if r := p.c.do("GET", fmt.Sprintf("/issues?device=%d", w.id["core"]), nil).want(t, 200); !strings.Contains(string(r.raw), "of the hall alone") {
		t.Errorf("a ticket about what is theirs: %s", r.raw)
	}
}

// link puts an issue with a ticket, as a channel does.
func (w *world) link(ticket, issue int64) {
	w.t.Helper()
	ctx := context.Background()
	if err := w.e.st.Write(ctx, func(tx *sql.Tx) error { return w.e.st.LinkTicket(ctx, tx, ticket, issue) }); err != nil {
		w.t.Fatal(err)
	}
}

// What was marked at a rack of theirs of a device of others stays the others' when that device is deleted.
func TestNarrowCheckOfADeletedDevice(t *testing.T) {
	w := newWorld(t)
	of := w.who(operator)
	p := of["a team"]
	path := fmt.Sprintf("/rack-checks/%d", w.id["check blue"])
	w.a.do("POST", path+"/found", map[string]any{"position_u": 30, "serial": "FOUND-1", "note": "nobody knows it"}).fine(t)
	w.gone("devices", "red at blue")
	r := p.c.do("GET", path, nil).want(t, 200)
	w.look(p, "the check after the device was deleted", r)
	if !strings.Contains(string(r.raw), "FOUND-1") {
		t.Errorf("what was found at the rack: %s", r.raw)
	}
	// Whoever has the room has all that was marked in it.
	if r := of["one site"].c.do("GET", path, nil).want(t, 200); !strings.Contains(string(r.raw), w.wordOf("a note at the rack")) {
		t.Errorf("the check for who has the room: %s", r.raw)
	}
}

// A neighbor of a switch is told when it is a device of theirs and of nobody else's, whatever address they write down.
func TestNarrowNeighborByAddress(t *testing.T) {
	w := newWorld(t)
	p := w.who(operator)["one room"]
	path := fmt.Sprintf("/devices/%d/ports", w.id["core"])
	for _, c := range []struct{ field, address string }{{"snmp_address", "10.250.0.9"}, {"bmc_address", "10.250.0.9"}, {"host_ip", "10.250.0.9"}} {
		w.put("UPDATE observed_neighbors SET mgmt_address = ? WHERE device_id = ? AND local_port = 'Eth1/8'", c.address, w.id["core"])
		w.look(p, "the ports", p.c.do("GET", path, nil).want(t, 200))
		at := fmt.Sprintf("/devices/%d", w.id["in the hall"])
		d := p.c.do("GET", at, nil).fine(t)
		p.c.do("PUT", at, map[string]any{"name": d.body["name"], "kind": "server", "rack_id": d.body["rack_id"], "position_u": d.body["position_u"], c.field: c.address}, "If-Match", d.header.Get("ETag")).want(t, 200)
		w.look(p, "the ports with that address as the "+c.field+" of a device of theirs", p.c.do("GET", path, nil).want(t, 200))
	}
}

// A view is shared with everybody by who is an operator of everything, when it is made and later.
func TestNarrowViewIsNotShared(t *testing.T) {
	w := newWorld(t)
	p := w.who(operator)["one room"]
	in := func(shared bool) map[string]any {
		return map[string]any{"page": "devices", "name": "for all", "query": "q=x", "shared": shared}
	}
	p.c.do("POST", "/views", in(true)).want(t, 403)
	r := p.c.do("POST", "/views", in(false)).want(t, 201)
	p.c.do("PUT", fmt.Sprintf("/views/%v", r.body["id"]), in(true), "If-Match", r.header.Get("ETag")).want(t, 403)
	if l := w.a.do("GET", "/views?page=devices", nil).want(t, 200); strings.Contains(string(l.raw), "for all") {
		t.Errorf("the views of an admin: %s", l.raw)
	}
}

// Who sees everything and is an operator of one room has the log of that room.
func TestAuditOfAnOperatorOfOneRoom(t *testing.T) {
	w := newWorld(t)
	w.put("INSERT INTO audit (at, actor, action, entity, entity_id, summary) VALUES (2, 'admin', 'credential.create', 'credential', 9001, ?)", w.word("root of the far room", at{room: "far"}))
	p := &person{name: "viewer of everything, operator of the hall", rooms: []string{"hall"}}
	w.sign(p, viewer, true, []map[string]any{{"room_id": w.id["hall"], "role": "operator"}})
	for _, path := range []string{"/audit?limit=1000", "/audit?entity=credential", "/audit?entity=power_source", "/audit?entity=settings", "/audit/actors", fmt.Sprintf("/audit?entity=device&entity_id=%d", w.id["far away"])} {
		w.look(p, path, p.c.do("GET", path, nil).want(t, 200))
	}
	for _, path := range []string{"/audit?entity=credential", "/audit?entity=power_source", "/audit?entity=settings"} {
		if n := len(p.c.do("GET", path, nil).body["items"].([]any)); n != 0 {
			t.Errorf("%s has %d entries", path, n)
		}
	}
	own := p.c.do("GET", fmt.Sprintf("/audit?entity=device&entity_id=%d", w.id["in the hall"]), nil).want(t, 200)
	if list := own.body["items"].([]any); len(list) == 0 || list[0].(map[string]any)["after"] == nil {
		t.Errorf("the history of a device in the hall: %s", own.raw)
	}
	entry := func(key string) int64 {
		return w.one("SELECT max(id) FROM audit WHERE entity = 'device' AND entity_id = ?", w.id[key])
	}
	p.c.do("GET", fmt.Sprintf("/audit/%d", entry("in the hall")), nil).want(t, 200)
	p.c.do("GET", fmt.Sprintf("/audit/%d", entry("far away")), nil).want(t, 404)
	// What they see besides is all of it, as before.
	p.c.do("GET", fmt.Sprintf("/devices/%d", w.id["far away"]), nil).want(t, 200)
}

// Where a rack stands and how large it is are for who has the room; what it is called and what is in it, for its team too.
func TestNarrowRackOnTheFloor(t *testing.T) {
	w := newWorld(t)
	of := w.who(operator)
	team, room := of["a team"], of["one site"]
	path := fmt.Sprintf("/racks/%d", w.id["blue"])
	save := func(p *person, more map[string]any) reply {
		r := p.c.do("GET", path, nil).fine(t)
		body := map[string]any{}
		for _, k := range []string{"name", "room_id", "team_id", "x_mm", "y_mm", "rotation", "width_mm", "depth_mm", "height_u", "status", "power_budget_w", "max_weight_kg", "description", "tags", "row_label", "locked"} {
			if v, ok := r.body[k]; ok {
				body[k] = v
			}
		}
		for k, v := range more {
			body[k] = v
		}
		return p.c.do("PUT", path, body, "If-Match", r.header.Get("ETag"))
	}
	for _, more := range []map[string]any{{"x_mm": 9000}, {"y_mm": 100}, {"rotation": 90}, {"width_mm": 3000}, {"depth_mm": 3000}, {"height_u": 48}, {"row_label": "Q"}, {"locked": true}} {
		save(team, more).want(t, 403)
	}
	save(team, map[string]any{"name": "Blue 1", "tags": []string{"ours"}, "description": "what we have in it", "status": "active"}).want(t, 200)
	version := w.one("SELECT version FROM racks WHERE id = ?", w.id["blue"])
	layout := map[string]any{"moves": []any{map[string]any{"entity": "rack", "id": w.id["blue"], "version": version, "x_mm": 9000, "y_mm": 100, "rotation": 0}}}
	if r := team.c.do("POST", fmt.Sprintf("/rooms/%d/layout", w.id["cage"]), layout); r.status != http.StatusForbidden && r.status != http.StatusNotFound {
		t.Errorf("a plan of the cage by who has a rack in it: %d %s", r.status, r.raw)
	}
	for _, more := range []map[string]any{{"x_mm": 9000}, {"rotation": 90}, {"height_u": 48}} {
		save(room, more).want(t, 200)
	}
}

// Two ports are cabled and a photo is named: what is there and not theirs is answered for as what never was.
func TestNarrowThereOrNot(t *testing.T) {
	w := newWorld(t)
	p := w.who(operator)["one room"]
	w.make("/cables", map[string]any{"kind": "copper", "a": map[string]any{"device_id": w.id["far away"], "port": "loose"}})
	link := func(device int64, port string) reply {
		return p.c.do("POST", "/cables/connect", map[string]any{"links": []any{map[string]any{"a": map[string]any{"device_id": w.id["in the hall"], "port": "z9"}, "b": map[string]any{"device_id": device, "port": port}}}})
	}
	never := link(888888, "loose")
	alike(t, "a port of the far room with a cable in it", link(w.id["far away"], "loose"), never)
	alike(t, "a port of the far room with none", link(w.id["far away"], "nothing"), never)
	found := func(photo int64) reply {
		return p.c.do("POST", fmt.Sprintf("/rack-checks/%d/found", w.id["check open"]), map[string]any{"position_u": 33, "serial": "S", "photo_id": photo})
	}
	mark := func(photo int64) reply {
		return p.c.do("PUT", fmt.Sprintf("/rack-checks/%d/marks/%d", w.id["check open"], w.id["in the hall"]), map[string]any{"verdict": "different", "note": "x", "photo_id": photo})
	}
	for _, key := range []string{"photo far away", "photo of distant"} {
		alike(t, "the "+key+" for what was found", found(w.id[key]), found(888888))
		alike(t, "the "+key+" for a mark", mark(w.id[key]), mark(888888))
	}
	// One of their own that shows something else is told as that.
	found(w.id["photo core"]).want(t, 422, "invalid")
}

// What is in the way of a change of their own device, or goes with it, can be at a device of others: they are told that it is
// there, and it stays as it is.
func TestNarrowWhatGoesWithTheirs(t *testing.T) {
	w := newWorld(t)
	p := w.who(operator)["one room"]
	save := func(key string, more map[string]any) reply {
		at := fmt.Sprintf("/devices/%d", w.id[key])
		d := p.c.do("GET", at, nil).fine(t)
		body := map[string]any{"name": d.body["name"], "kind": d.body["kind"], "rack_id": d.body["rack_id"], "position_u": d.body["position_u"]}
		for k, v := range more {
			body[k] = v
		}
		return p.c.do("PUT", at, body, "If-Match", d.header.Get("ETag"))
	}
	// As a patch panel it would have no such port, and as a PDU two of its cables would be in one outlet.
	for i, port := range []string{"7", "Outlet 7"} {
		w.make("/cables", map[string]any{"kind": "copper", "a": map[string]any{"device_id": w.id["in the hall"], "port": port}, "b": map[string]any{"device_id": w.id["far away"], "port": fmt.Sprintf("s%d", i)}})
	}
	for _, more := range []map[string]any{{"kind": "patch_panel", "panel_ports": 2}, {"kind": "pdu"}} {
		r := save("in the hall", more)
		w.look(p, fmt.Sprintf("a device that becomes %v", more), r)
		if r.status != 422 && r.status != 409 || !strings.Contains(string(r.raw), `"entity":"cable"`) {
			t.Errorf("a cable in the way: %d %s", r.status, r.raw)
		}
	}
	// To plan its cables around a move takes the role at their other ends.
	order := p.c.do("POST", "/work-orders", map[string]any{"title": "a move"}).want(t, 201)
	at := fmt.Sprintf("/work-orders/%v/steps", order.body["id"])
	r := p.c.do("POST", at, map[string]any{"kind": "move", "device_id": w.id["in the hall"], "rack_id": w.id["red"], "position_u": 35}).want(t, 201)
	r = p.c.do("POST", fmt.Sprintf("%s/%v/cables", at, r.body["id"]), nil)
	w.look(p, "the cables of a move", r)
	r.want(t, 403)
	// A PDU goes out of a circuit as it goes into one.
	w.a.do("PUT", fmt.Sprintf("/devices/%d/circuit", w.id["pdu"]), map[string]any{"circuit_id": w.id["circuit far"]}).fine(t)
	for _, to := range []any{nil, w.id["circuit hall"]} {
		r := p.c.do("PUT", fmt.Sprintf("/devices/%d/circuit", w.id["pdu"]), map[string]any{"circuit_id": to}).want(t, 403)
		w.look(p, "a PDU out of a circuit of others", r)
	}
	// Faults that are known already are known, and nothing is refused.
	ids := []int64{w.one("SELECT min(id) FROM issues WHERE closed_at IS NULL AND device_id = ?", w.id["in the hall"])}
	for _, n := range []float64{1, 0} {
		if r := p.c.do("POST", "/issues/ack", map[string]any{"ids": ids, "acked": true}).want(t, 200); r.body["changed"] != n {
			t.Errorf("faults that are known: %s, want %v", r.raw, n)
		}
	}
}

// The people of a room work through an order together: a step of it that takes a device away for good, and the order stays
// theirs, whoever of them made it and whoever does the step.
func TestNarrowWorkOfTheRoom(t *testing.T) {
	w := newWorld(t)
	of := w.who(operator)
	first, site := of["one room"], of["one site"]
	second := &person{name: "second of the room", rooms: []string{"hall"}}
	w.sign(second, operator, false, []map[string]any{{"room_id": w.id["hall"], "role": operator}})
	add := func(name string, unit int) int64 {
		return w.make("/devices", map[string]any{"name": name, "kind": "server", "rack_id": w.id["open"], "position_u": unit})
	}
	for _, by := range []*client{first.c, w.a} {
		tag := fmt.Sprintf("%p", by)
		order := by.do("POST", "/work-orders", map[string]any{"title": "out with the old", "kind": "remove"}).want(t, 201)
		at := fmt.Sprintf("/work-orders/%v", order.body["id"])
		var steps []reply
		for i := range 2 {
			id := add(fmt.Sprintf("old %d %s", i, tag), 20+i)
			steps = append(steps, by.do("POST", at+"/steps", map[string]any{"kind": "remove", "device_id": id, "delete_record": true}).want(t, 201))
		}
		for i, who := range []*person{second, first} {
			done := who.c.do("POST", fmt.Sprintf("%s/steps/%v/done", at, steps[i].body["id"]), map[string]any{}, "If-Match", steps[i].header.Get("ETag")).want(t, 200)
			w.look(who, "a step that is done", done)
			for _, p := range []*person{first, second, site} {
				p.c.do("GET", at, nil).want(t, 200)
				if l := p.c.do("GET", "/work-orders?limit=100", nil).want(t, 200); !strings.Contains(string(l.raw), fmt.Sprintf(`"id":%v,`, order.body["id"])) {
					t.Errorf("%s: the order is not among theirs once %s did a step", p.name, who.name)
				}
			}
			// Whoever has nothing in the room has nothing of it, before and after.
			of["a team"].c.do("GET", at, nil).want(t, 404)
		}
	}
	// A device that has gone to another room, and is deleted there, takes the order with it.
	moved := add("moved away", 28)
	order := w.make("/work-orders", map[string]any{"title": "a move", "kind": "move"})
	at := fmt.Sprintf("/work-orders/%d", order)
	w.a.do("POST", at+"/steps", map[string]any{"kind": "note", "text": "x"}).want(t, 201)
	w.a.do("POST", at+"/steps", map[string]any{"kind": "move", "device_id": moved, "rack_id": w.id["distant"], "position_u": 30}).want(t, 201)
	d := w.a.do("GET", fmt.Sprintf("/devices/%d", moved), nil).fine(t)
	w.a.do("POST", "/devices/move", map[string]any{"items": []any{map[string]any{"id": moved, "version": d.body["version"], "rack_id": w.id["distant"], "position_u": 30}}}).want(t, 200)
	w.id["moved"] = moved
	w.gone("devices", "moved")
	for _, p := range []*person{first, site} {
		p.c.do("GET", at, nil).want(t, 404)
	}
}

// What an object of their plan stands for is somebody else's now and then: the object is theirs to change as it is.
func TestNarrowObjectOfSomethingElsewhere(t *testing.T) {
	w := newWorld(t)
	p := w.who(operator)["one room"]
	body := map[string]any{"room_id": w.id["hall"], "kind": "sensor", "device_id": w.id["pdu of blue"], "label": "north", "x_mm": 1, "y_mm": 1, "w_mm": 100, "d_mm": 100}
	drawn := w.a.do("POST", "/room-objects", body).want(t, 201)
	at := fmt.Sprintf("/room-objects/%v", drawn.body["id"])
	body["x_mm"], body["label"] = 700, "south"
	r := p.c.do("PUT", at, body, "If-Match", drawn.header.Get("ETag")).want(t, 200)
	// Of another kind, or for another device, it is asked for as a new one is.
	body["kind"] = "cooling"
	p.c.do("PUT", at, body, "If-Match", r.header.Get("ETag")).want(t, 422, "not_found")
	body["kind"], body["device_id"] = "sensor", w.id["far pdu"]
	p.c.do("PUT", at, body, "If-Match", r.header.Get("ETag")).want(t, 422, "not_found")
	delete(body, "device_id")
	p.c.do("PUT", at, body, "If-Match", r.header.Get("ETag")).want(t, 200)
}

// A unit on the floor is theirs by the plan alone: what would take it off the plan is refused with why, and goes through
// once it has another place.
func TestNarrowUnitOnTheFloor(t *testing.T) {
	w := newWorld(t)
	p := w.who(operator)["one room"]
	unit := w.make("/devices", map[string]any{"name": "CRAC 2", "kind": "cooling"})
	object := map[string]any{"room_id": w.id["hall"], "kind": "cooling", "device_id": unit, "x_mm": 1, "y_mm": 1, "w_mm": 100, "d_mm": 100}
	drawn := w.a.do("POST", "/room-objects", object).want(t, 201)
	at, on := fmt.Sprintf("/devices/%d", unit), fmt.Sprintf("/room-objects/%v", drawn.body["id"])
	bare := map[string]any{"room_id": w.id["hall"], "kind": "cooling", "x_mm": 1, "y_mm": 1, "w_mm": 100, "d_mm": 100}
	save := func(more map[string]any) reply {
		body := map[string]any{"name": "CRAC 2", "kind": "cooling"}
		for k, v := range more {
			body[k] = v
		}
		return p.c.do("PUT", at, body, "If-Match", p.c.do("GET", at, nil).fine(t).header.Get("ETag"))
	}
	for what, r := range map[string]reply{
		"the object is deleted":        p.c.do("DELETE", on, nil, "If-Match", drawn.header.Get("ETag")),
		"it stands for nothing":        p.c.do("PUT", on, bare, "If-Match", drawn.header.Get("ETag")),
		"the plan is saved without it": p.c.do("POST", fmt.Sprintf("/rooms/%d/layout", w.id["hall"]), map[string]any{"remove": []any{map[string]any{"entity": "room_object", "id": drawn.body["id"], "version": drawn.body["version"]}}}),
		"it is another kind":           save(map[string]any{"kind": "server"}),
	} {
		if r.status != 403 || r.body["code"] != "no_place_of_yours" || !strings.Contains(fmt.Sprint(r.body["detail"]), "plan") {
			t.Errorf("%s: %d %s", what, r.status, r.raw)
		}
	}
	p.c.do("GET", at, nil).want(t, 200)
	save(map[string]any{"rack_id": w.id["open"], "position_u": 30}).want(t, 200)
	p.c.do("DELETE", on, nil, "If-Match", drawn.header.Get("ETag")).want(t, 204)
	p.c.do("GET", at, nil).want(t, 200)
}

// Whoever plans to take a device out of its rack is told then that it would be in no place of theirs.
func TestNarrowPlannedOutOfItsRack(t *testing.T) {
	w := newWorld(t)
	of := w.who(operator)
	plan := func(p *person, device int64, more bool) reply {
		order := p.c.do("POST", "/work-orders", map[string]any{"title": "out", "kind": "remove"}).want(t, 201)
		body := map[string]any{"kind": "remove", "device_id": device}
		if more {
			body["delete_record"] = true
		}
		return p.c.do("POST", fmt.Sprintf("/work-orders/%v/steps", order.body["id"]), body)
	}
	if r := plan(of["one room"], w.id["in the hall"], false).want(t, 403); r.body["code"] != "no_place_of_yours" {
		t.Errorf("a step that would lose the device: %s", r.raw)
	}
	plan(of["one room"], w.id["in the hall"], true).want(t, 201)
	// One of their team by itself stays theirs, in a rack or in none.
	plan(of["red"], w.id["red at blue"], false).want(t, 201)
	// What is not theirs to change is refused for that.
	if r := plan(of["one room"], w.id["far away"], false); r.status != 422 && r.status != 404 {
		t.Errorf("a device of others: %d %s", r.status, r.raw)
	}
}
