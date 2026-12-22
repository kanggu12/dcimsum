// Package secretstore reads the secrets of credentials from where a company keeps them: a HashiCorp
// Vault, or an OpenBao, which speaks the same. A credential then names a place in it instead of having a
// secret here. What is read is kept in memory only, and is never written down.
package secretstore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/outbound"
	"github.com/kanggu12/dcimsum/internal/vault"
)

const (
	// requestTime is how long one request may take.
	requestTime = 5 * time.Second
	// maxAnswer is how large an answer may be: a secret of a Vault is at most 1 MiB.
	maxAnswer = 2 << 20
)

// Source is a store with what signs in to it.
type Source struct {
	Fields *model.SecretStoreFields
	// Secret is the token, or the secret id of an AppRole.
	Secret string
	// ThisHost lets the store be on this server's own machine.
	ThisHost bool
}

// Place is where a credential's secret is in a store.
type Place struct {
	// Path has the mount in front, as the vault command writes it: secret/dc/bmc.
	Path string
	// Field is the password or the private key, and PassphraseField what opens that key, or the second
	// password of SNMP version 3; empty for none.
	Field, PassphraseField string
}

// Value is what a store has at a place.
type Value struct {
	Secret vault.Secret
	// Version counts the changes, and ChangedAt is when the last of them was; zero in a mount that keeps
	// no versions.
	Version   int64
	ChangedAt time.Time
}

// session is a client that is signed in to one store.
type session struct {
	src  *Source
	base *url.URL
	http *http.Client
	// token is what goes with each request, and until is when it is over; zero never.
	token string
	until time.Time
	// unknown is a token that was refused a look at itself.
	unknown bool
	// own is a token that was made for this session.
	own bool
	mu  sync.Mutex
	// mounts are the ones asked about, by the first part of a path, and whether each keeps versions.
	mounts map[string]mount
}

type mount struct {
	path      string
	versioned bool
}

// CheckURL is an address of a store as it is kept, or why it is none.
func CheckURL(address string, thisHost bool) (string, error) {
	u, err := outbound.CheckURL(strings.TrimSpace(address), thisHost)
	if err != nil {
		if closed, ok := outbound.Refused(err); ok && u != nil && outbound.CheckHost(u.Hostname(), true) == nil {
			return "", errors.New(closed.Error() + " unless it is started with --allow-this-host")
		}
		return "", err
	}
	if u.User != nil {
		return "", errors.New("the token has a field of its own, and does not go in the address")
	}
	u.RawQuery, u.Fragment, u.RawFragment, u.ForceQuery = "", "", "", false
	// The address of the pages, copied from a browser.
	u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), "/v1")
	if i := strings.Index(u.Path+"/", "/ui/"); i >= 0 {
		u.Path = u.Path[:i]
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// open signs in to a store.
func open(ctx context.Context, src *Source) (*session, error) {
	address, err := CheckURL(src.Fields.URL, src.ThisHost)
	if err != nil {
		return nil, collect.Errorf(collect.NotConfigured, "%v", err)
	}
	u, err := url.Parse(address)
	if err != nil {
		return nil, collect.Errorf(collect.NotConfigured, "%v", err)
	}
	ca := outbound.PEM(src.Fields.CA)
	conf, err := outbound.Trust(ca, u.Hostname())
	if err != nil {
		return nil, collect.Errorf(collect.NotConfigured, "%v", err)
	}
	if ca != "" {
		conf = outbound.Pinned(conf, ca, u.Hostname())
	}
	tr := outbound.Transport(conf, src.ThisHost)
	tr.DisableKeepAlives, tr.IdleConnTimeout = false, 30*time.Second
	s := &session{src: src, base: u, mounts: map[string]mount{}, http: &http.Client{Transport: tr, Timeout: requestTime,
		// The token goes to the address that was given and nowhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if src.Secret == "" {
		return nil, collect.Errorf(collect.NotConfigured, "the store has no token or secret id")
	}
	if src.Fields.Auth != "approle" {
		s.token = src.Secret
		return s, s.renew(ctx)
	}
	var in struct {
		Auth struct {
			Token string `json:"client_token"`
			Lasts int64  `json:"lease_duration"`
		} `json:"auth"`
	}
	path := strings.Trim(src.Fields.AuthMount, "/")
	if path == "" {
		path = "approle"
	}
	if err := s.ask(ctx, http.MethodPost, "auth/"+path+"/login", map[string]string{"role_id": src.Fields.RoleID, "secret_id": src.Secret}, "signing in with the role", &in); err != nil {
		// A role or a secret id that is wrong is answered with 400, or with 403.
		var e *collect.Error
		if errors.As(err, &e) && (e.Class == collect.Protocol || e.Class == collect.Permission || e.Class == collect.NotConfigured) {
			_, said, _ := strings.Cut(e.Detail, ": ")
			if said != "" {
				said = ": " + said
			}
			return nil, collect.Errorf(collect.AuthFailed, "the store does not take the role id or the secret id%s", said)
		}
		return nil, err
	}
	if s.token = in.Auth.Token; s.token == "" {
		return nil, collect.Errorf(collect.Protocol, "the sign-in gave no token")
	}
	s.own = true
	s.lasts(in.Auth.Lasts)
	return s, nil
}

// lasts notes for how long the token is good, with a tenth of that to spare.
func (s *session) lasts(seconds int64) {
	s.until = time.Time{}
	if seconds > 0 {
		s.until = time.Now().Add(time.Duration(seconds) * time.Second * 9 / 10)
	}
}

// renew looks how long a given token still lasts, and has it last longer where that is allowed: one that
// is made for a program (a periodic one) goes on for as long as somebody does.
func (s *session) renew(ctx context.Context) error {
	var me struct {
		Data struct {
			Lasts     int64 `json:"ttl"`
			Renewable bool  `json:"renewable"`
		} `json:"data"`
	}
	if err := s.ask(ctx, http.MethodGet, "auth/token/lookup-self", nil, "the token", &me); err != nil {
		// A policy may leave out looking at oneself, and OpenBao says the same of a token that it does not
		// know: which it is shows with the first secret.
		var e *collect.Error
		if errors.As(err, &e) && e.Class == collect.Permission {
			s.unknown = true
			return nil
		}
		return err
	}
	if me.Data.Renewable {
		var now struct {
			Auth struct {
				Lasts int64 `json:"lease_duration"`
			} `json:"auth"`
		}
		if err := s.ask(ctx, http.MethodPost, "auth/token/renew-self", map[string]string{}, "the token", &now); err == nil && now.Auth.Lasts > 0 {
			me.Data.Lasts = now.Auth.Lasts
		}
	}
	// Looked at again at half its time.
	if me.Data.Lasts > 0 {
		s.until = time.Now().Add(time.Duration(me.Data.Lasts) * time.Second / 2)
	}
	return nil
}

// over is whether the session has to be opened anew.
func (s *session) over() bool { return !s.until.IsZero() && time.Now().After(s.until) }

// close leaves the store. A token that was made for this session goes with it: a new one every minute would
// pile up there for as long as the role has them last.
func (s *session) close() {
	if s.own {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.ask(ctx, http.MethodPost, "auth/token/revoke-self", map[string]string{}, "the token", new(struct{}))
	}
	s.http.CloseIdleConnections()
}

// alive asks the store for the token itself, which tells whether both are good.
func (s *session) alive(ctx context.Context) error {
	err := s.ask(ctx, http.MethodGet, "auth/token/lookup-self", nil, "the token", new(struct{}))
	if collect.ClassOf(err) == collect.Permission {
		return nil
	}
	return err
}

// read is what is at a place.
func (s *session) read(ctx context.Context, p Place) (*Value, error) {
	path := strings.Trim(strings.TrimSpace(p.Path), "/")
	v, known, err := s.readAt(ctx, path, p)
	if err != nil && known && collect.ClassOf(err) == collect.NotConfigured {
		// The mount may keep versions now, which it did not when it was looked at.
		s.mu.Lock()
		delete(s.mounts, path)
		s.mu.Unlock()
		v, _, err = s.readAt(ctx, path, p)
	}
	return v, err
}

// readAt reads a place, and says whether its mount was known before.
func (s *session) readAt(ctx context.Context, path string, p Place) (_ *Value, known bool, err error) {
	s.mu.Lock()
	_, known = s.mounts[path]
	s.mu.Unlock()
	m, err := s.mountOf(ctx, path)
	if err != nil {
		return nil, known, err
	}
	rest := strings.TrimPrefix(strings.TrimPrefix(path, m.path), "/")
	at := path
	if m.versioned {
		// As the web pages and the API write it, data/ is in the path already.
		at = m.path + "/data/" + strings.TrimPrefix(rest, "data/")
	}
	var got struct {
		Data json.RawMessage `json:"data"`
	}
	if err := s.ask(ctx, http.MethodGet, at, nil, path, &got); err != nil {
		return nil, known, err
	}
	out := &Value{}
	fields := got.Data
	if m.versioned {
		var v struct {
			Data     json.RawMessage `json:"data"`
			Metadata struct {
				Version int64     `json:"version"`
				Created time.Time `json:"created_time"`
			} `json:"metadata"`
		}
		if err := json.Unmarshal(got.Data, &v); err != nil {
			return nil, known, collect.Errorf(collect.Protocol, "%s is not in a form this dcimsum knows", path)
		}
		fields, out.Version, out.ChangedAt = v.Data, v.Metadata.Version, v.Metadata.Created
	}
	var all map[string]any
	// A password of digits alone may have been stored as a number.
	d := json.NewDecoder(bytes.NewReader(fields))
	d.UseNumber()
	if err := d.Decode(&all); err != nil || all == nil {
		return nil, known, collect.Errorf(collect.NotConfigured, "%s has nothing in it, or its last version was deleted", path)
	}
	if out.Secret.Secret, err = field(all, path, p.Field); err != nil {
		return nil, known, err
	}
	if p.PassphraseField != "" {
		if out.Secret.Passphrase, err = field(all, path, p.PassphraseField); err != nil {
			return nil, known, err
		}
	}
	return out, known, nil
}

// field is one field of a secret as text. What there is instead is named: names are no secrets, and a
// wrong one is what goes wrong most often.
func field(all map[string]any, path, name string) (string, error) {
	switch v := all[name].(type) {
	case string:
		if v == "" {
			return "", collect.Errorf(collect.NotConfigured, "the field %s of %s is empty", name, path)
		}
		return v, nil
	case json.Number:
		return v.String(), nil
	case nil:
		var names []string
		for k := range all {
			names = append(names, k)
		}
		slices.Sort(names)
		if len(names) > 10 {
			names = append(names[:10], "and more")
		}
		return "", collect.Errorf(collect.NotConfigured, "%s has no field %s; it has %s", path, name, strings.Join(names, ", "))
	}
	return "", collect.Errorf(collect.NotConfigured, "the field %s of %s is no text", name, path)
}

// mountOf is the mount a path is in, and whether that keeps versions, as the vault command finds it out.
func (s *session) mountOf(ctx context.Context, path string) (mount, error) {
	first, _, ok := strings.Cut(path, "/")
	if !ok || first == "" {
		return mount{}, collect.Errorf(collect.NotConfigured, "%q is no path of a secret: it has the mount and the name, as secret/dc/bmc", path)
	}
	s.mu.Lock()
	m, ok := s.mounts[path]
	s.mu.Unlock()
	if ok {
		return m, nil
	}
	var said struct {
		Data struct {
			Path    string            `json:"path"`
			Type    string            `json:"type"`
			Options map[string]string `json:"options"`
		} `json:"data"`
	}
	m = mount{path: first, versioned: true}
	err := s.ask(ctx, http.MethodGet, "sys/internal/ui/mounts/"+path, nil, "the mount of "+path, &said)
	var e *collect.Error
	switch {
	case err == nil:
		if m.path = strings.Trim(said.Data.Path, "/"); m.path == "" {
			m.path = first
		}
		if said.Data.Type != "kv" && said.Data.Type != "generic" {
			return m, collect.Errorf(collect.NotConfigured, "%s is of the type %s, and dcimsum reads secrets of the type kv", m.path, said.Data.Type)
		}
		m.versioned = said.Data.Options["version"] == "2"
	case errors.As(err, &e) && e.Class == collect.Permission:
		// No right on anything in it: the secret itself says so in better words.
	default:
		return m, err
	}
	s.mu.Lock()
	s.mounts[path] = m
	s.mu.Unlock()
	return m, nil
}

// ask sends a request to the store and reads its answer into v. what names it for the message.
func (s *session) ask(ctx context.Context, method, path string, body any, what string, v any) error {
	u := s.base.JoinPath("v1", path)
	var in io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		in = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), in)
	if err != nil {
		return collect.Errorf(collect.NotConfigured, "%v", err)
	}
	req.Header.Set("User-Agent", "dcimsum")
	req.Header.Set("X-Vault-Request", "true")
	if s.token != "" {
		req.Header.Set("X-Vault-Token", s.token)
	}
	if ns := strings.Trim(s.src.Fields.Namespace, "/"); ns != "" {
		req.Header.Set("X-Vault-Namespace", ns)
	}
	res, err := s.http.Do(req)
	if err != nil {
		class, why := collect.OfWeb(err)
		return collect.Errorf(class, "%s", why)
	}
	defer res.Body.Close()
	got, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer+1))
	if err != nil || len(got) > maxAnswer {
		return collect.Errorf(collect.Protocol, "the answer about %s could not be read whole", what)
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		if err := json.Unmarshal(got, v); err != nil {
			return collect.Errorf(collect.Protocol, "the answer about %s is not that of a Vault", what)
		}
		return nil
	}
	var said struct {
		Errors []string `json:"errors"`
	}
	_ = json.Unmarshal(got, &said)
	why := ""
	if len(said.Errors) > 0 {
		why = ": " + strings.Join(strings.Fields(strings.Join(said.Errors, "; ")), " ")
		if len(why) > 300 {
			why = why[:300]
		}
	}
	switch res.StatusCode {
	case http.StatusForbidden:
		if strings.Contains(why, "invalid token") {
			return collect.Errorf(collect.AuthFailed, "the store does not take the token%s", why)
		}
		if s.unknown {
			return collect.Errorf(collect.AuthFailed, "the store does not take the token, or it may read nothing at %s%s", what, why)
		}
		return collect.Errorf(collect.Permission, "no right to read %s%s", what, why)
	case http.StatusUnauthorized:
		return collect.Errorf(collect.AuthFailed, "%s was answered with 401%s", what, why)
	case http.StatusNotFound:
		return collect.Errorf(collect.NotConfigured, "there is nothing at %s%s", what, why)
	case http.StatusServiceUnavailable:
		return collect.Errorf(collect.Unreachable, "the store is sealed, or stands by%s", why)
	}
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		return collect.Errorf(collect.Protocol, "the address leads on to another, which is not followed with the token; give the one it ends at")
	}
	return collect.Errorf(collect.Protocol, "%s was answered with %d%s", what, res.StatusCode, why)
}

// Try reads a place with a store's settings and keeps nothing: how a form finds out whether both are right.
// Without a path it only signs in.
func Try(ctx context.Context, src *Source, p Place) (*Value, error) {
	s, err := open(ctx, src)
	if err != nil {
		return nil, err
	}
	defer s.close()
	if p.Path == "" {
		return &Value{}, nil
	}
	return s.read(ctx, p)
}

// CheckCA says what is wrong with the certificate of an authority as it was given.
func CheckCA(ca string) error {
	_, err := outbound.Trust(outbound.PEM(ca), "the address")
	return err
}
