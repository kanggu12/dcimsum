package collect

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestHostKeyStore trusts the first key of a type, sees it again, and keeps a different one aside.
func TestHostKeyStore(t *testing.T) {
	e := newEnv(t)
	h := e.m.HostKeys()
	ctx := e.ctx
	if err := h.Check(ctx, "192.0.2.10", 22, "ssh-ed25519", []byte("key one")); err != nil {
		t.Fatal(err)
	}
	if err := h.Check(ctx, "192.0.2.10", 22, "ssh-ed25519", []byte("key one")); err != nil {
		t.Fatalf("the trusted key again: %v", err)
	}
	// Another port of the same address is another server.
	if err := h.Check(ctx, "192.0.2.10", 2222, "ssh-ed25519", []byte("key two")); err != nil {
		t.Fatal(err)
	}
	err := h.Check(ctx, "192.0.2.10", 22, "ssh-ed25519", []byte("key three"))
	if ClassOf(err) != HostKeyChanged || !strings.Contains(err.Error(), SSHFingerprint([]byte("key three"))) {
		t.Fatalf("a changed key: %v", err)
	}
	keys, _ := e.s.HostKeysFor(ctx, e.s.Read(), "", "192.0.2.10", 22)
	if len(keys) != 1 || keys[0].State != "changed" || keys[0].OfferedFingerprint == nil || string(keys[0].OfferedKey) != "key three" ||
		string(keys[0].PublicKey) != "key one" {
		t.Fatalf("stored %+v", keys)
	}
	// Still refused until an admin accepts it.
	if ClassOf(h.Check(ctx, "192.0.2.10", 22, "ssh-ed25519", []byte("key three"))) != HostKeyChanged {
		t.Fatal("the offered key was let in")
	}
	// A key of another type where one is trusted.
	err = h.Check(ctx, "192.0.2.10", 2222, "ecdsa-sha2-nistp256", []byte("key four"))
	if ClassOf(err) != HostKeyChanged || !strings.Contains(err.Error(), "ssh-ed25519") {
		t.Fatalf("a new key type: %v", err)
	}
	types, _ := h.KnownTypes(ctx, "192.0.2.10", 2222)
	if !slices.Equal(types, []string{"ssh-ed25519"}) {
		t.Fatalf("types %v", types)
	}
	// The same address behind a jump host is another machine: its own key is trusted, and the
	// key trusted for the address reached straight stays as it was.
	behind := KeysVia(h, Path{Hops: []Hop{{Address: "198.51.100.7"}}})
	if err := behind.Check(ctx, "192.0.2.10", 22, "ssh-ed25519", []byte("key five")); err != nil {
		t.Fatalf("the same address behind a jump host: %v", err)
	}
	if err := behind.Check(ctx, "192.0.2.10", 22, "ssh-ed25519", []byte("key five")); err != nil {
		t.Fatal(err)
	}
	if keys, _ := e.s.HostKeysFor(ctx, e.s.Read(), "198.51.100.7:22", "192.0.2.10", 22); len(keys) != 1 || string(keys[0].PublicKey) != "key five" {
		t.Fatalf("behind %+v", keys)
	}
	if keys, _ := e.s.HostKeysFor(ctx, e.s.Read(), "", "192.0.2.10", 22); len(keys) != 1 || string(keys[0].PublicKey) != "key one" {
		t.Fatalf("straight %+v", keys)
	}
	if Chain(Path{Hops: []Hop{{Address: "198.51.100.7"}, {Address: "fd00::1", Port: 2222}}}) != "198.51.100.7:22>[fd00::1]:2222" {
		t.Fatal(Chain(Path{Hops: []Hop{{Address: "198.51.100.7"}, {Address: "fd00::1", Port: 2222}}}))
	}
}

// selfSigned makes a certificate.
func selfSigned(t *testing.T, cn string) *x509.Certificate {
	t.Helper()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: cn}, NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// TestTLSPinStore pins the first certificate and keeps a different one aside.
func TestTLSPinStore(t *testing.T) {
	e := newEnv(t)
	p := e.m.TLSPins()
	a, b := selfSigned(t, "bmc-a"), selfSigned(t, "bmc-b")
	if err := p.Check(e.ctx, "192.0.2.200", 443, a); err != nil {
		t.Fatal(err)
	}
	if err := p.Check(e.ctx, "192.0.2.200", 443, a); err != nil {
		t.Fatalf("the pinned certificate again: %v", err)
	}
	if err := p.Check(e.ctx, "192.0.2.200", 443, b); ClassOf(err) != TLSPinChanged {
		t.Fatalf("a changed certificate: %v", err)
	}
	pin, _ := e.s.TLSPinFor(e.ctx, e.s.Read(), "", "192.0.2.200", 443)
	if pin == nil || pin.Fingerprint != TLSFingerprint(a) || pin.OfferedFingerprint == nil || *pin.OfferedFingerprint != TLSFingerprint(b) ||
		pin.OfferedSubject == nil || !strings.Contains(*pin.OfferedSubject, "bmc-b") {
		t.Fatalf("pin %+v", pin)
	}
	if fp := TLSFingerprint(a); len(fp) != 95 || strings.ToUpper(fp) != fp {
		t.Fatalf("fingerprint %q", fp)
	}
	// Behind a jump host, the same address has a pin of its own.
	if err := p.Via("198.51.100.7:22").Check(e.ctx, "192.0.2.200", 443, b); err != nil {
		t.Fatalf("the same address behind a jump host: %v", err)
	}
}
