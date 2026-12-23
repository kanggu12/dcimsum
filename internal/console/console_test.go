package console

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// term is a device made up for the tests: it says what the test writes to say, and keeps what is
// typed.
type term struct {
	out  *io.PipeReader
	say  *io.PipeWriter
	mu   sync.Mutex
	got  bytes.Buffer
	size [2]int
	brk  int
	shut int
}

func newTerm() *term {
	t := &term{}
	t.out, t.say = io.Pipe()
	return t
}
func (t *term) Read(b []byte) (int, error) { return t.out.Read(b) }
func (t *term) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.got.Write(b)
}
func (t *term) Resize(c, r int) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.size = [2]int{c, r}
	return nil
}
func (t *term) Break(context.Context) error { t.mu.Lock(); defer t.mu.Unlock(); t.brk++; return nil }
func (t *term) Close() error {
	t.mu.Lock()
	t.shut++
	t.mu.Unlock()
	return t.out.CloseWithError(io.ErrClosedPipe)
}
func (t *term) typed() string { t.mu.Lock(); defer t.mu.Unlock(); return t.got.String() }

var (
	ann = Person{1, "ann"}
	bob = Person{2, "bob"}
)

// world is a manager with a clock the test turns.
type world struct {
	*Manager
	t      *testing.T
	mu     sync.Mutex
	at     time.Time
	limits Limits
	ends   []string
}

func newWorld(t *testing.T) *world {
	w := &world{t: t, at: time.UnixMilli(1e12), limits: Limits{Left: 10 * time.Minute, Idle: time.Hour}}
	w.Manager = New(slog.New(slog.DiscardHandler), func() Limits { w.mu.Lock(); defer w.mu.Unlock(); return w.limits }, func() {},
		func(i Info, why string) { w.mu.Lock(); w.ends = append(w.ends, why); w.mu.Unlock() })
	w.now = func() time.Time { w.mu.Lock(); defer w.mu.Unlock(); return w.at }
	t.Cleanup(w.Close)
	return w
}

func (w *world) pass(d time.Duration) { w.mu.Lock(); w.at = w.at.Add(d); w.mu.Unlock(); w.look() }
func (w *world) ended() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string{}, w.ends...)
}

func (w *world) open(by Person, kind string, device int64, shared bool) (*Session, *term, bool) {
	w.t.Helper()
	tm := newTerm()
	s, found, err := w.Open(context.Background(), Open{Info: Info{DeviceID: device, Device: "n1", Kind: kind, Shared: shared, Cols: 80, Rows: 24}, By: by,
		Dial: func(context.Context) (collect.Terminal, string, error) { return tm, "root", nil }})
	if err != nil {
		w.t.Fatal(err)
	}
	return s, tm, found
}

// next is the next thing a view is told, at once.
func next(t *testing.T, v *View) News {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	n, err := v.Next(ctx)
	if err != nil {
		t.Fatal("nothing was told:", err)
	}
	return n
}

// read reads what is printed until it has want in it.
func read(t *testing.T, v *View, want string) string {
	t.Helper()
	var b strings.Builder
	for !strings.Contains(b.String(), want) {
		n := next(t, v)
		if n.Why != "" {
			t.Fatalf("it ended (%s) after %q, before %q", n.Why, b.String(), want)
		}
		b.Write(n.Said)
	}
	return b.String()
}

func TestOneTypesAndAllSee(t *testing.T) {
	w := newWorld(t)
	s, tm, _ := w.open(ann, "ssh", 1, true)
	tm.say.Write([]byte("login: "))
	a, err := s.Look(ann)
	if err != nil {
		t.Fatal(err)
	}
	if n := next(t, a); n.State == nil || !n.State.Mine || n.State.Typing != "ann" || n.State.Watching != 1 || n.State.Cols != 80 {
		t.Fatalf("the first to look is told %+v", n.State)
	}
	read(t, a, "login: ")
	b, _ := s.Look(bob)
	if n := next(t, b); n.State == nil || n.State.Mine || n.State.Typing != "ann" || n.State.Watching != 2 {
		t.Fatalf("the second is told %+v", n.State)
	}
	if a.First() || !b.First() {
		t.Error("only bob looks for the first time without having opened it")
	}
	// What was printed before is there for the one who joins.
	read(t, b, "login: ")
	if in, err := b.Type([]byte("x")); in || err != nil {
		t.Error("bob typed while ann has the keyboard:", in, err)
	}
	if in, err := a.Type([]byte("root\r")); !in || err != nil {
		t.Error("ann could not type:", in, err)
	}
	b.Resize(100, 40)
	a.Resize(120, 50)
	if tm.typed() != "root\r" || tm.size != [2]int{120, 50} {
		t.Errorf("the device got %q and the size %v", tm.typed(), tm.size)
	}
	if from := b.Take(); from != "ann" {
		t.Errorf("the keyboard was taken from %q", from)
	}
	if n := next(t, a); n.State == nil || n.State.Mine || n.State.Typing != "bob" {
		t.Errorf("ann is told %+v", n.State)
	}
	a.Break(context.Background())
	b.Break(context.Background())
	if tm.brk != 1 {
		t.Errorf("%d breaks, for the one of who has the keyboard", tm.brk)
	}
	if in, _ := a.Type([]byte("y")); in {
		t.Error("ann typed after bob took the keyboard")
	}
	tm.say.Write([]byte("bye\r\n"))
	read(t, a, "bye")
	tm.say.Close()
	// The last words, then the end.
	for _, v := range []*View{a, b} {
		n := next(t, v)
		for n.Why == "" {
			n = next(t, v)
		}
		if n.Why != ByDevice {
			t.Errorf("it ended by %q", n.Why)
		}
	}
	if _, err := w.Get(s.Info().ID); !errors.Is(err, ErrGone) {
		t.Error("an ended console is still there:", err)
	}
	if _, err := s.Look(ann); !errors.Is(err, ErrGone) {
		t.Error("an ended console can be looked at:", err)
	}
}

func TestComesBack(t *testing.T) {
	w := newWorld(t)
	s, tm, _ := w.open(ann, "ssh", 1, true)
	a, _ := s.Look(ann)
	tm.say.Write([]byte("before\r\n"))
	read(t, a, "before")
	a.Leave()
	if n := next(t, a); n.State == nil && n.Why != Left {
		// The state changed for it too, before it is told that it is out.
		t.Errorf("one that left is told %+v", n)
	}
	if i := s.Info(); i.Watching != 0 || i.Typing != "" {
		t.Errorf("nobody looks, and it says %+v", i)
	}
	// It goes on meanwhile.
	tm.say.Write([]byte("meanwhile\r\n"))
	w.pass(9 * time.Minute)
	if len(w.ended()) != 0 {
		t.Fatal("ended before its time:", w.ended())
	}
	again, err := s.Look(ann)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, again, "meanwhile"); !strings.Contains(got, "before") {
		t.Errorf("after coming back it shows %q", got)
	}
	w.pass(30 * time.Minute)
	if len(w.ended()) != 0 {
		t.Fatal("ended while ann looks:", w.ended())
	}
	again.Leave()
	w.pass(10 * time.Minute)
	if e := w.ended(); len(e) != 1 || e[0] != Left {
		t.Errorf("left for ten minutes it ended by %v", e)
	}
	if tm.shut != 1 {
		t.Errorf("the device's side was closed %d times", tm.shut)
	}
}

func TestIdle(t *testing.T) {
	w := newWorld(t)
	s, _, _ := w.open(ann, "ssh", 1, true)
	a, _ := s.Look(ann)
	w.pass(59 * time.Minute)
	a.Type([]byte("x"))
	w.pass(59 * time.Minute)
	if len(w.ended()) != 0 {
		t.Fatal("ended although something was typed")
	}
	w.pass(time.Minute)
	if e := w.ended(); len(e) != 1 || e[0] != Idle {
		t.Errorf("an hour without a key it ended by %v", e)
	}
	// Zero is for ever.
	w.mu.Lock()
	w.limits.Idle = 0
	w.mu.Unlock()
	s, _, _ = w.open(ann, "ssh", 1, true)
	s.Look(ann)
	w.pass(1000 * time.Hour)
	if len(w.ended()) != 1 {
		t.Error("ended although idle is off")
	}
}

func TestSerialPortIsOne(t *testing.T) {
	w := newWorld(t)
	first, _, _ := w.open(ann, "serial", 1, true)
	if s, _, found := w.open(bob, "serial", 1, true); !found || s != first {
		t.Error("a second console was opened on the serial port")
	}
	if _, _, found := w.open(bob, "serial", 2, true); found {
		t.Error("another device's port is another")
	}
	if _, _, found := w.open(bob, "ssh", 1, true); found {
		t.Error("a shell is another")
	}
	// An account of one's own gives a console of one's own.
	if _, _, found := w.open(bob, "serial", 1, false); found {
		t.Error("a private console was given for a shared one")
	}
	if n := len(w.List(1)); n != 3 || w.Count() != 4 {
		t.Errorf("%d consoles of device 1, %d in all", n, w.Count())
	}
}

func TestLimits(t *testing.T) {
	w := newWorld(t)
	for i := range maxEach {
		w.open(ann, "ssh", int64(i+1), true)
	}
	dialed := false
	_, _, err := w.Open(context.Background(), Open{By: ann, Dial: func(context.Context) (collect.Terminal, string, error) { dialed = true; return newTerm(), "", nil }})
	if !errors.Is(err, ErrTooMany) || dialed {
		t.Errorf("one more than the most for one person: %v, dialed %v", err, dialed)
	}
	for p := int64(2); w.Count() < maxAll; p++ {
		for range maxEach {
			w.open(Person{p, "p"}, "ssh", p, true)
		}
	}
	if _, _, err := w.Open(context.Background(), Open{By: Person{99, "z"}}); !errors.Is(err, ErrFull) {
		t.Errorf("one more than the most in all: %v", err)
	}
	// One that does not open takes no place.
	w.List(0)
	s, _ := w.Get(w.List(1)[0].ID)
	s.End(ByPerson, "ann")
	for range 3 {
		_, _, err = w.Open(context.Background(), Open{By: ann, Dial: func(context.Context) (collect.Terminal, string, error) { return nil, "", errors.New("no") }})
		if err == nil || err.Error() != "no" {
			t.Fatalf("a console that does not open: %v", err)
		}
	}
	w.open(ann, "ssh", 1, true)
}

func TestLongOutput(t *testing.T) {
	w := newWorld(t)
	s, tm, _ := w.open(ann, "ssh", 1, true)
	b, _ := s.Look(bob)
	b.Take()
	a, _ := s.Look(ann)
	b.Take()
	line := strings.Repeat("0123456789abcde\n", 64) // 1 KiB
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 4 * kept / len(line) {
			tm.say.Write([]byte(line))
		}
		tm.say.Write([]byte("END"))
	}()
	// The one who types reads all of it: the device waits for them.
	n := 0
	for !strings.HasSuffix(func() string {
		m := next(t, b)
		if m.Missed {
			t.Error("the one who types missed a part")
		}
		n += len(m.Said)
		return string(m.Said)
	}(), "END") {
	}
	<-done
	if want := 4*kept + 3; n != want {
		t.Errorf("read %d bytes of %d", n, want)
	}
	// The one who only looks, and did not read, is told that something is missing.
	missed := false
	for at := ""; !strings.HasSuffix(at, "END"); {
		m := next(t, a)
		missed = missed || m.Missed
		at = string(m.Said)
	}
	if !missed {
		t.Error("the one who read nothing was not told of a gap")
	}
	if len(s.said) > 2*kept+1<<16 {
		t.Errorf("%d bytes are kept", len(s.said))
	}
	// One who joins begins at the start of a line.
	c, _ := s.Look(Person{3, "cho"})
	if got := next(t, c); got.State == nil {
		t.Error("the state comes first")
	}
	if got := string(next(t, c).Said); !strings.HasPrefix(got, "0123456789abcde\n") || len(got) > kept {
		t.Errorf("the replay is %d bytes and begins with %q", len(got), got[:20])
	}
}

func TestDismissed(t *testing.T) {
	w := newWorld(t)
	s, _, _ := w.open(ann, "ssh", 1, true)
	a, _ := s.Look(ann)
	b, _ := s.Look(bob)
	b.Dismiss(SignedOut)
	n := next(t, b)
	for n.Why == "" {
		n = next(t, b)
	}
	if n.Why != SignedOut {
		t.Errorf("told %+v", n)
	}
	if in, err := a.Type([]byte("x")); !in || err != nil {
		t.Error("the console did not go on for the other:", in, err)
	}
	if in, err := b.Type([]byte("x")); in || err == nil {
		t.Error("one who was dismissed typed")
	}
}

// Who is dismissed reads nothing more, however much waits for them.
func TestDismissedReadsNoMore(t *testing.T) {
	w := newWorld(t)
	s, tm, _ := w.open(ann, "ssh", 1, true)
	a, _ := s.Look(ann)
	b, _ := s.Look(bob)
	tm.say.Write([]byte("secret"))
	read(t, a, "secret")
	b.Dismiss(SignedOut)
	if n := next(t, b); n.Why != SignedOut || !b.Ended() || a.Ended() {
		t.Errorf("told %+v", n)
	}
}

// What was printed before somebody came is a replay, whose end they are told, also when nothing was.
// The first who looks gets no replay: what the programs asked their terminal has no answer yet.
func TestLive(t *testing.T) {
	w := newWorld(t)
	s, tm, _ := w.open(ann, "ssh", 1, true)
	kinds := func(v *View, n int) (out []string) {
		for range n {
			switch m := next(t, v); {
			case m.State != nil:
				out = append(out, "state")
			case m.Live:
				out = append(out, "live")
			default:
				out = append(out, string(m.Said))
			}
		}
		return out
	}
	check := func(what string, got []string, want string) {
		t.Helper()
		if g := strings.Join(got, " "); g != want {
			t.Errorf("%s: told %s, want %s", what, g, want)
		}
	}
	tm.say.Write([]byte("\x1b[c"))
	tm.say.Write(nil)
	for len(s.Said()) == 0 {
		time.Sleep(time.Millisecond)
	}
	a, _ := s.Look(ann)
	check("the first", kinds(a, 3), "state live \x1b[c")
	b, _ := s.Look(bob)
	check("the second", kinds(b, 3), "state \x1b[c live")
	// A port that is quiet until somebody presses Enter.
	s, _, _ = w.open(ann, "serial", 2, true)
	for _, who := range []string{"the first at a quiet port", "the second"} {
		v, _ := s.Look(ann)
		check(who, kinds(v, 2), "state live")
	}
}

// One who has the keyboard and does not read loses it, and goes on looking: the page of a tab that is
// not drawn for a while is there again when somebody looks at it.
func TestStuck(t *testing.T) {
	w := newWorld(t)
	w.stuck = 40 * time.Millisecond
	s, tm, _ := w.open(ann, "ssh", 1, true)
	a, _ := s.Look(ann)
	done := make(chan struct{})
	go func() {
		defer close(done)
		line := []byte(strings.Repeat("0123456789abcde\n", 64))
		for range 4 * kept / len(line) {
			tm.say.Write(line)
		}
		tm.say.Write([]byte("END"))
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("the console waits for one who does not read")
	}
	missed, typing := false, "?"
	for at := ""; !strings.HasSuffix(at, "END"); {
		m := next(t, a)
		if m.Why != "" {
			t.Fatal("told that it ended:", m.Why)
		}
		if m.State != nil {
			typing = m.State.Typing
		}
		missed = missed || m.Missed
		at = string(m.Said)
	}
	if !missed || typing != "" || s.Info().Watching != 1 {
		t.Errorf("missed %v, typing %q, watching %d", missed, typing, s.Info().Watching)
	}
	if in, err := a.Type([]byte("x")); !in || err != nil {
		t.Error("typing does not take the keyboard back:", in, err)
	}
}

// Once nobody may have a console, those that are open end.
func TestOff(t *testing.T) {
	w := newWorld(t)
	s, _, _ := w.open(ann, "ssh", 1, true)
	w.open(bob, "serial", 2, false)
	a, _ := s.Look(ann)
	w.mu.Lock()
	w.limits.Off = true
	w.mu.Unlock()
	w.Recheck()
	for {
		if n := next(t, a); n.Why != "" {
			if n.Why != Off {
				t.Errorf("told %+v", n)
			}
			break
		}
	}
	for range 1000 {
		if len(w.ended()) == 2 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if e := w.ended(); len(e) != 2 || e[0] != Off || e[1] != Off || w.Count() != 0 {
		t.Errorf("ended: %v, with %d open", e, w.Count())
	}
}

func TestClose(t *testing.T) {
	w := newWorld(t)
	_, tm, _ := w.open(ann, "ssh", 1, true)
	s2, _, _ := w.open(bob, "ssh", 2, true)
	v, _ := s2.Look(bob)
	w.Close()
	n := next(t, v)
	for n.Why == "" {
		n = next(t, v)
	}
	if n.Why != Stopping || tm.shut != 1 || w.Count() != 0 {
		t.Errorf("stopped: told %q, closed %d times, %d left", n.Why, tm.shut, w.Count())
	}
	// One that opens while the server stops is closed again.
	late := newTerm()
	_, _, err := w.Open(context.Background(), Open{By: ann, Dial: func(context.Context) (collect.Terminal, string, error) { return late, "", nil }})
	if !errors.Is(err, ErrGone) {
		t.Error("a console opened after the stop:", err)
	}
}

// port is a serial port of the tests that can be opened again after its BMC was gone.
type port struct {
	*term
	// again answers a try to open it once more.
	again func() (collect.Terminal, error)
	mu    sync.Mutex
	// looked counts how often it was told to look whether its BMC is there.
	looked int
}

func (p *port) Resume(context.Context) (collect.Terminal, error) { return p.again() }
func (p *port) Check()                                           { p.mu.Lock(); p.looked++; p.mu.Unlock() }

// openPort opens a serial port of the tests, with the pauses of a console that waits made short.
func openPort(t *testing.T, w *world, p *port) *Session {
	t.Helper()
	w.every, w.refused = 10*time.Millisecond, 20*time.Millisecond
	s, _, err := w.Open(context.Background(), Open{Info: Info{DeviceID: 1, Device: "n1", Kind: "serial", Shared: true, Cols: 80, Rows: 25}, By: ann,
		Dial: func(context.Context) (collect.Terminal, string, error) { return p, "root", nil }})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// state reads until the view is told a state that is as wanted, and gives what was printed before it.
func state(t *testing.T, v *View, want func(State) bool) string {
	t.Helper()
	var b strings.Builder
	for {
		n := next(t, v)
		if n.Why != "" {
			t.Fatalf("it ended: %s %s", n.Why, n.Detail)
		}
		b.Write(n.Said)
		if n.State != nil && want(*n.State) {
			return b.String()
		}
	}
}

func TestWaitsForItsDevice(t *testing.T) {
	w := newWorld(t)
	second := &port{term: newTerm()}
	back := make(chan struct{})
	first := &port{term: newTerm(), again: func() (collect.Terminal, error) {
		select {
		case <-back:
			return second, nil
		default:
			return nil, collect.Errorf(collect.Unreachable, "no answer")
		}
	}}
	s := openPort(t, w, first)
	a, _ := s.Look(ann)
	first.say.Write([]byte("panic: out of memory"))
	read(t, a, "memory")
	first.say.CloseWithError(collect.Errorf(collect.Unreachable, "the BMC stopped answering"))
	state(t, a, func(s State) bool { return s.Waiting })
	if !s.Info().Waiting || !w.List(0)[0].Waiting {
		t.Error("the list does not say that it waits")
	}
	// Nothing goes to a device that does not answer, now or when it does again.
	if in, err := a.Type([]byte("rm -rf x\r")); in || err != nil {
		t.Errorf("typed while it waits: %v, %v", in, err)
	}
	if err := a.Break(context.Background()); collect.ClassOf(err) != collect.Unreachable {
		t.Errorf("a break while it waits: %v", err)
	}
	close(back)
	// The line is printed before the state is told, and a view that is fast reads it before that.
	line := state(t, a, func(s State) bool { return !s.Waiting })
	second.say.Write([]byte("n1 login: "))
	if got := line + read(t, a, "login: "); !strings.Contains(got, "[connection lost, open again after ") {
		t.Errorf("no line between the two: %q", got)
	}
	if in, _ := a.Type([]byte("root\r")); !in || second.typed() != "root\r" || first.typed() != "" {
		t.Errorf("typed %q into the new one and %q into the old one", second.typed(), first.typed())
	}
	// Whoever comes now sees what was there before it was gone.
	b, _ := s.Look(bob)
	if got := read(t, b, "login: "); !strings.HasPrefix(got, "panic: out of memory") {
		t.Errorf("what was printed before is gone: %q", got)
	}
	if first.shut == 0 {
		t.Error("the terminal that broke is not closed")
	}
	if n := w.ended(); len(n) != 0 {
		t.Errorf("it ended: %v", n)
	}
}

func TestGivesUpWaiting(t *testing.T) {
	refusal := func(class string) func() (collect.Terminal, error) {
		return func() (collect.Terminal, error) { return nil, collect.Errorf(class, "no") }
	}
	for _, c := range []struct {
		class string
		waits time.Duration
		why   string
		tries int
	}{
		// Somebody else has the port by then, and keeps it.
		{collect.InUse, time.Minute, Taken, 1},
		// A BMC that has just started may not know its accounts yet; one that locks them counts.
		{collect.AuthFailed, time.Minute, Refused, 2},
		{collect.Unreachable, 50 * time.Millisecond, Lost, 0},
		{collect.Busy, 50 * time.Millisecond, Lost, 0},
	} {
		w := newWorld(t)
		w.waits = c.waits
		tries := 0
		p := &port{term: newTerm()}
		no := refusal(c.class)
		p.again = func() (collect.Terminal, error) { tries++; return no() }
		s := openPort(t, w, p)
		a, _ := s.Look(ann)
		p.say.CloseWithError(collect.Errorf(collect.Unreachable, "the BMC stopped answering"))
		for {
			if n := next(t, a); n.Why != "" {
				if n.Why != c.why || c.tries > 0 && tries != c.tries {
					t.Errorf("%s: it ended with %s after %d tries, not %s", c.class, n.Why, tries, c.why)
				}
				break
			}
		}
	}
	// One that takes the sign-in and closes the line at once, each time, has not come back: it is asked with the
	// same pauses, and for as long.
	w := newWorld(t)
	w.waits = 100 * time.Millisecond
	back := 0
	p := &port{term: newTerm()}
	p.again = func() (collect.Terminal, error) {
		back++
		next := &port{term: newTerm(), again: p.again}
		next.say.CloseWithError(collect.Errorf(collect.Unreachable, "closed"))
		return next, nil
	}
	s := openPort(t, w, p)
	a, _ := s.Look(ann)
	p.say.CloseWithError(collect.Errorf(collect.Unreachable, "the BMC stopped answering"))
	for {
		if n := next(t, a); n.Why != "" {
			if n.Why != Lost || back < 2 || back > 11 {
				t.Errorf("it ended with %s after it was back %d times", n.Why, back)
			}
			break
		}
	}
	// One that is ended while it waits goes at once.
	w = newWorld(t)
	p = &port{term: newTerm(), again: refusal(collect.Unreachable)}
	s = openPort(t, w, p)
	a, _ = s.Look(ann)
	p.say.CloseWithError(collect.Errorf(collect.Unreachable, "the BMC stopped answering"))
	state(t, a, func(s State) bool { return s.Waiting })
	s.End(ByPerson, "bob")
	for {
		if n := next(t, a); n.Why != "" {
			if n.Why != ByPerson || n.Detail != "bob" {
				t.Errorf("it ended with %s %s", n.Why, n.Detail)
			}
			break
		}
	}
}

// The one console of a serial port, given to somebody who asks for it, is told to look whether its
// BMC is still there.
func TestLooksBeforeItIsGiven(t *testing.T) {
	w := newWorld(t)
	p := &port{term: newTerm(), again: func() (collect.Terminal, error) { return nil, collect.Errorf(collect.Unreachable, "no") }}
	s := openPort(t, w, p)
	if s2, _, found := w.open(bob, "serial", 1, true); s2 != s || !found {
		t.Fatal("the port has a second console")
	}
	if p.looked != 1 {
		t.Errorf("it was told to look %d times", p.looked)
	}
}
