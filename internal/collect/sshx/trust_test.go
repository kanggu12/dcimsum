package sshx

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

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
