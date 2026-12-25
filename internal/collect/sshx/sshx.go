// Package sshx collects from devices over SSH: it connects, straight or through jump hosts,
// checks host keys against the store, runs the probe with "sh -s", and parses what it printed.
// It never runs a program on this machine (no ssh, no sshpass); everything goes through
// golang.org/x/crypto/ssh.
package sshx

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/collect/parse"
	"github.com/kanggu12/dcimsum/internal/collect/probe"
)

// Limits. The run as a whole has the time its context gives (the manager gives each device 90
// seconds by default); these bound the steps that otherwise could wait for ever.
const (
	// DialTimeout is how long a TCP connection may take, straight or through a host.
	DialTimeout = 10 * time.Second
	// HandshakeTimeout is how long the SSH handshake and sign-in may take: a server that
	// accepts the connection and then says nothing must not hold a collection slot for the
	// whole run.
	HandshakeTimeout = 15 * time.Second
	// MaxOutput is the most probe output kept. The probe caps each section at 1 MiB; this
	// bounds the whole against a target that prints without end.
	MaxOutput = 8 << 20
	// ChannelsPerChain is how many connections go through one chain of jump hosts at once.
	ChannelsPerChain = 8
	// ShellsPerChain is the same for the shells that people have open, which have connections to the
	// jump hosts of their own. It is above what internal/console lets be open at all: a shell stays
	// for hours, and no run and no other person may wait for that.
	ShellsPerChain = 1024
	// IdleClose is how long a chain of jump hosts stays connected without use.
	IdleClose = time.Minute
)

// The limits as the code uses them; tests shorten them.
var (
	dialTimeout      = DialTimeout
	handshakeTimeout = HandshakeTimeout
)

// maxStderr is the most of the shell's own error output kept, for the error message when the
// probe could not start (a login shell that refuses commands).
const maxStderr = 64 << 10

// Collector collects over SSH. One Collector is shared by all runs, so that they share the
// connections to jump hosts.
type Collector struct {
	pool *pool
	// shells is the pool of open shells.
	shells *pool
	// keep has the connections that wait for the next run of their device.
	keep *keeper
	// ask is how often an open shell is asked whether it is there; tests shorten it.
	ask time.Duration
}

// New makes a Collector.
func New() *Collector {
	c := &Collector{pool: newPool(), shells: newPool(), keep: newKeeper(), ask: aliveEvery}
	c.shells.slots = ShellsPerChain
	return c
}

// NewFor is New with jump hosts of its own, which carry slots connections at once and give each
// address wait to answer. A scan uses one: most of what it asks for does not answer, and it would
// take every place the collection runs go through, ten seconds each.
func NewFor(slots int, wait time.Duration) *Collector {
	c := New()
	c.pool.slots, c.pool.wait = slots, wait
	return c
}

// Close closes the connections that are kept and those to jump hosts.
func (c *Collector) Close() error {
	c.keep.closeAll()
	c.pool.closeAll()
	c.shells.closeAll()
	return nil
}

// ForgetFailures forgets the jump hosts that failed lately, so that the next run tries them
// again at once.
func (c *Collector) ForgetFailures() {
	c.pool.forget()
	c.shells.forget()
}

// Dialer opens TCP connections through hosts, sharing the chain with the collection runs. Each
// connection holds one of the chain's slots until it is closed. With no hosts it is that of the
// gateway, which opens UDP too, or nil, which the BMC side takes as a plain dial.
func (c *Collector) Dialer(p collect.Path, keys collect.HostKeys) collect.Dialer {
	if p.Straight() {
		return nil
	}
	if len(p.Hops) == 0 {
		return p.Gateway.Dial
	}
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		switch network {
		case "tcp", "tcp4", "tcp6":
		default:
			// An SSH host forwards TCP only; IPMI over UDP cannot go this way.
			return nil, collect.Errorf(collect.Unsupported, "%s cannot go through a jump host", network)
		}
		return c.pool.dialThrough(ctx, p, keys, address)
	}
}

// Collect runs the probe on a device and parses its output.
func (c *Collector) Collect(ctx context.Context, t collect.SSHTarget, keys collect.HostKeys) (*collect.Result, error) {
	client, done, err := c.connection(ctx, t, keys)
	if err != nil {
		return nil, err
	}
	good := false
	defer func() { done(good) }()
	res, err := runProbe(ctx, client, t)
	// After a run that did not come to its end nothing is known of what still goes on at the other side.
	good = err == nil && ctx.Err() == nil
	return res, err
}

// Run runs a script of dcimsum's own on a device with sh and gives what it printed, at most most
// bytes: more is an error. It is for what reads, and is given no secret.
func (c *Collector) Run(ctx context.Context, t collect.SSHTarget, keys collect.HostKeys, script string, most int) ([]byte, error) {
	client, err := signIn(ctx, c.pool, t, keys, false)
	if err != nil {
		return nil, err
	}
	defer client.Close()
	// As in runProbe: the end of the time closes the connection, whatever waits on it.
	stop := context.AfterFunc(ctx, func() { client.Close() })
	defer stop()
	sess, err := client.NewSession()
	if err != nil {
		return nil, classify(cmp.Or(ctx.Err(), err), stageRun)
	}
	defer sess.Close()
	out := &capWriter{max: most, onCut: func() { sess.Close() }}
	stderr := &capWriter{max: maxStderr}
	sess.Stdin, sess.Stdout, sess.Stderr = strings.NewReader(script), out, stderr
	err = sess.Run(probe.Command)
	raw, cut := out.bytes()
	var exit *ssh.ExitError
	switch {
	case ctx.Err() != nil:
		return nil, classify(ctx.Err(), stageRun)
	case cut:
		return nil, collect.Errorf(collect.Protocol, "the output passed %d MiB and was cut", most>>20)
	case errors.As(err, &exit) && len(raw) == 0:
		// No shell, or one that refuses commands.
		msg, _ := stderr.bytes()
		return nil, &collect.Error{Class: collect.Protocol, Detail: "the shell did not run the script: " + strings.TrimSpace(string(msg[:min(len(msg), 500)])), Err: err}
	case err != nil && exit == nil:
		return nil, classify(err, stageRun)
	}
	return raw, nil
}

// Stages of a connection, for telling what a timeout means.
const (
	stageDial      = "dial"
	stageHandshake = "handshake"
	stageRun       = "run"
)

// connectHost dials a host and signs in. When the store trusts key types the server no longer
// offers, it connects once more asking for any type: the server's key is then checked, found
// changed and kept aside for an admin, instead of the run failing with a message about
// algorithms.
//
// old also takes what only old servers speak (withOld).
func connectHost(ctx context.Context, dial func(context.Context) (net.Conn, error), address string, port int, a collect.Auth, keys collect.HostKeys, old bool) (*ssh.Client, error) {
	auth, err := authMethods(a)
	if err != nil {
		return nil, err
	}
	connect := func(algos []string) (*ssh.Client, error) {
		cfg := config(ctx, a.Username, auth, keys, address, port, algos)
		if old {
			withOld(cfg)
		}
		return handshake(ctx, dial, address, port, cfg)
	}
	algos := hostKeyAlgos(ctx, keys, address, port)
	c, err := connect(algos)
	if noCommonHostKey(err) && len(algos) < len(plainKeyAlgos) {
		c, err = connect(plainKeyAlgos)
	}
	return c, err
}

// patienceKey is the key of how long a device is waited for in place of dialTimeout, for one that did not answer the
// last time. It is the context's, as jump hosts on the way have a time of their own.
type patienceKey struct{}

// patience is how long a device may take to open a connection.
func patience(ctx context.Context) time.Duration {
	if d, _ := ctx.Value(patienceKey{}).(time.Duration); d > 0 {
		return min(d, dialTimeout)
	}
	return dialTimeout
}

// dialWithin runs one TCP connect within a time.
func dialWithin(ctx context.Context, wait time.Duration, dial func(context.Context) (net.Conn, error)) (net.Conn, error) {
	dctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	return dial(dctx)
}

// handshake dials and does the SSH handshake within HandshakeTimeout. dial bounds its own
// steps: a plain connect has dialTimeout, a connect through jump hosts first waits for the
// chain within the run's time.
func handshake(ctx context.Context, dial func(context.Context) (net.Conn, error), address string, port int, cfg *ssh.ClientConfig) (*ssh.Client, error) {
	conn, err := dial(ctx)
	if err != nil {
		// A chain's own failure is already classed, with the host it happened at.
		var ce *collect.Error
		if errors.As(err, &ce) {
			return nil, err
		}
		return nil, classify(err, stageDial)
	}
	hctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()
	// Closing the connection is the only way to stop a handshake that hangs: a connection
	// through a jump host has no deadlines.
	stop := context.AfterFunc(hctx, func() { conn.Close() })
	sc, chans, reqs, err := ssh.NewClientConn(conn, hostPort(address, port), cfg)
	if !stop() {
		// The time ran out (or the run was stopped) during the handshake.
		if sc != nil {
			sc.Close()
		}
		if ctx.Err() != nil {
			return nil, classify(ctx.Err(), stageHandshake)
		}
		return nil, collect.Errorf(collect.Timeout, "%s did not finish the SSH handshake in %s", address, handshakeTimeout)
	}
	if err != nil {
		conn.Close()
		return nil, classify(err, stageHandshake)
	}
	return ssh.NewClient(sc, chans, reqs), nil
}

// classify gives an error its class.
func classify(err error, stage string) error {
	var ce *collect.Error
	if errors.As(err, &ce) {
		// The host key check's own verdict, or a chain's failure: already classed.
		return err
	}
	msg := err.Error()
	wrap := func(class, detail string) error { return &collect.Error{Class: class, Detail: detail, Err: err} }
	var openErr *ssh.OpenChannelError
	var dnsErr *net.DNSError
	switch {
	case errors.Is(err, context.Canceled):
		return wrap(collect.Timeout, "the run was stopped")
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded):
		if stage == stageDial {
			return wrap(collect.Unreachable, "no answer in time")
		}
		return wrap(collect.Timeout, "the device did not finish in time")
	case errors.As(err, &openErr):
		// The jump host answered and could not open the connection onward.
		return wrap(collect.Unreachable, "the jump host could not connect")
	case errors.As(err, &dnsErr):
		return wrap(collect.Unreachable, "the name does not resolve")
	case errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH),
		errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.ETIMEDOUT):
		return wrap(collect.Unreachable, "the connection failed")
	case strings.Contains(msg, "unable to authenticate"),
		// A server that turns keyboard-interactive down without asking anything.
		strings.Contains(msg, "unexpected message type 51 (expected 60)"):
		return wrap(collect.AuthFailed, "the device refused the credential")
	case noCommonHostKey(err), strings.Contains(msg, "no common algorithm"):
		return wrap(collect.Protocol, "no SSH algorithm in common")
	case stage == stageDial:
		return wrap(collect.Unreachable, "the connection failed")
	case errors.Is(err, io.EOF) || strings.Contains(msg, "connection reset"):
		// Closed during the handshake: sshd's MaxStartups or a TCP wrapper said no without
		// saying why.
		return wrap(collect.Protocol, "the device closed the connection during the SSH handshake")
	}
	return wrap(collect.Protocol, "SSH failed")
}

// capWriter keeps what is written up to a limit and calls cut once when the limit is passed.
type capWriter struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	max   int
	over  bool
	onCut func()
}

func (w *capWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if room := w.max - w.buf.Len(); room < len(p) {
		w.buf.Write(p[:max(room, 0)])
		if !w.over && w.onCut != nil {
			// Stop the remote side: what it prints from here on is thrown away anyway.
			go w.onCut()
		}
		w.over = true
		// Tell the copy it went well, so that it does not stop before the session is closed.
		return len(p), nil
	}
	return w.buf.Write(p)
}

func (w *capWriter) bytes() ([]byte, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return bytes.Clone(w.buf.Bytes()), w.over
}

// hideSecret takes the password and the line that set it out of what the device's shell said,
// before it goes into the run's error, which every user can read: a shell that refuses commands
// may print each line it was given, and stdin carries the password for sudo.
func hideSecret(msg, password string) string {
	lines := strings.Split(msg, "\n")
	for i, l := range lines {
		if j := strings.Index(l, "DCIMSUM_PW="); j >= 0 {
			lines[i] = l[:j] + "DCIMSUM_PW=[hidden]"
		}
	}
	msg = strings.Join(lines, "\n")
	if password != "" {
		msg = strings.ReplaceAll(msg, password, "[hidden]")
	}
	return msg
}

// nonce is a random word for one run.
func nonce() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// runProbe runs the probe and parses its output.
func runProbe(ctx context.Context, client *ssh.Client, t collect.SSHTarget) (*collect.Result, error) {
	text, read := probe.Script, parse.ParseSections
	switch t.Scope {
	case collect.Status:
		read = parse.ParseStatus
	case collect.Who:
		text = probe.WhoScript
	}
	// A stopped or timed-out run closes the connection, which ends whatever waits on it: the
	// opening of the session, the exec request, the probe. Set before the session is opened: a
	// device that signs in and then never answers the open held the run, its device and its
	// slot until a restart.
	stop := context.AfterFunc(ctx, func() { client.Close() })
	defer stop()
	sess, err := client.NewSession()
	if err != nil {
		if ctx.Err() != nil {
			return nil, classify(ctx.Err(), stageRun)
		}
		return nil, classify(err, stageRun)
	}
	defer sess.Close()
	out := &capWriter{max: MaxOutput, onCut: func() { sess.Close() }}
	stderr := &capWriter{max: maxStderr}
	// Sudo with a password needs the account's password; a key-only credential has none,
	// and sudo is then tried without one and found refused.
	n := nonce()
	script := text(probe.Options{Nonce: n, Sudo: t.Sudo, Password: t.Auth.Password, Status: t.Scope == collect.Status, Once: t.Once, Careful: t.Careful, OwnBMC: t.OwnBMC, NoWatts: t.NoWatts})
	sess.Stdin = bytes.NewReader(script)
	sess.Stdout = out
	sess.Stderr = stderr
	runErr := sess.Run(probe.Command)
	stop()
	raw, cut := out.bytes()
	// Only headers with this run's nonce cut the output: what a login script prints before the
	// probe cannot make up sections.
	sections := probe.Split(raw, n)
	if _, ok := sections.Get("probe"); !ok {
		// The probe never started: no shell, a login shell that refuses commands, or the run
		// stopped before it printed a line.
		if ctx.Err() != nil {
			return nil, classify(ctx.Err(), stageRun)
		}
		msg, _ := stderr.bytes()
		detail := strings.TrimSpace(hideSecret(string(msg), t.Auth.Password))
		if len(detail) > 500 {
			detail = detail[:500]
		}
		return nil, &collect.Error{Class: collect.Protocol, Detail: "the probe did not start: " + detail, Err: runErr}
	}
	res := read(sections, raw)
	switch {
	case ctx.Err() != nil:
		// What was printed before the time ran out is kept; the run is partial.
		return res, classify(ctx.Err(), stageRun)
	case cut:
		return res, collect.Errorf(collect.Protocol, "the output passed %d MiB and was cut", MaxOutput>>20)
	}
	// sudo was asked for and refused: the root sections are missing as needing root, which is
	// enough to say; only a run that read nothing else at all failed for it.
	if t.Sudo == "nopasswd" || t.Sudo == "password" {
		if res.Facts["ssh.sudo"] == "refused" && len(res.Facts) <= 1 {
			return res, collect.Errorf(collect.Permission, "sudo was refused and nothing else could be read")
		}
	}
	if runErr != nil && res.Partial {
		// An exit status means the probe ended by itself (and its sections say how far it got);
		// none means the session was cut under it.
		var exit *ssh.ExitError
		if !errors.As(runErr, &exit) {
			return res, &collect.Error{Class: collect.Protocol, Detail: fmt.Sprintf("the session on %s ended before the probe finished", t.Address), Err: runErr}
		}
	}
	return res, nil
}
