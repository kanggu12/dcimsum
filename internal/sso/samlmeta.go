package sso

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/crewjam/saml"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/outbound"
)

// SAMLMetadata is what the metadata of a SAML provider says that is of use here.
type SAMLMetadata struct {
	EntityID  string
	SignInURL string
	// Certificates are in PEM, one after the other.
	Certificates string
}

// ReadMetadata reads the metadata of a SAML provider.
func ReadMetadata(raw []byte, now time.Time) (*SAMLMetadata, error) {
	var root xml.Name
	// The same checks as for an answer: a document type and its entities are not read.
	err := plain(raw, func(depth int, t xml.Token) {
		if e, ok := t.(xml.StartElement); ok && depth == 0 {
			root = e.Name
		}
	})
	if err != nil {
		return nil, err
	}
	var entities []saml.EntityDescriptor
	switch root.Local {
	case "EntityDescriptor":
		entities = make([]saml.EntityDescriptor, 1)
		err = xml.Unmarshal(raw, &entities[0])
	case "EntitiesDescriptor":
		var all saml.EntitiesDescriptor
		if err = xml.Unmarshal(raw, &all); err == nil {
			entities = gather(&all)
		}
	default:
		return nil, errors.New("this is not the metadata of a SAML provider")
	}
	if err != nil {
		return nil, fmt.Errorf("the metadata cannot be read: %w", err)
	}
	var found *saml.EntityDescriptor
	n := 0
	for i := range entities {
		if len(entities[i].IDPSSODescriptors) > 0 {
			found, n = &entities[i], n+1
		}
	}
	switch {
	case n == 0:
		return nil, errors.New("this metadata has no identity provider in it; it may be that of an application")
	case n > 1:
		return nil, fmt.Errorf("this metadata has %d identity providers in it; the metadata of one is needed", n)
	case found.EntityID == "" || len(found.EntityID) > 1024:
		return nil, errors.New("the provider has no entity ID, or one that is too long")
	case !found.ValidUntil.IsZero() && !now.Before(found.ValidUntil):
		return nil, fmt.Errorf("this metadata was good until %s", found.ValidUntil.UTC().Format("2006-01-02 15:04 UTC"))
	}
	out := &SAMLMetadata{EntityID: found.EntityID}
	var certs strings.Builder
	seen := map[[32]byte]bool{}
	for _, d := range found.IDPSSODescriptors {
		for _, e := range d.SingleSignOnServices {
			if e.Binding == saml.HTTPRedirectBinding && out.SignInURL == "" {
				out.SignInURL = strings.TrimSpace(e.Location)
			}
		}
		for _, k := range d.KeyDescriptors {
			// One that does not say what it is for is for both uses.
			if k.Use != "" && k.Use != "signing" {
				continue
			}
			for _, c := range k.KeyInfo.X509Data.X509Certificates {
				cert, err := certificate(c.Data)
				if err != nil {
					return nil, fmt.Errorf("a certificate in the metadata: %w", err)
				}
				if sum := sha256.Sum256(cert.Raw); !seen[sum] {
					seen[sum] = true
					pem.Encode(&certs, &pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
				}
			}
		}
	}
	if out.SignInURL == "" {
		return nil, errors.New("the provider has no address to sign in at with the binding HTTP-Redirect")
	}
	if err := CheckSignIn(out.SignInURL); err != nil {
		return nil, err
	}
	if certs.Len() == 0 {
		return nil, errors.New("the provider has no certificate to sign with in its metadata")
	}
	if out.Certificates, err = CheckSigning(certs.String()); err != nil {
		return nil, err
	}
	return out, nil
}

// CheckSignIn says what is wrong with an address that people are sent to. A browser goes there and not this
// server, so that it may be anywhere, but a page of dcimsum opens it too: it is on the web, and no script.
func CheckSignIn(address string) error {
	if u, err := url.Parse(address); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return errors.New("the address to sign in at has to start with https:// or http:// and name a server")
	}
	return nil
}

// gather is every entity of a document that has several, which can be in groups in groups.
func gather(all *saml.EntitiesDescriptor) []saml.EntityDescriptor {
	out := all.EntityDescriptors
	for i := range all.EntitiesDescriptors {
		out = append(out, gather(&all.EntitiesDescriptors[i])...)
	}
	return out
}

// FetchMetadata reads the metadata of a SAML provider from its address. ca is what is trusted for the
// address beside the system's authorities.
func FetchMetadata(ctx context.Context, address, ca string, thisHost bool, now time.Time) (*SAMLMetadata, error) {
	if _, err := outbound.CheckURL(address, thisHost); err != nil {
		return nil, err
	}
	conf, err := outbound.Trust(ca, "")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*answerTime)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	res, err := (&http.Client{Transport: outbound.Transport(conf, thisHost), CheckRedirect: noRedirect}).Do(r)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			// The rest of it is the address, which whoever asked has.
			err = u.Err
		}
		return nil, err
	}
	defer res.Body.Close()
	if to := res.Header.Get("Location"); res.StatusCode >= 300 && res.StatusCode < 400 && to != "" {
		return nil, fmt.Errorf("the address leads on to %s", to)
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the server answered %s", res.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxAnswer {
		return nil, errors.New("the metadata is too long; that of one provider is needed")
	}
	return ReadMetadata(raw, now)
}

// About is what the settings of a SAML provider come to.
func About(f *model.IdentityProviderFields) *model.SAMLAbout {
	out := &model.SAMLAbout{Maker: maker(f.Issuer, f.SignInURL), Certificates: []model.SAMLCertificate{}}
	out.Names = firstNames[out.Maker]
	certs, _ := Certificates(f.Certificates)
	for _, c := range certs {
		sum := sha256.Sum256(c.Raw)
		out.Certificates = append(out.Certificates, model.SAMLCertificate{Subject: subject(c), SHA256: strings.ReplaceAll(fmt.Sprintf("% X", sum), " ", ":"),
			NotBefore: model.Millis(c.NotBefore.UnixMilli()), NotAfter: model.Millis(c.NotAfter.UnixMilli())})
	}
	return out
}

// subject is a certificate's name for people: the common name where it has one.
func subject(c *x509.Certificate) string {
	if c.Subject.CommonName != "" {
		return c.Subject.CommonName
	}
	return c.Subject.String()
}

// The products whose entity ID or address shows what they are.
const (
	keycloak   = "keycloak"
	entra      = "entra"
	okta       = "okta"
	adfs       = "adfs"
	shibboleth = "shibboleth"
	simplesaml = "simplesamlphp"
)

// maker tells which product a provider is, by the forms that each gives its addresses. It decides
// nothing but which attributes are looked for first.
func maker(entityID, signIn string) string {
	id, err := url.Parse(entityID)
	if err != nil {
		return ""
	}
	path := ""
	if at, err := url.Parse(signIn); err == nil {
		path = at.Path
	}
	host := strings.ToLower(id.Hostname())
	switch {
	case host == "sts.windows.net", host == "login.microsoftonline.com":
		return entra
	case host == "www.okta.com":
		return okta
	case strings.HasSuffix(strings.ToLower(id.Path), "/adfs/services/trust"):
		return adfs
	case strings.HasSuffix(path, "/protocol/saml") && strings.Contains(path, "/realms/"):
		return keycloak
	case strings.HasSuffix(id.Path, "/idp/shibboleth"), strings.Contains(path, "/idp/profile/SAML2/"):
		return shibboleth
	case strings.Contains(path, "/saml2/idp/") || strings.Contains(path, "/module.php/saml/idp/"):
		return simplesaml
	}
	return ""
}

// The names of the attributes that providers send. Those that are URNs are of LDAP attributes, as
// Shibboleth and the federations of universities have them; the addresses are of Microsoft's claims.
const (
	claims05 = "http://schemas.xmlsoap.org/ws/2005/05/identity/claims/"
	claims08 = "http://schemas.microsoft.com/ws/2008/06/identity/claims/"

	uidOID       = "urn:oid:0.9.2342.19200300.100.1.1"
	mailOID      = "urn:oid:0.9.2342.19200300.100.1.3"
	emailOID     = "urn:oid:1.2.840.113549.1.9.1"
	displayOID   = "urn:oid:2.16.840.1.113730.3.1.241"
	cnOID        = "urn:oid:2.5.4.3"
	surnameOID   = "urn:oid:2.5.4.4"
	givenNameOID = "urn:oid:2.5.4.42"
	principalOID = "urn:oid:1.3.6.1.4.1.5923.1.1.1.6"
	memberOID    = "urn:oid:1.3.6.1.4.1.5923.1.5.1.1"
)

// firstNames are the attributes that each product has by itself or in its own instructions.
var firstNames = map[string]model.SAMLNames{
	"":         {Username: "username", Name: "displayName", Email: "email", Groups: "groups"},
	keycloak:   {Username: NameID, Name: "displayName", Email: "email", Groups: "groups"},
	entra:      {Username: claims05 + "name", Name: "http://schemas.microsoft.com/identity/claims/displayname", Email: claims05 + "emailaddress", Groups: claims08 + "groups"},
	okta:       {Username: NameID, Name: "displayName", Email: "email", Groups: "groups"},
	adfs:       {Username: claims05 + "upn", Name: claims05 + "name", Email: claims05 + "emailaddress", Groups: "http://schemas.xmlsoap.org/claims/Group"},
	shibboleth: {Username: uidOID, Name: displayOID, Email: mailOID, Groups: memberOID},
	simplesaml: {Username: "uid", Name: "displayName", Email: "mail", Groups: "groups"},
}

// alsoNames are what is looked for after those, in this order: the first that is there counts.
var alsoNames = struct{ username, name, email, groups []string }{
	username: []string{"username", "uid", uidOID, claims05 + "upn", principalOID, NameID},
	name:     []string{"displayName", displayOID, "http://schemas.microsoft.com/identity/claims/displayname", "cn", cnOID, "name"},
	email:    []string{"email", "mail", mailOID, emailOID, claims05 + "emailaddress"},
	groups:   []string{"groups", "memberOf", "member", memberOID, claims08 + "groups", "http://schemas.xmlsoap.org/claims/Group", "Role"},
}

// A person's name in two parts, for providers that send no whole one.
var (
	givenNames = []string{"givenName", "firstName", givenNameOID, claims05 + "givenname"}
	surnames   = []string{"sn", "lastName", "surname", surnameOID, claims05 + "surname"}
)

// Person is who an answer is about: by the attributes that the provider's settings name, or where they
// name none by those that providers usually send. The mail address is the user name of people without
// another.
func (a *Answer) Person(f *model.IdentityProviderFields) (who *Identity, email string, err error) {
	first := firstNames[maker(f.Issuer, f.SignInURL)]
	who = &Identity{Name: short(a.first(f.NameClaim, first.Name, alsoNames.name, nil))}
	if who.Name == "" && f.NameClaim == "" {
		who.Name = short(a.first("", "", givenNames, nil) + " " + a.first("", "", surnames, nil))
	}
	if email = a.first(f.EmailClaim, first.Email, alsoNames.email, nil); email == "" && f.EmailClaim == "" && a.Format == emailID {
		email = a.Subject
	}
	if who.Username = a.first(f.UsernameClaim, first.Username, alsoNames.username, usable); who.Username == "" && f.UsernameClaim == "" && usable(email) {
		who.Username = email
	}
	who.Groups = a.values(f.GroupsClaim, first.Groups, alsoNames.groups)
	if !usable(who.Username) {
		return who, email, ErrNoName
	}
	// A transient identifier is another one at each sign-in, so the person is known by their user name.
	// The beginning keeps the two apart.
	if who.Subject = "id:" + a.Subject; a.Subject == "" || a.Format == transientID {
		who.Subject = "name:" + strings.ToLower(who.Username)
	}
	if len(who.Subject) > 255 {
		return who, email, errors.New("the identifier the provider gives the person is too long")
	}
	return who, email, nil
}

// values are the values of the attribute own, or where that is empty of the first of the others that has
// any.
func (a *Answer) values(own, first string, also []string) []string {
	names := append([]string{first}, also...)
	if own != "" {
		names = []string{own}
	}
	for _, n := range names {
		if v := a.named(n); len(v) > 0 {
			return v
		}
	}
	return nil
}

// first is the first value of what values would give. With fits, an attribute whose value does not fit
// is passed over.
func (a *Answer) first(own, first string, also []string, fits func(string) bool) string {
	names := append([]string{first}, also...)
	if own != "" {
		names, fits = []string{own}, nil
	}
	for _, n := range names {
		// An identifier that is made up for dcimsum is nobody's name, unless the settings say so.
		if n == NameID && own == "" && (a.Format == persistentID || a.Format == transientID) {
			continue
		}
		if v := a.named(n); len(v) > 0 && (fits == nil || fits(v[0])) {
			return v[0]
		}
	}
	return ""
}

// named are the values of the attributes of one name, which a provider can send in one piece or in
// several. Friendly names are for people and count for nothing here, as the standard has it.
func (a *Answer) named(name string) []string {
	if name == "" {
		return nil
	}
	if name == NameID && a.Subject != "" {
		return []string{a.Subject}
	}
	var out []string
	for _, v := range a.Attributes {
		if v.Name == name {
			out = append(out, v.Values...)
		}
	}
	return out[:min(len(out), maxGroups)]
}
