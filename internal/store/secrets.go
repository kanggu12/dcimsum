package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/kanggu12/dcimsum/internal/model"
)

// AnySealedSecret is one credential's sealed secret, to try the secret key on when the database
// has no key check yet; found is false when no credential has a secret.
func (s *Store) AnySealedSecret(ctx context.Context, q querier) (id int64, sealed []byte, found bool, err error) {
	err = q.QueryRowContext(ctx, "SELECT id, secret FROM credentials WHERE length(secret) > 0 ORDER BY id LIMIT 1").Scan(&id, &sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil, false, nil
	}
	return id, sealed, err == nil, err
}

// ForgetSecrets empties every credential's secret and every alert channel's address and secret,
// for when the key they were sealed with is lost: the credentials keep their names, kinds and
// users and the channels their rules, and each needs its secret again. It returns how many
// credentials and how many channels had one.
func (s *Store) ForgetSecrets(ctx context.Context, tx *sql.Tx) (credentials, channels int64, err error) {
	now := model.Now()
	r, err := tx.ExecContext(ctx, "UPDATE credentials SET secret = x'', version = version + 1, updated_at = ? WHERE length(secret) > 0", now)
	if err != nil {
		return 0, 0, err
	}
	if credentials, err = r.RowsAffected(); err != nil {
		return 0, 0, err
	}
	r, err = tx.ExecContext(ctx, `UPDATE alert_channels SET address_hint = '', has_secret = 0, version = version + 1, updated_at = ?
		WHERE id IN (SELECT channel_id FROM alert_secrets)`, now)
	if err != nil {
		return 0, 0, err
	}
	if channels, err = r.RowsAffected(); err != nil {
		return 0, 0, err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM alert_secrets")
	return credentials, channels, err
}
