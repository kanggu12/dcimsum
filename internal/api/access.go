package api

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"sort"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

func (s *Server) registerAccess(api huma.API) {
	// Credentials: operators see which exist, to pick them for devices; only admins make and
	// change them. Nobody reads a secret back through the API.
	huma.Register(api, op("listCredentials", http.MethodGet, "/credentials", operator, "List credentials (never their secrets)", "Access"),
		func(ctx context.Context, _ *struct{}) (*List[model.Credential], error) {
			v, err := s.store.ListCredentials(ctx, s.store.Read())
			for i := range v {
				s.aged(&v[i])
			}
			return listOf(s, ctx, v, err)
		})
	(&resource[model.CredentialInput, model.Credential]{
		entity: "credential", noun: "Credential", path: "/credentials", tag: "Access",
		get: func(ctx context.Context, q store.Querier, id int64) (*model.Credential, error) {
			v, err := s.store.GetCredential(ctx, q, id)
			if v != nil {
				s.aged(v)
			}
			return v, err
		},
		name:    func(v *model.Credential) string { return v.Name },
		version: func(v *model.Credential) int64 { return v.Version },
		read:    operator,
		remove:  s.store.DeleteCredential, del: admin,
	}).register(s, api)

	cc := op("createCredential", http.MethodPost, "/credentials", admin, "Add a credential", "Access")
	cc.DefaultStatus = http.StatusCreated
	huma.Register(api, cc, func(ctx context.Context, in *CreateInput[model.CredentialInput]) (*One[model.Credential], error) {
		if in.Body.StoreID == nil {
			if err := cmp.Or(checkSecret(&in.Body), checkSNMP(&in.Body, vault.Secret{Secret: in.Body.Secret, Passphrase: in.Body.Passphrase})); err != nil {
				return nil, err
			}
		}
		var out *model.Credential
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			if err := s.checkPlace(ctx, tx, &in.Body); err != nil {
				return nil, err
			}
			id, err := s.store.CreateCredential(ctx, tx, &in.Body)
			if err != nil {
				return nil, err
			}
			if in.Body.StoreID == nil {
				if err := s.sealSecret(ctx, tx, id, &in.Body); err != nil {
					return nil, err
				}
			}
			if out, err = s.store.GetCredential(ctx, store.Seen(tx), id); err != nil {
				return nil, err
			}
			return &edit{Action: "create", Entity: "credential", ID: id, Summary: out.Name, After: out}, nil
		})
		if err != nil {
			return nil, err
		}
		return &One[model.Credential]{ETag: etag(out.Version), Body: out}, nil
	})

	huma.Register(api, op("updateCredential", http.MethodPut, "/credentials/{id}", admin, "Change a credential; its secret changes only when one is sent", "Access"),
		func(ctx context.Context, in *WriteInput[model.CredentialInput]) (*One[model.Credential], error) {
			version, err := ifMatch(in.IfMatch)
			if err != nil {
				return nil, err
			}
			if err := checkSecret(&in.Body); err != nil {
				return nil, err
			}
			var out *model.Credential
			_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
				before, err := s.store.GetCredential(ctx, store.Seen(tx), in.ID)
				if err != nil {
					return nil, err
				}
				if err := s.checkPlace(ctx, tx, &in.Body); err != nil {
					return nil, err
				}
				if err := s.store.UpdateCredential(ctx, tx, in.ID, version, &in.Body); err != nil {
					return nil, err
				}
				// A form that leaves the secret empty keeps the one stored: pages never have it
				// to send back.
				replaced := in.Body.Secret != ""
				moved := (before.StoreID == nil) != (in.Body.StoreID == nil)
				switch {
				case in.Body.StoreID != nil:
					// Another place in a store is another secret.
					replaced = moved || *before.StoreID != *in.Body.StoreID || before.Path != in.Body.Path || before.Field != in.Body.Field || before.PassphraseField != in.Body.PassphraseField
					err = checkSNMP(&in.Body, vault.Secret{Secret: in.Body.Field, Passphrase: in.Body.PassphraseField})
				case moved && in.Body.Secret == "" && !(in.Body.Kind == "snmp_v3" && in.Body.AuthProtocol == ""):
					err = fieldProblem("secret", "required", "The secret was in a store until now. Give the one to keep here.")
				case in.Body.Kind == "snmp_v3":
					replaced, err = s.keepSNMP(ctx, tx, before, &in.Body)
				case in.Body.Kind == "snmp_v2c" && before.Kind != in.Body.Kind && before.HasSecret && !replaced:
					// A community goes over the network as it is written. What was stored was
					// given as a password, and is not sent like that.
					err = fieldProblem("secret", "required", "Give the community; the secret stored for the kind it was before is not used as one.")
				default:
					err = checkSNMP(&in.Body, vault.Secret{})
				}
				if err != nil {
					return nil, err
				}
				if replaced && in.Body.StoreID != nil {
					if err := s.store.ForgetCredentialSecret(ctx, tx, in.ID); err != nil {
						return nil, err
					}
				} else if replaced {
					if err := s.sealSecret(ctx, tx, in.ID, &in.Body); err != nil {
						return nil, err
					}
				}
				if out, err = s.store.GetCredential(ctx, store.Seen(tx), in.ID); err != nil {
					return nil, err
				}
				summary := out.Name
				if replaced {
					summary += " (secret replaced)"
				}
				// Another password or user is another credential to the devices that refused the
				// old one: the schedule tries it, without someone collecting from each by hand.
				if replaced || in.Body.Username != before.Username || out.AuthProtocol != before.AuthProtocol || out.PrivProtocol != before.PrivProtocol {
					if _, err := s.store.ReleaseCredential(ctx, tx, in.ID, nil, collect.AuthStrikes); err != nil {
						return nil, err
					}
				}
				return &edit{Action: "update", Entity: "credential", ID: in.ID, Summary: summary, Before: before, After: out}, nil
			})
			if err != nil {
				return nil, err
			}
			return &One[model.Credential]{ETag: etag(out.Version), Body: out}, nil
		})

	huma.Register(api, op("listCredentialRules", http.MethodGet, "/credential-rules", operator, "List the rules that pick credentials for devices", "Access"),
		func(ctx context.Context, _ *struct{}) (*List[model.CredentialRule], error) {
			v, err := s.store.ListCredentialRules(ctx, s.store.Read())
			return listOf(s, ctx, v, err)
		})
	(&resource[model.CredentialRuleInput, model.CredentialRule]{
		entity: "credential_rule", noun: "CredentialRule", path: "/credential-rules", tag: "Access",
		get: s.store.GetCredentialRule, create: s.store.CreateCredentialRule, update: s.store.UpdateCredentialRule, remove: s.store.DeleteCredentialRule,
		name:    func(v *model.CredentialRule) string { return v.Purpose + " " + v.Match + " " + v.Value },
		version: func(v *model.CredentialRule) int64 { return v.Version },
		read:    operator, write: admin, del: admin,
	}).register(s, api)

	type PreviewInput struct {
		Limit int  `query:"limit" minimum:"0" maximum:"1000" default:"50" doc:"How many of the devices to name."`
		Own   bool `query:"own" doc:"Name only those that have a credential of their own."`
		Body  store.RuleTry
	}
	pr := op("previewCredentialRule", http.MethodPost, "/credential-rules/preview", operator, "Which devices a rule would match, and which would get its credential", "Access")
	pr.Description += " Nothing is stored. A rule loses to a device's own credential, to a rule of a higher priority, and to an older one of the same priority."
	pr.DefaultStatus = http.StatusOK
	huma.Register(api, pr, func(ctx context.Context, in *PreviewInput) (*struct{ Body *store.RulePreview }, error) {
		tx, err := s.store.Read().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		defer tx.Rollback()
		v, err := s.store.PreviewRule(ctx, tx, in.Body, in.Limit, in.Own)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &struct{ Body *store.RulePreview }{Body: v}, nil
	})

	lp := op("listPausedCredentials", http.MethodGet, "/credentials/paused", operator, "The credentials the schedule stopped using, and on which devices", "Access")
	lp.Description += " A credential is paused on a device after its sign-in was refused three times in a row, so that a wrong password does not lock the account."
	huma.Register(api, lp, func(ctx context.Context, _ *struct{}) (*List[store.PausedOn], error) {
		v, err := s.store.AllPaused(ctx, s.store.Read(), collect.AuthStrikes)
		return listOf(s, ctx, v, err)
	})
	type ReleaseInput struct {
		ID   int64 `path:"id" minimum:"1"`
		Body struct {
			DeviceIDs []int64 `json:"device_ids,omitempty" maxItems:"5000" doc:"Only on these devices; left out, on every device it is paused on."`
		}
	}
	type ReleaseOutput struct {
		Body struct {
			Released int64 `json:"released" doc:"On how many devices it was paused."`
		}
	}
	// For an operator, as collecting from a device by hand, which releases its credentials too.
	rc := op("releaseCredential", http.MethodPost, "/credentials/{id}/release", operator, "Let the schedule use a paused credential again", "Access")
	rc.DefaultStatus = http.StatusOK
	huma.Register(api, rc, func(ctx context.Context, in *ReleaseInput) (*ReleaseOutput, error) {
		out := &ReleaseOutput{}
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			c, err := s.store.GetCredential(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			if out.Body.Released, err = s.store.ReleaseCredential(ctx, tx, in.ID, in.Body.DeviceIDs, collect.AuthStrikes); err != nil {
				return nil, err
			}
			return &edit{Action: "release", Entity: "credential", ID: in.ID, Summary: c.Name + " on " + itoa(int(out.Body.Released)) + " devices"}, nil
		})
		if err != nil {
			return nil, err
		}
		return out, nil
	})

	huma.Register(api, op("listAccessPaths", http.MethodGet, "/access-paths", operator, "List access paths (hosts to go through)", "Access"),
		func(ctx context.Context, _ *struct{}) (*List[model.AccessPath], error) {
			v, err := s.store.ListAccessPaths(ctx, s.store.Read())
			return listOf(s, ctx, v, err)
		})
	(&resource[model.AccessPathInput, model.AccessPath]{
		entity: "access_path", noun: "AccessPath", path: "/access-paths", tag: "Access",
		get: s.store.GetAccessPath, create: s.store.CreateAccessPath, update: s.store.UpdateAccessPath, remove: s.store.DeleteAccessPath,
		name: func(v *model.AccessPath) string { return v.Name }, version: func(v *model.AccessPath) int64 { return v.Version },
		read: operator, write: admin, del: admin,
	}).register(s, api)

	type ResolvedOutput struct {
		Body struct {
			Items  []store.ResolvedCredential `json:"items" nullable:"false"`
			Paused []store.PausedCredential   `json:"paused" nullable:"false" doc:"Credentials, the device's own or a jump host's on the way, that the schedule stopped using on this device after sign-ins were refused this many times in a row. Collecting now tries them again."`
		}
	}
	huma.Register(api, op("getDeviceCredentials", http.MethodGet, "/devices/{id}/credentials", operator, "Which credential each way of collecting uses for a device, and why", "Access"),
		func(ctx context.Context, in *IDInput) (*ResolvedOutput, error) {
			// That they may ask for the device was seen (narrow.go). The rules and the credentials are no place's: which of
			// them is this device's is worked out as dcimsum does before it signs in.
			ctx = store.Program(ctx)
			m, err := s.store.ResolveCredentials(ctx, s.store.Read(), in.ID)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			out := &ResolvedOutput{}
			out.Body.Items = []store.ResolvedCredential{}
			for _, r := range m {
				out.Body.Items = append(out.Body.Items, r)
			}
			sort.Slice(out.Body.Items, func(i, j int) bool { return out.Body.Items[i].Purpose < out.Body.Items[j].Purpose })
			if out.Body.Paused, err = s.store.PausedCredentials(ctx, s.store.Read(), in.ID, collect.AuthStrikes); err != nil {
				return nil, s.fail(ctx, err)
			}
			return out, nil
		})

	type SetCredInput struct {
		ID      int64  `path:"id" minimum:"1"`
		Purpose string `path:"purpose" enum:"ssh,bmc,snmp,snmp_write"`
		Body    struct {
			CredentialID int64 `json:"credential_id" minimum:"0" doc:"0 goes back to the rules."`
		}
	}
	// Picking a device's credential is for admins: it decides which secret goes to the device's
	// address, and an operator who could pick one could pick the strongest for a device of
	// their own.
	sc := op("setDeviceCredential", http.MethodPut, "/devices/{id}/credentials/{purpose}", admin, "Choose a device's own credential for a way of collecting", "Access")
	sc.DefaultStatus = http.StatusNoContent
	huma.Register(api, sc, func(ctx context.Context, in *SetCredInput) (*Empty, error) {
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			d, err := s.store.GetDevice(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			// The device's own choice before, 0 for none, so that the entry says what it
			// replaced and the change can be undone from the audit log alone.
			had, err := s.store.ResolveCredentials(ctx, tx, in.ID)
			if err != nil {
				return nil, err
			}
			before := int64(0)
			if r, ok := had[in.Purpose]; ok && r.Via == "device" {
				before = r.CredentialID
			}
			if err := s.store.SetDeviceCredential(ctx, tx, in.ID, in.Purpose, in.Body.CredentialID); err != nil {
				return nil, err
			}
			return &edit{Action: "credential", Entity: "device", ID: in.ID, Summary: d.Name + " " + in.Purpose,
				Before: map[string]int64{in.Purpose: before}, After: map[string]int64{in.Purpose: in.Body.CredentialID}}, nil
		})
		return nil, err
	})

	// The same for many: a search of a network gives each device that it adds the credential that got in, and when some of
	// them get another, or are to follow the rules after all, that is one change.
	type SetCredsInput struct {
		Body struct {
			DeviceIDs    []int64 `json:"device_ids" minItems:"1" maxItems:"5000" nullable:"false"`
			Purpose      string  `json:"purpose" enum:"ssh,bmc,snmp,snmp_write"`
			CredentialID int64   `json:"credential_id" minimum:"0" doc:"0 goes back to the rules."`
		}
	}
	type SetCredsOutput struct {
		Body struct {
			Changed int `json:"changed" doc:"On how many of the devices it was another before."`
		}
	}
	huma.Register(api, op("setDeviceCredentials", http.MethodPost, "/devices/credentials", admin, "Choose the own credential of many devices for a way of collecting", "Access"),
		func(ctx context.Context, in *SetCredsInput) (*SetCredsOutput, error) {
			out := &SetCredsOutput{}
			ids := slices.Compact(slices.Sorted(slices.Values(in.Body.DeviceIDs)))
			err := s.store.Write(ctx, func(tx *sql.Tx) error {
				devices, err := s.store.GetDevices(ctx, store.Seen(tx), ids)
				if err != nil {
					return err
				}
				had, err := s.store.OwnCredentials(ctx, tx, in.Body.Purpose, ids)
				if err != nil {
					return err
				}
				var changed []model.Device
				var before, after []any
				for _, d := range devices {
					if had[d.ID] == in.Body.CredentialID {
						continue
					}
					if err := s.store.SetDeviceCredential(ctx, tx, d.ID, in.Body.Purpose, in.Body.CredentialID); err != nil {
						return err
					}
					changed = append(changed, d)
					before = append(before, map[string]any{"id": d.ID, "name": d.Name, in.Body.Purpose: had[d.ID]})
					after = append(after, map[string]any{"id": d.ID, "name": d.Name, in.Body.Purpose: in.Body.CredentialID})
				}
				out.Body.Changed = len(changed)
				if len(changed) == 0 {
					return nil
				}
				return s.audit(ctx, tx, &edit{Action: "credential", Entity: "device", ID: soleDevice(changed), Summary: deviceNames(changed) + " " + in.Body.Purpose, Before: before, After: after})
			})
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			if out.Body.Changed > 0 {
				s.events.ChangedAll("device", ids)
				s.audited()
			}
			return out, nil
		})

	// Host keys and TLS pins: the first key or certificate seen is trusted; a different one
	// stops collection from that address until an admin accepts it here.
	huma.Register(api, op("listHostKeys", http.MethodGet, "/host-keys", operator, "List trusted SSH host keys", "Access"),
		func(ctx context.Context, _ *struct{}) (*List[model.HostKey], error) {
			v, err := s.store.ListHostKeys(ctx, s.store.Read())
			return listOf(s, ctx, v, err)
		})
	s.trustOps(api, "host_key", "HostKey", "/host-keys",
		func(ctx context.Context, tx *sql.Tx, id int64) (any, string, error) {
			k, err := s.store.GetHostKey(ctx, store.Seen(tx), id)
			if err != nil {
				return nil, "", err
			}
			return k, k.Address + ":" + itoa(int(k.Port)), nil
		}, s.store.AcceptHostKey, s.store.DeleteHostKey)

	huma.Register(api, op("listTLSPins", http.MethodGet, "/tls-pins", operator, "List trusted BMC certificates", "Access"),
		func(ctx context.Context, _ *struct{}) (*List[model.TLSPin], error) {
			v, err := s.store.ListTLSPins(ctx, s.store.Read())
			return listOf(s, ctx, v, err)
		})
	s.trustOps(api, "tls_pin", "TLSPin", "/tls-pins",
		func(ctx context.Context, tx *sql.Tx, id int64) (any, string, error) {
			pins, err := s.store.ListTLSPins(ctx, store.Seen(tx))
			if err != nil {
				return nil, "", err
			}
			for i := range pins {
				if pins[i].ID == id {
					return &pins[i], pins[i].Address + ":" + itoa(int(pins[i].Port)), nil
				}
			}
			return nil, "", store.ErrNotFound
		}, s.store.AcceptTLSPin, s.store.DeleteTLSPin)
}

// AcceptInput is an accept of the offer an admin looked at.
type AcceptInput struct {
	ID   int64 `path:"id" minimum:"1"`
	Body struct {
		Fingerprint string `json:"fingerprint" minLength:"1" doc:"The offered fingerprint that was looked at. When the address offers another one by now, nothing is trusted and the answer is 409 offer_changed."`
	}
}

// trustOps declares accepting an offered key or certificate, and forgetting one (the next one
// seen is then trusted, for a host that was rebuilt on purpose).
func (s *Server) trustOps(api huma.API, entity, noun, path string,
	get func(ctx context.Context, tx *sql.Tx, id int64) (any, string, error),
	accept func(ctx context.Context, tx *sql.Tx, id int64, seen string) error,
	forget func(ctx context.Context, tx *sql.Tx, id int64) error) {
	ac := op("accept"+noun, http.MethodPost, path+"/{id}/accept", admin, "Trust the new key or certificate offered at an address", "Access")
	ac.DefaultStatus = http.StatusNoContent
	huma.Register(api, ac, func(ctx context.Context, in *AcceptInput) (*Empty, error) {
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			before, name, err := get(ctx, tx, in.ID)
			if err != nil {
				return nil, err
			}
			if err := accept(ctx, tx, in.ID, in.Body.Fingerprint); err != nil {
				return nil, err
			}
			after, _, err := get(ctx, tx, in.ID)
			return &edit{Action: "accept", Entity: entity, ID: in.ID, Summary: name, Before: before, After: after}, err
		})
		return nil, err
	})
	fo := op("delete"+noun, http.MethodDelete, path+"/{id}", admin, "Forget a trusted key or certificate", "Access")
	fo.DefaultStatus = http.StatusNoContent
	huma.Register(api, fo, func(ctx context.Context, in *IDInput) (*Empty, error) {
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			before, name, err := get(ctx, tx, in.ID)
			if err != nil {
				return nil, err
			}
			return &edit{Action: "delete", Entity: entity, ID: in.ID, Summary: name, Before: before}, forget(ctx, tx, in.ID)
		})
		return nil, err
	})
}

// checkSecret checks a credential's secret before it is stored: a private key that does not
// parse, or a passphrase that does not open it, is said now instead of at the first collection.
func checkSecret(in *model.CredentialInput) error {
	if in.Kind != "ssh_key" || in.Secret == "" {
		return nil
	}
	var err error
	if in.Passphrase != "" {
		_, err = ssh.ParseRawPrivateKeyWithPassphrase([]byte(in.Secret), []byte(in.Passphrase))
		if err != nil {
			return fieldProblem("passphrase", "invalid", "The key does not open with this passphrase, or is not a private key.")
		}
		return nil
	}
	_, err = ssh.ParseRawPrivateKey([]byte(in.Secret))
	if _, ok := err.(*ssh.PassphraseMissingError); ok {
		return fieldProblem("passphrase", "required", "This key is encrypted; give its passphrase.")
	}
	if err != nil {
		return fieldProblem("secret", "invalid", "This is not a private key in a form SSH reads (OpenSSH or PEM).")
	}
	return nil
}

// checkSNMP checks that an SNMPv3 user has what its protocols need: a name, a password to sign with
// and one to encrypt with. sec is what the credential will hold.
func checkSNMP(in *model.CredentialInput, sec vault.Secret) error {
	switch {
	case in.Kind != "snmp_v3" && in.AuthProtocol+in.PrivProtocol != "":
		return fieldProblem("auth_protocol", "invalid", "Only a user of SNMP version 3 has an authentication and a privacy protocol.")
	case in.Kind != "snmp_v3":
		return nil
	case in.Username == "":
		return fieldProblem("username", "required", "SNMP version 3 signs in with a user's name.")
	case in.PrivProtocol != "" && in.AuthProtocol == "":
		return fieldProblem("auth_protocol", "required", "SNMP version 3 encrypts only messages that are signed; choose an authentication protocol too.")
	case in.AuthProtocol != "" && sec.Secret == "":
		return fieldProblem("secret", "required", "Give the authentication password.")
	case in.PrivProtocol != "" && sec.Passphrase == "":
		return fieldProblem("passphrase", "required", "Give the privacy password.")
	}
	return nil
}

// registerCredentialTest declares the try of a credential on one device.
func (s *Server) registerCredentialTest(api huma.API) {
	type TestInput struct {
		Body struct {
			model.CredentialInput
			ID       int64 `json:"id,omitempty" minimum:"0" doc:"The credential these are the fields of: its stored secret is used when none is sent."`
			DeviceID int64 `json:"device_id" minimum:"1" doc:"The device to sign in to."`
		}
	}
	tc := op("testCredential", http.MethodPost, "/credentials/test", admin, "Sign in to one device with a credential as it is sent, and store nothing", "Access")
	tc.Description += " The answer is 200 whether it works or not; ok says which. It goes to the device's own address, through its own access path, and a refusal pauses nothing."
	huma.Register(api, tc, func(ctx context.Context, in *TestInput) (*struct{ Body collect.Tried }, error) {
		if s.collect == nil {
			return nil, problem(http.StatusServiceUnavailable, "stopping", "Collection is not running in this server.")
		}
		c, sec, err := s.asSent(ctx, &in.Body.CredentialInput, in.Body.ID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		out, err := s.collect.TryCredential(ctx, in.Body.DeviceID, c, sec)
		var why *collect.Error
		if errors.As(err, &why) && why.Class == collect.ReachUnconfirmed {
			return nil, problem(http.StatusConflict, "reach_unconfirmed", "The credential was not tried: "+why.Detail+".")
		}
		if errors.As(err, &why) && why.Class == collect.NotConfigured {
			return nil, problem(http.StatusConflict, "no_address", "The credential was not tried: "+why.Detail+".")
		}
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		out.Detail = truncate(out.Detail, 1000)
		return &struct{ Body collect.Tried }{Body: *out}, nil
	})
}

// asSent is a credential as a form holds it, with its secret: the one that was sent, or the stored one of
// the credential with that id, as a change of it would keep it. One that is in a store comes without.
func (s *Server) asSent(ctx context.Context, in *model.CredentialInput, id int64) (*model.Credential, vault.Secret, error) {
	q := s.store.Read()
	c := &model.Credential{Name: cmp.Or(in.Name, in.Username), Kind: in.Kind, Username: in.Username, Sudo: in.Sudo, AuthProtocol: in.AuthProtocol, PrivProtocol: in.PrivProtocol}
	sec := vault.Secret{Secret: in.Secret, Passphrase: in.Passphrase}
	if in.StoreID != nil {
		if err := s.checkPlace(ctx, q, in); err != nil {
			return nil, sec, err
		}
		st, err := s.store.GetSecretStore(ctx, q, *in.StoreID)
		if err != nil {
			return nil, sec, err
		}
		c.SecretPlace, c.StoreName = in.SecretPlace, st.Name
		return c, vault.Secret{}, checkSNMP(in, vault.Secret{Secret: in.Field, Passphrase: in.PassphraseField})
	}
	if id != 0 {
		before, err := s.store.GetCredential(ctx, q, id)
		if err != nil {
			return nil, sec, err
		}
		if in.Kind == "snmp_v3" {
			if _, err := s.keepSNMP(ctx, q, before, in); err != nil {
				return nil, sec, err
			}
			return c, vault.Secret{Secret: in.Secret, Passphrase: in.Passphrase}, nil
		}
		if in.Secret == "" && before.HasSecret && before.StoreID == nil && before.Kind == in.Kind {
			sealed, err := s.store.CredentialSecret(ctx, q, id)
			if err != nil {
				return nil, sec, err
			}
			if sec, err = s.vault.OpenSecret(id, sealed); err != nil {
				return nil, sec, fieldProblem("secret", "required", "The stored secret cannot be opened and has to be given again.")
			}
			return c, sec, nil
		}
	}
	if in.Secret == "" && !(in.Kind == "snmp_v3" && in.AuthProtocol == "") {
		return nil, sec, fieldProblem("secret", "required", "Give the secret to try.")
	}
	return c, sec, cmp.Or(checkSecret(in), checkSNMP(in, sec))
}

// keepSNMP fills in the passwords of an SNMPv3 user that a change leaves out with those stored: it
// has two, and a form that replaces one sends only that. A password whose protocol is taken away
// goes with it. It tells whether there is something to seal.
func (s *Server) keepSNMP(ctx context.Context, q store.Querier, before *model.Credential, in *model.CredentialInput) (bool, error) {
	sent := vault.Secret{Secret: in.Secret, Passphrase: in.Passphrase}
	var had vault.Secret
	if before.Kind == "snmp_v3" && before.HasSecret && before.StoreID == nil {
		sealed, err := s.store.CredentialSecret(ctx, q, before.ID)
		if err != nil {
			return false, err
		}
		if had, err = s.vault.OpenSecret(before.ID, sealed); err != nil {
			return false, err
		}
	}
	in.Secret, in.Passphrase = cmp.Or(in.Secret, had.Secret), cmp.Or(in.Passphrase, had.Passphrase)
	if in.AuthProtocol == "" {
		in.Secret = ""
	}
	if in.PrivProtocol == "" {
		in.Passphrase = ""
	}
	now := vault.Secret{Secret: in.Secret, Passphrase: in.Passphrase}
	return now != had || sent != vault.Secret{}, checkSNMP(in, now)
}

// sealSecret seals and stores a credential's secret, bound to its id.
func (s *Server) sealSecret(ctx context.Context, tx *sql.Tx, id int64, in *model.CredentialInput) error {
	sealed, err := s.vault.SealSecret(id, vault.Secret{Secret: in.Secret, Passphrase: in.Passphrase})
	if err != nil {
		return err
	}
	return s.store.SetCredentialSecret(ctx, tx, id, sealed)
}

// aged says of a credential whether its secret was not changed for longer than the setting has it.
func (s *Server) aged(c *model.Credential) {
	days := s.settings.Int("health.secret_days", 365)
	c.Old = days > 0 && c.SecretAt != nil && time.Since(time.UnixMilli(int64(*c.SecretAt))) > time.Duration(days)*24*time.Hour
}
