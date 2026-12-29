package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

const (
	// greetTime is how long a gateway has to say who it is, once it was let in by its token.
	greetTime = 15 * time.Second
	// linksMost is how many programs may be connected as one gateway: two or three, so that one of them can go.
	linksMost = 8
	// noteEvery is how often what is known of the gateways is written down, and whether their tokens still hold is
	// looked up.
	noteEvery = 10 * time.Second
	// seenEvery is how often it is written that one is there of which nothing else changed.
	seenEvery = time.Minute
	// saidMost is how much of a text that a gateway says of itself is kept.
	saidMost = 200
)

// Options are what a hub works with.
type Options struct {
	Store *store.Store
	Log   *slog.Logger
	// Version is that of this server.
	Version string
	// Changed is called when a gateway is in another way than it was.
	Changed func(gateway int64)
}

// Hub has the connections of the gateways, on the server that leads.
type Hub struct {
	o Options
	// ping, silent, noted and plans are PingEvery, SilentAfter, noteEvery and planEvery, and waits is takeWait; tests
	// shorten them (Quicken, Patience).
	ping, silent, noted, plans, waits time.Duration

	mu    sync.Mutex
	gates map[int64]*gate
	// over is set when the hub is closed, and serving counts the connections.
	over    bool
	serving sync.WaitGroup
	// greeting are the connections of which it is not known yet who is there, with the gateway whose token let them in.
	greeting map[net.Conn]int64
	// keeper has what the gateways go on with while they are cut off (kept.go).
	keeper Keeper
	// planning is held by who works out one of those plans.
	planning sync.Mutex
	// came is told when a gateway is connected, which is to have its plan at once.
	came chan struct{}

	// writing is held by who writes down how a gateway is, so that what was so last is written last.
	writing sync.Mutex
}

// gate is one gateway: the programs that are connected as it, in the order they came. What is in it is guarded by the
// mu of the hub, but for the counters.
type gate struct {
	id    int64
	links []*link
	// open are the connections to devices.
	open atomic.Int64
	// state is as it is to be written down, and written as it was the last time, at noted.
	state, written store.GatewayState
	known          bool
	noted          time.Time
	// since is since when the first of them is that.
	since time.Time
	// back is when it was connected again after it had been away since away.
	back, away time.Time
	// filling are the devices whose readings of the time it was cut off are not all stored yet, as the program that is
	// taking says; all of them while one of the programs has not said yet (link.unsaid, kept.go).
	filling map[collect.Side]bool
	// fills is since when they are waited for, and taking the program that hands them over now.
	fills  time.Time
	taking *link
	// large is held for the large answer that is in memory (reads.go).
	large chan struct{}
}

// link is one program that is connected.
type link struct {
	h    *Hub
	g    *gate
	conn ssh.Conn
	line *Heard
	hash string
	from string
	// first is when it connected from there for the first time.
	first model.Millis
	said  Greeting
	// ahead is by how many milliseconds its clock is ahead of the one here.
	ahead int64
	since time.Time
	// ended is closed when the connection is over; why is how, guarded by the mu of the hub, as state is, which it said
	// last.
	ended chan struct{}
	why   string
	state State
	// asking is held by who asks whether it is there, and proven is when the last question that it answered was sent.
	asking sync.Mutex
	proven time.Time
	// planned is what it was given to go on with, and giving is set while that is looked at.
	planned atomic.Pointer[planned]
	giving  atomic.Bool
	// rests is until when nothing is taken over, after it could not be stored; guarded by the mu of the hub.
	rests time.Time
	// unsaid is set while it has readings to hand over and has not said yet of which devices; guarded by the mu of the hub.
	unsaid bool
	// ctx is that of the connection, which what is stored of it is stored with.
	ctx context.Context
}

// NewHub makes a hub. Run has it look after the connections.
func NewHub(o Options) *Hub {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Changed == nil {
		o.Changed = func(int64) {}
	}
	return &Hub{o: o, ping: PingEvery, silent: SilentAfter, noted: noteEvery, plans: planEvery, waits: takeWait, gates: map[int64]*gate{}, greeting: map[net.Conn]int64{}, came: make(chan struct{}, 1)}
}

// Quicken has the hub ask whether the gateways are there, wait for their answers and write down how they are at other
// times than it does by itself, for a test. Call it before Run.
func (h *Hub) Quicken(ping, silent, noted time.Duration) {
	h.ping, h.silent, h.noted, h.plans = ping, silent, noted, noted
}

// Patience is how long the hub waits for the next of what a gateway hands over, for a test. Call it before Run.
func (h *Hub) Patience(wait time.Duration) { h.waits = wait }

// Run writes down how the gateways are until ctx ends, and then ends their connections.
func (h *Hub) Run(ctx context.Context) {
	// Whoever had the connections before is gone, and so are they.
	were, err := h.o.Store.UnlinkGateways(ctx)
	if err != nil && ctx.Err() == nil {
		h.o.Log.Warn("noting that no gateway is connected yet", "error", err)
	}
	for _, id := range were {
		h.o.Changed(id)
	}
	// Apart, as it takes seconds with some thousand devices behind a gateway.
	planning := make(chan struct{})
	go func() { defer close(planning); h.keepPlans(ctx) }()
	defer func() { <-planning }()
	t := time.NewTicker(h.noted)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			h.close()
			return
		case <-t.C:
		}
		h.check(ctx)
		h.mu.Lock()
		var all []*gate
		for _, g := range h.gates {
			if len(g.links) > 0 {
				all = append(all, g)
			}
		}
		h.mu.Unlock()
		for _, g := range all {
			h.note(ctx, g)
		}
	}
}

// close ends every connection and waits until each has been written down.
func (h *Hub) close() {
	h.mu.Lock()
	h.over = true
	h.mu.Unlock()
	h.endAll(func(*link) string { return model.GatewayServer })
	h.serving.Wait()
}

// endAll ends the connections for which why gives a reason.
func (h *Hub) endAll(why func(l *link) string) {
	h.mu.Lock()
	var over []*link
	for _, g := range h.gates {
		for _, l := range g.links {
			// The first reason is the one that is told.
			if w := why(l); w != "" {
				if over = append(over, l); l.why == "" {
					l.why = w
				}
			}
		}
	}
	h.mu.Unlock()
	for _, l := range over {
		l.conn.Close()
	}
}

// end ends one connection, also one that another has taken the place of and that is not among those of its gateway any
// more.
func (l *link) end(why string) {
	l.h.mu.Lock()
	if l.why == "" {
		l.why = why
	}
	l.h.mu.Unlock()
	l.conn.Close()
}

// Drop ends the connections of a gateway: it was deleted, or has another token. So it does those that have not said yet
// who they are: whoever has the token before could keep one waiting for this moment.
func (h *Hub) Drop(id int64) {
	h.mu.Lock()
	for c, of := range h.greeting {
		if of == id {
			delete(h.greeting, c)
			defer c.Close()
		}
	}
	h.mu.Unlock()
	h.endAll(func(l *link) string {
		if l.g.id == id {
			return model.GatewayToken
		}
		return ""
	})
}

// check ends the connections of gateways that were deleted or have another token by now. This server is told so at
// once when it is asked for that, and not when the rows were changed in another way.
func (h *Hub) check(ctx context.Context) {
	hashes, err := h.o.Store.GatewayHashes(ctx, h.o.Store.Read())
	if err != nil {
		return
	}
	h.endAll(func(l *link) string {
		if hashes[l.g.id] != l.hash {
			return model.GatewayToken
		}
		return ""
	})
}

// Serve talks to a program that connected as a gateway until the connection ends. Its token was looked at, and hash is
// what that is kept as.
func (h *Hub) Serve(ctx context.Context, id int64, hash, from string, over net.Conn) {
	conn := Hear(over)
	defer conn.Close()
	h.mu.Lock()
	if h.over {
		h.mu.Unlock()
		return
	}
	h.serving.Add(1)
	h.greeting[conn] = id
	h.mu.Unlock()
	defer h.serving.Done()
	defer func() { h.mu.Lock(); delete(h.greeting, conn); h.mu.Unlock() }()

	l, reqs, name, err := h.greet(ctx, id, hash, from, conn)
	if err != nil {
		h.o.Log.Warn("a gateway connected and did not say who it is", "gateway", id, "from", from, "error", err)
		return
	}
	defer l.conn.Close()
	go l.hear(reqs)
	if !h.add(ctx, l, conn) {
		return
	}
	h.o.Log.Info("a gateway is connected", "gateway", name, "from", from, "host", l.said.Host, "version", l.said.Version)
	defer context.AfterFunc(ctx, func() { l.end(model.GatewayServer) })()
	go l.watch()
	l.conn.Wait()
	why := h.remove(ctx, l)
	h.o.Log.Info("a gateway is not connected any more", "gateway", name, "from", from, "why", why, "after", time.Since(l.since).Round(time.Second))
}

// greet makes the SSH connection and hears who is there.
func (h *Hub) greet(ctx context.Context, id int64, hash, from string, conn *Heard) (*link, <-chan *ssh.Request, string, error) {
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	late := time.AfterFunc(greetTime, func() { conn.Close() })
	defer late.Stop()
	// The WebSocket was let in by the token of the gateway, over TLS. A key of the program's own would say nothing more.
	c, chans, reqs, err := ssh.NewClientConn(conn, "gateway", &ssh.ClientConfig{User: "dcimsum", HostKeyCallback: ssh.InsecureIgnoreHostKey(), ClientVersion: "SSH-2.0-dcimsum"})
	if err != nil {
		return nil, nil, "", err
	}
	// It opens nothing here.
	go func() {
		for n := range chans {
			_ = n.Reject(ssh.Prohibited, "a gateway opens no channels")
		}
	}()
	for r := range reqs {
		if r.Type != Hello {
			_ = r.Reply(false, nil)
			continue
		}
		l := &link{h: h, ctx: ctx, conn: c, line: conn, hash: hash, from: from, since: time.Now(), ended: make(chan struct{})}
		err := json.Unmarshal(r.Payload, &l.said)
		var v *model.Gateway
		if err == nil {
			v, err = h.o.Store.GetGateway(ctx, h.o.Store.Read(), id)
		}
		if err == nil {
			b, _ := json.Marshal(Welcome{Gateway: v.Name, Version: h.o.Version})
			err = r.Reply(true, b)
		}
		if err != nil {
			c.Close()
			return nil, nil, "", err
		}
		l.first = model.Now()
		if i := slices.IndexFunc(v.Addresses, func(a model.GatewayAddress) bool { return a.Address == from }); i >= 0 {
			l.first = v.Addresses[i].FirstAt
		}
		s := &l.said
		s.Host, s.Version, s.Instance, s.Stream = plain(s.Host), plain(s.Version), plain(s.Instance), plain(s.Stream)
		s.Networks = s.Networks[:min(len(s.Networks), 100)]
		for i := range s.Networks {
			s.Networks[i] = plain(s.Networks[i])
		}
		l.ahead, l.state = s.Now-l.since.UnixMilli(), s.State
		h.mu.Lock()
		if h.gates[id] == nil {
			h.gates[id] = &gate{id: id, large: make(chan struct{}, 1)}
		}
		l.g = h.gates[id]
		h.mu.Unlock()
		return l, reqs, v.Name, nil
	}
	c.Close()
	return nil, nil, "", errors.New("the connection ended before that")
}

// plain is text of a gateway as it is shown and logged. Whoever has the token writes it.
func plain(s string) string {
	s = strings.Map(func(r rune) rune {
		// Neither what a terminal takes for an order, of the old set and of the one above it, nor what nobody sees.
		if r == utf8.RuneError || !unicode.IsGraphic(r) {
			return -1
		}
		return r
	}, s)
	for len(s) > saidMost {
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	return s
}

// hear answers what a gateway asks of the connection itself.
func (l *link) hear(reqs <-chan *ssh.Request) {
	for r := range reqs {
		switch r.Type {
		case Ping:
			_ = r.Reply(true, nil)
		case Bye:
			l.h.mu.Lock()
			if l.why == "" {
				l.why = model.GatewayClosed
			}
			l.h.mu.Unlock()
			_ = r.Reply(true, nil)
		default:
			_ = r.Reply(false, nil)
		}
	}
}

// add takes a connection among those of its gateway, and says whether it is one of them.
func (h *Hub) add(ctx context.Context, l *link, conn net.Conn) bool {
	g := l.g
	was, err := h.o.Store.GatewayStateOf(ctx, h.o.Store.Read(), g.id)
	var hashes map[int64]string
	if err == nil {
		// Its token was looked at when it connected, and it may have taken its time since.
		hashes, err = h.o.Store.GatewayHashes(ctx, h.o.Store.Read())
	}
	if err == nil && hashes[g.id] != l.hash {
		return false
	}
	if err != nil {
		h.o.Log.Warn("reading how a gateway was", "gateway", g.id, "error", err)
		return false
	}
	h.mu.Lock()
	if _, waits := h.greeting[conn]; h.over || !waits {
		// It was dropped after that.
		h.mu.Unlock()
		return false
	}
	if !g.known {
		g.state, g.written, g.known = *was, *was, true
	}
	// The same run of the program, whose last connection is gone without a word.
	var before []*link
	g.links = slices.DeleteFunc(g.links, func(o *link) bool {
		if o.said.Instance != l.said.Instance {
			return false
		}
		before = append(before, o)
		return true
	})
	if len(g.links) >= linksMost {
		out := g.crowd(l)
		if out == nil {
			h.mu.Unlock()
			h.o.Log.Warn("a gateway has as many programs connected as it may", "gateway", g.id, "from", l.from)
			return false
		}
		// Whoever holds the token cannot keep the gateway itself out by taking every place.
		g.links = slices.DeleteFunc(g.links, func(o *link) bool { return o == out })
		before = append(before, out)
	}
	now := model.Millis(l.since.UnixMilli())
	if len(g.links) == 0 && len(before) == 0 {
		g.back = l.since
		if was.LostAt != nil {
			g.away = was.LostAt.Time()
		}
		g.state.LinkedAt, g.state.HandedOver, g.state.HandedAt = &now, 0, nil
	}
	if g.links = append(g.links, l); g.links[0] == l {
		g.since = time.Now()
	}
	if l.state.Waiting > 0 {
		// Until it is known which they are, none of the devices is read: what comes then is of before.
		l.unsaid, g.fills = true, time.Now()
	}
	h.mu.Unlock()
	for _, o := range before {
		o.end(model.GatewayBroken)
	}
	fresh := false
	if err := h.o.Store.Write(ctx, func(tx *sql.Tx) (err error) {
		fresh, err = h.o.Store.NoteGatewayFrom(ctx, tx, g.id, l.from)
		return err
	}); err != nil && ctx.Err() == nil {
		h.o.Log.Warn("writing down where a gateway connected from", "gateway", g.id, "error", err)
	}
	if fresh {
		h.o.Log.Warn("a gateway connected from an address that it never had before", "gateway", g.id, "from", l.from)
	}
	h.note(ctx, g)
	h.replan()
	return true
}

// crowd is the program that makes room for another one, nil for none: of the place that has the most of them, when that has
// more than the other one's would, or else of the one that was heard of last, when the other one's was before that.
func (g *gate) crowd(l *link) *link {
	of := map[string]int{}
	for _, o := range g.links {
		of[place(o.from)]++
	}
	var most, last *link
	for _, o := range g.links {
		if of[place(o.from)] > of[place(l.from)]+1 && (most == nil || of[place(o.from)] >= of[place(most.from)]) {
			most = o
		}
		if o.first > l.first && (last == nil || o.first >= last.first) {
			last = o
		}
	}
	if most != nil {
		return most
	}
	return last
}

// place is an address, or the network that somebody has who has one over IPv6.
func place(from string) string {
	if a, err := netip.ParseAddr(from); err == nil && a.Is6() && !a.Is4In6() {
		if p, err := a.Prefix(64); err == nil {
			return p.String()
		}
	}
	return from
}

// replan has it looked at soon what each gateway is to go on with.
func (h *Hub) replan() {
	select {
	case h.came <- struct{}{}:
	default:
	}
}

// remove takes a connection out, and says how it ended.
func (h *Hub) remove(ctx context.Context, l *link) string {
	h.mu.Lock()
	g := l.g
	if l.why == "" {
		l.why = model.GatewayBroken
	}
	why := l.why
	close(l.ended)
	i := slices.Index(g.links, l)
	if i >= 0 {
		if g.links = slices.Delete(g.links, i, i+1); i == 0 {
			g.since = time.Now()
		}
		if len(g.links) == 0 {
			now := model.Now()
			g.state.LinkedAt, g.state.LostAt, g.state.LostWhy = nil, &now, why
			g.filling = nil
		}
	}
	left := len(g.links)
	h.mu.Unlock()
	if i == 0 && left > 0 {
		// The one that is first now is to go on while the line is cut, and knows with nothing yet.
		h.replan()
	}
	if i >= 0 {
		// Also when it is this server that stops: the next one that leads says since when it is away.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		h.note(ctx, g)
	}
	return why
}

// note writes down how a gateway is, when that is another way than it was or some time has passed.
func (h *Hub) note(ctx context.Context, g *gate) {
	h.writing.Lock()
	defer h.writing.Unlock()
	h.mu.Lock()
	s := &g.state
	s.Links, s.Connections, s.Waiting, s.WaitingFrom = int64(len(g.links)), g.open.Load(), 0, nil
	s.Programs = make(model.GatewayPrograms, 0, len(g.links))
	for i, l := range g.links {
		if i == 0 {
			// The one that connections go through is the one that is shown.
			s.Address, s.Host, s.Program, s.Networks = l.from, l.said.Host, l.said.Version, l.said.Networks
			s.ReadsNot = ""
			if l.said.Version != h.o.Version {
				s.ReadsNot = model.GatewayOtherVersion
			}
		}
		s.Programs = append(s.Programs, model.GatewayProgram{Address: l.from, Host: l.said.Host, Program: l.said.Version, Networks: append(model.Tags{}, l.said.Networks...), LinkedAt: model.Millis(l.since.UnixMilli())})
		if s.Waiting += l.state.Waiting; l.state.Waiting > 0 {
			if at := At(l.state.WaitingFrom, l.ahead); s.WaitingFrom == nil || at < *s.WaitingFrom {
				s.WaitingFrom = &at
			}
		}
	}
	if len(g.links) == 0 {
		s.Connections = 0
	} else {
		now := model.Now()
		s.SeenAt = &now
	}
	was, is := g.written, *s
	was.SeenAt = is.SeenAt
	same := reflect.DeepEqual(was, is)
	if same && time.Since(g.noted) < seenEvery {
		h.mu.Unlock()
		return
	}
	g.written, g.noted = is, time.Now()
	h.mu.Unlock()
	if err := h.o.Store.Write(store.MayBeLost(ctx), func(tx *sql.Tx) error { return h.o.Store.NoteGateway(ctx, tx, g.id, &is) }); err != nil {
		if ctx.Err() == nil {
			h.o.Log.Warn("writing down how a gateway is", "gateway", g.id, "error", err)
		}
		h.mu.Lock()
		// It is written the next time.
		g.noted = time.Time{}
		h.mu.Unlock()
		return
	}
	if !same {
		h.o.Changed(g.id)
	}
}

// watch asks now and then whether a gateway is still there, and ends its connection when it is not.
func (l *link) watch() {
	t := time.NewTicker(l.h.ping)
	defer t.Stop()
	for {
		if l.there() {
			l.h.takeFrom(l)
		}
		select {
		case <-l.ended:
			return
		case <-t.C:
		}
	}
}

// there asks a gateway whether it is there. A question that somebody else asked after this one came to mind will do: a
// hundred devices that fail at once are one question.
func (l *link) there() bool {
	want := time.Now()
	l.asking.Lock()
	defer l.asking.Unlock()
	if l.proven.After(want) {
		return true
	}
	sent := time.Now()
	type answer struct {
		ok    bool
		state []byte
		err   error
	}
	var a answer
	got := make(chan struct{})
	go func() {
		defer close(got)
		a.ok, a.state, a.err = l.conn.SendRequest(Ping, true, nil)
	}()
	if l.line.Await(got, l.ended, l.h.silent) {
		l.end(model.GatewaySilent)
		return false
	}
	select {
	case <-got:
	default:
		return false
	}
	if a.err != nil {
		return false
	}
	l.proven = sent
	var s State
	if json.Unmarshal(a.state, &s) == nil {
		l.h.mu.Lock()
		l.state = s
		l.h.mu.Unlock()
	}
	return true
}

// first is the connection of a gateway that was there first of those that are left, past the ones in tried.
func (h *Hub) first(id int64, tried []*link) *link { return h.firstOf(id, "", tried) }

// firstOf is first of those of a version, empty for any.
func (h *Hub) firstOf(id int64, version string, tried []*link) *link {
	h.mu.Lock()
	defer h.mu.Unlock()
	if g := h.gates[id]; g != nil {
		for _, l := range g.links {
			if !slices.Contains(tried, l) && (version == "" || l.said.Version == version) {
				return l
			}
		}
	}
	return nil
}

// Linked is whether a gateway is connected. One that is again after it was away for a while says since when it is, and
// for how long it was not.
func (h *Hub) Linked(id int64) (linked bool, back time.Time, away time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	g := h.gates[id]
	if g == nil || len(g.links) == 0 {
		return false, time.Time{}, 0
	}
	if g.away.IsZero() {
		return true, g.back, 0
	}
	return true, g.back, g.back.Sub(g.away)
}

// Since is since when connections go through the program that they go through now.
func (h *Hub) Since(id int64) time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	if g := h.gates[id]; g != nil {
		return g.since
	}
	return time.Time{}
}

// offline is the failure of what needs a gateway that is not connected.
func offline(name string) error {
	return collect.Errorf(collect.GatewayOffline, "the gateway %s is not connected", name)
}

// errGone is for a connection to a gateway that ended under what went on over it.
var errGone = errors.New("the connection to the gateway ended")

// Gateway is a gateway as the start of a way to a device.
func (h *Hub) Gateway(id int64, name string) *collect.Gateway {
	g := &collect.Gateway{ID: id, Name: name}
	g.Dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		return h.dial(ctx, g, network, address)
	}
	g.Lookup = func(ctx context.Context, host string) ([]netip.Addr, error) { return h.lookup(ctx, g, host) }
	g.Watch = func() func() bool {
		l := h.first(id, nil)
		// Asked once something failed: whether that says anything of the device.
		return func() bool { return l == nil || !l.there() }
	}
	if l := h.first(id, nil); l != nil && l.said.Version == h.o.Version {
		g.Reader = reader{h, g}
	}
	return g
}

// lookup asks a gateway for the addresses of a name.
func (h *Hub) lookup(ctx context.Context, of *collect.Gateway, name string) ([]netip.Addr, error) {
	l := h.first(of.ID, nil)
	if l == nil {
		return nil, offline(of.Name)
	}
	ch, err := l.open(ctx, Lookup, []byte(name))
	if err != nil {
		if errors.Is(err, errGone) {
			return nil, offline(of.Name)
		}
		return nil, l.told(err, of.Name, "udp", net.JoinHostPort(name, "0"))
	}
	defer ch.Close()
	defer context.AfterFunc(ctx, func() { ch.Close() })()
	var out []netip.Addr
	err = json.NewDecoder(io.LimitReader(ch, 64<<10)).Decode(&out)
	return out, err
}

// dial opens a connection from a gateway.
func (h *Hub) dial(ctx context.Context, to *collect.Gateway, network, target string) (net.Conn, error) {
	kind := TCP
	switch network {
	case "tcp", "tcp4", "tcp6":
	case "udp", "udp4", "udp6":
		kind = UDP
	default:
		return nil, collect.Errorf(collect.Unsupported, "a gateway passes on TCP and UDP, not %s", network)
	}
	host, port, err := net.SplitHostPort(target)
	n, perr := strconv.ParseUint(port, 10, 16)
	if err != nil || perr != nil || n == 0 || host == "" {
		return nil, &net.OpError{Op: "dial", Net: network, Err: &net.AddrError{Err: "no host and port", Addr: target}}
	}
	var tried []*link
	for {
		l := h.first(to.ID, tried)
		if l == nil {
			return nil, offline(to.Name)
		}
		ch, err := l.open(ctx, kind, OpenTo(host, uint16(n)))
		if errors.Is(err, errGone) {
			// Another program may be connected with the same token.
			tried = append(tried, l)
			continue
		}
		if err != nil {
			return nil, l.told(err, to.Name, network, target)
		}
		l.g.open.Add(1)
		counted := &counted{ReadWriteCloser: ch, g: l.g}
		if kind == UDP {
			return NewPackets(counted, target), nil
		}
		return &stream{counted: counted, half: ch, line: l.conn, remote: address{"tcp", target}}, nil
	}
}

// open opens a channel, for as long as ctx lets it.
func (l *link) open(ctx context.Context, kind string, extra []byte) (ssh.Channel, error) {
	type opened struct {
		ch  ssh.Channel
		err error
	}
	got := make(chan opened, 1)
	go func() {
		ch, reqs, err := l.conn.OpenChannel(kind, extra)
		if err == nil {
			go ssh.DiscardRequests(reqs)
		}
		got <- opened{ch, err}
	}()
	// One that opens after nobody waits for it any more is closed again.
	leave := func(err error) (ssh.Channel, error) {
		go func() {
			if o := <-got; o.err == nil {
				o.ch.Close()
			}
		}()
		return nil, err
	}
	select {
	case o := <-got:
		var refused *ssh.OpenChannelError
		if o.err != nil && !errors.As(o.err, &refused) {
			return nil, errGone
		}
		return o.ch, o.err
	case <-l.ended:
		return leave(errGone)
	case <-ctx.Done():
		return leave(ctx.Err())
	}
}

// told is why a connection was not opened, as the error that it would be of a connection from here: whoever asks for
// one need not know that it goes through a gateway.
func (l *link) told(err error, name, network, target string) error {
	failed := func(err error) error {
		return &net.OpError{Op: "dial", Net: network, Addr: address{network, target}, Err: err}
	}
	var refused *ssh.OpenChannelError
	if !errors.As(err, &refused) {
		return failed(err)
	}
	host, _, _ := net.SplitHostPort(target)
	reason, words, _ := strings.Cut(plain(refused.Message), ": ")
	switch reason {
	case Refused:
		return failed(os.NewSyscallError("connect", syscall.ECONNREFUSED))
	case NoAnswer:
		return failed(os.NewSyscallError("connect", syscall.ETIMEDOUT))
	case Unreachable:
		return failed(os.NewSyscallError("connect", syscall.EHOSTUNREACH))
	case NoName:
		return failed(&net.DNSError{Err: "no such host", Name: host, IsNotFound: true})
	case Denied:
		return collect.Errorf(collect.GatewayRefused, "the gateway %s does not go to %s: %s", name, host, words)
	case Itself:
		return collect.Errorf(collect.GatewayItself, "the gateway %s does not go to %s: %s", name, host, words)
	}
	return &collect.Error{Class: collect.Unreachable, Detail: "the gateway " + name + " could not connect", Err: errors.New(plain(refused.Message))}
}

// counted counts a connection among the open ones until it is closed.
type counted struct {
	io.ReadWriteCloser
	g    *gate
	once sync.Once
}

func (c *counted) Close() error {
	c.once.Do(func() { c.g.open.Add(-1) })
	return c.ReadWriteCloser.Close()
}

// stream is a TCP connection from a gateway.
type stream struct {
	*counted
	half interface{ CloseWrite() error }
	line ssh.Conn
	// remote is as it was asked for: the address behind a name is known to the gateway alone.
	remote net.Addr
}

// Read reads what the device says. When the line to the gateway broke, that is not the end of what it had to say.
func (s *stream) Read(b []byte) (int, error) {
	n, err := s.counted.Read(b)
	if err == io.EOF {
		if _, _, gone := s.line.SendRequest(Still, false, nil); gone != nil {
			err = &net.OpError{Op: "read", Net: "tcp", Addr: s.remote, Err: io.ErrUnexpectedEOF}
		}
	}
	return n, err
}

func (s *stream) CloseWrite() error    { return s.half.CloseWrite() }
func (s *stream) LocalAddr() net.Addr  { return address{"tcp", "gateway"} }
func (s *stream) RemoteAddr() net.Addr { return s.remote }

// SetDeadline says that there are none, as for a connection through a jump host: whoever has one ends a read by closing
// it.
func (s *stream) SetDeadline(time.Time) error      { return os.ErrNoDeadline }
func (s *stream) SetReadDeadline(time.Time) error  { return os.ErrNoDeadline }
func (s *stream) SetWriteDeadline(time.Time) error { return os.ErrNoDeadline }
