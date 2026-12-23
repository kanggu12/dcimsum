package ipmi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bougou/go-ipmi/pkg/hal/mock"
	"github.com/bougou/go-ipmi/pkg/server"
	"github.com/bougou/go-ipmi/pkg/types"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// machine is what is behind a serial port. It counts the breaks, which the library's own does
// without letting a test look while the port is in use.
type machine struct {
	*mock.FakeConsoleConn
	breaks atomic.Int32
}

func (m *machine) SendBreak(context.Context) error { m.breaks.Add(1); return nil }

// port is a BMC with a serial port, which the test plays the machine behind.
func port(t *testing.T) (*sim, *machine) {
	m := &machine{FakeConsoleConn: &mock.FakeConsoleConn{}}
	chassis := mock.New()
	chassis.SetConsole(&mock.Console{Conn: m})
	return newSimOn(t, 4, chassis), m
}

// listen gathers what a terminal prints, and then why it ended.
func listen(term collect.Terminal) (printed func() string, ended <-chan error) {
	said, end := make(chan string, 1), make(chan error, 1)
	said <- ""
	go func() {
		b := make([]byte, 1024)
		for {
			n, err := term.Read(b)
			said <- <-said + string(b[:n])
			if err != nil {
				end <- err
				return
			}
		}
	}()
	return func() string { s := <-said; said <- s; return s }, end
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; !ok(); i++ {
		if i > 1500 {
			t.Fatal("it did not come to: " + what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// untilSaid is until, and on failure says what the console showed, and why it ended if it did.
func untilSaid(t *testing.T, what string, ok func() bool, shown func() string, ended <-chan error) {
	t.Helper()
	for i := 0; !ok(); i++ {
		if i > 1500 {
			s, why := shown(), "it did not end"
			select {
			case err := <-ended:
				why = fmt.Sprintf("it ended: %v", err)
			default:
			}
			t.Fatalf("it did not come to: %s; %s; %d lines of loss, the last of what was shown: %q", what, why, strings.Count(s, "lost some"), s[max(0, len(s)-300):])
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSerial(t *testing.T) {
	s, machine := port(t)
	r := New(nil)
	term, err := r.Serial(t.Context(), s.target(), false)
	if err != nil {
		t.Fatal(err)
	}
	printed, ended := listen(term)
	machine.FeedRX([]byte("node1 login: "))
	until(t, "the login is shown", func() bool { return printed() == "node1 login: " })
	// Longer than one packet, and in the right order.
	long := strings.Repeat("0123456789", 100) + "\r"
	if _, err := io.WriteString(term, long); err != nil {
		t.Fatal(err)
	}
	until(t, "all that was typed arrived", func() bool { return machine.TXString() == long })
	if err := term.Break(t.Context()); err != nil {
		t.Error("a break:", err)
	}
	if n := machine.breaks.Load(); n != 1 {
		t.Errorf("the machine got %d breaks", n)
	}
	// What is typed next is not taken for a repetition of something before.
	io.WriteString(term, "b")
	until(t, "the key after the break arrived", func() bool { return machine.TXString() == long+"b" })
	// After it, the port goes on as before.
	machine.FeedRX([]byte("sysrq\r\n"))
	until(t, "what is printed after the break is shown", func() bool { return strings.HasSuffix(printed(), "sysrq\r\n") })
	if err := term.Resize(200, 50); err != nil {
		t.Error("a size, which a serial port ignores:", err)
	}

	// The port is one: a second sign-in is told, and force takes it.
	_, err = r.Serial(t.Context(), s.target(), false)
	if collect.ClassOf(err) != collect.InUse {
		t.Errorf("a second console on the port: %v", err)
	}
	second, err := r.Serial(t.Context(), s.target(), true)
	if err != nil {
		t.Fatal("taking the port:", err)
	}
	p2, _ := listen(second)
	// The one who had it is told that it was taken, and does not take it back.
	select {
	case err := <-ended:
		if collect.ClassOf(err) != collect.InUse {
			t.Errorf("the one the port was taken from is told %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Error("the one the port was taken from is not told")
	}
	machine.FeedRX([]byte("hello"))
	until(t, "the one who took the port sees what is printed", func() bool { return p2() == "hello" })
	term.Close()
	machine.FeedRX([]byte(" again"))
	until(t, "and goes on when the other closes", func() bool { return p2() == "hello again" })
	second.Close()
	// Given back: the next one opens without force.
	third, err := r.Serial(t.Context(), s.target(), false)
	if err != nil {
		t.Fatal("after the port was given back:", err)
	}
	third.Close()
}

// A break that is asked for while the port is opened again, as after a break before it, is sent all the
// same. One that was given up is not sent at some later time.
func TestSerialBreaksInARow(t *testing.T) {
	s, machine := port(t)
	term, err := New(nil).Serial(t.Context(), s.target(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	listen(term)
	for i := range 40 {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		err := term.Break(ctx)
		cancel()
		if err != nil {
			t.Fatalf("break %d: %v", i+1, err)
		}
	}
	if n := machine.breaks.Load(); n != 40 {
		t.Errorf("the machine got %d breaks of 40", n)
	}
	// A port whose stream does not end.
	sr := &serial{stop: func() {}, done: make(chan struct{})}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if err := sr.Break(ctx); err == nil || sr.broke != nil {
		t.Errorf("a break that was given up: %v, still to be sent: %v", err, sr.broke != nil)
	}
}

// later is an address whose answers are those of another, each some time later.
func later(t *testing.T, to string, by time.Duration) string {
	in, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	out, err := net.Dial("udp", to)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.Close(); out.Close() })
	var who atomic.Value
	go func() {
		b := make([]byte, 4096)
		for {
			n, from, err := in.ReadFrom(b)
			if err != nil {
				return
			}
			who.Store(from)
			out.Write(b[:n])
		}
	}()
	go func() {
		b := make([]byte, 4096)
		for {
			n, err := out.Read(b)
			if err != nil {
				return
			}
			said := append([]byte(nil), b[:n]...)
			time.AfterFunc(by, func() { in.WriteTo(said, who.Load().(net.Addr)) })
		}
	}()
	return in.LocalAddr().String()
}

// Only the loop that reads for an open stream is told now and then that nothing came. An exchange
// after it, which sets a deadline of its own, waits for its answer.
func TestPacedOnlyInTheLoop(t *testing.T) {
	other, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	c, err := pacedDialer{}.Dial("udp", other.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	b := make([]byte, 16)
	c.SetReadDeadline(time.Now().Add(loopTick))
	if _, err := c.Read(b); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("the loop's read: %v", err)
	}
	time.Sleep(loopTick + 50*time.Millisecond)
	c.SetDeadline(time.Now().Add(10 * time.Second))
	time.AfterFunc(50*time.Millisecond, func() { other.WriteTo([]byte("answer"), c.LocalAddr()) })
	if n, err := c.Read(b); err != nil || string(b[:n]) != "answer" {
		t.Errorf("the exchange read %q, %v", b[:n], err)
	}
}

// A BMC takes its time to answer: the port is opened again all the same.
func TestSerialBreakOnASlowBMC(t *testing.T) {
	s, machine := port(t)
	to := s.target()
	to.Address = later(t, to.Address, 400*time.Millisecond)
	term, err := New(nil).Serial(t.Context(), to, false)
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	printed, _ := listen(term)
	machine.FeedRX([]byte("login: "))
	until(t, "the login is shown", func() bool { return printed() == "login: " })
	for range 2 {
		if err := term.Break(t.Context()); err != nil {
			t.Fatal("a break:", err)
		}
	}
	if n := machine.breaks.Load(); n != 2 {
		t.Errorf("the machine got %d breaks of 2", n)
	}
	// One that its asker gave up leaves the console as it was, and says nothing of lost output.
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if err := term.Break(ctx); err == nil {
		t.Error("a break was sent sooner than the BMC answers")
	}
	io.WriteString(term, "root\r")
	until(t, "what is typed after it arrives", func() bool { return machine.TXString() == "root\r" })
	machine.FeedRX([]byte("Password: "))
	until(t, "what is printed after it is shown", func() bool { return strings.HasSuffix(printed(), "Password: ") })
	if got := printed(); got != "login: Password: " {
		t.Errorf("shown: %q", got)
	}
}

func TestSerialOutlivesItsRequest(t *testing.T) {
	s, machine := port(t)
	ctx, cancel := context.WithCancel(t.Context())
	term, err := New(nil).Serial(ctx, s.target(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	cancel()
	printed, _ := listen(term)
	machine.FeedRX([]byte("still here"))
	until(t, "it goes on after the request that opened it", func() bool { return printed() == "still here" })
}

func TestSerialLost(t *testing.T) {
	s, _ := port(t)
	r := New(nil)
	r.ask = 50 * time.Millisecond
	term, err := r.Serial(t.Context(), s.target(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	_, ended := listen(term)
	s.stop()
	select {
	case err := <-ended:
		if collect.ClassOf(err) != collect.Unreachable {
			t.Errorf("a BMC that went away: %v", err)
		}
	case <-time.After(time.Minute):
		t.Error("a BMC that went away is not noticed")
	}
}

func TestSerialRefused(t *testing.T) {
	r := New(nil)
	for _, c := range []struct {
		say   types.CompletionCode
		class string
	}{
		{types.CodeActivatePayloadTypeDisabled, collect.SerialOff},
		{types.CodeInvalidCommand, collect.Unsupported},
		{types.CodeInsufficientPrivilege, collect.Permission},
		{types.CodeActivatePayloadActivationLimitReached, collect.InUse},
		{types.CodeNodeBusy, collect.Protocol},
	} {
		s, _ := port(t)
		s.mu.Lock()
		s.say["Activate Payload"] = c.say
		s.mu.Unlock()
		if _, err := r.Serial(t.Context(), s.target(), false); collect.ClassOf(err) != c.class {
			t.Errorf("refused with %#x: %v (%s), not %s", c.say, err, collect.ClassOf(err), c.class)
		}
	}
	s, _ := port(t)
	tg := s.target()
	tg.Password = "wrong"
	if _, err := r.Serial(t.Context(), tg, false); collect.ClassOf(err) != collect.AuthFailed {
		t.Errorf("a wrong password: %v", err)
	}
	tg = s.target()
	tg.Dial = func(context.Context, string, string) (net.Conn, error) { return nil, nil }
	if _, err := r.Serial(t.Context(), tg, false); err == nil {
		t.Error("IPMI through a jump host")
	}
}

// TestSerialAfterManyLost is a BMC whose packets were lost until their numbers had gone more than
// half way round, and the first to come again was one sent once more, which does not say that some
// was lost. The library takes it for a packet it has had and acknowledges that one again, and the
// simulated BMC sends its packet again for each such answer: so it went in CI, where a console
// stood still for good. The console sees the stream go round without moving, opens the port again,
// says that some output is missing and goes on.
func TestSerialAfterManyLost(t *testing.T) {
	machine := &machine{FakeConsoleConn: &mock.FakeConsoleConn{}}
	chassis := mock.New()
	chassis.SetConsole(&mock.Console{Conn: machine})
	// Suite 1 has no encryption, so that the relay reads the numbers of the packets.
	s := newSimOn(t, 4, chassis, server.WithCipherSuites([]types.CipherSuiteID{1}))
	ours, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ours.Close()
	bmc, err := net.Dial("udp", s.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer bmc.Close()
	var back atomic.Pointer[net.Addr]
	go func() {
		b := make([]byte, 4096)
		for {
			n, from, err := ours.ReadFrom(b)
			if err != nil {
				return
			}
			back.Store(&from)
			bmc.Write(b[:n])
		}
	}()
	// skip says that the BMC's packets of output are lost, last is the number of the one let
	// through last, and passed counts all that were.
	var mu sync.Mutex
	var skip bool
	var last uint8
	var passed atomic.Int64
	go func() {
		b := make([]byte, 4096)
		for {
			n, err := bmc.Read(b)
			if err != nil {
				return
			}
			to := back.Load()
			if to == nil {
				continue
			}
			// RMCP+ (auth type 6) with a SOL payload (type 1), which begins after 16 bytes with its
			// number; 0 is an acknowledgement alone.
			p := b[:n]
			sol := n >= 20 && p[4] == 0x06 && p[5]&0x3f == 0x01 && p[16]&0x0f != 0
			mu.Lock()
			if sol {
				number, again := p[16]&0x0f, p[19]&0x08 == 0
				if skip {
					// Lost until one nine further on comes once more: the first sending of it says
					// that some was lost, which would end the library's stream at once.
					if number != (last+8)%15+1 || !again {
						mu.Unlock()
						continue
					}
					skip = false
				}
				last = number
			}
			mu.Unlock()
			ours.WriteTo(p, *to)
			passed.Add(1)
		}
	}()
	tg := s.target()
	tg.Address = ours.LocalAddr().String()
	term, err := New(nil).Serial(t.Context(), tg, false)
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	printed, ended := listen(term)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
				machine.FeedRX([]byte("."))
			}
		}
	}()
	until(t, "it prints", func() bool { return strings.HasSuffix(printed(), ".....") })
	mu.Lock()
	skip = true
	mu.Unlock()
	until(t, "a packet nine further on comes", func() bool { mu.Lock(); defer mu.Unlock(); return !skip })
	from := passed.Load()
	untilSaid(t, "it goes on and says that some is missing", func() bool {
		return strings.Count(printed(), "lost some") == 1 && strings.HasSuffix(printed(), ".....")
	}, printed, ended)
	// What the test is for: the two went round before the port was opened again.
	if went := passed.Load() - from; went < 150 {
		t.Errorf("%d packets came before it went on: the stream did not go round", went)
	}
	io.WriteString(term, "k")
	until(t, "what is typed arrives", func() bool { return machine.TXString() == "k" })
}

// TestSerialGoesOn is a BMC whose output did not all arrive, as happens while a machine starts:
// the console says so and goes on.
func TestSerialGoesOn(t *testing.T) {
	s, machine := port(t)
	// Between the two a relay that loses what the BMC sends for a while.
	var deaf atomic.Bool
	ours, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ours.Close()
	bmc, err := net.Dial("udp", s.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer bmc.Close()
	var back atomic.Pointer[net.Addr]
	go func() {
		b := make([]byte, 4096)
		for {
			n, from, err := ours.ReadFrom(b)
			if err != nil {
				return
			}
			back.Store(&from)
			bmc.Write(b[:n])
		}
	}()
	go func() {
		b := make([]byte, 4096)
		for {
			n, err := bmc.Read(b)
			if err != nil {
				return
			}
			if to := back.Load(); to != nil && !deaf.Load() {
				ours.WriteTo(b[:n], *to)
			}
		}
	}()
	tg := s.target()
	tg.Address = ours.LocalAddr().String()
	term, err := New(nil).Serial(t.Context(), tg, false)
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	printed, ended := listen(term)
	// Round after round, and the machine does not stop printing.
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
				machine.FeedRX([]byte("."))
			}
		}
	}()
	for i := range 3 {
		until(t, "it prints", func() bool { return strings.HasSuffix(printed(), ".....") })
		deaf.Store(true)
		time.Sleep(2 * time.Second)
		deaf.Store(false)
		untilSaid(t, "it goes on and says that some is missing", func() bool {
			return strings.Count(printed(), "lost some") == i+1 && strings.HasSuffix(printed(), ".....")
		}, printed, ended)
		io.WriteString(term, "k")
		until(t, "what is typed arrives", func() bool { return machine.TXString() == strings.Repeat("k", i+1) })
	}
	// It closes at once all the same.
	start := time.Now()
	term.Close()
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("closing a console that prints took %s", took)
	}
}

// line is an address behind which a BMC answers, and which the test can cut or lead to another BMC.
type line struct {
	t    *testing.T
	in   net.PacketConn
	mu   sync.Mutex
	bmc  net.Conn
	back net.Addr
	cut  bool
	// mute, when it is set, is asked for each packet of the BMC whether it is lost.
	mute func(p []byte) bool
}

func newLine(t *testing.T, to string) *line {
	in, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l := &line{t: t, in: in}
	t.Cleanup(func() { in.Close(); l.mu.Lock(); defer l.mu.Unlock(); l.bmc.Close() })
	l.lead(to)
	go func() {
		b := make([]byte, 4096)
		for {
			n, from, err := in.ReadFrom(b)
			if err != nil {
				return
			}
			l.mu.Lock()
			l.back = from
			bmc, cut := l.bmc, l.cut
			l.mu.Unlock()
			if !cut {
				bmc.Write(b[:n])
			}
		}
	}()
	return l
}

// lead has the line end at another BMC.
func (l *line) lead(to string) {
	l.t.Helper()
	c, err := net.Dial("udp", to)
	if err != nil {
		l.t.Fatal(err)
	}
	l.mu.Lock()
	if l.bmc != nil {
		l.bmc.Close()
	}
	l.bmc = c
	l.mu.Unlock()
	go func() {
		b := make([]byte, 4096)
		for {
			n, err := c.Read(b)
			if err != nil {
				return
			}
			l.mu.Lock()
			back, lost := l.back, l.cut || l.bmc != c || l.mute != nil && l.mute(b[:n])
			l.mu.Unlock()
			if back != nil && !lost {
				l.in.WriteTo(b[:n], back)
			}
		}
	}()
}

func (l *line) set(f func()) { l.mu.Lock(); defer l.mu.Unlock(); f() }

func (l *line) target(s *sim) collect.BMCTarget {
	t := s.target()
	t.Address = l.in.LocalAddr().String()
	return t
}

// ends is why a console ended, within some time.
func ends(t *testing.T, ended <-chan error, within time.Duration) error {
	t.Helper()
	select {
	case err := <-ended:
		return err
	case <-time.After(within):
		t.Fatal("it did not end")
		return nil
	}
}

// A BMC that gives the port to somebody else without telling the one who had it, as most do. They
// are told all the same, also when they type nothing, and take nothing back.
func TestSerialTakenWithoutAWord(t *testing.T) {
	for _, keys := range []bool{false, true} {
		t.Run(map[bool]string{false: "quiet", true: "typing"}[keys], func(t *testing.T) {
			t.Parallel()
			machine := &machine{FakeConsoleConn: &mock.FakeConsoleConn{}}
			chassis := mock.New()
			chassis.SetConsole(&mock.Console{Conn: machine})
			// Suite 1 has no encryption, so that the line reads what the packets say.
			s := newSimOn(t, 4, chassis, server.WithCipherSuites([]types.CipherSuiteID{1}))
			l := newLine(t, s.addr)
			// SOL packets (payload type 1) that say "deactivating" in their status are lost.
			l.mute = func(p []byte) bool {
				return len(p) >= 20 && p[4] == 0x06 && p[5]&0x3f == 0x01 && p[19]&0x10 != 0
			}
			r := New(nil)
			if !keys {
				r.ask = 200 * time.Millisecond
			}
			first, err := r.Serial(t.Context(), l.target(s), false)
			if err != nil {
				t.Fatal(err)
			}
			defer first.Close()
			printed, ended := listen(first)
			second, err := New(nil).Serial(t.Context(), s.target(), true)
			if err != nil {
				t.Fatal("taking the port:", err)
			}
			p2, e2 := listen(second)
			if keys {
				io.WriteString(first, "rm\r")
			}
			if err := ends(t, ended, 30*time.Second); collect.ClassOf(err) != collect.InUse {
				t.Errorf("the one the port was taken from is told %v", err)
			}
			if strings.Contains(printed(), "lost some") {
				t.Errorf("it says that output was lost: %q", printed())
			}
			first.Close()
			machine.FeedRX([]byte("mine"))
			untilSaid(t, "the one who took it keeps it", func() bool { return p2() == "mine" }, p2, e2)
			if got := machine.TXString(); got != "" {
				t.Errorf("the machine was typed %q", got)
			}
			second.Close()
		})
	}
}

// A BMC that names a session it does not have says nothing of who has the port: the console goes on.
func TestSerialOfNobodyInParticular(t *testing.T) {
	s, machine := port(t)
	r := New(nil)
	r.ask = 50 * time.Millisecond
	term, err := r.Serial(t.Context(), s.target(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	printed, ended := listen(term)
	s.set(func() {
		s.answer["Get Payload Instance Info"] = []byte{9, 9, 9, 9, 1, 0, 0, 0, 0, 0, 0, 0}
		s.answer["Get Session Info"] = []byte{0, 4, 1}
	})
	time.Sleep(time.Second)
	machine.FeedRX([]byte("still here"))
	untilSaid(t, "it goes on", func() bool { return printed() == "still here" }, printed, ended)
}

// Closing a console whose port is somebody else's by now leaves it to them.
func TestSerialClosedAfterItWasTaken(t *testing.T) {
	s, machine := port(t)
	l := newLine(t, s.addr)
	first, err := New(nil).Serial(t.Context(), l.target(s), false)
	if err != nil {
		t.Fatal(err)
	}
	listen(first)
	l.set(func() { l.cut = true })
	second, err := New(nil).Serial(t.Context(), s.target(), true)
	if err != nil {
		t.Fatal(err)
	}
	p2, e2 := listen(second)
	l.set(func() { l.cut = false })
	first.Close()
	machine.FeedRX([]byte("mine"))
	untilSaid(t, "it goes on for the one who has it", func() bool { return p2() == "mine" }, p2, e2)
	second.Close()
}

// lose has a console end because its BMC does not answer, and gives it back to be opened again.
func lose(t *testing.T, term collect.Terminal, ended <-chan error) collect.Resumer {
	t.Helper()
	term.(collect.Checker).Check()
	if err := ends(t, ended, 20*time.Second); collect.ClassOf(err) != collect.Unreachable {
		t.Fatalf("a BMC that does not answer: %v", err)
	}
	return term.(collect.Resumer)
}

func TestSerialResumes(t *testing.T) {
	open := func(t *testing.T) (*sim, *machine, *line, collect.Terminal, <-chan error) {
		s, machine := port(t)
		l := newLine(t, s.addr)
		term, err := New(nil).Serial(t.Context(), l.target(s), false)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { term.Close() })
		_, ended := listen(term)
		return s, machine, l, term, ended
	}

	t.Run("a BMC that was away for a moment", func(t *testing.T) {
		t.Parallel()
		// It still has the session that broke on the port, which is ended and no other.
		_, machine, l, term, ended := open(t)
		l.set(func() { l.cut = true })
		r := lose(t, term, ended)
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		if _, err := r.Resume(ctx); err == nil {
			t.Fatal("it was opened with the line cut")
		}
		cancel()
		l.set(func() { l.cut = false })
		again, err := r.Resume(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer again.Close()
		said, ended := listen(again)
		machine.FeedRX([]byte("back"))
		untilSaid(t, "it goes on", func() bool { return said() == "back" }, said, ended)
		io.WriteString(again, "k")
		until(t, "what is typed arrives", func() bool { return machine.TXString() == "k" })
	})

	t.Run("a BMC that was started anew", func(t *testing.T) {
		t.Parallel()
		_, _, l, term, ended := open(t)
		s2, machine := port(t)
		l.lead(s2.addr)
		again, err := lose(t, term, ended).Resume(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer again.Close()
		said, ended := listen(again)
		machine.FeedRX([]byte("login: "))
		untilSaid(t, "it goes on", func() bool { return said() == "login: " }, said, ended)
	})

	t.Run("somebody else has it by then", func(t *testing.T) {
		t.Parallel()
		// The BMC counts its sessions from the beginning again: theirs has the number that was ours,
		// and comes from elsewhere (Get Session Info: a handle, 4 slots, 2 in use, user 2, admin,
		// channel 1, the address, the MAC and the port).
		_, _, l, term, ended := open(t)
		s2, machine := port(t)
		theirs, err := New(nil).Serial(t.Context(), s2.target(), false)
		if err != nil {
			t.Fatal(err)
		}
		defer theirs.Close()
		said, e2 := listen(theirs)
		l.lead(s2.addr)
		r := lose(t, term, ended)
		if term.(*serial).held.from == "" {
			t.Fatal("this BMC does not say where a session comes from")
		}
		term.(*serial).held.id = theirs.(*serial).held.id
		s2.set(func() {
			s2.answer["Get Session Info"] = []byte{1, 4, 2, 2, 4, 0x11, 10, 1, 2, 3, 0, 0, 0, 0, 0, 0, 0x39, 0x30}
		})
		var ce *collect.Error
		if _, err := r.Resume(t.Context()); !errors.As(err, &ce) || ce.Class != collect.InUse || ce.By != "10.1.2.3" {
			t.Errorf("a port that somebody else has: %#v", err)
		}
		machine.FeedRX([]byte("mine"))
		untilSaid(t, "they keep it", func() bool { return said() == "mine" }, said, e2)
	})

	t.Run("a BMC that does not say whose the port is", func(t *testing.T) {
		t.Parallel()
		s, _ := port(t)
		s.set(func() { s.say["Get Payload Instance Info"] = types.CodeInvalidCommand })
		l := newLine(t, s.addr)
		term, err := New(nil).Serial(t.Context(), l.target(s), false)
		if err != nil {
			t.Fatal(err)
		}
		_, ended := listen(term)
		s2, _ := port(t)
		s2.set(func() { s2.say["Get Payload Instance Info"] = types.CodeInvalidCommand })
		theirs, err := New(nil).Serial(t.Context(), s2.target(), false)
		if err != nil {
			t.Fatal(err)
		}
		defer theirs.Close()
		l.lead(s2.addr)
		r := lose(t, term, ended)
		if _, err := r.Resume(t.Context()); collect.ClassOf(err) != collect.Busy {
			t.Errorf("it may be the session that broke: %v", err)
		}
		// After a session that says nothing would have been ended, it is somebody's.
		r.(*serial).busy = time.Now().Add(-2 * sessionQuiet)
		if _, err := r.Resume(t.Context()); collect.ClassOf(err) != collect.InUse {
			t.Errorf("it is not: %v", err)
		}
	})

	t.Run("a wrong password", func(t *testing.T) {
		_, _, _, term, _ := open(t)
		r := term.(*serial)
		r.t.Password = "changed"
		if _, err := r.Resume(t.Context()); collect.ClassOf(err) != collect.AuthFailed {
			t.Errorf("a BMC that refuses the account: %v", err)
		}
	})
}

// When something typed was sent is known before its packet can go out, and so before the BMC's answer to
// it: the later of the two says whether the keys arrived.
func TestSerialNotesKeysBeforeTheyGo(t *testing.T) {
	s := &serial{got: &meter{}}
	in, typing := io.Pipe()
	go io.WriteString(typing, "a")
	b := make([]byte, 8)
	if n, err := (keys{in, s}).Read(b); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	// Here the stream would send it, and the answer come at once.
	sent := s.sent.Load()
	s.got.at.Store(time.Now().UnixNano())
	time.Sleep(10 * time.Millisecond)
	if sent == 0 || s.sent.Load() != sent {
		t.Fatalf("noted at %d when the packet goes out, and at %d after", sent, s.sent.Load())
	}
	if err := s.gone(); strings.Contains(err.Error(), "keys were lost") {
		t.Errorf("keys that were answered: %v", err)
	}
}

// What was typed into a BMC that does not answer is said not to have arrived, and only then.
func TestSerialSaysWhatDidNotArrive(t *testing.T) {
	for _, typed := range []bool{false, true} {
		s, machine := port(t)
		l := newLine(t, s.addr)
		term, err := New(nil).Serial(t.Context(), l.target(s), false)
		if err != nil {
			t.Fatal(err)
		}
		_, ended := listen(term)
		io.WriteString(term, "a")
		until(t, "a key arrives", func() bool { return machine.TXString() == "a" })
		time.Sleep(300 * time.Millisecond)
		l.set(func() { l.cut = true })
		if typed {
			io.WriteString(term, "b")
			time.Sleep(100 * time.Millisecond)
		}
		term.(collect.Checker).Check()
		if err := ends(t, ended, 20*time.Second); strings.Contains(fmt.Sprint(err), "keys were lost") != typed {
			t.Errorf("typed %v: %v", typed, err)
		}
		term.Close()
	}
}
