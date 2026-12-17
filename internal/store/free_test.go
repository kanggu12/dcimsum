package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// The free space of the database's disk can be read on every system, and a disk with room lets
// the test write through.
func TestFreeSpace(t *testing.T) {
	st, err := Open(context.Background(), filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	free, err := st.freeBytes()
	if err != nil || free == 0 {
		t.Fatalf("free space %d: %v", free, err)
	}
	if free >= LowSpace {
		if err := st.Writable(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}

// A long write is no sign of a database that takes no writes: the test write does not wait
// behind it, past the health check's time.
func TestWritableWhileAWriteRuns(t *testing.T) {
	ctx := context.Background()
	st := open(t)
	held, release, done := make(chan struct{}), make(chan struct{}), make(chan error)
	go func() {
		done <- st.Write(ctx, func(tx *sql.Tx) error {
			close(held)
			<-release
			return nil
		})
	}()
	<-held
	short, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	err := st.Writable(short)
	cancel()
	close(release)
	if werr := <-done; werr != nil {
		t.Fatal(werr)
	}
	if err != nil {
		t.Fatalf("while a write runs: %v", err)
	}
	// With no write running, the test write goes through itself.
	if err := st.Writable(ctx); err != nil || st.writing.Load() != 0 {
		t.Fatalf("%v, %d writing", err, st.writing.Load())
	}
}
