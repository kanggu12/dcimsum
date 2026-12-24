//go:build sso

package api

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"encoding/pem"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-ldap/ldap/v3"
)

// These sign in with a real Keycloak, a real OpenLDAP and an Active Directory made by Samba, which
// scripts/ssotest.sh starts beside the tests.

// keycloak talks to its admin API.
type keycloak struct {
	t     *testing.T
	base  string
	token string
}

func (k *keycloak) do(method, path string, body any) {
	k.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, k.base+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+k.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		k.t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		text, _ := io.ReadAll(res.Body)
		k.t.Fatalf("%s %s: %s %s", method, path, res.Status, text)
	}
}

// convert is the client that Keycloak's importer makes of an application's metadata.
func (k *keycloak) convert(realm string, metadata []byte) map[string]any {
	k.t.Helper()
	req, _ := http.NewRequest("POST", k.base+"/admin/realms/"+realm+"/client-description-converter", bytes.NewReader(metadata))
	req.Header.Set("Content-Type", "application/xml")
	req.Header.Set("Authorization", "Bearer "+k.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		k.t.Fatal(err)
	}
	defer res.Body.Close()
	text, _ := io.ReadAll(res.Body)
	var out map[string]any
	if res.StatusCode >= 300 || json.Unmarshal(text, &out) != nil {
		k.t.Fatalf("the metadata is not taken: %s %s", res.Status, text)
	}
	return out
}

// predefinedMappers are those that Keycloak offers for a SAML client.
func (k *keycloak) predefinedMappers() []map[string]any {
	k.t.Helper()
	req, _ := http.NewRequest("GET", k.base+"/admin/serverinfo", nil)
	req.Header.Set("Authorization", "Bearer "+k.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		k.t.Fatal(err)
	}
	defer res.Body.Close()
	var info struct {
		Mappers map[string][]map[string]any `json:"builtinProtocolMappers"`
	}
	if err := json.NewDecoder(res.Body).Decode(&info); err != nil || len(info.Mappers["saml"]) == 0 {
		k.t.Fatalf("no predefined mappers: %s %v", res.Status, err)
	}
	return info.Mappers["saml"]
}

// adminOfKeycloak signs in to its admin API.
func adminOfKeycloak(t *testing.T) *keycloak {
	t.Helper()
	k := &keycloak{t: t, base: "http://" + os.Getenv("DCIMSUM_LAB_KEYCLOAK")}
	res, err := http.PostForm(k.base+"/realms/master/protocol/openid-connect/token", url.Values{"client_id": {"admin-cli"}, "grant_type": {"password"}, "username": {"root"}, "password": {"root-pw"}})
	if err != nil {
		t.Fatal(err)
	}
	var tok struct {
		Text string `json:"access_token"`
	}
	json.NewDecoder(res.Body).Decode(&tok)
	res.Body.Close()
	k.token = tok.Text
	return k
}

func TestRealKeycloak(t *testing.T) {
	k := adminOfKeycloak(t)
	e := newEnv(t)
	k.do("POST", "/admin/realms", map[string]any{
		"realm": "lab", "enabled": true,
		"groups": []any{map[string]any{"name": "dcim-admins"}, map[string]any{"name": "sales"}},
		"clients": []any{map[string]any{"clientId": "dcimsum", "secret": "client-secret", "redirectUris": []string{e.ts.URL + "/api/v1/auth/oidc/callback"},
			"standardFlowEnabled": true, "attributes": map[string]any{"pkce.code.challenge.method": "S256"},
			"protocolMappers": []any{map[string]any{"name": "groups", "protocol": "openid-connect", "protocolMapper": "oidc-group-membership-mapper",
				"config": map[string]any{"claim.name": "groups", "full.path": "true", "id.token.claim": "true", "userinfo.token.claim": "true"}}}}},
		"users": []any{
			map[string]any{"username": "kim", "firstName": "Kim", "lastName": "Lee", "email": "kim@example.com", "emailVerified": true, "enabled": true, "groups": []string{"dcim-admins"}, "credentials": []any{map[string]any{"type": "password", "value": "kim-pw"}}},
			map[string]any{"username": "sam", "firstName": "Sam", "lastName": "Park", "email": "sam@example.com", "emailVerified": true, "enabled": true, "groups": []string{"sales"}, "credentials": []any{map[string]any{"type": "password", "value": "sam-pw"}}}},
	})
	a := e.setup()
	a.do("POST", "/identity-providers", map[string]any{"name": "Keycloak", "kind": "oidc", "enabled": true, "issuer": k.base + "/realms/lab", "client_id": "dcimsum",
		"secret": "client-secret", "admin_groups": []string{"dcim-admins"}}).want(t, 201)
	if v := a.do("POST", "/identity-providers/1/test", map[string]any{}).want(t, 200); v.body["ok"] != true {
		t.Fatalf("%s", v.raw)
	}
	action := regexp.MustCompile(`action="([^"]+)"`)
	// in signs in on Keycloak's own page and comes back.
	in := func(name, pw string) (string, *http.Cookie) {
		b := &browser{e: e}
		jar, _ := cookiejar.New(nil)
		c := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		res := b.get(e.ts.URL + "/auth/oidc/1/start?next=/racks")
		for _, v := range res.Cookies() {
			b.try = v
		}
		there, err := c.Get(res.Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		page, _ := io.ReadAll(there.Body)
		there.Body.Close()
		m := action.FindSubmatch(page)
		if m == nil {
			t.Fatalf("no sign-in form: %s %s", there.Status, page)
		}
		done, err := c.PostForm(html.UnescapeString(string(m[1])), url.Values{"username": {name}, "password": {pw}})
		if err != nil {
			t.Fatal(err)
		}
		done.Body.Close()
		u, err := done.Location()
		if err != nil {
			t.Fatalf("%s did not come back: %s", name, done.Status)
		}
		return b.back(u)
	}
	to, session := in("kim", "kim-pw")
	if to != "/racks" || session == nil {
		t.Fatalf("kim: %s", to)
	}
	me := e.client().do("GET", "/auth/me", nil, "Cookie", session.Name+"="+session.Value).want(t, 200)
	if u := me.body["user"].(map[string]any); me.body["role"] != "admin" || u["username"] != "kim" || u["display_name"] != "Kim Lee" {
		t.Errorf("%s", me.raw)
	}
	if to, session := in("sam", "sam-pw"); to != "/?sign_in=no_role" || session != nil {
		t.Errorf("sam: %s", to)
	}
}

// certificate is the certificate a server shows, in PEM, with those it sends along.
func certificate(t *testing.T, address string) string {
	t.Helper()
	var c *tls.Conn
	var err error
	// It says that it started a little before it listens.
	for range 60 {
		if c, err = tls.Dial("tcp", address, &tls.Config{InsecureSkipVerify: true}); err == nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var out strings.Builder
	for _, v := range c.ConnectionState().PeerCertificates {
		t.Logf("%s: %s, names %v, authority %v", address, v.Subject, v.DNSNames, v.IsCA)
		pem.Encode(&out, &pem.Block{Type: "CERTIFICATE", Bytes: v.Raw})
	}
	return out.String()
}

func TestRealActiveDirectory(t *testing.T) {
	host := os.Getenv("DCIMSUM_LAB_AD")
	e := newEnv(t)
	a := e.setup()
	ca := certificate(t, net.JoinHostPort(host, "636"))
	body := map[string]any{"name": "AD", "kind": "ldap", "enabled": true, "servers": []string{host}, "security": "tls", "ca": ca,
		"bind_dn": "reader@ad.example.com", "secret": "Reader-pw-123", "base_dn": "DC=ad,DC=example,DC=com", "username_attr": "sAMAccountName",
		"user_filter": "(&(objectClass=user)(!(objectClass=computer))(|(sAMAccountName={username})(userPrincipalName={username})))",
		// Groups in groups: the rule of Active Directory that follows them.
		"group_base_dn": "DC=ad,DC=example,DC=com", "group_filter": "(member:1.2.840.113556.1.4.1941:={dn})",
		"operator_groups": []string{"all-ops"}}
	a.do("POST", "/identity-providers", body).want(t, 201)
	v := a.do("POST", "/identity-providers/1/test", map[string]any{"username": "kim"}).want(t, 200)
	if v.body["ok"] != true {
		t.Fatalf("%s", v.raw)
	}
	t.Logf("%s", v.raw)
	for _, name := range []string{"kim", "KIM", "kim@ad.example.com"} {
		r := e.client().do("POST", "/auth/login", map[string]any{"username": name, "password": "Kim-pw-12345"}).want(t, 200)
		if u := r.body["user"].(map[string]any); r.body["role"] != "operator" || u["username"] != "kim" || u["display_name"] != "Kim Lee" {
			t.Errorf("%s: %s", name, r.raw)
		}
	}
	if r := e.client().do("POST", "/auth/login", map[string]any{"username": "kim", "password": "wrong"}); r.status != 401 {
		t.Errorf("%s", r.raw)
	}
	e.client().do("POST", "/auth/login", map[string]any{"username": "sam", "password": "Sam-pw-12345"}).want(t, 403, "no_role")
	// The same over STARTTLS, and not with a certificate nobody vouches for.
	tag := func() string { return a.do("GET", "/identity-providers/1", nil).header.Get("ETag") }
	body["security"] = "starttls"
	a.do("PUT", "/identity-providers/1", body, "If-Match", tag()).want(t, 200)
	e.client().do("POST", "/auth/login", map[string]any{"username": "kim", "password": "Kim-pw-12345"}).want(t, 200)
	body["ca"] = ""
	a.do("PUT", "/identity-providers/1", body, "If-Match", tag()).want(t, 200)
	e.client().do("POST", "/auth/login", map[string]any{"username": "kim", "password": "Kim-pw-12345"}).want(t, 502, "provider_failed")
	if v := a.do("POST", "/identity-providers/1/test", map[string]any{}).want(t, 200); v.body["ok"] != false || !strings.Contains(v.body["detail"].(string), "add the certificate") {
		t.Errorf("%s", v.raw)
	}
}

func TestRealOpenLDAP(t *testing.T) {
	host := os.Getenv("DCIMSUM_LAB_LDAP")
	c, err := ldap.DialURL("ldap://" + host)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Bind("cn=admin,dc=example,dc=com", "admin-pw"); err != nil {
		t.Fatal(err)
	}
	for _, v := range []struct {
		dn    string
		attrs map[string][]string
	}{
		{"ou=people,dc=example,dc=com", map[string][]string{"objectClass": {"organizationalUnit"}}},
		{"ou=groups,dc=example,dc=com", map[string][]string{"objectClass": {"organizationalUnit"}}},
		{"uid=kim,ou=people,dc=example,dc=com", map[string][]string{"objectClass": {"inetOrgPerson"}, "cn": {"Kim Lee"}, "sn": {"Lee"}, "userPassword": {"kim-pw"}}},
		{"cn=dcim-watch,ou=groups,dc=example,dc=com", map[string][]string{"objectClass": {"groupOfNames"}, "member": {"uid=kim,ou=people,dc=example,dc=com"}}},
	} {
		r := ldap.NewAddRequest(v.dn, nil)
		for k, vals := range v.attrs {
			r.Attribute(k, vals)
		}
		if err := c.Add(r); err != nil {
			t.Fatal(v.dn, err)
		}
	}
	e := newEnv(t)
	a := e.setup()
	a.do("POST", "/identity-providers", map[string]any{"name": "OpenLDAP", "kind": "ldap", "enabled": true, "servers": []string{host}, "security": "none",
		"bind_dn": "cn=admin,dc=example,dc=com", "secret": "admin-pw", "base_dn": "ou=people,dc=example,dc=com",
		"group_base_dn": "ou=groups,dc=example,dc=com", "viewer_groups": []string{"cn=dcim-watch,ou=groups,dc=example,dc=com"}}).want(t, 201)
	r := e.client().do("POST", "/auth/login", map[string]any{"username": "kim", "password": "kim-pw"}).want(t, 200)
	if u := r.body["user"].(map[string]any); r.body["role"] != "viewer" || u["display_name"] != "Kim Lee" {
		t.Errorf("%s", r.raw)
	}
	e.client().do("POST", "/auth/login", map[string]any{"username": "kim", "password": "kim"}).want(t, 401)
}
