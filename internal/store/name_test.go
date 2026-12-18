package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// A name loses the spaces around it, and one that is only spaces or has characters that do not
// show is refused at its field, when a thing is made and when it is changed.
func TestNamesAreTidied(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) {
		id, err = s.CreateSite(ctx, tx, &model.SiteInput{Name: "  North campus\t"})
		return err
	})
	site, err := s.GetSite(ctx, s.Read(), id)
	if err != nil || site.Name != "North campus" {
		t.Fatalf("%+v %v", site, err)
	}
	for _, name := range []string{" ", "\n", "\u00a0", "a\x00b", "two\nlines", "gpu\u202e10"} {
		err := s.Write(ctx, func(tx *sql.Tx) error {
			_, err := s.CreateSite(ctx, tx, &model.SiteInput{Name: name})
			return err
		})
		var fe *FieldError
		if !errors.As(err, &fe) || fe.Field != "name" || fe.Code != "invalid" {
			t.Errorf("a site named %q: %v", name, err)
		}
		err = s.Write(ctx, func(tx *sql.Tx) error { return s.UpdateSite(ctx, tx, id, site.Version, &model.SiteInput{Name: name}) })
		if !errors.As(err, &fe) || fe.Field != "name" {
			t.Errorf("a site renamed to %q: %v", name, err)
		}
	}
	// The same name with a space after it is the same name.
	err = s.Write(ctx, func(tx *sql.Tx) error {
		_, err := s.CreateSite(ctx, tx, &model.SiteInput{Name: "North campus "})
		return err
	})
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Code != "taken" {
		t.Errorf("the same name with a space: %v", err)
	}
}

// A hop without a host is refused: it would be this server itself.
func TestHopNeedsAHost(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	var cred int64
	write(t, s, func(tx *sql.Tx) (err error) {
		cred, err = s.CreateCredential(ctx, tx, &model.CredentialInput{Name: "jump", Kind: "ssh_password", Username: "ops", Sudo: "none"})
		return err
	})
	err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := s.CreateAccessPath(ctx, tx, &model.AccessPathInput{Name: "p", Hops: []model.Hop{{Host: "jump.example", CredentialID: cred}, {Host: " ", CredentialID: cred}}})
		return err
	})
	var fe *FieldError
	if !errors.As(err, &fe) || !strings.HasPrefix(fe.Field, "hops[1]") {
		t.Fatalf("%v", err)
	}
}
