package store

import (
	"context"
	"database/sql"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Sign-in failures in a row, per device and credential, kept so that a restart does not start
// the count again (see the auth_strikes table).

// AddAuthStrike counts one more failure of a credential on a device and returns the count.
func (s *Store) AddAuthStrike(ctx context.Context, tx *sql.Tx, device, credential int64) (int, error) {
	var n int
	err := tx.QueryRowContext(ctx, `INSERT INTO auth_strikes (device_id, credential_id, failures, last_at) VALUES (?, ?, 1, ?)
		ON CONFLICT (device_id, credential_id) DO UPDATE SET failures = failures + 1, last_at = excluded.last_at
		RETURNING failures`, device, credential, model.Now()).Scan(&n)
	return n, err
}

// ClearAuthStrikes forgets the failures of these credentials on a device, or of all of them
// when credentials is empty.
func (s *Store) ClearAuthStrikes(ctx context.Context, tx *sql.Tx, device int64, credentials []int64) error {
	if len(credentials) == 0 {
		_, err := tx.ExecContext(ctx, "DELETE FROM auth_strikes WHERE device_id = ?", device)
		return err
	}
	args := []any{device}
	for _, c := range credentials {
		args = append(args, c)
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM auth_strikes WHERE device_id = ? AND credential_id IN (?"+strings.Repeat(", ?", len(credentials)-1)+")", args...)
	return err
}

// AuthPaused says whether any of these credentials has failed at least limit times in a row on
// the device.
func (s *Store) AuthPaused(ctx context.Context, q querier, device int64, credentials []int64, limit int) (bool, error) {
	if len(credentials) == 0 {
		return false, nil
	}
	args := []any{device, limit}
	for _, c := range credentials {
		args = append(args, c)
	}
	var n int
	err := q.QueryRowContext(ctx, "SELECT count(*) FROM auth_strikes WHERE device_id = ? AND failures >= ? AND credential_id IN (?"+
		strings.Repeat(", ?", len(credentials)-1)+")", args...).Scan(&n)
	return n > 0, err
}
