package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// A backup is an SQLite file whatever the data is in, so that one made of any database can be put
// into any other: that is also how an installation moves from one to another.

// own is the condition for the rows of meta that are about the database itself and not about what is
// in it.
const own = "(key IN ('writer', 'schema', 'health_probe') OR key LIKE 'writes:%')"

// ownTables are those that are about the servers at work on the database.
const ownTables = "('servers', 'leader', 'events', 'migrating')"

// copied is one table as the copy needs it.
type copied struct {
	name string
	// columns are those that are stored, not worked out from others, and types what each holds:
	// TEXT, INTEGER, REAL or BLOB.
	columns, types []string
	// key are the columns of the primary key, in order.
	key []string
	// counts is whether its ids count up and are never used again.
	counts bool
}

// tables reads what tables an SQLite database of this schema has, those that others refer to
// first. The schemas of the other databases have the same (TestMovesBetweenDatabases).
func (s *Store) tables(ctx context.Context) ([]copied, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT m.name, m.sql LIKE '%AUTOINCREMENT%' OR m.name = 'sample_series', c.name, c.type, c.pk
		FROM sqlite_master m JOIN pragma_table_xinfo(m.name) c ON c.hidden = 0
		WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite%' AND m.name NOT IN `+ownTables+` ORDER BY m.rootpage, c.cid`)
	if err != nil {
		return nil, err
	}
	var all []copied
	keys := map[string]map[int]string{}
	for rows.Next() {
		var t copied
		var col, typ string
		var pk int
		if err := rows.Scan(&t.name, &t.counts, &col, &typ, &pk); err != nil {
			rows.Close()
			return nil, err
		}
		if len(all) == 0 || all[len(all)-1].name != t.name {
			all = append(all, t)
			keys[t.name] = map[int]string{}
		}
		last := &all[len(all)-1]
		last.columns, last.types = append(last.columns, col), append(last.types, typ)
		if pk > 0 {
			keys[t.name][pk] = col
		}
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	refs := map[string][]string{}
	for i := range all {
		t := &all[i]
		for n := 1; n <= len(keys[t.name]); n++ {
			t.key = append(t.key, keys[t.name][n])
		}
		var to sql.NullString
		if err := s.r.QueryRowContext(ctx, `SELECT group_concat(DISTINCT "table") FROM pragma_foreign_key_list(?)`, t.name).Scan(&to); err != nil {
			return nil, err
		}
		if to.Valid {
			refs[t.name] = strings.Split(to.String, ",")
		}
	}
	// Each comes once all it refers to are there; a table that refers to itself does so to rows
	// that are older.
	var out []copied
	placed := map[string]bool{}
	for len(out) < len(all) {
		before := len(out)
		for _, t := range all {
			if placed[t.name] || slices.ContainsFunc(refs[t.name], func(r string) bool { return r != t.name && !placed[r] }) {
				continue
			}
			placed[t.name] = true
			out = append(out, t)
		}
		if len(out) == before {
			return nil, errors.New("the tables refer to each other in a circle")
		}
	}
	return out, nil
}

// copyTable writes every row of a table that from sees into to, and says how many there were.
func copyTable(ctx context.Context, from querier, to *sql.Tx, t copied) (int64, error) {
	where := ""
	if t.name == "meta" {
		where = " WHERE NOT " + own
	}
	order := t.key
	if len(order) == 0 {
		order = t.columns
	}
	rows, err := from.QueryContext(ctx, "SELECT "+strings.Join(t.columns, ", ")+" FROM "+t.name+where+" ORDER BY "+strings.Join(order, ", "))
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var n int64
	out := batch{tx: to, into: "INSERT INTO " + t.name + " (" + strings.Join(t.columns, ", ") + ")"}
	vals := make([]any, len(t.columns))
	for rows.Next() {
		row := make([]any, len(t.columns))
		for i, typ := range t.types {
			switch typ {
			case "INTEGER":
				row[i] = new(sql.NullInt64)
			case "REAL":
				row[i] = new(sql.NullFloat64)
			case "BLOB":
				row[i] = new([]byte)
			default:
				row[i] = new(sql.NullString)
			}
		}
		if err := rows.Scan(row...); err != nil {
			return n, err
		}
		for i, v := range row {
			switch v := v.(type) {
			case *[]byte:
				// A nil slice goes as a null only as a plain nil.
				if vals[i] = nil; *v != nil {
					vals[i] = *v
				}
			case *sql.NullString:
				vals[i] = *v
			case *sql.NullInt64:
				vals[i] = *v
			case *sql.NullFloat64:
				vals[i] = *v
			}
		}
		n++
		if err := out.add(ctx, vals...); err != nil {
			return n, err
		}
	}
	if err := rows.Err(); err != nil {
		return n, err
	}
	return n, out.write(ctx)
}

// lastID is the highest id a table ever gave, which a row that is gone may have had.
func (s *Store) lastID(ctx context.Context, q querier, table string) (int64, error) {
	var id sql.NullInt64
	var err error
	switch s.kind {
	case SQLite:
		// A table whose ids are only those that are there is not in sqlite_sequence.
		err = q.QueryRowContext(ctx, "SELECT max(n) FROM (SELECT max(seq) AS n FROM sqlite_sequence WHERE name = ? UNION ALL SELECT max(id) FROM "+table+")", table).Scan(&id)
	case Postgres:
		err = q.QueryRowContext(ctx, "SELECT max(last_value) FROM pg_sequences WHERE schemaname = current_schema() AND sequencename = ?", table+"_id_seq").Scan(&id)
	default:
		err = q.QueryRowContext(ctx, "SELECT max(auto_increment) - 1 FROM information_schema.tables WHERE table_schema = database() AND table_name = ?", table).Scan(&id)
	}
	return id.Int64, err
}

// copyAll copies everything that from sees into to's transaction.
func copyAll(ctx context.Context, from *Store, rtx, wtx *sql.Tx, to *Store, all []copied) (map[string]int64, error) {
	last := map[string]int64{}
	for _, t := range all {
		n, err := copyTable(ctx, rtx, wtx, t)
		if value := twice(err); value != "" {
			return nil, fmt.Errorf("copying %s: %q is there twice for this database, to which É and é are one letter: rename one of the two where the backup was made and make another", t.name, value)
		}
		if err != nil {
			return nil, fmt.Errorf("copying %s: %w", t.name, err)
		}
		// Counted in the copy: a row that did not arrive is found here and not when it is missed.
		where := ""
		if t.name == "meta" {
			where = " WHERE NOT " + own
		}
		var got int64
		if err := wtx.QueryRowContext(ctx, "SELECT count(*) FROM "+t.name+where).Scan(&got); err != nil {
			return nil, err
		}
		if got != n {
			return nil, fmt.Errorf("copying %s: %d rows were read and %d are there", t.name, n, got)
		}
		if !t.counts {
			continue
		}
		id, err := from.lastID(ctx, rtx, t.name)
		if err != nil {
			return nil, err
		}
		if id > 0 {
			last[t.name] = id
		}
	}
	return last, nil
}

// countOn makes the tables give ids past the ones they had, inside the transaction of the copy.
func (s *Store) countOn(ctx context.Context, tx *sql.Tx, last map[string]int64) error {
	for name, id := range last {
		var err error
		switch s.kind {
		case SQLite:
			if _, err = tx.ExecContext(ctx, "DELETE FROM sqlite_sequence WHERE name = ?", name); err == nil {
				_, err = tx.ExecContext(ctx, "INSERT INTO sqlite_sequence (name, seq) VALUES (?, ?)", name, id)
			}
		case Postgres:
			_, err = tx.ExecContext(ctx, "SELECT setval(pg_get_serial_sequence('"+name+"', 'id'), ?)", id)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Readings are the tables with what the graphs are drawn of, nearly all of a large database, and with what
// serial ports printed.
var Readings = []string{"samples", "sample_hours", "sample_series", "place_hours", "serial_log"}

// fileOf copies the database into a new SQLite file at dest, which is there and empty, row by row: that of
// a server, or one of which some tables stay behind.
func (s *Store) fileOf(ctx context.Context, dest string, without []string) error {
	if err := s.CheckSchema(ctx); err != nil {
		return err
	}
	to, err := openDB(ctx, dest, true)
	if err != nil {
		return err
	}
	defer to.Close()
	all, err := to.tables(ctx)
	if err != nil {
		return err
	}
	all = slices.DeleteFunc(all, func(t copied) bool { return slices.Contains(without, t.name) })
	// One view of everything, however long it takes; writers go on.
	rtx, err := s.r.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer rtx.Rollback()
	// A table with years of readings takes as long as it takes.
	if limit := s.readLimit(0); limit != "" {
		if _, err := rtx.ExecContext(ctx, limit); err != nil {
			return err
		}
		defer rtx.ExecContext(context.WithoutCancel(ctx), s.readLimit(longestRead))
	}
	err = to.Write(ctx, func(tx *sql.Tx) error {
		last, err := copyAll(ctx, s, rtx, tx, to, all)
		if err != nil {
			return err
		}
		return to.countOn(ctx, tx, last)
	})
	if err != nil {
		return err
	}
	// One file and nothing beside it, which takes the only connection there is.
	if err := to.Settle(ctx); err != nil {
		return err
	}
	if err := to.r.Close(); err != nil {
		return err
	}
	_, err = to.w.ExecContext(ctx, "PRAGMA journal_mode = DELETE")
	return err
}

// Replace puts what a backup holds in the place of everything in the database of a server. The
// backup is one of this schema. Nobody is signed in afterwards, and e says who did it.
func (s *Store) Replace(ctx context.Context, from *Store, e *model.AuditEntry) error {
	if s.d == nil {
		return errors.New("only the database of a server is replaced row by row")
	}
	all, err := from.tables(ctx)
	if err != nil {
		return err
	}
	rtx, err := from.r.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer rtx.Rollback()
	var last map[string]int64
	err = s.Write(ctx, func(tx *sql.Tx) error {
		for _, t := range slices.Backward(all) {
			where := ""
			if t.name == "meta" {
				where = " WHERE NOT " + own
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM "+t.name+where); err != nil {
				return err
			}
		}
		if last, err = copyAll(ctx, from, rtx, tx, s, all); err != nil {
			return err
		}
		if err := s.countOn(ctx, tx, last); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions"); err != nil {
			return err
		}
		return s.AddAudit(ctx, tx, e)
	})
	if err != nil || s.kind == Postgres {
		return err
	}
	// MySQL ends the transaction with a change of a table, so this comes after. It has counted up
	// to the highest id that is there by itself.
	for name, id := range last {
		now, err := s.lastID(ctx, s.w, name)
		if err != nil {
			return err
		}
		if now < id {
			if _, err := s.w.ExecContext(ctx, fmt.Sprintf("ALTER TABLE %s AUTO_INCREMENT = %d", name, id+1)); err != nil {
				return err
			}
		}
	}
	return nil
}
