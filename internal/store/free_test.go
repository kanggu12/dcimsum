package store

import (
	"context"
	"path/filepath"
	"testing"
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
