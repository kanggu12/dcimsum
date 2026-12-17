package app

import (
	"errors"
	"os"
	"testing"
)

// Servers share the data folder; a command that takes it alone is kept out while one holds
// it, and keeps a starting server out while it works.
func TestDataFolderLock(t *testing.T) {
	dir := t.TempDir()
	one, err := holdDataFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	two, err := holdDataFolder(dir)
	if err != nil {
		t.Fatalf("a second server's hold: %v", err)
	}
	if _, err := LockDataFolder(dir); !errors.Is(err, ErrServerRunning) {
		t.Fatalf("taken alone beside two servers: %v", err)
	}
	one()
	if _, err := LockDataFolder(dir); !errors.Is(err, ErrServerRunning) {
		t.Fatalf("taken alone beside one server: %v", err)
	}
	two()
	alone, err := LockDataFolder(dir)
	if err != nil {
		t.Fatalf("taken alone with no server: %v", err)
	}
	if err := tryLock(mustOpen(t, dir), false); !errors.Is(err, errLocked) {
		t.Fatalf("a server's hold beside a command: %v", err)
	}
	alone()
	if err := tryLock(mustOpen(t, dir), false); err != nil {
		t.Fatalf("a server's hold after the command: %v", err)
	}
}

// mustOpen opens the lock file, closed at the end of the test.
func mustOpen(t *testing.T, dir string) *os.File {
	t.Helper()
	f, err := openLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}
