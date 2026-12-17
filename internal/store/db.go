// Package store keeps dcimsum's data in one SQLite file.
//
// There is one connection that writes and a pool that reads. SQLite lets one writer in at a time
// anyway; with one writing connection a write waits its turn in Go instead of failing with "the
// database is locked", and reads go on beside it (WAL). Every write is a transaction that starts
// with BEGIN IMMEDIATE, so two of them can never both read a version and then both write.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"

	_ "modernc.org/sqlite" // registers the "sqlite" driver: SQLite in Go, no C compiler needed
)

// querier is what both the read pool and a write transaction can do, so that a function that
// reads can be called from inside a write and sees what the write has done so far.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Querier is a transaction or the read pool, for callers outside this package that read either
// way: inside a write, reads must go through its transaction to see its own changes.
type Querier = querier

// Store is the database.
type Store struct {
	path string
	w    *sql.DB
	r    *sql.DB
}

// dsn is the address of the database file with the settings every connection needs.
func dsn(path string, readOnly bool) string {
	q := url.Values{}
	// Foreign keys are off in SQLite unless each connection turns them on.
	q.Add("_pragma", "foreign_keys(1)")
	// WAL lets reads go on while a write is in progress.
	q.Add("_pragma", "journal_mode(WAL)")
	// NORMAL in WAL mode loses at most the last commits on a power cut, never the file.
	q.Add("_pragma", "synchronous(NORMAL)")
	// A connection that finds the file locked (a backup reading it) waits instead of failing.
	q.Add("_pragma", "busy_timeout(10000)")
	if readOnly {
		// The read pool cannot write by mistake.
		q.Add("_pragma", "query_only(1)")
	} else {
		// BEGIN IMMEDIATE: the write lock is taken when the transaction starts, not at its first
		// write, so a transaction that reads and then writes cannot lose the lock half way.
		q.Add("_txlock", "immediate")
	}
	return "file:" + filepath.ToSlash(path) + "?" + q.Encode()
}

// Open opens the database at path, makes it if it is not there, and brings its schema up to
// date.
func Open(ctx context.Context, path string) (*Store, error) {
	// The folder holds the database and the secret key; others on the machine should not read it.
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	// The database holds sealed credentials and the whole inventory: only its owner reads it.
	// SQLite gives its -wal and -shm files the mode of the database file, so making the file
	// first with 0600 covers all three.
	if f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600); err == nil {
		f.Close()
	}
	w, err := sql.Open("sqlite", dsn(path, false))
	if err != nil {
		return nil, err
	}
	// One writer: see the package comment.
	w.SetMaxOpenConns(1)
	// Keep it open: a new connection would have to set every pragma again.
	w.SetMaxIdleConns(1)
	w.SetConnMaxLifetime(0)
	s := &Store{path: path, w: w}
	if err := s.migrate(ctx); err != nil {
		w.Close()
		return nil, fmt.Errorf("bringing the database up to date: %w", err)
	}
	// The read pool is opened after the schema exists: a read connection cannot make it.
	r, err := sql.Open("sqlite", dsn(path, true))
	if err != nil {
		w.Close()
		return nil, err
	}
	// More readers than cores gains nothing; at least four so a slow page does not stall others.
	r.SetMaxOpenConns(max(4, runtime.NumCPU()))
	r.SetMaxIdleConns(max(4, runtime.NumCPU()))
	s.r = r
	return s, nil
}

// Close closes both pools.
func (s *Store) Close() error {
	return errors.Join(s.r.Close(), s.w.Close())
}

// Path is the database file.
func (s *Store) Path() string { return s.path }

// Write runs fn in one transaction. It commits when fn returns nil and rolls back otherwise.
func (s *Store) Write(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	// Rollback after Commit does nothing; after an error or a panic it undoes the work.
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Read is the pool for reads outside a write.
func (s *Store) Read() *sql.DB { return s.r }

// LowSpace is how little free space on the database's disk counts as full for the health
// check: SQLite needs room for its journal before a write lands, and below this a burst of
// writes or a collection run would fail part way.
const LowSpace = 32 << 20

// ErrLowSpace is Writable's answer when the disk has less than LowSpace free.
var ErrLowSpace = errors.New("the disk the database is on is almost full")

// Writable tells whether a write can go through now: the health check asks, so that a database
// that cannot be written (a full disk) shows as a fault, not as a server that answers "ok". The
// disk must have room, and a test write that changes nothing must go through: the write alone
// passes on a full disk as long as the journal has room it reuses.
func (s *Store) Writable(ctx context.Context) error {
	if free, err := s.freeBytes(); err == nil && free < LowSpace {
		return fmt.Errorf("%w: %d bytes free", ErrLowSpace, free)
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO meta (key, value) VALUES ('health_probe', strftime('%s','now'))
			ON CONFLICT (key) DO UPDATE SET value = excluded.value`)
		return err
	})
}

// Backup writes a consistent copy of the database to dest, while the server goes on working: a
// copy of the file itself, taken while it is written, can be torn. VACUUM INTO reads in one
// transaction, which in WAL mode does not hold writers back. It runs on a connection of its own
// so that the one writer is not held for the time of the copy.
func (s *Store) Backup(ctx context.Context, dest string) error {
	if _, err := os.Stat(dest); err == nil {
		return fmt.Errorf("%s exists; a backup does not overwrite a file", dest)
	}
	db, err := sql.Open("sqlite", dsn(s.path, false))
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", dest); err != nil {
		os.Remove(dest)
		return err
	}
	// The copy holds credentials (sealed) and the inventory: as private as the database.
	return os.Chmod(dest, 0o600)
}

// closeRows ends a read of rows and says what stopped it: the error that ended the loop early,
// or else Close's. Close alone does not report a read that broke off halfway, and a half list
// taken for the whole one is written back as if the rest were gone.
func closeRows(rows *sql.Rows) error {
	err := rows.Err()
	if cerr := rows.Close(); err == nil {
		err = cerr
	}
	return err
}
