package api

import (
	"context"

	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/store"
)

// watch passes on to somebody who does not see everything what changed of what they see. An event has the id of a thing,
// and that something with that id changed elsewhere is not for them to know.
type watch struct {
	s *Server
	// had are the things that were there for the person, by table. One that is deleted, or goes to a place that they do
	// not see, is told once more: a page that shows it has to take it away.
	had map[string]map[int64]bool
}

// watchedTables are the tables that the ids of events are of. An entity that is not here is told to nobody who does not
// see everything.
var watchedTables = map[string]string{
	"device": "devices", "rack": "racks", "room": "rooms", "site": "sites", "room_object": "room_objects", "room_picture": "rooms", "presence": "rooms",
	"cable": "cables", "photo": "photos", "spare": "spares", "quiet_time": "quiet_times", "work_order": "work_orders", "rack_check": "rack_checks",
	"rack_reservation": "rack_reservations", "reservation": "ip_reservations", "prefix": "prefixes", "power_source": "power_sources", "power_panel": "power_panels",
	"power_circuit": "power_circuits", "team": "teams", "cluster": "clusters", "job": "jobs", "issue": "issues",
	"gateway": "gateways", "disposal": "disposals", "rma": "rmas", "rca": "rcas",
}

// anywhere are the entities whose events say nothing of a place: what is the same for all, and lists that are asked for
// anew as a whole.
var anywhere = map[string]bool{"settings": true, "role": true, "device_model": true, "firmware_want": true, "label_template": true, "label_printer": true, "audit": true, "console": true, "ticket": true}

// newWatch looks up what is there for the person now. It is nil for one who sees everything.
func (s *Server) newWatch(ctx context.Context) (*watch, error) {
	if !store.AccessOf(ctx).Narrow() {
		return nil, nil
	}
	w := &watch{s: s, had: map[string]map[int64]bool{}}
	for _, table := range watchedTables {
		if w.had[table] != nil || table == "issues" {
			// Faults come and go by the thousand, and are told without an id.
			continue
		}
		had, err := s.store.AllIDs(ctx, s.store.Read(), table)
		if err != nil {
			return nil, err
		}
		w.had[table] = had
	}
	return w, nil
}

// passes is whether an event is for the person.
func (w *watch) passes(ctx context.Context, e events.Event) (bool, error) {
	if w == nil || e.Type != "changed" && e.Type != "job" {
		return true, nil
	}
	entity := e.Entity
	if e.Type == "job" {
		entity = "job"
	}
	if anywhere[entity] {
		return true, nil
	}
	table, ok := watchedTables[entity]
	if !ok {
		return false, nil
	}
	if e.ID == 0 {
		return true, nil
	}
	there, err := w.s.store.VisibleIDs(ctx, w.s.store.Read(), table, []int64{e.ID})
	if err != nil {
		return false, err
	}
	if w.had[table] == nil {
		return there[e.ID], nil
	}
	had := w.had[table][e.ID]
	if there[e.ID] {
		w.had[table][e.ID] = true
	} else {
		delete(w.had[table], e.ID)
	}
	return had || there[e.ID], nil
}
