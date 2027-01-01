package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/kanggu12/dcimsum/internal/api"
	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/outbound"
	"github.com/kanggu12/dcimsum/internal/settings"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// Demo is the server of the demo: inside the browser of whoever looks at it, with the example in it and its
// visitor signed in. It is the server that everyone runs, without a port and without files; cmd/dcimsum-demo
// passes on what the pages ask.
type Demo struct {
	// Whole is closed once the weeks before are there, a while after the rest.
	Whole <-chan struct{}

	handler http.Handler
	turns   *turns
	// session is the visitor's cookie, which has no way into the browser's own.
	session atomic.Pointer[http.Cookie]
}

// Who the visitor of the demo is, for the sign-in page after they signed out; web/src/pages/Start.tsx fills it in.
const (
	DemoUser     = "visitor"
	DemoPassword = "try-dcimsum"
)

// What the database of the demo says of itself: when it was made, where it has times in its texts, and the visitor's
// session.
const (
	demoMadeMeta    = "demo.made_at"
	demoTextsMeta   = "demo.texts"
	demoSessionMeta = "demo.session"
)

// demoKey seals what is secret in the demo, where nothing is: it is in every browser that shows it.
var demoKey = base64.StdEncoding.EncodeToString([]byte("the demo has nothing to keep, no"))

// demoServer is the server on the database in a folder, which in a browser is a name and no folder.
func demoServer(ctx context.Context, data, code string, rest func(), log *slog.Logger, prepare func(*store.Store) error) (*store.Store, *core, error) {
	st, err := store.Open(ctx, filepath.Join(data, dbFile))
	if err != nil {
		return nil, nil, err
	}
	if err := prepare(st); err != nil {
		return nil, nil, err
	}
	v, err := vault.Load("", demoKey)
	if err != nil {
		return nil, nil, err
	}
	sc, err := settings.NewCache(ctx, st)
	if err != nil {
		return nil, nil, err
	}
	b := &base{
		c: &config.Config{Data: data, Demo: true}, st: st, v: v, sc: sc, ev: events.New(), log: log, code: code,
		codeUsed: func() {}, now: &current{}, limits: api.NewLimits(), rest: rest,
	}
	k, err := b.lead(ctx, 0)
	return st, k, err
}

// MakeDemo makes the database that the demo begins with, once for all its visitors: with the example in it, as
// after the first run, and no weeks before it, which are most of what it would weigh. data is an empty folder.
func MakeDemo(ctx context.Context, data string, log *slog.Logger) ([]byte, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	code := auth.SetupCode()
	st, k, err := demoServer(ctx, data, code, func() {}, log, func(*store.Store) error { return nil })
	if err != nil {
		return nil, err
	}
	defer st.Close()
	d := &Demo{handler: k.handler, turns: &turns{}}
	csrf := ""
	for _, step := range []struct {
		method, path string
		body         map[string]string
	}{
		{"POST", "/setup/admin", map[string]string{"code": code, "username": DemoUser, "password": DemoPassword}},
		{"PUT", "/setup/install", map[string]string{"name": "dcimsum", "timezone": "UTC"}},
		{"POST", "/setup/finish", map[string]string{"start": "example"}},
	} {
		body, _ := json.Marshal(step.body)
		r, err := http.NewRequestWithContext(ctx, step.method, "/api/v1"+step.path, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", csrf)
		w := &answer{header: http.Header{}}
		if d.ServeHTTP(w, r); w.status != http.StatusOK {
			return nil, fmt.Errorf("%s %s: %d %s", step.method, step.path, w.status, w.body.Bytes())
		}
		var me struct{ CSRF string }
		if json.Unmarshal(w.body.Bytes(), &me) == nil && me.CSRF != "" {
			csrf = me.CSRF
		}
	}
	// Nothing that works by itself stores anything more.
	stop()
	k.stop(context.Background())
	ctx = context.Background()
	if err := st.SpreadReads(ctx, 5*time.Minute); err != nil {
		return nil, err
	}
	// The size of the data was looked at before there was any.
	if err := st.MeasureStorage(ctx); err != nil {
		return nil, err
	}
	texts, err := st.TimedTexts(ctx)
	if err != nil {
		return nil, err
	}
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		if err := st.SetMeta(ctx, tx, demoSessionMeta, d.session.Load().Value); err != nil {
			return err
		}
		list, err := json.Marshal(texts)
		if err != nil {
			return err
		}
		if err := st.SetMeta(ctx, tx, demoTextsMeta, string(list)); err != nil {
			return err
		}
		return st.SetMeta(ctx, tx, demoMadeMeta, strconv.FormatInt(time.Now().UnixMilli(), 10))
	}); err != nil {
		return nil, err
	}
	out := filepath.Join(data, "demo.db")
	if err := st.Backup(ctx, out, store.Readings...); err != nil {
		return nil, err
	}
	return os.ReadFile(out)
}

// NewDemo starts the server of the demo on a database from MakeDemo, however long ago that was made: its times are
// moved to now. data is where the database is to be, and timezone the visitor's own.
func NewDemo(ctx context.Context, data string, database []byte, timezone string, log *slog.Logger) (*Demo, error) {
	if err := store.Put(filepath.Join(data, dbFile), database); err != nil {
		return nil, err
	}
	session := ""
	t := &turns{}
	st, k, err := demoServer(ctx, data, "", t.rest, log, func(st *store.Store) (err error) {
		if session, err = st.GetMeta(ctx, st.Read(), demoSessionMeta); err != nil {
			return err
		}
		return moveDemo(ctx, st, timezone, time.Now())
	})
	if err != nil {
		return nil, err
	}
	// The months of its bills are no times that move on: those that have gone by since it was made have one as well.
	if err := k.api.ExampleEnergy(ctx); err != nil {
		return nil, err
	}
	if err := k.api.ExampleReliability(ctx); err != nil {
		return nil, err
	}
	whole := make(chan struct{})
	d := &Demo{Whole: whole, handler: k.handler, turns: t}
	d.session.Store(&http.Cookie{Name: api.SessionCookie, Value: session})
	go func() {
		devices, _, err := st.ListDevices(ctx, st.Read(), store.DeviceFilter{})
		if err == nil {
			err = k.world.Fill(ctx, st, devices, time.Now())
		}
		if err == nil {
			err = k.api.ExamplePast(ctx)
		}
		if err != nil && ctx.Err() == nil {
			log.Error("making up the weeks before the example", "error", err)
		}
		// A graph that was drawn meanwhile has some of the weeks and not the others.
		k.api.ForgetGraphs()
		close(whole)
		rollPlaces(ctx, st, k.sc, log)
	}()
	return d, nil
}

// moveDemo has the demo's database be of now, in the visitor's time zone.
func moveDemo(ctx context.Context, st *store.Store, timezone string, now time.Time) error {
	meta, err := st.GetMeta(ctx, st.Read(), demoMadeMeta)
	if err != nil {
		return err
	}
	ms, err := strconv.ParseInt(meta, 10, 64)
	if err != nil {
		return fmt.Errorf("the demo's database does not say when it was made: %w", err)
	}
	list, err := st.GetMeta(ctx, st.Read(), demoTextsMeta)
	if err != nil {
		return err
	}
	var texts []store.TimedText
	if err := json.Unmarshal([]byte(list), &texts); err != nil {
		return err
	}
	zone, err := time.LoadLocation(timezone)
	if err != nil {
		zone, timezone = time.UTC, "UTC"
	}
	made := time.UnixMilli(ms).UTC()
	// The days in it were counted from the day it was made on, and are to be from the visitor's today.
	y, m, d := now.In(zone).Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	if err := st.MoveTimes(ctx, texts, now.Sub(made), int(today.Sub(made.Truncate(24*time.Hour))/(24*time.Hour))); err != nil {
		return err
	}
	return st.Write(ctx, func(tx *sql.Tx) error {
		value, _ := json.Marshal(timezone)
		return st.SetSetting(ctx, tx, "install.timezone", string(value), DemoUser)
	})
}

// turns shares the one thread that a browser gives the server between the pages and the making up of the weeks
// before, which has it only while no page waits for an answer.
type turns struct {
	asked atomic.Int64
	// since is when the thread was last let go of. One goroutine at a time works on the weeks before.
	since atomic.Int64
}

// turn is how long the weeks before are worked on in one go: what a page asks meanwhile is not even heard of.
const turn = 30 * time.Millisecond

// rest lets go of the thread where it is time to, or somebody waits.
func (t *turns) rest() {
	if t.asked.Load() == 0 && time.Now().UnixMilli()-t.since.Load() < turn.Milliseconds() {
		return
	}
	for {
		// Asleep: only when nothing is to be done does the browser hand over what the pages asked.
		time.Sleep(time.Millisecond)
		if t.asked.Load() == 0 {
			t.since.Store(time.Now().UnixMilli())
			return
		}
	}
}

// ServeHTTP answers what a page asks, as the visitor.
func (d *Demo) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A stream of events or of a console has no end to wait for.
	if r.Header.Get("Upgrade") == "" && r.Header.Get("Accept") != "text/event-stream" {
		d.turns.asked.Add(1)
		defer d.turns.asked.Add(-1)
	}
	if c := d.session.Load(); c != nil {
		r.AddCookie(c)
	}
	ctx, wanted := outbound.Watch(r.Context())
	d.handler.ServeHTTP(&reply{ResponseWriter: w, d: d, asks: r.Method == http.MethodPost, wanted: wanted}, r.WithContext(ctx))
}

// reply is an answer on its way to the page. It keeps the session's cookie in the place of the browser, and where
// the network was wanted and something failed for it, it says that this is the demo, whatever the operation makes
// of an address that is not reached. So nothing has a list of what is not in the demo.
type reply struct {
	http.ResponseWriter
	d *Demo
	// asks is a request to do something that stores nothing when it answers with a 200, as a test does.
	asks      bool
	wanted    func() bool
	sent, not bool
}

func (a *reply) WriteHeader(status int) {
	if !a.sent {
		a.sent = true
		if a.wanted() && (status >= 400 || a.asks && status == http.StatusOK) {
			p := api.NotInDemo()
			body, _ := json.Marshal(p)
			a.not = true
			a.Header().Set("Content-Type", "application/problem+json")
			a.Header().Del("Content-Length")
			a.ResponseWriter.WriteHeader(p.Status)
			_, _ = a.ResponseWriter.Write(body)
			return
		}
		for _, line := range a.Header().Values("Set-Cookie") {
			c, err := http.ParseSetCookie(line)
			if err != nil || c.Name != api.SessionCookie {
				continue
			}
			if c.MaxAge < 0 || c.Value == "" {
				a.d.session.Store(nil)
			} else {
				a.d.session.Store(&http.Cookie{Name: c.Name, Value: c.Value})
			}
		}
		a.Header().Del("Set-Cookie")
	}
	a.ResponseWriter.WriteHeader(status)
}

func (a *reply) Write(b []byte) (int, error) {
	if !a.sent {
		a.WriteHeader(http.StatusOK)
	}
	if a.not {
		return len(b), nil
	}
	return a.ResponseWriter.Write(b)
}

// Unwrap and Flush let the stream of events through, as statusRecorder does.
func (a *reply) Unwrap() http.ResponseWriter { return a.ResponseWriter }

func (a *reply) Flush() {
	if f, ok := a.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// answer takes the answer to a request of the demo's own.
type answer struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (a *answer) Header() http.Header { return a.header }

func (a *answer) WriteHeader(status int) { a.status = status }

func (a *answer) Write(b []byte) (int, error) { return a.body.Write(b) }
