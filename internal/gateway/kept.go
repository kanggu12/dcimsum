package gateway

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"runtime/debug"
	"slices"
	"time"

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

// Stored is the server's answer to some of them: those with these numbers are stored, or are not wanted.
type Stored struct {
	Numbers []int64 `json:"numbers"`
}

const (
	// maxKept is the most one kept reading may be, packed and unpacked.
	maxKept = 32 << 20
	// takeAtOnce is how many readings are stored in one write: the others who write have their turns in between.
	takeAtOnce = 20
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
	if size > maxKept {
		return nil, errors.New("more than a kept reading has")
	}
	b := make([]byte, size)
	_, err := io.ReadFull(r, b)
	return b, err
}

// Filling is whether a gateway still has readings of a side of a device to hand over.
func (h *Hub) Filling(id int64, of collect.Side) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	g := h.gates[id]
	return g != nil && (g.fillingAll || g.filling[of])
}

// FillingDevices are the devices of which readings are being taken over, of all gateways.
func (h *Hub) FillingDevices() []int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []int64
	for _, g := range h.gates {
		for s := range g.filling {
			if !slices.Contains(out, s.Device) {
				out = append(out, s.Device)
			}
		}
	}
	return out
}

// takeFrom takes over what a gateway kept, when it has something and nobody is at it.
func (h *Hub) takeFrom(l *link) {
	h.mu.Lock()
	waits := l.state.Waiting > 0 && !time.Now().Before(l.rests)
	h.mu.Unlock()
	if !waits || h.keeper == nil {
		return
	}
	if !l.taking.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer l.taking.Store(false)
		defer func() {
			// What a gateway sends may be anything, and is no reason for the server to end.
			if p := recover(); p != nil {
				h.o.Log.Error("taking over what a gateway read stopped on an internal fault", "gateway", l.g.id, "panic", p, "stack", string(debug.Stack()))
				l.end(model.GatewayBroken)
			}
		}()
		n, err := h.take(l)
		h.mu.Lock()
		l.g.filling, l.g.fillingAll = nil, false
		if err != nil {
			// What could not be stored may not be the next time either, and that is no line in the log every few
			// seconds of a day.
			l.rests = time.Now().Add(takeRests * h.ping)
		}
		h.mu.Unlock()
		switch {
		case err != nil && l.over():
			// The rest comes when it is back.
		case err != nil:
			h.o.Log.Warn("taking over what a gateway read while it was cut off", "gateway", l.g.id, "taken", n, "error", err)
		case n > 0:
			h.o.Log.Info("a gateway handed over what it read while it was cut off", "gateway", l.g.id, "readings", n)
		}
		ctx, cancel := context.WithTimeout(l.ctx, 5*time.Second)
		defer cancel()
		h.note(ctx, l.g)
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
	in := bufio.NewReader(ch)
	b, err := ReadFrame(in)
	if err != nil {
		return 0, err
	}
	var head KeptHead
	if err := json.Unmarshal(b, &head); err != nil {
		return 0, err
	}
	if head.Format != KeptFormat {
		return 0, errors.New("they are written in another form than this version reads; the gateway and the server are of versions too far apart")
	}
	h.mu.Lock()
	g := l.g
	g.filling = map[collect.Side]bool{}
	for _, s := range head.Sides {
		g.filling[s.Side] = true
	}
	// The others can be read from now on.
	g.fillingAll = false
	h.mu.Unlock()
	taken := 0
	for _, s := range head.Sides {
		var list []collect.Kept
		for i := range s.Count {
			b, err := ReadFrame(in)
			if err != nil {
				return taken, err
			}
			k, err := unpackKept(b)
			if err != nil {
				return taken, err
			}
			if k.Side != s.Side {
				return taken, errors.New("a reading of another device than was said")
			}
			// Its times are by the clock of the gateway.
			k.From = int64(At(k.From, l.ahead))
			list = append(list, *k)
			last := i == s.Count-1
			if len(list) < takeAtOnce && !last {
				continue
			}
			if err := h.keeper.TakeKept(ctx, g.id, l.said.Stream, s.Side, list, last); err != nil {
				return taken, err
			}
			var done Stored
			for _, k := range list {
				done.Numbers = append(done.Numbers, k.N)
			}
			b, _ = json.Marshal(done)
			if err := WriteFrame(ch, b); err != nil {
				return taken, err
			}
			taken += len(list)
			h.mu.Lock()
			now := At(time.Now().UnixMilli(), 0)
			g.state.HandedOver += int64(len(list))
			g.state.HandedAt = &now
			h.mu.Unlock()
			list = nil
		}
		h.mu.Lock()
		delete(g.filling, s.Side)
		h.mu.Unlock()
	}
	return taken, nil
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

func unpackKept(b []byte) (*collect.Kept, error) {
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	b, err = io.ReadAll(io.LimitReader(z, maxKept+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxKept {
		return nil, errors.New("more than a kept reading has")
	}
	var k collect.Kept
	if err := json.Unmarshal(b, &k); err != nil {
		return nil, err
	}
	k.Class, k.Detail, k.Run = plain(k.Class), plain(k.Detail), plain(k.Run)
	return &k, nil
}

// keepPlans gives the gateways what they go on with, as soon as one is connected and whenever that is another, until ctx
// ends.
func (h *Hub) keepPlans(ctx context.Context) {
	if h.keeper == nil {
		return
	}
	t := time.NewTicker(h.plans)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-h.came:
		case <-t.C:
		}
		h.plan(ctx)
	}
}

// plan gives each gateway what it goes on with when that is something else than it has. Of several programs with one
// token the first has it, and the others none: two that went on would each ask every device.
func (h *Hub) plan(ctx context.Context) {
	type todo struct {
		l     *link
		first bool
	}
	h.mu.Lock()
	var list []todo
	for _, g := range h.gates {
		for i, l := range g.links {
			// One of another version may read a device in another way, and has none.
			list = append(list, todo{l, i == 0 && l.said.Version == h.o.Version})
		}
	}
	h.mu.Unlock()
	for _, t := range list {
		began, want := time.Now(), ""
		if t.first {
			var err error
			if want, err = h.o.Store.PlanStamp(ctx, h.o.Store.Read(), t.l.g.id); err != nil {
				if ctx.Err() == nil {
					h.o.Log.Warn("looking whether what a gateway goes on with has changed", "gateway", t.l.g.id, "error", err)
				}
				continue
			}
		}
		had := t.l.planned.Load()
		if had != nil && had.stamp == want && (want == "" || time.Since(had.at) < planLast) {
			continue
		}
		if had != nil && had.stamp != "" && want != "" && time.Since(had.at) < planShare*had.took {
			// Somebody changes the devices one after the other: it is worked out again once that has its time.
			continue
		}
		p := &collect.KeepPlan{}
		if t.first {
			v, err := h.o.Store.GetGateway(ctx, h.o.Store.Read(), t.l.g.id)
			if err != nil {
				continue
			}
			if p, err = h.keeper.PlanFor(ctx, v.ID, v.KeepReading); err != nil {
				if ctx.Err() == nil {
					h.o.Log.Warn("working out what a gateway goes on with while it is cut off", "gateway", v.Name, "error", err)
				}
				continue
			}
		}
		if err := t.l.give(ctx, p); err != nil {
			if !t.l.over() {
				h.o.Log.Warn("telling a gateway what to go on with while it is cut off", "gateway", t.l.g.id, "error", err)
			}
			continue
		}
		t.l.planned.Store(&planned{stamp: want, at: time.Now(), took: time.Since(began)})
	}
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
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	ch, err := l.open(ctx, Plan, nil)
	if err != nil {
		return err
	}
	defer ch.Close()
	defer context.AfterFunc(ctx, func() { ch.Close() })()
	if err := json.NewEncoder(ch).Encode(p); err != nil {
		return err
	}
	if err := ch.CloseWrite(); err != nil {
		return err
	}
	b, err := io.ReadAll(io.LimitReader(ch, 100))
	if err == nil && string(b) != Taken {
		err = errors.New("it did not take it")
	}
	return err
}

// Taken is a gateway's answer to a plan.
const Taken = "taken"
