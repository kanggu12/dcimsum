package api

import (
	"log/slog"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/auth"
)

// refusals writes refused sign-ins to the log: wrong passwords, those that had to wait, and those
// turned away while too many were checked. Anyone can send them as fast as they like, so an address
// gets a line at most every so often, with how many there were since its last one. None is left out
// of a number.
type refusals struct {
	log *slog.Logger
	// every is the time between two lines about one address; tests make it shorter.
	every time.Duration
	mu    sync.Mutex
	// since are the addresses that had a line not long ago, with what came after it.
	since map[string]*refused
}

// refused is what is to be said of an address: how many, and the last of them.
type refused struct {
	count                  int
	ip, username, lastCode string
}

// maxRefusedPlaces is how many addresses are told apart at once. A flood from more than that is
// written as one: its lines would be the flood otherwise, and this map grow with it.
const maxRefusedPlaces = 1000

// manyPlaces stands for the addresses over maxRefusedPlaces.
const manyPlaces = "many addresses"

func newRefusals(log *slog.Logger) *refusals {
	return &refusals{log: log, every: 10 * time.Second, since: map[string]*refused{}}
}

// add notes a refused sign-in. The first from an address is written at once, so that a single wrong
// password shows when it happens.
func (r *refusals) add(username, ip, code string) {
	// The addresses of one IPv6 network are one place here as they are for the limiter.
	place := auth.Place(ip)
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, known := r.since[place]; !known && len(r.since) >= maxRefusedPlaces {
		place, ip = manyPlaces, manyPlaces
	}
	now := refused{count: 1, ip: ip, username: username, lastCode: code}
	if v, ok := r.since[place]; ok {
		now.count += v.count
		*v = now
		return
	}
	r.since[place] = &refused{}
	r.write(now)
	time.AfterFunc(r.every, func() { r.tell(place) })
}

// tell writes what came from a place since its last line, and forgets the place when nothing did.
func (r *refusals) tell(place string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v := r.since[place]
	if v.count == 0 {
		delete(r.since, place)
		return
	}
	r.write(*v)
	*v = refused{}
	time.AfterFunc(r.every, func() { r.tell(place) })
}

// write is one line. The name and the reason are those of the last one counted.
func (r *refusals) write(v refused) {
	r.log.Info("refused sign-in", "count", v.count, "ip", v.ip, "username", v.username, "reason", v.lastCode)
}
