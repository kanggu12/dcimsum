package sso

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/outbound"
	"github.com/kanggu12/dcimsum/internal/sso/ssotest"
)

const people = "ou=people,dc=example,dc=com"

// directory has two people, two groups, and the account that looks them up.
func directory(t *testing.T) (*ssotest.Directory, *Directory) {
	t.Helper()
	d := ssotest.NewDirectory(t,
		ssotest.Entry{DN: "cn=reader,dc=example,dc=com", Password: "reader-pw"},
		ssotest.Entry{DN: "uid=kim," + people, Password: "kim-pw", Attrs: map[string][]string{"uid": {"kim"}, "displayName": {"Kim"},
			"objectGUID": {"\x01\x02\xff\x00"}, "memberOf": {"cn=dcim-admins,ou=groups,dc=example,dc=com"}}},
		ssotest.Entry{DN: "uid=lee," + people, Password: "lee-pw", Attrs: map[string][]string{"uid": {"lee"}, "cn": {"Lee"}, "entryUUID": {"8b1f"}}},
		ssotest.Entry{DN: "uid=two," + people, Attrs: map[string][]string{"uid": {"twin"}}},
		ssotest.Entry{DN: "uid=three," + people, Attrs: map[string][]string{"uid": {"twin"}}},
		ssotest.Entry{DN: "uid=odd," + people, Password: "odd-pw", Attrs: map[string][]string{"uid": {"odd one"}, "mail": {"odd"}}},
		ssotest.Entry{DN: "cn=watchers,ou=groups,dc=example,dc=com", Attrs: map[string][]string{"member": {"uid=lee," + people}}})
	return d, &Directory{Password: "reader-pw", ThisHost: true, Fields: &model.IdentityProviderFields{Kind: "ldap", Servers: model.Tags{d.Address}, Security: "none",
		BindDN: "cn=reader,dc=example,dc=com", BaseDN: people, GroupBaseDN: "ou=groups,dc=example,dc=com"}}
}

func TestDirectorySignIn(t *testing.T) {
	fake, d := directory(t)
	who, err := d.SignIn(t.Context(), "KIM", "kim-pw")
	if err != nil {
		t.Fatal(err)
	}
	if who.Username != "kim" || who.Name != "Kim" || who.Subject != "objectguid:0102ff00" || !slices.Equal(who.Groups, []string{"cn=dcim-admins,ou=groups,dc=example,dc=com"}) {
		t.Errorf("%+v", who)
	}
	// Groups that people do not name themselves are looked up.
	if who, err = d.SignIn(t.Context(), "lee", "lee-pw"); err != nil || who.Name != "Lee" || !slices.Equal(who.Groups, []string{"cn=watchers,ou=groups,dc=example,dc=com"}) {
		t.Errorf("%+v %v", who, err)
	}
	// An empty password is a sign-in as nobody, which directories say yes to.
	for _, tc := range [][2]string{{"kim", "wrong"}, {"kim", ""}, {"", "kim-pw"}, {"nobody", "kim-pw"}, {"*", "kim-pw"}} {
		if who, err := d.SignIn(t.Context(), tc[0], tc[1]); !errors.Is(err, ErrWrong) {
			t.Errorf("%q with %q: %+v %v", tc[0], tc[1], who, err)
		}
	}
	// What is typed is a value in the filter and no part of it.
	d.SignIn(t.Context(), "x)(uid=kim", "kim-pw")
	if f := fake.Filters(); !slices.Contains(f, `(uid=x\29\28uid=kim)`) {
		t.Errorf("filters: %q", f)
	}
	if _, err := d.SignIn(t.Context(), "twin", "x"); err == nil || errors.Is(err, ErrWrong) {
		t.Errorf("two people of one name: %v", err)
	}
	// A name that could not be typed here is not let in under it.
	d.Fields.UserFilter = "(mail={username})"
	if _, err := d.SignIn(t.Context(), "odd", "odd-pw"); !errors.Is(err, ErrNoName) {
		t.Errorf("an odd name: %v", err)
	}
}

func TestDirectoryServers(t *testing.T) {
	_, d := directory(t)
	// The first does not answer, the second does.
	d.Fields.Servers = model.Tags{"127.0.0.1:1", d.Fields.Servers[0]}
	if _, err := d.SignIn(t.Context(), "kim", "kim-pw"); err != nil {
		t.Error(err)
	}
	if _, err := d.Look(t.Context(), ""); err != nil {
		t.Error(err)
	}
	if who, err := d.Look(t.Context(), "kim"); err != nil || who.Username != "kim" {
		t.Errorf("%+v %v", who, err)
	}
	d.Password = "wrong"
	if _, err := d.SignIn(t.Context(), "kim", "kim-pw"); err == nil || errors.Is(err, ErrWrong) {
		t.Errorf("with the reader's password wrong: %v", err)
	}
	// On this host only where that is allowed.
	d.ThisHost = false
	if _, err := d.Look(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "nothing is sent there") {
		t.Error(err)
	}
	for in, want := range map[string]string{"dc1": "dc1 636", "dc1:389": "dc1 389", "[fd00::7]:636": "fd00::7 636", "fd00::7": "fd00::7 636", "dc1:": "", "ldaps://dc1": "", "": ""} {
		host, port, err := Server(in, "tls")
		if got := host + " " + port; (err == nil) != (want != "") || err == nil && got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
}

func TestRole(t *testing.T) {
	ldap := &model.IdentityProviderFields{Kind: "ldap", DefaultRole: "none", AdminGroups: model.Tags{"CN=DCIM Admins,OU=Groups,DC=example,DC=com"}, OperatorGroups: model.Tags{"dcim-ops"}, ViewerGroups: model.Tags{"staff"}}
	oidc := &model.IdentityProviderFields{Kind: "oidc", DefaultRole: "viewer", AdminGroups: model.Tags{"dcim-admins"}, OperatorGroups: model.Tags{"/teams/ops"}}
	for _, tc := range []struct {
		p      *model.IdentityProviderFields
		groups []string
		want   string
	}{
		{ldap, []string{"cn=staff,ou=groups,dc=example,dc=com", "cn=dcim admins, ou=groups, dc=example, dc=com"}, "admin"},
		{ldap, []string{"cn=DCIM Admins,ou=other,dc=example,dc=com"}, ""},
		{ldap, []string{"cn=DCIM-Ops,ou=anywhere,dc=example,dc=com", "cn=staff,dc=example,dc=com"}, "operator"},
		{ldap, []string{"cn=x,cn=staff,dc=example,dc=com"}, ""},
		{ldap, nil, ""},
		{oidc, []string{"/dcim-admins"}, "admin"},
		{oidc, []string{"teams/ops"}, "operator"},
		{oidc, []string{"DCIM-Admins", "ops"}, "viewer"},
	} {
		if got := Role(tc.p, tc.groups); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.groups, got, tc.want)
		}
	}
}

// back is what a browser would bring back from the provider.
func back(t *testing.T, p *ssotest.Provider, address string) (code, issuer string) {
	t.Helper()
	c := p.Client()
	c.CheckRedirect = noRedirect
	res, err := c.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	u, err := res.Location()
	if err != nil {
		t.Fatal(err)
	}
	return u.Query().Get("code"), u.Query().Get("iss")
}

func TestOpenID(t *testing.T) {
	fake := ssotest.NewProvider(t)
	f := &model.IdentityProviderFields{Kind: "oidc", Issuer: fake.URL, ClientID: "dcimsum"}
	p, err := NewOpenID(t.Context(), f, "client-secret", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Try(t.Context()); err != nil {
		t.Error(err)
	}
	try := &Try{State: "s", Nonce: "n", Verifier: strings.Repeat("v", 43), Redirect: "http://dcimsum.test/back"}
	finish := func() (*Identity, error) {
		code, iss := back(t, fake, p.Address(try))
		return p.Finish(t.Context(), try, code, iss)
	}
	fake.Person(map[string]any{"sub": "u1", "preferred_username": "kim", "name": "Kim", "groups": []string{"/ops", "staff"}}, nil)
	who, err := finish()
	if err != nil || who.Subject != "u1" || who.Username != "kim" || who.Name != "Kim" || !slices.Equal(who.Groups, []string{"/ops", "staff"}) {
		t.Errorf("%+v %v", who, err)
	}
	// Claims inside others, with dots in their own names, and an address for a name.
	f.GroupsClaim = "realm_access.roles"
	fake.Person(map[string]any{"sub": "u1", "email": "kim@example.com", "realm_access": map[string]any{"roles": []any{"admin", 7}}}, nil)
	if who, err = finish(); err != nil || who.Username != "kim@example.com" || !slices.Equal(who.Groups, []string{"admin"}) {
		t.Errorf("%+v %v", who, err)
	}
	f.GroupsClaim = "https://example.com/groups"
	fake.Person(map[string]any{"sub": "u1", "preferred_username": "kim"}, map[string]any{"sub": "u1", "https://example.com/groups": "one"})
	if who, err = finish(); err != nil || !slices.Equal(who.Groups, []string{"one"}) {
		t.Errorf("asked for the rest: %+v %v", who, err)
	}
	// What it tells of someone else is not taken.
	fake.Person(map[string]any{"sub": "u1", "preferred_username": "kim"}, map[string]any{"sub": "u2", "https://example.com/groups": "admins"})
	if who, err = finish(); err != nil || len(who.Groups) != 0 {
		t.Errorf("someone else's groups: %+v %v", who, err)
	}
	fake.Person(map[string]any{"sub": "u1", "preferred_username": "kim lee"}, nil)
	if _, err = finish(); !errors.Is(err, ErrNoName) {
		t.Errorf("a name with a space: %v", err)
	}

	// Tokens that must not be taken.
	fake.Person(map[string]any{"sub": "u1", "preferred_username": "kim"}, nil)
	for what, forge := range map[string]func(map[string]any){
		"for another client":  func(c map[string]any) { c["aud"] = "other" },
		"of another issuer":   func(c map[string]any) { c["iss"] = "https://evil.example" },
		"too old":             func(c map[string]any) { c["exp"] = time.Now().Add(-time.Hour).Unix() },
		"for another sign-in": func(c map[string]any) { c["nonce"] = "other" },
	} {
		fake.Forge(forge, false)
		if who, err := finish(); err == nil {
			t.Errorf("a token %s is taken: %+v", what, who)
		}
	}
	fake.Forge(nil, true)
	if who, err := finish(); err == nil {
		t.Errorf("a token signed with another key is taken: %+v", who)
	}
	fake.Forge(nil, false)
	// A code is good once, with the verifier it was asked with, and from the provider asked.
	code, iss := back(t, fake, p.Address(try))
	if _, err := p.Finish(t.Context(), try, code, "https://evil.example"); err == nil {
		t.Error("a code from another provider is taken")
	}
	other := *try
	other.Verifier = strings.Repeat("w", 43)
	if _, err := p.Finish(t.Context(), &other, code, iss); err == nil {
		t.Error("a code is taken with another verifier")
	}
}

func TestOpenIDNotThere(t *testing.T) {
	fake := ssotest.NewProvider(t)
	for _, f := range []*model.IdentityProviderFields{
		{Kind: "oidc", Issuer: fake.URL + "/realms/none", ClientID: "dcimsum"},
		{Kind: "oidc", Issuer: fake.URL + "/", ClientID: "dcimsum"},
		{Kind: "oidc", Issuer: fake.URL, ClientID: "dcimsum", CA: "not a certificate"},
	} {
		if _, err := NewOpenID(t.Context(), f, "", true); err == nil {
			t.Errorf("%+v is read", f)
		}
	}
	if _, err := NewOpenID(t.Context(), &model.IdentityProviderFields{Issuer: fake.URL}, "", false); err == nil || !strings.Contains(err.Error(), "nothing is sent there") {
		t.Errorf("on this host: %v", err)
	}
}

// A server's certificate is in order when it is for its name and from an authority that is trusted,
// or when it is the very one that was given.
func TestDirectoryCertificate(t *testing.T) {
	certificate := func(name string, parent *tls.Certificate, ca bool) tls.Certificate {
		t.Helper()
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		c := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: ca, BasicConstraintsValid: true}
		if name != "" && !ca {
			c.DNSNames = []string{name}
		}
		by, sign := c, any(key)
		if parent != nil {
			by, _ = x509.ParseCertificate(parent.Certificate[0])
			sign = parent.PrivateKey
		}
		raw, err := x509.CreateCertificate(rand.Reader, c, by, &key.PublicKey, sign)
		if err != nil {
			t.Fatal(err)
		}
		return tls.Certificate{Certificate: [][]byte{raw}, PrivateKey: key}
	}
	text := func(c tls.Certificate) string {
		return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Certificate[0]}))
	}
	ca := certificate("authority", nil, true)
	good, nameless, other := certificate("dc1.example.com", &ca, false), certificate("", nil, false), certificate("", nil, false)
	for what, tc := range map[string]struct {
		shown   tls.Certificate
		trusted string
		ok      bool
	}{
		"from the authority":             {good, text(ca), true},
		"from one nobody knows":          {good, "", false},
		"for another name":               {certificate("dc2.example.com", &ca, false), text(ca), false},
		"the server's own":               {nameless, text(ca) + text(nameless), true},
		"another than the server's own":  {other, text(nameless), false},
		"its own with no name, unpinned": {certificate("", &ca, false), text(ca), false},
	} {
		conf, err := outbound.Trust(tc.trusted, "dc1.example.com")
		if err != nil {
			t.Fatal(err)
		}
		l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{tc.shown}})
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			if c, err := l.Accept(); err == nil {
				c.(*tls.Conn).Handshake()
				c.Close()
			}
		}()
		c, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		err = tls.Client(c, outbound.Pinned(conf, tc.trusted, "dc1.example.com")).HandshakeContext(t.Context())
		c.Close()
		l.Close()
		if (err == nil) != tc.ok {
			t.Errorf("a certificate %s: %v", what, err)
		}
	}
}

func TestCheckFilter(t *testing.T) {
	for in, ok := range map[string]bool{"": true, "(&(objectClass=person)(uid={username}))": true, "(uid=kim)": false, "(uid={username}": false, "uid={username}": false} {
		if err := CheckFilter(in, "{username}"); (err == nil) != ok {
			t.Errorf("%q: %v", in, err)
		}
	}
}
