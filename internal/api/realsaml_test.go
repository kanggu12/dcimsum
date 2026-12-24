//go:build sso

package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// These sign in with SAML at a real Keycloak and a real SimpleSAMLphp, which scripts/ssotest.sh starts beside
// the tests. Each is given dcimsum's metadata the way its admin would, by its own importer.

// aForm is a form of a page: where it goes and what is in it.
type aForm struct {
	action   string
	fields   url.Values
	password bool
}

// pageForm is the form of a page that goes on with the sign-in: the one with the answer, or the one that
// asks for a password. A page can have others, such as one for its language.
func pageForm(t *testing.T, at *url.URL, page []byte) (best aForm) {
	t.Helper()
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	attr := func(n *html.Node, name string) string {
		for _, a := range n.Attr {
			if a.Key == name {
				return a.Val
			}
		}
		return ""
	}
	var all []*aForm
	var walk func(n *html.Node, in *aForm)
	walk = func(n *html.Node, in *aForm) {
		if n.Type == html.ElementNode && n.Data == "form" {
			in = &aForm{action: at.String(), fields: url.Values{}}
			if u, err := at.Parse(attr(n, "action")); err == nil {
				in.action = u.String()
			}
			all = append(all, in)
		}
		if in != nil && n.Type == html.ElementNode && (n.Data == "input" || n.Data == "button") && attr(n, "name") != "" {
			in.fields.Set(attr(n, "name"), attr(n, "value"))
			in.password = in.password || attr(n, "type") == "password"
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, in)
		}
	}
	walk(doc, nil)
	for _, f := range all {
		if f.password || f.fields.Get("SAMLResponse") != "" {
			return *f
		}
	}
	return best
}

// atProvider goes to a provider, signs in on its own page, and gives the form that it has the browser send
// here, and where to.
func atProvider(t *testing.T, address, name, pw string) (form url.Values, to string) {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	res, err := c.Get(address)
	for range 6 {
		if err != nil {
			t.Fatal(err)
		}
		page, _ := io.ReadAll(res.Body)
		res.Body.Close()
		f := pageForm(t, res.Request.URL, page)
		if f.fields.Get("SAMLResponse") != "" {
			return f.fields, f.action
		}
		if f.action == "" {
			t.Fatalf("%s: no form on the page: %s %s", name, res.Status, page)
		}
		f.fields.Set("username", name)
		f.fields.Set("password", pw)
		res, err = c.PostForm(f.action, f.fields)
	}
	t.Fatalf("%s: the provider does not come to an end", name)
	return nil, ""
}

// signInAt is a whole sign-in with provider 1.
func (b *samlBrowser) signInAt(name, pw string) (string, *http.Cookie) {
	b.e.t.Helper()
	res := b.get(b.e.ts.URL + "/auth/saml/1/start?next=/racks")
	b.keep(res)
	form, to := atProvider(b.e.t, res.Header.Get("Location"), name, pw)
	if to != samlBase+"/api/v1/auth/saml/acs" {
		b.e.t.Errorf("the provider sends its answer to %s", to)
	}
	return b.fetch(b.post(form))
}

// tryAt is what a try shows.
func (e *env) tryAt(a *client, name, pw string) reply {
	e.t.Helper()
	r := a.do("POST", "/identity-providers/1/tries", nil).want(e.t, 201)
	form, _ := atProvider(e.t, r.body["address"].(string), name, pw)
	e.samlBrowser().post(form)
	return a.do("GET", "/identity-providers/1/tries/"+r.body["try"].(string), nil).want(e.t, 200)
}

// ownMetadata is dcimsum's metadata as a file.
func (e *env) ownMetadata() []byte {
	e.t.Helper()
	return e.client().do("GET", "/auth/saml/metadata", nil).want(e.t, 200).raw
}

// answerOf is an answer as XML, for the log of the tests: which algorithms real providers use.
func answerOf(form url.Values) string {
	raw, _ := base64.StdEncoding.DecodeString(form.Get("SAMLResponse"))
	return string(raw)
}

func TestRealKeycloakSAML(t *testing.T) {
	k := adminOfKeycloak(t)
	e := newEnv(t)
	e.srv.cfg.PublicURL = samlBase
	a := e.setup()
	k.do("POST", "/admin/realms", map[string]any{
		"realm": "saml", "enabled": true,
		"groups": []any{map[string]any{"name": "dcim-admins"}, map[string]any{"name": "sales"}},
		"users": []any{
			map[string]any{"username": "kim", "firstName": "Kim", "lastName": "Lee", "email": "kim@example.com", "emailVerified": true, "enabled": true, "groups": []string{"dcim-admins"}, "credentials": []any{map[string]any{"type": "password", "value": "kim-pw"}}},
			map[string]any{"username": "sam", "firstName": "Sam", "lastName": "Park", "email": "sam@example.com", "emailVerified": true, "enabled": true, "groups": []string{"sales"}, "credentials": []any{map[string]any{"type": "password", "value": "sam-pw"}}}},
	})
	// What "Import client" makes of dcimsum's metadata, and the mappers of the guide.
	client := k.convert("saml", e.ownMetadata())
	t.Logf("the client: %v", client["attributes"])
	mapper := func(name, kind string, config map[string]any) map[string]any {
		return map[string]any{"name": name, "protocol": "saml", "protocolMapper": kind, "config": config}
	}
	client["protocolMappers"] = []any{
		mapper("groups", "saml-group-membership-mapper", map[string]any{"attribute.name": "groups", "attribute.nameformat": "Basic", "single": "true", "full.path": "false"}),
	}
	// What "Add predefined mapper" adds.
	for _, m := range k.predefinedMappers() {
		if strings.HasPrefix(m["name"].(string), "X500 ") {
			client["protocolMappers"] = append(client["protocolMappers"].([]any), m)
		}
	}
	attributes := client["attributes"].(map[string]any)
	attributes["saml_idp_initiated_sso_url_name"] = "dcimsum"
	k.do("POST", "/admin/realms/saml/clients", client)

	body := map[string]any{"name": "Keycloak", "kind": "saml", "enabled": false, "metadata_url": k.base + "/realms/saml/protocol/saml/descriptor", "admin_groups": []string{"dcim-admins"}}
	made := a.do("POST", "/identity-providers", body).want(t, 201)
	if about := made.body["saml"].(map[string]any); about["maker"] != "keycloak" {
		t.Errorf("%s", made.raw)
	}
	// Before anybody depends on it.
	tried := e.tryAt(a, "kim", "kim-pw")
	t.Logf("the try: %s", tried.raw)
	if tried.body["ok"] != true || tried.body["email"] != "kim@example.com" || tried.body["encrypted"] != true {
		t.Fatalf("%s", tried.raw)
	}
	set := func() {
		t.Helper()
		a.do("PUT", "/identity-providers/1", body, "If-Match", a.do("GET", "/identity-providers/1", nil).header.Get("ETag")).want(t, 200)
	}
	body["enabled"] = true
	set()
	b := e.samlBrowser()
	to, session := b.signInAt("kim", "kim-pw")
	if to != "/racks" || session == nil {
		t.Fatalf("kim: %s", to)
	}
	me := e.as(session).want(t, 200)
	if u := me.body["user"].(map[string]any); me.body["role"] != "admin" || u["username"] != "kim" || u["display_name"] != "Kim Lee" {
		t.Errorf("%s", me.raw)
	}
	if to, session := b.signInAt("sam", "sam-pw"); to != "/?sign_in=no_role" || session != nil {
		t.Errorf("sam: %s", to)
	}
	// A real answer, sent twice, and with one letter of it changed.
	res := b.get(e.ts.URL + "/auth/saml/1/start")
	form, _ := atProvider(t, res.Header.Get("Location"), "kim", "kim-pw")
	text := answerOf(form)
	for _, part := range []string{"rsa-sha256", "aes256-gcm", "aes128-gcm", "rsa-oaep"} {
		t.Logf("%s is in the answer: %v", part, strings.Contains(text, part))
	}
	if to := b.post(form); !strings.HasPrefix(to, "/api/v1/auth/saml/finish?") {
		t.Errorf("the first time: %s", to)
	}
	if to := b.post(form); to != "/?sign_in=sign_in_expired" {
		t.Errorf("the second time: %s", to)
	}
	form.Set("SAMLResponse", base64.StdEncoding.EncodeToString([]byte(strings.Replace(text, "InResponseTo=\"id-", "InResponseTo=\"id-0", 1))))
	if to := b.post(form); to != "/?sign_in=provider_failed" {
		t.Errorf("changed: %s", to)
	}

	// Begun there: from the page of applications, which this address is of.
	from := func() string {
		form, _ := atProvider(t, k.base+"/realms/saml/protocol/saml/clients/dcimsum", "kim", "kim-pw")
		to, _ := e.samlBrowser().fetch(e.samlBrowser().post(form))
		return to
	}
	if to := from(); to != "/?sign_in=provider_failed" {
		t.Errorf("begun there, which is not allowed: %s", to)
	}
	body["allow_unsolicited"] = true
	set()
	if to := from(); to != "/" {
		t.Errorf("begun there: %s", to)
	}

	// The realm gets another key, as it does when an admin rotates it. Its metadata has the new certificate.
	old := a.do("GET", "/identity-providers/1", nil).want(t, 200).body["certificates"]
	k.do("POST", "/admin/realms/saml/components", map[string]any{"name": "next", "providerId": "rsa-generated", "providerType": "org.keycloak.keys.KeyProvider", "config": map[string]any{"priority": []string{"200"}, "enabled": []string{"true"}, "active": []string{"true"}}})
	body["certificates"], body["issuer"], body["sign_in_url"] = old, made.body["issuer"], made.body["sign_in_url"]
	set()
	if to, s := b.signInAt("kim", "kim-pw"); to != "/?sign_in=provider_failed" || s != nil {
		t.Errorf("with the new key, and the old certificate here: %s", to)
	}
	read := a.do("POST", "/saml/metadata", map[string]any{"url": body["metadata_url"]}).want(t, 200)
	if read.body["certificates"] == old {
		t.Error("the metadata has the old certificate")
	}
	body["certificates"] = read.body["certificates"]
	set()
	if to, s := b.signInAt("kim", "kim-pw"); s == nil {
		t.Errorf("with the new certificate: %s", to)
	}
}

func TestRealSimpleSAMLphp(t *testing.T) {
	base := "http://" + os.Getenv("DCIMSUM_LAB_SIMPLESAML")
	e := newEnv(t)
	e.srv.cfg.PublicURL = samlBase
	a := e.setup()
	// The metadata goes in by its own parser, as from its page "XML to SimpleSAMLphp metadata converter".
	register := func(set map[string]any) {
		t.Helper()
		b, _ := json.Marshal(set)
		res, err := http.Post(base+"/register.php?set="+url.QueryEscape(string(b)), "application/xml", bytes.NewReader(e.ownMetadata()))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if text, _ := io.ReadAll(res.Body); res.StatusCode != 200 || !strings.HasPrefix(string(text), "registered ") {
			t.Fatalf("%s %s", res.Status, text)
		}
	}
	register(map[string]any{})
	body := map[string]any{"name": "SimpleSAMLphp", "kind": "saml", "enabled": true, "metadata_url": base + "/simplesaml/module.php/saml/idp/metadata", "admin_groups": []string{"dcim-admins"}}
	made := a.do("POST", "/identity-providers", body).want(t, 201)
	if about := made.body["saml"].(map[string]any); about["maker"] != "simplesamlphp" {
		t.Errorf("%s", made.raw)
	}
	b := e.samlBrowser()
	in := func(what string) {
		t.Helper()
		tried := e.tryAt(a, "kim", "kim-pw")
		t.Logf("%s: %s", what, tried.raw)
		to, session := b.signInAt("kim", "kim-pw")
		if to != "/racks" || session == nil {
			t.Errorf("%s: %s", what, to)
			return
		}
		me := e.as(session).want(t, 200)
		if u := me.body["user"].(map[string]any); me.body["role"] != "admin" || u["username"] != "kim" || u["display_name"] != "Kim Lee" {
			t.Errorf("%s: %s", what, me.raw)
		}
	}
	// By itself it gives another identifier at each sign-in, and does not encrypt.
	in("as it is")
	if to, session := b.signInAt("sam", "sam-pw"); to != "/?sign_in=no_role" || session != nil {
		t.Errorf("sam: %s", to)
	}
	// It encrypts with AES-128-CBC and nothing else, and signs the answer around it by itself.
	register(map[string]any{"assertion.encryption": true})
	in("encrypted")
	if tried := e.tryAt(a, "kim", "kim-pw"); tried.body["encrypted"] != true {
		t.Errorf("%s", tried.raw)
	}
	register(map[string]any{"assertion.encryption": true, "saml20.sign.response": false})
	if tried := e.tryAt(a, "kim", "kim-pw"); tried.body["ok"] != false || !strings.Contains(fmt.Sprint(tried.body["detail"]), "AES-CBC") {
		t.Errorf("AES-CBC in an answer that is not signed: %s", tried.raw)
	}
	register(map[string]any{"signature.algorithm": "http://www.w3.org/2000/09/xmldsig#rsa-sha1"})
	if tried := e.tryAt(a, "kim", "kim-pw"); tried.body["ok"] != false || !strings.Contains(fmt.Sprint(tried.body["detail"]), "SHA-1") {
		t.Errorf("SHA-1: %s", tried.raw)
	}
	// Only the assertion signed, and only the answer.
	register(map[string]any{"saml20.sign.response": false})
	in("the assertion signed")
	register(map[string]any{"saml20.sign.assertion": false})
	in("the answer signed")
	register(map[string]any{"saml20.sign.assertion": false, "saml20.sign.response": false})
	if to, session := b.signInAt("kim", "kim-pw"); to != "/?sign_in=provider_failed" || session != nil {
		t.Errorf("not signed: %s", to)
	}
	users := a.do("GET", "/users", nil).want(t, 200).body["items"].([]any)
	if len(users) != 2 {
		t.Errorf("one person is %d users", len(users)-1)
	}
}
