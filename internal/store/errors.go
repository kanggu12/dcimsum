package store

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strings"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// ErrNotFound is for a thing that is not there.
var ErrNotFound = errors.New("not found")

// fault is what went wrong in a statement, whichever database says it.
type fault int

const (
	otherFault fault = iota
	// full is no space left on the disk of the database.
	full
	// locked is a row or the file being held by another program for longer than the wait for it.
	locked
	// gone is a server that does not answer, is starting or stopping, or takes no writes.
	gone
	taken
	missing
	outOfRange
	tooLong
)

// faultOf reads an error of any of the databases. where is the constraint, the index or the column
// it is about, when it names one.
func faultOf(err error) (f fault, where string) {
	var se *sqlite.Error
	var pe *pgconn.PgError
	var me *mysql.MySQLError
	var ne net.Error
	switch {
	case errors.As(err, &se):
		switch se.Code() & 0xff {
		case sqlite3.SQLITE_FULL:
			return full, ""
		case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
			return locked, ""
		}
		switch se.Code() {
		case sqlite3.SQLITE_CONSTRAINT_UNIQUE, sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY:
			return taken, sqliteField(se.Error())
		case sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY:
			return missing, ""
		case sqlite3.SQLITE_CONSTRAINT_CHECK:
			return outOfRange, ""
		}
	case errors.As(err, &pe):
		switch {
		case pe.Code == "53100":
			return full, ""
		case pe.Code == "55P03" || pe.Code == "40P01":
			return locked, ""
		case pe.Code == "23505":
			return taken, serverField(pe.ConstraintName)
		case pe.Code == "23503":
			return missing, ""
		case pe.Code == "23514":
			return outOfRange, ""
		case pe.Code == "22001" || pe.Code == "54000":
			return tooLong, pe.ColumnName
		// The server is starting, stopping, has no connection left, or is a copy that is only read.
		case strings.HasPrefix(pe.Code, "57P") || pe.Code == "53300" || pe.Code == "25006" || strings.HasPrefix(pe.Code, "08"):
			return gone, ""
		}
	case errors.As(err, &me):
		switch me.Number {
		case 1021, 1114:
			return full, ""
		case 1205, 1213:
			return locked, ""
		case 1062:
			// "Duplicate entry 'a' for key 'rooms.rooms__site_id__name'": the last one in quotes.
			name := strings.TrimSuffix(me.Message, "'")
			name = name[strings.LastIndexByte(name, '\'')+1:]
			return taken, serverField(name[strings.LastIndexByte(name, '.')+1:])
		case 1216, 1217, 1451, 1452:
			return missing, ""
		case 3819, 4025:
			return outOfRange, ""
		case 1406:
			if m := columnIn.FindStringSubmatch(me.Message); m != nil {
				where = m[1]
			}
			return tooLong, where
		// Too many connections, stopping, only read; and a node of a cluster that is cut off from the
		// others, or has just joined them.
		case 1040, 1053, 1290, 1836, 1047, 3100:
			return gone, ""
		// Two nodes of a cluster stored at once, and the other was first.
		case 3101:
			return locked, ""
		}
	case errors.Is(err, ErrLost), errors.Is(err, ErrOutdated), errors.Is(err, driver.ErrBadConn), errors.Is(err, mysql.ErrInvalidConn), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, pgconn.ErrConnClosed),
		errors.As(err, &ne) && !errors.Is(err, context.DeadlineExceeded), errors.As(err, new(*unreachable)):
		return gone, ""
	}
	return otherFault, ""
}

// twice is the value that a server has already, when that is what err is about.
func twice(err error) string {
	var pe *pgconn.PgError
	var me *mysql.MySQLError
	if f, _ := faultOf(err); f != taken {
		return ""
	}
	message := ""
	switch {
	case errors.As(err, &pe):
		message = pe.Detail
	case errors.As(err, &me):
		message = me.Message
	}
	if m := takenValue.FindStringSubmatch(message); m != nil {
		return m[1] + m[2]
	}
	return ""
}

// takenValue finds the value in "Key (site_id, name)=(1, Hall) already exists." of PostgreSQL and in
// "Duplicate entry '1-Hall' for key 'rooms.rooms__site_id__name'" of MySQL.
var takenValue = regexp.MustCompile(`(?s)^(?:Key \(.*?\)=\((.*)\) already exists|Duplicate entry '(.*)' for key)`)

// columnIn finds the column in a message of MySQL.
var columnIn = regexp.MustCompile(`column '(\w+)'`)

// serverField is the field that a constraint on a server is about: its name ends in it.
func serverField(constraint string) string {
	if i := strings.LastIndex(constraint, "__"); i >= 0 {
		return constraint[i+2:]
	}
	return ""
}

// DiskFull is whether err is the database finding no space left on its disk.
func DiskFull(err error) bool { f, _ := faultOf(err); return f == full }

// Locked is whether err is the database being held by another program for longer than the
// wait for it: someone writing to it with another tool, or a stuck backup.
func Locked(err error) bool { f, _ := faultOf(err); return f == locked }

// Gone is whether err is the database's server not being there to answer, or not for this program.
func Gone(err error) bool { f, _ := faultOf(err); return f == gone }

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
	// By is whose it is, for units somebody reserved.
	By string `json:"by,omitempty" doc:"Of a reservation: whom it is for."`
	// Unseen is one that is not there for the person who is told of it.
	Unseen bool `json:"unseen,omitempty" doc:"It is in a place that you do not see: that it is in the way is all that is said of it."`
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

// sqliteField is the field that SQLite's message for a broken UNIQUE constraint is about.
func sqliteField(message string) string {
	if m := uniqueIndex.FindStringSubmatch(message); m != nil {
		return indexFields[m[1]]
	}
	m := uniqueColumns.FindStringSubmatch(message)
	if m == nil {
		return ""
	}
	// The last column is the one a person chose: for (room_id, name) it is the name.
	parts := strings.Split(m[1], ", ")
	field := parts[len(parts)-1]
	if _, col, ok := strings.Cut(field, "."); ok {
		return col
	}
	return field
}

// mapError turns a database's constraint errors into FieldErrors that say which field is wrong.
// Other errors come through as they are.
func mapError(err error) error {
	f, where := faultOf(err)
	named := strings.ReplaceAll(where, "_", " ")
	switch f {
	case taken:
		return &FieldError{Code: "taken", Field: where, Detail: fmt.Sprintf("another one already has this %s", named)}
	case missing:
		return &FieldError{Code: "not_found", Detail: "it points at something that is not there, or something else still points at it"}
	case outOfRange:
		return &FieldError{Code: "invalid", Detail: "a value is out of the range the database allows"}
	case tooLong:
		return &FieldError{Code: "invalid", Field: where, Detail: strings.TrimSpace(named + " is longer than the database takes")}
	}
	return err
}
