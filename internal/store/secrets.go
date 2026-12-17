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

// ForgetSecrets empties every credential's secret, for when the key they were sealed with is
// lost: the credentials keep their names, kinds and users, and each needs its secret again. It
// returns how many had one.
func (s *Store) ForgetSecrets(ctx context.Context, tx *sql.Tx) (int64, error) {
	r, err := tx.ExecContext(ctx, "UPDATE credentials SET secret = x'', version = version + 1, updated_at = ? WHERE length(secret) > 0", model.Now())
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}
