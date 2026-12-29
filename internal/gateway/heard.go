package gateway

import (
	"net"
	"sync/atomic"
	"time"
)

// awaitMost is how many times as long as an answer may take it is waited for while the line is busy: a minute.
const awaitMost = 6

// Heard is a connection that knows when something came over it last. On a slow line that carries much an answer waits
// behind that, and whoever sends it is there.
type Heard struct {
	net.Conn
	began time.Time
	// last is when that was, since began.
	last atomic.Int64
}

// Hear has a connection noted what comes over it.
func Hear(c net.Conn) *Heard { return &Heard{Conn: c, began: time.Now()} }

func (h *Heard) Read(b []byte) (int, error) {
	n, err := h.Conn.Read(b)
	if n > 0 {
		h.last.Store(int64(time.Since(h.began)))
	}
	return n, err
}

// Await waits until something is there or gone, and says whether it was neither: nothing at all came for as long as an
// answer may take, or much else for a minute and no answer.
func (h *Heard) Await(there, gone <-chan struct{}, silent time.Duration) (late bool) {
	asked := time.Since(h.began)
	t := time.NewTimer(silent)
	defer t.Stop()
	for {
		select {
		case <-there:
			return false
		case <-gone:
			return false
		case <-t.C:
		}
		now := time.Since(h.began)
		left := silent - (now - max(asked, time.Duration(h.last.Load())))
		if left <= 0 || now-asked >= awaitMost*silent {
			return true
		}
		t.Reset(left)
	}
}
