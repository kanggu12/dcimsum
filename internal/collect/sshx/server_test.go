package sshx

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"regexp"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// server is an SSH server in the test process: it signs people in, answers "sh -s" with what
// reply gives, and forwards direct-tcpip channels, as a jump host does.
type server struct {
	t        *testing.T
	ln       net.Listener
	key      ssh.Signer
	user     string
	password string
	// These settings may change while the server runs (through with):
	// pubKey, when set, is accepted for the user.
	pubKey ssh.PublicKey
	// kbdOnly accepts the password only through keyboard-interactive.
	kbdOnly bool
	// reply makes the output of "sh -s" from what came on stdin.
	reply func(stdin []byte, out, errOut io.Writer) uint32
	// silent accepts connections and never says a word.
	silent bool
	// shell, when set, serves the sessions in the place of "sh -s".
	shell func(ch ssh.Channel, reqs <-chan *ssh.Request)
	// old changes what the server speaks.
	old func(*ssh.ServerConfig)

	conns      atomic.Int32 // TCP connections accepted
	open       atomic.Int32 // SSH connections open now
	forwards   atomic.Int32 // direct-tcpip channels opened
	active     atomic.Int32 // direct-tcpip channels open now
	maxActive  atomic.Int32
	sessions   atomic.Int32 // sessions running now
	maxSess    atomic.Int32
	mu         sync.Mutex
	stdins     [][]byte // what each session got on stdin
	commands   []string // the commands of exec requests
	authFailed atomic.Int32
}

// newServer starts a server for user with password.
func newServer(t *testing.T, user, password string) *server {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	key, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &server{t: t, ln: ln, key: key, user: user, password: password, reply: probeReply("host-x", "root")}
	t.Cleanup(func() { ln.Close() })
	go s.serve()
	return s
}

// addr is the server's address and port.
func (s *server) addr() (string, int) {
	a := s.ln.Addr().(*net.TCPAddr)
	return a.IP.String(), a.Port
}

// nonceRe finds the nonce in the probe's settings.
var nonceRe = regexp.MustCompile(`(?m)^DCIMSUM_NONCE=(\w+)$`)

// probeReply answers as the probe would on a host of that name, with root state root.
func probeReply(host, root string) func([]byte, io.Writer, io.Writer) uint32 {
	return func(stdin []byte, out, _ io.Writer) uint32 {
		n := "0"
		if m := nonceRe.FindSubmatch(stdin); m != nil {
			n = string(m[1])
		}
		fmt.Fprintf(out, "@@dcimsum probe 0 %s@@\nversion=1\nuid=1000\nuser=probe\nroot=%s\n", n, root)
		if host != "" {
			fmt.Fprintf(out, "@@dcimsum hostname 0 %s@@\n%s\n", n, host)
		}
		fmt.Fprintf(out, "@@dcimsum end 0 %s@@\n", n)
		return 0
	}
}

// with changes the server's settings while it runs.
func (s *server) with(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

func (s *server) config() *ssh.ServerConfig {
	s.mu.Lock()
	key, pubKey, kbdOnly := s.key, s.pubKey, s.kbdOnly
	s.mu.Unlock()
	cfg := &ssh.ServerConfig{}
	// As sshd: keyboard-interactive (PAM) or password, each offered only when enabled, and
	// keyboard-interactive always asks before it says no.
	if !kbdOnly {
		cfg.PasswordCallback = func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			if c.User() == s.user && string(pw) == s.password {
				return nil, nil
			}
			s.authFailed.Add(1)
			return nil, fmt.Errorf("no")
		}
	}
	if kbdOnly {
		cfg.KeyboardInteractiveCallback = func(c ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			ans, err := ask("", "", []string{"Password: "}, []bool{false})
			if err == nil && c.User() == s.user && len(ans) == 1 && ans[0] == s.password {
				return nil, nil
			}
			s.authFailed.Add(1)
			return nil, fmt.Errorf("no")
		}
	}
	cfg.PublicKeyCallback = func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if pubKey != nil && c.User() == s.user && bytes.Equal(k.Marshal(), pubKey.Marshal()) {
			return nil, nil
		}
		return nil, fmt.Errorf("no")
	}
	cfg.AddHostKey(key)
	s.with(func() {
		if s.old != nil {
			s.old(cfg)
		}
	})
	return cfg
}

func (s *server) serve() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.conns.Add(1)
		s.mu.Lock()
		silent := s.silent
		s.mu.Unlock()
		if silent {
			// Hold the connection without a word until the client gives up.
			go func() { io.Copy(io.Discard, c); c.Close() }()
			continue
		}
		go s.handle(c)
	}
}

func (s *server) handle(c net.Conn) {
	sc, chans, reqs, err := ssh.NewServerConn(c, s.config())
	if err != nil {
		c.Close()
		return
	}
	s.open.Add(1)
	defer s.open.Add(-1)
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		switch nc.ChannelType() {
		case "session":
			go s.session(nc)
		case "direct-tcpip":
			go s.forward(nc)
		default:
			nc.Reject(ssh.UnknownChannelType, "no")
		}
	}
	sc.Wait()
}

// session runs one exec request.
func (s *server) session(nc ssh.NewChannel) {
	ch, reqs, err := nc.Accept()
	if err != nil {
		return
	}
	defer ch.Close()
	s.mu.Lock()
	shell := s.shell
	s.mu.Unlock()
	if shell != nil {
		shell(ch, reqs)
		return
	}
	for r := range reqs {
		if r.Type != "exec" {
			r.Reply(false, nil)
			continue
		}
		var p struct{ Command string }
		ssh.Unmarshal(r.Payload, &p)
		r.Reply(true, nil)
		n := s.sessions.Add(1)
		for {
			m := s.maxSess.Load()
			if n <= m || s.maxSess.CompareAndSwap(m, n) {
				break
			}
		}
		defer s.sessions.Add(-1)
		stdin, _ := io.ReadAll(ch)
		s.mu.Lock()
		s.stdins = append(s.stdins, stdin)
		s.commands = append(s.commands, p.Command)
		reply := s.reply
		s.mu.Unlock()
		code := reply(stdin, ch, ch.Stderr())
		ch.SendRequest("exit-status", false, binary.BigEndian.AppendUint32(nil, code))
		return
	}
}

// forward opens a direct-tcpip channel, as sshd's AllowTcpForwarding does.
func (s *server) forward(nc ssh.NewChannel) {
	var p struct {
		Host       string
		Port       uint32
		OriginHost string
		OriginPort uint32
	}
	if err := ssh.Unmarshal(nc.ExtraData(), &p); err != nil {
		nc.Reject(ssh.ConnectionFailed, "bad request")
		return
	}
	c, err := net.DialTimeout("tcp", net.JoinHostPort(p.Host, strconv.Itoa(int(p.Port))), 2*time.Second)
	if err != nil {
		nc.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	ch, reqs, err := nc.Accept()
	if err != nil {
		c.Close()
		return
	}
	s.forwards.Add(1)
	n := s.active.Add(1)
	for {
		m := s.maxActive.Load()
		if n <= m || s.maxActive.CompareAndSwap(m, n) {
			break
		}
	}
	go ssh.DiscardRequests(reqs)
	done := make(chan struct{}, 2)
	go func() { io.Copy(ch, c); ch.CloseWrite(); done <- struct{}{} }()
	go func() { io.Copy(c, ch); c.(*net.TCPConn).CloseWrite(); done <- struct{}{} }()
	<-done
	<-done
	ch.Close()
	c.Close()
	s.active.Add(-1)
}

// trust is a host key store in memory, trusting the first key of each type and refusing a
// different one, and a key of a new type where another type is already trusted.
type trust struct {
	mu     sync.Mutex
	keys   map[string][]byte // by "address port type"
	checks atomic.Int32
}

func newTrust() *trust { return &trust{keys: map[string][]byte{}} }

func (t *trust) Check(_ context.Context, address string, port int, keyType string, key []byte) error {
	t.checks.Add(1)
	t.mu.Lock()
	defer t.mu.Unlock()
	k := fmt.Sprintf("%s %d %s", address, port, keyType)
	if old, ok := t.keys[k]; ok {
		if !bytes.Equal(old, key) {
			return collect.Errorf(collect.HostKeyChanged, "the host key of %s changed", address)
		}
		return nil
	}
	prefix := fmt.Sprintf("%s %d ", address, port)
	for other := range t.keys {
		if len(other) > len(prefix) && other[:len(prefix)] == prefix {
			return collect.Errorf(collect.HostKeyChanged, "%s now offers a %s key", address, keyType)
		}
	}
	t.keys[k] = key
	return nil
}

func (t *trust) KnownTypes(_ context.Context, address string, port int) ([]string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []string
	prefix := fmt.Sprintf("%s %d ", address, port)
	for k := range t.keys {
		if len(k) > len(prefix) && k[:len(prefix)] == prefix {
			out = append(out, k[len(prefix):])
		}
	}
	return out, nil
}

// target is a target for a server, signing in with its password.
func (s *server) target() collect.SSHTarget {
	a, p := s.addr()
	return collect.SSHTarget{Name: "t", Address: a, Port: p, Auth: collect.Auth{Username: s.user, Password: s.password}, Sudo: "none"}
}

// hop is a server as a hop.
func (s *server) hop() collect.Hop {
	a, p := s.addr()
	return collect.Hop{Address: a, Port: p, Auth: collect.Auth{Username: s.user, Password: s.password}}
}
