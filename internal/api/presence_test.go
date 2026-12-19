package api

import (
	"fmt"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/events"
)

// Who has a plan open is told to the others there: one line a person, those who edit first, and
// gone once the page is closed or not heard of.
func TestPresence(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	op, look := e.user(a, "mina", "operator"), e.user(a, "joon", "viewer")
	a.do("POST", "/sites", map[string]any{"name": "Main"}).want(t, 201)
	for _, name := range []string{"Hall A", "Hall B"} {
		a.do("POST", "/rooms", map[string]any{"site_id": 1, "name": name, "width_mm": 10000, "depth_mm": 8000}).want(t, 201)
	}
	now := time.Now()
	e.srv.present.now = func() time.Time { return now }
	ch, stop := e.srv.events.Subscribe()
	defer stop()
	say := func(c *client, room int, tab string, editing bool) string {
		t.Helper()
		return who(c.do("PUT", fmt.Sprintf("/rooms/%d/presence", room), map[string]any{"tab": tab, "editing": editing}).want(t, 200))
	}
	if got := say(a, 1, "tab-admin", false); got != "" {
		t.Fatalf("the first one there sees %q", got)
	}
	if got := say(op, 1, "tab-mina-1", false); got != "admin" {
		t.Fatalf("the second sees %q", got)
	}
	// Two pages of one person are one line, and the one that edits counts.
	say(op, 1, "tab-mina-2", true)
	if got := say(a, 1, "tab-admin", false); got != "mina editing" {
		t.Fatalf("a person with two pages: %q", got)
	}
	// The person's own other page is told to the page that asks.
	if got := say(op, 1, "tab-mina-1", false); got != "mina editing, admin" {
		t.Fatalf("the own other page: %q", got)
	}
	// A viewer who says to edit does not.
	say(look, 2, "tab-joon", true)
	if got := who(a.do("GET", "/presence", nil).want(t, 200)); got != "mina editing, admin, joon" {
		t.Fatalf("every room: %q", got)
	}
	if got := who(a.do("GET", "/presence?room_id=2", nil).want(t, 200)); got != "joon" {
		t.Fatalf("one room: %q", got)
	}
	// The others hear of news alone, not of each time a page says the same.
	if n := len(heardOf(ch, "presence")); n != 4 {
		t.Fatalf("%d events, want one for each page that came", n)
	}
	say(op, 1, "tab-mina-1", false)
	if n := len(heardOf(ch, "presence")); n != 0 {
		t.Fatalf("%d events for a page that said the same again", n)
	}
	// Nobody else's page can be sent away.
	a.do("DELETE", "/rooms/1/presence?tab=tab-mina-2", nil).want(t, 204)
	if got := say(a, 1, "tab-admin", false); got != "mina editing" {
		t.Fatalf("after another person's page was sent away: %q", got)
	}
	op.do("DELETE", "/rooms/1/presence?tab=tab-mina-2", nil).want(t, 204)
	if got := say(a, 1, "tab-admin", false); got != "mina" {
		t.Fatalf("after the editing page closed: %q", got)
	}
	// Not heard of for a while, a page is closed; the one that went on is not.
	now = now.Add(60 * time.Second)
	say(a, 1, "tab-admin", false)
	now = now.Add(45 * time.Second)
	if got := who(look.do("GET", "/presence", nil).want(t, 200)); got != "admin" {
		t.Fatalf("after a while: %q", got)
	}
	a.do("PUT", "/rooms/9/presence", map[string]any{"tab": "tab-admin"}).want(t, 404)
	e.client().do("GET", "/presence", nil).want(t, 401)
	// A script that makes up pages does not fill the memory.
	for i := range tabsOfUser + 20 {
		say(a, 1, fmt.Sprintf("made-up-%d", i), false)
	}
	if n := len(e.srv.present.tabs); n > tabsOfUser {
		t.Fatalf("%d pages of one person are kept", n)
	}
}

// who is a list of people as words.
func who(r reply) string {
	out := ""
	for _, v := range r.body["items"].([]any) {
		p := v.(map[string]any)
		if out != "" {
			out += ", "
		}
		out += p["name"].(string)
		if p["editing"] == true {
			out += " editing"
		}
	}
	return out
}

// heardOf is what came of one kind of thing since the last look.
func heardOf(ch <-chan events.Event, entity string) []events.Event {
	var out []events.Event
	for _, e := range heard(ch) {
		if e.Entity == entity {
			out = append(out, e)
		}
	}
	return out
}
