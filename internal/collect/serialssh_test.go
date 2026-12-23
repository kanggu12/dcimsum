package collect

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// cli is the command line of a BMC as one of the makers has it: a banner, a prompt, one order
// that opens the port, and the keys that leave it. What is typed too soon is lost, as on some.
type cli struct {
	prompt, order, leave string

	out *io.PipeReader
	say *io.PipeWriter

	mu    sync.Mutex
	ready bool
	// port is what the machine behind the port was typed, and left counts how often the port was left.
	port bytes.Buffer
	line bytes.Buffer
	open bool
	left int
	shut int
	// refuses is what the BMC says in the place of opening the port.
	refuses string
}

func newCLI(prompt, order, leave string) *cli {
	c := &cli{prompt: prompt, order: order, leave: leave}
	c.out, c.say = io.Pipe()
	go func() {
		c.say.Write([]byte("Welcome to the BMC\r\n"))
		time.Sleep(150 * time.Millisecond)
		c.mu.Lock()
		c.ready = true
		// The console port of OpenBMC is the serial port itself.
		c.open = order == ""
		c.mu.Unlock()
		c.say.Write([]byte(prompt))
	}()
	return c
}

func (c *cli) Read(b []byte) (int, error) { return c.out.Read(b) }
func (c *cli) Write(b []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.ready {
		return len(b), nil
	}
	if c.open {
		if c.leave != "" && string(b) == c.leave {
			c.open, c.left = false, c.left+1
			return len(b), nil
		}
		c.port.Write(b)
		return len(b), nil
	}
	c.line.Write(b)
	if strings.HasSuffix(c.line.String(), "\r") {
		if strings.TrimSpace(c.line.String()) == c.order && c.refuses != "" {
			go c.say.Write([]byte(c.order + "\r\n" + c.refuses + "\r\n" + c.prompt))
		} else if strings.TrimSpace(c.line.String()) == c.order {
			c.open = true
			go c.say.Write([]byte("Connected.\r\nn1 login: "))
		} else {
			go c.say.Write([]byte("no such command: " + c.line.String()))
		}
		c.line.Reset()
	}
	return len(b), nil
}
func (*cli) Resize(int, int) error       { return errors.New("a port has no size") }
func (*cli) Break(context.Context) error { return nil }
func (c *cli) Close() error {
	c.mu.Lock()
	c.shut++
	c.mu.Unlock()
	return c.out.CloseWithError(io.ErrClosedPipe)
}
func (c *cli) opened() bool  { c.mu.Lock(); defer c.mu.Unlock(); return c.open }
func (c *cli) typed() string { c.mu.Lock(); defer c.mu.Unlock(); return c.port.String() }

// clis is the SSH side of BMCs that are played here.
type clis struct {
	*shells
	next func() *cli
	open []*cli
}

func (s *clis) Shell(ctx context.Context, t SSHTarget, keys HostKeys, size Size, old bool) (Terminal, error) {
	if _, err := s.shells.Shell(ctx, t, keys, size, old); err != nil {
		return nil, err
	}
	c := s.next()
	s.open = append(s.open, c)
	return c, nil
}

// until reads a terminal until it has printed a text.
func until(t *testing.T, term Terminal, want string) string {
	t.Helper()
	got := make(chan string, 1)
	var all strings.Builder
	go func() {
		b := make([]byte, 1024)
		for !strings.Contains(all.String(), want) {
			n, err := term.Read(b)
			all.Write(b[:n])
			if err != nil {
				all.WriteString(" (it ended: " + err.Error() + ")")
				break
			}
		}
		got <- all.String()
	}()
	select {
	case s := <-got:
		if !strings.Contains(s, want) {
			t.Fatalf("%q, and not %q", s, want)
		}
		return s
	case <-time.After(10 * time.Second):
		t.Fatalf("waiting for %q", want)
		return ""
	}
}

// A BMC behind a jump host has its serial port opened over its SSH, by the order of its maker.
func TestSerialOverSSH(t *testing.T) {
	for _, c := range []struct {
		vendor, recorded string
		cli              func() *cli
		port             int
		start            string
		// model is what the BMC says that it is.
		model string
	}{
		{"Dell", "", func() *cli { return newCLI("racadm>>", "console com2", "\x1bt") }, 22, "console com2", "16G Monolithic"},
		{"HPE", "Dell Inc.", func() *cli { return newCLI("hpiLO-> ", "start /system1/oemHPE_vsp1", "\x1b(") }, 22, "vsp1", "iLO 5"},
		// Nothing was read from it yet: the record says who made it.
		{"", "Lenovo", func() *cli { return newCLI("system> ", "console 1", "\x1b(") }, 22, "console 1", ""},
		{"OpenBMC", "Lenovo", func() *cli { return newCLI("n1 login: ", "", "") }, 2200, "", ""},
		// OpenBMC's own firmware names no maker, and that of a machine's maker names the maker.
		{"", "", func() *cli { return newCLI("n1 login: ", "", "") }, 2200, "", "OpenBmc"},
		{"Lenovo", "", func() *cli { return newCLI("n1 login: ", "", "") }, 2200, "", "OpenBmc"},
	} {
		t.Run(c.vendor+c.recorded+c.model, func(t *testing.T) {
			e, sh, se := newConsoleEnv(t)
			side := &clis{shells: sh, next: c.cli}
			e.m.ssh = side
			path := e.path("through", e.cred("jump", "ssh_password", "hop", "none", vault.Secret{Secret: "over"}))
			dev := e.device("n1", func(d *model.DeviceInput) {
				d.BMCAddress, d.BMCProtocol, d.BMCAccessPathID, d.RecordedManufacturer = ptr("192.0.2.20"), "auto", &path, c.recorded
			})
			e.give(dev, "bmc", e.cred("bmc", "bmc", "ops", "none", vault.Secret{Secret: "b4"}))
			for key, v := range map[string]string{"bmc.vendor": c.vendor, "bmc.model": c.model} {
				if v == "" {
					continue
				}
				e.sql("INSERT INTO runs (device_id, source, started_at, finished_at, outcome, duration_ms) VALUES (?, 'redfish', 1, 2, 'ok', 1)", dev)
				e.sql("INSERT INTO facts (device_id, key, value, source, run_id, observed_at, changed_at) SELECT device_id, ?, ?, 'redfish', max(id), 1, 1 FROM runs GROUP BY device_id", key, `"`+v+`"`)
			}
			term, account, err := e.m.Console(e.ctx, ConsoleAsk{Device: dev, Kind: ConsoleSerial, Size: Size{Cols: 80, Rows: 25}})
			if err != nil {
				t.Fatal(err)
			}
			if len(se.got) != 0 || account != "ops" {
				t.Errorf("as %q, and IPMI was asked %d times", account, len(se.got))
			}
			if g := sh.got[0]; g.Address != "192.0.2.20" || g.Port != c.port || len(g.Hops) != 1 || !sh.old[0] {
				t.Errorf("the BMC was asked at %+v", g)
			}
			if said := until(t, term, "n1 login: "); c.start != "" && !strings.Contains(said, "Connected.") {
				t.Errorf("the port was not opened: %q", said)
			}
			io.WriteString(term, "root")
			if err := term.Resize(200, 50); err != nil {
				t.Error(err)
			}
			bmc := side.open[0]
			if got := bmc.typed(); got != "root" {
				t.Errorf("the machine was typed %q", got)
			}

			// The connection to the BMC breaks: the port is opened again, on another.
			bmc.say.CloseWithError(errors.New("reset by peer"))
			if _, err := term.Read(make([]byte, 1)); ClassOf(err) != Unreachable {
				t.Fatalf("a connection that broke: %v", err)
			}
			again, err := term.(Resumer).Resume(e.ctx)
			if err != nil {
				t.Fatal(err)
			}
			term.Close()
			until(t, again, "n1 login: ")
			bmc = side.open[1]
			again.Close()
			// Left as the maker says, where nothing was typed on the line; and with nothing of it for the
			// machine.
			want := 1
			if c.start == "" {
				want = 0
			}
			if bmc.left != want || bmc.shut == 0 || bmc.typed() != "" {
				t.Errorf("left %d times, closed %d, and the machine was typed %q", bmc.left, bmc.shut, bmc.typed())
			}
		})
	}
}

// A BMC that does not open the port says why and is at its prompt again, which is no port to listen to; and one
// that closes it later has it opened once more.
func TestSerialOverSSHRefused(t *testing.T) {
	order, _ := serialOrderOf("Dell Inc.")
	for said, class := range map[string]string{"Serial console is already in use.": InUse, "ERROR: invalid command": Protocol} {
		bmc := newCLI("racadm>>", order.start, order.leave)
		bmc.refuses = said
		_, err := openSSHSerial(t.Context(), order, func(context.Context) (Terminal, error) { return bmc, nil })
		if ClassOf(err) != class || !strings.Contains(err.Error(), said) || bmc.shut == 0 {
			t.Errorf("%s: %v, closed %d times", said, err, bmc.shut)
		}
	}
	// An iLO is at its prompt with the port open, whether more comes on that line or not.
	ilo, _ := serialOrderOf("HPE")
	for _, said := range []string{"Starting virtual serial port.\r\nPress 'ESC (' to return to the CLI Session.", "Virtual Serial Port active: COM2"} {
		bmc := newCLI("</>hpiLO-> ", ilo.start, ilo.leave)
		bmc.refuses = said
		term, err := openSSHSerial(t.Context(), ilo, func(context.Context) (Terminal, error) { return bmc, nil })
		if err != nil {
			t.Fatalf("%s: %v", said, err)
		}
		until(t, term, said)
		go func() { time.Sleep(2 * promptQuiet); bmc.say.Write([]byte("n1 login: ")) }()
		until(t, term, "n1 login: ")
		term.Close()
	}
	// A machine that prints all the time, as one that starts does, has its port opened as soon as any other.
	busy := newCLI("racadm>>", order.start, order.leave)
	began := time.Now()
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			case <-time.After(100 * time.Millisecond):
				if busy.opened() {
					fmt.Fprintf(busy.say, "[%d] nvme0: I/O error\r\n", i)
				}
			}
		}
	}()
	term, err := openSSHSerial(t.Context(), order, func(context.Context) (Terminal, error) { return busy, nil })
	if took := time.Since(began); err != nil || took > promptQuiet+openWait+2*time.Second {
		t.Fatalf("to a machine that prints all the time: %v after %s", err, took)
	}
	until(t, term, "[9] ")
	term.Close()

	bmc := newCLI("racadm>>", order.start, order.leave)
	term, err = openSSHSerial(t.Context(), order, func(context.Context) (Terminal, error) { return bmc, nil })
	if err != nil {
		t.Fatal(err)
	}
	until(t, term, "login: ")
	go bmc.say.Write([]byte("\r\nracadm>>"))
	until(t, term, "racadm>>")
	if _, err := term.Read(make([]byte, 64)); ClassOf(err) != Unreachable {
		t.Errorf("back at its prompt: %v", err)
	}
	if _, ok := term.(Resumer); !ok {
		t.Error("the port cannot be opened again")
	}
}

// A BMC whose command line is at another port is asked there, for its own console and for the serial
// port, whatever its maker's usual one is.
func TestBMCSSHPortOnRecord(t *testing.T) {
	for _, vendor := range []string{"Dell Inc.", "OpenBMC"} {
		e, sh, _ := newConsoleEnv(t)
		e.m.ssh = &clis{shells: sh, next: func() *cli { return newCLI("racadm>>", "", "") }}
		dev := e.device("n1", func(d *model.DeviceInput) {
			d.BMCAddress, d.BMCProtocol, d.BMCSSHPort, d.RecordedManufacturer = ptr("192.0.2.20"), "auto", ptr(int64(10022)), vendor
		})
		e.give(dev, "bmc", e.cred("bmc", "bmc", "ops", "none", vault.Secret{Secret: "b4"}))
		for _, ask := range []ConsoleAsk{{Kind: ConsoleBMC}, {Kind: ConsoleSerial, Way: SerialSSH}} {
			ask.Device, ask.Size = dev, Size{Cols: 80, Rows: 25}
			term, _, err := e.m.Console(e.ctx, ask)
			if err != nil {
				t.Fatalf("%s, %s: %v", vendor, ask.Kind, err)
			}
			term.Close()
			if g := sh.got[len(sh.got)-1]; g.Address != "192.0.2.20" || g.Port != 10022 {
				t.Errorf("%s, %s: asked at %s port %d", vendor, ask.Kind, g.Address, g.Port)
			}
		}
	}
}

// The keys that leave iDRAC's port count on an empty line. In the middle of one nothing is typed: Enter
// may choose something in a menu of the firmware.
func TestSerialOverSSHLeavesNothingTyped(t *testing.T) {
	order, _ := serialOrderOf("Dell Inc.")
	bmc := newCLI("racadm>>", order.start, order.leave)
	term, err := openSSHSerial(t.Context(), order, func(context.Context) (Terminal, error) { return bmc, nil })
	if err != nil {
		t.Fatal(err)
	}
	until(t, term, "login: ")
	io.WriteString(term, "ro")
	term.Close()
	if bmc.typed() != "ro" || bmc.left != 0 || bmc.shut == 0 {
		t.Errorf("typed %q, left %d times, closed %d", bmc.typed(), bmc.left, bmc.shut)
	}
}

func TestSerialOrders(t *testing.T) {
	for maker, start := range map[string]string{
		"Dell": "console com2", "Dell Inc.": "console com2", "HPE": "start /system1/oemHPE_vsp1", "HP": "start /system1/oemHPE_vsp1", "Hewlett Packard Enterprise": "start /system1/oemHPE_vsp1",
		"Lenovo": "console 1", "LENOVO": "console 1",
	} {
		if o, ok := serialOrderOf("", maker); !ok || o.start != start || o.port != 22 {
			t.Errorf("%s: %+v", maker, o)
		}
	}
	if o, ok := serialOrderOf("OpenBMC", "Lenovo"); !ok || o.port != 2200 || o.start != "" {
		t.Errorf("OpenBMC on a Lenovo: %+v", o)
	}
	// Whose guide does not say it are not guessed at.
	for _, maker := range []string{"", "Supermicro", "Giga Computing", "Sharp", "ASUSTeK"} {
		if o, ok := serialOrderOf(maker); ok {
			t.Errorf("%q has %+v", maker, o)
		}
	}
}

// Which way a port is opened when nobody says one, and what is said where there is none.
func TestSerialWay(t *testing.T) {
	e, sh, se := newConsoleEnv(t)
	path := e.path("through", e.cred("jump", "ssh_password", "hop", "none", vault.Secret{Secret: "over"}))
	straight := e.device("n1", func(d *model.DeviceInput) {
		d.BMCAddress, d.BMCProtocol, d.RecordedManufacturer = ptr("192.0.2.20"), "auto", "Dell"
	})
	behind := e.device("n2", func(d *model.DeviceInput) {
		d.BMCAddress, d.BMCProtocol, d.BMCAccessPathID = ptr("192.0.2.21"), "auto", &path
	})
	cred := e.cred("bmc", "bmc", "ops", "none", vault.Secret{Secret: "b4"})
	e.give(straight, "bmc", cred)
	e.give(behind, "bmc", cred)
	if _, _, err := e.m.Console(e.ctx, ConsoleAsk{Device: straight, Kind: ConsoleSerial}); err != nil || len(se.got) != 1 || len(sh.got) != 0 {
		t.Errorf("a BMC reached straight: %v, %d over IPMI and %d over SSH", err, len(se.got), len(sh.got))
	}
	sh.err = Errorf(AuthFailed, "refused")
	for range AuthStrikes + 1 {
		if _, _, err := e.m.Console(e.ctx, ConsoleAsk{Device: straight, Kind: ConsoleSerial, Way: SerialSSH}); ClassOf(err) != AuthFailed {
			t.Errorf("asked for over SSH: %v", err)
		}
	}
	if e.m.isPaused(straight, cred, nil) {
		t.Error("a BMC that takes no SSH from the account has its credential paused")
	}
	if _, _, err := e.m.Console(e.ctx, ConsoleAsk{Device: behind, Kind: ConsoleSerial}); ClassOf(err) != SerialUnknown {
		t.Errorf("behind a jump host, of a maker nobody knows: %v", err)
	}
}
