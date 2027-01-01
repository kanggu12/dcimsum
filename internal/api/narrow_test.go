package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/labels"
	"github.com/kanggu12/dcimsum/internal/metrics"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// These tests ask every operation that somebody of some places may call for what is not theirs. Everything in their
// world has a word of its own in each of its texts, which is found nowhere else: an answer with the word of a thing that
// the person does not see is a leak, wherever in the answer it stands. An operation that is added to placed, or a
// parameter to one there is, is asked as well without a line here; one that cannot be asked fails the test until a
// request for it is written down.

// at is where a thing of the test is: the room, the team it is of, and the team that its rack is of.
type at struct {
	room string
	team string
	// shown are the teams and the rooms whose people see the name of a rack, a room or a site because something of
	// theirs is in it.
	shown []string
}

// person is somebody with places or a team.
type person struct {
	name  string
	rooms []string
	team  string
	c     *client
	id    int64
	// sees is of one who sees everything.
	sees bool
}

// whole is whether the person sees all of what is at a place, and named whether they are told its name.
func (p *person) whole(a at) bool {
	return a.room != "" && slices.Contains(p.rooms, a.room) || a.team != "" && a.team == p.team
}
func (p *person) named(a at) bool {
	return p.whole(a) || slices.ContainsFunc(a.shown, func(to string) bool { return to == p.team || slices.Contains(p.rooms, to) })
}

// said is a word that stands for one thing.
type said struct {
	word, what string
	at         at
	// name is of a thing whose name is told to those who have something in it.
	name bool
}

// kept is a thing with its id in a table.
type kept_ struct {
	id int64
	at at
	// name is as in said.
	name bool
}

type world struct {
	t      *testing.T
	e      *env
	a      *client
	words  []said
	things map[string][]kept_
	id     map[string]int64
	n      int
	// told are the leaks that were reported, each once for a request with all of its parameters.
	told map[string]bool
	// reserved are the ids of reservations, while one of their requests is made up.
	reserved map[int64]bool
	// leaving is that a request about disposals is made up.
	leaving bool
	// picture is the key of one in a text.
	picture string
}

// word makes a word for something at a place.
func (w *world) word(what string, a at) string { return w.say(what, a, false) }

func (w *world) say(what string, a at, name bool) string {
	w.n++
	word := fmt.Sprintf("zq%03dx", w.n)
	w.words = append(w.words, said{word, what, a, name})
	return word
}

func (w *world) keep(table, key string, id int64, a at, name bool) int64 {
	w.things[table] = append(w.things[table], kept_{id, a, name})
	w.id[key] = id
	return id
}

// make creates a thing through the API as an admin.
func (w *world) make(path string, body map[string]any) int64 {
	w.t.Helper()
	r := w.a.do("POST", path, body)
	if r.status != 201 && r.status != 200 {
		w.t.Fatalf("POST %s %v: %d %s", path, body, r.status, r.raw)
	}
	return int64(r.body["id"].(float64))
}

// put writes rows by hand, for what comes from devices and other systems.
func (w *world) put(query string, args ...any) {
	w.t.Helper()
	ctx := context.Background()
	if err := w.e.st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, query, args...)
		return err
	}); err != nil {
		w.t.Fatalf("%s: %v", query, err)
	}
}

// fine is that a request did what it was to do.
func (r reply) fine(t *testing.T) reply {
	t.Helper()
	if r.status < 200 || r.status > 299 {
		t.Fatalf("status %d: %s", r.status, r.raw)
	}
	return r
}

// ids are the ids that a query finds.
func (w *world) ids(query string) []int64 {
	w.t.Helper()
	rows, err := w.e.st.Read().Query(query)
	if err != nil {
		w.t.Fatal(err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			w.t.Fatal(err)
		}
		out = append(out, id)
	}
	return out
}

// one reads a number.
func (w *world) one(query string, args ...any) int64 {
	w.t.Helper()
	var n int64
	if err := w.e.st.Read().QueryRow(query, args...).Scan(&n); err != nil {
		w.t.Fatalf("%s: %v", query, err)
	}
	return n
}

// newWorld is an installation with two sites and three rooms. The hall is one room, where a rack is of the team Red.
// The cage is a room of the same site with a rack of the team Blue, in which a device of Red stands too, and one of
// nobody with a device of each. The far room is of another site.
func newWorld(t *testing.T) *world {
	t.Helper()
	e, _, a := consoleServer(t)
	a.consoles(t, operator)
	a.do("PUT", "/settings", map[string]any{"values": map[string]any{"power.role": "operator"}}, "If-Match", a.do("GET", "/settings", nil).header.Get("ETag")).want(t, 200)
	w := &world{t: t, e: e, a: a, things: map[string][]kept_{}, id: map[string]int64{}, told: map[string]bool{}}
	// The name of a team is told to whoever sees something of it.
	for i, team := range []string{"Blue", "Red"} {
		at := at{team: team, shown: [][]string{{"cage"}, {"hall", "cage"}}[i]}
		w.keep("teams", team, w.make("/teams", map[string]any{"name": w.say("the team "+team, at, true), "mark": w.say("the mark", at, true), "description": w.word("of the team", at)}), at, true)
	}
	// A field of the installation's own, which is the same for everybody, with a value on every rack and device.
	w.make("/fields", map[string]any{"key": "note_of_ours", "name": "Note of ours", "kind": "text", "targets": []string{"device", "rack"}})
	hall, cage, far := at{room: "hall"}, at{room: "cage"}, at{room: "far"}
	near, away := at{room: "near", shown: []string{"Blue", "Red", "hall", "cage"}}, at{room: "away", shown: []string{"far"}}
	site := func(key string, a at) int64 {
		return w.keep("sites", key, w.make("/sites", map[string]any{"name": w.say("the site "+key, a, true), "description": w.word("of the site "+key, a)}), a, true)
	}
	site("near", near)
	site("away", away)
	room := func(key, in string, a at, shown ...string) {
		a.shown = shown
		w.keep("rooms", key, w.make("/rooms", map[string]any{"site_id": w.id[in], "name": w.say("the room "+key, a, true), "description": w.word("of the room "+key, a), "width_mm": 12000, "depth_mm": 9000}), a, true)
		w.keep("room_objects", "object "+key, w.make("/room-objects", map[string]any{"room_id": w.id[key], "kind": "zone", "label": w.word("a zone", a), "x_mm": 0, "y_mm": 0, "w_mm": 600, "d_mm": 600}), a, false)
		w.keep("spares", "spare "+key, w.make("/spares", map[string]any{"room_id": w.id[key], "name": w.word("a spare part", a), "part_number": w.word("its number", a), "quantity": 5, "minimum": 9}), a, false)
		w.keep("disposals", "leaving "+key, w.make("/disposals", map[string]any{"room_id": w.id[key], "name": w.word("a device that leaves", a), "serial": w.word("its serial number", a), "receiver": w.word("who gets it", a),
			"disks": []map[string]any{{"serial": w.word("a disk of it", a), "certificate": w.word("a paper", a)}}}), a, false)
		w.keep("rmas", "back "+key, w.make("/rmas", map[string]any{"vendor": w.word("who a part goes back to", a), "rma_number": w.word("the number of its return", a), "note": w.word("a note of it", a),
			"items": []map[string]any{{"room_id": w.id[key], "serial": w.word("the number of the part", a), "fault": w.word("what is wrong with it", a)}}}), a, false)
		w.keep("rcas", "why "+key, w.make("/rcas", map[string]any{"title": w.word("what went wrong", a), "summary": w.word("how it went", a), "started_at": time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339), "ended_at": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339), "things": []map[string]any{{"room_id": w.id[key]}},
			"causes": []map[string]any{{"kind": "power", "text": w.word("why it went wrong", a), "whys": []string{w.word("why that was", a)}}}, "actions": []map[string]any{{"text": w.word("what is done about it", a), "owner": w.word("who does it", a), "due_on": "2026-01-02"}}}), a, false)
		net := at{room: in, shown: []string{"hall", "cage"}}
		if in == "away" {
			net.shown = []string{"far"}
		}
		w.keep("prefixes", "", w.make("/prefixes", map[string]any{"cidr": fmt.Sprintf("10.%d.0.0/16", 70+len(w.things["prefixes"])), "name": w.say("the network", net, true), "site_id": w.id[in]}), net, true)
		a.shown = nil
		w.keep("power_sources", "source "+key, w.make("/power/sources", map[string]any{"name": w.word("a source", a), "description": w.word("of the source", a), "rated_w": 40000}), a, false)
		w.keep("power_panels", "panel "+key, w.make("/power/panels", map[string]any{"room_id": w.id[key], "source_id": w.id["source "+key], "name": w.word("a panel", a), "description": w.word("of it", a), "volts": 400, "amps": 100}), a, false)
		w.keep("power_circuits", "circuit "+key, w.make("/power/circuits", map[string]any{"panel_id": w.id["panel "+key], "name": w.word("a circuit", a), "breaker": w.word("its breaker", a), "volts": 230, "amps": 32}), a, false)
		w.a.do("PUT", fmt.Sprintf("/rooms/%d/picture", w.id[key]), map[string]any{"file": pngOf(t, 20, 20), "width_mm": 12000}).fine(t)
	}
	room("hall", "near", hall)
	room("cage", "near", cage, "Blue", "Red")
	room("far", "away", far)
	// A network of no site.
	w.keep("prefixes", "nowhere", w.make("/prefixes", map[string]any{"cidr": "10.99.0.0/16", "name": w.word("a network of no site", at{})}), at{}, false)

	rack := func(key, in, team string, shown ...string) at {
		a := at{room: in, team: team, shown: shown}
		body := map[string]any{"room_id": w.id[in], "name": w.say("the rack "+key, a, true), "description": w.word("of the rack "+key, a), "row_label": "Z", "tags": []string{w.word("a tag of the rack", a)},
			"x_mm": 1000 * len(w.things["racks"]), "y_mm": 3000, "power_budget_w": 100, "max_weight_kg": 1,
			"fields": map[string]any{"note_of_ours": w.word("the note of the rack", a)}}
		if team != "" {
			body["team_id"] = w.id[team]
		}
		w.keep("racks", key, w.make("/racks", body), a, true)
		w.keep("rack_reservations", "units "+key, w.make("/rack-reservations", map[string]any{"rack_id": w.id[key], "name": w.word("what units are reserved for", a), "kept_by": w.word("whom for", a), "note": w.word("a note", a), "position_u": 40, "height_u": 1}), a, false)
		w.keep("rack_checks", "check "+key, w.make("/rack-checks", map[string]any{"rack_id": w.id[key]}), a, false)
		w.keep("photos", "photo of "+key, w.make("/photos", map[string]any{"rack_id": w.id[key], "caption": w.word("a photo of the rack", a), "file": pngOf(t, 30, 20)}), a, false)
		w.put("INSERT INTO issues (rack_id, code, subject, level, detail, opened_at) VALUES (?, 'check.overdue', ?, 'warning', ?, ?)", w.id[key], w.word("what the fault of the rack is of", a), w.word("what it says", a), model.Now())
		return a
	}
	rack("open", "hall", "")
	rack("red", "hall", "Red")
	rack("blue", "cage", "Blue", "Red")
	rack("shared", "cage", "", "Blue", "Red")
	rack("distant", "far", "")

	now := model.Now()
	device := func(key, kind, rackKey, own string, unit int) {
		a := at{team: own}
		if rackKey != "" {
			for _, r := range w.things["racks"] {
				if r.id == w.id[rackKey] {
					a.room = r.at.room
					if own == "" {
						a.team = r.at.team
					}
				}
			}
		}
		n := len(w.things["devices"]) + 1
		body := map[string]any{"kind": kind, "name": w.word("the device "+key, a), "description": w.word("of the device "+key, a), "recorded_hostname": w.word("its hostname", a), "recorded_serial": w.word("its serial", a),
			"asset_tag": w.word("its asset tag", a), "tags": []string{w.word("a tag", a)}, "support_contract": w.word("its contract", a), "recorded_model": "EX-2200", "host_ip": fmt.Sprintf("10.70.%d.7", n), "weight_kg": 20, "warranty_ends": "2027-01-15",
			"fields": map[string]any{"note_of_ours": w.word("the note of "+key, a)}}
		w.words = append(w.words, said{fmt.Sprintf("10.70.%d.7", n), "the address of " + key, a, false})
		if own != "" {
			body["team_id"] = w.id[own]
		}
		if rackKey != "" {
			body["rack_id"], body["position_u"] = w.id[rackKey], unit
		}
		id := w.keep("devices", key, w.make("/devices", body), a, false)
		back := w.keep("rmas", "back of "+key, w.make("/rmas", map[string]any{"vendor": w.word("who a part of the device goes back to", a), "return_due": "2026-01-02",
			"items": []map[string]any{{"device_id": id, "part": "disk", "serial": w.word("the number of its part", a), "evidence": w.word("what shows it", a)}}}), a, false)
		w.a.do("POST", fmt.Sprintf("/rmas/%d/notes", back), map[string]any{"text": w.word("what the vendor said", a)}).fine(t)
		host := w.word("the name it gives itself", a)
		w.e.saw(id, &store.Observation{
			Facts: map[string]any{"os.hostname": host, "os.fqdn": host + ".example.net", "system.serial": w.word("the serial it says", a), "system.product": "EX-2200", "bios.version": w.word("the version of its BIOS", a),
				"storage.disks":  []any{map[string]any{"name": w.word("a disk", a), "model": w.word("the model of its disk", a), "revision": w.word("the version of its disk", a)}},
				"kernel.release": w.word("its kernel", a), "bmc.power_state": "on", "bmc.power_watts": 300,
				"lldp.neighbors": []any{map[string]any{"local_port": "eth0", "system_name": "nobody"}}, "sessions.signed_in": []any{map[string]any{"session": "1", "user": w.word("who is signed in", a)}}},
			Missing:   map[string]string{"gpu.count": "not_installed"},
			Addresses: []model.ObservedAddress{{Interface: "eth0", Address: fmt.Sprintf("10.70.%d.7/16", n), MAC: fmt.Sprintf("02:00:00:00:00:%02x", n), Source: "ssh"}},
			Raw:       []byte(w.word("what it printed", at{})),
		})
		w.put("INSERT INTO issues (device_id, code, subject, level, detail, opened_at) VALUES (?, 'bmc.psu', ?, 'critical', ?, ?)", id, w.word("what its fault is of", a), w.word("what it says", a), now)
		w.put("INSERT INTO issues (device_id, code, subject, level, detail, opened_at, closed_at) VALUES (?, 'disk.usage', ?, 'warning', ?, ?, ?)", id, w.word("what was wrong", a), w.word("what it said", a), now-7200_000, now-60_000)
		w.put("INSERT INTO device_events (device_id, source, ref, at, seen_at, kind, level, part, message) VALUES (?, 'bmc', 'r1', ?, ?, 'memory', 'critical', ?, ?)", id, now-1000, now-1000, w.word("a part", a), w.word("what its log says", a))
		w.put("INSERT INTO fact_changes (device_id, key, old_value, new_value, run_id, at) VALUES (?, 'bios.version', '\"1\"', ?, 1, ?)", id, `"`+w.word("its new BIOS", a)+`"`, now)
		w.put("INSERT INTO power_actions (device_id, action, state, actor, error_detail, created_at, finished_at) VALUES (?, 'on', 'failed', 'x', ?, ?, ?)", id, w.word("why an order failed", a), now, now)
		w.put("INSERT INTO power_steps (device_id, at, step, target, state, detail) VALUES (?, ?, 'outlet_on', ?, 'done', '')", id, now, w.word("an outlet", a))
		w.put("INSERT INTO sample_hours (device_id, source, hour, data) SELECT ?, 'bmc', ?, data FROM sample_hours WHERE 1 = 0", id, int64(now)/3600_000)
		w.put("INSERT INTO drift_items (device_id, kind, field, recorded, observed, since) VALUES (?, 'identity', 'model', ?, ?, ?)", id, w.word("what is on record", a), w.word("what was seen", a), now)
		w.put("UPDATE device_now SET power_watts = 300, power_ok = 1, power_from = 'bmc', power_seen_at = ?, bmc_ok = 1, bmc_seen_at = ?, inlet_temp = 25 WHERE device_id = ?", now, now, id)
		fault := w.one("SELECT max(id) FROM issues WHERE device_id = ? AND closed_at IS NULL", id)
		why := w.keep("rcas", "why of "+key, w.make("/rcas", map[string]any{"title": w.word("what went wrong with the device", a), "started_at": time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339), "ended_at": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339), "issues": []map[string]any{{"issue_id": fault}}, "causes": []map[string]any{{"kind": "hardware", "text": w.word("why the device did", a)}}}), a, false)
		w.a.do("POST", fmt.Sprintf("/rcas/%d/entries", why), map[string]any{"at": time.Now().UTC().Format(time.RFC3339), "text": w.word("what somebody saw", a)}).fine(t)
		w.keep("photos", "photo "+key, w.make("/photos", map[string]any{"device_id": id, "caption": w.word("a photo", a), "file": pngOf(t, 30, 20)}), a, false)
		w.keep("ip_reservations", "address "+key, w.make("/reservations", map[string]any{"address": fmt.Sprintf("10.70.%d.8", n), "name": w.word("whose address", a), "device_id": id}), a, false)
		w.keep("quiet_times", "quiet "+key, w.make("/quiet-times", map[string]any{"device_id": id, "ends_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339), "reason": w.word("why it is quiet", a)}), a, false)
		order := w.keep("work_orders", "work on "+key, w.make("/work-orders", map[string]any{"title": w.word("a work order", a), "notes": w.word("its notes", a), "kind": "other"}), a, false)
		w.a.do("POST", fmt.Sprintf("/work-orders/%d/steps", order), map[string]any{"kind": "remove", "device_id": id, "text": w.word("a step", a)}).want(t, 201)
		w.put("INSERT INTO serial_log (device_id, at, data) VALUES (?, ?, ?)", id, now, []byte(w.word("what its port printed", a)))
		w.put("INSERT INTO place_limits (device_id, limits, created_at, updated_at) VALUES (?, '{\"memory_warning_percent\": 99}', 1, 1)", id)
	}
	device("in the hall", "server", "open", "", 1)
	device("core", "switch", "open", "", 5)
	device("pdu", "pdu", "open", "", 8)
	device("of red", "server", "red", "", 1)
	device("of blue", "server", "blue", "", 1)
	device("pdu of blue", "pdu", "blue", "", 8)
	device("red at blue", "server", "blue", "Red", 3)
	device("blue in shared", "server", "shared", "Blue", 1)
	device("red in shared", "server", "shared", "Red", 3)
	device("far away", "server", "distant", "", 1)
	device("far pdu", "pdu", "distant", "", 8)
	device("in no rack", "server", "", "", 0)
	device("blue in no rack", "server", "", "Blue", 0)

	of := func(key string) at {
		for _, d := range w.things["devices"] {
			if d.id == w.id[key] {
				return d.at
			}
		}
		t.Fatalf("no device %s", key)
		return at{}
	}
	// A gateway that something of the hall is reached through, and one of the far room: of the name they are told who see
	// that, and of the rest nobody of some places.
	for _, key := range []string{"in the hall", "far pdu"} {
		a := of(key)
		a.shown = nil
		id := w.keep("gateways", "gateway "+key, w.make("/gateways", map[string]any{"name": w.say("the gateway "+key, a, true), "description": w.word("of the gateway "+key, at{})}), a, true)
		path := w.make("/access-paths", map[string]any{"name": w.say("the path "+key, a, true), "description": w.word("of the path "+key, at{}), "gateway_id": id, "hops": []any{}})
		w.put("UPDATE gateways SET linked_at = ?, seen_at = ?, address = ?, host = ?, program = ?, networks = ? WHERE id = ?", now, now, w.word("where a gateway is", at{}), w.word("its machine", at{}), w.word("its version", at{}), `["`+w.word("where it goes", at{})+`"]`, id)
		w.put("UPDATE devices SET access_path_id = ? WHERE id = ?", path, w.id[key])
	}
	// Cables from one place to another. Their label is on the cable itself, and seen at both ends.
	cable := func(key, kind, from, fromPort, to, toPort string) {
		id := w.make("/cables", map[string]any{"kind": kind, "a": map[string]any{"device_id": w.id[from], "port": w.word("the port of "+from, of(from))}, "b": map[string]any{"device_id": w.id[to], "port": w.word("the port of "+to, of(to))}})
		w.id[key] = id
		w.things["cables"] = append(w.things["cables"], kept_{id, of(from), false})
	}
	cable("within", "copper", "in the hall", "", "core", "")
	cable("hall to cage", "copper", "core", "", "of blue", "")
	cable("cage to far", "fiber", "far away", "", "blue in shared", "")
	cable("red to far", "fiber", "red in shared", "", "far away", "")
	cable("power", "power", "pdu", "", "in the hall", "")
	cable("power of blue", "power", "pdu of blue", "", "of blue", "")
	cable("power far", "power", "far pdu", "", "far away", "")
	for _, in := range [][2]string{{"pdu", "circuit hall"}, {"pdu of blue", "circuit cage"}, {"far pdu", "circuit far"}} {
		w.a.do("PUT", fmt.Sprintf("/devices/%d/circuit", w.id[in[0]]), map[string]any{"circuit_id": w.id[in[1]]}).fine(t)
	}
	// What the switch sees at its ports, and the machines at theirs: one another, by name.
	sees := func(from, port, to string) {
		w.put("INSERT INTO observed_neighbors (device_id, local_port, chassis_id, system_name, port_id, mgmt_address, source) SELECT ?, ?, '', d.name, 'eth9', d.host_ip, 'ssh' FROM devices d WHERE d.id = ?", w.id[from], port, w.id[to])
	}
	sees("core", "Eth1/7", "of blue")
	sees("core", "Eth1/8", "far away")
	sees("of blue", "eth0", "core")
	sees("blue in shared", "eth3", "red in shared")
	w.put("INSERT INTO observed_macs (device_id, port, mac) VALUES (?, 'Eth1/9', '02:00:00:00:00:0a')", w.id["core"])
	w.put("INSERT INTO drift_items (device_id, kind, field, recorded, observed, since) SELECT ?, 'cable', 'Eth1/8', a.name, b.name, 1 FROM devices a, devices b WHERE a.id = ? AND b.id = ?", w.id["core"], w.id["of blue"], w.id["far away"])

	// What is in two places at once: a maintenance window, a work order, and a ticket.
	mixed := w.make("/quiet-times", map[string]any{"device_ids": []int64{w.id["in the hall"], w.id["far away"], w.id["of blue"]}, "ends_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339), "reason": "all of it"})
	w.id["mixed quiet"] = mixed
	move := w.keep("work_orders", "move away", w.make("/work-orders", map[string]any{"title": w.word("a move from the hall to the far room", at{}), "kind": "move"}), at{}, false)
	w.a.do("POST", fmt.Sprintf("/work-orders/%d/steps", move), map[string]any{"kind": "move", "device_id": w.id["in the hall"], "rack_id": w.id["distant"], "position_u": 20}).want(t, 201)
	// One whose steps name the far device only in the cable that they plan, and one that brought a device from there.
	join := w.keep("work_orders", "join", w.make("/work-orders", map[string]any{"title": w.word("a cable to be laid to the far room", at{})}), at{}, false)
	w.a.do("POST", fmt.Sprintf("/work-orders/%d/steps/batch", join), map[string]any{"steps": []any{map[string]any{"kind": "remove", "device_id": w.id["core"]},
		map[string]any{"kind": "connect", "cable": map[string]any{"a": map[string]any{"device_id": w.id["core"], "port": "x1"}, "b": map[string]any{"device_id": w.id["far away"], "port": "x2"}}}}}).fine(t)
	words, there := len(w.words), map[string]int{}
	for table, list := range w.things {
		there[table] = len(list)
	}
	device("brought", "server", "distant", "", 12)
	w.make("/disposals", map[string]any{"device_id": w.id["brought"]})
	until := len(w.words)
	bring := w.keep("work_orders", "bring", w.make("/work-orders", map[string]any{"title": w.word("a move from the far room to the hall", at{}), "kind": "move"}), at{}, false)
	step := w.a.do("POST", fmt.Sprintf("/work-orders/%d/steps", bring), map[string]any{"kind": "move", "device_id": w.id["brought"], "rack_id": w.id["open"], "position_u": 12}).fine(t)
	w.a.do("POST", fmt.Sprintf("/work-orders/%d/steps/%v/done", bring, step.body["id"]), map[string]any{}, "If-Match", step.header.Get("ETag")).fine(t)
	// All that is of it is in the hall now.
	for i := words; i < until; i++ {
		if w.words[i].at.room == "far" {
			w.words[i].at = hall
		}
	}
	for table, list := range w.things {
		for i := there[table]; i < len(list); i++ {
			if list[i].at.room == "far" {
				if list[i].at = hall; table == "work_orders" {
					// What was planned with it names the rack that it stood in then.
					list[i].at = at{}
				}
			}
		}
	}
	// Marks of a check at a rack of Blue: one of the device of Red in it.
	w.a.do("PUT", fmt.Sprintf("/rack-checks/%d/marks/%d", w.id["check blue"], w.id["red at blue"]), map[string]any{"verdict": "different", "serial": w.word("the serial on its label", of("red at blue")), "note": w.word("a note at the rack", of("red at blue"))}).fine(t)

	w.put("INSERT INTO alert_channels (id, name, kind, created_at, updated_at) VALUES (1, ?, 'jira', 1, 1)", w.word("a channel", at{}))
	w.put("INSERT INTO tickets (id, channel_id, kind, ref, ticket_key, url, title, state, phase, created_at) VALUES (1, 1, 'jira', 'r1', 'OPS-1', 'https://jira.example.com/browse/OPS-1', ?, 'Open', 'new', 1)", w.word("a ticket of faults in two places", at{}))
	w.put("INSERT INTO ticket_issues (ticket_id, issue_id) SELECT 1, id FROM issues WHERE closed_at IS NULL")
	w.put("INSERT INTO alert_sends (channel_id, kind, key, title, content, state, created_at) VALUES (1, 'issues', 'k', ?, '', 'sent', 1)", w.word("a message", at{}))

	// Labels with every field there is on them, a printer that takes them, and a picture of a text.
	for _, entity := range model.LabelEntities {
		fields := labels.KnownFields(entity)
		if entity != "cable" {
			fields = append(fields, "field.note_of_ours")
		}
		var lines []any
		for some := range slices.Chunk(fields, 3) {
			lines = append(lines, map[string]any{"text": "{" + strings.Join(some, "} {") + "}"})
		}
		w.make("/label-templates", map[string]any{"name": entity, "entity": entity, "width_mm": 300, "height_mm": 300, "qr": "{page}", "lines": lines})
	}
	paper, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = paper.Close() })
	go func() {
		for {
			c, err := paper.Accept()
			if err != nil {
				return
			}
			_, _ = io.Copy(io.Discard, c)
			_ = c.Close()
		}
	}()
	w.e.srv.cfg.AllowThisHost = true
	w.make("/label-printers", map[string]any{"name": "Hall", "address": paper.Addr().String()})
	_, w.picture, _ = strings.Cut(w.a.do("POST", "/pictures", map[string]any{"file": pngOf(t, 30, 20)}).want(t, 201).body["src"].(string), "/pictures/")

	// Connections and what is only for those who run dcimsum.
	w.put("INSERT INTO access_paths (name, description, created_at, updated_at) VALUES (?, ?, 1, 1)", w.word("a way through a jump host", at{}), w.word("of it", at{}))
	w.put("INSERT INTO credentials (id, name, kind, username, secret, created_at, updated_at) VALUES (1, ?, 'ssh_password', ?, ?, 1, 1)", w.word("a credential", at{}), w.word("an account", at{}), []byte("x"))
	w.put("INSERT INTO host_keys (address, port, key_type, fingerprint, public_key, first_seen_at, last_seen_at) VALUES ('10.70.10.7', 22, 'ssh-ed25519', ?, ?, 1, 1)", w.word("a host key", at{}), []byte("x"))
	w.put("INSERT INTO clusters (id, name, kind, url, description, detail, created_at, updated_at) VALUES (1, ?, 'kubernetes', ?, ?, ?, 1, 1)", w.say("a cluster", at{room: "hall", shown: []string{"Blue", "Red"}}, true), "https://"+w.word("where it is asked", at{}), w.word("of it", at{}), w.word("an error", at{}))
	w.put("INSERT INTO clusters (id, name, kind, url, created_at, updated_at) VALUES (2, ?, 'slurm', '', 1, 1)", w.word("a cluster of the far room", far))
	w.keep("clusters", "cluster", 1, at{room: "hall", shown: []string{"Blue", "Red"}}, true)
	w.keep("clusters", "far cluster", 2, far, false)
	for _, n := range []struct {
		cluster int64
		device  string
	}{{1, "in the hall"}, {1, "of blue"}, {1, "red in shared"}, {2, "far away"}} {
		w.put("INSERT INTO cluster_nodes (cluster_id, name, device_id, matched, state, since, reason) VALUES (?, ?, ?, 'name', 'down', 1, ?)", n.cluster, w.word("a node", of(n.device)), w.id[n.device], w.word("why it is down", of(n.device)))
	}
	w.put("INSERT INTO cluster_nodes (cluster_id, name, matched, state, since, reason) VALUES (1, ?, 'none', 'down', 1, '')", w.word("a node that no device was found for", at{}))
	w.put("INSERT INTO jobs (id, kind, state, created_by, actor, created_at, params, summary) VALUES (9001, 'collect', 'done', 1, 'admin', 1, ?, '{}')", `{"note":"`+w.word("a job", at{})+`"}`)
	w.put("UPDATE runs SET job_id = 9001")
	w.make("/roles", map[string]any{"name": "GPU"})
	w.make("/device-models", map[string]any{"manufacturer": "Example", "model": "EX-2200", "weight_kg": 20})
	// A version that every device should have and none has: each has an issue, and the one of a disk that nobody has here
	// is in nobody's list but of those who see everything.
	w.make("/firmware/wants", map[string]any{"part": "bios", "model": "EX-2200", "firmware": "9.9.9", "tell": true})
	w.make("/firmware/wants", map[string]any{"part": "gpu", "model": "GPU 9", "firmware": "1.1"})
	w.put("INSERT INTO saved_views (user_id, page, name, query, shared, created_at, updated_at) VALUES (1, 'devices', ?, ?, 1, 1, 1)", w.word("a view for everybody", at{}), "q="+w.word("what it looks for", at{}))
	hour := int64(now)/3600_000 - 2
	for _, r := range w.things["rooms"] {
		w.put("INSERT INTO place_hours (kind, place_id, hour, watts, peak, devices, metered) VALUES ('room', ?, ?, 1000, 1100, 2, 0)", r.id, hour)
	}
	w.put("INSERT INTO meta (key, value) VALUES ('places.rolled', ?)", fmt.Sprintf("%d %d", hour, hour))
	// What the whole facility took: a bill of each site and room, and a meter that is gone by now.
	for _, of := range []struct{ table, column string }{{"sites", "site_id"}, {"rooms", "room_id"}} {
		for _, k := range w.things[of.table] {
			w.put("INSERT INTO energy_months ("+of.column+", month, kwh, cost, note, created_at, updated_at) VALUES (?, ?, 1200, 200, ?, 1, 1)", k.id, time.Now().UTC().Format("2006-01"), w.word("the note of a bill", k.at))
			w.put("INSERT INTO energy_meters ("+of.column+", name, until_hour, created_at, updated_at) VALUES (?, ?, ?, 1, 1)", k.id, w.word("a meter", k.at), hour)
		}
	}
	// What was told of devices that are gone by now, and a target of each site, room and team.
	w.put("INSERT INTO meta (key, value) VALUES ('reliability.rolled', ?)", fmt.Sprint(now))
	gone := int64(9000)
	for _, k := range w.things["rooms"] {
		gone++
		w.things["gone"] = append(w.things["gone"], kept_{gone, k.at, false})
		w.put("INSERT INTO reliability_devices (id, name, kind, model, rack, room_id, gone_at) VALUES (?, ?, 'server', ?, ?, ?, ?)", gone, w.word("a device that is gone", k.at), w.word("the model of it", k.at), w.word("the rack it was in", k.at), k.id, now-3600_000)
		w.put("INSERT INTO reliability_spans (device_id, kind, from_at, to_at) VALUES (?, 'watched', ?, ?)", gone, now-40*3600_000, now-3600_000)
		w.put("INSERT INTO reliability_issues (id, device_id, code, opened_at, critical_at, closed_at) VALUES (?, ?, 'ssh', ?, ?, ?)", 90000+gone, gone, now-20*3600_000, now-20*3600_000, now-15*3600_000)
	}
	for _, of := range []struct{ table, column string }{{"sites", "site_id"}, {"rooms", "room_id"}, {"teams", "team_id"}} {
		for _, k := range w.things[of.table] {
			w.put("INSERT INTO reliability_targets ("+of.column+", target, created_at, updated_at) VALUES (?, 99.5, 1, 1)", k.id)
		}
	}
	// And the PDUs say what goes through them, so that they can be one.
	for _, pdu := range []string{"pdu", "pdu of blue", "far pdu"} {
		if err := w.e.st.Write(context.Background(), func(tx *sql.Tx) error {
			return w.e.st.AddSamples(context.Background(), tx, w.id[pdu], "snmp", now, metrics.From(map[string]any{"pdu.power_watts": 900.0}))
		}); err != nil {
			t.Fatal(err)
		}
		w.put("UPDATE device_now SET snmp_ok = 1, snmp_seen_at = ? WHERE device_id = ?", now, w.id[pdu])
	}
	return w
}

// people are those who ask, each with the places and the team they are given.
func (w *world) people(role string) []*person {
	w.t.Helper()
	list := []*person{
		{name: "one room", rooms: []string{"hall"}},
		{name: "one site", rooms: []string{"near", "hall", "cage"}},
		{name: "a team", team: "Blue"},
		{name: "a team and a room", team: "Blue", rooms: []string{"hall"}},
		{name: "nothing", rooms: nil},
	}
	for _, p := range list {
		places := []map[string]any{}
		for _, r := range p.rooms {
			if len(p.rooms) == 1 {
				places = append(places, map[string]any{"room_id": w.id[r], "role": role})
			}
		}
		if len(p.rooms) > 1 {
			places = append(places, map[string]any{"site_id": w.id["near"], "role": role})
		}
		w.sign(p, role, false, places)
	}
	return list
}

// sign makes the account of a person, puts them in their team, and signs them in.
func (w *world) sign(p *person, role string, everywhere bool, places []map[string]any) {
	w.t.Helper()
	w.n++
	user := fmt.Sprintf("p%d", w.n)
	r := w.a.do("POST", "/users", map[string]any{"username": user, "password": "a long password", "role": role, "everywhere": everywhere, "places": places}).want(w.t, 201)
	p.id = int64(r.body["id"].(float64))
	if p.team != "" {
		at := fmt.Sprintf("/teams/%d", w.id[p.team])
		team := w.a.do("GET", at, nil).want(w.t, 200)
		ids := []int64{p.id}
		for _, m := range team.body["members"].([]any) {
			ids = append(ids, int64(m.(map[string]any)["user_id"].(float64)))
		}
		w.a.do("PUT", at, map[string]any{"name": team.body["name"], "mark": team.body["mark"], "members": ids}, "If-Match", team.header.Get("ETag")).want(w.t, 200)
	}
	// With a token, as programs, MCP and /metrics come.
	c := w.e.client()
	in := c.do("POST", "/auth/login", map[string]any{"username": user, "password": "a long password"}).want(w.t, 200)
	c.csrf = in.body["csrf"].(string)
	p.c = w.e.client()
	w.put("INSERT INTO jobs (id, kind, state, created_by, actor, created_at) VALUES (?, 'collect', 'done', ?, 'x', 1)", 100+p.id, p.id)
	c.do("POST", "/views", map[string]any{"page": "devices", "name": "Mine", "query": "q=x"}).want(w.t, 201)
	p.c.token = c.do("POST", "/tokens", map[string]any{"name": "test", "scope": in.body["role"]}).want(w.t, 201).body["text"].(string)
}

// may is whether a person may be told a word.
func (p *person) may(s said) bool { return p.sees || p.whole(s.at) || s.name && p.named(s.at) }

// idKeys are the fields of answers that hold the id of something, with its table.
var idKeys = map[string]string{"device_id": "devices", "rack_id": "racks", "room_id": "rooms", "site_id": "sites", "team_id": "teams", "peer_id": "devices", "source_id": "power_sources", "panel_id": "power_panels",
	"circuit_id": "power_circuits", "pdu_id": "devices", "gateway_id": "gateways", "cable_id": "cables"}

// look finds what a person must not have been told in an answer.
func (w *world) look(p *person, request string, r reply) {
	w.t.Helper()
	text := string(r.raw)
	for _, s := range w.words {
		if !p.may(s) && strings.Contains(text, s.word) {
			if key := p.name + strings.Split(request, "?")[0] + s.what; w.told[key] {
				return
			} else {
				w.told[key] = true
			}
			i := strings.Index(text, s.word)
			w.t.Errorf("%s: %s tells %s (%s): ...%s...", p.name, request, s.what, s.word, text[max(0, i-120):min(len(text), i+40)])
			return
		}
	}
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			for k, x := range v {
				if table, ok := idKeys[k]; ok {
					if id, ok := x.(float64); ok && id != 0 && !w.there(p, table, int64(id)) {
						w.t.Errorf("%s: %s has the id %d of something in %s that they do not see, as %s", p.name, request, int64(id), table, k)
						return
					}
				}
				walk(x)
			}
		case []any:
			for _, x := range v {
				walk(x)
			}
		}
	}
	var body any
	if json.Unmarshal(r.raw, &body) == nil {
		walk(body)
	}
}

// there is whether a thing is there for a person: a cable by either of its ends.
func (w *world) there(p *person, table string, id int64) bool {
	if p.sees {
		return true
	}
	if table == "cables" {
		for _, d := range w.things["devices"] {
			if p.whole(d.at) && w.one("SELECT count(*) FROM cable_ends WHERE cable_id = ? AND device_id = ?", id, d.id) > 0 {
				return true
			}
		}
		return false
	}
	things := w.things[table]
	if table == "devices" {
		things = append(slices.Clone(things), w.things["gone"]...)
	}
	for _, k := range things {
		if k.id == id {
			return p.whole(k.at) || k.name && p.named(k.at) || table == "power_sources" && p.whole(k.at)
		}
	}
	return false
}

// narrowLabels asks for labels with every field of what they are for on them: the templates of the world.
var narrowLabels = []string{"device={device}&template=1&base=https://x", "rack={racks}&template=2&base=https://x", "cable={cables}&template=3&base=https://x", "cable=1,2,3,4,5,6,7,8,9&skip_missing=true&template=3&base=https://x&lang=ko"}

// queries are the requests that need more than what is made up from the description, and paths what stands for a
// parameter in the path that is no id.
var narrowQueries = map[string][]string{
	"compareDevices": {"ids={device},{device2}"}, "search": {"q=zq", "q=EX-2200", "q=10.70."}, "getModelDraw": {"model=EX-2200"}, "getModelFacts": {"model=EX-2200"}, "listPrefixAddresses": {"limit=1000"},
	"getPowerFailure": {"level=panel&id=1", "level=panel&id=2", "level=panel&id=3", "level=circuit&id=1", "level=circuit&id=2", "level=circuit&id=3", "level=source&id=1", "level=source&id=2", "level=source&id=3",
		"level=pdu&id=5", "level=pdu&id=8", "level=pdu&id=13"},
	"tracePort": {"port=eth0", "port={port}"}, "listLabels": narrowLabels, "exportLabels": narrowLabels, "findSpace": {"height_u=2", "height_u=2&any_room=true", "count=3&height_u=1&spread=true"},
	"getRackImage": {"face=front", "face=rear"}, "drawRoomPlan": {"paint=health"}, "listDeviceMACs": {""}, "getMetrics": {""},
	"suggestRca": {"issue=1", "issue=5", "issue=7", "issue=9", "issue=11", "issue=19", "issue=1,2,3,4,5,6,7,8,9,10"}, "exportRcas": {"", "sheet=actions", "id=1", "id=2", "id=3", "id=4", "id=8", "id=9"},
	"listFirmwareDevices": {"", "part=bios&model=EX-2200", "differ=true", "device={device}"}, "exportFirmware": {"", "of=devices"},
}

// Everything that may be read by somebody of some places is asked for by five of them: with nothing more, with each of
// its parameters, and with the ids and the names of what is not theirs. None of the answers has a word, a name or an id
// of it, and a thing that they do not see is not there, in the same words as one that never was.
func TestNarrowReadsTellNothingOfOtherPlaces(t *testing.T) {
	w := newWorld(t)
	for _, role := range []string{operator} {
		people := w.people(role)
		if raceEnabled {
			// Who has both a team and a room, and who has a team alone: the others are asked without the race detector, as
			// on each database.
			people = people[2:4]
		}
		// By operation, whether it gave a good answer to anybody.
		good := map[string]bool{}
		for path, item := range w.e.srv.API().OpenAPI().Paths {
			o := item.Get
			if o == nil {
				continue
			}
			table, ok := placed[o.OperationID]
			if !ok || o.OperationID == "events" || strings.HasSuffix(o.OperationID, "Console") || o.OperationID == "streamKVM" {
				continue
			}
			for _, p := range people {
				w.ask(p, o, path, table, good)
			}
		}
		for id := range placed {
			if op := w.operation(id); op != nil && op.Method == http.MethodGet && !good[id] && !slices.Contains([]string{"events", "streamConsole", "streamKVM"}, id) {
				t.Errorf("%s gave nobody an answer: write down a request for it in narrowQueries", id)
			}
		}
	}
}

// The other ways out of the server tell somebody of some places no more than the operations do: /metrics, the address of
// their calendar, and the events of an open page.
func TestNarrowElsewhereTellsNothing(t *testing.T) {
	w := newWorld(t)
	metrics := w.e.srv.Metrics()
	for _, p := range w.people(operator) {
		for _, path := range []string{"/metrics", "/metrics?each"} {
			req := httptest.NewRequest("GET", path, nil)
			req.Header.Set("Authorization", "Bearer "+p.c.token)
			rec := httptest.NewRecorder()
			metrics.ServeHTTP(rec, req)
			if rec.Code != 200 {
				t.Errorf("%s: %s: %d %s", p.name, path, rec.Code, rec.Body)
			}
			w.look(p, path, reply{raw: rec.Body.Bytes()})
			if strings.Contains(rec.Body.String(), "dcimsum_database") || path == "/metrics" && len(p.rooms) > 0 && !strings.Contains(rec.Body.String(), "dcimsum_device_health") {
				t.Errorf("%s: %s: %.300s", p.name, path, rec.Body)
			}
		}
		address := p.c.do("POST", "/calendar", map[string]any{"locale": "en"}).want(t, 201).body["url"].(string)
		_, path, _ := strings.Cut(address, "/api/v1")
		r := w.e.client().do("GET", path, nil).want(t, 200)
		w.look(p, "the calendar", r)
		if n := strings.Count(string(r.raw), "BEGIN:VEVENT"); (n > 0) != (p.name != "nothing") {
			t.Errorf("%s: a calendar with %d events", p.name, n)
		}
	}
}

func (w *world) operation(id string) *huma.Operation {
	for _, item := range w.e.srv.API().OpenAPI().Paths {
		for _, o := range []*huma.Operation{item.Get, item.Put, item.Post, item.Delete} {
			if o != nil && o.OperationID == id {
				return o
			}
		}
	}
	return nil
}

// paramTables are the tables that query parameters with an id are of.
var paramTables = map[string]string{"device": "devices", "device_id": "devices", "rack": "racks", "rack_id": "racks", "room": "rooms", "room_id": "rooms", "site": "sites", "site_id": "sites", "team": "teams",
	"cluster": "clusters", "spare": "spares", "panel_id": "power_panels", "job_id": "jobs", "power_action_id": "power_actions", "issue": "issues", "user_id": "users", "assignee": "users", "role": "device_roles"}

// ask sends every request of an operation that can be made up.
func (w *world) ask(p *person, o *huma.Operation, path, table string, good map[string]bool) {
	w.t.Helper()
	ids := []int64{0}
	if strings.Contains(path, "{id}") {
		ids = nil
		for _, k := range w.things[table] {
			ids = append(ids, k.id)
		}
		if len(ids) == 0 {
			of := map[string]string{"getRole": "device_roles", "getDeviceModel": "device_models", "getAudit": "audit", "getFirmwareWant": "firmware_wants", "getLabelTemplate": "label_templates", "getLabelPrinter": "label_printers"}[o.OperationID]
			if of == "" {
				of = table
			}
			ids = w.ids("SELECT id FROM " + of)
		}
	}
	fill := func(q string) string {
		for _, t := range []string{"racks", "cables", "power_panels", "power_circuits", "power_sources", "devices"} {
			if list := w.things[t]; len(list) > 0 && strings.Contains(q, "{"+t+"}") {
				q = strings.ReplaceAll(q, "{"+t+"}", strconv.FormatInt(list[len(list)-1].id, 10))
			}
		}
		mine := []int64{w.id["in the hall"], w.id["core"]}
		if p.team != "" {
			mine = []int64{w.id["of blue"], w.id["blue in shared"]}
		}
		if strings.Contains(q, "{port}") {
			for _, s := range w.words {
				if s.what == "the port of core" && p.team == "" || s.what == "the port of of blue" && p.team != "" {
					q = strings.ReplaceAll(q, "{port}", s.word)
				}
			}
		}
		return strings.NewReplacer("{device}", fmt.Sprint(mine[0]), "{device2}", fmt.Sprint(mine[1])).Replace(q)
	}
	base := narrowQueries[o.OperationID]
	if base == nil {
		base = []string{""}
	}
	var queries []string
	for _, q := range base {
		queries = append(queries, fill(q))
	}
	first := queries[0]
	for _, prm := range o.Parameters {
		if prm.In != "query" {
			continue
		}
		var values []string
		sch := prm.Schema
		switch {
		case paramTables[prm.Name] != "" && sch.Type == "integer":
			for _, k := range w.things[paramTables[prm.Name]] {
				values = append(values, fmt.Sprint(k.id))
			}
			values = append(values, "1", "999999")
		case prm.Name == "q":
			for _, s := range w.words {
				if s.what == "the device far away" || s.what == "the device of blue" || s.what == "the rack distant" || s.what == "the device in the hall" || s.what == "the room far" || s.what == "the note of far away" {
					values = append(values, s.word)
				}
			}
			values = append(values, "zq")
		case prm.Name == "tag":
			for _, s := range w.words {
				if strings.HasPrefix(s.what, "a tag") {
					values = append(values, s.word)
				}
			}
		case prm.Name == "field":
			for _, s := range w.words {
				if s.what == "the note of far away" || s.what == "the note of in the hall" || s.what == "the note of the rack" {
					values = append(values, "note_of_ours="+s.word)
				}
			}
			values = append(values, "note_of_ours=", "no_such=1")
		case prm.Name == "sort":
			values = []string{"field.note_of_ours", "-field.note_of_ours", "team", "rack"}
		case sch.Type == "boolean":
			values = []string{"true"}
		case len(sch.Enum) > 0:
			for _, v := range sch.Enum {
				values = append(values, fmt.Sprint(v))
			}
		case prm.Name == "entity":
			values = []string{"device", "rack", "room", "user", "work_order"}
		}
		for _, v := range values {
			if prm.Name == "format" && v == "xlsx" {
				continue
			}
			q := prm.Name + "=" + url.QueryEscape(v)
			if first != "" {
				q = first + "&" + q
			}
			queries = append(queries, q)
		}
	}
	for _, id := range ids {
		at := strings.NewReplacer("{id}", fmt.Sprint(id), "{key}", w.picture).Replace(path)
		if strings.Contains(at, "{") {
			w.t.Fatalf("%s has a parameter that the test knows nothing of", path)
		}
		for i, q := range queries {
			request := at
			if q != "" {
				request += "?" + q
			}
			r := p.c.do("GET", request, nil)
			if o.OperationID == "listPrefixAddresses" {
				// An address of a network that they see is in use, or it is not.
				r.raw = regexp.MustCompile(`"address":"[0-9.]+"`).ReplaceAll(r.raw, nil)
			}
			w.look(p, request, r)
			if r.status >= 500 {
				w.t.Errorf("%s: %s: %d %s", p.name, request, r.status, r.raw)
			}
			if r.status == 200 {
				good[o.OperationID] = true
			}
			if table != "" && i == 0 {
				there := w.there(p, table, id)
				never := p.c.do("GET", strings.Replace(strings.ReplaceAll(path, "{id}", "999999"), "?", "?", 1)+strings.TrimPrefix(request, at), nil)
				switch {
				case w.things[table] == nil:
				case there && r.status == 404 && !partly(o.OperationID):
					w.t.Errorf("%s: %s is not there for them: %s", p.name, request, r.raw)
				case !there && (r.status != never.status || string(r.raw) != string(never.raw)):
					w.t.Errorf("%s: %s is told apart from what never was: %d %s, and %d %s", p.name, request, r.status, r.raw, never.status, never.raw)
				}
			}
		}
	}
}

// partly are the operations that need more than that a thing is seen by its name.
func partly(id string) bool {
	return slices.Contains([]string{"getRoomPicture", "tracePort"}, id)
}

// An open page of somebody of some places hears of what changes where they are, and of nothing else: no id of a thing
// that they do not see, and no job of somebody else. Of a thing that goes to a place they do not see, or is deleted, they
// hear once more, as their page shows it still.
func TestNarrowEvents(t *testing.T) {
	w := newWorld(t)
	p := w.people(viewer)[0]
	heard := p.c.stream(t)
	put := func(key string, set map[string]any) {
		t.Helper()
		items := map[string]any{"items": []any{map[string]any{"id": w.id[key], "version": 0}}, "set": set}
		w.versions(items)
		w.a.do("POST", "/devices/bulk", items).want(t, 200)
	}
	move := func(key, rack string, unit int) {
		t.Helper()
		items := map[string]any{"items": []any{map[string]any{"id": w.id[key], "version": 0, "rack_id": w.id[rack], "position_u": unit}}}
		w.versions(items)
		w.a.do("POST", "/devices/move", items).want(t, 200)
	}
	put("far away", map[string]any{"weight_kg": 21})
	put("of blue", map[string]any{"weight_kg": 21})
	w.a.do("POST", "/sites", map[string]any{"name": "a third site"}).want(t, 201)
	w.a.do("POST", "/power", map[string]any{"device_ids": []int64{w.id["far away"]}, "action": "identify_on"}).fine(t)
	put("in the hall", map[string]any{"weight_kg": 21})
	move("brought", "distant", 25)
	put("brought", map[string]any{"weight_kg": 22})
	move("far away", "open", 25)
	put("core", map[string]any{"weight_kg": 23})
	seen := map[string]int{}
	for end := time.After(5 * time.Second); seen[fmt.Sprint("device ", w.id["core"])] == 0; {
		select {
		case line := <-heard:
			var e struct {
				Type, Entity string
				ID           int64
			}
			if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &e) == nil && e.ID != 0 {
				seen[fmt.Sprint(e.Entity, " ", e.ID)]++
			}
		case <-end:
			t.Fatalf("heard only of %v", seen)
		}
	}
	for what, n := range map[string]int{"far away": 1, "of blue": 0, "in the hall": 1, "brought": 1} {
		if got := seen[fmt.Sprint("device ", w.id[what])]; got > n && n == 0 || got == 0 && n > 0 {
			t.Errorf("heard %d times of the device %s: %v", got, what, seen)
		}
	}
	// Told that it went, and not of what was done to it there.
	if n := seen[fmt.Sprint("device ", w.id["brought"])]; n != 1 {
		t.Errorf("heard %d times of the device that went to another place: %v", n, seen)
	}
	for what := range seen {
		if strings.HasPrefix(what, "site ") && what != fmt.Sprint("site ", w.id["near"]) || strings.HasPrefix(what, "job") || what == fmt.Sprint("rack ", w.id["distant"]) {
			t.Errorf("heard of %s", what)
		}
	}
}
