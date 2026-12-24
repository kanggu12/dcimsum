package store

import "path/filepath"

// freeBytes is the space left for this program on the disk the database is on.
func (s *Store) freeBytes() (uint64, error) { return freeAt(filepath.Dir(s.path)) }

// freeAt is the space left for this program on the disk a folder is on.
func freeAt(dir string) (uint64, error) {
	_, free, err := Disk(dir)
	return free, err
}
