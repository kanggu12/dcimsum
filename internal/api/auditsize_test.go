package api

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"

	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// The audit log stays small to read after the largest bulk edit. The entry of a bulk edit of
// 5000 devices kept every field of every device twice, 12 MB, and the list carried it: a page of
// 100 entries was 60 MB, and twenty pages at once took a server of 4 GiB down. Now the list
// leaves before and after out, the entry keeps what changed, and the history of one device
// still shows what each edit of it changed.
func TestAuditStaysSmallAfterALargeBulkEdit(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	ctx := context.Background()
	const n = 5000
	err := e.st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO devices (name, kind, description, tags, created_at, updated_at)
			SELECT 'node-' || substr('' || (100000 + n), 2), 'server', 'a compute node in the main hall', '["prod","gpu"]', 1, 1`+storetest.Numbers(n))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	// One device is edited on its own, for its history.
	a.do("PUT", "/devices/1", map[string]any{"name": "node-00001", "kind": "server", "description": "moved to row B", "tags": []string{"prod", "gpu"}},
		"If-Match", `"1"`).want(t, 200)
	items := make([]map[string]any, n)
	for i := range items {
		version := 1
		if i == 0 {
			version = 2
		}
		items[i] = map[string]any{"id": i + 1, "version": version}
	}
	a.do("POST", "/devices/bulk", map[string]any{"items": items, "set": map[string]any{"tags_add": []string{"bulk"}}}).want(t, 200)

	// The list: no before and after, so a page of it is small whatever it holds.
	list := a.do("GET", "/audit?limit=100", nil).want(t, 200)
	if len(list.raw) > 64<<10 {
		t.Errorf("a page of 100 entries is %d bytes", len(list.raw))
	}
	var bulkID any
	for _, it := range list.body["items"].([]any) {
		m := it.(map[string]any)
		if m["before"] != nil || m["after"] != nil {
			t.Errorf("entry %v of the list has before or after", m["id"])
		}
		if m["action"] == "device.bulk" {
			bulkID = m["id"]
		}
	}
	if kind := a.do("GET", "/audit?limit=100&entity=device", nil).want(t, 200); len(kind.raw) > 64<<10 {
		t.Errorf("a page of device entries is %d bytes", len(kind.raw))
	}

	// The entry itself: each device, what changed on it and nothing else.
	full := a.do("GET", fmt.Sprintf("/audit/%v", bulkID), nil).want(t, 200)
	if len(full.raw) > 2<<20 {
		t.Errorf("the entry of the bulk edit is %d bytes", len(full.raw))
	}
	before, after := full.body["before"].([]any), full.body["after"].([]any)
	if len(before) != n || len(after) != n {
		t.Fatalf("the entry lists %d and %d devices", len(before), len(after))
	}
	b, af := before[n-1].(map[string]any), after[n-1].(map[string]any)
	if b["name"] != "node-05000" || af["name"] != "node-05000" || af["id"] != float64(n) {
		t.Errorf("the last device is not named: %v -> %v", b, af)
	}
	if fmt.Sprint(b["tags"]) != "[prod gpu]" || fmt.Sprint(af["tags"]) != "[prod gpu bulk]" || af["version"] != float64(2) {
		t.Errorf("the change is not there: %v -> %v", b, af)
	}
	for _, k := range []string{"description", "status", "observed", "updated_at"} {
		if _, ok := af[k]; ok {
			t.Errorf("the entry keeps %s, which did not change", k)
		}
	}

	// The history of one device keeps what each edit changed.
	hist := a.do("GET", "/audit?entity=device&entity_id=1", nil).want(t, 200)
	h := hist.body["items"].([]any)
	if len(h) != 1 {
		t.Fatalf("device 1 has %d entries of its own: %s", len(h), hist.raw)
	}
	upd := h[0].(map[string]any)
	if upd["before"].(map[string]any)["description"] != "a compute node in the main hall" || upd["after"].(map[string]any)["description"] != "moved to row B" {
		t.Errorf("the device's history lost its edit: %s", hist.raw)
	}

	// Unless an entry of it is larger than a page should carry; the entry itself still has it.
	big := strings.Repeat("x", 70<<10)
	err = e.st.Write(ctx, func(tx *sql.Tx) error {
		id := int64(2)
		return e.st.AddAudit(ctx, tx, &model.AuditEntry{Actor: "x", Action: "device.update", Entity: "device", EntityID: &id,
			Before: model.RawJSON(`{"description":""}`), After: model.RawJSON(`{"description":"` + big + `"}`)})
	})
	if err != nil {
		t.Fatal(err)
	}
	hist = a.do("GET", "/audit?entity=device&entity_id=2", nil).want(t, 200)
	if len(hist.raw) > 64<<10 {
		t.Errorf("the history of device 2 is %d bytes", len(hist.raw))
	}
	got := hist.body["items"].([]any)[0].(map[string]any)
	if got["after"] != nil {
		t.Error("an entry over the size is in the history whole")
	}
	full = a.do("GET", fmt.Sprintf("/audit/%v", got["id"]), nil).want(t, 200)
	if !strings.Contains(string(full.raw), big) {
		t.Error("the entry itself lost what it holds")
	}
}
