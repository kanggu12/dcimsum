package redfish

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// syncBuffer is a log the reader's goroutines may write to.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// The BMC opens a session and the answer to the login never arrives. The session cannot be
// named, so it cannot be closed; the read fails and the log says a session may be left.
func TestLoginAnswerLost(t *testing.T) {
	f := newFixture(t, "catfish.json")
	f.hook = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPost || r.URL.Path != sessionsPath {
			return false
		}
		// The session is made, and the connection drops before the answer.
		f.login(httptest.NewRecorder(), r)
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			conn.Close()
		}
		return true
	}
	var log syncBuffer
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err := New(slog.New(slog.NewTextHandler(&log, nil))).Read(ctx, f.target(), collect.Status)
	if err == nil {
		t.Fatal("a read whose login got no answer worked")
	}
	if !strings.Contains(log.String(), "may keep a session") {
		t.Fatalf("nothing in the log about the session left on the BMC:\n%s", log.String())
	}
}
