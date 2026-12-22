//go:build vault

package secretstore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
)

// real is a Vault or an OpenBao that was just started, with the root token "root".
type real struct {
	t   *testing.T
	url string
}

// do asks it for something as its root.
func (r *real) do(method, path string, body any) map[string]any {
	r.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, r.url+"/v1/"+path, bytes.NewReader(b))
	req.Header.Set("X-Vault-Token", "root")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer res.Body.Close()
	got, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 300 {
		r.t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, got)
	}
	var out map[string]any
	_ = json.Unmarshal(got, &out)
	return out
}

func (r *real) token(body map[string]any) string {
	r.t.Helper()
	return r.do("POST", "auth/token/create", body)["auth"].(map[string]any)["client_token"].(string)
}

func classOf(err error) string {
	var e *collect.Error
	if errors.As(err, &e) {
		return e.Class
	}
	return ""
}

// What the stores that are named in DCIMSUM_LAB_VAULT answer, each a real one (scripts/vaulttest.sh).
func TestReal(t *testing.T) {
	stores := strings.Fields(os.Getenv("DCIMSUM_LAB_VAULT"))
	if len(stores) == 0 {
		t.Skip("no store in DCIMSUM_LAB_VAULT")
	}
	for _, url := range stores {
		t.Run(url, func(t *testing.T) { asReal(t, &real{t, url}) })
	}
}

func asReal(t *testing.T, r *real) {
	ctx := context.Background()
	r.do("POST", "sys/mounts/old", map[string]any{"type": "kv", "options": map[string]string{"version": "1"}})
	r.do("POST", "sys/mounts/teams/dc", map[string]any{"type": "kv", "options": map[string]string{"version": "2"}})
	r.do("POST", "sys/mounts/pki", map[string]any{"type": "pki"})
	r.do("POST", "secret/data/dc/bmc", map[string]any{"data": map[string]any{"username": "admin", "password": "the first"}})
	r.do("POST", "secret/data/dc/bmc", map[string]any{"data": map[string]any{"username": "admin", "password": "the second", "pin": 1234567890123}})
	r.do("POST", "old/bmc", map[string]any{"password": "without versions"})
	r.do("POST", "teams/dc/data/keys/root", map[string]any{"data": map[string]any{"key": "a key", "opens": "a phrase"}})
	r.do("PUT", "sys/policies/acl/dcimsum", map[string]any{"policy": `path "secret/data/dc/*" { capabilities = ["read"] }
path "old/*" { capabilities = ["read"] }
path "teams/dc/data/*" { capabilities = ["read"] }
path "pki/*" { capabilities = ["read"] }`})
	r.do("POST", "sys/auth/approle", map[string]any{"type": "approle"})
	r.do("POST", "auth/approle/role/dcimsum", map[string]any{"token_policies": "dcimsum", "token_ttl": "3s", "token_max_ttl": "3s"})
	role := r.do("GET", "auth/approle/role/dcimsum/role-id", nil)["data"].(map[string]any)["role_id"].(string)
	id := r.do("POST", "auth/approle/role/dcimsum/secret-id", nil)["data"].(map[string]any)["secret_id"].(string)
	token := r.token(map[string]any{"policies": []string{"dcimsum"}, "period": "1h"})

	src := func(auth, secret string) *Source {
		f := &model.SecretStoreFields{Name: "a store", URL: r.url, Auth: auth}
		if auth == "approle" {
			f.RoleID = role
		}
		return &Source{Fields: f, Secret: secret, ThisHost: true}
	}
	for name, s := range map[string]*Source{"token": src("token", token), "role": src("approle", id)} {
		for _, c := range []struct {
			place    Place
			secret   string
			phrase   string
			versions int64
		}{
			{Place{"secret/dc/bmc", "password", ""}, "the second", "", 2},
			// As the pages and the API write it, and as a number.
			{Place{"secret/data/dc/bmc", "password", ""}, "the second", "", 2},
			{Place{"secret/dc/bmc", "pin", ""}, "1234567890123", "", 2},
			{Place{"old/bmc", "password", ""}, "without versions", "", 0},
			{Place{"teams/dc/keys/root", "key", "opens"}, "a key", "a phrase", 1},
		} {
			v, err := Try(ctx, s, c.place)
			if err != nil {
				t.Errorf("%s, %v: %v", name, c.place, err)
				continue
			}
			if v.Secret.Secret != c.secret || v.Secret.Passphrase != c.phrase || v.Version != c.versions || (c.versions > 0) == v.ChangedAt.IsZero() {
				t.Errorf("%s, %v: version %d of %v", name, c.place, v.Version, v.ChangedAt)
			}
		}
		if _, err := Try(ctx, s, Place{}); err != nil {
			t.Errorf("%s, only signing in: %v", name, err)
		}
		for what, c := range map[string]struct {
			place Place
			class string
			says  string
		}{
			"no such field":  {Place{"secret/dc/bmc", "passwort", ""}, collect.NotConfigured, "it has password, pin, username"},
			"nothing there":  {Place{"secret/dc/nothing", "password", ""}, collect.NotConfigured, "nothing at"},
			"no right":       {Place{"secret/other/bmc", "password", ""}, collect.Permission, "no right"},
			"no mount":       {Place{"nowhere/bmc", "password", ""}, collect.Permission, "no right"},
			"another engine": {Place{"pki/ca", "certificate", ""}, collect.NotConfigured, "type pki"},
			"no path":        {Place{"bmc", "password", ""}, collect.NotConfigured, "secret/dc/bmc"},
		} {
			_, err := Try(ctx, s, c.place)
			if classOf(err) != c.class || !strings.Contains(err.Error(), c.says) {
				t.Errorf("%s, %s: %s, %v", name, what, classOf(err), err)
			}
		}
	}
	for what, s := range map[string]*Source{"a wrong token": src("token", "hvs.wrong"), "a wrong secret id": src("approle", "wrong")} {
		if _, err := Try(ctx, s, Place{"secret/dc/bmc", "password", ""}); classOf(err) != collect.AuthFailed {
			t.Errorf("%s: %s, %v", what, classOf(err), err)
		}
	}
	// Its last version deleted, there is a place with nothing in it.
	r.do("POST", "secret/data/dc/gone", map[string]any{"data": map[string]any{"password": "x"}})
	r.do("DELETE", "secret/data/dc/gone", nil)
	if _, err := Try(ctx, src("token", token), Place{"secret/dc/gone", "password", ""}); classOf(err) != collect.NotConfigured {
		t.Errorf("deleted: %s, %v", classOf(err), err)
	}

	// Kept over the end of a role's token, and with a token that was revoked before its time.
	o := newKept(1, src("approle", id))
	at := Place{"secret/dc/bmc", "password", ""}
	if _, _, err := o.refresh(ctx, at); err != nil {
		t.Fatal(err)
	}
	if v, _, err := o.refresh(ctx, Place{"old/bmc", "password", ""}); err != nil || v.Version != 0 {
		t.Fatal(v, err)
	}
	r.do("POST", "auth/token/revoke", map[string]any{"token": o.session.token})
	if _, _, err := o.refresh(ctx, at); err != nil {
		t.Errorf("after the token was revoked: %v", err)
	}
	time.Sleep(4 * time.Second)
	r.do("POST", "secret/data/dc/bmc", map[string]any{"data": map[string]any{"password": "the third"}})
	if v, _, err := o.refresh(ctx, at); err != nil || v.Secret.Secret != "the third" {
		t.Errorf("after the token's time: %v, %v", v, err)
	}
	// A mount that begins to keep versions is found to do so.
	r.do("POST", "sys/mounts/old/tune", map[string]any{"options": map[string]string{"version": "2"}})
	up := Place{"old/bmc", "password", ""}
	moved := time.Now().Add(20 * time.Second)
	for {
		v, _, err := o.refresh(ctx, up)
		if err == nil && v.Version == 1 {
			break
		}
		if time.Now().After(moved) {
			t.Fatalf("after the mount was moved to versions: %v", err)
		}
		time.Sleep(300 * time.Millisecond)
	}
	// A periodic token is renewed, and lasts.
	short := r.token(map[string]any{"policies": []string{"dcimsum"}, "period": "4s"})
	o = newKept(1, src("token", short))
	for range 6 {
		if _, _, err := o.refresh(ctx, at); err != nil {
			t.Fatalf("a periodic token: %v", err)
		}
		time.Sleep(1500 * time.Millisecond)
	}

	// Sealed, it answers nobody, and what was read before is used on.
	r.do("PUT", "sys/seal", nil)
	if _, _, err := o.refresh(ctx, at); classOf(err) != collect.Unreachable {
		t.Errorf("sealed: %s, %v", classOf(err), err)
	}
	if v, err := o.get(ctx, at, time.Nanosecond); err != nil || v == nil || v.Secret.Secret != "the third" {
		t.Errorf("sealed, for who uses it: %v, %v", v, err)
	}
}
