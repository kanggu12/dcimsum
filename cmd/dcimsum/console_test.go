package main

import (
	"bytes"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"golang.org/x/term"

	"github.com/kanggu12/dcimsum/internal/api"
	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/example"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// pty is a terminal as a terminal emulator makes one: what is written to keys is typed in tty.
func pty(t *testing.T) (keys, tty *os.File) {
	t.Helper()
	keys, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Skip("no terminals here:", err)
	}
	t.Cleanup(func() { keys.Close() })
	if err := unix.IoctlSetPointerInt(int(keys.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(int(keys.Fd()), unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	if tty, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|unix.O_NOCTTY, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tty.Close() })
	if err := unix.IoctlSetWinsize(int(keys.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 33, Col: 101}); err != nil {
		t.Fatal(err)
	}
	return keys, tty
}

// paper is a writer that can be looked at while it is written to.
type paper struct {
	mu sync.Mutex
	b  bytes.Buffer
	// seen is everything.
	seen bytes.Buffer
}

func (p *paper) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.seen.Write(b)
	return p.b.Write(b)
}

// all is everything that was printed.
func (p *paper) all() string { p.mu.Lock(); defer p.mu.Unlock(); return p.seen.String() }

// wants waits until something was printed after what was waited for before.
func (p *paper) wants(t *testing.T, s string) {
	t.Helper()
	for range 2000 {
		p.mu.Lock()
		i := bytes.Index(p.b.Bytes(), []byte(s))
		if i >= 0 {
			p.b.Next(i + len(s))
			p.mu.Unlock()
			return
		}
		p.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	t.Fatalf("%q was not printed, but %q", s, p.b.String())
}

func exampleServer(t *testing.T) string {
	return serverFor(t, true, func(st *store.Store, v *vault.Vault, jm *jobs.Manager, ev *events.Broker, w *example.World) api.Collector {
		w.SetPace(time.Millisecond)
		m := collect.New(st, v, jm, ev, nil, nil, nil)
		m.SetStandin(w)
		return m
	})
}

// A console in a terminal, from the command to the end of it.
func TestConsoleCommand(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", exampleServer(t)); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"cn001"}, "needs a terminal"},
		{nil, "takes one device's name"},
		{[]string{"cn001", "--serial", "--bmc"}, "two different consoles"},
		{[]string{"cn001", "--force"}, "--force goes with --serial"},
		{[]string{"cn001", "--over", "ssh"}, "--over goes with --serial"},
		{[]string{"cn001", "--serial", "--over", "udp"}, "--over is ipmi or ssh"},
		{[]string{"--list", "cn001"}, "stand alone"},
		{[]string{"cn001", "--find", "panic"}, "go with --log"},
		{[]string{"cn001", "--log", "--serial"}, "--log opens no console"},
		{[]string{"cn001", "--log"}, "set cn001 --serial-log on begins with it"},
	} {
		if _, errs, code := cli(t, "", append([]string{"console"}, c.args...)...); code != 1 || !strings.Contains(errs, c.want) {
			t.Errorf("console %v: %d %s", c.args, code, errs)
		}
	}
	// begin runs the command in a terminal.
	begin := func(args ...string) (keys *os.File, shown, said *paper, done chan int, as func() bool) {
		keys, tty := pty(t)
		before, err := term.GetState(int(tty.Fd()))
		if err != nil {
			t.Fatal(err)
		}
		shown, said, done = &paper{}, &paper{}, make(chan int, 1)
		go func() { done <- run(append([]string{"console"}, args...), tty, shown, said) }()
		return keys, shown, said, done, func() bool {
			after, err := term.GetState(int(tty.Fd()))
			return err == nil && fmt.Sprint(*after) == fmt.Sprint(*before)
		}
	}
	ends := func(done chan int, want int) {
		t.Helper()
		select {
		case code := <-done:
			if code != want {
				t.Errorf("it ended with %d", code)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("it did not end")
		}
	}

	keys, shown, said, done, same := begin("cn001")
	said.wants(t, "[cn001, SSH, as admin.")
	shown.wants(t, ":~$ ")
	keys.WriteString("hostname\r")
	shown.wants(t, "\r\ncn001\r\n")
	// Another terminal of the same person has the keyboard at once, and it goes back and forth.
	out, _, _ := cli(t, "", "console", "--list")
	if !strings.Contains(out, "cn001") || !strings.Contains(out, "SSH") {
		t.Fatalf("the list: %s", out)
	}
	id := strings.Fields(strings.Split(out, "\n")[1])[0]
	keys2, shown2, said2, done2, _ := begin("--join", id)
	shown2.wants(t, "hostname")
	said.wants(t, "admin has the keyboard")
	keys.WriteString("~t")
	said.wants(t, "you have the keyboard")
	said2.wants(t, "admin has the keyboard")
	keys2.WriteString("~t")
	said2.wants(t, "you have the keyboard")
	keys2.WriteString("whoami\r")
	shown2.wants(t, "\r\nadmin\r\n")
	shown.wants(t, "\r\nadmin\r\n")
	keys.WriteString("\r~?")
	said.wants(t, "~d  leave it open and go")
	keys.WriteString("~d")
	said.wants(t, "console --join "+id)
	ends(done, 0)
	if !same() {
		t.Error("the terminal was not given back as it was")
	}
	keys2.WriteString("\r~~hi\r")
	shown2.wants(t, "~hi")
	keys2.WriteString("~.")
	said2.wants(t, "[ended]")
	ends(done2, 0)
	if out, errs, _ := cli(t, "", "console", "--list"); out != "" || !strings.Contains(errs, "0 consoles") {
		t.Errorf("after the end: %s %s", out, errs)
	}

	// One that the device ends, and the kinds that go through the BMC.
	keys, shown, said, done, _ = begin("cn001", "--bmc")
	said.wants(t, "[cn001, BMC, as admin.")
	shown.wants(t, "bmc> ")
	keys.WriteString("exit\r")
	said.wants(t, "the device ended the console")
	ends(done, 0)
	keys, _, said, done, _ = begin("cn001", "--serial", "--user", "lee")
	keys.WriteString("secret\r")
	said.wants(t, "[cn001, serial port over IPMI, as lee.")
	keys.WriteString("\r~.")
	ends(done, 0)
	_, _, said, done, _ = begin("--join", "no-such")
	said.wants(t, "no such console")
	ends(done, 1)
}

// relay passes connections on to a server, and cuts all there are when it is told to, or holds what
// goes through them back without a word, from the first moment on when nothing is on its way.
func relay(t *testing.T, to string) (address string, cut func(), hold func(bool)) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	var mu sync.Mutex
	var open []net.Conn
	var held atomic.Bool
	var last atomic.Int64
	pass := func(to, from net.Conn) {
		b := make([]byte, 32<<10)
		for {
			n, err := from.Read(b)
			for held.Load() {
				time.Sleep(5 * time.Millisecond)
			}
			if err != nil {
				to.Close()
				return
			}
			to.Write(b[:n])
			last.Store(time.Now().UnixNano())
		}
	}
	go func() {
		for {
			in, err := l.Accept()
			if err != nil {
				return
			}
			out, err := net.Dial("tcp", to)
			if err != nil {
				in.Close()
				continue
			}
			mu.Lock()
			open = append(open, in, out)
			mu.Unlock()
			go pass(in, out)
			go pass(out, in)
		}
	}()
	return "http://" + l.Addr().String(), func() {
			mu.Lock()
			defer mu.Unlock()
			for _, c := range open {
				c.Close()
			}
			open = nil
		}, func(on bool) {
			// The server says in a message of its own how much of what was typed it has. Held back with the
			// rest on a busy machine, it had what was typed before counted as lost too.
			for end := time.Now().Add(5 * time.Second); on && time.Since(time.Unix(0, last.Load())) < 300*time.Millisecond && time.Now().Before(end); {
				time.Sleep(10 * time.Millisecond)
			}
			held.Store(on)
		}
}

// A connection that is lost on the way is made again, and the console is where it was.
func TestConsoleCommandGoesOn(t *testing.T) {
	ownConfig(t)
	server := exampleServer(t)
	between, cut, hold := relay(t, strings.TrimPrefix(server, "http://"))
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", between); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	c, err := loadClient()
	if err != nil {
		t.Fatal(err)
	}
	dev, err := findDevice(c, "cn001")
	if err != nil {
		t.Fatal(err)
	}
	var got openConsole
	if _, err := c.do(http.MethodPost, fmt.Sprintf("/devices/%d/consoles", dev), map[string]any{"kind": "ssh"}, &got); err != nil {
		t.Fatal(err)
	}
	keys, tty := pty(t)
	was, _ := term.MakeRaw(int(tty.Fd()))
	defer term.Restore(int(tty.Fd()), was)
	shown, said, done := &paper{}, &paper{}, make(chan error, 1)
	a := &attached{c: c, id: got.ID, out: shown, say: said, size: func() (int, int) { return 100, 30 }, retry: 20 * time.Millisecond, patience: 10 * time.Second, quiet: 7 * time.Second}
	go func() { done <- a.run(t.Context(), tty) }()
	shown.wants(t, ":~$ ")
	keys.WriteString("echo before\r")
	shown.wants(t, "\r\nbefore\r\n")
	cut()
	said.wants(t, "trying again")
	shown.wants(t, "\x1bc")
	shown.wants(t, "echo before")
	keys.WriteString("echo after\r")
	shown.wants(t, "\r\nafter\r\n")
	// A line on which nothing comes through any more, and that does not say so. What was typed into it
	// is said to be lost, and is not carried out when the line comes back.
	hold(true)
	keys.WriteString("echo late\r")
	said.wants(t, "trying again")
	hold(false)
	shown.wants(t, "\x1bc")
	shown.wants(t, "echo after")
	said.wants(t, "10 characters were typed that the server did not get")
	keys.WriteString("echo there\r")
	shown.wants(t, "\r\nthere\r\n")
	if s := shown.all(); strings.Contains(s, "late") {
		t.Errorf("what was typed before the line was given up was carried out: %q", s)
	}
	keys.WriteString("exit\r")
	said.wants(t, "the device ended the console")
	if err := <-done; err != nil {
		t.Error(err)
	}
}

// What programs asked a terminal is taken out of what is shown again, and nothing else is.
func TestQuestions(t *testing.T) {
	for _, q := range []string{"\x05", "\x1bZ", "\x1b[c", "\x1b[0c", "\x1b[>c", "\x1b[=0c", "\x1b[5n", "\x1b[6n", "\x1b[?6n", "\x1b[?2004$p", "\x1b[4$p", "\x1b[x", "\x1b[?u", "\x1b[>q", "\x1b[>0q",
		"\x1b[14t", "\x1b[18t", "\x1b[21t", "\x1b[14;2t", "\x1b[16t", "\x1b[?1;1;0S", "\x1b_Gi=31,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\", "\x1b_Ga=q;\x1b\\", "\x1bP+q544e\x1b\\", "\x1bP$qm\x1b\\", "\x1b]11;?\x07", "\x1b]10;?\x1b\\", "\x1b]4;1;?\x07", "\x1b]52;c;?\x07"} {
		if got := termAsks.ReplaceAllString("a"+q+"b", ""); got != "ab" {
			t.Errorf("%q stays: %q", q, got)
		}
	}
	for _, s := range []string{"\x1b[0m", "\x1b[31;1mred\x1b[m", "\x1b[2J\x1b[H", "\x1b[?25l", "\x1b[?2004h", "\x1b[>4;1m", "\x1b[22;0;0t", "\x1b[8;24;80t", "\x1b]0;what?\x07", "\x1b]11;#000000\x07", "\x1b[>1u", "\x1b[3 q", "is it 5n or 6c?", "\x1b[3S", "\x1b_Ga=T,f=100;AAAA\x1b\\"} {
		if got := termAsks.ReplaceAllString(s, ""); got != s {
			t.Errorf("%q became %q", s, got)
		}
	}
}

func TestEscapes(t *testing.T) {
	for _, c := range []struct {
		typed []string
		pass  string
		order byte
	}{
		{[]string{"ls\r"}, "ls\r", 0},
		{[]string{"~."}, "", '.'},
		{[]string{"a~.b"}, "a~.b", 0},
		{[]string{"ls\r~", "d"}, "ls\r", 'd'},
		{[]string{"~~.x"}, "~.x", 0},
		{[]string{"~x"}, "~x", 0},
		{[]string{"\r", "~", "~", "~"}, "\r~~", 0},
	} {
		e, got, order := &escapes{fresh: true}, "", byte(0)
		for _, s := range c.typed {
			p, o := e.take([]byte(s))
			got, order = got+string(p), o
		}
		if got != c.pass || order != c.order {
			t.Errorf("%q: %q and %q, want %q and %q", c.typed, got, order, c.pass, c.order)
		}
	}
}
