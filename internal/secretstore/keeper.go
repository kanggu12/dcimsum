package secretstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// How long what was read is good for. Tests make them shorter.
var (
	// every is how often all of it is read anew, beside those who use it: nobody waits for a store while a
	// device is read, and a password that was changed there is used a minute later.
	every = time.Minute
	// fresh is how old what was read may be for whoever uses it: on a server that does not lead, which
	// reads only what it is asked for, that is all there is.
	fresh = 90 * time.Second
	// stale is for how long it is still used while the store does not answer: a Vault that is sealed for an
	// hour does not end the collection from every device.
	stale = time.Hour
	// again is how long after a failure a store is asked once more for those who use it.
	again = 15 * time.Second
	// patience is how long someone waits for a store who could go on with what was read before.
	patience = time.Second
	// readTime bounds one reading, with signing in to the store.
	readTime = 3 * requestTime
)

// atOnce is how many secrets of one store are read at the same time when all of them are.
const atOnce = 8

// Options are what a keeper works with.
type Options struct {
	Store  *store.Store
	Vault  *vault.Vault
	Events *events.Broker
	Log    *slog.Logger
	// ThisHost lets a store be on this server's own machine.
	ThisHost bool
}

// Keeper reads the secrets that are in stores, and keeps them in memory for as long as they are good.
type Keeper struct {
	Options

	mu     sync.Mutex
	stores map[int64]*kept
}

// kept is what is known of one store, as it is set up in one version of it.
type kept struct {
	version int64
	src     *Source

	// signing is held while the session is made: the others wait for it, and not for each their own.
	signing chan struct{}
	session *session

	// mu is never held for longer than it takes to look.
	mu     sync.Mutex
	values map[Place]*value
	// down is why the store did not answer at all when it was last asked, and downAt when that was. It is
	// of the store and not of a secret: one that is silent is not asked for each of a hundred in turn.
	down   error
	downAt time.Time
}

// value is what was read at a place.
type value struct {
	v  *Value
	at time.Time
	// err is why the last reading failed, and failed when that was.
	err    error
	failed time.Time
	// used is when somebody last asked for it.
	used time.Time
	// reading is closed when the reading that is on its way, since began, has ended.
	reading chan struct{}
	began   time.Time
}

func newKept(version int64, src *Source) *kept {
	return &kept{version: version, src: src, signing: make(chan struct{}, 1), values: map[Place]*value{}}
}

// New makes a keeper. It reads what it is asked for, and by itself from Start on.
func New(o Options) *Keeper { return &Keeper{Options: o, stores: map[int64]*kept{}} }

// of is what is kept of a store, begun anew when its settings are others than they were.
func (k *Keeper) of(ctx context.Context, q store.Querier, id int64) (*kept, error) {
	st, err := k.Store.GetSecretStore(ctx, q, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, collect.Errorf(collect.NotConfigured, "secret store %d does not exist", id)
	}
	if err != nil {
		return nil, &collect.Error{Class: collect.Internal, Detail: "reading a secret store", Err: err}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if o := k.stores[id]; o != nil && o.version == st.Version {
		return o, nil
	}
	sealed, err := k.Store.SecretStoreSecret(ctx, q, id)
	if err != nil {
		return nil, &collect.Error{Class: collect.Internal, Detail: "reading a secret store", Err: err}
	}
	secret, err := k.Vault.OpenStore(id, sealed)
	if err != nil {
		return nil, &collect.Error{Class: collect.Internal, Detail: "the token of the secret store " + st.Name + " cannot be opened", Err: err}
	}
	if was := k.stores[id]; was != nil {
		go was.end(nil)
	}
	o := newKept(st.Version, &Source{Fields: &st.SecretStoreFields, Secret: secret, ThisHost: k.ThisHost})
	k.stores[id] = o
	return o, nil
}

// placeOf is where a credential's secret is.
func placeOf(c *model.Credential) Place {
	return Place{Path: c.Path, Field: c.Field, PassphraseField: c.PassphraseField}
}

// Secret is what is known of the secret of a credential that is in a store, or why it cannot be had. It
// waits for nothing.
func (k *Keeper) Secret(ctx context.Context, q store.Querier, c *model.Credential) (vault.Secret, bool, error) {
	o, err := k.of(ctx, q, *c.StoreID)
	if err != nil {
		return vault.Secret{}, false, err
	}
	v, err := o.known(placeOf(c), fresh)
	if err != nil {
		var e *collect.Error
		if errors.As(err, &e) {
			// Why a device could not be read is not the device's fault, whatever the store said: with its
			// own class a refused token would count as the device refusing the credential.
			return vault.Secret{}, false, &collect.Error{Class: collect.SecretStore, Detail: "secret store " + c.StoreName + ": " + e.Detail}
		}
		return vault.Secret{}, false, err
	}
	if v == nil {
		return vault.Secret{}, false, nil
	}
	return v.Secret, true, nil
}

// Fetch asks the store for the secret of a credential, unless another did meanwhile. How it went is what
// Secret says next.
func (k *Keeper) Fetch(ctx context.Context, c *model.Credential) {
	if o, err := k.of(ctx, k.Store.Read(), *c.StoreID); err == nil {
		_, _ = o.get(ctx, placeOf(c), fresh)
	}
}

// known is what is known of a place without asking, and nil when it has to be asked for: when what was
// read is older than age.
func (o *kept) known(p Place, age time.Duration) (*Value, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.look(p, age)
}

// look is known, with mu held.
func (o *kept) look(p Place, age time.Duration) (*Value, error) {
	have := o.values[p]
	if have != nil {
		have.used = time.Now()
	}
	silent := o.down != nil && time.Since(o.downAt) < again
	switch {
	case have != nil && have.v != nil && time.Since(have.at) < age:
		return have.v, nil
	case have != nil && have.v != nil && time.Since(have.at) < stale && (silent || have.reading != nil && time.Since(have.began) >= patience):
		return have.v, nil
	case silent:
		return nil, o.down
	case have != nil && have.err != nil && time.Since(have.failed) < again:
		return have.old()
	}
	return nil, nil
}

// get is what is at a place, read again when what is known is older than age.
func (o *kept) get(ctx context.Context, p Place, age time.Duration) (*Value, error) {
	for {
		o.mu.Lock()
		if v, err := o.look(p, age); v != nil || err != nil {
			o.mu.Unlock()
			return v, err
		}
		done := o.begin(p)
		have := o.values[p]
		before, at := have.v, have.at
		o.mu.Unlock()
		// Whoever has the one from before waits a moment for a new one, and goes on with that: a store that is
		// silent would otherwise hold up each collection that needs it.
		var enough <-chan time.Time
		if before != nil && time.Since(at) < stale {
			t := time.NewTimer(patience)
			defer t.Stop()
			enough = t.C
		}
		select {
		case <-done:
		case <-enough:
			return before, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// refresh reads a place now, whatever is known of it, and says how that went. was is what was known before.
func (o *kept) refresh(ctx context.Context, p Place) (v, was *Value, err error) {
	o.mu.Lock()
	if have := o.values[p]; have != nil {
		was = have.v
	}
	done := o.begin(p)
	o.mu.Unlock()
	select {
	case <-done:
	case <-ctx.Done():
		return nil, was, ctx.Err()
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	have := o.values[p]
	if have == nil {
		return nil, was, collect.Errorf(collect.Internal, "the secret was let go of while it was read")
	}
	if have.err != nil {
		return nil, was, have.err
	}
	return have.v, was, nil
}

// begin has a place read, unless that is on its way, and gives what is closed when it was. mu is held. It
// goes on when whoever began it has gone: the others wait for it too.
func (o *kept) begin(p Place) <-chan struct{} {
	have := o.values[p]
	if have == nil {
		have = &value{used: time.Now()}
		o.values[p] = have
	}
	if have.reading != nil {
		return have.reading
	}
	done := make(chan struct{})
	have.reading, have.began = done, time.Now()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), readTime)
		defer cancel()
		v, err := o.read(ctx, p)
		o.mu.Lock()
		defer o.mu.Unlock()
		// What nobody asked for in a long time is not kept: a server that does not lead reads only what a
		// console or a sign-in needs.
		for at, old := range o.values {
			if at != p && old.reading == nil && time.Since(old.used) > stale {
				delete(o.values, at)
			}
		}
		if err == nil {
			have.v, have.at, have.err, o.down = v, time.Now(), nil, nil
		} else {
			have.err, have.failed = err, time.Now()
			if silent(err) {
				o.down, o.downAt = err, time.Now()
			}
		}
		have.reading = nil
		close(done)
	}()
	return done
}

// silent is whether a store gave no answer, as against one that says no.
func silent(err error) bool {
	c := collect.ClassOf(err)
	return c == collect.Unreachable || c == collect.Timeout
}

// old is what was read before the store stopped answering, for a while. What it answers with a no is a no.
func (v *value) old() (*Value, error) {
	if v.v != nil && time.Since(v.at) < stale && silent(v.err) {
		return v.v, nil
	}
	return nil, v.err
}

// signedIn is the session with the store, made when there is none or its time is over.
func (o *kept) signedIn(ctx context.Context) (s *session, made bool, err error) {
	began := time.Now()
	select {
	case o.signing <- struct{}{}:
		defer func() { <-o.signing }()
	case <-ctx.Done():
		return nil, false, collect.Errorf(collect.Timeout, "the store did not answer in time")
	}
	if o.session != nil && !o.session.over() {
		return o.session, false, nil
	}
	o.mu.Lock()
	down, at := o.down, o.downAt
	o.mu.Unlock()
	if down != nil && at.After(began) {
		// Whoever was before this one in the row found it silent.
		return nil, false, down
	}
	if o.session != nil {
		go o.session.close()
		o.session = nil
	}
	if s, err = open(ctx, o.src); err != nil {
		if silent(err) {
			o.mu.Lock()
			o.down, o.downAt = err, time.Now()
			o.mu.Unlock()
		}
		return nil, false, err
	}
	o.session = s
	return s, true, nil
}

// end leaves a session, or with nil the one there is.
func (o *kept) end(s *session) {
	o.signing <- struct{}{}
	defer func() { <-o.signing }()
	if o.session != nil && (s == nil || o.session == s) {
		go o.session.close()
		o.session = nil
	}
}

// read reads a place, and signs in first where that is over. A token that is refused is asked for anew
// once: a role's may have been revoked before its time.
func (o *kept) read(ctx context.Context, p Place) (*Value, error) {
	for {
		s, made, err := o.signedIn(ctx)
		if err != nil {
			return nil, err
		}
		v, err := s.read(ctx, p)
		if c := collect.ClassOf(err); err != nil && (c == collect.AuthFailed || c == collect.Permission) && !made {
			o.end(s)
			continue
		}
		return v, err
	}
}

// answers finds out whether a store that nothing is in takes the token.
func (o *kept) answers(ctx context.Context) error {
	for {
		s, made, err := o.signedIn(ctx)
		if err != nil || made {
			return err
		}
		if err := s.alive(ctx); collect.ClassOf(err) != collect.AuthFailed {
			return err
		}
		o.end(s)
	}
}

// Start reads all of them every minute until ctx ends.
func (k *Keeper) Start(ctx context.Context) {
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			if err := k.Refresh(ctx, 0); err != nil && ctx.Err() == nil {
				k.Log.Warn("reading the secret stores", "error", err)
			}
			select {
			case <-ctx.Done():
				// The tokens that were made for this server are of no use after it.
				k.mu.Lock()
				defer k.mu.Unlock()
				for _, o := range k.stores {
					go o.end(nil)
				}
				return
			case <-t.C:
			}
		}
	}()
}

// Refresh reads the secrets of one store, or with 0 of all, and notes how that went and when each was last
// changed. A store that nothing is in is signed in to.
func (k *Keeper) Refresh(ctx context.Context, only int64) error {
	q := k.Store.Read()
	stores, err := k.Store.ListSecretStores(ctx, q)
	if err != nil {
		return err
	}
	if len(stores) == 0 {
		return nil
	}
	creds, err := k.Store.StoredElsewhere(ctx, q)
	if err != nil {
		return err
	}
	k.forget(stores, creds)
	// Side by side: one that is slow does not hold up the others.
	errs := make([]error, len(stores))
	var all sync.WaitGroup
	for i, st := range stores {
		if only == 0 || st.ID == only {
			all.Go(func() { errs[i] = k.refreshStore(ctx, &st, creds) })
		}
	}
	all.Wait()
	return errors.Join(errs...)
}

// wanted is one secret of a store that is read for all of its credentials at once.
type wanted struct {
	place Place
	creds []*model.Credential
	v     *Value
	was   *Value
	err   error
}

// name says whose secret it is.
func (w *wanted) name() string {
	if len(w.creds) == 0 {
		return ""
	}
	return "credential " + w.creds[0].Name + ": "
}

// refreshStore reads all that is used of one store.
func (k *Keeper) refreshStore(ctx context.Context, st *model.SecretStore, creds []model.Credential) error {
	o, first := k.of(ctx, k.Store.Read(), st.ID)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var list []*wanted
	if first == nil {
		at := map[Place]*wanted{}
		for i, c := range creds {
			if *c.StoreID != st.ID {
				continue
			}
			p := placeOf(&c)
			if at[p] == nil {
				at[p] = &wanted{place: p}
				list = append(list, at[p])
			}
			at[p].creds = append(at[p].creds, &creds[i])
		}
		// And what clusters and others have in it, as they were heard to ask for.
		for _, p := range o.places() {
			if at[p] == nil {
				at[p] = &wanted{place: p}
				list = append(list, at[p])
			}
		}
		if len(list) == 0 {
			first = o.answers(ctx)
		}
	}
	var next atomic.Int64
	var gone atomic.Bool
	var all sync.WaitGroup
	for range min(atOnce, len(list)) {
		all.Go(func() {
			for i := int(next.Add(1)) - 1; i < len(list) && !gone.Load() && ctx.Err() == nil; i = int(next.Add(1)) - 1 {
				w := list[i]
				if w.v, w.was, w.err = o.refresh(ctx, w.place); w.err != nil && silent(w.err) {
					// The others would wait as long for nothing.
					gone.Store(true)
				}
			}
		})
	}
	all.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	changed := map[int64]model.Millis{}
	var wrong []string
	for _, w := range list {
		if w.err != nil {
			if first == nil || silent(w.err) && !silent(first) {
				first = w.err
			}
			wrong = append(wrong, w.name()+detailOf(w.err))
			continue
		}
		if w.v == nil {
			continue
		}
		for _, c := range w.creds {
			at := model.Millis(w.v.ChangedAt.UnixMilli())
			switch {
			case !w.v.ChangedAt.IsZero():
				if c.SecretAt == nil || *c.SecretAt != at {
					changed[c.ID] = at
				}
			case w.was != nil && w.was.Secret != w.v.Secret:
				// The first version of the KV engine does not say when.
				changed[c.ID] = model.Now()
			}
		}
	}
	class, detail, works := "", "", true
	if first != nil {
		class, detail = collect.ClassOf(first), detailOf(first)
		if works = len(wrong) > 0 && !silent(first) && class != collect.AuthFailed; works {
			// The store works, and these are what is wrong.
			if n := len(wrong); n > 5 {
				wrong = append(wrong[:5], fmt.Sprintf("and %d more", n-5))
			}
			detail = strings.Join(wrong, "; ")
		}
	}
	other := false
	if err := k.Store.Write(ctx, func(tx *sql.Tx) (err error) {
		if other, err = k.Store.NoteSecretStore(ctx, tx, st.ID, class, detail, works); err != nil {
			return err
		}
		for id, at := range changed {
			if _, err := k.Store.NoteSecretChanged(ctx, tx, id, at, collect.AuthStrikes); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if other || len(changed) > 0 {
		k.Events.Changed("credential", 0)
	}
	if other && class != "" {
		k.Log.Warn("a secret store does not give what is used of it", "store", st.Name, "class", class, "detail", detail)
	} else if other {
		k.Log.Info("a secret store answers again", "store", st.Name)
	}
	return nil
}

func detailOf(err error) string {
	var e *collect.Error
	if errors.As(err, &e) {
		return e.Detail
	}
	return err.Error()
}

// places are those that somebody asked for lately.
func (o *kept) places() (out []Place) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for p, v := range o.values {
		if time.Since(v.used) < stale {
			out = append(out, p)
		}
	}
	return out
}

// forget drops what no credential names any more and nobody asked for in a while: a secret is in memory
// only while something uses it.
func (k *Keeper) forget(stores []model.SecretStore, creds []model.Credential) {
	used := map[int64]map[Place]bool{}
	for _, st := range stores {
		used[st.ID] = map[Place]bool{}
	}
	for _, c := range creds {
		if u := used[*c.StoreID]; u != nil {
			u[placeOf(&c)] = true
		}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	for id, o := range k.stores {
		if used[id] == nil {
			go o.end(nil)
			delete(k.stores, id)
			continue
		}
		o.mu.Lock()
		for p, v := range o.values {
			if !used[id][p] && v.reading == nil && time.Since(v.used) > stale {
				delete(o.values, p)
			}
		}
		o.mu.Unlock()
	}
}
