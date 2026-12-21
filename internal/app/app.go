// Package app puts the server together: the database, the secret key, the settings, the jobs,
// collection, the API and the web pages, and runs them until it is told to stop.
package app

import (
	"cmp"
	"context"
	"crypto/tls"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/kanggu12/dcimsum/examples"
	"github.com/kanggu12/dcimsum/internal/api"
	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/backup"
	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/example"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/mcp"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/netboxes"
	"github.com/kanggu12/dcimsum/internal/settings"
	"github.com/kanggu12/dcimsum/internal/shell"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
	"github.com/kanggu12/dcimsum/internal/version"
	"github.com/kanggu12/dcimsum/internal/webui"
)

// Files in the data folder.
const (
	dbFile        = "dcimsum.db"
	keyFile       = "secret.key"
	setupCodeFile = "setup-code"
)

// listenError says what to do about an address that cannot be served on.
func listenError(addr string, err error) error {
	var no syscall.Errno
	if errors.As(err, &no) && no == syscall.EADDRINUSE {
		return fmt.Errorf("another program is serving on %s already: stop it, or start this one elsewhere, as with --listen :8741", addr)
	}
	if errors.As(err, &no) && no == syscall.EACCES {
		return fmt.Errorf("this user may not serve on %s: ports under 1024 are for root, so pick one over that with --listen", addr)
	}
	return fmt.Errorf("listening on %s: %w", addr, err)
}

// Logger makes the server's logger.
func Logger(c *config.Config, w io.Writer) *slog.Logger {
	var level slog.Level
	level.UnmarshalText([]byte(c.LogLevel))
	opts := &slog.HandlerOptions{Level: level}
	if c.LogFormat == "json" {
		return slog.New(slog.NewJSONHandler(w, opts))
	}
	return slog.New(slog.NewTextHandler(w, opts))
}

// Run serves until ctx ends, then stops in order: no new requests, running jobs canceled and
// waited for, the database closed.
func Run(ctx context.Context, c *config.Config, log *slog.Logger, out io.Writer) error {
	if err := makeDataFolder(c.Data); err != nil {
		return fmt.Errorf("making the data folder: %w", err)
	}
	// The server has the folder alone while it runs: a second one on it would mark the jobs of
	// this one interrupted and collect from every device twice, and a command that must not run
	// beside it (forget-secrets, which may change the key the server has loaded) can tell.
	release, err := holdDataFolder(ctx, c.Data, log)
	if ctx.Err() != nil {
		// Told to stop while it waited: an end as any other, not a failure.
		if err == nil {
			release()
		}
		return nil
	}
	if err != nil {
		return err
	}
	defer release()
	// Read here to be told apart: served with a certificate that is not there, the server said it
	// had started and ended without a word about the file.
	if c.TLSCert != "" {
		if _, err := tls.LoadX509KeyPair(c.TLSCert, c.TLSKey); err != nil {
			return fmt.Errorf("reading the certificate: %w", err)
		}
	}
	database, err := Database(c)
	if err != nil {
		return err
	}
	if err := noteDatabase(c.Data, database); err != nil {
		return fmt.Errorf("writing in the data folder: %w", err)
	}
	if file := filepath.Join(c.Data, dbFile); store.KindOf(database) != store.SQLite {
		if _, err := os.Stat(file); err == nil {
			log.Info("the data folder has an SQLite file too, which this server does not use", "file", file)
		}
	}
	keyPath := filepath.Join(c.Data, keyFile)
	// An empty file holds no key, and vault.Load writes one in its place as when there is none.
	had, statErr := os.Stat(keyPath)
	key, where, err := GivenKey(c)
	if err != nil {
		return err
	}
	newKey := key == "" && (statErr != nil || had.Size() == 0)
	v, err := vault.Load(keyPath, key)
	if err != nil {
		return err
	}
	where = cmp.Or(where, keyPath)
	// All that runs beside the server ends with it, also when it is not ctx that ends it.
	stopped := ctx
	ctx, end := context.WithCancel(ctx)
	defer end()
	label, err := newPodLabel(ctx, c.Pod, log)
	if err != nil {
		return err
	}
	// The pod may still say what the server before this one in it was.
	label.set(false)
	st, held, err := openDatabase(ctx, c, database, func(st *store.Store) error {
		if fits, checked, err := keyFits(ctx, st, v); err != nil || fits || !checked {
			return err
		}
		return wrongKey(where)
	}, log)
	if err == nil {
		defer st.Close()
		if held != nil {
			defer held.Release()
		}
		err = CheckKey(ctx, st, v, where)
	}
	if err != nil {
		if newKey {
			// The key was made just now and is not known to be the database's: it goes again, so that
			// nobody takes it for the old one, which can be put back in its place.
			os.Remove(keyPath)
		}
		if ctx.Err() != nil {
			// Told to stop while it waited for the database or stood by.
			return nil
		}
		return err
	}
	sc, err := settings.NewCache(ctx, st)
	if err != nil {
		return err
	}
	// The port comes before anything that writes: a server that cannot have it ends without
	// having changed what is stored.
	ln, err := net.Listen("tcp", c.Listen)
	if err != nil {
		return listenError(c.Listen, err)
	}
	// Closed again by the server below; here for the ways out before it serves.
	defer ln.Close()
	// Read before anything is stored with the clock as it is now: jobs.New ends the runs that a
	// crash cut off, at the present time, and the clean-up of old history counts from this.
	last, err := st.LastActivity(ctx)
	if err != nil {
		return err
	}
	ev := events.New()
	jm, err := jobs.New(ctx, st, ev, log)
	if err != nil {
		return err
	}
	code, err := setupCode(ctx, st, c.Data)
	if err != nil {
		return err
	}
	// The machines of the example answer out of this program, not over the network.
	world, err := example.New(examples.Example, st.MadeByExample)
	if err != nil {
		return err
	}
	apiCfg := api.Config{
		Version: version.String(), PublicURL: c.PublicURL, TrustedProxies: c.TrustedProxies, SetupCode: code,
		SetupCodeUsed: func() { os.Remove(filepath.Join(c.Data, setupCodeFile)) },
		Example:       examples.Example, Machines: world, AllowThisHost: c.AllowThisHost,
	}
	keeper := backup.NewKeeper(st, c.Data, commandFlags(c), sc, log, func() { ev.Changed("backup", 0) })
	deps := api.Deps{Store: st, Vault: v, Jobs: jm, Events: ev, Settings: sc, Log: log, Backups: keeper}
	collector, scans, stopCollect := startCollection(ctx, c, st, v, jm, ev, sc, world, log)
	if collector != nil {
		deps.Collector, deps.Scans = collector, scans
	}
	alerter, stopAlerts := startAlerts(ctx, c, st, v, ev, sc, log)
	defer stopAlerts()
	deps.Alerts = alerter
	reader, stopClusters := startClusters(ctx, c, st, v, ev, world, deps.Collector, log)
	defer stopClusters()
	deps.Clusters = reader
	// Following a NetBox works by hand also where nothing is collected, as for a copy of a database.
	boxes := netboxes.New(netboxes.Options{Store: st, Vault: v, Jobs: jm, Events: ev, Log: log, ThisHost: c.AllowThisHost})
	if !c.NoCollect {
		boxes.Start(ctx)
	}
	defer boxes.Stop()
	deps.NetBoxes = boxes
	apiServer, apiHandler := api.New(apiCfg, deps)
	mux := http.NewServeMux()
	mux.Handle("/api/v1/", http.StripPrefix("/api/v1", apiHandler))
	// An unknown API path is an API 404, not the web app's page.
	mux.Handle("/api/", http.NotFoundHandler())
	mux.Handle("/metrics", apiServer.Metrics())
	// The same operations as tools for an MCP client, made of requests to the API.
	mux.Handle("/mcp", mcp.New(version.String(), log).Handler(apiHandler, c.PublicURL))
	// A client refused at /mcp looks here for where to get a token. There is nothing, which the
	// web app's page, answered with a 200, would not say.
	mux.Handle("/.well-known/", http.NotFoundHandler())
	mux.Handle("/", webui.Handler(c.BasePath()))
	srv := newServer(log, under(c.BasePath(), mux))
	log.Info("dcimsum started", "version", version.String(), "listen", ln.Addr().String(), "data", c.Data, "database", st.Shown())
	if code != "" {
		_, port, _ := net.SplitHostPort(ln.Addr().String())
		WriteSetupLinks(out, c, port, code, "dcimsum")
	}
	go maintain(ctx, st, sc, last, log)
	// A copy of a database opened to look at finds no faults, as it collects nothing.
	if !c.NoCollect {
		go checkPower(ctx, st, ev, log)
	}
	// Waited for at the end: a copy that is being written ends with ctx, and its half file goes.
	backups := make(chan struct{})
	go func() {
		defer close(backups)
		keeper.Run(ctx)
	}()
	errc := make(chan error, 1)
	go func() {
		if c.TLSCert != "" {
			errc <- srv.ServeTLS(ln, c.TLSCert, c.TLSKey)
		} else {
			errc <- srv.Serve(ln)
		}
	}()
	label.set(true)
	var lost <-chan struct{}
	if held != nil {
		lost = held.Lost()
	}
	var ended error
	select {
	case err := <-errc:
		boxes.Stop()
		stopClusters()
		stopCollect()
		stopAlerts()
		jm.Shutdown(context.Background())
		return err
	case <-lost:
		// What starts this server again makes it one that stands by.
		ended = store.ErrLost
	case <-stopped.Done():
	}
	end()
	label.wait()
	log.Info("stopping")
	stopCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	// Open event streams would keep Shutdown waiting for its whole time; closing the broker
	// ends them first.
	ev.Close()
	// Shutdown does not know of the consoles' streams. Ended here, their devices and BMCs are told,
	// and the audit log.
	apiServer.CloseConsoles()
	srv.Shutdown(stopCtx)
	boxes.Stop()
	stopClusters()
	stopCollect()
	stopAlerts()
	select {
	case <-backups:
	case <-stopCtx.Done():
	}
	jm.Shutdown(stopCtx)
	log.Info("stopped")
	return ended
}

// commandFlags are what a command on the server takes to work on the same data as the server: the
// account that runs it is seldom the server's, and its own defaults would be others.
func commandFlags(c *config.Config) string {
	flags := []string{"--data", c.Data}
	for _, f := range [][2]string{{"--database-url-file", c.DatabaseURLFile}, {"--secret-key-file", c.SecretKeyFile}} {
		if f[1] != "" {
			flags = append(flags, f[0], f[1])
		}
	}
	return shell.Line(flags...)
}

// newServer is the HTTP server for a handler, with the limits that keep slow clients from holding
// its connections.
func newServer(log *slog.Logger, h http.Handler) *http.Server {
	return &http.Server{
		Handler: logRequests(log, compress(h)),
		// Slow clients cannot hold connections open by sending headers a byte at a time.
		ReadHeaderTimeout: 10 * time.Second,
		// Nor by sending the body so: also that of a request nobody reads the body of, such as one
		// refused for its sign-in, which the server reads to its end before it answers. The
		// operations that take files give themselves longer. The event stream has no body, and
		// net/http takes the deadline away once a request is read.
		ReadTimeout:    api.BodyTime,
		IdleTimeout:    2 * time.Minute,
		MaxHeaderBytes: 64 << 10,
		ErrorLog:       slog.NewLogLogger(log.Handler(), slog.LevelWarn),
		// No WriteTimeout: the event stream stays open for as long as a page is.
	}
}

// publicAddress is the address to print for people: the public URL when set, else the address
// listened on, with localhost for "all addresses". port is the one it got, which --listen :0 leaves
// to the system.
func publicAddress(c *config.Config, port string) string {
	if c.PublicURL != "" {
		return c.PublicURL
	}
	scheme := "http"
	if c.TLSCert != "" {
		scheme = "https"
	}
	host, _, _ := net.SplitHostPort(c.Listen)
	if everywhere(c.Listen) {
		host = "localhost"
	}
	return scheme + "://" + net.JoinHostPort(host, port)
}

// setupCode is the code that makes the first admin: kept in a file so that a restart before
// setup prints the same link, and gone once the first admin exists.
func setupCode(ctx context.Context, st *store.Store, data string) (string, error) {
	path := filepath.Join(data, setupCodeFile)
	n, err := st.CountUsers(ctx, st.Read())
	if err != nil {
		return "", err
	}
	if n > 0 {
		os.Remove(path)
		return "", nil
	}
	if c, err := SetupCode(data); err != nil {
		return "", err
	} else if isSetupCode(c) {
		return c, nil
	}
	code := auth.SetupCode()
	if err := os.WriteFile(path, []byte(code+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("writing the setup code: %w", err)
	}
	return code, nil
}

// maintain does the housekeeping: expired sessions every hour, old history once a day by the
// retention settings. last is when something was last stored before this start.
func maintain(ctx context.Context, st *store.Store, sc *settings.Cache, last time.Time, log *slog.Logger) {
	started := time.Now()
	hourly := time.NewTicker(time.Hour)
	defer hourly.Stop()
	lastPrune := time.Time{}
	// The day the issues of warranties and models were last found for: they change as a day
	// begins, in the installation's time zone, and once a day is enough (store/life.go).
	lifeDay := ""
	for {
		if day, err := st.Today(ctx); err == nil && day != lifeDay {
			if _, err := st.RecheckLife(ctx); err != nil && ctx.Err() == nil {
				log.Warn("finding the issues of warranties and models", "error", err)
			} else {
				lifeDay = day
			}
		}
		if err := st.Write(ctx, func(tx *sql.Tx) error { return st.DeleteExpiredSessions(ctx, tx) }); err != nil && ctx.Err() == nil {
			log.Warn("deleting expired sessions", "error", err)
		}
		if err := st.Write(ctx, func(tx *sql.Tx) error {
			return st.PruneStatusRuns(ctx, tx, model.Millis(time.Now().Add(-24*time.Hour).UnixMilli()))
		}); err != nil && ctx.Err() == nil {
			log.Warn("deleting short reads of a day ago", "error", err)
		}
		// Racks that went past the days a check may be due, and the days since in those that did.
		if err := st.Write(ctx, func(tx *sql.Tx) error {
			_, err := st.RecheckOverdue(ctx, tx, sc.Int("health.rack_check_days", 0))
			return err
		}); err != nil && ctx.Err() == nil {
			log.Warn("looking for racks not checked in time", "error", err)
		}
		if time.Since(lastPrune) > 24*time.Hour {
			lastPrune = time.Now()
			// Counted back from now, but from no later than a day after the last thing stored
			// before this start and the time the server has run since (time.Since does not follow
			// the clock when that is set): a server with its clock years ahead would delete all of
			// its history, at its start or a day later.
			from := time.Now()
			if limit := last.Add(24*time.Hour + time.Since(started)); !last.IsZero() && limit.Before(from) {
				from = limit
			}
			days := func(key string, def int) model.Millis {
				return model.Millis(from.Add(-time.Duration(sc.Int(key, def)) * 24 * time.Hour).UnixMilli())
			}
			err := st.Write(ctx, func(tx *sql.Tx) error {
				return st.Prune(ctx, tx, days("retention.fact_changes_days", 365), days("retention.runs_days", 90), days("retention.audit_days", 730), days("retention.issues_days", 365))
			})
			if err == nil {
				err = st.Write(ctx, func(tx *sql.Tx) error { return st.PruneAlerts(ctx, tx, days("retention.alerts_days", 90)) })
			}
			if err == nil {
				err = st.PruneSamples(ctx, days("retention.samples_days", 7), days("retention.sample_hours_days", 180))
			}
			if err != nil && ctx.Err() == nil {
				log.Warn("pruning old history", "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-hourly.C:
		}
	}
}

// logRequests logs failed requests at warn and the rest at debug, with how long they took.
// Requests turned away because the server is busy (503 with Retry-After) come in floods, so
// they are counted and logged at most once every 10 seconds, with how many there were.
func logRequests(log *slog.Logger, next http.Handler) http.Handler {
	var turnedAway, lastNote atomic.Int64
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: 200}
		next.ServeHTTP(rec, r)
		if rec.status == http.StatusServiceUnavailable && w.Header().Get("Retry-After") != "" {
			turnedAway.Add(1)
			now, last := time.Now().UnixNano(), lastNote.Load()
			if now-last >= int64(10*time.Second) && lastNote.CompareAndSwap(last, now) {
				log.Warn("requests turned away while the server was busy", "count", turnedAway.Swap(0), "path", api.LogPath(r.URL.Path))
			}
			return
		}
		level := slog.LevelDebug
		if rec.status >= 500 {
			level = slog.LevelWarn
		}
		log.Log(r.Context(), level, "request", "method", r.Method, "path", api.LogPath(r.URL.Path), "status", rec.status,
			"ms", time.Since(start).Milliseconds(), "id", w.Header().Get("X-Request-ID"))
	})
}

// statusRecorder notes the status a handler wrote.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach the real writer, which the event stream needs to
// flush.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// Flush passes flushes through for the event stream.
func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
