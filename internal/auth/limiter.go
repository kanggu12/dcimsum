package auth

import (
	"strings"
	"sync"
	"time"
)

// Limiter slows down guessing passwords: after each failed login for a username from an address
// the next try has to wait twice as long, from one second up to fifteen minutes. A success clears
// it. Keyed by both, so that someone guessing at one account from one place does not lock that
// account for its owner elsewhere.
type Limiter struct {
	mu    sync.Mutex
	tries map[string]*tries
	now   func() time.Time
}

type tries struct {
	failures int
	until    time.Time
	last     time.Time
}

// NewLimiter makes a limiter.
func NewLimiter() *Limiter {
	return &Limiter{tries: map[string]*tries{}, now: time.Now}
}

// key joins a username and an address.
func key(username, ip string) string { return strings.ToLower(username) + "\x00" + ip }

// Wait is how long until the next try is allowed; zero when it is allowed now.
func (l *Limiter) Wait(username, ip string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	t, ok := l.tries[key(username, ip)]
	if !ok {
		return 0
	}
	if d := t.until.Sub(l.now()); d > 0 {
		return d
	}
	return 0
}

// Fail counts a failed try and returns the wait before the next.
func (l *Limiter) Fail(username, ip string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	k := key(username, ip)
	t, ok := l.tries[k]
	if !ok {
		t = &tries{}
		l.tries[k] = t
	}
	t.failures++
	// The first two failures cost nothing (typing mistakes); then 1s, 2s, 4s, ... 15 min.
	wait := time.Duration(0)
	if t.failures > 2 {
		wait = time.Second << min(t.failures-3, 10)
		wait = min(wait, 15*time.Minute)
	}
	now := l.now()
	t.until, t.last = now.Add(wait), now
	l.sweep(now)
	return wait
}

// Succeed clears the failures of a username from an address.
func (l *Limiter) Succeed(username, ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.tries, key(username, ip))
}

// sweep forgets entries quiet for a day, so the map does not grow without end.
func (l *Limiter) sweep(now time.Time) {
	if len(l.tries) < 10000 {
		return
	}
	for k, t := range l.tries {
		if now.Sub(t.last) > 24*time.Hour {
			delete(l.tries, k)
		}
	}
}
