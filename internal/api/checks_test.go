package api

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

// checkPlace is workPlace with a third device in A01, at U20 with a serial on record: rack 1
// holds web1 (U10), sw1 (U40) and db1 (U20).
func checkPlace(t *testing.T, a *client) {
	t.Helper()
	workPlace(t, a)
	a.do("POST", "/devices", map[string]any{"name": "db1", "kind": "server", "status": "active", "rack_id": 1, "position_u": 20, "recorded_serial": "SN-OLD"}).want(t, 201)
}

// mark marks a device in a check; tag is the version of its mark, empty for a first one.
func mark(c *client, check, device any, tag string, body map[string]any) reply {
	if tag == "" {
		return c.do("PUT", fmt.Sprintf("/rack-checks/%v/marks/%v", check, device), body)
	}
	return c.do("PUT", fmt.Sprintf("/rack-checks/%v/marks/%v", check, device), body, "If-Match", tag)
}

// A check goes through a rack top to bottom, keeps who and when, and what it found goes to the
// records only when someone settles it.
func TestRackCheck(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	checkPlace(t, a)
	o, v := e.user(a, "otto", "operator"), e.user(a, "vera", "viewer")

	// A viewer may look, not begin one.
	v.do("POST", "/rack-checks", map[string]any{"rack_id": 1}).want(t, 403)
	o.do("POST", "/rack-checks", map[string]any{"rack_id": 9}).want(t, 422, "not_found")
	c := o.do("POST", "/rack-checks", map[string]any{"rack_id": 1}).want(t, 201)
	id := c.body["id"]
	path := fmt.Sprintf("/rack-checks/%v", id)
	// What is to check is top to bottom.
	var order []string
	for _, d := range c.body["to_check"].([]any) {
		order = append(order, d.(map[string]any)["name"].(string))
	}
	if fmt.Sprint(order) != "[sw1 db1 web1]" {
		t.Fatalf("to check: %v", order)
	}
	// A second person at the rack joins the same check.
	if j := a.do("POST", "/rack-checks", map[string]any{"rack_id": 1}).want(t, 200); j.body["id"] != id {
		t.Fatalf("joined %v, want %v", j.body["id"], id)
	}

	mark(o, id, 2, "", map[string]any{"verdict": "as_recorded"}).want(t, 200)
	// Different says how; with nothing to say it is refused.
	mark(o, id, 3, "", map[string]any{"verdict": "different"}).want(t, 422, "invalid")
	db := mark(o, id, 3, "", map[string]any{"verdict": "different", "serial": " SN-NEW ", "note": "another board"}).want(t, 200)
	if db.body["serial"] != "SN-NEW" || db.body["recorded_serial"] != "SN-OLD" {
		t.Fatalf("mark: %v", db.body)
	}
	// A device of another rack is not this check's.
	a.do("POST", "/devices", map[string]any{"name": "far", "kind": "server", "status": "active", "rack_id": 2, "position_u": 5}).want(t, 201)
	mark(o, id, 4, "", map[string]any{"verdict": "missing"}).want(t, 422, "invalid")
	// A photo of another device is not one of db1.
	p := a.do("POST", "/photos", map[string]any{"device_id": 1, "caption": "web1", "file": pngOf(t, 200, 100)}).want(t, 201)
	mark(o, id, 3, db.header.Get("ETag"), map[string]any{"verdict": "different", "serial": "SN-NEW", "photo_id": p.body["id"]}).want(t, 422, "invalid")

	// A device there that is not on record, at U30.
	o.do("POST", path+"/found", map[string]any{"position_u": 41, "height_u": 4}).want(t, 422, "invalid")
	o.do("POST", path+"/found", map[string]any{"position_u": 30, "height_u": 2, "model": "R760", "serial": "SN-X"}).want(t, 201)

	// web1 is not marked: the check is not ended until it is, or the rest is said to be as recorded.
	r := o.do("POST", path+"/end", nil).want(t, 409, "unmarked")
	if n := len(r.body["current"].([]any)); n != 1 {
		t.Fatalf("unmarked: %v", r.body["current"])
	}
	end := o.do("POST", path+"/end", map[string]any{"rest": "as_recorded"}).want(t, 200)
	if end.body["ended_by"] != "otto" || end.body["as_recorded"] != 2.0 || end.body["different"] != 1.0 || end.body["added"] != 1.0 || end.body["open"] != 2.0 {
		t.Fatalf("ended: %v", end.body)
	}
	// What was found is kept as it was found.
	mark(o, id, 1, "", map[string]any{"verdict": "missing"}).want(t, 409, "closed")
	o.do("DELETE", path, nil, "If-Match", end.header.Get("ETag")).want(t, 409, "closed")

	// The racks list says when it was checked.
	racks := v.do("GET", "/rack-checks/racks", nil).want(t, 200).body["items"].([]any)
	if a01 := racks[0].(map[string]any); a01["rack_name"] != "A01" || a01["ended_by"] != "otto" || a01["found"] != 2.0 || a01["overdue"] != false {
		t.Fatalf("racks: %v", racks)
	}
	if a02 := racks[1].(map[string]any); a02["check_id"] != nil {
		t.Fatalf("A02 was never checked: %v", a02)
	}
	if b := v.do("GET", "/rack-checks?found=true&unsettled=true&limit=1", nil).want(t, 200).body; b["total"] != 1.0 || b["open"] != 2.0 {
		t.Fatalf("checks with something to settle, and what is left of all: %v", b)
	}
	// What is left is of all the checks asked for, a page past the last too.
	if n := v.do("GET", "/rack-checks?unsettled=true&offset=40", nil).want(t, 200).body["open"]; n != 2.0 {
		t.Fatalf("left to settle past the last page: %v", n)
	}

	// The serial read goes into the record from the finding, with an edit of the device in the log.
	var diff, added map[string]any
	for _, f := range end.body["findings"].([]any) {
		switch f := f.(map[string]any); f["verdict"] {
		case "different":
			diff = f
		case "added":
			added = f
		}
	}
	settle := func(c *client, item map[string]any, tag string, body map[string]any) reply {
		return c.do("POST", fmt.Sprintf("%s/items/%v/settle", path, item["id"]), body, "If-Match", tag)
	}
	tag := func(item map[string]any) string { return etag(int64(item["version"].(float64))) }
	settle(v, diff, tag(diff), map[string]any{"how": "serial"}).want(t, 403)
	settle(o, diff, tag(diff), map[string]any{"how": "added"}).want(t, 422, "invalid")
	settle(o, diff, tag(diff), map[string]any{"how": "serial"}).want(t, 200)
	if got := a.do("GET", "/devices/3", nil).want(t, 200).body["recorded_serial"]; got != "SN-NEW" {
		t.Fatalf("serial on record: %v", got)
	}
	settle(o, diff, etag(int64(diff["version"].(float64))+1), map[string]any{"how": "left"}).want(t, 409, "closed")
	// One not on record is settled once it was added.
	settle(o, added, tag(added), map[string]any{"how": "added"}).want(t, 422, "required")
	nd := a.do("POST", "/devices", map[string]any{"name": "found1", "kind": "server", "status": "active", "rack_id": 1, "position_u": 30, "height_u": 2, "recorded_serial": "SN-X"}).want(t, 201)
	settle(o, added, tag(added), map[string]any{"how": "added", "device_id": nd.body["id"]}).want(t, 200)
	if b := v.do("GET", "/rack-checks?unsettled=true", nil).want(t, 200).body; b["total"] != 0.0 || b["open"] != 0.0 {
		t.Fatalf("left to settle: %v", b)
	}
	// Each change is in the log, by who made it.
	actions := map[string]int{}
	for _, it := range a.do("GET", "/audit?limit=100", nil).want(t, 200).body["items"].([]any) {
		actions[it.(map[string]any)["action"].(string)]++
	}
	if actions["rack_check.start"] != 1 || actions["rack_check.mark"] != 2 || actions["rack_check.found"] != 1 || actions["rack_check.end"] != 1 || actions["rack_check.settle"] != 2 || actions["device.update"] != 1 {
		t.Fatalf("audit: %v", actions)
	}
}

// The checks that found something of a device are found from it, and a check ended early says which
// devices of the rack it left, not one put on record since.
func TestRackCheckOfADevice(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	checkPlace(t, a)
	id := a.do("POST", "/rack-checks", map[string]any{"rack_id": 1}).want(t, 201).body["id"]
	path := fmt.Sprintf("/rack-checks/%v", id)
	mark(a, id, 1, "", map[string]any{"verdict": "missing"}).want(t, 200)
	mark(a, id, 2, "", map[string]any{"verdict": "as_recorded"}).want(t, 200)
	end := a.do("POST", path+"/end", map[string]any{"rest": "leave"}).want(t, 200)
	left := func(b map[string]any) string {
		var names []string
		for _, d := range b["to_check"].([]any) {
			names = append(names, d.(map[string]any)["name"].(string))
		}
		return fmt.Sprint(names)
	}
	if end.body["unmarked"] != 1.0 || left(end.body) != "[db1]" {
		t.Fatalf("left: %v, %v not marked", left(end.body), end.body["unmarked"])
	}
	// Later than the end by more than the clock's step.
	time.Sleep(5 * time.Millisecond)
	a.do("POST", "/devices", map[string]any{"name": "later", "kind": "server", "status": "active", "rack_id": 1, "position_u": 30}).want(t, 201)
	if got := left(a.do("GET", path, nil).want(t, 200).body); got != "[db1]" {
		t.Fatalf("left, with a device put in since: %v", got)
	}

	of := func(query string) any { return a.do("GET", "/rack-checks?"+query, nil).want(t, 200).body["total"] }
	// Nothing was found of the one as recorded, nor of the one nobody looked at.
	if of("device=1") != 1.0 || of("device=2") != 0.0 || of("device=3") != 0.0 {
		t.Fatalf("checks of web1 %v, sw1 %v, db1 %v", of("device=1"), of("device=2"), of("device=3"))
	}
	f := end.body["findings"].([]any)[0].(map[string]any)
	a.do("POST", fmt.Sprintf("%s/items/%v/settle", path, f["id"]), map[string]any{"how": "left"}, "If-Match", etag(int64(f["version"].(float64)))).want(t, 200)
	if of("device=1&unsettled=true") != 0.0 || of("device=1") != 1.0 {
		t.Fatalf("settled: %v to settle of %v", of("device=1&unsettled=true"), of("device=1"))
	}
}

// Two people at one rack mark the same device at once: one mark is made, and the other is told
// what it says.
func TestRackCheckTwoAtOnce(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	checkPlace(t, a)
	o := e.user(a, "otto", "operator")
	id := o.do("POST", "/rack-checks", map[string]any{"rack_id": 1}).want(t, 201).body["id"]
	var wg sync.WaitGroup
	got := make([]reply, 2)
	for i, c := range []*client{a, o} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i] = mark(c, id, 1, "", map[string]any{"verdict": []string{"missing", "as_recorded"}[i]})
		}()
	}
	wg.Wait()
	if !(got[0].status == 200 && got[1].status == 409 || got[0].status == 409 && got[1].status == 200) {
		t.Fatalf("answers %d and %d, want one 200 and one 409", got[0].status, got[1].status)
	}
	first, second := got[0], got[1]
	if first.status != 200 {
		first, second = second, first
	}
	if second.body["code"] != "version_conflict" || second.body["current"].(map[string]any)["verdict"] != first.body["verdict"] {
		t.Fatalf("second: %s", second.raw)
	}
	// With the version it was told, the second marks it again.
	mark(o, id, 1, first.header.Get("ETag"), map[string]any{"verdict": "missing", "note": "rails empty"}).want(t, 200)
	mark(a, id, 1, first.header.Get("ETag"), map[string]any{"verdict": "as_recorded"}).want(t, 409, "version_conflict")
	// Two who end it at once: one ends it, the other is told it was ended.
	path := fmt.Sprintf("/rack-checks/%v/end", id)
	for i, c := range []*client{a, o} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i] = c.do("POST", path, map[string]any{"rest": "as_recorded"})
		}()
	}
	wg.Wait()
	if !(got[0].status == 200 && got[1].status == 409 || got[0].status == 409 && got[1].status == 200) {
		t.Fatalf("ends %d and %d", got[0].status, got[1].status)
	}
	n := 0
	for _, it := range a.do("GET", "/audit?entity=rack_check&limit=100", nil).want(t, 200).body["items"].([]any) {
		if it.(map[string]any)["action"] == "rack_check.end" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d ends in the log", n)
	}
	// A device missing is still so in the records until it is moved or deleted; then it is only to
	// be marked as settled, and the page offers that.
	missing := func() map[string]any {
		for _, f := range a.do("GET", fmt.Sprintf("/rack-checks/%v", id), nil).want(t, 200).body["findings"].([]any) {
			if f := f.(map[string]any); f["verdict"] == "missing" {
				return f
			}
		}
		t.Fatal("no device missing in the findings")
		return nil
	}
	if f := missing(); f["still_recorded"] != true {
		t.Fatalf("missing before it was moved: %v", f)
	}
	web := a.do("GET", "/devices/1", nil).want(t, 200)
	a.do("PUT", "/devices/1", map[string]any{"name": "web1", "kind": "server", "status": "active", "rack_id": 1, "position_u": 12}, "If-Match", web.header.Get("ETag")).want(t, 200)
	if f := missing(); f["still_recorded"] != nil {
		t.Fatalf("missing once moved: %v", f)
	}
}

// A rack not checked within the days of the setting is a warning of the rack, gone once it is
// checked; with the setting at 0 there is none. A rack with no device is never due.
func TestRackCheckOverdue(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	checkPlace(t, a)
	// A02 gets a device to check; A03 stays empty.
	db2 := a.do("POST", "/devices", map[string]any{"name": "db2", "kind": "server", "status": "active", "rack_id": 2, "position_u": 5}).want(t, 201).body["id"]
	a.do("POST", "/racks", map[string]any{"room_id": 1, "name": "A03", "x_mm": 1200, "y_mm": 0}).want(t, 201)
	if n := a.do("GET", "/issues?code=check.overdue", nil).want(t, 200).body["total"]; n != 0.0 {
		t.Fatalf("issues with the setting off: %v", n)
	}
	set := func(days int) {
		v := a.do("GET", "/settings", nil).want(t, 200).header.Get("ETag")
		a.do("PUT", "/settings", map[string]any{"values": map[string]any{"health.rack_check_days": days}}, "If-Match", v).want(t, 200)
	}
	// Open pages are told of issues that came or went with it: a list of issues stayed as it was until it was opened again.
	told := func(what string, do func()) {
		t.Helper()
		got, stop := e.srv.events.Subscribe()
		defer stop()
		do()
		for len(got) > 0 {
			if ev := <-got; ev.Entity == "issue" {
				return
			}
		}
		t.Errorf("no page is told of the issues after %s", what)
	}
	told("the setting", func() { set(30) })
	r := a.do("GET", "/issues?code=check.overdue", nil).want(t, 200)
	if r.body["total"] != 2.0 {
		t.Fatalf("overdue racks: %s", r.raw)
	}
	i := r.body["items"].([]any)[0].(map[string]any)
	if i["device_id"] != 0.0 || i["rack_name"] == "" || i["detail"] != "never" || i["level"] != "warning" {
		t.Fatalf("issue: %v", i)
	}
	// It can be acknowledged, in the rack's history.
	a.do("POST", fmt.Sprintf("/issues/%v/ack", i["id"]), map[string]any{"acked": true}).want(t, 200)
	// The racks say what is open on themselves, of what nobody has said they know of: the one acknowledged
	// says nothing, the other a warning.
	for _, r := range a.do("GET", "/racks", nil).want(t, 200).body["items"].([]any) {
		r := r.(map[string]any)
		want := "warning"
		if r["name"] == i["rack_name"] || r["name"] == "A03" {
			want = ""
		}
		if r["own_health"] != want {
			t.Fatalf("own health of %v: %q, not %q", r["name"], r["own_health"], want)
		}
	}
	if a03 := a.do("GET", "/rack-checks/racks?rack=3", nil).want(t, 200).body["items"].([]any)[0].(map[string]any); a03["overdue"] != false {
		t.Fatalf("an empty rack is due: %v", a03)
	}
	// The rack of a rack issue filters it.
	if n := a.do("GET", "/issues?rack=1&code=check.overdue", nil).want(t, 200).body["total"]; n != 1.0 {
		t.Fatalf("A01's: %v", n)
	}
	// The overview counts no device as unwell for it.
	if h := a.do("GET", "/overview", nil).want(t, 200).body["health"].(map[string]any); h["warning"] != 0.0 {
		t.Fatalf("overview: %v", h)
	}
	// A check ended early with its devices not marked is partial: the rack stays due, and the
	// partial check is given beside the last whole one.
	part := a.do("POST", "/rack-checks", map[string]any{"rack_id": 1}).want(t, 201).body["id"]
	if b := a.do("POST", fmt.Sprintf("/rack-checks/%v/end", part), map[string]any{"rest": "leave"}).want(t, 200).body; b["unmarked"] != 3.0 || b["as_recorded"] != 0.0 {
		t.Fatalf("ended early: %v", b)
	}
	if n := a.do("GET", "/issues?code=check.overdue", nil).want(t, 200).body["total"]; n != 2.0 {
		t.Fatalf("overdue after a partial check of A01: %v", n)
	}
	a01 := a.do("GET", "/rack-checks/racks?rack=1", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)
	if p, _ := a01["partial"].(map[string]any); a01["ended_at"] != nil || a01["overdue"] != true || p == nil || p["unmarked"] != 3.0 || p["check_id"] != part {
		t.Fatalf("A01 after a partial check: %v", a01)
	}
	id := a.do("POST", "/rack-checks", map[string]any{"rack_id": 1}).want(t, 201).body["id"]
	told("the end of a check", func() {
		a.do("POST", fmt.Sprintf("/rack-checks/%v/end", id), map[string]any{"rest": "as_recorded"}).want(t, 200)
	})
	if n := a.do("GET", "/issues?code=check.overdue", nil).want(t, 200).body["total"]; n != 1.0 {
		t.Fatalf("overdue after A01 was checked: %v", n)
	}
	// The whole check is later than the partial one, which is then not said.
	if a01 := a.do("GET", "/rack-checks/racks?rack=1", nil).want(t, 200).body["items"].([]any)[0].(map[string]any); a01["check_id"] != id || a01["partial"] != nil {
		t.Fatalf("A01 after a whole check: %v", a01)
	}
	set(0)
	if n := a.do("GET", "/issues?code=check.overdue", nil).want(t, 200).body["total"]; n != 0.0 {
		t.Fatalf("overdue with the setting off again: %v", n)
	}
	// Deleting a rack takes its faults and checks with it.
	set(30)
	a.do("DELETE", fmt.Sprintf("/devices/%v", db2), nil, "If-Match", a.do("GET", fmt.Sprintf("/devices/%v", db2), nil).want(t, 200).header.Get("ETag")).want(t, 204)
	a.do("DELETE", "/racks/2", nil, "If-Match", a.do("GET", "/racks/2", nil).want(t, 200).header.Get("ETag")).want(t, 204)
	if n := a.do("GET", "/issues?code=check.overdue&state=all", nil).want(t, 200).body["total"]; n != 1.0 {
		t.Fatalf("faults after A02 was deleted: %v", n)
	}
}
