package api

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
)

// A command line or a crontab line can hold a password, so viewers get what runs without them:
// the process names and the schedules, not the arguments and the commands.
func TestViewersDoNotSeeCommandLines(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	op := e.user(a, "op", "operator")
	viewer := e.user(a, "viewer", "viewer")
	dev := a.do("POST", "/devices", map[string]any{"name": "node", "kind": "server"}).want(t, 201)
	id := int64(dev.body["id"].(float64))
	const secret = "--password=s3cret-in-args"
	procs := `[{"pid":101,"user":"app","command":"backup","args":"backup ` + secret + `"}]`
	cron := `[{"entry":"/etc/crontab: 0 1 * * * root backup ` + secret + `","source":"/etc/crontab","user":"root","schedule":"0 1 * * *","command":"backup ` + secret + `"}]`
	err := e.st.Write(context.Background(), func(tx *sql.Tx) error {
		for _, f := range [][2]string{{"processes.top", procs}, {"cron.entries", cron}} {
			if _, err := tx.Exec("INSERT INTO facts (device_id, key, value, source, run_id, observed_at, changed_at) VALUES (?, ?, ?, 'ssh', 1, 1, 1)", id, f[0], f[1]); err != nil {
				return err
			}
		}
		_, err := tx.Exec("INSERT INTO fact_changes (device_id, key, old_value, new_value, run_id, at) VALUES (?, 'cron.entries', NULL, ?, 1, 1)", id, cron)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/devices/%d/facts", "/devices/%d/changes"} {
		p := fmt.Sprintf(path, id)
		if r := viewer.do("GET", p, nil).want(t, 200); strings.Contains(string(r.raw), "s3cret") {
			t.Errorf("a viewer reads a command line in %s: %s", p, r.raw)
		} else if !strings.Contains(string(r.raw), "0 1 * * *") {
			t.Errorf("a viewer lost the schedule in %s: %s", p, r.raw)
		}
		if r := op.do("GET", p, nil).want(t, 200); !strings.Contains(string(r.raw), "s3cret") {
			t.Errorf("an operator does not get the command line in %s: %s", p, r.raw)
		}
	}
}
