package secretstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// made is a store that can stand still, and counts what it is asked (real_test.go asks real ones).
type made struct {
	*httptest.Server
	mu sync.Mutex
	// still has it take a request and answer nothing.
	still   chan struct{}
	secrets map[string]string
	kv1     bool
	logins  int
	revoked int
	reads   int
}

func newMade(t *testing.T) *made {
	m := &made{secrets: map[string]string{}}
	m.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		still := m.still
		m.mu.Unlock()
		if still != nil {
			select {
			case <-still:
			case <-r.Context().Done():
				return
			}
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		say := func(v any) { json.NewEncoder(w).Encode(v) }
		path := strings.TrimPrefix(r.URL.Path, "/v1/")
		switch {
		case path == "auth/approle/login":
			m.logins++
			say(map[string]any{"auth": map[string]any{"client_token": fmt.Sprint("t", m.logins), "lease_duration": 3600}})
		case path == "auth/token/revoke-self":
			m.revoked++
			w.WriteHeader(http.StatusNoContent)
		case path == "auth/token/lookup-self":
			say(map[string]any{"data": map[string]any{"ttl": 0}})
		case strings.HasPrefix(path, "sys/internal/ui/mounts/"):
			version := "2"
			if m.kv1 {
				version = "1"
			}
			say(map[string]any{"data": map[string]any{"path": "secret/", "type": "kv", "options": map[string]string{"version": version}}})
		default:
			m.reads++
			v, ok := m.secrets[strings.TrimPrefix(strings.TrimPrefix(path, "secret/"), "data/")]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				say(map[string]any{"errors": []string{}})
				return
			}
			fields := map[string]any{"password": v}
			if m.kv1 {
				say(map[string]any{"data": fields})
				return
			}
			say(map[string]any{"data": map[string]any{"data": fields, "metadata": map[string]any{"version": 1, "created_time": "2026-01-02T03:04:05Z"}}})
		}
	}))
	t.Cleanup(m.Close)
	return m
}

func (m *made) freeze() (thaw func()) {
	c := make(chan struct{})
	m.mu.Lock()
	m.still = c
	m.mu.Unlock()
	return func() {
		m.mu.Lock()
		m.still = nil
		m.mu.Unlock()
		close(c)
	}
}

func (m *made) set(path, v string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v == "" {
		delete(m.secrets, path)
		return
	}
	m.secrets[path] = v
}

type rig struct {
	t *testing.T
	*Keeper
	m     *made
	store int64
	ctx   context.Context
}

func newRig(t *testing.T, auth string) *rig {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(ctx, storetest.Where(t, filepath.Join(dir, "dcimsum.db")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	v, err := vault.Load(filepath.Join(dir, "secret.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	m := newMade(t)
	r := &rig{t: t, m: m, ctx: ctx, Keeper: New(Options{Store: st, Vault: v, Events: events.New(), Log: storetest.Log(t), ThisHost: true})}
	r.write(func(tx *sql.Tx) error {
		if r.store, err = st.CreateSecretStore(ctx, tx, &model.SecretStoreFields{Name: "Vault", URL: m.URL, Auth: auth, RoleID: map[string]string{"approle": "role"}[auth]}); err != nil {
			return err
		}
		sealed, err := v.SealStore(r.store, "the token")
		if err != nil {
			return err
		}
		return st.SetSecretStoreSecret(ctx, tx, r.store, sealed)
	})
	return r
}

func (r *rig) write(f func(tx *sql.Tx) error) {
	r.t.Helper()
	if err := r.Store.Write(r.ctx, f); err != nil {
		r.t.Fatal(err)
	}
}

// cred makes a credential whose secret is at a path of the store, and there.
func (r *rig) cred(name string) *model.Credential {
	r.t.Helper()
	r.m.set("dc/"+name, "of "+name)
	var c *model.Credential
	r.write(func(tx *sql.Tx) error {
		id, err := r.Store.CreateCredential(r.ctx, tx, &model.CredentialInput{Name: name, Kind: "bmc", Username: "admin", Sudo: "none", SecretPlace: model.SecretPlace{StoreID: &r.store, Path: "secret/dc/" + name, Field: "password"}})
		if err != nil {
			return err
		}
		c, err = r.Store.GetCredential(r.ctx, tx, id)
		return err
	})
	return c
}

// use is what collection does: what is known, or else a fetch and once more.
func (r *rig) use(c *model.Credential) (string, error) {
	v, known, err := r.Secret(r.ctx, r.Store.Read(), c)
	if !known && err == nil {
		r.Fetch(r.ctx, c)
		v, _, err = r.Secret(r.ctx, r.Store.Read(), c)
	}
	return v.Secret, err
}

func (r *rig) refresh() *model.SecretStore {
	r.t.Helper()
	if err := r.Refresh(r.ctx, 0); err != nil {
		r.t.Fatal(err)
	}
	st, err := r.Store.GetSecretStore(r.ctx, r.Store.Read(), r.store)
	if err != nil {
		r.t.Fatal(err)
	}
	return st
}

// quick makes the times of the keeper short, for one test.
func quick(t *testing.T) {
	was := []time.Duration{fresh, again, patience}
	fresh, again, patience = 400*time.Millisecond, 600*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { fresh, again, patience = was[0], was[1], was[2] })
}

// A store that takes requests and answers none holds up nobody who has the secret from before, however many
// credentials are in it, and is asked by one at a time to find out whether it is back.
func TestASilentStore(t *testing.T) {
	quick(t)
	r := newRig(t, "token")
	var creds []*model.Credential
	for i := range 60 {
		creds = append(creds, r.cred(fmt.Sprint("c", i)))
	}
	if st := r.refresh(); st.Error != "" {
		t.Fatalf("%+v", st)
	}
	thaw := r.m.freeze()
	time.Sleep(2 * fresh)
	began := time.Now()
	slots := make(chan struct{}, 8)
	var all sync.WaitGroup
	var worst time.Duration
	var mu sync.Mutex
	for round := range 3 {
		for _, c := range creds {
			all.Go(func() {
				slots <- struct{}{}
				defer func() { <-slots }()
				b := time.Now()
				if v, err := r.use(c); err != nil || v != "of "+c.Name {
					t.Errorf("round %d, %s: %q, %v", round, c.Name, v, err)
				}
				mu.Lock()
				worst = max(worst, time.Since(b))
				mu.Unlock()
			})
		}
	}
	all.Wait()
	if took := time.Since(began); took > 3*time.Second || worst > time.Second {
		t.Errorf("180 uses took %v, the longest %v", took, worst)
	}
	// One that nobody read before is told that the store does not answer, and does not wait for it each time.
	thaw2 := time.Now()
	if _, err := r.use(r.cred("new")); collect.ClassOf(err) != collect.SecretStore {
		t.Errorf("%v", err)
	}
	if d := time.Since(thaw2); d > 2*requestTime {
		t.Errorf("it took %v", d)
	}
	thaw()
	r.m.set("dc/c1", "changed")
	end := time.Now().Add(10 * time.Second)
	for {
		if v, err := r.use(creds[1]); err == nil && v == "changed" {
			break
		} else if time.Now().After(end) {
			t.Fatalf("after it is back: %q, %v", v, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// What a cluster has in a store is read again with the rest, and used while the store does not answer.
func TestRealOutlivesTheStore(t *testing.T) {
	quick(t)
	r := newRig(t, "token")
	r.m.set("dc/k8s", "a token")
	ref := Ref{Store: r.store, Place: Place{Path: "secret/dc/k8s", Field: "password"}}.String()
	if v, err := r.Real(r.ctx, ref); err != nil || v != "a token" {
		t.Fatal(v, err)
	}
	r.refresh()
	r.m.set("dc/k8s", "another")
	r.refresh()
	thaw := r.m.freeze()
	defer thaw()
	time.Sleep(2 * fresh)
	if v, err := r.Real(r.ctx, ref); err != nil || v != "another" {
		t.Errorf("%q, %v", v, err)
	}
	if v, err := r.Real(r.ctx, "typed in"); err != nil || v != "typed in" {
		t.Errorf("%q, %v", v, err)
	}
}

// A store that nothing is in is looked at with the one session, and a token that was made is given back.
func TestSessionsAreKept(t *testing.T) {
	r := newRig(t, "approle")
	for range 5 {
		if st := r.refresh(); st.Error != "" || st.AnsweredAt == nil {
			t.Fatalf("%+v", st)
		}
	}
	src := &Source{Fields: &model.SecretStoreFields{URL: r.m.URL, Auth: "approle", RoleID: "role"}, Secret: "x", ThisHost: true}
	if _, err := Try(r.ctx, src, Place{}); err != nil {
		t.Fatal(err)
	}
	end := time.Now().Add(5 * time.Second)
	for {
		r.m.mu.Lock()
		logins, revoked := r.m.logins, r.m.revoked
		r.m.mu.Unlock()
		if logins == 2 && revoked == 1 {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("%d sign-ins, %d given back", logins, revoked)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// The first version of the KV engine does not say when a secret was changed: another value is a change.
func TestChangedWithoutVersions(t *testing.T) {
	r := newRig(t, "token")
	r.m.kv1 = true
	c := r.cred("bmc")
	at := func() *model.Millis {
		t.Helper()
		r.refresh()
		v, err := r.Store.GetCredential(r.ctx, r.Store.Read(), c.ID)
		if err != nil {
			t.Fatal(err)
		}
		return v.SecretAt
	}
	at()
	if v := at(); v != nil {
		t.Errorf("nothing changed, and it says %v", v)
	}
	r.m.set("dc/bmc", "another")
	if v := at(); v == nil || time.Since(v.Time()) > time.Minute {
		t.Errorf("it was changed, and it says %v", v)
	}
}

// Every credential that is wrong is named.
func TestAllThatIsWrong(t *testing.T) {
	r := newRig(t, "token")
	for _, n := range []string{"a", "b", "c"} {
		r.cred(n)
	}
	r.m.set("dc/a", "")
	r.m.set("dc/c", "")
	st := r.refresh()
	if st.Error != collect.NotConfigured || !strings.Contains(st.Detail, "credential a: ") || !strings.Contains(st.Detail, "credential c: ") || strings.Contains(st.Detail, "credential b") {
		t.Errorf("%+v", st)
	}
	var e *collect.Error
	if _, err := r.use(r.cred("d")); err != nil {
		t.Error(err)
	}
	r.m.set("dc/d", "")
	c := r.cred("e")
	r.m.set("dc/e", "")
	if _, err := r.use(c); !errors.As(err, &e) || strings.Count(err.Error(), "there is nothing at") != 1 {
		t.Errorf("%v", err)
	}
}
