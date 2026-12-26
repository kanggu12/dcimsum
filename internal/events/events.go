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
	// Type is "changed" (Entity and ID say what), "job" (Job is the job as it is now), "resync"
	// (fetch everything again), or "ping" (the stream is alive). Entity "audit" is an entry written to
	// the audit log.
	Type   string `json:"type" enum:"changed,job,resync,ping"`
	Entity string `json:"entity,omitempty"`
	// ID is left out when many things of the kind changed at once (ChangedAll).
	ID int64 `json:"id,omitempty"`
	// Read is whether a device changed by being read: it answered, and what it said is stored.
	Read bool `json:"read,omitempty" doc:"The device was read: it answered, and what it said is stored."`
	// Same is whether that brought nothing but new readings. A page that shows many devices need not hurry then.
	Same bool `json:"same,omitempty" doc:"The device was read, and nothing is another than before but its readings: no fact changed, and no issue came or went."`
	// Job is the job's state for type "job".
	Job any `json:"job,omitempty"`
}

// Broker hands events to every listener.
type Broker struct {
	mu     sync.Mutex
	subs   map[chan Event]struct{}
	closed bool
	// told is given every event that is published, to take it to other servers.
	told func(Event)
}

// queue is how many events a listener may have waiting before it counts as behind.
const queue = 256

// New makes a broker.
func New() *Broker { return &Broker{subs: map[chan Event]struct{}{}} }

// OnPublish has fn told of every event that is published here, one after the other; nil ends it. fn
// must not wait.
func (b *Broker) OnPublish(fn func(Event)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.told = fn
}

// Publish hands e to every listener without waiting for any of them.
func (b *Broker) Publish(e Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.told != nil {
		b.told(e)
	}
	b.deliver(e)
}

// Deliver is Publish of what happened on another server.
func (b *Broker) Deliver(e Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.deliver(e)
}

func (b *Broker) deliver(e Event) {
	for ch := range b.subs {
		select {
		case ch <- e:
		default:
			// Full: empty its queue and leave one "resync" in it; its page fetches everything
			// once, and gets events again after.
			drain(ch)
			ch <- Event{Type: "resync"}
		}
	}
}

// drain takes what is waiting in a queue and never waits itself: its listener reads at the same
// time, and may take the last event between a look at the queue and the read of it. Only Publish
// adds to a queue, under the lock, so there is room in it after.
func drain(ch chan Event) {
	for {
		select {
		case <-ch:
		default:
			return
		}
	}
}

// Changed is Publish of a "changed" event.
func (b *Broker) Changed(entity string, id int64) {
	b.Publish(Event{Type: "changed", Entity: entity, ID: id})
}

// many is how many things of one kind are told one by one.
const many = 50

// ReadDevice tells that a device was read, and whether nothing but its readings is another than before.
func (b *Broker) ReadDevice(id int64, same bool) {
	b.Publish(Event{Type: "changed", Entity: "device", ID: id, Read: true, Same: same})
}

// ChangedAll tells that some things of one kind changed: each of them, or with many (a bulk edit,
// a hall of racks drawn at once) once for all of them, without an id. Thousands of events filled
// every listener's queue, and each page fetched all it shows again.
func (b *Broker) ChangedAll(entity string, ids []int64) {
	if len(ids) > many {
		b.Changed(entity, 0)
		return
	}
	for _, id := range ids {
		b.Changed(entity, id)
	}
}

// Subscribe starts listening; call the function it returns to stop.
func (b *Broker) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, queue)
	b.mu.Lock()
	if b.closed {
		// A server that is stopping hands out a closed channel: the listener ends at once.
		close(ch)
	} else {
		b.subs[ch] = struct{}{}
	}
	b.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			b.mu.Lock()
			if _, ok := b.subs[ch]; ok {
				delete(b.subs, ch)
				close(ch)
			}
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

// Close ends every listener, for a server that is stopping: open event streams would otherwise
// hold the server's graceful stop for its whole time, as browsers keep them open.
func (b *Broker) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	for ch := range b.subs {
		delete(b.subs, ch)
		close(ch)
	}
}
