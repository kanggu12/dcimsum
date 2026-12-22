package peers

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/http/httputil"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Some of what the pages ask for only the leader can do: it holds the consoles, collects, and has the
// backups in its data folder. Another server that is asked for it passes the request on as it is, and
// the answer back, a stream or a WebSocket included. The leader sees who asks and lets them in or
// not, as with a request of its own.
//
// It needs to know one thing from the server between them, the address the request came from. That
// one signs it, with a key made of the installation's secret key, which all of its servers have.

// The headers a request has on its way between two servers.
const (
	clientHeader = "X-Dcimsum-Client"
	timeHeader   = "X-Dcimsum-Time"
	proofHeader  = "X-Dcimsum-Proof"
)

const (
	// fresh is how old a signature may be: the machines' clocks are seldom quite the same. All that one
	// says is where a request came from, and who has seen it has seen the cookie beside it as well.
	fresh = time.Hour
	// leaderKept is how long the answer to who leads is good for.
	leaderKept = time.Second
	// leaderDeaf is for how long a leader that does not answer has to go on saying in the database that it
	// is at work to be one that cannot be reached: one that is gone says nothing more.
	leaderDeaf = 5 * time.Second
	// passedWait is how long one that another server passed on waits while it seems to be for a third.
	passedWait = 3 * time.Second
	// reachWait is how long a server has to answer when it is asked only whether it does.
	reachWait = 1500 * time.Millisecond
)

// leaderWait is how long a request waits for a leader while there is none. Tests make it shorter.
var leaderWait = 20 * time.Second

// Lister is where the servers are read from.
type Lister interface {
	Servers(ctx context.Context) ([]model.Server, error)
	Term() (int64, bool)
	// Steady is whether one that is not alive in the list is gone: not while the database has just
	// come back, in which nobody could write that they are there.
	Steady() bool
}

// Forwarder passes requests on to the leader.
type Forwarder struct {
	m      Lister
	key    []byte
	log    *slog.Logger
	refuse Refuse

	mu     sync.Mutex
	leader model.Server
	// self is this server as the others know it, and there are those that are at work.
	self  model.Server
	there map[string]bool
	// lost is the id of a leader that Watch could not reach for a while.
	lost string
	at   time.Time
	// ways are the connections kept to each server, by its address and certificate.
	ways map[string]*http.Transport
}

// Refuse answers a request that could not be passed on. away is the server that does what it asks for
// and is at work, but cannot be reached from this one; nil when there is none, for the moment.
type Refuse func(w http.ResponseWriter, detail string, away *model.Server)

// NewForwarder makes a forwarder. key is one that all servers have, and refuse answers a request that
// could not be passed on.
func NewForwarder(m Lister, key []byte, log *slog.Logger, refuse Refuse) *Forwarder {
	return &Forwarder{m: m, key: key, log: log, refuse: refuse, ways: map[string]*http.Transport{}}
}

// Client is the address that a request came from, when another server passed it on.
func (f *Forwarder) Client(r *http.Request) (string, bool) {
	client, at, proof := r.Header.Get(clientHeader), r.Header.Get(timeHeader), r.Header.Get(proofHeader)
	if proof == "" {
		return "", false
	}
	ms, err := strconv.ParseInt(at, 10, 64)
	if d := time.Since(time.UnixMilli(ms)); err != nil || d > fresh || d < -fresh {
		return "", false
	}
	want := f.sign(r.Method, r.URL.RequestURI(), client, at)
	got, err := hex.DecodeString(proof)
	return client, err == nil && hmac.Equal(got, want)
}

// Passed is whether a request says that another server sent it, rightly or not: it is answered by this
// one and asked of no further one, or two whose clocks are far apart would ask each other for ever.
func Passed(r *http.Request) bool { return r.Header.Get(proofHeader) != "" }

// sign is the proof for a request: for what it asks, for whom and when, so that one that was seen on
// its way is of no use for anything else.
func (f *Forwarder) sign(method, uri, client, at string) []byte {
	h := hmac.New(sha256.New, f.key)
	for _, s := range []string{method, uri, client, at} {
		io.WriteString(h, strconv.Itoa(len(s))+":"+s)
	}
	return h.Sum(nil)
}

// find is who leads, asked anew when what is known is not of this moment.
func (f *Forwarder) find(ctx context.Context, again bool) (model.Server, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !again && time.Since(f.at) < leaderKept {
		return f.leader, f.leader.ID != ""
	}
	list, err := f.m.Servers(ctx)
	if err != nil {
		return f.leader, f.leader.ID != ""
	}
	f.leader, f.there, f.at = model.Server{}, map[string]bool{}, time.Now()
	for _, s := range list {
		f.there[s.ID] = s.Alive
		if s.Leads {
			f.leader = s
		}
		if s.Self {
			f.self = s
		}
	}
	return f.leader, f.leader.ID != ""
}

// errNoAnswer is for a leader that has begun nothing of the request, as when no connection to it could
// be made: it can go to the next one.
var errNoAnswer = errors.New("no connection")

// begin tells the server that passed a request here that it is being answered. One that ends takes no
// request any more and closes the connections that wait for one, and without this the other could not
// tell such a connection from one that broke in the middle of an order.
func begin(w http.ResponseWriter) {
	for {
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			break
		}
		// Those over it take what is written for the answer.
		w = u.Unwrap()
	}
	w.WriteHeader(http.StatusProcessing)
}

// kept is how much of a request is held to send it once more.
const kept = 1 << 20

// again gives the body of a request anew each time, and whether it can: not when it is longer than kept.
func again(body io.Reader) (from func() io.ReadCloser, can bool) {
	head, err := io.ReadAll(io.LimitReader(body, kept+1))
	if err != nil {
		// Who sends it has gone, or it breaks off: whoever reads it is told the same.
		body = failing{err}
	}
	return func() io.ReadCloser { return io.NopCloser(io.MultiReader(bytes.NewReader(head), body)) }, err == nil && len(head) <= kept
}

type failing struct{ err error }

func (f failing) Read([]byte) (int, error) { return 0, f.err }

// apart is a context without its values. The proxy asks to be told of what comes before an answer and
// sends it to the browser, which begin is not for.
type apart struct{ context.Context }

func (apart) Value(any) any { return nil }

// hearing sends a request and notes when the other server has begun it.
type hearing struct {
	http.RoundTripper
	begun *atomic.Bool
}

func (t hearing) RoundTrip(r *http.Request) (*http.Response, error) {
	outer := httptrace.ContextClientTrace(r.Context())
	return t.RoundTripper.RoundTrip(r.WithContext(httptrace.WithClientTrace(apart{r.Context()}, &httptrace.ClientTrace{
		GotConn: outer.GotConn,
		Got1xxResponse: func(int, textproto.MIMEHeader) error {
			t.begun.Store(true)
			return nil
		},
	})))
}

// errSilent ends what waits for a server that is gone without a word.
var errSilent = errors.New("the server is gone")

// whileThere calls end once a server has not said for a while that it is at work, or ctx ends. A
// connection to a machine that is off, or to a program that stands still, tells nothing of it. One that
// is stopped is there until the last of its answers.
func (f *Forwarder) whileThere(ctx context.Context, s model.Server, end context.CancelCauseFunc) {
	t := time.NewTicker(leaderKept)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if f.find(ctx, false); ctx.Err() != nil {
			return
		}
		f.mu.Lock()
		there := f.there[s.ID]
		f.mu.Unlock()
		if !there && f.m.Steady() {
			end(errSilent)
			return
		}
	}
}

// Forward answers a request with what the leader answers to it, and says whether it did. client is the
// address the request came from. It came to what this server does as the leader of a term, or with 0
// as none, and is answered there when that is still so. A server that became the leader while the
// request waited has something else in that one's place, which here gives once it is there.
func (f *Forwarder) Forward(w http.ResponseWriter, r *http.Request, client string, term int64, here func(term int64) http.Handler) bool {
	var body func() io.ReadCloser
	var twice bool
	var tried model.Server
	_, passed := f.Client(r)
	for end, anew := time.Now().Add(leaderWait), false; ; anew = true {
		if now, leads := f.m.Term(); leads {
			if body != nil {
				r.Body = body()
			}
			if now == term {
				if passed {
					begin(w)
				}
				return false
			}
			if h := here(now); h != nil {
				h.ServeHTTP(w, r)
				return true
			}
		}
		to, ok := f.find(r.Context(), anew)
		if ok && !to.Self {
			if passed {
				// The server that passed it here knows more than this one, or less: who leads is asked
				// anew for a moment, in which this one may find that it is itself.
				if !anew || time.Until(end) > leaderWait-passedWait {
					if anew && !sleep(r.Context(), 100*time.Millisecond) {
						return true
					}
					continue
				}
				f.refuse(w, "Another server has just taken this over. Try again.", nil)
				return true
			}
			own := f.own(r.Context(), to)
			if !own {
				if body == nil {
					body, twice = again(r.Body)
				}
				r.Body = body()
				err := f.pass(w, r, to, client, API, twice)
				if !errors.Is(err, errNoAnswer) {
					return true
				}
				f.log.Debug("the leader does not answer", "server", to.Name, "address", to.Address)
			}
			if tried.ID != to.ID {
				tried = to
			}
			// One that is gone may have left its address to this one, as containers do, and says nothing
			// more.
			if own && to.SeenAt-tried.SeenAt >= model.Millis(passedWait.Milliseconds()) {
				f.refuse(w, "The server "+to.Name+" does this, and the address it gives, "+to.Address+", is that of this server too. Each needs one of its own (--peer-url).", &to)
				return true
			}
			// One that is stopping takes no connections any more and leads until all it did has ended, so
			// this waits to the end, unless it is known already.
			over := time.Now().After(end)
			if f.known(to) || over && to.SeenAt-tried.SeenAt >= model.Millis(leaderDeaf.Milliseconds()) {
				f.refuse(w, "The server "+to.Name+" does this, and it cannot be reached from this one at "+to.Address+".", &to)
				return true
			}
		}
		if time.Now().After(end) {
			f.refuse(w, "No server has taken this over yet. Try again in a moment.", nil)
			return true
		}
		if !sleep(r.Context(), 250*time.Millisecond) {
			return true
		}
	}
}

// sleep waits for d, and says whether ctx is still good after it.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// Pass answers a request with what one server answers to it, and says whether it did: not where that
// one cannot be reached. root is what stands before the path of the request there, API for one of the
// API.
func (f *Forwarder) Pass(w http.ResponseWriter, r *http.Request, client string, to model.Server, root string) bool {
	return !f.own(r.Context(), to) && !errors.Is(f.pass(w, r, to, client, root, false), errNoAnswer)
}

// API is what stands before the paths of the API.
const API = "/api/v1"

// askWait is how long a server has for an answer that goes into one of this server's.
const askWait = 5 * time.Second

// Ask reads what one server answers to a GET of a path of the API, for the person or the program whose
// request r is.
func (f *Forwarder) Ask(ctx context.Context, r *http.Request, client string, to model.Server, path string, into any) error {
	ctx, cancel := context.WithTimeout(ctx, askWait)
	defer cancel()
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(to.Address, "/")+API+path, nil)
	if err != nil {
		return err
	}
	q.Host = r.Host
	for _, h := range []string{"Cookie", "Authorization"} {
		if v := r.Header.Values(h); len(v) > 0 {
			q.Header[h] = v
		}
	}
	f.prove(q.Header, http.MethodGet, path, client)
	res, err := f.way(to).RoundTrip(q)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New("it answers " + res.Status)
	}
	return json.NewDecoder(res.Body).Decode(into)
}

// prove puts the headers on a request that say where it came from.
func (f *Forwarder) prove(h http.Header, method, uri, client string) {
	at := strconv.FormatInt(time.Now().UnixMilli(), 10)
	h.Set(clientHeader, client)
	h.Set(timeHeader, at)
	h.Set(proofHeader, hex.EncodeToString(f.sign(method, uri, client, at)))
}

// pass sends a request to a server and its answer back. With begins the other one tells when it has begun
// the request, and one that it had not is as good as not sent.
func (f *Forwarder) pass(w http.ResponseWriter, r *http.Request, to model.Server, client, root string, begins bool) (failed error) {
	base, err := url.Parse(to.Address)
	if err != nil {
		return errNoAnswer
	}
	ctx, end := context.WithCancelCause(r.Context())
	defer end(nil)
	go f.whileThere(ctx, to, end)
	// Until there is a connection nothing of the request has gone out, however the wait for it ends: one
	// to a machine that is off is neither made nor refused.
	var connected, begun atomic.Bool
	mine := r.Context()
	r = r.WithContext(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }}))
	p := &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL.Scheme, p.Out.URL.Host = base.Scheme, base.Host
			p.Out.URL.Path = strings.TrimSuffix(base.Path, "/") + root + p.In.URL.Path
			if p.In.URL.RawPath != "" {
				p.Out.URL.RawPath = strings.TrimSuffix(base.EscapedPath(), "/") + root + p.In.URL.RawPath
			}
			// As it came: the proxy takes out what it cannot read, and the proof below is for all of it.
			p.Out.URL.RawQuery = p.In.URL.RawQuery
			// The name the browser knows, against which the leader holds where a request is from.
			p.Out.Host = p.In.Host
			// The path as the leader's API sees it.
			f.prove(p.Out.Header, p.In.Method, p.In.URL.RequestURI(), client)
		},
		Transport: hearing{f.way(to), &begun},
		// What comes is passed on at once: a console prints a letter at a time.
		FlushInterval: -1,
		ErrorLog:      slog.NewLogLogger(f.log.Handler(), slog.LevelDebug),
		// This server's own are on the answer already.
		ModifyResponse: func(res *http.Response) error {
			for k := range res.Header {
				w.Header().Del(k)
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			switch {
			case mine.Err() != nil:
				// Who asked has gone.
				failed = err
			case !connected.Load(), begins && !begun.Load() && ctx.Err() == nil,
				// What only reads can be asked of the next one.
				errors.Is(context.Cause(ctx), errSilent) && r.Method == http.MethodGet:
				failed = errNoAnswer
			case errors.Is(context.Cause(ctx), errSilent):
				failed = err
				f.refuse(w, "The server "+to.Name+" did this, and is gone. What it did until then is on its page.", nil)
			default:
				failed = err
				f.refuse(w, "The server "+to.Name+" does this, and the connection to it broke. What it did until then is on its page.", nil)
			}
		},
	}
	p.ServeHTTP(w, r)
	return failed
}

// own is whether a server gives this one's address as its own, as two do that each listen on
// 127.0.0.1 of their machines.
func (f *Forwarder) own(ctx context.Context, of model.Server) bool {
	f.find(ctx, false)
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.self.ID != of.ID && f.self.Address == of.Address
}

// Reaches is whether this server can connect to another at the address that one gives.
func (f *Forwarder) Reaches(ctx context.Context, to model.Server) bool {
	if f.own(ctx, to) {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, reachWait)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(to.Address, "/")+API+"/info", nil)
	if err != nil {
		return false
	}
	res, err := f.way(to).RoundTrip(r)
	if err != nil {
		return false
	}
	// It is there, whatever it says: one that is just starting has a 503.
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	res.Body.Close()
	return true
}

// Watch says in the log when the server that leads cannot be reached from this one, before someone
// finds out by what does not work, until ctx ends.
func (f *Forwarder) Watch(ctx context.Context) {
	t := time.NewTicker(watchEvery)
	defer t.Stop()
	said, missed := false, 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		to, ok := f.find(ctx, true)
		if !ok || to.Self || f.Reaches(ctx, to) {
			if said && ok && ctx.Err() == nil {
				f.log.Info("the server that leads can be reached from this one again", "server", to.Name, "address", to.Address)
				said = false
			}
			missed = 0
			f.lose("")
			continue
		}
		// Three times in a row: a leader that is ending takes no connections for up to a quarter of a
		// minute.
		if missed++; missed == 3 {
			f.lose(to.ID)
		}
		if missed == 3 && !said && ctx.Err() == nil {
			said = true
			f.log.Warn("the server that leads cannot be reached from this one, so what only that one does fails here: the servers have to reach each other at the addresses they give, which --peer-url sets", "server", to.Name, "address", to.Address)
		}
	}
}

// lose notes a leader that cannot be reached, and known is whether one is that.
func (f *Forwarder) lose(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lost = id
}

func (f *Forwarder) known(to model.Server) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lost != "" && f.lost == to.ID
}

// watchEvery is how often Watch looks. Tests make it shorter.
var watchEvery = 10 * time.Second

// way is the transport to a server.
func (f *Forwarder) way(to model.Server) *http.Transport {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := to.Address + " " + to.Certificate
	if t, ok := f.ways[k]; ok {
		return t
	}
	// Straight to it, whatever proxy the environment names for the devices' sake.
	t := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 3 * time.Second, KeepAlive: 10 * time.Second}).DialContext,
		TLSHandshakeTimeout: 5 * time.Second, MaxIdleConnsPerHost: 8, IdleConnTimeout: time.Minute,
	}
	if to.Certificate != "" {
		// The certificate is for the name people open, and not for this address. It is the right one
		// when it is the one the server wrote into the database.
		t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true, VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) == 0 || Fingerprint(raw[0]) != to.Certificate {
				return errors.New("the certificate is not the one the server said it has")
			}
			return nil
		}}
	}
	for old, o := range f.ways {
		// Servers come and go, as pods do.
		if len(f.ways) >= 16 {
			o.CloseIdleConnections()
			delete(f.ways, old)
		}
	}
	f.ways[k] = t
	return t
}

// Fingerprint is what a certificate is known by.
func Fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}
