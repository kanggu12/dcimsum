package vault

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSealOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret.key")
	v, err := Load(path, "")
	if err != nil {
		t.Fatal(err)
	}
	// The key file is only for this user.
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("key file %v, %v", st, err)
	}
	sealed, err := v.Seal(7, []byte("hunter2"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("hunter2")) {
		t.Fatal("the secret is readable in what was sealed")
	}
	got, err := v.Open(7, sealed)
	if err != nil || string(got) != "hunter2" {
		t.Fatalf("open: %q, %v", got, err)
	}
	// Moved to another credential's row, it does not open.
	if _, err := v.Open(8, sealed); !errors.Is(err, ErrKeyMismatch) {
		t.Fatalf("opened for another id: %v", err)
	}
	// The same key file loads again and opens it.
	v2, err := Load(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := v2.Open(7, sealed); err != nil || string(got) != "hunter2" {
		t.Fatalf("reloaded: %q, %v", got, err)
	}
	// Another key does not.
	other, err := Load(filepath.Join(t.TempDir(), "other.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Open(7, sealed); !errors.Is(err, ErrKeyMismatch) {
		t.Fatalf("another key opened it: %v", err)
	}
}

func TestBrokenKeyFileIsNotReplaced(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret.key")
	if err := os.WriteFile(path, []byte("not a key"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path, ""); err == nil {
		t.Fatal("a broken key file was accepted")
	}
	b, _ := os.ReadFile(path)
	if string(b) != "not a key" {
		t.Fatal("the broken key file was replaced, losing whatever it was")
	}
}

func TestKeyFromEnvironment(t *testing.T) {
	if _, err := Load("", "short"); err == nil {
		t.Fatal("a bad key from the environment was accepted")
	}
	v, err := Load("", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Seal(1, []byte("x")); err != nil {
		t.Fatal(err)
	}
}

func TestSecretRoundTrip(t *testing.T) {
	v, err := Load(filepath.Join(t.TempDir(), "secret.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := v.SealSecret(7, Secret{Secret: "key", Passphrase: "words"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := v.OpenSecret(7, sealed)
	if err != nil || got.Secret != "key" || got.Passphrase != "words" {
		t.Fatalf("got %+v, %v", got, err)
	}
	// Under another credential's id it does not open.
	if _, err := v.OpenSecret(8, sealed); err == nil {
		t.Fatal("a secret opened under another id")
	}
	if got, err := v.OpenSecret(7, nil); err != nil || got.Secret != "" {
		t.Fatalf("an empty secret: %+v, %v", got, err)
	}
}

// An empty key file is what a first start left that was cut off while writing it: the next start
// makes the key, whole, and leaves nothing else in the folder.
func TestEmptyKeyFileIsMadeAnew(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secret.key")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	v, err := Load(path, "")
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := v.Seal(1, []byte("pw"))
	if err != nil {
		t.Fatal(err)
	}
	// The key that was made is the one that is kept.
	again, err := Load(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := again.Open(1, sealed); err != nil || string(got) != "pw" {
		t.Fatalf("%q %v", got, err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Fatalf("left in the folder: %v", left)
	}
}

// What is sealed for an alert channel opens for that channel alone: not for another, and not for
// the credential with the same number.
// An openDCIM's key opens for that openDCIM only, and as nothing else.
func TestOpenDCIMSecretRoundTrip(t *testing.T) {
	v, err := Load(filepath.Join(t.TempDir(), "secret.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := v.SealOpenDCIM(3, "5e8d2c1f0a9b4c7d")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := v.OpenOpenDCIM(3, sealed); err != nil || got != "5e8d2c1f0a9b4c7d" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := v.OpenOpenDCIM(4, sealed); err == nil {
		t.Error("opened for another openDCIM")
	}
	if _, err := v.OpenNetBox(3, sealed); err == nil {
		t.Error("opened as a NetBox's token")
	}
	if token, err := v.SealNetBox(3, "x"); err != nil {
		t.Fatal(err)
	} else if _, err := v.OpenOpenDCIM(3, token); err == nil {
		t.Error("a NetBox's token opened as an openDCIM's key")
	}
	if got, err := v.OpenOpenDCIM(3, nil); err != nil || got != "" {
		t.Errorf("none at all: %q %v", got, err)
	}
}

func TestChannelSecretRoundTrip(t *testing.T) {
	v, err := Load(filepath.Join(t.TempDir(), "secret.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	want := ChannelSecret{Address: "https://hooks.example/services/T0/B0/x", Secret: "s"}
	sealed, err := v.SealChannel(3, want)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := v.OpenChannel(3, sealed); err != nil || got != want {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := v.OpenChannel(4, sealed); err == nil {
		t.Error("opened for another channel")
	}
	if _, err := v.Open(3, sealed); err == nil {
		t.Error("opened as a credential's")
	}
	if cred, err := v.SealSecret(3, Secret{Secret: "x"}); err != nil {
		t.Fatal(err)
	} else if _, err := v.OpenChannel(3, cred); err == nil {
		t.Error("a credential's opened as a channel's")
	}
	if got, err := v.OpenChannel(3, nil); err != nil || got != (ChannelSecret{}) {
		t.Errorf("none at all: %+v %v", got, err)
	}
}
