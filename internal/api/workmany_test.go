package api

import (
	"fmt"
	"strings"
	"testing"
)

// The cable of a device that another step of the same work order puts in: it is planned to that
// step, waits for it, and is connected to the device it made. A step deleted since leaves nothing
// to connect.
func TestWorkStepConnectsWhatAStepPutsIn(t *testing.T) {
	a := newEnv(t).setup()
	workPlace(t, a)
	id := a.do("POST", "/work-orders", map[string]any{"title": "Install web2", "state": "planned"}).want(t, 201).body["id"]
	path := fmt.Sprintf("/work-orders/%v", id)
	note, _ := planned(t, a, id, map[string]any{"kind": "note", "text": "Take the rails."})
	put, putTag := planned(t, a, id, map[string]any{"kind": "install", "device": map[string]any{"name": "web2", "kind": "server", "rack_id": 2, "position_u": 5}})
	cable := func(end map[string]any) map[string]any {
		return map[string]any{"kind": "connect", "cable": map[string]any{"kind": "dac", "label": "C-7", "length_m": 2, "a": end, "b": map[string]any{"device_id": 2, "port": "Ethernet7"}}}
	}
	r := a.do("POST", path+"/steps", cable(map[string]any{"step_id": put, "port": "eth0"})).want(t, 201)
	if r.body["subject"] != "web2 eth0 - sw1 Ethernet7" || fmt.Sprint(r.body["waits_for"]) != fmt.Sprintf("[map[id:%v name:web2 seq:2]]", put) {
		t.Fatalf("planned: %s", r.raw)
	}
	// Not a step that puts something in, not a step of this work order, and no device at all.
	for _, bad := range []map[string]any{{"step_id": note, "port": "eth0"}, {"step_id": 99, "port": "eth0"}, {"port": "eth0"}} {
		if r := a.do("POST", path+"/steps", cable(bad)); r.status != 422 || !strings.Contains(string(r.raw), `"cable.a.`) {
			t.Errorf("%v: %d %s", bad, r.status, r.raw)
		}
	}
	con, tag := r.body["id"], r.header.Get("ETag")
	// Before the device is in, not even anyway connects it, and nothing changes.
	for _, body := range []any{nil, map[string]any{"anyway": true}} {
		if r := done(a, id, con, tag, body).want(t, 409, "step_first"); !strings.Contains(r.body["detail"].(string), "Step 2 puts in web2") {
			t.Errorf("the answer: %s", r.raw)
		}
	}
	if s := a.do("GET", path, nil).want(t, 200).body; s["state"] != "planned" || s["steps_done"] != 0.0 {
		t.Errorf("after a refusal: %v, %v done", s["state"], s["steps_done"])
	}
	done(a, id, put, putTag, nil).want(t, 200)
	web2 := a.do("GET", "/devices?q=web2", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)["id"]
	s := steps(t, a, id)[2]
	end := s["cable"].(map[string]any)["a"].(map[string]any)
	if end["device_id"] != web2 || end["step_id"] != nil || len(s["waits_for"].([]any)) != 0 || len(s["changes"].([]any)) != 0 {
		t.Errorf("once the device is in: %v", s)
	}
	r = done(a, id, con, tag, nil).want(t, 200)
	c := a.do("GET", fmt.Sprintf("/cables/%v", r.body["cable_id"]), nil).want(t, 200).body
	if c["label"] != "C-7" || c["length_m"] != 2.0 || c["a"].(map[string]any)["device_id"] != web2 {
		t.Errorf("the cable: %v", c)
	}

	// The step that was to put the device in deleted: the connect says so, and is done without it.
	id = a.do("POST", "/work-orders", map[string]any{"title": "Install web3"}).want(t, 201).body["id"]
	put, putTag = planned(t, a, id, map[string]any{"kind": "install", "device": map[string]any{"name": "web3", "kind": "server"}})
	con, tag = planned(t, a, id, cable(map[string]any{"step_id": put, "port": "eth0"}))
	a.do("DELETE", fmt.Sprintf("/work-orders/%v/steps/%v", id, put), nil, "If-Match", putTag).want(t, 204)
	s = steps(t, a, id)[0]
	if ch := s["changes"].([]any); len(ch) != 1 || ch[0].(map[string]any)["code"] != "step_gone" || ch[0].(map[string]any)["was"] != "web3" {
		t.Errorf("without its device: %v", s["changes"])
	}
	n := a.do("GET", "/cables", nil).want(t, 200).body["total"]
	done(a, id, con, tag, map[string]any{"anyway": true}).want(t, 200)
	if m := a.do("GET", "/cables", nil).want(t, 200).body["total"]; m != n {
		t.Errorf("%v cables, %v before", m, n)
	}
}

// A cable planned without its kind is what its ends say, also where one is at a PDU that a step of the
// same work order puts in: a power cable in its outlet, and none in the port it is on the network with.
func TestWorkStepCableKindByItsEnds(t *testing.T) {
	a := newEnv(t).setup()
	workPlace(t, a)
	id := a.do("POST", "/work-orders", map[string]any{"title": "Install pdu-c", "state": "planned"}).want(t, 201).body["id"]
	put, _ := planned(t, a, id, map[string]any{"kind": "install", "device": map[string]any{"name": "pdu-c", "kind": "pdu", "rack_id": 2}})
	for port, want := range map[string]string{"7": "power", "Outlet 8": "power", "mgmt": "copper"} {
		r := a.do("POST", fmt.Sprintf("/work-orders/%v/steps", id), map[string]any{"kind": "connect",
			"cable": map[string]any{"a": map[string]any{"device_id": 2, "port": "p" + port}, "b": map[string]any{"step_id": put, "port": port}}}).want(t, 201)
		if k := r.body["cable"].(map[string]any)["kind"]; k != want {
			t.Errorf("into port %s: %v, want %s", port, k, want)
		}
	}
}

// Several steps are planned in one write: all of them, in their order, or none, with the field at
// fault named in its step.
func TestWorkStepsPlannedTogether(t *testing.T) {
	a := newEnv(t).setup()
	workPlace(t, a)
	id := a.do("POST", "/work-orders", map[string]any{"title": "Ten servers"}).want(t, 201).body["id"]
	path := fmt.Sprintf("/work-orders/%v", id)
	var list []map[string]any
	for i := 1; i <= 10; i++ {
		list = append(list, map[string]any{"kind": "install", "device": map[string]any{"name": fmt.Sprintf("gpu%02d", i), "kind": "server", "rack_id": 2, "position_u": i}})
	}
	bad := append(append([]map[string]any{}, list...), map[string]any{"kind": "install", "device": map[string]any{"name": "web1", "kind": "server"}})
	if r := a.do("POST", path+"/steps/batch", map[string]any{"steps": bad}).want(t, 409, "taken"); !strings.Contains(string(r.raw), `"field":"steps[10].device.name"`) {
		t.Errorf("the answer: %s", r.raw)
	}
	if n := len(a.do("GET", path, nil).want(t, 200).body); n == 0 || a.do("GET", path, nil).body["step_count"] != 0.0 {
		t.Errorf("a refused list left steps")
	}
	r := a.do("POST", path+"/steps/batch", map[string]any{"steps": list}).want(t, 201)
	if r.body["total"] != 10.0 {
		t.Fatalf("planned: %s", r.raw)
	}
	for i, s := range steps(t, a, id) {
		d := s["device"].(map[string]any)
		if s["seq"] != float64(i+1) || d["name"] != fmt.Sprintf("gpu%02d", i+1) || d["status"] != "active" || d["full_depth"] != true || d["collect_enabled"] != true {
			t.Errorf("step %d: %v", i+1, d)
		}
	}
	// One entry of the audit log for all of them, which says each.
	log := a.do("GET", fmt.Sprintf("/audit?entity=work_order&entity_id=%v", id), nil).want(t, 200)
	if !strings.Contains(string(log.raw), "10. put in gpu10 at A02 U10") {
		t.Errorf("the log: %s", log.raw)
	}
}

// A device that moves to another rack takes its cables out of where they are: the step says which
// it has, and the steps to disconnect and connect them are planned around it at once, a power cable
// going to the PDU of the new rack on the same side.
func TestWorkMovePlansItsCables(t *testing.T) {
	a := newEnv(t).setup()
	workPlace(t, a)
	pdu := func(name string, rack int, side string) any {
		t.Helper()
		d := a.do("POST", "/devices", map[string]any{"name": name, "kind": "pdu", "rack_id": rack, "height_u": 0, "pdu_outlets": 8}).want(t, 201).body["id"]
		if side != "" {
			src := a.do("POST", "/power/sources", map[string]any{"name": "UPS-" + name, "side": side}).want(t, 201).body["id"]
			pp := a.do("POST", "/power/panels", map[string]any{"room_id": 1, "source_id": src, "name": "PP-" + name}).want(t, 201).body["id"]
			c := a.do("POST", "/power/circuits", map[string]any{"panel_id": pp, "name": "C", "volts": 230, "amps": 16}).want(t, 201).body["id"]
			a.do("PUT", fmt.Sprintf("/devices/%v/circuit", d), map[string]any{"circuit_id": c}).want(t, 204)
		}
		return d
	}
	// Named so that their order alone would send side A to side B.
	oldA := pdu("pdu-a01-1", 1, "A")
	pdu("pdu-a02-1", 2, "B")
	newA := pdu("pdu-a02-2", 2, "A")
	// Outlet 1 of the new one is taken.
	a.do("POST", "/cables", map[string]any{"kind": "power", "a": map[string]any{"device_id": 2, "port": "PSU1"}, "b": map[string]any{"device_id": newA, "port": "Outlet 1"}}).want(t, 201)
	a.do("POST", "/cables", map[string]any{"kind": "power", "label": "P-1", "a": map[string]any{"device_id": oldA, "port": "4"}, "b": map[string]any{"device_id": 1, "port": "PSU1"}}).want(t, 201)

	id := a.do("POST", "/work-orders", map[string]any{"title": "Move web1", "kind": "move", "state": "planned"}).want(t, 201).body["id"]
	path := fmt.Sprintf("/work-orders/%v", id)
	planned(t, a, id, map[string]any{"kind": "note", "text": "Before"})
	move, _ := planned(t, a, id, map[string]any{"kind": "move", "device_id": 1, "rack_id": 2, "position_u": 20})
	planned(t, a, id, map[string]any{"kind": "note", "text": "After"})
	m := steps(t, a, id)[1]
	if got := fmt.Sprint(m["plugged"]); m["cables"] != 2.0 || !strings.Contains(got, "sw1 Ethernet1") || !strings.Contains(got, "pdu-a01-1 4") {
		t.Errorf("the move says of its cables: %v, %s", m["cables"], got)
	}
	// Within its rack a device keeps its cables, and there is nothing to plan.
	stay, _ := planned(t, a, id, map[string]any{"kind": "move", "device_id": 1, "rack_id": 1, "position_u": 30})
	a.do("POST", fmt.Sprintf("%s/steps/%v/cables", path, stay), nil).want(t, 422)

	a.do("POST", fmt.Sprintf("%s/steps/%v/cables", path, move), nil).want(t, 200)
	var kinds []string
	for i, s := range steps(t, a, id) {
		if s["seq"] != float64(i+1) {
			t.Errorf("step %d has the number %v", i+1, s["seq"])
		}
		kinds = append(kinds, s["kind"].(string)+" "+s["subject"].(string))
	}
	want := []string{"note ", "disconnect web1 eno1 - sw1 Ethernet1", "disconnect pdu-a01-1 4 - web1 PSU1", "move web1",
		"connect web1 eno1 - sw1 Ethernet1", "connect web1 PSU1 - pdu-a02-2 2", "note ", "move web1"}
	if strings.Join(kinds, "\n") != strings.Join(want, "\n") {
		t.Fatalf("the steps are\n%s\nwant\n%s", strings.Join(kinds, "\n"), strings.Join(want, "\n"))
	}
	// Asked for again, there is nothing more to plan.
	if n := len(a.do("POST", fmt.Sprintf("%s/steps/%v/cables", path, move), nil).want(t, 200).body["steps"].([]any)); n != 8 {
		t.Errorf("%d steps after asking twice", n)
	}
	// Done in their order, web1 is in A02 with its cables, the power one with its label.
	for _, s := range steps(t, a, id)[:6] {
		r := done(a, id, s["id"], fmt.Sprintf(`"%v"`, s["version"]), nil).want(t, 200)
		if len(r.body["plugged"].([]any)) != 0 {
			t.Errorf("a step done still says what is plugged in: %v", r.body["plugged"])
		}
	}
	got := string(a.do("GET", "/cables?device_id=1", nil).want(t, 200).raw)
	if strings.Count(got, `"kind"`) != 2 || !strings.Contains(got, `"P-1"`) || strings.Contains(got, "pdu-a01-1") || !strings.Contains(got, "pdu-a02-2") {
		t.Errorf("web1's cables: %s", got)
	}

	// Planned with the move itself; asked of a step with no cables to see to, nothing more is.
	id = a.do("POST", "/work-orders", map[string]any{"title": "Move it back"}).want(t, 201).body["id"]
	r := a.do("POST", fmt.Sprintf("/work-orders/%v/steps?cables=true", id), map[string]any{"kind": "move", "device_id": 1, "rack_id": 1, "position_u": 10}).want(t, 201)
	if r.body["kind"] != "move" || r.body["seq"] != 3.0 || len(steps(t, a, id)) != 5 {
		t.Errorf("planned with its cables: %s", r.raw)
	}
	a.do("POST", fmt.Sprintf("/work-orders/%v/steps?cables=true", id), map[string]any{"kind": "move", "device_id": 2, "rack_id": 1, "position_u": 41}).want(t, 201)
	if n := len(steps(t, a, id)); n != 6 {
		t.Errorf("%d steps after a move within its rack", n)
	}
}
