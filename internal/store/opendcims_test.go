package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// An openDCIM is stored with its sealed key apart, changed only at its version, and deleted with it.
func TestOpenDCIMs(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) {
		id, err = s.CreateOpenDCIM(ctx, tx, &model.OpenDCIMFields{Name: "North", URL: " https://dcim.example.net ", User: "reader"})
		if err != nil {
			return err
		}
		return s.SetOpenDCIMSecret(ctx, tx, id, []byte("sealed"))
	})
	o, err := s.GetOpenDCIM(ctx, s.Read(), id)
	if err != nil || !o.HasSecret || o.URL != "https://dcim.example.net" || o.Auth != model.OpenDCIMBasic || o.Weights != "lb" || o.ImportedAt != nil || o.Version != 1 {
		t.Fatalf("%+v (%v)", o, err)
	}
	// The same name in other letters is the same openDCIM.
	err = s.Write(ctx, func(tx *sql.Tx) error {
		_, err := s.CreateOpenDCIM(ctx, tx, &model.OpenDCIMFields{Name: "NORTH", URL: "https://dcim.example.net", User: "reader"})
		return err
	})
	var taken *FieldError
	if !errors.As(err, &taken) {
		t.Fatalf("%v", err)
	}
	// A key that is replaced is one key.
	write(t, s, func(tx *sql.Tx) error { return s.SetOpenDCIMSecret(ctx, tx, id, []byte("again")) })
	if b, err := s.OpenDCIMSecret(ctx, s.Read(), id); err != nil || string(b) != "again" {
		t.Fatalf("%q %v", b, err)
	}
	// Taking things in is no change of the settings.
	write(t, s, func(tx *sql.Tx) error { return s.OpenDCIMImported(ctx, tx, id, 1234) })
	if o, _ := s.GetOpenDCIM(ctx, s.Read(), id); o.ImportedAt == nil || *o.ImportedAt != 1234 || o.Version != 1 {
		t.Fatalf("%+v", o)
	}
	err = s.Write(ctx, func(tx *sql.Tx) error {
		return s.UpdateOpenDCIM(ctx, tx, id, 7, &model.OpenDCIMFields{Name: "North", URL: "https://dcim.example.net", User: "reader", Auth: model.OpenDCIMKey})
	})
	var changed *VersionError
	if !errors.As(err, &changed) {
		t.Fatalf("a change at another version: %v", err)
	}
	write(t, s, func(tx *sql.Tx) error {
		return s.UpdateOpenDCIM(ctx, tx, id, 1, &model.OpenDCIMFields{Name: "North", URL: "https://dcim.example.net", User: "reader", Auth: model.OpenDCIMKey, Weights: "kg"})
	})
	if v, _ := s.ListOpenDCIMs(ctx, s.Read()); len(v) != 1 || v[0].Auth != model.OpenDCIMKey || v[0].Weights != "kg" || v[0].Version != 2 {
		t.Fatalf("%+v", v)
	}
	write(t, s, func(tx *sql.Tx) error { return s.DeleteOpenDCIM(ctx, tx, id, 2) })
	if b, err := s.OpenDCIMSecret(ctx, s.Read(), id); err != nil || b != nil {
		t.Fatalf("the key outlived its openDCIM: %q %v", b, err)
	}
}

// With the key they were sealed with lost, the keys and passwords of the openDCIMs go with the other
// secrets.
func TestForgetOpenDCIMSecrets(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) {
		if id, err = s.CreateOpenDCIM(ctx, tx, &model.OpenDCIMFields{Name: "North", URL: "https://dcim.example.net", User: "reader"}); err != nil {
			return err
		}
		if _, err = s.CreateOpenDCIM(ctx, tx, &model.OpenDCIMFields{Name: "Without one", URL: "https://dcim.example.net", User: "reader"}); err != nil {
			return err
		}
		return s.SetOpenDCIMSecret(ctx, tx, id, []byte("sealed"))
	})
	write(t, s, func(tx *sql.Tx) error {
		n, err := s.ForgetSecrets(ctx, tx)
		if n != (Forgotten{OpenDCIMs: 1}) {
			t.Errorf("forgotten: %+v", n)
		}
		return err
	})
	if o, _ := s.GetOpenDCIM(ctx, s.Read(), id); o.HasSecret || o.Version != 2 {
		t.Errorf("%+v", o)
	}
	if b, err := s.OpenDCIMSecret(ctx, s.Read(), id); err != nil || len(b) != 0 {
		t.Errorf("%q, %v", b, err)
	}
}
