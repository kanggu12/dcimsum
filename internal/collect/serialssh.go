package collect

import (
	"context"
	"errors"
	"io"
	"regexp"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The ways to a machine's serial port through its BMC.
const (
	// SerialIPMI is IPMI's Serial over LAN, which every BMC with IPMI 2.0 is to have. It is UDP, which
	// no SSH host passes on.
	SerialIPMI = "ipmi"
	// SerialSSH is the BMC's own command line over SSH, where one order of its maker's opens the port.
	// It goes through jump hosts.
	SerialSSH = "ssh"
)

// SerialWay is the way to a device's serial port: the one asked for, or IPMI where the BMC is reached
// straight and SSH where there is a host in front of it.
func SerialWay(d *model.Device, asked string) string {
	switch {
	case asked != "":
		return asked
	case d.BMCAccessPathID != nil:
		return SerialSSH
	}
	return SerialIPMI
}

// serialOrder is how the BMCs of one maker pass the serial port on over SSH, as their maker's guide
// has it. Makers whose guide does not say it are not here: a guess would be typed into the BMC.
type serialOrder struct {
	maker string
	// made finds the maker in what a BMC, or the record, says of itself.
	made *regexp.Regexp
	port int
	// start is typed at the BMC's prompt. It is empty where the port of its own has the serial port
	// right away.
	start string
	// leave are the keys that go back to the prompt. fresh says that they count only on a line on which
	// nothing was typed.
	leave string
	fresh bool
}

// serialOrders are the makers known. OpenBMC comes first, as machines of the others may run it.
var serialOrders = []serialOrder{
	// OpenBMC, docs/console.md: the console is at a port of its own.
	{maker: "openbmc", made: regexp.MustCompile(`(?i)openbmc`), port: 2200},
	// iDRAC9 User's Guide, "SOL using SSH or Telnet protocol": console com2, and Enter, Esc, T to quit.
	{maker: "dell", made: regexp.MustCompile(`(?i)\bdell\b|idrac`), port: 22, start: "console com2", leave: "\x1bt", fresh: true},
	// HPE iLO Scripting and Command Line Guide, "Other commands", for iLO 5.
	{maker: "hpe", made: regexp.MustCompile(`(?i)^\s*hpe?\b|hewlett|\bilo\b`), port: 22, start: "start /system1/oemHPE_vsp1", leave: "\x1b("},
	// XClarity Controller, "Configuring serial-to-SSH redirection".
	{maker: "lenovo", made: regexp.MustCompile(`(?i)lenovo|xclarity`), port: 22, start: "console 1", leave: "\x1b("},
}

// serialOrderOf is how the BMC of one of these makers does it; the first name that is known counts.
func serialOrderOf(makers ...string) (serialOrder, bool) {
	for _, m := range makers {
		for _, o := range serialOrders {
			if m != "" && o.made.MatchString(m) {
				return o, true
			}
		}
	}
	return serialOrder{}, false
}

const (
	// promptWait is how long a BMC has to print the first of its prompt, and promptQuiet how long it
	// says nothing more once the prompt stands: what is typed sooner is lost on some.
	promptWait  = 8 * time.Second
	promptQuiet = 700 * time.Millisecond
	// leaveTime is how long the BMC has to take the keys that leave the port, before the connection
	// is closed.
	leaveTime = 300 * time.Millisecond
)

// sshSerial is a serial port behind the command line of a BMC. What the BMC says before the port is
// open is shown too: it is where a BMC says that the port is in use, or that it knows no such order.
type sshSerial struct {
	Terminal
	order serialOrder
	// again opens the BMC's command line once more.
	again func(context.Context) (Terminal, error)

	said chan []byte
	// rest is what was read and not yet given, and err the end, once said is closed.
	rest []byte
	err  error

	mu sync.Mutex
	// typed is the last key that went to the port.
	typed byte
	once  sync.Once
}

// openSSHSerial opens a serial port with the command line of a BMC, which again opens.
func openSSHSerial(ctx context.Context, order serialOrder, again func(context.Context) (Terminal, error)) (Terminal, error) {
	t, err := again(ctx)
	if err != nil {
		return nil, err
	}
	s := &sshSerial{Terminal: t, order: order, again: again, said: make(chan []byte, 256)}
	go s.pump()
	if order.start == "" {
		return s, nil
	}
	wait := time.NewTimer(promptWait)
	defer wait.Stop()
	for ready := false; !ready; {
		select {
		case b, ok := <-s.said:
			if !ok {
				t.Close()
				return nil, &Error{Class: Protocol, Detail: "the BMC closed its command line", Err: s.err}
			}
			s.rest = append(s.rest, b...)
			wait.Reset(promptQuiet)
		case <-wait.C:
			ready = true
		case <-ctx.Done():
			t.Close()
			return nil, &Error{Class: Timeout, Detail: "the BMC did not show its command line in time", Err: ctx.Err()}
		}
	}
	if _, err := io.WriteString(t, order.start+"\r"); err != nil {
		t.Close()
		return nil, &Error{Class: Unreachable, Detail: "the BMC closed the connection", Err: err}
	}
	// What was typed was for the BMC: the port's line is as nobody touched it.
	s.typed = '\r'
	return s, nil
}

// pump reads what the BMC says, so that its prompt can be waited for.
func (s *sshSerial) pump() {
	defer close(s.said)
	for {
		b := make([]byte, 4096)
		n, err := s.Terminal.Read(b)
		if n > 0 {
			s.said <- b[:n]
		}
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrClosedPipe) {
				// The machine behind the port goes on, and so does the console (Resume).
				err = &Error{Class: Unreachable, Detail: "the connection to the BMC was lost"}
			}
			s.err = err
			return
		}
	}
}

func (s *sshSerial) Read(p []byte) (int, error) {
	if len(s.rest) == 0 {
		b, ok := <-s.said
		if !ok {
			return 0, s.err
		}
		s.rest = b
	}
	n := copy(p, s.rest)
	s.rest = s.rest[n:]
	return n, nil
}

func (s *sshSerial) Write(p []byte) (int, error) {
	n, err := s.Terminal.Write(p)
	if n > 0 {
		s.mu.Lock()
		s.typed = p[n-1]
		s.mu.Unlock()
	}
	return n, err
}

// Resize does nothing: the port has no size, and a BMC may print to a changed one.
func (s *sshSerial) Resize(int, int) error { return nil }

// Close leaves the port as the maker says, and then the BMC: a port that is not left may be told to be
// in use for a while. Where the keys count on an empty line only they are typed on one only, as Enter
// may choose something in a menu of the firmware.
func (s *sshSerial) Close() error {
	s.once.Do(func() {
		s.mu.Lock()
		empty := s.typed == '\r'
		s.mu.Unlock()
		if s.order.leave != "" && (empty || !s.order.fresh) {
			if _, err := io.WriteString(s.Terminal, s.order.leave); err == nil {
				time.Sleep(leaveTime)
			}
		}
	})
	err := s.Terminal.Close()
	// The reader may be waiting to hand on what nobody reads any more.
	go func() {
		for range s.said {
		}
	}()
	return err
}

// Resume opens the port again after the connection to the BMC was lost.
func (s *sshSerial) Resume(ctx context.Context) (Terminal, error) {
	return openSSHSerial(ctx, s.order, s.again)
}
