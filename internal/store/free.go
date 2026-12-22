package store

import (
	"path/filepath"

	"golang.org/x/sys/unix"
)

// freeBytes is the space left for this program on the disk the database is on.
func (s *Store) freeBytes() (uint64, error) { return freeAt(filepath.Dir(s.path)) }

// freeAt is the space left for this program on the disk a folder is on.
func freeAt(dir string) (uint64, error) {
	_, free, err := Disk(dir)
	return free, err
}

// Disk is the size of the disk a folder is on, and what is left on it for this program.
func Disk(dir string) (all, free uint64, err error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, 0, err
	}
	return st.Blocks * uint64(st.Bsize), st.Bavail * uint64(st.Bsize), nil
}
