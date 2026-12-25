package ipmi

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bougou/go-ipmi/pkg/client"
	"github.com/bougou/go-ipmi/pkg/command/app"
	"github.com/bougou/go-ipmi/pkg/command/transport"
	"github.com/bougou/go-ipmi/pkg/types"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// portInstance is the serial port's number among a BMC's payloads of that type. They have one.
const portInstance = 1

// aliveEvery is how often the BMC of an open port is asked whether it is there, and whose the port
// is. A port on which nothing is printed says nothing, and neither does a BMC that has lost its
// power, nor most BMCs when they give the port to somebody else.
const aliveEvery = 10 * time.Second

// askedNow is how long a BMC has to answer when somebody has just asked for the port again.
const askedNow = 4500 * time.Millisecond

// takeTime is how long whoever takes the port from a session has to open it.
const takeTime = time.Second

// sessionQuiet is how long a BMC keeps a session that says nothing (IPMI 2.0, 6.12.15: 60 seconds,
// 3 more or less), and with it the port the session holds.
const sessionQuiet = 75 * time.Second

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
	s := &serial{r: r, t: t, host: host, port: port, got: new(meter)}
	if err := s.signIn(ctx); err != nil {
		return nil, err
	}
	if err := activate(ctx, s.c, s.suite, force, lastNumber); err != nil {
		var ce *collect.Error
		if errors.As(err, &ce) && ce.Class == collect.InUse && !force {
			// Whose it is helps more than that it is in use: a colleague can be asked.
			ce.By = s.askFor(ctx, askedNow).by
		}
		s.closeBMC(closeTimeout)
		return nil, err
	}
	s.held = holderOf(ctx, s.c)
	s.begin()
	return s, nil
}

// signIn opens the session with the BMC that the port goes over.
func (s *serial) signIn(ctx context.Context) (err error) {
	// Most BMCs give the port to an administrator alone, as they come; some to an operator.
	s.c, s.suite, err = s.r.connectOver(ctx, s.t, s.host, s.port, pacedDialer{got: s.got, from: s.t.Gateway}, types.PrivilegeLevelAdministrator, types.PrivilegeLevelOperator)
	return err
}

// closeBMC ends the session with the BMC, which gives back the port it holds.
func (s *serial) closeBMC(most time.Duration) {
	cctx, cancel := context.WithTimeout(context.Background(), most)
	defer cancel()
	if err := s.c.Close(cctx); err != nil && !s.lost.Load() {
		s.r.log.Warn("closing the IPMI session failed", "device", s.t.Name, "err", err)
	}
}

// begin has the port, which is open, carry what is typed and printed.
func (s *serial) begin() {
	// The console has a context of its own, as the one that opened it is only for the opening.
	life, end := context.WithCancel(context.Background())
	s.end, s.done, s.fresh, s.look = end, make(chan struct{}), make(chan *io.PipeWriter, 1), make(chan struct{}, 1)
	s.typed, s.typing = io.Pipe()
	s.shown, s.showing = io.Pipe()
	go s.feed()
	go func() {
		defer close(s.done)
		err := s.run(life, func(ctx context.Context, number uint8) error {
			return activate(ctx, s.c, s.suite, false, number)
		})
		s.showing.CloseWithError(err)
		s.typed.CloseWithError(err)
		end()
		if s.lost.Load() {
			// Nobody hears it. Resume or Close ends the session, once the BMC is there again.
			return
		}
		// Given back to the BMC, or the next one is told that the port is in use; but never when it
		// is somebody else's by now, who would lose it.
		dctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
		if collect.ClassOf(err) != collect.InUse {
			if s.ask(dctx, s.c).who != others {
				_ = deactivate(dctx, s.c)
			}
		}
		cancel()
		s.closeBMC(closeTimeout)
	}()
	go s.watch(life, s.r.ask)
	go s.unstick(life, time.Second)
}

// Resume opens the port again after the BMC had stopped answering and the console ended for it. A
// BMC that was away for a moment only may still hold the port for the session that broke; that one
// is ended, but no other: a colleague who opened the port meanwhile keeps it, which is told with
// the class InUse. Busy is a port that may still be the broken session's: the BMC lets go of it by
// itself within a minute or so.
func (s *serial) Resume(ctx context.Context) (collect.Terminal, error) {
	n := &serial{r: s.r, t: s.t, host: s.host, port: s.port, got: new(meter)}
	if err := n.signIn(ctx); err != nil {
		return nil, err
	}
	// The session that broke is ended with its own keys, which nobody else has. A BMC that was
	// started anew does not know it, and does not answer.
	s.over.Do(func() { s.closeBMC(greetTime) })
	err := activate(ctx, n.c, n.suite, false, lastNumber)
	if collect.ClassOf(err) == collect.InUse {
		switch now := s.ask(ctx, n.c); now.who {
		case ours:
			if err = deactivate(ctx, n.c); err == nil || code(err) != 0 {
				err = activate(ctx, n.c, n.suite, false, lastNumber)
			}
		case others:
			err = errTaken(now.by)
		default:
			if s.busy.IsZero() {
				s.busy = time.Now()
			}
			if time.Since(s.busy) < sessionQuiet {
				err = collect.Errorf(collect.Busy, "the BMC still has a session on the serial port")
			}
		}
	}
	if err != nil {
		n.closeBMC(closeTimeout)
		return nil, err
	}
	n.held = holderOf(ctx, n.c)
	n.begin()
	return n, nil
}

// errTaken is the end of a console whose port somebody else took, from an address when the BMC says it.
func errTaken(by string) error {
	e := collect.Errorf(collect.InUse, "another program took the serial port")
	e.By = by
	return e
}

// holder is the session that has the port, as the BMC names it.
type holder struct {
	// id is the BMC's number of the session, 0 when it does not say.
	id uint32
	// from is the address and port its other end has, empty when the BMC does not say.
	from string
}

// holderOf is the session c, which has just opened the port, as the BMC names it.
func holderOf(ctx context.Context, c *client.Client) holder {
	i, err := c.GetPayloadInstanceInfo(ctx, types.PayloadTypeSOL, portInstance)
	if err != nil || i.SessionID == 0 {
		return holder{}
	}
	_, _, from := sessionOf(ctx, c, &app.GetSessionInfoRequest{SessionIndex: 0})
	return holder{id: i.SessionID, from: from}
}

// sessionOf asks whether the BMC has a session, and where its other end is; told says that it answered.
func sessionOf(ctx context.Context, c *client.Client, which *app.GetSessionInfoRequest) (told, live bool, from string) {
	i, err := c.GetSessionInfo(ctx, which)
	if err != nil {
		return false, false, ""
	}
	if i.UserID == 0 {
		return true, false, ""
	}
	if ip := i.RemoteConsoleIPAddr; len(ip) > 0 && !ip.IsUnspecified() {
		from = net.JoinHostPort(ip.String(), strconv.Itoa(int(i.RemoteConsolePort)))
	}
	return true, true, from
}

// Who has the port.
const (
	unknown = iota
	nobody
	ours
	others
)

// owner is what a BMC answers when it is asked who has the port.
type owner struct {
	who int
	// by is the address of others, when the BMC says it.
	by string
	// err is why it did not say, and silent that it did not answer at all.
	err    error
	silent bool
}

// ask asks the BMC, over a session with it, who has the port: the session it was opened with, no one,
// or somebody else. Get Payload Instance Info names the session that a payload is active on (IPMI 2.0,
// 24.5), which every BMC with a serial port over the LAN is to have. It is unknown when the BMC did
// not say when the port was opened either.
//
// Over another session than the one the port was opened with, the number alone may mislead: a BMC
// that was started anew counts from the beginning again, and the first colleague after that has the
// number that was ours. A session that is alive there and has its other end elsewhere is theirs.
func (s *serial) ask(ctx context.Context, c *client.Client) owner {
	i, err := c.GetPayloadInstanceInfo(ctx, types.PayloadTypeSOL, portInstance)
	switch {
	case err != nil:
		return owner{err: err, silent: code(err) == 0}
	case i.SessionID == 0 && s.held.id != 0:
		return owner{who: nobody}
	case i.SessionID == 0:
		return owner{}
	case i.SessionID == s.held.id && c == s.c:
		return owner{who: ours}
	}
	told, live, from := sessionOf(ctx, c, &app.GetSessionInfoRequest{SessionIndex: 0xff, SessionID: i.SessionID})
	if i.SessionID == s.held.id && (!live || from == "" || s.held.from == "" || from == s.held.from) {
		return owner{who: ours}
	}
	if told && !live {
		// A number that no session of the BMC has says nothing: of one that is gone, or made up.
		return owner{}
	}
	host, _, _ := net.SplitHostPort(from)
	if s.held.id == 0 {
		return owner{by: host}
	}
	return owner{who: others, by: host}
}

// lostLine is shown where the BMC could not keep up and some of what the machine printed is missing.
const lostLine = "\r\n\x1b[0m[the BMC lost some of the output here]\r\n"

// unheardLine is shown where the BMC did not take what was typed.
const unheardLine = "\r\n\x1b[0m[the BMC did not take what was typed last]\r\n"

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
		if s.lost.Load() || s.taken.Load() {
			// Found out while there was none.
			halt()
		}
		s.mu.Unlock()
		err := s.c.SOLStream(ctx, keys{in, s}, screen{s})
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
		case life.Err() != nil || err == nil && !cut:
			err = io.EOF
		case s.taken.Load():
			err = errTaken(s.by)
		case s.lost.Load():
			err = s.gone()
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

// gone is the end of a console whose BMC does not answer any more, with what became of the keys
// that were typed last: a BMC answers every packet it is sent, and none came after these.
func (s *serial) gone() error {
	s.lost.Store(true)
	if s.sent.Load() > s.got.at.Load() {
		return collect.Errorf(collect.Unreachable, "the BMC stopped answering, the last keys were lost")
	}
	return collect.Errorf(collect.Unreachable, "the BMC stopped answering")
}

// reopen opens the port again after the stream ended with err, or was cut to send a break, which
// may have been given up since. A port that somebody else has by now is left to them: most BMCs do
// not tell the one who had it, so whose it is is asked before anything is taken.
func (s *serial) reopen(life context.Context, err error, cut bool, broke chan error, again *[]time.Time, open func(context.Context, uint8) error) error {
	ended := func(err error) error {
		return &collect.Error{Class: collect.Unreachable, Detail: "the serial console ended", Err: errors.New(oneLine(err))}
	}
	ctx, cancel := context.WithTimeout(life, 2*closeTimeout)
	defer cancel()
	// silent tells whether it was for want of an answer that something failed.
	silent := func(err error) bool {
		return err != nil && life.Err() == nil && (ctx.Err() != nil || unanswered(err))
	}
	if !cut {
		// Not for ever: a BMC that fails each time is left alone.
		now := time.Now()
		*again = append(*again, now)
		if n := len(*again); n > maxAgain && now.Sub((*again)[n-1-maxAgain]) < time.Minute {
			return ended(err)
		}
	}
	// The library has no kind for it, only the words.
	told := err != nil && strings.Contains(err.Error(), "SOL deactivation")
	if told {
		// The BMC says that the port was taken from this session. Whoever did opens it next, and
		// is not to find it opened from here in between.
		select {
		case <-time.After(takeTime):
		case <-life.Done():
			return io.EOF
		}
	}
	now := s.ask(ctx, s.c)
	switch {
	case now.who == others:
		return errTaken(now.by)
	case now.silent && silent(now.err):
		return s.gone()
	case now.who == nobody, now.who == unknown && told:
	case now.who == unknown && !cut && unanswered(err):
		// The BMC answers, but not what is typed into the port, and does not say whose that is.
		// Opened without ending what is there, it tells one that somebody else has.
	default:
		if derr := deactivate(ctx, s.c); silent(derr) {
			return s.gone()
		}
	}
	// With a break to send, it is the packet before the stream's first.
	number := uint8(lastNumber)
	if broke != nil {
		number--
	}
	if oerr := open(ctx, number); oerr != nil {
		switch {
		case collect.ClassOf(oerr) == collect.InUse:
			return errTaken("")
		case life.Err() != nil:
			return io.EOF
		case collect.ClassOf(oerr) == collect.Timeout:
			return s.gone()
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
	line := lostLine
	switch {
	case cut:
		// Nothing was lost when the stream was cut from here.
		return nil
	case unanswered(err):
		line = unheardLine
	case !s.said.Load():
		// What a machine printed before anyone looked is not missed.
		return nil
	}
	if _, err := io.WriteString(s.showing, line); err != nil {
		return io.EOF
	}
	return nil
}

// unanswered tells whether a request failed because no answer came in time.
func unanswered(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout() || errors.Is(err, context.DeadlineExceeded) || err != nil && strings.Contains(err.Error(), "timeout")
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

// keys is what is typed, as a stream takes it to send. When it did is noted before the packet can go out:
// noted by feed, once its write was through, it came after the BMC's answer on a busy machine, and keys
// that had arrived were said to be lost.
type keys struct {
	*io.PipeReader
	s *serial
}

func (k keys) Read(p []byte) (int, error) {
	n, err := k.PipeReader.Read(p)
	if n > 0 {
		k.s.sent.Store(time.Now().UnixNano())
	}
	return n, err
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
		return collect.Errorf(collect.SerialOff, "Serial over LAN is turned off in this BMC")
	case types.CodeActivatePayloadActivationLimitReached:
		return collect.Errorf(collect.InUse, "the BMC has as many serial sessions open as it takes")
	case types.CodeInsufficientPrivilege:
		return collect.Errorf(collect.Permission, "the BMC does not let this account open the serial port")
	case types.CodeInvalidCommand, types.CodeInvalidCommandForLUN:
		return collect.Errorf(collect.Unsupported, "this BMC has no Serial over LAN")
	}
	if ctx.Err() != nil || unanswered(err) {
		return &collect.Error{Class: collect.Timeout, Detail: "the BMC did not open the serial port in time", Err: errors.New(oneLine(err))}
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
	// r, t, host and port are what the port is opened again with.
	r    *Reader
	t    collect.BMCTarget
	host string
	port int
	// c is the session with the BMC, over a cipher suite.
	c     *client.Client
	suite types.CipherSuiteID
	// held is that session as the BMC names it.
	held holder
	// busy is since when Resume finds the port in use without knowing by whom.
	busy time.Time
	end  context.CancelFunc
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
	// lost says that the BMC stopped answering, taken that somebody else has the port, and said that
	// it has printed something. by is who took it, written before taken is set.
	lost, taken, said atomic.Bool
	by                string
	// over ends the session with a BMC that stopped answering, once.
	over sync.Once
	// look has the BMC asked now.
	look chan struct{}
	// got is what the connection read, and moved says that something was printed or typed since
	// unstick last looked. sent is when something typed last went to the BMC.
	got   *meter
	moved atomic.Bool
	sent  atomic.Int64
}

// meter counts the packets a connection read, and when the last one came, in nanoseconds since 1970.
type meter struct{ n, at atomic.Int64 }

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
		return nil
	}
	if s.lost.Load() {
		// In case it is there again. Not waited for as long as another: it did not answer before.
		s.over.Do(func() { s.closeBMC(greetTime) })
	}
	return nil
}

// Check has the BMC asked now whether it is there, for somebody who has just asked for the port: one
// that was started anew answers nothing of a session it does not know, and would only be found out
// at the next look.
func (s *serial) Check() {
	select {
	case s.look <- struct{}{}:
	default:
	}
}

// watch asks whether the BMC is there and whose the port is, and ends the stream when it has not
// answered twice, or when it gave the port to somebody else.
func (s *serial) watch(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	// over ends the stream there is, for a reason that run looks at.
	over := func(why *atomic.Bool) {
		s.mu.Lock()
		defer s.mu.Unlock()
		why.Store(true)
		if s.stop != nil {
			s.stop()
		}
	}
	// again looks once more soon after a look that was not answered.
	again := time.NewTimer(time.Hour)
	defer again.Stop()
	for silent := 0; ; {
		asked, most := false, time.Duration(0)
		select {
		case <-ctx.Done():
			return
		case <-s.done:
			return
		case <-s.look:
			// Somebody waits for it.
			asked, most = true, askedNow
		case <-again.C:
		case <-tick.C:
		}
		now := s.askFor(ctx, most)
		switch {
		case ctx.Err() != nil:
			return
		case now.who == others:
			s.by = now.by
			over(&s.taken)
			return
		case !now.silent:
			silent = 0
		default:
			if silent++; silent == 2 || asked {
				over(&s.lost)
				return
			}
			again.Reset(min(every, time.Second))
		}
	}
}

// askFor is ask, with at most some time for the answer when most is given.
func (s *serial) askFor(ctx context.Context, most time.Duration) owner {
	if most > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, most)
		defer cancel()
	}
	return s.ask(ctx, s.c)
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
	before := s.got.n.Load()
	for still := 0; ; {
		select {
		case <-ctx.Done():
			return
		case <-s.done:
			return
		case <-t.C:
		}
		now := s.got.n.Load()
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
type pacedDialer struct {
	got *meter
	// from is the gateway they are made from, nil for here.
	from *collect.Gateway
}

func (d pacedDialer) Dial(network, address string) (net.Conn, error) {
	return d.DialContext(context.Background(), network, address)
}

func (d pacedDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	dial := (&net.Dialer{}).DialContext
	if d.from != nil {
		dial = d.from.Dial
	}
	c, err := dial(ctx, network, address)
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
	got *meter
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
		c.got.n.Add(1)
		c.got.at.Store(time.Now().UnixNano())
	}
	return n, err
}
