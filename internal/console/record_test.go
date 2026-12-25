package console

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
)

// book is a recorder with the ports a test wants kept and what was stored of them.
type book struct {
	*Recorder
	mu    sync.Mutex
	want  []Port
	dials []func() (collect.Terminal, error)
	tried int
	got   map[int64]string
	fails int
}

// A port behind a gateway that is away is open again soon after that is back: what a machine prints as it starts is what
// the log is for, and to ask a gateway that is not there costs nothing.
func TestPauseOfAGateway(t *testing.T) {
	away := collect.Errorf(collect.GatewayOffline, "the gateway Busan is not connected")
	for _, n := range []int{1, 5, 100} {
		if got := pauseAfter(away, n); got > 15*time.Second {
			t.Errorf("after %d tries it rests for %s", n, got)
		}
	}
	if got := pauseAfter(collect.Errorf(collect.Unreachable, "no answer"), 100); got < 5*time.Minute {
		t.Errorf("one that does not answer is asked every %s", got)
	}
}

func newBook(t *testing.T, w *world) *book {
	t.Helper()
	b := &book{got: map[int64]string{}}
	b.Recorder = NewRecorder(w.Manager, slog.New(slog.DiscardHandler), func(context.Context) ([]Port, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.want, nil
	}, func(_ context.Context, p Port) (Open, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		dial := b.dials[min(b.tried, len(b.dials)-1)]
		b.tried++
		return Open{Info: Info{DeviceID: p.Device, Device: p.Name, Kind: collect.ConsoleSerial, Shared: true}, To: p.To, By: Person{Name: "dcimsum"},
			Dial: func(context.Context) (collect.Terminal, string, error) { t, err := dial(); return t, "ops", err }}, nil
	}, func(_ context.Context, id int64, _ model.Millis, said []byte) error {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.fails > 0 {
			b.fails--
			return context.DeadlineExceeded
		}
		b.got[id] += string(said)
		return nil
	}, func(int64) {})
	b.every, b.gather = 5*time.Millisecond, time.Millisecond
	b.pause = func(error, int) time.Duration { return 5 * time.Millisecond }
	ctx, stop := context.WithCancel(context.Background())
	over := make(chan struct{})
	go func() { defer close(over); b.Run(ctx) }()
	t.Cleanup(func() { stop(); <-over })
	return b
}

func (b *book) keep(p ...Port) { b.mu.Lock(); b.want = p; b.mu.Unlock(); b.Look() }
func (b *book) said(id int64) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.got[id]
}

// port is the console that is open to be kept of a device, empty when there is none now.
func (b *book) port(id int64) string {
	for _, i := range b.m.List(id) {
		if i.Recorded {
			return i.ID
		}
	}
	return ""
}

// eventually waits for something that another goroutine does.
func eventually(t *testing.T, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if is() {
			return
		}
	}
	t.Fatalf("not in time: %s", what)
}

// What a port prints is stored while nobody looks, whoever comes joins the same console and has its keyboard,
// and the limits of a console that is left do not end it.
func TestRecordsWhileNobodyLooks(t *testing.T) {
	w := newWorld(t)
	dev := newTerm()
	b := newBook(t, w)
	b.dials = []func() (collect.Terminal, error){func() (collect.Terminal, error) { return dev, nil }}
	b.keep(Port{Device: 7, Name: "n1", Version: "1"})
	eventually(t, "the port is open", func() bool { s, ok := b.State(7); return ok && s.On })
	dev.say.Write([]byte("Kernel panic - not syncing\r\n"))
	eventually(t, "it is stored", func() bool { return strings.Contains(b.said(7), "not syncing") })
	w.mu.Lock()
	w.at = w.at.Add(48 * time.Hour)
	w.mu.Unlock()
	w.look()
	if len(w.ended()) != 0 || len(w.List(7)) != 1 || !w.List(7)[0].Recorded {
		t.Fatalf("after two days with nobody: %v, %+v", w.ended(), w.List(7))
	}
	s, found, err := w.Open(context.Background(), Open{Info: Info{DeviceID: 7, Device: "n1", Kind: collect.ConsoleSerial, Shared: true}, By: ann})
	if err != nil || !found {
		t.Fatalf("a person gets a console of their own: %v, %v", found, err)
	}
	a, err := s.Look(ann)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, a, "syncing"); !strings.Contains(got, "Kernel panic") {
		t.Errorf("who comes later sees %q", got)
	}
	if in, err := a.Type([]byte("reboot\r")); !in || err != nil || dev.typed() != "reboot\r" {
		t.Errorf("typed: %v, %v, %q", in, err, dev.typed())
	}
	if i := s.Info(); i.Watching != 1 || i.Typing != "ann" {
		t.Errorf("the one that listens is counted: %+v", i)
	}
	// No longer to be kept, the console is ann's as any other, and ends once she has left.
	b.keep()
	eventually(t, "it is let go", func() bool { return !s.Info().Recorded })
	if _, ok := b.State(7); ok || len(w.ended()) != 0 {
		t.Errorf("let go, it ended: %v", w.ended())
	}
	dev.say.Write([]byte("later\r\n"))
	read(t, a, "later")
	if strings.Contains(b.said(7), "later") {
		t.Error("it is still stored")
	}
}

// A port that another program takes is tried again, what could not be stored is stored after, and nothing is
// stored twice.
func TestRecordsAgain(t *testing.T) {
	w := newWorld(t)
	first, second := newTerm(), newTerm()
	b := newBook(t, w)
	busy := func() (collect.Terminal, error) { return nil, collect.Errorf(collect.InUse, "in use") }
	b.dials = []func() (collect.Terminal, error){busy, busy, func() (collect.Terminal, error) { return first, nil }, busy, func() (collect.Terminal, error) { return second, nil }}
	b.fails = 1
	b.keep(Port{Device: 7, Name: "n1", Version: "1"})
	eventually(t, "it is open", func() bool { s, _ := b.State(7); return s.On })
	first.say.Write([]byte("one "))
	first.say.Write([]byte("two "))
	eventually(t, "both are stored", func() bool { return b.said(7) == "one two " })
	first.say.CloseWithError(collect.Errorf(collect.InUse, "taken"))
	eventually(t, "it is open again", func() bool { return b.port(7) != "" && b.said(7) == "one two " })
	second.say.Write([]byte("three"))
	eventually(t, "it goes on", func() bool { return b.said(7) == "one two three" })
}

// A console that somebody ends is opened again, and is not said to be a fault of the device.
func TestRecordsAfterSomebodyEndsIt(t *testing.T) {
	w := newWorld(t)
	b := newBook(t, w)
	b.dials = []func() (collect.Terminal, error){func() (collect.Terminal, error) { return newTerm(), nil }}
	b.mu.Lock()
	b.pause = func(error, int) time.Duration { return time.Hour }
	b.mu.Unlock()
	b.keep(Port{Device: 7, Name: "n1", Version: "1"})
	eventually(t, "it is open", func() bool { s, _ := b.State(7); return s.On })
	first := w.List(7)[0].ID
	s, err := w.Get(first)
	if err != nil {
		t.Fatal(err)
	}
	s.End(ByPerson, "ann")
	eventually(t, "it is said to be off", func() bool { s, _ := b.State(7); return !s.On })
	if s, _ := b.State(7); s.Class != "" || s.Detail != "" {
		t.Errorf("ended by a person, the device is said to be at fault: %+v", s)
	}
	// Another version of the device is tried at once, whatever the pause is.
	b.keep(Port{Device: 7, Name: "n1", Version: "2"})
	eventually(t, "it is open again", func() bool { l := w.List(7); return len(l) == 1 && l[0].ID != first })
}

// A device whose BMC is at another address has its port opened there, and nobody types into the machine at the old
// one: not who looks at it now, and not who comes next.
func TestRecordsAtTheNewAddress(t *testing.T) {
	w := newWorld(t)
	old, now := newTerm(), newTerm()
	b := newBook(t, w)
	b.dials = []func() (collect.Terminal, error){func() (collect.Terminal, error) { return old, nil }, func() (collect.Terminal, error) { return now, nil }}
	b.keep(Port{Device: 7, Name: "n1", To: "192.0.2.1", Version: "1"})
	eventually(t, "it is open", func() bool { return b.port(7) != "" })
	first := b.port(7)
	s, err := w.Get(first)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := s.Look(ann)
	b.keep(Port{Device: 7, Name: "n1", To: "192.0.2.2", Version: "2"})
	eventually(t, "it is open at the new address", func() bool { p := b.port(7); return p != "" && p != first })
	for {
		if n := next(t, a); n.Why != "" {
			if n.Why != Moved {
				t.Errorf("who looked is told %q", n.Why)
			}
			break
		}
	}
	now.say.Write([]byte("the new one"))
	eventually(t, "the new one is stored", func() bool { return b.said(7) == "the new one" })
	if st, _ := b.State(7); !st.On || st.Class != "" {
		t.Errorf("%+v", st)
	}
	// Somebody who opens the port before the recorder has seen the change gets the new one too.
	third := newTerm()
	got, found, err := w.Open(context.Background(), Open{Info: Info{DeviceID: 7, Device: "n1", Kind: collect.ConsoleSerial, Shared: true}, To: "192.0.2.3", By: ann,
		Dial: func(context.Context) (collect.Terminal, string, error) { return third, "ops", nil }})
	if err != nil || found || got.terminal() != collect.Terminal(third) {
		t.Errorf("a person gets the port of the old address: %v, %v", found, err)
	}
}

// What was printed while nobody looked is shown to whoever comes first as what was printed before: a terminal
// answers what it is asked now, and the answer to a question of last week would be typed into the machine.
func TestRecordedIsAReplay(t *testing.T) {
	w := newWorld(t)
	dev := newTerm()
	b := newBook(t, w)
	b.dials = []func() (collect.Terminal, error){func() (collect.Terminal, error) { return dev, nil }}
	b.keep(Port{Device: 7, Name: "n1", Version: "1"})
	eventually(t, "it is open", func() bool { return b.port(7) != "" })
	dev.say.Write([]byte("\x1b[6n"))
	eventually(t, "it is stored", func() bool { return b.said(7) == "\x1b[6n" })
	s, err := w.Get(b.port(7))
	if err != nil {
		t.Fatal(err)
	}
	a, _ := s.Look(ann)
	live, asked := false, false
	for !live {
		n := next(t, a)
		live, asked = n.Live, asked || strings.Contains(string(n.Said), "[6n")
	}
	if !asked {
		t.Error("the question is shown as if it was asked now")
	}
}

// Ports that are being opened to be kept, and consoles that a person has left and are kept, take nobody's place.
func TestRecordedTakeNoPlace(t *testing.T) {
	w := newWorld(t)
	b := newBook(t, w)
	hold := make(chan struct{})
	b.dials = []func() (collect.Terminal, error){func() (collect.Terminal, error) { <-hold; return nil, collect.Errorf(collect.Timeout, "no answer") }}
	var ports []Port
	for i := range maxAll {
		ports = append(ports, Port{Device: int64(i + 1), Version: "1"})
	}
	b.keep(ports...)
	eventually(t, "all are tried", func() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.tried == maxAll })
	if _, _, err := w.Open(context.Background(), Open{Info: Info{DeviceID: 999, Kind: collect.ConsoleSSH}, By: ann, Dial: func(context.Context) (collect.Terminal, string, error) { return newTerm(), "ops", nil }}); err != nil {
		t.Errorf("with %d ports being opened a person gets %v", maxAll, err)
	}
	close(hold)

	w = newWorld(t)
	for i := range maxEach {
		s, _, _ := w.open(ann, collect.ConsoleSerial, int64(i+1), true)
		if _, err := s.hear(); err != nil {
			t.Fatal(err)
		}
	}
	if s, _, err := w.Open(context.Background(), Open{Info: Info{DeviceID: 999, Kind: collect.ConsoleSSH}, By: ann, Dial: func(context.Context) (collect.Terminal, string, error) { return newTerm(), "ops", nil }}); err != nil || s == nil {
		t.Errorf("with %d of hers kept and left she gets %v", maxEach, err)
	}
}

// Whoever asks for a port that is being opened gets the one that comes of it: a BMC says of it that another
// program has it. One that does not answer is not waited for twice.
func TestSerialPortIsOpenedOnce(t *testing.T) {
	w := newWorld(t)
	for _, answers := range []bool{true, false} {
		dials := make(chan struct{}, 4)
		hold := make(chan struct{})
		open := func(by Person) (*Session, bool, error) {
			return w.Open(context.Background(), Open{Info: Info{DeviceID: 7, Kind: collect.ConsoleSerial, Shared: true}, By: by, Dial: func(context.Context) (collect.Terminal, string, error) {
				dials <- struct{}{}
				<-hold
				if !answers {
					return nil, "", collect.Errorf(collect.Timeout, "no answer")
				}
				return newTerm(), "ops", nil
			}})
		}
		type got struct {
			s   *Session
			err error
		}
		first, second := make(chan got, 1), make(chan got, 1)
		go func() { s, _, err := open(ann); first <- got{s, err} }()
		<-dials
		go func() { s, _, err := open(bob); second <- got{s, err} }()
		time.Sleep(20 * time.Millisecond)
		close(hold)
		a, b := <-first, <-second
		if len(dials) != 0 || a.s != b.s || (a.err == nil) != answers || (b.err == nil) != answers {
			t.Errorf("answers %v: asked %d times more, %v and %v", answers, len(dials), a.err, b.err)
		}
		if a.s != nil {
			a.s.End(ByPerson, "")
		}
	}
}

// While what is printed cannot be stored it is held up to a size, and not moved about with every line.
func TestRecordedWhileNothingIsStored(t *testing.T) {
	w := newWorld(t)
	s, _, _ := w.open(Person{Name: "dcimsum"}, collect.ConsoleSerial, 7, true)
	if _, err := s.hear(); err != nil {
		t.Fatal(err)
	}
	line := []byte(strings.Repeat("x", 99) + "\n")
	for range 2 * kept / len(line) {
		s.print(line)
	}
	moved := 0
	for range 1000 {
		before := s.from
		if s.print(line); s.from != before {
			moved++
		}
	}
	if moved > 1 || len(s.said) > 2*kept || len(s.said) < kept {
		t.Errorf("moved %d times, %d bytes are held", moved, len(s.said))
	}
}

// Each visit to a console that is kept is one, as it was when a console ended ten minutes after somebody left.
func TestRecordedVisits(t *testing.T) {
	w := newWorld(t)
	s, _, _ := w.open(Person{Name: "dcimsum"}, collect.ConsoleSerial, 7, true)
	if _, err := s.hear(); err != nil {
		t.Fatal(err)
	}
	visit := func() bool {
		v, err := s.Look(ann)
		if err != nil {
			t.Fatal(err)
		}
		defer v.Leave()
		return v.First()
	}
	if !visit() {
		t.Error("the first visit is none")
	}
	w.pass(time.Minute)
	if visit() {
		t.Error("a page that was loaded again is another visit")
	}
	w.pass(11 * time.Minute)
	if !visit() {
		t.Error("a visit after ten minutes is none")
	}
	// Also of who had left when it began to be kept.
	s, _, _ = w.open(ann, collect.ConsoleSerial, 8, true)
	v, _ := s.Look(ann)
	v.Leave()
	w.pass(time.Minute)
	if _, err := s.hear(); err != nil {
		t.Fatal(err)
	}
	w.pass(11 * time.Minute)
	if !visit() {
		t.Error("a visit a while after it began to be kept is none")
	}
}

// Turned off and on again while the last of it is being stored, it is stored once, and what is stored as the
// server stops is not lost.
func TestRecordsOnce(t *testing.T) {
	w := newWorld(t)
	dev, again := newTerm(), newTerm()
	b := newBook(t, w)
	b.dials = []func() (collect.Terminal, error){func() (collect.Terminal, error) { return dev, nil }, func() (collect.Terminal, error) { return again, nil }}
	in, slow := make(chan struct{}, 1), make(chan struct{})
	save := b.save
	var cut error
	b.save = func(ctx context.Context, id int64, at model.Millis, said []byte) error {
		select {
		case in <- struct{}{}:
		default:
		}
		<-slow
		if cut = ctx.Err(); cut != nil {
			return cut
		}
		return save(ctx, id, at, said)
	}
	b.keep(Port{Device: 7, Version: "1"})
	eventually(t, "it is open", func() bool { return b.port(7) != "" })
	dev.say.Write([]byte("panic"))
	<-in
	b.keep()
	eventually(t, "it is off", func() bool { _, ok := b.State(7); return !ok })
	b.keep(Port{Device: 7, Version: "2"})
	eventually(t, "it is on", func() bool { _, ok := b.State(7); return ok })
	close(slow)
	eventually(t, "it is open again", func() bool { s, _ := b.State(7); return s.On })
	if got := b.said(7); got != "panic" || cut != nil {
		t.Errorf("stored %q, %v", got, cut)
	}
}

// A port has little of what it printed in memory once that is stored, and all of what is not.
func TestRecordedIsNotHeld(t *testing.T) {
	w := newWorld(t)
	dev := newTerm()
	b := newBook(t, w)
	b.dials = []func() (collect.Terminal, error){func() (collect.Terminal, error) { return dev, nil }}
	b.keep(Port{Device: 7, Version: "1"})
	eventually(t, "it is open", func() bool { return b.port(7) != "" })
	s, err := w.Get(b.port(7))
	if err != nil {
		t.Fatal(err)
	}
	line := strings.Repeat("x", 1023) + "\n"
	for i := range 1000 {
		dev.say.Write([]byte(line))
		if i%50 == 49 {
			eventually(t, "it is stored", func() bool { return len(b.said(7)) == (i+1)*len(line) })
		}
	}
	s.mu.Lock()
	held, marks := cap(s.said), len(s.marks)
	s.mu.Unlock()
	if held > 4*unseen || marks > 10 {
		t.Errorf("%d bytes and %d times are held", held, marks)
	}
}

// What could not be stored for a while has the times at which it was printed.
func TestRecordedTimes(t *testing.T) {
	w := newWorld(t)
	s, dev, _ := w.open(Person{Name: "dcimsum"}, collect.ConsoleSerial, 7, true)
	say := func(text string) {
		t.Helper()
		dev.say.Write([]byte(text))
		eventually(t, text, func() bool { return strings.HasSuffix(string(s.Said()), text) })
	}
	say("one")
	w.pass(time.Second)
	say("two")
	w.pass(time.Minute)
	say("three")
	e, err := s.hear()
	if err != nil {
		t.Fatal(err)
	}
	b, first, _ := e.said()
	e.took(len(b))
	c, second, _ := e.said()
	if string(b) != "onetwo" || string(c) != "three" || second-first < 60_000 {
		t.Errorf("%q at %d and %q at %d", b, first, c, second)
	}
}

// How soon a port is tried again follows from why it failed.
func TestRecordPauses(t *testing.T) {
	for class, want := range map[string]time.Duration{collect.InUse: 20 * time.Second, collect.AuthFailed: 10 * time.Minute, collect.Unreachable: 3 * time.Minute} {
		if got := pauseAfter(collect.Errorf(class, "x"), 3); got != want {
			t.Errorf("%s: %s, want %s", class, got, want)
		}
	}
	// By then it is no session that a server left behind.
	if got := pauseAfter(collect.Errorf(collect.InUse, "x"), 5); got != 5*time.Minute {
		t.Errorf("a port in use for long: %s", got)
	}
	if got := pauseAfter(collect.Errorf(collect.Timeout, "x"), 500); got != 10*time.Minute {
		t.Errorf("after many: %s", got)
	}
}
