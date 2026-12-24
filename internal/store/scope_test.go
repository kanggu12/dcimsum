package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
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
		if !slices.Contains(have, name) && !slices.Contains([]string{"my_rooms", "my_racks", "named_racks", "my_devices", "room_racks", "both_ends", "all_quiet", "room_checks"}, name) {
			t.Errorf("scope.go has a rule for %s, which is no table", name)
		}
		for col := range r.empty {
			if !slices.Contains(s.scoping.columns[name], col) {
				t.Errorf("%s has no column %s to leave empty", name, col)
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
