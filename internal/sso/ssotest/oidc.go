package ssotest

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
)

// Provider is an OpenID Connect provider where everybody is signed in already, as Person.
type Provider struct {
	*httptest.Server
	// ClientID and ClientSecret are those it knows.
	ClientID, ClientSecret string
	mu                     sync.Mutex
	claims, info           map[string]any
	// forge changes an ID token's claims last, and signer signs it, for tokens that must not be taken.
	forge  func(map[string]any)
	signer *rsa.PrivateKey
	key    *rsa.PrivateKey
	codes  map[string]url.Values
}

// NewProvider starts a provider on this host, ended with the test.
func NewProvider(t testing.TB) *Provider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p := &Provider{ClientID: "dcimsum", ClientSecret: "client-secret", key: key, signer: key, codes: map[string]url.Values{}}
	mux := http.NewServeMux()
	say := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		say(w, 200, map[string]any{"issuer": p.URL, "authorization_endpoint": p.URL + "/auth", "token_endpoint": p.URL + "/token",
			"jwks_uri": p.URL + "/keys", "userinfo_endpoint": p.URL + "/userinfo", "id_token_signing_alg_values_supported": []string{"RS256"}})
	})
	mux.HandleFunc("GET /keys", func(w http.ResponseWriter, r *http.Request) {
		say(w, 200, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("GET /auth", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		b := make([]byte, 8)
		rand.Read(b)
		code := base64.RawURLEncoding.EncodeToString(b)
		p.mu.Lock()
		p.codes[code] = q
		p.mu.Unlock()
		http.Redirect(w, r, q.Get("redirect_uri")+"?"+url.Values{"code": {code}, "state": {q.Get("state")}, "iss": {p.URL}}.Encode(), http.StatusFound)
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		r.ParseForm()
		asked, ok := p.codes[r.Form.Get("code")]
		delete(p.codes, r.Form.Get("code"))
		id, secret, _ := r.BasicAuth()
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if !ok || id != p.ClientID || secret != p.ClientSecret || asked.Get("redirect_uri") != r.Form.Get("redirect_uri") ||
			asked.Get("code_challenge_method") != "S256" || asked.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(sum[:]) {
			say(w, 400, map[string]any{"error": "invalid_grant"})
			return
		}
		c := map[string]any{"iss": p.URL, "aud": p.ClientID, "exp": time.Now().Add(time.Minute).Unix(), "iat": time.Now().Unix(), "nonce": asked.Get("nonce")}
		for k, v := range p.claims {
			c[k] = v
		}
		if p.forge != nil {
			p.forge(c)
		}
		s, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: p.signer, KeyID: "k"}}, nil)
		if err != nil {
			panic(err)
		}
		text, _ := json.Marshal(c)
		sig, err := s.Sign(text)
		if err != nil {
			panic(err)
		}
		raw, _ := sig.CompactSerialize()
		say(w, 200, map[string]any{"access_token": "access", "token_type": "Bearer", "expires_in": 60, "id_token": raw})
	})
	mux.HandleFunc("GET /userinfo", func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.info == nil || r.Header.Get("Authorization") != "Bearer access" {
			say(w, 401, map[string]any{})
			return
		}
		say(w, 200, p.info)
	})
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Close)
	return p
}

// Person sets who signs in from now on: the claims of the ID token, and what the provider tells
// when it is asked, nil for nothing.
func (p *Provider) Person(claims, info map[string]any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.claims, p.info = claims, info
}

// Forge has the ID tokens from now on changed by f, nil for none, and signed with a key that is
// not the provider's when foreign is set.
func (p *Provider) Forge(f func(map[string]any), foreign bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.forge, p.signer = f, p.key
	if foreign {
		p.signer, _ = rsa.GenerateKey(rand.Reader, 2048)
	}
}
