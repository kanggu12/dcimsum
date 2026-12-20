package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/backup"
	"github.com/kanggu12/dcimsum/internal/store"
)

// lockFile is the file in the data folder that a running server holds a lock on, so that a second
// server, or a command that must not run beside one, can tell. The lock is the operating
// system's, on an open file: it ends with the process however that ends, and a crash leaves
// nothing to clear.
const lockFile = "dcimsum.lock"

// ErrServerRunning is for a command that must not run while a server uses the data folder.
var ErrServerRunning = errors.New("a dcimsum server is using this data folder or its database; stop it first")

// errLocked is what tryLock returns when another holder keeps the lock from being taken.
var errLocked = errors.New("the lock is held")

// holdWait is how long a starting server waits for whoever has the data folder: a command makes
// one write and ends, and a server that this one takes the place of (a container made anew, a
// service restarted) may still be stopping. Tests make it shorter.
var holdWait = 30 * time.Second

// holdDataFolder takes the data folder for a server, alone, for as long as it runs; the function
// it returns lets go. It waits a while when another has it, and says so; being told to stop ends
// the wait.
func holdDataFolder(ctx context.Context, dir string, log *slog.Logger) (func(), error) {
	f, err := openLock(dir)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(holdWait)
	for said := false; ; {
		err := tryLock(f)
		if err == nil {
			return func() { f.Close() }, nil
		}
		if !errors.Is(err, errLocked) || time.Now().After(deadline) {
			f.Close()
			if errors.Is(err, errLocked) {
				return nil, fmt.Errorf("another dcimsum is using the data folder %s; stop it first, or give this one a folder of its own with --data", dir)
			}
			return nil, fmt.Errorf("locking %s: %w", filepath.Join(dir, lockFile), err)
		}
		if !said {
			log.Info("waiting for another dcimsum to let go of the data folder", "data", dir)
			said = true
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// LockDataFolder takes the data folder alone, for a command that must not run while a server
// uses it: ErrServerRunning when one does. The function it returns lets go.
func LockDataFolder(dir string) (func(), error) {
	f, err := openLock(dir)
	if err != nil {
		return nil, err
	}
	if err := tryLock(f); err != nil {
		f.Close()
		if errors.Is(err, errLocked) {
			return nil, ErrServerRunning
		}
		return nil, fmt.Errorf("locking %s: %w", filepath.Join(dir, lockFile), err)
	}
	return func() { f.Close() }, nil
}

// noteDatabase writes into the lock file where the server of a data folder keeps its data, when that
// is not in the folder. The file of an installation that moved to a database server may still lie
// there, and a command that was not told the address would take it for the one in use.
func noteDatabase(dir, where string) error {
	note := ""
	if store.KindOf(where) != store.SQLite {
		note = store.Shown(where) + "\n"
	}
	return os.WriteFile(filepath.Join(dir, lockFile), []byte(note), 0o600)
}

// CheckDatabase says whether a command may take where, as Database gave it, for the database of the
// server of a data folder.
func CheckDatabase(dir, where string) error {
	b, _ := os.ReadFile(filepath.Join(dir, lockFile))
	if is := strings.TrimSpace(string(b)); is != "" && store.KindOf(where) == store.SQLite {
		return fmt.Errorf("the server of %s keeps its data in %s: give that address with --database-url-file or DCIMSUM_DATABASE_URL. For what is in the file it had before, start the server without the address first", dir, is)
	}
	return nil
}

// openLock opens the lock file, made when it is not there.
func openLock(dir string) (*os.File, error) {
	path := filepath.Join(dir, lockFile)
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err == nil {
		// Made by a command run as root, it would keep a server that runs as another user out.
		backup.LikeOwner(path, dir)
	}
	// The first thing written in the folder, so the first to say that it cannot be.
	if errors.Is(err, fs.ErrPermission) {
		who := "this user"
		if uid := os.Getuid(); uid >= 0 {
			who = fmt.Sprintf("the user it runs as (%d)", uid)
		}
		return nil, fmt.Errorf("dcimsum cannot write in its data folder %s: give the folder to %s, or name another with --data", dir, who)
	}
	return f, err
}
