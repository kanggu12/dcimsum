package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/store/dialect"
)

// tableNames are all the tables there are.
func tableNames(t *testing.T, s *Store) []string {
	t.Helper()
	query := "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite%'"
	switch s.Kind() {
	case Postgres:
		query = "SELECT table_name FROM information_schema.tables WHERE table_schema = current_schema()"
	case MySQL, MariaDB:
		query = "SELECT table_name FROM information_schema.tables WHERE table_schema = database()"
	}
	rows, err := s.Read().Query(dialect.Own + query)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	if err := closeRows(rows); err != nil {
		t.Fatal(err)
	}
	return out
}

// everyScope are people who see everything there is in different ways, and one who sees nothing.
func everyScope() map[string]*Access {
	return map[string]*Access{
		"a site":  {User: 1, Grants: []Grant{{Site: 1, Role: "operator"}}},
		"a room":  {User: 1, Grants: []Grant{{Room: 1, Role: "viewer"}}},
		"a team":  {User: 1, Grants: []Grant{{Team: 1, Role: "operator"}}},
		"all":     {User: 1, Grants: []Grant{{Site: 1, Role: "operator"}, {Room: 2, Role: "viewer"}, {Team: 1, Role: "viewer"}}},
		"nothing": {User: 1},
	}
}

// Every table has a rule for what somebody sees of it who is not given everything, and each rule is SQL that the
// database takes. A table that is added without one fails here.
func TestEveryTableHasARule(t *testing.T) {
	s := open(t)
	have := tableNames(t, s)
	for _, name := range have {
		if _, ok := tableRules[name]; !ok && name != "migrating" {
			t.Errorf("the table %s has no rule in scope.go: who sees what of it?", name)
		}
	}
	for name, r := range tableRules {
		if !slices.Contains(have, name) && !slices.Contains([]string{"my_rooms", "my_racks", "named_racks", "my_devices", "room_racks", "both_ends", "all_quiet", "room_checks", "shared_pdus", "short_names", "spare_moves"}, name) {
			t.Errorf("scope.go has a rule for %s, which is no table", name)
		}
		for col := range r.empty {
			if !slices.Contains(s.scoping.columns[name], col) {
				t.Errorf("%s has no column %s to leave empty", name, col)
			}
		}
		// A column is told in every row or left empty in some: which, somebody has to have said.
		told := strings.Fields(r.told)
		for _, col := range s.scoping.columns[name] {
			if _, ok := r.empty[col]; ok == slices.Contains(told, col) {
				t.Errorf("the column %s of %s is in both of told and empty, or in neither", col, name)
			}
		}
		for _, col := range told {
			if !slices.Contains(s.scoping.columns[name], col) && col != "is_open" {
				t.Errorf("%s has no column %s to tell", name, col)
			}
		}
	}
	for who, a := range everyScope() {
		asks := WithAccess(context.Background(), a)
		for what, ctx := range map[string]context.Context{"sees": asks, "may change": Changing(asks), "sees whole": Wholly(asks)} {
			for name := range tableRules {
				if name == "migrating" {
					continue
				}
				// Twice in one statement, and in a subquery, as the store's own do.
				var n int
				err := s.Read().QueryRowContext(ctx, fmt.Sprintf("SELECT count(*) FROM %[1]s a LEFT JOIN (SELECT * FROM %[1]s) b ON 1 = 0", name)).Scan(&n)
				if err != nil {
					t.Fatalf("what %s %s of %s: %v", who, what, name, err)
				}
				if who == "nothing" && n > 0 && !tableRules[name].shared {
					t.Errorf("somebody with nothing %s %d rows of %s", what, n, name)
				}
			}
		}
	}
}

// A statement that begins with a WITH of its own gets the views before that, and one that writes is left as it is.
func TestScopedStatements(t *testing.T) {
	s := open(t)
	ctx := WithAccess(context.Background(), everyScope()["all"])
	for _, q := range []string{
		"WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 3) SELECT count(*) FROM devices, n",
		"WITH a AS (SELECT id FROM racks) SELECT count(*) FROM a JOIN rooms r ON r.id = a.id",
		"SELECT count(*) FROM devices INDEXED BY devices_rack WHERE name <> 'it''s devices' AND rack_id = 1",
		"SELECT count(*) FROM settings",
	} {
		var n int
		if err := s.Read().QueryRowContext(ctx, q).Scan(&n); err != nil {
			t.Errorf("%s: %v", q, err)
		}
	}
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		Theirs(ctx)
		_, err := tx.ExecContext(ctx, "UPDATE meta SET value = value WHERE key = 'nothing'")
		return err
	}); err != nil {
		t.Error(err)
	}
	for _, q := range []string{"VACUUM", dialect.Own + "SELECT 1 FROM devices"} {
		if _, err := s.Read().QueryContext(ctx, q); err == nil {
			t.Errorf("%s was run for somebody who does not see everything", q)
		}
	}
}

// A table that was added without a rule is not read for somebody of some places, whatever way a statement names it, and
// what has a rule is held to it, however it is written.
func TestATableWithoutARuleIsClosed(t *testing.T) {
	s := open(t)
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		for _, q := range []string{"CREATE TABLE room_notes (id BIGINT PRIMARY KEY, room_id BIGINT)", "INSERT INTO room_notes (id, room_id) VALUES (1, 77)"} {
			if _, err := tx.ExecContext(context.Background(), dialect.Own+q); err != nil {
				return err
			}
		}
		_, err := tx.Exec("INSERT INTO devices (name, kind, created_at, updated_at) VALUES ('of others', 'server', 1, 1)")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	some := WithAccess(context.Background(), &Access{User: 1})
	for _, q := range []string{
		"SELECT count(*) FROM room_notes", "SELECT count(*) FROM Room_Notes n", "SELECT count(*) FROM devices d, room_notes", "SELECT count(*) FROM devices d LEFT JOIN room_notes n ON n.id = d.id",
		"SELECT count(*) FROM devices WHERE id IN (SELECT id FROM room_notes)", "WITH a AS (SELECT id FROM room_notes) SELECT count(*) FROM a", "SELECT count(*) FROM (devices d JOIN room_notes n ON n.id = d.id)",
		"SELECT (SELECT max(id) FROM room_notes) FROM devices", "SELECT count(*) FROM main.devices",
	} {
		var n any
		if err := s.Read().QueryRowContext(some, q).Scan(&n); !errors.Is(err, errScope) {
			t.Errorf("%s: %v %v", q, n, err)
		}
	}
	for _, q := range []string{"SELECT count(*) FROM devices", "SELECT count(*) FROM Devices", `SELECT count(*) FROM "devices"`, "SELECT count(*) FROM racks r, devices"} {
		n := -1
		err := s.Read().QueryRowContext(some, q).Scan(&n)
		if n == -1 && strings.Contains(q, "Devices") && s.Kind() != SQLite && s.Kind() != Postgres {
			// To a MySQL on Linux there is no such table.
			continue
		}
		if err != nil || n != 0 {
			t.Errorf("%s: %d %v", q, n, err)
		}
	}
	// What a statement calls so itself is no table, and neither is a function that gives rows.
	for _, q := range []string{
		"WITH room_things (id) AS (SELECT id FROM racks) SELECT count(*) FROM room_things",
		"WITH a AS (SELECT 1 AS i), b AS (SELECT i FROM a) SELECT count(*) FROM b JOIN a ON a.i = b.i",
		"SELECT count(*) FROM (SELECT id FROM racks) x, devices d WHERE d.id = x.id",
	} {
		var n int
		if err := s.Read().QueryRowContext(some, q).Scan(&n); err != nil {
			t.Errorf("%s: %v", q, err)
		}
	}
	// What MySQL has in other words.
	if name := unruled("SELECT 1 FROM devices d, racks x WHERE d.id IS NOT DISTINCT FROM x.id AND EXISTS (SELECT 1 FROM rooms)"); name != "" {
		t.Errorf("%s is taken for a table", name)
	}
	// Who sees everything reads it.
	var n int
	if err := s.Read().QueryRowContext(context.Background(), "SELECT count(*) FROM room_notes").Scan(&n); err != nil || n != 1 {
		t.Errorf("%d %v", n, err)
	}
}

// What LLDP saw is held against the names of all devices by an index of them, which each database makes in its own way and
// for some texts alone. Without one a page took half a minute with 20,000 devices.
func TestNeighborsAreJoinedByAnIndex(t *testing.T) {
	s := open(t)
	if s.Kind() == Postgres {
		t.Skip("it makes a hash of them")
	}
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		for i := range 300 {
			var id int64
			if err := tx.QueryRow("INSERT INTO devices (name, kind, recorded_hostname, created_at, updated_at) VALUES (?, 'server', ?, 1, 1)"+returning, fmt.Sprintf("cn%d.example.com", i), fmt.Sprintf("host%d", i)).Scan(&id); err != nil {
				return err
			}
			if _, err := tx.Exec("INSERT INTO observed_neighbors (device_id, local_port, chassis_id, system_name, port_id, mgmt_address, source) VALUES (?, 'eth0', '', ?, 'e1', '', 'ssh')", id, fmt.Sprintf("cn%d", 299-i)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ctx := WithAccess(context.Background(), everyScope()["all"])
	query, err := s.scoping.sql(ctx, "SELECT count(*) FROM observed_neighbors", false)
	if err != nil {
		t.Fatal(err)
	}
	how := "EXPLAIN "
	if s.Kind() == SQLite {
		how = "EXPLAIN QUERY PLAN "
	}
	rows, err := s.Read().Query(how + query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var plan strings.Builder
	found := false
	for rows.Next() {
		row, to := make([]sql.NullString, len(cols)), make([]any, len(cols))
		for i := range row {
			to[i] = &row[i]
		}
		if err := rows.Scan(to...); err != nil {
			t.Fatal(err)
		}
		line := ""
		for _, v := range row {
			line += v.String + " "
		}
		plan.WriteString(line + "\n")
		found = found || strings.Contains(line, "x USING AUTOMATIC") || strings.Contains(line, " on x using <auto_key") || strings.Contains(line, "<derived") && (strings.Contains(line, " ref ") || strings.Contains(line, "hash join"))
	}
	if !found {
		t.Errorf("the names of the devices are gone through for every neighbor:\n%s", plan.String())
	}
}
