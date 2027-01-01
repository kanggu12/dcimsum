package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// kindOfTable is what kind of data a table has, for the page that shows what the data takes. One that is
// not here is part of the record.
var kindOfTable = map[string]string{
	"samples":      "readings",
	"sample_hours": "hours", "sample_series": "hours", "place_hours": "hours", "device_peaks": "hours", "energy_hours": "hours", "reliability_spans": "hours",
	"runs": "runs", "raw_outputs": "runs", "jobs": "runs",
	"facts": "facts", "fact_missing": "facts", "device_now": "facts", "drift_items": "facts", "observed_addresses": "facts", "observed_macs": "facts", "observed_neighbors": "facts",
	"fact_changes": "changes",
	"issues":       "issues", "reliability_issues": "issues",
	"alert_sends": "alerts", "tickets": "alerts", "ticket_issues": "alerts", "alert_told": "alerts", "quiet_times": "alerts", "quiet_targets": "alerts",
	"audit": "audit", "power_actions": "audit", "power_steps": "audit",
	"photos": "photos", "room_pictures": "photos", "text_pictures": "photos",
	"serial_log": "serial", "device_events": "events",
}

// KeptBy are the settings that say how long each kind is kept.
var KeptBy = map[string]string{
	"readings": "retention.samples_days", "hours": "retention.sample_hours_days", "runs": "retention.runs_days", "changes": "retention.fact_changes_days",
	"issues": "retention.issues_days", "alerts": "retention.alerts_days", "audit": "retention.audit_days", "serial": "retention.serial_days", "events": "retention.events_days",
}

// storageKept is for how many days the sizes of the past are kept.
const storageKept = 400

// tableSizes asks the database what each table takes, with its indexes, and about how many rows it has.
func (s *Store) tableSizes(ctx context.Context) (map[string][2]int64, error) {
	var q string
	switch s.kind {
	case SQLite:
		if sqliteVFS != "" {
			return s.contentSizes(ctx)
		}
		// Every page is looked at, which takes about half a second for each gigabyte and holds up nobody. Added up by
		// dbstat itself: a line for each page, added up here, had one core busy for a minute with six gigabytes, at
		// every start and once a day.
		q = `SELECT coalesce(m.tbl_name, d.name), sum(d.pgsize), sum(iif(d.name = m.tbl_name, d.ncell, 0))
			FROM dbstat d LEFT JOIN sqlite_schema m ON m.name = d.name WHERE d.aggregate = TRUE GROUP BY 1`
	case Postgres:
		q = `SELECT c.relname, pg_total_relation_size(c.oid), CAST(greatest(c.reltuples, 0) AS bigint)
			FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = current_schema() AND c.relkind = 'r'`
	default:
		q = `SELECT table_name, coalesce(data_length, 0) + coalesce(index_length, 0), coalesce(table_rows, 0)
			FROM information_schema.tables WHERE table_schema = database() AND table_type = 'BASE TABLE'`
	}
	rows, err := s.Read().QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	out := map[string][2]int64{}
	for rows.Next() {
		var name string
		var bytes, n int64
		if err := rows.Scan(&name, &bytes, &n); err != nil {
			rows.Close()
			return nil, err
		}
		out[name] = [2]int64{bytes, n}
	}
	if err := closeRows(rows); err != nil || s.kind != SQLite {
		return out, err
	}
	// The cells of all pages are the rows of a table that is kept by its key. In the others those of the inner pages are no
	// rows, and what they have is counted: by the smallest index, all of them together take less than a tenth of a second.
	rows, err = s.Read().QueryContext(ctx, "SELECT name FROM pragma_table_list WHERE schema = 'main' AND type = 'table' AND wr = 0 AND name <> 'sqlite_schema'")
	if err != nil {
		return nil, err
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, err
		}
		names = append(names, name)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	for _, name := range names {
		v, ok := out[name]
		if !ok {
			continue
		}
		if err := s.Read().QueryRowContext(ctx, `SELECT count(*) FROM "`+name+`"`).Scan(&v[1]); err != nil {
			return nil, err
		}
		out[name] = v
	}
	return out, nil
}

// contentSizes is tableSizes for an SQLite that cannot look at its pages, as the one in a browser: what the values
// of each table take, which is somewhat less than its pages.
func (s *Store) contentSizes(ctx context.Context) (map[string][2]int64, error) {
	rows, err := s.Read().QueryContext(ctx, `SELECT m.name, group_concat('ifnull(octet_length("' || c.name || '"), 0)', ' + ')
		FROM sqlite_schema m JOIN pragma_table_info(m.name) c WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%' GROUP BY 1`)
	if err != nil {
		return nil, err
	}
	columns := map[string]string{}
	for rows.Next() {
		var name, sum string
		if err := rows.Scan(&name, &sum); err != nil {
			rows.Close()
			return nil, err
		}
		columns[name] = sum
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	out := map[string][2]int64{}
	for name, sum := range columns {
		var v [2]int64
		if err := s.Read().QueryRowContext(ctx, `SELECT ifnull(sum(`+sum+`), 0), count(*) FROM "`+name+`"`).Scan(&v[0], &v[1]); err != nil {
			return nil, err
		}
		out[name] = v
	}
	return out, nil
}

// MeasureStorage looks at what each kind of data takes and keeps it as today's.
func (s *Store) MeasureStorage(ctx context.Context) error {
	tables, err := s.tableSizes(ctx)
	if err != nil {
		return err
	}
	kinds := map[string][2]int64{}
	for name, v := range tables {
		k, ok := kindOfTable[name]
		if !ok {
			k = "record"
		}
		had := kinds[k]
		kinds[k] = [2]int64{had[0] + v[0], had[1] + v[1]}
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		day, err := today(ctx, tx)
		if err != nil {
			return err
		}
		for k, v := range kinds {
			if _, err := tx.ExecContext(ctx, `INSERT INTO storage_days (day, kind, bytes, row_count) VALUES (?, ?, ?, ?)
				ON CONFLICT (day, kind) DO UPDATE SET bytes = excluded.bytes, row_count = excluded.row_count`, day, k, v[0], v[1]); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM storage_days WHERE day < ?", dayAfter(day, -storageKept)); err != nil {
			return err
		}
		return s.SetMeta(ctx, tx, "storage_at", fmt.Sprint(int64(model.Now())))
	})
}

// Storage is what the data takes: the kinds as they were last looked at, and the rest as it is now.
func (s *Store) Storage(ctx context.Context) (*model.Storage, error) {
	q := s.Read()
	out := &model.Storage{Kinds: []model.StorageKind{}, Days: []model.StorageDay{}, CanCompact: s.kind == SQLite, Compacting: s.compacting.Load()}
	at, err := s.GetMeta(ctx, q, "storage_at")
	if err != nil {
		return nil, err
	}
	if at != "" {
		var ms int64
		if _, err := fmt.Sscan(at, &ms); err == nil {
			out.At = (*model.Millis)(&ms)
		}
	}
	type size struct{ bytes, rows int64 }
	days := map[string]map[string]size{}
	rows, err := q.QueryContext(ctx, "SELECT day, kind, bytes, row_count FROM storage_days ORDER BY day DESC LIMIT ?", 90*10)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var day, kind string
		var v size
		if err := rows.Scan(&day, &kind, &v.bytes, &v.rows); err != nil {
			rows.Close()
			return nil, err
		}
		if days[day] == nil {
			days[day] = map[string]size{}
		}
		days[day][kind] = v
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	for day, kinds := range days {
		sum := int64(0)
		for _, v := range kinds {
			sum += v.bytes
		}
		out.Days = append(out.Days, model.StorageDay{Day: day, Bytes: sum})
	}
	sort.Slice(out.Days, func(i, j int) bool { return out.Days[i].Day < out.Days[j].Day })
	if n := len(out.Days); n > 90 {
		out.Days = out.Days[n-90:]
	}
	if n := len(out.Days); n > 0 {
		last := out.Days[n-1]
		// The first day of the last week, or the first there is.
		from, week := last, dayAfter(last.Day, -7)
		for _, d := range out.Days {
			if d.Day >= week {
				from = d
				break
			}
		}
		perDay := func(now, then int64) *int64 {
			a, err1 := time.Parse(time.DateOnly, from.Day)
			b, err2 := time.Parse(time.DateOnly, last.Day)
			if err1 != nil || err2 != nil || !b.After(a) {
				return nil
			}
			v := (now - then) / int64(b.Sub(a)/(24*time.Hour))
			return &v
		}
		out.PerDay = perDay(last.Bytes, from.Bytes)
		for kind, v := range days[last.Day] {
			out.Kinds = append(out.Kinds, model.StorageKind{Kind: kind, Rows: v.rows, Bytes: v.bytes, PerDay: perDay(v.bytes, days[from.Day][kind].bytes), Setting: KeptBy[kind]})
		}
		out.Bytes = last.Bytes
		sort.Slice(out.Kinds, func(i, j int) bool {
			a, b := out.Kinds[i], out.Kinds[j]
			return a.Bytes > b.Bytes || a.Bytes == b.Bytes && a.Kind < b.Kind
		})
	}
	if s.kind == SQLite {
		p, err := s.pages(ctx, q)
		if err != nil {
			return nil, err
		}
		out.Bytes, out.Unused = p.all*p.size, p.free*p.size
	}
	return out, nil
}

// pages are those of the file of an SQLite database.
type pages struct{ size, all, free int64 }

func (s *Store) pages(ctx context.Context, q querier) (p pages, err error) {
	err = q.QueryRowContext(ctx, "SELECT (SELECT page_size FROM pragma_page_size), (SELECT page_count FROM pragma_page_count), (SELECT freelist_count FROM pragma_freelist_count)").Scan(&p.size, &p.all, &p.free)
	return p, err
}

// ErrNoFile is the answer to compacting a database that is not in a file.
var ErrNoFile = errors.New("the database is on a server, which looks after its own files")

// ErrCompacting is the answer while that is at work.
var ErrCompacting = errors.New("the database is being compacted already")

// Compact writes the file of the database anew without what is free in it, and gives that back to the
// disk. Reading goes on meanwhile and writing waits, for about ten seconds for each gigabyte.
func (s *Store) Compact(ctx context.Context) error {
	if s.kind != SQLite {
		return ErrNoFile
	}
	if !s.compacting.CompareAndSwap(false, true) {
		return ErrCompacting
	}
	defer s.compacting.Store(false)
	p, err := s.pages(ctx, s.Read())
	if err != nil {
		return err
	}
	// It is written beside the database, and from there into it through the WAL.
	need := uint64(2*(p.all-p.free)*p.size) + LowSpace
	if free, err := s.freeBytes(); err == nil && free < need {
		return fmt.Errorf("%w: compacting takes up to %d MB and %d MB are free", ErrLowSpace, need>>20, free>>20)
	}
	s.writing.Add(1)
	defer s.writing.Add(-1)
	conn, err := s.w.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	for _, q := range []string{
		// Not where the system has its short-lived files, which may be memory and small.
		"PRAGMA temp_store_directory = '" + strings.ReplaceAll(filepath.Dir(s.path), "'", "''") + "'",
		// From now on it can be given back a piece at a time (see giveBack).
		"PRAGMA auto_vacuum = 2",
		"VACUUM",
		"PRAGMA wal_checkpoint(TRUNCATE)",
	} {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

// Much of a file may be free only for a while: a day's clean-up frees about a day of history, which the
// next day fills again. So what is free is given back when it is more than a quarter of the file and
// unusedLeast, as after a setting was made shorter, and a tenth is left.
const unusedLeast = 64 << 20

// GiveBack gives the disk what is free in the file of the database, when that is much, and says how many
// bytes that were. A file from before dcimsum 0.6.0 cannot do this until it was compacted once.
func (s *Store) GiveBack(ctx context.Context) (int64, error) {
	if s.kind != SQLite {
		return 0, nil
	}
	var mode int64
	if err := s.w.QueryRowContext(ctx, "SELECT auto_vacuum FROM pragma_auto_vacuum").Scan(&mode); err != nil || mode != 2 {
		return 0, err
	}
	p, err := s.pages(ctx, s.Read())
	if err != nil || p.free*4 < p.all || p.free*p.size < unusedLeast {
		return 0, err
	}
	began := p
	for p.free*10 > p.all {
		// A few megabytes at a time, and in between whoever stores something has their turn.
		if err := func() error {
			s.writing.Add(1)
			defer s.writing.Add(-1)
			rows, err := s.w.QueryContext(ctx, "PRAGMA incremental_vacuum(1000)")
			if err != nil {
				return err
			}
			for rows.Next() {
			}
			return closeRows(rows)
		}(); err != nil {
			return (began.all - p.all) * p.size, err
		}
		was := p.free
		if p, err = s.pages(ctx, s.Read()); err != nil || p.free >= was {
			return (began.all - p.all) * p.size, err
		}
	}
	return (began.all - p.all) * p.size, s.Settle(ctx)
}
