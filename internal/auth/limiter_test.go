package auth

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Made-up usernames do not grow the limiter without end, and each failure costs the same
// however many there were before: the map once grew by every name, and from 10,000 entries on
// every failure walked all of them while holding the lock every sign-in waits on.
func TestLimiterIsBounded(t *testing.T) {
	l := NewLimiter()
	// Someone guesses at an account until it waits; then floods made-up names to push that out.
	for range 3 {
		l.Try("victim", "198.51.100.9")
	}
	const n = 60000
	start := time.Now()
	for i := range n {
		l.Try(fmt.Sprintf("%090d", i), "203.0.113.7")
	}
	took := time.Since(start)
	if len(l.tries) > 50000 {
		t.Fatalf("%d entries after %d distinct failures", len(l.tries), n)
	}
	// O(1) a failure is well under a second for these on any machine, also with -race; the
	// walk took minutes.
	if took > 10*time.Second {
		t.Fatalf("%d failures took %v", n, took)
	}
	if _, ok := l.tries[key("victim", "198.51.100.9")]; !ok {
		t.Fatal("a flood of names that never had to wait pushed out one that waits")
	}
	// The newest are the ones kept: a name failing now is still held back.
	for range 3 {
		l.Try("admin", "203.0.113.7")
	}
	if wait, _ := l.Try("admin", "203.0.113.7"); wait == 0 {
		t.Fatal("the newest entry was dropped")
	}
}

// Entries quiet for a day are forgotten.
func TestLimiterForgets(t *testing.T) {
	l := NewLimiter()
	now := time.Unix(0, 0)
	l.now = func() time.Time { return now }
	for range 5 {
		l.Try("admin", "203.0.113.7")
	}
	now = now.Add(25 * time.Hour)
	l.Try("other", "203.0.113.8")
	if _, ok := l.tries[key("admin", "203.0.113.7")]; ok {
		t.Fatal("an entry quiet for a day is kept")
	}
}

// The addresses of one IPv6 /64 are one place: a host picks any address in its /64, so keyed
// by the whole address every new address would bring two free tries.
func TestLimiterIPv6Network(t *testing.T) {
	l := NewLimiter()
	now := time.Unix(0, 0)
	l.now = func() time.Time { return now }
	for i := range 3 {
		l.Try("admin", fmt.Sprintf("2001:db8:1:2::%x", i+1))
	}
	if wait, _ := l.Try("admin", "2001:db8:1:2:ffff::9"); wait == 0 {
		t.Fatal("another address of the same /64 does not wait")
	}
	if wait, _ := l.Try("admin", "2001:db8:1:3::1"); wait != 0 {
		t.Fatal("another /64 waits")
	}
	// IPv4 addresses stay one by one.
	for range 3 {
		l.Try("admin", "198.51.100.1")
	}
	if wait, _ := l.Try("admin", "198.51.100.2"); wait != 0 {
		t.Fatal("the next IPv4 address waits")
	}
}

// Tries sent at the same moment are all counted: let through while none had failed yet, a hundred
// at once were a hundred guesses for the price of one.
func TestLimiterCountsTriesAtOnce(t *testing.T) {
	l := NewLimiter()
	now := time.Unix(0, 0)
	l.now = func() time.Time { return now }
	var through atomic.Int64
	var wg sync.WaitGroup
	for range 100 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if wait, _ := l.Try("admin", "203.0.113.7"); wait == 0 {
				through.Add(1)
			}
		}()
	}
	wg.Wait()
	// Two for typing mistakes and the one that starts the wait.
	if n := through.Load(); n != 3 {
		t.Fatalf("%d of 100 tries at once were let through, want 3", n)
	}
	// The wait counts from when the answer is known, however long the checks took.
	now = now.Add(5 * time.Second)
	if wait := l.Fail("admin", "203.0.113.7"); wait != time.Second {
		t.Fatalf("the third failure costs %s, want 1s", wait)
	}
	if wait, _ := l.Try("admin", "203.0.113.7"); wait != time.Second {
		t.Fatalf("a try right after it waits %s, want 1s", wait)
	}
}

// A try that was not looked at leaves nothing behind: people told that the server is busy would
// otherwise be told to wait for wrong passwords next.
func TestLimiterUndo(t *testing.T) {
	l := NewLimiter()
	now := time.Unix(0, 0)
	l.now = func() time.Time { return now }
	for range 10 {
		wait, undo := l.Try("admin", "203.0.113.7")
		if wait != 0 {
			t.Fatalf("waits %s for tries that were taken back", wait)
		}
		undo()
	}
	if len(l.tries) != 0 {
		t.Fatalf("%d entries left", len(l.tries))
	}
	// After real failures, the wait is the one of those and not of the try taken back.
	for range 3 {
		l.Try("admin", "203.0.113.7")
	}
	now = now.Add(time.Second)
	_, undo := l.Try("admin", "203.0.113.7")
	undo()
	if wait, _ := l.Try("admin", "203.0.113.7"); wait != 0 {
		t.Fatalf("waits %s after a try that was taken back", wait)
	}
	// Taken back after a right password cleared the name, it does not bring the name back.
	l.Succeed("admin", "203.0.113.7")
	undo()
	if len(l.tries) != 0 {
		t.Fatalf("%d entries left after a right password", len(l.tries))
	}
}
