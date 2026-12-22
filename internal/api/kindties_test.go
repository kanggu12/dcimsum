package api

import (
	"testing"
)

// A device that becomes another kind lets go of what only its old kind is held to: a PDU of its
// circuit, a UPS of the object that stands for it on the plan. Each is in the audit log, and the
// installation still goes out in a file that another takes in.
func TestKindLetsGoOfItsTies(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	planOf(a)
	a.do("POST", "/power/panels", map[string]any{"room_id": 1, "name": "PP-A"}).want(t, 201)
	a.do("POST", "/power/circuits", map[string]any{"panel_id": 1, "name": "A-1", "volts": 230, "amps": 16}).want(t, 201)
	body := func(name, kind string) map[string]any { return map[string]any{"name": name, "kind": kind} }
	a.do("POST", "/devices", body("thing", "pdu")).want(t, 201)
	a.do("POST", "/devices", body("ups-1", "ups")).want(t, 201)
	a.do("PUT", "/devices/1/circuit", map[string]any{"circuit_id": 1}).want(t, 204)
	a.do("PUT", "/devices/2/circuit", map[string]any{"circuit_id": 1}).want(t, 204)
	object := map[string]any{"room_id": 1, "kind": "ups", "label": "UPS", "x_mm": 3000, "y_mm": 3000, "w_mm": 600, "d_mm": 600, "device_id": 2}
	a.do("POST", "/room-objects", object).want(t, 201)

	a.do("PUT", "/devices/1", body("thing", "server"), "If-Match", `"1"`).want(t, 200)
	// A UPS and a PDU both hang on circuits: only the object goes.
	a.do("PUT", "/devices/2", body("ups-1", "pdu"), "If-Match", `"1"`).want(t, 200)
	pdus := a.do("GET", "/power/circuits/1", nil).want(t, 200).body["pdus"].([]any)
	if len(pdus) != 1 || pdus[0].(map[string]any)["name"] != "ups-1" {
		t.Fatalf("the circuit has %v", pdus)
	}
	objects := a.do("GET", "/room-objects?room_id=1", nil).want(t, 200).body["items"].([]any)
	o := objects[len(objects)-1].(map[string]any)
	if o["device_id"] != nil || o["version"] != float64(2) {
		t.Fatalf("the object stands for %v at version %v", o["device_id"], o["version"])
	}
	seen := map[string]bool{}
	for _, x := range a.do("GET", "/audit?limit=6", nil).want(t, 200).body["items"].([]any) {
		seen[x.(map[string]any)["action"].(string)] = true
	}
	if !seen["device.circuit"] || !seen["room_object.update"] || !seen["device.update"] {
		t.Fatalf("the audit log has %v", seen)
	}
	// The object is changed again, which its device of another kind had stopped.
	object["label"], object["device_id"] = "UPS 1", nil
	a.do("PUT", "/room-objects/"+itoa(int(o["id"].(float64))), object, "If-Match", `"2"`).want(t, 200)
	// The file of it is taken in by an empty installation, whole.
	doc := a.do("GET", "/export", nil).want(t, 200).body
	b := newEnv(t).setup()
	if r := b.do("POST", "/import", doc).want(t, 200); r.body["applied"] != true {
		t.Fatalf("%s", r.raw)
	}
	// And a file that makes the PDU another kind lets go of its circuit there too.
	for _, d := range doc["devices"].([]any) {
		if d := d.(map[string]any); d["name"] == "ups-1" {
			d["kind"] = "other"
		}
	}
	for _, c := range doc["power_circuits"].([]any) {
		delete(c.(map[string]any), "pdus")
	}
	if r := b.do("POST", "/import?mode=update", doc).want(t, 200); r.body["applied"] != true {
		t.Fatalf("%s", r.raw)
	}
	if pdus := b.do("GET", "/power/circuits/1", nil).want(t, 200).body["pdus"].([]any); len(pdus) != 0 {
		t.Fatalf("after the file the circuit has %v", pdus)
	}
}
