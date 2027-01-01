package api

import (
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/dialect"
)

// change is a request that writes, or gives an order.
type change struct {
	op, method, path string
	body             map[string]any
	// code is what it is refused with, where that is not one of those of a thing that is not there or may not be changed.
	code string
}

// rows is every row of every table as text, but for what a refused request may write: that somebody was there.
func (w *world) rows() map[string]string {
	w.t.Helper()
	query := "SELECT m.name, c.name FROM sqlite_master m JOIN pragma_table_xinfo(m.name) c ON c.hidden = 0 WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite%' ORDER BY 1, 2"
	switch w.e.st.Kind() {
	case store.Postgres:
		query = "SELECT table_name, column_name FROM information_schema.columns WHERE table_schema = current_schema() AND is_generated = 'NEVER' ORDER BY 1, 2"
	case store.MySQL, store.MariaDB:
		query = "SELECT table_name, column_name FROM information_schema.columns WHERE table_schema = database() AND coalesce(generation_expression, '') = '' ORDER BY table_name, column_name"
	}
	rows, err := w.e.st.Read().Query(dialect.Own + query)
	if err != nil {
		w.t.Fatal(err)
	}
	columns := map[string][]string{}
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			w.t.Fatal(err)
		}
		columns[table] = append(columns[table], column)
	}
	rows.Close()
	out := map[string]string{}
	for table, cols := range columns {
		if slices.Contains([]string{"meta", "tokens", "sessions", "servers", "leader", "events"}, table) {
			continue
		}
		rows, err := w.e.st.Read().Query("SELECT " + strings.Join(cols, ", ") + " FROM " + table)
		if err != nil {
			w.t.Fatal(err)
		}
		var lines []string
		for rows.Next() {
			values, to := make([]any, len(cols)), make([]any, len(cols))
			for i := range values {
				to[i] = &values[i]
			}
			if err := rows.Scan(to...); err != nil {
				w.t.Fatal(err)
			}
			var b strings.Builder
			for i, v := range values {
				if text, ok := v.([]byte); ok {
					v = string(text)
				}
				fmt.Fprintf(&b, "%s=%v ", cols[i], v)
			}
			lines = append(lines, b.String())
		}
		if err := rows.Err(); err != nil {
			w.t.Fatal(err)
		}
		rows.Close()
		sort.Strings(lines)
		out[table] = strings.Join(lines, "\n")
	}
	return out
}

// ofWorld makes requests out of a device, a rack, a room and so on: in the test each is made once of what the person has
// and once of what they do not, one at a time.
type parts struct {
	device, other, pdu, rack, room, site, cable, circuit, panel, spare, check, order, quiet, reservation, team, issue, leaving, back, why int64
	// person is who a work order is given to.
	person int64
	// source is the name of a source of power that they see.
	source, n string
}

// sourceOf is the name of the source of a room.
func (w *world) sourceOf(room string) string {
	w.t.Helper()
	return w.a.do("GET", fmt.Sprintf("/power/sources/%d", w.id["source "+room]), nil).want(w.t, 200).body["name"].(string)
}

// soon is the same time all along: two requests are held against each other by their words.
var soon = sync.OnceValue(func() string { return time.Now().Add(3 * time.Hour).UTC().Format(time.RFC3339) })

// changes are requests of every operation that names a thing in its body, each a function of what it names.
func changes(q parts) []change {
	m := func(kv ...any) map[string]any {
		out := map[string]any{}
		for i := 0; i < len(kv); i += 2 {
			out[kv[i].(string)] = kv[i+1]
		}
		return out
	}
	at := func(path string, id int64) string { return strings.Replace(path, "{id}", fmt.Sprint(id), 1) }
	list := func(v ...any) []any { return v }
	rackBody := m("room_id", q.room, "name", "R"+q.n, "x_mm", 9000, "y_mm", 6000)
	end := func(device int64, port string) map[string]any { return m("device_id", device, "port", port+q.n) }
	return []change{
		{op: "createRoom", method: "POST", path: "/rooms", body: m("site_id", q.site, "name", "New"+q.n, "width_mm", 9000, "depth_mm", 9000)},
		{op: "createRoomObject", method: "POST", path: "/room-objects", body: m("room_id", q.room, "kind", "column", "x_mm", 1, "y_mm", 1, "w_mm", 100, "d_mm", 100)},
		{op: "createRack", method: "POST", path: "/racks", body: rackBody},
		{op: "saveLayout", method: "POST", path: at("/rooms/{id}/layout", q.room), body: m("moves", list(m("entity", "rack", "id", q.rack, "version", 0, "x_mm", 1200, "y_mm", 5000, "rotation", 0)))},
		{op: "createDevice", method: "POST", path: "/devices", body: m("name", "new"+q.n, "kind", "server", "rack_id", q.rack, "position_u", 30)},
		{op: "createDevice", method: "POST", path: "/devices", body: m("name", "newteam"+q.n, "kind", "server", "rack_id", q.rack, "position_u", 29, "team_id", q.team)},
		{op: "createDevices", method: "POST", path: "/devices/batch", body: m("items", list(m("name", "batch"+q.n, "kind", "server", "rack_id", q.rack, "position_u", 28)))},
		{op: "bulkUpdateDevices", method: "POST", path: "/devices/bulk", body: m("items", list(m("id", q.device, "version", 0)), "set", m("status", "active"))},
		{op: "assignTeam", method: "POST", path: "/teams/assign", body: m("team_id", q.team, "devices", list(q.device))},
		{op: "assignTeam", method: "POST", path: "/teams/assign", body: m("team_id", q.team, "racks", list(q.rack))},
		{op: "moveDevices", method: "POST", path: "/devices/move", body: m("items", list(m("id", q.device, "version", 0, "rack_id", q.rack, "position_u", 20)))},
		{op: "createCable", method: "POST", path: "/cables", body: m("a", end(q.device, "p1"), "b", end(q.other, "p2"))},
		{op: "connectPorts", method: "POST", path: "/cables/connect", body: m("links", list(m("a", end(q.device, "p3"), "b", end(q.other, "p4"))))},
		{op: "createPrefix", method: "POST", path: "/prefixes", body: m("cidr", "192.0.2.0/2"+fmt.Sprint(5+len(q.n)%3), "site_id", q.site)},
		{op: "createReservation", method: "POST", path: "/reservations", body: m("address", "203.0.113."+fmt.Sprint(q.device%200), "device_id", q.device)},
		{op: "createPowerPanel", method: "POST", path: "/power/panels", body: m("room_id", q.room, "name", "P"+q.n)},
		{op: "buildPower", method: "POST", path: "/power/build", body: m("room_id", q.room, "rack_ids", []int64{q.rack}, "sides", []any{m("source", q.source, "panel", "Q"+q.n)}, "volts", 230, "amps", 16)},
		{op: "createPowerCircuit", method: "POST", path: "/power/circuits", body: m("panel_id", q.panel, "name", "C"+q.n, "volts", 230, "amps", 16)},
		{op: "setPDUCircuit", method: "PUT", path: at("/devices/{id}/circuit", q.pdu), body: m("circuit_id", q.circuit)},
		{op: "createRackReservation", method: "POST", path: "/rack-reservations", body: m("rack_id", q.rack, "name", "U"+q.n, "position_u", 38)},
		{op: "createRackReservations", method: "POST", path: "/rack-reservations/batch", body: m("items", list(m("rack_id", q.rack, "name", "V"+q.n, "position_u", 37)))},
		{op: "extendRackReservations", method: "POST", path: "/rack-reservations/extend", body: m("items", list(m("id", q.reservation, "version", 0)), "until", "2029-01-01")},
		{op: "createPhoto", method: "POST", path: "/photos", body: m("device_id", q.device, "file", "")},
		{op: "createPhoto", method: "POST", path: "/photos", body: m("rack_id", q.rack, "file", "")},
		{op: "createSpare", method: "POST", path: "/spares", body: m("room_id", q.room, "name", "S"+q.n, "quantity", 3)},
		{op: "takeSpare", method: "POST", path: at("/spares/{id}/take", q.spare), body: m("count", 1, "device_id", q.device)},
		{op: "putSpare", method: "POST", path: at("/spares/{id}/put", q.spare), body: m("count", 1, "device_id", q.device)},
		{op: "createDisposal", method: "POST", path: "/disposals", body: m("room_id", q.room, "name", "D"+q.n)},
		{op: "createDisposal", method: "POST", path: "/disposals", body: m("device_id", q.other)},
		{op: "createDisposals", method: "POST", path: "/disposals/batch", body: m("device_ids", list(q.device))},
		{op: "finishDisposals", method: "POST", path: "/disposals/finish", body: m("items", list(m("id", q.leaving, "version", 0)), "keep_devices", true)},
		{op: "createRma", method: "POST", path: "/rmas", body: m("vendor", "V"+q.n, "take_spares", true, "items", list(m("room_id", q.room, "spare_id", q.spare)))},
		{op: "createRma", method: "POST", path: "/rmas", body: m("vendor", "W"+q.n, "items", list(m("device_id", q.device, "issue_id", q.issue), m("device_id", q.other)))},
		{op: "stepRma", method: "POST", path: at("/rmas/{id}/steps", q.back), body: m("step", "requested", "on", "2026-01-02")},
		{op: "addRmaNote", method: "POST", path: at("/rmas/{id}/notes", q.back), body: m("text", "said"+q.n)},
		{op: "createRca", method: "POST", path: "/rcas", body: m("title", "X"+q.n, "started_at", "2026-01-02T03:04:05Z", "things", list(m("room_id", q.room)))},
		{op: "createRca", method: "POST", path: "/rcas", body: m("title", "Y"+q.n, "issues", list(m("issue_id", q.issue)), "things", list(m("device_id", q.device), m("device_id", q.other)), "actions", list(m("text", "t", "work_order_id", q.order)))},
		{op: "gatherRca", method: "POST", path: at("/rcas/{id}/gather", q.why), body: m()},
		{op: "addRcaEntry", method: "POST", path: at("/rcas/{id}/entries", q.why), body: m("at", "2026-01-02T03:04:05Z", "text", "saw"+q.n)},
		{op: "stepRcaAction", method: "POST", path: at("/rcas/{id}/actions/1", q.why), body: m("owner", "o"+q.n, "rma_id", q.back)},
		{op: "createQuietTime", method: "POST", path: "/quiet-times", body: m("device_ids", list(q.device, q.other), "ends_at", soon(), "reason", "x")},
		{op: "createQuietTime", method: "POST", path: "/quiet-times", body: m("rack_id", q.rack, "ends_at", soon(), "reason", "x")},
		{op: "createWorkOrder", method: "POST", path: "/work-orders", body: m("title", "W"+q.n, "assignee_id", q.person)},
		{op: "createWorkOrder", method: "POST", path: "/work-orders", body: m("title", "W2"+q.n, "quiet_time_id", q.quiet)},
		{op: "addWorkStep", method: "POST", path: at("/work-orders/{id}/steps", q.order), body: m("kind", "move", "device_id", q.device, "rack_id", q.rack, "position_u", 25)},
		{op: "addWorkSteps", method: "POST", path: at("/work-orders/{id}/steps/batch", q.order), body: m("steps", list(m("kind", "install", "device", m("name", "later"+q.n, "kind", "server", "rack_id", q.rack, "position_u", 24))))},
		{op: "addWorkSteps", method: "POST", path: at("/work-orders/{id}/steps/batch", q.order), body: m("steps", list(m("kind", "connect", "cable", m("a", end(q.device, "p5"), "b", end(q.other, "p6")))))},
		{op: "addWorkStep", method: "POST", path: at("/work-orders/{id}/steps", q.order), body: m("kind", "disconnect", "cable_id", q.cable)},
		{op: "ackIssues", method: "POST", path: "/issues/ack", body: m("ids", list(q.issue), "acked", true)},
		{op: "setLimits", method: "PUT", path: at("/limits/rooms/{id}", q.room), body: m("limits", m("memory_warning_percent", 91))},
		{op: "setLimits", method: "PUT", path: at("/limits/devices/{id}", q.device), body: m("limits", m("memory_warning_percent", 92))},
		{op: "setEnergyMeters", method: "PUT", path: "/energy/meters", body: m("room_id", q.room, "devices", list(q.pdu))},
		{op: "setEnergyBills", method: "PUT", path: "/energy/bills", body: m("room_id", q.room, "bills", list(m("month", "2026-01", "kwh", 100)))},
		{op: "setEnergyBills", method: "PUT", path: "/energy/bills", body: m("site_id", q.site, "bills", list(m("month", "2026-01", "kwh", 100)))},
		{op: "setReliabilityTarget", method: "PUT", path: "/reliability/targets", body: m("room_id", q.room, "target", 99.5)},
		{op: "setReliabilityTarget", method: "PUT", path: "/reliability/targets", body: m("site_id", q.site, "target", 99.5)},
		{op: "setReliabilityTarget", method: "PUT", path: "/reliability/targets", body: m("team_id", q.team, "target", 99.5)},
		{op: "collect", method: "POST", path: "/collect", body: m("device_ids", list(q.device))},
		{op: "orderPower", method: "POST", path: "/power", body: m("device_ids", list(q.device), "action", "on")},
		{op: "putBackNodes", method: "POST", path: "/power/put-back", body: m("device_ids", list(q.device))},
		{op: "listSignedIn", method: "POST", path: "/power/signed-in", body: m("device_ids", list(q.device))},
		{op: "listPowerNodes", method: "POST", path: "/power/nodes", body: m("device_ids", list(q.device))},
		{op: "listPowerOutlets", method: "POST", path: "/power/outlets", body: m("device_ids", list(q.device))},
		{op: "openConsole", method: "POST", path: at("/devices/{id}/consoles", q.device), body: m("kind", "ssh")},
		{op: "acceptDrift", method: "POST", path: "/drift/accept", body: m("items", list(m("device_id", q.device, "version", 0, "seen", m("model", "x"))))},
		{op: "startRackCheck", method: "POST", path: "/rack-checks", body: m("rack_id", q.rack)},
		{op: "markRackCheck", method: "PUT", path: at("/rack-checks/{id}/marks/", q.check) + fmt.Sprint(q.device), body: m("verdict", "as_recorded")},
		{op: "tryLabel", method: "POST", path: "/labels/try", body: m("design", m("entity", "device", "width_mm", 50, "height_mm", 25, "lines", list(m("text", "{name} {serial} {place} {team}"))), "ids", list(q.device))},
		{op: "tryLabel", method: "POST", path: "/labels/try", body: m("design", m("entity", "cable", "width_mm", 50, "height_mm", 25, "lines", list(m("text", "{here} {there}"))), "ids", list(q.cable))},
		{op: "printLabels", method: "POST", path: "/label-printers/1/print", body: m("device", list(q.device), "rack", list(q.rack), "template", list("device-network"))},
		{op: "deleteRackReservations", method: "POST", path: "/rack-reservations/delete", body: m("items", list(m("id", q.reservation, "version", 0)))},
		{op: "deleteDevices", method: "POST", path: "/devices/delete", body: m("items", list(m("id", q.device, "version", 0)), "with_cables", true)},
	}
}

// versions puts the version there is now where a request has 0 for it.
func (w *world) versions(v any) {
	switch v := v.(type) {
	case map[string]any:
		if at, ok := v["version"]; ok && at == 0 {
			id := v["id"]
			table := "devices"
			if id == nil {
				id = v["device_id"]
			}
			if v["entity"] == "rack" {
				table = "racks"
			}
			if len(v) == 2 && v["id"] != nil && w.reserved[id.(int64)] {
				table = "rack_reservations"
			}
			if w.leaving {
				table = "disposals"
			}
			var n int64
			w.e.st.Read().QueryRow("SELECT version FROM "+table+" WHERE id = ?", id).Scan(&n)
			v["version"] = max(n, 1)
		}
		for _, x := range v {
			w.versions(x)
		}
	case []any:
		for _, x := range v {
			w.versions(x)
		}
	}
}

// send is a request of a change, with a version where one is asked for.
func (w *world) send(p *person, c change) reply {
	w.t.Helper()
	if _, ok := c.body["file"]; ok {
		c.body["file"] = pngOf(w.t, 10, 10)
	}
	w.reserved = map[int64]bool{}
	if strings.HasPrefix(c.path, "/rack-reservations") {
		for _, k := range w.things["rack_reservations"] {
			w.reserved[k.id] = true
		}
	}
	w.leaving = strings.HasPrefix(c.path, "/disposals")
	w.versions(c.body)
	return p.c.do(c.method, c.path, c.body, "If-Match", `"1"`)
}

// refused checks that a request was refused for the place of what it names, told nothing, and changed nothing.
func (w *world) refused(p *person, c, never change) {
	w.t.Helper()
	if c.op == "printLabels" && (p.sees || p.name == "one who sees two rooms") {
		// Who sees a thing may have its label from the printer, as from a file: nothing of it is changed.
		return
	}
	entries := w.one("SELECT count(*) FROM audit")
	r := w.send(p, c)
	what := fmt.Sprintf("%s: %s %s %v", p.name, c.method, c.path, c.body)
	w.look(p, what, r)
	code, _ := r.body["code"].(string)
	if fields, ok := r.body["fields"].([]any); ok && len(fields) > 0 {
		code, _ = fields[0].(map[string]any)["code"].(string)
	}
	if items, ok := r.body["items"].([]any); ok && (len(items) == 0 || p.name == "one who sees two rooms" || p.sees) && slices.Contains([]string{"listSignedIn", "listPowerNodes", "listPowerOutlets", "tryLabel"}, c.op) {
		// Asked of many devices, as the power dialog does, they tell of those that are there.
		return
	}
	if c.op == "tryLabel" && c.body["design"].(map[string]any)["entity"] == "cable" && w.there(p, "cables", c.body["ids"].([]any)[0].(int64)) {
		// The end that is theirs has its label.
		return
	}
	// What they do not see is refused in the words of what never was.
	if !p.sees && p.name != "one who sees two rooms" && !(c.op == "addWorkStep" && c.body["cable_id"] != nil && w.there(p, "cables", c.body["cable_id"].(int64))) {
		if n := w.send(p, never); n.status != r.status || plainIDs(n.raw) != plainIDs(r.raw) {
			w.t.Errorf("%s: %d %s, and with one that never was %d %s", what, r.status, r.raw, n.status, n.raw)
		}
	}
	if r.status < 400 || r.status >= 500 || !slices.Contains([]string{"not_found", "other_place", "no_place_of_yours", "all_places", "forbidden", "invalid", c.code}, code) {
		w.t.Errorf("%s was answered with %d %s", what, r.status, r.raw)
	}
	if n := w.one("SELECT count(*) FROM audit"); n != entries {
		w.t.Errorf("%s left an entry in the audit log", what)
	}
}

// Somebody with the role of an operator in some places changes nothing in another: every operation that writes or gives an
// order is sent the id of each thing that they do not see whole, in its path and in its body, one at a time, with all else
// their own. Nothing in the database is another after it. With what is all their own the same requests go through.
func TestNarrowWritesChangeNothingElsewhere(t *testing.T) {
	w := newWorld(t)
	people := w.people(operator)
	before := w.rows()
	issue := func(device string) int64 {
		return w.one("SELECT min(id) FROM issues WHERE closed_at IS NULL AND device_id = ?", w.id[device])
	}
	sent := map[string]bool{}

	// Every thing that is not theirs, by its id in the path. What they see by name may be told to be so.
	for path, item := range w.e.srv.API().OpenAPI().Paths {
		for _, o := range []*huma.Operation{item.Put, item.Post, item.Delete} {
			if o == nil {
				continue
			}
			table := placed[o.OperationID]
			if _, ok := placed[o.OperationID]; !ok || table == "" || !strings.Contains(path, "{id}") {
				continue
			}
			sent[o.OperationID] = true
			for _, p := range people {
				for _, k := range w.things[table] {
					if table != "cables" && p.whole(k.at) || table == "cables" && w.bothEnds(p, k.id) {
						continue
					}
					at := pathParam.ReplaceAllString(strings.Replace(path, "{id}", fmt.Sprint(k.id), 1), "1")
					r := p.c.do(o.Method, at, map[string]any{}, "If-Match", `"1"`)
					w.look(p, o.Method+" "+at, r)
					want := http.StatusNotFound
					if w.there(p, table, k.id) {
						want = http.StatusForbidden
					}
					if need, _ := o.Metadata["role"].(string); need == viewer && want == http.StatusForbidden {
						continue
					}
					if r.status != want && !(p.name == "nothing" && r.status == http.StatusForbidden) {
						t.Errorf("%s: %s %s: %d %s, want %d", p.name, o.Method, at, r.status, r.raw, want)
					}
				}
			}
		}
	}
	for table, now := range w.rows() {
		if now != before[table] {
			t.Fatalf("%s is another after requests that were all refused", table)
		}
	}

	// What stands in the body: their own things, with one that is not.
	hall := parts{device: w.id["in the hall"], other: w.id["core"], pdu: w.id["pdu"], rack: w.id["open"], room: w.id["hall"], site: w.id["near"], cable: w.id["within"], circuit: w.id["circuit hall"],
		panel: w.id["panel hall"], source: w.sourceOf("hall"), spare: w.id["spare hall"], check: w.id["check open"], order: w.id["work on in the hall"], quiet: w.id["quiet in the hall"], reservation: w.id["units open"], team: w.id["Red"], issue: issue("in the hall"), leaving: w.id["leaving hall"], back: w.id["back hall"], why: w.id["why hall"]}
	blue := parts{device: w.id["of blue"], other: w.id["blue in shared"], pdu: w.id["pdu of blue"], rack: w.id["blue"], cable: w.id["power of blue"], check: w.id["check blue"], order: w.id["work on of blue"],
		quiet: w.id["quiet of blue"], reservation: w.id["units blue"], team: w.id["Blue"], issue: issue("of blue"), leaving: w.id["leaving cage"], back: w.id["back cage"], why: w.id["why cage"]}
	away := parts{device: w.id["far away"], other: w.id["far pdu"], pdu: w.id["far pdu"], rack: w.id["distant"], room: w.id["far"], site: w.id["away"], cable: w.id["cage to far"], circuit: w.id["circuit far"],
		panel: w.id["panel far"], source: w.sourceOf("far"), spare: w.id["spare far"], check: w.id["check distant"], order: w.id["work on far away"], quiet: w.id["quiet far away"], reservation: w.id["units distant"], issue: issue("far away"), leaving: w.id["leaving far"], back: w.id["back far"], why: w.id["why far"]}
	for i, p := range people {
		own := hall
		if p.team != "" && len(p.rooms) == 0 {
			own = blue
		}
		if len(p.rooms) == 0 && p.team == "" {
			continue
		}
		own.person, own.n, away.person = p.id, fmt.Sprintf("-%d", i), 1
		w.oneAtATime(p, own, away, sent)
		for table, now := range w.rows() {
			if now != before[table] {
				t.Fatalf("%s: %s is another after requests that were all refused", p.name, table)
			}
		}
	}

	// Somebody who sees more than they may change: a viewer of everything, and one of the cage, who are operators in the hall.
	// What is in the cage they see, and are told that they may not change it.
	cage := parts{device: w.id["of blue"], other: w.id["pdu of blue"], pdu: w.id["pdu of blue"], rack: w.id["blue"], room: w.id["cage"], site: w.id["near"], cable: w.id["power of blue"], circuit: w.id["circuit cage"],
		panel: w.id["panel cage"], source: w.sourceOf("cage"), spare: w.id["spare cage"], check: w.id["check blue"], order: w.id["work on of blue"], quiet: w.id["quiet of blue"], reservation: w.id["units blue"], issue: issue("of blue"), leaving: w.id["leaving cage"], back: w.id["back cage"], why: w.id["why cage"]}
	inHall := map[string]any{"room_id": w.id["hall"], "role": "operator"}
	looks := []*person{{name: "one who sees everything", rooms: []string{"near", "away", "hall", "cage", "far"}}, {name: "one who sees two rooms", rooms: []string{"hall", "cage"}}}
	w.sign(looks[0], "viewer", true, []map[string]any{inHall})
	w.sign(looks[1], "viewer", false, []map[string]any{inHall, {"room_id": w.id["cage"], "role": "viewer"}})
	before = w.rows()
	for i, p := range looks {
		own := hall
		own.person, own.n, cage.person = p.id, fmt.Sprintf("-l%d", i), p.id
		if i == 0 {
			// They see the words of everything.
			p.sees = true
		}
		w.oneAtATime(p, own, cage, sent)
		for table, now := range w.rows() {
			if now != before[table] {
				t.Fatalf("%s: %s is another after requests that were all refused", p.name, table)
			}
		}
		for _, path := range []string{"/devices/%d", "/racks/%d", "/rooms/%d"} {
			id := map[string]int64{"/devices/%d": cage.device, "/racks/%d": cage.rack, "/rooms/%d": cage.room}[path]
			p.c.do("GET", fmt.Sprintf(path, id), nil).want(t, 200)
			p.c.do("PUT", fmt.Sprintf(path, id), map[string]any{}, "If-Match", `"1"`).want(t, 403, "other_place")
		}
		// What takes an operator to read, too, takes one where the thing is.
		p.c.do("GET", fmt.Sprintf("/devices/%d/power", hall.device), nil).want(t, 200)
		p.c.do("GET", fmt.Sprintf("/devices/%d/serial-log", cage.device), nil).want(t, 403, "other_place")
		p.c.do("GET", "/credentials", nil).want(t, 403, "all_places")
	}

	// A name that something elsewhere has is taken, and by what is not said; so is an address.
	for _, p := range people[:1] {
		name := w.wordOf("the device far away")
		r := p.c.do("POST", "/devices", map[string]any{"name": name, "kind": "server", "rack_id": hall.rack, "position_u": 30}).want(t, 409)
		if strings.Contains(string(r.raw), fmt.Sprint(`"id":`, w.id["far away"])) || strings.Contains(string(r.raw), w.wordOf("the rack distant")) {
			t.Errorf("a name that is taken elsewhere: %s", r.raw)
		}
		r = p.c.do("POST", "/devices", map[string]any{"name": "other", "kind": "server", "rack_id": hall.rack, "position_u": 30, "host_ip": "10.70.10.7"}).want(t, 409)
		w.look(p, "an address that is taken", reply{raw: []byte(strings.ReplaceAll(string(r.raw), "10.70.10.7", ""))})
		// Nor may they take a device out of the places they have, or put one where none of them is.
		p.c.do("POST", "/devices", map[string]any{"name": "loose", "kind": "server"}).want(t, 403, "no_place_of_yours")
		out := map[string]any{"items": []any{map[string]any{"id": hall.device, "version": 0, "rack_id": nil, "position_u": nil}}}
		w.versions(out)
		p.c.do("POST", "/devices/move", out).want(t, 403, "no_place_of_yours")
	}

	// The same requests with what is their own go through: of one with a room, and of one with a team.
	for i, own := range map[int]parts{0: hall, 2: blue} {
		p := people[i]
		own.person, own.n = p.id, fmt.Sprintf("+%d", i)
		for _, c := range changes(own) {
			if w.beyond(p, c) {
				continue
			}
			r := w.send(p, c)
			w.look(p, c.path, r)
			if (r.status < 200 || r.status > 299) && !(c.op == "acceptDrift" && r.status == 409) {
				t.Errorf("%s: %s %s %v: %d %s", p.name, c.method, c.path, c.body, r.status, r.raw)
			}
		}
	}
	for id := range placed {
		o := w.operation(id)
		if o == nil {
			t.Errorf("there is no operation %s", id)
			continue
		}
		if o.Method != http.MethodGet && !sent[id] && !slices.Contains([]string{"logout", "changePassword", "updatePrefs", "beginSecondStep", "confirmSecondStep", "endSecondStep", "renewRecoveryCodes", "createCalendar", "deleteCalendar", "createToken", "createView", "addTextPicture", "closeConsole", "closeKVM"}, id) {
			t.Errorf("%s is not tried with what is not theirs: add it to changes", id)
		}
	}
}

// oneAtATime sends the requests of what is a person's own, each with one thing of what is not.
func (w *world) oneAtATime(p *person, own, away parts, sent map[string]bool) {
	w.t.Helper()
	for _, one := range []struct {
		name string
		with func(q *parts)
	}{
		{"device", func(q *parts) { q.device = away.device }}, {"other", func(q *parts) { q.other = away.device }}, {"rack", func(q *parts) { q.rack = away.rack }},
		{"room", func(q *parts) { q.room = away.room }}, {"site", func(q *parts) { q.site = away.site }}, {"cable", func(q *parts) { q.cable = away.cable }}, {"circuit", func(q *parts) { q.circuit = away.circuit }},
		{"panel", func(q *parts) { q.panel = away.panel }}, {"spare", func(q *parts) { q.spare = away.spare }}, {"leaving", func(q *parts) { q.leaving = away.leaving }}, {"back", func(q *parts) { q.back = away.back }}, {"why", func(q *parts) { q.why = away.why }}, {"check", func(q *parts) { q.check = away.check }}, {"order", func(q *parts) { q.order = away.order }},
		{"quiet", func(q *parts) {
			// A work order of theirs may be done in a window that they only see.
			if away.person != p.id {
				q.quiet = away.quiet
			}
		}}, {"reservation", func(q *parts) { q.reservation = away.reservation }}, {"pdu", func(q *parts) { q.pdu = away.pdu }},
		{"issue", func(q *parts) { q.issue = away.issue }}, {"team", func(q *parts) { q.team = w.id["Red"] }},
	} {
		q, never := own, own
		one.with(&q)
		w.neverWas(&own, &q, &never)
		mine, theirs, none := changes(own), changes(q), changes(never)
		for k := range theirs {
			sent[theirs[k].op] = true
			if fmt.Sprint(mine[k]) == fmt.Sprint(theirs[k]) || w.beyond(p, mine[k]) {
				continue
			}
			if one.name == "team" && p.named(w.things["teams"][0].at) && p.named(w.things["teams"][1].at) || one.name == "site" && (len(p.rooms) == 1 || q.site == own.site) || one.name == "person" {
				continue
			}
			if (one.name == "order" || one.name == "back") && (mine[k].op == "createRca" || mine[k].op == "stepRcaAction") && away.person == p.id {
				// What is done about it may be work, or a return, that they only see: it is named, and nothing of it is changed.
				continue
			}
			if one.name == "pdu" && mine[k].op == "setEnergyMeters" && away.person == p.id {
				// The UPS of their room may stand in one that they only see: nothing of it is changed.
				continue
			}
			w.refused(p, theirs[k], none[k])
		}
	}
}

// neverWas makes of a set that has one thing of others the same with a thing that never was.
func (w *world) neverWas(own, theirs, never *parts) {
	a, b, n := reflect.ValueOf(own).Elem(), reflect.ValueOf(theirs).Elem(), reflect.ValueOf(never).Elem()
	for i := range a.NumField() {
		if f := a.Field(i); f.Kind() == reflect.Int64 && f.Int() != b.Field(i).Int() {
			reflect.NewAt(n.Field(i).Type(), n.Field(i).Addr().UnsafePointer()).Elem().SetInt(888888)
		}
	}
}

// plainIDs is an answer without the numbers in it.
func plainIDs(raw []byte) string {
	return regexp.MustCompile(`[0-9]+`).ReplaceAllString(string(raw), "#")
}

// beyond are the changes that take more than the person has: a room is made in a whole site, and one of a team alone has
// no room.
func (w *world) beyond(p *person, c change) bool {
	switch c.op {
	case "createRoom", "createPrefix":
		return len(p.rooms) < 2
	case "createRoomObject", "createRack", "saveLayout", "createPowerPanel", "buildPower", "createPowerCircuit", "createSpare", "takeSpare", "putSpare", "setPDUCircuit", "finishDisposals", "stepRma", "addRmaNote", "gatherRca", "addRcaEntry", "stepRcaAction":
		return len(p.rooms) == 0
	}
	if (strings.HasPrefix(c.path, "/energy/") || c.op == "setReliabilityTarget") && c.body["site_id"] != nil {
		return len(p.rooms) < 2
	}
	if c.op == "setReliabilityTarget" && c.body["team_id"] != nil {
		return p.team == ""
	}
	// A part of no device is of its room.
	of := strings.HasPrefix(c.path, "/limits/rooms") || strings.HasPrefix(c.path, "/energy/") || c.op == "setReliabilityTarget" || c.op == "createDisposal" && c.body["room_id"] != nil || c.op == "createRma" && c.body["take_spares"] != nil || c.op == "createRca" && c.body["issues"] == nil
	return of && len(p.rooms) == 0
}

// bothEnds is whether a person sees both ends of a cable.
func (w *world) bothEnds(p *person, cable int64) bool {
	n := int64(0)
	for _, d := range w.things["devices"] {
		if p.whole(d.at) {
			n += w.one("SELECT count(*) FROM cable_ends WHERE cable_id = ? AND device_id = ?", cable, d.id)
		}
	}
	return n == 2
}

// wordOf is the word of a thing.
func (w *world) wordOf(what string) string {
	for _, s := range w.words {
		if s.what == what {
			return s.word
		}
	}
	w.t.Fatalf("there is no %s", what)
	return ""
}

// What is worked out after a change is worked out from everything, whoever made it: the faults, the drift, the units that
// are free. So the same changes, made by one who sees everything and by one who sees a part of it, leave the same database.
func TestNarrowWritesLeaveTheSame(t *testing.T) {
	// Those of a timeline are written out, in what was recorded.
	times := regexp.MustCompile(`[0-9]{13}|[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9:.]+Z`)
	// What is another each time: the port that the printer of the test listens on, and the name that nobody guesses of a picture.
	made := regexp.MustCompile(`127\.0\.0\.1:[0-9]+|[0-9]+x[0-9]+-[a-z0-9]{20}`)
	leaves := func(everywhere bool) map[string]string {
		w := newWorld(t)
		// In their hall there are cables to other rooms, a neighbor of the switch that is elsewhere, and circuits whose
		// source is nobody's.
		p := &person{name: "the hall", rooms: []string{"hall"}, sees: everywhere}
		places := []map[string]any{}
		if !everywhere {
			places = append(places, map[string]any{"room_id": w.id["hall"], "role": "operator"})
		}
		w.sign(p, operator, everywhere, places)
		own := parts{device: w.id["in the hall"], other: w.id["core"], pdu: w.id["pdu"], rack: w.id["open"], room: w.id["hall"], site: w.id["near"], cable: w.id["within"], circuit: w.id["circuit hall"], panel: w.id["panel hall"], source: w.sourceOf("hall"),
			spare: w.id["spare hall"], check: w.id["check open"], order: w.id["work on in the hall"], quiet: w.id["quiet in the hall"], reservation: w.id["units open"], team: w.id["Red"], person: p.id, n: "-x", leaving: w.id["leaving hall"], back: w.id["back hall"], why: w.id["why hall"],
			issue: w.one("SELECT min(id) FROM issues WHERE closed_at IS NULL AND device_id = ?", w.id["in the hall"])}
		for _, c := range changes(own) {
			if c.op == "createRoom" || c.op == "createPrefix" || c.op == "acceptDrift" || (c.op == "setEnergyBills" || c.op == "setReliabilityTarget") && c.body["room_id"] == nil {
				continue
			}
			if r := w.send(p, c); r.status > 299 {
				t.Errorf("%s %s: %d %s", c.method, c.path, r.status, r.raw)
			}
		}
		// The names, by which the devices at the other ends are held against what they see.
		for _, key := range []string{"core", "pdu"} {
			d := w.a.do("GET", fmt.Sprintf("/devices/%d", w.id[key]), nil).want(t, 200)
			body := map[string]any{"name": "renamed " + key, "kind": d.body["kind"], "rack_id": d.body["rack_id"], "position_u": d.body["position_u"], "recorded_hostname": "renamed", "team_id": d.body["team_id"]}
			p.c.do("PUT", fmt.Sprintf("/devices/%d", w.id[key]), body, "If-Match", d.header.Get("ETag")).want(t, 200)
		}
		rows := w.rows()
		for _, table := range []string{"audit", "users", "place_grants", "work_orders", "rack_reservations"} {
			delete(rows, table)
		}
		for table, text := range rows {
			rows[table] = made.ReplaceAllString(times.ReplaceAllString(text, "T"), "M")
		}
		return rows
	}
	// Readings are kept by the hour, so both are made in the same one: once more when it ended meanwhile.
	var after []map[string]string
	for hour := int64(0); hour != time.Now().Unix()/3600; {
		hour = time.Now().Unix() / 3600
		after = []map[string]string{leaves(true), leaves(false)}
	}
	for table, one := range after[0] {
		if other := after[1][table]; one != other {
			a, b := strings.Split(one, "\n"), strings.Split(other, "\n")
			for _, l := range a {
				if !slices.Contains(b, l) {
					t.Errorf("%s: only after one who sees everything: %.400s", table, l)
				}
			}
			for _, l := range b {
				if !slices.Contains(a, l) {
					t.Errorf("%s: only after one who sees a part: %.400s", table, l)
				}
			}
		}
	}
}
