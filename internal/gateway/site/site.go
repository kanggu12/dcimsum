package site

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	mrand "math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/bound"
	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/gateway"
	"github.com/kanggu12/dcimsum/internal/outbound"
)

// Options are how a gateway runs.
type Options struct {
	// Servers are the addresses that people open dcimsum at. With more than one the next is tried when one does not
	// answer; whichever it is, the server passes the connection on to the one that leads.
	Servers []string
	// Token gives the token. It is asked for at each try, so that one that was replaced in its file is taken.
	Token func() (string, error)
	// Accepted is told of a token once the server took it, nil for nobody.
	Accepted func(token string)
	// Linked is told of the server when there is a connection to it, and of "" when that ended, nil for nobody.
	Linked func(server string)
	// Allow are the networks that it goes to, none for the private ones.
	Allow []netip.Prefix
	// CA is the certificate of the authority that the server's was signed by, in PEM, beside those that the system has.
	CA string
	// Insecure lets a server be at http://, where whoever is on the way reads along.
	Insecure bool
	// Data is the folder for what is read while the line is cut, empty for memory alone.
	Data    string
	Version string
	Log     *slog.Logger
}

const (
	// connectTime is how long a server may take to let the gateway in. One that has just lost the one that led waits
	// for the next to answer, for 20 seconds at most.
	connectTime = 40 * time.Second
	// retryFirst and retryMost are the times between two tries, and refusedRetry is that after a token was refused.
	retryFirst   = time.Second
	retryMost    = 30 * time.Second
	refusedRetry = time.Minute
	// steady is how long a connection has to have lasted for the next try to come at once.
	steady = 30 * time.Second
	// tcpMost, udpMost, readsMost and namesMost are how many connections, readings and lookups go on at once. The server
	// keeps 2,000 connections over SSH at the most for the next reading, and the consoles and searches come to those. It
	// reads 512 BMCs and 512 devices over SNMP at once where somebody set it so. All but TCP waits for its turn, queueMost
	// of them.
	tcpMost   = 3000
	udpMost   = 1024
	readsMost = 1024
	namesMost = 64
	queueMost = 1000
)

// site is a gateway at work.
type site struct {
	o        Options
	policy   *Policy
	client   *http.Client
	instance string
	kept     *keptLog
	keep     *keeper
	hostKey  ssh.Signer
	// rooms are the places of each kind of channel, of which one takes one, and queue those of whatever waits for one.
	rooms map[string]chan struct{}
	queue chan struct{}
	// planning and handing are held by the plan that is taken and by the readings that are handed over.
	planning, handing sync.Mutex
	// ping and silent are gateway.PingEvery and gateway.SilentAfter, first is retryFirst and within connectTime; tests
	// shorten them.
	ping, silent, first, within time.Duration
	// wall is the clock of the machine; tests set it wrong.
	wall func() time.Time
}

// linkPath is where the server takes gateways, behind the address that people open it at.
const linkPath = "/api/v1/gateway/link"

// errRefused is for a server that does not know the token.
var errRefused = errors.New("the server does not take the token")

// CheckServer says what is wrong with the address of a server.
func CheckServer(address string, insecure bool) error {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return fmt.Errorf("%q is not the address of a server, like https://dcim.example.com", address)
	}
	if u.Scheme == "http" && !insecure {
		return fmt.Errorf("%s is not encrypted: whoever is on the way there reads the token, and with it stands between dcimsum and the devices. Give the https:// address, or --insecure for a network where nobody else is", address)
	}
	return nil
}

// Run connects to the server and connects again for as long as ctx lasts.
func Run(ctx context.Context, o Options) error {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	s, err := newSite(o)
	if err != nil {
		return err
	}
	defer s.kept.close()
	defer s.keep.close()
	go s.keep.run(ctx)
	if w := s.kept.state(); w.Waiting > 0 {
		o.Log.Info("there are readings from before that are not handed over yet", "readings", w.Waiting)
	}
	s.connect(ctx)
	return nil
}

func newSite(o Options) (*site, error) {
	if len(o.Servers) == 0 {
		return nil, errors.New("no server to connect to")
	}
	for _, a := range o.Servers {
		if err := CheckServer(a, o.Insecure); err != nil {
			return nil, err
		}
	}
	trust, err := outbound.Trust(o.CA, "")
	if err != nil {
		return nil, err
	}
	// The key says nothing of who this is, which the token does: it is made anew at each start.
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		return nil, err
	}
	id := make([]byte, 8)
	rand.Read(id)
	dir := ""
	if o.Data != "" {
		dir = filepath.Join(o.Data, "gateway")
	}
	kept, err := openLog(dir, o.Log)
	if err != nil {
		return nil, err
	}
	s := &site{o: o, policy: NewPolicy(o.Allow), instance: hex.EncodeToString(id), kept: kept, hostKey: signer, queue: make(chan struct{}, queueMost),
		rooms: map[string]chan struct{}{gateway.TCP: make(chan struct{}, tcpMost), gateway.UDP: make(chan struct{}, udpMost), gateway.Read: make(chan struct{}, readsMost), gateway.Lookup: make(chan struct{}, namesMost)},

		ping: gateway.PingEvery, silent: gateway.SilentAfter, first: retryFirst, within: connectTime, wall: time.Now,
		client: &http.Client{
			// The token goes to the server that was named and to no other.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Transport: &http.Transport{
				// Many networks have a proxy as their only way out.
				Proxy:               http.ProxyFromEnvironment,
				DialContext:         (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 10 * time.Second}).DialContext,
				TLSClientConfig:     trust,
				TLSHandshakeTimeout: 10 * time.Second,
			},
		}}
	s.keep = newKeeper(s.policy, kept, o.Log)
	return s, nil
}

// connect goes on connecting until ctx ends.
func (s *site) connect(ctx context.Context) {
	wait, next, said := s.first, 0, ""
	for ctx.Err() == nil {
		server := strings.TrimRight(strings.TrimSpace(s.o.Servers[next%len(s.o.Servers)]), "/")
		began := time.Now()
		linked, err := s.link(ctx, server)
		if ctx.Err() != nil {
			return
		}
		pause := wait
		switch {
		case linked && time.Since(began) > steady:
			// It was well until now, and is most often there again in a moment.
			wait, pause = s.first, s.first/2
			s.o.Log.Warn("the connection to the server ended; connecting again", "server", server, "why", err)
			said = ""
		case linked:
			s.o.Log.Warn("the connection to the server ended; connecting again", "server", server, "why", err)
			said = ""
			wait = min(wait*2, retryMost)
		default:
			// The same words once, and not for each try of a night.
			if err.Error() != said {
				s.o.Log.Warn("no connection to the server; trying again", "server", server, "why", err)
				said = err.Error()
			}
			next++
			wait = min(wait*2, retryMost)
			if errors.Is(err, errRefused) {
				// Its token was replaced or it was deleted: what it was told is not for it any more.
				s.keep.forget("the server does not take the token")
				pause = max(pause, refusedRetry)
			}
			if len(s.o.Servers) > 1 && next%len(s.o.Servers) != 0 {
				// The next one may be there.
				pause = s.first / 2
			}
		}
		// Not all gateways at the same moment, after a server that was started again.
		t := time.NewTimer(pause/2 + mrand.N(pause/2+1))
		select {
		case <-ctx.Done():
		case <-t.C:
		}
		t.Stop()
	}
}

// link connects once and serves the connection until it ends, and says whether there was one.
func (s *site) link(ctx context.Context, server string) (bool, error) {
	token, err := s.o.Token()
	if err != nil {
		return false, err
	}
	dctx, cancel := context.WithTimeout(ctx, s.within)
	defer cancel()
	c, res, err := websocket.Dial(dctx, server+linkPath, &websocket.DialOptions{HTTPClient: s.client, Subprotocols: []string{gateway.Protocol},
		HTTPHeader: http.Header{"Authorization": {"Bearer " + token}, "User-Agent": {"dcimsum-gateway/" + s.o.Version}}, CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return false, dialed(server, res, err)
	}
	defer c.CloseNow()
	if c.Subprotocol() != gateway.Protocol {
		return false, errors.New("the server speaks another way to gateways than this version; the two are of versions too far apart")
	}
	// It outlasts ctx by a moment: told to stop, the gateway says so to the server first.
	lctx, end := context.WithCancel(context.WithoutCancel(ctx))
	defer end()
	conn := websocket.NetConn(lctx, c, websocket.MessageBinary)
	defer conn.Close()
	stop := context.AfterFunc(dctx, func() { conn.Close() })
	cfg := &ssh.ServerConfig{NoClientAuth: true, ServerVersion: "SSH-2.0-dcimsum-gateway"}
	cfg.AddHostKey(s.hostKey)
	sc, chans, reqs, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		return false, fmt.Errorf("talking to the server: %w", err)
	}
	defer sc.Close()
	host, _ := os.Hostname()
	hello, _ := json.Marshal(gateway.Greeting{Instance: s.instance, Version: s.o.Version, Host: host, Networks: s.policy.Networks(), Now: s.wall().UnixMilli(), Uptime: uptime(), Stream: s.kept.stream, State: s.kept.state()})
	// The server asks and opens as soon as it has heard who this is.
	go s.answer(reqs)
	go s.serve(lctx, chans)
	ok, b, err := sc.SendRequest(gateway.Hello, true, hello)
	var w gateway.Welcome
	if err == nil && ok {
		err = json.Unmarshal(b, &w)
	}
	if err != nil || !ok {
		return false, fmt.Errorf("the server did not take the greeting: %w", errors.Join(err, errors.New("it ended the connection")))
	}
	if !stop() {
		return false, errors.New("the server took too long")
	}
	if s.o.Accepted != nil {
		s.o.Accepted(token)
	}
	s.keep.linked(true)
	defer s.keep.linked(false)
	if s.o.Linked != nil {
		s.o.Linked(server)
		defer s.o.Linked("")
	}
	s.o.Log.Info("connected to "+server+" as "+w.Gateway+", and goes to "+strings.Join(s.policy.Networks(), ", "), "server_version", w.Version)
	// Told to stop, it says so: the server need not wait to find out.
	defer context.AfterFunc(ctx, func() {
		bye := make(chan struct{})
		go func() {
			defer close(bye)
			_, _, _ = sc.SendRequest(gateway.Bye, true, nil)
		}()
		select {
		case <-bye:
		case <-time.After(time.Second):
		}
		sc.Close()
	})()
	gone := make(chan struct{})
	defer close(gone)
	silent := make(chan struct{})
	go s.watch(sc, gone, silent)
	err = sc.Wait()
	select {
	case <-silent:
		err = errors.New("the server did not answer any more")
	default:
	}
	if err == nil || errors.Is(err, io.EOF) {
		err = errors.New("it was closed there")
	}
	return true, err
}

// dialed is why a server did not let the gateway in, in words. The token is in none of them.
func dialed(server string, res *http.Response, err error) error {
	if res == nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		if errors.As(err, new(x509.UnknownAuthorityError)) {
			err = fmt.Errorf("%w; give the certificate of who signed it, or the server's own, with --ca-file", err)
		}
		return err
	}
	var p struct{ Detail, Code string }
	if res.Body != nil {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		_ = json.Unmarshal(b, &p)
	}
	switch {
	case res.StatusCode == http.StatusUnauthorized && p.Code == "unauthorized":
		// In the words of dcimsum. Something on the way may ask for a sign-in too, and says nothing of the token.
		return errRefused
	case res.StatusCode == http.StatusUpgradeRequired:
		// dcimsum says that this is a WebSocket. What is on the way made it look like something else.
		return errors.New("what is in front of dcimsum does not pass on WebSockets: the connection came to it as an ordinary request (426)")
	case res.StatusCode/100 == 3:
		return fmt.Errorf("the server sends on to %q: give that address", sentTo(server, res.Header.Get("Location")))
	case p.Detail != "":
		return fmt.Errorf("the server answers %d: %.300s", res.StatusCode, p.Detail)
	}
	return fmt.Errorf("the server answers %s; is dcimsum there, and does what is in front of it pass on WebSockets?", res.Status)
}

// sentTo is where a server sends on to, as the address to give in its place: without the page that was asked for.
func sentTo(server, location string) string {
	base, err := url.Parse(server)
	if err != nil {
		return location
	}
	to, err := base.Parse(location)
	if err != nil {
		return location
	}
	to.RawQuery, to.Fragment = "", ""
	return strings.TrimSuffix(strings.TrimSuffix(to.String(), linkPath), "/")
}

// watch asks now and then whether the server is there, and closes the connection when it is not.
func (s *site) watch(sc ssh.Conn, gone, silent chan struct{}) {
	t := time.NewTicker(s.ping)
	defer t.Stop()
	for {
		select {
		case <-gone:
			return
		case <-t.C:
		}
		got := make(chan struct{})
		go func() {
			defer close(got)
			_, _, _ = sc.SendRequest(gateway.Ping, true, nil)
		}()
		late := time.NewTimer(s.silent)
		select {
		case <-got:
		case <-gone:
		case <-late.C:
			close(silent)
			sc.Close()
			late.Stop()
			return
		}
		late.Stop()
	}
}

// answer answers what the server asks of the connection itself.
func (s *site) answer(reqs <-chan *ssh.Request) {
	for r := range reqs {
		switch r.Type {
		case gateway.Ping:
			b, _ := json.Marshal(s.kept.state())
			_ = r.Reply(true, b)
		case gateway.Did:
			var side collect.Side
			if json.Unmarshal(r.Payload, &side) == nil {
				s.keep.did(side, time.Now())
			}
			_ = r.Reply(true, nil)
		default:
			_ = r.Reply(false, nil)
		}
	}
}

// serve opens what the server asks for.
func (s *site) serve(ctx context.Context, chans <-chan ssh.NewChannel) {
	var all sync.WaitGroup
	defer all.Wait()
	for n := range chans {
		room := s.rooms[n.ChannelType()]
		select {
		case room <- struct{}{}:
		default:
			// A connection over TCP may stay for days, and whoever wants one is told; the others end in a moment.
			wait := room != nil && n.ChannelType() != gateway.TCP
			if wait {
				select {
				case s.queue <- struct{}{}:
				default:
					wait = false
				}
			}
			if room != nil && !wait {
				_ = n.Reject(ssh.ResourceShortage, gateway.Failed+": it has as many connections open as it takes")
				continue
			}
			if wait {
				all.Go(func() {
					select {
					case room <- struct{}{}:
						<-s.queue
						s.one(ctx, n, room)
					case <-ctx.Done():
						<-s.queue
					}
				})
				continue
			}
		}
		all.Go(func() { s.one(ctx, n, room) })
	}
}

// one opens one channel and gives back its place at the end.
func (s *site) one(ctx context.Context, n ssh.NewChannel, room chan struct{}) {
	if room != nil {
		defer func() { <-room }()
	}
	defer func() {
		// What a device answers may be anything, and a reader that stumbles over it ends that one reading.
		if p := recover(); p != nil {
			s.o.Log.Error("a connection ended on an internal fault", "kind", n.ChannelType(), "panic", p)
		}
	}()
	s.open(ctx, n)
}

func (s *site) open(ctx context.Context, n ssh.NewChannel) {
	switch n.ChannelType() {
	case gateway.TCP:
		s.tcp(ctx, n)
	case gateway.UDP:
		s.udp(ctx, n)
	case gateway.Lookup:
		s.lookup(ctx, n)
	case gateway.Read:
		s.read(ctx, n)
	case gateway.Plan:
		s.plan(n)
	case gateway.Kept:
		s.handOver(n)
	default:
		_ = n.Reject(ssh.UnknownChannelType, gateway.Failed+": this version does not know that")
	}
}

// refuse says why a connection was not opened.
func refuse(n ssh.NewChannel, err error) {
	reason, words := gateway.ReasonOf(err), err.Error()
	code := ssh.ConnectionFailed
	var denied *DeniedError
	if errors.As(err, &denied) {
		if code, reason, words = ssh.Prohibited, gateway.Denied, denied.Why; denied.Itself {
			reason = gateway.Itself
		}
	}
	_ = n.Reject(code, reason+": "+words)
}

// dial opens the connection that a channel is asked for with.
func (s *site) dial(ctx context.Context, n ssh.NewChannel, network string) net.Conn {
	host, port, err := gateway.OpenedTo(n.ExtraData())
	var c net.Conn
	if err == nil {
		c, err = s.policy.Dial(ctx, network, net.JoinHostPort(host, fmt.Sprint(port)))
	}
	if err != nil {
		s.o.Log.Debug("a connection was not opened", "network", network, "to", host, "error", err)
		refuse(n, err)
		return nil
	}
	return c
}

// tcp carries a TCP connection.
func (s *site) tcp(ctx context.Context, n ssh.NewChannel) {
	c := s.dial(ctx, n, "tcp")
	if c == nil {
		return
	}
	defer c.Close()
	ch, reqs, err := n.Accept()
	if err != nil {
		return
	}
	defer ch.Close()
	go func() {
		// They end when the server closes the channel, which nobody reads the device's answers from then.
		ssh.DiscardRequests(reqs)
		c.Close()
	}()
	defer context.AfterFunc(ctx, func() { c.Close() })()
	var both sync.WaitGroup
	both.Go(func() {
		_, _ = io.Copy(c, ch)
		// The server has said all it has to say, and the device may still answer.
		if t, ok := c.(*net.TCPConn); ok {
			_ = t.CloseWrite()
		}
	})
	both.Go(func() {
		_, _ = io.Copy(ch, c)
		_ = ch.CloseWrite()
	})
	both.Wait()
}

// udp carries the packets of a UDP socket.
func (s *site) udp(ctx context.Context, n ssh.NewChannel) {
	c := s.dial(ctx, n, "udp")
	if c == nil {
		return
	}
	defer c.Close()
	ch, reqs, err := n.Accept()
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	p := gateway.NewPackets(ch, c.RemoteAddr().String())
	defer p.Close()
	defer context.AfterFunc(ctx, func() { c.Close() })()
	var both sync.WaitGroup
	both.Go(func() {
		b := make([]byte, 65536)
		for {
			n, err := p.Read(b)
			if err != nil {
				// The server closed it.
				c.Close()
				return
			}
			// One that is not sent is lost, as any packet may be. That the port was refused is heard here too.
			if _, err := c.Write(b[:n]); err != nil && gateway.ReasonOf(err) == gateway.Refused {
				_ = p.TellRefused()
			}
		}
	})
	both.Go(func() {
		b := make([]byte, 65536)
		for {
			n, err := c.Read(b)
			if err != nil {
				if gateway.ReasonOf(err) == gateway.Refused {
					if p.TellRefused() == nil {
						continue
					}
				}
				p.Close()
				return
			}
			if _, err := p.Write(b[:n]); err != nil {
				return
			}
		}
	})
	both.Wait()
}

// lookup says which addresses a name has.
func (s *site) lookup(ctx context.Context, n ssh.NewChannel) {
	list, err := s.policy.Find(ctx, string(n.ExtraData()))
	if err != nil {
		refuse(n, err)
		return
	}
	ch, reqs, err := n.Accept()
	if err != nil {
		return
	}
	defer ch.Close()
	go ssh.DiscardRequests(reqs)
	_ = json.NewEncoder(ch).Encode(list)
	_ = ch.CloseWrite()
}

// asked reads what the server sends into v, of at most so many bytes and values: the server may be in someone else's hands
// too.
func asked(ch io.Reader, most, values int, v any) error {
	b, err := io.ReadAll(io.LimitReader(ch, int64(most)+1))
	if err != nil {
		return err
	}
	if len(b) > most || bound.Values(b, values+1) > values {
		return errors.New("the server asks for more than any place needs")
	}
	return json.Unmarshal(b, v)
}

// whileOpen is a context that ends with a channel.
func whileOpen(ctx context.Context, reqs <-chan *ssh.Request) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		// They end when the channel is closed.
		ssh.DiscardRequests(reqs)
		cancel()
	}()
	return ctx, cancel
}

// read makes a reading and sends back what came of it. The secret that came with the request is let go with it.
func (s *site) read(ctx context.Context, n ssh.NewChannel) {
	ch, reqs, err := n.Accept()
	if err != nil {
		return
	}
	defer ch.Close()
	ctx, cancel := whileOpen(ctx, reqs)
	defer cancel()
	var q gateway.ReadRequest
	if err := asked(ch, gateway.MaxRead, gateway.MaxReadValues, &q); err != nil {
		s.o.Log.Warn("a reading that the server asked for cannot be read", "error", err)
		return
	}
	ctx, stop := context.WithTimeout(ctx, max(time.Duration(q.WithinMS)*time.Millisecond, time.Second))
	defer stop()
	res, err := s.keep.once(ctx, &q)
	if err := gateway.SendAnswer(ch, res, err); err != nil && ctx.Err() == nil {
		s.o.Log.Debug("a reading could not be sent", "error", err)
	}
}

// plan takes what is to be gone on with while the line is cut.
func (s *site) plan(n ssh.NewChannel) {
	if !s.planning.TryLock() {
		_ = n.Reject(ssh.ResourceShortage, gateway.Failed+": it is being given one")
		return
	}
	defer s.planning.Unlock()
	ch, reqs, err := n.Accept()
	if err != nil {
		return
	}
	defer ch.Close()
	go ssh.DiscardRequests(reqs)
	var p collect.KeepPlan
	if err := asked(ch, gateway.MaxPlan, gateway.MaxPlanValues, &p); err != nil {
		s.o.Log.Warn("what is to be gone on with while the line is cut cannot be read", "error", err)
		return
	}
	s.keep.give(&p)
	_, _ = io.WriteString(ch, gateway.Taken)
	_ = ch.CloseWrite()
}

// handOver sends what was read while the line was cut, and lets go of what the server has.
func (s *site) handOver(n ssh.NewChannel) {
	if !s.handing.TryLock() {
		_ = n.Reject(ssh.ResourceShortage, gateway.Failed+": they are being handed over")
		return
	}
	defer s.handing.Unlock()
	ch, reqs, err := n.Accept()
	if err != nil {
		return
	}
	defer ch.Close()
	go ssh.DiscardRequests(reqs)
	list, sides := s.kept.list()
	head, _ := json.Marshal(gateway.KeptHead{Format: gateway.KeptFormat, Sides: sides})
	if gateway.WriteFrame(ch, head) != nil {
		return
	}
	heard := make(chan struct{})
	go func() {
		defer close(heard)
		for {
			b, err := gateway.ReadFrame(ch)
			if err != nil {
				return
			}
			var d gateway.Stored
			if json.Unmarshal(b, &d) == nil {
				s.kept.done(d.Numbers)
			}
		}
	}()
	for _, e := range list {
		b, err := s.kept.frame(e)
		if err != nil {
			// The others do not wait for it: until the last one is there the devices are not read.
			if !errors.Is(err, errLetGo) {
				s.o.Log.Warn("a reading of the time the line was cut cannot be handed over, and is left out", "device", e.Device, "error", err)
			}
			b = without(e)
		}
		if _, err := ch.Write(b); err != nil {
			return
		}
	}
	_ = ch.CloseWrite()
	<-heard
}
