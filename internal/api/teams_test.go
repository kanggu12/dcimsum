package api

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// What somebody is given comes with them also where a change of them is refused, and with a change of their own.
func TestUsersComeWithTheirPlaces(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	site := a.do("POST", "/sites", map[string]any{"name": "S"}).want(t, 201).body["id"]
	u := a.do("POST", "/users", map[string]any{"username": "kim", "password": "a long password", "role": "viewer", "everywhere": false, "places": []any{map[string]any{"site_id": site, "role": "operator"}}}).want(t, 201)
	a.do("POST", "/teams", map[string]any{"name": "Blue", "members": []any{u.body["id"]}}).want(t, 201)
	given := func(what string, v any) {
		t.Helper()
		m, _ := v.(map[string]any)
		places, _ := m["places"].([]any)
		teams, _ := m["teams"].([]any)
		if len(places) != 1 || len(teams) != 1 || places[0].(map[string]any)["site_name"] != "S" || teams[0].(map[string]any)["name"] != "Blue" {
			t.Errorf("%s: %v", what, v)
		}
	}
	at := fmt.Sprintf("/users/%v", u.body["id"])
	given("a change that comes too late", a.do("PUT", at, map[string]any{"display_name": "Kim", "role": "viewer", "disabled": false}, "If-Match", `"99"`).want(t, 409, "version_conflict").body["current"])
	kim := e.client()
	in := kim.do("POST", "/auth/login", map[string]any{"username": "kim", "password": "a long password"}).want(t, 200)
	kim.csrf = in.body["csrf"].(string)
	given("the sign-in", in.body["user"])
	prefs := map[string]any{"display_name": "Kim", "locale": "ko", "theme": ""}
	given("a change of their own that comes too late", kim.do("PUT", "/auth/prefs", prefs, "If-Match", `"99"`).want(t, 409, "version_conflict").body["current"])
	given("a change of their own", kim.do("PUT", "/auth/prefs", prefs, "If-Match", kim.do("GET", "/auth/me", nil).want(t, 200).header.Get("ETag")).body)
}

// Somebody is put into teams with the account. Whoever has the form of such a team open meanwhile is told, and does not
// put back the people that it had.
func TestUsersArePutIntoTeams(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	id := func(r reply) int64 { return int64(r.want(t, 201).body["id"].(float64)) }
	blue, red := id(a.do("POST", "/teams", map[string]any{"name": "Blue"})), id(a.do("POST", "/teams", map[string]any{"name": "Red"}))
	new := map[string]any{"username": "kim", "password": "a long password", "role": "operator", "everywhere": false, "team_ids": []int64{blue, blue}}
	u := a.do("POST", "/users", new).want(t, 201)
	at := fmt.Sprintf("/users/%v", u.body["id"])
	in := func(what string, want ...string) {
		t.Helper()
		var got []string
		teams, _ := a.do("GET", at, nil).want(t, 200).body["teams"].([]any)
		for _, x := range teams {
			got = append(got, x.(map[string]any)["name"].(string))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", what, got, want)
		}
	}
	in("a new one", "Blue")
	team := fmt.Sprintf("/teams/%d", blue)
	was := a.do("GET", team, nil).want(t, 200)
	change := func(more map[string]any) reply {
		t.Helper()
		body := map[string]any{"display_name": "Kim", "role": "operator", "disabled": false}
		for k, v := range more {
			body[k] = v
		}
		return a.do("PUT", at, body, "If-Match", a.do("GET", at, nil).want(t, 200).header.Get("ETag"))
	}
	// A program that knows of no teams sends none, and takes nobody out.
	change(nil).want(t, 200)
	in("left out", "Blue")
	if now := a.do("GET", team, nil).want(t, 200); now.header.Get("ETag") != was.header.Get("ETag") {
		t.Errorf("the team is another one, though nobody came or went")
	}
	change(map[string]any{"team_ids": []int64{red}}).want(t, 200)
	in("another", "Red")
	a.do("PUT", team, map[string]any{"name": "Blue", "members": []any{u.body["id"]}}, "If-Match", was.header.Get("ETag")).want(t, 409, "version_conflict")
	if r := change(map[string]any{"team_ids": []int64{blue, 99}}).want(t, 422); !strings.Contains(string(r.raw), "team_ids[1]") {
		t.Errorf("%s", r.raw)
	}
	in("one that there is not", "Red")
	change(map[string]any{"team_ids": []int64{}}).want(t, 200)
	in("none")
	// Put into one on the page of the team, they are another user to a form that was open before.
	old := a.do("GET", at, nil).want(t, 200).header.Get("ETag")
	cur := a.do("GET", team, nil).want(t, 200).header.Get("ETag")
	a.do("PUT", team, map[string]any{"name": "Blue", "members": []any{u.body["id"]}}, "If-Match", cur).want(t, 200)
	a.do("PUT", at, map[string]any{"display_name": "Kim L.", "role": "operator", "disabled": false, "team_ids": []int64{}}, "If-Match", old).want(t, 409, "version_conflict")
	in("put in by the team", "Blue")
	// Who stays is the same.
	old = a.do("GET", at, nil).want(t, 200).header.Get("ETag")
	cur = a.do("GET", team, nil).want(t, 200).header.Get("ETag")
	a.do("PUT", team, map[string]any{"name": "Blue 2", "members": []any{u.body["id"]}}, "If-Match", cur).want(t, 200)
	if now := a.do("GET", at, nil).want(t, 200).header.Get("ETag"); now != old {
		t.Errorf("a team with another name makes its people newer: %s, %s", old, now)
	}
}

// Racks and devices are given to a team, one at a time or many at once, and are found by it. A device in a rack of a team
// is of that team, but for one that has its own.
func TestThingsOfTeams(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	o := e.user(a, "otto", "operator")
	a.do("POST", "/sites", map[string]any{"name": "Main"}).want(t, 201)
	a.do("POST", "/rooms", map[string]any{"site_id": 1, "name": "Hall", "width_mm": 10000, "depth_mm": 8000}).want(t, 201)
	id := func(r reply) int64 { return int64(r.want(t, 201).body["id"].(float64)) }
	research := id(a.do("POST", "/teams", map[string]any{"name": "Research", "mark": "RES"}))
	web := id(a.do("POST", "/teams", map[string]any{"name": "Web"}))
	o.do("POST", "/teams", map[string]any{"name": "Mine"}).want(t, 403)
	// Two of one name there are not.
	a.do("POST", "/teams", map[string]any{"name": "research"}).want(t, 409)
	var racks, devices []int64
	for i, name := range []string{"A01", "A02", "A03"} {
		racks = append(racks, id(o.do("POST", "/racks", map[string]any{"room_id": 1, "name": name, "x_mm": i * 600, "y_mm": 0})))
		devices = append(devices, id(o.do("POST", "/devices", map[string]any{"name": "cn0" + fmt.Sprint(i+1), "kind": "server", "rack_id": racks[i], "position_u": 1})))
	}
	devices = append(devices, id(o.do("POST", "/devices", map[string]any{"name": "loose", "kind": "server"})))

	r := o.do("POST", "/teams/assign", map[string]any{"team_id": research, "racks": racks[:2]}).want(t, 200)
	if r.body["racks"] != 2.0 || r.body["devices"] != 0.0 {
		t.Errorf("%s", r.raw)
	}
	o.do("POST", "/teams/assign", map[string]any{"team_id": web, "devices": []int64{devices[1], devices[3]}}).want(t, 200)
	// Again it is nothing new, and says so.
	if r = o.do("POST", "/teams/assign", map[string]any{"team_id": web, "devices": []int64{devices[1]}}).want(t, 200); r.body["devices"] != 0.0 {
		t.Errorf("%s", r.raw)
	}
	names := func(path string) string {
		var out []string
		for _, it := range a.do("GET", path, nil).want(t, 200).body["items"].([]any) {
			out = append(out, it.(map[string]any)["name"].(string))
		}
		if !strings.Contains(path, "sort") {
			slices.Sort(out)
		}
		return strings.Join(out, " ")
	}
	for path, want := range map[string]string{
		fmt.Sprintf("/racks?team=%d", research):   "A01 A02",
		"/racks?no_team=true":                     "A03",
		fmt.Sprintf("/devices?team=%d", research): "cn01",
		fmt.Sprintf("/devices?team=%d", web):      "cn02 loose",
		"/devices?no_team=true":                   "cn03",
		// Those of no team come last either way.
		"/devices?sort=team":  "cn01 cn02 loose cn03",
		"/devices?sort=-team": "loose cn02 cn01 cn03",
	} {
		if got := names(path); got != want {
			t.Errorf("%s: %s, want %s", path, got, want)
		}
	}
	d := a.do("GET", fmt.Sprintf("/devices/%d", devices[0]), nil).want(t, 200)
	if of := d.body["team"].(map[string]any); of["name"] != "Research" || of["inherited"] != true || d.body["team_id"] != nil {
		t.Errorf("the team of a device by its rack: %v", d.body["team"])
	}
	if hits := a.do("GET", "/search?q=resea", nil).want(t, 200).body["items"].([]any); len(hits) != 1 || hits[0].(map[string]any)["entity"] != "team" {
		t.Errorf("found: %v", hits)
	}
	// The team page counts them.
	team := a.do("GET", fmt.Sprintf("/teams/%d", web), nil).want(t, 200)
	if team.body["devices"] != 2.0 || team.body["racks"] != 0.0 || team.body["racks_in"] != 1.0 || team.body["units_used"] != 1.0 {
		t.Errorf("%s", team.raw)
	}

	// All of them or none: with one that is not there nothing changes.
	o.do("POST", "/teams/assign", map[string]any{"team_id": 0, "racks": []int64{racks[0], 999}}).want(t, 404)
	o.do("POST", "/teams/assign", map[string]any{"team_id": 77, "racks": racks}).want(t, 422)
	o.do("POST", "/teams/assign", map[string]any{"team_id": web}).want(t, 422)
	if got := names(fmt.Sprintf("/racks?team=%d", research)); got != "A01 A02" {
		t.Errorf("after one that was refused: %s", got)
	}
	// Many devices at once, as with their other fields, and the audit log has it.
	v := a.do("GET", fmt.Sprintf("/devices/%d", devices[2]), nil).want(t, 200)
	o.do("POST", "/devices/bulk", map[string]any{"items": []any{map[string]any{"id": devices[2], "version": v.body["version"]}}, "set": map[string]any{"team_id": research}}).want(t, 200)
	if got := names("/devices?no_team=true"); got != "" {
		t.Errorf("of no team: %s", got)
	}
	// Without its team everything is there, and of none.
	a.do("DELETE", fmt.Sprintf("/teams/%d", research), nil, "If-Match", a.do("GET", fmt.Sprintf("/teams/%d", research), nil).header.Get("ETag")).want(t, 204)
	if got := names("/racks?no_team=true"); got != "A01 A02 A03" {
		t.Errorf("after the team is gone: %s", got)
	}
}

// A team by which an alert channel picks is not deleted without a word of the channel: one for that team alone would tell
// nobody of anything from then on.
func TestTeamOfAChannel(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	for i, pick := range []string{"only", "except"} {
		team := a.do("POST", "/teams", map[string]any{"name": fmt.Sprintf("Research %d", i)}).want(t, 201).body["id"]
		at := fmt.Sprintf("/teams/%v", team)
		channel := map[string]any{"name": pick, "kind": "webhook", "enabled": true, "tell_ended": true, "address": "https://hooks.example.com/x", pick: map[string]any{"team_ids": []any{team}}}
		c := a.do("POST", "/alert-channels", channel).want(t, 201)
		r := a.do("DELETE", at, nil, "If-Match", `"1"`).want(t, 409, "in_use")
		if b := r.body["blockers"].([]any); len(b) != 1 || b[0].(map[string]any)["name"] != pick || b[0].(map[string]any)["entity"] != "alert_channel" {
			t.Errorf("what is in the way: %s", r.raw)
		}
		a.do("DELETE", fmt.Sprintf("/alert-channels/%v", c.body["id"]), nil, "If-Match", c.header.Get("ETag")).want(t, 204)
		a.do("DELETE", at, nil, "If-Match", `"1"`).want(t, 204)
	}
}
