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

// TestCollectUnknownDevices: devices that do not exist are refused before there is a job, as they
// are for the other orders to many devices. Ten thousand made-up numbers were a job of ten thousand
// failed steps.
func TestCollectUnknownDevices(t *testing.T) {
	r := newReachEnv(t)
	d := r.a.do("POST", "/devices", map[string]any{"name": "here", "kind": "server"}).want(t, 201)
	ids := []any{d.body["id"]}
	for i := range 9999 {
		ids = append(ids, 100000+i)
	}
	r.a.do("POST", "/collect", map[string]any{"device_ids": ids}).want(t, 404, "not_found")
	if jobs := r.a.do("GET", "/jobs", nil).want(t, 200).body["items"].([]any); len(jobs) != 0 {
		t.Fatalf("jobs after a refused one: %v", jobs)
	}
	// The one that is there is collected from once the others are left out.
	r.a.do("POST", "/collect", map[string]any{"device_ids": ids[:1]}).want(t, 202)
}
