package collect

import (
	"context"
	"database/sql"
	"hash/fnv"
	"strconv"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The devices behind a gateway while that is away. Nothing is known of them then, and that is said once, of the gateway:
// they are not read, and a reading that broke off with the connection to the gateway is no failure of the device.

// Side is one way of reading a device: its Source is SourceSSH, SourceBMC or SourceSNMP.
type Side struct {
	Device int64
	Source string
}

// Turn is a moment within a time that is the side's own and always the same, so that many of them come one after the
// other.
func (s Side) Turn(over time.Duration) time.Duration {
	h := fnv.New64a()
	h.Write([]byte(strconv.FormatInt(s.Device, 10) + s.Source))
	return time.Duration(h.Sum64() % uint64(max(over, 1)))
}

const (
	// spreadMost is the longest time over which the devices behind a gateway that is back have their turns: all that it
	// did not go on reading are due then, and asked at once they would fill the line that has just come back.
	spreadMost = 10 * time.Minute
	// awayLong is how long a gateway has to have been away for that. One that was started again has missed little.
	awayLong = 2 * time.Minute
)

// waysOut are the gateways that the ways to the devices begin at, as they are at one look at the schedule.
type waysOut struct {
	m *Manager
	// begins are the gateways by the id of the access path.
	begins map[int64]model.GatewayRef
	seen   map[int64]*wayOut
}

type wayOut struct {
	linked bool
	back   time.Time
	away   time.Duration
}

func (m *Manager) waysOut(ctx context.Context) (*waysOut, error) {
	begins, err := m.store.PathGateways(ctx, m.store.Read())
	return &waysOut{m: m, begins: begins, seen: map[int64]*wayOut{}}, err
}

// of is the gateway of a side of a device, nil when the way there begins here.
func (w *waysOut) of(d *model.Device, source string) (id int64, out *wayOut) {
	path := d.AccessPathID
	if source == SourceBMC {
		path = d.BMCAccessPathID
	}
	if path == nil {
		return 0, nil
	}
	g, ok := w.begins[*path]
	if !ok {
		return 0, nil
	}
	out = w.seen[g.ID]
	if out == nil {
		out = &wayOut{}
		if w.m.gateways != nil {
			out.linked, out.back, out.away = w.m.gateways.Linked(g.ID)
		}
		w.seen[g.ID] = out
	}
	return g.ID, out
}

// stays is whether the failure of a short reading that was made at a time is still one that somebody has to do something
// about, so that the device is left alone (needsPerson). One of a gateway that did not go there is of the program that was
// first then, and of the networks it was started with. For half an hour at most: the other full reads are hours away, and
// what was put right in a way that is not noticed here is to be found out before that.
func (w *waysOut) stays(d *model.Device, source, class string, at *model.Millis, now time.Time) bool {
	if !needsPerson(class) || at == nil || now.Sub(at.Time()) >= fullRetry {
		return false
	}
	switch {
	case NotAllowed(class):
		id, g := w.of(d, source)
		return g != nil && at.Time().After(w.m.gateways.Since(id))
	case class == ReachUnconfirmed:
		return d.ReachUnconfirmed
	}
	return true
}

// confirmed is whether the last reading of a side was not made for want of an admin who confirms how the device is
// reached, and one has since. Whoever pressed the button is waiting: it is read at the next look, and not once it is due.
func (m *Manager) confirmed(d *model.Device, k runKey, class string, at *model.Millis) bool {
	if class != ReachUnconfirmed || d.ReachUnconfirmed || at == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	_, busy := m.running[k]
	// The one that failed is the last that was started, unless another one is on its way or could not be stored.
	return !busy && m.started[k].UnixMilli() <= int64(*at)
}

// open is whether a side of a device can be read now: its gateway is there, and has handed over what it read of it while
// it was cut off. A reading of now that came before those would have them told as what is newer.
func (w *waysOut) open(d *model.Device, source string) bool {
	id, g := w.of(d, source)
	return g == nil || g.linked && !w.m.gateways.Filling(id, Side{d.ID, source})
}

// turn is whether a device that is due every so often has its turn: behind a gateway that is back each has one of its own.
func (w *waysOut) turn(d *model.Device, k runKey, full bool, every time.Duration, now time.Time) bool {
	_, g := w.of(d, k.source)
	if g == nil || g.away < awayLong {
		return true
	}
	if !full {
		w.m.mu.Lock()
		last := w.m.started[k]
		w.m.mu.Unlock()
		if last.After(g.back.Add(-g.away)) {
			// The gateway went on reading it, and it is due when it would have been: a turn of its own left some
			// minutes in the graph empty.
			return true
		}
	}
	// Over no longer than they come round in at any time, as that is no more for the line than it always has.
	return now.Sub(g.back) >= Side{k.device, k.source}.Turn(min(spreadMost, every))
}

// watch notes how the gateway of a way is. What it gives says of a failure whether that is the gateway's, which was lost
// meanwhile, or the device's.
func (w *way) watch() func(error) error {
	lost := w.gateway.Noted()
	return func(err error) error {
		if err == nil || ClassOf(err) == GatewayOffline {
			return err
		}
		switch ClassOf(err) {
		case Unreachable, Timeout, Protocol, Busy, Unsupported:
			// What a line that is cut looks like, by how far the reading had come.
			if lost() {
				return &Error{Class: GatewayOffline, Detail: "the connection to the gateway " + w.gateway.Name + " was lost during the reading", Err: err}
			}
		}
		return err
	}
}

// unmade takes back a run of the schedule that says nothing of the device, and has it due again.
func (m *Manager) unmade(ctx context.Context, runID int64, k runKey) string {
	ctx = context.WithoutCancel(ctx)
	if err := m.store.Write(ctx, func(tx *sql.Tx) error { return m.store.DropRun(ctx, tx, runID) }); err != nil {
		m.log.Error("taking back a run", "device", k.device, "source", k.source, "error", err)
	}
	m.mu.Lock()
	delete(m.started, k)
	delete(m.startedFull, k)
	m.mu.Unlock()
	return OutcomeSkipped
}
