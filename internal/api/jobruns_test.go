package api

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
)

// TestJobRuns: a job's page lists what it did on each device, with the device's name, the
// failures alone when asked, in pages; and a job that is not there is a 404, not an empty list.
func TestJobRuns(t *testing.T) {
	e := newEnv(t)
	admin := e.setup()
	viewerC := e.user(admin, "vera", "viewer")
	ctx := context.Background()

	var devs []int64
	for i := 1; i <= 3; i++ {
		r := admin.do("POST", "/devices", map[string]any{"name": fmt.Sprintf("node%d", i), "kind": "server"}).want(t, 201)
		devs = append(devs, int64(r.body["id"].(float64)))
	}
	// A job and its runs as the collector writes them: one run per device, the second fails.
	var job, other int64
	err := e.st.Write(ctx, func(tx *sql.Tx) error {
		var err error
		if job, err = e.st.CreateJob(ctx, tx, "collect", nil, "admin", 3, map[string]any{"device_ids": devs}); err != nil {
			return err
		}
		if other, err = e.st.CreateJob(ctx, tx, "collect", nil, "admin", 1, nil); err != nil {
			return err
		}
		for i, d := range devs {
			run, err := e.st.StartRun(ctx, tx, d, "ssh", "full", &job)
			if err != nil {
				return err
			}
			outcome, class := "ok", ""
			if i == 1 {
				outcome, class = "failed", "unreachable"
			}
			if err := e.st.FinishRun(ctx, tx, run, d, "ssh", nil, outcome, class, "", 120); err != nil {
				return err
			}
		}
		// A run of another job is not this job's.
		_, err = e.st.StartRun(ctx, tx, devs[0], "ssh", "full", &other)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	r := viewerC.do("GET", fmt.Sprintf("/jobs/%d/runs", job), nil).want(t, 200)
	items := r.body["items"].([]any)
	if len(items) != 3 || r.body["total"].(float64) != 3 {
		t.Fatalf("the job's runs: %s", r.raw)
	}
	// Newest first, each with its device's name.
	first := items[0].(map[string]any)
	if first["device_name"] != "node3" || first["outcome"] != "ok" {
		t.Fatalf("the newest run: %v", first)
	}

	r = viewerC.do("GET", fmt.Sprintf("/jobs/%d/runs?failed=true", job), nil).want(t, 200)
	items = r.body["items"].([]any)
	if len(items) != 1 || r.body["total"].(float64) != 1 {
		t.Fatalf("the failed runs: %s", r.raw)
	}
	if f := items[0].(map[string]any); f["device_name"] != "node2" || f["error_class"] != "unreachable" {
		t.Fatalf("the failed run: %v", f)
	}

	// A page of one still counts them all.
	r = viewerC.do("GET", fmt.Sprintf("/jobs/%d/runs?limit=1&offset=1", job), nil).want(t, 200)
	if items := r.body["items"].([]any); len(items) != 1 || r.body["total"].(float64) != 3 || items[0].(map[string]any)["device_name"] != "node2" {
		t.Fatalf("the second page: %s", r.raw)
	}

	viewerC.do("GET", "/jobs/9999/runs", nil).want(t, 404, "not_found")
	e.client().do("GET", fmt.Sprintf("/jobs/%d/runs", job), nil).want(t, 401)
}
