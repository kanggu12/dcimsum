package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The openDCIMs that things are taken in from, and their sealed keys or passwords.

// ListOpenDCIMs lists the openDCIMs by name.
func (s *Store) ListOpenDCIMs(ctx context.Context, q querier) ([]model.OpenDCIM, error) {
	return queryAll[model.OpenDCIM](ctx, q, selectFrom[model.OpenDCIM]("opendcims")+" ORDER BY name")
}

// GetOpenDCIM is one openDCIM.
func (s *Store) GetOpenDCIM(ctx context.Context, q querier, id int64) (*model.OpenDCIM, error) {
	return queryOne[model.OpenDCIM](ctx, q, selectFrom[model.OpenDCIM]("opendcims")+" WHERE id = ?", id)
}

func tidyOpenDCIM(in *model.OpenDCIMFields) {
	in.URL, in.CA, in.User = strings.TrimSpace(in.URL), strings.TrimSpace(in.CA), strings.TrimSpace(in.User)
	// What the API's defaults fill, for a caller that is not the API.
	if in.Auth == "" {
		in.Auth = model.OpenDCIMBasic
	}
	if in.Weights == "" {
		in.Weights = "lb"
	}
}

// CreateOpenDCIM adds an openDCIM without its key or password, which the caller seals with the new id
// bound in and stores with SetOpenDCIMSecret in the same write.
func (s *Store) CreateOpenDCIM(ctx context.Context, tx *sql.Tx, in *model.OpenDCIMFields) (int64, error) {
	tidyOpenDCIM(in)
	return insertRow(ctx, tx, "opendcims", in)
}

// UpdateOpenDCIM replaces an openDCIM's settings, not its key or password, if it is still at version.
func (s *Store) UpdateOpenDCIM(ctx context.Context, tx *sql.Tx, id, version int64, in *model.OpenDCIMFields) error {
	tidyOpenDCIM(in)
	return updateRow(ctx, tx, "opendcims", id, version, in, func() (any, error) { return s.GetOpenDCIM(ctx, seen{tx}, id) })
}

// DeleteOpenDCIM forgets an openDCIM and its key or password. What came from it stays.
func (s *Store) DeleteOpenDCIM(ctx context.Context, tx *sql.Tx, id, version int64) error {
	return deleteRow(ctx, tx, "opendcims", id, version, func() (any, error) { return s.GetOpenDCIM(ctx, seen{tx}, id) })
}

// OpenDCIMSecret is an openDCIM's sealed key or password; empty when it has none.
func (s *Store) OpenDCIMSecret(ctx context.Context, q querier, id int64) ([]byte, error) {
	var b []byte
	err := q.QueryRowContext(ctx, "SELECT sealed FROM opendcim_secrets WHERE opendcim_id = ?", id).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return b, err
}

// SetOpenDCIMSecret stores an openDCIM's sealed key or password.
func (s *Store) SetOpenDCIMSecret(ctx context.Context, tx *sql.Tx, id int64, sealed []byte) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM opendcim_secrets WHERE opendcim_id = ?", id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO opendcim_secrets (opendcim_id, sealed) VALUES (?, ?)", id, sealed); err != nil {
		return mapError(err)
	}
	_, err := tx.ExecContext(ctx, "UPDATE opendcims SET has_secret = 1 WHERE id = ?", id)
	return err
}

// OpenDCIMImported notes when what an openDCIM had was taken in. It is no change of its settings, so
// its version stays.
func (s *Store) OpenDCIMImported(ctx context.Context, tx *sql.Tx, id int64, at model.Millis) error {
	_, err := tx.ExecContext(ctx, "UPDATE opendcims SET imported_at = ? WHERE id = ?", at, id)
	return err
}
