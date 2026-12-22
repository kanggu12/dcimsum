package api

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
)

// A cable is followed through two patch panels from a server to a switch, by either of them and
// by any of its cables, and its ends are drawn on labels.
func TestTraceAndLabels(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	v := e.user(a, "vera", "viewer")
	o := e.user(a, "otto", "operator")
	ids := map[string]any{}
	for _, d := range []map[string]any{
		{"name": "cn01", "kind": "server", "recorded_serial": "EX000101"},
		{"name": "leaf-01", "kind": "switch"},
		{"name": "pp-a", "kind": "patch_panel", "panel_ports": 24},
		{"name": "pp-b", "kind": "patch_panel", "panel_ports": 24},
	} {
		ids[d["name"].(string)] = o.do("POST", "/devices", d).want(t, 201).body["id"]
	}
	// Paired ports are a panel's alone.
	if r := o.do("POST", "/devices", map[string]any{"name": "cn02", "kind": "server", "panel_ports": 4}).want(t, 422); !strings.Contains(string(r.raw), "panel_ports") {
		t.Errorf("pairs on a server: %s", r.raw)
	}
	end := func(device, port string) map[string]any {
		return map[string]any{"device_id": ids[device], "port": port}
	}
	var cables []any
	for _, c := range [][4]string{{"cn01", "eth0", "pp-a", "front 3"}, {"pp-a", "R3", "pp-b", "R3"}, {"pp-b", "F3", "leaf-01", "Ethernet7"}} {
		r := o.do("POST", "/cables", map[string]any{"kind": "fiber", "length_m": 2, "label": "C-" + c[0], "a": end(c[0], c[1]), "b": end(c[2], c[3])}).want(t, 201)
		cables = append(cables, r.body["id"])
	}
	// A port that is none of the panel's pairs is refused with the field.
	if r := o.do("POST", "/cables", map[string]any{"kind": "fiber", "a": end("cn01", "eth1"), "b": end("pp-a", "7")}).want(t, 422); !strings.Contains(string(r.raw), "b.port") {
		t.Errorf("not a port of the panel: %s", r.raw)
	}

	type way struct {
		Hops []struct {
			From, To *struct {
				DeviceName string `json:"device_name"`
				Port       string `json:"port"`
			}
		}
		Start, End string
		LengthM    *float64 `json:"length_m"`
	}
	read := func(raw []byte) (w way) {
		t.Helper()
		if err := json.Unmarshal(raw, &w); err != nil {
			t.Fatal(err)
		}
		return w
	}
	say := func(w way) string {
		var parts []string
		for _, h := range w.Hops {
			parts = append(parts, h.From.DeviceName+" "+h.From.Port+" > "+h.To.DeviceName+" "+h.To.Port)
		}
		return w.Start + ": " + strings.Join(parts, " | ") + " :" + w.End
	}
	want := "device: cn01 eth0 > pp-a F3 | pp-a R3 > pp-b R3 | pp-b F3 > leaf-01 Ethernet7 :device"
	if w := read(v.do("GET", fmt.Sprintf("/cables/%v/trace", cables[1]), nil).want(t, 200).raw); say(w) != want || w.LengthM == nil || *w.LengthM != 6 {
		t.Errorf("by the middle cable: %s %v", say(w), w.LengthM)
	}
	w := read(v.do("GET", fmt.Sprintf("/devices/%v/trace?port=eth7", ids["leaf-01"]), nil).want(t, 200).raw)
	if !strings.HasPrefix(say(w), "device: leaf-01 Ethernet7 > pp-b F3") {
		t.Errorf("from the switch: %s", say(w))
	}
	v.do("GET", fmt.Sprintf("/devices/%v/trace?port=eth5", ids["cn01"]), nil).want(t, 404, "not_found")
	v.do("GET", "/devices/9999/trace?port=eth0", nil).want(t, 404, "not_found")
	v.do("GET", "/cables/9999/trace", nil).want(t, 404, "not_found")
	// The ports of the server say where the way comes out.
	if got := string(v.do("GET", fmt.Sprintf("/devices/%v/ports", ids["cn01"]), nil).want(t, 200).raw); !strings.Contains(got, `"far":{"device_id":`) || !strings.Contains(got, `"device_name":"leaf-01"`) {
		t.Errorf("the ports: %s", got)
	}

	// Labels: two for a cable, one for a rack and one for a device, at the size asked for.
	site := a.do("POST", "/sites", map[string]any{"name": "Main"}).want(t, 201).body["id"]
	room := a.do("POST", "/rooms", map[string]any{"site_id": site, "name": "Hall A", "width_mm": 10000, "depth_mm": 8000}).want(t, 201).body["id"]
	rack := a.do("POST", "/racks", map[string]any{"room_id": room, "name": "A01", "x_mm": 0, "y_mm": 0}).want(t, 201).body["id"]
	q := url.Values{"cable": {fmt.Sprint(cables[0])}, "rack": {fmt.Sprint(rack)}, "device": {fmt.Sprint(ids["cn01"])}, "width_mm": {"62"}, "height_mm": {"29"}}
	r := v.do("GET", "/labels?"+q.Encode(), nil).want(t, 200)
	var sheet struct {
		Items []struct {
			Entity, Side, Name, SVG string
		}
	}
	if err := json.Unmarshal(r.raw, &sheet); err != nil {
		t.Fatal(err)
	}
	if len(sheet.Items) != 4 || sheet.Items[0].Side != "a" || sheet.Items[1].Side != "b" || sheet.Items[2].Entity != "rack" || sheet.Items[3].Name != "cn01" {
		t.Fatalf("labels: %s", r.raw)
	}
	first := sheet.Items[0].SVG
	if !strings.Contains(first, `width="62mm" height="29mm"`) || !strings.Contains(first, "C-cn01") || !strings.Contains(first, "cn01 eth0") || !strings.Contains(first, "to pp-a F3") {
		t.Errorf("the label of the first end: %s", first)
	}
	if !strings.Contains(sheet.Items[3].SVG, "EX000101") || strings.Contains(first, "<path") {
		t.Errorf("the device's label, or a code nobody asked for: %s", sheet.Items[3].SVG)
	}
	// A code needs to know where pages are opened: this server was not told.
	q.Set("qr", "true")
	v.do("GET", "/labels?"+q.Encode(), nil).want(t, 422, "required")
	q.Set("base", "javascript:alert(1)")
	v.do("GET", "/labels?"+q.Encode(), nil).want(t, 422, "invalid")
	q.Set("base", "https://dcim.example.com/")
	q.Set("lang", "ko")
	r = v.do("GET", "/labels?"+q.Encode(), nil).want(t, 200)
	if got := string(r.raw); !strings.Contains(got, "<path") || !strings.Contains(got, "상대") {
		t.Errorf("with codes, in Korean: %s", got)
	}
	// One that is gone is an error, or is left out and named when that is asked for: a choice kept in an
	// address outlives a device, and no label of the others was drawn.
	q.Set("device", fmt.Sprintf("%v,9999", ids["cn01"]))
	v.do("GET", "/labels?"+q.Encode(), nil).want(t, 404, "not_found")
	q.Set("skip_missing", "true")
	q.Set("cable", fmt.Sprintf("%v,9998", cables[0]))
	r = v.do("GET", "/labels?"+q.Encode(), nil).want(t, 200)
	if got := string(r.raw); len(r.body["items"].([]any)) != 4 || !strings.Contains(got, `"missing":[{"entity":"cable","id":9998},{"entity":"device","id":9999}]`) {
		t.Errorf("without those that are gone: %.200s ... %s", got, got[max(0, len(got)-120):])
	}
	// Sizes outside what can be printed are refused.
	q.Set("width_mm", "5")
	v.do("GET", "/labels?"+q.Encode(), nil).want(t, 422)
}
