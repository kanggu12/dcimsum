package api

import (
	"context"
	"fmt"
	"runtime/debug"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/store"
)

// kept holds answers that take long to work out for a short while, and lets everyone who asks for
// the same one at the same time wait for a single calculation: the front page is what a whole
// team opens at once when something has gone wrong.
type kept[T any] struct {
	mu  sync.Mutex
	all map[string]*keptAnswer[T]
}

type keptAnswer[T any] struct {
	done  chan struct{} // closed when the answer is there
	at    time.Time
	value T
	err   error
}

// get gives the answer of key, at most as old as ttl, and works it out with fn when there is none.
// It is another one for whoever sees other places, and the same for all who see the same ones.
func (k *kept[T]) get(ctx context.Context, key string, ttl time.Duration, fn func(context.Context) (T, error)) (T, error) {
	ctx = store.Together(ctx)
	key = store.ScopeKey(ctx) + "|" + key
	k.mu.Lock()
	if k.all == nil {
		k.all = map[string]*keptAnswer[T]{}
	}
	now := time.Now()
	// The old ones go here: there are never more than were asked for within ttl.
	for q, a := range k.all {
		if !a.at.IsZero() && now.Sub(a.at) > ttl {
			delete(k.all, q)
		}
	}
	a, there := k.all[key]
	if !there {
		a = &keptAnswer[T]{done: make(chan struct{})}
		k.all[key] = a
		// Not of the one who asked first: when they go away the others still wait for it.
		own, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		go func() {
			defer cancel()
			a.value, a.err = guarded(own, fn)
			k.mu.Lock()
			a.at = time.Now()
			if a.err != nil {
				// A failure is told to those who waited, and not kept.
				delete(k.all, key)
			}
			k.mu.Unlock()
			close(a.done)
		}()
	}
	k.mu.Unlock()
	select {
	case <-a.done:
		return a.value, a.err
	case <-ctx.Done():
		var none T
		return none, ctx.Err()
	}
}

// same gives the answer of key to all who ask while nothing is written, by this server or by another one on the same
// database: nobody gets less than they would by asking alone, and a change is in the answer to the first question after it.
// Twenty open front pages ask at the same moment, that of a change. ttl is for what an answer says of the time, as who was
// heard of in the last hours.
func (k *kept[T]) same(ctx context.Context, st *store.Store, key string, ttl time.Duration, fn func(context.Context) (T, error)) (T, error) {
	// Before anything else is read: what is written from now on is under another key.
	last, err := st.LastWrite(ctx)
	if err != nil {
		// Asked alone, which tells what is wrong with the database.
		return fn(ctx)
	}
	return k.get(ctx, last+"|"+key, ttl, fn)
}

// guarded is fn with a fault of the program as an error. What works out an answer is not in the request, whose fault would end
// that alone: here one ended the server.
func guarded[T any](ctx context.Context, fn func(context.Context) (T, error)) (v T, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("an answer stopped on an internal fault: %v\n%s", p, debug.Stack())
		}
	}()
	return fn(ctx)
}

// forget has the next one who asks get a new answer, whatever is there or being worked out.
func (k *kept[T]) forget() {
	k.mu.Lock()
	k.all = nil
	k.mu.Unlock()
}

// ForgetGraphs drops what was worked out of the readings, for when many of them have come at once.
func (s *Server) ForgetGraphs() {
	s.places.forget()
	s.rackGraphs.forget()
}
