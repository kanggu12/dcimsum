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
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/kanggu12/dcimsum/internal/api"
	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/peers"
	"github.com/kanggu12/dcimsum/internal/settings"
	"github.com/kanggu12/dcimsum/internal/shell"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
	"github.com/kanggu12/dcimsum/internal/version"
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
	st, err := openDatabase(ctx, database, func(st *store.Store) error {
		if key == "" {
			// A change of the key may have been cut off between the database and the file.
			if err := SettleKey(ctx, st, c.Data); err != nil {
				return err
			}
			if v, err = vault.Load(keyPath, ""); err != nil {
				return err
			}
		}
		if fits, checked, err := keyFits(ctx, st, v); err != nil || fits || !checked {
			return err
		}
		return wrongKey(where)
	}, log)
	if err == nil {
		defer st.Close()
		err = CheckKey(ctx, st, v, where)
	}
	if err != nil {
		if newKey {
			// The key was made just now and is not known to be the database's: it goes again, so that
			// nobody takes it for the old one, which can be put back in its place.
			os.Remove(keyPath)
		}
		if ctx.Err() != nil {
			// Told to stop while it waited for the database.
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
	code, err := setupCode(ctx, st, v, c.Data)
	if err != nil {
		return err
	}
	b := &base{
		c: c, st: st, v: v, sc: sc, ev: events.New(), log: log, code: code,
		codeUsed: func() { removeSetupCode(c.Data) }, now: &current{}, limits: api.NewLimits(),
	}
	now := b.now
	var member *store.Member
	if st.Kind() == store.SQLite {
		k, err := b.lead(ctx, 0)
		if err != nil {
			return err
		}
		now.Store(k)
	} else {
		me, err := self(c, ln, database)
		if err != nil {
			return err
		}
		if member, err = join(ctx, c, ln, st, me, log); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		// Last of all, so that no other takes over before what this one did is at its end.
		defer member.Leave()
		b.member = member
		b.forward = peers.NewForwarder(member, v.Derive("between servers"), log, api.NotPassedOn)
		k, err := b.idle()
		if err != nil {
			return err
		}
		now.Store(k)
		log.Info("one of the servers on the database", "servers", member.Others()+1, "address", me.Address)
	}
	srv := newServer(log, now)
	log.Info("dcimsum started", "version", version.String(), "listen", ln.Addr().String(), "data", c.Data, "database", st.Shown())
	if code != "" {
		_, port, _ := net.SplitHostPort(ln.Addr().String())
		WriteSetupLinks(out, c, port, code, "dcimsum")
	}
	// What goes on between the servers ends after what this one does for the last time as the leader.
	var beside sync.WaitGroup
	between, apart := context.WithCancel(context.WithoutCancel(ctx))
	defer beside.Wait()
	defer apart()
	following := make(chan struct{})
	if member == nil {
		close(following)
	} else {
		beside.Add(4)
		go func() {
			defer beside.Done()
			tellDisk(between, c, member, log)
		}()
		go func() {
			defer beside.Done()
			b.forward.Watch(between)
		}()
		go func() {
			defer beside.Done()
			b.keepSettings(between)
		}()
		go func() {
			defer beside.Done()
			peers.NewRelay(member, b.ev, log, func(ctx context.Context, e events.Event) { b.heard(ctx, now, e) }).Run(between)
		}()
		go func() {
			defer close(following)
			b.follow(ctx, member, now)
		}()
	}
	errc := make(chan error, 1)
	go func() {
		if c.TLSCert != "" {
			errc <- srv.ServeTLS(ln, c.TLSCert, c.TLSKey)
		} else {
			errc <- srv.Serve(ln)
		}
	}()
	var ended error
	select {
	case ended = <-errc:
	case <-st.Outdated():
		// What starts this server again finds a database that is newer than it.
		ended = store.ErrOutdated
	case <-stopped.Done():
	}
	end()
	log.Info("stopping")
	<-following
	stopCtx, cancel := context.WithTimeout(context.Background(), coreStop)
	defer cancel()
	// Open event streams would keep Shutdown waiting for its whole time; closing the broker
	// ends them first.
	b.ev.Close()
	// The consoles too, which Shutdown does not know of.
	now.Load().api.CloseConsoles()
	srv.Shutdown(stopCtx)
	now.Load().stop(stopCtx)
	log.Info("stopped")
	return ended
}

// heard is told of what happened on another server, before the pages are.
func (b *base) heard(ctx context.Context, now *current, e events.Event) {
	if e.Type == "resync" || e.Entity == "settings" {
		if err := b.sc.Reload(ctx); err != nil && ctx.Err() == nil {
			b.log.Warn("reading the settings that another server changed", "error", err)
		}
	}
	now.Load().api.Heard(e)
}

// keepSettings reads the settings again now and then until ctx ends, for when what another server
// changed was told while the database did not answer.
func (b *base) keepSettings(ctx context.Context) {
	for pause(ctx, time.Minute) {
		_ = b.sc.Reload(ctx)
	}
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

// setupCodeMeta is where the database keeps what the code of its installation is made of.
const setupCodeMeta = "setup.code_of"

// setupCode is the code that makes the first admin: kept in a file so that a restart before
// setup prints the same link, and gone once the first admin exists. Servers on one database have the
// same: it is made of the secret key, which each of them has, and of a value in the database, so that
// it is another one for each installation.
func setupCode(ctx context.Context, st *store.Store, v *vault.Vault, data string) (string, error) {
	path := filepath.Join(data, setupCodeFile)
	n, err := st.CountUsers(ctx, st.Read())
	if err != nil {
		return "", err
	}
	if n > 0 {
		os.Remove(path)
		return "", nil
	}
	code := auth.SetupCode()
	if st.Kind() != store.SQLite {
		var of string
		err := st.Write(ctx, func(tx *sql.Tx) (err error) {
			if of, err = st.GetMeta(ctx, tx, setupCodeMeta); err != nil || of != "" {
				return err
			}
			of = auth.SetupCode()
			return st.SetMeta(ctx, tx, setupCodeMeta, of)
		})
		if err != nil {
			return "", err
		}
		code = auth.SetupCodeOf(v.Derive("setup code " + of))
	} else if c, err := SetupCode(data); err != nil {
		return "", err
	} else if isSetupCode(c) {
		return c, nil
	}
	if err := os.WriteFile(path, []byte(code+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("writing the setup code: %w", err)
	}
	return code, nil
}

// maintain does the housekeeping: expired sessions every hour, old history once a day by the
// retention settings. last is when something was last stored before this start.
func maintain(ctx context.Context, st *store.Store, ev *events.Broker, sc *settings.Cache, last time.Time, log *slog.Logger) {
	started := time.Now()
	hourly := time.NewTicker(time.Hour)
	defer hourly.Stop()
	lastPrune := time.Time{}
	// The day the issues of warranties and models were last found for: they change as a day
	// begins, in the installation's time zone, and once a day is enough (store/life.go).
	lifeDay := ""
	for {
		if day, err := st.Today(ctx); err == nil && day != lifeDay {
			changed, err := st.RecheckLife(ctx)
			if err != nil && ctx.Err() == nil {
				log.Warn("finding the issues of warranties and models", "error", err)
			} else {
				lifeDay = day
			}
			// A page that stays open over the night has them too.
			ev.ChangedAll("device", changed)
			if len(changed) > 0 {
				ev.Changed("issue", 0)
			}
		}
		if err := st.Write(ctx, func(tx *sql.Tx) error { return st.DeleteExpiredSessions(ctx, tx) }); err != nil && ctx.Err() == nil {
			log.Warn("deleting expired sessions", "error", err)
		}
		// The rows that were deleted are said by the log below; the short reads of an hour are nothing new.
		if _, err := st.Prune(ctx, store.Ends{ShortRuns: model.Millis(time.Now().Add(-time.Duration(sc.Int("retention.short_runs_hours", 24)) * time.Hour).UnixMilli())}); err != nil && ctx.Err() == nil {
			log.Warn("deleting old short reads", "error", err)
		}
		if err := st.PruneTaken(ctx); err != nil && ctx.Err() == nil {
			log.Warn("deleting the numbers of readings that no gateway has any more", "error", err)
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
			began := time.Now()
			gone, err := st.Prune(ctx, store.Ends{Changes: days("retention.fact_changes_days", 365), Runs: days("retention.runs_days", 90), Audit: days("retention.audit_days", 730),
				Issues: days("retention.issues_days", 365), Alerts: days("retention.alerts_days", 90),
				Serial: days("retention.serial_days", 30), Events: days("retention.events_days", 365)})
			if err == nil {
				err = st.PruneSamples(ctx, days("retention.samples_days", 7), days("retention.sample_hours_days", 180), days("retention.energy_days", 1130))
			}
			if err == nil {
				err = st.PruneReliability(ctx, days("retention.reliability_days", 1130))
			}
			if err == nil {
				var n int64
				n, err = st.PruneTextPictures(ctx, from)
				gone += n
			}
			var back int64
			if err == nil {
				back, err = st.GiveBack(ctx)
			}
			if err != nil && ctx.Err() == nil {
				log.Warn("pruning old history", "error", err)
			} else if gone > 0 || back > 0 {
				log.Info("old history deleted", "rows", gone, "given_back_mb", back>>20, "took", time.Since(began).Round(time.Millisecond))
			}
			// After it, so that a day's size is without what was over.
			if err := st.MeasureStorage(ctx); err != nil && ctx.Err() == nil {
				log.Warn("looking at the size of the data", "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-hourly.C:
		}
	}
}

// rollPlaces keeps the power and the air of places added up by the hour (store.RollPlaces): each hour
// once it is over, and after a start those that were there before, a day at a time.
func rollPlaces(ctx context.Context, st *store.Store, sc *settings.Cache, log *slog.Logger) {
	for {
		more, err := st.RollPlaces(ctx, time.Now())
		if err != nil && ctx.Err() == nil {
			log.Warn("adding up the power of racks and rooms", "error", err)
		}
		// And the most that each device drew, for the list of models.
		again, err2 := st.RollPeaks(ctx, time.Now())
		if err2 != nil && ctx.Err() == nil {
			log.Warn("looking for the highest power of the devices", "error", err2)
		}
		// And what the meters of the sites and rooms say, for the report of the energy.
		if err := st.RollEnergy(ctx, time.Now()); err != nil && ctx.Err() == nil {
			log.Warn("keeping the hours of the meters", "error", err)
		}
		// And when the devices were watched and what was wrong with them, for the numbers of reliability.
		rest, err3 := st.RollReliability(ctx, time.Now(), readApart(sc))
		if err3 != nil && ctx.Err() == nil {
			log.Warn("keeping when the devices were watched", "error", err3)
		}
		// Between two days of the past others have their turn; an hour that is over is found soon enough
		// by looking every few minutes, as a graph adds it up by itself until then.
		wait := 5 * time.Minute
		if more && err == nil || again && err2 == nil || rest && err3 == nil {
			wait = 200 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// readApart is how far apart two reads of a device can be when all is well: twice the longest time between two of them.
func readApart(sc *settings.Cache) time.Duration {
	longest := sc.Int("collect.bmc_status_interval_min", 5)
	for _, way := range []string{"ssh", "snmp"} {
		every := sc.Int("collect."+way+"_status_interval_min", 5)
		if every == 0 {
			// Without the short reads there are the full ones alone.
			every = sc.Int("collect."+way+"_interval_min", 360)
			if way == "snmp" {
				every = sc.Int("collect.snmp_full_interval_min", 360)
			}
		}
		longest = max(longest, every)
	}
	return 2 * time.Duration(longest) * time.Minute
}

// fillFirmware reads the firmware of the devices out of what was collected before dcimsum kept it by itself. It is done
// once after an upgrade; a start after that finds nothing to do.
func fillFirmware(ctx context.Context, st *store.Store, ev *events.Broker, log *slog.Logger) {
	n, err := st.FillFirmware(ctx)
	if err != nil && ctx.Err() == nil {
		log.Warn("reading the firmware of the devices out of their facts", "error", err)
	}
	if n > 0 {
		log.Info("read the firmware of the devices out of their facts", "devices", n)
		// A list that is open already has them now.
		ev.Changed("device", 0)
	}
}

// logRequests logs failed requests at warn and the rest at debug, with how long they took.
// Requests turned away because the server is busy (503 with Retry-After) come in floods, so
// they are counted and logged at most once every 10 seconds, with how many there were.
func logRequests(log *slog.Logger, next http.Handler) http.Handler {
	var turnedAway, lastNote atomic.Int64
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: 200, start: start}
		if r.Body != nil && r.Body != http.NoBody {
			rec.body = &openBody{ReadCloser: r.Body, asks: r.Header.Get("Expect") != ""}
			r.Body = rec.body
		}
		next.ServeHTTP(rec, r)
		if rec.status == http.StatusServiceUnavailable && w.Header().Get("Retry-After") != "" {
			turnedAway.Add(1)
			now, last := time.Now().UnixNano(), lastNote.Load()
			if now-last >= int64(10*time.Second) && lastNote.CompareAndSwap(last, now) {
				log.Warn("requests turned away for the moment", "count", turnedAway.Swap(0), "path", api.LogPath(r.URL.Path))
			}
			return
		}
		level := slog.LevelDebug
		if rec.status >= 500 && r.Context().Err() == nil {
			// One that the browser itself broke off, as when somebody goes to the next page, is nobody's failure.
			level = slog.LevelWarn
		}
		log.Log(r.Context(), level, "request", "method", r.Method, "path", api.LogPath(r.URL.Path), "status", rec.status,
			"ms", time.Since(start).Milliseconds(), "id", w.Header().Get("X-Request-ID"))
	})
}

// openBody is a request's body that stays open when its reader closes it, for a refusal to hear the rest of it.
// The server itself closes the one within.
type openBody struct {
	io.ReadCloser
	// asks is that the client waits to be told to send it (Expect: 100-continue), which the first read does.
	asks, begun bool
}

func (b *openBody) Read(p []byte) (int, error) {
	b.begun = true
	return b.ReadCloser.Read(p)
}

func (b *openBody) Close() error { return nil }

// statusRecorder notes the status a handler wrote.
type statusRecorder struct {
	http.ResponseWriter
	body   *openBody
	status int
	start  time.Time
}

// mostHeard is how much of a refused body is still read before the refusal goes out: twice the largest
// file that is taken in.
const mostHeard = 64 << 20

// hearOut reads the rest of a body that is refused, such as a file that is too large. With some of it on its
// way the end of the connection reached the sender before the answer, and what a browser other than Chromium
// then told was that the server does not respond.
func (r *statusRecorder) hearOut(code int) {
	// One that waits to be told to send its body reads the refusal, and sends nothing.
	if r.body == nil || r.body.asks && !r.body.begun {
		return
	}
	// Not for longer than any other body: a client that stops halfway is not waited for. One that is too large was
	// being read, and has what is left of its own time, which is longer for a file.
	if code != http.StatusRequestEntityTooLarge && http.NewResponseController(r.ResponseWriter).SetReadDeadline(time.Now().Add(api.BodyTime)) != nil {
		return
	}
	_, _ = io.CopyN(io.Discard, r.body, mostHeard)
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	// One that did not come in time (408) has been waited for already.
	if code >= 400 && code != http.StatusRequestTimeout {
		r.hearOut(code)
	}
	// How long this server worked on it: a page tells the line's share of the time by it.
	r.Header().Set("Server-Timing", fmt.Sprintf("app;dur=%.1f", float64(time.Since(r.start).Microseconds())/1000))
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
