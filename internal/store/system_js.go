package store

import (
	"errors"
	"syscall"
)

// makeFile has nothing to make: the database is in memory.
func makeFile(string) error { return nil }

// Disk has nothing to say in a browser, where the data is in memory. Who asks takes that for room enough.
func Disk(string) (all, free uint64, err error) { return 0, 0, errors.ErrUnsupported }

// DiskUse has no disk to look at either.
func DiskUse(string) (used, free float64, err error) { return 0, 0, errors.ErrUnsupported }

func giveUpAfterWait(_, _ string, _ syscall.RawConn) error { return errors.ErrUnsupported }
