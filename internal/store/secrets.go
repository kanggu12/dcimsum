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

// Forgotten is how many of each kind of thing had a secret that ForgetSecrets emptied.
type Forgotten struct{ Credentials, Channels, Providers, Clusters, NetBoxes, OpenDCIMs int64 }

// All is how many there were together.
func (f Forgotten) All() int64 {
	return f.Credentials + f.Channels + f.Providers + f.Clusters + f.NetBoxes + f.OpenDCIMs
}

// ForgetSecrets empties every credential's secret, every alert channel's address and secret and the
// secret of every identity provider, cluster, NetBox and openDCIM, for when the key they were sealed with is lost: the
// credentials keep their names, kinds and users, the channels their rules and the others the rest,
// and each needs its secret again.
func (s *Store) ForgetSecrets(ctx context.Context, tx *sql.Tx) (Forgotten, error) {
	var out Forgotten
	now := model.Now()
	for _, c := range []struct {
		n *int64
		// update changes the things that have a secret, and forget deletes the secrets where they are
		// in a table of their own.
		update, forget string
		args           []any
	}{
		{&out.Credentials, "UPDATE credentials SET secret = ?, version = version + 1, updated_at = ? WHERE length(secret) > 0", "", []any{[]byte{}, now}},
		{&out.Channels, "UPDATE alert_channels SET address_hint = '', has_secret = 0, version = version + 1, updated_at = ? WHERE id IN (SELECT channel_id FROM alert_secrets)",
			"DELETE FROM alert_secrets", []any{now}},
		{&out.Providers, "UPDATE identity_providers SET has_secret = 0, version = version + 1, updated_at = ? WHERE id IN (SELECT provider_id FROM identity_secrets)",
			"DELETE FROM identity_secrets", []any{now}},
		{&out.Clusters, "UPDATE clusters SET has_secret = 0, version = version + 1, updated_at = ? WHERE id IN (SELECT cluster_id FROM cluster_secrets)",
			"DELETE FROM cluster_secrets", []any{now}},
		{&out.NetBoxes, "UPDATE netboxes SET has_secret = 0, version = version + 1, updated_at = ? WHERE id IN (SELECT netbox_id FROM netbox_secrets)",
			"DELETE FROM netbox_secrets", []any{now}},
		{&out.OpenDCIMs, "UPDATE opendcims SET has_secret = 0, version = version + 1, updated_at = ? WHERE id IN (SELECT opendcim_id FROM opendcim_secrets)",
			"DELETE FROM opendcim_secrets", []any{now}},
	} {
		r, err := tx.ExecContext(ctx, c.update, c.args...)
		if err != nil {
			return out, err
		}
		if *c.n, err = r.RowsAffected(); err != nil {
			return out, err
		}
		if c.forget == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, c.forget); err != nil {
			return out, err
		}
	}
	return out, nil
}
