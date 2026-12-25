package sshx

import (
	"context"
	"errors"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// byWay trusts keys by the way they were seen on, as collect's store does.
type byWay struct {
	mu   *sync.Mutex
	ways map[string]*trust
	*trust
}

func newByWay() *byWay {
	b := &byWay{mu: &sync.Mutex{}, ways: map[string]*trust{}}
	b.trust = b.of("")
	return b
}

func (b *byWay) of(chain string) *trust {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ways[chain] == nil {
		b.ways[chain] = newTrust()
	}
	return b.ways[chain]
}

func (b *byWay) Via(chain string) collect.HostKeys { return b.of(chain) }

// site is a gateway to a network of a few machines, by their addresses there.
func site(id int64, dials *atomic.Int32, gone *atomic.Bool, there map[string]*server) *collect.Gateway {
	return &collect.Gateway{ID: id, Name: "site", Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
		dials.Add(1)
		if gone.Load() {
			return nil, collect.Errorf(collect.GatewayOffline, "the gateway is not connected")
		}
		host, _, _ := net.SplitHostPort(address)
		s := there[host]
		if s == nil {
			return nil, collect.Errorf(collect.GatewayRefused, "the gateway does not go to %s", host)
		}
		return (&net.Dialer{}).DialContext(ctx, network, s.ln.Addr().String())
	}}
}

// The same address behind two gateways is two machines, with two keys and two connections; and a jump host behind a
// gateway is reached from it.
func TestFromGateways(t *testing.T) {
	one, two := newServer(t, "probe", "secret"), newServer(t, "probe", "secret")
	one.with(func() { one.reply = probeReply("one", "root") })
	two.with(func() { two.reply = probeReply("two", "root") })
	jump := newServer(t, "jump", "j")
	inner := newServer(t, "probe", "secret")
	inner.with(func() { inner.reply = probeReply("inner", "root") })
	var dials atomic.Int32
	var gone atomic.Bool
	busan := site(1, &dials, &gone, map[string]*server{"10.0.0.4": one, "10.0.0.1": jump})
	seoul := site(2, &dials, &gone, map[string]*server{"10.0.0.4": two})
	keys := newByWay()
	c := New()
	defer c.Close()
	target := func(g *collect.Gateway) collect.SSHTarget {
		return collect.SSHTarget{DeviceID: 7, Name: "t", Address: "10.0.0.4", Port: 22, Gateway: g, Auth: collect.Auth{Username: "probe", Password: "secret"}, Sudo: "none"}
	}
	read := func(tg collect.SSHTarget, want string) {
		t.Helper()
		r, err := c.Collect(ctx(t), tg, keys)
		if err != nil {
			t.Fatal(err)
		}
		if r.Facts["os.hostname"] != want {
			t.Errorf("%v answered, not %s", r.Facts["os.hostname"], want)
		}
	}
	for range 2 {
		read(target(busan), "one")
		read(target(seoul), "two")
	}
	through := target(busan)
	h := jump.hop()
	h.Address, h.Port = "10.0.0.1", 22
	through.DeviceID, through.Hops = 8, []collect.Hop{h}
	a, p := inner.addr()
	through.Address, through.Port = a, p
	read(through, "inner")
	// A jump host of the same address behind the other gateway is another one, with another connection.
	jump2, inner2 := newServer(t, "jump", "j"), newServer(t, "probe", "secret")
	inner2.with(func() { inner2.reply = probeReply("inner of the other", "root") })
	far := through
	far.DeviceID, far.Gateway = 12, site(2, &dials, &gone, map[string]*server{"10.0.0.1": jump2})
	far.Address, far.Port = inner2.addr()
	read(far, "inner of the other")
	if jump2.forwards.Load() == 0 {
		t.Errorf("the other jump host carried %d connections", jump2.forwards.Load())
	}
	var ways []string
	for w, tr := range keys.ways {
		if len(tr.keys) > 0 {
			ways = append(ways, w)
		}
	}
	slices.Sort(ways)
	if !slices.Equal(ways, []string{"gateway#1", "gateway#1>10.0.0.1:22", "gateway#2", "gateway#2>10.0.0.1:22"}) {
		t.Errorf("keys are kept as seen on %q", ways)
	}

	// Its own answers come through as they are, also when they are of the way to a jump host, and one that was away is
	// asked again at once.
	other := target(busan)
	other.DeviceID, other.Address = 9, "10.0.0.99"
	_, err := c.Collect(ctx(t), other, keys)
	wantClass(t, err, collect.GatewayRefused)
	gone.Store(true)
	h.Address = "10.0.0.2"
	busan.Dial = site(1, &dials, &gone, map[string]*server{"10.0.0.2": jump}).Dial
	through.Hops = []collect.Hop{h}
	through.DeviceID = 10
	_, err = c.Collect(ctx(t), through, keys)
	wantClass(t, err, collect.GatewayOffline)
	if errors.As(err, new(*collect.HopError)) {
		t.Errorf("the jump host is said to have failed, which nobody asked: %v", err)
	}
	gone.Store(false)
	read(through, "inner")

	// One that is lost while a jump host signs in says nothing of the host, which is tried again when it is back.
	h.Address = "10.0.0.3"
	through.Hops, through.DeviceID = []collect.Hop{h}, 11
	lost := true
	busan.Watch = func() func() bool { return func() bool { return lost } }
	busan.Dial = func(context.Context, string, string) (net.Conn, error) {
		a, b := net.Pipe()
		b.Close()
		return a, nil
	}
	if _, err = c.Collect(ctx(t), through, keys); err == nil {
		t.Fatal("read over a line that broke")
	}
	lost = false
	busan.Dial = site(1, &dials, &gone, map[string]*server{"10.0.0.3": jump}).Dial
	read(through, "inner")
}
