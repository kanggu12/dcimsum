package api

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/store"
)

// A change of many leaves what each is found to be as it was, with the day it was first seen, and finds anew what is wrong with
// each: the same as when they are changed one by one.
func TestBulkLooksAgain(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	planOf(a)
	var items []map[string]any
	for i := range 3 {
		name := fmt.Sprintf("n%d", i+1)
		r := a.do("POST", "/devices", map[string]any{"name": name, "kind": "server", "status": "active", "rack_id": 1, "position_u": i + 1, "host_ip": fmt.Sprintf("192.0.2.%d", i+1), "recorded_serial": "ON-RECORD"}).want(t, 201)
		id := int64(r.body["id"].(float64))
		// Another serial number than on record, a disk past its limit, and off.
		e.saw(id, &store.Observation{Facts: map[string]any{"system.serial": "SEEN-" + name, "bmc.power_state": "off", "storage.filesystems": []any{map[string]any{"mount": "/", "size_bytes": 100, "used_bytes": 99, "use_percent": 99}}}})
		items = append(items, map[string]any{"id": id})
	}
	versions := func() []map[string]any {
		for _, it := range items {
			it["version"] = a.do("GET", fmt.Sprintf("/devices/%v", it["id"]), nil).want(t, 200).body["version"]
		}
		return items
	}
	count := func(path string) int { return len(a.do("GET", path, nil).want(t, 200).body["items"].([]any)) }
	drift, issues := a.do("GET", "/drift", nil).want(t, 200).raw, count("/issues?state=open")
	if n := count("/drift"); n != 3 || issues != 6 {
		t.Fatalf("%d disagree and %d faults are open", n, issues)
	}
	a.do("POST", "/devices/bulk", map[string]any{"items": versions(), "set": map[string]any{"tags_add": []string{"row-7"}}}).want(t, 200)
	if now := a.do("GET", "/drift", nil).want(t, 200).raw; !bytes.Equal(now, drift) || count("/issues?state=open") != issues {
		t.Errorf("with another tag\n%s\nis\n%s\nwith %d faults of %d", drift, now, count("/issues?state=open"), issues)
	}
	// One that is recorded as offline may be off, and disagrees as before.
	a.do("POST", "/devices/bulk", map[string]any{"items": versions()[:2], "set": map[string]any{"status": "offline"}}).want(t, 200)
	if n := count("/issues?state=open"); n != issues-2 || count("/drift") != 3 {
		t.Errorf("with two offline: %d faults, and %d disagree", n, count("/drift"))
	}
	a.do("POST", "/devices/bulk", map[string]any{"items": versions(), "set": map[string]any{"status": "active", "warranty_ends": time.Now().AddDate(0, 0, 5).Format(time.DateOnly)}}).want(t, 200)
	if n := count("/issues?state=open"); n != issues+3 {
		t.Errorf("back, and soon out of warranty: %d faults, before %d: %s", n, issues, a.do("GET", "/issues?state=open", nil).raw)
	}
	// A dry run changes nothing of it.
	a.do("POST", "/devices/bulk", map[string]any{"items": versions(), "dry_run": true, "set": map[string]any{"status": "offline"}}).want(t, 200)
	if n := count("/issues?state=open"); n != issues+3 {
		t.Errorf("after a dry run: %d faults", n)
	}
}
