package api

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/kanggu12/dcimsum/internal/sso/ssotest"
)

// racksOf are the names of the racks that somebody sees.
func racksOf(t *testing.T, c *client) string {
	t.Helper()
	names := ""
	for _, r := range c.do("GET", "/racks", nil).want(t, 200).body["items"].([]any) {
		names += r.(map[string]any)["name"].(string) + " "
	}
	return names
}

// People of a directory whose groups are given some places and teams see those, from the sign-in on and with every change
// of them, and somebody who is in a group that sees everything as well sees everything.
func TestSignInToSomePlaces(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.AllowThisHost = true
	a := e.setup()
	const people, groups = "ou=people,dc=example,dc=com", ",ou=groups,dc=example,dc=com"
	person := func(name string, in ...string) ssotest.Entry {
		for i := range in {
			in[i] = "cn=" + in[i] + groups
		}
		return ssotest.Entry{DN: "uid=" + name + "," + people, Password: name + "-pw", Attrs: map[string][]string{"uid": {name}, "entryUUID": {"id-" + name}, "memberOf": in}}
	}
	d := ssotest.NewDirectory(t, ssotest.Entry{DN: "cn=reader,dc=example,dc=com", Password: "reader-pw"},
		person("north", "north-ops"), person("team", "ml"), person("both", "north-ops", "ml"), person("all", "staff", "north-ops"), person("none", "sales"))

	site := a.do("POST", "/sites", map[string]any{"name": "S"}).want(t, 201).body["id"]
	rack := func(room, name string) (roomID, id any) {
		roomID = a.do("POST", "/rooms", map[string]any{"site_id": site, "name": room, "width_mm": 9000, "depth_mm": 9000}).want(t, 201).body["id"]
		return roomID, a.do("POST", "/racks", map[string]any{"room_id": roomID, "name": name, "x_mm": 0, "y_mm": 0}).want(t, 201).body["id"]
	}
	north, _ := rack("North", "N1")
	south, s1 := rack("South", "S1")
	body := func(places ...map[string]any) map[string]any {
		return map[string]any{"name": "Office", "kind": "ldap", "enabled": true, "servers": []string{d.Address}, "security": "none", "bind_dn": "cn=reader,dc=example,dc=com", "base_dn": people,
			"viewer_groups": []string{"staff"}, "place_groups": []map[string]any{{"name": "north-ops", "role": "operator", "places": places}}}
	}
	first := body(map[string]any{"room_id": north, "role": "operator"})
	first["secret"] = "reader-pw"
	made := a.do("POST", "/identity-providers", first).want(t, 201)
	at := fmt.Sprintf("/identity-providers/%v", made.body["id"])
	ml := a.do("POST", "/teams", map[string]any{"name": "ML", "groups": []map[string]any{{"provider_id": made.body["id"], "name": "ml"}}}).want(t, 201).body["id"]
	a.do("POST", "/teams/assign", map[string]any{"team_id": ml, "racks": []any{s1}, "devices": []any{}}).want(t, 200)

	in := func(name string) *client {
		c := e.client()
		c.csrf = c.do("POST", "/auth/login", map[string]any{"username": name, "password": name + "-pw"}).want(t, 200).body["csrf"].(string)
		return c
	}
	// The rack stays one of the team in it.
	edit := func(c *client, rack any, want int) {
		t.Helper()
		r := c.do("GET", fmt.Sprintf("/racks/%v", rack), nil)
		b := map[string]any{"room_id": south, "name": "S1", "x_mm": 0, "y_mm": 0, "description": "changed", "team_id": ml}
		if got := c.do("PUT", fmt.Sprintf("/racks/%v", rack), b, "If-Match", r.header.Get("ETag")); got.status != want {
			t.Errorf("a change of the rack: %d %s, want %d", got.status, got.raw, want)
		}
	}
	for _, tc := range []struct{ name, racks, role, everywhere string }{
		{"north", "N1 ", "operator", ""}, {"team", "S1 ", "viewer", ""}, {"both", "N1 S1 ", "operator", ""}, {"all", "N1 S1 ", "operator", "viewer"},
	} {
		// The test of the provider says beforehand what the sign-in comes to.
		found := a.do("POST", at+"/test", map[string]any{"username": tc.name}).want(t, 200).body["found"].(map[string]any)
		if found["everywhere"] != (tc.everywhere != "") {
			t.Errorf("%s in the test of the provider: %v", tc.name, found)
		}
		c := in(tc.name)
		me := c.do("GET", "/auth/me", nil).want(t, 200)
		if got := racksOf(t, c); got != tc.racks || me.body["role"] != tc.role || me.body["where"].(map[string]any)["everywhere"] != tc.everywhere {
			t.Errorf("%s sees %s as %s: %s", tc.name, got, me.body["role"], me.raw)
		}
	}
	e.client().do("POST", "/auth/login", map[string]any{"username": "none", "password": "none-pw"}).want(t, 403, "no_role")

	// Who is an operator of the group's places and of the team is one of the team's racks too; a viewer of the team is not.
	both, team, one := in("both"), in("team"), in("north")
	edit(team, s1, http.StatusForbidden)
	edit(both, s1, http.StatusOK)
	edit(one, s1, http.StatusNotFound)

	// The group is given another place to look at, whatever it may do with the racks of a team. Its people sign in again, and
	// a token of theirs has the new place at once.
	token := e.tokenOf(one, "operator")
	change := func(b map[string]any) {
		t.Helper()
		a.do("PUT", at, b, "If-Match", a.do("GET", at, nil).header.Get("ETag")).want(t, 200)
	}
	change(body(map[string]any{"room_id": south, "role": "viewer"}))
	one.do("GET", "/auth/me", nil).want(t, 401)
	if got := racksOf(t, token); got != "S1 " {
		t.Errorf("a token from before the change sees %s", got)
	}
	again := in("north")
	if got := racksOf(t, again); got != "S1 " {
		t.Errorf("the group of another place sees %s", got)
	}
	edit(again, s1, http.StatusForbidden)
	// Without the group, whoever came in by it alone is let in no more, and who is in the team too sees its racks alone.
	b := body()
	b["place_groups"] = []any{}
	change(b)
	e.client().do("POST", "/auth/login", map[string]any{"username": "north", "password": "north-pw"}).want(t, 403, "no_role")
	if got := racksOf(t, in("both")); got != "S1 " {
		t.Errorf("by the team alone: %s", got)
	}
}
