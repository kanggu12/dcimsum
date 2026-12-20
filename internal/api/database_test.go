package api

import (
	"context"
	"io"
	"net"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// relay stands between the tests and the database's server, to be cut like a network.
type relay struct {
	mu    sync.Mutex
	to    string
	cut   bool
	conns []net.Conn
}

// newRelay is the relay, and the address of the database through it.
func newRelay(t *testing.T, where string) (*relay, string) {
	t.Helper()
	u, err := url.Parse(where)
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r := &relay{to: u.Host}
	t.Cleanup(func() { l.Close(); r.set(true) })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go r.pass(c)
		}
	}()
	u.Host = l.Addr().String()
	return r, u.String()
}

func (r *relay) pass(c net.Conn) {
	defer c.Close()
	r.mu.Lock()
	if r.cut {
		r.mu.Unlock()
		return
	}
	d, err := net.Dial("tcp", r.to)
	if err != nil {
		r.mu.Unlock()
		return
	}
	r.conns = append(r.conns, c, d)
	r.mu.Unlock()
	defer d.Close()
	go func() { io.Copy(d, c); d.Close() }()
	io.Copy(c, d)
}

// set cuts the way to the server, with every connection there is, or opens it again.
func (r *relay) set(cut bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cut = cut
	if cut {
		for _, c := range r.conns {
			c.Close()
		}
		r.conns = nil
	}
}

// While the database's server is away, every request says so in words for people and for programs,
// and the server goes on by itself when it is back.
func TestDatabaseGone(t *testing.T) {
	if !storetest.Server() {
		t.Skip("takes a database server")
	}
	dir := t.TempDir()
	way, where := newRelay(t, storetest.Where(t, filepath.Join(dir, "dcimsum.db")))
	e := newEnvOn(t, dir, where)
	a := e.setup()
	a.do("POST", "/sites", map[string]any{"name": "Main"}).want(t, 201)

	way.set(true)
	for _, c := range []struct {
		method, path string
		body         any
	}{{"GET", "/sites", nil}, {"POST", "/sites", map[string]any{"name": "Annex"}}, {"GET", "/devices", nil}} {
		r := a.do(c.method, c.path, c.body).want(t, 503, "database_gone")
		if r.header.Get("Retry-After") == "" || strings.Contains(string(r.raw), "127.0.0.1") {
			t.Errorf("%s %s: %v %s", c.method, c.path, r.header, r.raw)
		}
	}
	if err := e.srv.writable(context.Background()); !store.Gone(err) {
		t.Errorf("the health check: %T %[1]v", err)
	}
	if r := e.client().do("GET", "/health", nil).want(t, 503); r.body["database"] != "does not answer" {
		t.Errorf("the health check: %s", r.raw)
	}

	way.set(false)
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if r := a.do("POST", "/sites", map[string]any{"name": "Annex"}); r.status == 201 {
			break
		} else if time.Now().After(end) {
			t.Fatalf("once it was back: %d %s", r.status, r.raw)
		}
	}
	if l := a.do("GET", "/sites", nil).want(t, 200).body["items"].([]any); len(l) != 2 {
		t.Errorf("sites: %v", l)
	}
}
