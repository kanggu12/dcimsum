//go:build !windows

package app

import "os"

// MakeDataFolder is makeDataFolder for a command that works in a folder no server has used yet.
func MakeDataFolder(dir string) error { return makeDataFolder(dir) }

// makeDataFolder makes the data folder when it is not there, for this account only. A folder
// that is there keeps the mode it has, as a person may have set it on purpose.
func makeDataFolder(dir string) error {
	return os.MkdirAll(dir, 0o700)
}
