package api

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/kanggu12/dcimsum/internal/store"
)

// TestHeldIsNotFailing: a run refused because the device's connection waits for an admin is
// counted apart from the failures, on a job and on the front page, and the list the front page
// links to holds the devices it counts; the front page also counts the devices collection has
// seen and those it does not collect on the schedule.
func TestHeldIsNotFailing(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	ctx := context.Background()
	mk := func(name string, on bool) int64 {
		return int64(a.do("POST", "/devices", map[string]any{"name": name, "kind": "server", "host_ip": fmt.Sprintf("192.0.2.%d", name[0]), "collect_enabled": on}).want(t, 201).body["id"].(float64))
	}
	held, broken, fine := mk("held", true), mk("broken", true), mk("fine", true)
	mk("off", false)
	var job int64
	err := e.st.Write(ctx, func(tx *sql.Tx) error {
		var err error
		if job, err = e.st.CreateJob(ctx, tx, "collect", nil, "admin", 3, map[string]any{"device_ids": []int64{held, broken, fine}}); err != nil {
			return err
		}
		finish := func(dev int64, source, outcome, class string, obs *store.Observation) error {
			run, err := e.st.StartRun(ctx, tx, dev, source, "full", &job)
			if err != nil {
				return err
			}
			return e.st.FinishRun(ctx, tx, run, dev, source, obs, outcome, class, "", 10)
		}
		// Both ways of the held device are refused; the job counts it failed, as the collector
		// does.
		for _, src := range []string{"ssh", "redfish"} {
			if err := finish(held, src, "failed", "reach_unconfirmed", nil); err != nil {
				return err
			}
		}
		if err := finish(broken, "ssh", "failed", "auth", nil); err != nil {
			return err
		}
		if err := finish(fine, "ssh", "ok", "", &store.Observation{Facts: map[string]any{"os.hostname": "fine"}}); err != nil {
			return err
		}
		for _, failed := range []bool{true, true, false} {
			if err := e.st.ProgressJob(ctx, tx, job, failed); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	j := a.do("GET", fmt.Sprintf("/jobs/%d", job), nil).want(t, 200).body
	if j["failed"] != 2.0 || j["held"] != 1.0 {
		t.Fatalf("the job: failed %v, held %v; want 2 and 1", j["failed"], j["held"])
	}
	list := a.do("GET", "/jobs", nil).want(t, 200).body["items"].([]any)
	if h := list[0].(map[string]any)["held"]; h != 1.0 {
		t.Fatalf("the job in the list holds %v devices, want 1", h)
	}

	o := a.do("GET", "/overview", nil).want(t, 200).body
	if o["failing"] != 1.0 || o["collected"] != 1.0 || o["collect_off"] != 1.0 {
		t.Fatalf("overview: failing %v, collected %v, collect_off %v; want 1, 1, 1", o["failing"], o["collected"], o["collect_off"])
	}
	names := func(q string) string {
		var out []string
		for _, it := range a.do("GET", "/devices?"+q, nil).want(t, 200).body["items"].([]any) {
			out = append(out, it.(map[string]any)["name"].(string))
		}
		return fmt.Sprint(out)
	}
	if got := names("failing=true"); got != "[broken]" {
		t.Fatalf("failing devices: %s, want broken only", got)
	}
	if got := names("collect_off=true"); got != "[off]" {
		t.Fatalf("devices not collected on the schedule: %s, want off only", got)
	}
}
