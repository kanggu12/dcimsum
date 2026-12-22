package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/kanggu12/dcimsum/internal/backup"
	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// Beside the key in the data folder: the one that takes its place while the secrets are sealed anew, and
// the one before it, which backups made until then still need.
const (
	nextKeyFile = keyFile + ".new"
	lastKeyFile = keyFile + ".old"
)

// ErrKeyElsewhere is for a change of a key that is not the one in the data folder.
var ErrKeyElsewhere = errors.New("the secret key comes from elsewhere")

// ChangedKey is what a change of the key did.
type ChangedKey struct {
	// Secrets is how many were sealed anew.
	Secrets int64
	// Key is the file with the new key, and Old the one with the key before, when dcimsum keeps it.
	Key, Old string
	// Finished is whether a change that was cut off was ended, and no other key made.
	Finished bool
}

// ChangeKey seals every stored secret with a new key, which is made in the file next when that is not
// there yet. Without next it is the key of the data folder that changes. Nobody else may be at work on the
// database. It can be cut off anywhere: the database is sealed with the one key or with the other, both are
// in files, and SettleKey finds which.
func ChangeKey(ctx context.Context, st *store.Store, c *config.Config, next, actor string) (ChangedKey, error) {
	var out ChangedKey
	path := filepath.Join(c.Data, keyFile)
	given, from, err := GivenKey(c)
	if err != nil {
		return out, err
	}
	if given != "" && next == "" {
		return out, fmt.Errorf("%w: %s gives it, so say with --new-key-file which file the new one goes into", ErrKeyElsewhere, from)
	}
	if given == "" && next != "" {
		return out, fmt.Errorf("the secret key is the one in %s, which changes in its place: leave --new-key-file out", path)
	}
	if given == "" {
		// Cut off after everything was sealed, a change is ended here and that is all: whoever types the
		// command again wants a new key, and has it.
		if ended, err := settleKey(ctx, st, c.Data); err != nil {
			return out, err
		} else if ended {
			if old := OldKeys(c.Data); len(old) > 0 {
				out.Old = old[0]
			}
			out.Key, out.Finished = path, true
			return out, nil
		}
		if _, err := vault.ReadKey(path); err != nil {
			return out, err
		}
		from, next = path, filepath.Join(c.Data, nextKeyFile)
	}
	v, err := vault.Load(path, given)
	if err != nil {
		return out, err
	}
	if fits, _, err := keyFits(ctx, st, v); err != nil {
		return out, err
	} else if !fits {
		return out, wrongKey(from)
	}
	if err := vault.NewKey(next); err != nil && !errors.Is(err, fs.ErrExist) {
		return out, err
	}
	text, err := vault.ReadKey(next)
	if err != nil {
		return out, err
	}
	to, err := vault.Load(next, text)
	if err != nil {
		return out, err
	}
	if same, _, err := keyFits(ctx, st, to); err != nil {
		return out, err
	} else if same {
		return out, fmt.Errorf("%s has the key that is in use already", next)
	}
	if given == "" {
		// Before anything is sealed with the new one: backups made until now open with this. Each key that
		// was before stays, as its backups do.
		out.Old = filepath.Join(c.Data, lastKeyFile+"-"+time.Now().UTC().Format("20060102-150405"))
		if err := copyKey(path, out.Old); err != nil {
			return out, err
		}
		// Made by root for a server that runs as another user, they have to be that user's.
		backup.LikeOwner(out.Old, c.Data)
		backup.LikeOwner(next, c.Data)
	}
	if err := st.Write(ctx, func(tx *sql.Tx) (err error) {
		if out.Secrets, err = st.ResealSecrets(ctx, tx, v, to); err != nil {
			return err
		}
		if err := SaveKeyCheck(ctx, st, to, tx); err != nil {
			return err
		}
		return st.AddAudit(ctx, tx, &model.AuditEntry{Action: "credential.change_key", Entity: "credential",
			Summary: fmt.Sprintf("%d secrets sealed with a new key", out.Secrets), Actor: actor})
	}); err != nil {
		return out, err
	}
	out.Key = next
	if given == "" {
		out.Key = path
		return out, SettleKey(ctx, st, c.Data)
	}
	return out, nil
}

// OpenWith seals the secrets of a database that a backup was put back into with the key in use, given the
// file with the key that they are sealed with.
func OpenWith(ctx context.Context, st *store.Store, c *config.Config, file string) (n int64, err error) {
	text, err := vault.ReadKey(file)
	if err != nil {
		return 0, err
	}
	was, err := vault.Load(file, text)
	if err != nil {
		return 0, err
	}
	if fits, _, err := keyFits(ctx, st, was); err != nil {
		return 0, err
	} else if !fits {
		return 0, fmt.Errorf("the key in %s is not the one either", file)
	}
	given, _, err := GivenKey(c)
	if err != nil {
		return 0, err
	}
	now, err := vault.Load(filepath.Join(c.Data, keyFile), given)
	if err != nil {
		return 0, err
	}
	err = st.Write(ctx, func(tx *sql.Tx) (err error) {
		if n, err = st.ResealSecrets(ctx, tx, was, now); err != nil {
			return err
		}
		return SaveKeyCheck(ctx, st, now, tx)
	})
	return n, err
}

// OldKeys are the files with the keys that were changed since, the newest first.
func OldKeys(data string) []string {
	old, _ := filepath.Glob(filepath.Join(data, lastKeyFile+"-*"))
	slices.Sort(old)
	slices.Reverse(old)
	return old
}

// SettleKey ends a change of the data folder's key that was cut off. The new key takes the old one's place
// if the database is sealed with it, and goes if it is not.
func SettleKey(ctx context.Context, st *store.Store, data string) error {
	_, err := settleKey(ctx, st, data)
	return err
}

// settleKey is SettleKey, and says whether the new key took the old one's place.
func settleKey(ctx context.Context, st *store.Store, data string) (bool, error) {
	next := filepath.Join(data, nextKeyFile)
	text, err := vault.ReadKey(next)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		// Cut off while it was written: nothing is sealed with it.
		return false, os.Remove(next)
	}
	to, err := vault.Load(next, text)
	if err != nil {
		return false, err
	}
	fits, checked, err := keyFits(ctx, st, to)
	if err != nil {
		return false, err
	}
	if fits && checked {
		err := os.Rename(next, filepath.Join(data, keyFile))
		return err == nil, err
	}
	return false, os.Remove(next)
}

// copyKey writes the key of one file into another, readable by this user only.
func copyKey(from, to string) error {
	text, err := vault.ReadKey(from)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(to), ".secret-*.key")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, werr := f.WriteString(text + "\n")
	if err := errors.Join(werr, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), to)
}
