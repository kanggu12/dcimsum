package api

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/store"
)

// TestCompareDevices: devices beside each other in the order asked for, with one that was deleted
// named, and without a word to a viewer of what can hold a secret.
func TestCompareDevices(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	id := func(name, model string) int64 {
		return int64(a.do("POST", "/devices", map[string]any{"name": name, "kind": "server", "recorded_model": model}).want(t, 201).body["id"].(float64))
	}
	weigh := func(id int64, kg float64) {
		a.do("POST", "/devices/bulk", map[string]any{"items": []any{map[string]any{"id": id, "version": 1}}, "set": map[string]any{"weight_kg": kg}}).want(t, 200)
	}
	one, two, three, gone := id("cn01", "EX-100"), id("cn02", "EX-200"), id("cn03", "EX-200"), id("cn04", "EX-200")
	a.do("DELETE", fmt.Sprintf("/devices/%d", gone), nil, "If-Match", `"1"`).want(t, 204)
	weigh(one, 21.5)
	weigh(two, 30)
	file := func(body string) []any {
		return []any{map[string]any{"path": "/etc/example.conf", "lines": 1, "content": body}}
	}
	dimm := func(part string) []any {
		return []any{map[string]any{"slot": "A1", "size_bytes": int64(32 << 30), "part_number": part, "serial": part + "-1"}}
	}
	e.saw(one, &store.Observation{Facts: map[string]any{"kernel.release": "6.8.0-45-generic", "memory.dimms": dimm("P1"), "config.files": file("level = 1")}})
	e.saw(two, &store.Observation{Facts: map[string]any{"kernel.release": "6.8.0-45-generic", "memory.dimms": dimm("P2"), "config.files": file("level = 2")}})

	path := fmt.Sprintf("/devices/compare?ids=%d,%d,%d,%d", two, one, gone, three)
	r := a.do("GET", path, nil).want(t, 200)
	raw := string(r.raw)
	if devs := r.body["devices"].([]any); len(devs) != 3 || devs[0].(map[string]any)["name"] != "cn02" || !strings.Contains(raw, fmt.Sprintf(`"gone":[%d]`, gone)) {
		t.Errorf("not the devices asked for: %s", raw)
	}
	for _, want := range []string{
		// Two of the three have the one model; the third was never read, and differs in nothing seen.
		`{"group":"record","key":"record.model","differs":true,"own":false,"cells":[{"value":"EX-200","odd":false},{"value":"EX-100","odd":true},{"value":"EX-200","odd":false}]}`,
		`{"group":"software","key":"kernel.release","differs":false,"own":false,"cells":[{"value":"6.8.0-45-generic","odd":false},{"value":"6.8.0-45-generic","odd":false},{"value":null,"odd":false,"why":"not_collected"}]}`,
		`{"group":"record","key":"record.weight_kg","differs":true,"own":false,"cells":[{"value":30,"odd":false},{"value":21.5,"odd":true},{"value":null,"odd":true,"why":"none"}]}`,
		`"odd_in":["part_number"]`, `"content":"B"`,
	} {
		if !strings.Contains(raw, want) {
			t.Errorf("no %s in %s", want, raw)
		}
	}
	if strings.Contains(raw, "level = ") {
		t.Errorf("the file itself is in the comparison: %s", raw)
	}
	// Only what differs: the kernel is left out, and still counted.
	r = a.do("GET", path+"&differing=true", nil).want(t, 200)
	if strings.Contains(string(r.raw), "kernel.release") || r.body["same"].(float64) < 2 || r.body["different"].(float64) != 4 {
		t.Errorf("%v the same, %v not: %s", r.body["same"], r.body["different"], r.raw)
	}
	// A viewer is not told that two settings files differ.
	v := e.user(a, "vera", "viewer")
	r = v.do("GET", path, nil).want(t, 200)
	if raw := string(r.raw); !strings.Contains(raw, "/etc/example.conf") || strings.Contains(raw, `"content"`) || r.body["different"].(float64) != 3 {
		t.Errorf("a viewer gets %s", raw)
	}
	for _, ids := range []string{"", "ids=1", "ids=1,1", "ids=1,2,3,4,5,6,7,8,9", "ids=a,b"} {
		a.do("GET", "/devices/compare?"+ids, nil).want(t, 422)
	}
}
