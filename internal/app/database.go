package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/api"
	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Database is where the data of a server with these settings is, as store.Open takes it: the
// address given, the one in the file named, or else the file in the data folder.
func Database(c *config.Config) (string, error) {
	// A Secret made of a file has the line break at the file's end in it.
	address, from := strings.TrimSpace(c.DatabaseURL), "DCIMSUM_DATABASE_URL"
	if c.DatabaseURLFile != "" {
		if address != "" {
			return "", config.ErrTwoDatabases
		}
		b, err := os.ReadFile(c.DatabaseURLFile)
		if err != nil {
			return "", fmt.Errorf("reading the database's address: %w", err)
		}
		if address, from = strings.TrimSpace(string(b)), c.DatabaseURLFile; address == "" {
			return "", fmt.Errorf("%s is empty; it should hold the database's address", from)
		}
	}
	if address == "" {
		return filepath.Join(c.Data, dbFile), nil
	}
	if err := store.CheckAddress(address); err != nil {
		return "", fmt.Errorf("the database's address in %s: %w", from, err)
	}
	return address, nil
}

// databaseWait is how long a starting server waits for its database to answer: after a power cut
// the two start at once. Tests make it shorter.
var databaseWait = time.Minute

// openDatabase opens a server's database and brings it up to date. check is asked first, so that a
// server with another key changes nothing in it.
func openDatabase(ctx context.Context, where string, check func(*store.Store) error, log *slog.Logger) (*store.Store, error) {
	if store.KindOf(where) == store.SQLite {
		return store.Open(ctx, where)
	}
	var st *store.Store
	said := false
	for end := time.Now().Add(databaseWait); ; {
		var err error
		if st, err = store.OpenAsIs(ctx, where); err == nil {
			break
		}
		err = fmt.Errorf("the database at %s: %w", store.Shown(where), err)
		if !store.Gone(err) || time.Now().After(end) || ctx.Err() != nil {
			return nil, err
		}
		if !said {
			log.Info("waiting for the database", "error", err)
			said = true
		}
		if !pause(ctx, time.Second) {
			return nil, ctx.Err()
		}
	}
	n, err := st.SchemaVersion(ctx)
	if err == nil && n > 0 {
		err = check(st)
	}
	if err == nil {
		// Servers of an older version that are at work on it end by themselves: they can store
		// nothing more in it.
		err = st.Migrate(ctx)
		for said := false; store.Locked(err) || errors.Is(err, store.ErrHeld); err = st.Migrate(ctx) {
			if !said {
				log.Info("waiting to bring the database up to date: another server is storing something in it", "database", st.Shown())
				said = true
			}
			if !pause(ctx, time.Second) {
				break
			}
		}
	}
	if err != nil {
		st.Close()
		return nil, err
	}
	return st, nil
}

// joinSoon is how long a server has to be one of those on the database before it says that it waits.
const joinSoon = 2 * time.Second

// join makes this server one of those on the database. While a command is at work that no server may
// work beside, as one that puts a backup back, or another server stores something large, it waits and
// says so to whoever asks.
func join(ctx context.Context, c *config.Config, ln net.Listener, st *store.Store, me model.Server, log *slog.Logger) (*store.Member, error) {
	var m *store.Member
	var err error
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if m, err = st.Join(ctx, me); !errors.Is(err, store.ErrHeld) && !store.Gone(err) && !store.Locked(err) {
				return
			}
			if !pause(ctx, time.Second) {
				err = ctx.Err()
				return
			}
		}
	}()
	select {
	case <-done:
		return m, err
	case <-time.After(joinSoon):
	}
	log.Info("waiting for the database: a command is at work on it that no server may work beside, or another server is storing something large", "database", st.Shown())
	hangUp := answerWaiting(c, ln, log)
	defer hangUp()
	<-done
	return m, err
}

// pause waits for d; false when ctx ended before.
func pause(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// answerWaiting answers every request with a 503, which sends a load balancer to another server,
// until the function it returns is called.
func answerWaiting(c *config.Config, ln net.Listener, log *slog.Logger) (hangUp func()) {
	srv := newServer(log, nil)
	// Without a word in the log for each request: a load balancer asks every few seconds and is told no.
	srv.Handler = under(c.BasePath(), http.HandlerFunc(waiting))
	served := make(chan struct{})
	// The port is the server's own, and stays open when this is done with it.
	kept := &keptOpen{Listener: ln, done: make(chan struct{})}
	go func() {
		defer close(served)
		if c.TLSCert != "" {
			_ = srv.ServeTLS(kept, c.TLSCert, c.TLSKey)
		} else {
			_ = srv.Serve(kept)
		}
	}()
	return func() {
		srv.Close()
		<-served
	}
}

// keptOpen is a listener whose Close ends the one who accepts from it and leaves the port open.
type keptOpen struct {
	net.Listener
	once sync.Once
	done chan struct{}
}

func (k *keptOpen) Accept() (net.Conn, error) {
	for {
		select {
		case <-k.done:
			return nil, net.ErrClosed
		default:
		}
		t, ok := k.Listener.(interface{ SetDeadline(time.Time) error })
		if ok {
			_ = t.SetDeadline(time.Now().Add(200 * time.Millisecond))
		}
		c, err := k.Listener.Accept()
		var late net.Error
		if err != nil && errors.As(err, &late) && late.Timeout() {
			continue
		}
		return c, err
	}
}

func (k *keptOpen) Close() error {
	k.once.Do(func() {
		close(k.done)
		if t, ok := k.Listener.(interface{ SetDeadline(time.Time) error }); ok {
			_ = t.SetDeadline(time.Time{})
		}
	})
	return nil
}

// waiting answers for a server that waits.
func waiting(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Retry-After", "5")
	switch {
	case r.URL.Path == "/api/v1/health":
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprintln(w, `{"status":"waiting","database":"a command is at work on it"}`)
	case strings.HasPrefix(r.URL.Path, "/api/"), r.URL.Path == "/mcp":
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(api.Waiting())
	default:
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprintln(w, "This dcimsum waits: a command is at work on its database, such as one that puts a backup back.")
	}
}
