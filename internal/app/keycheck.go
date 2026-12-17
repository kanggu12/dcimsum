package app

import (
	"context"
	"database/sql"
	"encoding/base64"
	"fmt"

	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// keyCheckMeta is where the database keeps the key check (see vault.MakeCheck).
const keyCheckMeta = "vault.key_check"

// CheckKey makes sure the secret key is the one the database's secrets were sealed with. A
// database moved to another server without its secret.key, or a backup put back on a new one,
// would otherwise start with a new key and fail every collection later, one credential at a
// time, with every stored secret lost. where names the key for the message. A database with no
// check yet gets one: from its first start, or tried on a stored secret when it has any.
func CheckKey(ctx context.Context, st *store.Store, v *vault.Vault, where string) error {
	stored, err := st.GetMeta(ctx, st.Read(), keyCheckMeta)
	if err != nil {
		return err
	}
	if stored != "" {
		check, err := base64.StdEncoding.DecodeString(stored)
		if err != nil || !v.Matches(check) {
			return wrongKey(where)
		}
		return nil
	}
	// No check yet: a stored secret says whether the key is right; with none, any key is.
	id, sealed, found, err := st.AnySealedSecret(ctx, st.Read())
	if err != nil {
		return err
	}
	if found {
		if _, err := v.Open(id, sealed); err != nil {
			return wrongKey(where)
		}
	}
	return SaveKeyCheck(ctx, st, v, nil)
}

// SaveKeyCheck writes the check for v's key, in tx when one is given.
func SaveKeyCheck(ctx context.Context, st *store.Store, v *vault.Vault, tx *sql.Tx) error {
	check, err := v.MakeCheck()
	if err != nil {
		return err
	}
	if tx != nil {
		return st.SetMeta(ctx, tx, keyCheckMeta, base64.StdEncoding.EncodeToString(check))
	}
	return st.Write(ctx, func(tx *sql.Tx) error {
		return st.SetMeta(ctx, tx, keyCheckMeta, base64.StdEncoding.EncodeToString(check))
	})
}

// wrongKey says what to do when the key does not open the database's secrets.
func wrongKey(where string) error {
	return fmt.Errorf("the secret key in %s is not the one this database's credentials were sealed with. "+
		"Put back the secret.key that was next to this database (or set DCIMSUM_SECRET_KEY to it). "+
		"If that key is lost, \"dcimsum admin forget-secrets\" empties the stored secrets so that dcimsum starts; "+
		"each credential then needs its secret typed in again", where)
}
