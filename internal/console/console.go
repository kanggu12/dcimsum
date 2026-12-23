// Package console holds the consoles that people have open on devices. A console lives here and not
// in the page that shows it: it goes on while the page is loaded again, several people can look at
// the same one, and the one who types can be relieved by another.
package console

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
)

const (
	// kept is how much of what a console printed is there for somebody who joins or comes back:
	// some thousand lines.
	kept = 512 << 10
	// maxEach and maxAll are how many consoles one person and everybody can have open.
	maxEach = 16
	maxAll  = 128
	// lookEvery is how often consoles are looked at for having been left or forgotten.
	lookEvery = 15 * time.Second
	// stuckAfter is how long the one who types may take to read what is there before the console goes on
	// without waiting: their line is gone, and nobody has noticed yet.
	stuckAfter = 20 * time.Second
	// waitMost is how long a console waits for a device that stopped answering, as a BMC that starts
	// anew does for some minutes. resumeEvery is the pause between two tries, and resumeTime how
	// long one may take.
	waitMost    = 5 * time.Minute
	resumeEvery = 3 * time.Second
	resumeTime  = 25 * time.Second
	// unseen is how much of what was printed is held of a console that is kept (record.go) while nobody looks:
	// there may be thousands of them, and what they printed is stored.
	unseen = 64 << 10
	// markEvery is how close to each other the times are that are noted of what is printed.
	markEvery = 5 * time.Second
	// steadyAfter is how long one that came back has to stay for that to count: a BMC that takes the
	// sign-in and closes the line at once, each time, has not come back.
	steadyAfter = 2 * time.Minute
	// refusedMost is how often a sign-in may be refused while a console waits, refusedEvery apart: a
	// BMC that has just started may not know its accounts yet, and one that locks them counts.
	refusedMost  = 2
	refusedEvery = 30 * time.Second
)

// Why a console ended.
const (
	// ByDevice: the shell was left, or the device closed the connection.
	ByDevice = "device"
	// ByPerson: somebody ended it.
	ByPerson = "person"
	// Left: nobody had looked at it for a while.
	Left = "left"
	// Idle: nothing was typed or printed for a while.
	Idle = "idle"
	// Off: the settings let nobody have one any more.
	Off = "off"
	// Stopping: the server is.
	Stopping = "stopping"
	// SignedOut: the sign-in of the one who looks has ended; the console itself may go on.
	SignedOut = "signed_out"
	// Lost: the connection to the device broke.
	Lost = "lost"
	// Taken: another program took the serial port, which a BMC gives to one.
	Taken = "taken"
	// Refused: the BMC no longer took the account when the port was to be opened again.
	Refused = "refused"
	// Moved: the device has its BMC at another address now, and this was the port of what is at the old one.
	Moved = "moved"
)

var (
	// ErrTooMany is for a person with too many consoles, ErrFull for everybody together.
	ErrTooMany = errors.New("too many consoles of one person")
	ErrFull    = errors.New("too many consoles")
	// ErrGone is for a console that has ended, or never was.
	ErrGone = errors.New("no such console")
)

// Person is somebody at a console.
type Person struct {
	ID   int64
	Name string
}

// Info says what a console is and who is at it.
type Info struct {
	ID         string       `json:"id"`
	DeviceID   int64        `json:"device_id"`
	Device     string       `json:"device" doc:"The device's name when the console was opened."`
	Kind       string       `json:"kind" enum:"ssh,serial,bmc" doc:"ssh is a shell on the device, serial its serial port through the BMC, bmc the BMC's own command line."`
	Way        string       `json:"way,omitempty" enum:"ipmi,ssh" doc:"How a serial port was reached: ipmi is Serial over LAN, ssh an order on the BMC's command line."`
	Account    string       `json:"account" doc:"The account it is signed in with."`
	Shared     bool         `json:"shared" doc:"Others may look at it and type. One that was opened with an account of a person's own is that person's alone."`
	OpenedByID int64        `json:"opened_by_id"`
	OpenedBy   string       `json:"opened_by"`
	OpenedAt   model.Millis `json:"opened_at"`
	ActiveAt   model.Millis `json:"active_at" doc:"When something was last typed or printed."`
	Watching   int          `json:"watching" doc:"How many pages and terminals show it now."`
	Typing     string       `json:"typing" doc:"Who has the keyboard; empty when nobody does."`
	Waiting    bool         `json:"waiting" doc:"The device has stopped answering, and the console waits for it: what is typed now goes nowhere."`
	// Recorded holds the console open while nobody looks, and nothing is typed (record.go).
	Recorded bool `json:"recorded" doc:"What it prints is kept in the serial log of the device, and it stays open while nobody looks."`
	Cols     int  `json:"cols"`
	Rows     int  `json:"rows"`
}

// Limits are how long a console stays without anybody looking, and without anything happening.
// Zero for the second is for ever. Off ends every one.
type Limits struct {
	Left, Idle time.Duration
	Off        bool
}

// Manager holds the open consoles.
type Manager struct {
	log *slog.Logger
	// run names this manager, and with it the run of the server whose consoles it holds.
	run string
	// limits are read again at every look, so that a changed setting counts for open ones too.
	limits func() Limits
	// changed is called when a console opens, ends or changes hands.
	changed func()
	// ended is called once for each console, after it has ended.
	ended func(Info, string)
	now   func() time.Time
	// stuck, waits, every, refused and steady are stuckAfter, waitMost, resumeEvery, refusedEvery and
	// steadyAfter; tests shorten them.
	stuck, waits, every, refused, steady time.Duration

	mu       sync.Mutex
	sessions map[string]*Session
	// opening counts those that are being opened, so that many asked for at once do not pass the
	// limits together.
	opening map[int64]int
	// dialing are the serial ports that are being opened, by device: another program is said to have the port to
	// whoever asks the BMC for it meanwhile.
	dialing map[int64]*dialing
	stopped bool
	stop    chan struct{}
	// soon has the consoles looked at now and not at the next round.
	soon  chan struct{}
	first sync.Once
	wg    sync.WaitGroup
}

// New makes a manager. Close ends what it holds.
func New(log *slog.Logger, limits func() Limits, changed func(), ended func(Info, string)) *Manager {
	return &Manager{log: log, run: newID(), limits: limits, changed: changed, ended: ended, now: time.Now, stuck: stuckAfter, waits: waitMost, every: resumeEvery, refused: refusedEvery, steady: steadyAfter,
		sessions: map[string]*Session{}, opening: map[int64]int{}, dialing: map[int64]*dialing{}, stop: make(chan struct{}), soon: make(chan struct{}, 1)}
}

// newID is a name that nobody guesses.
func newID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Run names the run of the server that holds the consoles: with another one, those from before are
// gone with it.
func (m *Manager) Run() string { return m.run }

// Recheck holds the open consoles against the limits at once, after one of them was changed.
func (m *Manager) Recheck() {
	select {
	case m.soon <- struct{}{}:
	default:
	}
}

// rounds looks at the consoles now and then, from the first one on.
func (m *Manager) rounds() {
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	for {
		select {
		case <-m.stop:
			return
		case <-tick.C:
			m.look()
		case <-m.soon:
			m.look()
		}
	}
}

// Open is a console to open.
type Open struct {
	Info
	// To says for a serial port where it is: another To is the port of another machine.
	To   string
	By   Person
	Dial func(ctx context.Context) (t collect.Terminal, account string, err error)
}

// Open opens a console. The one there is of a serial port is given instead of a second one, as the
// port is one: found says so.
func (m *Manager) Open(ctx context.Context, o Open) (s *Session, found bool, err error) {
	m.mu.Lock()
	if m.stopped {
		m.mu.Unlock()
		return nil, false, ErrGone
	}
	if s := m.serial(o); s != nil && o.To != s.to {
		// Whoever still looks at the old one is told, and does not type into a machine that this is not.
		m.mu.Unlock()
		s.End(Moved, "")
		return m.Open(ctx, o)
	} else if s != nil {
		m.mu.Unlock()
		// One whose BMC was started anew meanwhile is not found out before the next look at it.
		s.check()
		return s, true, nil
	}
	port := o.Kind == collect.ConsoleSerial && o.Shared
	if d := m.dialing[o.DeviceID]; port && d != nil {
		m.mu.Unlock()
		select {
		case <-d.done:
		case <-ctx.Done():
			return nil, false, ctx.Err()
		}
		if c := collect.ClassOf(d.err); d.err != nil && d.to == o.To && (c == collect.Unreachable || c == collect.Timeout) {
			// It does not answer the second in a row either.
			return nil, false, d.err
		}
		return m.Open(ctx, o)
	}
	mine, all := m.opening[o.By.ID], 0
	for _, n := range m.opening {
		all += n
	}
	for _, s := range m.sessions {
		// Those that are open to keep what they print take nobody's place.
		if s.held() {
			continue
		}
		all++
		if s.info.OpenedByID == o.By.ID {
			mine++
		}
	}
	if !o.Recorded && (mine >= maxEach || all >= maxAll) {
		m.mu.Unlock()
		if mine >= maxEach {
			return nil, false, ErrTooMany
		}
		return nil, false, ErrFull
	}
	if !o.Recorded {
		m.opening[o.By.ID]++
	}
	d := &dialing{to: o.To, done: make(chan struct{})}
	if port {
		m.dialing[o.DeviceID] = d
	}
	m.mu.Unlock()
	t, account, err := o.Dial(ctx)
	m.mu.Lock()
	if port {
		// Told once this is over: by then the console is there to be joined, or there is none.
		d.err = err
		delete(m.dialing, o.DeviceID)
		defer close(d.done)
	}
	if !o.Recorded {
		if m.opening[o.By.ID]--; m.opening[o.By.ID] == 0 {
			delete(m.opening, o.By.ID)
		}
	}
	if err != nil {
		m.mu.Unlock()
		return nil, false, err
	}
	if m.stopped {
		m.mu.Unlock()
		t.Close()
		return nil, false, ErrGone
	}
	now := model.Millis(m.now().UnixMilli())
	s = &Session{m: m, info: o.Info, to: o.To, term: t, views: map[*View]struct{}{}, met: map[int64]bool{o.By.ID: true}, left: m.now(), room: make(chan struct{}, 1), over: make(chan struct{}), soon: make(chan struct{}, 1)}
	s.info.ID, s.info.Account, s.info.Recorded = newID(), account, false
	s.info.OpenedByID, s.info.OpenedBy, s.info.OpenedAt, s.info.ActiveAt = o.By.ID, o.By.Name, now, now
	m.sessions[s.info.ID] = s
	// Under the lock, as Close waits for them once it has said that there are no more.
	m.wg.Go(s.pump)
	m.first.Do(func() { m.wg.Go(m.rounds) })
	m.mu.Unlock()
	m.changed()
	return s, false, nil
}

// dialing is a serial port that is being opened. err is set before done is closed.
type dialing struct {
	to   string
	done chan struct{}
	err  error
}

// serial is the open console of a serial port that somebody asks for, if there is one they may have.
// Called with mu held.
func (m *Manager) serial(o Open) *Session {
	if o.Kind != collect.ConsoleSerial {
		return nil
	}
	for _, s := range m.sessions {
		if s.info.DeviceID == o.DeviceID && s.info.Kind == o.Kind && s.info.Shared && o.Shared {
			return s
		}
	}
	return nil
}

// Get is an open console.
func (m *Manager) Get(id string) (*Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.sessions[id]; s != nil {
		return s, nil
	}
	return nil, ErrGone
}

// List is every open console, the oldest first; only those of a device when one is given.
func (m *Manager) List(device int64) []Info {
	m.mu.Lock()
	all := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		if device == 0 || s.info.DeviceID == device {
			all = append(all, s)
		}
	}
	m.mu.Unlock()
	out := make([]Info, 0, len(all))
	for _, s := range all {
		out = append(out, s.Info())
	}
	slices.SortFunc(out, func(a, b Info) int {
		return cmp.Or(cmp.Compare(a.OpenedAt, b.OpenedAt), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// Count is how many are open.
func (m *Manager) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sessions)
}

// look ends the consoles that nobody has looked at for a while, and those on which nothing happens.
func (m *Manager) look() {
	l, now := m.limits(), m.now()
	m.mu.Lock()
	all := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		all = append(all, s)
	}
	m.mu.Unlock()
	// Beside one another: a BMC may take seconds to answer that the port is free.
	var closing sync.WaitGroup
	for _, s := range all {
		s.mu.Lock()
		left := s.ear == nil && len(s.views) == 0 && now.Sub(s.left) >= l.Left
		idle := s.ear == nil && l.Idle > 0 && now.Sub(s.info.ActiveAt.Time()) >= l.Idle
		// A console that is kept goes on for weeks: who comes back after as long as another would have stood
		// open comes anew, and is noted as that.
		for id, since := range s.gone {
			if now.Sub(since) >= l.Left {
				delete(s.gone, id)
				delete(s.met, id)
			}
		}
		s.mu.Unlock()
		switch {
		case l.Off:
			closing.Go(func() { s.End(Off, "") })
		case left:
			closing.Go(func() { s.End(Left, "") })
		case idle:
			closing.Go(func() { s.End(Idle, "") })
		}
	}
	closing.Wait()
}

// Close ends every console and waits for them.
func (m *Manager) Close() {
	m.mu.Lock()
	if m.stopped {
		m.mu.Unlock()
		return
	}
	m.stopped = true
	close(m.stop)
	all := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		all = append(all, s)
	}
	m.mu.Unlock()
	// All at once: a BMC may take seconds to answer that the port is free.
	var closing sync.WaitGroup
	for _, s := range all {
		closing.Go(func() { s.End(Stopping, "") })
	}
	closing.Wait()
	m.wg.Wait()
}

// Session is one open console.
type Session struct {
	m *Manager
	// typing keeps what two people type at the moment the keyboard changes hands apart.
	typing sync.Mutex
	// room has a value put in it when the one who types has read on.
	room chan struct{}
	// began is when the device stopped answering the last time, and back when it answered again; only
	// pump, which waits for it, has to do with them.
	began, back time.Time
	// over is closed when the console ends, and soon has a value put in it when a console that waits
	// for its device is to try now.
	over, soon chan struct{}

	// to is where the port is, as it was asked for.
	to string

	mu   sync.Mutex
	info Info
	// term is the open terminal. A console that waited for its device goes on with another one.
	term collect.Terminal
	// said is the end of what was printed, and from the place of its first byte since the start.
	said []byte
	from int64
	// marks are the places at which the time was noted, every few seconds in which something was printed.
	marks []mark
	// views are the pages and terminals that show it; hand is the one that types.
	views map[*View]struct{}
	hand  *View
	// ear keeps what is printed, for a port that is set to it, and heard is up to where one has.
	ear   *ear
	heard int64
	// left is since when nobody looks.
	left time.Time
	// met are the people who have looked at it, gone since when those of them are who left one that is kept,
	// and seen says that somebody has looked.
	met  map[int64]bool
	gone map[int64]time.Time
	seen bool
	// why is set when it has ended, with words for a person when there are any.
	why, detail string
}

// mark says when what stands from a place on was printed.
type mark struct {
	pos int64
	at  model.Millis
}

// held is whether the console is open to keep what it prints, and nobody looks. Called with the manager's mu
// held, which is taken before a session's.
func (s *Session) held() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.views) == 0 && (s.ear != nil || s.info.OpenedByID == 0)
}

// Info is what the console is now.
func (s *Session) Info() Info {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.infoLocked()
}

func (s *Session) infoLocked() Info {
	i := s.info
	i.Watching = len(s.views)
	if s.hand != nil {
		i.Typing = s.hand.who.Name
	}
	return i
}

// end is the place after the last byte printed.
func (s *Session) end() int64 { return s.from + int64(len(s.said)) }

// pump takes what the device prints, until it ends.
func (s *Session) pump() {
	buf := make([]byte, 32<<10)
	term := s.terminal()
	for {
		n, err := term.Read(buf)
		if n > 0 {
			s.print(buf[:n])
		}
		if err == nil {
			s.wait()
			continue
		}
		if collect.ClassOf(err) == collect.Unreachable {
			// What is behind a serial port goes on without the BMC, and so does the console.
			if r, ok := term.(collect.Resumer); ok {
				if term, err = s.resume(r, err); err == nil {
					continue
				}
			}
		}
		switch {
		case errors.Is(err, io.EOF):
			s.End(ByDevice, "")
		case errors.Is(err, io.ErrClosedPipe):
			// End closed it and has said why.
			s.End(ByPerson, "")
		case collect.ClassOf(err) == collect.InUse:
			// By whom, when the BMC says it.
			var why *collect.Error
			errors.As(err, &why)
			s.End(Taken, why.By)
		case collect.ClassOf(err) == collect.AuthFailed:
			s.End(Refused, err.Error())
		default:
			s.End(Lost, err.Error())
		}
		return
	}
}

// terminal is the open terminal.
func (s *Session) terminal() collect.Terminal {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term
}

// check has the terminal find out now whether its device is still there, and a console that waits
// for its device try now.
func (s *Session) check() {
	if c, ok := s.terminal().(collect.Checker); ok {
		c.Check()
	}
	select {
	case s.soon <- struct{}{}:
	default:
	}
}

// waiting says whether the console waits for its device, and tells those who look.
func (s *Session) waiting(on bool) {
	s.mu.Lock()
	s.info.Waiting = on
	s.wake()
	s.mu.Unlock()
	s.m.changed()
}

// resume waits for a device that stopped answering, for which it gives lost, and opens the terminal
// again. What was printed before stays, with a line after it that says how long nothing was heard.
// It gives up after some minutes, when the BMC refuses the account, and when somebody else has the
// port by then.
func (s *Session) resume(r collect.Resumer, lost error) (collect.Terminal, error) {
	// Something asked for before is not about this.
	select {
	case <-s.soon:
	default:
	}
	since := time.Now()
	// One that was back for a moment only goes on with the same wait, and not without a pause.
	again := !s.back.IsZero() && since.Sub(s.back) < s.m.steady
	if again {
		since = s.began
	}
	s.began = since
	s.waiting(true)
	defer s.waiting(false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-s.over:
			cancel()
		case <-ctx.Done():
		}
	}()
	refused := 0
	rest := func(pause time.Duration) {
		select {
		case <-time.After(pause):
		case <-s.soon:
			// Somebody asked for the console; but a BMC that refused the account is not asked sooner.
			if refused > 0 {
				select {
				case <-time.After(pause):
				case <-ctx.Done():
				}
			}
		case <-ctx.Done():
		}
	}
	if again {
		if time.Since(since) > s.m.waits {
			return nil, lost
		}
		rest(s.m.every)
	}
	for {
		tctx, done := context.WithTimeout(ctx, resumeTime)
		term, err := r.Resume(tctx)
		done()
		pause := s.m.every
		if err == nil {
			s.mu.Lock()
			if s.why != "" {
				// Ended while the last try went on.
				s.mu.Unlock()
				term.Close()
				return nil, io.ErrClosedPipe
			}
			old := s.term
			s.term, s.back = term, time.Now()
			s.mu.Unlock()
			old.Close()
			gone := time.Since(since).Round(time.Second)
			s.print(fmt.Appendf(nil, "\r\n\x1b[0m[connection lost, open again after %s]\r\n", gone))
			s.m.log.Info("a console is open again", "device", s.Info().Device, "after", gone, "error", lost)
			return term, nil
		}
		s.m.log.Debug("a console waits for its device", "device", s.Info().Device, "error", err)
		switch collect.ClassOf(err) {
		case collect.InUse, collect.HostKeyChanged:
			return nil, err
		case collect.AuthFailed, collect.Permission:
			if refused++; refused == refusedMost {
				return nil, err
			}
			pause = s.m.refused
		}
		if ctx.Err() != nil {
			return nil, io.ErrClosedPipe
		}
		if time.Since(since) > s.m.waits {
			return nil, lost
		}
		rest(pause)
	}
}

// print keeps what was printed and wakes those who look.
func (s *Session) print(b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := model.Millis(s.m.now().UnixMilli())
	if n := len(s.marks); n == 0 || now-s.marks[n-1].at >= model.Millis(markEvery.Milliseconds()) {
		s.marks = append(s.marks, mark{s.end(), now})
	}
	s.said = append(s.said, b...)
	most := kept
	if s.ear != nil && len(s.views) == 0 {
		most = unseen
	}
	// Moved down only now and then, and not for every line.
	if len(s.said) > 2*most {
		over := len(s.said) - most
		if most < kept {
			// What is not stored yet stays, as while the database is away, up to as much as of any console.
			if over = min(over, int(s.heard-s.from)); len(s.said) > 2*kept {
				over = max(over, len(s.said)-kept)
			}
		}
		if over > 0 {
			s.said = append(make([]byte, 0, len(s.said)-over+len(b)), s.said[over:]...)
			s.from += int64(over)
			first := 0
			for first+1 < len(s.marks) && s.marks[first+1].pos <= s.from {
				first++
			}
			s.marks = slices.Clone(s.marks[first:])
		}
	}
	s.info.ActiveAt = now
	s.wake()
}

// wait holds the device back while the one who types has not read what is there: an order that
// prints without end would otherwise be minutes ahead of the page when it is stopped. Those who only
// look are not waited for; they miss a part.
func (s *Session) wait() {
	var since time.Time
	for {
		s.mu.Lock()
		behind := s.why == "" && s.hand != nil && s.end()-s.hand.at > kept/2
		hand := s.hand
		s.mu.Unlock()
		if !behind {
			return
		}
		if since.IsZero() {
			since = time.Now()
		}
		select {
		case <-s.room:
			since = time.Time{}
		case <-time.After(s.m.stuck / 20):
			if time.Since(since) > s.m.stuck {
				// Only the keyboard: the page may be one that its browser does not draw for a while,
				// and it misses a part then, like those who only look.
				hand.drop()
				return
			}
		}
	}
}

// wake tells all who look that there is something new. Called with mu held.
func (s *Session) wake() {
	for v := range s.views {
		select {
		case v.news <- struct{}{}:
		default:
		}
	}
	if s.ear != nil {
		select {
		case s.ear.news <- struct{}{}:
		default:
		}
	}
}

// Said is the end of what the console printed.
func (s *Session) Said() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tail()
}

// tail is the last of what was printed, from the beginning of a line when something is missing
// before it: half a colour code shows as rubbish.
func (s *Session) tail() []byte {
	b := s.said
	if len(b) > kept {
		b = b[len(b)-kept:]
	}
	if s.from > 0 || len(b) < len(s.said) {
		for i, c := range b[:min(len(b), 4096)] {
			if c == '\n' {
				b = b[i+1:]
				break
			}
		}
	}
	return slices.Clone(b)
}

// End ends the console: why, with words for a person. The first to say why is the one believed.
func (s *Session) End(why, detail string) {
	s.mu.Lock()
	if s.why != "" {
		s.mu.Unlock()
		return
	}
	s.why, s.detail = why, detail
	info := s.infoLocked()
	s.wake()
	s.mu.Unlock()
	s.m.mu.Lock()
	delete(s.m.sessions, info.ID)
	s.m.mu.Unlock()
	close(s.over)
	if err := s.terminal().Close(); err != nil {
		s.m.log.Debug("closing a console", "device", info.Device, "kind", info.Kind, "error", err)
	}
	s.m.ended(info, why)
	s.m.changed()
}

// View is one page or terminal that shows a console.
type View struct {
	s   *Session
	who Person
	// at is the place it has read to, and first the replay it begins with.
	at    int64
	first []byte
	news  chan struct{}
	// told is the state it was last told, to tell it again only when it has changed.
	told State
	out  bool
	// ended is why this view alone has ended.
	ended string
	// fresh says that this person looks for the first time, and did not open the console.
	fresh bool
	// live is set once it was told that what comes now is being printed, and no longer a replay.
	live bool
	// fell is called when the keyboard is taken from the view because it is too far behind.
	fell func()
}

// OnFall has f called when the keyboard is taken from the view because it is too far behind. What its
// person typed before and is still on its way would take the keyboard again.
func (v *View) OnFall(f func()) {
	v.s.mu.Lock()
	v.fell = f
	v.s.mu.Unlock()
}

// First tells whether somebody who did not open the console looks at it for the first time.
func (v *View) First() bool { return v.fresh }

// State is who does what at a console, as one of those who look is told it.
type State struct {
	Typing   string `json:"typing"`
	Mine     bool   `json:"mine"`
	Watching int    `json:"watching"`
	// Waiting says that the device stopped answering, and that the console waits for it.
	Waiting bool `json:"waiting"`
	Cols    int  `json:"cols"`
	Rows    int  `json:"rows"`
}

// Look adds a view of the console for a person. They get the keyboard when nobody has it, or when
// they have it themselves on a page that this one takes the place of.
func (s *Session) Look(who Person) (*View, error) {
	s.mu.Lock()
	if s.why != "" {
		s.mu.Unlock()
		return nil, ErrGone
	}
	v := &View{s: s, who: who, at: s.end(), first: s.tail(), news: make(chan struct{}, 1), told: State{Watching: -1}, fresh: !s.met[who.ID]}
	// What nobody has seen yet is no replay: what the programs asked the terminal has no answer. But for one
	// that was opened to keep what it prints: who asked days ago waits for no answer any more, and it would be
	// typed into whatever is there now.
	if !s.seen {
		if s.seen = true; s.info.OpenedByID != 0 {
			v.at, v.first = s.end()-int64(len(v.first)), nil
		}
	}
	s.views[v], s.met[who.ID] = struct{}{}, true
	delete(s.gone, who.ID)
	if s.hand == nil || s.hand.who.ID == who.ID {
		s.hand = v
	}
	s.wake()
	s.mu.Unlock()
	s.m.changed()
	return v, nil
}

// News is what a view is told next. One of State, Live, Said and Why is set.
type News struct {
	State *State
	// Live says that the replay is over, also when there was none. What the console printed before was
	// answered by the terminals that showed it then, and is not to be answered again.
	Live bool
	Said []byte
	// Missed says that something printed before Said was not shown: the view read too slowly.
	Missed      bool
	Why, Detail string
}

// Next waits for something new and gives it: the state before what was printed, and the end last.
func (v *View) Next(ctx context.Context) (News, error) {
	for {
		if n, ok := v.take(); ok {
			return n, nil
		}
		select {
		case <-v.news:
		case <-ctx.Done():
			return News{}, ctx.Err()
		}
	}
}

// take is what there is to tell now.
func (v *View) take() (News, bool) {
	s := v.s
	s.mu.Lock()
	defer s.mu.Unlock()
	// Before anything that still waits to be read: who may no longer look reads nothing more.
	if v.ended != "" {
		return News{Why: v.ended}, true
	}
	if st := v.state(); st != v.told {
		v.told = st
		return News{State: &st}, true
	}
	if len(v.first) > 0 {
		n := News{Said: v.first}
		v.first = nil
		return n, true
	}
	if !v.live {
		v.live = true
		return News{Live: true}, true
	}
	if v.at < s.end() {
		n := News{}
		if v.at < s.from {
			v.at, n.Missed = s.from, true
		}
		// In pieces, so that what a view is behind goes out between other things.
		b := s.said[v.at-s.from:]
		b = b[:min(len(b), 64<<10)]
		n.Said = slices.Clone(b)
		v.at += int64(len(b))
		if v == s.hand {
			select {
			case s.room <- struct{}{}:
			default:
			}
		}
		return n, true
	}
	switch {
	case s.why != "":
		return News{Why: s.why, Detail: s.detail}, true
	case v.out:
		return News{Why: Left}, true
	}
	return News{}, false
}

func (v *View) state() State {
	s := v.s
	st := State{Mine: s.hand == v, Watching: len(s.views), Waiting: s.info.Waiting, Cols: s.info.Cols, Rows: s.info.Rows}
	if s.hand != nil {
		st.Typing = s.hand.who.Name
	}
	return st
}

// Type types into the console. Only the one who has the keyboard can; when nobody has, typing takes
// it. It says whether what was typed went in: while the console waits for its device nothing does,
// as nobody expects an order to be carried out minutes after it was typed.
func (v *View) Type(b []byte) (bool, error) {
	s := v.s
	s.typing.Lock()
	defer s.typing.Unlock()
	s.mu.Lock()
	if s.why != "" || v.out {
		s.mu.Unlock()
		return false, ErrGone
	}
	if s.hand == nil {
		s.hand = v
		s.wake()
	}
	in, term := s.hand == v && !s.info.Waiting, s.term
	if in {
		s.info.ActiveAt = model.Millis(s.m.now().UnixMilli())
	}
	s.mu.Unlock()
	if !in {
		return false, nil
	}
	_, err := term.Write(b)
	return err == nil, err
}

// Take takes the keyboard. It says from whom, when somebody had it.
func (v *View) Take() (from string) {
	s := v.s
	s.mu.Lock()
	if v.out || s.hand == v || s.why != "" {
		s.mu.Unlock()
		return ""
	}
	if s.hand != nil {
		from = s.hand.who.Name
	}
	s.hand = v
	s.wake()
	s.mu.Unlock()
	s.m.changed()
	return from
}

// Resize makes the console as large as the window of the one who types. The others see it in that
// size.
func (v *View) Resize(cols, rows int) error {
	s := v.s
	s.mu.Lock()
	if s.why != "" || s.hand != v || s.info.Cols == cols && s.info.Rows == rows {
		s.mu.Unlock()
		return nil
	}
	s.info.Cols, s.info.Rows = cols, rows
	term := s.term
	s.wake()
	s.mu.Unlock()
	return term.Resize(cols, rows)
}

// Break sends a serial break, for the one who types.
func (v *View) Break(ctx context.Context) error {
	s := v.s
	s.mu.Lock()
	mine, waits, term := s.why == "" && s.hand == v, s.info.Waiting, s.term
	s.mu.Unlock()
	switch {
	case !mine:
		return nil
	case waits:
		return collect.Errorf(collect.Unreachable, "the device does not answer")
	}
	return term.Break(ctx)
}

// drop takes the keyboard from the view, which goes on looking.
func (v *View) drop() {
	s := v.s
	s.mu.Lock()
	if s.hand != v {
		s.mu.Unlock()
		return
	}
	s.hand = nil
	fell := v.fell
	s.wake()
	s.mu.Unlock()
	if fell != nil {
		fell()
	}
	s.m.changed()
}

// Ended tells whether this view was dismissed.
func (v *View) Ended() bool {
	v.s.mu.Lock()
	defer v.s.mu.Unlock()
	return v.ended != ""
}

// Dismiss ends this view and not the console.
func (v *View) Dismiss(why string) {
	v.s.mu.Lock()
	v.ended = why
	v.s.mu.Unlock()
	v.Leave()
}

// Leave takes the view away. The console stays for a while, for the one who comes back.
func (v *View) Leave() {
	s := v.s
	s.mu.Lock()
	if v.out {
		s.mu.Unlock()
		return
	}
	v.out = true
	delete(s.views, v)
	if s.hand == v {
		s.hand = nil
		// The device may be waiting for this one to read on.
		select {
		case s.room <- struct{}{}:
		default:
		}
	}
	if len(s.views) == 0 {
		s.left = s.m.now()
	}
	if s.ear != nil && !slices.ContainsFunc(slices.Collect(maps.Keys(s.views)), func(o *View) bool { return o.who.ID == v.who.ID }) {
		if s.gone == nil {
			s.gone = map[int64]time.Time{}
		}
		s.gone[v.who.ID] = s.m.now()
	}
	s.wake()
	// Woken once more itself, as it is no longer among the others.
	select {
	case v.news <- struct{}{}:
	default:
	}
	s.mu.Unlock()
	s.m.changed()
}
