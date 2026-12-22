package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/app"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// sealedWith makes an installation with one credential, whose password is sealed with the key in a file.
func sealedWith(t *testing.T, dir, key string) (id int64) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, databaseOf(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	v, err := vault.Load(key, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Write(ctx, func(tx *sql.Tx) (err error) {
		if id, err = st.CreateCredential(ctx, tx, &model.CredentialInput{Name: "ops", Kind: "ssh_password", Username: "ops", Sudo: "none"}); err != nil {
			return err
		}
		sealed, err := v.SealSecret(id, vault.Secret{Secret: "a password"})
		if err != nil {
			return err
		}
		if err := st.SetCredentialSecret(ctx, tx, id, sealed); err != nil {
			return err
		}
		return app.SaveKeyCheck(ctx, st, v, tx)
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

// opens is the password of a credential, opened with the key in a file.
func opens(t *testing.T, dir, key string, id int64) string {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, databaseOf(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	text, err := vault.ReadKey(key)
	if err != nil {
		t.Fatal(err)
	}
	v, err := vault.Load(key, text)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := st.CredentialSecret(ctx, st.Read(), id)
	if err != nil {
		t.Fatal(err)
	}
	s, err := v.OpenSecret(id, sealed)
	if err != nil {
		return "no: " + err.Error()
	}
	return s.Secret
}

// The key changes in its place, the one before stays for the backups made with it, and such a backup
// comes back with its secrets sealed with the key in use.
func TestChangeKey(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "secret.key")
	id := sealedWith(t, dir, key)
	was, _ := os.ReadFile(key)
	out, errOut, code := cli(t, "", "backup", "--data", dir)
	if code != 0 {
		t.Fatalf("backup: %d %q", code, errOut)
	}
	copied := strings.TrimSpace(out)

	out, errOut, code = cli(t, "", "admin", "change-key", "--data", dir)
	if code != 0 || !strings.Contains(out, "1 secret sealed with a new key") {
		t.Fatalf("change-key: %d %q %q", code, out, errOut)
	}
	keys := func() []string {
		t.Helper()
		all, _ := filepath.Glob(key + ".old-*")
		return all
	}
	if len(keys()) != 1 {
		t.Fatalf("kept: %v", keys())
	}
	first := keys()[0]
	now, _ := os.ReadFile(key)
	old, _ := os.ReadFile(first)
	if string(now) == string(was) || string(old) != string(was) {
		t.Fatalf("the key was %q, is %q, and the one kept is %q", was, now, old)
	}
	if info, err := os.Stat(first); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v, %v", info, err)
	}
	if got := opens(t, dir, key, id); got != "a password" {
		t.Errorf("with the new key: %s", got)
	}
	if got := opens(t, dir, first, id); !strings.HasPrefix(got, "no: ") {
		t.Errorf("with the old key: %s", got)
	}
	if _, err := os.Stat(key + ".new"); !os.IsNotExist(err) {
		t.Errorf("left behind: %v", err)
	}

	// Changed once more, the first one stays: the backup is from before both. What is kept has the time in
	// its name, in seconds.
	time.Sleep(1100 * time.Millisecond)
	if out, errOut, code = cli(t, "", "admin", "change-key", "--data", dir); code != 0 || len(keys()) != 2 {
		t.Fatalf("change-key: %d %q %q, kept %v", code, out, errOut, keys())
	}
	if again, _ := os.ReadFile(first); string(again) != string(was) {
		t.Errorf("the first key is %q", again)
	}
	time.Sleep(1100 * time.Millisecond)
	out, errOut, code = cli(t, "", "restore", copied, "--data", dir)
	if code != 0 || !strings.Contains(out, "1 secret opened with "+first) {
		t.Fatalf("restore: %d %q %q", code, out, errOut)
	}
	if got := opens(t, dir, key, id); got != "a password" {
		t.Errorf("after the restore: %s", got)
	}
	// Where the old keys are not, a restore says what to do, and with one given the secrets open again.
	away := filepath.Join(t.TempDir(), "old.key")
	if err := os.Rename(first, away); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond)
	if _, errOut, code = cli(t, "", "restore", copied, "--data", dir); code != 0 || !strings.Contains(errOut, "--backup-key-file") {
		t.Fatalf("restore without the key: %d %q", code, errOut)
	}
	time.Sleep(1100 * time.Millisecond)
	out, errOut, code = cli(t, "", "restore", copied, "--data", dir, "--backup-key-file", away)
	if code != 0 || !strings.Contains(out, "1 secret sealed with this server's key") {
		t.Fatalf("restore with the key: %d %q %q", code, out, errOut)
	}

	// Cut off when all was sealed and the new key had not taken its place yet: typed again, the command ends
	// that and makes no third key, and nothing that a backup needs is lost.
	before := keys()
	sealed, _ := os.ReadFile(key)
	if err := os.Rename(key, key+".new"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key, old, 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, code = cli(t, "", "admin", "change-key", "--data", dir)
	if got, _ := os.ReadFile(key); code != 0 || !strings.Contains(out, "finished now") || string(got) != string(sealed) || len(keys()) != len(before) {
		t.Fatalf("%d %q %q, kept %v", code, out, errOut, keys())
	}
}

// Cut off anywhere, the database opens with the key that is in the folder after the next start.
func TestChangeKeyCutOff(t *testing.T) {
	ctx := context.Background()
	settle := func(dir string) {
		t.Helper()
		st, err := store.Open(ctx, databaseOf(t, dir))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		if err := app.SettleKey(ctx, st, dir); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, "secret.key.new")); !os.IsNotExist(err) {
			t.Errorf("left behind: %v", err)
		}
	}
	// Between the database and the file: the new key takes its place.
	dir := t.TempDir()
	key := filepath.Join(dir, "secret.key")
	id := sealedWith(t, dir, key)
	was, _ := os.ReadFile(key)
	if _, errOut, code := cli(t, "", "admin", "change-key", "--data", dir); code != 0 {
		t.Fatal(errOut)
	}
	if err := os.Rename(key, key+".new"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key, was, 0o600); err != nil {
		t.Fatal(err)
	}
	settle(dir)
	if got := opens(t, dir, key, id); got != "a password" {
		t.Errorf("cut off after the database: %s", got)
	}
	// Before the database, with the new key whole or half written: the one there stays.
	for _, half := range []bool{false, true} {
		dir := t.TempDir()
		key := filepath.Join(dir, "secret.key")
		id := sealedWith(t, dir, key)
		if half {
			if err := os.WriteFile(key+".new", []byte("AAAA"), 0o600); err != nil {
				t.Fatal(err)
			}
		} else if err := vault.NewKey(key + ".new"); err != nil {
			t.Fatal(err)
		}
		settle(dir)
		if got := opens(t, dir, key, id); got != "a password" {
			t.Errorf("cut off before the database, half %v: %s", half, got)
		}
	}
}

// A key that is given from elsewhere goes into the file that is named, and the one in the folder is not
// made or touched.
func TestChangeAGivenKey(t *testing.T) {
	dir, elsewhere := t.TempDir(), t.TempDir()
	key, next := filepath.Join(elsewhere, "key"), filepath.Join(elsewhere, "next")
	id := sealedWith(t, dir, key)
	if _, errOut, code := cli(t, "", "admin", "change-key", "--data", dir, "--secret-key-file", key); code == 0 || !strings.Contains(errOut, "--new-key-file") {
		t.Fatalf("without a place for the new one: %d %q", code, errOut)
	}
	out, errOut, code := cli(t, "", "admin", "change-key", "--data", dir, "--secret-key-file", key, "--new-key-file", next)
	if code != 0 || !strings.Contains(out, "every server") {
		t.Fatalf("%d %q %q", code, out, errOut)
	}
	if got := opens(t, dir, next, id); got != "a password" {
		t.Error(got)
	}
	if _, err := os.Stat(filepath.Join(dir, "secret.key")); !os.IsNotExist(err) {
		t.Errorf("a key in the folder: %v", err)
	}
	// Once more by mistake, with the one that is in use as the new one.
	if _, errOut, code := cli(t, "", "admin", "change-key", "--data", dir, "--secret-key-file", next, "--new-key-file", next); code == 0 || !strings.Contains(errOut, "in use already") {
		t.Errorf("the same key: %d %q", code, errOut)
	}
}
