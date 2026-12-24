package api

import (
	"database/sql"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/sso/ssotest"
)

const samlBase = "https://dcim.example.com"

// samlEnv is an installation at samlBase with an admin, and a made-up provider beside it.
func samlEnv(t *testing.T) (*env, *client, *ssotest.SAMLProvider) {
	t.Helper()
	e := newEnv(t)
	e.srv.cfg.AllowThisHost, e.srv.cfg.PublicURL = true, samlBase
	p := ssotest.NewSAMLProvider(t)
	p.Person(kim())
	return e, e.setup(), p
}

// kim is a person in the group of admins.
func kim() ssotest.Assertion {
	return ssotest.Assertion{NameID: "k-1", Format: "urn:oasis:names:tc:SAML:2.0:nameid-format:persistent", Attributes: []ssotest.Attribute{
		{Name: "username", Values: []string{"kim"}}, {Name: "displayName", Values: []string{"Kim Lee"}}, {Name: "groups", Values: []string{"dcim-admins", "staff"}}}}
}

// samlBrowser goes the way of a sign-in with SAML. It keeps the cookie of the sign-in as a browser does,
// and brings none with the provider's form, as a browser brings none with a form of another site.
type samlBrowser struct {
	browser
	way *http.Cookie
}

func (b *samlBrowser) keep(res *http.Response) {
	for _, c := range res.Cookies() {
		if c.Name == samlCookie {
			b.way = c
		}
	}
}

// begin goes to the provider, which gives the form that it has the browser send here.
func (b *samlBrowser) begin(next string) url.Values {
	b.e.t.Helper()
	res := b.get(b.e.ts.URL + "/auth/saml/1/start?next=" + url.QueryEscape(next))
	b.keep(res)
	if to := res.Header.Get("Location"); !strings.HasPrefix(to, "http") {
		b.e.t.Fatalf("with %q it leads to %q (%s)", next, to, res.Status)
	}
	return b.form(res.Header.Get("Location"))
}

var hidden = regexp.MustCompile(`name="(\w+)" value="([^"]*)"`)

// form is the form of a page at the provider.
func (b *samlBrowser) form(at string) url.Values {
	b.e.t.Helper()
	res, err := http.Get(at)
	if err != nil {
		b.e.t.Fatal(err)
	}
	defer res.Body.Close()
	page, _ := io.ReadAll(res.Body)
	out := url.Values{}
	for _, m := range hidden.FindAllSubmatch(page, -1) {
		out.Set(string(m[1]), html.UnescapeString(string(m[2])))
	}
	if out.Get("SAMLResponse") == "" || !strings.Contains(string(page), html.EscapeString(samlBase+"/api/v1/auth/saml/acs")) {
		b.e.t.Fatalf("no answer from the provider: %s", page)
	}
	return out
}

// post sends the form and says where the browser is led.
func (b *samlBrowser) post(form url.Values) string {
	b.e.t.Helper()
	res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).PostForm(b.e.ts.URL+"/auth/saml/acs", form)
	if err != nil {
		b.e.t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		b.e.t.Fatalf("the form is answered with %s", res.Status)
	}
	return res.Header.Get("Location")
}

// fetch goes on from there, and says where to in the end and with which session.
func (b *samlBrowser) fetch(to string) (string, *http.Cookie) {
	b.e.t.Helper()
	path, ok := strings.CutPrefix(to, "/api/v1")
	if !ok {
		return to, nil
	}
	var with []*http.Cookie
	if b.way != nil && b.way.Value != "" {
		with = append(with, b.way)
	}
	res := b.get(b.e.ts.URL+path, with...)
	b.keep(res)
	for _, c := range res.Cookies() {
		if c.Name == SessionCookie && c.Value != "" {
			return res.Header.Get("Location"), c
		}
	}
	return res.Header.Get("Location"), nil
}

// in signs in, from the button to the page after.
func (b *samlBrowser) in(next string) (string, *http.Cookie) {
	b.e.t.Helper()
	return b.fetch(b.post(b.begin(next)))
}

func (e *env) samlBrowser() *samlBrowser { return &samlBrowser{browser: browser{e: e}} }

func (e *env) as(c *http.Cookie) reply {
	return e.client().do("GET", "/auth/me", nil, "Cookie", c.Name+"="+c.Value)
}

func TestSignInWithSAML(t *testing.T) {
	e, a, p := samlEnv(t)
	body := map[string]any{"name": "Company", "kind": "saml", "enabled": true, "metadata_url": p.URL + "/metadata", "admin_groups": []string{"dcim-admins"}, "viewer_groups": []string{"staff"}}
	// The address of the metadata is enough: the rest is read from there.
	r := a.do("POST", "/identity-providers", body).want(t, 201)
	about, _ := r.body["saml"].(map[string]any)
	if r.body["issuer"] != p.EntityID() || r.body["sign_in_url"] != p.URL+"/sso" || r.body["metadata_at"] == nil || about == nil || len(about["certificates"].([]any)) != 1 {
		t.Fatalf("%s", r.raw)
	}
	a.do("POST", "/identity-providers", map[string]any{"name": "Again", "kind": "saml", "enabled": true, "metadata_url": p.URL + "/metadata"}).want(t, 422, "taken")
	if v := a.do("POST", "/identity-providers/1/test", map[string]any{}).want(t, 200).body; v["ok"] != true {
		t.Errorf("%v", v)
	}
	if v := e.client().do("GET", "/info", nil).want(t, 200).body["sign_in"].([]any); len(v) != 1 || v[0].(map[string]any)["kind"] != "saml" {
		t.Errorf("%v", v)
	}
	b := e.samlBrowser()
	form := b.begin("/racks/3?tab=power")
	if b.way == nil || !b.way.HttpOnly || !b.way.Secure || b.way.SameSite != http.SameSiteLaxMode || b.way.Path != "/api/v1/auth/saml" {
		t.Errorf("%+v", b.way)
	}
	at := b.post(form)
	to, session := b.fetch(at)
	if to != "/racks/3?tab=power" || session == nil {
		t.Fatalf("%s %v", to, session)
	}
	me := e.as(session).want(t, 200)
	u := me.body["user"].(map[string]any)
	if me.body["role"] != "admin" || u["username"] != "kim" || u["display_name"] != "Kim Lee" {
		t.Errorf("%s", me.raw)
	}

	// In the groups of another role they have that one the next time, and in none they are let in no more:
	// what they had ends.
	who := kim()
	who.Attributes[2].Values = []string{"staff"}
	p.Person(who)
	if _, s := b.in("/"); s == nil || e.as(s).want(t, 200).body["role"] != "viewer" {
		t.Error("the role does not follow the groups")
	}
	who.Attributes[2].Values = []string{"sales"}
	p.Person(who)
	if to, s := b.in("/"); to != "/?sign_in=no_role" || s != nil {
		t.Errorf("in no group: %s", to)
	}
	e.as(session).want(t, 401)
	// Of a name that is taken nobody becomes the one who has it, and an odd name is none.
	other := kim()
	other.NameID, other.Attributes[0].Values = "k-2", []string{"admin"}
	p.Person(other)
	if to, s := b.in("/"); to != "/?sign_in=name_taken" || s != nil {
		t.Errorf("another's name: %s", to)
	}
	other.Attributes[0].Values = []string{"EXAMPLE\\lee"}
	other.NameID = "k-3"
	p.Person(other)
	if to, s := b.in("/"); to != "/?sign_in=no_name" || s != nil {
		t.Errorf("an odd name: %s", to)
	}
	// They have no password here, blocked they stay so, and the last admin with a password stays.
	id := fmt.Sprint(int(u["id"].(float64)))
	a.do("PUT", "/users/"+id+"/password", map[string]any{"password": "a long password"}).want(t, 409, "from_provider")
	tag := a.do("GET", "/users/"+id, nil).header.Get("ETag")
	a.do("PUT", "/users/"+id, map[string]any{"display_name": "Kim Lee", "role": "viewer", "disabled": true}, "If-Match", tag).want(t, 200)
	p.Person(kim())
	if to, s := b.in("/"); to != "/?sign_in=disabled" || s != nil {
		t.Errorf("blocked: %s", to)
	}
	tag = a.do("GET", "/users/1", nil).header.Get("ETag")
	a.do("PUT", "/users/1", map[string]any{"display_name": "", "role": "viewer", "disabled": false}, "If-Match", tag).want(t, 409, "last_admin")
	// The provider says no.
	no := kim()
	no.Status = "urn:oasis:names:tc:SAML:2.0:status:RequestDenied"
	p.Person(no)
	if to, s := b.in("/"); to != "/?sign_in=provider_refused" || s != nil {
		t.Errorf("refused there: %s", to)
	}
	// Turned off, nobody signs in with it: neither from the start nor with an answer that is on its way.
	p.Person(kim())
	form = b.begin("/")
	body["enabled"] = false
	a.do("PUT", "/identity-providers/1", body, "If-Match", a.do("GET", "/identity-providers/1", nil).header.Get("ETag")).want(t, 200)
	if to := b.post(form); to != "/?sign_in=provider_failed" {
		t.Errorf("with a provider that is off: %s", to)
	}
	if to := b.get(e.ts.URL + "/auth/saml/1/start").Header.Get("Location"); to != "/?sign_in=provider_failed" {
		t.Error(to)
	}
	if n := strings.Count(string(a.do("GET", "/audit?limit=200", nil).want(t, 200).raw), "(Company)"); n < 4 {
		t.Errorf("%d sign-ins and changes in the audit log", n)
	}
}

// An answer is good once, in the browser that asked for it, and leads to a page of this installation.
func TestSAMLAnswerIsForOneBrowserOnce(t *testing.T) {
	e, a, p := samlEnv(t)
	a.do("POST", "/identity-providers", map[string]any{"name": "Company", "kind": "saml", "enabled": true, "metadata_url": p.URL + "/metadata", "admin_groups": []string{"dcim-admins"}}).want(t, 201)
	refused := func(what, to string, s *http.Cookie) {
		t.Helper()
		if to != "/?sign_in=sign_in_expired" || s != nil {
			t.Errorf("%s: %s %v", what, to, s)
		}
	}
	b := e.samlBrowser()
	form := b.begin("/")
	kept := *b.way
	at := b.post(form)
	if to, s := b.fetch(at); to != "/" || s == nil {
		t.Fatal(to)
	}
	b.way = &kept
	to, s := b.fetch(at)
	refused("fetched again", to, s)
	refused("sent again", b.post(form), nil)

	// Someone else's browser: with no cookie, with that of a sign-in of its own, and with one that it made
	// up for the request that the answer is to.
	none, own := e.samlBrowser(), e.samlBrowser()
	to, s = none.fetch(none.post(b.begin("/")))
	refused("in a browser that asked for nothing", to, s)
	own.begin("/")
	to, s = own.fetch(own.post(b.begin("/")))
	refused("in a browser that asked for another", to, s)
	form = b.begin("/")
	body, _, _ := strings.Cut(b.way.Value, ".")
	for _, seal := range []string{"", ".", "." + base64.RawURLEncoding.EncodeToString(make([]byte, 32))} {
		own.way = &http.Cookie{Name: samlCookie, Value: body + seal}
		to, s = own.fetch(own.post(form))
		refused("with a cookie of its own making", to, s)
		form = b.begin("/")
		body, _, _ = strings.Cut(b.way.Value, ".")
	}

	// Back to pages of this installation only.
	for _, next := range []string{"https://evil.example/", "//evil.example", "/\\evil.example", "/api/v1/backups", "javascript:alert(1)", ""} {
		if to, s := b.in(next); to != "/" || s == nil {
			t.Errorf("%q leads to %s", next, to)
		}
	}
	// What is no answer at all, and what is not from a form.
	for name, form := range map[string]url.Values{"nothing": {"RelayState": {"x"}}, "no base64": {"SAMLResponse": {"%"}}, "a page": {"SAMLResponse": {base64.StdEncoding.EncodeToString([]byte("<html/>"))}}} {
		if to := b.post(form); to != "/?sign_in=provider_failed" {
			t.Errorf("%s: %s", name, to)
		}
	}
	e.client().do("POST", "/auth/saml/acs", map[string]any{"SAMLResponse": "x"}).want(t, 415)
}

// Two servers on one database: an answer that one took is not taken by the other, and what one put aside the
// other gives out.
func TestSAMLOverTwoServers(t *testing.T) {
	e, a, p := samlEnv(t)
	a.do("POST", "/identity-providers", map[string]any{"name": "Company", "kind": "saml", "enabled": true, "metadata_url": p.URL + "/metadata", "admin_groups": []string{"dcim-admins"}}).want(t, 201)
	cfg := e.srv.cfg
	srv, h := New(cfg, Deps{Store: e.st, Vault: e.srv.vault, Jobs: e.srv.jobs, Events: e.srv.events, Settings: e.srv.settings, NetBoxes: e.srv.netboxes, Backups: e.srv.backups, Log: e.srv.log})
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	two := &env{t: t, srv: srv, ts: ts, st: e.st}
	b := e.samlBrowser()
	form := b.begin("/racks")
	at := b.post(form)
	there := two.samlBrowser()
	there.way = b.way
	if to, s := there.fetch(at); to != "/racks" || s == nil {
		t.Errorf("begun at one and fetched at the other: %s", to)
	}
	there.way = b.way
	if to := there.post(form); to != "/?sign_in=sign_in_expired" {
		t.Errorf("used at one and sent to the other: %s", to)
	}
	// Both at the same moment: one of them.
	form = b.begin("/")
	got := make(chan string, 2)
	for _, at := range []string{e.ts.URL, two.ts.URL} {
		go func() {
			res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).PostForm(at+"/auth/saml/acs", form)
			if err != nil {
				got <- err.Error()
				return
			}
			res.Body.Close()
			got <- res.Header.Get("Location")
		}()
	}
	taken := 0
	for range 2 {
		if to := <-got; strings.HasPrefix(to, "/api/v1/auth/saml/finish?") {
			taken++
		} else if to != "/?sign_in=sign_in_expired" {
			t.Errorf("at the same moment: %s", to)
		}
	}
	if taken != 1 {
		t.Errorf("one answer was taken %d times", taken)
	}
	// Both have the same key.
	one, other := e.client().do("GET", "/auth/saml/metadata", nil).want(t, 200), two.client().do("GET", "/auth/saml/metadata", nil).want(t, 200)
	if string(one.raw) != string(other.raw) || !strings.Contains(string(one.raw), `entityID="`+samlBase+`/api/v1/auth/saml/metadata"`) {
		t.Errorf("%s\n%s", one.raw, other.raw)
	}
}

// A provider changes its certificate: what its metadata says then takes the place of what was read before.
func TestSAMLCertificateIsReplaced(t *testing.T) {
	e, a, p := samlEnv(t)
	// The metadata over TLS, by an authority that only the provider's settings know.
	reads := 0
	tls := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads++
		io.WriteString(w, p.Metadata())
	}))
	t.Cleanup(tls.Close)
	ca := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: tls.Certificate().Raw}))
	body := map[string]any{"name": "Company", "kind": "saml", "enabled": true, "metadata_url": tls.URL, "admin_groups": []string{"dcim-admins"}}
	a.do("POST", "/identity-providers", body).want(t, 422, "unusable")
	body["ca"] = ca
	made := a.do("POST", "/identity-providers", body).want(t, 201)
	id := fmt.Sprint(made.body["id"])
	at := "/identity-providers/" + id
	aged := func(by time.Duration) {
		t.Helper()
		err := e.st.Write(t.Context(), func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE identity_providers SET metadata_at = ?", model.Millis(time.Now().Add(-by).UnixMilli()))
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	b := e.samlBrowser()
	if _, s := b.in("/"); s == nil {
		t.Fatal("not signed in")
	}
	first := ssotest.NewSigner(t, "first", time.Hour)
	next := ssotest.NewSigner(t, "next", time.Hour)
	p.Signers(first)
	// Read a moment ago, it is not read again for every answer that someone sends.
	before := reads
	for range 3 {
		if to, s := b.in("/"); to != "/?sign_in=provider_failed" || s != nil {
			t.Errorf("signed with a certificate that is not known: %s", to)
		}
	}
	if reads != before {
		t.Errorf("the metadata was read %d times", reads-before)
	}
	// A while later the answer itself is the reason to read it.
	aged(time.Hour)
	if to, s := b.in("/"); s == nil {
		t.Errorf("after the change: %s", to)
	}
	now := a.do("GET", at, nil).want(t, 200)
	if c := now.body["saml"].(map[string]any)["certificates"].([]any); len(c) != 1 || c[0].(map[string]any)["subject"] != "first" {
		t.Errorf("%s", now.raw)
	}
	// Once a day it is read by itself. The old one is out then.
	p.Signers(next)
	aged(25 * time.Hour)
	e.srv.readOldMetadata(t.Context())
	if _, s := b.in("/"); s == nil {
		t.Error("not signed in with the next certificate")
	}
	old := kim()
	old.Signer = first
	p.Person(old)
	if to, s := b.in("/"); to != "/?sign_in=provider_failed" || s != nil {
		t.Errorf("signed with the one before: %s", to)
	}
	if raw := string(a.do("GET", "/audit?entity=identity_provider", nil).want(t, 200).raw); strings.Count(raw, "Company (metadata)") != 2 {
		t.Errorf("%s", raw)
	}
	// It cannot be read, or is of someone else: what was read before stays, and the page says why.
	p.Person(kim())
	saved := p.URL
	p.URL = "http://203.0.113.9"
	aged(25 * time.Hour)
	e.srv.readOldMetadata(t.Context())
	p.URL = saved
	if r := a.do("GET", at, nil).want(t, 200); !strings.Contains(fmt.Sprint(r.body["metadata_error"]), "another provider") || r.body["issuer"] != p.EntityID() {
		t.Errorf("%s", r.raw)
	}
	if _, s := b.in("/"); s == nil {
		t.Error("not signed in after a reading that failed")
	}
	// Over http nobody but an admin has it read.
	body["metadata_url"], body["issuer"], body["sign_in_url"], body["certificates"] = p.URL+"/metadata", p.EntityID(), p.URL+"/sso", next.PEM()
	a.do("PUT", at, body, "If-Match", a.do("GET", at, nil).header.Get("ETag")).want(t, 200)
	p.Signers(first)
	aged(48 * time.Hour)
	n := p.Read()
	e.srv.readOldMetadata(t.Context())
	if to, s := b.in("/"); to != "/?sign_in=provider_failed" || s != nil || p.Read() != n {
		t.Errorf("read over http by itself: %s, %d times", to, p.Read()-n)
	}
	body["certificates"] = a.do("POST", "/saml/metadata", map[string]any{"url": p.URL + "/metadata"}).want(t, 200).body["certificates"]
	a.do("PUT", at, body, "If-Match", a.do("GET", at, nil).header.Get("ETag")).want(t, 200)
	if _, s := b.in("/"); s == nil {
		t.Error("not signed in after an admin had it read")
	}
}

// Begun at the provider, a sign-in has no browser that asked for it. That is for an admin to allow.
func TestSAMLBegunAtTheProvider(t *testing.T) {
	e, a, p := samlEnv(t)
	body := map[string]any{"name": "Company", "kind": "saml", "enabled": true, "metadata_url": p.URL + "/metadata", "admin_groups": []string{"dcim-admins"}}
	a.do("POST", "/identity-providers", body).want(t, 201)
	from := func(relay string) (string, *http.Cookie) {
		b := e.samlBrowser()
		return b.fetch(b.post(b.form(p.URL + "/apps?" + url.Values{"for": {samlBase + "/api/v1/auth/saml/metadata"}, "to": {samlBase + "/api/v1/auth/saml/acs"}, "relay": {relay}}.Encode())))
	}
	if to, s := from("/racks"); to != "/?sign_in=provider_failed" || s != nil {
		t.Errorf("not allowed: %s", to)
	}
	body["allow_unsolicited"] = true
	a.do("PUT", "/identity-providers/1", body, "If-Match", a.do("GET", "/identity-providers/1", nil).header.Get("ETag")).want(t, 200)
	for relay, want := range map[string]string{"/racks": "/racks", "": "/", "https://evil.example/": "/", "//evil.example": "/"} {
		if to, s := from(relay); to != want || s == nil {
			t.Errorf("%q: %s", relay, to)
		}
	}
	// An answer for another application is none for dcimsum, also when whoever sends it says that dcimsum is
	// that application, by the address the request is sent to.
	wiki, err := http.Get(p.URL + "/apps?" + url.Values{"for": {"https://wiki.example.com/api/v1/auth/saml/metadata"}, "to": {"https://wiki.example.com/api/v1/auth/saml/acs"}}.Encode())
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(wiki.Body)
	wiki.Body.Close()
	form := url.Values{}
	for _, m := range hidden.FindAllSubmatch(page, -1) {
		form.Set(string(m[1]), html.UnescapeString(string(m[2])))
	}
	req, _ := http.NewRequest("POST", e.ts.URL+"/auth/saml/acs", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Host = "wiki.example.com"
	res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if to := res.Header.Get("Location"); form.Get("SAMLResponse") == "" || to != "/?sign_in=provider_failed" {
		t.Errorf("an answer for another application: %s", to)
	}
	// One that someone asked for stays theirs also then.
	b, other := e.samlBrowser(), e.samlBrowser()
	if to, s := other.fetch(other.post(b.begin("/"))); to != "/?sign_in=sign_in_expired" || s != nil {
		t.Errorf("another's answer: %s", to)
	}
}

// A try shows what a provider sends, and why it would be refused, and signs nobody in.
func TestSAMLTry(t *testing.T) {
	e, a, p := samlEnv(t)
	body := map[string]any{"name": "Company", "kind": "saml", "enabled": false, "metadata_url": p.URL + "/metadata", "operator_groups": []string{"dcim-ops"}}
	a.do("POST", "/identity-providers", body).want(t, 201)
	a.do("GET", "/identity-providers/1/tries/nothing", nil).want(t, 404)
	b := e.samlBrowser()
	try := func() (reply, string) {
		t.Helper()
		r := a.do("POST", "/identity-providers/1/tries", nil).want(t, 201)
		token := r.body["try"].(string)
		if v := a.do("GET", "/identity-providers/1/tries/"+token, nil).want(t, 200); v.body["done"] != false {
			t.Errorf("%s", v.raw)
		}
		to := b.post(b.form(r.body["address"].(string)))
		if want := "/users/providers?" + (url.Values{"provider": {"1"}, "try": {token}}).Encode(); to != want {
			t.Errorf("it leads to %s, want %s", to, want)
		}
		return a.do("GET", "/identity-providers/1/tries/"+token, nil).want(t, 200), token
	}
	r, token := try()
	found, _ := r.body["found"].(map[string]any)
	if r.body["done"] != true || r.body["ok"] != false || found == nil || found["username"] != "kim" || found["role"] != "" || r.body["name_id"] != "k-1" || len(r.body["attributes"].([]any)) != 3 {
		t.Errorf("%s", r.raw)
	}
	// The settings are changed, and the same answer read with them.
	body["operator_groups"] = []string{"staff"}
	a.do("PUT", "/identity-providers/1", body, "If-Match", a.do("GET", "/identity-providers/1", nil).header.Get("ETag")).want(t, 200)
	if r := a.do("GET", "/identity-providers/1/tries/"+token, nil).want(t, 200); r.body["ok"] != true || r.body["found"].(map[string]any)["role"] != "operator" {
		t.Errorf("%s", r.raw)
	}
	// Nobody else can look at it, and nobody came of it.
	other := e.user(a, "second", "admin")
	other.do("GET", "/identity-providers/1/tries/"+token, nil).want(t, 404)
	if n := len(a.do("GET", "/users", nil).want(t, 200).body["items"].([]any)); n != 2 {
		t.Errorf("%d users", n)
	}
	// It cannot be fetched as a sign-in, nor its answer be sent as one.
	if to, s := b.fetch("/api/v1/auth/saml/finish?t=" + token); to != "/?sign_in=sign_in_expired" || s != nil {
		t.Errorf("a try as a sign-in: %s", to)
	}
	body["enabled"] = true
	a.do("PUT", "/identity-providers/1", body, "If-Match", a.do("GET", "/identity-providers/1", nil).header.Get("ETag")).want(t, 200)
	begun := a.do("POST", "/identity-providers/1/tries", nil).want(t, 201)
	form := b.form(begun.body["address"].(string))
	form.Del("RelayState")
	if to, s := b.fetch(b.post(form)); to != "/?sign_in=sign_in_expired" || s != nil {
		t.Errorf("the answer of a try as a sign-in: %s", to)
	}
	// What is wrong is said, as far as it is known.
	for name, tc := range map[string]struct {
		change func(*ssotest.Assertion)
		why    string
	}{
		"not signed":  {func(a *ssotest.Assertion) { a.Signed = []string{} }, "is signed"},
		"by another":  {func(a *ssotest.Assertion) { a.Signer = ssotest.NewSigner(t, "x", time.Hour) }, "none of the provider's certificates"},
		"refused":     {func(a *ssotest.Assertion) { a.Status = "urn:oasis:names:tc:SAML:2.0:status:RequestDenied" }, "RequestDenied"},
		"no username": {func(a *ssotest.Assertion) { a.Attributes = a.Attributes[1:] }, "user name"},
	} {
		who := kim()
		tc.change(&who)
		p.Person(who)
		if r, _ := try(); r.body["done"] != true || r.body["ok"] != false || !strings.Contains(fmt.Sprint(r.body["detail"]), tc.why) {
			t.Errorf("%s: %s", name, r.raw)
		}
	}
}

// What an admin can set, and what they are told is wrong.
func TestSAMLSettings(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.AllowThisHost = true
	a := e.setup()
	by := ssotest.NewSigner(t, "sso.example.com", time.Hour)
	body := func(change map[string]any) map[string]any {
		b := map[string]any{"name": "Company", "kind": "saml", "enabled": true, "issuer": "https://sso.example.com/idp", "sign_in_url": "https://sso.example.com/sso", "certificates": by.PEM()}
		for k, v := range change {
			b[k] = v
		}
		return b
	}
	// Without a public address dcimsum would be whatever a request says it is.
	a.do("POST", "/identity-providers", body(nil)).want(t, 409, "no_public_url")
	a.do("GET", "/saml", nil).want(t, 409, "no_public_url")
	e.client().do("GET", "/auth/saml/metadata", nil).want(t, 409, "no_public_url")
	e.srv.cfg.PublicURL = samlBase
	short := ssotest.NewSignerOf(t, "short", time.Hour, 1024)
	for field, change := range map[string]map[string]any{
		"issuer": {"issuer": " "}, "sign_in_url": {"sign_in_url": "javascript:alert(1)"}, "certificates": {"certificates": short.PEM()}, "metadata_url": {"metadata_url": "file:///etc/passwd"},
	} {
		r := a.do("POST", "/identity-providers", body(change)).want(t, 422)
		if f := r.body["fields"].([]any)[0].(map[string]any)["field"]; f != field {
			t.Errorf("%v: field %v, want %s", change, f, field)
		}
	}
	// The three values without any metadata, and the certificate as providers show it, without its frame.
	r := a.do("POST", "/identity-providers", body(map[string]any{"certificates": base64.StdEncoding.EncodeToString(by.Cert.Raw), "scopes": "openid", "bind_dn": "cn=x"})).want(t, 201)
	if r.body["certificates"] != by.PEM() || r.body["scopes"] != nil || r.body["bind_dn"] != nil || r.body["has_secret"] != false {
		t.Errorf("%s", r.raw)
	}
	at := fmt.Sprintf("/identity-providers/%v", r.body["id"])
	if v := a.do("POST", at+"/test", map[string]any{}).want(t, 200).body; v["ok"] != true {
		t.Errorf("%v", v)
	}

	p := ssotest.NewSAMLProvider(t)
	read := a.do("POST", "/saml/metadata", map[string]any{"url": p.URL + "/metadata"}).want(t, 200)
	file := a.do("POST", "/saml/metadata", map[string]any{"xml": p.Metadata()}).want(t, 200)
	if string(read.raw) != string(file.raw) || read.body["issuer"] != p.EntityID() || len(read.body["about"].(map[string]any)["certificates"].([]any)) != 1 {
		t.Errorf("%s\n%s", read.raw, file.raw)
	}
	a.do("POST", "/saml/metadata", map[string]any{"url": p.URL + "/nothing"}).want(t, 422, "unusable")
	a.do("POST", "/saml/metadata", map[string]any{"xml": "<html/>"}).want(t, 422, "unusable")
	a.do("POST", "/saml/metadata", map[string]any{}).want(t, 422, "required")

	// dcimsum's own key, and the next one after it.
	keys := func(r reply) []any { return r.body["keys"].([]any) }
	self := a.do("GET", "/saml", nil).want(t, 200)
	if self.body["entity_id"] != samlBase+"/api/v1/auth/saml/metadata" || self.body["answer_address"] != samlBase+"/api/v1/auth/saml/acs" || len(keys(self)) != 1 || keys(self)[0].(map[string]any)["in_use"] != true {
		t.Errorf("%s", self.raw)
	}
	first := fmt.Sprint(keys(self)[0].(map[string]any)["id"])
	a.do("DELETE", "/saml/keys/"+first, nil).want(t, 409, "in_use")
	two := a.do("POST", "/saml/keys", nil).want(t, 201)
	a.do("POST", "/saml/keys", nil).want(t, 409, "in_use")
	if strings.Contains(string(two.raw), "PRIVATE") || len(keys(two)) != 2 || keys(two)[1].(map[string]any)["in_use"] != false {
		t.Errorf("%s", two.raw)
	}
	if n := strings.Count(string(e.client().do("GET", "/auth/saml/metadata", nil).want(t, 200).raw), `use="signing"`); n != 2 {
		t.Errorf("%d certificates in the metadata", n)
	}
	a.do("DELETE", "/saml/keys/"+first, nil).want(t, 204)
	if left := a.do("GET", "/saml", nil).want(t, 200); len(keys(left)) != 1 || keys(left)[0].(map[string]any)["in_use"] != true || fmt.Sprint(keys(left)[0].(map[string]any)["id"]) == first {
		t.Errorf("%s", left.raw)
	}
}

// Of two servers that read the metadata at once the one that writes last changes nothing, and lets people in all the same.
func TestSAMLCertificateIsReadByAnotherServer(t *testing.T) {
	e, a, p := samlEnv(t)
	next := ssotest.NewSigner(t, "next", time.Hour)
	other := false
	tls := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if other {
			// The other server writes down what it read while this one still reads.
			if err := e.st.Write(t.Context(), func(tx *sql.Tx) error {
				_, err := tx.Exec("UPDATE identity_providers SET certificates = ?, metadata_at = ?, version = version + 1", next.PEM(), model.Now())
				return err
			}); err != nil {
				t.Error(err)
			}
		}
		_, _ = io.WriteString(w, p.Metadata())
	}))
	t.Cleanup(tls.Close)
	ca := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: tls.Certificate().Raw}))
	a.do("POST", "/identity-providers", map[string]any{"name": "Company", "kind": "saml", "enabled": true, "metadata_url": tls.URL, "ca": ca, "admin_groups": []string{"dcim-admins"}}).want(t, 201)
	p.Signers(next)
	if err := e.st.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE identity_providers SET metadata_at = ?", model.Millis(time.Now().Add(-time.Hour).UnixMilli()))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	other = true
	b := e.samlBrowser()
	if to := b.post(b.begin("/")); strings.Contains(to, "provider_failed") {
		t.Errorf("the first one is refused: %s", to)
	}
}

// On the morning of a new certificate everybody signs in at once: the metadata is read once, and nobody is refused.
func TestSAMLCertificateIsReplacedInACrowd(t *testing.T) {
	e, a, p := samlEnv(t)
	var reads atomic.Int32
	tls := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		time.Sleep(300 * time.Millisecond)
		_, _ = io.WriteString(w, p.Metadata())
	}))
	t.Cleanup(tls.Close)
	ca := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: tls.Certificate().Raw}))
	a.do("POST", "/identity-providers", map[string]any{"name": "Company", "kind": "saml", "enabled": true, "metadata_url": tls.URL, "ca": ca, "admin_groups": []string{"dcim-admins"}}).want(t, 201)
	p.Signers(ssotest.NewSigner(t, "next", time.Hour))
	if err := e.st.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE identity_providers SET metadata_at = ?", model.Millis(time.Now().Add(-time.Hour).UnixMilli()))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	reads.Store(0)
	browsers, forms := make([]*samlBrowser, 6), make([]url.Values, 6)
	for i := range browsers {
		browsers[i] = e.samlBrowser()
		forms[i] = browsers[i].begin("/")
	}
	to := make([]string, len(browsers))
	var all sync.WaitGroup
	for i := range browsers {
		all.Go(func() { to[i] = browsers[i].post(forms[i]) })
	}
	all.Wait()
	for i, at := range to {
		if strings.Contains(at, "provider_failed") {
			t.Errorf("browser %d is refused: %s", i, at)
		}
	}
	if n := reads.Load(); n != 1 {
		t.Errorf("the metadata was read %d times", n)
	}
}
