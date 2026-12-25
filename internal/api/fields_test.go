package api

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"
	"testing"
)

// What a company keeps of its own: an admin says what there is, an operator fills it in, a viewer reads it, and it is
// written with the device or the rack at its version.
func TestCustomFields(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	v := e.user(a, "vera", "viewer")
	o := e.user(a, "otto", "operator")

	// With none defined there is no trace of them.
	dev := o.do("POST", "/devices", map[string]any{"name": "cn01", "kind": "server"}).want(t, 201)
	if _, there := dev.body["fields"]; there {
		t.Errorf("a device has fields where there are none: %s", dev.raw)
	}
	o.do("POST", "/devices", map[string]any{"name": "cn02", "kind": "server", "fields": map[string]any{"cost_center": "x"}}).want(t, 422, "not_found")

	cost := map[string]any{"key": "cost_center", "name": "비용 부서", "kind": "text", "targets": []string{"device", "rack"}}
	o.do("POST", "/fields", cost).want(t, 403)
	c := a.do("POST", "/fields", cost).want(t, 201)
	a.do("POST", "/fields", map[string]any{"key": "cost_center", "name": "Another", "kind": "text", "targets": []string{"device"}}).want(t, 409, "taken")
	for key, body := range map[string]map[string]any{
		"key":      {"key": "Cost Center", "name": "x", "kind": "text", "targets": []string{"device"}},
		"kind":     {"key": "x", "name": "x", "kind": "colour", "targets": []string{"device"}},
		"targets":  {"key": "x", "name": "x", "kind": "text", "targets": []string{}},
		"choices":  {"key": "x", "name": "x", "kind": "choice", "targets": []string{"device"}},
		"choices[": {"key": "x", "name": "x", "kind": "choice", "choices": []string{"a", "A"}, "targets": []string{"device"}},
	} {
		if r := a.do("POST", "/fields", body).want(t, 422); !strings.Contains(string(r.raw), key) {
			t.Errorf("%v is refused without naming %s: %s", body, key, r.raw)
		}
	}
	grade := a.do("POST", "/fields", map[string]any{"key": "grade", "name": "보안 등급", "kind": "choice", "choices": []string{"공개", "비밀"}, "targets": []string{"device"}}).want(t, 201)
	a.do("POST", "/fields", map[string]any{"key": "kw", "name": "Contracted", "kind": "number", "unit": "kW", "targets": []string{"rack"}}).want(t, 201)

	// A device with values, and one more change of it from the same version.
	path := fmt.Sprintf("/devices/%v", dev.body["id"])
	tag := v.do("GET", path, nil).want(t, 200).header.Get("ETag")
	body := map[string]any{"name": "cn01", "kind": "server", "fields": map[string]any{"cost_center": "CC-1", "grade": "비밀"}}
	v.do("PUT", path, body, "If-Match", tag).want(t, 403)
	was := o.do("PUT", path, body, "If-Match", tag).want(t, 200)
	if got := was.body["fields"].(map[string]any); got["cost_center"] != "CC-1" || got["grade"] != "비밀" {
		t.Errorf("stored as %s", was.raw)
	}
	o.do("PUT", path, body, "If-Match", tag).want(t, 409, "version_conflict")
	if r := o.do("PUT", path, map[string]any{"name": "cn01", "kind": "server", "fields": map[string]any{"grade": "극비"}}, "If-Match", was.header.Get("ETag")).want(t, 422, "invalid"); !strings.Contains(string(r.raw), `"fields.grade"`) {
		t.Errorf("a choice that there is not is refused without its field: %s", r.raw)
	}
	if r := o.do("PUT", path, map[string]any{"name": "cn01", "kind": "server", "fields": map[string]any{"kw": 5}}, "If-Match", was.header.Get("ETag")).want(t, 422); !strings.Contains(string(r.raw), `"fields.kw"`) {
		t.Errorf("a field of racks on a device: %s", r.raw)
	}
	// A script from before there were any leaves them.
	if r := o.do("PUT", path, map[string]any{"name": "cn01", "kind": "server"}, "If-Match", was.header.Get("ETag")).want(t, 200); r.body["fields"] == nil {
		t.Errorf("a write that does not name them took them away: %s", r.raw)
	}

	// The list by them, and the same devices as a sheet.
	o.do("POST", "/devices", map[string]any{"name": "cn03", "kind": "server", "fields": map[string]any{"cost_center": "CC-2, west"}}).want(t, 201)
	names := func(q string) string {
		t.Helper()
		var out []string
		for _, d := range v.do("GET", "/devices?"+q, nil).want(t, 200).body["items"].([]any) {
			out = append(out, d.(map[string]any)["name"].(string))
		}
		return strings.Join(out, " ")
	}
	for q, want := range map[string]string{
		"field=" + url.QueryEscape("cost_center=CC-2, west"): "cn03", "field=cost_center~cc&field=" + url.QueryEscape("grade=비밀"): "cn01",
		"field=grade%3D": "cn03", "sort=-field.cost_center": "cn03 cn01", "q=west": "cn03",
	} {
		if got := names(q); got != want {
			t.Errorf("%s: %q, not %q", q, got, want)
		}
	}
	v.do("GET", "/devices?field=nope%3D1", nil).want(t, 422, "not_found")
	if s := string(v.do("GET", "/devices/export?field=cost_center%3Dcc-1", nil).want(t, 200).raw); !strings.Contains(s, "field.cost_center,field.grade") || !strings.Contains(s, "CC-1,비밀") || strings.Contains(s, "cn03") {
		t.Errorf("the sheet: %s", s)
	}

	// Many at once: one field changed, the others left as they are, and null takes one away.
	items := []any{}
	for _, d := range v.do("GET", "/devices", nil).want(t, 200).body["items"].([]any) {
		d := d.(map[string]any)
		items = append(items, map[string]any{"id": d["id"], "version": d["version"]})
	}
	r := o.do("POST", "/devices/bulk", map[string]any{"items": items, "set": map[string]any{"fields": map[string]any{"cost_center": "CC-9"}}}).want(t, 200)
	if strings.Count(string(r.raw), `"cost_center":"CC-9"`) != 2 || !strings.Contains(string(r.raw), `"before":{`) || names("field="+url.QueryEscape("grade=비밀")) != "cn01" {
		t.Errorf("many at once: %s", r.raw)
	}

	// The sheet with a wrong value says it at the row, before anything goes in.
	sheet := base64.StdEncoding.EncodeToString([]byte("name,비용 부서,보안 등급\ncn01,CC-5,공개\ncn03,CC-6,극비\n"))
	first := o.do("POST", "/import/table", map[string]any{"filename": "x.csv", "file": sheet}).want(t, 200)
	guess := first.body["preview"].(map[string]any)["guess"].(map[string]any)
	if guess["field.cost_center"] != 1.0 || guess["field.grade"] != 2.0 {
		t.Fatalf("the columns are taken for %v", guess)
	}
	tried := o.do("POST", "/import/table", map[string]any{"filename": "x.csv", "file": sheet, "mapping": guess, "mode": "update"}).want(t, 200)
	if !strings.Contains(string(tried.raw), `"key":"row 3","row":3,"field":"fields.grade","code":"invalid"`) || !strings.Contains(string(tried.raw), `"applied":false`) {
		t.Errorf("a wrong value in a sheet: %s", tried.raw)
	}

	// A choice with another name, a choice that is taken away, and the field itself.
	fpath := fmt.Sprintf("/fields/%v", grade.body["id"])
	one := v.do("GET", fpath, nil).want(t, 200)
	if one.body["devices"] != 1.0 || !strings.Contains(string(one.raw), `{"value":"비밀","devices":1,"racks":0}`) {
		t.Errorf("how often it is used: %s", one.raw)
	}
	def := map[string]any{"key": "grade", "name": "보안 등급", "kind": "choice", "choices": []string{"공개", "대외비"}, "targets": []string{"device"}, "renamed": map[string]string{"비밀": "대외비"}}
	a.do("PUT", fpath, def).want(t, 428)
	ftag := a.do("PUT", fpath, def, "If-Match", one.header.Get("ETag")).want(t, 200).header.Get("ETag")
	if got := names("field=" + url.QueryEscape("grade=대외비")); got != "cn01" {
		t.Errorf("after the new name: %q", got)
	}
	delete(def, "renamed")
	def["choices"] = []string{"공개"}
	if r := a.do("PUT", fpath, def, "If-Match", ftag).want(t, 409, "in_use"); !strings.Contains(string(r.raw), "1 device") {
		t.Errorf("a choice in use is left out: %s", r.raw)
	}
	ftag = a.do("PUT", fpath+"?with_values=true", def, "If-Match", ftag).want(t, 200).header.Get("ETag")
	a.do("DELETE", fpath, nil, "If-Match", ftag).want(t, 204)
	cpath := fmt.Sprintf("/fields/%v", c.body["id"])
	a.do("DELETE", cpath, nil, "If-Match", c.header.Get("ETag")).want(t, 409, "in_use")

	// The order, of all of them.
	list := v.do("GET", "/fields?counts=true", nil).want(t, 200).body["items"].([]any)
	ids := []any{list[1].(map[string]any)["id"], list[0].(map[string]any)["id"]}
	if list[0].(map[string]any)["devices"] != 2.0 {
		t.Errorf("the counts are %v", list[0])
	}
	o.do("POST", "/fields/order", map[string]any{"ids": ids}).want(t, 403)
	if got := a.do("POST", "/fields/order", map[string]any{"ids": ids}).want(t, 200).body["items"].([]any); got[0].(map[string]any)["key"] != "kw" {
		t.Errorf("the order is %v", got)
	}

	// Racks have them too, one by one and many with one save of the plan.
	site := o.do("POST", "/sites", map[string]any{"name": "North"}).want(t, 201)
	room := o.do("POST", "/rooms", map[string]any{"site_id": site.body["id"], "name": "Hall", "width_mm": 12000, "depth_mm": 9000}).want(t, 201)
	rack := o.do("POST", "/racks", map[string]any{"room_id": room.body["id"], "name": "A01", "x_mm": 0, "y_mm": 0, "fields": map[string]any{"cost_center": "CC-1", "kw": 7.5}}).want(t, 201)
	move := map[string]any{"entity": "rack", "id": rack.body["id"], "version": rack.body["version"], "x_mm": 0, "y_mm": 0, "rotation": 0, "fields": map[string]any{"cost_center": nil}}
	o.do("POST", fmt.Sprintf("/rooms/%v/layout", room.body["id"]), map[string]any{"moves": []any{move}}).want(t, 200)
	got := v.do("GET", "/racks?field=kw%3E%3D7", nil).want(t, 200)
	if got.body["total"] != 1.0 || !strings.Contains(string(got.raw), `"fields":{"kw":7.5}`) {
		t.Errorf("the racks: %s", got.raw)
	}
	// All of it is in the log, with the names people read.
	log := string(a.do("GET", "/audit?entity=custom_field", nil).want(t, 200).raw)
	for _, want := range []string{"custom_field.create", "custom_field.update", "custom_field.delete", "custom_field.order", "보안 등급"} {
		if !strings.Contains(log, want) {
			t.Errorf("the log has no %s: %.600s", want, log)
		}
	}
}

// A field that an alert channel picks devices by stays one of devices, or the channel would tell nobody anything.
func TestCustomFieldThatAChannelPicksBy(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	f := a.do("POST", "/fields", map[string]any{"key": "team", "name": "Team", "kind": "text", "targets": []string{"device", "rack"}}).want(t, 201)
	a.do("POST", "/alert-channels", map[string]any{"name": "ops", "kind": "webhook", "enabled": true, "tell_ended": true, "address": "https://hooks.example.com/x", "only": map[string]any{"fields": []string{"team=Ops"}}}).want(t, 201)
	path := fmt.Sprintf("/fields/%v?with_values=true", f.body["id"])
	put := func(targets ...string) reply {
		return a.do("PUT", path, map[string]any{"key": "team", "name": "Team", "kind": "text", "targets": targets}, "If-Match", f.header.Get("ETag"))
	}
	if r := put("rack").want(t, 409); !strings.Contains(string(r.raw), "ops") {
		t.Errorf("the channel is not named: %s", r.raw)
	}
	put("device").want(t, 200)
}
