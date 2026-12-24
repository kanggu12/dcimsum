package sshx

import (
	"fmt"
	"io"

	"runtime"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// kept is a server's target whose connection is used again for an hour.
func (s *server) kept() collect.SSHTarget {
	t := s.target()
	t.DeviceID, t.Keep = 7, time.Hour
	return t
}

func read(t *testing.T, c *Collector, tg collect.SSHTarget, tr collect.HostKeys) {
	t.Helper()
	res, err := c.Collect(ctx(t), tg, tr)
	if err != nil {
		t.Fatal(err)
	}
	if res.Facts["os.hostname"] != "host-x" {
		t.Fatalf("facts %v", res.Facts)
	}
}

// TestKept: twelve reads are one sign-in, and what makes a connection unfit is met by a new one within the same read.
func TestKept(t *testing.T) {
	s := newServer(t, "probe", "secret")
	c := New()
	defer c.Close()
	tr, tg := newTrust(), s.kept()
	for range 12 {
		read(t, c, tg, tr)
	}
	if n := s.conns.Load(); n != 1 {
		t.Fatalf("%d sign-ins for twelve reads", n)
	}

	// Without Keep, as for one a person asked for, there is a sign-in of its own, and the kept one stays.
	once := tg
	once.Keep = 0
	read(t, c, once, tr)
	read(t, c, tg, tr)
	if n := s.conns.Load(); n != 2 {
		t.Fatalf("%d sign-ins after a read of its own", n)
	}

	// The other side has closed it since: the read does not fail for that.
	c.keep.mu.Lock()
	for _, l := range c.keep.lines {
		l.conn.Close()
	}
	c.keep.mu.Unlock()
	read(t, c, tg, tr)
	if n := s.conns.Load(); n != 3 {
		t.Fatalf("%d sign-ins after the connection was lost", n)
	}

	// Older than it may be.
	c.keep.mu.Lock()
	for _, l := range c.keep.lines {
		l.born = l.born.Add(-time.Hour)
	}
	c.keep.mu.Unlock()
	read(t, c, tg, tr)
	if n := s.conns.Load(); n != 4 {
		t.Fatalf("%d sign-ins after an hour", n)
	}

	// Another account is another connection.
	s.with(func() { s.password = "changed" })
	tg.Auth.Password = "changed"
	read(t, c, tg, tr)
	if n := s.conns.Load(); n != 5 {
		t.Fatalf("%d sign-ins after the credential was changed", n)
	}
}

// TestKeptKeyNoLongerTrusted: the trust in a device's key is asked for with every read, not only at the sign-in.
func TestKeptKeyNoLongerTrusted(t *testing.T) {
	s := newServer(t, "probe", "secret")
	c := New()
	defer c.Close()
	tg := s.kept()
	read(t, c, tg, newTrust())
	// Another key is trusted for the address now.
	other := newServer(t, "x", "x")
	tr := newTrust()
	if err := tr.Check(ctx(t), tg.Address, tg.Port, other.key.PublicKey().Type(), other.key.PublicKey().Marshal()); err != nil {
		t.Fatal(err)
	}
	_, err := c.Collect(ctx(t), tg, tr)
	wantClass(t, err, collect.HostKeyChanged)
}

// TestKeptThroughHops: a connection that rests takes none of the places of its jump host, and dies with it.
func TestKeptThroughHops(t *testing.T) {
	j := newServer(t, "jump", "j")
	c := New()
	defer c.Close()
	tr := newTrust()
	var targets []collect.SSHTarget
	for i := range ChannelsPerChain + 4 {
		dev := newServer(t, "probe", "secret")
		tg := dev.kept()
		tg.DeviceID, tg.Hops = int64(i+1), []collect.Hop{j.hop()}
		targets = append(targets, tg)
	}
	round := func() {
		t.Helper()
		var wg sync.WaitGroup
		for _, tg := range targets {
			wg.Go(func() {
				if _, err := c.Collect(ctx(t), tg, tr); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
	}
	round()
	round()
	if j.conns.Load() != 1 || int(j.forwards.Load()) != len(targets) || int(j.active.Load()) != len(targets) {
		t.Fatalf("%d connections, %d forwards, %d open for %d devices read twice", j.conns.Load(), j.forwards.Load(), j.active.Load(), len(targets))
	}
	// Every place is free while they rest.
	c.pool.mu.Lock()
	for _, ch := range c.pool.chains {
		if len(ch.slots) != 0 {
			t.Errorf("%d places taken by connections that rest", len(ch.slots))
		}
		ch.mu.Lock()
		ch.clients[0].Close()
		ch.mu.Unlock()
	}
	c.pool.mu.Unlock()
	// The jump host was restarted: the next round connects everything again and nothing fails.
	round()
	if j.conns.Load() != 2 {
		t.Fatalf("%d connections to the jump host", j.conns.Load())
	}
	c.keep.closeAll()
	c.pool.mu.Lock()
	defer c.pool.mu.Unlock()
	for _, ch := range c.pool.chains {
		if ch.users != 0 || len(ch.slots) != 0 {
			t.Errorf("after the last was closed the chain has %d users and %d places taken", ch.users, len(ch.slots))
		}
	}
}

// TestKeptNotAfterAFailure: a run that broke off leaves its connection to nobody.
func TestKeptNotAfterAFailure(t *testing.T) {
	s := newServer(t, "probe", "secret")
	c := New()
	defer c.Close()
	tg, tr := s.kept(), newTrust()
	bad := true
	reply := s.reply
	s.with(func() {
		s.reply = func(in []byte, out, errOut io.Writer) uint32 {
			if bad {
				fmt.Fprint(errOut, "This account is currently not available.")
				return 1
			}
			return reply(in, out, errOut)
		}
	})
	if _, err := c.Collect(ctx(t), tg, tr); err == nil {
		t.Fatal("a shell that refuses commands was read")
	}
	if n := len(c.keep.lines); n != 0 {
		t.Fatalf("%d connections kept after a failure", n)
	}
	s.with(func() { bad = false })
	read(t, c, tg, tr)
	if n := len(c.keep.lines); n != 1 {
		t.Fatalf("%d connections kept", n)
	}
	// Two runs of one device at once: the second has a connection of its own, and one is kept.
	l := c.keep.take(lineKey(tg))
	read(t, c, tg, tr)
	c.keep.put(lineKey(tg), l)
	if n := len(c.keep.lines); n != 1 {
		t.Fatalf("%d connections of one device", n)
	}
	for i := 0; s.open.Load() != 1 && i < 100; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if n := s.open.Load(); n != 1 {
		t.Fatalf("%d connections open at the device", n)
	}
}

// TestKeeperLimits: no more than so many are kept, and one that nobody comes for is closed.
func TestKeeperLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k := newKeeper()
		k.most = 2
		var gone []int
		fake := func(i int) *line {
			return &line{client: &ssh.Client{Conn: &closing{f: func() { gone = append(gone, i) }}}, born: time.Now()}
		}
		for i := range 3 {
			k.put(fmt.Sprint(i), fake(i))
		}
		if len(k.lines) != 2 || len(gone) != 1 || gone[0] != 2 {
			t.Fatalf("%d kept, %v closed", len(k.lines), gone)
		}
		time.Sleep(collect.KeepIdle - time.Minute)
		if l := k.take("1"); l == nil {
			t.Fatal("closed before its time")
		} else {
			k.put("1", l)
		}
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if len(k.lines) != 1 || len(gone) != 2 || gone[1] != 0 {
			t.Fatalf("%d kept, %v closed", len(k.lines), gone)
		}
		k.closeAll()
		k.put("9", fake(9))
		if len(k.lines) != 0 || len(gone) != 4 {
			t.Fatalf("after the end %d kept, %v closed", len(k.lines), gone)
		}
	})
}

// closing is a connection that only tells of its end.
type closing struct {
	ssh.Conn
	f func()
}

func (c *closing) Close() error { c.f(); return nil }

// TestKeptCost says what a kept connection takes here, for docs/collection.md.
func TestKeptCost(t *testing.T) {
	const n = 200
	s := newServer(t, "probe", "secret")
	c := New()
	defer c.Close()
	tr := newTrust()
	heap := func() uint64 {
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapInuse + m.StackInuse
	}
	was := heap()
	for i := range n {
		tg := s.kept()
		tg.DeviceID = int64(i + 1)
		read(t, c, tg, tr)
	}
	if len(c.keep.lines) != n {
		t.Fatalf("%d kept", len(c.keep.lines))
	}
	// The other end of each is in this process too.
	each := (heap() - was) / n / 1024
	t.Logf("%d KiB for each, with its server", each)
	if each > 400 {
		t.Errorf("%d KiB for each connection and its server", each)
	}
}
