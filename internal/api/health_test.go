package api

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/store"
)

// atTheEnd is whether what happened just now is in the last part of a graph, or in the one before it where a new one has
// begun in the meantime.
func atTheEnd(parts []any, want float64) bool {
	n := len(parts)
	return n > 1 && (parts[n-1] == want || parts[n-2] == want)
}

// A device's faults and readings over the API: what is wrong, saying that it is known, and the
// graphs of the device and of everything.
func TestHealthOverTheAPI(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	ctx := context.Background()
	id := int64(a.do("POST", "/devices", map[string]any{"name": "node-1", "kind": "server", "host_ip": "192.0.2.1", "bmc_address": "192.0.2.2", "bmc_protocol": "auto"}).want(t, 201).body["id"].(float64))
	finish := func(source string, facts map[string]any) {
		t.Helper()
		if err := e.st.Write(ctx, func(tx *sql.Tx) error {
			run, err := e.st.StartRun(ctx, tx, id, source, "full", nil)
			if err != nil {
				return err
			}
			return e.st.FinishRun(ctx, tx, run, id, source, &store.Observation{Facts: facts}, "ok", "", "", 10)
		}); err != nil {
			t.Fatal(err)
		}
	}
	finish("redfish", map[string]any{"bmc.power_watts": 412.0, "bmc.inlet_temp_c": 34.0, "bmc.power_state": "on"})
	finish("ssh", map[string]any{"load.avg_1m": 2.5, "cpu.busy_percent": 31.0})

	list := a.do("GET", "/issues", nil).want(t, 200).body
	if list["total"] != 1.0 {
		t.Fatalf("issues %v", list)
	}
	issue := list["items"].([]any)[0].(map[string]any)
	if issue["code"] != "inlet" || issue["device_name"] != "node-1" || issue["value"] != 34.0 || issue["level"] != "warning" {
		t.Fatalf("issue %v", issue)
	}
	a.do("GET", "/issues?code=nonsense", nil).want(t, 422)
	path := fmt.Sprintf("/issues/%d/ack", int64(issue["id"].(float64)))
	got := a.do("POST", path, map[string]any{"acked": true, "note": "cooling is being repaired"}).want(t, 200).body
	if got["acked_by"] != "admin" || got["ack_note"] != "cooling is being repaired" {
		t.Fatalf("acknowledged: %v", got)
	}
	dev := fmt.Sprintf("/devices/%d", id)
	if d := a.do("GET", dev, nil).want(t, 200).body; d["health"] != "ok" {
		t.Fatalf("health %v", d["health"])
	}
	if l := a.do("GET", "/issues?acked=no", nil).want(t, 200).body; l["total"] != 0.0 {
		t.Fatalf("not acknowledged: %v", l)
	}
	a.do("POST", path, map[string]any{"acked": false}).want(t, 200)
	if d := a.do("GET", dev, nil).want(t, 200).body; d["health"] != "warning" {
		t.Fatalf("health %v", d["health"])
	}
	a.do("POST", "/issues/999/ack", map[string]any{"acked": true}).want(t, 404)

	g := a.do("GET", dev+"/graph?hours=1&metric=load.1m,power.draw", nil).want(t, 200).body
	if n := len(g["lines"].([]any)); n != 2 {
		t.Fatalf("%d lines: %v", n, g)
	}
	a.do("GET", dev+"/graph?metric=nonsense", nil).want(t, 422)
	a.do("GET", "/devices/999/graph", nil).want(t, 404)
	a.do("GET", dev+"/graph?from=2000&to=1000", nil).want(t, 422)
	p := a.do("GET", "/graph?hours=24", nil).want(t, 200).body
	w := p["watts"].([]any)
	if !atTheEnd(w, 412.0) {
		t.Fatalf("power of everything: %v", w)
	}
	// The racks over time and the wall: only what is mounted.
	a.do("GET", "/graph/racks?measure=noise", nil).want(t, 422)
	if l := a.do("GET", "/graph/racks?measure=power", nil).want(t, 200).body; len(l["racks"].([]any)) != 0 {
		t.Fatalf("racks over time: %v", l)
	}
	// How it answered, what was wrong with it, when, and its disks; and the rack it stands in by device.
	if l := a.do("GET", dev+"/timeline?hours=1", nil).want(t, 200).body; len(l["ways"].([]any)) != 2 || len(l["issues"].([]any)) != 1 || l["step"] != 300000.0 {
		t.Fatalf("the timeline: %v", l)
	}
	a.do("GET", "/devices/999/timeline", nil).want(t, 404)
	if l := a.do("GET", dev+"/forecast", nil).want(t, 200).body; len(l["items"].([]any)) != 0 {
		t.Fatalf("the forecast of no disks: %v", l)
	}
	if l := a.do("GET", "/issues/graph?hours=6", nil).want(t, 200).body; !atTheEnd(l["warning"].([]any), 1.0) {
		t.Fatalf("issues over time: %v", l)
	}
	if l := a.do("GET", fmt.Sprintf("/issues?state=all&to=%d", time.Now().Add(-time.Hour).UnixMilli()), nil).want(t, 200).body; l["total"] != 0.0 {
		t.Fatalf("an hour ago: %v", l)
	}
	a.do("GET", "/racks/999/graph", nil).want(t, 404)
	// Half a year asked for of what was read just now is a day.
	if l := a.do("GET", dev+"/graph?hours=4320&fit=true", nil).want(t, 200).body; l["count"].(float64)*l["step"].(float64) > 25*3600_000 {
		t.Fatalf("fitted: %v steps of %v", l["count"], l["step"])
	}
	if l := a.do("GET", "/wall", nil).want(t, 200).body; len(l["items"].([]any)) != 0 {
		t.Fatalf("the wall: %v", l)
	}
	if n := len(a.do("GET", "/metrics", nil).want(t, 200).body["items"].([]any)); n < 15 {
		t.Fatalf("%d metrics", n)
	}
	// The overview adds it up.
	o := a.do("GET", "/overview", nil).want(t, 200).body
	if o["watts"] != 412.0 || o["health"].(map[string]any)["warning"] != 1.0 {
		t.Fatalf("overview %v %v", o["watts"], o["health"])
	}
	runs := a.do("GET", dev+"/runs?source=bmc", nil).want(t, 200).body["items"].([]any)
	if len(runs) != 1 || runs[0].(map[string]any)["scope"] != "full" {
		t.Fatalf("runs %v", runs)
	}
}
