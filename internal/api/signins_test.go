package api

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// behindProxy has the test's requests come from the address each names in X-Forwarded-For, as
// through a reverse proxy on this machine.
func (e *env) behindProxy() {
	e.srv.cfg.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
}

// A flood of sign-ins from one address fills its own share of the password checks and not the
// queue: somebody elsewhere signs in while it goes on.
func TestSignInDuringAFloodFromElsewhere(t *testing.T) {
	e := newEnv(t)
	e.setup()
	e.behindProxy()
	stop := make(chan struct{})
	turnedAway := make(chan struct{})
	var once sync.Once
	var wg sync.WaitGroup
	// More at once than run and wait together on any machine.
	for i := range 100 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; ; n++ {
				select {
				case <-stop:
					return
				default:
				}
				// Names that do not exist: the same one again would be made to wait before its check.
				r := e.client().do("POST", "/auth/login", map[string]any{"username": fmt.Sprintf("nobody%d-%d", i, n), "password": "not a password"}, "X-Forwarded-For", "203.0.113.7")
				if r.status == 503 {
					once.Do(func() { close(turnedAway) })
				}
			}
		}()
	}
	defer wg.Wait()
	defer close(stop)
	// From the first one turned away on, the flood has all that it gets.
	select {
	case <-turnedAway:
	case <-time.After(30 * time.Second):
		t.Fatal("a hundred sign-ins at once were all checked")
	}
	for i := range 5 {
		r := e.client().do("POST", "/auth/login", map[string]any{"username": "admin", "password": "correct horse battery"}, "X-Forwarded-For", "198.51.100."+strconv.Itoa(i+1))
		if r.status != 200 {
			t.Fatalf("a sign-in from another address: %d %s", r.status, r.raw)
		}
	}
}

// Wrong passwords sent at the same moment are counted as they are let in: three are checked, and
// the rest wait for the second that the third costs. Counted once checked, all of them were.
func TestWrongPasswordsAtOnceAreCounted(t *testing.T) {
	e := newEnv(t)
	e.setup()
	var mu sync.Mutex
	codes := map[int]int{}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := e.client().do("POST", "/auth/login", map[string]any{"username": "admin", "password": "not the password"})
			mu.Lock()
			defer mu.Unlock()
			codes[r.status]++
			if after := r.header.Get("Retry-After"); r.status == 429 && after != "1" {
				t.Errorf("told to wait %s seconds, want 1: more than three were counted as failures", after)
			}
		}()
	}
	wg.Wait()
	if codes[429] < 6 || codes[401]+codes[429] != 8 {
		t.Fatalf("answers %v, want 429 for all but the first two", codes)
	}
}

// Every refused sign-in is in the log by number, with at most one line for each address in each
// stretch of time, and the first at once.
func TestRefusedSignInsAreLogged(t *testing.T) {
	e := newEnv(t)
	e.setup()
	e.behindProxy()
	out := &lockedBuffer{}
	e.srv.refusals.log = slog.New(slog.NewTextHandler(out, nil))
	e.srv.refusals.every = 2 * time.Second
	lines := func(ip string) (n, sum int) {
		for _, m := range regexp.MustCompile(`msg="refused sign-in" count=(\d+) ip=`+regexp.QuoteMeta(ip)+` `).FindAllStringSubmatch(out.String(), -1) {
			c, _ := strconv.Atoi(m[1])
			n, sum = n+1, sum+c
		}
		return n, sum
	}
	wrong := map[string]any{"username": "admin", "password": "not the password"}
	start := time.Now()
	// Two wrong ones, one that starts a wait, and two that meet it.
	for range 5 {
		e.client().do("POST", "/auth/login", wrong, "X-Forwarded-For", "203.0.113.7")
	}
	e.client().do("POST", "/auth/login", wrong, "X-Forwarded-For", "198.51.100.9").want(t, 401)
	// Somebody let in is no refusal.
	e.client().do("POST", "/auth/login", map[string]any{"username": "admin", "password": "correct horse battery"}, "X-Forwarded-For", "192.0.2.5").want(t, 200)
	if n, sum := lines("198.51.100.9"); n != 1 || sum != 1 {
		t.Fatalf("one wrong password: %d lines for %d\n%s", n, sum, out)
	}
	if n, sum := lines("203.0.113.7"); time.Since(start) < e.srv.refusals.every && (n != 1 || sum != 1) {
		t.Fatalf("five at once: %d lines for %d, want the first one only\n%s", n, sum, out)
	}
	// The others follow in a line of their own, all of them.
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		n, sum := lines("203.0.113.7")
		if sum == 5 {
			// One line at the start, and one for each stretch that has gone by.
			if most := 1 + int(time.Since(start)/e.srv.refusals.every); n > most {
				t.Fatalf("%d lines in %s\n%s", n, time.Since(start), out)
			}
			break
		}
		if time.Now().After(end) {
			t.Fatalf("%d of 5 refusals logged\n%s", sum, out)
		}
	}
	if strings.Contains(out.String(), "192.0.2.5") {
		t.Fatalf("a sign-in that was let in is logged as refused\n%s", out)
	}
	// An address that went quiet is forgotten.
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		e.srv.refusals.mu.Lock()
		kept := len(e.srv.refusals.since)
		e.srv.refusals.mu.Unlock()
		if kept == 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("%d addresses are still kept", kept)
		}
	}
}

// A flood from more addresses than are told apart is written as one, so that neither the log nor
// the memory grows with it.
func TestRefusalsFromManyAddresses(t *testing.T) {
	out := &lockedBuffer{}
	r := newRefusals(slog.New(slog.NewTextHandler(out, nil)))
	for i := range maxRefusedPlaces + 500 {
		r.add("admin", fmt.Sprintf("10.0.%d.%d", i/256, i%256), "bad_login")
	}
	// The one that stands for the others comes beside them.
	if n := strings.Count(out.String(), "\n"); n != maxRefusedPlaces+1 || len(r.since) != maxRefusedPlaces+1 {
		t.Fatalf("%d lines and %d addresses kept, want %d", n, len(r.since), maxRefusedPlaces+1)
	}
	if v := r.since[manyPlaces]; v.count != 499 {
		t.Fatalf("%d more are waiting to be written, want 499", v.count)
	}
}

// lockedBuffer takes the log of a server that writes while the test reads.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}
