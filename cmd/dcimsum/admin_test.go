package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/app"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// A server whose secret key is lost starts again after forget-secrets: the credential stays,
// without its secret, and the key there is now is the one the database checks.
func TestForgetSecrets(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	key := filepath.Join(dir, "secret.key")
	st, err := store.Open(ctx, filepath.Join(dir, "dcimsum.db"))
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
	st, err = store.Open(ctx, filepath.Join(dir, "dcimsum.db"))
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
