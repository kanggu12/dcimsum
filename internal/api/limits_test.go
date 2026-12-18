package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/store"
)

// historyLists are the lists of history, by operation id, with the path a test asks.
var historyLists = map[string]string{
	"listAudit":         "/audit",
	"listJobs":          "/jobs",
	"listDeviceRuns":    "/devices/%d/runs",
	"listDeviceChanges": "/devices/%d/changes",
	"listJobRuns":       "/jobs/1/runs",
}

// Every list of history gives as many entries as its limit asks, up to the maximum the API
// declares, which is the store's. The store cut a limit over 500 back to 100 or 50, so a caller
// who asked for 1000 entries got 100, with nothing to say so.
func TestHistoryListsGiveTheLimitAsked(t *testing.T) {
	e := newEnv(t)
	c := e.setup()
	dev := int64(c.do("POST", "/devices", map[string]any{"name": "n1", "kind": "server"}).want(t, 201).body["id"].(float64))
	const n = 1200
	ctx := context.Background()
	err := e.st.Write(ctx, func(tx *sql.Tx) error {
		count := "WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < ?) "
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{"INSERT INTO audit (at, actor, action, entity, entity_id) SELECT n, 'x', 'device.update', 'device', ? FROM i", []any{n, dev}},
			{"INSERT INTO jobs (kind, state, created_at) SELECT 'collect', 'done', n FROM i", []any{n}},
			{"INSERT INTO runs (device_id, source, job_id, started_at, finished_at, outcome) SELECT ?, 'ssh', 1, n, n, 'ok' FROM i", []any{n, dev}},
			{"INSERT INTO fact_changes (device_id, key, new_value, run_id, at) SELECT ?, 'os.name', '\"x\"', 1, n FROM i", []any{n, dev}},
		} {
			if _, err := tx.ExecContext(ctx, count+q.sql, q.args...); err != nil {
				return fmt.Errorf("%s: %w", q.sql, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for op, path := range historyLists {
		if strings.Contains(path, "%d") {
			path = fmt.Sprintf(path, dev)
		}
		items := c.do("GET", fmt.Sprintf("%s?limit=%d", path, store.MaxPage), nil).want(t, 200).body["items"].([]any)
		if len(items) != store.MaxPage {
			t.Errorf("%s: %d entries for limit=%d", op, len(items), store.MaxPage)
		}
	}
	// What the API lets a caller ask is what the store gives.
	doc, err := Describe()
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
			Parameters  []struct {
				Name   string `json:"name"`
				Schema struct {
					Maximum *float64 `json:"maximum"`
				} `json:"schema"`
			} `json:"parameters"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(doc, &spec); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, ops := range spec.Paths {
		for _, o := range ops {
			if _, ok := historyLists[o.OperationID]; !ok {
				continue
			}
			for _, p := range o.Parameters {
				if p.Name == "limit" {
					seen++
					if p.Schema.Maximum == nil || int(*p.Schema.Maximum) != store.MaxPage {
						t.Errorf("%s: limit maximum %v, the store gives at most %d", o.OperationID, p.Schema.Maximum, store.MaxPage)
					}
				}
			}
		}
	}
	if seen != len(historyLists) {
		t.Errorf("found the limit of %d lists, want %d", seen, len(historyLists))
	}
}

// The list of jobs pages on past its newest, as the audit log does: before an id gives the jobs
// older than it, so that none is shown twice or skipped while new ones come in at the top.
func TestJobsPageOn(t *testing.T) {
	e := newEnv(t)
	c := e.setup()
	err := e.st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < 250) INSERT INTO jobs (kind, state, created_at) SELECT 'collect', 'done', n FROM i")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[float64]bool{}
	before := 0.0
	for page := 0; page < 4; page++ {
		items := c.do("GET", fmt.Sprintf("/jobs?limit=100&before=%d", int(before)), nil).want(t, 200).body["items"].([]any)
		for _, it := range items {
			id := it.(map[string]any)["id"].(float64)
			if seen[id] || (before > 0 && id >= before) {
				t.Fatalf("page %d: job %v again or out of order", page, id)
			}
			seen[id] = true
			before = id
		}
		if len(items) < 100 {
			break
		}
	}
	if len(seen) != 250 {
		t.Fatalf("paged through %d jobs of 250", len(seen))
	}
}
