package store

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/kanggu12/dcimsum/internal/model"
)

// column is a stored field of a struct: its column name and where the field is, through any
// embedded structs.
type column struct {
	name  string
	index []int
}

// columnsCache keeps the columns of each type, which do not change while the program runs.
var columnsCache sync.Map

// columnsOf lists the fields of t that have a db tag naming a column, embedded structs included,
// in the order they are written. A field tagged db:"-" is not stored (a name filled in from
// another table, a count).
func columnsOf(t reflect.Type) []column {
	if c, ok := columnsCache.Load(t); ok {
		return c.([]column)
	}
	var out []column
	var walk func(t reflect.Type, prefix []int)
	walk = func(t reflect.Type, prefix []int) {
		for i := range t.NumField() {
			f := t.Field(i)
			idx := append(append([]int(nil), prefix...), i)
			tag := f.Tag.Get("db")
			// An embedded struct without its own column (Meta, an Input) adds its fields.
			if f.Anonymous && tag == "" && f.Type.Kind() == reflect.Struct {
				walk(f.Type, idx)
				continue
			}
			if tag == "" || tag == "-" {
				continue
			}
			out = append(out, column{name: tag, index: idx})
		}
	}
	walk(t, nil)
	columnsCache.Store(t, out)
	return out
}

// names are the column names, for a SELECT or INSERT list.
func names(cols []column) string {
	s := make([]string, len(cols))
	for i, c := range cols {
		s[i] = c.name
	}
	return strings.Join(s, ", ")
}

// scanRows reads every row into a new T. The query must select exactly the columns of T, in
// order: selectFrom builds such queries.
func scanRows[T any](rows *sql.Rows) ([]T, error) {
	defer rows.Close()
	cols := columnsOf(reflect.TypeFor[T]())
	out := []T{}
	for rows.Next() {
		var v T
		rv := reflect.ValueOf(&v).Elem()
		ptrs := make([]any, len(cols))
		for i, c := range cols {
			ptrs[i] = rv.FieldByIndex(c.index).Addr().Interface()
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// selectFrom is "SELECT <the columns of T> FROM table".
func selectFrom[T any](table string) string {
	return "SELECT " + names(columnsOf(reflect.TypeFor[T]())) + " FROM " + table
}

// queryAll runs a query that selects the columns of T and reads every row.
func queryAll[T any](ctx context.Context, q querier, query string, args ...any) ([]T, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return scanRows[T](rows)
}

// queryOne is queryAll for one row; no row is ErrNotFound.
func queryOne[T any](ctx context.Context, q querier, query string, args ...any) (*T, error) {
	all, err := queryAll[T](ctx, q, query, args...)
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, ErrNotFound
	}
	return &all[0], nil
}

// values are the stored fields of v (a struct or a pointer to one), with their columns.
func values(v any) ([]column, []any) {
	rv := reflect.Indirect(reflect.ValueOf(v))
	cols := columnsOf(rv.Type())
	args := make([]any, len(cols))
	for i, c := range cols {
		args[i] = rv.FieldByIndex(c.index).Interface()
	}
	return cols, args
}

// tidyName takes the spaces off the ends of a row's name and refuses one that is nothing but
// spaces, or has characters that do not show: "web1" and "web1 " would be two devices nobody
// could tell apart, in a list or in a file.
func tidyName(cols []column, args []any) error {
	for i, c := range cols {
		s, ok := args[i].(string)
		// No name at all is for the API's rules to say: a network may go without one.
		if !ok || c.name != "name" || s == "" {
			continue
		}
		s = strings.TrimSpace(s)
		if s == "" {
			return &FieldError{Code: "invalid", Field: "name", Detail: "the name is empty"}
		}
		if strings.ContainsFunc(s, hidden) {
			return &FieldError{Code: "invalid", Field: "name", Detail: "the name has a line break or another character that does not show"}
		}
		args[i] = s
	}
	return nil
}

// hidden are the characters that do not show: control characters, and the ones that turn the
// direction of writing, with which one name can be made to look like another.
func hidden(r rune) bool {
	return unicode.IsControl(r) || r >= 0x202A && r <= 0x202E || r >= 0x2066 && r <= 0x2069
}

// insertRow adds a row made of the stored fields of in (an Input type, without id, version or
// times) and gives it version 1 and both times now. It returns the new id.
func insertRow(ctx context.Context, tx *sql.Tx, table string, in any) (int64, error) {
	id, err := insertPart(ctx, tx, table, in)
	if err != nil {
		return 0, err
	}
	return id, stays(ctx, tx, table, id)
}

// insertPart is insertRow for a thing that is of a place only by the rows of another table, which are not there yet: the
// caller asks whether it is the person's to make once they are (stays).
func insertPart(ctx context.Context, tx *sql.Tx, table string, in any) (int64, error) {
	cols, args := values(in)
	if err := tidyName(cols, args); err != nil {
		return 0, err
	}
	now := model.Now()
	list := names(cols) + ", version, created_at, updated_at"
	marks := strings.Repeat("?, ", len(cols)) + "1, ?, ?"
	args = append(args, now, now)
	return insertID(ctx, tx, "INSERT INTO "+table+" ("+list+") VALUES ("+marks+")", args...)
}

// insertRows is insertRow for many things of one table, some hundred with a statement. It says no ids, which not every
// database gives for more than one row: the caller looks them up by the names, and asks whether they are the person's to
// make (stays).
func insertRows[T any](ctx context.Context, tx *sql.Tx, table string, in []*T) error {
	now := model.Now()
	b := batch{tx: tx, into: "INSERT INTO " + table + " (" + names(columnsOf(reflect.TypeFor[T]())) + ", version, created_at, updated_at)"}
	for _, v := range in {
		cols, args := values(v)
		if err := tidyName(cols, args); err != nil {
			return err
		}
		if err := b.add(ctx, append(args, 1, now, now)...); err != nil {
			return mapError(err)
		}
	}
	return mapError(b.write(ctx))
}

// insertID runs an INSERT of one row and gives back the id the database gave it.
func insertID(ctx context.Context, tx *sql.Tx, query string, args ...any) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx, query+returning, args...).Scan(&id)
	return id, mapError(err)
}

// updateRow replaces the stored fields of the row id with those of in, if the row is still at
// version. It counts the version up and sets updated_at. A row at another version is a
// *VersionError with the row as it is now (got by current); no row is ErrNotFound.
func updateRow(ctx context.Context, tx *sql.Tx, table string, id, version int64, in any, current func() (any, error)) error {
	if err := mayChange(ctx, tx, table, id); err != nil {
		return err
	}
	return updateAsked(ctx, tx, table, id, version, in, current)
}

// updateAsked is updateRow for a thing that is of a place by the rows of another table as well: the caller has asked for
// it (mayChange) before those were written.
func updateAsked(ctx context.Context, tx *sql.Tx, table string, id, version int64, in any, current func() (any, error)) error {
	cols, args := values(in)
	if err := tidyName(cols, args); err != nil {
		return err
	}
	set := make([]string, len(cols))
	for i, c := range cols {
		set[i] = c.name + " = ?"
	}
	args = append(args, model.Now(), id, version)
	q := "UPDATE " + table + " SET " + strings.Join(set, ", ") + ", version = version + 1, updated_at = ? WHERE id = ? AND version = ?"
	res, err := tx.ExecContext(ctx, q, args...)
	if err != nil {
		return mapError(err)
	}
	if err := checkOne(res, current); err != nil {
		return err
	}
	return stays(ctx, tx, table, id)
}

// deleteRow deletes the row id if it is still at version.
func deleteRow(ctx context.Context, tx *sql.Tx, table string, id, version int64, current func() (any, error)) error {
	if err := mayChange(ctx, tx, table, id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE id = ? AND version = ?", id, version)
	if err != nil {
		return mapError(err)
	}
	return checkOne(res, current)
}

// checkOne turns "no row changed" into the reason: the row is gone, or it is at another version.
func checkOne(res sql.Result, current func() (any, error)) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 1 {
		return nil
	}
	cur, err := current()
	if err != nil {
		// Not there at all: ErrNotFound comes through as it is.
		return err
	}
	return &VersionError{Current: cur}
}

// exists tells whether a row with the id is in the table.
func exists(ctx context.Context, q querier, table string, id int64) (bool, error) {
	var one int
	err := q.QueryRowContext(ctx, "SELECT 1 FROM "+table+" WHERE id = ?", id).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

// mustExist is exists as an error that names the field which points at the missing row. A row that the person does not
// see is not there for them.
func mustExist(ctx context.Context, q querier, table string, id *int64, field string) error {
	if id == nil {
		return nil
	}
	ok, err := exists(ctx, seen{q}, table, *id)
	if err != nil {
		return err
	}
	if !ok {
		return &FieldError{Code: "not_found", Field: field, Detail: fmt.Sprintf("there is no %s with id %d", strings.TrimSuffix(field, "_id"), *id)}
	}
	return nil
}

// typeFor is the reflect type of T.
func typeFor[T any]() reflect.Type { return reflect.TypeFor[T]() }

// itoa writes a number for SQL that is put together in code (LIMIT, OFFSET).
func itoa(n int) string { return strconv.Itoa(n) }

// MaxPage is the most entries a list of history (the audit log, jobs, runs, changes) gives at
// once. The API declares the same maximum for its limit: a store that cut a larger limit back
// to its default gave a caller who asked for 1000 entries 100 of them, with nothing to say so.
const MaxPage = 1000

// pageLimit is the number of entries a list of history gives: def when none was asked, and at
// most MaxPage.
func pageLimit(limit, def int) int {
	if limit <= 0 {
		return def
	}
	return min(limit, MaxPage)
}
