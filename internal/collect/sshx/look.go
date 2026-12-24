package sshx

import (
	"bytes"
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// Server is what an SSH server shows to anyone who connects.
type Server struct {
	// Banner is the line it opens with, such as SSH-2.0-OpenSSH_9.6.
	Banner string
	// KeyType and Key are its host key; empty when the two found no way to talk.
	KeyType string
	Key     []byte
}

// lookTimeout is how long a server may take to show its key once it accepted the connection. A
// machine under load takes a second or two; a port that never speaks is no SSH server.
const lookTimeout = 8 * time.Second

// errLooked ends a handshake once the host key is seen: nothing is signed in to.
var errLooked = errors.New("the host key is seen")

// Look reads what an SSH server shows before anyone signs in. algosOf are the key types to ask
// for, the trusted ones where there are any, so that a server with several keys shows the one
// that is trusted. It gives nil when the address has no SSH server: nothing answers within wait,
// or what answers is something else. A failure on the way there (a jump host that refuses) is an
// error.
func Look(ctx context.Context, dial collect.Dialer, address string, port int, keyTypes []string, wait time.Duration) (*Server, error) {
	dctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	} else {
		// Through jump hosts the wait for the chain and for a free place on it come first; the
		// chain bounds how long the address itself may take.
		dctx = ctx
	}
	conn, err := dial(dctx, "tcp", hostPort(address, port))
	if err != nil {
		return nil, onTheWay(ctx, err)
	}
	defer conn.Close()
	// Closing is what ends a handshake with something that does not talk.
	hctx, stopped := context.WithTimeout(ctx, lookTimeout)
	defer stopped()
	defer context.AfterFunc(hctx, func() { conn.Close() })()
	heard := &listening{Conn: conn}
	algos := algosFor(keyTypes)
	if len(algos) == 0 {
		algos = plainKeyAlgos
	}
	srv := &Server{}
	_, _, _, err = ssh.NewClientConn(heard, hostPort(address, port), &ssh.ClientConfig{
		HostKeyAlgorithms: algos,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			srv.KeyType, srv.Key = key.Type(), key.Marshal()
			return errLooked
		},
		ClientVersion: "SSH-2.0-dcimsum",
	})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	srv.Banner = heard.banner()
	if srv.Banner == "" {
		return nil, nil
	}
	if srv.Key == nil && noCommonHostKey(err) && len(algos) < len(plainKeyAlgos) {
		// The trusted type is gone: another key is there, which is what there is to say.
		return Look(ctx, dial, address, port, nil, wait)
	}
	return srv, nil
}

// Reach connects the jump hosts, so that a fault of theirs is known before anything behind them is
// asked for, and the first of those does not wait for the sign-ins.
func (c *Collector) Reach(ctx context.Context, hops []collect.Hop, keys collect.HostKeys) error {
	ch, _, err := c.pool.take(ctx, hops, keys)
	if err != nil {
		return err
	}
	c.pool.put(ch)
	return nil
}

// onTheWay is the failure of a connection when it was not the address's: a jump host's, a full
// chain's or the scan's own end. An address that does not answer is no failure of a scan.
func onTheWay(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var hop *collect.HopError
	if errors.As(err, &hop) || collect.ClassOf(err) == collect.Busy {
		return err
	}
	return nil
}

// listening keeps the first bytes a server sends, for the line it opens with: the library does
// not say it when the handshake ends early.
type listening struct {
	net.Conn
	mu    sync.Mutex
	first []byte
}

func (l *listening) Read(p []byte) (int, error) {
	n, err := l.Conn.Read(p)
	l.mu.Lock()
	// RFC 4253 ends the line within 255 characters; a few lines of welcome may come before.
	if room := 2048 - len(l.first); room > 0 {
		l.first = append(l.first, p[:min(n, room)]...)
	}
	l.mu.Unlock()
	return n, err
}

// banner is the server's version line, empty when it sent none.
func (l *listening) banner() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	for line := range bytes.Lines(l.first) {
		if s := strings.TrimSpace(string(line)); strings.HasPrefix(s, "SSH-") {
			return s[:min(len(s), 255)]
		}
	}
	return ""
}

// Identify signs in to a machine once and reads which one it is. Unlike a collection run it
// offers the password a single time, whichever way the server asks for it: run over a whole
// network, two refusals a machine are what locks an account.
//
// keys checks the machine's key; hopKeys those of the jump hosts.
func (c *Collector) Identify(ctx context.Context, t collect.SSHTarget, keys, hopKeys collect.HostKeys) (*collect.Result, error) {
	auth, err := authOnce(t.Auth)
	if err != nil {
		return nil, err
	}
	target := hostPort(t.Address, t.Port)
	dial := func(ctx context.Context) (net.Conn, error) {
		if len(t.Hops) == 0 {
			return dialWithin(ctx, dialTimeout, func(ctx context.Context) (net.Conn, error) { return c.pool.dial(ctx, "tcp", target) })
		}
		return c.pool.dialThrough(ctx, t.Hops, hopKeys, target)
	}
	client, err := handshake(ctx, dial, t.Address, t.Port, config(ctx, t.Auth.Username, auth, keys, t.Address, t.Port, hostKeyAlgos(ctx, keys, t.Address, t.Port)))
	if err != nil {
		return nil, err
	}
	defer client.Close()
	t.Scope = collect.Who
	return runProbe(ctx, client, t)
}

// errAsked is for a server that asks for the password again after it had it.
var errAsked = collect.Errorf(collect.AuthFailed, "the device refused the credential")

// authOnce is authMethods with the password given once: a server that refused it as a password
// is not offered it again as the answer to a question.
func authOnce(a collect.Auth) ([]ssh.AuthMethod, error) {
	if a.Password == "" {
		return authMethods(a)
	}
	given := false
	give := func() (string, error) {
		if given {
			return "", errAsked
		}
		given = true
		return a.Password, nil
	}
	return []ssh.AuthMethod{
		ssh.PasswordCallback(give),
		ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
			// Some servers open with words and no question, or end with them.
			if len(questions) == 0 {
				return nil, nil
			}
			pw, err := give()
			if err != nil {
				return nil, err
			}
			answers := make([]string, len(questions))
			for i := range answers {
				answers[i] = pw
			}
			return answers, nil
		}),
	}, nil
}
