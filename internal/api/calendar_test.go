package api

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/model"
)

// calendar makes the client's calendar address and gives its path under the API.
func (c *client) calendar(t *testing.T) string {
	t.Helper()
	r := c.do("POST", "/calendar", map[string]any{}).want(t, 201)
	u, err := url.Parse(r.body["url"].(string))
	if err != nil {
		t.Fatal(err)
	}
	path, ok := strings.CutPrefix(u.Path, "/api/v1")
	if !ok || !strings.HasSuffix(path, "/maintenance.ics") || u.Host != strings.TrimPrefix(c.e.ts.URL, "http://") {
		t.Fatalf("%s", u)
	}
	return path
}

// wrongCalendar is an address as long as a right one that nobody has.
func wrongCalendar() string { return "/calendar/" + auth.Random(32) + "/maintenance.ics" }

// Whoever has the address reads the windows with it, and nothing else.
func TestCalendar(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	site := a.do("POST", "/sites", map[string]any{"name": "Seoul"}).want(t, 201).body["id"]
	room := a.do("POST", "/rooms", map[string]any{"name": "Hall; 1", "site_id": site, "width_mm": 10000, "depth_mm": 8000}).want(t, 201).body["id"]
	rack := a.do("POST", "/racks", map[string]any{"name": "A01", "room_id": room, "x_mm": 600, "y_mm": 600}).want(t, 201).body["id"]
	id := a.do("POST", "/devices", map[string]any{"name": "node-1", "kind": "server"}).want(t, 201).body["id"]
	start, end := "2099-03-01T09:00:00+09:00", "2099-03-01T11:30:00+09:00"
	a.do("POST", "/quiet-times", map[string]any{"rack_id": rack, "starts_at": start, "ends_at": end, "reason": "New PDU, left side"}).want(t, 201)
	a.do("POST", "/quiet-times", map[string]any{"device_id": id, "starts_at": start, "ends_at": end}).want(t, 201)
	all := a.do("POST", "/quiet-times", map[string]any{"starts_at": start, "ends_at": end}).want(t, 201).body

	v := e.user(a, "look", "viewer")
	if r := v.do("GET", "/calendar", nil).want(t, 200).body; r["created_at"] != nil || r["used_at"] != nil {
		t.Fatalf("%v", r)
	}
	v.do("DELETE", "/calendar", nil).want(t, 404)
	path := v.calendar(t)
	if r := v.do("GET", "/calendar", nil).want(t, 200); r.body["created_at"] == nil || r.body["used_at"] != nil || len(r.body) > 3 || strings.Contains(string(r.raw), path) {
		t.Fatalf("%s", r.raw)
	}

	// The calendar program, which is signed in as nobody.
	p := e.client()
	r := p.do("GET", path, nil).want(t, 200)
	if h := r.header.Get("Content-Type"); h != "text/calendar; charset=utf-8" {
		t.Errorf("type %q", h)
	}
	if h := r.header.Get("Cache-Control"); h != "no-store" {
		t.Errorf("cache %q", h)
	}
	text := strings.ReplaceAll(string(r.raw), "\r\n ", "")
	for _, want := range []string{"NAME:Lab maintenance\r\n", "SUMMARY:Maintenance: rack A01\r\n", "SUMMARY:Maintenance: node-1\r\n", "SUMMARY:Maintenance: everything\r\n",
		"DTSTART:20990301T000000Z\r\n", "DTEND:20990301T023000Z\r\n", "DESCRIPTION:New PDU\\, left side\r\n", "LOCATION:Hall\\; 1\r\n", "SEQUENCE:0\r\n",
		"URL:" + e.ts.URL + fmt.Sprintf("/racks/%v\r\n", rack)} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	// Who asked for the work is not told to everyone who has the address.
	if n := strings.Count(text, "BEGIN:VEVENT"); n != 3 || strings.Contains(text, "admin") {
		t.Errorf("%d events in\n%s", n, text)
	}
	if r := v.do("GET", "/calendar", nil).want(t, 200).body; r["used_at"] == nil {
		t.Errorf("the calendar was read: %v", r)
	}
	// The key opens nothing else, put where a token goes or not.
	key := strings.Split(path, "/")[2]
	p.token = key
	p.do("GET", "/quiet-times", nil).want(t, 401)
	p.token = ""
	p.do("GET", "/calendar", nil).want(t, 401)

	// A window that is changed stays the same event, with the next number.
	uid := func(text string) string {
		for _, ev := range strings.Split(text, "BEGIN:VEVENT") {
			if strings.Contains(ev, "everything") {
				_, rest, _ := strings.Cut(ev, "UID:")
				return strings.SplitN(rest, "\r\n", 2)[0]
			}
		}
		return ""
	}
	a.do("PUT", fmt.Sprintf("/quiet-times/%v", all["id"]), map[string]any{"starts_at": start, "ends_at": "2099-03-01T12:00:00+09:00"}, "If-Match", `"1"`).want(t, 200)
	next := strings.ReplaceAll(string(p.do("GET", path, nil).want(t, 200).raw), "\r\n ", "")
	// With when it was made: after a restore, a window made later can have the number of one made
	// since the backup.
	born, _ := time.Parse(time.RFC3339, all["created_at"].(string))
	uidOf := fmt.Sprintf("maintenance-%v-%v@", all["id"], born.UnixMilli())
	if u := uid(text); !strings.HasPrefix(u, uidOf) || uid(next) != u || !strings.Contains(next, "SEQUENCE:1\r\n") || !strings.Contains(next, "DTEND:20990301T030000Z\r\n") {
		t.Errorf("UID %q, then %q in\n%s", uid(text), uid(next), next)
	}

	// Its own language, else the one the address was made in.
	v.do("POST", "/calendar", map[string]any{"locale": "xx"}).want(t, 422)
	made := v.do("POST", "/calendar", map[string]any{"locale": "ko"}).want(t, 201).body["url"].(string)
	path2 := strings.TrimPrefix(made, e.ts.URL+"/api/v1")
	if r := p.do("GET", path2, nil).want(t, 200); !strings.Contains(string(r.raw), "SUMMARY:점검: 랙 A01\r\n") || !strings.Contains(string(r.raw), "NAME:Lab 점검 시간\r\n") {
		t.Errorf("%s", r.raw)
	}
	v.do("PUT", "/auth/prefs", map[string]any{"display_name": "", "locale": "en", "theme": ""}, "If-Match", fmt.Sprintf("\"%v\"", v.do("GET", "/auth/me", nil).want(t, 200).body["user"].(map[string]any)["version"])).want(t, 200)
	if r := p.do("GET", path2, nil).want(t, 200); !strings.Contains(string(r.raw), "SUMMARY:Maintenance: rack A01\r\n") {
		t.Errorf("%s", r.raw)
	}
	// The installation's name stayed when the address was replaced.
	if again := strings.ReplaceAll(string(p.do("GET", path2, nil).raw), "\r\n ", ""); uid(again) != uid(text) {
		t.Errorf("UID %q, then %q", uid(text), uid(again))
	}

	// What was made, replaced and ended is in the log for admins, without the address.
	v.do("DELETE", "/calendar", nil).want(t, 204)
	log := a.do("GET", "/audit?entity=calendar", nil).want(t, 200)
	var did []string
	for _, i := range log.body["items"].([]any) {
		did = append(did, i.(map[string]any)["action"].(string))
	}
	if strings.Join(did, " ") != "calendar.delete calendar.replace calendar.create" || strings.Contains(string(log.raw), key) || strings.Contains(string(log.raw), "key_hash") {
		t.Errorf("%v: %s", did, log.raw)
	}
	if l := e.user(a, "op", "operator").do("GET", "/audit?entity=calendar", nil).want(t, 200); l.body["total"] != 0.0 {
		t.Errorf("an operator reads of who has a calendar: %s", l.raw)
	}
}

// The address ends when it is replaced or taken away, with the account, and with a new password.
func TestCalendarEnds(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	p := e.client()
	v := e.user(a, "look", "viewer")
	var id any
	for _, i := range a.do("GET", "/users", nil).want(t, 200).body["items"].([]any) {
		if u := i.(map[string]any); u["username"] == "look" {
			id = u["id"]
		}
	}
	user := fmt.Sprintf("/users/%v", id)
	ended := func(path string) {
		t.Helper()
		p.do("GET", path, nil).want(t, 404, "not_found")
	}
	one := v.calendar(t)
	p.do("GET", one, nil).want(t, 200)
	two := v.calendar(t)
	ended(one)
	p.do("GET", two, nil).want(t, 200)
	v.do("DELETE", "/calendar", nil).want(t, 204)
	ended(two)

	// A disabled account has none for as long as it is disabled.
	three := v.calendar(t)
	version := a.do("GET", user, nil).want(t, 200).header.Get("ETag")
	version = a.do("PUT", user, map[string]any{"display_name": "", "role": "viewer", "disabled": true}, "If-Match", version).want(t, 200).header.Get("ETag")
	ended(three)
	a.do("PUT", user, map[string]any{"display_name": "", "role": "viewer", "disabled": false}, "If-Match", version).want(t, 200)
	p.do("GET", three, nil).want(t, 200)

	// Whoever knew the old password may have made the address.
	a.do("PUT", user+"/password", map[string]any{"password": "another long password"}).want(t, 204)
	ended(three)

	v = e.client()
	v.csrf = v.do("POST", "/auth/login", map[string]any{"username": "look", "password": "another long password"}).want(t, 200).body["csrf"].(string)
	four := v.calendar(t)
	p.do("GET", four, nil).want(t, 200)
	a.do("DELETE", user, nil, "If-Match", a.do("GET", user, nil).want(t, 200).header.Get("ETag")).want(t, 204)
	ended(four)
}

// Wrong keys bring a wait for whoever tries one after another, and none for those beside them whose key
// is right or only old.
func TestCalendarGuesses(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	old := a.calendar(t)
	path := a.calendar(t)
	p := e.client()
	p.do("GET", path, nil).want(t, 200)
	// A program that asks with a replaced address again and again tries one key and no more.
	for range 20 {
		p.do("GET", old, nil).want(t, 404)
	}
	for range 3 {
		p.do("GET", wrongCalendar(), nil).want(t, 404, "not_found")
	}
	r := p.do("GET", wrongCalendar(), nil).want(t, 429, "too_many_attempts")
	if r.header.Get("Retry-After") == "" {
		t.Error("no Retry-After")
	}
	p.do("GET", path, nil).want(t, 200)
	p.do("GET", old, nil).want(t, 404)
	// So does an address that was made just now, which nobody has read yet.
	p.do("GET", e.user(a, "look", "viewer").calendar(t), nil).want(t, 200)
	// Signing in is not held up by it.
	p.do("POST", "/auth/login", map[string]any{"username": "admin", "password": "correct horse battery"}).want(t, 200)
}

// The keys that are remembered do not grow without end.
func TestCalendarKeysRemembered(t *testing.T) {
	c := newCalendars(auth.NewLimiter())
	for i := range mostSeen + 5 {
		c.know(fmt.Sprint(i))
	}
	if len(c.seen) != 5 || !c.known(fmt.Sprint(mostSeen+4)) || c.known("0") {
		t.Errorf("%d keys are kept", len(c.seen))
	}
	if !c.due(1) || c.due(1) || !c.due(2) {
		t.Error("a read is noted once a minute for each user")
	}
}

// A calendar of a thousand windows is still an answer, and a calendar with none as well.
func TestCalendarSizes(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	path := a.calendar(t)
	p := e.client()
	if r := p.do("GET", path, nil).want(t, 200); !strings.Contains(string(r.raw), "BEGIN:VTIMEZONE") {
		t.Errorf("%s", r.raw)
	}
	if err := e.st.Write(context.Background(), func(tx *sql.Tx) error {
		for i := range 1005 {
			in := &model.QuietTimeInput{StartsAt: model.Now() + model.Millis(i+1)*3600e3, EndsAt: model.Now() + model.Millis(i+2)*3600e3}
			if _, err := e.st.CreateQuietTime(context.Background(), tx, in, "admin"); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if r := p.do("GET", path, nil).want(t, 200); strings.Count(string(r.raw), "BEGIN:VEVENT") != 1000 {
		t.Errorf("%d events", strings.Count(string(r.raw), "BEGIN:VEVENT"))
	}
}

// The log has the path of a request, where an address that is a key must not stay.
func TestLogPath(t *testing.T) {
	for in, want := range map[string]string{
		"/api/v1/calendar/abc-DEF_1/maintenance.ics": "/api/v1/calendar/.../maintenance.ics",
		"/api/v1/calendar/abc":                       "/api/v1/calendar/...",
		"/api/v1/calendar/":                          "/api/v1/calendar/",
		"/api/v1/calendar":                           "/api/v1/calendar",
		"/api/v1/devices/3":                          "/api/v1/devices/3",
		"/":                                          "/",
	} {
		if got := LogPath(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

// A window that comes every week is in the calendar for the next weeks, one of several things by their names.
func TestCalendarOfEveryWeek(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	var ids []any
	for _, n := range []string{"node-1", "node-2"} {
		ids = append(ids, a.do("POST", "/devices", map[string]any{"name": n, "kind": "server"}).want(t, 201).body["id"])
	}
	now := time.Now().UTC()
	r := a.do("POST", "/quiet-times", map[string]any{"device_ids": ids, "starts_at": now.Format(time.RFC3339), "ends_at": now.Add(time.Hour).Format(time.RFC3339), "weekdays": []int{1, 2, 3, 4, 5, 6, 7}, "reason": "reboots"}).want(t, 201)
	if r.body["scope"] != "many" || r.body["name"] != "node-1, node-2" || len(r.body["targets"].([]any)) != 2 {
		t.Fatalf("%s", r.raw)
	}
	text := string(e.client().do("GET", a.calendar(t), nil).want(t, 200).raw)
	if n := strings.Count(text, "BEGIN:VEVENT"); n < 55 || n > 58 || !strings.Contains(text, "node-1\\, node-2") {
		t.Fatalf("%d events\n%s", n, text[:min(len(text), 1200)])
	}
	a.do("POST", "/quiet-times", map[string]any{"starts_at": now.Format(time.RFC3339), "ends_at": now.Add(25 * time.Hour).Format(time.RFC3339), "weekdays": []int{1}}).want(t, 422, "invalid")
	a.do("POST", "/quiet-times", map[string]any{"device_id": ids[0], "device_ids": ids, "ends_at": now.Add(time.Hour).Format(time.RFC3339)}).want(t, 422, "invalid")
}
