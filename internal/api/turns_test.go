package api

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Things that change places with each other, and what follows them: files taken in once, steps of a
// work order, limits two people have open, and quiet times whose places go.

// A sheet or a file whose end is right is taken in, also where each of its rows is in the way of
// another: devices that change places, a column of them moved up by one, addresses and ports.
func TestImportChangesPlaces(t *testing.T) {
	place := func(a *client, id int) string {
		d := a.do("GET", fmt.Sprintf("/devices/%d", id), nil).body
		return fmt.Sprint(d["position_u"], " ", d["host_ip"])
	}
	rack := map[string]int{"name": 0, "rack": 1, "position_u": 2}
	for name, c := range map[string]struct {
		csv     string
		columns map[string]int
		skip    bool
		// want are the places of web1, sw1 and web2 after it; empty for one that is refused.
		want []string
		// said is what stands in the way, for one that is refused.
		said string
	}{
		"swap":  {csv: "name,rack,u\nweb1,A01,40\nsw1,A01,10\n", columns: rack, want: []string{"40 10.0.0.1", "10 <nil>", "11 10.0.0.2"}},
		"shift": {csv: "name,rack,u\nweb1,A01,11\nweb2,A01,12\n", columns: rack, want: []string{"11 10.0.0.1", "40 <nil>", "12 10.0.0.2"}},
		// All of it or nothing of it: half a column moved is a rack nobody planned.
		"shift, problems skipped": {csv: "name,rack,u\nweb1,A01,11\nweb2,A01,12\n", columns: rack, skip: true, want: []string{"11 10.0.0.1", "40 <nil>", "12 10.0.0.2"}},
		"a new one where one was": {csv: "name,rack,u\nnew,A01,10\nweb1,A01,20\n", columns: rack, want: []string{"20 10.0.0.1", "40 <nil>", "11 10.0.0.2"}},
		"addresses":               {csv: "name,ip\nweb1,10.0.0.2\nweb2,10.0.0.1\n", columns: map[string]int{"name": 0, "host_ip": 1}, want: []string{"10 10.0.0.2", "40 <nil>", "11 10.0.0.1"}},
		"into one that stays":     {csv: "name,rack,u\nweb1,A01,11\nweb2,A01,40\n", columns: rack, said: "sw1"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			a := e.setup()
			workPlace(t, a)
			a.do("POST", "/devices", map[string]any{"name": "web2", "kind": "server", "status": "active", "rack_id": 1, "position_u": 11, "host_ip": "10.0.0.2"}).want(t, 201)
			a.do("PUT", "/devices/1", map[string]any{"name": "web1", "kind": "server", "status": "active", "rack_id": 1, "position_u": 10, "host_ip": "10.0.0.1"}, "If-Match", `"1"`).want(t, 200)
			before := []string{place(a, 1), place(a, 2), place(a, 3)}
			r := a.do("POST", "/import/table", map[string]any{"filename": "l.csv", "file": []byte(c.csv), "mode": "update", "skip_problems": c.skip, "mapping": c.columns}).want(t, 200)
			res := r.body["result"].(map[string]any)
			want := c.want
			if want == nil {
				want = before
				ps := res["problems"].([]any)
				if res["applied"] == true || len(ps) != 2 {
					t.Fatalf("taken in, or not both refused: %s", r.raw)
				}
				if p := ps[1].(map[string]any); p["code"] != "overlap" || p["value"] != c.said {
					t.Fatalf("what stands in the way is not named: %s", r.raw)
				}
			} else if res["applied"] != true {
				t.Fatalf("not taken in: %s", r.raw)
			}
			if got := []string{place(a, 1), place(a, 2), place(a, 3)}; fmt.Sprint(got) != fmt.Sprint(want) {
				t.Fatalf("%q, want %q", got, want)
			}
		})
	}
}

// The file of a whole installation with two devices, or the far ends of two cables, changed about.
func TestImportFileChangesPlaces(t *testing.T) {
	for name, change := range map[string]func(doc map[string]any){
		"devices": func(doc map[string]any) {
			d := doc["devices"].([]any)
			a, b := d[0].(map[string]any), d[1].(map[string]any)
			a["position_u"], b["position_u"] = b["position_u"], a["position_u"]
		},
		"cables": func(doc map[string]any) {
			c := doc["cables"].([]any)
			a, b := c[0].(map[string]any)["b"].(map[string]any), c[1].(map[string]any)["b"].(map[string]any)
			a["port"], b["port"] = b["port"], a["port"]
		},
		// Found by its other end, it is the same cable and none of its own in its way.
		"a first end": func(doc map[string]any) {
			doc["cables"].([]any)[0].(map[string]any)["a"].(map[string]any)["port"] = "eno9"
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			a := e.setup()
			workPlace(t, a)
			a.do("POST", "/cables", map[string]any{"kind": "copper", "a": map[string]any{"device_id": 1, "port": "eno2"}, "b": map[string]any{"device_id": 2, "port": "Ethernet2"}}).want(t, 201)
			doc := a.do("GET", "/export", nil).want(t, 200).body
			change(doc)
			r := a.do("POST", "/import?mode=update", doc).want(t, 200)
			if r.body["applied"] != true {
				t.Fatalf("not taken in: %s", r.raw)
			}
			if n := a.do("GET", "/cables", nil).want(t, 200).body["total"]; n != float64(2) {
				t.Fatalf("%v cables, not the two there were", n)
			}
			// Taken in, it is what is there: the same file changes nothing the second time.
			r = a.do("POST", "/import?mode=update", doc).want(t, 200)
			for kind, c := range r.body["counts"].(map[string]any) {
				if n := c.(map[string]any); n["updated"] != float64(0) || n["created"] != float64(0) {
					t.Errorf("%s changed again: %v", kind, n)
				}
			}
		})
	}
}

// Two devices change places by two steps, each done over the other one, and go back by them.
func TestStepsSwapAndBack(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	workPlace(t, a)
	a.do("POST", "/work-orders", map[string]any{"title": "Swap", "state": "planned"}).want(t, 201)
	a.do("POST", "/work-orders/1/steps", map[string]any{"kind": "move", "device_id": 1, "rack_id": 1, "position_u": 40, "face": "front"}).want(t, 201)
	a.do("POST", "/work-orders/1/steps", map[string]any{"kind": "move", "device_id": 2, "rack_id": 1, "position_u": 10, "face": "front"}).want(t, 201)
	r := done(a, 1, 1, `"1"`, nil).want(t, 409, "overlap")
	if b, _ := r.body["blockers"].([]any); len(b) != 1 || b[0].(map[string]any)["name"] != "sw1" {
		t.Fatalf("the one in the way is not named: %s", r.raw)
	}
	done(a, 1, 1, `"1"`, map[string]any{"anyway": true}).want(t, 200)
	done(a, 1, 2, `"1"`, nil).want(t, 200)
	// The first one's place is the other one's now: it goes back once that has.
	if s := steps(t, a, 1); s[0]["undoable"] == true || s[1]["undoable"] != true {
		t.Fatalf("undoable: %v and %v", s[0]["undoable"], s[1]["undoable"])
	}
	a.do("POST", "/work-orders/1/steps/1/undo", nil, "If-Match", `"2"`).want(t, 409, "changed_since")
	a.do("POST", "/work-orders/1/steps/2/undo", nil, "If-Match", `"2"`).want(t, 200)
	if s := steps(t, a, 1); s[0]["undoable"] != true {
		t.Fatal("the first step cannot be taken back once the second is")
	}
	a.do("POST", "/work-orders/1/steps/1/undo", nil, "If-Match", `"2"`).want(t, 200)
	for id, unit := range map[int]float64{1: 10, 2: 40} {
		if d := a.do("GET", fmt.Sprintf("/devices/%d", id), nil); d.body["position_u"] != unit {
			t.Errorf("device %d is not back at U%v: %v", id, unit, d.body["position_u"])
		}
	}
	// With none of its steps done, it is a plan again.
	if o := a.do("GET", "/work-orders/1", nil); o.body["state"] != "planned" {
		t.Errorf("state %v with no step done", o.body["state"])
	}
}

// A step says that it can be taken back only while it can.
func TestStepUndoneIntoATakenPlace(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	workPlace(t, a)
	a.do("POST", "/work-orders", map[string]any{"title": "Move", "state": "planned"}).want(t, 201)
	a.do("POST", "/work-orders/1/steps", map[string]any{"kind": "move", "device_id": 1, "rack_id": 2, "position_u": 5, "face": "front"}).want(t, 201)
	if r := done(a, 1, 1, `"1"`, nil).want(t, 200); r.body["undoable"] != true {
		t.Fatal("a move just done cannot be taken back")
	}
	a.do("POST", "/devices", map[string]any{"name": "new", "kind": "server", "status": "active", "rack_id": 1, "position_u": 10}).want(t, 201)
	if steps(t, a, 1)[0]["undoable"] == true {
		t.Error("said to be undoable with another device in its place")
	}
	r := a.do("POST", "/work-orders/1/steps/1/undo", nil, "If-Match", `"2"`).want(t, 409, "changed_since")
	if !strings.Contains(string(r.raw), "holds new now") {
		t.Errorf("not said what is there: %s", r.raw)
	}
}

// With the last step that is not done deleted, the work order is done; one that somebody set under way
// before its first step is not a plan again by the deletion of a step.
func TestOrderFollowsADeletedStep(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	workPlace(t, a)
	for i, state := range []string{"planned", "under_way"} {
		path := fmt.Sprintf("/work-orders/%d", i+1)
		a.do("POST", "/work-orders", map[string]any{"title": "Notes", "state": state}).want(t, 201)
		first := a.do("POST", path+"/steps", map[string]any{"kind": "note", "text": "one"}).want(t, 201)
		second := a.do("POST", path+"/steps", map[string]any{"kind": "note", "text": "two"}).want(t, 201)
		want := "under_way"
		if state == "planned" {
			done(a, i+1, first.body["id"], `"1"`, nil).want(t, 200)
			want = "done"
		}
		a.do("DELETE", fmt.Sprintf("%s/steps/%v", path, second.body["id"]), nil, "If-Match", second.header.Get("ETag")).want(t, 204)
		if o := a.do("GET", path, nil).want(t, 200); o.body["state"] != want {
			t.Errorf("%s: state %v, want %s", state, o.body["state"], want)
		}
	}
}

// A quiet time for several racks ends with the last of them, and a work order that was to be done in
// it keeps its times.
func TestQuietTimeOfPlacesThatAreGone(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	workPlace(t, a)
	a.do("POST", "/racks", map[string]any{"room_id": 1, "name": "A03", "x_mm": 1200, "y_mm": 0}).want(t, 201)
	q := a.do("POST", "/quiet-times", map[string]any{"rack_ids": []int{2, 3}, "ends_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339), "reason": "New PDUs", "weekdays": []int{1, 2, 3, 4, 5, 6, 7}}).want(t, 201)
	a.do("POST", "/work-orders", map[string]any{"title": "PDUs", "state": "planned", "quiet_time_id": q.body["id"]}).want(t, 201)
	left := func() int { return len(a.do("GET", "/quiet-times", nil).want(t, 200).body["items"].([]any)) }
	a.do("DELETE", "/racks/2", nil, "If-Match", `"1"`).want(t, 204)
	if left() != 1 {
		t.Fatal("it went with the first of its racks")
	}
	a.do("DELETE", "/racks/3", nil, "If-Match", `"1"`).want(t, 204)
	if left() != 0 {
		t.Fatal("one for nothing is still there")
	}
	if o := a.do("GET", "/work-orders/1", nil).want(t, 200); o.body["starts_at"] == nil || o.body["quiet_time_id"] != nil {
		t.Errorf("the work order lost its times: %s", o.raw)
	}
}

// The second of two who change the limits of one room is told of the first one's.
func TestLimitsOfTwo(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	workPlace(t, a)
	version := func() string {
		for _, l := range a.do("GET", "/limits", nil).want(t, 200).body["items"].([]any) {
			if l := l.(map[string]any); l["scope"] == "room" {
				return fmt.Sprintf(`"%.0f"`, l["version"])
			}
		}
		return `"1"`
	}
	set := func(limits map[string]any, match ...string) reply {
		return a.do("PUT", "/limits/rooms/1", map[string]any{"limits": limits}, match...)
	}
	first := version()
	set(map[string]any{"inlet_warning_c": 28}, "If-Match", first).want(t, 204)
	r := set(map[string]any{"inlet_critical_c": 41}, "If-Match", first).want(t, 409, "version_conflict")
	cur := r.body["current"].(map[string]any)
	if fmt.Sprint(cur["limits"]) != "map[inlet_warning_c:28]" || fmt.Sprintf(`"%.0f"`, cur["version"]) != version() {
		t.Fatalf("not told what they are: %s", r.raw)
	}
	set(map[string]any{"inlet_warning_c": 28, "inlet_critical_c": 41}, "If-Match", version()).want(t, 204)
	// All taken away, the place is as one that never had any.
	set(map[string]any{}, "If-Match", version()).want(t, 204)
	if v := version(); v != `"1"` {
		t.Fatalf("with none, at version %s", v)
	}
	// A program that says no version changes them as before.
	set(map[string]any{"inlet_warning_c": 30}).want(t, 204)
}
