package store

import (
	"context"
	"database/sql"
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

// FillAsOf fills to, a database at an older schema, with the rows that from has in the tables and
// columns of that schema, the way a move between databases copies them. shape is an SQLite database
// at the same older schema: what tables it has, and in which order they refer to each other, is read
// from it. So a database stands as an earlier release would have kept the same data, whatever the
// code of today writes beside it.
func FillAsOf(t *testing.T, from, shape, to *Store) {
	t.Helper()
	ctx := context.Background()
	all, err := shape.tables(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rtx, err := from.r.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer rtx.Rollback()
	err = to.Write(ctx, func(tx *sql.Tx) error {
		last, err := copyAll(ctx, from, rtx, tx, to, all)
		if err != nil {
			return err
		}
		// The ids given next go past those copied, as after a move.
		return to.countOn(ctx, tx, last)
	})
	if err != nil {
		t.Fatal(err)
	}
}
