//go:build !js

package store

import (
	"errors"

	"modernc.org/sqlite" // registers the "sqlite" driver: SQLite in Go, no C compiler needed
	sqlite3 "modernc.org/sqlite/lib"
)

// The codes of SQLite that are told apart, by the names its documentation has for them.
const (
	sqliteFull             = sqlite3.SQLITE_FULL
	sqliteBusy             = sqlite3.SQLITE_BUSY
	sqliteLocked           = sqlite3.SQLITE_LOCKED
	sqliteUniqueTaken      = sqlite3.SQLITE_CONSTRAINT_UNIQUE
	sqlitePrimaryKeyTaken  = sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY
	sqliteForeignKeyFailed = sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY
	sqliteCheckFailed      = sqlite3.SQLITE_CONSTRAINT_CHECK
)

// sqliteVFS is what the address of the file says of where SQLite keeps it: nothing, as it is a file.
const sqliteVFS = ""

// sqliteCode is SQLite's whole code of an error, and whether the error is one of SQLite's.
func sqliteCode(err error) (int, bool) {
	var e *sqlite.Error
	if !errors.As(err, &e) {
		return 0, false
	}
	return e.Code(), true
}
