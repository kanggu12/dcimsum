package store

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// odd are names with characters that mean something in a URI, or that are not ASCII. Windows
// takes no ? or : in a name.
func odd() []string {
	names := []string{"dcim #2", "100%41", "sp ace", "데이터", "it's"}
	if runtime.GOOS != "windows" {
		names = append(names, "what?now", "a?mode=memory", "file:x")
	}
	return names
}

// The database opens with its settings in a data folder of any name, and is the file in it:
// "dcim #2" opened a file named "dcim " in the folder above, with foreign keys off.
func TestDataFolderOfAnyName(t *testing.T) {
	ctx := context.Background()
	for _, name := range odd() {
		dir := filepath.Join(t.TempDir(), name)
		path := filepath.Join(dir, "dcimsum.db")
		s, err := Open(ctx, path)
		if err != nil {
			t.Fatalf("%q: %v", name, err)
		}
		var fk int
		var journal, file string
		if err := s.w.QueryRow("PRAGMA foreign_keys").Scan(&fk); err != nil {
			t.Fatal(err)
		}
		if err := s.w.QueryRow("PRAGMA journal_mode").Scan(&journal); err != nil {
			t.Fatal(err)
		}
		if err := s.w.QueryRow("SELECT file FROM pragma_database_list WHERE name = 'main'").Scan(&file); err != nil {
			t.Fatal(err)
		}
		if fk != 1 || journal != "wal" || !sameFile(t, file, path) {
			t.Fatalf("%q: foreign_keys=%d journal=%s file %q", name, fk, journal, file)
		}
		// The read pool is the same file, and the schema is in it.
		if n, err := s.SchemaVersion(ctx); err != nil || n < 1 {
			t.Fatalf("%q: schema %d, %v", name, n, err)
		}
		// Nothing else was made beside the folder.
		entries, _ := os.ReadDir(filepath.Dir(dir))
		if len(entries) != 1 {
			t.Fatalf("%q: %d entries beside the folder", name, len(entries))
		}
		// A backup into the folder, under a name of the same kind, is a copy of the database.
		fixture(t, s)
		dest := filepath.Join(dir, name+".db")
		if err := s.Backup(ctx, dest); err != nil {
			t.Fatalf("%q: backup: %v", name, err)
		}
		s.Close()
		c, err := OpenAsIs(ctx, dest)
		if err != nil {
			t.Fatalf("%q: the copy: %v", name, err)
		}
		sites, err := c.ListSites(ctx, c.Read())
		c.Close()
		if err != nil || len(sites) != 1 {
			t.Fatalf("%q: the copy has %v, %v", name, sites, err)
		}
	}
}

// sameFile tells whether SQLite's name for a file is path.
func sameFile(t *testing.T, sqlite, path string) bool {
	a, err := os.Stat(sqlite)
	if err != nil {
		return false
	}
	b, err := os.Stat(path)
	return err == nil && os.SameFile(a, b)
}

// A backup is only readable by its owner from the start, does not touch a file that is there,
// and removes what it made when it fails.
func TestBackupFile(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	fixture(t, s)
	dir := t.TempDir()
	dest := filepath.Join(dir, "copy.db")
	if err := s.Backup(ctx, dest); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(dest); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Fatalf("%v, %v", fi.Mode(), err)
	}
	// A file that is there stays as it was.
	other := filepath.Join(dir, "other.db")
	if err := os.WriteFile(other, []byte("someone else's"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Backup(ctx, other); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("%v", err)
	}
	if b, err := os.ReadFile(other); err != nil || string(b) != "someone else's" {
		t.Fatalf("%q, %v", b, err)
	}
	// A backup that fails leaves no file of its own.
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	failed := filepath.Join(dir, "failed.db")
	if err := s.Backup(stopped, failed); err == nil {
		t.Fatal("a stopped backup went through")
	}
	if _, err := os.Stat(failed); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the failed backup left %v", err)
	}
}

// Servers opening one database at once all find each migration run once: the version was read
// before the write lock was taken, and a second one ran the first migration again.
func TestOpenAtOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dcimsum.db")
	// A database file with no schema yet, as a server that stopped before its first migration
	// leaves it. (Turning a new file to WAL takes a lock of its own, that two connections can
	// each hold half of; that is not what this is about.)
	db, err := sql.Open("sqlite", dsn(path, false))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Ping(); err != nil {
		t.Fatal(err)
	}
	db.Close()
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := Open(context.Background(), path)
			if err == nil {
				err = s.Close()
			}
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// A migration that rebuilds a table keeps what refers to its rows, and one that leaves a
// reference to a row that is not there is not applied.
func TestMigrationsKeepReferences(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	site, room, _ := fixture(t, s)
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	last := ms[len(ms)-1].n
	// The way SQLite changes a table: a new one, the rows copied, the old one dropped.
	rebuild := migration{n: last + 1, name: "rebuild", sql: `
		CREATE TABLE sites_new (
		  id          INTEGER PRIMARY KEY AUTOINCREMENT,
		  name        TEXT    NOT NULL COLLATE NOCASE UNIQUE,
		  description TEXT    NOT NULL DEFAULT '',
		  version     INTEGER NOT NULL DEFAULT 1,
		  created_at  INTEGER NOT NULL,
		  updated_at  INTEGER NOT NULL
		) STRICT;
		INSERT INTO sites_new SELECT * FROM sites;
		DROP TABLE sites;
		ALTER TABLE sites_new RENAME TO sites;`}
	if err := s.migrateWith(ctx, append(ms, rebuild)); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.Read().QueryRow("SELECT count(*) FROM rooms WHERE id = ? AND site_id = ?", room, site).Scan(&n); err != nil || n != 1 {
		t.Fatalf("the room after the rebuild: %d, %v", n, err)
	}
	// A reference left without its row.
	broken := migration{n: last + 2, name: "broken", sql: `DELETE FROM sites`}
	err = s.migrateWith(ctx, append(ms, rebuild, broken))
	if err == nil || !strings.Contains(err.Error(), "rooms") {
		t.Fatalf("%v", err)
	}
	if v, _ := s.SchemaVersion(ctx); v != last+1 {
		t.Fatalf("schema %d after a migration that was refused", v)
	}
	// The writing connection has foreign keys on again.
	var fk int
	if err := s.w.QueryRow("PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("foreign_keys=%d, %v", fk, err)
	}
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO rooms (site_id, name, width_mm, depth_mm, created_at, updated_at) VALUES (99999, 'x', 1000, 1000, 0, 0)")
		if err == nil || !strings.Contains(err.Error(), "FOREIGN KEY") {
			t.Fatalf("a room of no site: %v", err)
		}
		return nil
	})
}

// A database opened as it is keeps its schema, of whatever version, and says which it is.
func TestOpenAsIs(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	// No file, none made.
	missing := filepath.Join(dir, "missing.db")
	if _, err := OpenAsIs(ctx, missing); err == nil {
		t.Fatal("opened a database that is not there")
	}
	if _, err := os.Stat(missing); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("%v", err)
	}
	// An older schema: an empty file is schema 0.
	older := filepath.Join(dir, "older.db")
	if err := os.WriteFile(older, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := OpenAsIs(ctx, older)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CheckSchema(ctx); err == nil || !strings.Contains(err.Error(), "brings it up to date") {
		t.Fatalf("%v", err)
	}
	if v, _ := s.SchemaVersion(ctx); v != 0 {
		t.Fatalf("schema %d", v)
	}
	s.Close()
	// A newer schema opens as it is, copies, and says so.
	newer := filepath.Join(dir, "newer.db")
	s, err = Open(ctx, newer)
	if err != nil {
		t.Fatal(err)
	}
	write(t, s, func(tx *sql.Tx) error { _, err := tx.Exec("PRAGMA user_version = 999"); return err })
	s.Close()
	if _, err := Open(ctx, newer); err == nil {
		t.Fatal("a newer schema was opened to bring up to date")
	}
	s, err = OpenAsIs(ctx, newer)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.CheckSchema(ctx); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("%v", err)
	}
	if err := s.Backup(ctx, filepath.Join(dir, "newer-copy.db")); err != nil {
		t.Fatal(err)
	}
}
