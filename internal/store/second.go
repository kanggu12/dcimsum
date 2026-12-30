package store

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The second step of a sign-in: what a user's app and dcimsum share, and the codes for when the phone is gone. What a
// code has to be is said in internal/auth (second.go).

// SecondStep is a user's second step, on or being set up.
type SecondStep struct {
	UserID int64  `db:"user_id"`
	Sealed []byte `db:"sealed"`
	// OnSince is nil until a first code came out right: before that nothing is asked for.
	OnSince  *model.Millis `db:"on_since"`
	LastStep int64         `db:"last_step"`
}

// GetSecondStep is a user's second step, or ErrNotFound for one who has none.
func (s *Store) GetSecondStep(ctx context.Context, q querier, user int64) (*SecondStep, error) {
	return queryOne[SecondStep](ctx, q, selectFrom[SecondStep]("second_steps")+" WHERE user_id = ?", user)
}

// BeginSecondStep keeps a secret that a user is about to put into their app, in the place of one that they began with
// before. It says false when their second step is on already, which is turned off first.
func (s *Store) BeginSecondStep(ctx context.Context, tx *sql.Tx, user int64, sealed []byte) (bool, error) {
	if _, err := tx.ExecContext(ctx, "DELETE FROM second_steps WHERE user_id = ? AND on_since IS NULL", user); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO second_steps (user_id, sealed, created_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING", user, sealed, model.Now()); err != nil {
		return false, err
	}
	// Whether it is in there is read and not counted: MySQL counts a row that it found as one that it wrote.
	var kept []byte
	err := tx.QueryRowContext(ctx, "SELECT sealed FROM second_steps WHERE user_id = ?", user).Scan(&kept)
	return bytes.Equal(kept, sealed), err
}

// ConfirmSecondStep turns on what BeginSecondStep began: step is that of the first code, which is used with it.
func (s *Store) ConfirmSecondStep(ctx context.Context, tx *sql.Tx, user, step int64, recovery []string) error {
	res, err := tx.ExecContext(ctx, "UPDATE second_steps SET on_since = ?, last_step = ? WHERE user_id = ? AND on_since IS NULL", model.Now(), step, user)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return cmp.Or(err, ErrNotFound)
	}
	return s.SetRecoveryCodes(ctx, tx, user, recovery)
}

// TakeStep uses the code of a step, and says false when it or a later one was used already. The condition is in the
// statement: of two sign-ins with one code at the same moment, one gets in.
func (s *Store) TakeStep(ctx context.Context, tx *sql.Tx, user, step int64) (bool, error) {
	return changedOne(tx.ExecContext(ctx, "UPDATE second_steps SET last_step = ? WHERE user_id = ? AND on_since IS NOT NULL AND last_step < ?", step, user, step))
}

// TakeRecoveryCode uses a recovery code by its hash, and says false for one that is not there or was used.
func (s *Store) TakeRecoveryCode(ctx context.Context, tx *sql.Tx, user int64, hash string) (bool, error) {
	return changedOne(tx.ExecContext(ctx, "UPDATE recovery_codes SET used_at = ? WHERE user_id = ? AND hash = ? AND used_at IS NULL", model.Now(), user, hash))
}

func changedOne(res sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// SetRecoveryCodes keeps the hashes of new recovery codes; the ones before are gone with that, used or not.
func (s *Store) SetRecoveryCodes(ctx context.Context, tx *sql.Tx, user int64, hashes []string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM recovery_codes WHERE user_id = ?", user); err != nil {
		return err
	}
	b := batch{tx: tx, into: "INSERT INTO recovery_codes (user_id, hash)"}
	for _, h := range hashes {
		if err := b.add(ctx, user, h); err != nil {
			return err
		}
	}
	return b.write(ctx)
}

// RecoveryCodesLeft is how many of a user's recovery codes were not used yet.
func (s *Store) RecoveryCodesLeft(ctx context.Context, q querier, user int64) (int64, error) {
	var n int64
	err := q.QueryRowContext(ctx, "SELECT count(*) FROM recovery_codes WHERE user_id = ? AND used_at IS NULL", user).Scan(&n)
	return n, err
}

// EndSecondStep turns a user's second step off, and says false when there was none that was on.
func (s *Store) EndSecondStep(ctx context.Context, tx *sql.Tx, user int64) (bool, error) {
	on, err := changedOne(tx.ExecContext(ctx, "DELETE FROM second_steps WHERE user_id = ? AND on_since IS NOT NULL", user))
	if err != nil {
		return false, err
	}
	// One that was being set up goes as well, and the codes with either.
	for _, q := range []string{"DELETE FROM second_steps WHERE user_id = ?", "DELETE FROM recovery_codes WHERE user_id = ?"} {
		if _, err := tx.ExecContext(ctx, q, user); err != nil {
			return false, err
		}
	}
	return on, nil
}
