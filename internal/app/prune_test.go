package app

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/settings"
	"github.com/kanggu12/dcimsum/internal/store"
)

// A server started with its clock years ahead keeps its history: what is old is counted from the
// last thing that was stored.
func TestClockAheadKeepsHistory(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "dcimsum.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// Seen from the clock of now, these are from five years ago, a month apart.
	last := time.Now().Add(-5 * 365 * 24 * time.Hour)
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		for _, at := range []time.Time{last, last.Add(-30 * 24 * time.Hour), last.Add(-3 * 365 * 24 * time.Hour)} {
			if _, err := tx.Exec("INSERT INTO audit (at, actor, action, entity, summary) VALUES (?, 'a', 'login', 'user', 'a')", at.UnixMilli()); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sc, err := settings.NewCache(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	go maintain(ctx, st, sc, slog.New(slog.NewTextHandler(io.Discard, nil)))
	count := func() (n int) {
		st.Read().QueryRow("SELECT count(*) FROM audit").Scan(&n)
		return n
	}
	// The one from three years before the last goes, past the two years that are kept; the other
	// two stay.
	for range 50 {
		if count() == 2 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if n := count(); n != 2 {
		t.Fatalf("%d entries left, want 2", n)
	}
}
