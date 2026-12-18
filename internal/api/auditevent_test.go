package api

import (
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/events"
)

// heard is every event that came within a short while.
func heard(ch <-chan events.Event) []events.Event {
	var out []events.Event
	for {
		select {
		case e := <-ch:
			out = append(out, e)
		case <-time.After(200 * time.Millisecond):
			return out
		}
	}
}

// audits counts the events that say an entry was written to the audit log.
func audits(evs []events.Event) int {
	n := 0
	for _, e := range evs {
		if e.Type == "changed" && e.Entity == "audit" {
			n++
		}
	}
	return n
}

// Pages refetch the audit log when an entry is written, and only then. They refetched it on
// every change of anything, and collection, which writes no entry, changes devices many times
// a second: an open audit page fetched it four times a second.
func TestAuditEventOncePerEntry(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	ch, stop := e.srv.events.Subscribe()
	defer stop()

	a.do("POST", "/sites", map[string]any{"name": "North"}).want(t, 201)
	if n := audits(heard(ch)); n != 1 {
		t.Fatalf("a site made: %d audit events, want 1", n)
	}
	var items []map[string]any
	for _, name := range []string{"n1", "n2", "n3"} {
		d := a.do("POST", "/devices", map[string]any{"name": name, "kind": "server"}).want(t, 201)
		items = append(items, map[string]any{"id": d.body["id"], "version": d.body["version"]})
	}
	heard(ch)
	a.do("POST", "/devices/bulk", map[string]any{"items": items, "set": map[string]any{"status": "offline"}}).want(t, 200)
	evs := heard(ch)
	if n := audits(evs); n != 1 {
		t.Fatalf("a bulk edit of 3 devices: %d audit events, want 1: %+v", n, evs)
	}
	// A change that writes no entry, as collection makes, says nothing of the log.
	e.srv.events.Changed("device", 1)
	if n := audits(heard(ch)); n != 0 {
		t.Fatalf("a change without an entry: %d audit events", n)
	}
}
