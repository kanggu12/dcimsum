package main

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

	"github.com/kanggu12/dcimsum/internal/app"
	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// databaseOf is where the database of a data folder is, for store.Open and, when it is on a server,
// for the commands.
func databaseOf(t *testing.T, dir string) string {
	t.Helper()
	where := storetest.Where(t, filepath.Join(dir, "dcimsum.db"))
	if storetest.Server() {
		t.Setenv("DCIMSUM_DATABASE_URL", where)
	}
	return where
}

// A server whose secret key is lost starts again after forget-secrets: the credential stays,
// without its secret, and the key there is now is the one the database checks.
func TestForgetSecrets(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	key := filepath.Join(dir, "secret.key")
	st, err := store.Open(ctx, databaseOf(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	v, err := vault.Load(key, "")
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	err = st.Write(ctx, func(tx *sql.Tx) (err error) {
		if id, err = st.CreateCredential(ctx, tx, &model.CredentialInput{Name: "ops", Kind: "ssh_password", Username: "ops", Sudo: "none"}); err != nil {
			return err
		}
		sealed, err := v.SealSecret(id, vault.Secret{Secret: "pw"})
		if err != nil {
			return err
		}
		if err := st.SetCredentialSecret(ctx, tx, id, sealed); err != nil {
			return err
		}
		return app.SaveKeyCheck(ctx, st, v, tx)
	})
	st.Close()
	if err != nil {
		t.Fatal(err)
	}

	// The backup says that the key is not in it.
	out, errOut, code := cli(t, "", "backup", "--data", dir)
	if code != 0 || !strings.Contains(errOut, "secret.key") {
		t.Fatalf("backup: %d %q %q", code, out, errOut)
	}

	if err := os.Remove(key); err != nil {
		t.Fatal(err)
	}
	out, errOut, code = cli(t, "", "admin", "forget-secrets", "--data", dir)
	if code != 0 || !strings.Contains(out, "1 credentials") {
		t.Fatalf("forget-secrets: %d %q %q", code, out, errOut)
	}
	st, err = store.Open(ctx, databaseOf(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	v, err = vault.Load(key, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := app.CheckKey(ctx, st, v, key); err != nil {
		t.Fatalf("the new key: %v", err)
	}
	if s, err := st.CredentialSecret(ctx, st.Read(), id); err != nil || len(s) != 0 {
		t.Fatalf("secret %q, %v", s, err)
	}
	if c, err := st.GetCredential(ctx, st.Read(), id); err != nil || c.Name != "ops" {
		t.Fatalf("the credential: %+v, %v", c, err)
	}
}

// reset-password signs the user out everywhere and revokes their tokens: whoever had the old
// password may have made one.
func TestResetPasswordRevokesTokens(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(ctx, databaseOf(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	err = st.Write(ctx, func(tx *sql.Tx) error {
		id, err := st.CreateUser(ctx, tx, &store.NewUser{Username: "val", PasswordHash: "x", Role: "operator"})
		if err != nil {
			return err
		}
		_, err = st.CreateToken(ctx, tx, &model.Token{UserID: id, Name: "laptop", Prefix: "abcdefghij", SecretHash: "h", Scope: "operator", CreatedAt: model.Now()})
		return err
	})
	st.Close()
	if err != nil {
		t.Fatal(err)
	}
	out, errOut, code := cli(t, "a brand new password\n", "admin", "reset-password", "val", "--data", dir)
	if code != 0 || !strings.Contains(out, "tokens are revoked") {
		t.Fatalf("reset-password: %d %q %q", code, out, errOut)
	}
	st, err = store.Open(ctx, databaseOf(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	tokens, err := st.ListTokens(ctx, st.Read(), 0)
	if err != nil || len(tokens) != 1 || tokens[0].RevokedAt == nil {
		t.Fatalf("the token after reset-password: %+v, %v", tokens, err)
	}
}

// reset-second-step lets in whoever has lost their phone, with their password as it is, and says so when there is nothing
// to take away.
func TestResetSecondStep(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(ctx, databaseOf(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	err = st.Write(ctx, func(tx *sql.Tx) (err error) {
		if id, err = st.CreateUser(ctx, tx, &store.NewUser{Username: "val", PasswordHash: "x", Role: "operator"}); err != nil {
			return err
		}
		if _, err := st.BeginSecondStep(ctx, tx, id, []byte("sealed")); err != nil {
			return err
		}
		return st.ConfirmSecondStep(ctx, tx, id, 1, []string{"a", "b"})
	})
	st.Close()
	if err != nil {
		t.Fatal(err)
	}
	if out, _, code := cli(t, "a brand new password\n", "admin", "reset-password", "val", "--data", dir); code != 0 || !strings.Contains(out, "reset-second-step val") {
		t.Fatalf("reset-password says nothing of the second step: %d %q", code, out)
	}
	if out, errOut, code := cli(t, "", "admin", "reset-second-step", "val", "--data", dir); code != 0 || !strings.Contains(out, "password alone") {
		t.Fatalf("%d %q %q", code, out, errOut)
	}
	if _, errOut, code := cli(t, "", "admin", "reset-second-step", "val", "--data", dir); code == 0 || !strings.Contains(errOut, "has no second step") {
		t.Fatalf("again: %d %q", code, errOut)
	}
	if _, _, code := cli(t, "", "admin", "reset-second-step", "--data", dir); code == 0 {
		t.Fatal("no name was taken for all of them")
	}
}

// forget-secrets does not run beside a server that uses the same data folder: the server keeps
// the key it started with, seals the secrets given again with it, and they would be lost at its
// next start with the key forget-secrets wrote.
func TestForgetSecretsNotBesideAServer(t *testing.T) {
	dir := t.TempDir()
	databaseOf(t, dir)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- app.Run(ctx, &config.Config{Data: dir, DatabaseURL: os.Getenv("DCIMSUM_DATABASE_URL"), Listen: "127.0.0.1:0", NoCollect: true}, slog.New(slog.DiscardHandler), io.Discard)
	}()
	// The setup code is written after the server holds the folder.
	deadline := time.Now().Add(time.Minute)
	for {
		if _, err := os.Stat(filepath.Join(dir, "setup-code")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the server did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	out, errOut, code := cli(t, "", "admin", "forget-secrets", "--data", dir)
	if code == 0 || !strings.Contains(errOut, "server is using this data folder") {
		t.Fatalf("forget-secrets beside a server: %d %q %q", code, out, errOut)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if out, errOut, code := cli(t, "", "admin", "forget-secrets", "--data", dir); code != 0 {
		t.Fatalf("forget-secrets after the server stopped: %d %q %q", code, out, errOut)
	}
}
