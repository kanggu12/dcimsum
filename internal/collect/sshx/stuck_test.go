package sshx

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// odd is an SSH server that signs in with password "pw" and then does with each channel what
// onChan says: the ways a device can get stuck after the sign-in.
type odd struct {
	ln net.Listener
}

// newOdd starts an odd server. delay is how long the password check takes.
func newOdd(t *testing.T, delay time.Duration, onChan func(nc ssh.NewChannel)) *odd {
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
	t.Cleanup(func() { ln.Close() })
	cfg := &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
		// A slow sign-in, as sshd with UseDNS and a slow resolver or a slow PAM module.
		time.Sleep(delay)
		if string(pw) == "pw" {
			return nil, nil
		}
		return nil, fmt.Errorf("no")
	}}
	cfg.AddHostKey(key)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				sc, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					c.Close()
					return
				}
				go ssh.DiscardRequests(reqs)
				for nc := range chans {
					go onChan(nc)
				}
				sc.Wait()
			}()
		}
	}()
	return &odd{ln: ln}
}

func (o *odd) addr() (string, int) {
	a := o.ln.Addr().(*net.TCPAddr)
	return a.IP.String(), a.Port
}

func (o *odd) target() collect.SSHTarget {
	a, p := o.addr()
	return collect.SSHTarget{Name: "odd", Address: a, Port: p, Auth: collect.Auth{Username: "u", Password: "pw"}, Sudo: "none"}
}

func (o *odd) hop() collect.Hop {
	a, p := o.addr()
	return collect.Hop{Address: a, Port: p, Auth: collect.Auth{Username: "u", Password: "pw"}}
}

// collectWithin runs Collect under a context of budget and fails the test when it has not
// returned some time after the budget ran out.
func collectWithin(t *testing.T, c *Collector, tg collect.SSHTarget, budget time.Duration) (*collect.Result, time.Duration, error) {
	t.Helper()
	rctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()
	type out struct {
		res *collect.Result
		err error
	}
	done := make(chan out, 1)
	start := time.Now()
	go func() {
		res, err := c.Collect(rctx, tg, newTrust())
		done <- out{res, err}
	}()
	select {
	case o := <-done:
		return o.res, time.Since(start), o.err
	case <-time.After(budget + 5*time.Second):
		t.Fatalf("Collect is still running %s after it started; its context ended at %s", time.Since(start).Round(time.Millisecond), budget)
		return nil, 0, nil
	}
}

// A device that signs in and then never answers the session open: the run ends with its time,
// as it does when the exec request is never answered.
func TestSessionOpenNeverAnswered(t *testing.T) {
	var mu sync.Mutex
	var held []ssh.NewChannel
	o := newOdd(t, 0, func(nc ssh.NewChannel) {
		// Kept, never accepted or rejected.
		mu.Lock()
		held = append(held, nc)
		mu.Unlock()
	})
	c := New()
	defer c.Close()
	_, took, err := collectWithin(t, c, o.target(), 1500*time.Millisecond)
	wantClass(t, err, collect.Timeout)
	t.Logf("session open never answered: ended after %s: %v", took.Round(time.Millisecond), err)

	e := newOdd(t, 0, func(nc ssh.NewChannel) {
		ch, reqs, err := nc.Accept()
		if err != nil {
			return
		}
		defer ch.Close()
		for range reqs {
			// Never a reply.
		}
	})
	_, took, err = collectWithin(t, c, e.target(), 1500*time.Millisecond)
	wantClass(t, err, collect.Timeout)
	t.Logf("exec never answered: ended after %s: %v", took.Round(time.Millisecond), err)
}
