package sshx

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"strconv"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// pool keeps the connections to jump hosts. Many devices sit behind one jump host, and signing
// in to it once per device would be hundreds of sign-ins an hour in its log, and as many
// chances to trip its limits; so the connections of a chain of hosts are made once and shared,
// at most ChannelsPerChain at a time, and closed after IdleClose without use.
type pool struct {
	mu     sync.Mutex
	chains map[string]*chain
	// fails are chains that failed lately, by key, with when to try again: a jump host that
	// refused a credential is not asked again by every device behind it.
	fails map[string]failure
	// dial opens a TCP connection to the first host; tests replace it.
	dial func(ctx context.Context, network, address string) (net.Conn, error)
	// idle is how long an unused chain stays open.
	idle time.Duration
	// slots is how many channels a chain carries at once.
	slots int
	// wait is how long the last host may take to open a connection; that of the device (patience) when zero.
	wait time.Duration
}

// failure is a remembered failure of a chain.
type failure struct {
	err   error
	until time.Time
}

// How long a failure is remembered: an auth failure until someone fixes the credential (or asks
// for a collection now), anything else only long enough to spare a host a burst of attempts.
const (
	authFailureMemory  = 30 * time.Minute
	otherFailureMemory = 15 * time.Second
)

// chain is the connections through one list of hosts.
type chain struct {
	key   string
	path  collect.Path
	slots chan struct{}
	// lock is held while connecting, so that the devices waiting for a chain connect it once.
	// It is a channel and not a mutex so that a run waits for it only as long as its own time.
	lock chan struct{}
	// mu guards clients.
	mu      sync.Mutex
	clients []*ssh.Client
	// seen are the keys that the hosts showed when they were connected.
	seen []*seenKey
	// users is how many runs hold the chain; guarded by pool.mu.
	users int
	timer *time.Timer
}

func newPool() *pool {
	d := &net.Dialer{Timeout: DialTimeout, KeepAlive: 30 * time.Second}
	return &pool{chains: map[string]*chain{}, fails: map[string]failure{}, dial: d.DialContext, idle: IdleClose, slots: ChannelsPerChain}
}

// chainKey names a chain by where it begins, its hosts and who signs in to them. The secrets are hashed into
// it: a fixed credential is a new chain, so a remembered failure of the old one does not apply.
func chainKey(p collect.Path) string {
	h := sha256.New()
	if p.Gateway != nil {
		// The same address is another machine behind another gateway.
		h.Write([]byte("gateway:" + strconv.FormatInt(p.Gateway.ID, 10) + "\n"))
	}
	for _, hop := range p.Hops {
		for _, part := range [][]byte{[]byte(hop.Address), []byte(strconv.Itoa(hop.Port)), []byte(hop.Auth.Username),
			[]byte(hop.Auth.Password), hop.Auth.PrivateKey, hop.Auth.Passphrase} {
			// The length first, so that no two lists of parts write the same bytes.
			h.Write([]byte(strconv.Itoa(len(part)) + ":"))
			h.Write(part)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// forget drops the remembered failures.
func (p *pool) forget() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fails = map[string]failure{}
}

// closeAll closes every chain.
func (p *pool) closeAll() {
	p.mu.Lock()
	var all []*chain
	for k, ch := range p.chains {
		if ch.timer != nil {
			ch.timer.Stop()
		}
		all = append(all, ch)
		delete(p.chains, k)
	}
	p.mu.Unlock()
	// Each under its own lock, and not under the pool's: a run connecting a chain holds the
	// chain's lock and may wait for the pool's. Waiting for a connect that is going on lets its
	// connections be closed here, instead of kept by a chain that is no longer listed.
	for _, ch := range all {
		ch.lock <- struct{}{}
		ch.mu.Lock()
		ch.close()
		ch.mu.Unlock()
		<-ch.lock
	}
}

// close closes a chain's connections, the last first.
func (ch *chain) close() {
	for i := len(ch.clients) - 1; i >= 0; i-- {
		ch.clients[i].Close()
	}
	ch.clients = nil
}

// first opens the TCP connection that a way begins with: from its gateway, or from here.
func (p *pool) first(ctx context.Context, g *collect.Gateway, address string) (net.Conn, error) {
	if g != nil {
		return g.Dial(ctx, "tcp", address)
	}
	return p.dial(ctx, "tcp", address)
}

// take gets the chain for the hosts of a path and holds it, connected; put gives it back.
func (p *pool) take(ctx context.Context, path collect.Path, keys collect.HostKeys) (*chain, *ssh.Client, error) {
	key := chainKey(path)
	p.mu.Lock()
	if f, ok := p.fails[key]; ok {
		if time.Now().Before(f.until) {
			p.mu.Unlock()
			return nil, nil, f.err
		}
		delete(p.fails, key)
	}
	ch := p.chains[key]
	if ch == nil {
		ch = &chain{key: key, path: path, slots: make(chan struct{}, p.slots), lock: make(chan struct{}, 1)}
		p.chains[key] = ch
	}
	ch.users++
	if ch.timer != nil {
		ch.timer.Stop()
		ch.timer = nil
	}
	p.mu.Unlock()

	// Wait for a run that is connecting the chain, but no longer than this run may take: the
	// connect has the time of the run that does it, which can be longer than this one's.
	select {
	case ch.lock <- struct{}{}:
	case <-ctx.Done():
		p.put(ch)
		return nil, nil, classify(ctx.Err(), stageRun)
	}
	defer func() { <-ch.lock }()
	ch.mu.Lock()
	if len(ch.clients) > 0 {
		last := ch.clients[len(ch.clients)-1]
		ch.mu.Unlock()
		// A host whose key an admin took the trust from is left, however long the chain has been in use.
		if yes, err := ch.trusted(ctx, keys); err != nil || yes {
			return ch, last, nil
		}
		ch.end()
	} else {
		ch.mu.Unlock()
	}
	// Another run may have failed to connect the chain while this one waited for it.
	p.mu.Lock()
	f, failed := p.fails[key]
	p.mu.Unlock()
	if failed && time.Now().Before(f.until) {
		p.put(ch)
		return nil, nil, f.err
	}
	lost := path.Gateway.Noted()
	clients, seen, err := p.connect(ctx, path, keys)
	if err != nil {
		p.put(ch)
		// A run that was stopped says nothing about the host: it is not remembered. Neither does one whose gateway was
		// away or was lost meanwhile.
		if ctx.Err() == nil && collect.ClassOf(err) != collect.GatewayOffline && !lost() {
			memory := otherFailureMemory
			if collect.ClassOf(err) == collect.AuthFailed || collect.ClassOf(err) == collect.HostKeyChanged {
				memory = authFailureMemory
			}
			p.mu.Lock()
			p.fails[key] = failure{err: err, until: time.Now().Add(memory)}
			p.mu.Unlock()
		}
		return nil, nil, err
	}
	last := clients[len(clients)-1]
	ch.mu.Lock()
	ch.clients, ch.seen = clients, seen
	ch.mu.Unlock()
	// When any host of the chain goes away, the last connection ends with it; the chain is
	// then connected again by the next run.
	go func() {
		last.Wait()
		ch.mu.Lock()
		if len(ch.clients) > 0 && ch.clients[len(ch.clients)-1] == last {
			ch.close()
		}
		ch.mu.Unlock()
	}()
	return ch, last, nil
}

// put gives a chain back; the last to give it back starts its idle time.
func (p *pool) put(ch *chain) {
	p.mu.Lock()
	defer p.mu.Unlock()
	ch.users--
	if ch.users > 0 {
		return
	}
	ch.timer = time.AfterFunc(p.idle, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		// Taken again meanwhile: still in use.
		if ch.users > 0 || p.chains[ch.key] != ch {
			return
		}
		delete(p.chains, ch.key)
		ch.mu.Lock()
		ch.close()
		ch.mu.Unlock()
	})
}

// drop closes a chain whose last connection failed, so that the next take connects it again.
func (ch *chain) drop(last *ssh.Client) {
	ch.mu.Lock()
	defer ch.mu.Unlock()
	if len(ch.clients) > 0 && ch.clients[len(ch.clients)-1] == last {
		ch.close()
	}
}

// connect signs in to each host in turn, each through the one before.
func (p *pool) connect(ctx context.Context, path collect.Path, keys collect.HostKeys) ([]*ssh.Client, []*seenKey, error) {
	hops := path.Hops
	var clients []*ssh.Client
	var seen []*seenKey
	fail := func(i int, err error) ([]*ssh.Client, []*seenKey, error) {
		for j := len(clients) - 1; j >= 0; j-- {
			clients[j].Close()
		}
		if collect.ClassOf(err) == collect.GatewayOffline {
			// No host was asked for anything.
			return nil, nil, err
		}
		return nil, nil, &collect.HopError{Hop: i, Address: hops[i].Address, Err: err}
	}
	for i, hop := range hops {
		var dial func(ctx context.Context) (net.Conn, error)
		target := hostPort(hop.Address, hop.Port)
		// Each host has its own dialTimeout for the connect and HandshakeTimeout for the
		// sign-in; the chain as a whole has the run's time.
		if i == 0 {
			dial = func(ctx context.Context) (net.Conn, error) {
				return dialWithin(ctx, dialTimeout, func(ctx context.Context) (net.Conn, error) { return p.first(ctx, path.Gateway, target) })
			}
		} else {
			prev := clients[i-1]
			dial = func(ctx context.Context) (net.Conn, error) {
				return dialWithin(ctx, dialTimeout, func(ctx context.Context) (net.Conn, error) { return prev.DialContext(ctx, "tcp", target) })
			}
		}
		// Each host's key is checked as reached through the hosts before it.
		key := &seenKey{HostKeys: collect.KeysVia(keys, path.Part(i))}
		var check collect.HostKeys = key
		if key.HostKeys == nil {
			check = nil
		}
		c, err := connectHost(ctx, dial, hop.Address, hop.Port, hop.Auth, check, false)
		if err != nil {
			return fail(i, err)
		}
		clients, seen = append(clients, c), append(seen, key)
	}
	return clients, seen, nil
}

// trusted tells whether the keys that the hosts of a chain showed are still the trusted ones. One that is not
// connected has none to ask about.
func (ch *chain) trusted(ctx context.Context, keys collect.HostKeys) (bool, error) {
	ch.mu.Lock()
	seen := ch.seen
	if len(ch.clients) == 0 {
		seen = nil
	}
	ch.mu.Unlock()
	for i, k := range seen {
		if k.HostKeys == nil {
			continue
		}
		if yes, err := trusted(ctx, collect.KeysVia(keys, ch.path.Part(i)), ch.path.Hops[i].Address, ch.path.Hops[i].Port, k.keyType, k.key); err != nil || !yes {
			return false, err
		}
	}
	return true, nil
}

// end closes the connections of a chain, whoever uses them, so that the next one signs in to its hosts again.
func (ch *chain) end() {
	ch.mu.Lock()
	defer ch.mu.Unlock()
	ch.close()
}

// dialThrough opens a TCP connection to address through a chain, holding one of its slots until
// the connection is closed. A chain whose connection died since it was last used is connected
// again once.
func (p *pool) dialThrough(ctx context.Context, path collect.Path, keys collect.HostKeys, address string) (net.Conn, error) {
	for attempt := 0; ; attempt++ {
		ch, last, err := p.take(ctx, path, keys)
		if err != nil {
			return nil, err
		}
		// Wait for a slot as long as the run may take: devices behind one jump host take
		// turns, and a probe takes longer than a connect.
		select {
		case ch.slots <- struct{}{}:
		case <-ctx.Done():
			p.put(ch)
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				// The device was never reached; the jump host was busy with others.
				return nil, &collect.Error{Class: collect.Busy, Detail: "every connection through the jump hosts was in use for the whole run", Err: ctx.Err()}
			}
			return nil, classify(ctx.Err(), stageRun)
		}
		release := func() {
			<-ch.slots
			p.put(ch)
		}
		wait := p.wait
		if wait == 0 {
			wait = patience(ctx)
		}
		dctx, cancel := context.WithTimeout(ctx, wait)
		conn, err := last.DialContext(dctx, "tcp", address)
		cancel()
		if err == nil {
			return &slotConn{Conn: conn, pool: p, chain: ch}, nil
		}
		release()
		var refused *ssh.OpenChannelError
		if errors.As(err, &refused) || ctx.Err() != nil || attempt > 0 {
			// The last host answered and could not reach the address: the address is
			// unreachable from there, which is not the chain's fault.
			return nil, classify(err, stageDial)
		}
		if errors.Is(err, context.DeadlineExceeded) && alive(last) {
			// The last host is there and has not opened the connection in time: sshd waits
			// for its own connect to an address that does not answer. Only this run fails;
			// the chain carries other runs and stays.
			return nil, classify(err, stageDial)
		}
		// The connection to the last host is gone: connect the chain again and try once more.
		ch.drop(last)
	}
}

// alive tells whether an SSH connection still answers, by a request that every server answers
// (with a no, when it does not know it).
func alive(c *ssh.Client) bool { return aliveIn(c, dialTimeout) }

func aliveIn(c *ssh.Client, within time.Duration) bool {
	done := make(chan bool, 1)
	go func() {
		_, _, err := c.SendRequest("keepalive@openssh.com", true, nil)
		done <- err == nil
	}()
	select {
	case ok := <-done:
		return ok
	case <-time.After(within):
		return false
	}
}

// slotConn is a connection through a chain that gives its slot back when closed.
type slotConn struct {
	net.Conn
	pool  *pool
	chain *chain
	mu    sync.Mutex
	// resting is while it is kept for later and nothing goes over it: it has no slot then, and holds the chain only.
	resting, closed bool
}

func (c *slotConn) Close() error {
	err := c.Conn.Close()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return err
	}
	c.closed = true
	if !c.resting {
		<-c.chain.slots
	}
	c.pool.put(c.chain)
	return err
}

// rest gives the slot back while the connection is kept.
func (c *slotConn) rest() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed && !c.resting {
		c.resting = true
		<-c.chain.slots
	}
}

// wake waits for a slot again.
func (c *slotConn) wake(ctx context.Context) error {
	select {
	case c.chain.slots <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || !c.resting {
		<-c.chain.slots
		return net.ErrClosed
	}
	c.resting = false
	return nil
}
