package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

// DiskFull and Locked know SQLite's own errors: a database that has no room left, as a full
// disk gives it, and one that another connection holds for writing.
func TestDiskFullAndLocked(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "x.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(0)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(2)
	if _, err := db.ExecContext(ctx, "CREATE TABLE t (b BLOB)"); err != nil {
		t.Fatal(err)
	}

	// A page count limit stands for the disk: past it, SQLite says the database is full.
	full := func() error {
		conn, err := db.Conn(ctx)
		if err != nil {
			return err
		}
		defer conn.Close()
		if _, err := conn.ExecContext(ctx, "PRAGMA max_page_count = 8"); err != nil {
			return err
		}
		for range 100 {
			if _, err := conn.ExecContext(ctx, "INSERT INTO t VALUES (zeroblob(4096))"); err != nil {
				return err
			}
		}
		return nil
	}()
	if full == nil || !DiskFull(full) || Locked(full) {
		t.Fatalf("a full database: %v", full)
	}

	// Another connection holds the write lock; a write that does not wait is refused.
	holder, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	if _, err := holder.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	other, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(0)")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	_, locked := other.ExecContext(ctx, "INSERT INTO t VALUES (1)")
	if locked == nil || !Locked(locked) || DiskFull(locked) {
		t.Fatalf("a held database: %v", locked)
	}
	holder.ExecContext(ctx, "ROLLBACK")

	if DiskFull(errors.New("database or disk is full")) || Locked(nil) {
		t.Fatal("an error that is not SQLite's was taken for it")
	}
}
