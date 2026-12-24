package collect

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/kanggu12/dcimsum/internal/store"
)

// HostKeyStore checks SSH host keys against the store: the first key of a type seen for an
// address and port is trusted and kept; a different one is kept aside as offered, for an admin to
// accept on the host keys page, and the connection is refused.
type HostKeyStore struct {
	s *store.Store
	// via is the chain of jump hosts in front of the hosts this checks, empty for hosts reached
	// straight: the same address behind two different jump hosts is two machines.
	via string
}

// Via is the same check for hosts reached through chain (see Chain).
func (h *HostKeyStore) Via(chain string) HostKeys {
	return &HostKeyStore{s: h.s, via: chain}
}

// NewHostKeys makes the host key check for a store.
func NewHostKeys(s *store.Store) *HostKeyStore {
	return &HostKeyStore{s: s}
}

// SSHFingerprint is a key's fingerprint as OpenSSH prints it, so that an admin can compare it
// with ssh-keygen -l on the machine.
func SSHFingerprint(key []byte) string {
	sum := sha256.Sum256(key)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

// Check checks a key. All of it happens in one write, so that two runs meeting a new host at
// the same moment cannot both trust a different key.
func (h *HostKeyStore) Check(ctx context.Context, address string, port int, keyType string, key []byte) error {
	fp := SSHFingerprint(key)
	var verdict error
	err := h.s.Write(ctx, func(tx *sql.Tx) error {
		verdict = nil
		keys, err := h.s.HostKeysFor(ctx, tx, h.via, address, int64(port))
		if err != nil {
			return err
		}
		var others []string
		for _, k := range keys {
			if k.KeyType != keyType {
				others = append(others, k.KeyType)
				continue
			}
			if bytes.Equal(k.PublicKey, key) {
				// The trusted key, seen again. A key that was marked changed and is shown again
				// as it was trusted is still the trusted one; the offer waits for the admin.
				return h.s.SeenHostKey(ctx, tx, k.ID)
			}
			if err := h.s.OfferHostKey(ctx, tx, k.ID, fp, key); err != nil {
				return err
			}
			verdict = Errorf(HostKeyChanged, "the SSH host key of %s port %d changed to %s; accept it on the host keys page if the change is expected", address, port, fp)
			return nil
		}
		if len(others) > 0 {
			// A key of a new type where another type is trusted: the trusted key's server would
			// still offer it, so this is not the same server, or it was set up again. A key of
			// another type cannot be offered in the trusted one's place, so the admin deletes
			// the old key to trust the new one.
			verdict = Errorf(HostKeyChanged, "%s port %d now shows a %s key (%s) where a %s key is trusted; delete the trusted key on the host keys page if the change is expected",
				address, port, keyType, fp, strings.Join(others, ", "))
			return nil
		}
		return h.s.TrustHostKey(ctx, tx, h.via, address, int64(port), keyType, fp, key)
	})
	if err != nil {
		return &Error{Class: Internal, Detail: "checking the host key", Err: err}
	}
	return verdict
}

// Trusted tells whether a key is the trusted one of an address and port.
func (h *HostKeyStore) Trusted(ctx context.Context, address string, port int, keyType string, key []byte) (bool, error) {
	keys, err := h.s.HostKeysFor(ctx, h.s.Read(), h.via, address, int64(port))
	for _, k := range keys {
		if k.KeyType == keyType && bytes.Equal(k.PublicKey, key) {
			return true, nil
		}
	}
	return false, err
}

// KnownTypes are the key types trusted for an address and port.
func (h *HostKeyStore) KnownTypes(ctx context.Context, address string, port int) ([]string, error) {
	keys, err := h.s.HostKeysFor(ctx, h.s.Read(), h.via, address, int64(port))
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k.KeyType)
	}
	return out, nil
}

// TLSPinStore checks BMC certificates the same way: the first certificate seen for an address
// and port is pinned, a different one is kept aside and refused.
type TLSPinStore struct {
	s   *store.Store
	via string
}

// Via is the same check for BMCs reached through chain (see Chain).
func (p *TLSPinStore) Via(chain string) TLSPins {
	return &TLSPinStore{s: p.s, via: chain}
}

// NewTLSPins makes the certificate check for a store.
func NewTLSPins(s *store.Store) *TLSPinStore {
	return &TLSPinStore{s: s}
}

// TLSFingerprint is a certificate's SHA-256 fingerprint as openssl x509 -fingerprint prints it.
func TLSFingerprint(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.Raw)
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(parts, ":")
}

// Known tells whether a certificate is trusted at an address.
func (p *TLSPinStore) Known(ctx context.Context, address string, port int) (bool, error) {
	pin, err := p.s.TLSPinFor(ctx, p.s.Read(), p.via, address, int64(port))
	return pin != nil, err
}

// Check checks a certificate.
func (p *TLSPinStore) Check(ctx context.Context, address string, port int, cert *x509.Certificate) error {
	fp := TLSFingerprint(cert)
	subject := cert.Subject.String()
	var verdict error
	err := p.s.Write(ctx, func(tx *sql.Tx) error {
		verdict = nil
		pin, err := p.s.TLSPinFor(ctx, tx, p.via, address, int64(port))
		if err != nil {
			return err
		}
		switch {
		case pin == nil:
			return p.s.TrustTLSPin(ctx, tx, p.via, address, int64(port), fp, subject)
		case pin.Fingerprint == fp:
			return p.s.SeenTLSPin(ctx, tx, pin.ID)
		}
		if err := p.s.OfferTLSPin(ctx, tx, pin.ID, fp, subject); err != nil {
			return err
		}
		verdict = Errorf(TLSPinChanged, "the certificate of %s port %d changed to %s; accept it on the certificates page if the change is expected", address, port, fp)
		return nil
	})
	if err != nil {
		return &Error{Class: Internal, Detail: "checking the certificate", Err: err}
	}
	return verdict
}
