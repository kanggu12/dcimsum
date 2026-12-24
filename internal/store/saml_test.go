package store

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// What the sign-ins with SAML leave behind: an answer is fetched once and not after its time, that of a try is
// no sign-in, and an assertion is taken once for each provider until its time is over.
func TestSAMLAnswers(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	soon, over := model.Millis(time.Now().Add(time.Minute).UnixMilli()), model.Millis(time.Now().Add(-time.Second).UnixMilli())
	var one, two, admin int64
	write(t, s, func(tx *sql.Tx) (err error) {
		if one, err = s.CreateIdentityProvider(ctx, tx, &model.IdentityProviderFields{Name: "One", Kind: "saml", Enabled: true, Issuer: "https://one.example.com", ClientID: "x", Security: "none"}); err != nil {
			return err
		}
		if two, err = s.CreateIdentityProvider(ctx, tx, &model.IdentityProviderFields{Name: "Two", Kind: "saml", Enabled: true}); err != nil {
			return err
		}
		if admin, err = s.CreateUser(ctx, tx, &NewUser{Username: "admin", Role: "admin", PasswordHash: "x"}); err != nil {
			return err
		}
		for _, a := range []SAMLAnswer{{TokenHash: "a", ProviderID: one, Answer: "{}", ExpiresAt: soon}, {TokenHash: "b", ProviderID: one, Answer: "{}", ExpiresAt: over}, {TokenHash: "c", ProviderID: one, UserID: &admin, ExpiresAt: soon}} {
			if err := s.AddSAMLAnswer(ctx, tx, &a); err != nil {
				return err
			}
		}
		if err := s.UseAssertion(ctx, tx, one, "x", over); err != nil {
			return err
		}
		return s.UseAssertion(ctx, tx, two, "x", soon)
	})
	// What another kind of provider has is not kept.
	if p, err := s.GetIdentityProvider(ctx, s.Read(), one); err != nil || p.ClientID != "" || p.Security != "tls" || p.Issuer == "" {
		t.Errorf("%+v %v", p, err)
	}
	take := func(hash string) error {
		return s.Write(ctx, func(tx *sql.Tx) error { _, err := s.TakeSAMLAnswer(ctx, tx, hash); return err })
	}
	if err := take("a"); err != nil {
		t.Error(err)
	}
	for hash, what := range map[string]string{"a": "fetched before", "b": "too old", "c": "that of a try", "d": "never made"} {
		if err := take(hash); !errors.Is(err, ErrNotFound) {
			t.Errorf("one %s: %v", what, err)
		}
	}
	// The first that comes of a try counts.
	for _, answer := range []string{"first", "second"} {
		write(t, s, func(tx *sql.Tx) error { return s.FillSAMLAnswer(ctx, tx, "c", answer) })
	}
	if a, err := s.GetSAMLAnswer(ctx, s.Read(), "c"); err != nil || a.Answer != "first" {
		t.Errorf("%+v %v", a, err)
	}
	use := func() error {
		return s.Write(ctx, func(tx *sql.Tx) error { return s.UseAssertion(ctx, tx, one, "x", soon) })
	}
	if err := use(); !errors.Is(err, ErrUsed) {
		t.Errorf("used again: %v", err)
	}
	write(t, s, func(tx *sql.Tx) error { return s.DeleteOldSAML(ctx, tx) })
	if err := use(); err != nil {
		t.Errorf("after its own time, when nothing takes it any more: %v", err)
	}
	// A reading of the same metadata is no change for whoever has the provider open.
	for i, want := range []bool{true, false} {
		var changed bool
		write(t, s, func(tx *sql.Tx) (err error) {
			changed, err = s.ReadMetadata(ctx, tx, one, "https://one.example.com/sso", "PEM", "")
			return err
		})
		if p, err := s.GetIdentityProvider(ctx, s.Read(), one); changed != want || err != nil || p.Version != 2 || p.MetadataAt == nil || p.Certificates != "PEM" {
			t.Errorf("reading %d: %v, %+v, %v", i, changed, p, err)
		}
	}
	write(t, s, func(tx *sql.Tx) error { _, err := s.ReadMetadata(ctx, tx, one, "", "", "no answer"); return err })
	if p, err := s.GetIdentityProvider(ctx, s.Read(), one); err != nil || p.MetadataError != "no answer" || p.Certificates != "PEM" || p.Version != 2 {
		t.Errorf("%+v %v", p, err)
	}
}
