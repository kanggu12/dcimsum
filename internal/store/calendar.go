package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The addresses at which calendar programs read the maintenance windows: one a user, known by the hash
// of the key in it.

// installationKey is where the installation's own name is kept, in meta. Events carry it, so that those
// of two installations are not taken for each other in one calendar, and so that they are the same
// events after a restore or a move to another address.
const installationKey = "installation"

// Calendar is when a user's calendar address was made and last read; both nil when they have none.
func (s *Store) Calendar(ctx context.Context, q querier, user int64) (model.Calendar, error) {
	var v model.Calendar
	err := q.QueryRowContext(ctx, "SELECT created_at, used_at FROM calendar_keys WHERE user_id = ?", user).Scan(&v.CreatedAt, &v.UsedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return v, nil
	}
	return v, err
}

// SetCalendarKey gives a user a calendar address in the language locale, in place of the one they had.
// name is what the installation is called from now on if it has no name yet.
func (s *Store) SetCalendarKey(ctx context.Context, tx *sql.Tx, user int64, hash, locale, name string) error {
	if err := s.DropCalendarKey(ctx, tx, user); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO calendar_keys (user_id, key_hash, locale, created_at) VALUES (?, ?, ?, ?)", user, hash, locale, model.Now()); err != nil {
		return mapError(err)
	}
	if has, err := s.Installation(ctx, tx); err != nil || has != "" {
		return err
	}
	return s.SetMeta(ctx, tx, installationKey, name)
}

// DropCalendarKey ends a user's calendar address.
func (s *Store) DropCalendarKey(ctx context.Context, tx *sql.Tx, user int64) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM calendar_keys WHERE user_id = ?", user)
	return err
}

// CalendarUser is the user whose calendar address has the key with this hash, with the language they
// read it in. A user who is disabled has none.
func (s *Store) CalendarUser(ctx context.Context, q querier, hash string) (*model.User, error) {
	var id int64
	var locale string
	err := q.QueryRowContext(ctx, "SELECT user_id, locale FROM calendar_keys WHERE key_hash = ?", hash).Scan(&id, &locale)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u, err := s.GetUser(ctx, q, id)
	if err != nil {
		return nil, err
	}
	if u.Disabled {
		return nil, ErrNotFound
	}
	if u.Locale == "" {
		u.Locale = locale
	}
	return u, nil
}

// TouchCalendar notes that a user's calendar address was read.
func (s *Store) TouchCalendar(ctx context.Context, tx *sql.Tx, user int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE calendar_keys SET used_at = ? WHERE user_id = ?", model.Now(), user)
	return err
}

// Installation is the installation's own name, a random one; empty before it was needed.
func (s *Store) Installation(ctx context.Context, q querier) (string, error) {
	return s.GetMeta(ctx, q, installationKey)
}
