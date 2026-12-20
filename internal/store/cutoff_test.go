package store

import (
	"context"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/kanggu12/dcimsum/internal/store/dialect"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// released is the schema of 0.1.0, the first release: its database is the oldest there is.
const released = 1

// openAt makes a database with the schema a release had, and gives where it is.
func openAt(t *testing.T, schema int) (*Store, string) {
	t.Helper()
	ctx := context.Background()
	where := storetest.Where(t, filepath.Join(t.TempDir(), "dcimsum.db"))
	var s *Store
	var err error
	if KindOf(where) == SQLite {
		s, err = openDB(ctx, where, false)
	} else {
		s, err = openServer(ctx, where, false)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ms := slices.DeleteFunc(migrationsOf(t, s), func(m migration) bool { return m.n > schema })
	if s.d != nil {
		err = s.migrateServer(ctx, ms)
	} else {
		err = s.migrateWith(ctx, ms)
	}
	if err != nil {
		t.Fatal(err)
	}
	return s, where
}

func migrationsOf(t *testing.T, s *Store) []migration {
	t.Helper()
	ms, err := loadMigrations(s.folder())
	if err != nil {
		t.Fatal(err)
	}
	return ms
}

// MySQL keeps each statement of a migration as it comes. One that was cut off, by a power cut or a
// database that went away, is run again from its beginning at the next start and gets to its end.
func TestMigrationCutOff(t *testing.T) {
	if s := open(t); s.Kind() == SQLite || s.Kind() == Postgres {
		t.Skip("a migration is one transaction there")
	}
	ctx := context.Background()
	fresh := schemaOf(t, open(t))
	probe, _ := openAt(t, released)
	for _, m := range migrationsOf(t, probe) {
		if m.n <= released {
			continue
		}
		all := len(probe.statements(m))
		// After the first statement, in the middle, and with all done but the note that it was.
		for _, done := range slices.Compact([]int{1, (all + 1) / 2, all}) {
			s, where := openAt(t, m.n-1)
			for _, st := range s.statements(m)[:done] {
				if _, err := s.w.ExecContext(ctx, dialect.Own+st); err != nil {
					t.Fatal(err)
				}
			}
			s.Close()
			again, err := Open(ctx, where)
			if err != nil {
				t.Errorf("%s cut off after %d of %d statements: %v", m.name, done, all, err)
				continue
			}
			if got := schemaOf(t, again); !reflect.DeepEqual(got, fresh) {
				t.Errorf("%s cut off after %d of %d statements:\n%v\n%v", m.name, done, all, got, fresh)
			}
			again.Close()
		}
	}
}
