package sshx

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// TestDeletedKeyStaysDeleted: a connection that is kept does not bring back the key an admin took the trust from.
func TestDeletedKeyStaysDeleted(t *testing.T) {
	c0 := context.Background()
	st, err := store.Open(c0, storetest.Where(t, filepath.Join(t.TempDir(), "d.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	keys := collect.NewHostKeys(st)
	s := newServer(t, "probe", "secret")
	c := New()
	defer c.Close()
	tg := s.kept()
	read(t, c, tg, keys)
	list, err := st.HostKeysFor(c0, st.Read(), "", tg.Address, int64(tg.Port))
	if err != nil || len(list) != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	old := list[0].Fingerprint
	// The server got a new key, with which the connection that is open goes on, and an admin deleted the old one.
	next := newServer(t, "probe", "secret")
	s.with(func() { s.key = next.key })
	if err := st.Write(c0, func(tx *sql.Tx) error { _, err := tx.Exec("DELETE FROM host_keys"); return err }); err != nil {
		t.Fatal(err)
	}
	read(t, c, tg, keys)
	list, _ = st.HostKeysFor(c0, st.Read(), "", tg.Address, int64(tg.Port))
	for _, k := range list {
		if k.Fingerprint == old {
			t.Errorf("the deleted key %s is trusted again after %d sign-ins", old, s.conns.Load())
		}
	}
	once := tg
	once.Keep = 0
	if _, err := c.Collect(ctx(t), once, keys); err != nil {
		t.Errorf("the first sign-in after it: %s: %v", collect.ClassOf(err), err)
	}
}

// TestOldKeyIsNotOffered: nor does it put its own aside as a changed one beside the new key that was accepted.
func TestOldKeyIsNotOffered(t *testing.T) {
	c0 := context.Background()
	st, err := store.Open(c0, storetest.Where(t, filepath.Join(t.TempDir(), "d.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	keys := collect.NewHostKeys(st)
	s := newServer(t, "probe", "secret")
	c := New()
	defer c.Close()
	tg := s.kept()
	read(t, c, tg, keys)
	next := newServer(t, "probe", "secret")
	s.with(func() { s.key = next.key })
	// Somebody asks for a read, which finds the new key and is refused, and an admin accepts it.
	once := tg
	once.Keep = 0
	if _, err := c.Collect(ctx(t), once, keys); collect.ClassOf(err) != collect.HostKeyChanged {
		t.Fatalf("%v", err)
	}
	list, _ := st.HostKeysFor(c0, st.Read(), "", tg.Address, int64(tg.Port))
	if err := st.Write(c0, func(tx *sql.Tx) error { return st.AcceptHostKey(c0, tx, list[0].ID, *list[0].OfferedFingerprint) }); err != nil {
		t.Fatal(err)
	}
	read(t, c, tg, keys)
	var offered sql.NullString
	if err := st.Read().QueryRow("SELECT offered_fingerprint FROM host_keys").Scan(&offered); err != nil {
		t.Fatal(err)
	}
	if offered.Valid && offered.String != "" {
		t.Errorf("the read after that offered the old key %s", offered.String)
	}
}

// asking is a store of keys that can be asked without a word of it, as the real one can.
type asking struct {
	*trust
	fails atomic.Bool
	not   atomic.Value
}

func (a *asking) Trusted(ctx context.Context, address string, port int, keyType string, key []byte) (bool, error) {
	if a.fails.Load() {
		return false, errors.New("the database is starting up")
	}
	if n, _ := a.not.Load().(int); n == port {
		return false, nil
	}
	return a.trust.Check(ctx, address, port, keyType, key) == nil, nil
}

func throughAJump(t *testing.T, act func(a *asking, jump int)) (error, error) {
	t.Helper()
	j := newServer(t, "jump", "j")
	c := New()
	defer c.Close()
	tr := &asking{trust: newTrust()}
	mine, other := newServer(t, "probe", "secret"), newServer(t, "probe", "secret")
	a, b := mine.kept(), other.kept()
	a.DeviceID, a.Hops, b.DeviceID, b.Hops = 1, []collect.Hop{j.hop()}, 2, []collect.Hop{j.hop()}
	read(t, c, a, tr)
	// The read of another device goes through the same jump host meanwhile.
	started, goOn := make(chan struct{}), make(chan struct{})
	var once sync.Once
	other.with(func() {
		was := other.reply
		other.reply = func(in []byte, out, errs io.Writer) uint32 {
			once.Do(func() { close(started) })
			<-goOn
			return was(in, out, errs)
		}
	})
	var otherErr error
	done := make(chan struct{})
	go func() { defer close(done); _, otherErr = c.Collect(ctx(t), b, tr) }()
	<-started
	_, port := j.addr()
	act(tr, port)
	_, err := c.Collect(ctx(t), a, tr)
	time.Sleep(50 * time.Millisecond)
	close(goOn)
	<-done
	return err, otherErr
}

// TestAStoreThatDoesNotAnswer: that nobody could say whether a jump host is trusted takes no connection from the others,
// and that it no longer is does.
func TestAStoreThatDoesNotAnswer(t *testing.T) {
	if _, other := throughAJump(t, func(a *asking, _ int) { a.fails.Store(true) }); other != nil {
		t.Errorf("the read beside it: %s: %v", collect.ClassOf(other), other)
	}
	if _, other := throughAJump(t, func(a *asking, jump int) { a.not.Store(jump) }); other == nil {
		t.Error("a read goes on through a host that is trusted no longer")
	}
}

// TestAChainOfAHostNoLongerTrusted: a chain that is in use all the time is asked about as well, as where only BMCs are read
// through it.
func TestAChainOfAHostNoLongerTrusted(t *testing.T) {
	j := newServer(t, "jump", "j")
	c := New()
	defer c.Close()
	tr := &asking{trust: newTrust()}
	tg := newServer(t, "probe", "secret").kept()
	tg.Hops, tg.Keep = []collect.Hop{j.hop()}, 0
	read(t, c, tg, tr)
	read(t, c, tg, tr)
	if n := j.conns.Load(); n != 1 {
		t.Fatalf("%d connections to the jump host for two reads", n)
	}
	_, port := j.addr()
	tr.not.Store(port)
	if _, err := c.Collect(ctx(t), tg, tr); err != nil && collect.ClassOf(err) != collect.HostKeyChanged {
		t.Errorf("%s: %v", collect.ClassOf(err), err)
	}
	if n := j.conns.Load(); n != 2 {
		t.Errorf("%d connections to the jump host once it is not trusted, want another", n)
	}
}
