package app

import (
	"errors"
	"os"
)

// tryLock has no folder to lock in a browser.
func tryLock(*os.File) error { return errors.ErrUnsupported }
