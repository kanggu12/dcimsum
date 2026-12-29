package store

import (
	"context"
	"database/sql"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// batch writes rows to a table, many with each statement: a statement is a trip to the server of
// the database, and a run of one device changes some fifty rows.
type batch struct {
	tx *sql.Tx
	// into is the statement up to VALUES, and after what comes past the rows.
	into, after string
	args        []any
	rows, size  int
}

// batchRows, batchArgs and batchBytes are how much goes with one statement. SQLite takes 32,766
// values, and a server no statement larger than a limit of its own, 16 MiB for MariaDB, of which the
// largest value there is, a picture, has 8.
const (
	batchRows  = 200
	batchArgs  = 32000
	batchBytes = 4 << 20
)

// add takes a row, and writes those there are when they are enough.
func (b *batch) add(ctx context.Context, row ...any) error {
	for _, v := range row {
		switch v := v.(type) {
		case string:
			b.size += len(v)
		case []byte:
			b.size += len(v)
		case model.RawJSON:
			b.size += len(v)
		case sql.NullString:
			b.size += len(v.String)
		}
	}
	b.args = append(b.args, row...)
	if b.rows++; b.rows == batchRows || len(b.args)+len(row) > batchArgs || b.size >= batchBytes {
		return b.write(ctx)
	}
	return nil
}

// write writes the rows that are left.
func (b *batch) write(ctx context.Context) error {
	if b.rows == 0 {
		return nil
	}
	row := "(" + marks(len(b.args)/b.rows) + ")"
	_, err := b.tx.ExecContext(ctx, b.into+" VALUES "+row+strings.Repeat(", "+row, b.rows-1)+b.after, b.args...)
	b.args, b.rows, b.size = b.args[:0], 0, 0
	return err
}
