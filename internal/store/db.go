// Package store keeps dcimsum's data in one SQLite file, or in a database on a PostgreSQL, MySQL or
// MariaDB server.
//
// There is one connection that writes and a pool that reads. SQLite lets one writer in at a time
// anyway; with one writing connection a write waits its turn in Go instead of failing with "the
// database is locked", and reads go on beside it (WAL). Every write is a transaction that starts
// with BEGIN IMMEDIATE, so two of them can never both read a version and then both write. On a
// server each begins by taking the same row, which comes to the same (see Write).
//
// The SQL is written once, as SQLite reads it; the package dialect puts it into the other
// databases' on its way to them (server.go).
package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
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
	"github.com/kanggu12/dcimsum/internal/store/dialect"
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
	// path is the file of an SQLite database.
	path string
	w    *sql.DB
	r    *sql.DB
	// kind is which database it is; of one on a server, d is its SQL, shown its address without
	// the password, and version what the server says it is.
	kind    Kind
	d       *dialect.Dialect
	shown   string
	version string
	// id is this program's among those on the database of a server, made anew at each start (see
	// Member), and schema the number of the last migration it knows.
	id     string
	schema int
	// side is for what must not wait for a write or behind reads: that this server is there, and what
	// the others are told.
	side *sql.DB
	// session is how the database knows the connection that writes.
	session atomic.Pointer[string]
	// each connects to one of the database's servers.
	each []driver.Connector
	// age counts how often another of the database's servers became the one that takes writes, and
	// galera is whether each of them does.
	age    atomic.Int64
	galera bool
	// outdated is closed when a newer dcimsum has brought the database up to its schema.
	outdated     chan struct{}
	outdatedOnce sync.Once
	// away are the servers with an issue of their disk that say nothing of it now, by name, and since when.
	away sync.Map
	// compacting is while the file is written anew (Compact).
	compacting atomic.Bool
	// scoping holds what is read to what a person sees (scope.go).
	scoping *scoping
	// writing is how many writes of this server hold the writer now: while one does, the
	// database is taking writes.
	writing atomic.Int32
	// written counts the writes to an SQLite file, which only this server makes (see LastWrite).
	written atomic.Int64
	// series are the ids of the graphs' series (metrics.Series), and newSeries says that a write
	// since the last look may have added some.
	series    sync.Map
	newSeries atomic.Bool
	// held gives the devices of which nothing is told for a while (HoldAlerts).
	held atomic.Pointer[func() []int64]
	// onLeft and left are for what goes with a device that is deleted (leaving.go).
	onLeft func(ctx context.Context, tx *sql.Tx, list []Left) error
	leftMu sync.Mutex
	left   map[*sql.Tx][]Left
}

// WALLimit is the size the WAL file goes back to once a checkpoint has copied it all.
const WALLimit = 16 << 20

// dsn is the address of the database file with the settings every connection needs. fresh is for one that may
// make the file.
func dsn(path string, readOnly, fresh bool) string {
	q := url.Values{}
	// A connection that finds the file locked (a backup reading it) waits instead of failing.
	// First, as the pragmas run in order: setting the journal below takes a lock, and two
	// processes opening a new database at once failed there at once.
	q.Add("_pragma", "busy_timeout(10000)")
	// Foreign keys are off in SQLite unless each connection turns them on.
	q.Add("_pragma", "foreign_keys(1)")
	if fresh {
		// Before anything is in a new file, or it has no effect until a VACUUM: what a clean-up frees can
		// then be given back to the disk a piece at a time (GiveBack). It writes to a file with no table.
		q.Add("_pragma", "auto_vacuum(2)")
	}
	// WAL lets reads go on while a write is in progress.
	q.Add("_pragma", "journal_mode(WAL)")
	// FULL has a commit on the disk before anybody is told that it was saved. NORMAL in WAL mode would leave the last
	// half a minute to the operating system: when the server's own power was cut, what people had saved in it was
	// gone. A write that may be lost says so (MayBeLost).
	q.Add("_pragma", "synchronous(FULL)")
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
	if sqliteVFS != "" {
		// Kept elsewhere than in a file, as in a browser.
		q.Set("vfs", sqliteVFS)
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

// Open opens a database and brings its schema up to date. where is the path of an SQLite file, which
// is made if it is not there, or the address of a database on a server (see KindOf).
func Open(ctx context.Context, where string) (*Store, error) {
	if KindOf(where) != SQLite {
		return openServer(ctx, where, true)
	}
	return openDB(ctx, where, true)
}

// OpenAsIs opens a database as it is, without bringing its schema up to date: for a command that
// copies or checks it, which must leave a database of another version as it was. A file must be
// there.
func OpenAsIs(ctx context.Context, where string) (*Store, error) {
	if KindOf(where) != SQLite {
		return openServer(ctx, where, false)
	}
	if _, err := os.Stat(where); err != nil {
		return nil, err
	}
	return openDB(ctx, where, false)
}

// Migrate brings the schema of a server's database that was opened as it is up to date, and makes the
// tables of a new one.
func (s *Store) Migrate(ctx context.Context) error {
	if err := s.migrate(ctx); err != nil {
		return fmt.Errorf("bringing the database up to date: %w", err)
	}
	if err := s.learnColumns(ctx); err != nil {
		return err
	}
	if err := s.noteOldThings(ctx); err != nil {
		return err
	}
	return s.keepSeries(ctx)
}

func openDB(ctx context.Context, path string, migrate bool) (*Store, error) {
	if err := makeFile(path); err != nil {
		return nil, err
	}
	rules := &scoping{here: "main.", hint: "NOT MATERIALIZED "}
	w, err := openFile(dsn(path, false, migrate), rules, true)
	if err != nil {
		return nil, err
	}
	// One writer: see the package comment.
	w.SetMaxOpenConns(1)
	// Keep it open: a new connection would have to set every pragma again.
	w.SetMaxIdleConns(1)
	w.SetConnMaxLifetime(0)
	s := &Store{path: path, kind: SQLite, shown: path, w: w, scoping: rules}
	if migrate {
		if err := s.migrate(ctx); err != nil {
			w.Close()
			return nil, fmt.Errorf("bringing the database up to date: %w", err)
		}
	}
	// The read pool is opened after the schema exists: a read connection cannot make it.
	r, err := openFile(dsn(path, true, false), rules, false)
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
		if err := s.learnColumns(ctx); err != nil {
			s.Close()
			return nil, err
		}
		if err := s.noteOldThings(ctx); err != nil {
			s.Close()
			return nil, err
		}
	}
	return s, nil
}

// Close closes both pools.
func (s *Store) Close() error {
	var side error
	if s.side != nil {
		side = s.side.Close()
	}
	return errors.Join(s.r.Close(), s.w.Close(), side)
}

// Kind is which database it is, and Shown where, without a password.
func (s *Store) Kind() Kind { return s.kind }

// Shown is where the database is: the path of its file, or the address of its server without who
// signs in to it.
func (s *Store) Shown() string { return s.shown }

// ServerVersion is the version of the database's server, and empty for a file.
func (s *Store) ServerVersion() string { return s.version }

type mayBeLost struct{}

// MayBeLost marks the writes of what is read again anyway: how a device is, every few minutes, of thousands of them.
// They do not wait for the disk, and a power cut can take back those of the last half a minute. That is of a file
// only; a database on a server is asked for what it is set to.
func MayBeLost(ctx context.Context) context.Context { return context.WithValue(ctx, mayBeLost{}, true) }

// beginFile starts a write in the file, and gives what is to be done when it has ended.
func (s *Store) beginFile(ctx context.Context) (*sql.Tx, func(), error) {
	if ctx.Value(mayBeLost{}) == nil {
		tx, err := s.w.BeginTx(ctx, nil)
		return tx, func() {}, err
	}
	// The setting is the connection's, and takes no change within a transaction. There is one connection that
	// writes, and it is as it was before anyone else has it.
	c, err := s.w.Conn(ctx)
	if err != nil {
		return nil, nil, err
	}
	end := func() {
		if _, err := c.ExecContext(context.WithoutCancel(ctx), "PRAGMA synchronous = FULL"); err != nil {
			// Not to be used again as it is: the next write opens another.
			_ = c.Raw(func(any) error { return driver.ErrBadConn })
		}
		c.Close()
	}
	if _, err := c.ExecContext(ctx, "PRAGMA synchronous = NORMAL"); err != nil {
		end()
		return nil, nil, err
	}
	tx, err := c.BeginTx(ctx, nil)
	if err != nil {
		end()
		return nil, nil, err
	}
	return tx, end, nil
}

// Write runs fn in one transaction. It commits when fn returns nil and rolls back otherwise.
//
// Writes go one after the other, whichever program of dcimsum makes them, and each reads what the
// one before it left: code checks something and then writes on the strength of it. SQLite's BEGIN
// IMMEDIATE sees to that. On a server the first thing is to change one row that is there for this
// alone, at the isolation at which what is read afterwards is what is there by then (see turn).
//
// A write of somebody who may not change everything has to have looked at whether they may change this
// (MayChange), or it is refused.
func (s *Store) Write(ctx context.Context, fn func(tx *sql.Tx) error) error {
	if err := s.write(ctx, lookedAt(ctx, fn)); err != nil {
		return err
	}
	if s.newSeries.Swap(false) {
		// Not a failure of the write: they are looked up one by one until this works.
		_ = s.keepSeries(ctx)
	}
	return nil
}

func (s *Store) write(ctx context.Context, fn func(tx *sql.Tx) error) error {
	var tx *sql.Tx
	var err error
	if s.d == nil {
		var end func()
		if tx, end, err = s.beginFile(ctx); err == nil {
			// After the Rollback below, which is deferred later.
			defer end()
		}
	} else {
		tx, err = s.turn(ctx)
	}
	if err != nil {
		return err
	}
	// The write holds the writer from here to its end, the deferred Rollback included.
	s.writing.Add(1)
	defer s.writing.Add(-1)
	// Rollback after Commit does nothing; after an error or a panic it undoes the work.
	defer tx.Rollback()
	defer s.forgetLeft(tx)
	if err := fn(tx); err != nil {
		return err
	}
	// Whoever deleted something, what is told of it is for everybody.
	if err := s.tellLeft(Everything(ctx), tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.written.Add(1)
	return nil
}

// LastWrite is a word that is another one after every write, whichever server on the same database made it. What is read
// after it was asked for is what anybody would read for as long as the word is the same.
func (s *Store) LastWrite(ctx context.Context) (string, error) {
	if s.d == nil {
		return strconv.FormatInt(s.written.Load(), 10), nil
	}
	// The row that each write begins with (turn.go). It is seen changed with everything else of the write, once that is
	// committed.
	var n string
	err := s.r.QueryRowContext(Everything(ctx), "SELECT value FROM meta WHERE key = ?", writesRow(s.schema)).Scan(&n)
	return n, err
}

// Try runs a part of a write that may be refused without the whole write being so, as a row of many
// whose name is taken. PostgreSQL takes nothing more in a transaction after a refused statement,
// unless it has a point to go back to; the others undo that statement alone.
func (s *Store) Try(ctx context.Context, tx *sql.Tx, part func() error) error {
	if s.kind != Postgres {
		return part()
	}
	if _, err := tx.ExecContext(ctx, "SAVEPOINT part"); err != nil {
		return err
	}
	refused := part()
	if refused != nil {
		if _, err := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT part"); err != nil {
			// The connection is gone, and what was refused may have been so for that.
			return errors.Join(refused, err)
		}
	}
	if _, err := tx.ExecContext(ctx, "RELEASE SAVEPOINT part"); err != nil {
		return errors.Join(refused, err)
	}
	return refused
}

// AllOrNone runs a part of a write that is kept as a whole or taken back as a whole, in every database.
func (s *Store) AllOrNone(ctx context.Context, tx *sql.Tx, part func() (keep bool, err error)) error {
	return allOrNone(ctx, tx, "whole", part)
}

// allOrNone is AllOrNone with a name for the point to go back to. One inside another needs a name of
// its own: MySQL forgets the outer of two with the same.
func allOrNone(ctx context.Context, tx *sql.Tx, name string, part func() (keep bool, err error)) error {
	if _, err := tx.ExecContext(ctx, "SAVEPOINT "+name); err != nil {
		return err
	}
	keep, err := part()
	if err != nil {
		// The caller takes the whole write back.
		return err
	}
	if !keep {
		if _, err := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+name); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, "RELEASE SAVEPOINT "+name)
	return err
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
	if s.d != nil {
		// How much room a server has is the server's to say, with this write. It takes no turn: while
		// one server of dcimsum stores a large import the others go on answering, and a load balancer
		// that took them out would have none left if that one failed.
		_, err := s.side.ExecContext(ctx, setMeta, "health_probe", strconv.FormatInt(int64(model.Now()), 10))
		if conflict(err) {
			// Another node of the cluster took the same write a moment before.
			return nil
		}
		return err
	}
	if free, err := s.freeBytes(); err == nil && free < LowSpace {
		return fmt.Errorf("%w: %d bytes free", ErrLowSpace, free)
	}
	// A write of this server holds the writer, so the database took it. A test write would wait
	// behind it, and a long import or clean-up would show as a database that takes no writes.
	if s.writing.Load() > 0 {
		return nil
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		return s.SetMeta(ctx, tx, "health_probe", strconv.FormatInt(int64(model.Now()), 10))
	})
}

// Backup writes a consistent copy of the database to dest, while the server goes on working: a
// copy of the file itself, taken while it is written, can be torn. VACUUM INTO reads in one
// transaction, which in WAL mode does not hold writers back. It runs on a connection of its own
// so that the one writer is not held for the time of the copy. The database of a server is copied
// row by row into a file of the same kind (copy.go). A dest that is there already is left alone,
// with an error that is fs.ErrExist. The rows of the tables named in without stay behind (see Readings).
func (s *Store) Backup(ctx context.Context, dest string, without ...string) error {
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
	if s.d != nil || len(without) > 0 {
		if err = s.fileOf(ctx, dest, without); DiskFull(err) {
			// Of this machine's, where the copy goes, and not of the database's.
			err = fmt.Errorf("%w: the copy does not fit", ErrLowSpace)
		}
	} else if err = s.roomFor(dest); err == nil {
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
	ms, err := loadMigrations(s.folder())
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
	if s.d != nil {
		return nil
	}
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
	db, err := sql.Open("sqlite", dsn(s.path, false, false))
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
