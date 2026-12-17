//go:build unix

package store

import (
	"path/filepath"

	"golang.org/x/sys/unix"
)

// freeBytes is the space left for this program on the disk the database is on.
func (s *Store) freeBytes() (uint64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(filepath.Dir(s.path), &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}
