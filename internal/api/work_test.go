package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
)

// workPlace makes a room with two racks of 42 units, a server in A01 at U10 and a switch in A01 at
// U40, with a cable between them. The ids are those of a new database: racks 1 and 2, devices 1
// and 2, cable 1.
func workPlace(t *testing.T, a *client) {
	t.Helper()
	a.do("POST", "/sites", map[string]any{"name": "Main"}).want(t, 201)
	a.do("POST", "/rooms", map[string]any{"site_id": 1, "name": "Hall", "width_mm": 10000, "depth_mm": 8000}).want(t, 201)
	a.do("POST", "/racks", map[string]any{"room_id": 1, "name": "A01", "x_mm": 0, "y_mm": 0}).want(t, 201)
	a.do("POST", "/racks", map[string]any{"room_id": 1, "name": "A02", "x_mm": 600, "y_mm": 0}).want(t, 201)
	a.do("POST", "/devices", map[string]any{"name": "web1", "kind": "server", "status": "active", "rack_id": 1, "position_u": 10}).want(t, 201)
	a.do("POST", "/devices", map[string]any{"name": "sw1", "kind": "switch", "status": "active", "rack_id": 1, "position_u": 40}).want(t, 201)
	a.do("POST", "/cables", map[string]any{"kind": "copper", "a": map[string]any{"device_id": 1, "port": "eno1"}, "b": map[string]any{"device_id": 2, "port": "Ethernet1"}}).want(t, 201)
}

// steps are the steps of a work order as the API sends them.
func steps(t *testing.T, c *client, order any) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, s := range c.do("GET", fmt.Sprintf("/work-orders/%v", order), nil).want(t, 200).body["steps"].([]any) {
		out = append(out, s.(map[string]any))
	}
	return out
}

// done marks a step done, as of the version it was read at.
func done(c *client, order, step any, version string, body any) reply {
	return c.do("POST", fmt.Sprintf("/work-orders/%v/steps/%v/done", order, step), body, "If-Match", version)
}

// A work order is planned step by step against the records, and each step that changes them
// does so when it is marked done, as if by hand, with the audit log saying it was.
func TestWorkOrderSteps(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	workPlace(t, a)
	o, v := e.user(a, "otto", "operator"), e.user(a, "vera", "viewer")

	// What a work order points at is checked: an address that is no link, a time and a window at
	// once, a user that is not there.
	for body, code := range map[string]string{
		`{"title":"x","ticket_url":"javascript:alert(1)"}`:                                       "invalid",
		`{"title":"x","starts_at":"2027-01-05T01:00:00Z","quiet_time_id":1}`:                     "invalid",
		`{"title":"x","assignee_id":99}`:                                                         "not_found",
		`{"title":"   "}`:                                                                        "required",
		`{"title":"x","starts_at":"2027-01-05T01:00:00Z","ends_at":"2027-01-05T00:00:00Z"}`:      "invalid",
		`{"title":"x","ends_at":"2027-01-05T00:00:00Z"}`:                                         "required",
		`{"title":"x","ticket_url":"https://tickets.example.net/browse/OPS-1","kind":"shuffle"}`: "invalid",
	} {
		var m map[string]any
		if err := json.Unmarshal([]byte(body), &m); err != nil {
			t.Fatal(err)
		}
		o.do("POST", "/work-orders", m).want(t, 422, code)
	}
	v.do("POST", "/work-orders", map[string]any{"title": "x"}).want(t, 403)
	// Who may be given one: those who may change the records, as its steps do.
	if got := fmt.Sprint(v.do("GET", "/work-orders/people", nil).want(t, 200).body["items"]); !strings.Contains(got, "otto") || strings.Contains(got, "vera") {
		t.Errorf("people: %s", got)
	}

	r := o.do("POST", "/work-orders", map[string]any{"title": "Move web1 to A02", "kind": "move", "state": "planned", "assignee_id": 2,
		"starts_at": "2027-01-05T01:00:00Z", "ticket_url": "https://tickets.example.net/browse/OPS-1"}).want(t, 201)
	if r.body["assignee"] != "otto" || r.body["created_by"] != "otto" || r.body["from"] != "2027-01-05T01:00:00.000Z" {
		t.Fatalf("made %s", r.raw)
	}
	id := r.body["id"]
	path := fmt.Sprintf("/work-orders/%v", id)

	// Each kind of step, planned with what it needs; a viewer plans none.
	plan := []map[string]any{
		{"kind": "note", "text": "Take the rail kit from the store room."},
		{"kind": "move", "device_id": 1, "rack_id": 2, "position_u": 20, "face": "front"},
		{"kind": "install", "device": map[string]any{"name": "web2", "kind": "server", "status": "active", "rack_id": 2, "position_u": 22, "height_u": 2}},
		{"kind": "connect", "cable": map[string]any{"kind": "copper", "a": map[string]any{"device_id": 1, "port": "eno2"}, "b": map[string]any{"device_id": 2, "port": "Ethernet2"}}},
		{"kind": "disconnect", "cable_id": 1},
	}
	for _, st := range plan {
		o.do("POST", path+"/steps", st).want(t, 201)
	}
	v.do("POST", path+"/steps", plan[0]).want(t, 403)
	for st, field := range map[string]string{
		`{"kind":"note"}`: "text",
		`{"kind":"move","device_id":1,"position_u":5}`:                                 "rack_id",
		`{"kind":"move","device_id":1,"rack_id":2}`:                                    "position_u",
		`{"kind":"move","device_id":9,"rack_id":2}`:                                    "device_id",
		`{"kind":"move","device_id":1,"rack_id":2,"position_u":43}`:                    "position_u",
		`{"kind":"install"}`:                                                           "device",
		`{"kind":"install","device":{"name":"sw1","kind":"switch","status":"active"}}`: "device.name",
		`{"kind":"disconnect","cable_id":7}`:                                           "cable_id",
	} {
		var m map[string]any
		if err := json.Unmarshal([]byte(st), &m); err != nil {
			t.Fatal(err)
		}
		if r := o.do("POST", path+"/steps", m); r.status < 400 || !strings.Contains(string(r.raw), `"field":"`+field+`"`) {
			t.Errorf("%s: %d %s", st, r.status, r.raw)
		}
	}
	list := steps(t, a, id)
	if len(list) != 5 {
		t.Fatalf("%d steps", len(list))
	}
	if m := list[1]; m["subject"] != "web1" || m["from"].(map[string]any)["rack_name"] != "A01" || m["to"].(map[string]any)["rack_name"] != "A02" {
		t.Errorf("the move is %v", m)
	}
	if m := list[2]; m["subject"] != "web2" || m["to"].(map[string]any)["height_u"] != 2.0 {
		t.Errorf("the install is %v", m)
	}
	if m := list[4]; m["subject"] != "web1 eno1 - sw1 Ethernet1" {
		t.Errorf("the disconnect is %v", m)
	}

	// Nothing changed in the records before the steps are done.
	if d := a.do("GET", "/devices/1", nil).want(t, 200).body; d["rack_id"] != 1.0 {
		t.Fatalf("web1 moved before the step was done: %v", d["rack_id"])
	}

	// The list finds it by its rack, its words and its assignee.
	for q, want := range map[string]int{"?rack=2": 1, "?rack=1": 1, "?q=OPS-1": 1, "?q=nothing": 0, "?open=true": 1, "?state=done": 0, "?assignee=1": 0} {
		if n := len(v.do("GET", "/work-orders"+q, nil).want(t, 200).body["items"].([]any)); n != want {
			t.Errorf("%s: %d, want %d", q, n, want)
		}
	}

	// Each step done makes its change, and the work order is under way after the first.
	for i, m := range list {
		r := done(o, id, m["id"], fmt.Sprintf(`"%v"`, m["version"]), nil).want(t, 200)
		if r.body["done_by"] != "otto" || r.body["done_at"] == nil {
			t.Errorf("step %d: %s", i+1, r.raw)
		}
		if i == 0 {
			if s := a.do("GET", path, nil).body["state"]; s != "under_way" {
				t.Errorf("after the first step it is %v", s)
			}
		}
	}
	if d := a.do("GET", "/devices/1", nil).want(t, 200).body; d["rack_id"] != 2.0 || d["position_u"] != 20.0 {
		t.Errorf("web1 is at %v U%v", d["rack_id"], d["position_u"])
	}
	if n := a.do("GET", "/devices?q=web2", nil).want(t, 200).body["total"]; n != 1.0 {
		t.Errorf("web2: %v", n)
	}
	cables := a.do("GET", "/cables", nil).want(t, 200).body["items"].([]any)
	if len(cables) != 1 || !strings.Contains(fmt.Sprint(cables[0]), "eno2") {
		t.Errorf("cables now: %v", cables)
	}
	w := a.do("GET", path, nil).want(t, 200).body
	if w["state"] != "done" || w["done_at"] == nil || w["steps_done"] != 5.0 {
		t.Errorf("after the last step: %v %v %v", w["state"], w["done_at"], w["steps_done"])
	}
	// What they changed is in the log as if by hand, each with the step that did it.
	log := string(a.do("GET", "/audit?limit=100", nil).want(t, 200).raw)
	for _, want := range []string{"device.move", "device.create", "cable.create", "cable.delete", "work_step.done", "Move web1 to A02: 2. move web1 to A02 U20"} {
		if !strings.Contains(log, want) {
			t.Errorf("the log has no %s", want)
		}
	}

	// A work order that is done keeps its steps as they were.
	o.do("POST", path+"/steps", plan[0]).want(t, 409, "closed")
	st := steps(t, a, id)[0]
	o.do("PUT", fmt.Sprintf("%s/steps/%v", path, st["id"]), plan[0], "If-Match", fmt.Sprintf(`"%v"`, st["version"])).want(t, 409, "closed")
	// Done already, by whom the answer says.
	done(o, id, st["id"], fmt.Sprintf(`"%v"`, st["version"]), nil).want(t, 409, "version_conflict")
}

// A step planned against records that changed since says what changed, and is done only when the
// person says to go on.
func TestWorkStepRecordsChanged(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	workPlace(t, a)
	id := a.do("POST", "/work-orders", map[string]any{"title": "Rework A02"}).want(t, 201).body["id"]
	path := fmt.Sprintf("/work-orders/%v", id)
	a.do("POST", path+"/steps", map[string]any{"kind": "move", "device_id": 1, "rack_id": 2, "position_u": 20}).want(t, 201)
	a.do("POST", path+"/steps", map[string]any{"kind": "install", "device": map[string]any{"name": "db1", "kind": "server", "status": "active", "rack_id": 2, "position_u": 30}}).want(t, 201)
	a.do("POST", path+"/steps", map[string]any{"kind": "disconnect", "cable_id": 1}).want(t, 201)

	// Somebody moves web1 by hand, puts another device where db1 goes, and moves the cable to
	// another port.
	a.do("POST", "/devices/move", map[string]any{"items": []any{map[string]any{"id": 1, "version": 1, "rack_id": 1, "position_u": 5}}}).want(t, 200)
	a.do("POST", "/devices", map[string]any{"name": "spare", "kind": "server", "status": "active", "rack_id": 2, "position_u": 30}).want(t, 201)
	c := a.do("GET", "/cables/1", nil).want(t, 200)
	a.do("PUT", "/cables/1", map[string]any{"kind": "copper", "a": map[string]any{"device_id": 1, "port": "eno3"}, "b": map[string]any{"device_id": 2, "port": "Ethernet1"}}, "If-Match", c.header.Get("ETag")).want(t, 200)

	list := steps(t, a, id)
	codes := func(m map[string]any) string {
		var out []string
		for _, c := range m["changes"].([]any) {
			out = append(out, c.(map[string]any)["code"].(string))
		}
		return strings.Join(out, " ")
	}
	for i, want := range []string{"device_moved", "units_taken", "cable_changed"} {
		if got := codes(list[i]); got != want {
			t.Errorf("step %d: changes %q, want %q", i+1, got, want)
		}
	}
	// Its words change, as where a box in them is ticked, and what it was planned against stays: the change of the records is
	// still told.
	move := list[0]
	words := fmt.Sprintf("%s/steps/%v/text", path, move["id"])
	w := a.do("PUT", words, map[string]any{"text": "- [x] Label both ends"}, "If-Match", fmt.Sprintf(`"%v"`, move["version"])).want(t, 200)
	if w.body["text"] != "- [x] Label both ends" || codes(w.body) != "device_moved" || w.body["position_u"] != 20.0 {
		t.Errorf("with other words it is %s", w.raw)
	}
	a.do("PUT", words, map[string]any{"text": "x"}, "If-Match", fmt.Sprintf(`"%v"`, move["version"])).want(t, 409, "version_conflict")
	a.do("PUT", words, map[string]any{"text": "x"}).want(t, 428)
	move = w.body
	tag := fmt.Sprintf(`"%v"`, move["version"])
	r := done(a, id, move["id"], tag, nil).want(t, 409, "records_changed")
	if cur := r.body["current"].(map[string]any); codes(cur) != "device_moved" || !strings.Contains(r.body["detail"].(string), "A01 U10") {
		t.Errorf("the answer: %s", r.raw)
	}
	if d := a.do("GET", "/devices/1", nil).body; d["position_u"] != 5.0 {
		t.Errorf("web1 moved although the step was refused: U%v", d["position_u"])
	}
	// Seen, and done all the same: it goes where the plan says.
	done(a, id, move["id"], tag, map[string]any{"anyway": true}).want(t, 200)
	if d := a.do("GET", "/devices/1", nil).body; d["rack_id"] != 2.0 || d["position_u"] != 20.0 {
		t.Errorf("web1 is at %v U%v", d["rack_id"], d["position_u"])
	}
	// A device in the way is in the way: anyway puts db1 over it, as force does by hand.
	install := list[1]
	done(a, id, install["id"], fmt.Sprintf(`"%v"`, install["version"]), map[string]any{"anyway": true}).want(t, 200)

	// A cable that was deleted since: the step is done with nothing left to change.
	cut := list[2]
	c = a.do("GET", "/cables/1", nil).want(t, 200)
	a.do("DELETE", "/cables/1", nil, "If-Match", c.header.Get("ETag")).want(t, 204)
	if got := codes(steps(t, a, id)[2]); got != "cable_gone" {
		t.Errorf("after the cable went: %q", got)
	}
	done(a, id, cut["id"], fmt.Sprintf(`"%v"`, cut["version"]), nil).want(t, 409, "records_changed")
	done(a, id, cut["id"], fmt.Sprintf(`"%v"`, cut["version"]), map[string]any{"anyway": true}).want(t, 200)
}

// A step's plan is written by whoever plans it, and an admin who marks it done has confirmed the
// work at the rack, not the addresses in it. A device that an install step makes with an address
// waits for an admin as one an operator makes by hand does, and so does one that a move step takes
// to a room where it gets another credential. A plan with no address has nothing to wait for.
func TestWorkStepAddressesWaitForAnAdmin(t *testing.T) {
	r := newReachEnv(t)
	p := r.places()
	r.strongRule("room", p.roomB)
	// mark plans a step as c in a work order of its own, and the admin marks it done.
	mark := func(c *client, title string, step map[string]any) {
		t.Helper()
		w := c.do("POST", "/work-orders", map[string]any{"title": title}).want(t, 201)
		st := c.do("POST", fmt.Sprintf("/work-orders/%v/steps", w.body["id"]), step).want(t, 201)
		done(r.a, w.body["id"], st.body["id"], st.header.Get("ETag"), nil).want(t, 200)
	}
	// byName is the device of that name as the admin reads it.
	byName := func(name string) map[string]any {
		t.Helper()
		return r.a.do("GET", "/devices?q="+name, nil).want(t, 200).body["items"].([]any)[0].(map[string]any)
	}

	// The operator's addresses, marked done by the admin: they wait, and the device names the work
	// order as whose change it is.
	mark(r.o, "Install web9", map[string]any{"kind": "install", "device": map[string]any{
		"name": "web9", "kind": "server", "status": "active", "rack_id": p.rackA, "position_u": 5,
		"bmc_address": "192.0.2.99", "host_ip": "192.0.2.98", "snmp_enabled": true, "snmp_address": "192.0.2.97",
	}})
	if d := byName("web9"); d["reach_unconfirmed"] != true || d["reach_changed_by"] != `Work order "Install web9"` {
		t.Errorf("web9 counts as confirmed: %v by %v", d["reach_unconfirmed"], d["reach_changed_by"])
	}
	// The admin's own plan is a plan too: whoever changed it last is not on record.
	mark(r.a, "Install web10", map[string]any{"kind": "install", "device": map[string]any{
		"name": "web10", "kind": "server", "status": "active", "rack_id": p.rackA, "position_u": 7, "host_ip": "192.0.2.96",
	}})
	if d := byName("web10"); d["reach_unconfirmed"] != true {
		t.Errorf("web10 counts as confirmed")
	}
	// No address: nothing is sent anywhere, and the device does not wait.
	mark(r.o, "Install shelf", map[string]any{"kind": "install", "device": map[string]any{
		"name": "shelf1", "kind": "other", "status": "active", "rack_id": p.rackA, "position_u": 9,
	}})
	if d := byName("shelf1"); d["reach_unconfirmed"] != false {
		t.Errorf("shelf1 waits with no address")
	}

	// A device an admin confirmed, moved by a step to the room whose rule gives the strong
	// credential: the new credential waits, as it does for an operator's move by hand.
	g := newSSHTrap(t)
	d := r.a.do("POST", "/devices", map[string]any{"name": "lab1", "kind": "server", "host_ip": g.host(), "ssh_port": g.port(), "bmc_protocol": "none", "rack_id": p.rackA, "position_u": 20}).want(t, 201)
	if d.body["reach_unconfirmed"] != false {
		t.Fatalf("the admin's device waits: %s", d.raw)
	}
	mark(r.o, "Move lab1", map[string]any{"kind": "move", "device_id": d.body["id"], "rack_id": p.rackB, "position_u": 20})
	got := r.device(d.body["id"]).body
	if got["rack_id"] != p.rackB || got["reach_unconfirmed"] != true || got["reach_changed_by"] != `Work order "Move lab1"` {
		t.Errorf("lab1 in %v counts as confirmed: %v by %v", got["rack_id"], got["reach_unconfirmed"], got["reach_changed_by"])
	}
	if runs := r.collect(r.a, d.body["id"], "ssh"); len(runs) != 1 || runs[0].(map[string]any)["error_class"] != "reach_unconfirmed" {
		t.Errorf("the job does not say why nothing was collected: %v", runs)
	}
	if n, _ := g.got(); n != 0 || g.saw(dbSecret) {
		t.Errorf("lab1 was contacted %d times; the strong secret arrived: %v", n, g.saw(dbSecret))
	}
}

// Two people who mark the same step done at once: one of them does it, the other is told it was
// done, and the device moved once.
func TestWorkStepTwoAtOnce(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	workPlace(t, a)
	o := e.user(a, "otto", "operator")
	id := a.do("POST", "/work-orders", map[string]any{"title": "Move web1"}).want(t, 201).body["id"]
	path := fmt.Sprintf("/work-orders/%v", id)
	st := a.do("POST", path+"/steps", map[string]any{"kind": "move", "device_id": 1, "rack_id": 2, "position_u": 20}).want(t, 201)
	tag := st.header.Get("ETag")
	var wg sync.WaitGroup
	got := make([]int, 2)
	for i, c := range []*client{a, o} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i] = done(c, id, st.body["id"], tag, nil).status
		}()
	}
	wg.Wait()
	if !(got[0] == 200 && got[1] == 409 || got[0] == 409 && got[1] == 200) {
		t.Fatalf("answers %v, want one 200 and one 409", got)
	}
	moves := 0
	for _, it := range a.do("GET", "/audit?entity=device&limit=100", nil).want(t, 200).body["items"].([]any) {
		if it.(map[string]any)["action"] == "device.move" {
			moves++
		}
	}
	if moves != 1 {
		t.Errorf("%d moves in the log", moves)
	}
	// The one who came second sees it done, by whom.
	r := done(o, id, st.body["id"], tag, nil).want(t, 409, "version_conflict")
	if cur := r.body["current"].(map[string]any); cur["done_at"] == nil {
		t.Errorf("current: %v", cur)
	}
}

// Taking a device out keeps it on record, offline and in no rack, without its cables; or deletes
// it with them.
func TestWorkStepTakeOut(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	workPlace(t, a)
	id := a.do("POST", "/work-orders", map[string]any{"title": "Take out", "kind": "remove"}).want(t, 201).body["id"]
	path := fmt.Sprintf("/work-orders/%v", id)
	keep := a.do("POST", path+"/steps", map[string]any{"kind": "remove", "device_id": 1}).want(t, 201)
	if keep.body["cables"] != 1.0 {
		t.Errorf("web1 has %v cables", keep.body["cables"])
	}
	gone := a.do("POST", path+"/steps", map[string]any{"kind": "remove", "device_id": 2, "delete_record": true}).want(t, 201)
	done(a, id, keep.body["id"], keep.header.Get("ETag"), nil).want(t, 200)
	d := a.do("GET", "/devices/1", nil).want(t, 200).body
	if d["rack_id"] != nil || d["status"] != "offline" {
		t.Errorf("web1 is in %v, %v", d["rack_id"], d["status"])
	}
	if n := a.do("GET", "/cables", nil).body["total"]; n != 0.0 {
		t.Errorf("%v cables left", n)
	}
	done(a, id, gone.body["id"], gone.header.Get("ETag"), nil).want(t, 200)
	a.do("GET", "/devices/2", nil).want(t, 404)
	// The step keeps the name of what it took out.
	if s := steps(t, a, id)[1]; s["subject"] != "sw1" {
		t.Errorf("the step is about %v", s["subject"])
	}
}

// The order of the steps is changed as a whole, from the work order's version; a note step is
// undone, and a move while its device stands where it put it, back where it stood.
func TestWorkStepOrderAndUndo(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	workPlace(t, a)
	w := a.do("POST", "/work-orders", map[string]any{"title": "Notes"}).want(t, 201)
	id, tag := w.body["id"], w.header.Get("ETag")
	path := fmt.Sprintf("/work-orders/%v", id)
	first := a.do("POST", path+"/steps", map[string]any{"kind": "note", "text": "one"}).want(t, 201).body["id"]
	second := a.do("POST", path+"/steps", map[string]any{"kind": "move", "device_id": 1, "rack_id": 2, "position_u": 3}).want(t, 201)
	a.do("POST", path+"/steps/order", map[string]any{"steps": []any{second.body["id"]}}, "If-Match", tag).want(t, 422)
	a.do("POST", path+"/steps/order", map[string]any{"steps": []any{second.body["id"], first}}, "If-Match", `"9"`).want(t, 409, "version_conflict")
	a.do("POST", path+"/steps/order", map[string]any{"steps": []any{second.body["id"], first}}, "If-Match", tag).want(t, 200)
	list := steps(t, a, id)
	if list[0]["id"] != second.body["id"] || list[0]["seq"] != 1.0 || list[1]["seq"] != 2.0 {
		t.Fatalf("order %v %v", list[0]["id"], list[1]["id"])
	}
	note := list[1]
	r := done(a, id, note["id"], fmt.Sprintf(`"%v"`, note["version"]), nil).want(t, 200)
	a.do("POST", fmt.Sprintf("%s/steps/%v/undo", path, note["id"]), nil, "If-Match", r.header.Get("ETag")).want(t, 200)
	r = done(a, id, list[0]["id"], fmt.Sprintf(`"%v"`, list[0]["version"]), nil).want(t, 200)
	if r.body["undoable"] != true {
		t.Fatalf("a move just done: %v", r.body)
	}
	// Taken back by an operator: web1 is back in A01 at U10, the work order is under way again,
	// and the log says so as if by hand.
	o := e.user(a, "otto", "operator")
	u := o.do("POST", fmt.Sprintf("%s/steps/%v/undo", path, list[0]["id"]), nil, "If-Match", r.header.Get("ETag")).want(t, 200)
	if u.body["done_at"] != nil || u.body["undoable"] != false {
		t.Fatalf("taken back: %v", u.body)
	}
	if d := a.do("GET", "/devices/1", nil).want(t, 200).body; d["rack_id"] != 1.0 || d["position_u"] != 10.0 {
		t.Fatalf("web1 is in %v at %v", d["rack_id"], d["position_u"])
	}
	log := string(a.do("GET", "/audit?limit=100", nil).want(t, 200).raw)
	for _, want := range []string{"work_step.undo", `"device.move"`} {
		if strings.Count(log, want) < 1 {
			t.Errorf("the log has no %s", want)
		}
	}
	// Moved again, and then by hand: the records changed since, and it stays as it is.
	r = done(a, id, list[0]["id"], u.header.Get("ETag"), nil).want(t, 200)
	d := a.do("GET", "/devices/1", nil).want(t, 200).body
	a.do("POST", "/devices/move", map[string]any{"items": []map[string]any{{"id": 1, "version": d["version"], "rack_id": 2, "position_u": 30}}}).want(t, 200)
	if s := steps(t, a, id)[0]; s["undoable"] != false {
		t.Fatalf("a move whose device moved since: %v", s)
	}
	a.do("POST", fmt.Sprintf("%s/steps/%v/undo", path, list[0]["id"]), nil, "If-Match", r.header.Get("ETag")).want(t, 409, "changed_since")
	if d := a.do("GET", "/devices/1", nil).want(t, 200).body; d["rack_id"] != 2.0 || d["position_u"] != 30.0 {
		t.Fatalf("after a refusal web1 is in %v at %v", d["rack_id"], d["position_u"])
	}
	// A step not done is deleted; one done is not.
	a.do("DELETE", fmt.Sprintf("%s/steps/%v", path, list[0]["id"]), nil, "If-Match", r.header.Get("ETag")).want(t, 409, "closed")
	cur := steps(t, a, id)[1]
	a.do("DELETE", fmt.Sprintf("%s/steps/%v", path, cur["id"]), nil, "If-Match", fmt.Sprintf(`"%v"`, cur["version"])).want(t, 204)
}

// A work order with a time is in the calendar, at its window's time when it is in one; one called
// off is not.
func TestWorkOrderInCalendar(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	workPlace(t, a)
	q := a.do("POST", "/quiet-times", map[string]any{"rack_id": 1, "starts_at": "2027-02-01T13:00:00Z", "ends_at": "2027-02-01T15:00:00Z", "reason": "Firmware"}).want(t, 201).body["id"]
	a.do("POST", "/work-orders", map[string]any{"title": "Swap PSU on web1", "starts_at": "2027-01-10T02:00:00Z", "notes": "Bring two"}).want(t, 201)
	a.do("POST", "/work-orders", map[string]any{"title": "Firmware of sw1", "quiet_time_id": q}).want(t, 201)
	a.do("POST", "/work-orders", map[string]any{"title": "Called off", "state": "called_off", "starts_at": "2027-01-11T02:00:00Z"}).want(t, 201)
	a.do("POST", "/work-orders", map[string]any{"title": "No time"}).want(t, 201)
	ics := string(a.do("GET", a.calendar(t), nil).want(t, 200).raw)
	for _, want := range []string{"SUMMARY:Work order: Swap PSU on web1", "DTSTART:20270110T020000Z", "DESCRIPTION:Bring two", "SUMMARY:Work order: Firmware of sw1", "DTSTART:20270201T130000Z"} {
		if !strings.Contains(ics, want) {
			t.Errorf("the calendar has no %s", want)
		}
	}
	for _, not := range []string{"Called off", "No time"} {
		if strings.Contains(ics, not) {
			t.Errorf("the calendar has %s", not)
		}
	}
}

// Those a work order can be given to are the operators and admins who may sign in; the names of what is on record come with
// those too who may not any more.
func TestWorkPeople(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	id := a.do("POST", "/users", map[string]any{"username": "olive", "display_name": "Olive Kim", "password": "a long password", "role": "operator"}).want(t, 201).body["id"]
	a.do("POST", "/users", map[string]any{"username": "vera", "password": "a long password", "role": "viewer"}).want(t, 201)
	names := func(more string) string {
		t.Helper()
		var out []string
		for _, x := range a.do("GET", "/work-orders/people"+more, nil).want(t, 200).body["items"].([]any) {
			m := x.(map[string]any)
			out = append(out, fmt.Sprintf("%v=%v", m["username"], m["name"]))
		}
		return strings.Join(out, " ")
	}
	if got := names(""); !strings.Contains(got, "olive=Olive Kim") || strings.Contains(got, "vera") {
		t.Errorf("who can be given one: %s", got)
	}
	a.do("PUT", fmt.Sprintf("/users/%v", id), map[string]any{"display_name": "Olive Kim", "role": "operator", "disabled": true, "everywhere": true, "places": []any{}, "team_ids": []any{}}, "If-Match", `"1"`).want(t, 200)
	if got := names(""); strings.Contains(got, "olive") {
		t.Errorf("one who may not sign in can be given one: %s", got)
	}
	if got := names("?all=true"); !strings.Contains(got, "olive=Olive Kim") {
		t.Errorf("the name of one who may not sign in any more: %s", got)
	}
}
