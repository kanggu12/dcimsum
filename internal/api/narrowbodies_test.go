package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
)

// othersBy are things that somebody of the hall does not see, by the field of a body that names one.
var othersBy = map[string][]string{
	"device_id": {"far away", "of blue", "far pdu", "blue in no rack", "in no rack"}, "rack_id": {"distant", "blue"}, "rack_ids": {"distant", "blue"}, "room_id": {"far", "cage"}, "site_id": {"away"}, "team_id": {"Blue"},
	"source_id": {"source far", "source cage"}, "panel_id": {"panel far", "panel cage"}, "circuit_id": {"circuit far"}, "quiet_time_id": {"quiet far away"}, "photo_id": {"photo far away", "photo of distant"},
	"cable_id": {"cage to far"}, "access_path_id": {"a path of others"}, "bmc_access_path_id": {"a path of others"}, "assignee_id": {"a stranger"},
	"issue_id": {"an issue far away", "an issue of blue"}, "work_order_id": {"work on far away", "work on of blue"}, "rma_id": {"back far", "back cage"}, "spare_id": {"spare far", "spare cage"},
	"reservations": {"units distant", "units blue"}, "racks": {"distant", "blue"}, "devices": {"far away", "of blue"}, "was": {"far pdu", "far away"},
	"device": {"far away", "of blue"}, "rack": {"distant", "blue"}, "cable": {"cage to far"},
}

// listed are the things that a request has by a plain id, in a list of them.
var listed = map[string][]string{"bulkUpdateDevices": {"far away", "of blue"}, "deleteDevices": {"far away", "of blue"}, "moveDevices": {"far away", "of blue"}, "copyRack": {"far away", "of blue"},
	"deleteRackReservations": {"units distant", "units blue"}, "extendRackReservations": {"units distant", "units blue"}, "saveLayout": {"distant", "blue"}, "ackIssues": {"an issue far away", "an issue of blue"}, "finishDisposals": {"leaving far", "leaving cage"},
	"tryLabel": {"far away", "of blue"}, "tryLabel of a cable": {"cage to far"}}

// spot is a place in the body of a request where an id stands.
type spot struct {
	// at is the field with those that it is in, as links.a.device_id.
	at, field string
	// set puts another id there, in a body that is made like this one.
	set func(root any, id int64)
}

// copied is a body made anew, with its numbers as they are read from JSON.
func copied(v any) any {
	b, _ := json.Marshal(v)
	var out any
	_ = json.Unmarshal(b, &out)
	return out
}

// spotsOf are the places in a body where an id stands or could.
func spotsOf(body any) []spot {
	var out []spot
	var walk func(v any, path []any, at string)
	reach := func(path []any) func(root any) map[string]any {
		return func(root any) map[string]any {
			for _, p := range path {
				switch p := p.(type) {
				case string:
					root = root.(map[string]any)[p]
				case int:
					root = root.([]any)[p]
				}
			}
			return root.(map[string]any)
		}
	}
	walk = func(v any, path []any, at string) {
		switch v := v.(type) {
		case map[string]any:
			for _, k := range sortedNames(v) {
				in, field, list := reach(path), k, false
				if strings.HasSuffix(k, "_ids") {
					field, list = strings.TrimSuffix(k, "s"), true
				} else if l, ok := v[k].([]any); ok && slices.Contains([]string{"ids", "racks", "devices", "reservations", "was", "device", "rack", "cable"}, k) && (len(l) == 0 || isNumber(l[0])) {
					list = true
				}
				switch {
				case list:
					out = append(out, spot{at + k, field, func(root any, id int64) {
						old, _ := in(root)[k].([]any)
						in(root)[k] = append(slices.Clone(old), id)
					}})
				case k == "id" || othersBy[k] != nil && strings.HasSuffix(k, "_id"):
					out = append(out, spot{at + k, field, func(root any, id int64) { in(root)[k] = id }})
				default:
					walk(v[k], append(slices.Clone(path), k), at+k+".")
				}
			}
		case []any:
			for i, x := range v {
				walk(x, append(slices.Clone(path), i), at)
			}
		}
	}
	walk(body, nil, "")
	return out
}

func isNumber(v any) bool { _, ok := v.(float64); return ok }

func sortedNames(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// spotsIn are the fields of a request that hold ids, by what the description of the API says of it.
func spotsIn(reg huma.Registry, s *huma.Schema, at string, in []string) []string {
	if s == nil {
		return nil
	}
	if s.Ref != "" {
		if slices.Contains(in, s.Ref) {
			return nil
		}
		return spotsIn(reg, reg.SchemaFromRef(s.Ref), at, append(slices.Clone(in), s.Ref))
	}
	var out []string
	for name, p := range s.Properties {
		if p.ReadOnly {
			continue
		}
		list := p.Items != nil && p.Items.Type == "integer"
		if p.Type == "integer" && (name == "id" || strings.HasSuffix(name, "_id")) || list {
			out = append(out, at+name)
			continue
		}
		out = append(out, spotsIn(reg, p, at+name+".", in)...)
	}
	return append(out, spotsIn(reg, s.Items, at, in)...)
}

// replacements are requests that change what somebody of the hall has, and those that make something with every field in
// them that names another thing.
func replacements(w *world, issue, order, step, found int64) []change {
	m := func(kv ...any) map[string]any {
		out := map[string]any{}
		for i := 0; i < len(kv); i += 2 {
			out[kv[i].(string)] = kv[i+1]
		}
		return out
	}
	list := func(v ...any) []any { return append([]any{}, v...) }
	at := func(path, key string) string { return fmt.Sprintf(path, w.id[key]) }
	hall, open, device, core := w.id["hall"], w.id["open"], w.id["in the hall"], w.id["core"]
	end := func(device int64, port string) map[string]any { return m("device_id", device, "port", port) }
	quiet, this := at("/quiet-times/%d", "quiet in the hall"), fmt.Sprintf("/work-orders/%d", order)
	one := fmt.Sprintf("%s/steps/%d", this, step)
	install := m("kind", "install", "device", m("name", "sn", "kind", "server", "rack_id", open, "position_u", 26, "team_id", nil, "access_path_id", nil, "bmc_access_path_id", nil))
	move, connect := m("kind", "move", "device_id", device, "rack_id", open, "position_u", 25), m("kind", "connect", "cable", m("a", end(device, "s1"), "b", end(core, "s2")))
	disconnect := m("kind", "disconnect", "cable_id", w.id["within"])
	object := m("room_id", hall, "kind", "sensor", "x_mm", 1, "y_mm", 1, "w_mm", 100, "d_mm", 100, "device_id", nil)
	paths := []any{"team_id", nil, "access_path_id", nil, "bmc_access_path_id", nil}
	server := func(name string, unit int) map[string]any {
		return m(append([]any{"name", name, "kind", "server", "rack_id", open, "position_u", unit}, paths...)...)
	}
	return []change{
		{op: "updateDevice", method: "PUT", path: at("/devices/%d", "in the hall"), body: server("n1", 1)},
		{op: "updateRack", method: "PUT", path: at("/racks/%d", "open"), body: m("name", "n2", "room_id", hall, "x_mm", 1, "y_mm", 1, "team_id", nil)},
		{op: "updateRoom", method: "PUT", path: at("/rooms/%d", "hall"), body: m("name", "n3", "site_id", w.id["near"], "width_mm", 9000, "depth_mm", 9000)},
		{op: "updateRoomObject", method: "PUT", path: at("/room-objects/%d", "object hall"), body: object},
		{op: "updateCable", method: "PUT", path: at("/cables/%d", "within"), body: m("kind", "copper", "a", end(device, "p1"), "b", end(core, "p2"))},
		{op: "updatePowerPanel", method: "PUT", path: at("/power/panels/%d", "panel hall"), body: m("name", "n4", "room_id", hall, "source_id", w.id["source hall"])},
		{op: "updatePowerCircuit", method: "PUT", path: at("/power/circuits/%d", "circuit hall"), body: m("name", "n5", "panel_id", w.id["panel hall"], "volts", 230, "amps", 16)},
		{op: "updateSpare", method: "PUT", path: at("/spares/%d", "spare hall"), body: m("name", "n6", "room_id", hall, "quantity", 1)},
		{op: "updateDisposal", method: "PUT", path: at("/disposals/%d", "leaving hall"), body: m("name", "n10", "room_id", hall, "device_id", device)},
		{op: "updateRma", method: "PUT", path: at("/rmas/%d", "back hall"), body: m("vendor", "n11", "items", list(m("device_id", device, "room_id", hall, "issue_id", issue, "spare_id", w.id["spare hall"])))},
		{op: "createRma", method: "POST", path: "/rmas", body: m("vendor", "n12", "items", list(m("device_id", device, "room_id", hall, "issue_id", issue, "spare_id", w.id["spare hall"])))},
		{op: "updateRca", method: "PUT", path: at("/rcas/%d", "why hall"), body: m("title", "n14", "things", list(m("device_id", device), m("room_id", hall)), "issues", list(m("issue_id", issue)), "actions", list(m("text", "t", "work_order_id", order, "rma_id", w.id["back hall"])))},
		{op: "stepRcaAction", method: "POST", path: at("/rcas/%d/actions/1", "why hall"), body: m("work_order_id", order, "rma_id", w.id["back hall"])},
		{op: "createRca", method: "POST", path: "/rcas", body: m("title", "n15", "things", list(m("device_id", device), m("room_id", hall)), "issues", list(m("issue_id", issue)), "actions", list(m("text", "t", "work_order_id", order, "rma_id", w.id["back hall"])))},
		{op: "createDisposal", method: "POST", path: "/disposals", body: m("name", "n13", "room_id", hall, "device_id", device)},
		{op: "updateReservation", method: "PUT", path: at("/reservations/%d", "address in the hall"), body: m("address", "10.70.1.99", "name", "n7", "device_id", device)},
		{op: "updateRackReservation", method: "PUT", path: at("/rack-reservations/%d", "units open"), body: m("name", "n8", "rack_id", open, "position_u", 39)},
		{op: "updateQuietTime", method: "PUT", path: quiet, body: m("device_id", device, "ends_at", soon(), "reason", "r")},
		{op: "updateQuietTime", method: "PUT", path: quiet, body: m("device_ids", list(device), "rack_ids", list(open), "room_ids", list(hall), "ends_at", soon(), "reason", "r")},
		{op: "updateQuietTime", method: "PUT", path: quiet, body: m("rack_id", open, "ends_at", soon(), "reason", "r")},
		{op: "updateQuietTime", method: "PUT", path: quiet, body: m("room_id", hall, "ends_at", soon(), "reason", "r")},
		{op: "updateWorkOrder", method: "PUT", path: this, body: m("title", "n9", "assignee_id", nil, "quiet_time_id", nil)},
		{op: "updateWorkStep", method: "PUT", path: one, body: move},
		{op: "updateWorkStep", method: "PUT", path: one, body: connect},
		{op: "updateWorkStep", method: "PUT", path: one, body: disconnect},
		{op: "updateWorkStep", method: "PUT", path: one, body: install},
		{op: "addWorkStep", method: "POST", path: this + "/steps", body: move},
		{op: "addWorkStep", method: "POST", path: this + "/steps", body: connect},
		{op: "addWorkStep", method: "POST", path: this + "/steps", body: disconnect},
		{op: "addWorkStep", method: "POST", path: this + "/steps", body: install},
		{op: "addWorkSteps", method: "POST", path: this + "/steps/batch", body: m("steps", list(move, connect, disconnect, install))},
		{op: "createRoomObject", method: "POST", path: "/room-objects", body: object},
		{op: "createRack", method: "POST", path: "/racks", body: m("name", "nr", "room_id", hall, "x_mm", 9000, "y_mm", 6000, "team_id", nil)},
		{op: "createRoom", method: "POST", path: "/rooms", body: m("name", "nm", "site_id", w.id["near"], "width_mm", 9000, "depth_mm", 9000)},
		{op: "createPowerPanel", method: "POST", path: "/power/panels", body: m("name", "np", "room_id", hall, "source_id", nil)},
		{op: "saveLayout", method: "POST", path: at("/rooms/%d/layout", "hall"), body: m("add_racks", list(m("name", "nl", "room_id", hall, "x_mm", 9000, "y_mm", 7000, "team_id", nil)))},
		{op: "saveLayout", method: "POST", path: at("/rooms/%d/layout", "hall"), body: m("add_objects", list(object))},
		{op: "saveLayout", method: "POST", path: at("/rooms/%d/layout", "hall"), body: m("moves", list(m("entity", "rack", "id", open, "version", 0, "x_mm", 1200, "y_mm", 5000, "rotation", 0)))},
		{op: "saveLayout", method: "POST", path: at("/rooms/%d/layout", "hall"), body: m("remove", list(m("entity", "rack", "id", w.id["red"], "version", 0)))},
		{op: "copyRack", method: "POST", path: at("/racks/%d/copy", "open"), body: m("name", "nc", "devices", list(m("id", device, "name", "nc1")))},
		{op: "createDevice", method: "POST", path: "/devices", body: server("nd", 30)},
		{op: "createDevices", method: "POST", path: "/devices/batch", body: m("reservations", list(), "items", list(server("ne", 31)))},
		{op: "moveDevices", method: "POST", path: "/devices/move", body: m("reservations", list(), "items", list(m("id", device, "version", 0, "rack_id", open, "position_u", 20)))},
		{op: "bulkUpdateDevices", method: "POST", path: "/devices/bulk", body: m("items", list(m("id", device, "version", 0)), "set", m("team_id", nil, "access_path_id", nil, "bmc_access_path_id", nil))},
		{op: "createWorkOrder", method: "POST", path: "/work-orders", body: m("title", "nw", "assignee_id", nil, "quiet_time_id", nil)},
		{op: "createQuietTime", method: "POST", path: "/quiet-times", body: m("device_ids", list(device), "rack_ids", list(open), "room_ids", list(hall), "ends_at", soon(), "reason", "r")},
		{op: "createQuietTime", method: "POST", path: "/quiet-times", body: m("device_id", device, "ends_at", soon(), "reason", "r")},
		{op: "createQuietTime", method: "POST", path: "/quiet-times", body: m("rack_id", open, "ends_at", soon(), "reason", "r")},
		{op: "createQuietTime", method: "POST", path: "/quiet-times", body: m("room_id", hall, "ends_at", soon(), "reason", "r")},
		{op: "createPrefix", method: "POST", path: "/prefixes", body: m("cidr", "192.0.2.0/25", "site_id", w.id["near"])},
		{op: "updatePrefix", method: "PUT", path: fmt.Sprintf("/prefixes/%d", w.one("SELECT id FROM prefixes WHERE cidr = '10.70.0.0/16'")), body: m("cidr", "10.70.0.0/16", "site_id", w.id["near"])},
		{op: "settleRackCheckItem", method: "POST", path: at("/rack-checks/%d/items/", "check red") + fmt.Sprint(found) + "/settle", body: m("how", "added", "device_id", device)},
		{op: "assignTeam", method: "POST", path: "/teams/assign", body: m("team_id", w.id["Red"], "racks", list(open), "devices", list(device))},
		{op: "setEnergyMeters", method: "PUT", path: "/energy/meters", body: m("room_id", hall, "devices", list(w.id["pdu"]), "was", list())},
		{op: "setEnergyMeters", method: "PUT", path: "/energy/meters", body: m("site_id", w.id["near"], "devices", list(w.id["pdu"]))},
		{op: "setReliabilityTarget", method: "PUT", path: "/reliability/targets", body: m("room_id", hall, "target", 99.5)},
		{op: "setReliabilityTarget", method: "PUT", path: "/reliability/targets", body: m("site_id", w.id["near"], "target", 99.5)},
		{op: "setReliabilityTarget", method: "PUT", path: "/reliability/targets", body: m("team_id", w.id["Red"], "target", 99.5)},
		{op: "ackIssues", method: "POST", path: "/issues/ack", body: m("ids", list(issue), "acked", true)},
		{op: "addRackCheckFound", method: "POST", path: at("/rack-checks/%d/found", "check open"), body: m("position_u", 33, "serial", "S", "photo_id", nil)},
		{op: "printLabels", method: "POST", path: "/label-printers/1/print", body: m("cable", list(w.id["within"]), "template", list("cable-flag"))},
		{op: "markRackCheck", method: "PUT", path: at("/rack-checks/%d/marks/", "check open") + fmt.Sprint(device), body: m("verdict", "different", "note", "x", "photo_id", nil)},
	}
}

// Every field of every request that names another thing is given what somebody does not see, one at a time, with all else
// their own: they are told what they are told of a thing that never was, and nothing is changed.
func TestNarrowOthersInBodies(t *testing.T) {
	w := newWorld(t)
	p := w.who(operator)["one room"]
	w.id["a stranger"] = w.make("/users", map[string]any{"username": "stranger", "password": "a long password", "role": "viewer", "everywhere": false, "places": []map[string]any{{"room_id": w.id["far"], "role": "viewer"}}})
	w.id["a path of others"] = 9001
	w.put("INSERT INTO access_paths (id, name, created_at, updated_at) VALUES (9001, ?, 1, 1)", w.word("a path of others", at{room: "far"}))
	issue := func(d string) int64 {
		return w.one("SELECT min(id) FROM issues WHERE closed_at IS NULL AND device_id = ?", w.id[d])
	}
	w.id["an issue far away"], w.id["an issue of blue"] = issue("far away"), issue("of blue")
	order := w.id["work on in the hall"]
	// What was found at a rack of the hall, in a check that is over.
	at := fmt.Sprintf("/rack-checks/%d", w.id["check red"])
	found := w.a.do("POST", at+"/found", map[string]any{"position_u": 30, "serial": "FOUND-1"}).fine(t).body["id"].(float64)
	w.a.do("POST", at+"/end", map[string]any{"rest": "leave"}).fine(t)
	all := replacements(w, issue("in the hall"), order, w.one("SELECT min(id) FROM work_steps WHERE work_order_id = ?", order), int64(found))
	// The requests of the other test are given what never was as well, and what they have besides.
	all = append(all, changes(parts{device: w.id["in the hall"], other: w.id["core"], pdu: w.id["pdu"], rack: w.id["open"], room: w.id["hall"], site: w.id["near"], cable: w.id["within"], circuit: w.id["circuit hall"],
		panel: w.id["panel hall"], source: w.sourceOf("hall"), spare: w.id["spare hall"], check: w.id["check open"], order: order, quiet: w.id["quiet in the hall"], reservation: w.id["units open"], team: w.id["Red"], issue: issue("in the hall"), person: p.id, n: "-b", leaving: w.id["leaving hall"], back: w.id["back hall"], why: w.id["why hall"]})...)

	send := func(c change, body any) reply {
		if m := body.(map[string]any); m["file"] != nil {
			m["file"] = pngOf(t, 10, 10)
		}
		w.versionsIn(c.op, body)
		tag := `"1"`
		if c.method == "PUT" {
			if _, id, ok := strings.Cut(c.path, "/steps/"); ok {
				tag = fmt.Sprintf(`"%d"`, w.one("SELECT version FROM work_steps WHERE id = ?", id))
			} else if r := p.c.do("GET", c.path, nil); r.status == 200 {
				tag = r.header.Get("ETag")
			}
		}
		return p.c.do(c.method, c.path, body, "If-Match", tag)
	}
	covered := map[string]map[string]bool{}
	before := w.rows()
	for _, c := range all {
		if covered[c.op] == nil {
			covered[c.op] = map[string]bool{}
		}
		for _, s := range spotsOf(copied(c.body)) {
			covered[c.op][s.at] = true
			if c.op == "saveLayout" && s.field == "room_id" {
				// The room is that of the path, whatever is said here.
				continue
			}
			others := othersBy[s.field]
			if s.field == "id" || s.field == "ids" {
				others = listed[c.op]
			}
			if d, ok := c.body["design"].(map[string]any); ok && d["entity"] == "cable" {
				others = listed[c.op+" of a cable"]
			}
			if len(others) == 0 {
				t.Errorf("%s: nothing is known to put for %s", c.op, s.at)
			}
			var none reply
			// Reservations that are gone by now stand in nobody's way, and what comes for them is stored.
			passed := s.field == "reservations"
			if !passed {
				never := copied(c.body)
				s.set(never, 888888)
				none = send(c, never)
			}
			for _, other := range others {
				if w.id[other] == 0 {
					t.Fatalf("there is no %q", other)
				}
				body := copied(c.body)
				s.set(body, w.id[other])
				r := send(c, body)
				what := fmt.Sprintf("%s with the %s for %s", c.op, other, s.at)
				w.look(p, what, r)
				if passed {
					continue
				}
				// Asked of many devices, as the power dialog does, these tell of those that are there; and of the faults that are
				// named those that are theirs are known then.
				asked := slices.Contains([]string{"listSignedIn", "listPowerNodes", "listPowerOutlets", "ackIssues", "tryLabel"}, c.op)
				if r.status < 300 && !asked {
					t.Errorf("%s was done: %d %s", what, r.status, r.raw)
				}
				if r.status != none.status || plainIDs(r.raw) != plainIDs(none.raw) {
					t.Errorf("%s is told from one that never was: %d %s, and %d %s", what, r.status, r.raw, none.status, none.raw)
				}
				if !asked {
					now := w.rows()
					for table := range now {
						if now[table] != before[table] {
							t.Errorf("%s has changed %s", what, table)
						}
					}
				}
			}
			before = w.rows()
		}
	}
	for _, key := range []string{"units distant", "units blue"} {
		if w.one("SELECT count(*) FROM rack_reservations WHERE id = ?", w.id[key]) != 1 {
			t.Errorf("the reservation %s is gone", key)
		}
	}

	// Which fields those are the description of the API says: one that is added to a request is tried here too.
	doc := w.e.srv.API().OpenAPI()
	for _, item := range doc.Paths {
		for _, o := range []*huma.Operation{item.Post, item.Put} {
			if o == nil || o.RequestBody == nil {
				continue
			}
			if _, ok := placed[o.OperationID]; !ok {
				continue
			}
			for _, media := range o.RequestBody.Content {
				for _, at := range spotsIn(doc.Components.Schemas, media.Schema, "", nil) {
					// The roles of devices are everyone's, a step is looked for in its own work order, where the end of a cable is
					// comes with its device, the team of what goes back is worked out, and a day of the week is none of them.
					if at == "weekdays" || at == "items.team_id" || at == "steps" || strings.HasSuffix(at, "role_id") || strings.HasSuffix(at, "step_id") || strings.HasSuffix(at, "a.rack_id") || strings.HasSuffix(at, "b.rack_id") || strings.HasSuffix(at, "a.room_id") || strings.HasSuffix(at, "b.room_id") {
						continue
					}
					if !covered[o.OperationID][at] {
						t.Errorf("%s is not tried with what is not theirs for %s: add it to replacements", o.OperationID, at)
					}
				}
			}
		}
	}
}

// versionsIn puts the version there is now where a request has 0 for it, of a body that was read from JSON.
func (w *world) versionsIn(op string, v any) {
	switch v := v.(type) {
	case map[string]any:
		if at, ok := v["version"].(float64); ok && at == 0 {
			table, id := "devices", v["id"]
			switch {
			case v["entity"] != nil:
				table = map[string]string{"rack": "racks", "room_object": "room_objects"}[v["entity"].(string)]
			case strings.HasSuffix(op, "RackReservations"):
				table = "rack_reservations"
			case strings.HasSuffix(op, "Disposals"):
				table = "disposals"
			case id == nil:
				id = v["device_id"]
			}
			var n int64
			w.e.st.Read().QueryRow("SELECT version FROM "+table+" WHERE id = ?", id).Scan(&n)
			v["version"] = max(n, 1)
		}
		for _, x := range v {
			w.versionsIn(op, x)
		}
	case []any:
		for _, x := range v {
			w.versionsIn(op, x)
		}
	}
}

var (
	anyTime   = regexp.MustCompile(`[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9:.]+(Z|[+-][0-9:]+)|\b1[0-9]{12}\b|[0-9]{4}-[0-9]{2}-[0-9]{2} [0-9]{2}:[0-9]{2}|>([0-9]{4}-[0-9]{2}-[0-9]{2}|[0-9]{2}:[0-9]{2})</text>`)
	moreParam = regexp.MustCompile(`\{[a-z]+\}`)
	// A step of a graph with nothing in it: how many there are is another a moment later.
	noReading = regexp.MustCompile(`null,?`)
	// The steps with nothing before the first that has something, and after the last.
	noneBefore, noneAfter = regexp.MustCompile(`\[(0,)+`), regexp.MustCompile(`(,0)+\]`)
	// How many hours of a month are over, in an answer and in a file: one more when the clock strikes between two of them.
	hoursOver = regexp.MustCompile(`("hours_of":|(?m:^[0-9]{4}-[0-9]{2}(?:,[^,\n]*){7},))[0-9]+`)
	// How long a device was down of a time that is not over, and for how long it was watched in it, in an answer.
	timeSoFar = regexp.MustCompile(`("(?:down_each|counted|unwatched)_s":)[0-9.]+`)
)

// answers is every answer to a person, for all that they may read, without the times in it.
func (w *world) answers(p *person, mine [2]int64) map[string]string {
	out := map[string]string{}
	for path, item := range w.e.srv.API().OpenAPI().Paths {
		o := item.Get
		if o == nil {
			continue
		}
		table, ok := placed[o.OperationID]
		// The log is of what was done, and a stream does not end.
		if !ok || o.OperationID == "events" || strings.HasPrefix(o.OperationID, "stream") || strings.HasPrefix(o.OperationID, "listAudit") || o.OperationID == "getAudit" {
			continue
		}
		ids := []int64{0}
		if strings.Contains(path, "{id}") {
			ids = nil
			for _, k := range w.things[table] {
				if w.there(p, table, k.id) {
					ids = append(ids, k.id)
				}
			}
		}
		queries := []string{""}
		if narrowQueries[o.OperationID] != nil {
			queries = nil
			for _, q := range narrowQueries[o.OperationID] {
				if !strings.Contains(q, "{port}") && !strings.Contains(q, "s}") {
					queries = append(queries, strings.NewReplacer("{device}", fmt.Sprint(mine[0]), "{device2}", fmt.Sprint(mine[1])).Replace(q))
				}
			}
			if len(queries) == 0 {
				continue
			}
		}
		for _, prm := range o.Parameters {
			if prm.In != "query" || prm.Name == "format" {
				continue
			}
			var values []string
			switch {
			case prm.Schema.Type == "boolean":
				values = []string{"true"}
			case len(prm.Schema.Enum) > 0:
				for _, v := range prm.Schema.Enum {
					values = append(values, fmt.Sprint(v))
				}
			case prm.Name == "q":
				values = []string{"zq"}
			case prm.Name == "limit" && prm.Schema.Minimum != nil && *prm.Schema.Minimum <= 1, prm.Name == "offset":
				values = []string{"1"}
			}
			for _, v := range values {
				queries = append(queries, strings.TrimPrefix(queries[0]+"&"+prm.Name+"="+url.QueryEscape(v), "&"))
			}
		}
		for _, id := range ids {
			at := strings.ReplaceAll(path, "{id}", fmt.Sprint(id))
			if moreParam.MatchString(at) {
				continue
			}
			for _, q := range queries {
				request := strings.TrimSuffix(at+"?"+q, "?")
				r := p.c.do("GET", request, nil)
				text := anyTime.ReplaceAllString(string(r.raw), "T")
				if strings.Contains(at, "graph") || strings.Contains(at, "timeline") {
					text = strings.ReplaceAll(noReading.ReplaceAllString(text, ""), ",]", "]")
					// And where in it the hours are in which there was nothing, as one may end between two answers.
					text = noneAfter.ReplaceAllString(noneBefore.ReplaceAllString(text, "["), "]")
				}
				if strings.HasPrefix(at, "/energy") {
					text = hoursOver.ReplaceAllString(text, "${1}N")
				}
				if strings.HasPrefix(at, "/reliability") {
					text = timeSoFar.ReplaceAllString(text, "${1}N")
				}
				out[request] = fmt.Sprintf("%d %s", r.status, text)
			}
		}
	}
	return out
}

// busyElsewhere is a busy day in the far room.
func (w *world) busyElsewhere() {
	w.t.Helper()
	now := model.Now()
	rack := w.make("/racks", map[string]any{"room_id": w.id["far"], "name": "far 2", "x_mm": 7000, "y_mm": 6000, "power_budget_w": 9000})
	var made []int64
	for i, kind := range []string{"server", "switch", "pdu", "storage"} {
		id := w.make("/devices", map[string]any{"name": fmt.Sprintf("far new %d", i), "kind": kind, "rack_id": rack, "position_u": 2 + 3*i, "recorded_model": "EX-2200", "recorded_manufacturer": "Example", "role_id": 1, "tags": []string{"fartag"},
			"host_ip": fmt.Sprintf("10.80.0.%d", 10+i), "warranty_ends": "2027-01-20", "weight_kg": 30, "recorded_serial": fmt.Sprintf("DUP%d", i/2)})
		made = append(made, id)
		w.put("INSERT INTO issues (device_id, code, subject, level, detail, opened_at) VALUES (?, 'bmc.psu', 'x', 'critical', 'y', ?)", id, now)
		w.put("INSERT INTO device_events (device_id, source, ref, at, seen_at, kind, level, part, message) VALUES (?, 'bmc', 'r9', ?, ?, 'memory', 'critical', 'p', 'm')", id, now-500, now-500)
		w.put("UPDATE device_now SET power_watts = 700, power_ok = 1, power_from = 'bmc', power_seen_at = ?, bmc_ok = 1, bmc_seen_at = ?, inlet_temp = 41 WHERE device_id = ?", now, now, id)
		w.put("INSERT INTO facts (device_id, key, value, source, run_id, observed_at, changed_at) SELECT ?, key, value, source, run_id, observed_at, changed_at FROM facts WHERE device_id = ? AND key = 'kernel.release'", id, w.id["far away"])
		w.put("INSERT INTO drift_items (device_id, kind, field, recorded, observed, since) VALUES (?, 'identity', 'model', 'a', 'b', ?)", id, now)
	}
	w.put("UPDATE device_now SET power_watts = 900, inlet_temp = 45 WHERE device_id = ?", w.id["far away"])
	w.make("/cables", map[string]any{"kind": "copper", "a": map[string]any{"device_id": made[0], "port": "e1"}, "b": map[string]any{"device_id": made[1], "port": "e1"}})
	w.make("/spares", map[string]any{"room_id": w.id["far"], "name": "far part", "quantity": 1, "minimum": 5})
	w.make("/prefixes", map[string]any{"cidr": "10.80.0.0/16", "name": "far net", "site_id": w.id["away"]})
	w.make("/reservations", map[string]any{"address": "10.80.0.99", "name": "far addr", "device_id": made[0]})
	w.make("/rack-reservations", map[string]any{"rack_id": rack, "name": "far units", "position_u": 40})
	w.make("/rack-checks", map[string]any{"rack_id": rack})
	w.make("/quiet-times", map[string]any{"device_id": made[0], "ends_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339), "reason": "far"})
	order := w.make("/work-orders", map[string]any{"title": "far work", "kind": "other"})
	w.a.do("POST", fmt.Sprintf("/work-orders/%d/steps", order), map[string]any{"kind": "remove", "device_id": made[3]}).want(w.t, 201)
	source := w.make("/power/sources", map[string]any{"name": "far source 2", "rated_w": 100})
	panel := w.make("/power/panels", map[string]any{"room_id": w.id["far"], "source_id": source, "name": "far panel 2", "volts": 400, "amps": 100})
	circuit := w.make("/power/circuits", map[string]any{"panel_id": panel, "name": "far circuit 2", "volts": 230, "amps": 1})
	w.a.do("PUT", fmt.Sprintf("/devices/%d/circuit", made[2]), map[string]any{"circuit_id": circuit}).fine(w.t)
	w.make("/teams", map[string]any{"name": "Green"})
	w.make("/room-objects", map[string]any{"room_id": w.id["far"], "kind": "zone", "label": "z", "x_mm": 0, "y_mm": 0, "w_mm": 600, "d_mm": 600})
	w.make("/photos", map[string]any{"device_id": made[0], "caption": "far", "file": pngOf(w.t, 30, 20)})
	w.put("INSERT INTO cluster_nodes (cluster_id, name, device_id, matched, state, since, reason) VALUES (1, 'far node', ?, 'name', 'down', 1, 'x')", made[0])
	w.put("INSERT INTO jobs (id, kind, state, created_by, actor, created_at) VALUES (9100, 'collect', 'running', 1, 'admin', 1)")
	w.put("INSERT INTO power_actions (device_id, action, state, actor, error_detail, created_at, finished_at) VALUES (?, 'on', 'failed', 'x', 'e', ?, ?)", made[0], now, now)
	w.put("INSERT INTO observed_neighbors (device_id, local_port, chassis_id, system_name, port_id, mgmt_address, source) SELECT ?, 'e7', '', d.name, 'eth9', d.host_ip, 'ssh' FROM devices d WHERE d.id = ?", made[1], w.id["in the hall"])
	w.put("INSERT INTO place_limits (room_id, limits, created_at, updated_at) VALUES (?, '{\"memory_warning_percent\": 77}', 1, 1)", w.id["far"])
	w.put("UPDATE place_hours SET watts = 99999, peak = 99999, devices = 77 WHERE kind = 'room' AND place_id = ?", w.id["far"])
	w.make("/users", map[string]any{"username": "farman", "password": "a long password", "role": "viewer", "everywhere": false, "places": []map[string]any{{"room_id": w.id["far"], "role": "viewer"}}})
	// And what stood there goes, with the work on it left.
	w.a.do("DELETE", fmt.Sprintf("/devices/%d?with_cables=true", made[3]), nil, "If-Match", w.a.do("GET", fmt.Sprintf("/devices/%d", made[3]), nil).fine(w.t).header.Get("ETag")).fine(w.t)
	if _, err := w.e.st.RecheckPower(context.Background()); err != nil {
		w.t.Fatal(err)
	}
}

// What happens in a room of which somebody has nothing makes no answer to them another: no number, no list, no order.
func TestNarrowFarChangesShowNowhere(t *testing.T) {
	w := newWorld(t)
	of := w.who(operator)
	mine := map[string][2]int64{"one room": {w.id["in the hall"], w.id["core"]}, "a team": {w.id["of blue"], w.id["blue in shared"]}}
	if _, err := w.e.st.RecheckPower(context.Background()); err != nil {
		t.Fatal(err)
	}
	first, second := map[string]map[string]string{}, map[string]map[string]string{}
	for name, ids := range mine {
		first[name] = w.answers(of[name], ids)
	}
	for name, ids := range mine {
		second[name] = w.answers(of[name], ids)
	}
	w.busyElsewhere()
	w.e.srv.ForgetGraphs()
	for name, ids := range mine {
		same := 0
		for request, now := range w.answers(of[name], ids) {
			was := second[name][request]
			if first[name][request] != was {
				// One that is not the same twice, as it says how long something took.
				continue
			}
			if now == was {
				same++
				continue
			}
			i := 0
			for i < len(now) && i < len(was) && now[i] == was[i] {
				i++
			}
			t.Errorf("%s: %s was ...%s... and is ...%s...", name, request, was[max(0, i-120):min(len(was), i+80)], now[max(0, i-20):min(len(now), i+80)])
		}
		if same < 200 {
			t.Errorf("%s: %d answers were held against each other", name, same)
		}
	}
}
