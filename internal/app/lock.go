package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// lockFile is the file in the data folder that a running server holds a lock on, so that a
// command that must not run beside a server can tell that one does. The lock is the operating
// system's, on an open file: it ends with the process however that ends, and a crash leaves
// nothing to clear.
const lockFile = "dcimsum.lock"

// ErrServerRunning is for a command that must not run while a server uses the data folder.
var ErrServerRunning = errors.New("a dcimsum server is using this data folder; stop it first")

// errLocked is what tryLock returns when another holder keeps the lock from being taken.
var errLocked = errors.New("the lock is held")

// holdWait is how long a starting server waits for a command that has the data folder alone:
// such commands make one write and end.
const holdWait = 30 * time.Second

// holdDataFolder is a server's hold on its data folder for as long as it runs; the function it
// returns lets go. The hold is shared: servers do not keep each other out, only the commands
// that take the folder alone with LockDataFolder.
func holdDataFolder(dir string) (func(), error) {
	f, err := openLock(dir)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(holdWait)
	for {
		err := tryLock(f, false)
		if err == nil {
			return func() { f.Close() }, nil
		}
		if !errors.Is(err, errLocked) || time.Now().After(deadline) {
			f.Close()
			if errors.Is(err, errLocked) {
				return nil, errors.New("a dcimsum command is working on the data folder; start the server when it is done")
			}
			return nil, fmt.Errorf("locking %s: %w", filepath.Join(dir, lockFile), err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// LockDataFolder takes the data folder alone, for a command that must not run while a server
// uses it: ErrServerRunning when one does. The function it returns lets go.
func LockDataFolder(dir string) (func(), error) {
	f, err := openLock(dir)
	if err != nil {
		return nil, err
	}
	if err := tryLock(f, true); err != nil {
		f.Close()
		if errors.Is(err, errLocked) {
			return nil, ErrServerRunning
		}
		return nil, fmt.Errorf("locking %s: %w", filepath.Join(dir, lockFile), err)
	}
	return func() { f.Close() }, nil
}

// openLock opens the lock file, made when it is not there. It stays empty: the lock is all.
func openLock(dir string) (*os.File, error) {
	return os.OpenFile(filepath.Join(dir, lockFile), os.O_RDWR|os.O_CREATE, 0o600)
}
