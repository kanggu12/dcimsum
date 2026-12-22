package api

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/store"
)

// Many links LLDP sees are recorded as cables in one request: all or none, a cable that was there
// with one end gets its other end, and the audit log has one entry that says which is which.
func TestConnectPorts(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	id := func(name, kind string) int {
		return int(a.do("POST", "/devices", map[string]any{"name": name, "kind": kind}).want(t, 201).body["id"].(float64))
	}
	sw, cn1, cn2 := id("leaf-01", "switch"), id("cn01", "server"), id("cn02", "server")
	err := e.srv.store.Write(context.Background(), func(tx *sql.Tx) error {
		for i, d := range []int{cn1, cn2} {
			if _, err := tx.Exec(`INSERT INTO observed_neighbors (device_id, local_port, system_name, port_id, source) VALUES (?, 'eth0', 'leaf-01.example.net', ?, 'ssh')`, d, fmt.Sprintf("Ethernet%d", i+1)); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO runs (device_id, source, started_at, finished_at, outcome, duration_ms) VALUES (?, 'ssh', 1, 2, 'ok', 1)`, d); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO device_now (device_id, ssh_seen_at, ssh_ok) VALUES (?, 2, 1)`, d); err != nil {
				return err
			}
			if err := store.RecomputeDrift(context.Background(), tx, int64(d)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	end := func(device int, port string) map[string]any { return map[string]any{"device_id": device, "port": port} }
	a.do("POST", "/cables", map[string]any{"kind": "dac", "label": "L1", "a": end(sw, "Ethernet1")}).want(t, 201)

	r := a.do("GET", "/cables/links", nil).want(t, 200)
	if r.body["total"].(float64) != 2 {
		t.Fatalf("links: %s", r.raw)
	}
	if r := a.do("GET", "/cables/links?q=cn02+ethernet2", nil).want(t, 200); r.body["total"].(float64) != 1 {
		t.Fatalf("links of cn02: %s", r.raw)
	}
	pair := func(cn int, port string) map[string]any {
		return map[string]any{"a": end(cn, "eth0"), "b": end(sw, port)}
	}

	// One that cannot be recorded keeps the other from being recorded too, and is named.
	r = a.do("POST", "/cables/connect", map[string]any{"links": []any{pair(cn1, "Ethernet1"), pair(99999, "Ethernet2")}}).want(t, 422)
	if !strings.Contains(string(r.raw), `links[1].a.device_id`) {
		t.Fatalf("the refused link is not named: %s", r.raw)
	}
	if r := a.do("GET", "/cables?open=true", nil).want(t, 200); r.body["total"].(float64) != 1 {
		t.Fatalf("a refused request left a cable: %s", r.raw)
	}

	r = a.do("POST", "/cables/connect", map[string]any{"kind": "fiber", "links": []any{pair(cn1, "Ethernet1"), pair(cn2, "Ethernet2")}}).want(t, 200)
	if r.body["created"].(float64) != 1 || r.body["completed"].(float64) != 1 {
		t.Fatalf("connected: %s", r.raw)
	}
	if r := a.do("GET", "/cables/links", nil).want(t, 200); r.body["total"].(float64) != 0 {
		t.Fatalf("links left: %s", r.raw)
	}
	if r := a.do("GET", "/drift", nil).want(t, 200); r.body["total"].(float64) != 0 {
		t.Fatalf("the differences are not settled: %s", r.raw)
	}
	// The switch's ports, from its cables and from what the servers see.
	r = a.do("GET", fmt.Sprintf("/devices/%d/ports", sw), nil).want(t, 200)
	items := r.body["items"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["state"] != "matches" || items[1].(map[string]any)["state"] != "matches" {
		t.Fatalf("ports: %s", r.raw)
	}
	r = a.do("GET", "/audit?entity=cable", nil).want(t, 200)
	newest := r.body["items"].([]any)[0].(map[string]any)
	if newest["action"] != "cable.connect" || newest["summary"] != "2 cables: leaf-01:Ethernet1 - cn01:eth0, cn02:eth0 - leaf-01:Ethernet2" {
		t.Fatalf("audit: %v", newest)
	}
	a.do("GET", "/devices/99999/ports", nil).want(t, 404)
}

// The drawing of the cabling is of one room or of one device, never of everything.
func TestCableMapRequests(t *testing.T) {
	a := newEnv(t).setup()
	site := a.do("POST", "/sites", map[string]any{"name": "S"}).want(t, 201).body["id"]
	room := a.do("POST", "/rooms", map[string]any{"name": "R", "site_id": site, "width_mm": 6000, "depth_mm": 6000}).want(t, 201).body["id"]
	a.do("GET", "/cables/map", nil).want(t, 422)
	a.do("GET", fmt.Sprintf("/cables/map?room_id=%v&device_id=1", room), nil).want(t, 422)
	a.do("GET", "/cables/map?room_id=999", nil).want(t, 404)
	a.do("GET", "/cables/map?device_id=999", nil).want(t, 404)
	m := a.do("GET", fmt.Sprintf("/cables/map?room_id=%v", room), nil).want(t, 200).body
	if m["devices"] == nil || m["cables"] == nil {
		t.Errorf("an empty room's map: %v", m)
	}
}
