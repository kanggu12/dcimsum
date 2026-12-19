package store

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

// freeBytes is the space left for this program on the disk the database is on.
func (s *Store) freeBytes() (uint64, error) { return freeAt(filepath.Dir(s.path)) }

// freeAt is the space left for this program on the disk a folder is on.
func freeAt(folder string) (uint64, error) {
	dir, err := windows.UTF16PtrFromString(folder)
	if err != nil {
		return 0, err
	}
	var free uint64
	if err := windows.GetDiskFreeSpaceEx(dir, &free, nil, nil); err != nil {
		return 0, err
	}
	return free, nil
}
