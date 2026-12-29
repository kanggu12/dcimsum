package site

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/gateway"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
	"github.com/kanggu12/dcimsum/internal/udptest"
)

// front is a server with a hub, as the API has it, behind a line that a test can cut.
type front struct {
	t    *testing.T
	st   *store.Store
	hub  *gateway.Hub
	id   int64
	line *line
	// pages are what the server answers with.
	pages http.Handler
	// hash is that of the token there is, which the API would look at.
	mu   sync.Mutex
	hash string
	stop func()
}

// line is a TCP proxy: cut, it passes nothing on and says nothing of it, as a firewall that has forgotten a connection
// does; broken, it closes what goes over it.
type line struct {
	ln    net.Listener
	to    string
	mu    sync.Mutex
	conns []net.Conn
	cut   bool
	shut  bool
	// slow is how many bytes go over it in a second, 0 for as many as come.
	slow int
}

func newLine(t *testing.T, to string) *line {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l := &line{ln: ln, to: to}
	t.Cleanup(func() { ln.Close(); l.end() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			l.mu.Lock()
			shut := l.shut
			l.mu.Unlock()
			if shut {
				c.Close()
				continue
			}
			d, err := net.Dial("tcp", to)
			if err != nil {
				c.Close()
				continue
			}
			l.mu.Lock()
			l.conns = append(l.conns, c, d)
			l.mu.Unlock()
			go l.pass(c, d)
			go l.pass(d, c)
		}
	}()
	return l
}

func (l *line) pass(to, from net.Conn) {
	b := make([]byte, 32<<10)
	for {
		n, err := from.Read(b)
		for {
			l.mu.Lock()
			cut, slow := l.cut, l.slow
			l.mu.Unlock()
			if !cut {
				if slow > 0 {
					time.Sleep(time.Duration(n) * time.Second / time.Duration(slow))
				}
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if n > 0 {
			if _, werr := to.Write(b[:n]); werr != nil {
				err = werr
			}
		}
		if err != nil {
			to.Close()
			from.Close()
			return
		}
	}
}

// silence cuts the line without a word, or lets it go on.
func (l *line) silence(cut bool) { l.mu.Lock(); l.cut = cut; l.mu.Unlock() }

// close has nobody connect any more, and breaks what there is; open lets them again.
func (l *line) close() { l.mu.Lock(); l.shut = true; l.mu.Unlock(); l.end() }
func (l *line) open()  { l.mu.Lock(); l.shut = false; l.mu.Unlock() }
func (l *line) end() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, c := range l.conns {
		c.Close()
	}
	l.conns = nil
}

// newFront starts a server with a gateway on record. before is run with the hub before it is.
func newFront(t *testing.T, before func(f *front)) *front {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, storetest.Where(t, filepath.Join(t.TempDir(), "dcimsum.db")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	f := &front{t: t, st: st, hash: "hash"}
	if err := st.Write(ctx, func(tx *sql.Tx) (err error) {
		if f.id, err = st.CreateGateway(ctx, tx, &model.GatewayInput{Name: "Busan"}); err != nil {
			return err
		}
		return st.SetGatewayToken(ctx, tx, f.id, "prefix", "hash")
	}); err != nil {
		t.Fatal(err)
	}
	f.begin(before)
	f.pages = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		hash, hub := f.hash, f.hub
		f.mu.Unlock()
		if r.URL.Path != "/api/v1/gateway/link" || r.Header.Get("Authorization") != "Bearer token of "+hash {
			// As the API says it.
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"status":401,"title":"Unauthorized","detail":"This is not the token of a gateway, or it was replaced.","code":"unauthorized"}`)
			return
		}
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{gateway.Protocol}})
		if err != nil {
			return
		}
		defer c.CloseNow()
		from := cmp.Or(r.Header.Get("Test-From"), "203.0.113.9")
		hub.Serve(r.Context(), f.id, hash, from, websocket.NetConn(r.Context(), c, websocket.MessageBinary))
	})
	ts := httptest.NewServer(f.pages)
	f.line = newLine(t, ts.Listener.Addr().String())
	t.Cleanup(ts.Close)
	t.Cleanup(func() { f.stop() })
	return f
}

// begin starts what the gateways connect to, on the database that there is: once more after stop it is a server that was
// started again.
func (f *front) begin(before func(f *front)) {
	hub := gateway.NewHub(gateway.Options{Store: f.st, Log: storetest.Log(f.t), Version: "test"})
	hub.Quicken(100*time.Millisecond, 400*time.Millisecond, 50*time.Millisecond)
	f.mu.Lock()
	f.hub = hub
	f.mu.Unlock()
	if before != nil {
		before(f)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ran := make(chan struct{})
	go func() { defer close(ran); hub.Run(ctx) }()
	f.stop = sync.OnceFunc(func() { cancel(); <-ran })
}

// site starts a gateway that connects to the server and to this machine, for its devices.
func (f *front) site(change func(s *site)) *site {
	f.t.Helper()
	s, err := newSite(Options{Servers: []string{"http://" + f.line.ln.Addr().String()}, Insecure: true, Token: func() (string, error) { return "token of hash", nil }, Version: "test", Log: storetest.Log(f.t)})
	if err != nil {
		f.t.Fatal(err)
	}
	s.ping, s.silent, s.first, s.within = 100*time.Millisecond, 400*time.Millisecond, 50*time.Millisecond, 2*time.Second
	s.policy.lets = func(ip netip.Addr) bool { return ip.IsLoopback() }
	if change != nil {
		change(s)
	}
	return s
}

// run runs a gateway until the test ends, or the function it gives is called.
func (f *front) run(s *site) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		go s.keep.run(ctx)
		s.connect(ctx)
	}()
	stop = sync.OnceFunc(func() { cancel(); <-done; s.keep.close(); s.kept.close() })
	f.t.Cleanup(stop)
	return stop
}

// until waits for something to be so.
func until(t *testing.T, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); !is(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("not within 15 seconds: %s", what)
		}
	}
}

func (f *front) linked() bool { yes, _, _ := f.hub.Linked(f.id); return yes }

func (f *front) state() *model.Gateway {
	f.t.Helper()
	v, err := f.st.GetGateway(context.Background(), f.st.Read(), f.id)
	if err != nil {
		f.t.Fatal(err)
	}
	return v
}

// echo is a TCP service that sends back what it gets, and ends when that does.
func echo(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				io.Copy(c, c)
			}()
		}
	}()
	return ln.Addr().String()
}

// A TCP connection from a gateway carries what a straight one does, to its end in either direction, and one that nobody
// reads holds up no other.
func TestTCP(t *testing.T) {
	// How soon either end takes the other for gone is not what this is about.
	f := newFront(t, func(f *front) { f.hub.Quicken(100*time.Millisecond, 10*time.Second, 50*time.Millisecond) })
	f.run(f.site(func(s *site) { s.silent = 10 * time.Second }))
	until(t, "the gateway is connected", f.linked)
	g := f.hub.Gateway(f.id, "Busan")
	to := echo(t)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	// One that is written to and never read from, until its window is full.
	stuck, err := g.Dial(ctx, "tcp", to)
	if err != nil {
		t.Fatal(err)
	}
	go io.Copy(stuck, io.LimitReader(rand.Reader, 64<<20))
	time.Sleep(200 * time.Millisecond)

	var all sync.WaitGroup
	for range 8 {
		all.Go(func() {
			c, err := g.Dial(ctx, "tcp", to)
			if err != nil {
				t.Error(err)
				return
			}
			defer c.Close()
			sent := make([]byte, 5<<20)
			rand.Read(sent)
			go func() {
				c.Write(sent)
				c.(interface{ CloseWrite() error }).CloseWrite()
			}()
			if got, err := io.ReadAll(c); err != nil || !bytes.Equal(got, sent) {
				t.Errorf("%d bytes of %d came back: %v", len(got), len(sent), err)
			}
		})
	}
	all.Wait()
	until(t, "one connection is open", func() bool { return f.state().Connections == 1 })
	stuck.Close()
	until(t, "none is", func() bool { return f.state().Connections == 0 })
}

// On a slow line that is full of what a device says the gateway's own answers wait behind that. It is there all the same,
// and all of it arrives.
func TestSlowLine(t *testing.T) {
	f := newFront(t, func(f *front) { f.hub.Quicken(100*time.Millisecond, time.Second, 50*time.Millisecond) })
	f.run(f.site(func(s *site) { s.silent = time.Second }))
	until(t, "the gateway is connected", f.linked)
	f.line.mu.Lock()
	f.line.slow = 512 << 10
	f.line.mu.Unlock()
	c, err := f.hub.Gateway(f.id, "Busan").Dial(t.Context(), "tcp", echo(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	sent := make([]byte, 2<<20)
	rand.Read(sent)
	go func() {
		c.Write(sent)
		c.(interface{ CloseWrite() error }).CloseWrite()
	}()
	if got, err := io.ReadAll(c); err != nil || !bytes.Equal(got, sent) {
		t.Errorf("%d bytes of %d came back: %v", len(got), len(sent), err)
	}
}

// When the line to the gateway breaks, what a device was saying is cut short, and that is no end of it.
func TestLineBreaksInBetween(t *testing.T) {
	f := newFront(t, nil)
	f.run(f.site(nil))
	until(t, "the gateway is connected", f.linked)
	c, err := f.hub.Gateway(f.id, "Busan").Dial(t.Context(), "tcp", echo(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Write([]byte("the first half"))
	b := make([]byte, 100)
	if n, err := c.Read(b); err != nil || string(b[:n]) != "the first half" {
		t.Fatalf("%q: %v", b[:n], err)
	}
	f.line.close()
	if n, err := c.Read(b); n != 0 || err == nil || err == io.EOF || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("%d bytes, and %v", n, err)
	}
}

// The errors of a connection from a gateway are those of one from here, so that whoever asks for it tells a machine that
// is off from a service that is.
func TestFailuresAreAsFromHere(t *testing.T) {
	f := newFront(t, nil)
	f.run(f.site(func(s *site) {
		// The gateway runs on 192.0.2.5.
		s.policy.own = here
		s.policy.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
			if host == "itself.example" {
				return []netip.Addr{netip.MustParseAddr("192.0.2.5"), netip.MustParseAddr("169.254.169.254")}, nil
			}
			return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		}
	}))
	until(t, "the gateway is connected", f.linked)
	g := f.hub.Gateway(f.id, "Busan")
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := ln.Addr().String()
	ln.Close()
	if _, err := g.Dial(t.Context(), "tcp", closed); !errors.Is(err, syscall.ECONNREFUSED) {
		t.Errorf("a port that nothing listens on: %v", err)
	}
	var dns *net.DNSError
	if _, err := g.Dial(t.Context(), "tcp", "nobody.example:22"); !errors.As(err, &dns) || !dns.IsNotFound {
		t.Errorf("a name that there is not: %v", err)
	}
	for _, to := range []string{"192.0.2.7:22", "192.0.2.5:22", "itself.example:80", "169.254.169.254:80", "[fe80::1]:22", "8.8.8.8:53"} {
		for _, network := range []string{"tcp", "udp"} {
			_, err := g.Dial(t.Context(), network, to)
			var ce *collect.Error
			// Its own machine is told apart, as no --allow opens that.
			want := collect.GatewayRefused
			if strings.HasPrefix(to, "itself") || strings.HasPrefix(to, "192.0.2.5:") {
				want = collect.GatewayItself
			}
			if !errors.As(err, &ce) || ce.Class != want || !strings.Contains(ce.Detail, "Busan does not go to") {
				t.Errorf("%s %s: %v (%s)", network, to, err, collect.ClassOf(err))
			}
		}
	}
	// One that does not answer is given up by whoever asks.
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	full := unanswering(t)
	if _, err := g.Dial(ctx, "tcp", full); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("one that does not answer: %v", err)
	}
	if list, err := g.Lookup(t.Context(), "nobody.example"); err == nil || len(list) != 0 {
		t.Errorf("%v %v", list, err)
	}
	if _, err := f.hub.Gateway(999, "Daegu").Dial(t.Context(), "tcp", closed); collect.ClassOf(err) != collect.GatewayOffline {
		t.Errorf("a gateway that is not connected: %v", err)
	}
}

// unanswering is an address where a connection is neither made nor refused: a listener whose queue is full.
func unanswering(t *testing.T) string {
	t.Helper()
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Close(fd) })
	if err := errors.Join(syscall.Bind(fd, &syscall.SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}}), syscall.Listen(fd, 0)); err != nil {
		t.Fatal(err)
	}
	sa, _ := syscall.Getsockname(fd)
	at := fmt.Sprintf("127.0.0.1:%d", sa.(*syscall.SockaddrInet4).Port)
	for range 3 {
		go net.DialTimeout("tcp", at, 10*time.Second)
	}
	time.Sleep(200 * time.Millisecond)
	return at
}

// Each packet of a UDP socket is one at the other end, whatever its size, also when the network loses some and has others
// overtake them, and a port that is closed is heard of.
func TestUDP(t *testing.T) {
	f := newFront(t, nil)
	f.run(f.site(nil))
	until(t, "the gateway is connected", f.linked)
	g := f.hub.Gateway(f.id, "Busan")
	pc := udptest.Listen(t)
	go func() {
		// Every fifth is lost, and every third comes after the one that follows it.
		var held []byte
		b := make([]byte, 65536)
		for i := 1; ; i++ {
			n, from, err := pc.ReadFrom(b)
			if err != nil {
				return
			}
			p := bytes.Clone(b[:n])
			switch {
			case i%5 == 0:
			case i%3 == 0:
				held = p
			default:
				pc.WriteTo(p, from)
				if held != nil {
					pc.WriteTo(held, from)
					held = nil
				}
			}
		}
	}()
	c, err := g.Dial(t.Context(), "udp", pc.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	sizes := []int{0, 1, 2, 100, 1400, 1472, 1500, 9000, 40000, 65507, 3, 5, 7, 1000, 1001}
	want := map[string]bool{}
	for i, n := range sizes {
		p := make([]byte, n)
		rand.Read(p)
		if (i+1)%5 != 0 {
			want[string(p)] = true
		}
		if m, err := c.Write(p); err != nil || m != n {
			t.Fatal(m, err)
		}
	}
	buf := make([]byte, 65536)
	for range len(want) {
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		n, err := c.Read(buf)
		if err != nil {
			t.Fatalf("%d of the packets did not come: %v", len(want), err)
		}
		if !want[string(buf[:n])] {
			t.Errorf("a packet of %d bytes that nobody sent", n)
		}
		delete(want, string(buf[:n]))
	}
	// A deadline is that of a socket, and the connection is of use after it.
	c.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
	var ne net.Error
	if _, err := c.Read(buf); !errors.As(err, &ne) || !ne.Timeout() || !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("after the deadline: %v", err)
	}
	// It is that of the reads: whoever listens with a short one after the other writes meanwhile, as a serial port does.
	if _, err := c.Write([]byte("still")); err != nil {
		t.Errorf("a write after the deadline of a read: %v", err)
	}
	c.SetDeadline(time.Time{})
	c.Write([]byte("there"))
	c.Write([]byte("too"))
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Read(buf); err != nil {
		t.Error(err)
	}
	// What does not fit into what is read into is lost, and the next one begins with its own first byte.
	pc2 := udptest.Listen(t)
	at := pc2.LocalAddr().String()
	pc2.Close()
	r, err := g.Dial(t.Context(), "udp", at)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	r.Write([]byte("x"))
	r.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := r.Read(buf); !errors.Is(err, syscall.ECONNREFUSED) {
		t.Errorf("a port that nothing listens on: %v", err)
	}
	c.Close()
	if _, err := c.Read(buf); !errors.Is(err, net.ErrClosed) {
		t.Errorf("after it was closed: %v", err)
	}
}

// A line that is cut without a word is noticed at both ends, what went over it ends, and the gateway is back by itself.
func TestCut(t *testing.T) {
	f := newFront(t, nil)
	f.run(f.site(nil))
	until(t, "the gateway is connected and that is written down", func() bool { return f.state().Linked })
	first := f.state()
	if !first.Linked || first.Address != "203.0.113.9" || first.Program != "test" || first.Links != 1 || first.LostAt != nil || !first.ReadsThere || len(first.Networks) != 4 {
		t.Errorf("%+v", first)
	}
	g := f.hub.Gateway(f.id, "Busan")
	to := echo(t)
	c, err := g.Dial(t.Context(), "tcp", to)
	if err != nil {
		t.Fatal(err)
	}
	lost := g.Watch()
	if lost() {
		t.Error("the gateway is said to be lost while it is there")
	}
	lost = g.Watch()
	f.line.silence(true)
	began := time.Now()
	if !lost() {
		t.Error("the gateway is said to be there while the line is cut")
	}
	until(t, "the gateway is not connected", func() bool { return !f.linked() })
	if took := time.Since(began); took > 3*time.Second {
		t.Errorf("noticed after %s", took)
	}
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Error("the connection goes on")
	}
	until(t, "it is written down", func() bool { return !f.state().Linked })
	if s := f.state(); s.LostWhy != model.GatewaySilent || s.LostAt == nil || s.Links != 0 || s.Address == "" {
		t.Errorf("%+v", s)
	}
	f.line.silence(false)
	until(t, "the gateway is back", f.linked)
	until(t, "it is written down", func() bool { return f.state().Linked })
	if _, _, away := f.hub.Linked(f.id); away <= 0 {
		t.Errorf("it was away for %s", away)
	}
	if c, err := g.Dial(t.Context(), "tcp", to); err != nil {
		t.Error(err)
	} else {
		c.Close()
	}
}

// Of two programs with one token the first is connected through, and the second as soon as the first is gone. A program
// that is stopped says so.
func TestTwoPrograms(t *testing.T) {
	f := newFront(t, nil)
	stop := f.run(f.site(func(s *site) { s.o.Version = "one" }))
	until(t, "the first is connected", f.linked)
	f.run(f.site(func(s *site) { s.o.Version = "test" }))
	until(t, "both are", func() bool { return f.state().Links == 2 })
	if s := f.state(); s.Program != "one" || s.ReadsThere || s.ReadsNot != model.GatewayOtherVersion {
		t.Errorf("%+v", s)
	}
	g := f.hub.Gateway(f.id, "Busan")
	if g.Reader != nil {
		t.Error("readings are made at one of another version")
	}
	to := echo(t)
	since := f.hub.Since(f.id)
	stop()
	// At once, without a moment in which there is none.
	c, err := g.Dial(t.Context(), "tcp", to)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	until(t, "the second one is shown", func() bool { s := f.state(); return s.Links == 1 && s.Program == "test" && s.Linked })
	if f.hub.Gateway(f.id, "Busan").Reader == nil {
		t.Error("no readings are made at the one of the same version")
	}
	if !f.hub.Since(f.id).After(since) {
		t.Error("nobody can tell that connections go through another program")
	}
}

// Stopped, a gateway says so, and with another token the connection of the one before ends.
func TestHowItEnds(t *testing.T) {
	f := newFront(t, nil)
	s := f.site(nil)
	stop := f.run(s)
	until(t, "the gateway is connected, as it knows itself", func() bool { s.keep.mu.Lock(); defer s.keep.mu.Unlock(); return s.keep.cut.IsZero() })
	until(t, "that is written down", func() bool { return f.state().Linked })
	stop()
	until(t, "it is not any more", func() bool { return !f.state().Linked })
	if s := f.state(); s.LostWhy != model.GatewayClosed {
		t.Errorf("%q", s.LostWhy)
	}

	f.run(f.site(nil))
	until(t, "it is connected again", func() bool { return f.state().Linked })
	if err := f.st.Write(t.Context(), func(tx *sql.Tx) error { return f.st.SetGatewayToken(t.Context(), tx, f.id, "other", "another") }); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.hash = "another"
	f.mu.Unlock()
	// Without a word to this server, as when it is another one that was asked for it.
	until(t, "the one with the token before is cut off", func() bool { return !f.state().Linked })
	if s := f.state(); s.LostWhy != model.GatewayToken {
		t.Errorf("%q", s.LostWhy)
	}
	time.Sleep(300 * time.Millisecond)
	if f.linked() {
		t.Error("it is let in with the token before")
	}
}

// The server stops: the gateways are let go, and that is written down for the next one.
func TestServerStops(t *testing.T) {
	f := newFront(t, nil)
	f.run(f.site(nil))
	until(t, "the gateway is connected", func() bool { return f.state().Linked })
	f.stop()
	if s := f.state(); s.Linked || s.LostWhy != model.GatewayServer {
		t.Errorf("%+v", s)
	}
}

// A gateway that is started again before its last connection is known to be gone takes its place.
func TestTheSameProgramAgain(t *testing.T) {
	f := newFront(t, func(f *front) { f.hub.Quicken(time.Hour, time.Hour, 50*time.Millisecond) })
	// Where the first server does not answer, the next one is tried.
	other := newLine(t, f.line.to)
	f.run(f.site(func(s *site) { s.o.Servers = append(s.o.Servers, "http://"+other.ln.Addr().String()) }))
	until(t, "the gateway is connected", f.linked)
	// It hears nothing any more and connects over another line; the server still has the one before.
	f.line.silence(true)
	until(t, "the new connection is used", func() bool {
		c, err := func() (net.Conn, error) {
			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancel()
			return f.hub.Gateway(f.id, "Busan").Dial(ctx, "tcp", echo(t))
		}()
		if err == nil {
			c.Close()
		}
		return err == nil
	})
	until(t, "there is one", func() bool { return f.state().Links == 1 })
}

// The address of a server that is not encrypted is refused, and so is one that is none.
func TestCheckServer(t *testing.T) {
	for address, ok := range map[string]bool{"https://dcim.example.com": true, "https://example.com/dcim": true, "http://dcim.example.com": false, "dcim.example.com": false, "ftp://x": false, "https://u:p@x": false, "": false} {
		if err := CheckServer(address, false); (err == nil) != ok {
			t.Errorf("%q: %v", address, err)
		}
	}
	if err := CheckServer("http://10.0.0.1:8740", true); err != nil {
		t.Error(err)
	}
	if _, err := newSite(Options{Servers: []string{"http://x"}, Log: slog.New(slog.DiscardHandler)}); err == nil {
		t.Error("it starts with a server that is not encrypted")
	}
}

// Over TLS the certificate of the server is checked: one that nobody vouches for is refused before the token is sent, and
// one of an authority that was named is taken. A server that sends on elsewhere is not followed there with the token.
func TestCertificate(t *testing.T) {
	f := newFront(t, nil)
	var seen atomic.Int32
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Add(1)
		f.pages.ServeHTTP(w, r)
	}))
	ts.Config.ErrorLog = log.New(io.Discard, "", 0)
	ts.StartTLS()
	t.Cleanup(ts.Close)
	with := func(server, ca string) error {
		s, err := newSite(Options{Servers: []string{server}, CA: ca, Insecure: true, Token: func() (string, error) { return "token of hash", nil }, Log: storetest.Log(t)})
		if err != nil {
			t.Fatal(err)
		}
		s.within = 2 * time.Second
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		linked, err := s.link(ctx, server)
		if linked {
			return nil
		}
		return err
	}
	if err := with(ts.URL, ""); err == nil || !strings.Contains(err.Error(), "certificate") || !strings.Contains(err.Error(), "--ca-file") || seen.Load() != 0 {
		t.Errorf("a certificate that nobody vouches for: %v, asked %d times", err, seen.Load())
	}
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ts.Certificate().Raw})
	if err := with(ts.URL, string(ca)); err != nil {
		t.Errorf("one that was named: %v", err)
	}
	asked := seen.Load()
	on := httptest.NewServer(http.RedirectHandler(ts.URL+"/api/v1/gateway/link", http.StatusTemporaryRedirect))
	t.Cleanup(on.Close)
	// The address that it gives is one to give to --server.
	if err := with(on.URL, string(ca)); err == nil || !strings.Contains(err.Error(), "sends on to") || !strings.Contains(err.Error(), ts.URL) || strings.Contains(err.Error(), "/api/") || seen.Load() != asked {
		t.Errorf("a server that sends on: %v", err)
	}
	below := httptest.NewServer(http.RedirectHandler("/dcim/api/v1/gateway/link?from=here", http.StatusMovedPermanently))
	t.Cleanup(below.Close)
	if err := with(below.URL, ""); err == nil || !strings.Contains(err.Error(), below.URL+`/dcim"`) {
		t.Errorf("one that sends on to a folder of its own: %v", err)
	}
	// What is in front of dcimsum took the word away that this is a WebSocket. dcimsum answers that, and does not know why.
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusUpgradeRequired)
		io.WriteString(w, `{"status":426,"detail":"This is a WebSocket, for dcimsum gateway.","code":"bad_request"}`)
	}))
	t.Cleanup(proxy.Close)
	if err := with(proxy.URL, ""); err == nil || !strings.Contains(err.Error(), "what is in front of dcimsum does not pass on WebSockets") || strings.Contains(err.Error(), "This is a WebSocket") {
		t.Errorf("a proxy that passes no WebSockets on: %v", err)
	}
	// What is no dcimsum says so.
	other := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(other.Close)
	if err := with(other.URL, ""); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("another program: %v", err)
	}
	f.mu.Lock()
	f.hash = "another"
	f.mu.Unlock()
	if err := with(ts.URL, string(ca)); !errors.Is(err, errRefused) {
		t.Errorf("a token that is not taken: %v", err)
	}
}
