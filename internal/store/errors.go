package store

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// ErrNotFound is for a thing that is not there.
var ErrNotFound = errors.New("not found")

// DiskFull is whether err is SQLite finding no space left on the disk of the database (or its
// journal), with any of its extended codes.
func DiskFull(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code()&0xff == sqlite3.SQLITE_FULL
}

// Locked is whether err is the database being held by another program for longer than the
// wait for it: someone writing to the file with another tool, or a stuck backup.
func Locked(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && (se.Code()&0xff == sqlite3.SQLITE_BUSY || se.Code()&0xff == sqlite3.SQLITE_LOCKED)
}

// VersionError is for a change made from a version that is not the stored one any more: someone
// else saved in between. Current is the thing as it is now, for the client to show and merge.
type VersionError struct {
	Current any
}

func (e *VersionError) Error() string { return "it was changed by someone else in the meantime" }

// FieldError is for a value that cannot be stored as it is: a name that is taken, an id that
// points at nothing, a unit that another device takes. Code is for programs, Detail for people.
type FieldError struct {
	Code   string
	Field  string
	Detail string
	// Blockers are the things in the way (the devices in those units), when there are any.
	Blockers []Ref
}

func (e *FieldError) Error() string { return e.Detail }

// InUseError is for a thing that cannot be deleted because others point at it.
type InUseError struct {
	Detail   string
	Blockers []Ref
}

func (e *InUseError) Error() string { return e.Detail }

// Ref names a thing in an error: what it is, its id and its name.
type Ref struct {
	Entity string `json:"entity"`
	ID     int64  `json:"id"`
	Name   string `json:"name"`
}

// uniqueColumns reads the table and columns from SQLite's message for a broken UNIQUE
// constraint: "UNIQUE constraint failed: devices.host_ip". This is SQLite's own fixed text in
// English, not a translated message, so reading it is reliable.
// The driver's message starts with its own "constraint failed: " before SQLite's "UNIQUE
// constraint failed: table.column", so the match is anchored on SQLite's words.
var uniqueColumns = regexp.MustCompile(`(?:UNIQUE|PRIMARY KEY) constraint failed: ([\w.]+(?:, [\w.]+)*)`)

// uniqueIndex reads the index from SQLite's message for a unique index on an expression, which
// names the index instead of its columns: "UNIQUE constraint failed: index 'devices_host_ip'".
var uniqueIndex = regexp.MustCompile(`UNIQUE constraint failed: index '(\w+)'`)

// indexFields are the fields such an index is about.
var indexFields = map[string]string{
	"devices_host_ip":     "host_ip",
	"devices_bmc_address": "bmc_address",
}

// mapError turns SQLite's constraint errors into FieldErrors that say which field is wrong.
// Other errors come through as they are.
func mapError(err error) error {
	var se *sqlite.Error
	if !errors.As(err, &se) {
		return err
	}
	switch se.Code() {
	case sqlite3.SQLITE_CONSTRAINT_UNIQUE, sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY:
		field := ""
		if m := uniqueIndex.FindStringSubmatch(se.Error()); m != nil {
			field = indexFields[m[1]]
		} else if m := uniqueColumns.FindStringSubmatch(se.Error()); m != nil {
			// The last column is the one a person chose: for (room_id, name) it is the name.
			parts := strings.Split(m[1], ", ")
			field = parts[len(parts)-1]
			if _, col, ok := strings.Cut(field, "."); ok {
				field = col
			}
		}
		return &FieldError{Code: "taken", Field: field, Detail: fmt.Sprintf("another one already has this %s", strings.ReplaceAll(field, "_", " "))}
	case sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY:
		return &FieldError{Code: "not_found", Detail: "it points at something that is not there, or something else still points at it"}
	case sqlite3.SQLITE_CONSTRAINT_CHECK:
		return &FieldError{Code: "invalid", Detail: "a value is out of the range the database allows"}
	}
	return err
}
