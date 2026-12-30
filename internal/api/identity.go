package api

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"golang.org/x/oauth2"

	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/outbound"
	"github.com/kanggu12/dcimsum/internal/sso"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Sign-in with an identity provider: with an OpenID Connect or a SAML provider (saml.go) the browser goes
// there and comes back; with a directory the name and password are typed here and checked there. Either way
// a user is made at the first sign-in, and at each one their role follows their groups.

// outsideGate bounds the questions to identity providers that are on their way because someone
// wants to sign in, who may be anyone: a provider that does not answer must not hold the server.
var outsideGate = auth.NewGate(16, 64, 8)

// knownLife is the longest a session lives from the sign-in with a provider, whatever the
// settings say of the others: someone who left, or has another role, is noticed within a day.
const knownLife = 24 * time.Hour

// ProviderTest is how trying a provider's settings out went.
type ProviderTest struct {
	OK bool `json:"ok"`
	// Detail is what went wrong, as the provider or the network says it.
	Detail string `json:"detail,omitempty"`
	// Found is the person a username finds in a directory.
	Found *FoundPerson `json:"found,omitempty"`
}

// FoundPerson is who a directory knows under a name, and what they could do here.
type FoundPerson struct {
	Username    string   `json:"username"`
	DisplayName string   `json:"display_name"`
	Groups      []string `json:"groups" nullable:"false"`
	Role        string   `json:"role" doc:"viewer, operator or admin; empty for someone who is not let in."`
	Everywhere  bool     `json:"everywhere" doc:"Whether the role holds in every place. Without it, it holds for the places and the teams that their groups are given."`
}

// foundPerson is what somebody whom a provider knows could do here.
func (s *Server) foundPerson(ctx context.Context, p *model.IdentityProvider, who *sso.Identity) (*FoundPerson, error) {
	f := &FoundPerson{Username: who.Username, DisplayName: who.Name, Groups: append([]string{}, who.Groups...), Role: sso.Role(&p.IdentityProviderFields, who.Groups)}
	if f.Everywhere = f.Role != ""; f.Everywhere {
		return f, nil
	}
	var err error
	f.Role, err = s.store.PlacesRole(ctx, s.store.Read(), p, who.Groups, sso.SameGroup)
	return f, err
}

func (s *Server) registerIdentity(api huma.API) {
	const tag = "Users"
	huma.Register(api, op("listIdentityProviders", http.MethodGet, "/identity-providers", admin, "List the identity providers (never their secrets)", tag),
		func(ctx context.Context, _ *struct{}) (*List[model.IdentityProvider], error) {
			v, err := s.store.ListIdentityProviders(ctx, s.store.Read())
			for i := range v {
				withAbout(&v[i])
			}
			return listOf(s, ctx, v, err)
		})
	(&resource[model.IdentityProviderInput, model.IdentityProvider]{
		entity: "identity_provider", noun: "IdentityProvider", path: "/identity-providers", tag: tag,
		get:     s.provider,
		name:    func(v *model.IdentityProvider) string { return v.Name },
		version: func(v *model.IdentityProvider) int64 { return v.Version },
		read:    admin,
	}).register(s, api)

	cp := op("createIdentityProvider", http.MethodPost, "/identity-providers", admin, "Add an identity provider", tag)
	cp.DefaultStatus = http.StatusCreated
	cp.Description += " People then sign in with it, and are users here from their first sign-in on, with the role of their groups." + notWithToken
	huma.Register(api, cp, func(ctx context.Context, in *CreateInput[model.IdentityProviderInput]) (*One[model.IdentityProvider], error) {
		if err := fromSession(ctx); err != nil {
			return nil, err
		}
		if err := s.checkProvider(ctx, &in.Body.IdentityProviderFields); err != nil {
			return nil, err
		}
		var out *model.IdentityProvider
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			if err := s.oneOfIssuer(ctx, tx, 0, &in.Body.IdentityProviderFields); err != nil {
				return nil, err
			}
			id, err := s.store.CreateIdentityProvider(ctx, tx, &in.Body.IdentityProviderFields)
			if err != nil {
				return nil, err
			}
			if err := s.sealProvider(ctx, tx, id, &in.Body, nil); err != nil {
				return nil, err
			}
			if err := s.noteRead(ctx, tx, id, &in.Body.IdentityProviderFields, nil); err != nil {
				return nil, err
			}
			if out, err = s.store.GetIdentityProvider(ctx, store.Seen(tx), id); err != nil {
				return nil, err
			}
			return &edit{Action: "create", Entity: "identity_provider", ID: id, Summary: out.Name, After: out}, nil
		})
		if err != nil {
			return nil, err
		}
		return &One[model.IdentityProvider]{ETag: etag(out.Version), Body: withAbout(out)}, nil
	})

	up := op("updateIdentityProvider", http.MethodPut, "/identity-providers/{id}", admin, "Change an identity provider; its secret changes only when it is sent", tag)
	up.Description += " Its users are signed out, and have the role of their groups when they sign in again. Turned off, nobody signs in with it; the tokens of its users work on." + notWithToken
	huma.Register(api, up, func(ctx context.Context, in *WriteInput[model.IdentityProviderInput]) (*One[model.IdentityProvider], error) {
		if err := fromSession(ctx); err != nil {
			return nil, err
		}
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		if err := s.checkProvider(ctx, &in.Body.IdentityProviderFields); err != nil {
			return nil, err
		}
		var out *model.IdentityProvider
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			before, err := s.store.GetIdentityProvider(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			if err := s.oneOfIssuer(ctx, tx, in.ID, &in.Body.IdentityProviderFields); err != nil {
				return nil, err
			}
			if err := s.store.UpdateIdentityProvider(ctx, tx, in.ID, version, &in.Body.IdentityProviderFields); err != nil {
				return nil, err
			}
			if err := s.sealProvider(ctx, tx, in.ID, &in.Body, before); err != nil {
				return nil, err
			}
			if err := s.noteRead(ctx, tx, in.ID, &in.Body.IdentityProviderFields, before); err != nil {
				return nil, err
			}
			if out, err = s.store.GetIdentityProvider(ctx, store.Seen(tx), in.ID); err != nil {
				return nil, err
			}
			summary := out.Name
			if in.Body.Secret != nil {
				summary += " (secret replaced)"
			}
			return &edit{Action: "update", Entity: "identity_provider", ID: in.ID, Summary: summary, Before: before, After: out}, nil
		})
		if err != nil {
			return nil, err
		}
		return &One[model.IdentityProvider]{ETag: etag(out.Version), Body: withAbout(out)}, nil
	})

	dp := op("deleteIdentityProvider", http.MethodDelete, "/identity-providers/{id}", admin, "Delete an identity provider and the users who sign in with it", tag)
	dp.DefaultStatus = http.StatusNoContent
	dp.Description += notWithToken
	huma.Register(api, dp, func(ctx context.Context, in *DeleteInput) (*Empty, error) {
		if err := fromSession(ctx); err != nil {
			return nil, err
		}
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			before, err := s.store.GetIdentityProvider(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			me, err := s.store.GetUser(ctx, store.Seen(tx), principal(ctx).UserID)
			if err != nil {
				return nil, err
			}
			if me.ProviderID != nil && *me.ProviderID == in.ID {
				return nil, problem(http.StatusConflict, "self", "You sign in with this provider; an admin with a password here can delete it.")
			}
			if err := s.store.KeepSharedViews(ctx, tx, me.ID, "provider_id = ?", in.ID); err != nil {
				return nil, err
			}
			return &edit{Action: "delete", Entity: "identity_provider", ID: in.ID, Summary: before.Name + " (" + itoa(int(before.Users)) + " users)", Before: before},
				s.store.DeleteIdentityProvider(ctx, tx, in.ID, version)
		})
		return nil, err
	})

	type TestInput struct {
		ID   int64 `path:"id" minimum:"1"`
		Body struct {
			Username string `json:"username,omitempty" maxLength:"255" doc:"Someone to look up, for ldap: the answer says what they could do here."`
		}
	}
	tp := op("testIdentityProvider", http.MethodPost, "/identity-providers/{id}/test", admin, "Try whether a provider answers with its stored settings", tag)
	tp.Description += " Nobody is signed in. The answer is 200 whether it works or not; ok says which." + notWithToken
	huma.Register(api, tp, func(ctx context.Context, in *TestInput) (*struct{ Body ProviderTest }, error) {
		if err := fromSession(ctx); err != nil {
			return nil, err
		}
		p, err := s.store.GetIdentityProvider(ctx, s.store.Read(), in.ID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		var out ProviderTest
		if p.Kind == "saml" {
			err = s.testSAML(ctx, p)
		} else if p.Kind == "ldap" {
			d, derr := s.directory(ctx, p)
			var who *sso.Identity
			if err = derr; err == nil {
				who, err = d.Look(ctx, strings.TrimSpace(in.Body.Username))
			}
			if who != nil {
				found, ferr := s.foundPerson(ctx, p, who)
				if ferr != nil {
					return nil, s.fail(ctx, ferr)
				}
				out.Found = found
			}
			if errors.Is(err, sso.ErrWrong) {
				err = errors.New("nobody is found by this name")
			}
		} else {
			var o *sso.OpenID
			// Read anew, not as it was kept.
			if o, err = s.readOpenID(ctx, p); err == nil {
				err = o.Try(ctx)
			}
		}
		out.OK = err == nil
		if err != nil {
			out.Detail = truncate(plainError(err), 1000)
		}
		return &struct{ Body ProviderTest }{Body: out}, nil
	})

	s.registerOpenID(api)
	s.registerSAML(api)
}

// plainError is an error for the admin who set a provider up. A certificate nobody here trusts is
// the usual one, and Go's words for it do not say what to do.
func plainError(err error) string {
	says := err.Error()
	// The LDAP library keeps only the words of it.
	if strings.Contains(says, "failed to verify certificate") {
		says += "; add the certificate of its authority to the provider, or for a directory the server's own"
	}
	return says
}

// checkProvider says what is wrong with a provider's fields as far as can be told without it.
func (s *Server) checkProvider(ctx context.Context, f *model.IdentityProviderFields) error {
	thisHost := s.cfg.AllowThisHost
	invalid := func(field string, err error) error {
		return fieldProblem(field, "invalid", upperFirst(err.Error())+".")
	}
	missing := func(field, what string) error { return fieldProblem(field, "required", what+" is missing.") }
	if err := sso.CheckCA(strings.TrimSpace(f.CA)); err != nil {
		return invalid("ca", err)
	}
	if f.Kind == "saml" {
		return s.checkSAML(ctx, f)
	}
	if f.Kind == "oidc" {
		f.Issuer, f.ClientID = strings.TrimSpace(f.Issuer), strings.TrimSpace(f.ClientID)
		if f.Issuer == "" {
			return missing("issuer", "The issuer's address")
		}
		if f.ClientID == "" {
			return missing("client_id", "The client ID")
		}
		if _, err := outbound.CheckURL(f.Issuer, thisHost); err != nil {
			return invalid("issuer", err)
		}
		return nil
	}
	if len(f.Servers) == 0 {
		return missing("servers", "The server")
	}
	for _, v := range f.Servers {
		host, _, err := sso.Server(v, f.Security)
		if err == nil {
			err = outbound.CheckHost(host, thisHost)
		}
		if err != nil {
			return invalid("servers", err)
		}
	}
	if strings.TrimSpace(f.BaseDN) == "" {
		return missing("base_dn", "Where the people are")
	}
	// The first of the two before the second, which the page fills in from it while it is folded away.
	for _, v := range [][2]string{{"base_dn", f.BaseDN}, {"group_base_dn", f.GroupBaseDN}} {
		if err := sso.CheckDN(strings.TrimSpace(v[1])); err != nil {
			return invalid(v[0], err)
		}
	}
	if err := sso.CheckFilter(strings.TrimSpace(f.UserFilter), "{username}"); err != nil {
		return invalid("user_filter", err)
	}
	if err := sso.CheckFilter(strings.TrimSpace(f.GroupFilter), ""); err != nil {
		return invalid("group_filter", err)
	}
	return nil
}

// sealProvider stores the secret sent for a provider, which was stored with the rest of in
// already. before is the provider as it was, nil for a new one.
func (s *Server) sealProvider(ctx context.Context, tx *sql.Tx, id int64, in *model.IdentityProviderInput, before *model.IdentityProvider) error {
	// A SAML provider is given none: dcimsum shows it a key of its own.
	if in.Kind == "saml" {
		return s.store.SetIdentitySecret(ctx, tx, id, nil)
	}
	secret := ""
	// The stored secret goes only where it was meant for: an admin who was never told it could
	// otherwise have it sent to a server of their own.
	if before != nil && before.HasSecret && before.Issuer == in.Issuer && before.ClientID == in.ClientID && before.BindDN == in.BindDN &&
		strings.Join(before.Servers, " ") == strings.Join(in.Servers, " ") && before.Security == in.Security {
		if in.Secret == nil {
			return nil
		}
	}
	if in.Secret != nil {
		secret = *in.Secret
	}
	if in.Kind == "ldap" && (in.BindDN == "") != (secret == "") {
		if secret == "" {
			return fieldProblem("secret", "required", "The password is missing. One for another server or account has to be typed in.")
		}
		return fieldProblem("bind_dn", "required", "The account the password is for is missing.")
	}
	if before != nil && before.HasSecret && in.Secret == nil && in.Kind == "oidc" {
		return fieldProblem("secret", "required", "The client secret has to be typed in again for another provider or client.")
	}
	if secret == "" {
		return s.store.SetIdentitySecret(ctx, tx, id, nil)
	}
	secret, err := s.keepRef(ctx, tx, "secret", secret)
	if err != nil {
		return err
	}
	sealed, err := s.vault.SealProvider(id, secret)
	if err != nil {
		return err
	}
	return s.store.SetIdentitySecret(ctx, tx, id, sealed)
}

// secretOf opens a provider's secret.
func (s *Server) secretOf(ctx context.Context, p *model.IdentityProvider) (string, error) {
	sealed, err := s.store.IdentitySecret(ctx, s.store.Read(), p.ID)
	if err != nil {
		return "", err
	}
	secret, err := s.vault.OpenProvider(p.ID, sealed)
	if err != nil {
		return "", err
	}
	return s.real(ctx, secret)
}

func (s *Server) directory(ctx context.Context, p *model.IdentityProvider) (*sso.Directory, error) {
	secret, err := s.secretOf(ctx, p)
	return &sso.Directory{Fields: &p.IdentityProviderFields, Password: secret, ThisHost: s.cfg.AllowThisHost}, err
}

func (s *Server) readOpenID(ctx context.Context, p *model.IdentityProvider) (*sso.OpenID, error) {
	secret, err := s.secretOf(ctx, p)
	if err != nil {
		return nil, err
	}
	return sso.NewOpenID(ctx, &p.IdentityProviderFields, secret, s.cfg.AllowThisHost)
}

// askDirectories checks a name and password with the directories, one after the other. The first
// that knows both says who it is. provider is nil when none does, and err is why one could not be
// asked when none of the others knew them.
func (s *Server) askDirectories(ctx context.Context, all []model.IdentityProvider, name, password string) (provider *model.IdentityProvider, who *sso.Identity, err error) {
	for i := range all {
		p := &all[i]
		d, derr := s.directory(ctx, p)
		if derr == nil {
			var found *sso.Identity
			if found, derr = d.SignIn(ctx, name, password); derr == nil {
				return p, found, nil
			}
		}
		if !errors.Is(derr, sso.ErrWrong) {
			s.log.Error("asking an identity provider", "provider", p.Name, "error", derr)
			err = problem(http.StatusBadGateway, "provider_failed", "The directory did not answer, so the password could not be checked.")
		}
	}
	return nil, nil, err
}

// signInElsewhere signs in someone who is in a directory. out is nil when none knows the name and
// password, and asked is false when there is none to ask.
func (s *Server) signInElsewhere(ctx context.Context, name, password, code string) (out *SessionOutput, asked bool, err error) {
	all, err := s.store.ListIdentityProviders(ctx, s.store.Read())
	if err != nil {
		return nil, false, s.fail(ctx, err)
	}
	all = slices.DeleteFunc(all, func(p model.IdentityProvider) bool { return p.Kind != "ldap" || !p.Enabled })
	if len(all) == 0 {
		return nil, false, nil
	}
	if err := outsideGate.Enter(from(ctx)); err != nil {
		return nil, true, busy()
	}
	p, who, err := s.askDirectories(ctx, all, name, password)
	outsideGate.Leave(from(ctx))
	if err != nil || p == nil {
		return nil, true, err
	}
	// The password was typed here, so the second step is asked for here too.
	cookie, me, err := s.welcome(ctx, p, who, &code)
	if err != nil {
		return nil, true, err
	}
	return &SessionOutput{SetCookie: cookie, Body: *me}, true, nil
}

// noRole, disabledHere and nameTaken are why someone whom a provider knows is not signed in. The
// sign-in page has words for each.
func noRole() *Problem {
	return problem(http.StatusForbidden, "no_role", "Your account is in none of the groups that may use this installation.")
}

func disabledHere() *Problem {
	return problem(http.StatusForbidden, "disabled", "This account is disabled here.")
}

func nameTaken() *Problem {
	return problem(http.StatusConflict, "name_taken", "Another user here has this name already. An admin can delete it.")
}

// welcome signs in whom a provider knows: their user is made or brought up to date, and their
// session begun, in one write. One who is not let in is written down too, where it changes
// something: their old sessions and tokens end. code is what was typed beside the password, and nil for
// a provider that people type their password at, which has a second step of its own.
func (s *Server) welcome(ctx context.Context, asked *model.IdentityProvider, who *sso.Identity, code *string) (http.Cookie, *Me, error) {
	var cookie http.Cookie
	var me *Me
	var refused *Problem
	err := s.store.Write(ctx, func(tx *sql.Tx) error {
		// What the provider said was asked for with the settings there were then.
		p, err := s.store.GetIdentityProvider(ctx, store.Seen(tx), asked.ID)
		if err != nil {
			return err
		}
		if !p.Enabled || p.Version != asked.Version {
			return problem(http.StatusConflict, "provider_failed", "The provider was changed just now; sign in again.")
		}
		role := sso.Role(&p.IdentityProviderFields, who.Groups)
		narrow := false
		if role == "" {
			// In no group that sees everything: one that is given places, or a team, lets them in to those.
			if role, err = s.store.PlacesRole(ctx, tx, p, who.Groups, sso.SameGroup); err != nil {
				return err
			}
			narrow = role != ""
		}
		u, err := s.store.UserBySubject(ctx, tx, p.ID, who.Subject)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		known := err == nil
		switch {
		case known && u.Disabled:
			return disabledHere()
		case role == "" && known:
			refused = noRole()
			return s.store.ShutOut(ctx, tx, u.ID)
		case role == "":
			return noRole()
		}
		by := func(u *model.User) context.Context {
			return context.WithValue(ctx, principalKey, &auth.Principal{UserID: u.ID, Username: u.Username, Role: u.Role, Via: "session"})
		}
		// Before anything is written of them: a wrong code changes nothing.
		var used usedCode
		if known && code != nil {
			if used, err = s.takeSecond(ctx, tx, u, *code); err != nil {
				return err
			}
		}
		if !known {
			if _, err := s.store.UserByName(ctx, tx, who.Username); err == nil {
				return nameTaken()
			}
			id, err := s.store.CreateUser(ctx, tx, &store.NewUser{Username: who.Username, DisplayName: who.Name, Role: role, Narrow: narrow, ProviderID: &p.ID, Subject: who.Subject})
			if err != nil {
				return err
			}
			if u, err = s.store.GetUser(ctx, store.Seen(tx), id); err != nil {
				return err
			}
			if err := s.audit(by(u), tx, &edit{Action: "create", Entity: "user", ID: id, Summary: u.Username + " (" + p.Name + ")", After: u}); err != nil {
				return err
			}
		} else {
			now := store.KnownUser{Username: who.Username, DisplayName: who.Name, Role: role, Narrow: narrow}
			if now.DisplayName == "" {
				now.DisplayName = u.DisplayName
			}
			// Renamed there to a name someone else has here, they keep the one they have.
			if other, err := s.store.UserByName(ctx, tx, now.Username); err == nil && other.ID != u.ID {
				now.Username = u.Username
			}
			if now != (store.KnownUser{Username: u.Username, DisplayName: u.DisplayName, Role: u.Role, Narrow: !u.Everywhere}) {
				before := *u
				if err := s.store.NoteKnownUser(ctx, tx, u, &now); err != nil {
					return err
				}
				if u, err = s.store.GetUser(ctx, store.Seen(tx), u.ID); err != nil {
					return err
				}
				if err := s.audit(by(u), tx, &edit{Action: "update", Entity: "user", ID: u.ID, Summary: u.Username + " (" + p.Name + ")", Before: &before, After: u}); err != nil {
					return err
				}
			}
		}
		if err := s.store.NoteGroups(ctx, tx, u, who.Groups, sso.SameGroup); err != nil {
			return err
		}
		c, csrf, err := s.startSession(ctx, tx, u)
		if err != nil {
			return err
		}
		in, err := s.signedIn(ctx, tx, u, csrf)
		if err != nil {
			return err
		}
		if me, err = s.me(ctx, tx, u, in); err != nil {
			return err
		}
		cookie = c
		return s.audit(by(u), tx, &edit{Action: "login", Entity: "user", ID: u.ID, Summary: u.Username + " (" + p.Name + ")", After: used.after()})
	})
	if err != nil {
		return cookie, nil, s.fail(ctx, err)
	}
	if refused != nil {
		return cookie, nil, refused
	}
	s.events.Changed("user", me.User.ID)
	s.audited()
	return cookie, me, nil
}

// SignInWay is a provider on the sign-in page.
type SignInWay struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind" enum:"oidc,saml" doc:"The sign-in begins at /auth/KIND/ID/start."`
}

// signInWays are the OpenID Connect and SAML providers people can sign in with. Directories are not told:
// their people use the same two fields as the others.
func (s *Server) signInWays(ctx context.Context) ([]SignInWay, error) {
	all, err := s.store.ListIdentityProviders(ctx, s.store.Read())
	out := []SignInWay{}
	for _, p := range all {
		if p.Kind != "ldap" && p.Enabled {
			out = append(out, SignInWay{ID: p.ID, Name: p.Name, Kind: p.Kind})
		}
	}
	return out, err
}

const (
	// tryCookie keeps a sign-in that is on its way to a provider in the browser that began it.
	tryCookie = "dcimsum_try"
	tryPath   = "/api/v1/auth/oidc"
	// tryTime is how long someone may take to sign in at the provider.
	tryTime = 10 * time.Minute
)

// onTheWay is what tryCookie holds.
type onTheWay struct {
	sso.Try
	Provider int64  `json:"p"`
	Next     string `json:"t"`
}

// Away sends the browser elsewhere.
type Away struct {
	Status    int
	Location  string        `header:"Location"`
	SetCookie []http.Cookie `header:"Set-Cookie"`
}

func (s *Server) registerOpenID(api huma.API) {
	type StartInput struct {
		ID   int64  `path:"id" minimum:"1"`
		Next string `query:"next" maxLength:"2000" doc:"The page to come back to."`
	}
	st := op("startOpenID", http.MethodGet, "/auth/oidc/{id}/start", public, "Go to an OpenID Connect provider to sign in", "Sign-in")
	st.DefaultStatus = http.StatusSeeOther
	st.Description = "For a browser: the answer leads to the provider, and that one back here. Scripts use a token."
	huma.Register(api, st, func(ctx context.Context, in *StartInput) (*Away, error) {
		o, p, err := s.openID(ctx, in.ID)
		if err != nil {
			return s.notSignedIn(ctx, err), nil
		}
		t := onTheWay{Try: sso.Try{State: auth.Random(24), Nonce: auth.Random(24), Verifier: oauth2.GenerateVerifier(), Redirect: s.origin(ctx) + tryPath + "/callback"},
			Provider: p.ID, Next: s.ownPage(in.Next)}
		b, err := json.Marshal(t)
		if err != nil {
			return nil, err
		}
		return &Away{Status: http.StatusSeeOther, Location: o.Address(&t.Try), SetCookie: []http.Cookie{s.try(ctx, base64.RawURLEncoding.EncodeToString(b), int(tryTime.Seconds()))}}, nil
	})

	type BackInput struct {
		Code   string `query:"code" maxLength:"8192"`
		State  string `query:"state" maxLength:"1024"`
		Issuer string `query:"iss" maxLength:"1024"`
		Error  string `query:"error" maxLength:"1024"`
		Detail string `query:"error_description" maxLength:"4096"`
		Try    string `cookie:"dcimsum_try"`
	}
	cb := op("finishOpenID", http.MethodGet, "/auth/oidc/callback", public, "Come back from an OpenID Connect provider signed in", "Sign-in")
	cb.DefaultStatus = http.StatusSeeOther
	cb.Description = "The address to register at the provider. It answers with a session cookie and leads to the page the sign-in was begun on, or to the sign-in page with the reason."
	huma.Register(api, cb, func(ctx context.Context, in *BackInput) (*Away, error) {
		var t onTheWay
		b, err := base64.RawURLEncoding.DecodeString(in.Try)
		if err != nil || json.Unmarshal(b, &t) != nil || t.State == "" || t.State != in.State {
			return s.notSignedIn(ctx, problem(http.StatusBadRequest, "sign_in_expired", "This sign-in was begun too long ago or in another browser.")), nil
		}
		if in.Error != "" || in.Code == "" {
			s.log.Info("an identity provider refused a sign-in", "error", truncate(in.Error, 200), "detail", truncate(in.Detail, 500), "ip", request(ctx).IP)
			return s.notSignedIn(ctx, problem(http.StatusForbidden, "provider_refused", "The provider did not sign you in.")), nil
		}
		o, p, err := s.openID(ctx, t.Provider)
		if err != nil {
			return s.notSignedIn(ctx, err), nil
		}
		if err := outsideGate.Enter(from(ctx)); err != nil {
			return s.notSignedIn(ctx, busy()), nil
		}
		who, err := o.Finish(ctx, &t.Try, in.Code, in.Issuer)
		outsideGate.Leave(from(ctx))
		if err != nil {
			s.log.Error("a sign-in with an identity provider failed", "provider", p.Name, "ip", request(ctx).IP, "error", err)
			if errors.Is(err, sso.ErrNoName) {
				return s.notSignedIn(ctx, problem(http.StatusForbidden, "no_name", "The provider gives no user name that can be used here.")), nil
			}
			return s.notSignedIn(ctx, providerFailed()), nil
		}
		cookie, _, err := s.welcome(ctx, p, who, nil)
		if err != nil {
			s.refusals.add(who.Username, request(ctx).IP, codeIn(err))
			return s.notSignedIn(ctx, err), nil
		}
		return &Away{Status: http.StatusSeeOther, Location: s.ownPage(t.Next), SetCookie: []http.Cookie{cookie, s.try(ctx, "", -1)}}, nil
	})
}

// providerFailed is a provider that does not answer as it should; the log says how.
func providerFailed() *Problem {
	return problem(http.StatusBadGateway, "provider_failed", "The identity provider did not answer as it should. The server's log says more.")
}

// openID is an OpenID Connect provider people can sign in with now.
func (s *Server) openID(ctx context.Context, id int64) (*sso.OpenID, *model.IdentityProvider, error) {
	p, err := s.store.GetIdentityProvider(ctx, s.store.Read(), id)
	if err != nil || p.Kind != "oidc" || !p.Enabled {
		if err == nil || errors.Is(err, store.ErrNotFound) {
			return nil, nil, problem(http.StatusNotFound, "provider_failed", "Nobody can sign in with this provider now.")
		}
		return nil, nil, err
	}
	o, err := s.providers.Get(ctx, p.ID, p.Version, func(ctx context.Context) (*sso.OpenID, error) {
		if err := outsideGate.Enter(from(ctx)); err != nil {
			return nil, err
		}
		defer outsideGate.Leave(from(ctx))
		return s.readOpenID(ctx, p)
	})
	if errors.Is(err, auth.ErrBusy) {
		return nil, nil, busy()
	}
	if err != nil {
		s.log.Error("asking an identity provider", "provider", p.Name, "error", err)
		return nil, nil, providerFailed()
	}
	return o, p, nil
}

// notSignedIn leads to the sign-in page, which has words for the reason's code.
func (s *Server) notSignedIn(ctx context.Context, err error) *Away {
	return &Away{Status: http.StatusSeeOther, Location: s.base + "/?sign_in=" + url.QueryEscape(codeIn(s.fail(ctx, err))), SetCookie: []http.Cookie{s.try(ctx, "", -1)}}
}

// codeIn is the code of a problem.
func codeIn(err error) string {
	var p *Problem
	if errors.As(err, &p) {
		return p.Code
	}
	return "internal"
}

// try makes the cookie of a sign-in on its way. Lax, as the browser comes back from another site.
func (s *Server) try(ctx context.Context, value string, maxAge int) http.Cookie {
	c := s.cookie(ctx, value, maxAge)
	c.Name, c.Path = tryCookie, s.base+tryPath
	return c
}

// origin is the address people open dcimsum at: the public URL, or else what this request was
// sent to. A provider sends people back only to an address that is registered with it.
func (s *Server) origin(ctx context.Context) string {
	if s.cfg.PublicURL != "" {
		return strings.TrimRight(s.cfg.PublicURL, "/")
	}
	ri := request(ctx)
	if ri.TLS {
		return "https://" + ri.Host
	}
	return "http://" + ri.Host
}

// ownPage is a page of this installation to go to after a sign-in; anything else is the front
// page, so that a link to the sign-in cannot lead someone off to another site.
func (s *Server) ownPage(next string) string {
	front := s.base + "/"
	// Under a path, what is beside it is another program's.
	if !strings.HasPrefix(next, front) || strings.HasPrefix(next, "//") || strings.HasPrefix(next, front+"api/") || strings.ContainsAny(next, "\\\r\n\t") {
		return front
	}
	u, err := url.Parse(next)
	// Dots would lead out of the path again.
	if err != nil || u.Host != "" || u.Scheme != "" || strings.Contains(u.Path, "/../") || strings.HasSuffix(u.Path, "/..") {
		return front
	}
	return u.String()
}
