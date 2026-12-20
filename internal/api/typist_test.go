package api

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

// slow is a device that takes what is typed only while it is let.
type slow struct {
	mu   sync.Mutex
	got  bytes.Buffer
	gate chan struct{}
}

func (d *slow) hold() { d.mu.Lock(); d.gate = make(chan struct{}); d.mu.Unlock() }
func (d *slow) free() { d.mu.Lock(); close(d.gate); d.mu.Unlock() }
func (d *slow) take(b []byte) {
	d.mu.Lock()
	g := d.gate
	d.mu.Unlock()
	<-g
	d.mu.Lock()
	d.got.Write(b)
	d.mu.Unlock()
}

// typed is what it has taken.
func (d *slow) typed() string { d.mu.Lock(); defer d.mu.Unlock(); return d.got.String() }

// What is typed goes to the device in order and beside the reading of the stream, which waits only
// once very much is there.
func TestTypist(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	d := &slow{}
	q := newTypist(d.take)
	d.hold()
	go q.run(ctx)
	until := func(what string, ok func() bool) {
		t.Helper()
		for range 2000 {
			if ok() {
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
		t.Fatalf("it did not come to: %s (%d bytes typed)", what, len(d.typed()))
	}

	// The device takes nothing, and a long paste is taken from the page all the same.
	long := strings.Repeat("0123456789abcdef", typedPiece/8)
	q.put(ctx, []byte(long))
	q.then(ctx, func() { d.take([]byte("<break>")) })
	q.put(ctx, []byte("x"))
	if q.waits.Load() != 0 {
		t.Error("the reading waited for a paste of 2 KiB")
	}
	d.free()
	until("all in order", func() bool { return d.typed() == long+"<break>x" })

	// Ctrl-C does not wait for what was pasted before it.
	d.hold()
	before := len(d.typed())
	for range 10 {
		q.put(ctx, []byte(long))
	}
	took := false
	q.then(ctx, func() { took = true })
	q.put(ctx, []byte{3})
	d.free()
	until("Ctrl-C", func() bool { return strings.HasSuffix(d.typed(), "\x03") })
	if !took {
		t.Error("Ctrl-C dropped what was no text")
	}
	if n := len(d.typed()) - before; n > typedPiece+1 {
		t.Errorf("%d bytes were typed before Ctrl-C", n-1)
	}

	// Very much: the reading waits, which can be seen, and goes on with the device.
	d.hold()
	before = len(d.typed())
	done := make(chan struct{})
	count := typedMost/len(long) + 8
	go func() {
		defer close(done)
		for range count {
			q.put(ctx, []byte(long))
		}
	}()
	until("the reading waits", func() bool { return q.waits.Load()%2 == 1 })
	d.free()
	<-done
	if q.waits.Load()%2 != 0 {
		t.Error("the reading is still said to wait")
	}
	until("all of it", func() bool { return len(d.typed())-before == count*len(long) })

	// The end of the stream ends the waiting.
	d.hold()
	over := make(chan struct{})
	go func() {
		defer close(over)
		for q.put(ctx, []byte(long)) {
		}
	}()
	until("it waits again", func() bool { return q.waits.Load()%2 == 1 })
	cancel()
	<-over
	d.free()
}

// What was read before the stream ended is typed all the same, but not for ever.
func TestTypistFinishes(t *testing.T) {
	begin := func(d *slow) (*typist, chan struct{}) {
		q, done := newTypist(d.take), make(chan struct{})
		go func() { defer close(done); q.run(t.Context()) }()
		return q, done
	}
	d := &slow{}
	d.hold()
	q, done := begin(d)
	for _, k := range []string{"touch ", "/tmp/x", "\r"} {
		q.put(t.Context(), []byte(k))
	}
	time.AfterFunc(20*time.Millisecond, d.free)
	q.finish(done, time.Minute)
	if got := d.typed(); got != "touch /tmp/x\r" {
		t.Errorf("typed %q", got)
	}

	stuck := &slow{}
	stuck.hold()
	q, done = begin(stuck)
	q.put(t.Context(), []byte(strings.Repeat("x", 8*typedPiece)))
	q.finish(done, 20*time.Millisecond)
	stuck.free()
	<-done
	if n := len(stuck.typed()); n != typedPiece {
		t.Errorf("a device that took nothing got %d bytes after it was given up, want the piece that was on its way", n)
	}
}

// Ctrl-C in a paste ends the paste too, when it had begun to go in.
func TestTypistEndsAPaste(t *testing.T) {
	paste := string(pasteBegins) + strings.Repeat("a line\r", typedPiece) + string(pasteEnds)
	for _, c := range []struct {
		name string
		took int
		want string
	}{
		{"that has begun", 1, string(pasteEnds) + "\x03"},
		{"of which nothing went in", 0, "\x03"},
	} {
		q := newTypist(nil)
		q.put(t.Context(), []byte(paste))
		q.keys = q.keys[c.took:]
		q.put(t.Context(), []byte{3})
		var got []byte
		for _, k := range q.keys {
			got = append(got, k.text...)
		}
		if string(got) != c.want {
			t.Errorf("a paste %s: %q waits, want %q", c.name, got, c.want)
		}
	}
}

func TestLost(t *testing.T) {
	late := fmt.Errorf("no answer: %w", context.DeadlineExceeded)
	for _, c := range []struct {
		name          string
		err           error
		before, after int64
		silent        int
		want          bool
	}{
		{"an answer", nil, 1, 1, 3, false},
		{"no answer while nothing waits", late, 2, 2, 0, true},
		{"no answer, and the device took some", late, 2, 3, 3, false},
		{"no answer, and the device took nothing", late, 3, 3, 0, false},
		{"no answer for long", late, 3, 3, silentMost - 1, true},
		{"the stream is closed", io.ErrClosedPipe, 3, 3, 0, true},
	} {
		if got := lost(c.err, c.before, c.after, &c.silent); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}
