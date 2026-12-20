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
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/kanggu12/dcimsum/internal/model"

	_ "modernc.org/sqlite" // registers the "sqlite" driver: SQLite in Go, no C compiler needed
)

// querier is what both the read pool and a write transaction can do, so that a function that
// reads can be called from inside a write and sees what the write has done so far.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	PrepareContext(ctx context.Context, query string) (*sql.Stmt, error)
}

// Querier is a transaction or the read pool, for callers outside this package that read either
// way: inside a write, reads must go through its transaction to see its own changes.
type Querier = querier

// Store is the database.
type Store struct {
	path string
	w    *sql.DB
	r    *sql.DB
	// writing is how many writes of this server hold the writer now: while one does, the
	// database is taking writes.
	writing atomic.Int32
	// series are the ids of the graphs' series (metrics.Series), and newSeries says that a write
	// since the last look may have added some.
	series    sync.Map
	newSeries atomic.Bool
}

// WALLimit is the size the WAL file goes back to once a checkpoint has copied it all.
const WALLimit = 16 << 20

// dsn is the address of the database file with the settings every connection needs.
func dsn(path string, readOnly bool) string {
	q := url.Values{}
	// A connection that finds the file locked (a backup reading it) waits instead of failing.
	// First, as the pragmas run in order: setting the journal below takes a lock, and two
	// processes opening a new database at once failed there at once.
	q.Add("_pragma", "busy_timeout(10000)")
	// Foreign keys are off in SQLite unless each connection turns them on.
	q.Add("_pragma", "foreign_keys(1)")
	// WAL lets reads go on while a write is in progress.
	q.Add("_pragma", "journal_mode(WAL)")
	// NORMAL in WAL mode loses at most the last commits on a power cut, never the file.
	q.Add("_pragma", "synchronous(NORMAL)")
	// The WAL file grows to hold the largest write since it last started over, and without a
	// limit it kept that size: 80 MB after the daily clean-up of a large site, 100 MB after an
	// import. With one it goes back to this size each time it starts over, after a checkpoint.
	// Ordinary writes stay under the 4 MB at which SQLite checkpoints, so 16 MB is not cut and
	// grown again by every round of collection.
	q.Add("_pragma", "journal_size_limit("+strconv.Itoa(WALLimit)+")")
	if readOnly {
		// The read pool cannot write by mistake.
		q.Add("_pragma", "query_only(1)")
	} else {
		// BEGIN IMMEDIATE: the write lock is taken when the transaction starts, not at its first
		// write, so a transaction that reads and then writes cannot lose the lock half way.
		q.Add("_txlock", "immediate")
	}
	return fileURI(path) + "?" + q.Encode()
}

// fileURI is a path as SQLite reads a file: URI. In one, % starts an escape, ? the parameters
// and # a part that is dropped, so a data folder named "dcim #2" opened a file named "dcim "
// without the settings above. Those three are escaped and the rest is left as it is: SQLite
// takes any other character in a path as itself, a drive letter included (file:C:/data).
func fileURI(path string) string {
	return "file:" + strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23").Replace(filepath.ToSlash(path))
}

// Open opens the database at path, makes it if it is not there, and brings its schema up to
// date.
func Open(ctx context.Context, path string) (*Store, error) {
	return openDB(ctx, path, true)
}

// OpenAsIs opens the database at path as it is, without bringing its schema up to date: for a
// command that copies or checks it, which must leave a database of another version as it was.
// The file must be there.
func OpenAsIs(ctx context.Context, path string) (*Store, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	return openDB(ctx, path, false)
}

func openDB(ctx context.Context, path string, migrate bool) (*Store, error) {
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
	if migrate {
		if err := s.migrate(ctx); err != nil {
			w.Close()
			return nil, fmt.Errorf("bringing the database up to date: %w", err)
		}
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
	if migrate {
		if err := s.keepSeries(ctx); err != nil {
			s.Close()
			return nil, err
		}
	}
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
	// The write holds the writer from here to its end, the deferred Rollback included.
	s.writing.Add(1)
	defer s.writing.Add(-1)
	// Rollback after Commit does nothing; after an error or a panic it undoes the work.
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if s.newSeries.Swap(false) {
		// Not a failure of the write: they are looked up one by one until this works.
		_ = s.keepSeries(ctx)
	}
	return nil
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
	// A write of this server holds the writer, so the database took it. A test write would wait
	// behind it, and a long import or clean-up would show as a database that takes no writes.
	if s.writing.Load() > 0 {
		return nil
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
// so that the one writer is not held for the time of the copy. A dest that is there already is
// left alone, with an error that is fs.ErrExist.
func (s *Store) Backup(ctx context.Context, dest string) error {
	// The file is made first, empty, only by this call and only readable by its owner: the copy
	// holds credentials (sealed) and the inventory. SQLite writes into an empty file and keeps
	// its mode; made by SQLite, the file was readable by others until it was changed after.
	f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s exists; a backup does not overwrite a file: %w", dest, fs.ErrExist)
	}
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(dest)
		return err
	}
	// From here, a failure removes the file this call made, and only that one.
	err = s.roomFor(dest)
	if err == nil {
		err = s.vacuumInto(ctx, dest)
	}
	if err != nil {
		os.Remove(dest)
		return err
	}
	// The mode was set when the file was made, less the umask; this is for a umask that took
	// nothing away from others.
	return os.Chmod(dest, 0o600)
}

// roomFor tells whether a copy of the database fits beside what is there, leaving the room the
// server needs: a copy that filled the disk would stop the server it is made for.
func (s *Store) roomFor(dest string) error {
	info, err := os.Stat(s.path)
	if err != nil {
		return err
	}
	if free, err := freeAt(filepath.Dir(dest)); err == nil && free < uint64(info.Size())+LowSpace {
		return fmt.Errorf("%w: a copy takes up to %d MB and %d MB are free", ErrLowSpace, info.Size()>>20, free>>20)
	}
	return nil
}

// Whole tells whether the database's file is whole, read from end to end.
func (s *Store) Whole(ctx context.Context) error {
	var said string
	if err := s.r.QueryRowContext(ctx, "PRAGMA integrity_check(1)").Scan(&said); err != nil {
		return fmt.Errorf("the file is damaged: %w", err)
	}
	if said != "ok" {
		return fmt.Errorf("the file is damaged: %s", said)
	}
	return nil
}

// CheckBackup tells whether the database is a dcimsum one that this version can bring up to date,
// and how many devices it has.
func (s *Store) CheckBackup(ctx context.Context) (int64, error) {
	var n int64
	if err := s.r.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name IN ('devices', 'users', 'settings', 'meta')").Scan(&n); err != nil {
		return 0, err
	}
	have, err := s.SchemaVersion(ctx)
	if err != nil {
		return 0, err
	}
	if n != 4 || have == 0 {
		return 0, errors.New("this is not a dcimsum backup")
	}
	ms, err := loadMigrations()
	if err != nil {
		return 0, err
	}
	if last := ms[len(ms)-1].n; have > last {
		return 0, fmt.Errorf("it was made by a newer dcimsum (schema %d) than this one (schema %d)", have, last)
	}
	// dcimsum makes no trigger and no view. One in the file was put there by someone else, and
	// would run with every write of the server from then on.
	var foreign sql.NullString
	if err := s.r.QueryRowContext(ctx, "SELECT min(name) FROM sqlite_master WHERE type IN ('trigger', 'view')").Scan(&foreign); err != nil {
		return 0, err
	}
	if foreign.Valid {
		return 0, fmt.Errorf("it has a trigger or a view that dcimsum does not make (%q); someone changed the file", foreign.String)
	}
	return n, s.r.QueryRowContext(ctx, "SELECT count(*) FROM devices").Scan(&n)
}

// SignOutRestored ends every session in a database about to be put back, and writes the entry that
// says it was.
func (s *Store) SignOutRestored(ctx context.Context, e *model.AuditEntry) error {
	err := s.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions"); err != nil {
			return err
		}
		return s.AddAudit(ctx, tx, e)
	})
	if err != nil {
		return err
	}
	return s.Settle(ctx)
}

// Settle brings the changes SQLite keeps beside the database into its file.
func (s *Store) Settle(ctx context.Context) error {
	_, err := s.w.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	return err
}

// InstalledAt is when the first user was made, or nil before there is one.
func (s *Store) InstalledAt(ctx context.Context, q querier) (*model.Millis, error) {
	var at *model.Millis
	err := q.QueryRowContext(ctx, "SELECT min(created_at) FROM users").Scan(&at)
	return at, err
}

// vacuumInto writes the copy. The connection reads names as URIs, so dest goes as one: a name
// that started with "file:" or held a ? was read as a URI with parameters.
func (s *Store) vacuumInto(ctx context.Context, dest string) error {
	abs, err := filepath.Abs(dest)
	if err != nil {
		return err
	}
	db, err := sql.Open("sqlite", dsn(s.path, false))
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.ExecContext(ctx, "VACUUM INTO ?", fileURI(abs))
	return err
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
