package clusters

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// Times of the engine.
const (
	// readEvery is how often a cluster is read.
	readEvery = time.Minute
	// lookEvery is how often it is looked at which are due, so that one just added is read soon.
	lookEvery = 2 * time.Second
	// atOnce is how many clusters are read at the same time.
	atOnce = 4
	// After refusals refused sign-ins in a row the next try waits for refusedGap: a directory behind a
	// proxy locks an account that keeps coming with a wrong password. A change of the cluster, or a
	// reading by hand, tries at once.
	refusals   = 3
	refusedGap = 15 * time.Minute
)

// Standin answers for the clusters of the example, which do not exist. ok is false for any other.
type Standin interface {
	Cluster(ctx context.Context, c *model.Cluster, at time.Time) (r *model.ClusterReading, ok bool)
}

// Options are the parts an engine works with.
type Options struct {
	Store *store.Store
	Vault *vault.Vault
	Log   *slog.Logger
	// Real reads a secret that is in a secret store; nil where none is.
	Real func(ctx context.Context, secret string) (string, error)
	// Ask runs a script on a device over the way that collection has to it.
	Ask func(ctx context.Context, device int64, script string) ([]byte, error)
	// Standin is nil where there is no example.
	Standin Standin
	// ThisHost lets addresses be this server's own.
	ThisHost bool
	// Changed is told of a cluster that was read, with the devices something changed for.
	Changed func(cluster int64, devices []int64)
}

// Engine reads every cluster once a minute.
type Engine struct {
	o   Options
	now func() time.Time

	mu    sync.Mutex
	known map[int64]*state

	slots  chan struct{}
	wg     sync.WaitGroup
	cancel context.CancelFunc
}

// state is what the engine keeps of a cluster between readings.
type state struct {
	// busy holds one thing while the cluster is read: a reading by hand waits for the one at work.
	busy chan struct{}
	// The rest is read and written by whoever is busy with it, and next under the engine's lock.
	version int64
	kept    *Kept
	refused int
	class   string
	next    time.Time
}

// New makes an engine. Start starts it.
func New(o Options) *Engine {
	if o.Changed == nil {
		o.Changed = func(int64, []int64) {}
	}
	return &Engine{o: o, now: time.Now, known: map[int64]*state{}, slots: make(chan struct{}, atOnce)}
}

// Start reads the clusters until Stop.
func (e *Engine) Start(ctx context.Context) {
	ctx, e.cancel = context.WithCancel(ctx)
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		t := time.NewTicker(lookEvery)
		defer t.Stop()
		for {
			if err := e.look(ctx); err != nil && ctx.Err() == nil {
				e.o.Log.Error("looking which clusters to read", "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

// Stop ends the engine and waits for the readings on their way, which are cut off.
func (e *Engine) Stop() {
	if e.cancel == nil {
		return
	}
	e.cancel()
	e.wg.Wait()
}

// of is the state of a cluster.
func (e *Engine) of(id int64) *state {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.known[id]
	if s == nil {
		s = &state{busy: make(chan struct{}, 1)}
		e.known[id] = s
	}
	return s
}

// look starts the readings that are due.
func (e *Engine) look(ctx context.Context) error {
	list, err := e.o.Store.ListClusters(ctx, e.o.Store.Read())
	if err != nil {
		return err
	}
	there := map[int64]bool{}
	for i := range list {
		c := &list[i]
		there[c.ID] = true
		if !c.Enabled {
			continue
		}
		s := e.of(c.ID)
		select {
		case s.busy <- struct{}{}:
		default:
			// Being read.
			continue
		}
		// Changed since: at once, whatever it waited for.
		if s.version == c.Version && e.now().Before(s.next) {
			<-s.busy
			continue
		}
		select {
		case e.slots <- struct{}{}:
		default:
			// As many as go at once are on their way; the next look has room.
			<-s.busy
			continue
		}
		e.wg.Add(1)
		go func() {
			defer e.wg.Done()
			defer func() { <-e.slots; <-s.busy }()
			e.read(ctx, c, s)
		}()
	}
	// What is kept of clusters that are gone goes too.
	e.mu.Lock()
	defer e.mu.Unlock()
	for id := range e.known {
		if !there[id] {
			delete(e.known, id)
		}
	}
	return nil
}

// ReadNow reads a cluster at once, also one that is turned off, and stores what it says. Why it could
// not be read is stored with the cluster, and is no error here.
func (e *Engine) ReadNow(ctx context.Context, id int64) error {
	s := e.of(id)
	select {
	case s.busy <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.busy }()
	c, err := e.o.Store.GetCluster(ctx, e.o.Store.Read(), id)
	if err != nil {
		return err
	}
	return e.read(ctx, c, s)
}

// read reads one cluster and stores how it went. The caller is busy with its state.
func (e *Engine) read(ctx context.Context, c *model.Cluster, s *state) error {
	if s.version != c.Version {
		// Another address, or another token: nothing of before holds. busy is not written, also not with what it is: who is
		// not busy with the state looks at it.
		s.version, s.kept, s.refused, s.class, s.next = c.Version, &Kept{}, 0, c.Error, time.Time{}
	}
	now := e.now()
	s.next = now.Add(readEvery)
	r, err := e.ask(ctx, c, s.kept, now)
	if ctx.Err() != nil {
		// Cut off by the end of the server, or by the one who asked leaving.
		return ctx.Err()
	}
	class := ""
	if err != nil {
		class = collect.ClassOf(err)
	}
	if class == collect.AuthFailed {
		if s.refused++; s.refused >= refusals {
			s.next = now.Add(refusedGap)
		}
	} else {
		s.refused = 0
	}
	// Said once when it begins and once when it is over, and not every minute.
	if class != s.class {
		if class != "" {
			e.o.Log.Warn("a cluster cannot be read", "cluster", c.Name, "class", class, "error", err)
		} else {
			e.o.Log.Info("a cluster can be read again", "cluster", c.Name)
		}
		s.class = class
	}
	var devices []int64
	at := model.Millis(now.UnixMilli())
	werr := e.o.Store.Write(store.MayBeLost(ctx), func(tx *sql.Tx) (werr error) {
		if err != nil {
			if werr = e.o.Store.FailClusterReading(ctx, tx, c.ID, c.Version, class, err.Error(), at); werr == nil {
				// Devices may have come or been renamed all the same.
				devices, werr = e.o.Store.RematchCluster(ctx, tx, c.ID)
			}
			return werr
		}
		devices, werr = e.o.Store.StoreClusterReading(ctx, tx, c.ID, c.Version, r, at)
		return werr
	})
	switch {
	case errors.Is(werr, store.ErrChanged):
		// Read with settings that are old by now: the next look reads it with the new ones.
		s.next = now
		return nil
	case werr != nil:
		if ctx.Err() == nil {
			e.o.Log.Error("storing what a cluster said", "cluster", c.Name, "error", werr)
		}
		return werr
	}
	e.o.Changed(c.ID, devices)
	return nil
}

// ask reads a cluster with its stored secret.
func (e *Engine) ask(ctx context.Context, c *model.Cluster, kept *Kept, now time.Time) (*model.ClusterReading, error) {
	if e.o.Standin != nil {
		if r, ok := e.o.Standin.Cluster(ctx, c, now); ok {
			tidy(r)
			return r, nil
		}
	}
	sealed, err := e.o.Store.ClusterSecret(ctx, e.o.Store.Read(), c.ID)
	if err != nil {
		return nil, err
	}
	secret, err := e.o.Vault.OpenCluster(c.ID, sealed)
	if err != nil {
		return nil, collect.Errorf(collect.NotConfigured, "the stored secret cannot be opened: %v; it has to be given again", err)
	}
	if secret, err = e.real(ctx, secret); err != nil {
		return nil, err
	}
	return e.Try(ctx, &c.ClusterFields, secret, kept, now)
}

func (e *Engine) real(ctx context.Context, secret string) (string, error) {
	if e.o.Real == nil {
		return secret, nil
	}
	return e.o.Real(ctx, secret)
}

// Try reads a cluster that may not be stored yet, and stores nothing.
func (e *Engine) Try(ctx context.Context, f *model.ClusterFields, secret string, kept *Kept, now time.Time) (r *model.ClusterReading, err error) {
	// What came from outside must not end the server, whatever it is.
	defer func() {
		if p := recover(); p != nil {
			e.o.Log.Error("reading a cluster stopped on an internal fault", "cluster", f.Name, "panic", p, "stack", string(debug.Stack()))
			r, err = nil, collect.Errorf(collect.Internal, "the reading stopped on an internal fault")
		}
	}()
	src := Source{Fields: f, Secret: secret, ThisHost: e.o.ThisHost, Kept: kept, Now: now}
	if f.DeviceID != nil && e.o.Ask != nil {
		device := *f.DeviceID
		src.Run = func(ctx context.Context, script string) ([]byte, error) { return e.o.Ask(ctx, device, script) }
	}
	return Read(ctx, src)
}

// ThisHost is whether a cluster may be at this server's own addresses.
func (e *Engine) ThisHost() bool { return e.o.ThisHost }
