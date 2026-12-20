package app

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// withSecret is a database with one credential whose secret is sealed with the key at keyPath,
// and no key check yet, as one from before checks were kept would be.
func withSecret(t *testing.T, dir, keyPath string) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, storetest.Where(t, filepath.Join(dir, dbFile)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	v, err := vault.Load(keyPath, "")
	if err != nil {
		t.Fatal(err)
	}
	err = st.Write(ctx, func(tx *sql.Tx) error {
		id, err := st.CreateCredential(ctx, tx, &model.CredentialInput{Name: "ops", Kind: "ssh_password", Username: "ops", Sudo: "none"})
		if err != nil {
			return err
		}
		sealed, err := v.SealSecret(id, vault.Secret{Secret: "pw"})
		if err != nil {
			return err
		}
		return st.SetCredentialSecret(ctx, tx, id, sealed)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// open is the store and a vault with the key at keyPath.
func open(t *testing.T, dir, keyPath string) (*store.Store, *vault.Vault) {
	t.Helper()
	st, err := store.Open(context.Background(), storetest.Where(t, filepath.Join(dir, dbFile)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	v, err := vault.Load(keyPath, "")
	if err != nil {
		t.Fatal(err)
	}
	return st, v
}

// The key the secrets were sealed with passes and is remembered; another key is refused, also
// once the check is kept.
func TestCheckKey(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	right := filepath.Join(dir, "secret.key")
	other := filepath.Join(t.TempDir(), "other.key")
	withSecret(t, dir, right)

	st, v := open(t, dir, other)
	if err := CheckKey(ctx, st, v, other); err == nil || !strings.Contains(err.Error(), "forget-secrets") {
		t.Fatalf("another key, no check kept: %v", err)
	}
	st, v = open(t, dir, right)
	if err := CheckKey(ctx, st, v, right); err != nil {
		t.Fatal(err)
	}
	if c, _ := st.GetMeta(ctx, st.Read(), keyCheckMeta); c == "" {
		t.Fatal("no check kept")
	}
	// Now the check alone tells, with no secret to try: the credential's is emptied.
	if err := st.Write(ctx, func(tx *sql.Tx) error { _, _, _, err := st.ForgetSecrets(ctx, tx); return err }); err != nil {
		t.Fatal(err)
	}
	st, v = open(t, dir, other)
	if err := CheckKey(ctx, st, v, other); err == nil {
		t.Fatal("another key passed the kept check")
	}

	// A new database takes whatever key it starts with.
	fresh := t.TempDir()
	st, v = open(t, fresh, filepath.Join(fresh, "secret.key"))
	if err := CheckKey(ctx, st, v, "x"); err != nil {
		t.Fatal(err)
	}
}

// A database moved without its key does not start, and the key made in its place is taken away
// again, so that the old one can be put back where it was.
func TestRunRefusesAnotherKey(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "secret.key")
	withSecret(t, dir, key)
	if err := os.Remove(key); err != nil {
		t.Fatal(err)
	}
	c := &config.Config{Data: dir, DatabaseURL: storetest.URL(t, filepath.Join(dir, dbFile)), Listen: "127.0.0.1:0", NoCollect: true}
	// A server that starts anyway stops at the deadline, and its nil error fails the test.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := Run(ctx, c, slog.New(slog.DiscardHandler), io.Discard)
	if err == nil || !strings.Contains(err.Error(), "secret.key") {
		t.Fatalf("started with a new key: %v", err)
	}
	if _, err := os.Stat(key); !os.IsNotExist(err) {
		t.Fatalf("the new key was left in the data folder: %v", err)
	}
}

// An empty key file beside a database sealed with another key: the key written in its place is
// not left there to be taken for the old one.
func TestEmptyKeyFileIsNotFilled(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "secret.key")
	withSecret(t, dir, key)
	if err := os.WriteFile(key, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := Run(ctx, &config.Config{Data: dir, DatabaseURL: storetest.URL(t, filepath.Join(dir, dbFile)), Listen: "127.0.0.1:0", NoCollect: true}, slog.New(slog.DiscardHandler), io.Discard)
	if err == nil || !strings.Contains(err.Error(), "secret.key") {
		t.Fatalf("started with a new key: %v", err)
	}
	if b, err := os.ReadFile(key); err == nil && len(b) > 0 {
		t.Fatalf("a key that is not the database's was left: %d bytes", len(b))
	}
}
