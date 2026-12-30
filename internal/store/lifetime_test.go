package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// A history of many pieces goes to its last row, and somebody who stores something meanwhile has their turn
// between two of them.
func TestPruneInPieces(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	const rows = 12_000
	write(t, s, func(tx *sql.Tx) error {
		for i := 0; i < rows; i += 500 {
			var args []any
			for k := range 500 {
				args = append(args, int64(i+k), "update", "room", "ops")
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO audit (at, action, entity, actor) VALUES (?, ?, ?, ?)"+strings.Repeat(", (?, ?, ?, ?)", 499), args...); err != nil {
				return err
			}
		}
		return nil
	})
	done := make(chan error, 1)
	go func() {
		n, err := s.Prune(ctx, Ends{Audit: rows - 10})
		if err == nil && n != rows-10 {
			err = fmt.Errorf("%d rows went", n)
		}
		done <- err
	}()
	var stored int
	for {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			var left int
			if err := s.Read().QueryRowContext(ctx, "SELECT count(*) FROM audit").Scan(&left); err != nil || left != 10 {
				t.Errorf("%d are left, %v", left, err)
			}
			if stored < 2 {
				t.Errorf("%d writes had their turn", stored)
			}
			return
		default:
			write(t, s, func(tx *sql.Tx) error { return s.SetMeta(ctx, tx, "turn", fmt.Sprint(stored)) })
			stored++
		}
	}
}

// A table of many pages is as large as its pages are one by one, and has the rows that it has, whether it is kept by its
// key or by a number of its own.
func TestTableSizes(t *testing.T) {
	s := open(t)
	if s.kind != SQLite {
		t.Skip("a database on a server is asked for its own sizes")
	}
	ctx := context.Background()
	write(t, s, func(tx *sql.Tx) error {
		for _, q := range []string{
			"INSERT INTO devices (id, name, kind, status, created_at, updated_at) VALUES (1, 'n1', 'server', 'active', 0, 0)",
			`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 30000)
				INSERT INTO samples (device_id, source, at, data) SELECT 1, 'bmc', i, randomblob(150) FROM n`,
			// Some with more than fits into a page.
			`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 30000)
				INSERT INTO audit (at, action, entity, actor, summary) SELECT i, 'update', 'room', 'ops', printf('%.*c', iif(i % 500, 60, 9000), 'x') FROM n`,
			"DELETE FROM samples WHERE at BETWEEN 5000 AND 9000",
			"DELETE FROM audit WHERE at % 3 = 0",
		} {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return err
			}
		}
		return nil
	})
	sizes, err := s.tableSizes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := s.r.QueryContext(ctx, `SELECT coalesce(m.tbl_name, d.name), sum(d.pgsize), count(DISTINCT d.pagetype)
		FROM dbstat d LEFT JOIN sqlite_schema m ON m.name = d.name GROUP BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	pages, inner := map[string]int64{}, map[string]bool{}
	for rows.Next() {
		var name string
		var bytes, kinds int64
		if err := rows.Scan(&name, &bytes, &kinds); err != nil {
			t.Fatal(err)
		}
		pages[name], inner[name] = bytes, kinds > 1
	}
	if err := closeRows(rows); err != nil {
		t.Fatal(err)
	}
	if len(sizes) != len(pages) || !inner["samples"] || !inner["audit"] {
		t.Fatalf("%d tables by the sizes and %d by the pages, with inner pages in %v", len(sizes), len(pages), inner)
	}
	for name, bytes := range pages {
		var n int64
		if name != "sqlite_schema" {
			if err := s.r.QueryRowContext(ctx, `SELECT count(*) FROM "`+name+`"`).Scan(&n); err != nil {
				t.Fatal(err)
			}
		}
		if sizes[name] != [2]int64{bytes, n} {
			t.Errorf("%s: %v, and by its pages %d bytes with %d rows", name, sizes[name], bytes, n)
		}
	}
}

// What the data takes is told by kind, with how it grew since the days before.
func TestStorage(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	if v, err := s.Storage(ctx); err != nil || v.At != nil || len(v.Kinds) != 0 || v.PerDay != nil {
		t.Fatalf("%+v, %v", v, err)
	}
	write(t, s, func(tx *sql.Tx) error {
		for i := range 300 {
			if _, err := tx.ExecContext(ctx, "INSERT INTO audit (at, action, entity, actor, summary) VALUES (?, 'update', 'room', 'ops', ?)", i, strings.Repeat("x", 2000)); err != nil {
				return err
			}
		}
		return nil
	})
	if s.kind == Postgres {
		// The rows are counted by the server's own clean-up.
		if _, err := s.w.ExecContext(ctx, "ANALYZE audit"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.MeasureStorage(ctx); err != nil {
		t.Fatal(err)
	}
	if s.kind == SQLite {
		// The same without a look at the pages, which the SQLite in a browser cannot take.
		pages, err := s.tableSizes(ctx)
		if err != nil {
			t.Fatal(err)
		}
		content, err := s.contentSizes(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for name, p := range pages {
			if c, ok := content[name]; strings.HasPrefix(name, "sqlite_") == ok || ok && (c[0] > p[0] || c[1] != p[1]) {
				t.Errorf("%s: %v by its pages, %v by what is in it", name, p, c)
			}
		}
	}
	v, err := s.Storage(ctx)
	if err != nil || v.At == nil || len(v.Days) != 1 || v.PerDay != nil {
		t.Fatalf("%+v, %v", v, err)
	}
	kind := func(name string) model.StorageKind {
		t.Helper()
		for _, k := range v.Kinds {
			if k.Kind == name {
				return k
			}
		}
		t.Fatalf("no %s in %+v", name, v.Kinds)
		return model.StorageKind{}
	}
	if a := kind("audit"); s.kind != MySQL && s.kind != MariaDB && (a.Bytes < 100_000 || a.Rows < 250 || a.Rows > 350) || a.Setting != "retention.audit_days" {
		t.Errorf("%+v", a)
	}
	if r := kind("record"); r.Bytes <= 0 || r.Setting != "" {
		t.Errorf("%+v", r)
	}
	// Five days before it was smaller, and longer ago than a week is not looked at.
	day, err := s.Today(ctx)
	if err != nil {
		t.Fatal(err)
	}
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO storage_days (day, kind, bytes, row_count) VALUES (?, 'audit', ?, 1), (?, 'audit', 1, 1)", dayAfter(day, -5), kind("audit").Bytes-5000, dayAfter(day, -30))
		return err
	})
	if v, err = s.Storage(ctx); err != nil || len(v.Days) != 3 {
		t.Fatalf("%+v, %v", v, err)
	}
	if a := kind("audit"); a.PerDay == nil || *a.PerDay != 1000 {
		t.Errorf("%+v", a)
	}
	if v.PerDay == nil || *v.PerDay < 1000 {
		t.Errorf("%v", v.PerDay)
	}
}

// A new file gives back by itself what is free in it, once that is much. One from before that could do so
// is written anew once, and can from then on.
func TestGiveBack(t *testing.T) {
	s := open(t)
	if s.kind != SQLite {
		if err := s.Compact(context.Background()); err != ErrNoFile {
			t.Error(err)
		}
		return
	}
	ctx := context.Background()
	size := func() int64 {
		t.Helper()
		if err := s.Settle(ctx); err != nil {
			t.Fatal(err)
		}
		i, err := os.Stat(s.path)
		if err != nil {
			t.Fatal(err)
		}
		return i.Size()
	}
	fill := func() {
		t.Helper()
		for i := range 100 {
			write(t, s, func(tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, "INSERT INTO audit (at, action, entity, actor, summary) VALUES (?, 'update', 'room', 'ops', ?)", i, strings.Repeat("x", 1<<20))
				return err
			})
		}
	}
	fill()
	full := size()
	if n, err := s.GiveBack(ctx); n != 0 || err != nil {
		t.Errorf("with nothing free it gave back %d, %v", n, err)
	}
	if _, err := s.Prune(ctx, Ends{Audit: 1000}); err != nil {
		t.Fatal(err)
	}
	v, err := s.Storage(ctx)
	if err != nil || v.Unused < 90<<20 || !v.CanCompact {
		t.Fatalf("%+v, %v", v, err)
	}
	if n, err := s.GiveBack(ctx); err != nil || n < 80<<20 || size() > full/8 {
		t.Errorf("%d given back, %v; the file has %d of %d", n, err, size(), full)
	}
	if err := s.Whole(ctx); err != nil {
		t.Error(err)
	}

	// All of a full one is written beside the database, and not where the system has its short-lived files.
	fill()
	if err := s.Compact(ctx); err != nil || size() < full*9/10 {
		t.Fatalf("%v; the file has %d of %d", err, size(), full)
	}
	if _, err := s.Prune(ctx, Ends{Audit: 1000}); err != nil {
		t.Fatal(err)
	}

	// As a file from before was made.
	for _, q := range []string{"PRAGMA auto_vacuum = 0", "VACUUM"} {
		if _, err := s.w.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	fill()
	if _, err := s.Prune(ctx, Ends{Audit: 1000}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.GiveBack(ctx); n != 0 || err != nil {
		t.Errorf("%d, %v", n, err)
	}
	// Pages are read while it is written anew.
	stop, seen := make(chan struct{}), make(chan error, 1)
	go func() {
		for {
			if _, err := s.Storage(ctx); err != nil {
				seen <- err
				return
			}
			select {
			case <-stop:
				seen <- nil
				return
			case <-time.After(time.Millisecond):
			}
		}
	}()
	if err := s.Compact(ctx); err != nil {
		t.Fatal(err)
	}
	close(stop)
	if err := <-seen; err != nil {
		t.Errorf("reading meanwhile: %v", err)
	}
	if size() > full/8 {
		t.Errorf("the file has %d of %d", size(), full)
	}
	var mode int
	if err := s.w.QueryRow("SELECT auto_vacuum FROM pragma_auto_vacuum").Scan(&mode); err != nil || mode != 2 {
		t.Errorf("auto_vacuum is %d, %v", mode, err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(s.path), "etilqs*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

// A backup without the readings has everything else, and can be put back.
func TestBackupWithoutReadings(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id, run := watched(t, s, "node-1")
	run("ssh", "status", "ok", "", map[string]any{"load.avg_1m": 1.5})
	if err := s.AddSerial(ctx, id, 1, []byte("login: ")); err != nil {
		t.Fatal(err)
	}
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO place_hours (kind, place_id, hour, watts) VALUES ('all', 0, 1, 5)")
		return err
	})
	dest := filepath.Join(t.TempDir(), "light.db")
	if err := s.Backup(ctx, dest, Readings...); err != nil {
		t.Fatal(err)
	}
	b, err := Open(ctx, dest)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	count := func(s *Store, table string) (n int) {
		t.Helper()
		if err := s.Read().QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, table := range []string{"devices", "runs", "facts", "device_now"} {
		if a, b := count(s, table), count(b, table); a != b || a == 0 {
			t.Errorf("%s: %d of %d", table, b, a)
		}
	}
	for _, table := range Readings {
		if count(s, table) == 0 || count(b, table) != 0 {
			t.Errorf("%s: %d of %d", table, count(b, table), count(s, table))
		}
	}
	if err := b.Whole(ctx); err != nil {
		t.Error(err)
	}
}

// Months of readings that go at once, as after the time was made shorter, go a little at a time.
func TestPruneSamplesInPieces(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id, _ := watched(t, s, "node-1")
	const days, each = 90, 288
	now := int64(model.Now())
	write(t, s, func(tx *sql.Tx) error {
		for d := range days {
			args := make([]any, 0, each*4)
			for i := range each {
				args = append(args, id, "ssh", now-int64(d)*86_400_000-int64(i)*300_000, []byte("x"))
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO samples (device_id, source, at, data) VALUES (?, ?, ?, ?)"+strings.Repeat(", (?, ?, ?, ?)", each-1), args...); err != nil {
				return err
			}
		}
		for h := range 200 * 24 {
			if _, err := tx.ExecContext(ctx, "INSERT INTO sample_hours (device_id, source, hour, data) VALUES (?, 'ssh', ?, ?)", id, now/3_600_000-int64(h), []byte("x")); err != nil {
				return err
			}
		}
		return nil
	})
	if err := s.PruneSamples(ctx, model.Millis(now-7*86_400_000), model.Millis(now-30*86_400_000), model.Millis(now-30*86_400_000)); err != nil {
		t.Fatal(err)
	}
	var left, hours int
	if err := s.Read().QueryRowContext(ctx, "SELECT (SELECT count(*) FROM samples), (SELECT count(*) FROM sample_hours)").Scan(&left, &hours); err != nil {
		t.Fatal(err)
	}
	if left != 7*each+1 || hours < 30*24 || hours > 30*24+1 {
		t.Errorf("%d readings and %d hours are left", left, hours)
	}
}
