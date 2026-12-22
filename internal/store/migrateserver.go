package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/kanggu12/dcimsum/internal/store/dialect"
)

// serverSchema is the number of the last migration the database of a server has had, and whether it
// has dcimsum's table of facts about itself, where that is kept.
func (s *Store) serverSchema(ctx context.Context, q querier) (n int, begun bool, err error) {
	if err := q.QueryRowContext(ctx, "SELECT count(*) > 0 FROM information_schema.tables WHERE table_name = 'meta' AND table_schema = "+s.here()).Scan(&begun); err != nil || !begun {
		return 0, false, err
	}
	var v string
	err = q.QueryRowContext(ctx, "SELECT value FROM meta WHERE key = 'schema'").Scan(&v)
	if err == sql.ErrNoRows {
		return 0, false, nil
	}
	if err == nil {
		_, err = fmt.Sscan(v, &n)
	}
	return n, true, err
}

// here is what the database or the schema in use is called in SQL.
func (s *Store) here() string {
	if s.kind == Postgres {
		return "current_schema()"
	}
	return "database()"
}

// migrateServer runs the migrations that the database of a server has not had. PostgreSQL does each
// in a transaction. MySQL keeps every statement as it comes, so there a migration that was cut off
// is run again from its first statement, and each of them passes over what is done.
func (s *Store) migrateServer(ctx context.Context, ms []migration) error {
	last := ms[len(ms)-1].n
	if have, _, err := s.serverSchema(ctx, s.w); err == nil && have == last {
		// Read only, as a server that starts while another one stores something large would wait for it.
		var there int
		if err := s.w.QueryRowContext(ctx, "SELECT count(*) FROM meta WHERE key = ?", writesRow(last)).Scan(&there); err == nil && there == 1 {
			s.schema = last
			return nil
		}
	}
	// Two servers that start on a new database at once: the second waits here and finds it made.
	conn, err := s.w.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	release, err := s.lockMigration(ctx, conn)
	if err != nil {
		return err
	}
	defer release()

	have, begun, err := s.serverSchema(ctx, conn)
	if err != nil {
		return err
	}
	s.schema = last
	if have > last {
		return fmt.Errorf("the database is at schema %d, made by a newer dcimsum than this one (schema %d)", have, last)
	}
	if !begun {
		if err := s.begin(ctx, conn, ms[0]); err != nil {
			return err
		}
	}
	if have < last && begun {
		// From here no server that is at work on it stores anything more: what they know of the tables
		// is over. The first of the two is for those of 0.5.0 and later, and waits for the write that
		// one of them is in; the other for those before.
		if _, err := conn.ExecContext(ctx, "DELETE FROM meta WHERE key LIKE 'writes:%'"); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, "UPDATE meta SET value = 'a newer one' WHERE key = 'writer'"); err != nil {
			return err
		}
	}
	for _, m := range ms {
		if m.n <= have {
			continue
		}
		if err := s.migrateOne(ctx, conn, m); err != nil {
			return fmt.Errorf("%s: %w", m.name, err)
		}
	}
	// The row that every write begins with (see Write), last: writes go through once all is done. It
	// is looked for each time, as a migration may have been cut off right before this.
	_, err = conn.ExecContext(ctx, "INSERT INTO meta (key, value) VALUES (?, '0') ON CONFLICT DO NOTHING", writesRow(last))
	return err
}

// begin makes the table meta in a database that has none, so that a first migration that is cut
// off is known for one. A database with a table of another program that has the name of one of
// dcimsum's is refused: its rows would be taken for dcimsum's.
func (s *Store) begin(ctx context.Context, conn *sql.Conn, first migration) error {
	var meta string
	for _, st := range s.statements(first) {
		name := made(st)
		if name == "" {
			continue
		}
		if name == "meta" {
			meta = st
		}
		var there bool
		if err := conn.QueryRowContext(ctx, "SELECT count(*) > 0 FROM information_schema.tables WHERE table_name = ? AND table_schema = "+s.here(), name).Scan(&there); err != nil {
			return err
		}
		if there && name == "meta" && s.kind != Postgres {
			// One with nothing in it is what a first start leaves that was cut off right here.
			if err := conn.QueryRowContext(ctx, "SELECT count(*) > 0 FROM meta").Scan(&there); err != nil {
				return err
			}
		}
		if there {
			return fmt.Errorf("it has a table %s that is not dcimsum's: give dcimsum a database of its own", name)
		}
	}
	if s.kind == Postgres {
		// The names that are one in any case are of a type of its own there.
		if _, err := conn.ExecContext(ctx, "CREATE EXTENSION IF NOT EXISTS citext"); err != nil {
			var pg *pgconn.PgError
			if errors.As(err, &pg) && pg.Code == "42501" {
				return errors.New("the database needs the extension citext, and this user may not add it: run CREATE EXTENSION citext in it as its owner or a superuser")
			}
			return err
		}
		return nil
	}
	if _, err := conn.ExecContext(ctx, dialect.Own+meta); err != nil {
		return err
	}
	_, err := conn.ExecContext(ctx, "INSERT INTO meta (key, value) VALUES ('schema', '0') ON CONFLICT DO NOTHING")
	return err
}

// made is the table a statement makes, or empty.
func made(statement string) string {
	rest, ok := strings.CutPrefix(statement, "CREATE TABLE ")
	if !ok {
		return ""
	}
	rest = strings.TrimPrefix(rest, "IF NOT EXISTS ")
	name, _, _ := strings.Cut(rest, " ")
	return name
}

// added is the table and the column that a statement adds one to, or empty.
func added(statement string) (table, column string) {
	words := strings.Fields(statement)
	if len(words) < 6 || !slices.Equal(words[:2], []string{"ALTER", "TABLE"}) || !slices.Equal(words[3:5], []string{"ADD", "COLUMN"}) {
		return "", ""
	}
	return words[2], words[5]
}

// done is whether a statement is one of a migration that was cut off before, as far as the statement
// cannot say it itself: MySQL makes a table or an index only where there is none, and has no such
// words for a column.
func (s *Store) done(ctx context.Context, tx *sql.Tx, statement string) (yes bool, err error) {
	table, column := added(statement)
	if s.kind == Postgres || table == "" {
		return false, nil
	}
	err = tx.QueryRowContext(ctx, "SELECT count(*) > 0 FROM information_schema.columns WHERE table_name = ? AND column_name = ? AND table_schema = "+s.here(), table, column).Scan(&yes)
	return yes, err
}

// statements are those of a migration, without the comments before them.
func (s *Store) statements(m migration) []string {
	var out []string
	for _, st := range strings.Split(m.sql, ";\n") {
		lines := strings.Split(st, "\n")
		for len(lines) > 0 && (strings.HasPrefix(lines[0], "--") || strings.TrimSpace(lines[0]) == "") {
			lines = lines[1:]
		}
		st = strings.TrimSpace(strings.Join(lines, "\n"))
		if st == "" {
			continue
		}
		if s.kind != Postgres {
			for mark, name := range s.collations() {
				st = strings.ReplaceAll(st, mark, name)
			}
		}
		out = append(out, st)
	}
	return out
}

// migrateOne runs a migration and notes its number.
func (s *Store) migrateOne(ctx context.Context, conn *sql.Conn, m migration) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, st := range s.statements(m) {
		if over, err := s.done(ctx, tx, st); err != nil {
			return err
		} else if over {
			continue
		}
		if _, err := tx.ExecContext(ctx, dialect.Own+st); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO meta (key, value) VALUES ('schema', ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value", fmt.Sprint(m.n)); err != nil {
		return err
	}
	return tx.Commit()
}

// lockMigration has one program at a time bring a database up to date. The database's own lock does for
// that on one server. In a cluster of which each node takes writes (Galera) that is known to one node
// only, and Percona's takes none at all: there it is a row of a table for it, which is its holder's
// until a time that this one moves on while it works.
func (s *Store) lockMigration(ctx context.Context, conn *sql.Conn) (release func(), err error) {
	if !s.galera {
		if err := s.lock(ctx, conn, "migrate", 60); err != nil {
			return nil, err
		}
		return func() { s.unlock(context.WithoutCancel(ctx), conn, "migrate") }, nil
	}
	for _, q := range []string{
		"CREATE TABLE IF NOT EXISTS migrating (id BIGINT NOT NULL PRIMARY KEY, server VARCHAR(64) NOT NULL, ends_at BIGINT NOT NULL)",
		"INSERT IGNORE INTO migrating (id, server, ends_at) VALUES (1, '', 0)",
	} {
		if _, err := conn.ExecContext(ctx, dialect.Own+q); err != nil && !conflict(err) {
			return nil, err
		}
	}
	take := func(ctx context.Context) (bool, error) {
		res, err := s.side.ExecContext(ctx, "UPDATE migrating SET server = ?, ends_at = "+s.now()+" + ? WHERE id = 1 AND (server = ? OR ends_at < "+s.now()+")", s.id, migrationHeld.Milliseconds(), s.id)
		if err != nil {
			if conflict(err) {
				return false, nil
			}
			return false, err
		}
		n, err := res.RowsAffected()
		return n == 1, err
	}
	from, said := time.Now(), false
	for end := from.Add(time.Minute); ; {
		if ok, err := take(ctx); err != nil {
			return nil, err
		} else if ok {
			break
		}
		if !said && time.Since(from) > 2*time.Second {
			slog.Info("waiting: another server brings the database up to date, or was at it and is gone")
			said = true
		}
		if time.Now().After(end) {
			return nil, ErrHeld
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	holds, stop := context.WithCancel(context.WithoutCancel(ctx))
	var done sync.WaitGroup
	done.Go(func() {
		for {
			select {
			case <-holds.Done():
				return
			case <-time.After(migrationHeld / 6):
				_, _ = take(holds)
			}
		}
	})
	return func() {
		stop()
		done.Wait()
		last, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, _ = s.side.ExecContext(last, "UPDATE migrating SET ends_at = 0 WHERE id = 1 AND server = ?", s.id)
	}, nil
}

// migrationHeld is for how long the row is a program's after it last said so.
const migrationHeld = 30 * time.Second
