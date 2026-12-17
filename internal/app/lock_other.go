//go:build !windows && !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly

package app

import "os"

// tryLock always succeeds on systems dcimsum is not built for, which may have no flock: there a
// command cannot tell that a server uses the folder.
func tryLock(*os.File, bool) error { return nil }
