package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
)

// The schema changes, one numbered file each, run in order once.
//
//go:embed migrations/*.sql
var migrations embed.FS

// migration is one numbered file of the schema.
type migration struct {
	n    int
	name string
	sql  string
}

// loadMigrations reads the numbered files in order, and refuses two files with one number or a
// file without one: a gap in numbering is fine, a doubt about the order is not.
func loadMigrations() ([]migration, error) {
	entries, err := fs.ReadDir(migrations, "migrations")
	if err != nil {
		return nil, err
	}
	var out []migration
	seen := map[int]string{}
	for _, e := range entries {
		num, _, ok := strings.Cut(e.Name(), "_")
		n, err := strconv.Atoi(num)
		if !ok || err != nil || n < 1 {
			return nil, fmt.Errorf("migration %s: the name does not start with a number and _", e.Name())
		}
		if other, dup := seen[n]; dup {
			return nil, fmt.Errorf("migrations %s and %s have the same number", other, e.Name())
		}
		seen[n] = e.Name()
		b, err := migrations.ReadFile("migrations/" + e.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, migration{n: n, name: e.Name(), sql: string(b)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].n < out[j].n })
	return out, nil
}

// migrate runs the migrations the database has not had, each in its own transaction, and notes
// the number of the last one in SQLite's user_version.
func (s *Store) migrate(ctx context.Context) error {
	ms, err := loadMigrations()
	if err != nil {
		return err
	}
	var have int
	if err := s.w.QueryRowContext(ctx, "PRAGMA user_version").Scan(&have); err != nil {
		return err
	}
	// A database from a newer dcimsum has tables this one does not know: writing to it could
	// break it for the newer one, so it is not opened.
	if last := ms[len(ms)-1].n; have > last {
		return fmt.Errorf("the database is at schema %d, made by a newer dcimsum than this one (schema %d)", have, last)
	}
	for _, m := range ms {
		if m.n <= have {
			continue
		}
		err := s.Write(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, m.sql); err != nil {
				return fmt.Errorf("%s: %w", m.name, err)
			}
			// PRAGMA takes no parameters; n is a number we made, not input.
			_, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", m.n))
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// SchemaVersion is the number of the last migration the database has had.
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	var n int
	err := s.r.QueryRowContext(ctx, "PRAGMA user_version").Scan(&n)
	return n, err
}
