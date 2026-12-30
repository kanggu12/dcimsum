package api

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/store"
)

// answered records what a device answered to a read, and what was read of it.
func answered(t *testing.T, e *env, id int64, source, raw string, facts map[string]any, outcome, class, detail string) {
	t.Helper()
	ctx := context.Background()
	if err := e.st.Write(ctx, func(tx *sql.Tx) error {
		run, err := e.st.StartRun(ctx, tx, id, source, "full", nil)
		if err != nil {
			return err
		}
		var obs *store.Observation
		if raw != "" {
			obs = &store.Observation{Facts: facts, Raw: []byte(raw)}
		}
		return e.st.FinishRun(ctx, tx, run, id, source, obs, outcome, class, detail, 10)
	}); err != nil {
		t.Fatal(err)
	}
}

// What a device answered is given with the names of the whole installation taken out, whoever's they are, and to an
// operator only.
func TestDeviceAnswer(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	v, o := e.user(a, "vera", "viewer"), e.user(a, "otto", "operator")
	a.do("POST", "/users", map[string]any{"username": "mkessler", "display_name": "Mia Kessler", "role": "viewer", "password": "long enough 1"}).want(t, 201)
	site := a.do("POST", "/sites", map[string]any{"name": "Busan"}).want(t, 201)
	a.do("POST", "/rooms", map[string]any{"site_id": site.body["id"], "name": "Hall Orion", "width_mm": 9000, "depth_mm": 9000}).want(t, 201)
	a.do("POST", "/fields", map[string]any{"key": "customer", "name": "Customer", "kind": "text", "targets": []string{"device"}}).want(t, 201)
	dev := a.do("POST", "/devices", map[string]any{"name": "falcon07", "kind": "server", "host_ip": "10.31.7.44", "recorded_serial": "7XK2M93", "tags": []string{"moonshot"}, "fields": map[string]any{"customer": "Umbrella"}}).want(t, 201)
	a.do("POST", "/devices", map[string]any{"name": "zephyr", "kind": "storage", "recorded_serial": "QQ81-223"}).want(t, 201)
	id := int64(dev.body["id"].(float64))
	raw := "@@dcimsum hostname 0 n1@@\nfalcon07\n@@dcimsum dmesg 0 n1@@\nnfs: server zephyr not responding; Umbrella moonshot in Hall Orion by mkessler, QQ81-223 at 10.31.7.44\n@@dcimsum end 0 n1@@\n"
	answered(t, e, id, "ssh", raw, map[string]any{"system.manufacturer": "Dell Inc.", "system.product": "PowerEdge R760", "system.serial": "7XK2M93", "os.hostname": "falcon07"}, "ok", "", "")
	answered(t, e, id, "ssh", "", nil, "failed", "unreachable", "dial tcp 10.31.7.44:22: i/o timeout")

	path := fmt.Sprintf("/devices/%d/answer", id)
	v.do("GET", path, nil).want(t, 403)
	r := o.do("GET", path, nil).want(t, 200)
	s := string(r.raw)
	if got := r.header.Get("Content-Disposition"); got != `attachment; filename="dcimsum-answer-dell-inc-poweredge-r760.txt"` {
		t.Errorf("the file is %q", got)
	}
	for _, w := range []string{"falcon", "zephyr", "Umbrella", "moonshot", "Orion", "kessler", "QQ81", "10.31.7", "7XK2M93"} {
		if strings.Contains(s, w) {
			t.Errorf("%q is still in it:\n%s", w, s)
		}
	}
	// The last read did not work, and what the one before it answered is there all the same.
	for _, w := range []string{"failed", "unreachable\n    dial tcp 192.0.2.1:22: i/o timeout", "nfs: server host-", "PowerEdge R760", "os.hostname = \"host-1\""} {
		if !strings.Contains(s, w) {
			t.Errorf("%q is not in it:\n%s", w, s)
		}
	}
	// With what was replaced in it, and one more word.
	j := o.do("GET", path+"?format=json&hide=responding&hide=nfs", nil).want(t, 200)
	if text := j.body["text"].(string); strings.Contains(text, "responding") || strings.Contains(text, "nfs") {
		t.Errorf("the words to hide are there: %s", text)
	}
	counts := map[string]float64{}
	for _, c := range j.body["counts"].([]any) {
		c := c.(map[string]any)
		counts[c["kind"].(string)] = c["values"].(float64)
	}
	if counts["word"] != 2 || counts["address"] != 1 || counts["serial"] != 2 || counts["name"] < 6 || len(j.body["changes"].([]any)) == 0 {
		t.Errorf("counts %v", counts)
	}
	o.do("GET", "/devices/999/answer", nil).want(t, 404)
}
