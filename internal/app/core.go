package app

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/kanggu12/dcimsum/examples"
	"github.com/kanggu12/dcimsum/internal/api"
	"github.com/kanggu12/dcimsum/internal/backup"
	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/example"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/netboxes"
	"github.com/kanggu12/dcimsum/internal/peers"
	"github.com/kanggu12/dcimsum/internal/secretstore"
	"github.com/kanggu12/dcimsum/internal/settings"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
	"github.com/kanggu12/dcimsum/internal/version"
	"github.com/kanggu12/dcimsum/internal/webui"
)

// base is what a server has from its start to its end, whether it leads or not.
type base struct {
	c        *config.Config
	st       *store.Store
	v        *vault.Vault
	sc       *settings.Cache
	ev       *events.Broker
	log      *slog.Logger
	code     string
	codeUsed func()
	// member and forward are this server among the others, and nil where the data is in a file; now is
	// the core at work.
	member  *store.Member
	forward *peers.Forwarder
	// limits outlive a core: who is made to wait after wrong passwords goes on waiting.
	limits *api.Limits
	now    *current
	// rest is of the demo (turns).
	rest func()
}

// core is what works on the requests, and on the server that leads also what works by itself. A
// server that becomes the leader, or is not it any more, puts another in its place.
type core struct {
	// term is that of the leader whose work it does, and 0 when it does none.
	term    int64
	handler http.Handler
	api     *api.Server
	// stop ends what works by itself, within ctx.
	stop func(ctx context.Context)
	// world is the machines of the example.
	world *example.World
	sc    *settings.Cache
}

// idle makes the core of a server that does not lead: it answers from the database and stores into
// it, and passes on what only the leader does (see api.Peers).
func (b *base) idle() (*core, error) {
	world, err := example.New(examples.Example, b.st.MadeByExample)
	if err != nil {
		return nil, err
	}
	jm := jobs.Idle(b.st, b.ev, b.log)
	stores := b.secrets(b.log)
	deps := api.Deps{Store: b.st, Vault: b.v, Stores: stores, Jobs: jm, Events: b.ev, Settings: b.sc, Log: b.log, Backups: b.keeper()}
	// They are made as on the leader, and none is started: some operations ask them what they could
	// do, as whether an outlet can be switched.
	if !b.c.NoCollect {
		m, scans := newCollector(b.st, b.v, stores, jm, b.ev, b.sc, world, b.log)
		deps.Collector, deps.Scans = m, scans
		deps.Clusters = newClusters(b.c, b.st, b.v, stores, b.ev, world, m, b.log)
	}
	deps.Alerts = newAlerts(b.c, b.st, b.v, stores, b.ev, b.sc, b.log)
	deps.NetBoxes = netboxes.New(netboxes.Options{Store: b.st, Vault: b.v, Real: stores.Real, Jobs: jm, Events: b.ev, Log: b.log, ThisHost: b.c.AllowThisHost})
	k := b.serve(0, deps, world)
	k.stop = func(ctx context.Context) {
		k.api.CloseConsoles()
		jm.Shutdown(ctx)
	}
	return k, nil
}

// lead makes the core of the server that leads, or with 0 as its term of the only one there is. What it
// still writes after another has taken over is refused.
func (b *base) lead(ctx context.Context, term int64) (*core, error) {
	if term > 0 {
		ctx = store.Leading(ctx, term)
	}
	c, st, v, ev, sc, log := b.c, b.st, b.v, b.ev, b.sc, slog.New(untilLost{b.log.Handler()})
	// Read before anything is stored with the clock as it is now: jobs.New ends the runs that a
	// crash cut off, at the present time, and the clean-up of old history counts from this.
	last, err := st.LastActivity(ctx)
	if err != nil {
		return nil, err
	}
	jm, err := jobs.New(ctx, st, ev, log)
	if err != nil {
		return nil, err
	}
	// The machines of the example answer out of this program, not over the network.
	world, err := example.New(examples.Example, st.MadeByExample)
	if err != nil {
		return nil, err
	}
	if b.c.Demo {
		world.Later(b.rest)
	}
	// All that works by itself ends with it.
	ctx, end := context.WithCancel(ctx)
	keeper := b.keeper()
	deps := api.Deps{Store: st, Vault: v, Jobs: jm, Events: ev, Settings: sc, Log: log, Backups: keeper}
	if c.Demo {
		// Its data is in memory, and gone when the page is closed.
		deps.Backups = nil
	}
	secrets := b.secrets(log)
	deps.Stores = secrets
	// Without collection nothing goes through a gateway, and none is taken.
	var gates *hub
	if !c.NoCollect {
		if gates = newHub(st, ev, log); gates != nil {
			deps.Gateways = gates
		}
	}
	collector, scans, stopCollect := startCollection(ctx, c, st, v, secrets, jm, ev, sc, world, gates, log)
	if collector != nil {
		deps.Collector, deps.Scans = collector, scans
	}
	alerter, stopAlerts := startAlerts(ctx, c, st, v, secrets, ev, sc, log)
	deps.Alerts = alerter
	reader, stopClusters := startClusters(ctx, c, st, v, secrets, ev, world, deps.Collector, log)
	deps.Clusters = reader
	// Following a NetBox works by hand also where nothing is collected, as for a copy of a database.
	boxes := netboxes.New(netboxes.Options{Store: st, Vault: v, Real: secrets.Real, Jobs: jm, Events: ev, Log: log, ThisHost: c.AllowThisHost})
	if !c.NoCollect {
		boxes.Start(ctx)
	}
	deps.NetBoxes = boxes
	k := b.serve(term, deps, world)
	if !c.Demo {
		// The demo has nothing old to clear out, and adds up its weeks once it has them.
		go maintain(ctx, st, ev, sc, last, log)
		go rollPlaces(ctx, st, sc, log)
		go fillFirmware(ctx, st, ev, log)
	}
	// A copy of a database asks nobody anything by itself.
	go k.api.KeepSAML(ctx, !c.NoCollect && !c.Demo)
	// Waited for at the end too: the last that the serial ports printed is stored then.
	serial := make(chan struct{})
	if c.NoCollect {
		close(serial)
	}
	// A copy of a database opened to look at finds no faults, as it collects nothing.
	if !c.NoCollect {
		go checkPower(ctx, st, ev, log)
		go checkFilling(ctx, st, ev, log)
		go func() {
			defer close(serial)
			k.api.KeepSerial(ctx)
		}()
		go watchSite(ctx, c, st, keeper, ev, log)
	}
	// Waited for at the end: a copy that is being written ends with ctx, and its half file goes.
	backups := make(chan struct{})
	go func() {
		defer close(backups)
		if !c.Demo {
			keeper.Run(ctx)
		}
	}()
	k.stop = func(until context.Context) {
		end()
		// Shutdown of the HTTP server does not know of the consoles' streams. Ended here, their
		// devices and BMCs are told, and the audit log.
		k.api.CloseConsoles()
		boxes.Stop()
		stopClusters()
		stopCollect()
		if gates != nil {
			gates.stop(until)
		}
		stopAlerts()
		for _, over := range []chan struct{}{serial, backups} {
			select {
			case <-over:
			case <-until.Done():
			}
		}
		jm.Shutdown(until)
	}
	return k, nil
}

// untilLost leaves out of the log what failed only because another server leads now, which is said once
// where this one puts the work down.
type untilLost struct{ slog.Handler }

func (h untilLost) Handle(ctx context.Context, r slog.Record) error {
	lost := false
	r.Attrs(func(a slog.Attr) bool {
		err, ok := a.Value.Any().(error)
		lost = lost || ok && errors.Is(err, store.ErrLost)
		return !lost
	})
	if lost {
		return nil
	}
	return h.Handler.Handle(ctx, r)
}

func (h untilLost) WithAttrs(as []slog.Attr) slog.Handler { return untilLost{h.Handler.WithAttrs(as)} }
func (h untilLost) WithGroup(name string) slog.Handler    { return untilLost{h.Handler.WithGroup(name)} }

// secrets reads what credentials have in secret stores.
func (b *base) secrets(log *slog.Logger) *secretstore.Keeper {
	return secretstore.New(secretstore.Options{Store: b.st, Vault: b.v, Events: b.ev, Log: log, ThisHost: b.c.AllowThisHost})
}

func (b *base) keeper() *backup.Keeper {
	return backup.NewKeeper(b.st, b.c.Data, commandFlags(b.c), b.sc, b.log, func() { b.ev.Changed("backup", 0) })
}

// serve makes what answers the requests.
func (b *base) serve(term int64, deps api.Deps, world *example.World) *core {
	var others api.Peers
	if b.member != nil {
		others = links{b, term}
	}
	server, handler := api.New(api.Config{
		Version: version.String(), PublicURL: b.c.PublicURL, TrustedProxies: b.c.TrustedProxies, SetupCode: b.code,
		SetupCodeUsed: b.codeUsed, Example: examples.Example, Machines: world, AllowThisHost: b.c.AllowThisHost, Peers: others, Limits: b.limits, Demo: b.c.Demo,
	}, deps)
	mux := http.NewServeMux()
	mux.Handle("/api/v1/", http.StripPrefix("/api/v1", handler))
	// An unknown API path is an API 404, not the web app's page.
	mux.Handle("/api/", http.NotFoundHandler())
	mux.Handle("/metrics", server.Metrics())
	// The same operations as tools for an MCP client, made of requests to the API.
	mux.Handle("/mcp", tools(handler, b.c.PublicURL, b.log))
	// A client refused at /mcp looks here for where to get a token. There is nothing, which the
	// web app's page, answered with a 200, would not say.
	mux.Handle("/.well-known/", http.NotFoundHandler())
	mux.Handle("/", webui.Handler(b.c.BasePath()))
	return &core{term: term, handler: under(b.c.BasePath(), mux), api: server, world: world, sc: b.sc}
}

// current is the core at work.
type current struct{ atomic.Pointer[core] }

func (c *current) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.Load().handler.ServeHTTP(w, r)
}

// coreStop is how long what a server did as the leader has to end.
const coreStop = 15 * time.Second

// follow has the server do the leader's work for as long as it is that, until ctx ends.
func (b *base) follow(ctx context.Context, m *store.Member, now *current) {
	leads := int64(0)
	again := time.NewTimer(0)
	defer again.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.Changed():
		case <-again.C:
		}
		term, _ := m.Term()
		if term == leads {
			continue
		}
		if leads > 0 {
			// Also when it became the leader once more: what it did as that was of an earlier term.
			b.log.Info("another server leads now")
			if k, err := b.idle(); err == nil {
				old := now.Swap(k)
				until, cancel := context.WithTimeout(context.WithoutCancel(ctx), coreStop)
				old.stop(until)
				cancel()
				leads = 0
			} else {
				b.log.Error("putting down the leader's work", "error", err)
				again.Reset(time.Second)
				continue
			}
		}
		if term == 0 {
			continue
		}
		k, err := b.lead(ctx, term)
		if err != nil {
			if ctx.Err() == nil {
				b.log.Warn("taking up the leader's work; trying again", "error", err)
			}
			again.Reset(2 * time.Second)
			continue
		}
		leads = term
		old := now.Swap(k)
		until, cancel := context.WithTimeout(context.WithoutCancel(ctx), coreStop)
		old.stop(until)
		cancel()
		if b.c.NoCollect {
			b.log.Info("this server leads, as no other is there: it makes backups, and collects nothing, as it was told")
		} else {
			b.log.Info("this server leads: it collects, sends alerts and makes backups")
		}
	}
}

// links are the peers of a core (api.Peers).
type links struct {
	b    *base
	term int64
}

// Servers are the servers on the database.
func (l links) Servers(ctx context.Context) ([]model.Server, error) { return l.b.member.Servers(ctx) }

// Client is where a request came from that another server passed on.
func (l links) Client(r *http.Request) (string, bool) { return l.b.forward.Client(r) }

// Reaches is whether this server can connect to another.
func (l links) Reaches(ctx context.Context, to model.Server) bool {
	return l.b.forward.Reaches(ctx, to)
}

// Passed is whether a request says that another server sent it.
func (l links) Passed(r *http.Request) bool { return peers.Passed(r) }

// Pass answers a request with what one server answers to it.
func (l links) Pass(w http.ResponseWriter, r *http.Request, client string, to model.Server, root string) bool {
	return l.b.forward.Pass(w, r, client, to, root)
}

// Ask reads what one server answers to who sent a request.
func (l links) Ask(ctx context.Context, r *http.Request, client string, to model.Server, path string, into any) error {
	return l.b.forward.Ask(ctx, r, client, to, path, into)
}

// Leading marks the work of the leader that this core is of.
func (l links) Leading(ctx context.Context) context.Context { return store.Leading(ctx, l.term) }

// Forward answers a request with the leader's answer, which is that of another server or of the core
// that has taken this one's place.
func (l links) Forward(w http.ResponseWriter, r *http.Request, client string) bool {
	return l.b.forward.Forward(w, r, client, l.term, func(term int64) http.Handler {
		k := l.b.now.Load()
		if k.term != term {
			return nil
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// From its beginning, as it came to the server.
			again, at := r.Clone(r.Context()), l.b.c.BasePath()+peers.API
			again.URL.Path = at + r.URL.Path
			if r.URL.RawPath != "" {
				again.URL.RawPath = at + r.URL.RawPath
			}
			k.handler.ServeHTTP(w, again)
		})
	})
}

// serverName is what this server is called: as its machine or pod.
func serverName() string {
	name, _ := os.Hostname()
	return cmp.Or(name, "dcimsum")
}

// self is this server as the others are to know it.
func self(c *config.Config, ln net.Listener, database string) (model.Server, error) {
	me := model.Server{Name: serverName(), Version: version.String(), Collects: !c.NoCollect}
	scheme := "http"
	if c.TLSCert != "" {
		pair, err := tls.LoadX509KeyPair(c.TLSCert, c.TLSKey)
		if err != nil {
			return me, fmt.Errorf("reading the certificate: %w", err)
		}
		scheme, me.Certificate = "https", peers.Fingerprint(pair.Certificate[0])
	}
	if c.PeerURL != "" {
		u, err := url.Parse(c.PeerURL)
		if err != nil {
			return me, err
		}
		if u.Scheme != scheme {
			// Something else ends the TLS in between, whose certificate is not this one.
			me.Certificate = ""
		}
		me.Address = strings.TrimSuffix(c.PeerURL, "/") + strings.TrimSuffix(c.BasePath(), "/")
		return me, nil
	}
	host, port, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		return me, err
	}
	if everywhere(c.Listen) {
		host = towards(database)
	}
	me.Address = scheme + "://" + net.JoinHostPort(host, port) + strings.TrimSuffix(c.BasePath(), "/")
	return me, nil
}

// towards is the address of this machine that a server at the other end of the way to the database
// would see: the servers all reach that, and are most often reached the same way.
func towards(database string) string {
	for _, at := range store.HostsOf(database) {
		// Nothing is sent: a UDP socket that is connected knows the address it would send from.
		c, err := net.DialTimeout("udp", at, 2*time.Second)
		if err != nil {
			continue
		}
		host, _, err := net.SplitHostPort(c.LocalAddr().String())
		c.Close()
		if err == nil {
			return host
		}
	}
	return "127.0.0.1"
}

// removeSetupCode takes the file with the code away, once the first admin is made.
func removeSetupCode(data string) { os.Remove(filepath.Join(data, setupCodeFile)) }
