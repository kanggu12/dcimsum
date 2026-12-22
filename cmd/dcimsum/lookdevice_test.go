package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDeviceCommand(t *testing.T) {
	signedIn(t)
	out := want(t, []string{"device", "CN001"}, "RECORD", "name", "cn001", "kind", "server", "Hall A, ", "host", "198.51.100.")
	if strings.Contains(out, "FACT") {
		t.Errorf("a device that was never collected has facts:\n%s", out)
	}
	if _, errs, _ := cli(t, "", "device", "cn001"); !strings.Contains(errs, "Nothing was collected from cn001") {
		t.Errorf("a device that was never collected: %q", errs)
	}
	var whole map[string]map[string]any
	if err := json.Unmarshal([]byte(want(t, []string{"device", "cn001", "--json"})), &whole); err != nil || whole["device"]["name"] != "cn001" || whole["seen"]["facts"] == nil {
		t.Errorf("--json: %v %v", err, whole)
	}
	wantError(t, []string{"device"}, "one device")
	wantError(t, []string{"device", "cn001", "cn002"}, "one device")
	wantError(t, []string{"device", "nobody"}, "there is no device")
}

// What a collected device looks like, from a server that answers with facts of every type.
func TestDeviceFacts(t *testing.T) {
	ownConfig(t)
	answers := map[string]string{
		"/api/v1/devices":         `{"items":[{"id":7,"name":"gpu-01"}],"total":1}`,
		"/api/v1/devices/7":       `{"id":7,"name":"gpu-01","kind":"server","status":"active","room_name":"Hall A","rack_name":"A02","position_u":5,"height_u":2,"face":"front","host_ip":"192.0.2.7","ssh_port":2222,"access_path_name":"jump","tags":["a","b"]}`,
		"/api/v1/devices/7/facts": `{"facts":[{"key":"memory.total_bytes","value":540000000000,"source":"ssh","observed_at":"2026-12-01T00:00:00Z"},{"key":"storage.disks","value":[{"name":"nvme0n1","size_bytes":1024,"odd":1},{"name":"sda\tb"}],"source":"ssh","observed_at":"2026-12-01T00:00:00Z"},{"key":"cron.entries","value":[],"source":"ssh","observed_at":"2026-12-01T00:00:00Z"}],"drift":[{"kind":"identity","field":"serial","recorded":"A","observed":"B"}],"missing":[],"neighbors":[]}`,
		"/api/v1/facts":           `{"items":[{"key":"memory.total_bytes","unit":"bytes"},{"key":"storage.disks","columns":[{"key":"name"},{"key":"size_bytes","unit":"bytes"},{"key":"serial"}]}],"total":2}`,
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := answers[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, body)
	}))
	t.Cleanup(s.Close)
	t.Setenv("DCIMSUM_SERVER", s.URL)
	t.Setenv("DCIMSUM_TOKEN", "dcs_made_up")

	want(t, []string{"device", "gpu-01"}, "Hall A, A02 U5 (2U, front)", "192.0.2.7:2222 through jump", "a, b", "identity serial", "502.9 GiB", "2 rows", "storage.disks", "none\n")
	out := want(t, []string{"device", "gpu-01", "--fact", "memory"}, "memory.total_bytes")
	if strings.Contains(out, "storage") || strings.Contains(out, "RECORD") {
		t.Errorf("--fact memory shows more than that:\n%s", out)
	}
	// A table named in full is printed as one, without the columns that nothing filled.
	out = want(t, []string{"device", "gpu-01", "--fact", "storage.disks"}, "NAME", "SIZE BYTES", "nvme0n1", "1 KiB")
	if strings.Contains(out, "SERIAL") || strings.Contains(out, "sda\tb") {
		t.Errorf("the table of disks:\n%q", out)
	}
	if _, errs, code := cli(t, "", "device", "gpu-01", "--fact", "nothing"); code != 0 || !strings.Contains(errs, "No fact of gpu-01") {
		t.Errorf("a fact there is none of: %d %q", code, errs)
	}
}

func TestFactText(t *testing.T) {
	for _, c := range []struct{ raw, unit, want string }{
		{`"Ubuntu"`, "", "Ubuntu"},
		{`true`, "", "yes"},
		{`null`, "", ""},
		{`["a","b"]`, "", "a, b"},
		{`[]`, "", ""},
		{`[{"a":1}]`, "", "1 row"},
		{`1048576`, "bytes", "1 MiB"},
		{`1536`, "bytes", "1.5 KiB"},
		{`512`, "bytes", "512 B"},
		{`41.5`, "celsius", "41.5 C"},
		{`12`, "percent", "12%"},
		{`3`, "", "3"},
		{`100`, "rpm", "100 rpm"},
	} {
		if got := factText(json.RawMessage(c.raw), c.unit); got != c.want {
			t.Errorf("%s in %q: %q, want %q", c.raw, c.unit, got, c.want)
		}
	}
}
