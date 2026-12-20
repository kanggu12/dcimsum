package api

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/sso/ssotest"
)

// A directory's people sign in with the fields of everyone else, are users from then on, and have
// the role of their groups each time.
func TestSignInWithADirectory(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.AllowThisHost = true
	a := e.setup()
	const people, groups = "ou=people,dc=example,dc=com", ",ou=groups,dc=example,dc=com"
	person := func(name, pw string, in ...string) ssotest.Entry {
		return ssotest.Entry{DN: "uid=" + name + "," + people, Password: pw, Attrs: map[string][]string{"uid": {name}, "entryUUID": {"id-" + name}, "displayName": {strings.ToUpper(name)}, "memberOf": in}}
	}
	d := ssotest.NewDirectory(t, ssotest.Entry{DN: "cn=reader,dc=example,dc=com", Password: "reader-pw"},
		person("kim", "kim-pw", "cn=ops"+groups), person("lee", "lee-pw", "cn=sales"+groups), person("admin", "directory-pw", "cn=ops"+groups))
	body := func(change map[string]any) map[string]any {
		b := map[string]any{"name": "Office", "kind": "ldap", "enabled": true, "servers": []string{d.Address}, "security": "none",
			"bind_dn": "cn=reader,dc=example,dc=com", "base_dn": people, "operator_groups": []string{"ops"}, "secret": "reader-pw"}
		for k, v := range change {
			b[k] = v
		}
		return b
	}
	for field, change := range map[string]map[string]any{
		"servers": {"servers": []string{"ldap://dc1"}}, "base_dn": {"base_dn": "people"}, "user_filter": {"user_filter": "(uid=kim)"}, "group_filter": {"group_filter": "("},
		"secret": {"secret": ""}, "bind_dn": {"bind_dn": ""}, "ca": {"ca": "no certificate"},
	} {
		r := a.do("POST", "/identity-providers", body(change)).want(t, 422)
		if f := r.body["fields"].([]any)[0].(map[string]any)["field"]; f != field {
			t.Errorf("%v: field %v, want %s", change, f, field)
		}
	}
	r := a.do("POST", "/identity-providers", body(nil)).want(t, 201)
	if strings.Contains(string(r.raw), "reader-pw") || r.body["has_secret"] != true {
		t.Errorf("%s", r.raw)
	}
	test := func(name string) map[string]any {
		return a.do("POST", "/identity-providers/1/test", map[string]any{"username": name}).want(t, 200).body
	}
	if v := test("kim"); v["ok"] != true || v["found"].(map[string]any)["role"] != "operator" {
		t.Errorf("%v", v)
	}
	if v := test("lee"); v["ok"] != true || v["found"].(map[string]any)["role"] != "" {
		t.Errorf("%v", v)
	}
	if v := test("nobody"); v["ok"] != false || v["detail"] == "" {
		t.Errorf("%v", v)
	}

	login := func(name, pw string) reply {
		return e.client().do("POST", "/auth/login", map[string]any{"username": name, "password": pw})
	}
	r = login("kim", "kim-pw").want(t, 200)
	if u := r.body["user"].(map[string]any); r.body["role"] != "operator" || u["display_name"] != "KIM" || u["provider_id"] != 1.0 {
		t.Errorf("%s", r.raw)
	}
	login("kim", "wrong").want(t, 401, "bad_login")
	login("lee", "lee-pw").want(t, 403, "no_role")
	// The admin with a password here stays the one behind that name.
	login("admin", "directory-pw").want(t, 401, "bad_login")
	e.client().do("POST", "/auth/login", map[string]any{"username": "admin", "password": "correct horse battery"}).want(t, 200)

	// What the directory says of them is not changed here, and they have no password here.
	kim := e.client()
	kim.csrf = kim.do("POST", "/auth/login", map[string]any{"username": "kim", "password": "kim-pw"}).want(t, 200).body["csrf"].(string)
	id := fmt.Sprint(int(r.body["user"].(map[string]any)["id"].(float64)))
	tag := a.do("GET", "/users/"+id, nil).header.Get("ETag")
	a.do("PUT", "/users/"+id, map[string]any{"display_name": "KIM", "role": "admin", "disabled": false}, "If-Match", tag).want(t, 409, "from_provider")
	a.do("PUT", "/users/"+id+"/password", map[string]any{"password": "a long password"}).want(t, 409, "from_provider")
	kim.do("PUT", "/auth/password", map[string]any{"current": "kim-pw", "new": "a long password"}).want(t, 409, "from_provider")
	token := e.tokenOf(kim, "operator")
	token.do("GET", "/auth/me", nil).want(t, 200)

	// In a group of another role they have that one from the next sign-in on, and in none they are
	// not let in: their sessions and tokens end.
	up := func(change map[string]any) {
		t.Helper()
		b := body(change)
		delete(b, "secret")
		a.do("PUT", "/identity-providers/1", b, "If-Match", a.do("GET", "/identity-providers/1", nil).header.Get("ETag")).want(t, 200)
	}
	up(map[string]any{"viewer_groups": []string{"ops"}, "operator_groups": []string{}})
	kim.do("GET", "/auth/me", nil).want(t, 401)
	if r = login("kim", "kim-pw").want(t, 200); r.body["role"] != "viewer" {
		t.Errorf("%s", r.raw)
	}
	if r := token.do("GET", "/auth/me", nil).want(t, 200); r.body["role"] != "viewer" {
		t.Errorf("the token's role: %s", r.raw)
	}
	up(map[string]any{"operator_groups": []string{"others"}})
	login("kim", "kim-pw").want(t, 403, "no_role")
	token.do("GET", "/auth/me", nil).want(t, 401)

	// Disabled here, they are not let in whatever the directory says.
	up(nil)
	tag = a.do("GET", "/users/"+id, nil).header.Get("ETag")
	a.do("PUT", "/users/"+id, map[string]any{"display_name": "KIM", "role": "viewer", "disabled": true}, "If-Match", tag).want(t, 200)
	login("kim", "kim-pw").want(t, 403, "disabled")

	// The password goes nowhere else: another server has to be given it again.
	b := body(map[string]any{"servers": []string{"198.51.100.9"}})
	delete(b, "secret")
	a.do("PUT", "/identity-providers/1", b, "If-Match", a.do("GET", "/identity-providers/1", nil).header.Get("ETag")).want(t, 422, "required")
	// One that does not answer is not a wrong password, and the others sign in.
	a.do("PUT", "/identity-providers/1", body(map[string]any{"servers": []string{"127.0.0.1:1"}}), "If-Match", a.do("GET", "/identity-providers/1", nil).header.Get("ETag")).want(t, 200)
	login("somebody", "x").want(t, 502, "provider_failed")
	login("admin", "correct horse battery").want(t, 200)
	// Deleted, its users are gone.
	a.do("DELETE", "/identity-providers/1", nil, "If-Match", a.do("GET", "/identity-providers/1", nil).header.Get("ETag")).want(t, 204)
	a.do("GET", "/users/"+id, nil).want(t, 404)
	login("kim", "kim-pw").want(t, 401, "bad_login")
}

// browser goes the way of a sign-in with an OpenID Connect provider and returns the last answer.
type browser struct {
	e   *env
	try *http.Cookie
}

func (b *browser) get(address string, cookies ...*http.Cookie) *http.Response {
	b.e.t.Helper()
	req, _ := http.NewRequest("GET", address, nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if err != nil {
		b.e.t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		raw, _ := io.ReadAll(res.Body)
		b.e.t.Errorf("%s: %s", res.Status, raw)
	}
	return res
}

// start goes to the provider and gives the address it sends the browser back to.
func (b *browser) start(next string) *url.URL {
	b.e.t.Helper()
	res := b.get(b.e.ts.URL + "/auth/oidc/1/start?next=" + url.QueryEscape(next))
	for _, c := range res.Cookies() {
		if c.Name == tryCookie {
			b.try = c
		}
	}
	if to := res.Header.Get("Location"); !strings.HasPrefix(to, "http") {
		b.e.t.Fatalf("with %q it leads to %q (%s)", next, to, res.Status)
	}
	there := b.get(res.Header.Get("Location"))
	u, err := there.Location()
	if err != nil {
		b.e.t.Fatal(err)
	}
	return u
}

// back comes back, and says where to and with which session.
func (b *browser) back(u *url.URL) (to string, session *http.Cookie) {
	b.e.t.Helper()
	res := b.get(b.e.ts.URL+"/auth/oidc/callback?"+u.RawQuery, b.try)
	for _, c := range res.Cookies() {
		if c.Name == SessionCookie && c.Value != "" {
			session = c
		}
	}
	return res.Header.Get("Location"), session
}

func TestSignInWithOpenID(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.AllowThisHost = true
	a := e.setup()
	p := ssotest.NewProvider(t)
	body := map[string]any{"name": "Company", "kind": "oidc", "enabled": true, "issuer": p.URL, "client_id": p.ClientID, "secret": p.ClientSecret, "admin_groups": []string{"dcim-admins"}}
	a.do("POST", "/identity-providers", body).want(t, 201)
	if v := a.do("POST", "/identity-providers/1/test", map[string]any{}).want(t, 200).body; v["ok"] != true {
		t.Errorf("%v", v)
	}
	if v := e.client().do("GET", "/info", nil).want(t, 200).body["sign_in"].([]any); len(v) != 1 || v[0].(map[string]any)["name"] != "Company" {
		t.Errorf("%v", v)
	}
	b := &browser{e: e}
	p.Person(map[string]any{"sub": "u1", "preferred_username": "kim", "groups": []string{"/dcim-admins"}}, nil)
	u := b.start("/racks/3?tab=power")
	if u.Path != "/api/v1/auth/oidc/callback" || !b.try.HttpOnly || b.try.SameSite != http.SameSiteLaxMode || b.try.Path != tryPath {
		t.Errorf("%s, %+v", u, b.try)
	}
	to, session := b.back(u)
	if to != "/racks/3?tab=power" || session == nil {
		t.Fatalf("%s %v", to, session)
	}
	me := e.client().do("GET", "/auth/me", nil, "Cookie", session.Name+"="+session.Value).want(t, 200)
	if me.body["role"] != "admin" || me.body["user"].(map[string]any)["username"] != "kim" {
		t.Errorf("%s", me.raw)
	}
	// A code is good once, and only in the browser that asked.
	if to, session := b.back(u); to != "/?sign_in=provider_failed" || session != nil {
		t.Errorf("the code again: %s", to)
	}
	u = b.start("/")
	b.try = nil
	other := &browser{e: e, try: &http.Cookie{Name: tryCookie, Value: "x"}}
	if to, session := other.back(u); to != "/?sign_in=sign_in_expired" || session != nil {
		t.Errorf("in another browser: %s", to)
	}
	mine := &browser{e: e}
	mine.start("/")
	if to, session := mine.back(u); to != "/?sign_in=sign_in_expired" || session != nil {
		t.Errorf("with another's answer: %s", to)
	}
	// Back to pages of this installation only.
	for _, next := range []string{"https://evil.example/", "//evil.example", "/\\evil.example", "/api/v1/backups", "javascript:alert(1)", ""} {
		if to, session := b.back(b.start(next)); to != "/" || session == nil {
			t.Errorf("%q leads to %s", next, to)
		}
	}
	for _, tc := range []struct {
		person map[string]any
		want   string
	}{
		{map[string]any{"sub": "u2", "preferred_username": "lee", "groups": []string{"sales"}}, "no_role"},
		// Another person of a name that is taken does not become the one who has it.
		{map[string]any{"sub": "u3", "preferred_username": "admin", "groups": []string{"dcim-admins"}}, "name_taken"},
		{map[string]any{"sub": "u4", "preferred_username": "KIM", "groups": []string{"dcim-admins"}}, "name_taken"},
		{map[string]any{"sub": "u5", "groups": []string{"dcim-admins"}}, "no_name"},
	} {
		p.Person(tc.person, nil)
		if to, session := b.back(b.start("/")); to != "/?sign_in="+tc.want || session != nil {
			t.Errorf("%v: %s", tc.person, to)
		}
	}
	// Renamed at the provider, the person is the same user.
	p.Person(map[string]any{"sub": "u1", "preferred_username": "kim.j", "name": "J. Kim", "groups": []string{"dcim-admins"}}, nil)
	if _, session = b.back(b.start("/")); session == nil {
		t.Fatal("renamed, not let in")
	}
	who := e.client().do("GET", "/auth/me", nil, "Cookie", session.Name+"="+session.Value).want(t, 200).body["user"].(map[string]any)
	if who["username"] != "kim.j" || who["display_name"] != "J. Kim" || who["id"] != me.body["user"].(map[string]any)["id"] {
		t.Errorf("%v", who)
	}
	// An admin of the provider is none of those who can sign in with a password: the last of them
	// stays.
	tag := a.do("GET", "/users/1", nil).header.Get("ETag")
	a.do("PUT", "/users/1", map[string]any{"display_name": "", "role": "viewer", "disabled": false}, "If-Match", tag).want(t, 409, "last_admin")
	// A day after the sign-in the session is over, used or not.
	setSessions(t, e, "created_at", time.Now().Add(-25*time.Hour))
	e.client().do("GET", "/auth/me", nil, "Cookie", session.Name+"="+session.Value).want(t, 401)
	a.do("GET", "/auth/me", nil).want(t, 200)
	// Turned off, it has no button and nobody signs in with it.
	body["enabled"] = false
	a.do("PUT", "/identity-providers/1", body, "If-Match", a.do("GET", "/identity-providers/1", nil).header.Get("ETag")).want(t, 200)
	if to := b.get(e.ts.URL + "/auth/oidc/1/start").Header.Get("Location"); to != "/?sign_in=provider_failed" {
		t.Error(to)
	}
	if v := e.client().do("GET", "/info", nil).want(t, 200).body["sign_in"].([]any); len(v) != 0 {
		t.Errorf("%v", v)
	}
	if n := strings.Count(string(a.do("GET", "/audit?limit=200", nil).want(t, 200).raw), "(Company)"); n < 5 {
		t.Errorf("%d sign-ins and changes in the audit log", n)
	}
}
