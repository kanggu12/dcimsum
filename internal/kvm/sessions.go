package kvm

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

const (
	// maxEach and maxAll are how many graphical consoles one person and everybody can have open: each
	// is a stream of pictures, and BMCs take few viewers.
	maxEach = 4
	maxAll  = 32
	// lookEvery is how often the consoles are looked at for having been left idle or never taken.
	lookEvery = 15 * time.Second
	// takeWithin is how long an opened console waits for the page that asked for it.
	takeWithin = time.Minute
)

// Why a graphical console ended; the words are those of the text consoles.
const (
	ByDevice  = "device"
	ByPerson  = "person"
	Left      = "left"
	Idle      = "idle"
	Off       = "off"
	Stopping  = "stopping"
	SignedOut = "signed_out"
	Lost      = "lost"
)

var (
	// ErrTooMany is for a person with too many open, ErrFull for everybody together.
	ErrTooMany = errors.New("too many graphical consoles of one person")
	ErrFull    = errors.New("too many graphical consoles")
	// ErrGone is for one that has ended or never was, ErrTaken for one a page shows already.
	ErrGone  = errors.New("no such graphical console")
	ErrTaken = errors.New("the graphical console is shown already")
)

// Screen says what a graphical console is.
type Screen struct {
	ID         string       `json:"id"`
	DeviceID   int64        `json:"device_id"`
	Device     string       `json:"device" doc:"The device's name when it was opened."`
	Way        string       `json:"way" enum:"vnc,websocket" doc:"vnc is plain VNC on a TCP port of the BMC, websocket OpenBMC's KVM at /kvm/0."`
	Port       int          `json:"port"`
	Account    string       `json:"account" doc:"The BMC account it signed in with; empty for a password of the person's own."`
	OpenedByID int64        `json:"opened_by_id"`
	OpenedBy   string       `json:"opened_by"`
	OpenedAt   model.Millis `json:"opened_at"`
	Shown      bool         `json:"shown" doc:"A page shows it. It is shown on one page only, that of the person who opened it."`
}

// Limits are the settings that end consoles.
type Limits struct {
	// Idle ends one that nothing was typed into and no pointer moved on for so long; 0 never.
	Idle time.Duration
	// Off ends them all.
	Off bool
}

// Person is who opens one.
type Person struct {
	ID   int64
	Name string
}

// Session is one graphical console: a signed-in connection to a BMC's KVM, which one page shows.
type Session struct {
	m    *Manager
	info Screen
	bmc  io.ReadWriteCloser
	// opened is when it was, for one that no page takes.
	opened time.Time

	mu        sync.Mutex
	used      time.Time
	ended     bool
	why, by   string
	endedChan chan struct{}
}

// Manager keeps the open graphical consoles.
type Manager struct {
	log    *slog.Logger
	limits func() Limits
	// changed is told when one opens or ends, ended when one ends, with why and by whom.
	changed func()
	ended   func(Screen, string, string)

	mu     sync.Mutex
	all    map[string]*Session
	closed bool
	stop   chan struct{}
	now    func() time.Time
}

// New makes the manager and starts looking at its consoles.
func New(log *slog.Logger, limits func() Limits, changed func(), ended func(i Screen, why, by string)) *Manager {
	m := &Manager{log: log, limits: limits, changed: changed, ended: ended, all: map[string]*Session{}, stop: make(chan struct{}), now: time.Now}
	go m.watch()
	return m
}

// Open opens a graphical console with dial, once the limits allow one more for the person.
func (m *Manager) Open(ctx context.Context, info Screen, by Person, dial func(context.Context) (io.ReadWriteCloser, error)) (*Session, error) {
	if m.limits().Off {
		return nil, ErrGone
	}
	m.mu.Lock()
	if err := m.room(by.ID); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	// The place is held while the BMC is dialed, so that many at once cannot pass the limit.
	id := newID()
	m.all[id] = nil
	m.mu.Unlock()
	conn, err := dial(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil || m.closed {
		delete(m.all, id)
		if err == nil {
			conn.Close()
			err = ErrGone
		}
		return nil, err
	}
	info.ID, info.OpenedByID, info.OpenedBy = id, by.ID, by.Name
	now := m.now()
	info.OpenedAt = model.Millis(now.UnixMilli())
	s := &Session{m: m, info: info, bmc: conn, opened: now, used: now, endedChan: make(chan struct{})}
	m.all[id] = s
	go m.changed()
	return s, nil
}

// room says whether a person may open one more. The lock is held.
func (m *Manager) room(person int64) error {
	if m.closed {
		return ErrGone
	}
	if len(m.all) >= maxAll {
		return ErrFull
	}
	n := 0
	for _, s := range m.all {
		if s == nil || s.info.OpenedByID == person {
			// One still being dialed counts for whoever dials it, which may be this person.
			n++
		}
	}
	if n >= maxEach {
		return ErrTooMany
	}
	return nil
}

// Get gives an open one.
func (m *Manager) Get(id string) (*Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.all[id]; s != nil {
		return s, nil
	}
	return nil, ErrGone
}

// List gives the open ones, of one device or of all for 0, the oldest first.
func (m *Manager) List(device int64) []Screen {
	m.mu.Lock()
	var out []Screen
	for _, s := range m.all {
		if s != nil && (device == 0 || s.info.DeviceID == device) {
			out = append(out, s.Info())
		}
	}
	m.mu.Unlock()
	slices.SortFunc(out, func(a, b Screen) int { return int(a.OpenedAt - b.OpenedAt) })
	return out
}

// Close ends every one, for the server's stop.
func (m *Manager) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	close(m.stop)
	var all []*Session
	for _, s := range m.all {
		if s != nil {
			all = append(all, s)
		}
	}
	m.mu.Unlock()
	for _, s := range all {
		s.End(Stopping, "")
	}
}

// watch ends the ones left idle or never shown, and all of them when the settings say so.
func (m *Manager) watch() {
	t := time.NewTicker(lookEvery)
	defer t.Stop()
	for {
		select {
		case <-m.stop:
			return
		case <-t.C:
			m.look()
		}
	}
}

// look is one round of watch. With nothing open there is nothing to end, and the limits are not
// read: the settings they come from may not be there yet while the server starts.
func (m *Manager) look() {
	m.mu.Lock()
	none := len(m.all) == 0
	m.mu.Unlock()
	if none {
		return
	}
	lim := m.limits()
	now := m.now()
	m.mu.Lock()
	var off, idle, left []*Session
	for _, s := range m.all {
		if s == nil {
			continue
		}
		s.mu.Lock()
		shown, used := s.info.Shown, s.used
		s.mu.Unlock()
		switch {
		case lim.Off:
			off = append(off, s)
		case !shown && now.Sub(s.opened) > takeWithin:
			left = append(left, s)
		case lim.Idle > 0 && shown && now.Sub(used) > lim.Idle:
			idle = append(idle, s)
		}
	}
	m.mu.Unlock()
	for _, s := range off {
		s.End(Off, "")
	}
	for _, s := range left {
		s.End(Left, "")
	}
	for _, s := range idle {
		s.End(Idle, "")
	}
}

// Info says what it is.
func (s *Session) Info() Screen {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.info
}

// SetAccount notes the account it signed in with, which is known once the BMC was reached.
func (s *Session) SetAccount(account string) {
	s.mu.Lock()
	s.info.Account = account
	s.mu.Unlock()
}

// Take marks it shown by a page; a second page is refused, as RFB has one viewer to a connection.
func (s *Session) Take() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return ErrGone
	}
	if s.info.Shown {
		return ErrTaken
	}
	s.info.Shown = true
	s.used = s.m.now()
	go s.m.changed()
	return nil
}

// Show passes the console between the browser and the BMC until one of them, or End, ends it. It
// gives why it ended.
func (s *Session) Show(browser io.ReadWriteCloser) string {
	if err := Offer(browser); err != nil {
		s.End(Lost, "")
		return s.Why()
	}
	// End closes the BMC's side, which ends the relay; the browser's side is closed here.
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-s.endedChan:
			browser.Close()
		case <-stop:
		}
	}()
	err, byBMC := Relay(browser, s.bmc, s.used1)
	switch {
	case byBMC:
		s.End(ByDevice, "")
	case err == nil || errors.Is(err, io.EOF):
		// The page closed its end as it does when it is left or closed.
		s.End(ByPerson, s.Info().OpenedBy)
	default:
		s.End(Lost, "")
	}
	return s.Why()
}

// used1 notes that a person did something on it.
func (s *Session) used1() {
	s.mu.Lock()
	s.used = s.m.now()
	s.mu.Unlock()
}

// End ends it, once, saying why and by whom.
func (s *Session) End(why, by string) {
	s.mu.Lock()
	if s.ended {
		s.mu.Unlock()
		return
	}
	s.ended, s.why, s.by = true, why, by
	close(s.endedChan)
	info := s.info
	s.mu.Unlock()
	s.bmc.Close()
	s.m.mu.Lock()
	delete(s.m.all, info.ID)
	s.m.mu.Unlock()
	s.m.ended(info, why, by)
	go s.m.changed()
}

// Why says why it ended, empty while it is open.
func (s *Session) Why() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.why
}

// Ended is closed once it has ended.
func (s *Session) Ended() <-chan struct{} { return s.endedChan }

// newID is a name for a console that cannot be guessed.
func newID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
