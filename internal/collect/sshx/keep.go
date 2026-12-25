package sshx

import (
	"context"
	"net"
	"strconv"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// Connections that are kept between the short reads of a device. A sign-in costs a machine more than the reading does:
// systemd starts a session and a manager for the account and takes both down again, and the log of sign-ins grows by a
// few lines each time. Read every five minutes, a machine then answers twelve reads with one sign-in.
//
// A kept connection is used by one run at a time, for as long as the target says since its sign-in, so that an account
// that may no longer sign in, and an sshd that no longer answers, are noticed within that time.

const (
	// keepMost is how many are kept at once, and keepPerChain how many of them go through one chain of jump hosts:
	// each is a socket of the last host, whose sshd may have a thousand of them.
	keepMost     = 2000
	keepPerChain = 200
	// aliveWithin is how long a kept connection may take to say that it is there.
	aliveWithin = 5 * time.Second
)

// line is a connection to a device, signed in.
type line struct {
	client *ssh.Client
	// conn is what it goes over, which gives its place in a chain of jump hosts free while nothing is read.
	conn net.Conn
	// keyType and key are what the device showed at the sign-in.
	keyType string
	key     []byte
	born    time.Time
	timer   *time.Timer
}

// keeper holds the connections that wait for the next run, by who signs in where.
type keeper struct {
	mu    sync.Mutex
	lines map[string]*line
	// chains counts those that go through each chain of jump hosts.
	chains map[*chain]int
	// idle and most are collect.KeepIdle and keepMost; tests shorten them.
	idle   time.Duration
	most   int
	closed bool
}

func newKeeper() *keeper {
	return &keeper{lines: map[string]*line{}, chains: map[*chain]int{}, idle: collect.KeepIdle, most: keepMost}
}

// lineKey names a connection by the device, the hosts in front of it and who signs in, the secrets hashed into it: with
// a changed credential the old connection is not found, and ends for want of use.
func lineKey(t collect.SSHTarget) string {
	hops := append(append([]collect.Hop{}, t.Hops...), collect.Hop{Address: t.Address, Port: t.Port, Auth: t.Auth})
	return strconv.FormatInt(t.DeviceID, 10) + " " + chainKey(collect.Path{Gateway: t.Gateway, Hops: hops})
}

// take gives the connection kept under key, out of the keeper: it is the caller's until it is put back.
func (k *keeper) take(key string) *line {
	k.mu.Lock()
	defer k.mu.Unlock()
	l := k.lines[key]
	if l != nil {
		k.drop(key, l)
	}
	return l
}

// drop takes a connection out of the lists. Called with mu held.
func (k *keeper) drop(key string, l *line) {
	l.timer.Stop()
	delete(k.lines, key)
	if c, ok := l.conn.(*slotConn); ok {
		if k.chains[c.chain]--; k.chains[c.chain] <= 0 {
			delete(k.chains, c.chain)
		}
	}
}

// put keeps a connection for the next run, or closes it when there is one already or no room.
func (k *keeper) put(key string, l *line) {
	k.mu.Lock()
	c, hops := l.conn.(*slotConn)
	if k.closed || k.lines[key] != nil || len(k.lines) >= k.most || (hops && k.chains[c.chain] >= keepPerChain) {
		k.mu.Unlock()
		l.client.Close()
		return
	}
	if hops {
		k.chains[c.chain]++
		c.rest()
	}
	k.lines[key] = l
	l.timer = time.AfterFunc(k.idle, func() {
		k.mu.Lock()
		mine := k.lines[key] == l
		if mine {
			k.drop(key, l)
		}
		k.mu.Unlock()
		if mine {
			l.client.Close()
		}
	})
	k.mu.Unlock()
}

// closeAll closes all of them, and keeps none from then on.
func (k *keeper) closeAll() {
	k.mu.Lock()
	k.closed = true
	var all []*line
	for key, l := range k.lines {
		k.drop(key, l)
		all = append(all, l)
	}
	k.mu.Unlock()
	for _, l := range all {
		l.client.Close()
	}
}

// connection gives a connection to a device: the one kept from the last run when it is there, young enough and the
// device still the one that is trusted, and one with a sign-in of its own otherwise. done gives it back, with whether it
// is fit to be used again.
func (c *Collector) connection(ctx context.Context, t collect.SSHTarget, keys collect.HostKeys) (*ssh.Client, func(good bool), error) {
	if t.Keep <= 0 {
		client, err := signIn(ctx, c.pool, t, keys, false)
		if err != nil {
			return nil, nil, err
		}
		return client, func(bool) { client.Close() }, nil
	}
	key := lineKey(t)
	l := c.keep.take(key)
	if l != nil && !c.fit(ctx, l, t, keys) {
		l.client.Close()
		l = nil
	}
	if l == nil {
		var err error
		if l, err = open(ctx, c.pool, t, keys, false); err != nil {
			return nil, nil, err
		}
	}
	return l.client, func(good bool) {
		if !good || time.Since(l.born) >= t.Keep {
			l.client.Close()
			return
		}
		c.keep.put(key, l)
	}, nil
}

// fit tells whether a kept connection can be read over once more.
func (c *Collector) fit(ctx context.Context, l *line, t collect.SSHTarget, keys collect.HostKeys) bool {
	if time.Since(l.born) >= t.Keep {
		return false
	}
	// Its place in the chain again, for as long as the run may wait for one.
	if s, ok := l.conn.(*slotConn); ok && s.wake(ctx) != nil {
		return false
	}
	// An admin may have taken the trust in its key away, or in that of a host on the way. What a sign-in finds then is
	// for that sign-in to say, and is not found over a chain that goes through such a host.
	if s, ok := l.conn.(*slotConn); ok {
		if yes, err := s.chain.trusted(ctx, keys); err != nil || !yes {
			if err == nil {
				s.chain.end()
			}
			return false
		}
	}
	if yes, err := trusted(ctx, collect.KeysVia(keys, t.Path()), t.Address, t.Port, l.keyType, l.key); err != nil || !yes {
		return false
	}
	// A machine that lost its power says nothing of it: without the question the run would wait for its whole time.
	return aliveIn(l.client, min(aliveWithin, dialTimeout))
}

// trusted tells whether a key is trusted now, without a word of it anywhere. An error is that nobody could say.
func trusted(ctx context.Context, keys collect.HostKeys, address string, port int, keyType string, key []byte) (bool, error) {
	if k, ok := keys.(collect.HostKeyTrust); ok {
		return k.Trusted(ctx, address, port, keyType, key)
	}
	return keys != nil && keys.Check(ctx, address, port, keyType, key) == nil, nil
}

// seenKey is a check of host keys that remembers the key it was shown.
type seenKey struct {
	collect.HostKeys
	keyType string
	key     []byte
}

func (s *seenKey) Check(ctx context.Context, address string, port int, keyType string, key []byte) error {
	s.keyType, s.key = keyType, key
	return s.HostKeys.Check(ctx, address, port, keyType, key)
}

// KnownTypes are those of the check behind it (collect.HostKeyTypes).
func (s *seenKey) KnownTypes(ctx context.Context, address string, port int) ([]string, error) {
	if kt, ok := s.HostKeys.(collect.HostKeyTypes); ok {
		return kt.KnownTypes(ctx, address, port)
	}
	return nil, nil
}
