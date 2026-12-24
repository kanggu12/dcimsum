package api

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The list of models, one of them whole, the library, and what is known put into the devices that lack it.
func TestModels(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	v := e.user(a, "vera", "viewer")
	o := e.user(a, "otto", "operator")
	for i := range 3 {
		o.do("POST", "/devices", map[string]any{"name": fmt.Sprintf("srv%d", i+1), "kind": "server", "recorded_manufacturer": "Dell", "recorded_model": "PowerEdge R640"}).want(t, 201)
	}
	// A viewer reads what is known: the library's, as nobody entered anything.
	r := v.do("GET", "/device-models/facts?manufacturer=Dell+Inc.&model=PowerEdge+R640", nil).want(t, 200)
	if r.body["weight_kg"] != 29.0 || r.body["height_u"] != 1.0 || r.body["max_watts"] != 750.0 || r.body["devices"] != 3.0 || r.body["from"].(map[string]any)["weight_kg"] != "library" {
		t.Errorf("%s", r.raw)
	}
	if n := len(r.body["ports"].([]any)); n != 4 {
		t.Errorf("%d lines of ports: %s", n, r.raw)
	}
	v.do("GET", "/device-models/facts?manufacturer=Dell", nil).want(t, 422)
	// The list has it, narrowed by words, by kind and by what its devices lack.
	for q, want := range map[string]float64{"": 1, "?q=r640+dell": 1, "?q=r650": 0, "?kind=server": 1, "?kind=pdu": 0, "?gaps=true": 1, "?seen=true": 1} {
		if n := v.do("GET", "/device-models"+q, nil).want(t, 200).body["total"]; n != want {
			t.Errorf("%q: %v models, want %v", q, n, want)
		}
	}
	// The library by a few letters.
	r = v.do("GET", "/device-models/library?q=r760&limit=2", nil).want(t, 200)
	if items := r.body["items"].([]any); len(items) != 2 || items[0].(map[string]any)["model"] != "PowerEdge R760" || items[0].(map[string]any)["ports"] != nil {
		t.Errorf("%s", r.raw)
	}
	if n := v.do("GET", "/device-models/makers", nil).want(t, 200).body["total"].(float64); n < 200 {
		t.Errorf("%v makers", n)
	}

	fill := map[string]any{"manufacturer": "Dell", "model": "PowerEdge R640", "fields": []string{"weight", "inlets"}, "dry_run": true}
	v.do("POST", "/device-models/fill", fill).want(t, 403)
	look := o.do("POST", "/device-models/fill", fill).want(t, 200)
	items := look.body["items"].([]any)
	if len(items) != 3 {
		t.Fatalf("%s", look.raw)
	}
	weight := func(id int) any {
		return v.do("GET", fmt.Sprintf("/devices/%d", id), nil).want(t, 200).body["weight_kg"]
	}
	if weight(1) != nil {
		t.Error("a look at it changed a device")
	}
	// Two of the three that were looked at, as they were then; one of them changed since.
	two := []any{}
	for _, x := range items[:2] {
		x := x.(map[string]any)
		two = append(two, map[string]any{"id": x["id"], "version": x["version"]})
	}
	fill["items"], fill["dry_run"] = two, false
	d := o.do("GET", "/devices/2", nil).want(t, 200)
	changed := map[string]any{"name": "srv2", "kind": "server", "description": "moved on", "recorded_manufacturer": "Dell", "recorded_model": "PowerEdge R640"}
	o.do("PUT", "/devices/2", changed, "If-Match", d.header.Get("ETag")).want(t, 200)
	if r := o.do("POST", "/device-models/fill", fill).want(t, 409, "version_conflict"); !strings.Contains(string(r.raw), "moved on") || weight(1) != nil {
		t.Errorf("%s", r.raw)
	}
	fill["items"] = two[:1]
	o.do("POST", "/device-models/fill", fill).want(t, 200)
	if weight(1) != 29.0 || weight(2) != nil || weight(3) != nil {
		t.Errorf("%v %v %v", weight(1), weight(2), weight(3))
	}
	// It is in the log as a bulk edit, with what changed of which device.
	r = o.do("GET", "/audit?entity=device&limit=1", nil).want(t, 200)
	entry := r.body["items"].([]any)[0].(map[string]any)
	if entry["action"] != "device.bulk" || entry["summary"] != "1 devices: srv1" {
		t.Errorf("%s", r.raw)
	}
	one := o.do("GET", fmt.Sprintf("/audit/%v", entry["id"]), nil).want(t, 200)
	if !strings.Contains(string(one.raw), `"weight_kg":29`) || strings.Contains(string(one.raw), `"height_u"`) {
		t.Errorf("%s", one.raw)
	}
	// With nothing to put in, nothing is written.
	newest := func() any {
		return o.do("GET", "/audit?limit=1", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)["id"]
	}
	last := newest()
	fill["items"] = nil
	delete(fill, "items")
	fill["fields"] = []string{"other_weight"}
	o.do("POST", "/device-models/fill", fill).want(t, 200)
	if n := newest(); n != last {
		t.Errorf("entry %v, %v before", n, last)
	}
	for _, bad := range []map[string]any{{"model": "x", "fields": []string{}}, {"model": "x", "fields": []string{"ports"}}, {"fields": []string{"weight"}}} {
		o.do("POST", "/device-models/fill", bad).want(t, 422)
	}

	// What is entered here goes before the library, and its ports are checked.
	body := map[string]any{"manufacturer": "Dell", "model": "PowerEdge R640", "weight_kg": 22.5, "ports": []any{map[string]any{"group": "network", "names": "NIC[1-4]", "type": "10gbase-t"}}}
	m := o.do("POST", "/device-models", body).want(t, 201)
	if m.body["devices"] != 3.0 || m.body["weight_kg"] != 22.5 {
		t.Errorf("%s", m.raw)
	}
	r = v.do("GET", "/device-models/facts?manufacturer=Dell&model=PowerEdge+R640", nil).want(t, 200)
	if r.body["weight_kg"] != 22.5 || r.body["from"].(map[string]any)["weight_kg"] != "own" || len(r.body["ports"].([]any)) != 1 || r.body["height_u"] != 1.0 {
		t.Errorf("%s", r.raw)
	}
	body["model"], body["ports"] = "Other", []any{map[string]any{"group": "network", "names": "NIC[4-1]"}}
	if r := o.do("POST", "/device-models", body).want(t, 422); !strings.Contains(string(r.raw), `"ports[0].names"`) {
		t.Errorf("%s", r.raw)
	}
	body["ports"] = []any{map[string]any{"group": "sockets", "names": "x"}}
	o.do("POST", "/device-models", body).want(t, 422)

	// The list as a file.
	f := v.do("GET", "/device-models/export?format=csv", nil).want(t, 200)
	if !strings.Contains(string(f.raw), "manufacturer,model,") || !strings.Contains(string(f.raw), "Dell,PowerEdge R640") || !strings.Contains(f.header.Get("Content-Disposition"), "models-") {
		t.Errorf("%s", f.raw)
	}
}

// A machine that a scan knows the model of is recorded with it, by the name it goes by here, and with what
// is known of it.
func TestAddFoundFillsFromTheModel(t *testing.T) {
	e := newCollectEnv(t)
	a := e.setup()
	cred := int64(1)
	a.do("POST", "/credentials", map[string]any{"name": "scan", "kind": "ssh_password", "username": "root", "secret": sshSecret}).want(t, 201)
	// One is here already under a name of its own for the maker.
	a.do("POST", "/devices", map[string]any{"name": "old", "kind": "server", "recorded_manufacturer": "DELL EMC", "recorded_model": "PowerEdge R760", "weight_kg": 27.5, "height_u": 2}).want(t, 201)
	f := e.plant(model.ScanInput{SSHCredentialID: &cred},
		model.ScanFind{Side: "ssh", Address: "192.0.2.1", Hostname: "a", Serial: "S1", SignIn: "ok", Manufacturer: "Dell Inc.", Model: "PowerEdge R760"},
		model.ScanFind{Side: "ssh", Address: "192.0.2.2", Hostname: "b", Serial: "S2", SignIn: "ok", Manufacturer: "HP", Model: "ProLiant DL360 G7"},
		model.ScanFind{Side: "ssh", Address: "192.0.2.3", Hostname: "c", Serial: "S3", SignIn: "ok", Manufacturer: "To be filled by O.E.M.", Model: "To be filled by O.E.M."},
	)
	var items []any
	for i := range f {
		items = append(items, map[string]any{"ssh": f[i].ID})
	}
	r := a.do("POST", "/scan/add", map[string]any{"items": items}).want(t, 200)
	if r.body["added"] != 3.0 {
		t.Fatalf("%s", r.raw)
	}
	for i, want := range []string{"DELL EMC|PowerEdge R760|2|27.5|2", "HPE|ProLiant DL360 Gen7|1|14.5|2", "||1|<nil>|<nil>"} {
		id := r.body["items"].([]any)[i].(map[string]any)["device_id"]
		d := a.do("GET", fmt.Sprintf("/devices/%v", id), nil).want(t, 200).body
		text := func(v any) any {
			if v == nil {
				return ""
			}
			return v
		}
		if got := fmt.Sprintf("%v|%v|%v|%v|%v", text(d["recorded_manufacturer"]), text(d["recorded_model"]), d["height_u"], d["weight_kg"], d["power_inlets"]); got != want {
			t.Errorf("machine %d is recorded as %s, want %s", i, got, want)
		}
	}
	row := r.body["items"].([]any)[0].(map[string]any)
	if row["model"] != "PowerEdge R760" || row["height_u"] != 2.0 || row["weight_kg"] != 27.5 {
		t.Errorf("the answer says %v", row)
	}
}
