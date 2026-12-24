package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Identity providers: where people sign in who have an account elsewhere, and their users here.

// ListIdentityProviders lists the providers by name, without their secrets.
func (s *Store) ListIdentityProviders(ctx context.Context, q querier) ([]model.IdentityProvider, error) {
	out, err := queryAll[model.IdentityProvider](ctx, q, selectFrom[model.IdentityProvider]("identity_providers")+" ORDER BY name")
	if err != nil {
		return nil, err
	}
	for i := range out {
		if err := countProviderUsers(ctx, q, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, fillPlaceGroups(ctx, q, out)
}

// GetIdentityProvider is one provider, without its secret.
func (s *Store) GetIdentityProvider(ctx context.Context, q querier, id int64) (*model.IdentityProvider, error) {
	v, err := queryOne[model.IdentityProvider](ctx, q, selectFrom[model.IdentityProvider]("identity_providers")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	if err := countProviderUsers(ctx, q, v); err != nil {
		return nil, err
	}
	one := []model.IdentityProvider{*v}
	err = fillPlaceGroups(ctx, q, one)
	return &one[0], err
}

func countProviderUsers(ctx context.Context, q querier, v *model.IdentityProvider) error {
	return q.QueryRowContext(ctx, "SELECT count(*) FROM users WHERE provider_id = ?", v.ID).Scan(&v.Users)
}

// tidyProvider fills in what may be left out and empties the fields its kind has no use for, so
// that a hidden field of a form cannot hold something nobody sees.
func tidyProvider(in *model.IdentityProviderFields) {
	for _, f := range []*string{&in.Name, &in.CA, &in.Issuer, &in.ClientID, &in.Scopes, &in.UsernameClaim, &in.GroupsClaim,
		&in.MetadataURL, &in.SignInURL, &in.NameClaim, &in.EmailClaim, &in.BindDN, &in.BaseDN, &in.UserFilter, &in.UsernameAttr, &in.GroupBaseDN, &in.GroupFilter} {
		*f = strings.TrimSpace(*f)
	}
	if in.DefaultRole == "" {
		in.DefaultRole = "none"
	}
	if in.Security == "" || in.Kind != "ldap" {
		in.Security = "tls"
	}
	if in.Kind != "saml" {
		in.MetadataURL, in.SignInURL, in.Certificates, in.NameClaim, in.EmailClaim, in.AllowUnsolicited = "", "", "", "", "", false
	}
	if in.Kind != "ldap" {
		in.Servers, in.BindDN, in.BaseDN, in.UserFilter, in.UsernameAttr, in.GroupBaseDN, in.GroupFilter = model.Tags{}, "", "", "", "", "", ""
	}
	switch in.Kind {
	case "saml":
		in.ClientID, in.Scopes = "", ""
	case "ldap":
		in.Issuer, in.ClientID, in.Scopes, in.UsernameClaim, in.GroupsClaim = "", "", "", "", ""
	}
}

// CreateIdentityProvider adds a provider without its secret, which the caller seals with the new
// id bound in and stores with SetIdentitySecret in the same write.
func (s *Store) CreateIdentityProvider(ctx context.Context, tx *sql.Tx, in *model.IdentityProviderFields) (int64, error) {
	tidyProvider(in)
	id, err := insertRow(ctx, tx, "identity_providers", in)
	if err != nil {
		return 0, err
	}
	return id, setPlaceGroups(ctx, tx, id, in.PlaceGroups)
}

// UpdateIdentityProvider replaces a provider's fields, not its secret, if it is still at version.
// Turned off, or with other groups, it ends the sessions of its users: who they are and what they
// may do is for it to say again.
func (s *Store) UpdateIdentityProvider(ctx context.Context, tx *sql.Tx, id, version int64, in *model.IdentityProviderFields) error {
	tidyProvider(in)
	cur, err := s.GetIdentityProvider(ctx, tx, id)
	if err != nil {
		return err
	}
	// Its users are known by what a provider of that kind calls them.
	if cur.Kind != in.Kind {
		return &FieldError{Code: "invalid", Field: "kind", Detail: "a provider keeps its kind; add another one"}
	}
	if err := updateRow(ctx, tx, "identity_providers", id, version, in, func() (any, error) { return s.GetIdentityProvider(ctx, seen{tx}, id) }); err != nil {
		return err
	}
	if err := setPlaceGroups(ctx, tx, id, in.PlaceGroups); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id IN (SELECT id FROM users WHERE provider_id = ?)", id)
	return err
}

// DeleteIdentityProvider deletes a provider with its users, who could not sign in any more, and
// with their sessions and tokens.
func (s *Store) DeleteIdentityProvider(ctx context.Context, tx *sql.Tx, id, version int64) error {
	return deleteRow(ctx, tx, "identity_providers", id, version, func() (any, error) { return s.GetIdentityProvider(ctx, seen{tx}, id) })
}

// IdentitySecret is a provider's sealed secret; empty when it has none.
func (s *Store) IdentitySecret(ctx context.Context, q querier, provider int64) ([]byte, error) {
	var b []byte
	err := q.QueryRowContext(ctx, "SELECT sealed FROM identity_secrets WHERE provider_id = ?", provider).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return b, err
}

// SetIdentitySecret stores a provider's sealed secret; nil takes it away.
func (s *Store) SetIdentitySecret(ctx context.Context, tx *sql.Tx, provider int64, sealed []byte) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM identity_secrets WHERE provider_id = ?", provider); err != nil {
		return err
	}
	if sealed != nil {
		if _, err := tx.ExecContext(ctx, "INSERT INTO identity_secrets (provider_id, sealed) VALUES (?, ?)", provider, sealed); err != nil {
			return mapError(err)
		}
	}
	_, err := tx.ExecContext(ctx, "UPDATE identity_providers SET has_secret = ? WHERE id = ?", sealed != nil, provider)
	return err
}

// UserBySubject is the user a provider knows as subject.
func (s *Store) UserBySubject(ctx context.Context, q querier, provider int64, subject string) (*model.User, error) {
	return queryOne[model.User](ctx, q, selectFrom[model.User]("users")+" WHERE provider_id = ? AND subject = ?", provider, subject)
}

// KnownUser is what a provider says of a user at a sign-in.
type KnownUser struct {
	Username    string `db:"username"`
	DisplayName string `db:"display_name"`
	Role        string `db:"role"`
	Narrow      bool   `db:"-"`
}

// NoteKnownUser stores what the provider says of a user now.
func (s *Store) NoteKnownUser(ctx context.Context, tx *sql.Tx, u *model.User, k *KnownUser) error {
	return updateRow(ctx, tx, "users", u.ID, u.Version, &struct {
		KnownUser
		Everywhere bool `db:"everywhere"`
	}{*k, everywhere(k.Role, k.Narrow)}, func() (any, error) { return s.GetUser(ctx, seen{tx}, u.ID) })
}

// ShutOut ends a user's sessions, tokens and calendar address, for one whom the provider gives no role
// any more.
func (s *Store) ShutOut(ctx context.Context, tx *sql.Tx, id int64) error {
	if err := s.endKeys(ctx, tx, id); err != nil {
		return err
	}
	return s.EndSessions(ctx, tx, id, "")
}
