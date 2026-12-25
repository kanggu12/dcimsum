package store

import (
	"context"
	"database/sql"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// recorder keeps every statement a store function sends, to read their query plans after.
type recorder struct {
	querier
	seen []recorded
}

type recorded struct {
	sql  string
	args []any
}

func (r *recorder) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	r.seen = append(r.seen, recorded{q, args})
	return r.querier.QueryContext(ctx, q, args...)
}

func (r *recorder) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	r.seen = append(r.seen, recorded{q, args})
	return r.querier.QueryRowContext(ctx, q, args...)
}

// plan is the query plan of each statement, one step a line.
func plan(t *testing.T, s *Store, seen []recorded) string {
	t.Helper()
	storetest.OnlySQLite(t)
	var b strings.Builder
	for _, st := range seen {
		rows, err := s.Read().Query("EXPLAIN QUERY PLAN "+st.sql, st.args...)
		if err != nil {
			t.Fatalf("%v in %s", err, st.sql)
		}
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			b.WriteString(detail + "\n")
		}
		if err := rows.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return b.String()
}

// The slow questions of a large site each have an index that answers them, and use it. On a
// copy of 20,000 devices and 1.3 million facts they took: the device search 860 ms, the front
// page 360 ms, the power and failing filters 200 and 95 ms, the people of the audit log 420 ms,
// one person's entries 250 ms, the daily clean-up of the history 600 ms. The planner picks the
// same steps for a small database: the app never gathers statistics for it to weigh.
func TestSlowQueriesUseTheirIndexes(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	// One device, as a list of none looks nothing up for its rows.
	write(t, s, func(tx *sql.Tx) error {
		in := device("one")
		_, err := s.CreateDevice(ctx, tx, &in, false)
		return err
	})
	for _, c := range []struct {
		name string
		run  func(q querier) error
		// want are steps the plan has, and not steps it must not have.
		want, not []string
	}{
		{"search", func(q querier) error {
			_, _, err := s.ListDevices(ctx, q, DeviceFilter{Q: "node", Limit: 10})
			return err
		}, []string{"facts_search"}, nil},
		{"list", func(q querier) error {
			_, _, err := s.ListDevices(ctx, q, DeviceFilter{Limit: 10})
			return err
		}, []string{"COVERING INDEX facts_glance"}, []string{"PRIMARY KEY (device_id=? AND key=?)"}},
		{"cable map of a room", func(q querier) error {
			_, err := s.CableMap(ctx, q, CableMapFilter{RoomID: 1})
			return err
		}, nil, []string{"SCAN c\n", "SCAN a\n", "SCAN e\n", "SCAN da", "SCAN db"}},
		{"duplicates", func(q querier) error {
			_, err := s.Duplicates(ctx, q)
			return err
		}, []string{"COVERING INDEX facts_search"}, nil},
		{"outliers", func(q querier) error {
			_, err := s.Outliers(ctx, q)
			return err
		}, []string{"COVERING INDEX facts_fleet", "COVERING INDEX facts_search"}, nil},
		{"BMCs", func(q querier) error {
			_, err := s.BMCs(ctx, q, 0)
			return err
		}, []string{"COVERING INDEX facts_bmc"}, []string{"PRIMARY KEY (device_id=? AND key=?)"}},
		{"BMCs of a room", func(q querier) error {
			_, err := s.BMCs(ctx, q, 1)
			return err
		}, []string{"COVERING INDEX facts_bmc"}, []string{"PRIMARY KEY (device_id=? AND key=?)"}},
		{"power on", func(q querier) error {
			_, _, err := s.ListDevices(ctx, q, DeviceFilter{Power: "on", Limit: 10})
			return err
		}, []string{"facts_power"}, []string{"PRIMARY KEY (device_id=? AND key=?)"}},
		{"power unknown", func(q querier) error {
			_, _, err := s.ListDevices(ctx, q, DeviceFilter{Power: "unknown", Limit: 10})
			return err
		}, []string{"facts_power"}, []string{"PRIMARY KEY (device_id=? AND key=?)"}},
		{"failing", func(q querier) error {
			_, _, err := s.ListDevices(ctx, q, DeviceFilter{Failing: true, Limit: 10})
			return err
		}, []string{"issues_open"}, []string{"SCAN runs"}},
		{"overview", func(q querier) error {
			_, err := s.GetOverview(ctx, q)
			return err
			// A look for each PDU at what it measures is all there is of those.
		}, []string{"facts_power", "issues_open", "facts_search"}, []string{"SEARCH f USING PRIMARY KEY (device_id=? AND key=?)", "SEARCH facts USING PRIMARY KEY (device_id=? AND key=?)"}},
		{"audit of a person", func(q querier) error {
			_, err := s.ListAudit(ctx, q, AuditFilter{UserID: 1})
			return err
		}, nil, []string{"SCAN audit", "TEMP B-TREE FOR ORDER BY"}},
		{"audit of a kind", func(q querier) error {
			_, err := s.ListAudit(ctx, q, AuditFilter{Entity: "device"})
			return err
		}, nil, []string{"SCAN audit", "TEMP B-TREE FOR ORDER BY"}},
		{"audit of an action", func(q querier) error {
			_, err := s.ListAudit(ctx, q, AuditFilter{Action: "device.delete"})
			return err
		}, []string{"USING INDEX audit_verb"}, []string{"TEMP B-TREE FOR ORDER BY"}},
		{"people of the audit log", func(q querier) error {
			_, err := s.ListAuditActors(ctx, q, "user", "token")
			return err
		}, []string{"COVERING INDEX audit_actors"}, []string{"SCAN a\n", "TEMP B-TREE FOR GROUP BY"}},
		// An admin sees every kind of entry: with no kind left out, the planner took the index of
		// people alone and read every entry for its time and name, 420 ms.
		{"people of the audit log for an admin", func(q querier) error {
			_, err := s.ListAuditActors(ctx, q)
			return err
		}, []string{"COVERING INDEX audit_actors"}, []string{"audit_user"}},
	} {
		r := &recorder{querier: s.Read()}
		if err := c.run(r); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		p := plan(t, s, r.seen)
		for _, w := range c.want {
			if !strings.Contains(p, w) {
				t.Errorf("%s: the plan has no %q:\n%s", c.name, w, p)
			}
		}
		for _, w := range c.not {
			if strings.Contains(p, w) {
				t.Errorf("%s: the plan has %q:\n%s", c.name, w, p)
			}
		}
	}
	for want, h := range map[string]old{"fact_changes_at": oldChanges, "runs_status": oldShortRuns, "audit_at": oldAudit, "issues_closed": oldIssues, "alert_sends_done": oldSends} {
		if p := plan(t, s, []recorded{{h.find(), []any{1, 1000}}}); !strings.Contains(p, want) || strings.Contains(p, "SCAN") {
			t.Errorf("the clean-up of %s reads the whole history:\n%s", h.table, p)
		}
	}
}

// The front page and the filters give the same devices for power and failing as before they
// read the indexes: on and off as the BMC said, unknown for the rest (no BMC, or a state that
// is neither), failing when the last run of any source failed.
func TestPowerAndFailingAnswers(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	ids := map[string]int64{}
	write(t, s, func(tx *sql.Tx) error {
		for _, name := range []string{"on", "off", "odd", "none", "fixed"} {
			in := device(name)
			// Failing is about the ways a device has.
			bothWays(&in, name)
			id, err := s.CreateDevice(ctx, tx, &in, false)
			if err != nil {
				return err
			}
			ids[name] = id
		}
		return nil
	})
	run := func(name, source, outcome string, facts map[string]any) {
		write(t, s, func(tx *sql.Tx) error {
			id, err := s.StartRun(ctx, tx, ids[name], source, "full", nil)
			if err != nil {
				return err
			}
			var obs *Observation
			if facts != nil {
				obs = &Observation{Facts: facts}
			}
			return s.FinishRun(ctx, tx, id, ids[name], source, obs, outcome, "", "", 10)
		})
	}
	run("on", "redfish", "ok", map[string]any{"bmc.power_state": "on"})
	run("off", "redfish", "ok", map[string]any{"bmc.power_state": "off"})
	run("odd", "redfish", "ok", map[string]any{"bmc.power_state": "poweringon"})
	// Failing: the last ssh run failed though its redfish ran well.
	run("on", "ssh", "ok", map[string]any{"os.hostname": "on"})
	run("on", "ssh", "failed", nil)
	// Not failing: a failed run followed by one that went well.
	run("fixed", "ssh", "failed", nil)
	run("fixed", "ssh", "ok", map[string]any{"os.hostname": "fixed"})
	run("none", "ipmi", "failed", nil)

	o, err := s.GetOverview(ctx, s.Read())
	if err != nil {
		t.Fatal(err)
	}
	// Collected: the two with a host name, and the two that only said their power state, which the
	// search's index does not hold.
	if o.Power["on"] != 1 || o.Power["off"] != 1 || o.Power["unknown"] != 3 || o.Failing != 2 || o.Collected != 4 {
		t.Fatalf("power %v, failing %d, collected %d", o.Power, o.Failing, o.Collected)
	}
	// Somebody of a team is told of that team's: of three, two that said something.
	write(t, s, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO teams (id, name, created_at, updated_at) VALUES (1, 'theirs', 1, 1)"); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE devices SET team_id = 1 WHERE name IN ('on', 'odd', 'none')")
		return err
	})
	for who, want := range map[string]int64{"a team": 2, "nothing": 0} {
		if o, err := s.GetOverview(WithAccess(ctx, everyScope()[who]), s.Read()); err != nil || o.Collected != want {
			t.Errorf("%s: %+v and not %d collected: %v", who, o, want, err)
		}
	}
	names := func(f DeviceFilter) []string {
		f.Limit = 10
		ds, _, err := s.ListDevices(ctx, s.Read(), f)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, d := range ds {
			out = append(out, d.Name)
		}
		slices.Sort(out)
		return out
	}
	for _, c := range []struct {
		f    DeviceFilter
		want []string
	}{
		{DeviceFilter{Power: "on"}, []string{"on"}},
		{DeviceFilter{Power: "off"}, []string{"off"}},
		{DeviceFilter{Power: "unknown"}, []string{"fixed", "none", "odd"}},
		{DeviceFilter{Failing: true}, []string{"none", "on"}},
	} {
		if got := names(c.f); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v, want %v", c.f, got, c.want)
		}
	}
}

// One rack reads only its own devices. An import compares every rack of a file with the stored
// one, and reading all devices for each held the write for 12 s in the preview of 800 racks.
func TestOneRackReadsOnlyItsDevices(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	r := &recorder{querier: s.Read()}
	if _, err := s.GetRack(ctx, r, rack); err != nil {
		t.Fatal(err)
	}
	if p := plan(t, s, r.seen); strings.Contains(p, "SCAN devices") {
		t.Fatalf("one rack reads every device:\n%s", p)
	}
	// The stored forms an import compares read their own row only.
	r = &recorder{querier: s.Read()}
	write(t, s, func(tx *sql.Tx) error {
		_, err := s.CreatePrefix(ctx, tx, &model.PrefixInput{CIDR: "10.0.0.0/24"})
		return err
	})
	if _, err := s.GetStoredPrefix(ctx, r, 1); err != nil {
		t.Fatal(err)
	}
	if p := plan(t, s, r.seen); strings.Count(p, "\n") != 1 || !strings.Contains(p, "SEARCH prefixes") {
		t.Fatalf("a stored network reads more than its row:\n%s", p)
	}
}

// The WAL file goes back to its limit after a large write, once a checkpoint copied it: it kept
// the size of the largest write, 80 MB after the daily clean-up of a large site.
func TestWALShrinksAfterALargeWrite(t *testing.T) {
	storetest.OnlySQLite(t)
	s := open(t)
	ctx := context.Background()
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "CREATE TABLE bulk (b BLOB)")
		return err
	})
	// 40 MB in one write: the WAL holds all of it until the commit.
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < 10000) INSERT INTO bulk SELECT randomblob(4000) FROM i")
		return err
	})
	size := func() int64 {
		fi, err := os.Stat(s.path + "-wal")
		if err != nil {
			t.Fatal(err)
		}
		return fi.Size()
	}
	if n := size(); n < 2*WALLimit {
		t.Fatalf("the large write left a WAL of %d bytes, the test needs more", n)
	}
	// The commit checkpointed it; the next write starts the WAL over, and cuts it to the limit.
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM bulk WHERE rowid = 1")
		return err
	})
	if n := size(); n > WALLimit {
		t.Fatalf("the WAL is %d bytes after a checkpoint, over its limit of %d", n, WALLimit)
	}
}
