package sshx

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// aliveEvery is how often an open shell asks whether the other side is still there: a machine that
// lost its power says nothing, and a firewall forgets a connection on which nothing moves.
const aliveEvery = 30 * time.Second

// errLost is for a connection that broke.
var errLost = errors.New("the connection was lost")

// Shell opens a login shell on a device, with a terminal of a size. It connects as a collection
// run does: through the same jump hosts, with the host keys checked against the same store. old
// also takes the key exchange that SSH servers of BMCs stopped at.
func (c *Collector) Shell(ctx context.Context, t collect.SSHTarget, keys collect.HostKeys, size collect.Size, old bool) (collect.Terminal, error) {
	client, err := signIn(ctx, c.shells, t, keys, old)
	if err != nil {
		return nil, err
	}
	// Opening the terminal has the time of the handshake, which a machine that is stuck would
	// otherwise hold for ever.
	opened := make(chan struct{})
	defer close(opened)
	go func() {
		select {
		case <-opened:
		case <-ctx.Done():
			client.Close()
		}
	}()
	s, err := openShell(client, size)
	if err != nil {
		client.Close()
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return nil, classify(err, stageRun)
	}
	go s.watch(c.ask)
	return s, nil
}

// openShell asks for a terminal and a shell on a connection.
func openShell(client *ssh.Client, size collect.Size) (*shell, error) {
	sess, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	in, err := sess.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := sess.StdoutPipe()
	if err != nil {
		return nil, err
	}
	// With a terminal, what a program writes as errors comes the same way; a server that sends it
	// apart all the same has it shown in the same place.
	errs, err := sess.StderrPipe()
	if err != nil {
		return nil, err
	}
	err = sess.RequestPty("xterm-256color", size.Rows, size.Cols, ssh.TerminalModes{ssh.ECHO: 1, ssh.TTY_OP_ISPEED: 115200, ssh.TTY_OP_OSPEED: 115200})
	if err != nil {
		return nil, err
	}
	if err := sess.Shell(); err != nil {
		return nil, err
	}
	s := &shell{client: client, sess: sess, in: in, done: make(chan struct{})}
	// One reader for both: each piece is handed over whole, so that the two are not mixed inside a
	// character.
	s.out, s.put = io.Pipe()
	var both sync.WaitGroup
	for _, from := range []io.Reader{out, errs} {
		both.Go(func() { io.Copy(s.put, from) })
	}
	go func() {
		both.Wait()
		// The shell has ended, or the connection has.
		err := sess.Wait()
		var ended *ssh.ExitError
		var lost *ssh.ExitMissingError
		switch {
		case err == nil || errors.As(err, &ended):
			err = io.EOF
		case errors.As(err, &lost):
			err = errLost
		}
		s.ended(err)
	}()
	return s, nil
}

// signIn connects to a device and signs in, straight or through its jump hosts, whose connections are
// those of the pool.
func signIn(ctx context.Context, p *pool, t collect.SSHTarget, keys collect.HostKeys, old bool) (*ssh.Client, error) {
	l, err := open(ctx, p, t, keys, old)
	if err != nil {
		return nil, err
	}
	return l.client, nil
}

// open is signIn with what a connection that is kept needs besides (keep.go).
func open(ctx context.Context, p *pool, t collect.SSHTarget, keys collect.HostKeys, old bool) (*line, error) {
	if t.Address == "" {
		return nil, collect.Errorf(collect.NotConfigured, "%s has no address to connect to", t.Name)
	}
	if t.Auth.Username == "" {
		return nil, collect.Errorf(collect.NotConfigured, "the credential for %s has no username", t.Name)
	}
	target := hostPort(t.Address, t.Port)
	if t.Patience > 0 {
		ctx = context.WithValue(ctx, patienceKey{}, t.Patience)
	}
	// The last connection made: a server that has another type of key than the trusted one is connected to twice.
	var conn net.Conn
	dial := func(ctx context.Context) (c net.Conn, err error) {
		if len(t.Hops) == 0 {
			c, err = dialWithin(ctx, patience(ctx), func(ctx context.Context) (net.Conn, error) { return p.first(ctx, t.Gateway, target) })
		} else {
			// Through jump hosts, the sign-ins to the hosts and the wait for a free slot of the
			// chain have the run's time; the chain bounds each of its own steps.
			c, err = p.dialThrough(ctx, t.Path(), keys, target)
		}
		conn = c
		return c, err
	}
	// The device's key is checked as reached through its jump hosts.
	seen := &seenKey{HostKeys: collect.KeysVia(keys, t.Path())}
	var check collect.HostKeys = seen
	if seen.HostKeys == nil {
		check = nil
	}
	client, err := connectHost(ctx, dial, t.Address, t.Port, t.Auth, check, old)
	if err != nil {
		return nil, err
	}
	return &line{client: client, conn: conn, keyType: seen.keyType, key: seen.key, born: time.Now()}, nil
}

// withOld has a connection also take what SSH servers of BMCs made ten years ago offer and nothing
// newer: a key exchange that signs with SHA-1, and a block cipher in a mode of its time. They come
// after everything newer, so that a server which has something better is never asked for them. RC4
// is not among them, as what it hides can be read.
func withOld(cfg *ssh.ClientConfig) {
	newer := ssh.SupportedAlgorithms()
	cfg.KeyExchanges = append(newer.KeyExchanges, ssh.InsecureKeyExchangeDH14SHA1, ssh.InsecureKeyExchangeDH1SHA1)
	cfg.Ciphers = append(newer.Ciphers, ssh.InsecureCipherAES128CBC, ssh.InsecureCipherTripleDESCBC)
}

// shell is a login shell on a connection of its own.
type shell struct {
	client *ssh.Client
	sess   *ssh.Session
	in     io.WriteCloser
	out    *io.PipeReader
	put    *io.PipeWriter
	once   sync.Once
	done   chan struct{}
}

func (s *shell) Read(p []byte) (int, error)  { return s.out.Read(p) }
func (s *shell) Write(p []byte) (int, error) { return s.in.Write(p) }

func (s *shell) Resize(cols, rows int) error { return s.sess.WindowChange(rows, cols) }

// Break is RFC 4335's, which terminal servers and some BMCs pass on to the port behind them.
func (s *shell) Break(context.Context) error {
	// The length in milliseconds, as four bytes; zero is the server's own.
	ok, err := s.sess.SendRequest("break", true, make([]byte, 4))
	if err == nil && !ok {
		err = collect.Errorf(collect.Unsupported, "the other side takes no break")
	}
	return err
}

// ended closes the connection after the other side has ended, or was lost. What it printed last is
// still read, and then why.
func (s *shell) ended(why error) {
	s.put.CloseWithError(why)
	s.once.Do(func() {
		close(s.done)
		s.client.Close()
	})
}

func (s *shell) Close() error {
	// The reader first: it has heard that it is closed, and not that the connection was lost.
	s.out.CloseWithError(io.ErrClosedPipe)
	s.ended(io.ErrClosedPipe)
	return nil
}

// watch asks now and then whether the other side is there, and ends the shell when it is not.
func (s *shell) watch(every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-tick.C:
			if !alive(s.client) {
				s.ended(errLost)
				return
			}
		}
	}
}
