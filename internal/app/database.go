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
	"time"

	"github.com/kanggu12/dcimsum/internal/api"
	"github.com/kanggu12/dcimsum/internal/config"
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

// openDatabase opens a server's database and brings it up to date. One on a server of its own it
// takes for this program first, and stands by for as long as another has it; held is nil for a file,
// which the data folder's lock holds. check is asked before that, so that a server that could not
// start says so now and not on the day it is needed.
func openDatabase(ctx context.Context, c *config.Config, where string, check func(*store.Store) error, log *slog.Logger) (st *store.Store, held *store.Held, err error) {
	if store.KindOf(where) == store.SQLite {
		st, err = store.Open(ctx, where)
		return st, nil, err
	}
	said := false
	for end := time.Now().Add(databaseWait); ; {
		if st, err = store.OpenAsIs(ctx, where); err == nil {
			break
		}
		err = fmt.Errorf("the database at %s: %w", store.Shown(where), err)
		if !store.Gone(err) || time.Now().After(end) || ctx.Err() != nil {
			return nil, nil, err
		}
		if !said {
			log.Info("waiting for the database", "error", err)
			said = true
		}
		if !pause(ctx, time.Second) {
			return nil, nil, ctx.Err()
		}
	}
	if held, err = take(ctx, c, st, check, log); err != nil {
		st.Close()
		return nil, nil, err
	}
	return st, held, nil
}

// take takes an open database for this program, after the one that has it when there is one, and
// brings it up to date.
func take(ctx context.Context, c *config.Config, st *store.Store, check func(*store.Store) error, log *slog.Logger) (*store.Held, error) {
	held, err := st.Hold(ctx)
	// Started together with the one that makes the tables of a new database: there is nothing to
	// stand by for, and no key to check, until it has.
	for errors.Is(err, store.ErrHeld) {
		n, schemaErr := st.SchemaVersion(ctx)
		if schemaErr != nil {
			return nil, schemaErr
		}
		if n > 0 {
			break
		}
		if !pause(ctx, 200*time.Millisecond) {
			return nil, ctx.Err()
		}
		held, err = st.Hold(ctx)
	}
	if errors.Is(err, store.ErrHeld) {
		if err := check(st); err != nil {
			return nil, err
		}
		var hangUp func()
		if hangUp, err = answerStanding(c, log); err != nil {
			return nil, err
		}
		// It goes on answering that it is alive while it brings the database up to date. The port is
		// free again for the server itself when this returns.
		defer hangUp()
		held, err = standBy(ctx, st, log)
	}
	if err != nil {
		return nil, err
	}
	if err = st.Migrate(ctx); err == nil {
		// Once more for a database whose tables were just made.
		err = held.Mark(ctx)
	}
	if err != nil {
		held.Release()
		return nil, err
	}
	return held, nil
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

// standbyLook is how often a server that stands by looks whether the database is free.
const standbyLook = 2 * time.Second

// answerStanding answers every request with a 503 that says that this server stands by, which sends
// a load balancer to the one at work, until the function it returns is called.
func answerStanding(c *config.Config, log *slog.Logger) (hangUp func(), err error) {
	ln, err := net.Listen("tcp", c.Listen)
	if err != nil {
		return nil, listenError(c.Listen, err)
	}
	srv := newServer(log, nil)
	// Without a word in the log for each request: a load balancer asks every few seconds and is told no.
	srv.Handler = under(c.BasePath(), http.HandlerFunc(standing))
	served := make(chan struct{})
	go func() {
		defer close(served)
		if c.TLSCert != "" {
			_ = srv.ServeTLS(ln, c.TLSCert, c.TLSKey)
		} else {
			_ = srv.Serve(ln)
		}
	}()
	return func() {
		srv.Close()
		<-served
	}, nil
}

// standBy waits until no other server has the database and takes it.
func standBy(ctx context.Context, st *store.Store, log *slog.Logger) (*store.Held, error) {
	log.Info("standing by: another dcimsum is at work on the database", "database", st.Shown())
	gone := false
	for {
		if !pause(ctx, standbyLook) {
			return nil, ctx.Err()
		}
		held, err := st.Hold(ctx)
		if err == nil {
			log.Info("the database is free: starting")
			return held, nil
		}
		// A database that does not answer is waited for as long as it takes: this one is here for
		// when things break.
		if away := !errors.Is(err, store.ErrHeld); away != gone && ctx.Err() == nil {
			if gone = away; away {
				log.Warn("the database does not answer; still standing by", "error", err)
			} else {
				log.Info("the database answers again; another dcimsum is at work on it")
			}
		}
	}
}

// standing answers for a server that stands by.
func standing(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Retry-After", "5")
	switch {
	case r.URL.Path == "/api/v1/info" && r.URL.Query().Get("standby") == "ok":
		// For who wants to know that this server is alive, and not whether it is the one at work.
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintln(w, `{"standby":true}`)
	case r.URL.Path == "/api/v1/health":
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprintln(w, `{"status":"standby","database":"another server is at work on it"}`)
	case strings.HasPrefix(r.URL.Path, "/api/"), r.URL.Path == "/mcp":
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(api.Standby())
	default:
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprintln(w, "This dcimsum stands by: another one is at work on the database.")
	}
}
