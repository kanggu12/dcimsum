package gateway

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/bound"
	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
)

// What a gateway goes on with while it is cut off, and what it read then. The server that leads gives it the first while
// it is connected, and takes the second over as soon as it is again, one device after the other: until that of a device
// is stored it is not read from here, and nobody is told of its faults, which are those of a time that is over.

// Keeper has what a gateway goes on with and takes what it read; collect's Manager is one.
type Keeper interface {
	PlanFor(ctx context.Context, gateway int64, ssh bool) (*collect.KeepPlan, error)
	TakeKept(ctx context.Context, gateway int64, stream string, side collect.Side, list []collect.Kept, last bool) error
}

// KeptFormat is the form that kept readings are written in. A gateway of another version keeps the same one unless that
// is changed, and one that is not known here is not taken.
const KeptFormat = 1

// KeptHead comes before the readings that are handed over.
type KeptHead struct {
	Format int `json:"format"`
	// Sides are those that readings follow of, in their order, with how many.
	Sides []KeptCount `json:"sides"`
}

// KeptCount is how many readings there are of a side.
type KeptCount struct {
	collect.Side
	Count int
}

// KeptMark comes before each reading that is handed over, in a frame of its own, and says which one it is and when it was
// made: also of one that cannot be read any more.
type KeptMark struct {
	// N is its number in the log.
	N int64 `json:"n"`
	collect.Side
	// At is when it was made in milliseconds, by the clock of the machine as it was then.
	At int64 `json:"at"`
	Uptime
}

// Uptime is the time since a machine was started, by a clock that nobody puts right: two of them of the same start are as
// far apart as their moments were.
type Uptime struct {
	// Boot is the id of that start, empty where there is none, and Up how long it was ago in milliseconds.
	Boot string `json:"boot,omitempty"`
	Up   int64  `json:"up,omitempty"`
}

// Stored is the server's answer to some of them: those with these numbers are stored, or are not wanted.
type Stored struct {
	Numbers []int64 `json:"numbers"`
}

const (
	// maxKept is the most one kept reading may be unpacked, and maxKeptValues how many values it may have: a short reading
	// of a switch with 8,192 ports comes to 3 MB and 210,000. maxFrame is the most one is packed, and maxSides of how many
	// sides there may be readings: 20,000 devices with three each.
	maxKept       = 8 << 20
	maxKeptValues = 300_000
	maxFrame      = 4 << 20
	maxSides      = 60_000
	// takeAtOnce is how many readings are stored in one write, of takeBytes and takeValues at the most: the others who write
	// have their turns in between.
	takeAtOnce = 20
	takeBytes  = 2 << 20
	takeValues = 50_000
	// takeWait is how long the next of what is handed over may take to come, and fillMost how long the devices are held for
	// it at the most. After that they are read from here, and what comes of them is for the graphs.
	takeWait = time.Minute
	fillMost = 10 * time.Minute
	// takeFails is after how many devices in a row whose readings could not be stored the rest is left for later: it is the
	// database that is away.
	takeFails = 3
	// takeRests is after how many questions whether a gateway is there it is tried again when some could not be stored: a
	// minute.
	takeRests = 12
	// planEvery is how often it is looked whether a gateway is to go on with something else, and planLast after how
	// long it is told anew though nothing on record says so: whether a sign-in was refused, or what answers over IPMI, is
	// not on record.
	planEvery = 30 * time.Second
	planLast  = 10 * time.Minute
	// planShare is how many times as long as it took to work it out it rests at least: a tenth of a processor goes into it
	// at most.
	planShare = 10
)

// SetKeeper has the gateways go on with what k says while they are cut off, and k take what they read. Call it before
// Run.
func (h *Hub) SetKeeper(k Keeper) { h.keeper = k }

// WriteFrame writes a length and that many bytes.
func WriteFrame(w io.Writer, b []byte) error {
	f := make([]byte, 4+len(b))
	binary.BigEndian.PutUint32(f, uint32(len(b)))
	copy(f[4:], b)
	_, err := w.Write(f)
	return err
}

// ReadFrame reads what WriteFrame wrote.
func ReadFrame(r io.Reader) ([]byte, error) {
	var n [4]byte
	if _, err := io.ReadFull(r, n[:]); err != nil {
		return nil, err
	}
	size := binary.BigEndian.Uint32(n[:])
	if size > maxFrame {
		// Past it: the next one is where this one ends.
		if _, err := io.CopyN(io.Discard, r, int64(size)); err != nil {
			return nil, err
		}
		return nil, ErrFrame
	}
	b := make([]byte, size)
	_, err := io.ReadFull(r, b)
	return b, err
}

// ErrFrame is for a frame that is larger than any is, after which the next one can be read.
var ErrFrame = errors.New("more than a kept reading has")

// Filling is whether a gateway still has readings of a side of a device to hand over.
func (h *Hub) Filling(id int64, of collect.Side) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	g := h.gates[id]
	return g != nil && time.Since(g.fills) < fillMost && (g.filling[of] || slices.ContainsFunc(g.links, func(l *link) bool { return l.unsaid }))
}

// FillingDevices are the devices of which readings are being taken over, of all gateways.
func (h *Hub) FillingDevices() []int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	seen := map[int64]bool{}
	for _, g := range h.gates {
		if time.Since(g.fills) >= fillMost {
			continue
		}
		for s := range g.filling {
			seen[s.Device] = true
		}
	}
	return slices.Collect(maps.Keys(seen))
}

// takeFrom takes over what a gateway kept, when it has something and nobody is at it.
func (h *Hub) takeFrom(l *link) {
	h.mu.Lock()
	g := l.g
	if l.state.Waiting == 0 {
		// It said at first that it has some, and has none any more: they were too old, or had come over the connection
		// before.
		l.unsaid = false
	}
	begin := h.keeper != nil && l.state.Waiting > 0 && !time.Now().Before(l.rests) && g.taking == nil
	if begin {
		// One program after the other, where several have some.
		g.taking, g.fills = l, time.Now()
	}
	h.mu.Unlock()
	if !begin {
		return
	}
	go func() {
		n, err := 0, errors.New("an internal fault")
		defer func() {
			// What a gateway sends may be anything, and is no reason for the server to end.
			if p := recover(); p != nil {
				h.o.Log.Error("taking over what a gateway read stopped on an internal fault", "gateway", g.id, "panic", p, "stack", string(debug.Stack()))
				l.end(model.GatewayBroken)
			}
			h.mu.Lock()
			// Of this connection alone: the program may be back over another by now, with the rest of them.
			g.taking, g.filling, l.unsaid = nil, nil, false
			if err != nil {
				// What could not be stored may not be the next time either, and that is no line in the log every few
				// seconds of a day.
				l.rests = time.Now().Add(takeRests * h.ping)
			}
			h.mu.Unlock()
		}()
		n, err = h.take(l)
		switch {
		case err != nil && l.over():
			// The rest comes when it is back.
		case err != nil:
			h.o.Log.Warn("taking over what a gateway read while it was cut off", "gateway", g.id, "taken", n, "error", err)
		case n > 0:
			h.o.Log.Info("a gateway handed over what it read while it was cut off", "gateway", g.id, "readings", n)
		}
		ctx, cancel := context.WithTimeout(l.ctx, 5*time.Second)
		defer cancel()
		h.note(ctx, g)
	}()
}

func (l *link) over() bool {
	select {
	case <-l.ended:
		return true
	default:
		return false
	}
}

// handOver is what a gateway hands over, a frame at a time.
type handOver struct {
	in *bufio.Reader
	// late ends it when the next frame does not come.
	late *time.Timer
	wait time.Duration
	// gone counts those that the gateway had let go of when their turn came, as they got too old.
	gone int
}

func (o *handOver) frame() ([]byte, error) {
	o.late.Reset(o.wait)
	defer o.late.Stop()
	return ReadFrame(o.in)
}

// next reads one reading. One that nobody can read, or that is of another side than was said, comes with its number and
// without what it says; an error is of the line alone.
func (o *handOver) next(l *link, of collect.Side) (n int64, k *collect.Kept, bytes, values int, err error) {
	b, err := o.frame()
	if err != nil {
		return 0, nil, 0, 0, err
	}
	var m KeptMark
	if err := json.Unmarshal(b, &m); err != nil {
		return 0, nil, 0, 0, fmt.Errorf("what comes before a reading cannot be read: %w", err)
	}
	b, err = o.frame()
	if errors.Is(err, ErrFrame) {
		return m.N, nil, 0, 0, nil
	}
	if err != nil {
		return 0, nil, 0, 0, err
	}
	if len(b) == 0 {
		o.gone++
		return m.N, nil, 0, 0, nil
	}
	text, values, err := unpackBytes(b)
	if err != nil {
		return m.N, nil, 0, 0, nil
	}
	k = &collect.Kept{}
	if json.Unmarshal(text, k) != nil || m.Side != of || k.Side != of {
		return m.N, nil, 0, 0, nil
	}
	k.N, k.From = m.N, int64(l.madeAt(m))
	k.Class, k.Detail, k.Run = plain(k.Class), plain(k.Detail), plain(k.Run)
	return m.N, k, len(text), values, nil
}

// madeAt is when a reading was made by the clock of this server. A clock that was put right at the gateway since then has
// the time since it was started for its witness.
func (l *link) madeAt(m KeptMark) model.Millis {
	if m.Boot != "" && m.Boot == l.said.Boot && m.Up <= l.said.Up {
		return model.Millis(l.since.UnixMilli() - (l.said.Up - m.Up))
	}
	return At(m.At, l.ahead)
}

// take takes over all that a gateway has kept so far, and says how many readings that were.
func (h *Hub) take(l *link) (int, error) {
	ctx, cancel := context.WithCancel(l.ctx)
	defer cancel()
	ch, err := l.open(ctx, Kept, nil)
	if err != nil {
		return 0, err
	}
	defer ch.Close()
	defer context.AfterFunc(ctx, func() { ch.Close() })()
	in := &handOver{in: bufio.NewReader(ch), wait: h.waits, late: time.AfterFunc(h.waits, func() { ch.Close() })}
	b, err := in.frame()
	if err != nil {
		return 0, err
	}
	var head KeptHead
	if bound.Items(b, maxSides+2) > maxSides+1 {
		return 0, errTooMuch
	}
	if err := json.Unmarshal(b, &head); err != nil {
		return 0, err
	}
	if head.Format != KeptFormat {
		return 0, errors.New("they are written in another form than this version reads; the gateway and the server are of versions too far apart")
	}
	// The devices behind it, and no others, whatever it says: until what it read of them is stored they are not read from
	// here, and nobody is told of their faults.
	g := l.g
	ids, err := h.o.Store.DevicesBehind(ctx, h.o.Store.Read(), g.id)
	if err != nil {
		return 0, err
	}
	behind := make(map[int64]bool, len(ids))
	for _, id := range ids {
		behind[id] = true
	}
	of := func(s collect.Side) bool { return behind[s.Device] && slices.Contains(collect.Sources, s.Source) }
	h.mu.Lock()
	g.filling = map[collect.Side]bool{}
	for _, s := range head.Sides {
		if s.Count > 0 && of(s.Side) {
			g.filling[s.Side] = true
		}
	}
	// The others can be read from now on.
	l.unsaid = false
	h.mu.Unlock()
	taken, left, fails := 0, 0, 0
	var failed error
	for _, s := range head.Sides {
		var list []collect.Kept
		var done Stored
		size, values, broke := 0, 0, false
		for i := range s.Count {
			n, k, b, v, err := in.next(l, s.Side)
			if err != nil {
				return taken, err
			}
			if broke {
				// The one before could not be stored, and this one is not to be before it.
				continue
			}
			done.Numbers = append(done.Numbers, n)
			if k == nil || !of(s.Side) {
				left++
			} else {
				list, size, values = append(list, *k), size+b, values+v
			}
			last := i == s.Count-1
			if !last && len(done.Numbers) < takeAtOnce && size < takeBytes && values < takeValues {
				continue
			}
			if len(list) > 0 || last && of(s.Side) {
				if err := h.keeper.TakeKept(ctx, g.id, l.said.Stream, s.Side, list, last); err != nil {
					if fails++; fails == takeFails || ctx.Err() != nil {
						return taken, err
					}
					failed, broke = err, true
					continue
				}
			}
			fails = 0
			b2, _ := json.Marshal(done)
			if err := WriteFrame(ch, b2); err != nil {
				return taken, err
			}
			taken += len(list)
			h.mu.Lock()
			now := At(time.Now().UnixMilli(), 0)
			g.state.HandedOver += int64(len(list))
			g.state.HandedAt = &now
			h.mu.Unlock()
			list, done, size, values = nil, Stored{}, 0, 0
		}
		h.mu.Lock()
		delete(g.filling, s.Side)
		h.mu.Unlock()
	}
	if left -= in.gone; left > 0 {
		h.o.Log.Warn("some readings that a gateway handed over cannot be read, or are of devices that are not behind it, and are left out", "gateway", g.id, "readings", left)
	}
	return taken, failed
}

// unpackBytes unpacks a kept reading.
func unpackBytes(b []byte) ([]byte, int, error) {
	return unpack(bytes.NewReader(b), maxKept, maxKeptValues, nil)
}

// PackKept writes a reading as it is kept and handed over.
func PackKept(w io.Writer, k *collect.Kept) error {
	b, err := k.Encode()
	if err != nil {
		return err
	}
	z := gzip.NewWriter(w)
	if _, err := z.Write(b); err != nil {
		return err
	}
	return z.Close()
}

// keepPlans gives the gateways what they go on with, as soon as one is connected and whenever that is another, until ctx
// ends.
func (h *Hub) keepPlans(ctx context.Context) {
	if h.keeper == nil {
		return
	}
	var giving sync.WaitGroup
	defer giving.Wait()
	t := time.NewTicker(h.plans)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-h.came:
		case <-t.C:
		}
		h.mu.Lock()
		for _, g := range h.gates {
			for i, l := range g.links {
				if !l.giving.CompareAndSwap(false, true) {
					continue
				}
				// Each by itself: one that takes its time over it holds up no other.
				giving.Go(func() {
					defer l.giving.Store(false)
					// Of several programs with one token the first has it, and the others none: two that went on would
					// each ask every device. One of another version may read a device in another way, and has none.
					h.plan(ctx, l, i == 0 && l.said.Version == h.o.Version)
				})
			}
		}
		h.mu.Unlock()
	}
}

// plan gives a program what it goes on with, or nothing, when that is something else than it has.
func (h *Hub) plan(ctx context.Context, l *link, some bool) {
	p, now := h.planOf(ctx, l, some)
	if p == nil {
		return
	}
	if err := l.give(ctx, p); err != nil && !errors.Is(err, errTooLarge) {
		if !l.over() && ctx.Err() == nil {
			h.o.Log.Warn("telling a gateway what to go on with while it is cut off", "gateway", l.g.id, "error", err)
		}
		return
	} else if err != nil {
		// It is none smaller the next time either, until something changes.
		h.o.Log.Warn("a gateway goes on with nothing while it is cut off: there is more behind it than it takes", "gateway", l.g.id, "devices", len(p.Items))
	}
	l.planned.Store(now)
}

// planOf is what a program is to be given, nil when it has that. It is worked out for one after the other.
func (h *Hub) planOf(ctx context.Context, l *link, some bool) (*collect.KeepPlan, *planned) {
	h.planning.Lock()
	defer h.planning.Unlock()
	began, want := time.Now(), ""
	if some {
		var err error
		if want, err = h.o.Store.PlanStamp(ctx, h.o.Store.Read(), l.g.id); err != nil {
			if ctx.Err() == nil {
				h.o.Log.Warn("looking whether what a gateway goes on with has changed", "gateway", l.g.id, "error", err)
			}
			return nil, nil
		}
	}
	had := l.planned.Load()
	if had != nil && had.stamp == want && (want == "" || time.Since(had.at) < planLast) {
		return nil, nil
	}
	if had != nil && had.stamp != "" && want != "" && time.Since(had.at) < planShare*had.took {
		// Somebody changes the devices one after the other: it is worked out again once that has its time.
		return nil, nil
	}
	p := &collect.KeepPlan{}
	if some {
		v, err := h.o.Store.GetGateway(ctx, h.o.Store.Read(), l.g.id)
		if err != nil {
			return nil, nil
		}
		if p, err = h.keeper.PlanFor(ctx, v.ID, v.KeepReading); err != nil {
			if ctx.Err() == nil {
				h.o.Log.Warn("working out what a gateway goes on with while it is cut off", "gateway", v.Name, "error", err)
			}
			return nil, nil
		}
	}
	return p, &planned{stamp: want, at: time.Now(), took: time.Since(began)}
}

// Did tells a gateway that a side of a device was read now, which it goes on from when it is cut off.
func (h *Hub) Did(id int64, side collect.Side) {
	l := h.first(id, nil)
	if l == nil {
		return
	}
	b, _ := json.Marshal(side)
	// Nobody waits for it: whoever has read a device goes on with the next.
	_, _, _ = l.conn.SendRequest(Did, false, b)
}

// planned is what a program was given to go on with: as of what was on record, when, and how long that took.
type planned struct {
	stamp string
	at    time.Time
	took  time.Duration
}

// give sends a plan and waits until it is taken.
func (l *link) give(ctx context.Context, p *collect.KeepPlan) error {
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if len(b) > MaxPlan || bound.Values(b, MaxPlanValues+1) > MaxPlanValues {
		if err := l.give(ctx, &collect.KeepPlan{}); err != nil {
			return err
		}
		return errTooLarge
	}
	ctx, cancel := context.WithTimeout(ctx, giveTime)
	defer cancel()
	ch, err := l.open(ctx, Plan, nil)
	if err != nil {
		return err
	}
	defer ch.Close()
	defer context.AfterFunc(ctx, func() { ch.Close() })()
	if _, err := ch.Write(b); err != nil {
		return err
	}
	if err := ch.CloseWrite(); err != nil {
		return err
	}
	b, err = io.ReadAll(io.LimitReader(ch, 100))
	if err == nil && string(b) != Taken {
		err = errors.New("it did not take it")
	}
	return err
}

// What one plan may be: that of 5,000 servers, each read over SSH and its BMC over Redfish, both through a jump host and
// with keys of 4,096 bits, comes to 80 MB and 375,000 values. And one reading that is asked for, which has the definitions
// of devices that no maker's list fits in it.
const (
	MaxPlan       = 96 << 20
	MaxPlanValues = 1_000_000
	MaxRead       = 4 << 20
	MaxReadValues = 200_000
)

// giveTime is how long it may take to send one, of some hundred KB for most and over a thin line at times.
const giveTime = 5 * time.Minute

// errTooLarge is for a plan that is more than a gateway takes.
var errTooLarge = errors.New("more than a gateway goes on with")

// Taken is a gateway's answer to a plan.
const Taken = "taken"
