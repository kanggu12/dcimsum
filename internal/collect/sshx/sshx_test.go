package sshx

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/collect/probe"
)

// ctx is a context for one test step.
func ctx(t *testing.T) context.Context {
	// Long enough for the 9 MB of TestRunEnds with the race detector on a busy machine.
	c, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	return c
}

// wantClass checks an error's class.
func wantClass(t *testing.T, err error, class string) {
	t.Helper()
	if got := collect.ClassOf(err); got != class {
		t.Fatalf("class %q, want %q: %v", got, class, err)
	}
}

// TestStraight connects straight to a device, and sends the probe on stdin as "sh -s" with no
// secret on the command line.
func TestStraight(t *testing.T) {
	s := newServer(t, "probe", "secret")
	c := New()
	defer c.Close()
	tg := s.target()
	tg.Sudo = "password"
	res, err := c.Collect(ctx(t), tg, newTrust())
	if err != nil {
		t.Fatal(err)
	}
	if res.Facts["os.hostname"] != "host-x" || res.Partial {
		t.Fatalf("facts %v partial %v", res.Facts, res.Partial)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.commands) != 1 || s.commands[0] != probe.Command {
		t.Fatalf("commands %q", s.commands)
	}
	// The password for sudo goes on stdin, quoted, and the nonce is random.
	if !bytes.Contains(s.stdins[0], []byte("DCIMSUM_PW='secret'\n")) || bytes.Contains(s.stdins[0], []byte("DCIMSUM_NONCE=0\n")) {
		t.Fatalf("stdin starts %q", s.stdins[0][:120])
	}
}

// TestAuth signs in with a wrong password, with keyboard-interactive, and with keys.
func TestAuth(t *testing.T) {
	s := newServer(t, "probe", "secret")
	c := New()
	defer c.Close()
	tg := s.target()
	tg.Auth.Password = "wrong"
	_, err := c.Collect(ctx(t), tg, newTrust())
	wantClass(t, err, collect.AuthFailed)

	// A server that asks for the password only through keyboard-interactive (PAM).
	k := newServer(t, "probe", "secret")
	k.with(func() { k.kbdOnly = true })
	if _, err := c.Collect(ctx(t), k.target(), newTrust()); err != nil {
		t.Fatalf("keyboard-interactive: %v", err)
	}

	// Keys, plain and encrypted.
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	sp, _ := ssh.NewPublicKey(pub)
	s.with(func() { s.pubKey = sp })
	plain, _ := ssh.MarshalPrivateKey(priv, "")
	enc, _ := ssh.MarshalPrivateKeyWithPassphrase(priv, "", []byte("open sesame"))
	tg = s.target()
	tg.Auth = collect.Auth{Username: "probe", PrivateKey: pem.EncodeToMemory(plain)}
	if _, err := c.Collect(ctx(t), tg, newTrust()); err != nil {
		t.Fatalf("key: %v", err)
	}
	tg.Auth = collect.Auth{Username: "probe", PrivateKey: pem.EncodeToMemory(enc), Passphrase: []byte("open sesame")}
	if _, err := c.Collect(ctx(t), tg, newTrust()); err != nil {
		t.Fatalf("encrypted key: %v", err)
	}
	// An encrypted key without its passphrase, or with a wrong one, is the credential's fault
	// as stored: not a refusal by the device, and no sign-in is tried.
	before := s.conns.Load()
	tg.Auth.Passphrase = nil
	_, err = c.Collect(ctx(t), tg, newTrust())
	wantClass(t, err, collect.NotConfigured)
	tg.Auth.Passphrase = []byte("wrong")
	_, err = c.Collect(ctx(t), tg, newTrust())
	wantClass(t, err, collect.NotConfigured)
	if s.conns.Load() != before {
		t.Fatal("connected with a key that could not be opened")
	}
	// Key and password: the key is offered first and works.
	tg.Auth = collect.Auth{Username: "probe", PrivateKey: pem.EncodeToMemory(plain), Password: "wrong"}
	failed := s.authFailed.Load()
	if _, err := c.Collect(ctx(t), tg, newTrust()); err != nil || s.authFailed.Load() != failed {
		t.Fatalf("key and password: %v, %d password failures", err, s.authFailed.Load()-failed)
	}
	// Nothing to sign in with.
	tg.Auth = collect.Auth{Username: "probe"}
	_, err = c.Collect(ctx(t), tg, newTrust())
	wantClass(t, err, collect.NotConfigured)
}

// TestHostKey trusts a key on first use and refuses a different one, also when the server
// stops offering the trusted key type.
func TestHostKey(t *testing.T) {
	s := newServer(t, "probe", "secret")
	c := New()
	defer c.Close()
	tr := newTrust()
	if _, err := c.Collect(ctx(t), s.target(), tr); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Collect(ctx(t), s.target(), tr); err != nil {
		t.Fatalf("second run with the trusted key: %v", err)
	}
	// The same address and port with another key of the same type.
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	s.with(func() { s.key, _ = ssh.NewSignerFromKey(priv) })
	_, err := c.Collect(ctx(t), s.target(), tr)
	wantClass(t, err, collect.HostKeyChanged)

	// A store that trusts an RSA key for the address while the server has only ed25519: the
	// server's key is checked all the same, and found changed.
	tr2 := newTrust()
	a, p := s.addr()
	tr2.keys[fmt.Sprintf("%s %d ssh-rsa", a, p)] = []byte("an old rsa key")
	_, err = c.Collect(ctx(t), s.target(), tr2)
	wantClass(t, err, collect.HostKeyChanged)
	if !strings.Contains(err.Error(), "ssh-ed25519") {
		t.Fatalf("the new key was not offered to the store: %v", err)
	}
	// No store at all: never connect unchecked.
	_, err = c.Collect(ctx(t), s.target(), nil)
	wantClass(t, err, collect.Internal)
}

// TestUnreachable connects to a closed port and to a server that never speaks.
func TestUnreachable(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	c := New()
	defer c.Close()
	_, err := c.Collect(ctx(t), collect.SSHTarget{Address: "127.0.0.1", Port: port, Auth: collect.Auth{Username: "u", Password: "p"}}, newTrust())
	wantClass(t, err, collect.Unreachable)

	s := newServer(t, "probe", "secret")
	s.with(func() { s.silent = true })
	old := handshakeTimeout
	handshakeTimeout = 300 * time.Millisecond
	defer func() { handshakeTimeout = old }()
	start := time.Now()
	_, err = c.Collect(ctx(t), s.target(), newTrust())
	wantClass(t, err, collect.Timeout)
	if time.Since(start) > 5*time.Second {
		t.Fatalf("the handshake timeout took %s", time.Since(start))
	}

	_, err = c.Collect(ctx(t), collect.SSHTarget{Name: "x", Auth: collect.Auth{Username: "u"}}, newTrust())
	wantClass(t, err, collect.NotConfigured)
}

// TestHops goes through one and two jump hosts, sharing their connections between runs, at
// most ChannelsPerChain at a time.
func TestHops(t *testing.T) {
	j1 := newServer(t, "jump", "j1pass")
	j2 := newServer(t, "jump", "j2pass")
	dev := newServer(t, "probe", "secret")
	c := New()
	defer c.Close()
	tr := newTrust()

	tg := dev.target()
	tg.Hops = []collect.Hop{j1.hop()}
	for i := 0; i < 5; i++ {
		if _, err := c.Collect(ctx(t), tg, tr); err != nil {
			t.Fatal(err)
		}
	}
	if j1.conns.Load() != 1 || j1.forwards.Load() != 5 {
		t.Fatalf("jump host: %d connections, %d forwards", j1.conns.Load(), j1.forwards.Load())
	}

	tg.Hops = []collect.Hop{j1.hop(), j2.hop()}
	res, err := c.Collect(ctx(t), tg, tr)
	if err != nil || res.Facts["os.hostname"] != "host-x" {
		t.Fatalf("two hops: %v %v", err, res)
	}
	// The second hop is reached through the first; the device through the second.
	if j2.conns.Load() != 1 || j2.forwards.Load() != 1 || j1.forwards.Load() != 6 {
		t.Fatalf("j1 %d forwards, j2 %d connections %d forwards", j1.forwards.Load(), j2.conns.Load(), j2.forwards.Load())
	}

	// Many devices at once through one chain: never more than ChannelsPerChain channels.
	slow := newServer(t, "probe", "secret")
	reply := probeReply("host-x", "root")
	slow.with(func() {
		slow.reply = func(in []byte, out, errOut io.Writer) uint32 {
			time.Sleep(150 * time.Millisecond)
			return reply(in, out, errOut)
		}
	})
	tg = slow.target()
	tg.Hops = []collect.Hop{j1.hop()}
	// The two-hop chain has a connection of its own to j1; the one-hop chain is reused.
	conns := j1.conns.Load()
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := c.Collect(ctx(t), tg, tr)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	// Counted at the device, where a run's session ends before its channel is given back.
	if m := slow.maxSess.Load(); m > ChannelsPerChain || m < 2 {
		t.Fatalf("%d runs at once through the chain", m)
	}
	if j1.conns.Load() != conns {
		t.Fatalf("%d new connections to the jump host", j1.conns.Load()-conns)
	}
}

// TestHopFailures: a jump host that refuses its credential is named, remembered and not asked
// again until the failures are forgotten; a device the jump host cannot reach is unreachable.
func TestHopFailures(t *testing.T) {
	j := newServer(t, "jump", "right")
	dev := newServer(t, "probe", "secret")
	c := New()
	defer c.Close()
	bad := j.hop()
	bad.Auth.Password = "wrong"
	tg := dev.target()
	tg.Hops = []collect.Hop{bad}
	_, err := c.Collect(ctx(t), tg, newTrust())
	wantClass(t, err, collect.AuthFailed)
	var he *collect.HopError
	if !errors.As(err, &he) || he.Hop != 0 {
		t.Fatalf("not a hop error: %v", err)
	}
	_, err = c.Collect(ctx(t), tg, newTrust())
	wantClass(t, err, collect.AuthFailed)
	if j.conns.Load() != 1 {
		t.Fatalf("the refusing jump host was asked %d times", j.conns.Load())
	}
	c.ForgetFailures()
	_, err = c.Collect(ctx(t), tg, newTrust())
	wantClass(t, err, collect.AuthFailed)
	if j.conns.Load() != 2 {
		t.Fatalf("after forgetting: %d connections", j.conns.Load())
	}

	// The jump host signs in and cannot reach the device.
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	tg = collect.SSHTarget{Address: "127.0.0.1", Port: port, Auth: collect.Auth{Username: "u", Password: "p"}, Hops: []collect.Hop{j.hop()}}
	_, err = c.Collect(ctx(t), tg, newTrust())
	wantClass(t, err, collect.Unreachable)
	if errors.As(err, &he) {
		t.Fatalf("the device's failure was put on the jump host: %v", err)
	}
}

// TestIdleClose: a chain is closed when unused for its idle time, and connected again after.
func TestIdleClose(t *testing.T) {
	j := newServer(t, "jump", "j")
	dev := newServer(t, "probe", "secret")
	c := New()
	defer c.Close()
	c.pool.idle = 100 * time.Millisecond
	tg := dev.target()
	tg.Hops = []collect.Hop{j.hop()}
	if _, err := c.Collect(ctx(t), tg, newTrust()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for j.open.Load() != 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if j.open.Load() != 0 {
		t.Fatal("the idle chain was not closed")
	}
	if _, err := c.Collect(ctx(t), tg, newTrust()); err != nil || j.conns.Load() != 2 {
		t.Fatalf("after the idle close: %v, %d connections", err, j.conns.Load())
	}
}

// TestDeadChain: a jump host that dropped the connection between runs is connected again.
func TestDeadChain(t *testing.T) {
	j := newServer(t, "jump", "j")
	dev := newServer(t, "probe", "secret")
	c := New()
	defer c.Close()
	tg := dev.target()
	tg.Hops = []collect.Hop{j.hop()}
	if _, err := c.Collect(ctx(t), tg, newTrust()); err != nil {
		t.Fatal(err)
	}
	// Close the chain's connection from this side, as a reboot of the jump host would.
	c.pool.mu.Lock()
	for _, ch := range c.pool.chains {
		ch.mu.Lock()
		ch.clients[0].Close()
		ch.mu.Unlock()
	}
	c.pool.mu.Unlock()
	if _, err := c.Collect(ctx(t), tg, newTrust()); err != nil || j.conns.Load() != 2 {
		t.Fatalf("after the drop: %v, %d connections", err, j.conns.Load())
	}
}

// TestRunEnds covers the ways a run ends short: cut output, time out, refused sudo, a shell that
// would not start.
func TestRunEnds(t *testing.T) {
	c := New()
	defer c.Close()

	// More than MaxOutput: cut, partial, and the session stopped.
	s := newServer(t, "probe", "secret")
	s.with(func() {
		s.reply = func(in []byte, out, _ io.Writer) uint32 {
			n := nonceRe.FindSubmatch(in)[1]
			fmt.Fprintf(out, "@@dcimsum probe 0 %s@@\nroot=root\n@@dcimsum cpuinfo 0 %s@@\n", n, n)
			line := append(bytes.Repeat([]byte("x"), 1023), '\n')
			for i := 0; i < 9*1024; i++ {
				if _, err := out.Write(line); err != nil {
					break
				}
			}
			return 0
		}
	})
	res, err := c.Collect(ctx(t), s.target(), newTrust())
	wantClass(t, err, collect.Protocol)
	if res == nil || !res.Partial || len(res.Raw) > MaxOutput {
		t.Fatalf("cut output: %v", res)
	}

	// Output that stops coming: the run's own time ends it, and what came is kept.
	h := newServer(t, "probe", "secret")
	h.with(func() {
		h.reply = func(in []byte, out, _ io.Writer) uint32 {
			n := nonceRe.FindSubmatch(in)[1]
			fmt.Fprintf(out, "@@dcimsum probe 0 %s@@\nroot=root\n@@dcimsum hostname 0 %s@@\nslow-host\n", n, n)
			time.Sleep(5 * time.Second)
			return 0
		}
	})
	rctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	res, err = c.Collect(rctx, h.target(), newTrust())
	wantClass(t, err, collect.Timeout)
	if res == nil || !res.Partial || res.Facts["os.hostname"] != "slow-host" {
		t.Fatalf("timed out: %v", res)
	}

	// sudo refused and nothing else read: a permission failure. With other facts it is not.
	p := newServer(t, "probe", "secret")
	p.with(func() { p.reply = probeReply("", "refused") })
	tg := p.target()
	tg.Sudo = "nopasswd"
	_, err = c.Collect(ctx(t), tg, newTrust())
	wantClass(t, err, collect.Permission)
	p.with(func() { p.reply = probeReply("host-y", "refused") })
	res, err = c.Collect(ctx(t), tg, newTrust())
	if err != nil || res.Facts["ssh.sudo"] != "refused" || res.Missing["memory.dimms"] == "" {
		t.Fatalf("refused sudo with facts: %v %v", err, res)
	}

	// A login shell that runs nothing.
	n := newServer(t, "probe", "secret")
	n.with(func() {
		n.reply = func(_ []byte, _, errOut io.Writer) uint32 {
			fmt.Fprint(errOut, "This account is currently not available.\n")
			return 1
		}
	})
	_, err = c.Collect(ctx(t), n.target(), newTrust())
	wantClass(t, err, collect.Protocol)
	if !strings.Contains(err.Error(), "not available") {
		t.Fatalf("the shell's message is not in the error: %v", err)
	}
}

// TestDialer opens TCP connections through a jump host for the BMC side.
func TestDialer(t *testing.T) {
	echo, _ := net.Listen("tcp", "127.0.0.1:0")
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func() { io.Copy(c, c); c.Close() }()
		}
	}()
	j := newServer(t, "jump", "j")
	c := New()
	defer c.Close()
	if c.Dialer(collect.Path{}, newTrust()) != nil {
		t.Fatal("a dialer with no hosts must be nil, a plain dial")
	}
	d := c.Dialer(collect.Path{Hops: []collect.Hop{j.hop()}}, newTrust())
	conn, err := d(ctx(t), "tcp", echo.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	conn.Write([]byte("ping"))
	buf := make([]byte, 4)
	if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("echo %q %v", buf, err)
	}
	conn.Close()
	conn.Close()
	// The slot is back: all of them can be taken again.
	var conns []net.Conn
	for i := 0; i < ChannelsPerChain; i++ {
		cn, err := d(ctx(t), "tcp", echo.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, cn)
	}
	// One more waits for a slot, until its time ends: the jump host was busy.
	short, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, err = d(short, "tcp", echo.Addr().String())
	wantClass(t, err, collect.Busy)
	for _, cn := range conns {
		cn.Close()
	}
	_, err = d(ctx(t), "udp", echo.Addr().String())
	wantClass(t, err, collect.Unsupported)
}
