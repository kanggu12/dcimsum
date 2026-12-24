package store

import (
	"database/sql"
	"errors"
	"strings"

	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/driver"
	"github.com/ncruces/go-sqlite3/vfs/mvcc" // keeps the database in memory, where one writes while others read
)

func init() { sql.Register("sqlite", &driver.SQLite{}) }

const (
	sqliteFull             = int(sqlite3.FULL)
	sqliteBusy             = int(sqlite3.BUSY)
	sqliteLocked           = int(sqlite3.LOCKED)
	sqliteUniqueTaken      = int(sqlite3.CONSTRAINT_UNIQUE)
	sqlitePrimaryKeyTaken  = int(sqlite3.CONSTRAINT_PRIMARYKEY)
	sqliteForeignKeyFailed = int(sqlite3.CONSTRAINT_FOREIGNKEY)
	sqliteCheckFailed      = int(sqlite3.CONSTRAINT_CHECK)
)

const sqliteVFS = "mvcc"

// Put has the database at a path begin as a file that has been made elsewhere.
func Put(path string, file []byte) error {
	mvcc.Create(strings.TrimPrefix(path, "/"), mvcc.NewSnapshot(string(file)))
	return nil
}

func sqliteCode(err error) (int, bool) {
	var e *sqlite3.Error
	if !errors.As(err, &e) {
		return 0, false
	}
	return int(e.ExtendedCode()), true
}
