package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/secretstore"
	"github.com/kanggu12/dcimsum/internal/store"
)

// SecretStores reads the secrets that credentials have elsewhere; the keeper of the secretstore package
// is one.
type SecretStores interface {
	// Real is a secret itself, of one that may say that it is in a store.
	Real(ctx context.Context, secret string) (string, error)
	// Refresh reads the secrets of one store now, and notes how that went.
	Refresh(ctx context.Context, store int64) error
}

// StoreTest is how a try at a secret store went. What was read is not in it.
type StoreTest struct {
	OK        bool          `json:"ok"`
	Error     string        `json:"error,omitempty" doc:"Why it did not work, as the error of a store."`
	Detail    string        `json:"detail,omitempty"`
	Version   int64         `json:"version,omitempty" doc:"The version of the secret, in a store that counts them."`
	ChangedAt *model.Millis `json:"changed_at,omitempty" doc:"When the secret was last changed."`
}

// registerSecretStores declares the stores that credentials may have their secrets in.
func (s *Server) registerSecretStores(api huma.API) {
	const tag = "Access"
	ls := op("listSecretStores", http.MethodGet, "/secret-stores", operator, "List the secret stores with how their last reading went", tag)
	ls.Description += " A secret store is a HashiCorp Vault or an OpenBao. A credential that names a place in one has its secret read from there, every minute and never written down here."
	huma.Register(api, ls, func(ctx context.Context, _ *struct{}) (*List[model.SecretStore], error) {
		v, err := s.store.ListSecretStores(ctx, s.store.Read())
		if err == nil {
			each := make([]*model.SecretStore, len(v))
			for i := range v {
				each[i] = &v[i]
			}
			err = s.withRefs(ctx, s.store.Read(), each...)
		}
		return listOf(s, ctx, v, err)
	})
	(&resource[model.SecretStoreInput, model.SecretStore]{
		entity: "secret_store", noun: "SecretStore", path: "/secret-stores", tag: tag,
		get:     s.secretStore,
		name:    func(v *model.SecretStore) string { return v.Name },
		version: func(v *model.SecretStore) int64 { return v.Version },
		read:    operator,
		remove: func(ctx context.Context, tx *sql.Tx, id, version int64) error {
			v, err := s.secretStore(ctx, tx, id)
			if err != nil {
				return err
			}
			if len(v.Refs) > 0 {
				// The credentials first, as they are what most stores are for.
				blockers, err := s.store.CredentialsIn(ctx, tx, id)
				if err != nil {
					return err
				}
				for _, r := range v.Refs {
					blockers = append(blockers, store.Ref{Entity: r.Entity, ID: r.ID, Name: r.Name})
				}
				return &store.InUseError{Detail: "Others have their secret in it.", Blockers: blockers}
			}
			return s.store.DeleteSecretStore(ctx, tx, id, version)
		}, del: admin,
	}).register(s, api)

	cc := op("createSecretStore", http.MethodPost, "/secret-stores", admin, "Add a secret store", tag)
	cc.DefaultStatus = http.StatusCreated
	huma.Register(api, cc, func(ctx context.Context, in *CreateInput[model.SecretStoreInput]) (*One[model.SecretStore], error) {
		var out *model.SecretStore
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			if err := s.checkSecretStore(&in.Body.SecretStoreFields); err != nil {
				return nil, err
			}
			id, err := s.store.CreateSecretStore(ctx, tx, &in.Body.SecretStoreFields)
			if err != nil {
				return nil, err
			}
			if err := s.sealSecretStore(ctx, tx, id, &in.Body, nil); err != nil {
				return nil, err
			}
			if out, err = s.secretStore(ctx, tx, id); err != nil {
				return nil, err
			}
			return &edit{Action: "create", Entity: "secret_store", ID: id, Summary: out.Name, After: out}, nil
		})
		if err != nil {
			return nil, err
		}
		return &One[model.SecretStore]{ETag: etag(out.Version), Body: out}, nil
	})

	uc := op("updateSecretStore", http.MethodPut, "/secret-stores/{id}", admin, "Change a secret store; its token changes only when it is sent", tag)
	uc.Description += " The stored token goes only to the address it was given for: with another address, certificate, namespace or way to sign in it has to be sent again."
	huma.Register(api, uc, func(ctx context.Context, in *WriteInput[model.SecretStoreInput]) (*One[model.SecretStore], error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		var out *model.SecretStore
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			if err := s.checkSecretStore(&in.Body.SecretStoreFields); err != nil {
				return nil, err
			}
			before, err := s.store.GetSecretStore(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			if err := s.store.UpdateSecretStore(ctx, tx, in.ID, version, &in.Body.SecretStoreFields); err != nil {
				return nil, err
			}
			if err := s.sealSecretStore(ctx, tx, in.ID, &in.Body, before); err != nil {
				return nil, err
			}
			if out, err = s.secretStore(ctx, tx, in.ID); err != nil {
				return nil, err
			}
			summary := out.Name
			if in.Body.Secret != nil {
				summary += " (token replaced)"
			}
			return &edit{Action: "update", Entity: "secret_store", ID: in.ID, Summary: summary, Before: before, After: out}, nil
		})
		if err != nil {
			return nil, err
		}
		return &One[model.SecretStore]{ETag: etag(out.Version), Body: out}, nil
	})

	type StoreTestInput struct {
		Body struct {
			model.SecretStoreInput
			ID              int64  `json:"id,omitempty" minimum:"0" doc:"The store these are the settings of: its stored token is used when none is sent, for the address it was given for."`
			Path            string `json:"path,omitempty" maxLength:"1000" doc:"A secret to look for, as secret/dc/bmc. Without it, only signing in is tried."`
			Field           string `json:"field,omitempty" maxLength:"200" doc:"The field to look for in it."`
			PassphraseField string `json:"passphrase_field,omitempty" maxLength:"200" doc:"One more field to look for in it."`
		}
	}
	tc := op("testSecretStore", http.MethodPost, "/secret-stores/test", admin, "Sign in to a secret store with the settings sent, look for a secret, and store nothing", tag)
	tc.Description += " The answer is 200 whether it works or not; ok says which. What is read is never in the answer."
	huma.Register(api, tc, func(ctx context.Context, in *StoreTestInput) (*struct{ Body StoreTest }, error) {
		out, err := s.trySecretStore(ctx, &in.Body.SecretStoreInput, in.Body.ID, secretstore.Place{Path: in.Body.Path, Field: in.Body.Field, PassphraseField: in.Body.PassphraseField})
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &struct{ Body StoreTest }{Body: *out}, nil
	})

	rc := op("readSecretStore", http.MethodPost, "/secret-stores/{id}/read", operator, "Read what credentials have in a secret store now", tag)
	rc.Description += " The answer is the store after it, and is 200 whether it answered or not; error says why it did not."
	huma.Register(api, rc, func(ctx context.Context, in *IDInput) (*One[model.SecretStore], error) {
		if s.stores == nil {
			return nil, problem(http.StatusConflict, "not_running", "This server does not read secret stores.")
		}
		if _, err := s.store.GetSecretStore(ctx, s.store.Read(), in.ID); err != nil {
			return nil, s.fail(ctx, err)
		}
		if err := s.stores.Refresh(ctx, in.ID); err != nil {
			return nil, s.fail(ctx, err)
		}
		out, err := s.secretStore(ctx, s.store.Read(), in.ID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &One[model.SecretStore]{ETag: etag(out.Version), Body: out}, nil
	})

	s.registerCredentialTest(api)
	type UsesInput struct {
		ID    int64 `path:"id" minimum:"1"`
		Limit int   `query:"limit" minimum:"1" maximum:"1000" default:"200" doc:"How many devices to name."`
	}
	us := op("listCredentialUses", http.MethodGet, "/credentials/{id}/uses", operator, "What a credential is used for: devices, rules and access paths", tag)
	us.Description += " A device is there when the credential is the one it is signed in to with, chosen for it or given by a rule."
	huma.Register(api, us, func(ctx context.Context, in *UsesInput) (*struct{ Body store.CredentialUses }, error) {
		out, err := s.store.CredentialUses(ctx, s.store.Read(), in.ID, in.Limit)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &struct{ Body store.CredentialUses }{Body: *out}, nil
	})
}

// checkSecretStore checks an address that was typed in, before anything is sent to it.
func (s *Server) checkSecretStore(in *model.SecretStoreFields) error {
	address, err := secretstore.CheckURL(in.URL, s.cfg.AllowThisHost)
	if err != nil {
		return fieldProblem("url", "invalid", upperFirst(err.Error())+".")
	}
	in.URL = address
	if err := secretstore.CheckCA(in.CA); err != nil {
		return fieldProblem("ca", "invalid", upperFirst(err.Error())+".")
	}
	if in.Auth == "approle" && strings.TrimSpace(in.RoleID) == "" {
		return fieldProblem("role_id", "required", "The role's id is missing.")
	}
	return nil
}

// needsToken is the answer to settings whose stored token does not go with them.
func needsToken(in *model.SecretStoreFields, again bool) error {
	if again {
		return fieldProblem("secret", "required", "The token or secret id has to be given again for another address, certificate, namespace or way to sign in.")
	}
	if in.Auth == "approle" {
		return fieldProblem("secret", "required", "The secret id has to be given.")
	}
	return fieldProblem("secret", "required", "The token has to be given.")
}

// sealSecretStore stores the token sent for a store. before is the store as it was, nil for a new one.
func (s *Server) sealSecretStore(ctx context.Context, tx *sql.Tx, id int64, in *model.SecretStoreInput, before *model.SecretStore) error {
	if in.Secret == nil || strings.TrimSpace(*in.Secret) == "" {
		if before != nil && in.Secret == nil && before.SameDoor(&in.SecretStoreFields) {
			return nil
		}
		return needsToken(&in.SecretStoreFields, before != nil && before.HasSecret && in.Secret == nil)
	}
	sealed, err := s.vault.SealStore(id, strings.TrimSpace(*in.Secret))
	if err != nil {
		return err
	}
	return s.store.SetSecretStoreSecret(ctx, tx, id, sealed)
}

// trySecretStore signs in to a store with settings that are not stored.
func (s *Server) trySecretStore(ctx context.Context, in *model.SecretStoreInput, id int64, p secretstore.Place) (*StoreTest, error) {
	if err := s.checkSecretStore(&in.SecretStoreFields); err != nil {
		return nil, err
	}
	secret := ""
	if in.Secret != nil && strings.TrimSpace(*in.Secret) != "" {
		secret = strings.TrimSpace(*in.Secret)
	} else {
		if id == 0 {
			return nil, needsToken(&in.SecretStoreFields, false)
		}
		before, err := s.store.GetSecretStore(ctx, s.store.Read(), id)
		if err != nil {
			return nil, err
		}
		if !before.HasSecret || !before.SameDoor(&in.SecretStoreFields) {
			return nil, needsToken(&in.SecretStoreFields, before.HasSecret)
		}
		sealed, err := s.store.SecretStoreSecret(ctx, s.store.Read(), id)
		if err != nil {
			return nil, err
		}
		if secret, err = s.vault.OpenStore(id, sealed); err != nil {
			return nil, needsToken(&in.SecretStoreFields, before.HasSecret)
		}
	}
	if p.Path != "" && p.Field == "" {
		return nil, fieldProblem("field", "required", "Say which field of the secret to look for.")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out := &StoreTest{}
	v, err := secretstore.Try(ctx, &secretstore.Source{Fields: &in.SecretStoreFields, Secret: secret, ThisHost: s.cfg.AllowThisHost}, p)
	if err != nil {
		out.Error, out.Detail = collect.ClassOf(err), truncate(err.Error(), 1000)
		var e *collect.Error
		if errors.As(err, &e) {
			out.Detail = truncate(e.Detail, 1000)
		}
		return out, nil
	}
	out.OK, out.Version = true, v.Version
	if !v.ChangedAt.IsZero() {
		at := model.Millis(v.ChangedAt.UnixMilli())
		out.ChangedAt = &at
	}
	return out, nil
}

// checkPlace checks where a credential says its secret is. A credential has it here or in a store, and
// none is sent for one that is in a store.
func (s *Server) checkPlace(ctx context.Context, q store.Querier, in *model.CredentialInput) error {
	in.Path, in.Field, in.PassphraseField = strings.Trim(strings.TrimSpace(in.Path), "/"), strings.TrimSpace(in.Field), strings.TrimSpace(in.PassphraseField)
	if in.StoreID == nil {
		in.Path, in.Field, in.PassphraseField = "", "", ""
		return nil
	}
	if _, err := s.store.GetSecretStore(ctx, q, *in.StoreID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return fieldProblem("store_id", "not_found", "There is no such secret store.")
		}
		return err
	}
	switch {
	case in.Secret != "" || in.Passphrase != "":
		return fieldProblem("secret", "invalid", "The secret is in the store; none is kept here beside it.")
	case !strings.Contains(in.Path, "/"):
		return fieldProblem("store_path", "invalid", "Give the secret with its mount in front, as secret/dc/bmc.")
	case in.Field == "" && !(in.Kind == "snmp_v3" && in.AuthProtocol == ""):
		return fieldProblem("store_field", "required", "Say which field of it is the secret.")
	case in.Kind == "snmp_v3" && in.PrivProtocol != "" && in.PassphraseField == "":
		return fieldProblem("store_passphrase_field", "required", "Say which field of it is the privacy password.")
	}
	if in.Kind != "ssh_key" && in.Kind != "snmp_v3" {
		in.PassphraseField = ""
	}
	return nil
}

// keepRef is a secret as it is sealed: one that names a place in a store has the store's id in it.
func (s *Server) keepRef(ctx context.Context, q store.Querier, field, secret string) (string, error) {
	if !secretstore.IsRef(secret) {
		return secret, nil
	}
	all, err := s.store.ListSecretStores(ctx, q)
	if err != nil {
		return "", err
	}
	kept, wrong := secretstore.Keep(secret, all)
	if wrong != "" {
		return "", fieldProblem(field, "invalid", wrong)
	}
	return kept, nil
}

// real is a secret itself, of one as it was sent or opened.
func (s *Server) real(ctx context.Context, secret string) (string, error) {
	if !secretstore.IsRef(secret) {
		return secret, nil
	}
	if s.stores == nil {
		return "", collect.Errorf(collect.NotConfigured, "this server reads no secret stores")
	}
	return s.stores.Real(ctx, secret)
}

// storeRefs are what else has its secret in a store, besides the credentials: by the store's id.
func (s *Server) storeRefs(ctx context.Context, q store.Querier) (map[int64][]model.SecretRef, error) {
	out := map[int64][]model.SecretRef{}
	// One that cannot be opened, as after its key was lost, is nowhere until it is given again.
	part := ""
	add := func(entity string, id int64, name, secret string, err error) {
		if r, ok := secretstore.ParseRef(secret); ok && err == nil {
			out[r.Store] = append(out[r.Store], model.SecretRef{Entity: entity, ID: id, Name: name, Part: part, Path: r.Path, Field: r.Field})
		}
	}
	clusters, err := s.store.ListClusters(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, c := range clusters {
		if c.HasSecret {
			sealed, err := s.store.ClusterSecret(ctx, q, c.ID)
			if err != nil {
				return nil, err
			}
			secret, err := s.vault.OpenCluster(c.ID, sealed)
			add("cluster", c.ID, c.Name, secret, err)
		}
	}
	boxes, err := s.store.ListNetBoxes(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, n := range boxes {
		if n.HasSecret {
			sealed, err := s.store.NetBoxSecret(ctx, q, n.ID)
			if err != nil {
				return nil, err
			}
			secret, err := s.vault.OpenNetBox(n.ID, sealed)
			add("netbox", n.ID, n.Name, secret, err)
		}
	}
	dcims, err := s.store.ListOpenDCIMs(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, o := range dcims {
		if o.HasSecret {
			sealed, err := s.store.OpenDCIMSecret(ctx, q, o.ID)
			if err != nil {
				return nil, err
			}
			secret, err := s.vault.OpenOpenDCIM(o.ID, sealed)
			add("opendcim", o.ID, o.Name, secret, err)
		}
	}
	providers, err := s.store.ListIdentityProviders(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, p := range providers {
		if p.HasSecret {
			sealed, err := s.store.IdentitySecret(ctx, q, p.ID)
			if err != nil {
				return nil, err
			}
			secret, err := s.vault.OpenProvider(p.ID, sealed)
			add("identity_provider", p.ID, p.Name, secret, err)
		}
	}
	channels, err := s.store.ListAlertChannels(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, c := range channels {
		sealed, err := s.store.AlertSecret(ctx, q, c.ID)
		if err != nil {
			return nil, err
		}
		v, err := s.vault.OpenChannel(c.ID, sealed)
		part = "address"
		add("alert_channel", c.ID, c.Name, v.Address, err)
		part = "secret"
		add("alert_channel", c.ID, c.Name, v.Secret, err)
	}
	return out, nil
}

// withRefs puts into stores what is in each.
func (s *Server) withRefs(ctx context.Context, q store.Querier, stores ...*model.SecretStore) error {
	refs, err := s.storeRefs(ctx, q)
	if err != nil {
		return err
	}
	for _, st := range stores {
		if st.Refs = refs[st.ID]; st.Refs == nil {
			st.Refs = []model.SecretRef{}
		}
		st.UsedBy += int64(len(st.Refs))
	}
	return nil
}

// secretStore is one store with all that is in it.
func (s *Server) secretStore(ctx context.Context, q store.Querier, id int64) (*model.SecretStore, error) {
	v, err := s.store.GetSecretStore(ctx, q, id)
	if err != nil {
		return nil, err
	}
	return v, s.withRefs(ctx, q, v)
}
