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
// The files of one number say the same for each kind of database. SQLite's are where the tables are
// described.
//
//go:embed migrations/*/*.sql
var migrations embed.FS

// folder is where the migrations for the database are.
func (s *Store) folder() string {
	switch s.kind {
	case Postgres:
		return "postgres"
	case MySQL, MariaDB:
		return "mysql"
	}
	return "sqlite"
}

// migration is one numbered file of the schema.
type migration struct {
	n    int
	name string
	sql  string
}

// loadMigrations reads the numbered files in order, and refuses two files with one number or a
// file without one: a gap in numbering is fine, a doubt about the order is not.
func loadMigrations(folder string) ([]migration, error) {
	entries, err := fs.ReadDir(migrations, "migrations/"+folder)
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
		b, err := migrations.ReadFile("migrations/" + folder + "/" + e.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, migration{n: n, name: e.Name(), sql: string(b)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].n < out[j].n })
	return out, nil
}

// migrate runs the migrations the database has not had, each in its own transaction, and notes
// the number of the last one in SQLite's user_version. On a server it is a row of the table meta.
func (s *Store) migrate(ctx context.Context) error {
	ms, err := loadMigrations(s.folder())
	if err != nil {
		return err
	}
	if s.d != nil {
		return s.migrateServer(ctx, ms)
	}
	return s.migrateWith(ctx, ms)
}

// migrateWith runs ms on the writing connection with foreign keys off. A migration that changes
// a table makes a new one, copies the rows, drops the old one and renames the new: with foreign
// keys on, dropping the old one deletes what refers to its rows, in every table that cascades.
// SQLite ignores the setting inside a transaction, so it is set on the connection first, and
// each migration ends by checking that every reference still finds its row.
func (s *Store) migrateWith(ctx context.Context, ms []migration) error {
	// The writing pool has one connection: holding it, no other write of this process runs.
	conn, err := s.w.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return err
	}
	err = runMigrations(ctx, conn, ms)
	// On again before the connection goes back to the pool, whatever happened: every write after
	// this one runs on it.
	if _, onErr := conn.ExecContext(context.WithoutCancel(ctx), "PRAGMA foreign_keys = ON"); onErr != nil && err == nil {
		err = onErr
	}
	return err
}

// runMigrations runs the next migration the database has not had, one transaction each, until
// there is none.
func runMigrations(ctx context.Context, conn *sql.Conn, ms []migration) error {
	last := ms[len(ms)-1].n
	for {
		// BEGIN IMMEDIATE (see dsn): the version is read under the write lock, so another
		// process that opens the same database at the same time waits, and then finds the
		// migration done instead of running it again.
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		done, err := runNext(ctx, tx, ms, last)
		if err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		if done {
			return nil
		}
	}
}

// runNext runs the first migration past the database's version in tx, and says when there was
// none left.
func runNext(ctx context.Context, tx *sql.Tx, ms []migration, last int) (bool, error) {
	var have int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&have); err != nil {
		return false, err
	}
	// A database from a newer dcimsum has tables this one does not know: writing to it could
	// break it for the newer one, so it is not opened.
	if have > last {
		return false, fmt.Errorf("the database is at schema %d, made by a newer dcimsum than this one (schema %d)", have, last)
	}
	for _, m := range ms {
		if m.n <= have {
			continue
		}
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			return false, fmt.Errorf("%s: %w", m.name, err)
		}
		if err := foreignKeyCheck(ctx, tx); err != nil {
			return false, fmt.Errorf("%s: %w", m.name, err)
		}
		// PRAGMA takes no parameters; n is a number we made, not input.
		_, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", m.n))
		return false, err
	}
	return true, nil
}

// foreignKeyCheck fails when a row refers to one that is not there, naming the first.
func foreignKeyCheck(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		return closeRows(rows)
	}
	var table, parent string
	var rowid sql.NullInt64
	var fk int
	if err := rows.Scan(&table, &rowid, &parent, &fk); err != nil {
		return err
	}
	return fmt.Errorf("row %d of %s refers to a row of %s that is not there", rowid.Int64, table, parent)
}

// CheckSchema tells whether the database is at the schema of this dcimsum, for a command that
// writes to it without bringing it up to date: that is the server's work when it starts, and a
// command that ran it could change a database the running server of another version uses.
func (s *Store) CheckSchema(ctx context.Context) error {
	ms, err := loadMigrations(s.folder())
	if err != nil {
		return err
	}
	have, err := s.SchemaVersion(ctx)
	if err != nil {
		return err
	}
	switch last := ms[len(ms)-1].n; {
	case have < last:
		return fmt.Errorf("the database is at schema %d and this dcimsum at schema %d; the server of this version brings it up to date when it starts", have, last)
	case have > last:
		return fmt.Errorf("the database is at schema %d, made by a newer dcimsum than this one (schema %d)", have, last)
	}
	return nil
}

// SchemaVersion is the number of the last migration the database has had.
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	var n int
	if s.d != nil {
		n, _, err := s.serverSchema(ctx, s.r)
		return n, err
	}
	err := s.r.QueryRowContext(ctx, "PRAGMA user_version").Scan(&n)
	return n, err
}
