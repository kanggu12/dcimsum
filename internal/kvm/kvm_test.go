package kvm

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/kanggu12/dcimsum/internal/collect"
)

// blue is the colour of the lab's screen, lab/kvm.
var blue = color.NRGBA{0x2f, 0x6f, 0x9f, 0xff}

func screen() image.Image {
	pic := image.NewNRGBA(image.Rect(0, 0, 64, 48))
	for i := range pic.Pix {
		pic.Pix[i] = []byte{blue.R, blue.G, blue.B, blue.A}[i%4]
	}
	return pic
}

// viewer is a browser's side of RFB, enough to see a picture: it signs in to what Offer says,
// asks for 32-bit pixels, little-endian, red at the bottom as noVNC does, and reads the screen.
type viewer struct {
	t *testing.T
	c io.ReadWriter
	w int
	h int
}

func (v *viewer) begin() {
	v.t.Helper()
	line := make([]byte, 12)
	if _, err := io.ReadFull(v.c, line); err != nil || string(line) != "RFB 003.008\n" {
		v.t.Fatalf("version %q %v", line, err)
	}
	io.WriteString(v.c, "RFB 003.008\n")
	types := make([]byte, 2)
	io.ReadFull(v.c, types)
	if types[0] != 1 || types[1] != secNone {
		v.t.Fatalf("types %v", types)
	}
	v.c.Write([]byte{secNone})
	var result uint32
	binary.Read(v.c, binary.BigEndian, &result)
	if result != 0 {
		v.t.Fatalf("result %d", result)
	}
	// Shared.
	v.c.Write([]byte{1})
	head := make([]byte, 24)
	if _, err := io.ReadFull(v.c, head); err != nil {
		v.t.Fatal(err)
	}
	v.w, v.h = int(binary.BigEndian.Uint16(head)), int(binary.BigEndian.Uint16(head[2:]))
	name := make([]byte, binary.BigEndian.Uint32(head[20:]))
	io.ReadFull(v.c, name)
	f := format{bits: 32, depth: 24, trueColor: true, redMax: 255, greenMax: 255, blueMax: 255, redShift: 0, greenShift: 8, blueShift: 16}
	v.c.Write(append([]byte{msgSetPixelFormat, 0, 0, 0}, f.bytes()...))
	v.c.Write([]byte{msgSetEncodings, 0, 0, 1, 0, 0, 0, 0})
}

// look asks for the whole screen and gives the colour of its middle.
func (v *viewer) look() color.NRGBA {
	v.t.Helper()
	req := []byte{msgUpdateRequest, 0, 0, 0, 0, 0}
	req = binary.BigEndian.AppendUint16(req, uint16(v.w))
	req = binary.BigEndian.AppendUint16(req, uint16(v.h))
	v.c.Write(req)
	head := make([]byte, 16)
	if _, err := io.ReadFull(v.c, head); err != nil {
		v.t.Fatal(err)
	}
	w, h := int(binary.BigEndian.Uint16(head[8:])), int(binary.BigEndian.Uint16(head[10:]))
	px := make([]byte, w*h*4)
	if _, err := io.ReadFull(v.c, px); err != nil {
		v.t.Fatal(err)
	}
	at := ((h/2)*w + w/2) * 4
	return color.NRGBA{px[at], px[at+1], px[at+2], 0xff}
}

// serveVNC gives the address of a VNC server that serves the picture to each connection.
func serveVNC(t *testing.T) (string, int) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				Picture(c, "machine", screen())
			}()
		}
	}()
	a := l.Addr().(*net.TCPAddr)
	return a.IP.String(), a.Port
}

type ends struct {
	mu   sync.Mutex
	list []string
}

func (e *ends) add(_ Screen, why, _ string) {
	e.mu.Lock()
	e.list = append(e.list, why)
	e.mu.Unlock()
}

func (e *ends) get() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.list...)
}

// A console opened over VNC shows the BMC's screen to the browser, is used while keys and the
// pointer come, and ends when it was left idle.
func TestShowAndIdle(t *testing.T) {
	host, port := serveVNC(t)
	var lim Limits
	var ended ends
	m := New(slog.New(slog.DiscardHandler), func() Limits { return lim }, func() {}, ended.add)
	defer m.Close()
	now := time.Now()
	m.now = func() time.Time { return now }
	s, err := m.Open(t.Context(), Screen{DeviceID: 1, Device: "cn001", Way: VNC, Port: port}, Person{1, "ops"}, func(ctx context.Context) (io.ReadWriteCloser, error) {
		return Open(ctx, Target{Way: VNC, Host: host, Port: port})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Take(); err != nil {
		t.Fatal(err)
	}
	if err := s.Take(); !errors.Is(err, ErrTaken) {
		t.Errorf("a second page: %v", err)
	}
	a, b := net.Pipe()
	shown := make(chan string, 1)
	go func() { shown <- s.Show(a) }()
	v := &viewer{t: t, c: b}
	v.begin()
	if got := v.look(); got != blue {
		t.Errorf("the middle is %v", got)
	}
	// A key, in two parts as a network may cut it, and the time moves on.
	now = now.Add(10 * time.Minute)
	b.Write([]byte{msgKey, 1, 0})
	b.Write([]byte{0, 0, 0, 0xff, 0x0d})
	// Asking for the screen again is not using it.
	v.look()
	s.mu.Lock()
	used := s.used
	s.mu.Unlock()
	if !used.Equal(now) {
		t.Errorf("used at %v, not %v", used, now)
	}
	lim.Idle = 5 * time.Minute
	now = now.Add(4 * time.Minute)
	m.look()
	if len(ended.get()) != 0 {
		t.Fatalf("ended while used: %v", ended.get())
	}
	now = now.Add(2 * time.Minute)
	m.look()
	select {
	case why := <-shown:
		if why != Idle {
			t.Errorf("ended %q", why)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the idle console did not end")
	}
	if got := ended.get(); len(got) != 1 || got[0] != Idle {
		t.Errorf("told %v", got)
	}
	if len(m.List(0)) != 0 {
		t.Errorf("still listed: %v", m.List(0))
	}
}

// One that no page takes ends; the limits hold also for many at once; the settings turn them off;
// the BMC's end is told as the device's.
func TestLimitsAndEnds(t *testing.T) {
	host, port := serveVNC(t)
	var lim Limits
	var ended ends
	m := New(slog.New(slog.DiscardHandler), func() Limits { return lim }, func() {}, ended.add)
	defer m.Close()
	now := time.Now()
	var nowMu sync.Mutex
	m.now = func() time.Time { nowMu.Lock(); defer nowMu.Unlock(); return now }
	dial := func(ctx context.Context) (io.ReadWriteCloser, error) {
		return Open(ctx, Target{Way: VNC, Host: host, Port: port})
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	opened, refused := 0, 0
	for range 10 {
		wg.Go(func() {
			_, err := m.Open(t.Context(), Screen{DeviceID: 1}, Person{1, "ops"}, dial)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				opened++
			} else if errors.Is(err, ErrTooMany) {
				refused++
			}
		})
	}
	wg.Wait()
	if opened != maxEach || refused != 10-maxEach {
		t.Errorf("%d opened, %d refused", opened, refused)
	}
	nowMu.Lock()
	now = now.Add(2 * time.Minute)
	nowMu.Unlock()
	m.look()
	if got := ended.get(); len(got) != maxEach || got[0] != Left {
		t.Errorf("not taken: %v", got)
	}
	s, err := m.Open(t.Context(), Screen{DeviceID: 1}, Person{2, "admin"}, dial)
	if err != nil {
		t.Fatal(err)
	}
	lim.Off = true
	m.look()
	if s.Why() != Off {
		t.Errorf("turned off: %q", s.Why())
	}
	if _, err := m.Open(t.Context(), Screen{DeviceID: 1}, Person{2, "admin"}, dial); !errors.Is(err, ErrGone) {
		t.Errorf("opened while off: %v", err)
	}
	lim.Off = false
	// A BMC that closes the connection.
	bmcSide, ours := net.Pipe()
	s, err = m.Open(t.Context(), Screen{DeviceID: 1}, Person{2, "admin"}, func(context.Context) (io.ReadWriteCloser, error) { return ours, nil })
	if err != nil {
		t.Fatal(err)
	}
	s.Take()
	a, b := net.Pipe()
	shown := make(chan string, 1)
	go func() { shown <- s.Show(a) }()
	// The browser's side answers Offer, and then the BMC goes.
	io.ReadFull(b, make([]byte, 12))
	b.Write([]byte("RFB 003.008\n"))
	io.ReadFull(b, make([]byte, 2))
	b.Write([]byte{secNone})
	io.ReadFull(b, make([]byte, 4))
	bmcSide.Close()
	select {
	case why := <-shown:
		if why != ByDevice {
			t.Errorf("ended %q", why)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("did not end with the BMC")
	}
}

// What a person does is found in what the browser sends, whatever it is cut into; a message it does
// not know makes all that follows count.
func TestWatched(t *testing.T) {
	var msgs []byte
	msgs = append(msgs, 1) // ClientInit
	msgs = append(msgs, msgSetPixelFormat)
	msgs = append(msgs, make([]byte, 19)...)
	msgs = append(msgs, msgSetEncodings, 0, 0, 3)
	msgs = append(msgs, make([]byte, 12)...)
	msgs = append(msgs, msgUpdateRequest, 1, 0, 0, 0, 0, 0, 10, 0, 10)
	msgs = append(msgs, msgPointer, 0, 0, 5, 0, 5)
	msgs = append(msgs, msgCutText, 0, 0, 0, 0, 0, 0, 3, 'a', 'b', 'c')
	msgs = append(msgs, msgFence, 0, 0, 0, 0, 0, 0, 0, 2, 9, 9)
	msgs = append(msgs, msgQEMU, qemuExtendedKey, 0, 1, 0, 0, 0, 0x61, 0, 0, 0, 30)
	msgs = append(msgs, msgSetDesktopSize, 0, 0, 0, 0, 0, 1, 0)
	msgs = append(msgs, make([]byte, 16)...)
	msgs = append(msgs, msgUpdateRequest, 1, 0, 0, 0, 0, 0, 10, 0, 10)
	for _, step := range []int{1, 2, 3, 7, len(msgs)} {
		n := 0
		w := &watched{input: func() { n++ }}
		for i := 0; i < len(msgs); i += step {
			w.look(msgs[i:min(i+step, len(msgs))])
		}
		if n != 3 || w.blind {
			t.Errorf("in parts of %d: %d inputs, blind %v", step, n, w.blind)
		}
	}
	n := 0
	w := &watched{input: func() { n++ }}
	w.look([]byte{1, 99, 0, 0})
	w.look([]byte{msgUpdateRequest})
	if n != 2 || !w.blind {
		t.Errorf("unknown: %d, %v", n, w.blind)
	}
}

// OpenBMC's KVM: a websocket at /kvm/0 signed in with the account, with RFB inside that asks for
// no password.
func TestOpenWebSocket(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "root" || p != "0penBmc" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/kvm/0" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"binary"}})
		if err != nil {
			return
		}
		nc := websocket.NetConn(r.Context(), c, websocket.MessageBinary)
		defer nc.Close()
		Picture(nc, "obmc", screen())
	}))
	defer srv.Close()
	a := srv.Listener.Addr().(*net.TCPAddr)
	target := Target{Way: WebSocket, Host: a.IP.String(), Port: a.Port, Username: "root", Password: "0penBmc", TLS: &tls.Config{InsecureSkipVerify: true}}
	conn, err := Open(t.Context(), target)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	// Past the sign-in, the server waits for ClientInit and then says its size.
	conn.Write([]byte{1})
	head := make([]byte, 24)
	if _, err := io.ReadFull(conn, head); err != nil || binary.BigEndian.Uint16(head) != 64 {
		t.Errorf("server init %v %v", head, err)
	}
	target.Password = "wrong"
	if _, err := Open(t.Context(), target); collect.ClassOf(err) != collect.AuthFailed {
		t.Errorf("a wrong password: %v", err)
	}
	// A certificate that is checked and not trusted is no connection.
	target.Password, target.TLS = "0penBmc", &tls.Config{ServerName: "bmc.example"}
	if _, err := Open(t.Context(), target); err == nil {
		t.Error("an untrusted certificate was taken")
	}
}

// A port where nothing listens, and one that takes the connection and says nothing.
func TestOpenFails(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	if _, err := Open(t.Context(), Target{Way: VNC, Host: "127.0.0.1", Port: port}); collect.ClassOf(err) != collect.Unreachable {
		t.Errorf("nothing there: %v", err)
	}
	quiet, _ := net.Listen("tcp", "127.0.0.1:0")
	defer quiet.Close()
	go func() {
		for {
			c, err := quiet.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	p := quiet.Addr().(*net.TCPAddr).Port
	if _, err := Open(ctx, Target{Way: VNC, Host: "127.0.0.1", Port: p}); collect.ClassOf(err) != collect.Timeout {
		t.Errorf("silent: %v", err)
	}
	if _, err := Open(t.Context(), Target{Way: "rdp", Host: "127.0.0.1", Port: p}); collect.ClassOf(err) != collect.NotConfigured {
		t.Errorf("no such way: %v", err)
	}
}
