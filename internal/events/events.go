// Package events tells open pages what changed, so that they fetch again only that: a device
// that was saved, a job that moved on. Pages listen over server-sent events.
//
// A page that cannot keep up (a slow network) is not allowed to hold the others back: its queue
// is dropped and it is told to fetch everything again once, instead.
package events

import (
	"sync"
)

// Event is one thing that happened.
type Event struct {
	// Type is "changed" (Entity and ID say what), "job" (Job is the job as it is now), or
	// "resync" (fetch everything again).
	Type   string `json:"type" enum:"changed,job,resync"`
	Entity string `json:"entity,omitempty"`
	ID     int64  `json:"id,omitempty"`
	// Job is the job's state for type "job".
	Job any `json:"job,omitempty"`
}

// Broker hands events to every listener.
type Broker struct {
	mu   sync.Mutex
	subs map[chan Event]struct{}
}

// queue is how many events a listener may have waiting before it counts as behind.
const queue = 256

// New makes a broker.
func New() *Broker { return &Broker{subs: map[chan Event]struct{}{}} }

// Publish hands e to every listener without waiting for any of them.
func (b *Broker) Publish(e Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- e:
		default:
			// Full: empty its queue and leave one "resync" in it; its page fetches everything
			// once, and gets events again after.
			for len(ch) > 0 {
				<-ch
			}
			ch <- Event{Type: "resync"}
		}
	}
}

// Changed is Publish of a "changed" event.
func (b *Broker) Changed(entity string, id int64) {
	b.Publish(Event{Type: "changed", Entity: entity, ID: id})
}

// Subscribe starts listening; call the function it returns to stop.
func (b *Broker) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, queue)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.subs, ch)
			b.mu.Unlock()
		})
	}
}

// Listeners counts the listeners, for the health page.
func (b *Broker) Listeners() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.subs)
}
