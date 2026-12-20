package store

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Sign-in failures in a row, per device and credential, kept so that a restart does not start
// the count again (see the auth_strikes table).

// AddAuthStrike counts one more failure of a credential on a device and returns the count.
func (s *Store) AddAuthStrike(ctx context.Context, tx *sql.Tx, device, credential int64) (int, error) {
	if _, err := tx.ExecContext(ctx, `INSERT INTO auth_strikes (device_id, credential_id, failures, last_at) VALUES (?, ?, 1, ?)
		ON CONFLICT (device_id, credential_id) DO UPDATE SET failures = auth_strikes.failures + 1, last_at = excluded.last_at`,
		device, credential, model.Now()); err != nil {
		return 0, err
	}
	var n int
	err := tx.QueryRowContext(ctx, "SELECT failures FROM auth_strikes WHERE device_id = ? AND credential_id = ?", device, credential).Scan(&n)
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

// PausedCredential is a credential that failed limit times in a row on a device.
type PausedCredential struct {
	CredentialID int64        `json:"credential_id"`
	Name         string       `json:"name"`
	Failures     int          `json:"failures"`
	LastAt       model.Millis `json:"last_at"`
}

// PausedOn is a credential that the schedule stopped using on a device.
type PausedOn struct {
	PausedCredential
	DeviceID   int64  `json:"device_id"`
	DeviceName string `json:"device_name"`
}

// AllPaused are the credentials that failed at least limit times in a row, with the devices they
// failed on, by credential and the devices by name.
func (s *Store) AllPaused(ctx context.Context, q querier, limit int) ([]PausedOn, error) {
	rows, err := q.QueryContext(ctx, `SELECT a.credential_id, c.name, a.failures, a.last_at, a.device_id, d.name FROM auth_strikes a
		JOIN credentials c ON c.id = a.credential_id JOIN devices d ON d.id = a.device_id WHERE a.failures >= ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PausedOn{}
	for rows.Next() {
		var p PausedOn
		if err := rows.Scan(&p.CredentialID, &p.Name, &p.Failures, &p.LastAt, &p.DeviceID, &p.DeviceName); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b PausedOn) int {
		return cmp.Or(naturalCompare(a.Name, b.Name), cmp.Compare(a.CredentialID, b.CredentialID), naturalCompare(a.DeviceName, b.DeviceName))
	})
	return out, rows.Err()
}

// ReleaseCredential forgets a credential's failures on these devices, or on every device when
// devices is empty, so that the schedule uses it there again. It returns how many devices it was
// paused on (limit failures or more); failures short of that are forgotten too.
func (s *Store) ReleaseCredential(ctx context.Context, tx *sql.Tx, credential int64, devices []int64, limit int) (int64, error) {
	where, args := " WHERE credential_id = ?", []any{credential}
	if len(devices) > 0 {
		where += " AND device_id IN (?" + strings.Repeat(", ?", len(devices)-1) + ")"
		for _, d := range devices {
			args = append(args, d)
		}
	}
	var n int64
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM auth_strikes"+where+" AND failures >= ?", append(slices.Clone(args), limit)...).Scan(&n); err != nil {
		return 0, err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM auth_strikes"+where, args...)
	return n, err
}

// PausedCredentials are the credentials that failed at least limit times in a row on a device.
func (s *Store) PausedCredentials(ctx context.Context, q querier, device int64, limit int) ([]PausedCredential, error) {
	rows, err := q.QueryContext(ctx, `SELECT a.credential_id, c.name, a.failures, a.last_at FROM auth_strikes a
		JOIN credentials c ON c.id = a.credential_id WHERE a.device_id = ? AND a.failures >= ? ORDER BY c.name`, device, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PausedCredential{}
	for rows.Next() {
		var p PausedCredential
		if err := rows.Scan(&p.CredentialID, &p.Name, &p.Failures, &p.LastAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
