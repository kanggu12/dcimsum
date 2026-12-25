package console

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Keeping what serial ports print, for the devices that are set to it: a machine that dies at night has
// said why there, and nobody was looking. A BMC gives its port to one, so this has no line of its own: it
// is one more who listens to the console that people open, holds it open while nobody looks, and never has
// the keyboard.

const (
	// recordEvery is how often it is looked at which ports are to be kept.
	recordEvery = 15 * time.Second
	// gather is how long what is printed is gathered before it is stored: a machine that starts prints for
	// a minute, and a write for each line of it would hold up everybody else's.
	gather = 5 * time.Second
	// recordTime is how long opening a port may take.
	recordTime = 60 * time.Second
	// saveTime is how long storing a part may take, and lastSave how long it may still when the server stops.
	saveTime = 30 * time.Second
	lastSave = 5 * time.Second
)

// Port is a serial port whose output is kept. To says where it is: with another one the console that is open is
// that of another machine. With another Version the device or what it is signed in with was changed, and what
// failed before may go now.
type Port struct {
	Device      int64
	Name        string
	To, Version string
}

// Record is how the keeping of a port goes.
type Record struct {
	// On is that it is listened to now, since Since.
	On    bool         `json:"on" doc:"What the port prints is being kept now. While it is not and no error is given, the port is being opened."`
	Since model.Millis `json:"since" doc:"Since when it is so, on or off."`
	// Class and Detail are why not, the class as that of a collection run.
	Class  string `json:"error_class" doc:"Why it is not, as the class of a collection run; in_use when another program holds the port. Empty while it is, before the first try, and after somebody ended its console."`
	Detail string `json:"error"`
}

// Recorder keeps what serial ports print.
type Recorder struct {
	m   *Manager
	log *slog.Logger
	// ports are those to be kept, open says how one is opened, and save stores what it printed.
	ports func(context.Context) ([]Port, error)
	open  func(context.Context, Port) (Open, error)
	save  func(ctx context.Context, device int64, at model.Millis, b []byte) error
	// changed is called when one begins or ends.
	changed func(device int64)
	// every, gather and pause are recordEvery, gather and pauseAfter; tests shorten them.
	every, gather time.Duration
	pause         func(error, int) time.Duration

	// running is whether Run is at work.
	running atomic.Bool

	mu     sync.Mutex
	kept   map[int64]*keeping
	ended  map[int64]chan struct{}
	states map[int64]Record
	soon   chan struct{}
	wg     sync.WaitGroup
}

// keeping is one port that is kept.
type keeping struct {
	device int64
	// port may be another version of it at any time; it is read with the recorder's mu.
	port Port
	// session is the console it listens to, nil while there is none; it is read with mu too.
	session *Session
	stop    context.CancelFunc
	// again has a value put in it when the port is to be tried at once.
	again chan struct{}
	// done is closed when it has ended, and before is that of the one there was of the device until now: two
	// of them would store the same twice.
	done, before chan struct{}
}

// NewRecorder makes one; Run has it work.
func NewRecorder(m *Manager, log *slog.Logger, ports func(context.Context) ([]Port, error), open func(context.Context, Port) (Open, error), save func(context.Context, int64, model.Millis, []byte) error, changed func(int64)) *Recorder {
	return &Recorder{m: m, log: log, ports: ports, open: open, save: save, changed: changed, every: recordEvery, gather: gather, pause: pauseAfter,
		kept: map[int64]*keeping{}, ended: map[int64]chan struct{}{}, states: map[int64]Record{}, soon: make(chan struct{}, 1)}
}

// pauseAfter is how long a port rests after a try that failed, the n-th in a row. One that another program
// holds is left to it for a while, but not at once: it may be held by what a server that was cut off left
// behind, which a BMC lets go after a minute. A BMC that refuses the account is not asked until its accounts lock.
func pauseAfter(err error, n int) time.Duration {
	switch collect.ClassOf(err) {
	case collect.InUse:
		if n <= 4 {
			return 20 * time.Second
		}
		return 5 * time.Minute
	case collect.AuthFailed, collect.Permission, collect.Paused, collect.HostKeyChanged, collect.NotConfigured, collect.SerialUnknown, collect.Unsupported, collect.ReachUnconfirmed, collect.GatewayRefused, collect.GatewayItself:
		return 10 * time.Minute
	case collect.GatewayOffline:
		// The BMC is not asked at all, and what a machine prints as it starts is not to be missed for long.
		return 10 * time.Second
	}
	return min(time.Duration(n)*time.Minute, 10*time.Minute)
}

// Look has the ports looked at now, after a device or a setting was changed.
func (r *Recorder) Look() {
	select {
	case r.soon <- struct{}{}:
	default:
	}
}

// State is how the keeping of a device's port goes; false when it is not one of those that are kept.
func (r *Recorder) State(device int64) (Record, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.states[device]
	return s, ok
}

// Running is whether this server keeps anything at all.
func (r *Recorder) Running() bool { return r.running.Load() }

// Run keeps what the ports print until ctx ends, and stores the last of it.
func (r *Recorder) Run(ctx context.Context) {
	r.running.Store(true)
	defer r.running.Store(false)
	defer r.wg.Wait()
	tick := time.NewTicker(r.every)
	defer tick.Stop()
	for {
		r.look(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-r.soon:
		}
	}
}

// look begins with the ports that are new and leaves those that are no longer to be kept.
func (r *Recorder) look(ctx context.Context) {
	var want []Port
	if !r.m.limits().Off {
		var err error
		if want, err = r.ports(ctx); err != nil {
			if ctx.Err() == nil {
				r.log.Warn("looking which serial ports are to be kept", "error", err)
			}
			return
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	is := map[int64]bool{}
	for _, p := range want {
		is[p.Device] = true
		if k := r.kept[p.Device]; k != nil {
			if k.port == p {
				continue
			}
			if s := k.session; s != nil && k.port.To != p.To {
				// A BMC may take seconds to answer that the port is free.
				r.wg.Go(func() { s.End(Moved, "") })
			}
			k.port = p
			select {
			case k.again <- struct{}{}:
			default:
			}
			continue
		}
		pctx, stop := context.WithCancel(ctx)
		k := &keeping{device: p.Device, port: p, stop: stop, again: make(chan struct{}, 1), done: make(chan struct{}), before: r.ended[p.Device]}
		delete(r.ended, p.Device)
		r.kept[p.Device], r.states[p.Device] = k, Record{Since: model.Now()}
		r.wg.Go(func() { r.keep(pctx, k) })
	}
	for id, k := range r.kept {
		if !is[id] {
			k.stop()
			r.ended[id] = k.done
			delete(r.kept, id)
			delete(r.states, id)
		}
	}
	for id, done := range r.ended {
		select {
		case <-done:
			delete(r.ended, id)
		default:
		}
	}
}

// set says how a port goes, while it is one of those that are kept.
func (r *Recorder) set(k *keeping, on bool, err error) {
	s := Record{On: on, Since: model.Now()}
	// One that somebody ended is no failure: it is opened again in a moment.
	if err != nil && !errors.Is(err, errEnded) {
		s.Class, s.Detail = collect.ClassOf(err), err.Error()
	}
	r.mu.Lock()
	was, ok := r.states[k.device]
	if ok && r.kept[k.device] == k {
		if was.On == on && was.Class == s.Class {
			s.Since = was.Since
		}
		r.states[k.device] = s
	}
	r.mu.Unlock()
	if was.On != on || was.Class != s.Class {
		r.changed(k.device)
	}
}

// keep listens to one port for as long as it is to be kept, and opens it again whenever it ends.
func (r *Recorder) keep(ctx context.Context, k *keeping) {
	defer close(k.done)
	if k.before != nil {
		<-k.before
	}
	failed := 0
	for ctx.Err() == nil {
		r.mu.Lock()
		p := k.port
		r.mu.Unlock()
		began := time.Now()
		err := r.listen(ctx, k, p)
		if ctx.Err() != nil {
			return
		}
		// One that was open for a while and broke is no failure that goes on, and one that somebody ended is none.
		if failed++; time.Since(began) > recordTime+steadyAfter || errors.Is(err, errEnded) {
			failed = 1
		}
		r.set(k, false, err)
		r.log.Debug("a serial port is not kept", "device", p.Name, "error", err)
		select {
		case <-ctx.Done():
		case <-k.again:
			failed = 0
		case <-time.After(r.pause(err, failed)):
		}
	}
}

// listen opens the port, or joins the console there is of it, and stores what it prints until it ends.
func (r *Recorder) listen(ctx context.Context, k *keeping, p Port) error {
	o, err := r.open(ctx, p)
	if err != nil {
		return err
	}
	o.Recorded = true
	octx, done := context.WithTimeout(ctx, recordTime)
	s, _, err := r.m.Open(octx, o)
	done()
	if err != nil {
		return err
	}
	e, err := s.hear()
	if err != nil {
		return err
	}
	// Before the session is let go: what is stored by then is all that it said.
	defer e.close()
	r.mu.Lock()
	k.session = s
	moved := k.port.To != p.To
	r.mu.Unlock()
	defer func() { r.mu.Lock(); k.session = nil; r.mu.Unlock() }()
	if moved {
		// The device was changed while its port was being opened.
		s.End(Moved, "")
	}
	r.set(k, true, nil)
	for {
		// Something that could not be stored is not left until the port prints again.
		rest := time.Hour
		b, at, over := e.said()
		if len(b) > 0 {
			err := r.store(ctx, p.Device, at, b)
			if err == nil {
				e.took(len(b))
				continue
			}
			// It stays where it is and is tried again with what comes after it.
			rest = 2 * r.gather
			r.log.Warn("storing what a serial port printed", "device", p.Name, "error", err)
		}
		if over {
			return s.reason()
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		select {
		case <-ctx.Done():
			continue
		case <-e.news:
		case <-time.After(rest):
		}
		select {
		case <-ctx.Done():
		case <-s.over:
		case <-time.After(r.gather):
		}
	}
}

// store saves a part. It is not cut off by the end of ctx, after which it has a little time still.
func (r *Recorder) store(ctx context.Context, device int64, at model.Millis, b []byte) error {
	sctx, done := context.WithTimeout(context.WithoutCancel(ctx), saveTime)
	defer done()
	defer context.AfterFunc(ctx, func() { time.AfterFunc(lastSave, done) })()
	return r.save(sctx, device, at, b)
}

// ear is one that listens to a console and is nobody: it does not count as a view, has no keyboard, and is
// not waited for.
type ear struct {
	s    *Session
	at   int64
	news chan struct{}
}

// earMost is the most that is given at once.
const earMost = 64 << 10

// hear adds an ear. It begins where the last one ended, or with all that is there still.
func (s *Session) hear() (*ear, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.why != "" {
		return nil, ErrGone
	}
	e := &ear{s: s, at: max(s.from, s.heard), news: make(chan struct{}, 1)}
	s.ear, s.info.Recorded = e, true
	// Who has left already is gone as those who leave from now on are.
	here := map[int64]bool{}
	for v := range s.views {
		here[v.who.ID] = true
	}
	s.gone = map[int64]time.Time{}
	for id := range s.met {
		if !here[id] {
			s.gone[id] = s.left
		}
	}
	if e.at < s.end() {
		e.news <- struct{}{}
	}
	return e, nil
}

// said is what was printed and not taken yet, a part of it when it is much, with when that was, and whether the
// console is over with it.
func (e *ear) said() (b []byte, at model.Millis, over bool) {
	s := e.s
	s.mu.Lock()
	defer s.mu.Unlock()
	// More was printed than is held, as while the database was away: the middle is lost.
	e.at = max(e.at, s.from)
	rest := s.said[e.at-s.from:]
	n := min(len(rest), earMost)
	at = s.info.ActiveAt
	// Up to where the next time was noted: what was printed over minutes in which it could not be stored has
	// the times of those.
	for i, m := range s.marks {
		if m.pos > e.at {
			n = min(n, int(m.pos-e.at))
			break
		}
		at = s.marks[i].at
	}
	b = append(b, rest[:n]...)
	return b, at, s.why != "" && n == len(rest)
}

// took says that so much of it is stored.
func (e *ear) took(n int) {
	e.s.mu.Lock()
	e.at += int64(n)
	e.s.heard = e.at
	e.s.mu.Unlock()
}

// close takes the ear away. A console that nobody looks at then ends, and one that somebody does is as any
// other from now on.
func (e *ear) close() {
	s := e.s
	s.mu.Lock()
	s.ear, s.info.Recorded, s.gone = nil, false, nil
	alone := len(s.views) == 0
	s.left = s.m.now()
	s.mu.Unlock()
	if alone {
		s.End(Left, "")
	}
}

// errEnded is a console that somebody ended, which says nothing of its device.
var errEnded = errors.New("somebody ended the console")

// reason is why a console ended, as an error of the class that says how soon to try again.
func (s *Session) reason() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.why == ByPerson || s.why == Moved {
		return errEnded
	}
	class := collect.Unreachable
	switch s.why {
	case Taken:
		class = collect.InUse
	case Refused:
		class = collect.AuthFailed
	}
	return &collect.Error{Class: class, Detail: cmp.Or(s.detail, "the console ended: "+s.why), Err: errors.New(s.why)}
}
