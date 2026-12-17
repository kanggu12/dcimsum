package jobs

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Jobs asked for while the server shuts down are refused or finished before Shutdown returns:
// none runs after it, when the database it writes to is being closed.
func TestStartWhileShuttingDown(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "dcimsum.db"))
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
