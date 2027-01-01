package mcp

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/alerts/alertstest"
	"github.com/kanggu12/dcimsum/internal/importer/netboxtest"
	"github.com/kanggu12/dcimsum/internal/importer/opendcimtest"
	"github.com/kanggu12/dcimsum/internal/pretend"
)

// Every tool, against a real server, each with the role it says it needs. What the tools did is
// looked up with other tools, as a client would.
func TestTools(t *testing.T) {
	l := livingLab(t)
	doc := l.doc()
	used := map[string]string{}
	// do calls a tool that works as the role it says, and keeps the highest role among the
	// operations it took.
	do := func(name string, args obj, wants ...string) string {
		t.Helper()
		tool := l.mcp.byName[name]
		if tool == nil {
			t.Fatalf("there is no tool %s", name)
		}
		l.mu.Lock()
		l.asked = nil
		l.mu.Unlock()
		text := l.works(tool.role, name, args, wants...)
		for _, a := range l.asked {
			if r := doc.roleOf(t, a[0], a[1]); rank(r) > rank(used[name]) {
				used[name] = r
			}
		}
		if _, ok := used[name]; !ok {
			used[name] = viewer
		}
		return text
	}

	do("get_overview", nil, `"name":"Lab"`, `"room":"Hall A"`)
	do("search", obj{"query": "cn001"}, `"name":"cn001"`)
	do("search", obj{"query": "198.51.100.250"}, `reserved_addresses`)
	// What is written on a breaker, a cable and a job sheet.
	do("search", obj{"query": "A1-02"}, `"power_circuit"`, `"PP-A1"`)
	do("search", obj{"query": "gpu09"}, `"work_order"`, `"Install gpu09 at A08"`)

	// Devices.
	text := do("list_devices", obj{"rack": "A01", "kind": "server", "limit": 3}, `"total":`, `"next":{"offset":3}`, `"rack":"A01"`)
	if strings.Contains(text, `null`) || strings.Contains(text, `""`) {
		t.Errorf("empty fields were not left out: %s", text)
	}
	do("get_device", obj{"device": "CN001"}, `"cn001"`, `"fact_kinds"`)
	do("add_devices", obj{"items": []obj{{"name": "gpu-new", "model": "EX-2200", "manufacturer": "Example Systems", "host_ip": "198.51.100.230",
		"bmc_address": "192.0.2.230", "tags": []string{"lab"}}}}, `"gpu-new"`)
	do("update_devices", obj{"devices": []string{"gpu-new"}, "serial": "EX-9", "weight_kg": 30.5, "description": "spare", "tags_add": []string{"spare"}}, `"gpu-new"`)
	do("get_device", obj{"device": "gpu-new"}, `"EX-9"`, `"spare"`, `"lab"`, `30.5`)
	// The pairs of a patch panel, which a cable is followed through; another kind has none.
	do("add_devices", obj{"items": []obj{{"name": "panel-new", "kind": "patch_panel", "panel_ports": 24}}}, `"panel-new"`)
	do("get_device", obj{"device": "panel-new"}, `"panel_ports":24`)
	do("update_devices", obj{"devices": []string{"panel-new"}, "panel_ports": 48}, `"panel-new"`)
	do("update_devices", obj{"devices": []string{"panel-new"}, "kind": "other"}, `"panel-new"`)
	do("delete_devices", obj{"devices": []string{"panel-new"}})
	do("update_devices", obj{"devices": []string{"gpu-new", "cn-new1"}, "status": "staged", "tags_add": []string{"batch"}, "role": "Compute"}, `"staged"`)
	free := do("find_free_space", obj{"height_u": 2, "room": "Hall A"}, `"rack"`)
	do("find_free_space", obj{"height_u": 1, "shallow": true, "face": "rear"})
	do("find_free_space", obj{"model": "EX-2200", "count": 60, "spread": true}, `"power_from"`, `"without_a_place"`, `"tightest"`)
	do("find_free_space", obj{"devices": []string{"gpu-new"}, "room": "Hall B", "limit": 1}, `"names":["gpu-new"]`)
	l.fails(viewer, "find_free_space", obj{"count": 2}, `"field":"height_u"`)
	// Units that are reserved: the example has three, one past its day.
	do("list_reservations", obj{"over": true}, `"Backup storage"`, `"over":true`, `"total":1`)
	do("reserve_units", obj{"name": "New GPUs", "until": "2031-01-31", "device_u": 4, "items": []obj{{"rack": "B05", "position_u": 1, "height_u": 8, "devices": 2, "device_name": "gpu31"}, {"rack": "Hall A/B08", "position_u": 1, "height_u": 4, "devices": 1}}}, `"reserved":2`)
	do("get_rack", obj{"rack": "B05"}, `"free_units":["9-42"]`, `"reserved":`, `"New GPUs"`)
	l.fails(operator, "update_reservation", obj{"reservation": "New GPUs", "position_u": 3}, "say which by its id")
	do("update_reservation", obj{"reservation": "new gpus", "until": "2031-02-28"}, `"changed":2`, `"until":"2031-02-28"`)
	do("add_devices", obj{"items": []obj{{"name": "gpu31", "rack": "B05", "position_u": 1, "height_u": 4}, {"name": "gpu32", "rack": "B05", "position_u": 5, "height_u": 4}}, "reservations": []string{"New GPUs"}}, `"added":2`)
	do("list_reservations", obj{"query": "New GPUs"}, `"total":1`, `"B08"`)
	do("end_reservations", obj{"reservations": []string{"New GPUs"}}, `"ended":1`)
	do("delete_devices", obj{"devices": []string{"gpu31", "gpu32"}}, `"deleted"`)
	// Only racks that still hold that much, and none holds five tonnes.
	do("find_free_space", obj{"height_u": 2, "weight_kg": 100, "room": "Hall A"}, `"rack"`, `"weight_left_kg"`)
	do("find_free_space", obj{"height_u": 2, "weight_kg": 5000}, `"total":0`)
	rack := in(t, free, "items", 0, "rack").(string)
	do("move_devices", obj{"items": []obj{{"device": "gpu-new", "rack": rack, "position_u": 1}}, "force": true}, `"gpu-new"`)
	do("get_rack", obj{"rack": rack}, `"gpu-new"`)
	do("move_devices", obj{"items": []obj{{"device": "gpu-new", "out": true}}}, `"gpu-new"`)
	do("list_devices", obj{"unplaced": true, "query": "gpu-new"}, `"total":1`)

	// Places.
	do("list_racks", obj{"room": "Hall A", "sort": "used"}, `"rack":"A01"`)
	do("add_racks", obj{"room": "Hall B", "names": []string{"N90", "N91"}, "height_u": 47}, `"N90"`, `"N91"`)
	do("update_racks", obj{"racks": []string{"N90", "N91"}, "power_budget_w": 9000, "max_weight_kg": 750, "tags_add": []string{"new"}}, `"N91"`)
	do("update_racks", obj{"racks": []string{"N91"}, "name": "N92"}, `"N92"`)
	do("get_rack", obj{"rack": "Hall B/N92"}, `"N92"`, `9000`, `750`)
	do("list_racks", obj{"room": "Hall A", "sort": "weight", "limit": 1}, `"rack":"B01"`, `"max_weight_kg":300`)

	// Teams: the example has three.
	do("list_teams", nil, `"team":"AI research"`, `"mark":"NET"`, `"total":3`)
	do("save_team", obj{"team": "Storage", "mark": "STO", "members": []string{"the.viewer"}}, `"members":["the.viewer"]`)
	do("save_team", obj{"team": "storage", "description": "The disks"}, `"mark":"STO"`, `"members":["the.viewer"]`, `"The disks"`)
	l.fails(admin, "save_team", obj{"team": "storage", "members": []string{"nobody"}}, `"field":"members"`)
	do("give_to_team", obj{"team": "storage", "racks": []string{"B01", "Hall A/B02"}, "devices": []string{"gpu-new"}}, `"racks":2`, `"devices":1`)
	do("list_devices", obj{"team": "Storage", "sort": "name"}, `"gpu-new"`, `"st01"`, `"team":"Storage"`)
	do("list_racks", obj{"team": "storage"}, `"B01"`, `"B02"`, `"total":2`)
	do("list_issues", obj{"team": "Network"}, `"total":`)
	do("update_racks", obj{"racks": []string{"B02"}, "team": ""}, `"B02"`)
	do("update_devices", obj{"devices": []string{"gpu-new"}, "team": ""}, `"gpu-new"`)
	do("give_to_team", obj{"racks": []string{"B01"}}, `"racks":1`)
	do("list_racks", obj{"team": "storage"}, `"total":0`)
	do("list_teams", obj{"month": "2026-01"}, `"kwh":0`, `"name":"Platform"`)

	// How dependable they were, and a target that is set and taken away.
	do("reliability_report", nil, `"total":`, `"name":"Hall A"`, `"availability":`, `"allowed_each_s":`, `"rules":{`, `"longest_outages":[`)
	do("set_reliability_target", obj{"place": "hall b", "target": 99.99}, `"target":99.99`)
	do("reliability_report", obj{"days": 7, "place": "Hall B", "level": "all"}, `"target":99.99`, `"level":"all"`)
	do("set_reliability_target", obj{"team": "network", "target": 99.5}, `"place":"Network"`)
	do("reliability_report", obj{"team": "Network", "kind": "switch"}, `"target":99.5`)
	do("set_reliability_target", obj{"place": "Hall B", "target": 0}, `"place":"Hall B"`)
	do("set_reliability_target", obj{"team": "Network", "target": 0}, `"place":"Network"`)
	l.fails(operator, "set_reliability_target", obj{"target": 99}, `"field":"place"`)
	l.fails(viewer, "set_reliability_target", obj{"place": "Hall B", "target": 99}, "only reads")
	l.fails(viewer, "reliability_report", obj{"place": "nowhere"}, `"field":"place"`)

	// The electricity: a bill of a month that is written, told of and taken away, and a meter that is none.
	do("energy_report", nil, `"place":"everything"`, `"place":"Example campus/Hall A"`, `"months":[`, `"zone":`)
	do("save_energy", obj{"place": "hall b", "bills": []obj{{"month": "2025-02", "kwh": 1234.5, "cost": 99}}}, `"kwh":1234.5`)
	do("energy_report", obj{"month": "2025-02", "place": "Hall B"}, `"facility_kwh":1234.5`, `"facility_from":"bill"`, `"cost":99`, `"total":1`)
	do("save_energy", obj{"place": "Hall B", "bills": []obj{{"month": "2025-02", "kwh": 0}}}, `"place":"Hall B"`)
	l.fails(operator, "save_energy", obj{"place": "Hall B", "meters": []string{"gpu01"}}, "no_power")
	l.fails(operator, "save_energy", obj{"place": "Hall B"}, `"field":"bills"`)
	l.fails(viewer, "save_energy", obj{"place": "Hall B", "bills": []obj{{"month": "2025-02", "kwh": 1}}}, "only reads")
	l.fails(viewer, "energy_report", obj{"place": "nowhere"}, `"field":"place"`)
	do("search", obj{"query": "ai res"}, `"teams"`)
	l.fails(viewer, "list_devices", obj{"team": "nobody's"}, `"field":"team"`)

	// The chain of power.
	do("get_power_chain", obj{"room": "Hall A"}, `"name":"UPS-A"`, `"load_w"`, `"rated_w"`)
	do("what_if_power_fails", obj{"level": "source", "name": "UPS-B"}, `"failed":"source UPS-B"`, `"left_on_one_way"`)
	do("get_power_feeds", obj{"device": "cn001"}, `"source":"UPS-A"`, `"source":"UPS-B"`)
	do("build_power_chain", obj{"room": "Hall A", "sides": []obj{{"side": "A"}, {"side": "B"}}, "volts": 230, "amps": 32, "dry_run": true}, `"dry_run":true`)
	do("get_plant", obj{"room": "Hall A"}, `"device":"crah-2"`, `"power_sources":["UPS-B"]`)

	// Photos, and one of them as a picture.
	p := l.api("POST", "/photos", obj{"device_id": l.api("GET", "/devices?q=gpu-new", nil)["items"].([]any)[0].(obj)["id"], "caption": "label on the back",
		"file": "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAAAAAA6fptVAAAACklEQVR4nGNoAAAAggCBd81ytgAAAABJRU5ErkJggg=="})
	do("list_photos", obj{"device": "gpu-new"}, `"total":1`, `"caption":"label on the back"`, `"file":"GET /api/v1/photos/1/file"`)
	do("list_photos", obj{"query": "no such words"}, `"total":0`)
	a := l.post(viewer, request(1, "tools/call", obj{"name": "show_photo", "arguments": obj{"photo": p["id"]}}))
	parts, _ := a.Result["content"].([]any)
	if len(parts) != 2 || !strings.Contains(a.raw, "label on the back") {
		t.Fatalf("a photo as a picture: %s", a.raw)
	}
	pic := parts[1].(obj)
	data, _ := pic["data"].(string)
	if small, err := base64.StdEncoding.DecodeString(data); err != nil || pic["type"] != "image" || pic["mimeType"] != "image/jpeg" || !bytes.HasPrefix(small, []byte{0xff, 0xd8}) {
		t.Errorf("a photo as a picture: %s", a.raw)
	}
	used["show_photo"] = viewer
	l.fails(viewer, "show_photo", obj{"photo": 99}, "404")

	// A picture of a text, by what the text says of it.
	stands := l.api("POST", "/pictures", obj{"file": "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAAAAAA6fptVAAAACklEQVR4nGNoAAAAggCBd81ytgAAAABJRU5ErkJggg=="})["src"].(string)
	a = l.post(viewer, request(1, "tools/call", obj{"name": "show_picture", "arguments": obj{"picture": "![the label](" + stands + "#w50)"}}))
	if !strings.Contains(a.raw, `"type":"image"`) {
		t.Errorf("a picture of a text: %s", a.raw)
	}
	used["show_picture"] = viewer
	l.fails(viewer, "show_picture", obj{"picture": "/pictures/1x1-aaaaaaaaaaaaaaaaaaaa"}, "404")

	// The network.
	do("list_cables", obj{"device": "cn001"}, `"leaf-a01 Ethernet1"`)
	do("trace_cables", obj{"device": "cn001", "port": "eth0"}, `"leaf-a01 Ethernet1"`)
	do("trace_cables", obj{"device": "cn001", "to": "cn002"}, `"cn001 eth0"`, `"leaf-a01 Ethernet2"`)
	// The example's uplink of leaf-a01 goes through a panel in each hall.
	do("trace_cables", obj{"device": "leaf-a01", "port": "Ethernet49"}, `"to":"patch-a01 F1"`, `"through":"spine1 Ethernet1"`)
	do("follow_cable", obj{"device": "leaf-a01", "port": "eth49"}, `"from":"leaf-a01 Ethernet49 (Hall A A01)"`, `"to":"spine1 Ethernet1 (Hall B N01)"`, `"start":"device"`, `"length_m":17`)
	l.fails(viewer, "follow_cable", obj{"device": "leaf-a01"}, "give a device and its port, or a cable")
	text = do("add_cables", obj{"items": []obj{{"a_device": "gpu-new", "a_port": "eth0", "label": "spare-1"}}}, `"gpu-new eth0"`)
	do("list_cables", obj{"query": "spare-1"}, `"total":1`)
	do("delete_cables", obj{"cables": []any{in(t, text, "items", 0, "id")}})
	do("list_cables", obj{"query": "spare-1"}, `"total":0`)
	do("list_addresses", nil, `"198.51.100.0/24"`)
	do("list_addresses", obj{"network": "Hosts", "query": "cn001"}, `"198.51.100.11"`)
	do("reserve_address", obj{"address": "198.51.100.99", "name": "test"}, `198.51.100.99`)
	do("reserve_address", obj{"network": "198.51.100.0/24", "name": "next free", "device": "gpu-new"}, `"address":"198.51.100.`, `"device_name":"gpu-new"`)
	do("release_address", obj{"address": "198.51.100.99"}, `198.51.100.99`)

	// Collection: the machines of the example answer at once.
	do("update_devices", obj{"devices": []string{"cn001", "cn002"}, "collect_enabled": true})
	do("collect_now", obj{"devices": []string{"cn001"}}, `"state":"done"`, `"failed":0`)
	do("collect_now", obj{"rack": "A01", "sources": []string{"ssh"}}, `"state":"done"`, `"failed_runs"`, `"device":"cn007"`)
	do("get_job", nil, `"items"`)
	do("get_job", obj{"job": 1}, `"job"`)
	do("get_device", obj{"device": "cn001", "facts": []string{"system"}}, `system.`)
	// What it answered, which is for operators: without its name, and cut when it is long.
	text, failed := l.tool(operator, "get_device", obj{"device": "gpu01", "answer": true, "hide": []string{"example"}})
	if failed || len(text) > maxAnswer+300 || strings.Contains(text, "gpu01") || strings.Contains(strings.ToLower(text), "example data") {
		for _, w := range []string{"gpu01", "example data"} {
			if i := strings.Index(strings.ToLower(text), w); i >= 0 {
				t.Errorf("%s is in the answer: %s", w, text[max(0, i-200):min(len(text), i+100)])
			}
		}
		t.Errorf("the answer of a device: %d bytes, %.2000s", len(text), text)
	}
	for _, w := range []string{`"file":"dcimsum-answer-`, `"replaced":[`, `What a device answered to dcimsum`} {
		if !strings.Contains(text, w) {
			t.Errorf("the answer of a device has no %s: %.500s", w, text)
		}
	}
	l.fails(viewer, "get_device", obj{"device": "gpu01", "answer": true}, `"status":403`)
	// Everything that was seen of a machine fits one answer, long tables cut.
	if text, _ := l.tool(viewer, "get_device", obj{"device": "gpu01", "facts": []string{"all"}}); len(text) > maxAnswer+300 {
		t.Errorf("a whole device has %d bytes", len(text))
	}
	do("get_metrics", obj{"device": "cn001"}, `cpu.busy`)
	do("get_metrics", obj{"device": "cn001", "metrics": []string{"cpu.busy"}, "hours": 1}, `"points"`)
	do("get_metrics", obj{"rack": "A01"}, `power`)
	do("get_metrics", nil)
	do("get_metrics", obj{"rack": "A01", "each_device": "inlet"}, `"part":"cn001"`, `"unit":"celsius"`)
	do("get_metrics", obj{"device": "gpu05", "metrics": []string{"gpu.limit"}}, `"states":["none","power","heat","hardware"]`, `"part":"6"`)
	do("get_metrics", obj{"device": "cn021", "metrics": []string{"net.errors"}, "hours": 336}, `"count":`)
	do("get_metrics", obj{"device": "ups-a"}, `ups.charge`)
	l.fails(viewer, "get_metrics", obj{"device": "cn001", "each_device": "inlet"}, `"field":"each_device"`)
	do("get_timeline", obj{"device": "cn001"}, `"source":"ssh"`, `"answered_percent":100`)
	do("get_forecast", obj{"device": "st01"}, `"mount":"/srv/pool"`, `"full_at":"`)
	do("check_connection", obj{"device": "cn001"}, `"tried"`)

	// A device that no list fits: what it answers, what its objects can be, a try, and the definition kept.
	const own = "1.3.6.1.4.1.32473.2.1"
	do("walk_snmp", obj{"device": "pdu-a01-a", "oid": own}, `"value":"EP-0U-24"`, `"oid":"`+own+`.2.1.0"`)
	do("list_snmp_definitions", obj{"facts": true}, `"fact":"outlet.state"`, `"states":["on","off"]`)
	entries := []obj{{"fact": "pdu.power_watts", "oid": own + ".2.1.0", "scale": 0.1}, {"fact": "outlet.state", "oid": own + ".3.1.2", "states": obj{"1": "on", "2": "off"}}}
	do("try_snmp_definition", obj{"device": "pdu-a01-a", "entries": entries}, `"rows":24`, `"read_as":["on",`)
	do("save_snmp_definition", obj{"name": "Example PDU", "object_id": own, "entries": entries}, `"fits":12`)
	do("save_snmp_definition", obj{"name": "example pdu", "devices": []string{"ups-a"}, "object_id": ""}, `"name":"ups-a"`, `"fits":0`)
	do("list_snmp_definitions", obj{"definition": "Example PDU"}, `"scale":0.1`)
	do("try_snmp_definition", obj{"device": "pdu-a01-a", "definition": "Example PDU"}, `"rows":24`)
	do("delete_snmp_definition", obj{"definition": "Example PDU"}, `"deleted":"Example PDU"`)

	// What was seen and what is on record.
	do("list_drift", obj{"kind": "identity"}, `"cn041"`, `"recorded":"EX001392"`)
	do("get_device", obj{"device": "cn041"}, `"drift":[`)
	// Beside each other: one is planned, and what the machines have of their own is not told.
	if text := do("compare_devices", obj{"devices": []string{"gpu01", "gpu08"}}, `"key":"record.status"`, `"odd":{"gpu08":true}`); strings.Contains(text, "system.serial") || strings.Contains(text, `"differs"`) {
		t.Errorf("a comparison has more than what is not alike: %s", text)
	}
	do("compare_devices", obj{"devices": []string{"gpu01", "gpu08"}, "facts": []string{"memory"}, "all": true}, `"key":"memory.dimms"`, `"part":"`)
	l.fails(viewer, "compare_devices", obj{"devices": []string{"gpu01", "GPU01"}}, `"field":"devices"`)
	do("accept_drift", obj{"devices": []string{"cn041", "cn001"}, "fields": []string{"serial"}}, `"accepted_on":1`, `"without_drift":["cn001"]`)
	if text := do("get_device", obj{"device": "cn041"}, `"recorded_serial":"EX009417"`); strings.Contains(text, `"drift":[`) {
		t.Errorf("the value was not taken: %s", text)
	}
	l.fails(operator, "accept_drift", obj{"devices": []string{"cn001"}}, "None of these devices has drift")

	// Faults.
	text = do("list_issues", nil, `"items"`)
	id := in(t, text, "items", 0, "id")
	do("acknowledge_issues", obj{"issues": []any{id}, "note": "ordered a part"}, `"ordered a part"`)
	do("list_issues", obj{"acknowledged": "yes"}, `"total":1`)
	do("list_issues", obj{"state": "closed", "since": "31h", "until": "29h"}, `"total":1`, `"cn003"`)
	do("count_issues", obj{"hours": 48}, `"step_seconds":7200`, `"ended":1`)
	do("acknowledge_issues", obj{"issues": []any{id}, "undo": true})

	// The two that watch each machine, and what their logs tell.
	do("monitor_systems", obj{"sort": "cpu", "limit": 3}, `"machines":`, `"silent":4`, `"cpu":`)
	do("monitor_systems", obj{"silent": true, "room": "Hall A"}, `"cn019"`)
	do("monitor_bmcs", obj{"sort": "margin", "limit": 5}, `"margin_c":`, `"firmware":"1.21.4"`)
	do("list_events", obj{"source": "bmc", "bad": true, "kind": "power"}, `"Power supply 2 failed."`, `"cn017"`)
	text = do("list_events", obj{"limit": 2}, `"next":{"before":`)
	do("list_events", obj{"limit": 2, "before": in(t, text, "next", "before")}, `"items"`)
	do("list_events", obj{"device": "gpu03", "source": "os", "since": "2d"}, `"kind":"gpu"`)
	text = do("add_maintenance", obj{"rack": "A01", "until": "2h", "reason": "new switch"}, `"new switch"`)
	do("list_maintenance", obj{"device": "cn001"}, `"new switch"`)
	do("end_maintenance", obj{"id": in(t, text, "added", "id")}, `"ended"`)
	do("add_maintenance", obj{"everything": true, "from": "1d", "until": "2h"}, `"state":"coming"`)

	// Work orders: the example's two, and one planned and begun here.
	do("list_work_orders", obj{"open": true}, `"Install gpu09 at A08"`, `"total":1`)
	do("list_work_orders", obj{"rack": "A08", "state": "done"}, `"Rack gpu08 for burn-in"`, `"steps_done":3`)
	text = do("add_work_order", obj{"title": "Rack gpu-new", "kind": "move", "state": "planned", "assignee": "the.operator", "at": "1d", "until": "2h",
		"ticket_url": "https://tickets.example.net/browse/OPS-7", "steps": []obj{{"kind": "note", "text": "Bring rails."},
			{"kind": "move", "device": "gpu-new", "rack": "N04", "position_u": 20}, {"kind": "connect", "device": "gpu-new", "port": "eth0"}}},
		`"title":"Rack gpu-new"`, `"step_count":3`, `"assignee":"the.operator"`, `"racks":["N04"]`, `"subject":"gpu-new eth0 - ?"`)
	work := in(t, text, "id")
	l.fails(operator, "add_work_order", obj{"title": "Nobody", "steps": []obj{{"kind": "move", "device": "gpu-new"}}}, "steps[0].rack", "needs rack")
	do("get_work_order", obj{"work_order": work}, `"subject":"gpu-new"`, `"rack_name":"N04"`)
	do("update_work_order", obj{"work_order": work, "notes": "Rails are in the store room."}, `"state":"planned"`, `"Rails are in the store room."`, `OPS-7`)
	do("add_work_step", obj{"work_order": work, "kind": "note", "text": "Label the cable."}, `"added"`, `"seq":4`)
	l.fails(viewer, "write_work_step", obj{"work_order": work, "step": 2, "text": "x"}, "only reads")
	l.fails(operator, "write_work_step", obj{"work_order": work, "step": 9, "text": "x"}, "has 4 steps")
	do("write_work_step", obj{"work_order": work, "step": 2, "text": "- [x] both ends"}, `"step"`, `"text":"- [x] both ends"`)
	l.fails(viewer, "do_work_step", obj{"work_order": work, "step": 2}, "only reads")
	do("do_work_step", obj{"work_order": work, "step": 2}, `"done"`, `"done_by":"the.operator (token test)"`)
	do("get_device", obj{"device": "gpu-new"}, `"N04"`)
	l.fails(operator, "do_work_step", obj{"work_order": work, "step": 9}, "has 4 steps")
	// Taken back: gpu-new goes back where it stood, and the step is done again after.
	l.fails(viewer, "undo_work_step", obj{"work_order": work, "step": 2}, "only reads")
	l.fails(operator, "undo_work_step", obj{"work_order": work, "step": 1}, "is not done")
	do("undo_work_step", obj{"work_order": work, "step": 2}, `"taken_back"`, `"undoable":false`)
	do("do_work_step", obj{"work_order": work, "step": 2}, `"done"`, `"undoable":true`)

	// Three servers in one step, one with its cable before it is on record, and a move with its cables.
	text = do("add_work_order", obj{"title": "Three nodes", "steps": []obj{{"kind": "install", "name": "node-01", "rack": "N04", "position_u": 1, "count": 3},
		{"kind": "connect", "device": "node-02", "port": "eth0", "to_device": "leaf-a08", "to_port": "Ethernet7", "label": "C-9", "length_m": 2}}},
		`"step_count":4`, `"subject":"node-03"`, `"subject":"node-02 eth0 - leaf-a08 Ethernet7"`, `"waits_for":[{"seq":2,"name":"node-02"}]`)
	nodes := in(t, text, "id")
	do("add_work_step", obj{"work_order": nodes, "kind": "connect", "device": "node-03", "port": "eth0", "to_device": "leaf-a08", "to_port": "Ethernet8"}, `"waits_for":[{"seq":3,"name":"node-03"}]`)
	do("add_work_step", obj{"work_order": nodes, "kind": "install", "name": "node-04", "rack": "N04", "position_u": 4, "device_status": "staged"}, `"node-04"`)
	l.fails(operator, "do_work_step", obj{"work_order": nodes, "step": 4}, "Step 2 puts in node-02")
	do("do_work_step", obj{"work_order": nodes, "step": 2}, `"done"`)
	do("do_work_step", obj{"work_order": nodes, "step": 4}, `"done"`)
	do("add_work_step", obj{"work_order": nodes, "kind": "move", "device": "cn060", "rack": "N04", "position_u": 40, "cables": true}, `"plugged":[{"kind":`)
	do("get_work_order", obj{"work_order": nodes}, `"kind":"disconnect"`, `"subject":"cn060 eth0 - leaf-a06 Ethernet10"`)

	// Checks of racks: the example's three, the one with a finding settled, and one done here.
	do("list_rack_checks", obj{"unsettled": true}, `"total":1`, `"serial":"7HX2K93"`, `"verdict":"different"`)
	do("racks_checked", nil, `"rack_name":"A08"`, `"found":1`)
	l.fails(viewer, "start_rack_check", obj{"rack": "N04"}, "only reads")
	text = do("start_rack_check", obj{"rack": "N04"}, `"rack_name":"N04"`, `"to_check"`)
	check := in(t, text, "id")
	// The second one at the rack joins it.
	do("start_rack_check", obj{"rack": "N04"}, `"id":`+fmt.Sprint(check))
	do("mark_rack_device", obj{"check": check, "device": "gpu-new", "verdict": "different", "serial": "SN-LABEL"}, `"serial":"SN-LABEL"`)
	do("mark_rack_device", obj{"check": check, "device": "gpu-new", "verdict": "missing", "note": "not there"}, `"verdict":"missing"`)
	text = do("add_rack_check_found", obj{"check": check, "position_u": 30, "model": "R760"}, `"verdict":"added"`)
	found := in(t, text, "id")
	do("unmark_rack_device", obj{"check": check, "mark": found}, `"taken_back"`)
	l.fails(operator, "end_rack_check", obj{"check": check}, "not marked")
	text = do("end_rack_check", obj{"check": check, "rest": "as_recorded"}, `"ended_by":"the.operator (token test)"`, `"missing":1`, `"unmarked":0`)
	missing := in(t, text, "findings", 0, "id")
	do("settle_rack_finding", obj{"check": check, "mark": missing, "how": "left"}, `"settled_how":"left"`)
	l.fails(operator, "delete_rack_check", obj{"check": check}, "was ended")
	do("get_rack_check", obj{"check": check}, `"settled_by":"the.operator (token test)"`, `"items"`)
	// One begun at the wrong rack goes.
	text = do("start_rack_check", obj{"rack": "A01"}, `"rack_name":"A01"`)
	do("delete_rack_check", obj{"check": in(t, text, "id")}, `"deleted"`)
	// One ended early leaves the rest not marked: partial, and said so beside the rack's last check.
	text = do("start_rack_check", obj{"rack": "A02"}, `"rack_name":"A02"`)
	do("end_rack_check", obj{"check": in(t, text, "id"), "rest": "leave"}, `"ended_by":"the.operator (token test)"`)
	do("racks_checked", nil, `"partial":{"check_id":`)

	got := make(chan bool, 1)
	in1 := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { got <- true }))
	defer in1.Close()
	l.api("POST", "/alert-channels", obj{"name": "Night shift", "kind": "webhook", "enabled": true, "tell_ended": true, "address": in1.URL})
	do("test_alert_channel", obj{"channel": "night shift"}, `"sent"`)
	<-got
	do("list_alerts", nil, `"Night shift"`, `"items"`)
	do("list_alerts", obj{"channel": "Night shift", "state": "sent"}, `"sent"`)
	do("preview_alert_channel", obj{"channel": "night shift", "days": 90}, `"channel":"Night shift"`, `"messages":`, `"example":`)
	jira := alertstest.NewJira(t, true)
	l.fails(operator, "open_work_ticket", obj{"work_order": work}, "Say in which: Facilities desk and Hardware tickets.")
	l.api("POST", "/alert-channels", obj{"name": "Tickets", "kind": "jira", "enabled": true, "tell_ended": true, "server": jira.URL, "account": alertstest.JiraUser, "secret": alertstest.JiraToken,
		"ticket": obj{"edition": "cloud", "project": "OPS", "type": "Task"}})
	text = do("add_work_order", obj{"title": "Swap a disk"}, `"Swap a disk"`)
	do("open_work_ticket", obj{"work_order": in(t, text, "id"), "channel": "tickets"}, `"key":"OPS-1"`, `"state":"To Do"`, `/browse/OPS-1"`)
	l.fails(operator, "open_work_ticket", obj{"work_order": in(t, text, "id"), "channel": "tickets"}, "has a ticket already")
	do("update_work_order", obj{"work_order": in(t, text, "id"), "ticket_url": "ops-77"}, `/browse/OPS-77"`)
	do("set_limits", obj{"device": "cn001", "limits": obj{"memory_warning_percent": 99}}, `99`)
	do("list_limits", obj{"device": "cn001"}, `"memory_warning_percent":99`, `"cn001"`)
	l.fails(operator, "set_limits", obj{"device": "cn001", "limits": obj{"memory_warning_percent": 101}}, "memory_warning_percent")
	l.fails(operator, "set_limits", obj{"limits": obj{}}, "device or room")
	do("set_limits", obj{"device": "cn001", "limits": obj{}})
	do("add_maintenance", obj{"devices": []string{"cn001", "cn002"}, "racks": []string{"Hall A/A02"}, "until": "2h", "weekdays": []int{1, 2, 3, 4, 5, 6, 7}, "reason": "reboots"}, `"scope":"many"`, `"weekdays":[1,2,3,4,5,6,7]`)
	do("list_issues", obj{"group": "dcimsum"}, `"total":`)
	do("acknowledge_issues", obj{"alert": "00ff"}, `"changed":0`)

	// What the clusters say.
	do("list_clusters", nil, `"k8s-gpu"`, `"slurm-cn"`, `"total":2`)
	do("list_cluster_nodes", obj{"state": "down"}, `"total":3`, `"cn007"`, `"DOWN+DRAIN+NOT_RESPONDING"`)
	do("list_cluster_nodes", obj{"device": "gpu03"}, `"total":1`, `"drained"`, `"cluster_name":"k8s-gpu"`)
	do("list_cluster_nodes", obj{"unmatched": true}, `"k8s-cp01"`)
	do("list_devices", obj{"cluster": "slurm-cn", "node": "drained"}, `"total":2`, `"cn009"`, `"nodes":["slurm-cn drained"]`)
	do("match_cluster_node", obj{"cluster": "k8s-gpu", "node": "k8s-cp01", "device": "bastion"}, `"device_name":"bastion"`, `"matched":"picked"`)
	do("get_device", obj{"device": "bastion"}, `"k8s-cp01"`)
	do("match_cluster_node", obj{"cluster": "k8s-gpu", "node": "k8s-cp01", "none": true}, `"matched":"none"`)
	do("match_cluster_node", obj{"cluster": "k8s-gpu", "node": "k8s-cp01"}, `"k8s-cp01"`)
	l.fails(operator, "match_cluster_node", obj{"cluster": "k8s-gpu", "node": "nobody"}, "There is no node")
	l.fails(viewer, "match_cluster_node", obj{"cluster": "k8s-gpu", "node": "k8s-cp01", "none": true}, "only reads")

	// A NetBox that is followed.
	nb := netboxtest.Serve(t)
	do("list_netboxes", nil, `"total":0`)
	l.api("POST", "/netboxes", obj{"name": "Lab", "url": nb.URL, "token": netboxtest.Token, "partly": true})
	do("preview_netbox", nil, `"netbox":"Lab"`, `"applied":false`, `"did":"created"`, `"problems_total":93`)
	do("run_netbox", obj{"netbox": "lab"}, `"state":"done"`, `"applied":true`, `"DM-Akron"`, `"changes_total":486`)
	do("list_netboxes", nil, `"outcome":"partly"`, `"software":"4.7.7"`, `"created":`)
	l.fails(admin, "run_netbox", obj{"netbox": "other"}, "There is no followed NetBox")
	l.fails(operator, "list_netboxes", nil, `"status":403`)

	// Power. Who may give orders is a setting, which holds at once: admins, until they say otherwise.
	l.fails(operator, "set_power", obj{"devices": []string{"cn001"}, "action": "on"}, `"status":403`, `admin role`)
	do("update_settings", obj{"values": obj{"power.role": "operator"}}, `"power.role":"operator"`)
	do("get_power", obj{"device": "cn001"}, `"power":"on"`, `"signed_in":{"people":`)
	// So is who may open consoles, and read what a serial port printed.
	l.fails(operator, "get_serial_log", obj{"device": "cn001"}, `"status":403`, `admin role`)
	do("update_settings", obj{"values": obj{"console.role": "operator"}}, `"console.role":"operator"`)
	do("get_serial_log", obj{"device": "cn001"}, `"kept":false`)
	do("set_power", obj{"devices": []string{"cn001"}, "action": "force_off"}, `"action":"force_off"`, `"power_after":"off"`)
	do("get_job", nil, `"order":"force_off","device":"cn001"`)
	do("get_power", obj{"device": "cn001"}, `"power":"off"`, `"last_orders"`)
	do("set_power", obj{"rack": "A01", "action": "on"}, `"cn001"`)
	do("set_boot_device", obj{"devices": []string{"cn001"}, "boot_device": "network"}, `"network"`)
	do("set_identify_light", obj{"devices": []string{"cn001"}, "on": true}, `"identify_on"`)
	do("set_identify_light", obj{"devices": []string{"cn001"}, "on": false}, `"identify_off"`)
	do("put_back_nodes", obj{"devices": []string{"cn001"}}, `"kind":"put_back"`)

	// Discovery, on the loopback of this container.
	for i, h := range []string{"127.0.5.1", "127.0.5.2"} {
		s, err := pretend.SSH(h+":20022", pretend.Machine{Hostname: []string{"found1", "found2"}[i], Serial: "F" + h, User: "root", Password: "right"})
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
	}
	l.api("POST", "/credentials", obj{"name": "rack root", "kind": "ssh_password", "username": "root", "secret": "right"})
	do("start_scan", obj{"targets": "192.0.2.0/24", "dry_run": true}, `"addresses":254`)
	do("start_scan", obj{"targets": "127.0.5.1-3", "ssh": true, "ssh_port": 20022, "ssh_credential": "Rack root"}, `"found1"`, `"found2"`, `"total":2`)
	text = do("get_scan", obj{"state": "new"}, `"total":2`)
	do("add_found", obj{"items": []obj{{"ssh": in(t, text, "items", 0, "ssh", "id"), "name": "first"}}, "dry_run": true}, `"dry_run":true`)
	do("add_found", obj{"all_new": true, "tags": []string{"found"}, "role": "Compute"}, `"added":2`)
	do("set_credential", obj{"devices": []string{"found1", "found2"}, "way": "ssh", "credential": "Rack root"}, `"devices":2`)
	do("set_credential", obj{"devices": []string{"found1", "found2"}, "way": "ssh", "by_rules": true}, `"changed":2`)
	do("set_credential", obj{"devices": []string{"found1"}, "way": "ssh", "credential": "Rack root"}, `"changed":1`)
	do("list_devices", obj{"tag": "found"}, `"found1"`, `"found2"`)

	// The installation.
	do("list_audit", obj{"query": "gpu-new", "since": "1d"}, `"gpu-new`)
	do("list_audit", obj{"user": "the.operator", "entity": "device", "limit": 2}, `"the.operator (token test)"`, `"next":{"before":`)
	do("list_users", nil, `"the.viewer"`)
	do("get_settings", obj{"query": "power"}, `"power.role"`)
	do("make_backup", nil, `"made"`)
	do("list_backups", nil, `"total":1`)
	// The tests' server has its data in a file, which has one server and no list.
	do("list_servers", nil, `"total":0`)

	// Warranties, the models' days and the spare parts.
	do("list_devices", obj{"warranty_within": 90, "sort": "warranty"}, `"st01"`)
	do("update_devices", obj{"devices": []string{"gpu-new"}, "warranty_ends": "2027-01-15", "support_number": "ESC-9"}, `"gpu-new"`)
	do("get_device", obj{"device": "gpu-new"}, `"2027-01-15"`)
	// The devices of a month, as a column of the chart of warranties leads to them.
	if text := do("list_devices", obj{"warranty_month": "2027-01"}, `"gpu-new"`); strings.Contains(do("list_devices", obj{"warranty_month": "2027-02"}), `"gpu-new"`) {
		t.Errorf("gpu-new is listed in another month: %s", text)
	}
	l.fails(viewer, "list_devices", obj{"warranty_month": "2027-13"}, "warranty_month")
	do("list_models", obj{"query": "ex-1100"}, `"EX-1100"`, `"end_of_support":`)
	do("update_model", obj{"model": "EX-1100", "end_of_support": ""}, `"EX-1100"`)
	// What is entered of a model stays when one thing of it changes, and goes into the devices that lack it.
	do("update_model", obj{"model": "EX-1100", "weight_kg": 17.5, "ports": []obj{{"group": "network", "names": "Port [1-2]"}}}, `"weight_kg":17.5`)
	do("update_model", obj{"model": "ex-1100", "max_watts": 450}, `"weight_kg":17.5`, `"max_watts":450`, `Port [1-2]`)
	do("fill_model_devices", obj{"model": "EX-1100", "fields": []string{"weight"}, "dry_run": true}, `"bastion"`, `"to":"17.5"`)
	do("fill_model_devices", obj{"model": "EX-1100", "fields": []string{"weight"}}, `"bastion"`)
	do("get_device", obj{"device": "bastion"}, `17.5`)
	do("list_models", obj{"query": "ex-1100", "gaps": true}, `"total":`)
	do("get_model", obj{"model": "PowerEdge R760", "manufacturer": "Dell Inc."}, `"height_u":2`, `"library"`, `"Gig-E [1-2]"`)
	do("get_model", obj{"model": "R760", "manufacturer": "Dell"}, `"likely"`, `"PowerEdge R760"`)
	do("list_models", obj{"query": "r760", "library": true, "limit": 1}, `"PowerEdge R760"`, `"next"`)
	do("add_devices", obj{"items": []obj{{"name": "r760-a", "model": "PowerEdge R760", "manufacturer": "Dell"}}}, `"added":1`)
	do("get_device", obj{"device": "r760-a"}, `25.1`)
	do("list_devices", obj{"support_ended": true}, `"total":0`)
	// The versions of the firmware of each model, the devices with them, and the one that is wanted.
	do("list_firmware", obj{"part": "bmc", "query": "ex-2200"}, `"version":"1.21.4"`, `"wanted":true`, `"baseline":{`, `"firmware":"1.21.4"`)
	l.fails(viewer, "list_firmware", obj{"device": "cn001"}, "say devices too")
	do("list_firmware", obj{"devices": true, "device": "cn001"}, `"part":"bios"`, `"part":"bmc"`, `"baseline":"1.21.4"`)
	l.fails(operator, "save_firmware_baseline", obj{"part": "bios", "model": "EX-2200"}, "needs its version")
	l.fails(operator, "save_firmware_baseline", obj{"part": "bios", "model": "EX-2201", "firmware": "1"}, "No bios of the model EX-2201")
	// One that no machine has yet, and every machine is to be told of.
	do("save_firmware_baseline", obj{"part": "bios", "model": "ex-2200", "firmware": "2.9.0", "note": "for the fans"}, `"model":"EX-2200"`, `"firmware":"2.9.0"`, `"rule":"least"`, `"tell":false`)
	do("save_firmware_baseline", obj{"part": "bios", "model": "EX-2200", "rule": "exact", "tell": true}, `"firmware":"2.9.0"`, `"rule":"exact"`, `"note":"for the fans"`, `"tell":true`)
	do("list_firmware", obj{"devices": true, "part": "bios", "model": "EX-2200", "differ": true, "limit": 1}, `"baseline":"2.9.0"`, `"differs":true`, `"next"`)
	do("list_firmware", obj{"part": "bios", "differ": true}, `"total":1`)
	do("list_issues", obj{"code": "life.firmware"}, `2.9.0`)
	do("save_firmware_baseline", obj{"part": "bios", "model": "EX-2200", "forget": true}, `"forgotten":`)
	do("list_issues", obj{"code": "life.firmware"}, `"total":0`)
	l.fails(operator, "save_firmware_baseline", obj{"part": "bios", "model": "EX-2200", "forget": true}, "has no baseline")
	// What labels look like, one more, and labels for some things.
	do("list_label_templates", obj{"for": "rack"}, `"key":"rack-sign"`, `"{height}"`)
	l.fails(operator, "save_label_template", obj{"name": "Short", "lines": []obj{{"text": "{nmae}"}}}, "has no field {nmae}")
	do("save_label_template", obj{"name": "Short", "like": "device-asset", "lines": []obj{{"text": "{name}", "size": "large", "bold": true}}}, `"barcode":"{asset_tag}"`, `"width_mm":62`)
	do("save_label_template", obj{"name": "short", "barcode": "", "qr": "{page}", "standard": true}, `"qr":"{page}"`, `"standard":true`, `"size":"large"`)
	do("print_labels", obj{"devices": []string{"cn001"}, "racks": []string{"A01"}}, `"lines":["cn001"]`, `"codes":["/devices/`, `"open":"/labels?rack=`)
	l.fails(operator, "print_labels", obj{}, "Say what the labels are for")
	l.fails(operator, "print_labels", obj{"devices": []string{"cn001"}, "printer": "Hall A"}, "Hall A")
	printer, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = printer.Close() }()
	go func() {
		if c, err := printer.Accept(); err == nil {
			_, _ = io.Copy(io.Discard, c)
			_ = c.Close()
		}
	}()
	l.api("POST", "/label-printers", obj{"name": "Hall A", "address": printer.Addr().String()})
	do("list_label_templates", nil, `"printers":["Hall A"]`, `"{there_port}"`)
	do("print_labels", obj{"devices": []string{"cn001", "cn002"}, "template": []string{"device-small"}, "printer": "hall a", "copies": 2}, `"printed":4`, `"printer":"Hall A"`)
	do("save_label_template", obj{"name": "Short", "delete": true}, `"deleted":"Short"`)
	// The custom fields of the example, one more, and the devices and racks by them.
	do("list_fields", nil, `"key":"cost_center"`, `"Public","Internal","Confidential"`)
	l.fails(operator, "save_field", obj{"key": "owner"}, "admin")
	do("save_field", obj{"key": "owner", "name": "Owner", "kind": "choice", "choices": []string{"Ops", "Research"}, "targets": []string{"device", "rack"}}, `"added"`, `"Research"`)
	do("update_devices", obj{"devices": []string{"cn001", "cn002"}, "fields": obj{"owner": "Ops"}}, `"changed":2`, `"owner":"Ops"`, `"cost_center":"CC-1200"`)
	do("update_devices", obj{"devices": []string{"cn001"}, "serial": "SN-NEW-1", "fields": obj{"owner": "Research", "security": nil}}, `"owner":"Research"`, `"cost_center":"CC-1200"`)
	l.fails(operator, "update_devices", obj{"devices": []string{"cn001"}, "fields": obj{"owner": "Nobody"}}, "Owner takes one of: Ops, Research")
	do("save_field", obj{"key": "owner", "rename": obj{"Ops": "Operations"}}, `"Operations","Research"`)
	do("list_devices", obj{"field": []string{"owner=operations"}}, `"total":1`, `"cn002"`)
	do("list_devices", obj{"field": []string{"security="}, "kind": []string{"server"}, "sort": "-field.cost_center", "limit": 1}, `"next"`)
	do("update_racks", obj{"racks": []string{"A01"}, "fields": obj{"owner": "Research"}}, `"owner":"Research"`, `"cost_center":"CC-1000"`)
	do("list_racks", obj{"field": []string{"owner=Research"}}, `"total":1`, `"A01"`)
	do("get_rack", obj{"rack": "A01"}, `"owner":"Research"`)
	l.fails(admin, "delete_field", obj{"field": "Owner"}, "2 devices and 1 rack")
	do("delete_field", obj{"field": "Owner", "with_values": true}, `"deleted":"Owner"`)
	l.fails(viewer, "list_devices", obj{"field": []string{"owner=Ops"}}, "no custom field with the key")
	do("list_spares", obj{"low": true}, `"NVMe drive 3.84 TB"`)
	do("save_spare", obj{"name": "Rail kit", "room": "Hall B", "quantity": 2, "minimum": 1}, `"Rail kit"`)
	do("move_spares", obj{"name": "Rail kit", "way": "take", "count": 2, "device": "gpu-new", "note": "new rails"}, `"quantity":0`)
	do("move_spares", obj{"name": "rail kit", "way": "put"}, `"quantity":1`)
	do("list_spares", obj{"moves": true, "device": "gpu-new"}, `"way":"take"`, `"note":"new rails"`, `"device_name":"gpu-new"`)
	do("list_spares", obj{"moves": true, "query": "Rail kit"}, `"way":"put"`)
	l.fails(viewer, "list_spares", obj{"device": "gpu-new"}, "say moves too")
	l.fails(operator, "move_spares", obj{"name": "Rail kit", "way": "take", "count": 5}, "fewer than 5")
	do("delete_spare", obj{"name": "Rail kit"}, `"Rail kit"`)

	// Parts that go back to their maker, and devices that leave.
	do("list_parts", obj{"device": "st01"}, `"kind":"disk"`, `"serial":`)
	do("save_spare", obj{"name": "SSD for returns", "room": "Hall A", "quantity": 2})
	text = do("add_rma", obj{"vendor": "Example", "device": "gpu-new", "serials": []string{"PART-1"}, "fault": "Predicted to fail", "spare": "SSD for returns"}, `"stage":"draft"`, `"serial":"PART-1"`, `"device_name":"gpu-new"`)
	var made struct{ Name string }
	if err := json.Unmarshal([]byte(text), &made); err != nil || !strings.HasPrefix(made.Name, "Example #") {
		t.Fatalf("%v: %s", err, text)
	}
	do("step_rma", obj{"rma": made.Name, "note": "x"}, `"text":"x"`)
	do("step_rma", obj{"rma": made.Name, "step": "requested", "case_number": "SR-900"}, `"next":"approved"`)
	do("step_rma", obj{"rma": "sr-900", "step": "approved", "return_due": "2020-01-31", "rma_number": "R-900"}, `"next":"received"`, `"late":true`)
	do("list_rmas", obj{"state": "late", "query": "part-1"}, `"rma_number":"R-900"`)
	do("step_rma", obj{"rma": "R-900", "step": "received", "new_serials": []string{"PART-2"}, "put_spares": true}, `"new_serial":"PART-2"`)
	do("list_spares", obj{"query": "SSD for returns"}, `"quantity":2`)
	do("list_rmas", obj{"rma": "R-900"}, `"notes":`, `"stage":"received"`)
	l.fails(operator, "step_rma", obj{"rma": "R-900"}, "Say which step")
	l.fails(viewer, "list_rmas", obj{"rma": "R-901"}, "R-901")
	do("add_disposals", obj{"devices": []string{"st01"}, "receiver": "A recycler", "planned_on": "2027-05-31"}, `"name":"st01"`, `"unerased":`)
	l.fails(operator, "add_disposals", obj{"devices": []string{"st01"}}, "to leave already")
	do("erase_disks", obj{"disposal": "ST01", "erased": "crypto", "by": "Kim"}, `"erased":"crypto"`, `"unerased":0`)
	l.fails(operator, "erase_disks", obj{"disposal": "st01", "erased": "wiped", "serials": []string{"no such"}}, "no disk no such")
	do("list_disposals", obj{"state": "open", "query": "recycler"}, `"name":"st01"`)
	do("finish_disposals", obj{"disposals": []string{"st01"}, "document": "D-1"}, `"document":"D-1"`)
	do("list_disposals", obj{"disposal": "st01"}, `"disks":`, `"done_on":`)
	do("list_disposals", obj{"from": "2020-01-01", "query": "st01"}, `"total":1`)
	do("list_disposals", obj{"to": "2020-01-01", "query": "st01"}, `"total":0`)
	l.fails(viewer, "get_device", obj{"device": "st01"}, `st01`)

	do("delete_devices", obj{"devices": []string{"gpu-new"}})
	l.fails(viewer, "get_device", obj{"device": "gpu-new"}, `gpu-new`)

	// What went wrong, why, and what is done about it: one of the example, and one that is written down.
	do("list_rcas", obj{"state": "late"}, `"Rack A04 was cut off when its switch failed"`, `"total":1`)
	do("get_rca", obj{"rca": "rack a04 was cut off when its switch failed", "marked": true}, `"role":"root"`, `The switch has no light on`, `"kind":"issue_opened"`)
	var hangs struct{ Items []struct{ ID int64 } }
	if text := do("list_issues", obj{"device": "cn019", "code": "ssh"}); json.Unmarshal([]byte(text), &hangs) != nil || len(hangs.Items) != 1 {
		t.Fatalf("the issue of cn019: %s", text)
	}
	hang := []int64{hangs.Items[0].ID}
	do("suggest_rca", obj{"issues": hang}, `"cn019"`, `"severity":`)
	l.fails(operator, "add_rca", obj{"title": "x"}, "Say which issues")
	do("add_rca", obj{"title": "cn019 hangs", "issues": hang, "summary": "It does not answer.", "causes": []obj{{"text": "Its kernel", "kind": "software", "whys": []string{"It hung"}}}}, `"title":"cn019 hangs"`, `"state":"draft"`, `"kind":"issue_opened"`)
	do("update_rca", obj{"rca": "CN019 hangs", "state": "review", "devices_add": []string{"cn020"}, "actions": []obj{{"text": "Update the kernel", "due_on": "2020-01-31"}}}, `"state":"review"`, `"late":1`, `"Its kernel"`, `"devices":2`)
	do("edit_rca_timeline", obj{"rca": "cn019 hangs", "note": "Looked at it", "at": "1h"}, `"written":true`)
	l.fails(operator, "edit_rca_timeline", obj{"rca": "cn019 hangs"}, "Give a note")
	var lines struct {
		Items []struct {
			ID   int64
			Kind string
		}
	}
	if text := do("get_rca", obj{"rca": "cn019 hangs"}, `"Looked at it"`); json.Unmarshal([]byte(text), &lines) != nil || len(lines.Items) < 2 {
		t.Fatalf("its timeline: %s", text)
	}
	for _, e := range lines.Items {
		if e.Kind == "issue_opened" {
			do("edit_rca_timeline", obj{"rca": "cn019 hangs", "mark": []int64{e.ID}}, `"marked":1`)
			do("get_rca", obj{"rca": "cn019 hangs", "marked": true}, `"pinned":true`)
			do("edit_rca_timeline", obj{"rca": "cn019 hangs", "hide": []int64{e.ID}}, `"hidden":1`)
		}
	}
	do("list_rca_actions", obj{"state": "late", "query": "kernel"}, `"Update the kernel"`, `"total":1`)
	do("step_rca_action", obj{"rca": "cn019 hangs", "nr": 1, "done": true}, `"done_on":`, `"open":0`)
	l.fails(operator, "step_rca_action", obj{"rca": "cn019 hangs", "nr": 7, "done": true}, "It has 1 actions")
	do("analyze_rcas", obj{"months": 12}, `"reports":5`, `"repeats":`)

	// The general ones.
	do("api_search", obj{"query": "room picture"}, `"getRoomPicture"`)
	do("api_describe", obj{"operation": "createDevice"}, `"position_u"`, `"role":"operator"`)
	do("api_call", obj{"operation": "listSites"}, `"Example campus"`)

	// A gateway, with a path that begins at it. Its token is not for a conversation.
	l.fails(operator, "save_gateway", obj{"gateway": "Busan"}, "admin")
	do("save_gateway", obj{"gateway": "Busan", "description": "by the sea", "access_path": "to Busan"}, `"added"`, `"access_path":{"id":`, "dcimsum gateways token Busan")
	do("save_gateway", obj{"gateway": "busan", "keep_reading": true}, `"changed"`, `"by the sea"`, `"keep_reading":true`)
	do("list_gateways", nil, `"total":1`, `"name":"Busan"`, `"linked":false`)
	l.fails(admin, "api_call", obj{"operation": "createGatewayToken", "path": obj{"id": 1}}, "its answer is a token")
	// The devices behind it, whose BMCs have a way of their own.
	some := []string{"gpu01", "gpu02"}
	do("list_devices", obj{"gateway": "Busan"}, `"total":0`)
	do("update_devices", obj{"devices": some, "access_path": "to Busan"}, `"changed":2`)
	do("update_devices", obj{"devices": some[:1], "bmc_access_path": "to Busan", "access_path": ""}, `"changed":1`)
	do("list_devices", obj{"gateway": "Busan"}, `"total":2`)
	// Which paths there are is for operators.
	l.fails(viewer, "list_devices", obj{"access_path": "to Busan"}, `"status":403`)
	if out, failed := l.tool(operator, "list_devices", obj{"access_path": "to Busan"}); failed || !strings.Contains(out, `"total":2`) {
		t.Errorf("the devices on a path: %s", out)
	}
	l.fails(admin, "list_devices", obj{"gateway": "Ulsan"}, "Ulsan")
	l.fails(admin, "delete_gateway", obj{"gateway": "Busan"}, "still begin at this gateway", "to Busan", "access_path")
	do("update_devices", obj{"devices": some, "bmc_access_path": "", "access_path": ""}, `"changed":2`)
	do("list_devices", obj{"gateway": "Busan"}, `"total":0`)
	do("delete_gateway", obj{"gateway": "Busan"}, `"deleted":"Busan"`)
	l.fails(admin, "list_devices", obj{"access_path": "to Busan"}, "to Busan")
	do("save_gateway", obj{"gateway": "Alone"}, `"added"`)
	do("delete_gateway", obj{"gateway": "Alone"}, `"deleted":"Alone"`)

	// An openDCIM, stored with its key. Last: its racks have the names of the example's.
	od := opendcimtest.Serve(t, opendcimtest.APIKeys)
	do("list_opendcims", nil, `"total":0`)
	l.api("POST", "/opendcims", obj{"name": "North", "url": od.URL, "auth": "key", "user": opendcimtest.User, "secret": opendcimtest.Key})
	do("list_opendcims", nil, `"name":"North"`, `"has_secret":true`)
	do("preview_opendcim", nil, `"opendcim":"North"`, `"would"`, `"applied":false`, `"problems_total":1`, `NRTH-R660-01 (id 14)`, `"devices":19`)
	do("import_opendcim", obj{"opendcim": "north", "skip_problems": true}, `"did"`, `"applied":true`, `"left_out_total":1`, `"notes_total":8`)
	do("get_device", obj{"device": "NRTH-SW01"}, `"rack_name":"A01"`)
	l.fails(admin, "import_opendcim", obj{"opendcim": "other"}, "There is no stored openDCIM")
	l.fails(operator, "list_opendcims", nil, `"status":403`)
	l.fails(operator, "import_opendcim", nil, `"status":403`)

	for _, tool := range l.mcp.tools {
		if _, ok := used[tool.Name]; !ok {
			t.Errorf("%s was not tried", tool.Name)
		} else if used[tool.Name] != tool.role {
			t.Errorf("%s says it needs the %s role, and its operations need %s", tool.Name, tool.role, used[tool.Name])
		}
	}
}

// inPath is a value in the path of an operation.
var inPath = regexp.MustCompile(`\{[^}]+\}`)

// rank orders the roles.
func rank(role string) int { return map[string]int{viewer: 1, operator: 2, admin: 3}[role] }

// doc is the description of the API as the tools read it.
func (l *lab) doc() *apiDoc {
	l.t.Helper()
	doc, err := (&catalog{}).load(l.t.Context(), &call{api: l.remote(admin)})
	if err != nil {
		l.t.Fatal(err)
	}
	return doc
}

// roleOf finds the operation of a request and gives the role it needs.
func (d *apiDoc) roleOf(t *testing.T, method, path string) string {
	t.Helper()
	best := ""
	role := ""
	for _, o := range d.ops {
		if o.Method != method {
			continue
		}
		if o.Path == path {
			return o.Role
		}
		p := inPath.ReplaceAllString(o.Path, "[^/]+")
		if regexp.MustCompile("^"+p+"$").MatchString(path) && len(o.Path) > len(best) {
			best, role = o.Path, o.Role
		}
	}
	if best == "" && path != "/openapi.json" {
		t.Errorf("no operation is %s %s", method, path)
	}
	return role
}
