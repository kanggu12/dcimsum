package api

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
)

// The disagreements of a room are found whatever the names of its devices. The page read a list
// of devices cut at 5000 by name and filtered the disagreements by the rooms of those, so a room
// whose devices came after the first 5000 names showed none: Hall 4 with 1630 devices that
// disagree said "No difference matches". The server filters now, and pages by device.
func TestDriftOfARoomPastTheFirstDevices(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	ctx := context.Background()
	const first, second = 5000, 1000
	err := e.st.Write(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{
			`INSERT INTO sites (name, created_at, updated_at) VALUES ('Main', 1, 1)`,
			`INSERT INTO rooms (site_id, name, width_mm, depth_mm, created_at, updated_at) VALUES (1, 'Hall 1', 20000, 20000, 1, 1), (1, 'Hall 4', 20000, 20000, 1, 1)`,
			`INSERT INTO racks (room_id, name, x_mm, y_mm, created_at, updated_at) VALUES (1, 'A01', 0, 0, 1, 1), (2, 'D01', 0, 0, 1, 1)`,
			// Hall 1 holds the devices whose names come first, Hall 4 the rest.
			fmt.Sprintf(`WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < %d)
				INSERT INTO devices (name, kind, rack_id, created_at, updated_at)
				SELECT CASE WHEN n <= %d THEN printf('a-node-%%d', n) ELSE printf('d-node-%%d', n) END, 'server', CASE WHEN n <= %d THEN 1 ELSE 2 END, 1, 1 FROM i`,
				first+second, first, first),
			`INSERT INTO drift_items (device_id, kind, field, recorded, observed, since) SELECT id, 'identity', 'serial', 'S' || id, 'X' || id, 1 FROM devices`,
			`INSERT INTO drift_items (device_id, kind, field, recorded, observed, since) SELECT id, 'hostname', 'hostname', name, 'other', 1 FROM devices WHERE id % 2 = 0`,
		} {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return fmt.Errorf("%s: %w", q, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	r := a.do("GET", "/drift?room=2&limit=40", nil).want(t, 200)
	if r.body["total"] != float64(second) {
		t.Fatalf("Hall 4 has %v devices that disagree, want %d", r.body["total"], second)
	}
	items := r.body["items"].([]any)
	devices := map[any]bool{}
	for _, it := range items {
		m := it.(map[string]any)
		devices[m["device_id"]] = true
		if id := m["device_id"].(float64); id <= first {
			t.Fatalf("a device of Hall 1 on the page of Hall 4: %v", m)
		}
	}
	if len(devices) != 40 || len(items) != 60 {
		t.Fatalf("the page has %d devices and %d disagreements, want 40 and 60", len(devices), len(items))
	}
	// The first device by name as people number them: d-node-5001, then d-node-5002.
	if n := items[0].(map[string]any)["device_name"]; n != "d-node-5001" {
		t.Fatalf("the page starts with %v", n)
	}
	// One kind, and the counts of everything whatever the filter.
	r = a.do("GET", "/drift?kind=hostname&room=2&limit=1000", nil).want(t, 200)
	if r.body["total"] != float64(second/2) || len(r.body["items"].([]any)) != second/2 {
		t.Fatalf("hostnames in Hall 4: total %v, %d items", r.body["total"], len(r.body["items"].([]any)))
	}
	all := r.body["all"].(map[string]any)
	if all["items"] != float64((first+second)*3/2) || all["devices"] != float64(first+second) || all["kinds"].(map[string]any)["hostname"] != float64((first+second)/2) {
		t.Fatalf("counts of everything: %v", all)
	}
	// Without a limit, every device, as the cable page reads the disagreements of cables.
	r = a.do("GET", "/drift?kind=identity", nil).want(t, 200)
	if len(r.body["items"].([]any)) != first+second {
		t.Fatalf("%d disagreements of identity, want %d", len(r.body["items"].([]any)), first+second)
	}
}
