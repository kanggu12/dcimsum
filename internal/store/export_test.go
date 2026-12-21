package store

import (
	"context"
	"testing"
)

// What the tests outside the package use, to make a database as an earlier release made it.

// MigrateTo brings a database that OpenAsIs opened to the schema of migration n and no further, as
// the release whose last migration was n left it.
func MigrateTo(t *testing.T, s *Store, n int) {
	t.Helper()
	ms, err := loadMigrations(s.folder())
	if err != nil {
		t.Fatal(err)
	}
	var upTo []migration
	for _, m := range ms {
		if m.n <= n {
			upTo = append(upTo, m)
		}
	}
	if s.d != nil {
		err = s.migrateServer(context.Background(), upTo)
	} else {
		err = s.migrateWith(context.Background(), upTo)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// Rows is every row of every table the database has now, as text by column, without the number of
// the schema; and the tables, to read the same columns of them again after an upgrade.
func Rows(t *testing.T, s *Store, tables map[string][]schemaColumn) (map[string][]map[string]string, map[string][]schemaColumn) {
	t.Helper()
	if tables == nil {
		tables = schemaOf(t, s)
	}
	out := everything(t, s, tables)
	delete(out, "meta")
	return out, tables
}
