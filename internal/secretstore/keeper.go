package secretstore

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"sync"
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
	// fresh is how old what was read may be for whoever uses it.
	fresh = 5 * time.Minute
	// stale is for how long it is still used while the store does not answer: a Vault that is sealed for an
	// hour does not end the collection from every device.
	stale = time.Hour
	// again is how long after a failure a store is asked once more for those who use it.
	again = 15 * time.Second
)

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

	// asking is held while the store is asked: of a hundred devices that wait for one secret one asks
	// for it. session is of whoever holds it.
	asking  sync.Mutex
	session *session

	// mu is never held for longer than it takes to look.
	mu     sync.Mutex
	values map[Place]*value
}

// value is what was read at a place.
type value struct {
	v  *Value
	at time.Time
	// err is why the last reading failed, and failed when that was.
	err    error
	failed time.Time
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
	o := &kept{version: st.Version, src: &Source{Fields: &st.SecretStoreFields, Secret: secret, ThisHost: k.ThisHost}, values: map[Place]*value{}}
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
			return vault.Secret{}, false, &collect.Error{Class: collect.SecretStore, Detail: "credential " + c.Name + ", secret store " + c.StoreName + ": " + e.Detail, Err: err}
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
// read is older than age. With 0 it always has to be.
func (o *kept) known(p Place, age time.Duration) (*Value, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	have := o.values[p]
	switch {
	case have == nil || age == 0:
		return nil, nil
	case have.v != nil && time.Since(have.at) < age:
		return have.v, nil
	case have.err != nil && time.Since(have.failed) < again:
		return have.old()
	}
	return nil, nil
}

// get is what is at a place, read again when what is known is older than age.
func (o *kept) get(ctx context.Context, p Place, age time.Duration) (*Value, error) {
	o.asking.Lock()
	defer o.asking.Unlock()
	if v, err := o.known(p, age); v != nil || err != nil {
		return v, err
	}
	v, err := o.read(ctx, p)
	if err != nil && ctx.Err() != nil {
		// Whoever asked went away: that says nothing of the store.
		return nil, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	// What nobody asked for in a long time is not kept: a server that does not lead reads only what a
	// console needs.
	for at, old := range o.values {
		if at != p && time.Since(old.at) > stale && time.Since(old.failed) > stale {
			delete(o.values, at)
		}
	}
	have := o.values[p]
	if have == nil {
		have = &value{}
		o.values[p] = have
	}
	if err != nil {
		have.err, have.failed = err, time.Now()
		if age == 0 {
			return nil, err
		}
		return have.old()
	}
	have.v, have.at, have.err = v, time.Now(), nil
	return v, nil
}

// old is what was read before the store stopped answering, for a while. What it answers with a no is a no.
func (v *value) old() (*Value, error) {
	var e *collect.Error
	if v.v != nil && time.Since(v.at) < stale && errors.As(v.err, &e) && (e.Class == collect.Unreachable || e.Class == collect.Timeout) {
		return v.v, nil
	}
	return nil, v.err
}

// read reads a place, and signs in first where that is over. A token that is refused is asked for anew
// once: a role's may have been revoked before its time.
func (o *kept) read(ctx context.Context, p Place) (*Value, error) {
	for tried := false; ; tried = true {
		if o.session != nil && o.session.over() {
			o.end()
		}
		began := o.session == nil
		if began {
			s, err := open(ctx, o.src)
			if err != nil {
				return nil, err
			}
			o.session = s
		}
		v, err := o.session.read(ctx, p)
		var e *collect.Error
		if errors.As(err, &e) && (e.Class == collect.AuthFailed || e.Class == collect.Permission) && !began && !tried {
			o.end()
			continue
		}
		return v, err
	}
}

func (o *kept) end() {
	o.session.close()
	o.session = nil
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
				return
			case <-t.C:
			}
		}
	}()
}

// Refresh reads the secrets of one store, or with 0 of all, and notes how that went and when each was last
// changed. A store that no credential is in is signed in to.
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
	for _, st := range stores {
		if only != 0 && st.ID != only {
			continue
		}
		o, err := k.of(ctx, q, st.ID)
		var first error
		first = err
		changed := map[int64]model.Millis{}
		if err == nil && st.UsedBy == 0 {
			_, first = Try(ctx, o.src, Place{})
		}
		for _, c := range creds {
			if err != nil || *c.StoreID != st.ID {
				continue
			}
			v, err := o.get(ctx, placeOf(&c), 0)
			if err != nil {
				if first == nil {
					first = err
					var e *collect.Error
					if errors.As(err, &e) && e.Class != collect.Unreachable && e.Class != collect.Timeout && e.Class != collect.AuthFailed {
						// The store works, and this one secret is what is wrong.
						first = &collect.Error{Class: e.Class, Detail: "credential " + c.Name + ": " + e.Detail}
					}
				}
				var e *collect.Error
				if errors.As(err, &e) && (e.Class == collect.Unreachable || e.Class == collect.Timeout) {
					// The others would wait as long for nothing.
					break
				}
				continue
			}
			if at := model.Millis(v.ChangedAt.UnixMilli()); !v.ChangedAt.IsZero() && (c.SecretAt == nil || *c.SecretAt != at) {
				changed[c.ID] = at
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		class, detail := "", ""
		if first != nil {
			class, detail = collect.Internal, first.Error()
			var e *collect.Error
			if errors.As(first, &e) {
				class, detail = e.Class, e.Detail
			}
		}
		other := false
		if err := k.Store.Write(ctx, func(tx *sql.Tx) (err error) {
			if other, err = k.Store.NoteSecretStore(ctx, tx, st.ID, class, detail); err != nil {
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
			k.Log.Warn("a secret store does not give what credentials have in it", "store", st.Name, "class", class, "detail", detail)
		} else if other {
			k.Log.Info("a secret store answers again", "store", st.Name)
		}
	}
	return nil
}

// forget drops what no credential names any more: a secret is in memory only while something uses it.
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
			delete(k.stores, id)
			continue
		}
		o.mu.Lock()
		for p := range o.values {
			if !used[id][p] {
				delete(o.values, p)
			}
		}
		o.mu.Unlock()
	}
}
