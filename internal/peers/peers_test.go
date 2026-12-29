package peers

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/textproto"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

var quiet = slog.New(slog.DiscardHandler)

// board is what several servers tell each other on, as the database is.
type board struct {
	mu   sync.Mutex
	said []store.Told
	by   []int
	down atomic.Bool
	// held is the number of one that is not stored yet.
	held atomic.Int64
}

// seat is one server at it.
type seat struct {
	b     *board
	n     int
	alone atomic.Bool
	lost  chan struct{}
	// refused is how often it was not answered as the database was away, and begun how often it was told the
	// last number.
	refused, begun atomic.Int64
}

func (s *seat) Others() int {
	if s.alone.Load() {
		return 0
	}
	return 1
}
func (s *seat) Hearers() int          { return s.Others() }
func (s *seat) Lost() <-chan struct{} { return s.lost }

func (s *seat) Tell(_ context.Context, body string) error {
	if s.b.down.Load() {
		return errors.New("the database is away")
	}
	s.b.mu.Lock()
	defer s.b.mu.Unlock()
	s.b.said = append(s.b.said, store.Told{ID: int64(len(s.b.said) + 1), Body: body})
	s.b.by = append(s.b.by, s.n)
	return nil
}

func (s *seat) LastTold(context.Context) (int64, error) {
	if s.b.down.Load() {
		s.refused.Add(1)
		return 0, errors.New("the database is away")
	}
	s.b.mu.Lock()
	defer s.b.mu.Unlock()
	s.begun.Add(1)
	return int64(len(s.b.said)), nil
}

func (s *seat) Told(_ context.Context, since int64, also []int64) (out []store.Told, more bool, err error) {
	if s.b.down.Load() {
		s.refused.Add(1)
		return nil, false, errors.New("the database is away")
	}
	s.b.mu.Lock()
	defer s.b.mu.Unlock()
	for i, t := range s.b.said {
		if t.ID <= since && !slices.Contains(also, t.ID) || s.b.held.Load() == t.ID {
			continue
		}
		if s.b.by[i] == s.n {
			t.Body = ""
		}
		out = append(out, t)
	}
	return out, false, nil
}

// relays are two servers with their relays at work, and what a page at each is told.
func relays(t *testing.T) (b *board, seats [2]*seat, ev [2]*events.Broker, pages [2]<-chan events.Event) {
	t.Helper()
	b = &board{}
	ctx, cancel := context.WithCancel(context.Background())
	var done sync.WaitGroup
	for i := range 2 {
		seats[i] = &seat{b: b, n: i, lost: make(chan struct{}, 1)}
		ev[i] = events.New()
		page, stop := ev[i].Subscribe()
		t.Cleanup(stop)
		pages[i] = page
		r := NewRelay(seats[i], ev[i], quiet, nil)
		done.Add(1)
		go func() { defer done.Done(); r.Run(ctx) }()
	}
	t.Cleanup(func() { cancel(); done.Wait() })
	// Each has looked once what there is.
	time.Sleep(hearEvery + 100*time.Millisecond)
	return b, seats, ev, pages
}

func next(t *testing.T, page <-chan events.Event) events.Event {
	t.Helper()
	select {
	case e := <-page:
		return e
	case <-time.After(3 * time.Second):
		t.Fatal("the page was told nothing")
	}
	return events.Event{}
}

// more waits until a server has seen something once more.
func more(t *testing.T, what string, n *atomic.Int64) {
	t.Helper()
	before := n.Load()
	for end := time.Now().Add(15 * time.Second); n.Load() == before; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("a server never saw " + what)
		}
	}
}

// What happens at one server is told to the pages at the other, once and with all that is in it.
func TestRelay(t *testing.T) {
	b, _, ev, pages := relays(t)
	// That it was read stays with it, whatever comes after.
	ev[0].ReadDevice(7, true)
	ev[0].Changed("device", 7)
	ev[0].Publish(events.Event{Type: "job", ID: 3, Job: map[string]any{"id": 3, "state": "queued"}})
	ev[0].Publish(events.Event{Type: "job", ID: 3, Job: map[string]any{"id": 3, "state": "running"}})
	for range 4 {
		next(t, pages[0])
	}
	if e := next(t, pages[1]); e != (events.Event{Type: "changed", Entity: "device", ID: 7, Read: true}) {
		t.Errorf("%+v", e)
	}
	e := next(t, pages[1])
	sent, _ := json.Marshal(e)
	if string(sent) != `{"type":"job","id":3,"job":{"id":3,"state":"running"}}` {
		t.Errorf("the job as it goes to a page: %s", sent)
	}
	time.Sleep(2 * hearEvery)
	if len(pages[0]) != 0 || len(pages[1]) != 0 {
		t.Error("told again")
	}
	// It is not sent back and forth.
	if len(b.said) != 1 {
		t.Errorf("told %d times", len(b.said))
	}
}

// Many changes at once are told as one, and so is what could not be told while the database was away
// or what a server that is lost may not have told.
func TestRelayResync(t *testing.T) {
	b, seats, ev, pages := relays(t)
	for i := range tellMost + 5 {
		ev[0].Changed("cable", int64(i))
	}
	if e := next(t, pages[1]); e.Type != "resync" {
		t.Errorf("many: %+v", e)
	}
	b.down.Store(true)
	ev[0].Changed("rack", 1)
	time.Sleep(2 * tellEvery)
	b.down.Store(false)
	if e := next(t, pages[1]); e.Type != "resync" {
		t.Errorf("after it was away: %+v", e)
	}
	seats[1].lost <- struct{}{}
	if e := next(t, pages[1]); e.Type != "resync" {
		t.Errorf("a server is lost: %+v", e)
	}
	// Alone, nothing is written.
	seats[0].alone.Store(true)
	before := len(b.said)
	ev[0].Changed("rack", 2)
	time.Sleep(2 * tellEvery)
	if len(b.said) != before {
		t.Error("told with nobody there")
	}
}

// change is the next event of a page that is no resync: one comes by itself some seconds after a server
// has begun, which on a busy machine is in the middle of a test.
func change(t *testing.T, page <-chan events.Event) events.Event {
	t.Helper()
	e := next(t, page)
	for e.Type == "resync" {
		e = next(t, page)
	}
	return e
}

// Of two servers that tell something at once the one with the first number may be stored last, and it is
// read all the same, once.
func TestRelayLate(t *testing.T) {
	b, _, ev, pages := relays(t)
	b.held.Store(1)
	ev[0].Changed("rack", 1)
	time.Sleep(2 * tellEvery)
	ev[0].Changed("rack", 2)
	if e := change(t, pages[1]); e.ID != 2 {
		t.Errorf("%+v", e)
	}
	time.Sleep(hearEvery)
	b.held.Store(0)
	if e := change(t, pages[1]); e.ID != 1 {
		t.Errorf("%+v", e)
	}
	time.Sleep(3 * hearEvery)
	for len(pages[1]) > 0 {
		if e := <-pages[1]; e.Type != "resync" {
			t.Errorf("told again: %+v", e)
		}
	}
}

// A database that goes on from a copy which has not got everything gives out numbers again: what is
// told with them is read.
func TestRelayNumbersAgain(t *testing.T) {
	b, seats, ev, pages := relays(t)
	for i := range 5 {
		ev[0].Changed("rack", int64(i+1))
		change(t, pages[1])
	}
	b.down.Store(true)
	more(t, "that the database is away", &seats[1].refused)
	b.mu.Lock()
	b.said, b.by = b.said[:1], b.by[:1]
	b.mu.Unlock()
	b.down.Store(false)
	// The resync that comes by itself some seconds after a server has begun does not say that it looked.
	more(t, "where the numbers are now", &seats[1].begun)
	if e := next(t, pages[1]); e.Type != "resync" {
		t.Errorf("%+v", e)
	}
	ev[0].Changed("rack", 9)
	if e := change(t, pages[1]); e.ID != 9 {
		t.Errorf("%+v", e)
	}
}

// house is the list of the servers as one of them sees it.
type house struct {
	mu    sync.Mutex
	list  []model.Server
	leads bool
	// inPlace answers once this server's own work as the leader has begun.
	inPlace http.Handler
}

func (h *house) here(term int64) http.Handler {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.inPlace
}

func (h *house) Servers(context.Context) ([]model.Server, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]model.Server(nil), h.list...), nil
}

func (h *house) Term() (int64, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return 1, h.leads
}

func (h *house) Steady() bool { return true }

func (h *house) set(leads bool, list ...model.Server) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.leads, h.list = leads, list
}

func refuse(w http.ResponseWriter, detail string, away *model.Server) {
	w.WriteHeader(http.StatusServiceUnavailable)
	if away != nil {
		io.WriteString(w, "away: "+away.Address+": ")
	}
	io.WriteString(w, detail)
}

var key = []byte("a key that all of them have")

// leading is the server that leads: it answers with what it was asked, and echoes a WebSocket.
func leading(t *testing.T, base string) (address string) {
	t.Helper()
	h := &house{leads: true}
	f := NewForwarder(h, key, quiet, refuse)
	ts := httptest.NewServer(http.StripPrefix(base+"/api/v1", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		client, passed := f.Client(r)
		if r.URL.Path == "/ws" {
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				t.Error(err)
				return
			}
			for {
				k, b, err := c.Read(r.Context())
				if err != nil {
					return
				}
				c.Write(r.Context(), k, append([]byte(client+": "), b...))
			}
		}
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Request-ID", "the leader's")
		w.WriteHeader(http.StatusAccepted)
		fmt.Fprintf(w, "%s %s %s %q from %s %v, cookie %s", r.Method, r.URL.RequestURI(), r.Host, b, client, passed, r.Header.Get("Cookie"))
	})))
	t.Cleanup(ts.Close)
	return ts.URL + base
}

// other is a server that does not lead, and answers what is not passed on itself.
func other(t *testing.T, h *house) string {
	t.Helper()
	f := NewForwarder(h, key, quiet, refuse)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-ID", "its own")
		if !f.Forward(w, r, "203.0.113.9", 0, h.here) {
			io.WriteString(w, "done here")
		}
	}))
	t.Cleanup(ts.Close)
	return ts.URL
}

func ask(t *testing.T, method, url, body string, head ...string) (int, string, http.Header) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	req.Host = "dcim.example.com"
	req.Header.Set("Cookie", "a=b")
	for i := 0; i < len(head); i += 2 {
		req.Header.Set(head[i], head[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b), res.Header
}

// A request goes to the leader as it is, with where it came from, also under a path of its own.
func TestForward(t *testing.T) {
	for _, base := range []string{"", "/dcim"} {
		h := &house{}
		h.set(false, model.Server{ID: "b", Self: true}, model.Server{ID: "a", Name: "one", Address: leading(t, base), Alive: true, Leads: true})
		at := other(t, h)
		code, body, header := ask(t, "POST", at+"/devices/3/collect?x=a%2Fb", `{"a":1}`)
		if code != 202 || body != `POST /devices/3/collect?x=a%2Fb dcim.example.com "{\"a\":1}" from 203.0.113.9 true, cookie a=b` {
			t.Errorf("%d %s", code, body)
		}
		if ids := header.Values("X-Request-ID"); len(ids) != 1 || ids[0] != "the leader's" {
			t.Errorf("ids %v", ids)
		}
		// A query that the standard library cannot read goes there as it is, signed as it is.
		if _, body, _ := ask(t, "GET", at+"/backups?a;b&c=1", ""); !strings.HasPrefix(body, "GET /backups?a;b&c=1 ") || !strings.Contains(body, " true,") {
			t.Errorf("%s", body)
		}
		// A path with a slash written as %2F stays so.
		if _, body, _ := ask(t, "GET", at+"/backups/a%2Fb", ""); !strings.HasPrefix(body, "GET /backups/a%2Fb ") || !strings.Contains(body, " true,") {
			t.Errorf("%s", body)
		}
	}
}

// A console is a WebSocket through the server that passes it on.
func TestForwardWebSocket(t *testing.T) {
	h := &house{}
	h.set(false, model.Server{ID: "a", Address: leading(t, ""), Alive: true, Leads: true})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, other(t, h)+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	for _, line := range []string{"ls", "exit"} {
		if err := c.Write(ctx, websocket.MessageText, []byte(line)); err != nil {
			t.Fatal(err)
		}
		if _, b, err := c.Read(ctx); err != nil || string(b) != "203.0.113.9: "+line {
			t.Fatalf("%q %v", b, err)
		}
	}
}

// Nobody but another server says where a request came from.
func TestForgedClient(t *testing.T) {
	h := &house{}
	h.set(true)
	f := NewForwarder(h, key, quiet, refuse)
	r := httptest.NewRequest("GET", "/devices?limit=5", nil)
	now := fmt.Sprint(time.Now().UnixMilli())
	good := fmt.Sprintf("%x", f.sign("GET", "/devices?limit=5", "192.0.2.1", now))
	set := func(client, at, proof string) {
		r.Header.Set(clientHeader, client)
		r.Header.Set(timeHeader, at)
		r.Header.Set(proofHeader, proof)
	}
	if set("192.0.2.1", now, good); !same(f, r, "192.0.2.1") {
		t.Error("its own signature")
	}
	old := fmt.Sprint(time.Now().Add(-2 * time.Hour).UnixMilli())
	for name, h := range map[string][3]string{
		"no proof":       {"192.0.2.1", now, ""},
		"another client": {"192.0.2.2", now, good},
		"no hex":         {"192.0.2.1", now, "zz"},
		"an old one":     {"192.0.2.1", old, fmt.Sprintf("%x", f.sign("GET", "/devices?limit=5", "192.0.2.1", old))},
		"no time":        {"192.0.2.1", "x", fmt.Sprintf("%x", f.sign("GET", "/devices?limit=5", "192.0.2.1", "x"))},
	} {
		if set(h[0], h[1], h[2]); same(f, r, h[0]) {
			t.Errorf("%s is believed", name)
		}
	}
	set("192.0.2.1", now, good)
	r.URL.RawQuery = "limit=6"
	if same(f, r, "192.0.2.1") {
		t.Error("the signature of another request is believed")
	}
}

func same(f *Forwarder, r *http.Request, want string) bool {
	got, ok := f.Client(r)
	return ok && got == want
}

// While the leader is gone a request waits for the next one, which may be this server itself.
func TestForwardWaits(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	h := &house{}
	h.set(false, model.Server{ID: "a", Name: "one", Address: gone.URL, Alive: true, Leads: true})
	at := other(t, h)
	next := leading(t, "")
	time.AfterFunc(time.Second, func() { h.set(false, model.Server{ID: "c", Address: next, Alive: true, Leads: true}) })
	if code, body, _ := ask(t, "POST", at+"/power", `{"b":2}`); code != 202 || !strings.Contains(body, `{\"b\":2}`) {
		t.Errorf("%d %s", code, body)
	}
	h.set(false)
	time.Sleep(leaderKept)
	// What took the request does none of the leader's work, and what does it has its answer.
	time.AfterFunc(time.Second, func() { h.set(true, model.Server{ID: "b", Self: true, Alive: true, Leads: true}) })
	time.AfterFunc(2*time.Second, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.inPlace = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			fmt.Fprintf(w, "%s %s by the leader", r.URL.Path, b)
		})
	})
	if code, body, _ := ask(t, "POST", at+"/power", `{"b":2}`); code != 200 || body != `/power {"b":2} by the leader` {
		t.Errorf("%d %s", code, body)
	}
	// One that was passed here already does not go on to a third.
	h.set(false, model.Server{ID: "c", Address: next, Alive: true, Leads: true})
	time.Sleep(leaderKept)
	f := NewForwarder(h, key, quiet, refuse)
	now := fmt.Sprint(time.Now().UnixMilli())
	if code, body, _ := ask(t, "GET", at+"/x", "", clientHeader, "192.0.2.1", timeHeader, now, proofHeader, fmt.Sprintf("%x", f.sign("GET", "/x", "192.0.2.1", now))); code != 503 {
		t.Errorf("%d %s", code, body)
	}
	// Headers of someone else's making do not change where it goes.
	if code, body, _ := ask(t, "GET", at+"/x", "", clientHeader, "192.0.2.1", timeHeader, now, proofHeader, "00"); code != 202 || !strings.Contains(body, "from 203.0.113.9 true") {
		t.Errorf("%d %s", code, body)
	}
}

// A leader that ends closes the connections that wait for a request, and one may be on its way in one of
// them: what the leader had not begun goes to the next one, whole and once. What it had begun does not.
func TestForwardToOneThatEnds(t *testing.T) {
	next := leading(t, "")
	for name, c := range map[string]struct {
		says, body string
		want       int
	}{
		"nothing of it was begun": {"", `{"b":2}`, 202},
		"it was begun":            {"HTTP/1.1 102 Processing\r\n\r\n", `{"b":2}`, 503},
		// Too long to be held for another try.
		"a long one": {"", `{"b":"` + strings.Repeat("x", kept) + `"}`, 503},
	} {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		h := &house{}
		h.set(false, model.Server{ID: "a", Name: "one", Address: "http://" + l.Addr().String(), Alive: true, Leads: true})
		go func() {
			for {
				conn, err := l.Accept()
				if err != nil {
					return
				}
				if r, err := http.ReadRequest(bufio.NewReader(conn)); err == nil {
					io.Copy(io.Discard, r.Body)
				}
				io.WriteString(conn, c.says)
				h.set(false, model.Server{ID: "c", Address: next, Alive: true, Leads: true})
				conn.Close()
			}
		}()
		code, body, header := ask(t, "POST", other(t, h)+"/power", c.body)
		if code != c.want || c.want == 202 && !strings.Contains(body, `"{\"b\":2}"`) {
			t.Errorf("%s: %d %.200s", name, code, body)
		}
		// What tells that it was begun is for the servers alone.
		if header.Get("X-Request-ID") == "" && c.want == 202 {
			t.Errorf("%s: %v", name, header)
		}
		l.Close()
	}
}

// The leader says that it begins with what another server passed on, before anything else, also through what
// stands over the answer, which must not take that for it.
func TestBegins(t *testing.T) {
	h := &house{}
	h.set(true)
	f := NewForwarder(h, key, quiet, refuse)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f.Forward(over{w, t}, r, "192.0.2.1", 1, nil) {
			t.Error("it was passed on")
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer s.Close()
	for _, passed := range []bool{false, true} {
		var before []int
		r, _ := http.NewRequest("POST", s.URL+"/power", strings.NewReader("{}"))
		if passed {
			f.prove(r.Header, "POST", "/power", "192.0.2.1")
		}
		r = r.WithContext(httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{Got1xxResponse: func(code int, _ textproto.MIMEHeader) error {
			before = append(before, code)
			return nil
		}}))
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 202 || (len(before) == 1) != passed {
			t.Errorf("passed on %v: %d after %v", passed, res.StatusCode, before)
		}
	}
}

// over is a writer that keeps the status of an answer, as the one for the log does.
type over struct {
	http.ResponseWriter
	t *testing.T
}

func (o over) Unwrap() http.ResponseWriter { return o.ResponseWriter }
func (o over) WriteHeader(code int)        { o.t.Errorf("%d was taken for the answer", code) }

// A leader that is at work and cannot be reached from here is said to be so, and the wait for another
// one is not for nothing: there will be none.
func TestForwardUnreachable(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	h := &house{}
	at := other(t, h)
	beats := make(chan struct{})
	defer close(beats)
	go func() {
		for seen := int64(1); ; seen += 2000 {
			h.set(false, model.Server{ID: "a", Name: "one", Address: gone.URL, SeenAt: model.Millis(seen), Alive: true, Leads: true}, model.Server{ID: "b", Address: at, Self: true})
			select {
			case <-beats:
				return
			case <-time.After(200 * time.Millisecond):
			}
		}
	}()
	time.Sleep(50 * time.Millisecond)
	wait, every := leaderWait, watchEvery
	leaderWait, watchEvery = 2*time.Second, 100*time.Millisecond
	defer func() { leaderWait, watchEvery = wait, every }()
	if code, body, _ := ask(t, "POST", at+"/power", ""); code != 503 || !strings.HasPrefix(body, "away: "+gone.URL) {
		t.Errorf("%d %s", code, body)
	}
	// Known already, nobody waits for it.
	leaderWait = wait
	known := NewForwarder(h, key, quiet, refuse)
	ctx, stop := context.WithCancel(t.Context())
	watched := make(chan struct{})
	go func() { defer close(watched); known.Watch(ctx) }()
	time.Sleep(time.Second)
	w := httptest.NewRecorder()
	from := time.Now()
	if known.Forward(w, httptest.NewRequest("POST", "/power", nil), "203.0.113.9", 0, h.here); w.Code != 503 || time.Since(from) > time.Second {
		t.Errorf("%d %s after %v", w.Code, w.Body, time.Since(from))
	}
	stop()
	<-watched
	// Two that say they are at one address.
	alike := &house{}
	both := func(seen int64) {
		alike.set(false, model.Server{ID: "a", Name: "one", Address: "http://127.0.0.1:8740", SeenAt: model.Millis(seen), Alive: true, Leads: true}, model.Server{ID: "b", Address: "http://127.0.0.1:8740", Self: true})
	}
	both(1)
	time.AfterFunc(time.Second, func() { both(4001) })
	if code, body, _ := ask(t, "POST", other(t, alike)+"/power", ""); code != 503 || !strings.Contains(body, "--peer-url") {
		t.Errorf("%d %s", code, body)
	}
	// One that is gone and left its address to this one is waited out.
	both(1)
	next := leading(t, "")
	time.AfterFunc(time.Second, func() { alike.set(false, model.Server{ID: "c", Address: next, Alive: true, Leads: true}) })
	if code, body, _ := ask(t, "POST", other(t, alike)+"/power", ""); code != 202 {
		t.Errorf("%d %s", code, body)
	}
	both(1)
	f := NewForwarder(alike, key, quiet, refuse)
	if f.Reaches(t.Context(), model.Server{ID: "a", Address: "http://127.0.0.1:8740"}) || !f.Reaches(t.Context(), model.Server{ID: "c", Address: leading(t, "")}) {
		t.Error("who can be reached")
	}
}

// A machine that is off answers no try to connect. What is under way to it then goes to the next leader
// as well, whatever it asks for: nothing of it has gone out.
func TestForwardToAMachineThatIsOff(t *testing.T) {
	// A listener whose line is full takes no more connections and refuses none.
	full, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer full.Close()
	raw, err := full.(*net.TCPListener).SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	raw.Control(func(fd uintptr) { err = syscall.Listen(int(fd), 0) })
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		go func() {
			if c, err := net.DialTimeout("tcp", full.Addr().String(), 8*time.Second); err == nil {
				time.Sleep(8 * time.Second)
				c.Close()
			}
		}()
	}
	time.Sleep(200 * time.Millisecond)
	h := &house{}
	off := "http://" + full.Addr().String()
	h.set(false, model.Server{ID: "a", Name: "one", Address: off, Alive: true, Leads: true})
	at := other(t, h)
	next := leading(t, "")
	time.AfterFunc(1500*time.Millisecond, func() {
		h.set(false, model.Server{ID: "a", Name: "one", Address: off}, model.Server{ID: "c", Address: next, Alive: true, Leads: true})
	})
	if code, body, _ := ask(t, "POST", at+"/power", `{"b":2}`); code != 202 || !strings.Contains(body, `{\"b\":2}`) {
		t.Errorf("%d %s", code, body)
	}
}

// A leader that stands still takes the request and never answers. Once another leads, what only reads is
// asked of that one, and what could have done something is said to be cut off.
func TestForwardToOneThatStandsStill(t *testing.T) {
	still := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}))
	defer still.Close()
	next := leading(t, "")
	for method, want := range map[string]int{"GET": 202, "POST": 503} {
		h := &house{}
		h.set(false, model.Server{ID: "a", Name: "one", Address: still.URL, Alive: true, Leads: true})
		at := other(t, h)
		time.AfterFunc(2*time.Second, func() {
			h.set(false, model.Server{ID: "a", Name: "one", Address: still.URL}, model.Server{ID: "c", Address: next, Alive: true, Leads: true})
		})
		if code, body, _ := ask(t, method, at+"/power", ""); code != want {
			t.Errorf("%s: %d %s", method, code, body)
		}
	}
}

// Over TLS a server is known by the certificate it wrote down.
func TestForwardTLS(t *testing.T) {
	ts := httptest.NewTLSServer(http.StripPrefix("/api/v1", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "over TLS") })))
	defer ts.Close()
	h := &house{}
	at := other(t, h)
	h.set(false, model.Server{ID: "a", Address: ts.URL, Certificate: Fingerprint(ts.Certificate().Raw), Alive: true, Leads: true})
	if code, body, _ := ask(t, "GET", at+"/x", ""); code != 200 || body != "over TLS" {
		t.Errorf("%d %s", code, body)
	}
	h.set(false, model.Server{ID: "a", Address: ts.URL, Certificate: Fingerprint([]byte("another")), Alive: true, Leads: true})
	time.Sleep(leaderKept)
	wait := leaderWait
	leaderWait = 2 * time.Second
	defer func() { leaderWait = wait }()
	if code, body, _ := ask(t, "GET", at+"/x", ""); code != 503 {
		t.Errorf("another certificate: %d %s", code, body)
	}
}
