package sshx

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// shellServer gives one login shell of a kind: it echoes what is typed, and says which terminal it
// was asked for. "exit" ends it, as a person's would.
type shellServer struct {
	*server
	mu     sync.Mutex
	size   string
	breaks int
}

func newShellServer(t *testing.T) *shellServer {
	s := &shellServer{server: newServer(t, "op", "secret")}
	s.with(func() { s.shell = s.run })
	return s
}

func (s *shellServer) run(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer ch.Close()
	term := ""
	for r := range reqs {
		switch r.Type {
		case "pty-req":
			var p struct {
				Term                string
				Cols, Rows, Wpx, Hp uint32
				Modes               string
			}
			ssh.Unmarshal(r.Payload, &p)
			term = fmt.Sprintf("%s %dx%d", p.Term, p.Cols, p.Rows)
			r.Reply(true, nil)
		case "window-change":
			s.mu.Lock()
			s.size = fmt.Sprintf("%dx%d", binary.BigEndian.Uint32(r.Payload), binary.BigEndian.Uint32(r.Payload[4:]))
			s.mu.Unlock()
		case "break":
			s.mu.Lock()
			s.breaks++
			s.mu.Unlock()
			r.Reply(true, nil)
		case "shell":
			r.Reply(true, nil)
			io.WriteString(ch, term+"\r\n$ ")
			io.WriteString(ch.Stderr(), "(motd)")
			go func() {
				line, b := "", make([]byte, 256)
				for {
					n, err := ch.Read(b)
					if err != nil {
						return
					}
					line += string(b[:n])
					io.WriteString(ch, string(b[:n]))
					if strings.HasSuffix(line, "exit\r") {
						io.WriteString(ch, "\r\nlogout\r\n")
						ch.SendRequest("exit-status", false, binary.BigEndian.AppendUint32(nil, 3))
						ch.Close()
						return
					}
				}
			}()
		default:
			r.Reply(false, nil)
		}
	}
}

// readTo reads a terminal until it has printed want.
func readTo(t *testing.T, term collect.Terminal, want string) string {
	t.Helper()
	got := make(chan string, 1)
	go func() {
		var b strings.Builder
		p := make([]byte, 1024)
		for !strings.Contains(b.String(), want) {
			n, err := term.Read(p)
			b.Write(p[:n])
			if err != nil {
				b.WriteString(" [" + err.Error() + "]")
				break
			}
		}
		got <- b.String()
	}()
	select {
	case s := <-got:
		if !strings.Contains(s, want) {
			t.Fatalf("printed %q, without %q", s, want)
		}
		return s
	case <-time.After(30 * time.Second):
		t.Fatalf("%q was not printed", want)
		return ""
	}
}

func TestShell(t *testing.T) {
	s := newShellServer(t)
	c := New()
	defer c.Close()
	term, err := c.Shell(ctx(t), s.target(), newTrust(), collect.Size{Cols: 120, Rows: 40}, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := readTo(t, term, "$ "); !strings.Contains(got, "xterm-256color 120x40") {
		t.Errorf("the terminal it was asked for: %q", got)
	}
	if err := term.Resize(90, 30); err != nil {
		t.Error(err)
	}
	if err := term.Break(ctx(t)); err != nil {
		t.Error(err)
	}
	s.mu.Lock()
	if s.size != "90x30" || s.breaks != 1 {
		t.Errorf("the size became %s, with %d breaks", s.size, s.breaks)
	}
	s.mu.Unlock()
	io.WriteString(term, "exit\r")
	readTo(t, term, "logout")
	// A shell that was left with a failure has ended like any other.
	if _, err := io.ReadAll(term); err != nil {
		t.Errorf("after the end: %v", err)
	}
	for i := 0; s.open.Load() > 0; i++ {
		if i > 500 {
			t.Fatal("the connection stays after the shell has ended")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestShellThroughHops(t *testing.T) {
	s, hop := newShellServer(t), newServer(t, "jump", "j")
	c := New()
	defer c.Close()
	tg := s.target()
	tg.Hops = []collect.Hop{hop.hop()}
	term, err := c.Shell(ctx(t), tg, newTrust(), collect.Size{Cols: 80, Rows: 24}, false)
	if err != nil {
		t.Fatal(err)
	}
	readTo(t, term, "$ ")
	if hop.forwards.Load() != 1 {
		t.Error("it did not go through the jump host")
	}
	term.Close()
	if _, err := term.Read(make([]byte, 1)); err != io.ErrClosedPipe {
		t.Errorf("reading after Close: %v", err)
	}
}

// Shells stay open for hours, and the runs that collect through the same jump host go on beside them.
func TestShellsTakeNoPlaceOfARun(t *testing.T) {
	s, hop := newShellServer(t), newServer(t, "jump", "j")
	c := New()
	defer c.Close()
	c.pool.slots = 1
	tg := s.target()
	tg.Hops = []collect.Hop{hop.hop()}
	for range 3 {
		term, err := c.Shell(ctx(t), tg, newTrust(), collect.Size{Cols: 80, Rows: 24}, false)
		if err != nil {
			t.Fatal(err)
		}
		defer term.Close()
		readTo(t, term, "$ ")
	}
	conn, err := c.Dialer(tg.Hops, newTrust())(ctx(t), "tcp", hostPort(tg.Address, tg.Port))
	if err != nil {
		t.Fatal("a run beside three shells:", err)
	}
	conn.Close()
}

func TestShellRefused(t *testing.T) {
	s := newShellServer(t)
	c := New()
	defer c.Close()
	tg := s.target()
	tg.Auth.Password = "wrong"
	_, err := c.Shell(ctx(t), tg, newTrust(), collect.Size{Cols: 80, Rows: 24}, false)
	wantClass(t, err, collect.AuthFailed)
	// A machine whose key is not the one it had gets no password.
	keys := newTrust()
	c.Shell(ctx(t), s.target(), keys, collect.Size{Cols: 80, Rows: 24}, false)
	other := newShellServer(t)
	s.with(func() { s.key = other.key })
	_, err = c.Shell(ctx(t), s.target(), keys, collect.Size{Cols: 80, Rows: 24}, false)
	wantClass(t, err, collect.HostKeyChanged)
}

func TestShellLost(t *testing.T) {
	s := newShellServer(t)
	// Between the two a wire that is cut without a word: what is sent goes nowhere.
	cut := make(chan struct{})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		a, err := ln.Accept()
		if err != nil {
			return
		}
		b, err := net.Dial("tcp", s.ln.Addr().String())
		if err != nil {
			return
		}
		carry := func(to, from net.Conn) {
			p := make([]byte, 4096)
			for {
				n, err := from.Read(p)
				if err != nil {
					return
				}
				select {
				case <-cut:
				default:
					to.Write(p[:n])
				}
			}
		}
		go carry(a, b)
		go carry(b, a)
	}()
	c := New()
	defer c.Close()
	c.ask = 50 * time.Millisecond
	tg := s.target()
	tg.Port = ln.Addr().(*net.TCPAddr).Port
	term, err := c.Shell(ctx(t), tg, newTrust(), collect.Size{Cols: 80, Rows: 24}, false)
	if err != nil {
		t.Fatal(err)
	}
	readTo(t, term, "$ ")
	close(cut)
	got := readTo(t, term, "[")
	if !strings.Contains(got, errLost.Error()) {
		t.Errorf("a machine that went away: %q", got)
	}
}

// TestShellOld is a server that speaks only what SSH left behind, as the BMCs of ten years ago do.
func TestShellOld(t *testing.T) {
	s := newShellServer(t)
	s.with(func() {
		s.old = func(cfg *ssh.ServerConfig) {
			cfg.KeyExchanges = []string{ssh.InsecureKeyExchangeDH14SHA1}
			cfg.Ciphers = []string{ssh.InsecureCipherAES128CBC}
			cfg.MACs = []string{ssh.HMACSHA1}
		}
	})
	c := New()
	defer c.Close()
	if _, err := c.Shell(ctx(t), s.target(), newTrust(), collect.Size{Cols: 80, Rows: 24}, false); err == nil {
		t.Error("a device that is no BMC was let in with what is not safe any more")
	}
	term, err := c.Shell(ctx(t), s.target(), newTrust(), collect.Size{Cols: 80, Rows: 24}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	readTo(t, term, "$ ")
}
