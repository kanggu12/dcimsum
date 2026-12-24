package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Sign-in with SAML: the keys of dcimsum's own, the answers that wait for the browser they are for, and the
// assertions that were taken.

// SAMLKeyRow is a key as it is stored: its certificate, and the private key sealed.
type SAMLKeyRow struct {
	ID          int64        `db:"id"`
	Certificate string       `db:"certificate"`
	Sealed      []byte       `db:"sealed"`
	CreatedAt   model.Millis `db:"created_at"`
}

// SAMLKeys are the keys, the oldest first, which is the one that signs.
func (s *Store) SAMLKeys(ctx context.Context, q querier) ([]SAMLKeyRow, error) {
	return queryAll[SAMLKeyRow](ctx, q, "SELECT id, certificate, sealed, created_at FROM saml_keys ORDER BY id")
}

// AddSAMLKey stores a key. seal seals its private part, with the new id bound in.
func (s *Store) AddSAMLKey(ctx context.Context, tx *sql.Tx, certificate string, seal func(id int64) ([]byte, error)) (int64, error) {
	id, err := insertID(ctx, tx, "INSERT INTO saml_keys (certificate, sealed, created_at) VALUES (?, ?, ?)", certificate, []byte{}, model.Now())
	if err != nil {
		return 0, err
	}
	sealed, err := seal(id)
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, "UPDATE saml_keys SET sealed = ? WHERE id = ?", sealed, id)
	return id, err
}

// DeleteSAMLKey deletes a key.
func (s *Store) DeleteSAMLKey(ctx context.Context, tx *sql.Tx, id int64) error {
	res, err := tx.ExecContext(ctx, "DELETE FROM saml_keys WHERE id = ?", id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrNotFound)
	}
	return nil
}

// ErrUsed is an assertion that was taken before.
var ErrUsed = errors.New("this assertion was used before")

// UseAssertion notes that an assertion is taken, and refuses one that was before. id is a hash of its ID, and
// until when it cannot be taken any more by its own times. All servers of an installation note them in
// the same place, so that one is good once and not once at each.
func (s *Store) UseAssertion(ctx context.Context, tx *sql.Tx, provider int64, id string, until model.Millis) error {
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM saml_used WHERE provider_id = ? AND assertion = ?", provider, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrUsed
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO saml_used (provider_id, assertion, expires_at) VALUES (?, ?, ?)", provider, id, until)
	// Of two at the same moment the key of the table lets one in.
	if f, _ := faultOf(err); f == taken {
		return ErrUsed
	}
	return err
}

// SAMLAnswer is what a provider brought, while it waits to be fetched.
type SAMLAnswer struct {
	TokenHash  string `db:"token_hash"`
	ProviderID int64  `db:"provider_id"`
	// UserID is the admin who tries the provider out; nil for a sign-in.
	UserID *int64 `db:"user_id"`
	// Request is the request it is to, empty when nobody asked.
	Request string `db:"request"`
	// Answer is JSON, and empty until it came.
	Answer    string       `db:"answer"`
	ExpiresAt model.Millis `db:"expires_at"`
}

// AddSAMLAnswer stores one.
func (s *Store) AddSAMLAnswer(ctx context.Context, tx *sql.Tx, a *SAMLAnswer) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO saml_answers (token_hash, provider_id, user_id, request, answer, expires_at) VALUES (?, ?, ?, ?, ?, ?)",
		a.TokenHash, a.ProviderID, a.UserID, a.Request, a.Answer, a.ExpiresAt)
	return mapError(err)
}

// GetSAMLAnswer is the answer of a token that is not over.
func (s *Store) GetSAMLAnswer(ctx context.Context, q querier, hash string) (*SAMLAnswer, error) {
	return queryOne[SAMLAnswer](ctx, q, "SELECT token_hash, provider_id, user_id, request, answer, expires_at FROM saml_answers WHERE token_hash = ? AND expires_at > ?", hash, model.Now())
}

// TakeSAMLAnswer is the answer of a token for a sign-in, which is gone after: it signs in once. One whose
// time is over is gone too.
func (s *Store) TakeSAMLAnswer(ctx context.Context, tx *sql.Tx, hash string) (*SAMLAnswer, error) {
	a, err := s.GetSAMLAnswer(ctx, tx, hash)
	if err != nil {
		return nil, err
	}
	if a.UserID != nil {
		return nil, ErrNotFound
	}
	res, err := tx.ExecContext(ctx, "DELETE FROM saml_answers WHERE token_hash = ?", hash)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return nil, errors.Join(err, ErrNotFound)
	}
	return a, nil
}

// FillSAMLAnswer puts what came of a try into its row. The first that comes counts.
func (s *Store) FillSAMLAnswer(ctx context.Context, tx *sql.Tx, hash, answer string) error {
	_, err := tx.ExecContext(ctx, "UPDATE saml_answers SET answer = ? WHERE token_hash = ? AND user_id IS NOT NULL AND answer = ''", answer, hash)
	return err
}

// DeleteOldSAML deletes the answers nobody fetched, and the notes of assertions that their own times refuse
// by now.
func (s *Store) DeleteOldSAML(ctx context.Context, tx *sql.Tx) error {
	for _, table := range []string{"saml_answers", "saml_used"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE expires_at <= ?", model.Now()); err != nil {
			return err
		}
	}
	return nil
}

// ReadMetadata notes how a reading of a provider's metadata went. With found, what it says now takes the
// place of what is stored; the version counts up only when that is something else, as nothing changed for
// whoever edits the provider otherwise. Nobody is signed out: who may sign in is the same as before.
func (s *Store) ReadMetadata(ctx context.Context, tx *sql.Tx, id int64, signIn, certificates, failed string) (changed bool, err error) {
	if failed == "" {
		res, err := tx.ExecContext(ctx, "UPDATE identity_providers SET sign_in_url = ?, certificates = ?, version = version + 1, updated_at = ? WHERE id = ? AND kind = 'saml' AND (sign_in_url <> ? OR certificates <> ?)",
			signIn, certificates, model.Now(), id, signIn, certificates)
		if err != nil {
			return false, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return false, err
		}
		changed = n > 0
	}
	_, err = tx.ExecContext(ctx, "UPDATE identity_providers SET metadata_at = ?, metadata_error = ? WHERE id = ?", model.Now(), failed, id)
	return changed, err
}
