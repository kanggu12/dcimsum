package sso

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/outbound"
)

// OpenID signs people in with an OpenID Connect provider: the browser is sent there and comes back
// with a code, which this server changes for a signed statement of who the person is (the
// authorization code flow with PKCE).
type OpenID struct {
	fields *model.IdentityProviderFields
	secret string
	client *http.Client
	about  *oidc.Provider
	// keys is where the provider's public keys are, and style how it takes the client secret.
	keys  string
	style oauth2.AuthStyle
	// userInfo is whether it tells of people at an address of its own too.
	userInfo bool
}

// limited cuts every answer off at maxAnswer.
type limited struct{ next http.RoundTripper }

func (l limited) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := l.next.RoundTrip(r)
	if err == nil {
		res.Body = struct {
			io.Reader
			io.Closer
		}{io.LimitReader(res.Body, maxAnswer), res.Body}
	}
	return res, err
}

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// NewOpenID reads what the provider says of itself at its issuer's address.
func NewOpenID(ctx context.Context, f *model.IdentityProviderFields, secret string, thisHost bool) (*OpenID, error) {
	conf, err := outbound.Trust(f.CA, "")
	if err != nil {
		return nil, err
	}
	p := &OpenID{fields: f, secret: secret, client: &http.Client{Transport: limited{outbound.Transport(conf, thisHost)}, Timeout: answerTime,
		// An address that leads elsewhere is not the issuer's.
		CheckRedirect: noRedirect}}
	if p.about, err = oidc.NewProvider(oidc.ClientContext(ctx, p.client), f.Issuer); err != nil {
		return nil, err
	}
	var more struct {
		Keys     string   `json:"jwks_uri"`
		UserInfo string   `json:"userinfo_endpoint"`
		Methods  []string `json:"token_endpoint_auth_methods_supported"`
	}
	if err := p.about.Claims(&more); err != nil {
		return nil, err
	}
	e := p.about.Endpoint()
	if e.AuthURL == "" || e.TokenURL == "" || more.Keys == "" {
		return nil, errors.New("the provider does not say where to sign in, where to get a token or where its keys are")
	}
	// A browser follows the first of these, whoever put it there.
	for _, u := range []string{e.AuthURL, e.TokenURL, more.Keys} {
		if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
			return nil, errors.New("the provider gives an address that is none")
		}
	}
	p.keys, p.userInfo = more.Keys, more.UserInfo != ""
	// Tried both ways, a code would be used up by the first.
	p.style = oauth2.AuthStyleInHeader
	if secret == "" || len(more.Methods) > 0 && !slices.Contains(more.Methods, "client_secret_basic") {
		p.style = oauth2.AuthStyleInParams
	}
	return p, nil
}

func (p *OpenID) config(redirect string) *oauth2.Config {
	e := p.about.Endpoint()
	e.AuthStyle = p.style
	scopes := strings.Fields(p.fields.Scopes)
	if len(scopes) == 0 {
		scopes = []string{"profile", "email"}
	}
	if !slices.Contains(scopes, oidc.ScopeOpenID) {
		scopes = append([]string{oidc.ScopeOpenID}, scopes...)
	}
	return &oauth2.Config{ClientID: p.fields.ClientID, ClientSecret: p.secret, Endpoint: e, RedirectURL: redirect, Scopes: scopes}
}

// Try is one sign-in on its way: what the browser keeps while it is at the provider, so that the
// answer is only good for the browser that asked.
type Try struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	// Redirect is where the provider was told to send the browser back to.
	Redirect string `json:"r"`
}

// Address is where the browser goes to sign in.
func (p *OpenID) Address(t *Try) string {
	return p.config(t.Redirect).AuthCodeURL(t.State, oidc.Nonce(t.Nonce), oauth2.S256ChallengeOption(t.Verifier))
}

// Finish changes the code the browser came back with for who the person is. issuer is what came
// back with the code, empty when nothing did: a provider that says it must be the one asked.
func (p *OpenID) Finish(ctx context.Context, t *Try, code, issuer string) (*Identity, error) {
	if issuer != "" && issuer != p.fields.Issuer {
		return nil, errors.New("the answer is from another provider than the one asked")
	}
	ctx, cancel := context.WithTimeout(oidc.ClientContext(ctx, p.client), 2*answerTime)
	defer cancel()
	tok, err := p.config(t.Redirect).Exchange(ctx, code, oauth2.VerifierOption(t.Verifier))
	if err != nil {
		return nil, fmt.Errorf("getting the token: %w", err)
	}
	raw, _ := tok.Extra("id_token").(string)
	if raw == "" {
		return nil, errors.New("the provider sent no ID token")
	}
	id, err := p.about.Verifier(&oidc.Config{ClientID: p.fields.ClientID}).Verify(ctx, raw)
	if err != nil {
		return nil, fmt.Errorf("checking the ID token: %w", err)
	}
	if id.Nonce != t.Nonce {
		return nil, errors.New("the ID token is for another sign-in")
	}
	claims := map[string]any{}
	if err := id.Claims(&claims); err != nil {
		return nil, err
	}
	who := p.person(claims)
	who.Subject = id.Subject
	// Some providers keep the token small and tell the rest when they are asked.
	if (who.Username == "" || len(who.Groups) == 0) && p.userInfo {
		if info, err := p.about.UserInfo(ctx, oauth2.StaticTokenSource(tok)); err == nil && info.Subject == id.Subject {
			more := map[string]any{}
			if info.Claims(&more) == nil {
				rest := p.person(more)
				if who.Username == "" {
					who.Username = rest.Username
				}
				if who.Name == "" {
					who.Name = rest.Name
				}
				if len(who.Groups) == 0 {
					who.Groups = rest.Groups
				}
			}
		}
	}
	if who.Subject == "" || len(who.Subject) > 255 || !usable(who.Username) {
		return nil, ErrNoName
	}
	return who, nil
}

// person reads the claims about a person that count here.
func (p *OpenID) person(claims map[string]any) *Identity {
	text := func(name string) string { s, _ := claim(claims, name).(string); return s }
	who := &Identity{Name: short(text("name"))}
	if p.fields.UsernameClaim != "" {
		who.Username = text(p.fields.UsernameClaim)
	} else if who.Username = text("preferred_username"); who.Username == "" {
		// Google has no user names but addresses.
		who.Username = text("email")
	}
	name := p.fields.GroupsClaim
	if name == "" {
		name = "groups"
	}
	switch v := claim(claims, name).(type) {
	case string:
		who.Groups = []string{v}
	case []any:
		for _, g := range v[:min(len(v), maxGroups)] {
			if s, ok := g.(string); ok {
				who.Groups = append(who.Groups, s)
			}
		}
	}
	return who
}

// claim is a claim by its name, or by the way to it with dots between (realm_access.roles). A name
// can have dots of its own, as https://example.com/groups has.
func claim(claims map[string]any, name string) any {
	if v, ok := claims[name]; ok {
		return v
	}
	first, rest, ok := strings.Cut(name, ".")
	if inner, is := claims[first].(map[string]any); ok && is {
		return claim(inner, rest)
	}
	return nil
}

// Try reads the provider's keys too, for an admin who tries the settings out.
func (p *OpenID) Try(ctx context.Context) error {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, p.keys, nil)
	if err != nil {
		return err
	}
	res, err := p.client.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var set struct {
		Keys []json.RawMessage `json:"keys"`
	}
	if err := json.NewDecoder(res.Body).Decode(&set); err != nil || res.StatusCode != http.StatusOK || len(set.Keys) == 0 {
		return fmt.Errorf("the provider's keys could not be read (%s)", res.Status)
	}
	return nil
}

// Known keeps what the providers say of themselves for an hour, so that a sign-in does not begin
// by asking again.
type Known struct {
	mu   sync.Mutex
	list map[int64]known
}

type known struct {
	version int64
	until   time.Time
	p       *OpenID
}

// Get is the provider as it was read not long ago with these settings, or as read now.
func (k *Known) Get(ctx context.Context, id, version int64, read func(context.Context) (*OpenID, error)) (*OpenID, error) {
	k.mu.Lock()
	have, ok := k.list[id]
	k.mu.Unlock()
	if ok && have.version == version && time.Now().Before(have.until) {
		return have.p, nil
	}
	p, err := read(ctx)
	if err != nil {
		return nil, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.list == nil {
		k.list = map[int64]known{}
	}
	k.list[id] = known{version, time.Now().Add(time.Hour), p}
	return p, nil
}
