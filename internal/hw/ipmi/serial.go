package ipmi

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bougou/go-ipmi/pkg/client"
	"github.com/bougou/go-ipmi/pkg/command/transport"
	"github.com/bougou/go-ipmi/pkg/types"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// portInstance is the serial port's number among a BMC's payloads of that type. They have one.
const portInstance = 1

// aliveEvery is how often the BMC of an open port is asked whether it is there. A port on which
// nothing is printed says nothing, and neither does a BMC that has lost its power.
const aliveEvery = 30 * time.Second

// maxAgain is how often in a minute the port is opened again after its stream failed.
const maxAgain = 10

// breakBit asks the BMC for a serial break, in the operation byte of a packet (IPMI 2.0,
// table 15-2).
const breakBit = 1 << 4

// Serial opens the machine's serial port over the LAN (Serial over LAN). A BMC has one session of
// it; force ends the one that is open. The BMC session lasts as long as the console does: the
// library asks it something every few seconds, without which a BMC ends a session that is quiet.
func (r *Reader) Serial(ctx context.Context, t collect.BMCTarget, force bool) (collect.Terminal, error) {
	host, port, err := where(t)
	if err != nil {
		return nil, err
	}
	// What the connection reads is counted, for unstick.
	got := new(atomic.Int64)
	// Most BMCs give the port to an administrator alone, as they come; some to an operator.
	c, suite, err := r.connectOver(ctx, t, host, port, pacedDialer{got: got}, types.PrivilegeLevelAdministrator, types.PrivilegeLevelOperator)
	if err != nil {
		return nil, err
	}
	closeBMC := func() {
		cctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
		defer cancel()
		if err := c.Close(cctx); err != nil {
			r.log.Warn("closing the IPMI session failed", "device", t.Name, "err", err)
		}
	}
	if err := activate(ctx, c, suite, force, lastNumber); err != nil {
		closeBMC()
		return nil, err
	}
	// The console has a context of its own, as ctx is only for the opening.
	life, end := context.WithCancel(context.Background())
	s := &serial{c: c, end: end, done: make(chan struct{}), fresh: make(chan *io.PipeWriter, 1), got: got}
	s.typed, s.typing = io.Pipe()
	s.shown, s.showing = io.Pipe()
	go s.feed()
	go func() {
		defer close(s.done)
		err := s.run(life, func(ctx context.Context, number uint8) error {
			return activate(ctx, c, suite, false, number)
		})
		s.showing.CloseWithError(err)
		s.typed.CloseWithError(err)
		// Given back to the BMC, or the next one is told that the port is in use.
		dctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
		if collect.ClassOf(err) != collect.InUse {
			_ = deactivate(dctx, c)
		}
		cancel()
		closeBMC()
		end()
	}()
	go s.watch(life, r.ask)
	go s.unstick(life, time.Second)
	return s, nil
}

// lostLine is shown where the BMC could not keep up and some of what the machine printed is missing.
const lostLine = "\r\n\x1b[0m[the BMC lost some of the output here]\r\n"

// run carries what is typed and printed until the console ends, and says why it did: io.EOF for a
// console that was closed. The library's stream ends when the BMC says that it lost some output,
// as many do while a machine starts and prints faster than they send, so the port is opened again
// and the console goes on. A break goes the same way: the library has no way to put one between
// the packets that its stream counts, and one with a wrong number would be taken for a repetition.
func (s *serial) run(life context.Context, open func(context.Context, uint8) error) error {
	var again []time.Time
	for {
		in, typing := io.Pipe()
		s.fresh <- typing
		ctx, stop := context.WithCancel(life)
		// A stream that is ended goes on reading what is typed until it is gone, and does not
		// send it: its way in is closed at once, so that what comes after waits for the next.
		halt := func() {
			stop()
			in.CloseWithError(errAgain)
		}
		s.mu.Lock()
		s.stop = halt
		if s.broke != nil {
			// Asked for while the port was being opened, when there was no stream to end for it.
			s.cut = true
			halt()
		}
		s.mu.Unlock()
		err := s.c.SOLStream(ctx, in, screen{s})
		stop()
		in.CloseWithError(errAgain)
		// One that nobody took is of no use any more.
		select {
		case <-s.fresh:
		default:
		}
		s.mu.Lock()
		broke, cut := s.broke, s.cut
		s.broke, s.cut = nil, false
		s.mu.Unlock()
		switch {
		case s.lost.Load():
			err = collect.Errorf(collect.Unreachable, "the BMC stopped answering")
		case life.Err() != nil || err == nil && !cut:
			err = io.EOF
		default:
			err = s.reopen(life, err, cut, broke, &again, open)
		}
		if broke != nil {
			broke <- err
		}
		if err != nil {
			return err
		}
	}
}

// errAgain is what the stream before hears when it is replaced.
var errAgain = errors.New("the serial port is opened again")

// reopen opens the port again after the stream ended with err, or was cut to send a break, which
// may have been given up since.
func (s *serial) reopen(life context.Context, err error, cut bool, broke chan error, again *[]time.Time, open func(context.Context, uint8) error) error {
	ended := func(err error) error {
		return &collect.Error{Class: collect.Unreachable, Detail: "the serial console ended", Err: errors.New(oneLine(err))}
	}
	ctx, cancel := context.WithTimeout(life, 2*closeTimeout)
	defer cancel()
	// The library has no kind for it, only the words.
	taken := err != nil && strings.Contains(err.Error(), "SOL deactivation")
	if !cut {
		// Not for ever: a BMC that fails each time is left alone.
		now := time.Now()
		*again = append(*again, now)
		if n := len(*again); n > maxAgain && now.Sub((*again)[n-1-maxAgain]) < time.Minute {
			return ended(err)
		}
	}
	if !taken {
		_ = deactivate(ctx, s.c)
	}
	// With a break to send, it is the packet before the stream's first.
	number := uint8(lastNumber)
	if broke != nil {
		number--
	}
	if oerr := open(ctx, number); oerr != nil {
		if collect.ClassOf(oerr) == collect.InUse {
			return collect.Errorf(collect.InUse, "another program took the serial port")
		}
		return ended(oerr)
	}
	if broke != nil {
		_, err := s.c.SOLPayload(ctx, &types.SOLPayloadRequest{SOLPayloadPacket: types.SOLPayloadPacket{SequenceNumber: lastNumber, ControlByte: breakBit}})
		if err != nil {
			return ended(err)
		}
		return nil
	}
	// What a machine printed before anyone looked is not missed, and nothing was lost when the
	// stream was cut from here.
	if cut || !s.said.Load() {
		return nil
	}
	if _, err := io.WriteString(s.showing, lostLine); err != nil {
		return io.EOF
	}
	return nil
}

// screen is what the stream writes to: the reader of the console, and a note that there was
// something.
type screen struct{ s *serial }

func (w screen) Write(b []byte) (int, error) {
	if len(b) > 0 {
		w.s.said.Store(true)
		w.s.moved.Store(true)
	}
	return w.s.showing.Write(b)
}

// feed hands what is typed to the stream there is.
func (s *serial) feed() {
	b := make([]byte, 4096)
	var to *io.PipeWriter
	for {
		n, err := s.typed.Read(b)
		if err != nil {
			return
		}
		for rest := b[:n]; len(rest) > 0; {
			if to == nil {
				select {
				case to = <-s.fresh:
				case <-s.done:
					return
				}
			}
			k, err := to.Write(rest)
			if k > 0 {
				// Each packet typed is answered, with nothing printed when the machine does not echo.
				s.moved.Store(true)
			}
			if rest = rest[k:]; err != nil {
				to = nil
			}
		}
	}
}

// deactivate gives the port back to the BMC, or takes it from the program that has it.
func deactivate(ctx context.Context, c *client.Client) error {
	_, err := c.DeactivatePayload(ctx, &transport.DeactivatePayloadRequest{PayloadType: types.PayloadTypeSOL, PayloadInstance: portInstance})
	return err
}

// activate asks for the serial port, and once more after ending the session that holds it when
// force is set. number is for greet.
func activate(ctx context.Context, c *client.Client, suite types.CipherSuiteID, force bool, number uint8) error {
	// Suite 1 has neither encryption nor a check of what is changed on the way, and a BMC refuses
	// to be asked for what the session has not got.
	guarded := suite != 1
	ask := func() error {
		_, err := c.ActivatePayload(ctx, &transport.ActivatePayloadRequest{
			PayloadType: types.PayloadTypeSOL, PayloadInstance: portInstance, EnableEncryption: guarded, EnableAuthentication: guarded,
		})
		return err
	}
	err := ask()
	if code(err) == types.CodeActivatePayloadAlreadyActive && force {
		if err := deactivate(ctx, c); err != nil {
			return &collect.Error{Class: collect.InUse, Detail: "the BMC did not end the session that has the serial port", Err: errors.New(oneLine(err))}
		}
		err = ask()
	}
	if err == nil {
		greet(ctx, c, number)
		return nil
	}
	switch code(err) {
	case types.CodeActivatePayloadAlreadyActive:
		return collect.Errorf(collect.InUse, "another program has the serial port open")
	case types.CodeActivatePayloadTypeDisabled:
		return collect.Errorf(collect.Unsupported, "Serial over LAN is turned off in this BMC")
	case types.CodeActivatePayloadActivationLimitReached:
		return collect.Errorf(collect.InUse, "the BMC has as many serial sessions open as it takes")
	case types.CodeInsufficientPrivilege:
		return collect.Errorf(collect.Permission, "the BMC does not let this account open the serial port")
	case types.CodeInvalidCommand, types.CodeInvalidCommandForLUN:
		return collect.Errorf(collect.Unsupported, "this BMC has no Serial over LAN")
	}
	if ctx.Err() != nil {
		return &collect.Error{Class: collect.Timeout, Detail: "the BMC did not open the serial port in time", Err: ctx.Err()}
	}
	return &collect.Error{Class: collect.Protocol, Detail: "the BMC did not open the serial port", Err: errors.New(oneLine(err))}
}

// greetTime is how long a BMC has to answer greet.
const greetTime = 2 * time.Second

// greet sends a packet with nothing in it, under the number that comes before the next packet's.
// The numbers of each session begin at 1, and a BMC that remembers the last one of the session
// before takes a first packet with the same number for a repetition: what was typed would be lost,
// and its answer, which counts the characters of the packet it remembers, would end the stream. A
// BMC that does not answer an empty packet loses nothing by it.
func greet(ctx context.Context, c *client.Client, number uint8) {
	ctx, cancel := context.WithTimeout(ctx, greetTime)
	defer cancel()
	_, _ = c.SOLPayload(ctx, &types.SOLPayloadRequest{SOLPayloadPacket: types.SOLPayloadPacket{SequenceNumber: number}})
}

// lastNumber is the last of the numbers that packets go under, after which comes 1 again: a packet
// with it is followed by the first of a stream.
const lastNumber = 15

// code is the completion code a BMC refused with, or 0 when it was something else.
func code(err error) types.CompletionCode {
	var re *types.ResponseError
	if errors.As(err, &re) {
		return re.CompletionCode()
	}
	return 0
}

// oneLine is an error's text on one line, as the pages show it.
func oneLine(err error) string { return strings.Join(strings.Fields(err.Error()), " ") }

// serial is an open serial port.
type serial struct {
	c   *client.Client
	end context.CancelFunc
	// typed and typing are the two ends of what is typed, shown and showing of what the port says.
	typed   *io.PipeReader
	typing  *io.PipeWriter
	shown   *io.PipeReader
	showing *io.PipeWriter
	// fresh has the way in of the stream that began last.
	fresh chan *io.PipeWriter
	once  sync.Once
	done  chan struct{}
	mu    sync.Mutex
	// stop ends the stream there is, cut says that it was ended to send a break, and broke is told
	// when that is sent.
	stop  context.CancelFunc
	cut   bool
	broke chan error
	// lost says that the BMC stopped answering, and said that the port has printed something.
	lost, said atomic.Bool
	// got counts the packets the connection read, and moved says that something was printed or
	// typed since unstick last looked.
	got   *atomic.Int64
	moved atomic.Bool
}

func (s *serial) Read(p []byte) (int, error)  { return s.shown.Read(p) }
func (s *serial) Write(p []byte) (int, error) { return s.typing.Write(p) }

// Resize does nothing: a serial port does not know how large the window is.
func (s *serial) Resize(int, int) error { return nil }

func (s *serial) Break(ctx context.Context) error {
	sent := make(chan error, 1)
	s.mu.Lock()
	if s.broke != nil {
		s.mu.Unlock()
		return collect.Errorf(collect.Busy, "a break is being sent")
	}
	s.broke = sent
	if s.stop != nil {
		s.cut = true
		s.stop()
	}
	s.mu.Unlock()
	select {
	case err := <-sent:
		return err
	case <-s.done:
		return io.ErrClosedPipe
	case <-ctx.Done():
		// Not taken yet, it is not sent: at some later time nobody would expect it.
		s.mu.Lock()
		if s.broke == sent {
			s.broke = nil
		}
		s.mu.Unlock()
		return ctx.Err()
	}
}

func (s *serial) Close() error {
	s.once.Do(func() {
		s.end()
		s.typing.Close()
		s.shown.CloseWithError(io.ErrClosedPipe)
	})
	// Waited for, so that the port is free again when the next one is opened.
	select {
	case <-s.done:
	case <-time.After(2 * closeTimeout):
	}
	return nil
}

// watch ends the console when the BMC has not answered twice.
func (s *serial) watch(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for silent := 0; ; {
		select {
		case <-ctx.Done():
			return
		case <-s.done:
			return
		case <-tick.C:
			if _, err := s.c.GetDeviceID(ctx); err == nil || code(err) != 0 {
				silent = 0
			} else if silent++; silent == 2 && ctx.Err() == nil {
				s.lost.Store(true)
				s.end()
				return
			}
		}
	}
}

// spinRate is how many packets a second may come while nothing is printed or typed before a stream
// is taken for one that goes round without moving. A BMC sends a packet for what a machine prints
// and an answer for what is typed; with neither, the library's question every ten seconds.
const spinRate = 100

// unstick ends a stream that went round without moving for two ticks in a row. While the packets
// of a BMC are lost, as when the network stops for a few seconds and a machine prints, the numbers
// of its packets go on; once they are more than half way round, the library takes the next packet
// that comes for one it has had already, and acknowledges that one again. A BMC that sends its
// packet once more for each such answer, as the library's own simulated one does, keeps the two at
// it thousands of times a second: nothing is printed, and the stream does not end. Opened again,
// the port goes on and says that some output is missing.
func (s *serial) unstick(ctx context.Context, tick time.Duration) {
	t := time.NewTicker(tick)
	defer t.Stop()
	before := s.got.Load()
	for still := 0; ; {
		select {
		case <-ctx.Done():
			return
		case <-s.done:
			return
		case <-t.C:
		}
		now := s.got.Load()
		// Swap also clears it, for the next tick.
		if s.moved.Swap(false) || now-before < int64(spinRate*tick/time.Second) {
			still = 0
		} else if still++; still == 2 {
			still = 0
			s.mu.Lock()
			// Not cut: the stream failed, and the port is opened again as after a loss.
			if s.stop != nil {
				s.stop()
			}
			s.mu.Unlock()
		}
		before = now
	}
}

// pacedDialer makes the connections that a console runs over, and counts what they read in got.
type pacedDialer struct{ got *atomic.Int64 }

func (d pacedDialer) Dial(network, address string) (net.Conn, error) {
	return d.DialContext(context.Background(), network, address)
}

func (d pacedDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	c, err := (&net.Dialer{}).DialContext(ctx, network, address)
	if err != nil {
		return nil, err
	}
	return &pacedConn{Conn: c, got: d.got}, nil
}

// pacedConn lets the library's stream end while the BMC goes on sending. The loop that receives
// for a stream looks whether it is to end only when nothing came for a fifth of a second, so a
// console on which a machine printed without a pause could not be closed, and one that had lost
// some output stood still until the machine was done. A read of that loop is told now and then
// that nothing came; what did come is there for the next one.
type pacedConn struct {
	net.Conn
	mu sync.Mutex
	// short says that the deadline set last is one of the loop's, and quiet when it was last told
	// that nothing came.
	short bool
	quiet time.Time
	// got counts the packets read, when it is not nil.
	got *atomic.Int64
}

// loopTick is how long the library's loop waits for a packet; an exchange waits longer.
const loopTick = 200 * time.Millisecond

func (c *pacedConn) SetReadDeadline(t time.Time) error {
	c.until(t)
	return c.Conn.SetReadDeadline(t)
}

// SetDeadline is what an exchange sets when no stream is open, as while the port is opened again.
// Without it the deadline of the stream before counted on: the exchange was told that nothing came,
// and a BMC that takes longer than a tick to answer was given up.
func (c *pacedConn) SetDeadline(t time.Time) error {
	c.until(t)
	return c.Conn.SetDeadline(t)
}

func (c *pacedConn) until(t time.Time) {
	c.mu.Lock()
	c.short = !t.IsZero() && time.Until(t) <= loopTick
	c.mu.Unlock()
}

func (c *pacedConn) Read(b []byte) (int, error) {
	c.mu.Lock()
	due := c.short && time.Since(c.quiet) > loopTick
	if due {
		c.quiet = time.Now()
	}
	c.mu.Unlock()
	if due {
		return 0, os.ErrDeadlineExceeded
	}
	n, err := c.Conn.Read(b)
	if n > 0 && c.got != nil {
		c.got.Add(1)
	}
	return n, err
}
