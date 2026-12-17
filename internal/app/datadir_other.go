//go:build !windows

package app

import "os"

// makeDataFolder makes the data folder when it is not there, for this account only. A folder
// that is there keeps the mode it has, as a person may have set it on purpose.
func makeDataFolder(dir string) error {
	return os.MkdirAll(dir, 0o700)
}
