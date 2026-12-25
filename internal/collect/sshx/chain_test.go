package sshx

import (
	"context"
	"io"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// Twelve devices behind one jump host at once: a chain carries ChannelsPerChain connections, and
// the others wait for a slot for as long as their run may take, not for the dial timeout.
func TestChainSlotWaitIsTheRunsTime(t *testing.T) {
	old := dialTimeout
	dialTimeout = 300 * time.Millisecond
	defer func() { dialTimeout = old }()
	j := newServer(t, "jump", "j")
	c := New()
	defer c.Close()
	const n = 12
	var tgs []collect.SSHTarget
	for range n {
		d := newServer(t, "probe", "secret")
		d.with(func() {
			d.reply = func(in []byte, out, _ io.Writer) uint32 {
				// Each probe takes longer than the dial timeout.
				time.Sleep(time.Second)
				return probeReply("h", "root")(in, out, nil)
			}
		})
		tg := d.target()
		tg.Hops = []collect.Hop{j.hop()}
		tgs = append(tgs, tg)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	fails := map[string]int{}
	for _, tg := range tgs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if _, err := c.Collect(rctx, tg, newTrust()); err != nil {
				mu.Lock()
				fails[collect.ClassOf(err)+": "+err.Error()]++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(fails) > 0 {
		t.Fatalf("runs with 20 s each failed while waiting for a slot of the chain: %v", fails)
	}

	// A slot that never comes free in the run's time is its own failure, not a timeout of the
	// device that was never reached.
	busy := newServer(t, "probe", "secret")
	release := make(chan struct{})
	busy.with(func() {
		busy.reply = func(in []byte, out, _ io.Writer) uint32 {
			<-release
			return probeReply("h", "root")(in, out, nil)
		}
	})
	tg := busy.target()
	tg.Hops = []collect.Hop{j.hop()}
	var hold sync.WaitGroup
	for range ChannelsPerChain {
		hold.Add(1)
		go func() {
			defer hold.Done()
			c.Collect(ctx(t), tg, newTrust())
		}()
	}
	// Wait for the holders to take every slot.
	deadline := time.Now().Add(5 * time.Second)
	for busy.sessions.Load() < ChannelsPerChain && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	_, _, err := collectWithin(t, c, tg, 500*time.Millisecond)
	close(release)
	hold.Wait()
	wantClass(t, err, collect.Busy)
}

// A jump host that takes half a second to sign in works as a hop when it works straight: each
// host's sign-in has the handshake's time, not a share of the device's dial timeout.
func TestHopSignInBudget(t *testing.T) {
	oldD, oldH := dialTimeout, handshakeTimeout
	dialTimeout, handshakeTimeout = 300*time.Millisecond, 2*time.Second
	defer func() { dialTimeout, handshakeTimeout = oldD, oldH }()
	like := newServer(t, "jump", "j")
	like.with(func() { like.reply = probeReply("jump-host", "root") })
	slow := newOdd(t, 500*time.Millisecond, func(nc ssh.NewChannel) {
		switch nc.ChannelType() {
		case "session":
			like.session(nc)
		case "direct-tcpip":
			like.forward(nc)
		default:
			nc.Reject(ssh.UnknownChannelType, "no")
		}
	})
	dev := newServer(t, "probe", "secret")
	c := New()
	defer c.Close()
	if _, err := c.Collect(ctx(t), slow.target(), newTrust()); err != nil {
		t.Fatalf("straight to the slow host: %v", err)
	}
	tg := dev.target()
	tg.Hops = []collect.Hop{slow.hop()}
	if _, err := c.Collect(ctx(t), tg, newTrust()); err != nil {
		t.Fatalf("through the slow host as a hop: %v", err)
	}
}

// A jump host that takes longer than the dial timeout to answer a forward (sshd waiting on its
// own connect to a dead address) fails that run only, not the other runs on the same chain.
func TestSlowForwardKeepsTheChain(t *testing.T) {
	old := dialTimeout
	dialTimeout = 300 * time.Millisecond
	defer func() { dialTimeout = old }()
	dev := newServer(t, "probe", "secret")
	dev.with(func() {
		dev.reply = func(in []byte, out, _ io.Writer) uint32 {
			time.Sleep(3 * time.Second)
			return probeReply("host-a", "root")(in, out, nil)
		}
	})
	// Forwards like sshd, but a connect to port 1 hangs for 2 s and then fails.
	jump := newOdd(t, 0, func(nc ssh.NewChannel) {
		if nc.ChannelType() != "direct-tcpip" {
			nc.Reject(ssh.UnknownChannelType, "no")
			return
		}
		var p struct {
			Host       string
			Port       uint32
			OriginHost string
			OriginPort uint32
		}
		ssh.Unmarshal(nc.ExtraData(), &p)
		if p.Port == 1 {
			time.Sleep(2 * time.Second)
			nc.Reject(ssh.ConnectionFailed, "connect timed out")
			return
		}
		c, err := net.Dial("tcp", net.JoinHostPort(p.Host, strconv.Itoa(int(p.Port))))
		if err != nil {
			nc.Reject(ssh.ConnectionFailed, err.Error())
			return
		}
		ch, reqs, err := nc.Accept()
		if err != nil {
			c.Close()
			return
		}
		go ssh.DiscardRequests(reqs)
		go func() { io.Copy(ch, c); ch.CloseWrite() }()
		io.Copy(c, ch)
		c.Close()
		ch.Close()
	})
	c := New()
	defer c.Close()
	hops := []collect.Hop{jump.hop()}
	a := dev.target()
	a.Hops = hops
	b := collect.SSHTarget{Name: "dead", Address: "127.0.0.1", Port: 1, Hops: hops, Auth: a.Auth, Sudo: "none"}
	var wg sync.WaitGroup
	var errA error
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, errA = c.Collect(ctx(t), a, newTrust())
	}()
	// A is running its probe through the chain by now.
	time.Sleep(500 * time.Millisecond)
	// The BMC side dials the dead address through the same chain, then the SSH side does.
	conn, errB := c.Dialer(collect.Path{Hops: hops}, newTrust())(ctx(t), "tcp", "127.0.0.1:1")
	if conn != nil {
		conn.Close()
	}
	_, errC := c.Collect(ctx(t), b, newTrust())
	wg.Wait()
	if errA != nil {
		t.Fatalf("a run on the same chain failed when another run's forward was slow: %v", errA)
	}
	wantClass(t, errB, collect.Unreachable)
	wantClass(t, errC, collect.Unreachable)
}
