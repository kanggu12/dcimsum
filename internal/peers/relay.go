// Package peers is what the servers of dcimsum on one database have to do with each other: each
// tells the others what changed, for the pages that are open on them, and passes on to the leader
// what only that one does.
package peers

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/store"
)

const (
	// tellEvery is how long what changed is gathered before the others are told, and hearEvery how
	// often a server looks for what they told.
	tellEvery = 250 * time.Millisecond
	hearEvery = 500 * time.Millisecond
	// tellMost is how many things are told one by one; more of them are told as one, that everything
	// may have changed.
	tellMost = 256
	// deaf is how long a server may be away before it takes it that it missed something: what is told
	// is kept for twice as long.
	deaf = 5 * time.Minute
	// late is how long something may still come that has a number before the last one that came: two
	// servers get their numbers at once, and the first may be stored after the second. lateMost is how
	// many of those are looked for.
	late     = 10 * time.Second
	lateMost = 300
)

// member is the part of a store.Member that the relay takes.
type member interface {
	Others() int
	Hearers() int
	Lost() <-chan struct{}
	Tell(ctx context.Context, body string) error
	LastTold(ctx context.Context) (int64, error)
	Told(ctx context.Context, since int64, also []int64) ([]store.Told, bool, error)
}

// Relay takes what is published on this server to the others, and what is on them to here.
type Relay struct {
	m   member
	ev  *events.Broker
	log *slog.Logger
	// heard is called with each event of another server before the pages are told.
	heard func(context.Context, events.Event)

	mu sync.Mutex
	// out is what the others are to be told, each thing once, and at where a thing is in it.
	out []events.Event
	at  map[thing]int
	all bool
}

// thing is what an event is about.
type thing struct {
	kind, entity string
	id           int64
}

// NewRelay makes a relay, which works from Run on.
func NewRelay(m member, ev *events.Broker, log *slog.Logger, heard func(context.Context, events.Event)) *Relay {
	return &Relay{m: m, ev: ev, log: log, heard: heard, at: map[thing]int{}}
}

// Run relays until ctx ends.
func (r *Relay) Run(ctx context.Context) {
	r.ev.OnPublish(r.add)
	defer r.ev.OnPublish(nil)
	var done sync.WaitGroup
	defer done.Wait()
	done.Add(1)
	go func() {
		defer done.Done()
		r.hear(ctx)
	}()
	t := time.NewTicker(tellEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			// What was stored last, by those who are still waiting for their answer.
			last, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			r.tell(last)
			cancel()
			return
		case <-t.C:
			r.tell(ctx)
		}
	}
}

// add notes an event of this server for the others.
func (r *Relay) add(e events.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.all {
		return
	}
	if e.Type == "resync" || len(r.out) >= tellMost {
		r.all, r.out, r.at = true, nil, map[thing]int{}
		return
	}
	k := thing{e.Type, e.Entity, e.ID}
	if i, ok := r.at[k]; ok {
		// A job as it is now takes the place of what it was. A device that was read and then changed was read, and is
		// another than before.
		e.Read, e.Same = e.Read || r.out[i].Read, e.Same && r.out[i].Same
		r.out[i] = e
		return
	}
	r.at[k] = len(r.out)
	r.out = append(r.out, e)
}

// tell tells the others what there is to tell.
func (r *Relay) tell(ctx context.Context) {
	r.mu.Lock()
	out, all := r.out, r.all
	r.out, r.at, r.all = nil, map[thing]int{}, false
	r.mu.Unlock()
	// With nobody there it is told to nobody: a server that joins has nothing on its pages from
	// before. One that is taken for gone may be back in a moment.
	if len(out) == 0 && !all || r.m.Hearers() == 0 {
		return
	}
	if all {
		out = []events.Event{{Type: "resync"}}
	}
	b, err := json.Marshal(out)
	if err == nil {
		err = r.m.Tell(ctx, string(b))
	}
	if err != nil {
		// Once the database answers again the others are told that they missed something.
		r.mu.Lock()
		r.all, r.out, r.at = true, nil, map[thing]int{}
		r.mu.Unlock()
		if !store.Gone(err) && ctx.Err() == nil {
			r.log.Warn("telling the other servers what changed", "error", err)
		}
	}
}

// told is an event as it comes from another server, with its job as it was written.
type told struct {
	events.Event
	Job json.RawMessage `json:"job"`
}

// hear passes on what the others tell.
func (r *Relay) hear(ctx context.Context) {
	last, known, away := int64(0), false, false
	// missing are the numbers that were passed over, and since when.
	missing := map[int64]time.Time{}
	// By the clock on the wall: the other one stands still while the machine is asleep.
	heard := time.Now().Round(0)
	t := time.NewTicker(hearEvery)
	defer t.Stop()
	// Pages may be open here before the others know of this server and tell it anything.
	joined := time.After(5 * time.Second)
	for {
		select {
		case <-ctx.Done():
			return
		case <-joined:
			if r.m.Others() > 0 {
				r.resync(ctx)
			}
			continue
		case <-r.m.Lost():
			// It may have stored what it had no time to tell.
			r.resync(ctx)
			continue
		case <-t.C:
		}
		if !known || away {
			n, err := r.m.LastTold(ctx)
			if err != nil {
				continue
			}
			if known && n < last {
				// Another server of the database answers now, which has not got all that the one before
				// had, and gives its numbers out again.
				r.resync(ctx)
			}
			if !known || n < last {
				last, missing, heard = n, map[int64]time.Time{}, time.Now().Round(0)
			}
			known, away = true, false
		}
		for more := true; more && ctx.Err() == nil; {
			var list []store.Told
			var err error
			if list, more, err = r.m.Told(ctx, last, slices.Collect(maps.Keys(missing))); err != nil {
				away = true
				break
			}
			now := time.Now().Round(0)
			if now.Sub(heard) > deaf {
				r.resync(ctx)
			}
			heard = now
			for _, l := range list {
				for id := max(last+1, l.ID-lateMost); id < l.ID; id++ {
					missing[id] = now
				}
				delete(missing, l.ID)
				last = max(last, l.ID)
				r.read(ctx, l.Body)
			}
			for id, at := range missing {
				if now.Sub(at) > late || id < last-lateMost {
					delete(missing, id)
				}
			}
		}
	}
}

// read passes on what another server wrote.
func (r *Relay) read(ctx context.Context, body string) {
	var es []told
	if json.Unmarshal([]byte(body), &es) != nil {
		return
	}
	for _, e := range es {
		if e.Event.Job = nil; len(e.Job) > 0 {
			e.Event.Job = e.Job
		}
		r.pass(ctx, e.Event)
	}
}

func (r *Relay) resync(ctx context.Context) { r.pass(ctx, events.Event{Type: "resync"}) }

func (r *Relay) pass(ctx context.Context, e events.Event) {
	if r.heard != nil {
		r.heard(ctx, e)
	}
	r.ev.Deliver(e)
}
