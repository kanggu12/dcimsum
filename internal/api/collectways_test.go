package api

import (
	"fmt"
	"testing"
	"time"
)

// TestCollectNowTakesTheWaysADeviceHas: asking to collect without naming the ways reads each
// device only the ways it has. Filling in both ways at the API once made every device without a
// host address or a BMC address fail a run for the way it does not have, on every Collect now.
func TestCollectNowTakesTheWaysADeviceHas(t *testing.T) {
	r := newReachEnv(t)
	// A device with neither address: there is no way to read it, so nothing fails.
	d := r.a.do("POST", "/devices", map[string]any{"name": "no-address", "kind": "server"}).want(t, 201)
	j := r.a.do("POST", "/collect", map[string]any{"device_ids": []any{d.body["id"]}}).want(t, 202)
	job := j.body["job_id"]
	deadline := time.Now().Add(20 * time.Second)
	for {
		st := r.a.do("GET", fmt.Sprintf("/jobs/%v", job), nil).want(t, 200).body["state"]
		if st != "queued" && st != "running" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job %v did not end", job)
		}
		time.Sleep(20 * time.Millisecond)
	}
	// A run is kept only for a way that was tried: none here.
	runs := r.a.do("GET", fmt.Sprintf("/jobs/%v/runs", job), nil).want(t, 200).body["items"].([]any)
	for _, run := range runs {
		t.Errorf("a run for a way the device does not have: %v", run)
	}
	// Naming a way still tries it, and says why it failed.
	failed := r.collect(r.a, d.body["id"], "ssh")
	if len(failed) != 1 || failed[0].(map[string]any)["error_class"] != "not_configured" {
		t.Errorf("collecting over SSH by name: %v, want one run that failed as not_configured", failed)
	}
}
