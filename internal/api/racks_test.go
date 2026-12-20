package api

import (
	"fmt"
	"strings"
	"testing"
)

// rackOfTwo is a plan with two servers in A01, at units 1 and 2, and a third in no rack.
func rackOfTwo(t *testing.T) *client {
	a := newEnv(t).setup()
	planOf(a)
	for i, name := range []string{"web-01", "web-02"} {
		a.do("POST", "/devices", map[string]any{"name": name, "kind": "server", "status": "active", "rack_id": 1, "position_u": i + 1}).want(t, 201)
	}
	a.do("POST", "/devices", map[string]any{"name": "spare", "kind": "server", "status": "staged"}).want(t, 201)
	return a
}

// Devices are moved together and back, with one entry in the log for the move, and a move that
// cannot be made names what is in the way.
func TestMoveAndBack(t *testing.T) {
	a := rackOfTwo(t)
	r := a.do("POST", "/devices/move", map[string]any{"items": []map[string]any{
		{"id": 1, "version": 1, "rack_id": 2, "position_u": 10},
		{"id": 3, "version": 1, "rack_id": 2, "position_u": 11, "bays": 2, "bay": 2},
	}}).want(t, 200)
	items := r.body["items"].([]any)
	if d := items[1].(map[string]any); d["rack_name"] != "A02" || d["position_u"] != float64(11) || d["bays"] != float64(2) || d["bay"] != float64(2) || d["version"] != float64(2) {
		t.Errorf("the device put in the rack: %v", d)
	}
	rec := a.do("GET", "/audit?limit=1", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)
	if rec["action"] != "device.move" || rec["summary"] != "2 devices: web-01, spare" {
		t.Errorf("the record: %v", rec)
	}
	// From a version that is gone, and over another device: nothing moves.
	a.do("POST", "/devices/move", map[string]any{"items": []map[string]any{{"id": 1, "version": 1, "rack_id": 1, "position_u": 5}}}).want(t, 409, "version_conflict")
	r = a.do("POST", "/devices/move", map[string]any{"items": []map[string]any{{"id": 1, "version": 2, "rack_id": 1, "position_u": 2}}}).want(t, 409, "overlap")
	if b := r.body["blockers"].([]any)[0].(map[string]any); b["name"] != "web-02" {
		t.Errorf("in the way: %v", b)
	}
	if f := r.body["fields"].([]any)[0].(map[string]any); f["field"] != "items[0].position_u" {
		t.Errorf("the field: %v", f)
	}
	a.do("POST", "/devices/move", map[string]any{"items": []map[string]any{{"id": 1, "version": 2}, {"id": 1, "version": 2}}}).want(t, 422, "invalid")
	// Back where they were: one to its unit, one out of every rack.
	a.do("POST", "/devices/move", map[string]any{"items": []map[string]any{
		{"id": 1, "version": 2, "rack_id": 1, "position_u": 1}, {"id": 3, "version": 2, "rack_id": nil, "position_u": nil, "bays": 1, "bay": 1},
	}}).want(t, 200)
	if d := a.do("GET", "/devices/3", nil).want(t, 200).body; d["rack_id"] != nil || d["position_u"] != nil || d["bays"] != float64(1) {
		t.Errorf("back out of the rack: %v", d)
	}
}

// One request takes 500 devices, and refuses one more before anything is made or moved.
func TestMostInOneRequest(t *testing.T) {
	a := rackOfTwo(t)
	made, moved := []map[string]any{}, []map[string]any{}
	for n := range 501 {
		made = append(made, map[string]any{"name": fmt.Sprintf("n%03d", n), "kind": "server"})
		moved = append(moved, map[string]any{"id": n + 1, "version": 1})
	}
	a.do("POST", "/devices/batch", map[string]any{"items": made}).want(t, 422, "invalid")
	a.do("POST", "/devices/move", map[string]any{"items": moved}).want(t, 422, "invalid")
	if n := a.do("GET", "/devices", nil).want(t, 200).body["total"]; n != float64(3) {
		t.Errorf("%v devices after a refused list", n)
	}
	a.do("POST", "/devices/batch", map[string]any{"items": made[:500]}).want(t, 201)
}

// Many devices are created in one request, each with the defaults a device added alone has, and
// none when one of them cannot be.
func TestCreateMany(t *testing.T) {
	a := rackOfTwo(t)
	node := func(n, pos int, more map[string]any) map[string]any {
		d := map[string]any{"name": fmt.Sprintf("cn%02d", n), "kind": "server", "status": "planned", "rack_id": 1, "position_u": pos, "height_u": 2, "bays": 4, "bay": n}
		for k, v := range more {
			d[k] = v
		}
		return d
	}
	r := a.do("POST", "/devices/batch", map[string]any{"items": []any{node(1, 10, nil), node(2, 10, map[string]any{"name": "web-02"})}}).want(t, 409, "taken")
	if f := r.body["fields"].([]any)[0].(map[string]any); f["field"] != "items[1].name" {
		t.Errorf("the field: %v", f)
	}
	if n := a.do("GET", "/devices", nil).want(t, 200).body["total"]; n != float64(3) {
		t.Errorf("%v devices after a refused list", n)
	}
	r = a.do("POST", "/devices/batch", map[string]any{"items": []any{node(1, 10, nil), node(2, 10, map[string]any{"collect_enabled": false}), node(3, 10, nil), node(4, 10, nil)}}).want(t, 201)
	items := r.body["items"].([]any)
	if len(items) != 4 {
		t.Fatalf("%d devices", len(items))
	}
	if d := items[0].(map[string]any); d["full_depth"] != true || d["collect_enabled"] != true || d["bay"] != float64(1) {
		t.Errorf("the defaults of a device of a list: %v", d)
	}
	if d := items[1].(map[string]any); d["collect_enabled"] != false {
		t.Errorf("a switch that was turned off: %v", d)
	}
}

// A rack is copied with the devices named, and its list says what its devices say together.
// Racks added without a place go on beside the last one, and in a room without any from its corner.
func TestAddRacksWhereThereIsFloor(t *testing.T) {
	a := rackOfTwo(t)
	was := a.do("GET", "/racks", nil).want(t, 200).body["items"].([]any)
	last := was[len(was)-1].(map[string]any)
	made := a.do("POST", "/rooms/1/racks", map[string]any{"names": []string{"B01", "B02"}, "height_u": 24}).want(t, 201).body["items"].([]any)
	x := last["x_mm"].(float64)
	for i, v := range made {
		k := v.(map[string]any)
		if k["height_u"] != float64(24) || k["width_mm"] != last["width_mm"] || k["y_mm"] != last["y_mm"] || k["x_mm"] != x+float64(600*(i+1)) || k["status"] != "active" {
			t.Errorf("rack %d after one at %v: %v", i+1, x, k)
		}
	}
	// All of them or none, and which name was taken.
	r := a.do("POST", "/rooms/1/racks", map[string]any{"names": []string{"B03", "B01"}}).want(t, 409, "taken")
	if f := r.body["fields"].([]any)[0].(map[string]any); f["field"] != "names[1]" {
		t.Errorf("the field: %v", f)
	}
	if n := len(a.do("GET", "/racks", nil).want(t, 200).body["items"].([]any)); n != len(was)+2 {
		t.Errorf("%d racks", n)
	}
	room := a.do("POST", "/rooms", map[string]any{"site_id": 1, "name": "Small", "width_mm": 2400, "depth_mm": 2400}).want(t, 201).body["id"]
	path := fmt.Sprintf("/rooms/%v/racks", room)
	first := a.do("POST", path, map[string]any{"names": []string{"S1"}}).want(t, 201).body["items"].([]any)[0].(map[string]any)
	if first["x_mm"] != float64(600) || first["height_u"] != float64(42) {
		t.Errorf("the first of a room: %v", first)
	}
	a.do("POST", path, map[string]any{"names": []string{"S2", "S3", "S4", "S5", "S6", "S7", "S8", "S9"}}).want(t, 422, "no_place")
	a.do("POST", "/rooms/99/racks", map[string]any{"names": []string{"X"}}).want(t, 404, "not_found")
	a.do("POST", path, map[string]any{"names": []string{""}}).want(t, 422, "invalid")
}

func TestCopyRackAndStats(t *testing.T) {
	a := rackOfTwo(t)
	r := a.do("POST", "/racks/1/copy", map[string]any{"name": "A03", "devices": []map[string]any{{"id": 1, "name": "web-11"}}}).want(t, 201)
	if k := r.body["rack"].(map[string]any); k["name"] != "A03" || k["devices"] != float64(1) || k["x_mm"] != float64(1200) {
		t.Errorf("the copy: %v", k)
	}
	a.do("POST", "/racks/1/copy", map[string]any{"name": "A03"}).want(t, 409, "taken")
	r = a.do("POST", "/racks/1/copy", map[string]any{"name": "A04", "devices": []map[string]any{{"id": 3, "name": "x"}}}).want(t, 422, "invalid")
	if f := r.body["fields"].([]any)[0].(map[string]any); f["field"] != "devices[0].id" {
		t.Errorf("the field: %v", f)
	}
	list := a.do("GET", "/racks?stats=true", nil).want(t, 200).body["items"].([]any)
	for _, k := range list {
		if st, ok := k.(map[string]any)["stats"].(map[string]any); !ok || st["power_w"] != nil || st["drift"] != float64(0) {
			t.Errorf("the stats: %v", k)
		}
	}
	if _, ok := a.do("GET", "/racks", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)["stats"]; ok {
		t.Error("a list asked for without stats has them")
	}
	if n := len(a.do("GET", "/racks/1/uplinks", nil).want(t, 200).body["items"].([]any)); n != 0 {
		t.Errorf("%d uplinks of a rack without cables", n)
	}
	a.do("GET", "/racks/9/uplinks", nil).want(t, 404, "not_found")
	img := a.do("GET", "/racks/1/image?lang=ko", nil).want(t, 200)
	if !strings.Contains(string(img.raw), "web-02") || !strings.Contains(string(img.raw), "앞면") {
		t.Errorf("the drawing: %.200s", img.raw)
	}
}
