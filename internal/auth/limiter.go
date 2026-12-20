package auth

import (
	"net/netip"
	"strings"
	"sync"
	"time"
)

// Limiter slows down guessing passwords: after each failed login for a username from an address
// the next try has to wait twice as long, from one second up to fifteen minutes. A success clears
// it. Keyed by both, so that someone guessing at one account from one place does not lock that
// account for its owner elsewhere.
//
// It keeps at most maxEntries entries, and every call costs the same however many there are:
// made-up usernames are free to send, and the limiter once kept one entry for each of them for a
// day and, past 10,000, walked all of them on every failure while holding the lock every sign-in
// waits on (200,000 names took three minutes).
type Limiter struct {
	mu    sync.Mutex
	tries map[string]*tries
	// free and held list the entries by their last failure, the oldest first: held are those
	// whose last failure made them wait, free the others. When the map is full the oldest free
	// entry goes first, so that a flood of made-up names pushes out its own entries and not the
	// wait of an account someone is guessing at.
	free, held list
	// swept is when entries quiet for a day were last forgotten.
	swept time.Time
	now   func() time.Time
	max   int
}

// maxEntries caps the limiter's memory: about 200 bytes an entry, 10 MiB in all.
const maxEntries = 50000

// sweepEvery is how often entries quiet for a day are looked for.
const sweepEvery = time.Minute

type tries struct {
	key      string
	failures int
	until    time.Time
	last     time.Time
	// in is the list the entry is on; prev and next are its neighbours there.
	in         *list
	prev, next *tries
}

// list is a doubly linked list of entries, the oldest first.
type list struct{ oldest, newest *tries }

// push adds t at the newest end.
func (l *list) push(t *tries) {
	t.in, t.prev, t.next = l, l.newest, nil
	if l.newest != nil {
		l.newest.next = t
	} else {
		l.oldest = t
	}
	l.newest = t
}

// remove takes t off the list it is on.
func (t *tries) remove() {
	l := t.in
	if l == nil {
		return
	}
	if t.prev != nil {
		t.prev.next = t.next
	} else {
		l.oldest = t.next
	}
	if t.next != nil {
		t.next.prev = t.prev
	} else {
		l.newest = t.prev
	}
	t.in, t.prev, t.next = nil, nil, nil
}

// NewLimiter makes a limiter.
func NewLimiter() *Limiter {
	return &Limiter{tries: map[string]*tries{}, now: time.Now, max: maxEntries}
}

// key joins a username and an address. The addresses of an IPv6 /64 are one place: a host picks
// any address in its /64, and keyed by the whole address every new one would bring two free
// tries. IPv4 addresses, and IPv4 written as IPv6, stay one by one.
func key(username, ip string) string {
	return strings.ToLower(username) + "\x00" + Place(ip)
}

// Place is what counts as one place among addresses: the /64 of an IPv6 address, and an IPv4
// address itself. Text that is no address stands for itself.
func Place(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	if a = a.Unmap(); a.Is4() {
		return a.String()
	}
	p, _ := a.WithZone("").Prefix(64)
	return p.String()
}

// Try lets a try through, or says how long to wait. One let through is counted as failed at once,
// in the same step: a password takes a moment to check, and tries sent at the same moment all
// passed while none had failed yet. Succeed takes the count away again, Fail leaves it, and undo is
// for a try that was not looked at after all.
func (l *Limiter) Try(username, ip string) (wait time.Duration, undo func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweep(now)
	k := key(username, ip)
	t, ok := l.tries[k]
	if !ok {
		t = &tries{key: k}
		l.tries[k] = t
	}
	if d := t.until.Sub(now); d > 0 {
		return d, func() {}
	}
	before := t.until
	t.failures++
	t.until = now.Add(t.wait())
	until := t.until
	l.file(t, now)
	for len(l.tries) > l.max {
		old := l.free.oldest
		if old == nil {
			old = l.held.oldest
		}
		l.drop(old)
	}
	return 0, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		// Forgotten meanwhile: a right password cleared it, or there was no room for it.
		if l.tries[k] != t {
			return
		}
		if t.failures--; t.failures == 0 {
			l.drop(t)
			return
		}
		// The wait of another try that failed meanwhile stays.
		if t.until.Equal(until) {
			t.until = before
		}
		l.file(t, l.now())
	}
}

// Fail says that a try let through did fail, and returns the wait before the next. The wait counts
// from now and not from when the try was let in, or a server slow to check would make it shorter.
func (l *Limiter) Fail(username, ip string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	t, ok := l.tries[key(username, ip)]
	if !ok {
		return 0
	}
	now := l.now()
	t.until = now.Add(t.wait())
	l.file(t, now)
	return t.wait()
}

// wait is how long the failures so far cost. The first two cost nothing (typing mistakes); then
// 1s, 2s, 4s, ... 15 min.
func (t *tries) wait() time.Duration {
	if t.failures <= 2 {
		return 0
	}
	return min(time.Second<<min(t.failures-3, 10), 15*time.Minute)
}

// file puts an entry at the newest end of the list it belongs on, so that each list stays in the
// order of last failures.
func (l *Limiter) file(t *tries, now time.Time) {
	t.last = now
	t.remove()
	if t.wait() > 0 {
		l.held.push(t)
	} else {
		l.free.push(t)
	}
}

// Succeed clears the failures of a username from an address.
func (l *Limiter) Succeed(username, ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if t, ok := l.tries[key(username, ip)]; ok {
		l.drop(t)
	}
}

// drop forgets an entry.
func (l *Limiter) drop(t *tries) {
	t.remove()
	delete(l.tries, t.key)
}

// sweep forgets entries quiet for a day, at most once a minute. The lists are in the order of
// last failures, so it stops at the first entry of each that is younger: it costs what it
// forgets, not what is kept.
func (l *Limiter) sweep(now time.Time) {
	if now.Sub(l.swept) < sweepEvery {
		return
	}
	l.swept = now
	for _, ls := range []*list{&l.free, &l.held} {
		for ls.oldest != nil && now.Sub(ls.oldest.last) > 24*time.Hour {
			l.drop(ls.oldest)
		}
	}
}
