// Package sso asks an identity provider who someone is: an OpenID Connect provider such as
// Keycloak or Entra ID, or a directory over LDAP such as Active Directory. It says who the person
// is and which groups they are in; the API makes a user and a session of that.
package sso

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Identity is a person as their provider knows them.
type Identity struct {
	// Subject is what the provider calls the person, which stays when they change their name.
	Subject  string
	Username string
	// Name is the person's name for people, empty when the provider says none.
	Name   string
	Groups []string
}

var (
	// ErrWrong is a wrong user name or password; it does not say which.
	ErrWrong = errors.New("the user name or password is wrong")
	// ErrNoName is a person whose provider says no user name, or one that cannot be used here.
	ErrNoName = errors.New("the provider gives no user name that can be used here")
)

// Limits on what a provider may take and send.
const (
	// answerTime is how long one server of a provider has for its answers.
	answerTime = 10 * time.Second
	// maxAnswer is the most read of one answer: a discovery document, keys, a token, a directory's
	// entry with its groups.
	maxAnswer = 4 << 20
	// maxGroups is how many groups of one person are looked at.
	maxGroups = 5000
)

// tlsConfig trusts the system's authorities, and those of ca in PEM beside them.
func tlsConfig(ca, name string) (*tls.Config, error) {
	c := &tls.Config{ServerName: name, MinVersion: tls.VersionTLS12}
	if ca == "" {
		return c, nil
	}
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM([]byte(ca)) {
		return nil, errors.New("there is no certificate in PEM in what is to be trusted")
	}
	c.RootCAs = pool
	return c, nil
}

// pinned is c for one server, whose own certificate may be what is trusted: domain controllers have
// often made theirs by themselves, with no name in it that a certificate is checked by. One that is
// not exactly among those of ca has to be in order as any other.
func pinned(c *tls.Config, ca, host string) *tls.Config {
	var own [][]byte
	for rest := []byte(ca); ; {
		var b *pem.Block
		if b, rest = pem.Decode(rest); b == nil {
			break
		}
		own = append(own, b.Bytes)
	}
	// What the library would check is checked below.
	c.InsecureSkipVerify = true
	c.VerifyConnection = func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 {
			return errors.New("the server shows no certificate")
		}
		leaf := cs.PeerCertificates[0]
		if slices.ContainsFunc(own, func(b []byte) bool { return bytes.Equal(b, leaf.Raw) }) {
			return nil
		}
		between := x509.NewCertPool()
		for _, v := range cs.PeerCertificates[1:] {
			between.AddCert(v)
		}
		if _, err := leaf.Verify(x509.VerifyOptions{DNSName: host, Roots: c.RootCAs, Intermediates: between}); err != nil {
			return &tls.CertificateVerificationError{UnverifiedCertificates: cs.PeerCertificates, Err: err}
		}
		return nil
	}
	return c
}

// CheckCA says whether ca has certificates in PEM; empty is fine.
func CheckCA(ca string) error {
	_, err := tlsConfig(ca, "")
	return err
}

// Role is the role a provider's rules give to someone in groups: the highest that one of them
// has, or else the default. It is empty for someone who is not let in.
func Role(p *model.IdentityProviderFields, groups []string) string {
	for _, r := range []struct {
		role   string
		groups model.Tags
	}{{"admin", p.AdminGroups}, {"operator", p.OperatorGroups}, {"viewer", p.ViewerGroups}} {
		for _, want := range r.groups {
			for _, g := range groups {
				if sameGroup(p.Kind, want, g) {
					return r.role
				}
			}
		}
	}
	if p.DefaultRole == "none" {
		return ""
	}
	return p.DefaultRole
}

// sameGroup is whether the group an admin wrote down is the one the provider names. A directory
// names them by their whole path (cn=dcim,ou=groups,dc=example,dc=com): that can be written down,
// or only the group's own name. Keycloak puts a slash before the name when it gives the path.
func sameGroup(kind, want, got string) bool {
	want = strings.TrimSpace(want)
	if want == "" {
		return false
	}
	if kind != "ldap" {
		return want == got || strings.TrimPrefix(want, "/") == strings.TrimPrefix(got, "/")
	}
	dn, err := ldap.ParseDN(got)
	if err != nil || len(dn.RDNs) == 0 {
		return strings.EqualFold(want, got)
	}
	if strings.Contains(want, "=") {
		w, err := ldap.ParseDN(want)
		return err == nil && w.EqualFold(dn)
	}
	own := dn.RDNs[0].Attributes
	return len(own) > 0 && strings.EqualFold(want, own[0].Value)
}

// usable is whether a name can be a user name here: the letters of names that are typed in here
// and no others, so that it looks like what it is wherever it is shown.
func usable(name string) bool {
	if name == "" || len(name) > 100 {
		return false
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._@-", r)) {
			return false
		}
	}
	return true
}

// short cuts a person's name to what is kept of it, at a letter's end.
func short(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 100 {
		return string(r[:100])
	}
	return s
}
