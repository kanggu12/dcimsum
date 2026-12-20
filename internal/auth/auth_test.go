package auth

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestPasswordHash(t *testing.T) {
	h, err := HashPassword("", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("hash form: %s", h)
	}
	verify := func(hash, pw string) bool {
		t.Helper()
		ok, err := VerifyPassword("", hash, pw)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !verify(h, "correct horse battery") {
		t.Fatal("the right password does not verify")
	}
	if verify(h, "correct horse batterY") {
		t.Fatal("a wrong password verifies")
	}
	h2, _ := HashPassword("", "correct horse battery")
	if h == h2 {
		t.Fatal("two hashes of one password are the same: no salt")
	}
	// A hash with absurd settings is refused, not computed.
	if verify("$argon2id$v=19$m=99999999,t=2,p=1$AAAA$AAAA", "x") {
		t.Fatal("a planted hash with huge memory was checked")
	}
	if verify("", "") || verify("plain", "plain") {
		t.Fatal("a non-hash verifies")
	}
}

// The gate lets its places through, keeps its queue waiting, and turns the rest away at once.
func TestPassGate(t *testing.T) {
	g := newGate(1, 1, 8)
	if err := g.enter(""); err != nil {
		t.Fatal(err)
	}
	// The second waits for the place.
	entered := make(chan error, 1)
	go func() { entered <- g.enter("") }()
	g.waits(1)
	// The third finds the queue full.
	start := time.Now()
	if err := g.enter(""); err != ErrBusy {
		t.Fatalf("a third with the queue full: %v", err)
	}
	if time.Since(start) > 100*time.Millisecond {
		t.Fatal("turning away took long")
	}
	select {
	case <-entered:
		t.Fatal("the second got in while the place was taken")
	case <-time.After(50 * time.Millisecond):
	}
	g.leave("")
	if err := <-entered; err != nil {
		t.Fatal(err)
	}
	g.leave("")
}

// waits returns once n callers wait at the gate.
func (g *passGate) waits(n int) {
	for {
		g.mu.Lock()
		now := g.waiting
		g.mu.Unlock()
		if now == n {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

// One address has only its share of the queue, and the rest of it stays free for the others. The
// addresses of one IPv6 network share, as one host has them all.
func TestPassGateSharesOut(t *testing.T) {
	g := newGate(1, 10, 3)
	if err := g.enter("2001:db8:1:2::1"); err != nil {
		t.Fatal(err)
	}
	// Two more of it wait, and a fourth is turned away with room in the queue.
	in := make(chan Address, 10)
	for _, a := range []Address{"2001:db8:1:2::2", "2001:db8:1:2::3"} {
		go func() {
			if g.enter(a) == nil {
				in <- a
			}
		}()
	}
	g.waits(2)
	if err := g.enter("2001:db8:1:2::4"); err != ErrBusy {
		t.Fatalf("a fourth of one network: %v, want ErrBusy", err)
	}
	// Another address waits its turn behind those two.
	go func() {
		if g.enter("198.51.100.9") == nil {
			in <- "198.51.100.9"
		}
	}()
	g.waits(3)
	g.leave("2001:db8:1:2::1")
	for range 3 {
		g.leave(<-in)
	}
	// All gone: nothing is kept of them, and the network has its share again.
	if len(g.from) != 0 || g.waiting != 0 {
		t.Fatalf("left at the gate: %v, %d waiting", g.from, g.waiting)
	}
	if err := g.enter("2001:db8:1:2::4"); err != nil {
		t.Fatal(err)
	}
	g.leave("2001:db8:1:2::4")
}

func TestCheckPassword(t *testing.T) {
	if CheckPassword("short") == nil {
		t.Fatal("a short password is accepted")
	}
	if CheckPassword("ten chars!") != nil {
		t.Fatal("a ten-character password is refused")
	}
	if CheckPassword(strings.Repeat("x", MaxPassword+1)) == nil {
		t.Fatal("a huge password is accepted")
	}
}

func TestTokens(t *testing.T) {
	text, prefix, hash := NewToken()
	p, secret, err := SplitToken(text)
	if err != nil || p != prefix || HashToken(secret) != hash {
		t.Fatalf("token %q does not split back: %q %v", text, p, err)
	}
	for _, bad := range []string{"", "dcs_", "dcs_short_x", "xyz_0123456789_" + strings.Repeat("a", 40), text[:len(text)-10]} {
		if _, _, err := SplitToken(bad); err == nil {
			t.Errorf("%q splits", bad)
		}
	}
}

// The prefix was cut to 10 characters from base64 with "-" and "_" taken out, which left fewer
// than 10 in about one token of 200: making it then panicked, and the request that asked for it
// got no answer. 2000 tokens meet that case all but surely.
func TestEveryNewTokenHasItsWholePrefix(t *testing.T) {
	seen := map[string]bool{}
	for range 2000 {
		text, prefix, _ := NewToken()
		if len(prefix) != 10 || strings.Trim(prefix, "abcdefghijklmnopqrstuvwxyz234567") != "" {
			t.Fatalf("prefix %q is not 10 lowercase base32 characters", prefix)
		}
		if p, _, err := SplitToken(text); err != nil || p != prefix {
			t.Fatalf("token %q does not split back: %q %v", text, p, err)
		}
		// 50 random bits: two of 2000 alike would mean that they are not random.
		if seen[prefix] {
			t.Fatalf("prefix %q made twice", prefix)
		}
		seen[prefix] = true
	}
}

func TestRoles(t *testing.T) {
	p := &Principal{Role: "operator"}
	if !p.Can("viewer") || !p.Can("operator") || p.Can("admin") {
		t.Fatal("operator rights are wrong")
	}
	// A principal with a role nobody knows can do nothing.
	if (&Principal{Role: "root"}).Can("viewer") {
		t.Fatal("an unknown role can read")
	}
	var nobody *Principal
	if nobody.Can("viewer") {
		t.Fatal("nobody can read")
	}
	if Lower("admin", "viewer") != "viewer" || Lower("operator", "admin") != "operator" || Lower("admin", "x") != "" {
		t.Fatal("Lower is wrong")
	}
}

func TestLimiter(t *testing.T) {
	l := NewLimiter()
	now := time.Unix(0, 0)
	l.now = func() time.Time { return now }
	// fails is a wrong password: let through, checked, and refused.
	fails := func(name, ip string) time.Duration {
		t.Helper()
		if d, _ := l.Try(name, ip); d != 0 {
			t.Fatalf("%s from %s is not let through for %v", name, ip, d)
		}
		return l.Fail(name, ip)
	}
	if fails("Admin", "10.0.0.1") != 0 || fails("admin", "10.0.0.1") != 0 {
		t.Fatal("two typing mistakes already wait")
	}
	if d := fails("ADMIN", "10.0.0.1"); d != time.Second {
		t.Fatalf("third failure waits %v", d)
	}
	if d, _ := l.Try("admin", "10.0.0.1"); d != time.Second {
		t.Fatalf("a fourth try right after waits %v", d)
	}
	var d time.Duration
	for range 20 {
		now = now.Add(15 * time.Minute)
		d = fails("admin", "10.0.0.1")
	}
	if d != 15*time.Minute {
		t.Fatalf("many failures wait %v", d)
	}
	// Another address is not held back by these.
	if fails("admin", "10.0.0.2") != 0 {
		t.Fatal("another address waits")
	}
	now = now.Add(15 * time.Minute)
	l.Try("admin", "10.0.0.1")
	l.Succeed("admin", "10.0.0.1")
	if fails("admin", "10.0.0.1") != 0 {
		t.Fatal("a success did not clear the wait")
	}
}

// A setup code is five groups of four symbols without look-alikes, and reads the same however a
// person types it.
func TestSetupCode(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		c := SetupCode()
		if !regexp.MustCompile(`^[0-9a-hjkmnp-tv-z]{4}(-[0-9a-hjkmnp-tv-z]{4}){4}$`).MatchString(c) {
			t.Fatalf("code %q", c)
		}
		if seen[c] {
			t.Fatalf("code %q twice", c)
		}
		seen[c] = true
		if NormalizeCode(strings.ToUpper(strings.ReplaceAll(c, "-", " "))) != NormalizeCode(c) {
			t.Fatalf("typed %q reads differently", c)
		}
	}
	for typed, want := range map[string]string{"OIL0-1": "01101", "ab-cd ef\tgh": "abcdefgh", "": ""} {
		if got := NormalizeCode(typed); got != want {
			t.Errorf("NormalizeCode(%q) = %q, want %q", typed, got, want)
		}
	}
}
