package api

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/store"
)

// A disk that goes back in advance: written down from its device and its issue, step by step to the end, with the spare
// part that took its place and the issue while the old one is still to be sent.
func TestRMA(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	v := e.user(a, "vera", "viewer")
	o := e.user(a, "otto", "operator")
	today := v.do("GET", "/warranties", nil).want(t, 200).body["today"].(string)
	now, _ := time.Parse(time.DateOnly, today)
	day := func(n int) string { return now.AddDate(0, 0, n).Format(time.DateOnly) }
	rack := aRack(t, a, "A01")
	id := newDevice(t, o, map[string]any{"name": "cn01", "kind": "server", "rack_id": rack, "position_u": 3, "recorded_manufacturer": "Example", "recorded_model": "EX-2200", "recorded_serial": "SN-1",
		"support_contract": "Next business day", "support_number": "ESC-1"})
	room := o.do("GET", fmt.Sprintf("/devices/%d", id), nil).want(t, 200).body["room_id"]
	sees := func(serials ...string) {
		var rows []map[string]any
		for i, s := range serials {
			rows = append(rows, map[string]any{"name": fmt.Sprintf("Bay %d", i), "model": "MZ7L3", "serial": s, "capacity_bytes": 1920383410176.0, "media": "ssd", "health": map[bool]string{true: "critical", false: "ok"}[s == "DISK-OLD"]})
		}
		e.saw(id, &store.Observation{Facts: map[string]any{"bmc.drives": rows}})
	}
	sees("DISK-OLD", "DISK-2")
	spare := o.do("POST", "/spares", map[string]any{"room_id": room, "name": "SSD 1.92 TB", "quantity": 4}).want(t, 201).body["id"]
	left := func() any { return o.do("GET", fmt.Sprintf("/spares/%v", spare), nil).want(t, 200).body["quantity"] }

	item := map[string]any{"device_id": id, "part": "disk", "slot": "Bay 0", "model": "MZ7L3", "serial": "DISK-OLD", "fault": "Predicted to fail", "evidence": "health critical", "spare_id": spare}
	body := map[string]any{"vendor": "Example", "items": []any{item}, "take_spares": true}
	v.do("POST", "/rmas", body).want(t, 403)
	o.do("POST", "/rmas", map[string]any{"vendor": "Example", "items": []any{}}).want(t, 422)
	o.do("POST", "/rmas", map[string]any{"vendor": " ", "items": []any{item}}).want(t, 422)
	o.do("POST", "/rmas", map[string]any{"vendor": "Example", "items": []any{map[string]any{"part": "wheel"}}}).want(t, 422)
	o.do("POST", "/rmas", map[string]any{"vendor": "Example", "items": []any{map[string]any{"device_id": 9999}}}).want(t, 422)
	r := o.do("POST", "/rmas", body).want(t, 201)
	for _, want := range []string{`"name":"Example #1"`, `"stage":"draft"`, `"next":"requested"`, `"steps":["requested","approved","received","sent","closed"]`, `"contract":"Next business day ESC-1"`,
		`"device_name":"cn01"`, `"device_model":"Example EX-2200"`, `"device_serial":"SN-1"`, `U3"`, `"found":"old"`, `"by":"otto"`, `"late":false`} {
		if !strings.Contains(string(r.raw), want) {
			t.Errorf("no %s in %s", want, r.raw)
		}
	}
	if left() != float64(3) {
		t.Errorf("the spare part was not taken: %v left", left())
	}
	path := fmt.Sprintf("/rmas/%v", r.body["id"])
	tag := r.header.Get("ETag")
	step := func(want int, body map[string]any) reply {
		t.Helper()
		x := o.do("POST", path+"/steps", body, "If-Match", tag).want(t, want)
		if want == 200 {
			tag = x.header.Get("ETag")
		}
		return x
	}
	issues := func() string {
		return string(o.do("GET", fmt.Sprintf("/devices/%d", id), nil).want(t, 200).raw)
	}

	v.do("POST", path+"/steps", map[string]any{"step": "requested"}, "If-Match", tag).want(t, 403)
	o.do("POST", path+"/steps", map[string]any{"step": "requested"}).want(t, 428)
	if x := step(200, map[string]any{"step": "requested", "case_number": "SR-77"}); x.body["requested_on"] != today || x.body["name"] != "Example SR-77" || x.body["next"] != "approved" {
		t.Errorf("asked for: %s", x.raw)
	}
	o.do("POST", path+"/steps", map[string]any{"step": "approved"}, "If-Match", `"1"`).want(t, 409, "version_conflict")
	step(422, map[string]any{"step": "approved", "on": "2027-02-31"})
	step(200, map[string]any{"step": "approved", "rma_number": "R-5", "return_due": day(10), "tracking": "IN-1", "note": "Ships tomorrow"})
	if s := issues(); strings.Contains(s, "life.rma_return") {
		t.Errorf("an issue ten days before: %s", s)
	}
	step(422, map[string]any{"step": "received", "new_serials": []string{"a", "b"}})
	x := step(200, map[string]any{"step": "received", "new_serials": []string{"DISK-NEW"}, "put_spares": true})
	if x.body["stage"] != "received" || x.body["next"] != "sent" || x.body["received_tracking"] != "IN-1" || !strings.Contains(string(x.raw), `"text":"Ships tomorrow"`) {
		t.Errorf("received: %s", x.raw)
	}
	if left() != float64(4) {
		t.Errorf("the spare part was not put back: %v left", left())
	}

	// The day of the return: within three days an issue, past it a critical one, and none once it was sent.
	put := map[string]any{}
	was := o.do("GET", path, nil).want(t, 200).body
	for _, k := range []string{"vendor", "kind", "case_number", "rma_number", "requested_on", "approved_on", "received_on", "received_tracking", "items"} {
		put[k] = was[k]
	}
	for _, c := range []struct {
		due, level string
		late       bool
	}{{day(4), "", false}, {day(3), "warning", false}, {day(0), "warning", false}, {day(-1), "critical", true}} {
		put["return_due"] = c.due
		x := o.do("PUT", path, put, "If-Match", tag).want(t, 200)
		tag = x.header.Get("ETag")
		if x.body["late"] != c.late {
			t.Errorf("due %s: late is %v", c.due, x.body["late"])
		}
		s := issues()
		if has := strings.Contains(s, `"code":"life.rma_return"`); has != (c.level != "") || has && !strings.Contains(s, `"level":"`+c.level+`"`) {
			t.Errorf("due %s, want %q: %s", c.due, c.level, s)
		}
	}
	if x := v.do("GET", "/rmas?state=late", nil).want(t, 200); x.body["total"] != float64(1) {
		t.Errorf("those that are late: %s", x.raw)
	}
	sees("DISK-NEW", "DISK-2")
	step(200, map[string]any{"step": "sent", "carrier": "Example Post", "tracking": "OUT-1"})
	if s := issues(); strings.Contains(s, "life.rma_return") {
		t.Errorf("an issue once it was sent: %s", s)
	}
	x = step(200, map[string]any{"step": "closed"})
	if x.body["outcome"] != "replaced" || x.body["next"] != "" || x.body["sent_tracking"] != "OUT-1" || !strings.Contains(string(x.raw), `"found":"new"`) {
		t.Errorf("closed: %s", x.raw)
	}

	// Notes leave the version as it is.
	n := o.do("POST", path+"/notes", map[string]any{"text": "Thanked them"}).want(t, 201)
	if n.header.Get("ETag") != tag || strings.Count(string(n.raw), `"text":`) != 2 {
		t.Errorf("after a note: %s", n.raw)
	}
	notes := n.body["notes"].([]any)
	if x := o.do("DELETE", fmt.Sprintf("%s/notes/%v", path, notes[0].(map[string]any)["id"]), nil).want(t, 200); strings.Contains(string(x.raw), "Ships tomorrow") {
		t.Errorf("the note is still there: %s", x.raw)
	}
	o.do("DELETE", path+"/notes/9999", nil).want(t, 404)

	for query, n := range map[string]float64{"": 1, "?state=open": 0, "?state=closed": 1, "?q=disk-new": 1, "?q=r-5+cn01": 1, "?q=nowhere": 0, fmt.Sprintf("?device=%d", id): 1, "?device=9999": 0, fmt.Sprintf("?spare=%v", spare): 1, fmt.Sprintf("?room=%v", room): 1} {
		if got := v.do("GET", "/rmas"+query, nil).want(t, 200); got.body["total"] != n {
			t.Errorf("%q: %s, want %v", query, got.raw, n)
		}
	}
	if s := string(v.do("GET", "/search?q=DISK-OLD", nil).want(t, 200).raw); !strings.Contains(s, `"entity":"rma"`) || !strings.Contains(s, `"state":"closed"`) {
		t.Errorf("the search: %s", s)
	}
	if s := string(v.do("GET", "/search?q=example", nil).want(t, 200).raw); strings.Contains(s, `"entity":"rma"`) {
		t.Errorf("the vendor's name alone finds all of its returns: %s", s)
	}
	if s := string(v.do("GET", "/rmas/export?id=1", nil).want(t, 200).raw); !strings.Contains(s, "DISK-NEW") || !strings.Contains(s, "evidence") {
		t.Errorf("the sheet: %s", s)
	}
	if x := v.do("GET", "/rmas/export?format=xlsx", nil).want(t, 200); !bytes.HasPrefix(x.raw, []byte("PK")) {
		t.Error("the sheet is no XLSX")
	}

	// The device goes, and the return stays with what it was.
	dev := o.do("GET", fmt.Sprintf("/devices/%d", id), nil).want(t, 200)
	o.do("DELETE", fmt.Sprintf("/devices/%d", id), nil, "If-Match", dev.header.Get("ETag")).want(t, 204)
	x = o.do("GET", path, nil).want(t, 200)
	if !strings.Contains(string(x.raw), `"device_id":null`) || !strings.Contains(string(x.raw), `"device_name":"cn01"`) || x.header.Get("ETag") == tag {
		t.Errorf("once the device is gone: %s", x.raw)
	}
	o.do("DELETE", path, nil, "If-Match", x.header.Get("ETag")).want(t, 204)
}

// The steps of the other kinds come in their own order, and what is there no step of is refused.
func TestRMAKinds(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	o := e.user(a, "otto", "operator")
	for kind, want := range map[string][2]string{"repair": {"received", "repaired"}, "credit": {"closed", "credited"}} {
		r := o.do("POST", "/rmas", map[string]any{"vendor": "Example", "kind": kind, "return_due": "2020-01-01", "items": []any{map[string]any{"part": "power_supply", "serial": "P1"}}}).want(t, 201)
		path := fmt.Sprintf("/rmas/%v", r.body["id"])
		x := o.do("POST", path+"/steps", map[string]any{"step": "sent"}, "If-Match", `"1"`).want(t, 200)
		if x.body["next"] != want[0] || x.body["late"] != false {
			t.Errorf("%s after it was sent: %s", kind, x.raw)
		}
		if x = o.do("POST", path+"/steps", map[string]any{"step": "closed"}, "If-Match", `"2"`).want(t, 200); x.body["outcome"] != want[1] {
			t.Errorf("%s ended with %v", kind, x.body["outcome"])
		}
	}
	r := o.do("POST", "/rmas", map[string]any{"vendor": "Example", "kind": "onsite", "items": []any{map[string]any{"part": "board"}}}).want(t, 201)
	o.do("POST", fmt.Sprintf("/rmas/%v/steps", r.body["id"]), map[string]any{"step": "sent"}, "If-Match", `"1"`).want(t, 422)
}

// The spare part of an item is taken once and put back once, however often its step is sent, and what a client writes of it
// changes nothing.
func TestRMASpares(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	o := e.user(a, "otto", "operator")
	id := newDevice(t, o, map[string]any{"name": "cn01", "kind": "server", "rack_id": aRack(t, a, "A01"), "position_u": 3})
	room := o.do("GET", fmt.Sprintf("/devices/%d", id), nil).want(t, 200).body["room_id"]
	spare := o.do("POST", "/spares", map[string]any{"room_id": room, "name": "SSD", "quantity": 4}).want(t, 201).body["id"]
	left := func(want float64, when string) {
		t.Helper()
		if n := o.do("GET", fmt.Sprintf("/spares/%v", spare), nil).want(t, 200).body["quantity"]; n != want {
			t.Errorf("%s: %v left, want %v", when, n, want)
		}
	}
	items := []any{map[string]any{"device_id": id, "part": "disk", "serial": "D1", "spare_id": spare, "spare_moved": "put"}, map[string]any{"device_id": id, "part": "disk", "serial": "D2"}}
	r := o.do("POST", "/rmas", map[string]any{"vendor": "Example", "items": items, "take_spares": true}).want(t, 201)
	left(3, "taken")
	if s := string(r.raw); strings.Count(s, `"spare_moved":"taken"`) != 1 || strings.Contains(s, `"put"`) {
		t.Errorf("which was taken: %s", s)
	}
	path := fmt.Sprintf("/rmas/%v", r.body["id"])
	received := func() {
		t.Helper()
		r = o.do("POST", path+"/steps", map[string]any{"step": "received", "put_spares": true}, "If-Match", r.header.Get("ETag")).want(t, 200)
	}
	received()
	left(4, "put back")
	received()
	left(4, "received a second time")

	// Its items in another order, and as a client writes them: each keeps what was done with its own spare part.
	body := r.body
	list := body["items"].([]any)
	list[0].(map[string]any)["spare_moved"] = ""
	list[0], list[1] = list[1], list[0]
	put := map[string]any{"vendor": "Example", "items": list, "received_on": nil}
	r = o.do("PUT", path, put, "If-Match", r.header.Get("ETag")).want(t, 200)
	received()
	left(4, "received again after a change")

	// Without it taken, as when it was taken out by hand before, one goes back all the same.
	r = o.do("POST", "/rmas", map[string]any{"vendor": "Example", "items": items[:1]}).want(t, 201)
	if strings.Contains(string(r.raw), "spare_moved") {
		t.Errorf("none was taken: %s", r.raw)
	}
	path = fmt.Sprintf("/rmas/%v", r.body["id"])
	received()
	received()
	left(5, "put back without being taken here")
}

// How a return ended goes when it is opened again, and one that is closed has it in any case.
func TestRMAOutcome(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	r := a.do("POST", "/rmas", map[string]any{"vendor": "Example", "outcome": "refused", "items": []any{map[string]any{"part": "fan"}}}).want(t, 201)
	if strings.Contains(string(r.raw), `"outcome"`) {
		t.Errorf("one that is open has ended: %s", r.raw)
	}
	path := fmt.Sprintf("/rmas/%v", r.body["id"])
	r = a.do("POST", path+"/steps", map[string]any{"step": "closed", "outcome": "refused"}, "If-Match", r.header.Get("ETag")).want(t, 200)
	if r.body["outcome"] != "refused" {
		t.Errorf("closed: %s", r.raw)
	}
	put := map[string]any{"vendor": "Example", "outcome": "refused", "items": r.body["items"]}
	r = a.do("PUT", path, put, "If-Match", r.header.Get("ETag")).want(t, 200)
	if r.body["outcome"] != nil || r.body["stage"] != "draft" {
		t.Errorf("opened again: %s", r.raw)
	}
	r = a.do("POST", path+"/steps", map[string]any{"step": "closed"}, "If-Match", r.header.Get("ETag")).want(t, 200)
	if r.body["outcome"] != "replaced" {
		t.Errorf("closed again: %s", r.raw)
	}
}

// A step was done on a day that has come. The last day to send something back is ahead.
func TestRMADays(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	today, _ := time.Parse(time.DateOnly, a.do("GET", "/warranties", nil).want(t, 200).body["today"].(string))
	day := func(n int) string { return today.AddDate(0, 0, n).Format(time.DateOnly) }
	r := a.do("POST", "/rmas", map[string]any{"vendor": "Example", "return_due": day(400), "items": []any{map[string]any{"part": "fan"}}}).want(t, 201)
	path := fmt.Sprintf("/rmas/%v/steps", r.body["id"])
	for _, c := range []struct{ on, code string }{{day(2), "future"}, {"2199-01-01", "future"}, {"1950-01-01", "out_of_range"}} {
		if x := a.do("POST", path, map[string]any{"step": "sent", "on": c.on}, "If-Match", `"1"`).want(t, 422); !strings.Contains(string(x.raw), `"code":"`+c.code+`"`) || !strings.Contains(string(x.raw), `"field":"sent_on"`) {
			t.Errorf("%s: %s", c.on, x.raw)
		}
	}
	a.do("POST", path, map[string]any{"step": "sent", "on": day(1)}, "If-Match", `"1"`).want(t, 200)
}

// Another machine comes for a server that went back: its record is of that one from then on, as is the next return.
func TestRMAOfAServerThatIsReplaced(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	o := e.user(a, "otto", "operator")
	id := newDevice(t, o, map[string]any{"name": "cn01", "kind": "server", "rack_id": aRack(t, a, "A01"), "position_u": 3, "recorded_serial": "SN-OLD", "warranty_ends": "2028-05-31"})
	dev := fmt.Sprintf("/devices/%d", id)
	r := o.do("POST", "/rmas", map[string]any{"vendor": "Example", "items": []any{map[string]any{"device_id": id, "part": "device"}}}).want(t, 201)
	if s := string(r.raw); !strings.Contains(s, `"serial":"SN-OLD"`) || !strings.Contains(s, `"warranty_ends":"2028-05-31"`) {
		t.Errorf("what goes back: %s", s)
	}
	path := fmt.Sprintf("/rmas/%v", r.body["id"])
	r = o.do("POST", path+"/steps", map[string]any{"step": "received", "new_serials": []string{"SN-NWE"}}, "If-Match", r.header.Get("ETag")).want(t, 200)
	serial := func(want string) {
		t.Helper()
		if s := o.do("GET", dev, nil).want(t, 200).body["recorded_serial"]; s != want {
			t.Errorf("the device has %v on record, want %s", s, want)
		}
	}
	serial("SN-NWE")
	// It was typed wrong, and is written again.
	item := r.body["items"].([]any)[0].(map[string]any)
	item["new_serial"] = "SN-NEW"
	put := map[string]any{"vendor": "Example", "received_on": r.body["received_on"], "items": []any{item}}
	r = o.do("PUT", path, put, "If-Match", r.header.Get("ETag")).want(t, 200)
	serial("SN-NEW")
	entry := a.do("GET", "/audit?entity=device", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)["id"]
	if s := string(a.do("GET", fmt.Sprintf("/audit/%v", entry), nil).want(t, 200).raw); !strings.Contains(s, "SN-NWE") || !strings.Contains(s, "SN-NEW") {
		t.Errorf("the audit log says nothing of it: %s", s)
	}
	// While it is open its warranty is that of the device, and once it is closed what it was.
	set := func(day, serial string) {
		t.Helper()
		x := o.do("GET", dev, nil).want(t, 200)
		o.do("PUT", dev, map[string]any{"name": "cn01", "kind": "server", "rack_id": x.body["rack_id"], "position_u": 3, "recorded_serial": serial, "warranty_ends": day}, "If-Match", x.header.Get("ETag")).want(t, 200)
	}
	ends := func(want string) {
		t.Helper()
		if s := string(o.do("GET", path, nil).want(t, 200).raw); !strings.Contains(s, `"warranty_ends":"`+want+`"`) {
			t.Errorf("want a warranty until %s: %s", want, s)
		}
	}
	set("2029-06-30", "SN-NEW")
	ends("2029-06-30")
	o.do("POST", path+"/steps", map[string]any{"step": "closed"}, "If-Match", r.header.Get("ETag")).want(t, 200)
	set("2031-01-31", "SN-NEW")
	ends("2029-06-30")
	next := o.do("POST", "/rmas", map[string]any{"vendor": "Example", "items": []any{map[string]any{"device_id": id, "part": "disk", "serial": "D"}}}).want(t, 201)
	if s := string(next.raw); !strings.Contains(s, `"device_serial":"SN-NEW"`) || !strings.Contains(s, `"warranty_ends":"2031-01-31"`) {
		t.Errorf("the next return: %s", s)
	}
	// A device whose record says another number than the one that went back is left alone.
	set("2031-01-31", "OTHER")
	x := o.do("GET", path, nil).want(t, 200)
	item["new_serial"] = "SN-3"
	put["closed_on"] = put["received_on"]
	o.do("PUT", path, put, "If-Match", x.header.Get("ETag")).want(t, 200)
	serial("OTHER")
}

// What the issue said stays with what was written down from it, and the sheet has what the statement has.
func TestRMAStatement(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	id := newDevice(t, a, map[string]any{"name": "cn01", "kind": "server", "rack_id": aRack(t, a, "A01"), "position_u": 3, "warranty_ends": "2029-06-30"})
	said := map[string]any{"code": "drive", "subject": "sda", "level": "critical", "value": 41.5, "detail": "media errors"}
	r := a.do("POST", "/rmas", map[string]any{"vendor": "Example", "contact": "Kim", "vendor_contact": "Lee", "ship_to": "Dock 1", "return_to": "Dock 2",
		"items": []any{map[string]any{"device_id": id, "part": "disk", "serial": "D1", "issue": said}, map[string]any{"device_id": id, "part": "fan"}}}).want(t, 201)
	if s := string(r.raw); !strings.Contains(s, `"issue":{"code":"drive","subject":"sda","level":"critical","value":41.5,"detail":"media errors"}`) || strings.Count(s, `"issue":`) != 1 {
		t.Errorf("what the issue said: %s", s)
	}
	put := map[string]any{"vendor": "Example", "items": r.body["items"], "contact": "Kim", "vendor_contact": "Lee", "ship_to": "Dock 1", "return_to": "Dock 2"}
	r = a.do("PUT", fmt.Sprintf("/rmas/%v", r.body["id"]), put, "If-Match", r.header.Get("ETag")).want(t, 200)
	if !strings.Contains(string(r.raw), `"value":41.5`) {
		t.Errorf("after a change: %s", r.raw)
	}
	sheet := string(a.do("GET", fmt.Sprintf("/rmas/export?id=%v", r.body["id"]), nil).want(t, 200).raw)
	for _, want := range []string{"warranty_ends", "2029-06-30", "vendor_contact", "Kim", "Lee", "Dock 1", "Dock 2"} {
		if !strings.Contains(sheet, want) {
			t.Errorf("no %s in the sheet: %s", want, sheet)
		}
	}
}
