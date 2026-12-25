package api

import (
	"fmt"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/store"
)

// planOf makes a site with one room and two racks in it, A01 and A02, and a column.
func planOf(a *client) {
	a.do("POST", "/sites", map[string]any{"name": "Main"}).want(a.e.t, 201)
	a.do("POST", "/rooms", map[string]any{"site_id": 1, "name": "Hall", "width_mm": 10000, "depth_mm": 8000}).want(a.e.t, 201)
	for i, name := range []string{"A01", "A02"} {
		a.do("POST", "/racks", map[string]any{"room_id": 1, "name": name, "x_mm": i * 600, "y_mm": 0, "width_mm": 600, "depth_mm": 1200, "height_u": 42}).want(a.e.t, 201)
	}
	a.do("POST", "/room-objects", map[string]any{"room_id": 1, "kind": "column", "x_mm": 3000, "y_mm": 3000, "w_mm": 600, "d_mm": 600}).want(a.e.t, 201)
}

// namesOf is the names of the room's racks with their places, by name.
func namesOf(a *client) string {
	out := ""
	for _, r := range a.do("GET", "/racks?room_id=1", nil).want(a.e.t, 200).body["items"].([]any) {
		m := r.(map[string]any)
		out += fmt.Sprintf("%s@%v,%v ", m["name"], m["x_mm"], m["y_mm"])
	}
	return out
}

// A plan is saved as drawn: things added, changed and taken away in one request, with the ids of
// what was added and one record of it all.
func TestLayoutSavesAPlanAsDrawn(t *testing.T) {
	a := newEnv(t).setup()
	planOf(a)
	r := a.do("POST", "/rooms/1/layout", map[string]any{
		"remove": []map[string]any{{"entity": "rack", "id": 1, "version": 1}},
		"moves": []map[string]any{
			{"entity": "room_object", "id": 1, "version": 1, "x_mm": 3000, "y_mm": 3000, "rotation": 0, "w_mm": 900, "d_mm": 450, "name": "Pillar", "locked": true, "text_size": "huge"},
		},
		// The name of the rack that goes is free for one that comes.
		"add_racks": []map[string]any{
			{"room_id": 1, "name": "A01", "x_mm": 1200, "y_mm": 0, "width_mm": 600, "depth_mm": 1200, "height_u": 42},
			{"room_id": 1, "name": "A03", "x_mm": 1800, "y_mm": 0, "width_mm": 800, "depth_mm": 1200, "height_u": 48},
		},
		"add_objects": []map[string]any{{"room_id": 1, "kind": "wall", "x_mm": 0, "y_mm": 5000, "w_mm": 4000, "d_mm": 200}},
	}).want(t, 200)
	if got := namesOf(a); got != "A01@1200,0 A02@600,0 A03@1800,0 " {
		t.Errorf("racks after the save: %s", got)
	}
	if ids := r.body["added_racks"].([]any); len(ids) != 2 || ids[0] != float64(3) || ids[1] != float64(4) {
		t.Errorf("ids of the new racks: %v", ids)
	}
	if ids := r.body["added_objects"].([]any); len(ids) != 1 || ids[0] != float64(2) {
		t.Errorf("ids of the new objects: %v", ids)
	}
	if o := r.body["objects"].([]any)[0].(map[string]any); o["w_mm"] != float64(900) || o["d_mm"] != float64(450) || o["label"] != "Pillar" || o["locked"] != true || o["text_size"] != "huge" {
		t.Errorf("the object resized, named and locked: %v", o)
	}
	rec := a.do("GET", "/audit?limit=1", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)
	if rec["action"] != "room.layout" || rec["items"] != float64(5) {
		t.Errorf("the record: %v", rec)
	}
	full := a.do("GET", fmt.Sprintf("/audit/%v", rec["id"]), nil).want(t, 200).body
	if b, c := full["before"].([]any), full["after"].([]any); len(b) != 5 || len(c) != 5 || c[0] != nil || b[2] != nil {
		t.Errorf("the record's two lists do not face each other: %v, %v", b, c)
	}
}

// A row of racks takes a height, a status, a budget and tags in one save, and what a move leaves
// out stays. A rack too low for what is in it is named.
func TestLayoutChangesManyRacks(t *testing.T) {
	a := newEnv(t).setup()
	planOf(a)
	move := func(id, version int, more map[string]any) map[string]any {
		m := map[string]any{"entity": "rack", "id": id, "version": version, "x_mm": (id - 1) * 600, "y_mm": 0, "rotation": 0}
		for k, v := range more {
			m[k] = v
		}
		return m
	}
	rackNow := func(id int) map[string]any {
		return a.do("GET", fmt.Sprintf("/racks/%d", id), nil).want(t, 200).body
	}
	// An empty list is left out of the answer.
	tags := func(r map[string]any) int {
		list, _ := r["tags"].([]any)
		return len(list)
	}
	all := map[string]any{"height_u": 48, "status": "planned", "power_budget_w": 12000, "max_weight_kg": 1200.5, "tags": []string{"gpu", "row a"}, "locked": true}
	a.do("POST", "/rooms/1/layout", map[string]any{"moves": []map[string]any{move(1, 1, all), move(2, 1, all)}}).want(t, 200)
	for id := 1; id <= 2; id++ {
		if r := rackNow(id); r["height_u"] != float64(48) || r["status"] != "planned" || r["power_budget_w"] != float64(12000) || r["max_weight_kg"] != 1200.5 || tags(r) != 2 || r["locked"] != true {
			t.Errorf("rack %d after the save: %v", id, r)
		}
	}
	// Moved alone, the rest stays; a limit of 0 and an empty list take theirs away.
	a.do("POST", "/rooms/1/layout", map[string]any{"moves": []map[string]any{move(1, 2, nil), move(2, 2, map[string]any{"power_budget_w": 0, "max_weight_kg": 0, "tags": []string{}})}}).want(t, 200)
	if r := rackNow(1); r["height_u"] != float64(48) || r["power_budget_w"] != float64(12000) || r["max_weight_kg"] != 1200.5 || tags(r) != 2 || r["locked"] != true {
		t.Errorf("a rack only moved: %v", r)
	}
	if r := rackNow(2); r["power_budget_w"] != nil || r["max_weight_kg"] != nil || tags(r) != 0 || r["status"] != "planned" {
		t.Errorf("a rack without its limits and tags: %v", r)
	}
	a.do("POST", "/devices", map[string]any{"name": "node01", "kind": "server", "rack_id": 2, "position_u": 45, "height_u": 2}).want(t, 201)
	p := a.do("POST", "/rooms/1/layout", map[string]any{"moves": []map[string]any{move(1, 3, map[string]any{"height_u": 42}), move(2, 3, map[string]any{"height_u": 42})}}).want(t, 422)
	if b, _ := p.body["blockers"].([]any); p.body["code"] != "too_short" || len(b) != 1 || b[0].(map[string]any)["name"] != "A02" {
		t.Errorf("a rack too low for its devices: %v", p.body)
	}
	if r := rackNow(1); r["height_u"] != float64(48) {
		t.Errorf("a refused save changed a rack: %v", r)
	}
}

// Racks renamed in one save may pass their names round: a row numbered from its other end.
func TestLayoutSwapsNames(t *testing.T) {
	a := newEnv(t).setup()
	planOf(a)
	a.do("POST", "/rooms/1/layout", map[string]any{"moves": []map[string]any{
		{"entity": "rack", "id": 1, "version": 1, "x_mm": 0, "y_mm": 0, "rotation": 0, "name": "A02", "row_label": "A"},
		{"entity": "rack", "id": 2, "version": 1, "x_mm": 600, "y_mm": 0, "rotation": 0, "name": "A01", "row_label": "A"},
	}}).want(t, 200)
	if got := namesOf(a); got != "A01@600,0 A02@0,0 " {
		t.Errorf("names after the swap: %s", got)
	}
	// Only the names given up for the swap are freed: the record has the real ones.
	rec := a.do("GET", "/audit?limit=1", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)
	full := a.do("GET", fmt.Sprintf("/audit/%v", rec["id"]), nil).want(t, 200).body
	if b := full["before"].([]any)[0].(map[string]any); b["name"] != "A01" {
		t.Errorf("the record's name before: %v", b)
	}
}

// What cannot be saved leaves all of it as it was, and says which thing was in the way.
func TestLayoutIsAllOrNone(t *testing.T) {
	a := newEnv(t).setup()
	planOf(a)
	a.do("POST", "/devices", map[string]any{"name": "web-01", "kind": "server", "status": "active", "rack_id": 2, "position_u": 1, "height_u": 1, "face": "front", "full_depth": true}).want(t, 201)
	before := namesOf(a)
	rack := func(name string) map[string]any {
		return map[string]any{"room_id": 1, "name": name, "x_mm": 5000, "y_mm": 0, "width_mm": 600, "depth_mm": 1200, "height_u": 42}
	}
	moved := []map[string]any{{"entity": "rack", "id": 1, "version": 1, "x_mm": 1200, "y_mm": 600, "rotation": 0}}
	for name, c := range map[string]struct {
		body   map[string]any
		status int
		code   string
	}{
		"nothing to save":          {map[string]any{}, 422, "invalid"},
		"a name taken":             {map[string]any{"moves": moved, "add_racks": []any{rack("a01")}}, 409, "taken"},
		"two new of one name":      {map[string]any{"moves": moved, "add_racks": []any{rack("B01"), rack("B01")}}, 409, "taken"},
		"a rack with devices":      {map[string]any{"moves": moved, "remove": []map[string]any{{"entity": "rack", "id": 2, "version": 1}}}, 409, "in_use"},
		"removed at an old place":  {map[string]any{"moves": moved, "remove": []map[string]any{{"entity": "room_object", "id": 1, "version": 7}}}, 409, "version_conflict"},
		"one thing moved twice":    {map[string]any{"moves": append(moved, moved...)}, 422, "invalid"},
		"moved and removed":        {map[string]any{"moves": moved, "remove": []map[string]any{{"entity": "rack", "id": 1, "version": 1}}}, 422, "invalid"},
		"a rack without a name":    {map[string]any{"moves": []map[string]any{{"entity": "rack", "id": 1, "version": 1, "x_mm": 0, "y_mm": 0, "rotation": 0, "name": ""}}}, 422, "invalid"},
		"a rack 5 m wide":          {map[string]any{"moves": []map[string]any{{"entity": "rack", "id": 1, "version": 1, "x_mm": 0, "y_mm": 0, "rotation": 0, "w_mm": 5000}}}, 422, "invalid"},
		"a thing of no known kind": {map[string]any{"add_objects": []map[string]any{{"room_id": 1, "kind": "pool", "x_mm": 0, "y_mm": 0, "w_mm": 10, "d_mm": 10}}}, 422, ""},
	} {
		r := a.do("POST", "/rooms/1/layout", c.body)
		if c.code != "" {
			r.want(t, c.status, c.code)
		} else {
			r.want(t, c.status)
		}
		if got := namesOf(a); got != before {
			t.Errorf("%s: a refused save changed the plan: %s, was %s", name, got, before)
		}
		if name == "a name taken" {
			if b := r.body["blockers"].([]any)[0].(map[string]any); b["name"] != "A01" || b["id"] != float64(1) {
				t.Errorf("the rack in the way: %v", b)
			}
		}
	}
	// Nor can a thing of another room be changed or deleted through this one.
	a.do("POST", "/rooms", map[string]any{"site_id": 1, "name": "Other", "width_mm": 10000, "depth_mm": 8000}).want(t, 201)
	a.do("POST", "/rooms/2/layout", map[string]any{"remove": []map[string]any{{"entity": "rack", "id": 1, "version": 1}}}).want(t, 422, "invalid")
	a.do("POST", "/rooms/2/layout", map[string]any{"moves": moved}).want(t, 422, "invalid")
}

// What someone else changed is told as that, also when the names drawn pass through the rack they
// changed: it keeps its name then, which read as a name taken by someone else.
func TestLayoutTellsConflictsFirst(t *testing.T) {
	a := newEnv(t).setup()
	planOf(a)
	a.do("POST", "/rooms/1/layout", map[string]any{"moves": []map[string]any{{"entity": "rack", "id": 1, "version": 1, "x_mm": 0, "y_mm": 1200, "rotation": 0}}}).want(t, 200)
	rename := func(id int, name string) map[string]any {
		return map[string]any{"entity": "rack", "id": id, "version": 1, "x_mm": 600, "y_mm": 0, "rotation": 0, "name": name}
	}
	for name, body := range map[string]map[string]any{
		"names swapped":            {"moves": []any{rename(1, "A02"), rename(2, "A01")}},
		"the name of a rack to go": {"moves": []any{rename(2, "A01")}, "remove": []map[string]any{{"entity": "rack", "id": 1, "version": 1}}},
	} {
		r := a.do("POST", "/rooms/1/layout", body).want(t, 409, "version_conflict")
		cur, _ := r.body["current"].([]any)
		if len(cur) != 1 || cur[0].(map[string]any)["id"] != float64(1) {
			t.Errorf("%s: what changed meanwhile: %v", name, r.body["current"])
		}
	}
}

// A whole hall drawn at once is taken in one save, past the size other requests are held to; one
// more than that is refused as such.
func TestLayoutOfAHall(t *testing.T) {
	a := newEnv(t).setup()
	planOf(a)
	hall := func(n int) map[string]any {
		racks := make([]any, n)
		for i := range racks {
			racks[i] = map[string]any{"room_id": 1, "name": fmt.Sprintf("H%04d", i), "row_label": "H", "x_mm": i%100*600 + 100000, "y_mm": i/100*2400 + 100000, "rotation": 0, "width_mm": 600, "depth_mm": 1200, "height_u": 42, "status": "planned", "description": "Set out for the second phase, cold aisle to the north", "tags": []string{"phase-2"}}
		}
		return map[string]any{"add_racks": racks}
	}
	r := a.do("POST", "/rooms/1/layout", hall(5001)).want(t, 422, "invalid")
	if f, _ := r.body["fields"].([]any); len(f) == 0 {
		t.Errorf("a refusal of too many says nothing of the list: %v", r.body)
	}
	began := time.Now()
	a.do("POST", "/rooms/1/layout", hall(5000)).want(t, 200)
	t.Logf("5000 racks saved in %v", time.Since(began))
}

// Many racks in one save are read at once, and few one by one: the record says the same of each either way, in the order
// that they were sent in, and what somebody else changed is told all the same.
func TestLayoutOfManyRacks(t *testing.T) {
	a := newEnv(t).setup()
	planOf(a)
	n := store.FewRacks + 3
	add := []map[string]any{}
	for i := 2; i < n; i++ {
		add = append(add, map[string]any{"room_id": 1, "name": fmt.Sprintf("A%02d", i+1), "x_mm": i * 600, "y_mm": 0, "width_mm": 600, "depth_mm": 1200, "height_u": 42})
	}
	if r := a.do("POST", "/rooms/1/layout", map[string]any{"add_racks": add}).want(t, 200); len(r.body["added_racks"].([]any)) != n-2 {
		t.Fatalf("added: %v", r.body["added_racks"])
	}
	last := func() (before, after []any) {
		id := a.do("GET", "/audit?limit=1", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)["id"]
		rec := a.do("GET", fmt.Sprintf("/audit/%v", id), nil).want(t, 200).body
		return rec["before"].([]any), rec["after"].([]any)
	}
	if before, after := last(); len(after) != n-2 || before[0] != nil || after[0].(map[string]any)["name"] != "A03" {
		t.Fatalf("the record of what was added: %v %v", before, after)
	}
	a.do("POST", "/devices", map[string]any{"name": "node", "kind": "server", "rack_id": 2, "position_u": 3, "height_u": 2, "weight_kg": 20}).want(t, 201)
	move := func(id, version int, name string) map[string]any {
		return map[string]any{"entity": "rack", "id": id, "version": version, "x_mm": id * 700, "y_mm": 100, "rotation": 0, "name": name}
	}
	// The first two pass their names around.
	name := func(id int) string {
		return fmt.Sprintf("A%02d", map[int]int{1: 2, 2: 1}[id]+map[bool]int{true: id}[id > 2])
	}
	moves := []map[string]any{}
	for id := n; id > 0; id-- {
		moves = append(moves, move(id, 1, name(id)))
	}
	stale := append([]map[string]any{move(5, 7, "A05")}, moves[:n-5]...)
	stale = append(stale, moves[n-4:]...)
	r := a.do("POST", "/rooms/1/layout", map[string]any{"moves": stale}).want(t, 409, "version_conflict")
	if got := r.body["current"].([]any); len(got) != 1 || got[0].(map[string]any)["id"] != float64(5) {
		t.Fatalf("what somebody else changed: %v", got)
	}
	a.do("POST", "/rooms/1/layout", map[string]any{"moves": moves}).want(t, 200)
	before, after := last()
	if len(before) != n || len(after) != n {
		t.Fatalf("the record is of %d and %d racks", len(before), len(after))
	}
	for i, m := range moves {
		b, c := before[i].(map[string]any), after[i].(map[string]any)
		if c["name"] != m["name"] || c["x_mm"] != float64(m["x_mm"].(int)) || b["x_mm"] == c["x_mm"] || b["version"] != 1.0 || c["version"] != 2.0 {
			t.Fatalf("the record of rack %v: %v, %v", m["id"], b, c)
		}
	}
	// By itself, the one with a device has the same words in its record.
	a.do("POST", "/rooms/1/layout", map[string]any{"moves": []any{move(2, 2, "A02x")}}).want(t, 200)
	_, one := last()
	for k := range one[0].(map[string]any) {
		if _, ok := after[n-2].(map[string]any)[k]; !ok && k != "x_mm" && k != "y_mm" {
			t.Errorf("%s of a rack is in the record of one and not of many", k)
		}
	}
	if len(one) != 1 {
		t.Fatalf("one: %v", one)
	}
}
