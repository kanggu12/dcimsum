package auth

import (
	"fmt"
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
		l.Fail("victim", "198.51.100.9")
	}
	const n = 60000
	start := time.Now()
	for i := range n {
		l.Fail(fmt.Sprintf("%090d", i), "203.0.113.7")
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
		l.Fail("admin", "203.0.113.7")
	}
	if l.Wait("admin", "203.0.113.7") == 0 {
		t.Fatal("the newest entry was dropped")
	}
}

// Entries quiet for a day are forgotten.
func TestLimiterForgets(t *testing.T) {
	l := NewLimiter()
	now := time.Unix(0, 0)
	l.now = func() time.Time { return now }
	for range 5 {
		l.Fail("admin", "203.0.113.7")
	}
	now = now.Add(25 * time.Hour)
	l.Fail("other", "203.0.113.8")
	if _, ok := l.tries[key("admin", "203.0.113.7")]; ok {
		t.Fatal("an entry quiet for a day is kept")
	}
}
