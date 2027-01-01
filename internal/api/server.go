// Package api is dcimsum's HTTP API. Every page of the web interface works through it, and so
// can any program: what a person can do on a page, a script can do with a token.
//
// The operations are declared with huma, which makes the OpenAPI description from the same
// declarations that validate the requests; the description is checked into api/openapi.json and
// the web interface's client is generated from it, so the two cannot disagree.
package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"reflect"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/backup"
	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/console"
	"github.com/kanggu12/dcimsum/internal/discover"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/example"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/kvm"
	"github.com/kanggu12/dcimsum/internal/metrics"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/netboxes"
	"github.com/kanggu12/dcimsum/internal/settings"
	"github.com/kanggu12/dcimsum/internal/sso"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// Collector starts collection; the collect package's manager is one.
type Collector interface {
	CollectNow(ctx context.Context, deviceIDs []int64, sources []string, userID *int64, actor string) (int64, error)
	// Knock opens a connection on every way a device is collected from, without signing in.
	Knock(ctx context.Context, device int64) ([]collect.ConnCheck, error)
	// Power gives an order to devices' BMCs, as a job. with is written together with the job.
	Power(ctx context.Context, deviceIDs []int64, o collect.Order, userID *int64, actor string, with func(tx *sql.Tx, jobID int64) error) (int64, error)
	// TryCredential signs in to a device once with a credential that may not be stored.
	TryCredential(ctx context.Context, device int64, c *model.Credential, sec vault.Secret) (*collect.Tried, error)
	// BMCNow asks a device's BMC what it is set to now, and says which protocol it answered.
	BMCNow(ctx context.Context, d *model.Device) (source string, st *collect.BMCState, err error)
}

// Config is what the API needs to know about the installation.
type Config struct {
	// Version is dcimsum's version, for /info.
	Version string
	// PublicURL is the address people open dcimsum at. When it is https, the session cookie is
	// sent only over https.
	PublicURL string
	// TrustedProxies are the reverse proxies whose X-Forwarded-For is believed; from any other
	// address the header is ignored, so that nobody can choose the address the log shows.
	TrustedProxies []netip.Prefix
	// AllowThisHost lets identity providers be on the host itself.
	AllowThisHost bool
	// SetupCode is the code that the first admin must give; empty when the installation is set
	// up. The server prints a link with it at start.
	SetupCode string
	// SetupCodeUsed is called when the first admin is made, to delete the code's file.
	SetupCodeUsed func()
	// Peers are the other servers on the database; nil for a server that has its data in a file.
	Peers Peers
	// Limits are the counts of failed tries, for a server that makes its API anew.
	Limits *Limits
	// Example is the example installation as a dcimsum file, offered at the end of the first
	// run; empty when there is none.
	Example []byte
	// Machines answer in the place of the example's devices, which do not exist; nil leaves them
	// as records that nothing was ever read from.
	Machines *example.World
	// Demo is the server inside a visitor's browser, which has no files and no network.
	Demo bool
}

// Deps are the parts the API works with.
type Deps struct {
	Store     *store.Store
	Vault     *vault.Vault
	Jobs      *jobs.Manager
	Events    *events.Broker
	Collector Collector
	Alerts    Alerter
	// Clusters reads the clusters; nil on a server that reads nothing.
	Clusters ClusterReader
	// Stores reads the secrets that credentials have elsewhere; nil for a server that reads none.
	Stores SecretStores
	// Gateways has the connections of the gateways; nil on a server that reaches no device.
	Gateways Gateways
	// NetBoxes runs the NetBoxes that are followed.
	NetBoxes *netboxes.Engine
	// Scans looks for machines on the network; nil when nothing may be sent to any.
	Scans    *discover.Manager
	Settings *settings.Cache
	// Backups makes and lists the copies of the database; nil when there are none to keep.
	Backups *backup.Keeper
	Log     *slog.Logger
}

// Server holds what the operations share.
type Server struct {
	cfg      Config
	store    *store.Store
	vault    *vault.Vault
	jobs     *jobs.Manager
	events   *events.Broker
	collect  Collector
	scans    *discover.Manager
	alerts   Alerter
	clusters ClusterReader
	stores   SecretStores
	gateways Gateways
	netboxes *netboxes.Engine
	settings *settings.Cache
	backups  *backup.Keeper
	log      *slog.Logger
	limiter  *auth.Limiter
	// rereading is held while a SAML answer with an unknown certificate has the metadata read again.
	rereading sync.Mutex
	// refusals writes the sign-ins that were refused to the log.
	refusals *refusals
	// guesses slows down guessing the current password when changing it, by user: a stolen
	// session must not be a way to find out the password itself at the speed of the hash.
	guesses *auth.Limiter
	// codes does the same for the codes of the second step, by user and from wherever they come: there are a million of
	// them, and whoever guesses has the password already.
	codes *auth.Limiter
	// calendars are the calendar addresses that were asked for.
	calendars *calendars
	// accounts does the same for the accounts people sign in to consoles with, by device.
	accounts *auth.Limiter
	// consoles are the consoles people have open on devices.
	consoles *console.Manager
	// recorder keeps what serial ports print (seriallog.go).
	recorder *console.Recorder
	// screens are the graphical consoles people have open on devices.
	screens *kvm.Manager
	// providers are the OpenID Connect providers as they were read not long ago.
	providers sso.Known
	// saml are dcimsum's own keys for SAML.
	saml samlKeys
	// base is the path people open dcimsum under, empty for none: what is sent to a browser to go to
	// or to keep begins with it.
	base string
	// streamCheck is how often an open event stream checks that its sign-in still holds.
	streamCheck time.Duration
	// importing is held by the import at work (oneImport).
	importing chan struct{}
	// streams counts the open event streams, which have a most for each person and in all.
	// streams are the open streams of events, and looks those that show a console.
	streams, looks streams
	api            huma.API
	// mu guards setupCode, which is cleared when the first admin is made.
	mu        sync.Mutex
	setupCode string
	// metrics is the last answer of /metrics, and started when the server did, which it says.
	metrics kept[[]byte]
	started time.Time
	// touched is when each token was last noted as used, so that a script calling ten times a
	// second does not write to the database ten times a second.
	touchMu sync.Mutex
	touched map[int64]time.Time
	// health is the last answer of the health check's test write and when it was made: the
	// check is open to anyone, and a flood of it must not become a flood of writes.
	healthMu  sync.Mutex
	healthAt  time.Time
	healthErr error
	// places are the power and the air of a room, a rack or everything, added up from the hours
	// of all the devices in it.
	places kept[*store.PlaceGraph]
	// rackGraphs and walls are what the front page draws of every rack, which a whole team asks
	// for at once when something has gone wrong.
	rackGraphs kept[*store.RackGraph]
	walls      kept[[]store.WallDevice]
	// overviews and racks are for as long as nothing is written (kept.same).
	overviews kept[*store.Overview]
	racks     kept[[]model.Rack]
	firmwares kept[[]model.FirmwareModel]
	// dependable are the reports of how dependable the devices were, which a page asks for three of.
	dependable kept[*model.Reliability]
	// present is who has the plan of a room open.
	present presence
	// saidGone is when the log was last told that the database does not answer.
	saidGone atomic.Int64
}

// Limits make those wait who try passwords, codes and keys one after the other.
type Limits struct{ signIns, guesses, codes, accounts, calendars *auth.Limiter }

// NewLimits has nobody wait yet.
func NewLimits() *Limits {
	return &Limits{signIns: auth.NewLimiter(), guesses: auth.NewLimiter(), codes: auth.NewLimiter(), accounts: auth.NewLimiter(), calendars: auth.NewLimiter()}
}

// New makes the API and returns its handler, to be served under /api/v1.
func New(cfg Config, d Deps) (*Server, http.Handler) {
	if cfg.Limits == nil {
		cfg.Limits = NewLimits()
	}
	s := &Server{
		cfg: cfg, store: d.Store, vault: d.Vault, jobs: d.Jobs, events: d.Events, collect: d.Collector, alerts: d.Alerts, clusters: d.Clusters, stores: d.Stores, gateways: d.Gateways, netboxes: d.NetBoxes, scans: d.Scans, started: time.Now(),
		settings: d.Settings, backups: d.Backups, log: d.Log, limiter: cfg.Limits.signIns, refusals: newRefusals(d.Log), guesses: cfg.Limits.guesses, codes: cfg.Limits.codes, accounts: cfg.Limits.accounts, calendars: newCalendars(cfg.Limits.calendars), setupCode: cfg.SetupCode,
		touched: map[int64]time.Time{}, streamCheck: 30 * time.Second, importing: make(chan struct{}, 1),
		streams: streams{of: "event streams", each: maxStreamsEach, all: maxStreams, open: map[int64]int{}},
		looks:   streams{of: "streams of consoles", each: maxStreamsEach, all: maxStreams, open: map[int64]int{}},
		present: presence{tabs: map[tab]seen{}, now: time.Now}, base: config.BasePath(cfg.PublicURL),
	}
	mux := http.NewServeMux()
	// The description's version is the API's, which changes only when the API breaks; the
	// program's version is in /info.
	hc := huma.DefaultConfig("dcimsum", "1")
	hc.Info.Description = "The API of dcimsum, a console for server rooms. Everything the web interface does goes through it."
	hc.Info.License = &huma.License{Name: "MIT", Identifier: "MIT"}
	hc.Servers = []*huma.Server{{URL: s.base + "/api/v1"}}
	// The description is served by dcimsum itself and checked in; huma's own documentation page
	// would load scripts from the internet, which a server room often cannot reach.
	hc.DocsPath = ""
	hc.SchemasPath = ""
	hc.OpenAPIPath = "/openapi"
	// $schema links in every response would point clients at a path that is not served.
	hc.CreateHooks = nil
	hc.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"session": {Type: "apiKey", In: "cookie", Name: SessionCookie,
			Description: "The session cookie of a signed-in page. Writes also need the X-CSRF-Token header."},
		"token": {Type: "http", Scheme: "bearer",
			Description: "An API token, made on the Tokens page or with POST /tokens: Authorization: Bearer dcs_..."},
	}
	hc.Components.Schemas = huma.NewMapRegistry("#/components/schemas/", schemaName)
	api := humago.New(mux, hc)
	api.UseMiddleware(s.requestMeta, s.caught, s.lead, s.jsonBody, s.finite, s.authorize, s.hold)
	s.api = api
	s.registerSystem(api)
	s.registerServers(api)
	s.registerBackups(api)
	s.registerStorage(api)
	s.registerAuth(api)
	s.registerSetup(api)
	s.registerPlaces(api)
	s.registerTeams(api)
	s.registerEnergy(api)
	s.registerReliability(api)
	s.registerDevices(api)
	s.registerLife(api)
	s.registerModels(api)
	s.registerAnswer(api)
	s.registerFirmware(api)
	s.registerFields(api)
	s.registerSearch(api)
	s.registerDiscover(api)
	s.registerRacks(api)
	s.registerReservations(api)
	s.registerSpace(api)
	s.registerDisposals(api)
	s.registerRMA(api)
	s.registerRCA(api)
	s.registerNetwork(api)
	s.registerLinks(api)
	s.registerPatch(api)
	s.registerLabels(api)
	s.registerAccess(api)
	s.registerSecretStores(api)
	s.registerGateways(api)
	s.registerTransfer(api)
	s.registerAdmin(api)
	s.registerNetBox(api)
	s.registerNetBoxes(api)
	s.registerOpenDCIMs(api)
	s.registerJobRuns(api)
	s.registerDrift(api)
	s.registerHealth(api)
	s.registerMonitoring(api)
	s.registerPower(api)
	s.registerOps(api)
	s.registerPowerChain(api)
	s.consoles = s.newConsoles()
	s.recorder = s.newRecorder()
	s.registerConsoles(api)
	s.registerSerialLog(api)
	s.screens = s.newScreens()
	s.registerKVM(api)
	s.registerAlerts(api)
	s.registerCalendar(api)
	s.registerViews(api)
	s.registerWork(api)
	s.registerChecks(api)
	s.registerClusters(api)
	s.registerIdentity(api)
	return s, asDeclared(mux)
}

// asDeclared has a browser take every answer of h for what its Content-Type says. Names, notes and
// files of people are in the answers, and a browser that looks into one and finds markup could show
// it as a page of this server. It stands before h and not among the middlewares of the operations,
// so that the answers no operation gives have it too: the description, and a path that is not there.
func asDeclared(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		h.ServeHTTP(w, r)
	})
}

// drawingPolicy is the Content-Security-Policy of a drawing. An SVG opened by itself is a page of
// this server: it may run and load nothing, and has its own styles and the pictures inside it.
const drawingPolicy = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; sandbox"

// API is the huma API, for writing the OpenAPI description.
func (s *Server) API() huma.API { return s.api }

// SessionCookie is the name of the session cookie.
const SessionCookie = "dcimsum_session"

// ctxKey keys the values the middleware puts in a request's context.
type ctxKey int

const (
	principalKey ctxKey = iota
	requestKey
	// eventsKey is the channel an event stream listens on.
	eventsKey
)

// requestInfo is what the log and the audit entries say about a request.
type requestInfo struct {
	ID        string
	IP        string
	UserAgent string
	// TLS says the request came over TLS to dcimsum itself, and Host is what it was sent to.
	TLS  bool
	Host string
	// Passed says that another server of the installation passed it on, and this one answers it.
	Passed bool
	// raw is the request itself, for what another server is asked on its account.
	raw *http.Request
}

// requestMeta gives every request an id, sent back in X-Request-ID and written in the audit
// log, so that a complaint about one request can be found in the log.
func (s *Server) requestMeta(ctx huma.Context, next func(huma.Context)) {
	b := make([]byte, 8)
	rand.Read(b)
	ri := &requestInfo{ID: hex.EncodeToString(b), IP: s.clientIP(ctx), UserAgent: ctx.Header("User-Agent"), TLS: ctx.TLS() != nil, Host: ctx.Host()}
	if s.cfg.Peers != nil {
		ri.raw, _ = humago.Unwrap(ctx)
		ri.Passed = s.cfg.Peers.Passed(ri.raw)
	}
	ctx.SetHeader("X-Request-ID", ri.ID)
	// Answers depend on who asks; a shared cache must not hand one person's page to another.
	ctx.SetHeader("Cache-Control", "no-store")
	next(huma.WithValue(ctx, requestKey, ri))
}

// clientIP is the address a request came from: the connection's, or when that is a trusted
// proxy, the last address in X-Forwarded-For that is not a trusted proxy. Of a request that another
// server of this installation passed on, it is what that one found.
func (s *Server) clientIP(ctx huma.Context) string {
	if s.cfg.Peers != nil {
		if r, _ := humago.Unwrap(ctx); r != nil {
			if ip, ok := s.cfg.Peers.Client(r); ok {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(ctx.RemoteAddr())
	if err != nil {
		host = ctx.RemoteAddr()
	}
	addr, err := netip.ParseAddr(host)
	if err != nil || !s.trusted(addr) {
		return host
	}
	// Every line of it: some proxies add a line of their own under the one a client sent, which the
	// client can write as it likes.
	r, _ := humago.Unwrap(ctx)
	parts := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(parts) - 1; i >= 0; i-- {
		v := strings.TrimSpace(parts[i])
		if v == "" {
			continue
		}
		a, ok := forwardedAddr(v)
		if !ok {
			// A value that is no address, written by a proxy that is trusted (some write
			// "unknown"): kept as it is. Falling back to the proxy's address would have
			// everyone behind it share one place in the log and in the sign-in limiter, where
			// one person's wrong passwords would lock a username for all.
			return printable(v, 64)
		}
		if !s.trusted(a) {
			return a.String()
		}
	}
	return host
}

// forwardedAddr reads an address of X-Forwarded-For: plain, or with a port as some gateways
// write it (203.0.113.5:5678, [2001:db8::7]:5678).
func forwardedAddr(v string) (netip.Addr, bool) {
	if a, err := netip.ParseAddr(strings.Trim(v, "[]")); err == nil {
		return a.Unmap(), true
	}
	if ap, err := netip.ParseAddrPort(v); err == nil {
		return ap.Addr().Unmap(), true
	}
	return netip.Addr{}, false
}

// printable is s with only printable ASCII, cut to n bytes, for text from a header that goes in
// the log.
func printable(s string, n int) string {
	var b strings.Builder
	for i := 0; i < len(s) && b.Len() < n; i++ {
		if c := s[i]; c >= 0x20 && c < 0x7f {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// trusted tells whether an address is one of the trusted proxies.
func (s *Server) trusted(a netip.Addr) bool {
	for _, p := range s.cfg.TrustedProxies {
		if p.Contains(a.Unmap()) {
			return true
		}
	}
	return false
}

// Roles an operation can require. "public" is for the few operations that work without signing
// in; they are listed one by one in publicOperations and a test checks that list.
const (
	public   = "public"
	viewer   = "viewer"
	operator = "operator"
	admin    = "admin"
)

// publicOperations are the only operations that need no sign-in. The earlier tool exempted
// every path under a prefix, and an endpoint that made admin tokens fell under it.
var publicOperations = map[string]bool{
	"getInfo":   true,
	"getHealth": true,
	"login":     true,
	// Its address has a key of the user's own in it, which opens this and nothing else.
	"readCalendar": true,
	"getSetup":     true,
	"setupAdmin":   true,
	"startOpenID":  true, "finishOpenID": true,
	"getSAMLMetadata": true, "startSAML": true, "finishSAML": true,
	// Whoever posts here is known by what a provider signed.
	"takeSAML": true,
	// It has the token of a gateway, which is no user's.
	"linkGateway": true,
}

// jsonBody refuses a request with a body that does not say it is JSON. The API reads a body
// without a Content-Type as JSON, and a page of another site can send one of those, or one
// marked text/plain, with no preflight asking first: a sign-in, a setup or any write it could
// otherwise make in the name of whoever has the page open. A body marked JSON can only come
// from a page of dcimsum itself or a program. The one operation that takes a form is the one that SAML
// providers have a browser send theirs to.
func (s *Server) jsonBody(ctx huma.Context, next func(huma.Context)) {
	r, _ := humago.Unwrap(ctx)
	if form, _ := ctx.Operation().Metadata["form"].(bool); form {
		if mt, _, err := mime.ParseMediaType(ctx.Header("Content-Type")); err != nil || mt != "application/x-www-form-urlencoded" {
			writeProblem(s.api, ctx, problem(http.StatusUnsupportedMediaType, "", "Send the answer of the provider as a form."))
			return
		}
		next(ctx)
		return
	}
	// ContentLength is -1 for a body of unknown length (chunked), which is a body unless it
	// turns out empty: a program that posts nothing that way sends no Content-Type either.
	if r.ContentLength != 0 && !isJSON(ctx.Header("Content-Type")) && !(r.ContentLength < 0 && emptyBody(r)) {
		writeProblem(s.api, ctx, problem(http.StatusUnsupportedMediaType, "", "Send the body as JSON, with Content-Type: application/json."))
		return
	}
	next(ctx)
}

// finite refuses NaN and the infinities where a number is asked for. A least and a most let them by, as each comparison with
// them is false, and a graph of NaN hours took all the memory.
func (s *Server) finite(ctx huma.Context, next func(huma.Context)) {
	for _, p := range ctx.Operation().Parameters {
		if p.In != "query" || p.Schema == nil || p.Schema.Type != huma.TypeNumber {
			continue
		}
		// What is no number at all is refused by its own name.
		if v, err := strconv.ParseFloat(ctx.Query(p.Name), 64); (err == nil || errors.Is(err, strconv.ErrRange)) && !metrics.Is(v) {
			writeProblem(s.api, ctx, fieldProblem(p.Name, "invalid", "This is not a number that can be worked with."))
			return
		}
	}
	next(ctx)
}

// caught answers a request that ran into a fault of the program, where nothing was sent yet, and has the log say where that was:
// the connection was cut, and the page said that the server cannot be reached.
func (s *Server) caught(ctx huma.Context, next func(huma.Context)) {
	defer func() {
		p := recover()
		if p == nil {
			return
		}
		if p == http.ErrAbortHandler || ctx.Status() != 0 {
			panic(p)
		}
		s.log.Error("a request stopped on an internal fault", "request", request(ctx.Context()).ID, "operation", ctx.Operation().OperationID, "panic", p, "stack", string(debug.Stack()))
		writeProblem(s.api, ctx, internalProblem())
	}()
	next(ctx)
}

// emptyBody tells whether a body of unknown length has nothing in it, by reading one byte.
// A byte read goes back in front of the rest, so the operation reads the body whole.
func emptyBody(r *http.Request) bool {
	var one [1]byte
	n, err := io.ReadFull(r.Body, one[:])
	if n == 0 && errors.Is(err, io.EOF) {
		return true
	}
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(one[:n]), r.Body), r.Body}
	return false
}

// isJSON is whether a Content-Type is JSON: application/json, or a type of JSON such as
// application/merge-patch+json, with or without parameters.
func isJSON(contentType string) bool {
	mt, _, err := mime.ParseMediaType(contentType)
	return err == nil && (mt == "application/json" || strings.HasSuffix(mt, "+json"))
}

// authorize finds who a request is from and refuses it unless their role reaches the one the
// operation requires. An operation that does not say what it requires is refused: a forgotten
// rule closes the door instead of leaving it open.
func (s *Server) authorize(ctx huma.Context, next func(huma.Context)) {
	op := ctx.Operation()
	need, _ := op.Metadata["role"].(string)
	p, perr := s.identify(ctx)
	var unread *unreadError
	if need == public && publicOperations[op.OperationID] {
		// A signed-in caller of a public operation is still known, for the audit log.
		if p != nil {
			ctx = huma.WithValue(ctx, principalKey, p)
		}
		next(ctx)
		return
	}
	switch {
	case need == "" || need == public:
		s.log.Error("operation has no access rule", "operation", op.OperationID)
		huma.WriteErr(s.api, ctx, http.StatusInternalServerError, "This operation has no access rule.")
		return
	case errors.As(perr, &unread):
		if p := new(Problem); store.Gone(unread.cause) && errors.As(s.fail(ctx.Context(), unread.cause), &p) {
			writeProblem(s.api, ctx, p)
			return
		}
		huma.WriteErr(s.api, ctx, http.StatusInternalServerError, perr.Error())
		return
	case perr != nil:
		huma.WriteErr(s.api, ctx, http.StatusUnauthorized, perr.Error())
		return
	case p == nil:
		huma.WriteErr(s.api, ctx, http.StatusUnauthorized, "Sign in first.")
		return
	case p.SecondFirst && !beforeSecond[op.OperationID]:
		writeProblem(s.api, ctx, problem(http.StatusForbidden, "second_step_needed", "This installation asks for a code from your phone at sign-in; set that up on your account page first."))
		return
	case !p.Can(need):
		huma.WriteErr(s.api, ctx, http.StatusForbidden, "This needs the "+need+" role; you have "+p.Role+".")
		return
	}
	// A write made with the session cookie must carry the session's CSRF value: a page of
	// another site can make the browser send the cookie, but cannot read the value.
	if p.Via == "session" && !safeMethod(ctx.Method()) && !auth.SameHash(ctx.Header("X-CSRF-Token"), p.CSRF) {
		writeProblem(s.api, ctx, problem(http.StatusForbidden, "csrf", "The X-CSRF-Token header is missing or wrong; reload the page."))
		return
	}
	// The store marks a device whose way of being reached someone who is not an admin chose,
	// whichever operation writes it; it learns who writes from the context.
	ctx = huma.WithContext(ctx, store.WithWriter(ctx.Context(), store.Writer{Name: p.Actor(), UserID: p.UserID, Admin: p.Can(admin)}))
	ctx = huma.WithContext(ctx, store.WithAccess(ctx.Context(), p.Access))
	if refused := s.atPlaces(ctx.Context(), p, op, need, ctx.Param); refused != nil {
		writeProblem(s.api, ctx, refused)
		return
	}
	next(huma.WithValue(ctx, principalKey, p))
}

// writeProblem writes a Problem as the response, through huma so that it is encoded the way the
// client asked; NewError hands a Problem among its errors back as it is.
func writeProblem(api huma.API, ctx huma.Context, p *Problem) {
	// huma sends the headers of an error an operation returns, and not of one written here.
	for name, v := range p.GetHeaders() {
		ctx.SetHeader(name, v[0])
	}
	huma.WriteErr(api, ctx, p.Status, p.Detail, p)
}

// safeMethod is a method that changes nothing.
func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

// principal is who the request is from; nil for nobody.
func principal(ctx context.Context) *auth.Principal {
	p, _ := ctx.Value(principalKey).(*auth.Principal)
	return p
}

// request is the request's id and address.
func request(ctx context.Context) *requestInfo {
	if ri, ok := ctx.Value(requestKey).(*requestInfo); ok {
		return ri
	}
	return &requestInfo{}
}

// How long a request may take to send its body. Without an end, a client that sends a byte now and
// then, or nothing more, holds its connection for as long as it likes. They are variables for the
// tests, which do not wait that long.
var (
	// BodyTime is for every request; the server sets it also for those that no operation reads the
	// body of. It is for a megabyte at most, which a slow line carries in that time.
	BodyTime = 30 * time.Second
	// uploadTime is for the operations that take files and whole plans: 64 MiB over a line of
	// 2 Mbit/s.
	uploadTime = 5 * time.Minute
)

// takesUpTo lets an operation take a body larger than the megabyte the others take, and gives it
// the time that takes to arrive.
func takesUpTo(o *huma.Operation, bytes int64) {
	o.MaxBodyBytes, o.BodyReadTimeout = bytes, uploadTime
}

// op declares an operation with the role it requires.
func op(id, method, path, role, summary string, tags ...string) huma.Operation {
	o := huma.Operation{
		OperationID: id, Method: method, Path: path, Summary: summary, Tags: tags,
		Metadata: map[string]any{"role": role}, BodyReadTimeout: BodyTime,
	}
	if role != public {
		o.Security = []map[string][]string{{"session": {}}, {"token": {}}}
		o.Description = "Needs the " + role + " role."
	}
	return o
}

// schemaName names the API description's schemas as huma does, except for packages whose
// types share short names with the stored ones: the fact catalog's are called CatalogFact and
// CatalogColumn, and the dcimsum file's ImportDevice, ImportRack and so on (a rack of the file
// names its room; a stored rack has the room's id). What is of a masked answer begins with
// Answer. What an open console is, is a Console.
func schemaName(t reflect.Type, hint string) string {
	name := huma.DefaultSchemaNamer(t, hint)
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Map {
		t = t.Elem()
	}
	switch {
	case strings.HasSuffix(t.PkgPath(), "/internal/facts"):
		return "Catalog" + name
	case strings.HasSuffix(t.PkgPath(), "/internal/importer"):
		return "Import" + name
	case strings.HasSuffix(t.PkgPath(), "/internal/answer"), strings.HasSuffix(t.PkgPath(), "/internal/masking"):
		return "Answer" + name
	case t == reflect.TypeFor[console.Info]():
		return "Console"
	}
	return name
}

// itoa is strconv.Itoa, short.
func itoa(n int) string { return strconv.Itoa(n) }

// etag is the ETag of a version: the version in quotes.
func etag(version int64) string { return `"` + strconv.FormatInt(version, 10) + `"` }

// ifMatch reads the version an If-Match header names. Writes must name one: without it two
// people saving the same form would silently overwrite each other, which the earlier tool did.
func ifMatch(h string) (int64, error) {
	h = strings.TrimSpace(h)
	if h == "" {
		return 0, problem(http.StatusPreconditionRequired, "precondition_required",
			`Send the version the change is made from in If-Match, as the ETag the thing was read with ("3").`)
	}
	h = strings.TrimPrefix(h, "W/")
	v, err := strconv.ParseInt(strings.Trim(h, `"`), 10, 64)
	if err != nil || v < 1 {
		return 0, problem(http.StatusBadRequest, "bad_request", "If-Match is not a version this server gave out.")
	}
	return v, nil
}

// Describe is the API description as JSON, as api/openapi.json holds it.
func Describe() ([]byte, error) {
	s, _ := New(Config{}, Deps{})
	b, err := json.MarshalIndent(s.API().OpenAPI(), "", "  ")
	return append(b, '\n'), err
}
