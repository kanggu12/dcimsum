package api

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/store"
)

// The days of a device and of its model, by one device and by many, and the warranties by month.
func TestDeviceLife(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	v := e.user(a, "vera", "viewer")
	o := e.user(a, "otto", "operator")
	// The installation's day, in the time zone its setup gave it.
	today := v.do("GET", "/warranties", nil).want(t, 200).body["today"].(string)
	day, _ := time.Parse(time.DateOnly, today)
	soon := day.AddDate(0, 0, 30).Format(time.DateOnly)

	r := o.do("POST", "/devices", map[string]any{"name": "gpu01", "kind": "server", "recorded_manufacturer": "Example", "recorded_model": "EX-4400G",
		"bought_on": "2024-01-31", "warranty_ends": soon, "support_contract": "Next business day", "support_number": "ESC-1"}).want(t, 201)
	id := r.body["id"]
	if r.body["warranty_ends"] != soon || r.body["bought_on"] != "2024-01-31" || r.body["support_number"] != "ESC-1" {
		t.Fatalf("stored as %s", r.raw)
	}
	path := fmt.Sprintf("/devices/%v", id)
	// The warranty within the days of the settings is an issue.
	if got := string(o.do("GET", path, nil).want(t, 200).raw); !strings.Contains(got, `"code":"life.warranty_ending"`) {
		t.Errorf("no issue: %s", got)
	}
	// A day that is no day is refused with its field.
	if r := o.do("POST", "/devices", map[string]any{"name": "gpu02", "kind": "server", "warranty_ends": "2027-02-30"}).want(t, 422); !strings.Contains(string(r.raw), "warranty_ends") {
		t.Errorf("a day that is none: %s", r.raw)
	}
	o.do("POST", "/devices", map[string]any{"name": "gpu03", "kind": "server", "recorded_manufacturer": "example", "recorded_model": "ex-4400g"}).want(t, 201)

	// The model's days, kept once for both its devices, by an operator; a viewer reads them.
	body := map[string]any{"manufacturer": "Example", "model": "EX-4400G", "end_of_sale": "2025-01-31", "end_of_support": "2025-12-31"}
	v.do("POST", "/device-models", body).want(t, 403)
	m := o.do("POST", "/device-models", body).want(t, 201)
	if m.body["devices"] != float64(2) {
		t.Errorf("the model's devices: %s", m.raw)
	}
	mpath, tag := fmt.Sprintf("/device-models/%v", m.body["id"]), m.header.Get("ETag")
	o.do("POST", "/device-models", body).want(t, 409, "taken")
	list := v.do("GET", "/devices?support_ended=true", nil).want(t, 200)
	if list.body["total"] != float64(2) || !strings.Contains(string(list.raw), `"end_of_support":"2025-12-31"`) {
		t.Errorf("devices of a model out of support: %s", list.raw)
	}
	if got := string(v.do("GET", "/device-models", nil).want(t, 200).raw); !strings.Contains(got, `"end_of_sale":"2025-01-31"`) {
		t.Errorf("the list of models: %s", got)
	}
	// Changed, it needs the version it was changed from.
	body["end_of_support"] = nil
	o.do("PUT", mpath, body).want(t, 428)
	tag = o.do("PUT", mpath, body, "If-Match", tag).want(t, 200).header.Get("ETag")
	if n := v.do("GET", "/devices?support_ended=true", nil).want(t, 200).body["total"]; n != float64(0) {
		t.Errorf("after the day was taken away: %v", n)
	}
	o.do("DELETE", mpath, nil, "If-Match", tag).want(t, 204)

	// Many devices at once: the days set, and an empty one taken away.
	items := []any{}
	for _, d := range v.do("GET", "/devices", nil).want(t, 200).body["items"].([]any) {
		d := d.(map[string]any)
		items = append(items, map[string]any{"id": d["id"], "version": d["version"]})
	}
	a.do("POST", "/devices/bulk", map[string]any{"items": items, "set": map[string]any{"warranty_ends": today, "support_contract": "Parts and labour"}}).want(t, 200)
	within := v.do("GET", "/devices?warranty_within=1&sort=warranty", nil).want(t, 200)
	if within.body["total"] != float64(2) || strings.Count(string(within.raw), "Parts and labour") != 2 {
		t.Errorf("after the bulk change: %s", within.raw)
	}
	// The devices of a month of the chart, as its column leads to them, and the file made of them:
	// both end today, so this month has both and the next none.
	month, next := today[:7], day.AddDate(0, 0, 1-day.Day()).AddDate(0, 1, 0).Format("2006-01")
	if n := v.do("GET", "/devices?warranty_month="+month, nil).want(t, 200).body["total"]; n != float64(2) {
		t.Errorf("this month's devices: %v", n)
	}
	if n := v.do("GET", "/devices?warranty_month="+next, nil).want(t, 200).body["total"]; n != float64(0) {
		t.Errorf("next month's devices: %v", n)
	}
	if m := v.do("GET", "/warranties", nil).want(t, 200).body["months"].([]any)[0].(map[string]any); m["month"] != month || m["devices"] != float64(2) {
		t.Errorf("the chart's month: %v", m)
	}
	if s := string(v.do("GET", "/devices/export?warranty_month="+month, nil).want(t, 200).raw); !strings.Contains(s, "gpu01") || !strings.Contains(s, "gpu03") {
		t.Errorf("the file of this month: %s", s)
	}
	if s := string(v.do("GET", "/devices/export?warranty_month="+next, nil).want(t, 200).raw); strings.Contains(s, "gpu01") {
		t.Errorf("the file of next month: %s", s)
	}
	// A month that is none is refused, not read as every device.
	for _, bad := range []string{"2027-13", "2027-3", "2027-03-01", "march"} {
		v.do("GET", "/devices?warranty_month="+bad, nil).want(t, 422)
	}
	items = items[:0]
	for _, d := range within.body["items"].([]any) {
		d := d.(map[string]any)
		items = append(items, map[string]any{"id": d["id"], "version": d["version"]})
	}
	a.do("POST", "/devices/bulk", map[string]any{"items": items, "set": map[string]any{"warranty_ends": ""}}).want(t, 200)
	w := v.do("GET", "/warranties", nil).want(t, 200)
	if w.body["today"] != today || w.body["none"] != float64(2) || w.body["soon"] != float64(0) || len(w.body["months"].([]any)) != 12 {
		t.Errorf("the warranties: %s", w.raw)
	}
	// A filter out of its range is refused.
	v.do("GET", "/devices?warranty_within=4000", nil).want(t, 422)
}

// Spare parts by room: added and changed with a version, taken out and put back without one,
// each step in the audit log with the device and the note.
func TestSpareParts(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	v := e.user(a, "vera", "viewer")
	o := e.user(a, "otto", "operator")
	a.do("POST", "/sites", map[string]any{"name": "Main"}).want(t, 201)
	room := a.do("POST", "/rooms", map[string]any{"site_id": 1, "name": "Hall", "width_mm": 10000, "depth_mm": 8000}).want(t, 201).body["id"]
	dev := o.do("POST", "/devices", map[string]any{"name": "gpu01", "kind": "server"}).want(t, 201).body["id"]

	body := map[string]any{"room_id": room, "name": "Power supply 1600 W", "manufacturer": "Example", "part_number": "PS-1600", "quantity": 3, "minimum": 2, "location": "Cabinet 1"}
	v.do("POST", "/spares", body).want(t, 403)
	r := o.do("POST", "/spares", body).want(t, 201)
	path, tag := fmt.Sprintf("/spares/%v", r.body["id"]), r.header.Get("ETag")
	if r.body["room_name"] != "Hall" || r.body["low"] != false {
		t.Errorf("stored as %s", r.raw)
	}
	o.do("POST", "/spares", body).want(t, 409, "taken")
	body["room_id"] = 99
	o.do("POST", "/spares", map[string]any{"room_id": 99, "name": "Fan"}).want(t, 422)

	// Two taken out into a device: one left, fewer than the fewest.
	v.do("POST", path+"/take", map[string]any{"count": 2}).want(t, 403)
	r = o.do("POST", path+"/take", map[string]any{"count": 2, "device_id": dev, "note": "PSU 2 failed"}).want(t, 200)
	if r.body["quantity"] != float64(1) || r.body["low"] != true {
		t.Errorf("after taking two: %s", r.raw)
	}
	// More than there are: refused in words, and nothing taken.
	if r := o.do("POST", path+"/take", map[string]any{"count": 2}).want(t, 422); !strings.Contains(string(r.raw), `"code":"too_many"`) {
		t.Errorf("too many: %s", r.raw)
	}
	o.do("POST", path+"/take", map[string]any{"count": 0}).want(t, 422)
	low := v.do("GET", "/spares?low=true", nil).want(t, 200)
	if low.body["total"] != float64(1) {
		t.Errorf("the parts that run low: %s", low.raw)
	}
	if n := v.do("GET", "/overview", nil).want(t, 200).body["spares_low"]; n != float64(1) {
		t.Errorf("the overview has %v low", n)
	}
	// One put back makes two, as many as the fewest to keep.
	if r := o.do("POST", path+"/put", map[string]any{"count": 1, "note": "came back unused"}).want(t, 200); r.body["quantity"] != float64(2) || r.body["low"] != false {
		t.Errorf("after putting one back: %s", r.raw)
	}

	// The audit log says what went where, for whom looks after the parts.
	items, err := e.st.ListAudit(context.Background(), e.st.Read(), store.AuditFilter{Entity: "spare", Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	var log []string
	for _, i := range items {
		// The list leaves out what an entry changed; one entry has it.
		one, err := e.st.GetAudit(context.Background(), e.st.Read(), i.ID)
		if err != nil {
			t.Fatal(err)
		}
		log = append(log, one.Action+" "+string(one.After))
	}
	all := strings.Join(log, "\n")
	if !strings.Contains(all, `"device_name":"gpu01"`) || !strings.Contains(all, "PSU 2 failed") || !strings.Contains(all, "came back unused") || len(items) != 3 {
		t.Errorf("the log says\n%s", all)
	}

	// Where the parts went is read back from it: of the part, and of the device, for whoever stands
	// before the shelf or the machine. The line of the log says it too.
	moves := func(q string) string {
		t.Helper()
		var out []string
		for _, x := range o.do("GET", "/spares/moves"+q, nil).want(t, 200).body["items"].([]any) {
			m := x.(map[string]any)
			out = append(out, fmt.Sprintf("%v %v of %v in %v, %v left, %v, %v", m["way"], m["count"], m["spare"], m["room_name"], m["quantity"], m["device_name"], m["note"]))
		}
		return strings.Join(out, "; ")
	}
	id := fmt.Sprint(r.body["id"])
	if got := moves("?spare=" + id); got != "put 1 of Power supply 1600 W in Hall, 2 left, <nil>, came back unused; take 2 of Power supply 1600 W in Hall, 1 left, gpu01, PSU 2 failed" {
		t.Errorf("the moves of the part: %s", got)
	}
	if got := moves(fmt.Sprintf("?device=%v", dev)); !strings.HasPrefix(got, "take 2 of") || strings.Contains(got, ";") {
		t.Errorf("the moves of the device: %s", got)
	}
	if got := moves("?device=1" + fmt.Sprint(dev)); got != "" {
		t.Errorf("the moves of a device whose number begins so: %s", got)
	}
	if items[0].Summary != "1 × Power supply 1600 W (Hall)" || items[1].Summary != "2 × Power supply 1600 W (Hall) → gpu01" {
		t.Errorf("the lines of the log: %q, %q", items[0].Summary, items[1].Summary)
	}
	v.do("GET", "/spares/moves", nil).want(t, 200)

	// A count after counting the shelf needs the version: taking out changed it.
	body["room_id"], body["quantity"] = room, 5
	o.do("PUT", path, body, "If-Match", tag).want(t, 409, "version_conflict")
	tag = o.do("GET", path, nil).want(t, 200).header.Get("ETag")
	tag = o.do("PUT", path, body, "If-Match", tag).want(t, 200).header.Get("ETag")
	// The room keeps it: not deleted with it in it.
	a.do("DELETE", fmt.Sprintf("/rooms/%v", room), nil, "If-Match", `"1"`).want(t, 409)
	o.do("DELETE", path, nil, "If-Match", tag).want(t, 204)
	// Of a machine that is gone its name is.
	a.do("DELETE", fmt.Sprintf("/devices/%v", dev), nil, "If-Match", `"1"`).want(t, 204)
	if m := o.do("GET", "/spares/moves?limit=2", nil).want(t, 200).body["items"].([]any)[1].(map[string]any); m["device_id"] != nil || m["device_name"] != "gpu01" {
		t.Errorf("into a device that was deleted: %v", m)
	}
	// Of a part that is kept no more, what went into a machine is still known.
	if got := moves(fmt.Sprintf("?device=%v", dev)); !strings.HasPrefix(got, "take 2 of Power supply 1600 W in Hall") {
		t.Errorf("the moves of a deleted part: %s", got)
	}
}
