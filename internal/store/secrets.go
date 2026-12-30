package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/vault"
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
type Forgotten struct{ Credentials, Channels, Providers, Clusters, NetBoxes, OpenDCIMs, Stores, SecondSteps int64 }

// All is how many there were together.
func (f Forgotten) All() int64 {
	return f.Credentials + f.Channels + f.Providers + f.Clusters + f.NetBoxes + f.OpenDCIMs + f.Stores + f.SecondSteps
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
		{&out.Stores, "UPDATE secret_stores SET has_secret = 0, version = version + 1, updated_at = ? WHERE id IN (SELECT store_id FROM store_secrets)",
			"DELETE FROM store_secrets", []any{now}},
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
	// A second step that no code can be checked for would lock its user out. They sign in with the password alone until they
	// set it up again; whoever runs this has all of the data in their hands in any case.
	n, err := tx.ExecContext(ctx, "DELETE FROM second_steps")
	if err != nil {
		return out, err
	}
	if out.SecondSteps, err = n.RowsAffected(); err != nil {
		return out, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM recovery_codes"); err != nil {
		return out, err
	}
	// The keys that dcimsum shows to SAML providers are its own: it makes another when it needs one, and
	// the providers are given its metadata again.
	_, err = tx.ExecContext(ctx, "DELETE FROM saml_keys")
	return out, err
}

// sealedIn are the places that a sealed secret is stored in: the table, the column with the id of the
// thing it is of, and the column with the secret.
var sealedIn = []struct {
	of                vault.Owner
	table, id, sealed string
}{
	{vault.OfCredential, "credentials", "id", "secret"},
	{vault.OfChannel, "alert_secrets", "channel_id", "sealed"},
	{vault.OfProvider, "identity_secrets", "provider_id", "sealed"},
	{vault.OfCluster, "cluster_secrets", "cluster_id", "sealed"},
	{vault.OfNetBox, "netbox_secrets", "netbox_id", "sealed"},
	{vault.OfOpenDCIM, "opendcim_secrets", "opendcim_id", "sealed"},
	{vault.OfStore, "store_secrets", "store_id", "sealed"},
	{vault.OfSAML, "saml_keys", "id", "sealed"},
	{vault.OfSecond, "second_steps", "user_id", "sealed"},
}

// ResealSecrets seals every secret anew, all of them or none, and gives how many there were. Nothing else
// changes, also no version: for whoever edits one of these things it is as it was.
func (s *Store) ResealSecrets(ctx context.Context, tx *sql.Tx, from, to *vault.Vault) (int64, error) {
	var n int64
	for _, in := range sealedIn {
		rows, err := tx.QueryContext(ctx, "SELECT "+in.id+", "+in.sealed+" FROM "+in.table+" WHERE length("+in.sealed+") > 0 ORDER BY "+in.id)
		if err != nil {
			return 0, err
		}
		type one struct {
			id     int64
			sealed []byte
		}
		var all []one
		for rows.Next() {
			var o one
			if err := rows.Scan(&o.id, &o.sealed); err != nil {
				rows.Close()
				return 0, err
			}
			all = append(all, o)
		}
		if err := closeRows(rows); err != nil {
			return 0, err
		}
		for _, o := range all {
			sealed, err := from.Reseal(to, in.of, o.id, o.sealed)
			if err != nil {
				return 0, fmt.Errorf("%s %d: %w", in.table, o.id, err)
			}
			if _, err := tx.ExecContext(ctx, "UPDATE "+in.table+" SET "+in.sealed+" = ? WHERE "+in.id+" = ?", sealed, o.id); err != nil {
				return 0, err
			}
			n++
		}
	}
	return n, nil
}
