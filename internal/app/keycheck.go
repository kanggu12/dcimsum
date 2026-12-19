package app

import (
	"context"
	"database/sql"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"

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
	fits, checked, err := keyFits(ctx, st, v)
	if err != nil || checked && fits {
		return err
	}
	if !fits {
		return wrongKey(where)
	}
	return SaveKeyCheck(ctx, st, v, nil)
}

// keyFits tells whether v's key is the one the database's secrets were sealed with; checked is
// false for a database that has no check yet. It writes nothing.
func keyFits(ctx context.Context, st *store.Store, v *vault.Vault) (fits, checked bool, err error) {
	stored, err := st.GetMeta(ctx, st.Read(), keyCheckMeta)
	if err != nil {
		return false, false, err
	}
	if stored != "" {
		check, err := base64.StdEncoding.DecodeString(stored)
		return err == nil && v.Matches(check), true, nil
	}
	// No check yet: a stored secret says whether the key is right; with none, any key is.
	id, sealed, found, err := st.AnySealedSecret(ctx, st.Read())
	if err != nil || !found {
		return err == nil, false, err
	}
	_, err = v.Open(id, sealed)
	return err == nil, false, nil
}

// SecretsOpen tells whether the secrets in the database of a data folder open with the key a
// server on it would start with: the one given (DCIMSUM_SECRET_KEY) or the folder's secret.key.
// It makes no key, so a folder without one is a no when there is anything to open.
func SecretsOpen(ctx context.Context, st *store.Store, data, env string) (bool, error) {
	path := filepath.Join(data, keyFile)
	if info, err := os.Stat(path); env == "" && (err != nil || info.Size() == 0) {
		// The server would make a new key here, and refuse it for a database that knows its own.
		stored, err := st.GetMeta(ctx, st.Read(), keyCheckMeta)
		if err != nil || stored != "" {
			return false, err
		}
		_, _, found, err := st.AnySealedSecret(ctx, st.Read())
		return !found, err
	}
	v, err := vault.Load(path, env)
	if err != nil {
		return false, err
	}
	fits, _, err := keyFits(ctx, st, v)
	return fits, err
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
