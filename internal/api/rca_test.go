package api

import (
	"bytes"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

// A node that went dark: its report is begun from the issue, filled in by hand, and what is to be done about it is followed
// to its end.
func TestRCA(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	v := e.user(a, "vera", "viewer")
	o := e.user(a, "otto", "operator")
	rack := aRack(t, a, "A01")
	id := newDevice(t, o, map[string]any{"name": "cn01", "kind": "server", "rack_id": rack, "position_u": 3, "recorded_manufacturer": "Example", "recorded_model": "EX-2200"})
	now := time.Now().UnixMilli()
	start := now - 5*3600_000
	var issue int64
	if err := e.st.Write(t.Context(), func(tx *sql.Tx) error {
		for _, q := range []string{
			fmt.Sprintf("INSERT INTO issues (device_id, code, level, opened_at, acked_at, acked_by, closed_at) VALUES (%d, 'power_off', 'critical', %d, %d, 'otto', %d)", id, start, start+600_000, start+3600_000),
			fmt.Sprintf("INSERT INTO device_events (device_id, source, ref, at, seen_at, kind, level, part, message, fault) VALUES (%d, 'bmc', '1', %d, %d, 'power', 'critical', 'PSU 1', 'AC lost', 1)", id, start-1000, now),
			fmt.Sprintf("INSERT INTO device_events (device_id, source, ref, at, seen_at, kind, level, part, message, private) VALUES (%d, 'os', '2', %d, %d, 'other', 'warning', '', 'words of a kernel', 1)", id, start-500, now),
		} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return tx.QueryRow("SELECT max(id) FROM issues").Scan(&issue)
	}); err != nil {
		t.Fatal(err)
	}

	s := v.do("GET", fmt.Sprintf("/rcas/suggest?issue=%d", issue), nil).want(t, 200)
	if s.body["has"] != nil || len(s.body["things"].([]any)) != 1 || !strings.Contains(string(s.raw), `"model":"Example EX-2200"`) {
		t.Errorf("it begins with %s", s.raw)
	}
	v.do("GET", "/rcas/suggest?issue=99999", nil).want(t, 404)
	body := map[string]any{"title": "cn01 went dark", "issues": []any{map[string]any{"issue_id": issue}}}
	v.do("POST", "/rcas", body).want(t, 403)
	o.do("POST", "/rcas", map[string]any{"title": ""}).want(t, 422)
	o.do("POST", "/rcas", map[string]any{"title": "x"}).want(t, 422)
	o.do("POST", "/rcas", map[string]any{"title": "x", "issues": []any{map[string]any{"issue_id": 99999}}}).want(t, 422)
	r := o.do("POST", "/rcas", body).want(t, 201)
	path := fmt.Sprintf("/rcas/%v", r.body["id"])
	for _, want := range []string{`"state":"draft"`, `"severity":"major"`, `"by":"otto"`, `"lasted_s":3600`, `"noticed_s":600`, `"down_s":3600`, `"message":"AC lost"`, `"message":"words of a kernel"`, `"kind":"issue_opened"`, `"kind":"issue_closed"`} {
		if !strings.Contains(string(r.raw), want) {
			t.Errorf("no %s in %s", want, r.raw)
		}
	}
	// A viewer reads all of it but the words of the kernel.
	seen := v.do("GET", path, nil).want(t, 200)
	if strings.Contains(string(seen.raw), "words of a kernel") || !strings.Contains(string(seen.raw), "AC lost") || len(seen.body["entries"].([]any)) != len(r.body["entries"].([]any)) {
		t.Errorf("a viewer reads %s", seen.raw)
	}
	if x := v.do("GET", path[:5]+"/export?format=csv&id="+fmt.Sprint(r.body["id"]), nil).want(t, 200); strings.Contains(string(x.raw), "words of a kernel") || !strings.Contains(string(x.raw), "PSU 1 AC lost") {
		t.Errorf("a viewer's file has %s", x.raw)
	}
	if h := v.do("GET", fmt.Sprintf("/rcas/suggest?issue=%d", issue), nil).want(t, 200); h.body["has"] == nil {
		t.Errorf("the report there is is not named: %s", h.raw)
	}

	// The timeline: a line by hand, one that matters, one that does not, and one that cannot be changed.
	v.do("POST", path+"/gather", nil).want(t, 403)
	v.do("POST", path+"/entries", map[string]any{"at": "2026-01-01T00:00:00Z", "text": "x"}).want(t, 403)
	w := o.do("POST", path+"/entries", map[string]any{"at": time.UnixMilli(start + 1).UTC().Format(time.RFC3339Nano), "text": "Called the site"}).want(t, 201)
	line := func(r reply, has string) map[string]any {
		t.Helper()
		for _, x := range r.body["entries"].([]any) {
			if strings.Contains(fmt.Sprint(x), has) {
				return x.(map[string]any)
			}
		}
		t.Fatalf("no line with %q in %s", has, r.raw)
		return nil
	}
	note, log := line(w, "Called the site"), line(w, "AC lost")
	if note["actor"] != "otto" || note["kind"] != "note" {
		t.Errorf("the line is %v", note)
	}
	w = o.do("POST", fmt.Sprintf("%s/entries/%v", path, log["id"]), map[string]any{"pinned": true}).want(t, 200)
	if line(w, "AC lost")["pinned"] != true {
		t.Errorf("it is not marked: %s", w.raw)
	}
	o.do("POST", fmt.Sprintf("%s/entries/%v", path, log["id"]), map[string]any{"text": "no"}).want(t, 422)
	o.do("DELETE", fmt.Sprintf("%s/entries/%v", path, log["id"]), nil).want(t, 404)
	o.do("POST", fmt.Sprintf("%s/entries/%v", path, note["id"]), map[string]any{"text": "Called the desk", "was": "Called the site"}).want(t, 200)
	if c := o.do("POST", fmt.Sprintf("%s/entries/%v", path, note["id"]), map[string]any{"text": "Called them", "was": "Called the site"}).want(t, 409); !strings.Contains(string(c.raw), "Called the desk") || c.body["code"] != "version_conflict" {
		t.Errorf("who was late is told %s", c.raw)
	}
	w = o.do("DELETE", fmt.Sprintf("%s/entries/%v", path, note["id"]), nil).want(t, 200)
	if strings.Contains(string(w.raw), "Called the") {
		t.Errorf("the line is still there: %s", w.raw)
	}
	o.do("POST", path+"/gather", nil).want(t, 200)

	// Why, and what is done about it.
	full := map[string]any{"title": "cn01 went dark", "state": "review", "severity": "critical", "started_at": r.body["started_at"], "noticed_at": r.body["noticed_at"], "ended_at": r.body["ended_at"],
		"summary": "One feed.", "issues": body["issues"], "causes": []any{map[string]any{"role": "root", "kind": "power", "text": "Both supplies on one PDU", "whys": []any{"The PDU tripped"}}},
		"actions": []any{map[string]any{"text": "Move PSU 2 to feed B", "owner": "lee", "due_on": "2026-01-02"}, map[string]any{"kind": "fix", "text": "Reset the PDU", "done_on": "2026-01-01"}}}
	o.do("PUT", path, full).want(t, 428)
	w = o.do("PUT", path, full, "If-Match", r.header.Get("ETag")).want(t, 200)
	o.do("PUT", path, full, "If-Match", r.header.Get("ETag")).want(t, 409)
	if !strings.Contains(string(w.raw), `"late":1`) || !strings.Contains(string(w.raw), `"whys":["The PDU tripped"]`) {
		t.Errorf("it is then %s", w.raw)
	}
	if n := v.do("GET", "/overview", nil).want(t, 200).body["actions_late"]; n != float64(1) {
		t.Errorf("the overview counts %v late actions", n)
	}
	acts := v.do("GET", "/rcas/actions?state=late", nil).want(t, 200)
	if acts.body["total"] != float64(1) || !strings.Contains(string(acts.raw), `"nr":1`) {
		t.Errorf("late are %s", acts.raw)
	}
	order := o.do("POST", "/work-orders", map[string]any{"title": "Move the cord"}).want(t, 201).body["id"]
	o.do("POST", path+"/actions/3", map[string]any{"done": true}, "If-Match", w.header.Get("ETag")).want(t, 404)
	v.do("POST", path+"/actions/1", map[string]any{"done": true}, "If-Match", w.header.Get("ETag")).want(t, 403)
	w = o.do("POST", path+"/actions/1", map[string]any{"work_order_id": order}, "If-Match", w.header.Get("ETag")).want(t, 200)
	if !strings.Contains(string(w.raw), `"name":"Move the cord"`) {
		t.Errorf("the work order is not named: %s", w.raw)
	}
	w = o.do("POST", path+"/actions/1", map[string]any{"done": true}, "If-Match", w.header.Get("ETag")).want(t, 200)
	if strings.Contains(string(w.raw), `"late":1`) || !strings.Contains(string(w.raw), `"open":0`) {
		t.Errorf("once it is done it is %s", w.raw)
	}

	// One that is made into a work order has it in the same write: where the report is another by now there is no order either.
	v.do("POST", path+"/actions/2", map[string]any{"new_work": map[string]any{}}, "If-Match", w.header.Get("ETag")).want(t, 403)
	o.do("POST", path+"/actions/2", map[string]any{"new_work": map[string]any{}}, "If-Match", r.header.Get("ETag")).want(t, 409)
	o.do("POST", path+"/actions/1", map[string]any{"new_work": map[string]any{}}, "If-Match", w.header.Get("ETag")).want(t, 422)
	w = o.do("POST", path+"/actions/2", map[string]any{"new_work": map[string]any{}}, "If-Match", w.header.Get("ETag")).want(t, 200)
	made := v.do("GET", "/work-orders", nil).want(t, 200)
	if made.body["total"] != float64(2) || !strings.Contains(string(made.raw), `"title":"Reset the PDU"`) || !strings.Contains(string(made.raw), `RCA: cn01 went dark`) || !strings.Contains(string(w.raw), `"name":"Reset the PDU"`) {
		t.Errorf("the work orders are %s", made.raw)
	}
	if log := a.do("GET", "/audit?entity=work_order", nil).want(t, 200); log.body["total"] != float64(2) {
		t.Errorf("the log has %s", log.raw)
	}

	for query, n := range map[string]float64{"": 1, "?state=open": 1, "?state=done": 0, "?cause=power": 1, "?cause=network": 0, fmt.Sprintf("?issue=%d", issue): 1, fmt.Sprintf("?device=%d", id): 1, "?q=feed+b": 1, "?q=nothing": 0, "?severity=minor": 0} {
		if got := v.do("GET", "/rcas"+query, nil).want(t, 200).body["total"]; got != n {
			t.Errorf("%q gives %v, want %v", query, got, n)
		}
	}
	v.do("GET", "/rcas?state=never", nil).want(t, 422)
	an := v.do("GET", "/rcas/analysis?months=3", nil).want(t, 200)
	if an.body["reports"] != float64(1) || an.body["done"] != float64(2) || len(an.body["months"].([]any)) != 3 || !strings.Contains(string(an.raw), `{"kind":"power","reports":1,"root":1,"down_s":3600}`) {
		t.Errorf("the analysis is %s", an.raw)
	}
	if hit := v.do("GET", "/search?q=went+dark", nil).want(t, 200); !strings.Contains(string(hit.raw), `"entity":"rca"`) || !strings.Contains(string(hit.raw), `"state":"review"`) {
		t.Errorf("the search finds %s", hit.raw)
	}

	book := v.do("GET", fmt.Sprintf("/rcas/export?format=xlsx&id=%v", r.body["id"]), nil).want(t, 200)
	f, err := excelize.OpenReader(bytes.NewReader(book.raw))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.GetSheetList(), " "); got != "Reports Causes Actions Timeline" {
		t.Errorf("the workbook has %s", got)
	}
	v.do("GET", "/rcas/export?sheet=timeline", nil).want(t, 422)
	if got := string(v.do("GET", "/rcas/export?sheet=causes", nil).want(t, 200).raw); !strings.Contains(got, "Both supplies on one PDU") {
		t.Errorf("the causes are %s", got)
	}

	// The audit log has what was written, and not the timeline of each time, which has the words of a kernel.
	if got := string(a.do("GET", "/audit?entity=rca&limit=100", nil).want(t, 200).raw); strings.Contains(got, "words of a kernel") || !strings.Contains(got, "rca.create") || !strings.Contains(got, "rca.action") {
		t.Errorf("the audit log has %s", got)
	}
	v.do("DELETE", path, nil, "If-Match", w.header.Get("ETag")).want(t, 403)
	o.do("DELETE", path, nil, "If-Match", w.header.Get("ETag")).want(t, 204)
	v.do("GET", path, nil).want(t, 404)

	// Begun from several issues it has what all of them say, and begins with the first.
	if err := e.st.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(fmt.Sprintf("INSERT INTO issues (device_id, code, level, opened_at, closed_at) VALUES (%d, 'ssh', 'critical', %d, %d)", id, start-7200_000, start+7200_000))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	both := v.do("GET", fmt.Sprintf("/rcas/suggest?issue=%d,%d", issue, issue+1), nil).want(t, 200)
	if n := len(both.body["issues"].([]any)); n != 2 || both.body["started_at"] != time.UnixMilli(start-7200_000).UTC().Format("2006-01-02T15:04:05.000Z07:00") {
		t.Errorf("of two issues it says %s", both.raw)
	}
}
