package api

import (
	"bytes"
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// typedMost is how much of what one person typed may wait for the device, some minutes of a
	// serial port. Their stream is read no further until there is room again, also not Ctrl-C.
	typedMost = 4 << 20
	// typedPiece is how much goes to the device at once: between two pieces the keyboard can change
	// hands, and Ctrl-C is heard.
	typedPiece = 1 << 10
	// typedLast is how long what was read before a stream ended still has to get to the device.
	typedLast = 10 * time.Second
)

// A terminal puts a paste between these two, so that a shell or an editor knows it from typing.
var pasteBegins, pasteEnds = []byte("\x1b[200~"), []byte("\x1b[201~")

// typist types what one person sends into a console, in the order it came and beside the reading of
// their stream. A serial port takes a thousand characters a second: while a long paste goes in,
// nothing else that the page says would be heard, nor its answer to whether it is there.
type typist struct {
	// text types, and returns once the device has taken it.
	text func([]byte)

	mu sync.Mutex
	// keys are what waits, and size is how many bytes they are.
	keys []stroke
	size int
	// over says that nothing more comes.
	over bool
	// came and went have a value put in them when something was added, and when something was taken.
	came, went chan struct{}
	// waits counts the beginnings and the ends of the times that the reading of the stream had to wait:
	// it is odd while it does.
	waits atomic.Int64
}

// stroke is a piece of text, or something else that has its place between what is typed: a break, or
// the taking of the keyboard, before which nothing that was typed goes in and after which it does.
type stroke struct {
	text []byte
	do   func()
}

func newTypist(text func([]byte)) *typist {
	return &typist{text: text, came: make(chan struct{}, 1), went: make(chan struct{}, 1)}
}

func poke(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// put adds what was typed. It says whether the stream still goes on.
func (q *typist) put(ctx context.Context, b []byte) bool {
	if len(b) == 1 && b[0] == 3 {
		// Ctrl-C is pressed to stop, and what was pasted and not yet typed would go on for minutes. A
		// terminal drops what waits in it, too.
		q.drop()
	}
	var all []stroke
	for len(b) > 0 {
		n := min(len(b), typedPiece)
		all = append(all, stroke{text: b[:n:n]})
		b = b[n:]
	}
	return q.add(ctx, all...)
}

// then does something once all that was typed before it is in.
func (q *typist) then(ctx context.Context, do func()) bool { return q.add(ctx, stroke{do: do}) }

func (q *typist) add(ctx context.Context, all ...stroke) bool {
	for {
		q.mu.Lock()
		if q.size < typedMost {
			break
		}
		q.mu.Unlock()
		q.waits.Add(1)
		select {
		case <-q.went:
		case <-ctx.Done():
		}
		q.waits.Add(1)
		if ctx.Err() != nil {
			return false
		}
	}
	q.keys = append(q.keys, all...)
	for _, k := range all {
		q.size += len(k.text)
	}
	q.mu.Unlock()
	poke(q.came)
	return true
}

// drop forgets the text that waits. What has begun to go in as a paste still ends.
func (q *typist) drop() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.forget()
}

// forget is drop, with mu held.
func (q *typist) forget() {
	var dropped []byte
	q.keys = slices.DeleteFunc(q.keys, func(k stroke) bool { dropped = append(dropped, k.text...); return k.do == nil })
	q.size = 0
	// Without its end, the program would take all that is typed after it for more of the paste, also
	// Ctrl-C.
	if ends := bytes.Index(dropped, pasteEnds); ends >= 0 && !bytes.Contains(dropped[:ends], pasteBegins) {
		q.keys = append(q.keys, stroke{text: pasteEnds})
		q.size = len(pasteEnds)
	}
}

// finish waits until what was read of a stream that has ended is typed as well, for someone who
// types a line and closes the page. What a device has not taken by then is dropped. done is closed
// when run returns.
func (q *typist) finish(done <-chan struct{}, most time.Duration) {
	q.mu.Lock()
	q.over = true
	q.mu.Unlock()
	poke(q.came)
	select {
	case <-done:
	case <-time.After(most):
	}
	q.drop()
	select {
	case <-done:
	case <-time.After(most / 10):
	}
	q.mu.Lock()
	q.keys, q.size = nil, 0
	q.mu.Unlock()
}

// run types what is added until ctx ends, or all is typed and nothing more comes.
func (q *typist) run(ctx context.Context) {
	for ctx.Err() == nil {
		q.mu.Lock()
		if len(q.keys) == 0 {
			over := q.over
			q.mu.Unlock()
			if over {
				return
			}
			select {
			case <-q.came:
			case <-ctx.Done():
			}
			continue
		}
		k := q.keys[0]
		q.keys, q.size = q.keys[1:], q.size-len(k.text)
		q.mu.Unlock()
		poke(q.went)
		if k.do != nil {
			k.do()
		} else {
			q.text(k.text)
		}
	}
}
