package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// two are two programs on one database of a server.
func two(t *testing.T) (a, b *Store) {
	t.Helper()
	if !storetest.Server() {
		t.Skip("a file is held by its data folder")
	}
	where := storetest.Where(t, filepath.Join(t.TempDir(), "dcimsum.db"))
	for _, s := range []**Store{&a, &b} {
		var err error
		if *s, err = Open(context.Background(), where); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { (*s).Close() })
	}
	return a, b
}

// addSite is a write as any other.
func addSite(s *Store, name string) error {
	return s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := s.CreateSite(context.Background(), tx, &model.SiteInput{Name: name})
		return err
	})
}

// cut ends the connection that holds the database, as the database does when it is started anew.
func cut(t *testing.T, by *Store, h *Held) {
	t.Helper()
	ctx := context.Background()
	ask, end := "SELECT CONNECTION_ID()", "KILL %d"
	if by.Kind() == Postgres {
		ask, end = "SELECT pg_backend_pid()", "SELECT pg_terminate_backend(%d)"
	}
	var id int64
	if err := h.conn.QueryRowContext(ctx, ask).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := by.r.ExecContext(ctx, fmt.Sprintf(end, id)); err != nil {
		t.Fatal(err)
	}
}

// One program works at a time. The next gets the database when the one before it lets go, and what
// the one before still tries to write is refused.
func TestOneHolds(t *testing.T) {
	a, b := two(t)
	ctx := context.Background()
	first, err := a.Hold(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Hold(ctx); !errors.Is(err, ErrHeld) {
		t.Fatalf("a second one: %v", err)
	}
	if err := addSite(a, "North"); err != nil {
		t.Fatal(err)
	}
	first.Release()
	second, err := b.Hold(ctx)
	if err != nil {
		t.Fatalf("after the first let go: %v", err)
	}
	defer second.Release()
	if err := addSite(b, "South"); err != nil {
		t.Fatal(err)
	}
}

// The database can lose the one at work without that one knowing, as when the network between them
// is cut. Another takes over, and from then on the first writes nothing more and is told to end.
func TestTakenOver(t *testing.T) {
	a, b := two(t)
	ctx := context.Background()
	first, err := a.Hold(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Release()
	// Its watch sees nothing, so that only the write can tell.
	first.stop()
	first.done.Wait()
	cut(t, b, first)
	var second *Held
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if second, err = b.Hold(ctx); err == nil {
			break
		}
		if !errors.Is(err, ErrHeld) || time.Now().After(end) {
			t.Fatal(err)
		}
	}
	defer second.Release()
	if err := addSite(a, "Late"); !errors.Is(err, ErrLost) || !Gone(err) {
		t.Fatalf("a write of the one before: %v", err)
	}
	select {
	case <-first.Lost():
	default:
		t.Error("it was not told")
	}
	if err := addSite(b, "South"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := b.r.QueryRowContext(ctx, "SELECT count(*) FROM sites WHERE name = 'Late'").Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d, %v", n, err)
	}
}

// A database whose tables are still to be made is held as well, for as long as that takes.
func TestHeldBeforeItsTables(t *testing.T) {
	if !storetest.Server() {
		t.Skip("a file is held by its data folder")
	}
	ctx := context.Background()
	where := storetest.Where(t, filepath.Join(t.TempDir(), "dcimsum.db"))
	var s [2]*Store
	for i := range s {
		var err error
		if s[i], err = OpenAsIs(ctx, where); err != nil {
			t.Fatal(err)
		}
		defer s[i].Close()
	}
	h, err := s[0].Hold(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Release()
	h.stop()
	h.done.Wait()
	h.look(ctx)
	if _, err := s[1].Hold(ctx); !errors.Is(err, ErrHeld) {
		t.Fatalf("another one: %v", err)
	}
	if err := s[0].Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := h.Mark(ctx); err != nil {
		t.Fatal(err)
	}
	if h.look(ctx); h.conn == nil {
		t.Error("it let go")
	}
	if err := addSite(s[0], "North"); err != nil {
		t.Fatal(err)
	}
}

// A database that was started anew has forgotten who holds it. The one at work takes it again and
// goes on, and the one that stood by keeps standing by.
func TestHeldAgain(t *testing.T) {
	a, b := two(t)
	ctx := context.Background()
	h, err := a.Hold(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Release()
	// The rounds of its watch are made here, one after the other.
	h.stop()
	h.done.Wait()
	cut(t, b, h)
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if h.look(ctx); h.conn != nil && h.conn.PingContext(ctx) == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal("it was not taken again")
		}
	}
	if _, err := b.Hold(ctx); !errors.Is(err, ErrHeld) {
		t.Fatalf("another one: %v", err)
	}
	if err := addSite(a, "North"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-h.Lost():
		t.Error("it was told to end")
	default:
	}
}
