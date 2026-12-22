//go:build lab

package hw_test

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/ipmi"
)

// port is an open serial port, and what it has said.
type port struct {
	collect.Terminal
	said chan string
	all  string
	// end is why it ended, once said is closed.
	end error
}

func openPort(t *testing.T, force bool) (*port, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	term, err := ipmi.New(nil).Serial(ctx, target("ipmi1", ipmi1, "ipmi", ipmiUser, ipmiPass, newPins()), force)
	if err != nil {
		return nil, err
	}
	p := &port{Terminal: term, said: make(chan string, 64)}
	t.Cleanup(func() { term.Close() })
	go func() {
		defer close(p.said)
		b := make([]byte, 4096)
		for {
			n, err := term.Read(b)
			if n > 0 {
				p.said <- string(b[:n])
			}
			if err != nil {
				p.end = err
				return
			}
		}
	}()
	return p, nil
}

func (p *port) until(t *testing.T, want string) {
	t.Helper()
	late := time.After(20 * time.Second)
	for !strings.Contains(p.all, want) {
		select {
		case s, ok := <-p.said:
			if !ok {
				t.Fatalf("ended before %q: %q", want, p.all)
			}
			p.all += s
		case <-late:
			t.Fatalf("waiting for %q: %q", want, p.all)
		}
	}
	p.all = ""
}

// Serial over LAN with a BMC that another project wrote.
func TestLabSerial(t *testing.T) {
	p, err := openPort(t, false)
	if err != nil {
		t.Fatal(err)
	}
	say := func(p *port, s string) {
		t.Helper()
		if _, err := io.WriteString(p, s); err != nil {
			t.Fatal(err)
		}
	}
	say(p, "\r")
	p.until(t, "login: ")
	say(p, "lee\r")
	p.until(t, "Login of lee noted.")
	// More than one packet of it, both ways.
	long := strings.Repeat("0123456789", 60)
	say(p, long+"\r")
	p.until(t, "Login of "+long+" noted.")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := p.Break(ctx); err != nil {
		t.Fatalf("a break: %v", err)
	}
	// The simulator hands a break on over TCP as telnet writes it, so the port repeats it.
	say(p, "kim\r")
	p.until(t, "Login of \xff\xf3kim noted.")

	// A port has one console.
	if _, err := openPort(t, false); collect.ClassOf(err) != collect.InUse {
		t.Fatalf("opened twice: %v", err)
	}
	q, err := openPort(t, true)
	if err != nil {
		t.Fatalf("taken by force: %v", err)
	}
	say(q, "choi\r")
	q.until(t, "Login of choi noted.")
	// This simulator says nothing to the one who had it. They are told all the same, and take nothing
	// back, also when they type on.
	say(p, "lee\r")
	for late := time.After(20 * time.Second); ; {
		select {
		case _, ok := <-p.said:
			if ok {
				continue
			}
			if collect.ClassOf(p.end) != collect.InUse {
				t.Fatalf("the one the port was taken from is told %v", p.end)
			}
		case <-late:
			t.Fatal("the one the port was taken from is not told")
		}
		break
	}
	p.Close()
	say(q, "jang\r")
	q.until(t, "Login of jang noted.")
	// Closed, it is free for the next.
	q.Close()
	r, err := openPort(t, false)
	if err != nil {
		t.Fatalf("after it was closed: %v", err)
	}
	say(r, "park\r")
	r.until(t, "Login of park noted.")
}
