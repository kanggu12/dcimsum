package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

// What people save is on the disk before they are told so, and a reading that is taken again anyway does not wait
// for it. The connection is as it was afterwards, however the write ended.
func TestSavedIsOnTheDisk(t *testing.T) {
	s := open(t)
	if s.Kind() != SQLite {
		t.Skip("a database on a server has a setting of its own")
	}
	const normal, full = 1, 2
	level := func(ctx context.Context, end error) int {
		t.Helper()
		n := -1
		err := s.Write(ctx, func(tx *sql.Tx) error {
			if err := tx.QueryRow("PRAGMA synchronous").Scan(&n); err != nil {
				return err
			}
			return end
		})
		if !errors.Is(err, end) {
			t.Fatal(err)
		}
		return n
	}
	ctx := context.Background()
	if n := level(ctx, nil); n != full {
		t.Errorf("a save is written at level %d", n)
	}
	for _, end := range []error{nil, errors.New("refused")} {
		if n := level(MayBeLost(ctx), end); n != normal {
			t.Errorf("a reading is written at level %d", n)
		}
		if n := level(ctx, nil); n != full {
			t.Errorf("a save after a reading that ended with %v is written at level %d", end, n)
		}
	}
	// One whose time is up half way leaves nothing behind either.
	short, cancel := context.WithCancel(MayBeLost(ctx))
	if err := s.Write(short, func(*sql.Tx) error { cancel(); return short.Err() }); err == nil {
		t.Error("a write that was canceled went through")
	}
	if n := level(ctx, nil); n != full {
		t.Errorf("a save after a canceled reading is written at level %d", n)
	}
}
