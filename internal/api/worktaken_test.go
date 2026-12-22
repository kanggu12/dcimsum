package api

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// planned is a step planned in a work order, with its id and its version as a tag.
func planned(t *testing.T, c *client, order any, step map[string]any) (any, string) {
	t.Helper()
	r := c.do("POST", fmt.Sprintf("/work-orders/%v/steps", order), step).want(t, 201)
	return r.body["id"], r.header.Get("ETag")
}

// undone takes a step back.
func undone(c *client, order, step any, tag string) reply {
	return c.do("POST", fmt.Sprintf("/work-orders/%v/steps/%v/undo", order, step), nil, "If-Match", tag)
}

// The only step of a work order, marked done by a slip and taken back: the work order is planned
// again, in the list of those to do, and its step can be done again. One marked done by hand with
// a step left is begun again as well.
func TestWorkOrderOfOneStepTakenBack(t *testing.T) {
	a := newEnv(t).setup()
	workPlace(t, a)
	id := a.do("POST", "/work-orders", map[string]any{"title": "Move web1", "kind": "move", "state": "planned"}).want(t, 201).body["id"]
	path := fmt.Sprintf("/work-orders/%v", id)
	st, tag := planned(t, a, id, map[string]any{"kind": "move", "device_id": 1, "rack_id": 2, "position_u": 20})
	r := done(a, id, st, tag, nil).want(t, 200)
	if s := a.do("GET", path, nil).body["state"]; s != "done" {
		t.Fatalf("with its only step done it is %v", s)
	}
	u := undone(a, id, st, r.header.Get("ETag")).want(t, 200)
	w := a.do("GET", path, nil).want(t, 200)
	if w.body["state"] != "planned" || w.body["done_at"] != nil {
		t.Errorf("with its only step taken back it is %v, done at %v", w.body["state"], w.body["done_at"])
	}
	if n := a.do("GET", "/work-orders?open=true", nil).want(t, 200).body["total"]; n != 1.0 {
		t.Errorf("%v to do", n)
	}
	done(a, id, st, u.header.Get("ETag"), nil).want(t, 200)

	// Marked done by hand with one of two steps done, which is then taken back.
	id = a.do("POST", "/work-orders", map[string]any{"title": "Notes", "state": "planned"}).want(t, 201).body["id"]
	path = fmt.Sprintf("/work-orders/%v", id)
	st, tag = planned(t, a, id, map[string]any{"kind": "note", "text": "one"})
	planned(t, a, id, map[string]any{"kind": "note", "text": "two"})
	r = done(a, id, st, tag, nil).want(t, 200)
	w = a.do("GET", path, nil).want(t, 200)
	a.do("PUT", path, map[string]any{"title": "Notes", "state": "done"}, "If-Match", w.header.Get("ETag")).want(t, 200)
	undone(a, id, st, r.header.Get("ETag")).want(t, 200)
	if s := a.do("GET", path, nil).body["state"]; s != "planned" {
		t.Errorf("marked done by hand, with no step done any more, it is %v", s)
	}
}

// A maintenance window that goes leaves its work orders at its time, in a version of their own
// and with the audit log saying why, whichever way it goes: called off before it starts, deleted,
// or gone with the device, the rack or the room it was for. One that a work order was done in is
// not cleaned up with the old ones: the work order says when it was, and in what window.
func TestWorkOrderKeepsTheTimeOfItsWindow(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	workPlace(t, a)
	now := time.Now().UTC().Truncate(time.Second)
	// window makes one from in to in+2 hours, with a work order in it.
	window := func(title string, in time.Duration, of map[string]any) (q, w any) {
		t.Helper()
		body := map[string]any{"starts_at": now.Add(in), "ends_at": now.Add(in + 2*time.Hour), "reason": "Switch swap"}
		for k, v := range of {
			body[k] = v
		}
		q = a.do("POST", "/quiet-times", body).want(t, 201).body["id"]
		w = a.do("POST", "/work-orders", map[string]any{"title": title, "state": "planned", "quiet_time_id": q}).want(t, 201).body["id"]
		return q, w
	}
	// kept says that a work order still has the time it was planned for, as its own.
	kept := func(w any, from time.Duration) {
		t.Helper()
		r := a.do("GET", fmt.Sprintf("/work-orders/%v", w), nil).want(t, 200)
		at := func(d time.Duration) string { return now.Add(d).Format("2006-01-02T15:04:05.000Z") }
		if r.body["from"] != at(from) || r.body["to"] != at(from+2*time.Hour) || r.body["starts_at"] != at(from) || r.body["quiet_time_id"] != nil {
			t.Errorf("%v: from %v to %v (%v), want %s", r.body["title"], r.body["from"], r.body["to"], r.body["quiet_time_id"], at(from))
		}
		if v := r.body["version"].(float64); v < 2 {
			t.Errorf("%v: version %v, as if nothing had changed", r.body["title"], v)
		}
		log := string(a.do("GET", fmt.Sprintf("/audit?entity=work_order&entity_id=%v", w), nil).want(t, 200).raw)
		if !strings.Contains(log, "work_order.update") || !strings.Contains(log, "Switch swap") {
			t.Errorf("%v: the log does not say that its window went: %s", r.body["title"], log)
		}
	}
	day := 24 * time.Hour
	q, w := window("Called off", day, map[string]any{"room_id": 1})
	// The window says which work orders are in it, for whoever is about to end it.
	if got := fmt.Sprint(a.do("GET", fmt.Sprintf("/quiet-times/%v", q), nil).want(t, 200).body["work_orders"]); !strings.Contains(got, "Called off") {
		t.Errorf("the window names its work orders as %s", got)
	}
	a.do("POST", fmt.Sprintf("/quiet-times/%v/end", q), nil).want(t, 204)
	kept(w, day)

	q, w = window("Deleted", 2*day, map[string]any{"room_id": 1})
	a.do("DELETE", fmt.Sprintf("/quiet-times/%v", q), nil, "If-Match", `"1"`).want(t, 204)
	kept(w, 2*day)

	// The step that deletes the device deletes its window, the one this very work order is in.
	_, w = window("Scrap web1", -time.Hour, map[string]any{"device_id": 1})
	st, tag := planned(t, a, w, map[string]any{"kind": "remove", "device_id": 1, "delete_record": true})
	done(a, w, st, tag, nil).want(t, 200)
	kept(w, -time.Hour)
	if s := a.do("GET", fmt.Sprintf("/work-orders/%v", w), nil).body["state"]; s != "done" {
		t.Errorf("the work order that scrapped web1 is %v", s)
	}

	_, w = window("Rack goes", 3*day, map[string]any{"rack_id": 2})
	a.do("DELETE", "/racks/2", nil, "If-Match", a.do("GET", "/racks/2", nil).want(t, 200).header.Get("ETag")).want(t, 204)
	kept(w, 3*day)

	a.do("POST", "/rooms", map[string]any{"site_id": 1, "name": "Attic", "width_mm": 5000, "depth_mm": 5000}).want(t, 201)
	_, w = window("Room goes", 4*day, map[string]any{"room_id": 2})
	a.do("DELETE", "/rooms/2", nil, "If-Match", `"1"`).want(t, 204)
	kept(w, 4*day)

	// Cleaned up long after: a window with a work order stays, one without goes.
	q, w = window("Done in it", -time.Hour, map[string]any{"rack_id": 1})
	alone := a.do("POST", "/quiet-times", map[string]any{"rack_id": 1, "starts_at": now.Add(-time.Hour), "ends_at": now.Add(time.Hour)}).want(t, 201).body["id"]
	ctx := context.Background()
	if err := e.st.Write(ctx, func(tx *sql.Tx) error {
		return e.st.PruneAlerts(ctx, tx, model.Now()+100*24*3600*1000)
	}); err != nil {
		t.Fatal(err)
	}
	if r := a.do("GET", fmt.Sprintf("/work-orders/%v", w), nil).want(t, 200); r.body["from"] == nil || r.body["window"] != "Switch swap" || r.body["quiet_time_id"] != q {
		t.Errorf("after the clean-up it is from %v in %q", r.body["from"], r.body["window"])
	}
	a.do("GET", fmt.Sprintf("/quiet-times/%v", alone), nil).want(t, 404)
}

// A PDU taken out by a step comes off its circuit as its cables come out, with an entry of its own
// in the audit log: it stood there still plugged in, beside the one put in its place.
func TestWorkStepTakesAPDUOffItsCircuit(t *testing.T) {
	a := newEnv(t).setup()
	workPlace(t, a)
	a.do("POST", "/power/sources", map[string]any{"name": "UPS-A", "side": "A"}).want(t, 201)
	a.do("POST", "/power/panels", map[string]any{"room_id": 1, "source_id": 1, "name": "PP-A"}).want(t, 201)
	a.do("POST", "/power/circuits", map[string]any{"panel_id": 1, "name": "A-1", "volts": 230, "amps": 16}).want(t, 201)
	pdu := a.do("POST", "/devices", map[string]any{"name": "pdu-a", "kind": "pdu", "rack_id": 1, "height_u": 0}).want(t, 201).body["id"]
	a.do("PUT", fmt.Sprintf("/devices/%v/circuit", pdu), map[string]any{"circuit_id": 1}).want(t, 204)
	id := a.do("POST", "/work-orders", map[string]any{"title": "Take out pdu-a", "kind": "remove"}).want(t, 201).body["id"]
	st, tag := planned(t, a, id, map[string]any{"kind": "remove", "device_id": pdu})
	done(a, id, st, tag, nil).want(t, 200)
	c := a.do("GET", "/power/circuits/1", nil).want(t, 200)
	if n := len(c.body["pdus"].([]any)); n != 0 {
		t.Errorf("the PDU taken out is still on the circuit: %v", c.body["pdus"])
	}
	log := string(a.do("GET", fmt.Sprintf("/audit?entity=device&entity_id=%v", pdu), nil).want(t, 200).raw)
	if strings.Count(log, "device.circuit") < 2 {
		t.Errorf("the log does not say it came off its circuit: %s", log)
	}
}

// A connect whose device was deleted since: it says so by the name the device had, and marked done
// all the same it is done with nothing to connect, as a move or a disconnect of what is gone.
func TestWorkStepConnectsWhatIsGone(t *testing.T) {
	a := newEnv(t).setup()
	workPlace(t, a)
	id := a.do("POST", "/work-orders", map[string]any{"title": "Connect"}).want(t, 201).body["id"]
	st, tag := planned(t, a, id, map[string]any{"kind": "connect", "cable": map[string]any{"kind": "copper",
		"a": map[string]any{"device_id": 1, "port": "eno5"}, "b": map[string]any{"device_id": 2, "port": "Ethernet5"}}})
	a.do("DELETE", "/devices/2?with_cables=true", nil, "If-Match", a.do("GET", "/devices/2", nil).want(t, 200).header.Get("ETag")).want(t, 204)
	s := steps(t, a, id)[0]
	if s["subject"] != "web1 eno5 - sw1 Ethernet5" {
		t.Errorf("the step is about %q", s["subject"])
	}
	r := done(a, id, st, tag, nil).want(t, 409, "records_changed")
	if ch := r.body["current"].(map[string]any)["changes"].([]any)[0].(map[string]any); ch["code"] != "device_gone" || ch["was"] != "sw1" {
		t.Errorf("what changed: %v", ch)
	}
	r = done(a, id, st, tag, map[string]any{"anyway": true}).want(t, 200)
	if r.body["done_at"] == nil || r.body["cable_id"] != nil {
		t.Errorf("done all the same: %s", r.raw)
	}
	if n := a.do("GET", "/cables", nil).want(t, 200).body["total"]; n != 0.0 {
		t.Errorf("%v cables", n)
	}
}

// A device that was in no rack goes back with the face it had: a move to the rear taken back left
// it mounted from the rear.
func TestWorkStepTakenBackKeepsTheFace(t *testing.T) {
	a := newEnv(t).setup()
	workPlace(t, a)
	dev := a.do("POST", "/devices", map[string]any{"name": "shelf", "kind": "other", "face": "front"}).want(t, 201).body["id"]
	id := a.do("POST", "/work-orders", map[string]any{"title": "Mount shelf"}).want(t, 201).body["id"]
	st, tag := planned(t, a, id, map[string]any{"kind": "move", "device_id": dev, "rack_id": 2, "position_u": 5, "face": "rear"})
	r := done(a, id, st, tag, nil).want(t, 200)
	undone(a, id, st, r.header.Get("ETag")).want(t, 200)
	d := a.do("GET", fmt.Sprintf("/devices/%v", dev), nil).want(t, 200).body
	if d["rack_id"] != nil || d["face"] != "front" {
		t.Errorf("shelf is in %v, face %v", d["rack_id"], d["face"])
	}
}

// A device put in by a step is active unless the plan says another status: planned, it was left out
// of collection and of the power sums, and nothing said so.
func TestWorkStepPutsInActive(t *testing.T) {
	a := newEnv(t).setup()
	workPlace(t, a)
	id := a.do("POST", "/work-orders", map[string]any{"title": "Install"}).want(t, 201).body["id"]
	for name, status := range map[string]string{"left-out": "", "staged-one": "staged"} {
		dev := map[string]any{"name": name, "kind": "server"}
		want := "active"
		if status != "" {
			dev["status"], want = status, status
		}
		st, tag := planned(t, a, id, map[string]any{"kind": "install", "device": dev})
		done(a, id, st, tag, nil)
		d := a.do("GET", "/devices?q="+name, nil).want(t, 200).body["items"].([]any)[0].(map[string]any)
		if d["status"] != want {
			t.Errorf("%s is %v, want %s", name, d["status"], want)
		}
		// The last step made the work order done; the next one is planned in one that is open.
		id = a.do("POST", "/work-orders", map[string]any{"title": "Install"}).want(t, 201).body["id"]
	}
}

// A device whose record moved since it was marked, marked again: the finding is where the record
// has it now, and is not taken for one set right already.
func TestRackCheckMarkedAgainAfterAMove(t *testing.T) {
	a := newEnv(t).setup()
	workPlace(t, a)
	c := a.do("POST", "/rack-checks", map[string]any{"rack_id": 1}).want(t, 201).body["id"]
	m := a.do("PUT", fmt.Sprintf("/rack-checks/%v/marks/1", c), map[string]any{"verdict": "as_recorded"}).want(t, 200)
	d := a.do("GET", "/devices/1", nil).want(t, 200)
	a.do("PUT", "/devices/1", map[string]any{"name": "web1-new", "kind": "server", "status": "active", "rack_id": 1, "position_u": 20, "height_u": 2}, "If-Match", d.header.Get("ETag")).want(t, 200)
	m = a.do("PUT", fmt.Sprintf("/rack-checks/%v/marks/1", c), map[string]any{"verdict": "missing"}, "If-Match", m.header.Get("ETag")).want(t, 200)
	if m.body["position_u"] != 20.0 || m.body["height_u"] != 2.0 || m.body["name"] != "web1-new" || m.body["still_recorded"] != true {
		t.Errorf("marked again: %s", m.raw)
	}
}
