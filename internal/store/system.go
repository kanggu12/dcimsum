//go:build !js

package store

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

// makeFile makes the file of a database, and its folder, when they are not there.
func makeFile(path string) error {
	// The folder holds the database and the secret key; others on the machine should not read it.
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	// The database holds sealed credentials and the whole inventory: only its owner reads it.
	// SQLite gives its -wal and -shm files the mode of the database file, so making the file
	// first with 0600 covers all three.
	if f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600); err == nil {
		f.Close()
	}
	return nil
}

// Put writes the file of a database that has been made elsewhere, for Open.
func Put(path string, file []byte) error { return os.WriteFile(path, file, 0o600) }

// Disk is the size of the disk a folder is on, and what is left on it for this program.
func Disk(dir string) (all, free uint64, err error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, 0, err
	}
	return st.Blocks * uint64(st.Bsize), st.Bavail * uint64(st.Bsize), nil
}

// DiskUse is what of the disk a folder is on is used and what is left for this program, in bytes, as df has
// it: without the part kept for root.
func DiskUse(dir string) (used, free float64, err error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, 0, err
	}
	if st.Blocks == 0 {
		return 0, 0, errors.ErrUnsupported
	}
	size := float64(st.Bsize)
	return float64(st.Blocks-st.Bfree) * size, float64(st.Bavail) * size, nil
}

// giveUpAfterWait has the system end a connection when the other side has answered nothing for as long as a
// statement may wait.
func giveUpAfterWait(_, _ string, c syscall.RawConn) error {
	var err error
	if refused := c.Control(func(fd uintptr) {
		err = unix.SetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_USER_TIMEOUT, int(lockWait.Milliseconds()))
	}); refused != nil {
		return refused
	}
	return err
}
