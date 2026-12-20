package jobs

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// Jobs asked for while the server shuts down are refused or finished before Shutdown returns:
// none runs after it, when the database it writes to is being closed.
func TestStartWhileShuttingDown(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, storetest.Where(t, filepath.Join(t.TempDir(), "dcimsum.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	for range 30 {
		m, err := New(ctx, s, events.New(), log)
		if err != nil {
			t.Fatal(err)
		}
		var down atomic.Bool
		var late atomic.Int32
		var starters sync.WaitGroup
		for range 8 {
			starters.Add(1)
			go func() {
				defer starters.Done()
				m.Start(ctx, Spec{Kind: "test"}, func(context.Context, *Job) (any, error) {
					if down.Load() {
						late.Add(1)
					}
					return nil, nil
				})
			}()
		}
		sctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		m.Shutdown(sctx)
		cancel()
		down.Store(true)
		starters.Wait()
		// A job let in just now would run in a moment.
		time.Sleep(20 * time.Millisecond)
		if n := late.Load(); n > 0 {
			t.Fatalf("%d jobs ran after Shutdown returned", n)
		}
	}
}

// A job whose end cannot be written (the disk was full) is ended when it can be, and not left
// running for good.
func TestEndIsWrittenLater(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, storetest.Where(t, filepath.Join(t.TempDir(), "dcimsum.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m, err := New(ctx, s, events.New(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Shutdown(ctx)
	do := func(q string) {
		t.Helper()
		if err := s.Write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec(q); return err }); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range storetest.Refuse(string(s.Kind()), "no_end", "UPDATE", "jobs", "NEW.state = 'done'") {
		do(q)
	}
	id, err := m.Start(ctx, Spec{Kind: "test"}, func(context.Context, *Job) (any, error) { return nil, nil })
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if j, err := s.GetJob(ctx, s.Read(), id); err != nil || j.State != "running" {
		t.Fatalf("%+v %v", j, err)
	}
	do(storetest.Allow(string(s.Kind()), "no_end", "jobs"))
	for range 50 {
		if j, err := s.GetJob(ctx, s.Read(), id); err == nil && j.State == "done" {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("the job still shows as running")
}
