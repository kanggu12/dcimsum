package sso

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/crewjam/saml/xmlenc"
	dsig "github.com/russellhaering/goxmldsig"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/sso/ssotest"
)

const (
	samlBase = "https://dcim.example.com"
	samlID   = samlBase + "/api/v1/auth/saml/metadata"
	samlACS  = samlBase + "/api/v1/auth/saml/acs"
	idpID    = "https://sso.example.com/idp"
	asked    = "id-1"
)

// samlSide is dcimsum and one provider, whose key signs what a test sends.
type samlSide struct {
	t      *testing.T
	here   Here
	signer *ssotest.Signer
	fields *model.IdentityProviderFields
}

func newSAMLSide(t *testing.T) *samlSide {
	t.Helper()
	cert, private, err := NewSAMLKey(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	key, err := OpenSAMLKey(cert, private)
	if err != nil {
		t.Fatal(err)
	}
	by := ssotest.NewSigner(t, "sso.example.com", time.Hour)
	return &samlSide{t: t, here: Here{Base: samlBase, Keys: []SAMLKey{key}}, signer: by,
		fields: &model.IdentityProviderFields{Kind: "saml", Issuer: idpID, SignInURL: "https://sso.example.com/sso", Certificates: by.PEM()}}
}

// good is an answer that is taken: signed, for dcimsum, to the request asked.
func (s *samlSide) good(change func(*ssotest.Assertion)) string {
	s.t.Helper()
	now := time.Now()
	a := &ssotest.Assertion{Issuer: idpID, Audience: samlID, Recipient: samlACS, Destination: samlACS, InResponseTo: asked, NameID: "kim",
		Attributes: []ssotest.Attribute{{Name: "groups", Values: []string{"dcim-admins", "staff"}}},
		Issued:     now, From: now.Add(-time.Minute), Until: now.Add(5 * time.Minute), Signed: []string{"Assertion"}, Signer: s.signer}
	if change != nil {
		change(a)
	}
	return a.XML(s.t)
}

func (s *samlSide) read(answer string) (*Answer, error) {
	s.t.Helper()
	p, err := s.here.Provider(s.fields)
	if err != nil {
		s.t.Fatal(err)
	}
	o, err := Open(ssotest.Posted(answer))
	if err != nil {
		return nil, err
	}
	return p.Read(o)
}

func TestSAMLAnswer(t *testing.T) {
	s := newSAMLSide(t)
	for name, change := range map[string]func(*ssotest.Assertion){
		"the assertion signed": nil,
		"the answer signed":    func(a *ssotest.Assertion) { a.Signed = []string{"Response"} },
		"both signed":          func(a *ssotest.Assertion) { a.Signed = []string{"Response", "Assertion"} },
		"SHA-512":              func(a *ssotest.Assertion) { a.Method = dsig.RSASHA512SignatureMethod },
		"encrypted":            func(a *ssotest.Assertion) { a.EncryptTo = s.here.Keys[0].Certificate },
		"encrypted with AES-128 and signed outside": func(a *ssotest.Assertion) {
			a.EncryptTo, a.Cipher, a.Signed = s.here.Keys[0].Certificate, xmlenc.AES128GCM, []string{"Response"}
		},
		"encrypted with AES-CBC in a signed answer": func(a *ssotest.Assertion) {
			a.EncryptTo, a.Cipher, a.Signed = s.here.Keys[0].Certificate, xmlenc.AES128CBC, []string{"Response", "Assertion"}
		},
		"a clock a minute ahead": func(a *ssotest.Assertion) {
			a.Issued, a.From = a.Issued.Add(time.Minute), a.Issued.Add(time.Minute)
		},
		"a clock a minute behind": func(a *ssotest.Assertion) { a.Issued, a.Until = a.Issued.Add(-time.Minute), a.Issued.Add(-time.Minute) },
	} {
		a, err := s.read(s.good(change))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		who, _, err := a.Person(s.fields)
		if err != nil || who.Username != "kim" || who.Subject != "id:kim" || !slices.Equal(who.Groups, []string{"dcim-admins", "staff"}) || a.Request != asked || a.ID == "" || a.Until.Before(time.Now()) {
			t.Errorf("%s: %+v, %+v, %v", name, a, who, err)
		}
	}
	// Broken into lines, as some providers send it.
	text := ssotest.Posted(s.good(nil))
	if _, err := Open(text[:76] + "\r\n" + text[76:]); err != nil {
		t.Error(err)
	}
}

// Each of these is an answer that someone could send who is not the person in it, or a second time, or
// that is for another application. What is tested is that nothing of it is taken, and why.
func TestSAMLRefusals(t *testing.T) {
	s := newSAMLSide(t)
	other := ssotest.NewSigner(t, "sso.example.com", time.Hour)
	for name, tc := range map[string]struct {
		change func(*ssotest.Assertion)
		why    string
	}{
		"not signed":                {func(a *ssotest.Assertion) { a.Signed = nil }, "neither the answer nor the assertion in it is signed"},
		"signed by someone else":    {func(a *ssotest.Assertion) { a.Signer = other }, ErrUnknownKey.Error()},
		"signed with SHA-1":         {func(a *ssotest.Assertion) { a.Method = dsig.RSASHA1SignatureMethod }, "SHA-1"},
		"for another application":   {func(a *ssotest.Assertion) { a.Audience = "https://wiki.example.com" }, "AudienceRestriction"},
		"for no application":        {func(a *ssotest.Assertion) { a.Audience = "" }, "AudienceRestriction"},
		"to another recipient":      {func(a *ssotest.Assertion) { a.Recipient = "https://wiki.example.com/acs" }, "Recipient"},
		"to no recipient":           {func(a *ssotest.Assertion) { a.Recipient = "" }, "Recipient"},
		"sent to another place":     {func(a *ssotest.Assertion) { a.Destination = "https://wiki.example.com/acs" }, "Destination"},
		"signed, with no place":     {func(a *ssotest.Assertion) { a.Destination, a.Signed = "", []string{"Response"} }, "Destination"},
		"from another provider":     {func(a *ssotest.Assertion) { a.Issuer = "https://other.example.com" }, "entity ID"},
		"over":                      {func(a *ssotest.Assertion) { a.Until = a.Issued.Add(-clockSkew - time.Second) }, "expired"},
		"not begun":                 {func(a *ssotest.Assertion) { a.From = a.Issued.Add(clockSkew + time.Minute) }, "not yet valid"},
		"made long ago":             {func(a *ssotest.Assertion) { a.Issued = a.Issued.Add(-answerAge - time.Minute) }, "expired"},
		"made in the future":        {func(a *ssotest.Assertion) { a.Issued = a.Issued.Add(clockSkew + time.Minute) }, "in the future"},
		"nobody asked for":          {func(a *ssotest.Assertion) { a.InResponseTo = "" }, "InResponseTo"},
		"refused by the provider":   {func(a *ssotest.Assertion) { a.Status = "urn:oasis:names:tc:SAML:2.0:status:RequestDenied" }, ErrProviderRefused.Error()},
		"encrypted without a seal":  {func(a *ssotest.Assertion) { a.EncryptTo, a.Cipher = s.here.Keys[0].Certificate, xmlenc.AES256CBC }, "AES-CBC"},
		"encrypted to someone else": {func(a *ssotest.Assertion) { a.EncryptTo = other.Cert }, "decrypted"},
		"encrypted and not signed":  {func(a *ssotest.Assertion) { a.EncryptTo, a.Signed = s.here.Keys[0].Certificate, nil }, "neither the answer nor the assertion in it is signed"},
		"about nobody":              {func(a *ssotest.Assertion) { a.Change = cut(`<saml:Subject>.*</saml:Subject>`) }, "Subject"},
		"with two confirmations": {func(a *ssotest.Assertion) {
			a.Change = twice(`<saml:SubjectConfirmation .*</saml:SubjectConfirmation>`)
		}, "2 confirmations"},
		"with a condition of its own": {func(a *ssotest.Assertion) {
			a.Change = func(x string) string {
				return strings.Replace(x, "</saml:Conditions>", `<x:Only xmlns:x="urn:x"/></saml:Conditions>`, 1)
			}
		}, "ondition"},
	} {
		if a, err := s.read(s.good(tc.change)); err == nil || !strings.Contains(err.Error(), tc.why) {
			t.Errorf("%s: %+v, %v", name, a, err)
		}
	}
	// The provider signs with a certificate that has ended.
	s.signer = ssotest.NewSigner(t, "sso.example.com", -time.Second)
	s.fields.Certificates = s.signer.PEM()
	if a, err := s.read(s.good(nil)); err == nil || !strings.Contains(err.Error(), "has ended") {
		t.Errorf("an ended certificate: %+v, %v", a, err)
	}
	if errors.Is(ErrUnknownKey, ErrProviderRefused) {
		t.Error("the two reasons are the same")
	}
}

func cut(what string) func(string) string {
	return func(x string) string { return regexp.MustCompile(what).ReplaceAllString(x, "") }
}

func twice(what string) func(string) string {
	return func(x string) string { return regexp.MustCompile(what).ReplaceAllString(x, "$0$0") }
}

// Signature wrapping: a good assertion is kept somewhere in the answer, so that its signature is still
// right, and another one with another name is put where a program may look for it. These are the eight
// ways of Somorovsky and others, "On Breaking SAML: Be Whoever You Want to Be" (USENIX Security 2012),
// and the same with the answer signed.
func TestSAMLSignatureWrapping(t *testing.T) {
	s := newSAMLSide(t)
	good := s.good(nil)
	assertion := regexp.MustCompile(`(?s)<saml:Assertion .*</saml:Assertion>`).FindString(good)
	signature := regexp.MustCompile(`(?s)<ds:Signature .*?</ds:Signature>`).FindString(assertion)
	if assertion == "" || signature == "" {
		t.Fatal(good)
	}
	bare := strings.Replace(assertion, signature, "", 1)
	// evil is what the attacker wants to be read: the same with another name and another ID.
	evil := func(inside string) string {
		x := regexp.MustCompile(` ID="[^"]*"`).ReplaceAllString(bare, ` ID="_evil"`)
		return strings.Replace(strings.Replace(x, ">kim<", ">admin<", 1), "</saml:Issuer>", "</saml:Issuer>"+inside, 1)
	}
	// sameID is the evil one under the ID of the good one.
	sameID := strings.Replace(assertion, ">kim<", ">admin<", 1)
	in := func(with string) string { return strings.Replace(good, assertion, with, 1) }
	inObject := strings.Replace(signature, "</ds:Signature>", "<ds:Object>"+bare+"</ds:Object></ds:Signature>", 1)
	signed := s.good(func(a *ssotest.Assertion) { a.Signed = []string{"Response"} })
	around := regexp.MustCompile(`(?s)<ds:Signature .*?</ds:Signature>`).FindString(signed)
	loose := strings.Replace(signed, around, "", 1)
	evilOut := strings.Replace(regexp.MustCompile(` ID="[^"]*"`).ReplaceAllString(loose, ` ID="_evil"`), ">kim<", ">admin<", 1)
	for name, x := range map[string]string{
		"the evil one in front":                          in(evil("") + assertion),
		"the evil one behind":                            in(assertion + evil("")),
		"the evil one with the signature":                in(evil(signature) + bare),
		"the good one in the evil one":                   in(evil(assertion)),
		"the good one in the evil one's signature":       in(evil(inObject)),
		"the good one in an extension":                   strings.Replace(in(evil(signature)), "<samlp:Status>", "<samlp:Extensions>"+bare+"</samlp:Extensions><samlp:Status>", 1),
		"the good one in something unknown":              in(evil(signature) + `<x:Any xmlns:x="urn:x">` + bare + `</x:Any>`),
		"changed under its signature":                    in(sameID),
		"the same ID twice":                              in(sameID + assertion),
		"the good answer in the evil answer's signature": strings.Replace(evilOut, "</saml:Issuer>", "</saml:Issuer>"+strings.Replace(around, "</ds:Signature>", "<ds:Object>"+loose+"</ds:Object></ds:Signature>", 1), 1),
		"the good answer in an extension":                strings.Replace(evilOut, "</saml:Issuer>", "</saml:Issuer>"+around+"<samlp:Extensions>"+loose+"</samlp:Extensions>", 1),
		"the good one behind, in no namespace":           in(strings.ReplaceAll(strings.ReplaceAll(evil(""), "saml:Assertion", "Assertion"), `xmlns:saml=`, `xmlns="urn:x" xmlns:saml=`) + assertion),
	} {
		if x == good || !strings.Contains(x, ">admin<") {
			t.Errorf("%s: the answer is not changed", name)
		}
		if a, err := s.read(x); err == nil {
			t.Errorf("%s: %+v", name, a)
		}
		// The count of assertions stops all of them. Without it, it is what the signature covers that is
		// read: nothing, or the good one.
		p, err := s.here.Provider(s.fields)
		if err != nil {
			t.Fatal(err)
		}
		if a, err := p.Read(&Outside{Issuer: idpID, request: asked, raw: []byte(x)}); err == nil && a.Subject != "kim" {
			t.Errorf("%s, past the count: %+v", name, a)
		}
	}
}

// A comment in a name cuts it in two for programs that read only the first piece of text: whoever can
// have an account called admin@example.com.evil.example would be admin@example.com. The signature is no
// help, as it is made over the text without the comment.
func TestSAMLCommentInAName(t *testing.T) {
	s := newSAMLSide(t)
	good := s.good(func(a *ssotest.Assertion) {
		a.NameID, a.Attributes = "admin@example.com.evil.example", []ssotest.Attribute{{Name: "groups", Values: []string{"dcim-admins-not"}}}
	})
	x := strings.Replace(strings.Replace(good, "admin@example.com.evil", "admin@example.com<!-- -->.evil", 1), "dcim-admins-not", "dcim-admins<!-- -->-not", 1)
	if x == good {
		t.Fatal("there is no comment in it")
	}
	a, err := s.read(x)
	if err != nil {
		// Refused is as good.
		return
	}
	who, _, err := a.Person(s.fields)
	if err != nil || who.Username != "admin@example.com.evil.example" || who.Subject != "id:admin@example.com.evil.example" || !slices.Equal(who.Groups, []string{"dcim-admins-not"}) {
		t.Errorf("%+v %v", who, err)
	}
}

// Entities, and XML that costs more to read than to send.
func TestSAMLHostileXML(t *testing.T) {
	s := newSAMLSide(t)
	good := s.good(nil)
	secret := t.TempDir() + "/secret"
	if err := os.WriteFile(secret, []byte("admin"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct{ x, why string }{
		"entities in entities": {`<!DOCTYPE r [<!ENTITY a "aaaaaaaaaa"><!ENTITY b "&a;&a;&a;&a;&a;&a;&a;&a;&a;&a;">]>` + strings.Replace(good, ">kim<", ">&b;<", 1), "document type"},
		"a file by an entity":  {`<!DOCTYPE r [<!ENTITY f SYSTEM "file://` + secret + `">]>` + strings.Replace(good, ">kim<", ">&f;<", 1), "document type"},
		"a document type":      {`<!DOCTYPE r SYSTEM "http://203.0.113.9/x.dtd">` + good, "document type"},
		"an instruction":       {`<?xml-stylesheet href="http://203.0.113.9/x.xsl"?>` + good, "instruction"},
		"very deep":            {strings.Repeat("<a>", 100_000), "form of an answer"},
		"very long":            {"<a>" + strings.Repeat("<b/>", maxTokens) + "</a>", "too long"},
		"two in one":           {good + good, "form of an answer"},
		"nothing":              {"", "no XML"},
		"no XML":               {"SAMLResponse", "no XML"},
		"something else":       {`<samlp:LogoutResponse xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol"/>`, "no SAML answer"},
		"cut off":              {good[:len(good)/2], "cannot be read"},
	} {
		began := time.Now()
		if a, err := s.read(tc.x); err == nil || !strings.Contains(err.Error(), tc.why) {
			t.Errorf("%s: %+v, %v", name, a, err)
		}
		if took := time.Since(began); took > 3*time.Second {
			t.Errorf("%s took %s", name, took)
		}
	}
	if _, err := Open("%%%"); err == nil {
		t.Error("what is no base64 was read")
	}
}

// Begun at the provider, an answer is to no request, and is taken only where an admin turned that on. One
// that is to a request stays bound to it.
func TestSAMLBegunAtTheProvider(t *testing.T) {
	s := newSAMLSide(t)
	unasked := s.good(func(a *ssotest.Assertion) { a.InResponseTo = "" })
	if a, err := s.read(unasked); err == nil {
		t.Errorf("%+v", a)
	}
	s.fields.AllowUnsolicited = true
	if a, err := s.read(unasked); err != nil || a.Request != "" {
		t.Errorf("%+v %v", a, err)
	}
	// The outside says nothing of a request, or of another one, and the signed inside does.
	for _, to := range []string{"", ` InResponseTo="id-2"`} {
		x := strings.Replace(s.good(nil), ` InResponseTo="id-1"`, to, 1)
		if a, err := s.read(x); err == nil && a.Request != asked {
			t.Errorf("%q: %+v", to, a)
		}
	}
}

// While dcimsum's key is changed, an assertion can be encrypted to either, and both are in the metadata.
func TestSAMLKeysInTurn(t *testing.T) {
	s := newSAMLSide(t)
	cert, private, err := NewSAMLKey(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	next, err := OpenSAMLKey(cert, private)
	if err != nil {
		t.Fatal(err)
	}
	s.here.Keys = append(s.here.Keys, next)
	for _, k := range s.here.Keys {
		if _, err := s.read(s.good(func(a *ssotest.Assertion) { a.EncryptTo = k.Certificate })); err != nil {
			t.Error(err)
		}
	}
	m, err := s.here.Metadata()
	if err != nil {
		t.Fatal(err)
	}
	text := string(m)
	for what, n := range map[string]int{
		`use="signing"`: 2, `use="encryption"`: 2, `entityID="` + samlID + `"`: 1, `Location="` + samlACS + `"`: 1, "HTTP-POST": 1, "HTTP-Artifact": 0,
		"validUntil": 0, `AuthnRequestsSigned="true"`: 1, `WantAssertionsSigned="true"`: 1, "aes256-gcm": 2, "-cbc": 0, "SingleLogoutService": 0,
	} {
		if got := strings.Count(text, what); got != n {
			t.Errorf("%q is %d times in the metadata, want %d\n%s", what, got, n, text)
		}
	}
	p, err := s.here.Provider(s.fields)
	if err != nil {
		t.Fatal(err)
	}
	at, id, err := p.Address("back")
	if err != nil || !strings.HasPrefix(at, "https://sso.example.com/sso?") || !strings.Contains(at, "&Signature=") || !strings.Contains(at, "rsa-sha256") || !strings.Contains(at, "RelayState=back") || id == "" {
		t.Errorf("%s %s %v", at, id, err)
	}
}

func TestSAMLPerson(t *testing.T) {
	const oid = "urn:oid:0.9.2342.19200300.100.1.1"
	at := func(name string, values ...string) model.SAMLAttribute {
		return model.SAMLAttribute{Name: name, Values: values}
	}
	for name, tc := range map[string]struct {
		f    model.IdentityProviderFields
		a    Answer
		want Identity
		mail string
		err  error
	}{
		"Keycloak, whose identifier is the user name": {
			model.IdentityProviderFields{SignInURL: "https://sso.example.com/realms/main/protocol/saml"},
			Answer{Subject: "kim", Attributes: []model.SAMLAttribute{at("username", "other"), at("urn:oid:2.5.4.42", "Mina"), at("urn:oid:2.5.4.4", "Kim"), at("groups", "/infra/dcim"), at("Role", "offline_access")}},
			Identity{Subject: "id:kim", Username: "kim", Name: "Mina Kim", Groups: []string{"/infra/dcim"}}, "", nil},
		"Entra ID": {
			model.IdentityProviderFields{Issuer: "https://sts.windows.net/11111111-2222-3333-4444-555555555555/"},
			Answer{Subject: "aBcD", Format: persistentID, Attributes: []model.SAMLAttribute{at(claims05+"name", "mina@example.com"), at("http://schemas.microsoft.com/identity/claims/displayname", "Mina Kim"), at(claims05+"emailaddress", "mina.kim@example.com"), at(claims08+"groups", "g1", "g2")}},
			Identity{Subject: "id:aBcD", Username: "mina@example.com", Name: "Mina Kim", Groups: []string{"g1", "g2"}}, "mina.kim@example.com", nil},
		"AD FS, whose claim name is the display name": {
			model.IdentityProviderFields{Issuer: "http://sts.example.com/adfs/services/trust"},
			Answer{Subject: "S-1-5-21", Attributes: []model.SAMLAttribute{at(claims05+"upn", "mina@example.com"), at(claims05+"name", "Mina Kim"), at("http://schemas.xmlsoap.org/claims/Group", "DCIM Admins")}},
			Identity{Subject: "id:S-1-5-21", Username: "mina@example.com", Name: "Mina Kim", Groups: []string{"DCIM Admins"}}, "", nil},
		"another name each time": {
			model.IdentityProviderFields{Issuer: "https://idp.example.com/idp/shibboleth"},
			Answer{Subject: "_f3a", Format: transientID, Attributes: []model.SAMLAttribute{at(oid, "Mina")}},
			Identity{Subject: "name:mina", Username: "Mina"}, "", nil},
		"another name each time and no other": {
			model.IdentityProviderFields{}, Answer{Subject: "_f3a", Format: transientID}, Identity{}, "", ErrNoName},
		"an identifier that is nobody's name": {
			model.IdentityProviderFields{}, Answer{Subject: "G-1", Format: persistentID, Attributes: []model.SAMLAttribute{at("mail", "mina@example.com")}},
			Identity{Subject: "id:G-1", Username: "mina@example.com"}, "mina@example.com", nil},
		"the attributes that the settings name": {
			model.IdentityProviderFields{UsernameClaim: "account", NameClaim: "whole", EmailClaim: "post", GroupsClaim: "teams"},
			Answer{Subject: "7", Attributes: []model.SAMLAttribute{at("username", "x"), at("account", "mina"), at("whole", "Mina"), at("post", "m@example.com"), at("groups", "dcim-admins"), at("teams", "a"), at("teams", "b")}},
			Identity{Subject: "id:7", Username: "mina", Name: "Mina", Groups: []string{"a", "b"}}, "m@example.com", nil},
		"a named attribute that did not come": {
			model.IdentityProviderFields{UsernameClaim: "account", GroupsClaim: "teams"},
			Answer{Subject: "kim", Attributes: []model.SAMLAttribute{at("username", "x"), at("groups", "dcim-admins")}}, Identity{}, "", ErrNoName},
		"a friendly name counts for nothing": {
			model.IdentityProviderFields{},
			Answer{Subject: "kim", Attributes: []model.SAMLAttribute{{Name: "urn:x", Friendly: "groups", Values: []string{"dcim-admins"}}}},
			Identity{Subject: "id:kim", Username: "kim"}, "", nil},
		"a name that cannot be used, and one that can": {
			model.IdentityProviderFields{}, Answer{Subject: "EXAMPLE\\kim", Attributes: []model.SAMLAttribute{at("uid", "kim")}},
			Identity{Subject: "id:EXAMPLE\\kim", Username: "kim"}, "", nil},
	} {
		who, mail, err := tc.a.Person(&tc.f)
		if !errors.Is(err, tc.err) || mail != tc.mail {
			t.Errorf("%s: %q %v", name, mail, err)
			continue
		}
		if err == nil && fmt.Sprintf("%+v", *who) != fmt.Sprintf("%+v", tc.want) {
			t.Errorf("%s: %+v, want %+v", name, *who, tc.want)
		}
	}
}

func TestReadMetadata(t *testing.T) {
	now := time.Now()
	a, b := ssotest.NewSigner(t, "one", time.Hour), ssotest.NewSigner(t, "two", 2*time.Hour)
	text := ssotest.MetadataOf(idpID, "https://sso.example.com/sso", a, b, a)
	m, err := ReadMetadata([]byte(text), now)
	if err != nil || m.EntityID != idpID || m.SignInURL != "https://sso.example.com/sso" || m.Certificates != a.PEM()+b.PEM() {
		t.Fatalf("%+v %v", m, err)
	}
	about := About(&model.IdentityProviderFields{Issuer: m.EntityID, SignInURL: m.SignInURL, Certificates: m.Certificates})
	if len(about.Certificates) != 2 || about.Certificates[1].Subject != "two" || about.Certificates[1].NotAfter.Time().Unix() != b.Cert.NotAfter.Unix() || len(about.Certificates[0].SHA256) != 95 {
		t.Errorf("%+v", about)
	}
	group := func(inner ...string) string {
		all := ""
		for _, x := range inner {
			all += strings.TrimPrefix(x, "<?xml version=\"1.0\"?>\n")
		}
		return `<md:EntitiesDescriptor xmlns:md="urn:oasis:names:tc:SAML:2.0:metadata">` + all + `</md:EntitiesDescriptor>`
	}
	if m, err := ReadMetadata([]byte(group(group(text))), now); err != nil || m.EntityID != idpID {
		t.Errorf("one in a group: %+v %v", m, err)
	}
	own, err := newSAMLSide(t).here.Metadata()
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct{ x, why string }{
		"of two providers":      {group(text, strings.Replace(text, idpID, "https://two.example.com", 1)), "2 identity providers"},
		"of an application":     {string(own), "no identity provider"},
		"over":                  {strings.Replace(text, "entityID=", `validUntil="2020-01-01T00:00:00Z" entityID=`, 1), "good until 2020-01-01"},
		"with no way to it":     {strings.Replace(text, "HTTP-Redirect", "SOAP", 1), "HTTP-Redirect"},
		"with a script for it":  {strings.Replace(text, `HTTP-Redirect" Location="https://sso.example.com/sso"`, `HTTP-Redirect" Location="javascript:alert(1)//x"`, 1), "javascript"},
		"with no certificate":   {ssotest.MetadataOf(idpID, "https://sso.example.com/sso"), "no certificate"},
		"with a short key":      {ssotest.MetadataOf(idpID, "https://sso.example.com/sso", ssotest.NewSignerOf(t, "short", time.Hour, 1024)), "1024 bits"},
		"with entities":         {`<!DOCTYPE x [<!ENTITY a "b">]>` + strings.TrimPrefix(text, "<?xml version=\"1.0\"?>\n"), "document type"},
		"a page":                {"<html><body>Sign in</body></html>", "not the metadata"},
		"a page that is no XML": {"<html><br></html>", "cannot be read"},
	} {
		if m, err := ReadMetadata([]byte(tc.x), now); err == nil || !strings.Contains(err.Error(), tc.why) {
			t.Errorf("%s: %+v, %v", name, m, err)
		}
	}
}

func TestFetchMetadata(t *testing.T) {
	p := ssotest.NewSAMLProvider(t)
	m, err := FetchMetadata(t.Context(), p.URL+"/metadata", "", true, time.Now())
	if err != nil || m.EntityID != p.EntityID() {
		t.Errorf("%+v %v", m, err)
	}
	for at, why := range map[string]string{
		p.URL + "/nothing": "404", "file:///etc/passwd": "https://", "http://169.254.169.254/latest": "link-local",
	} {
		if m, err := FetchMetadata(t.Context(), at, "", true, time.Now()); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %+v %v", at, m, err)
		}
	}
	if _, err := FetchMetadata(t.Context(), p.URL+"/metadata", "", false, time.Now()); err == nil {
		t.Error("read from this host, where that is not allowed")
	}
}

// Which product a provider is.
func TestSAMLMaker(t *testing.T) {
	for want, at := range map[string][2]string{
		"keycloak":      {"https://sso.example.com/realms/main", "https://sso.example.com/realms/main/protocol/saml"},
		"entra":         {"https://sts.windows.net/11111111-2222-3333-4444-555555555555/", "https://login.microsoftonline.com/11111111-2222-3333-4444-555555555555/saml2"},
		"okta":          {"http://www.okta.com/exk1fcia6d6EMsf331d8", "https://example.okta.com/app/example_dcimsum_1/exk1fcia6d6EMsf331d8/sso/saml"},
		"adfs":          {"http://sts.example.com/adfs/services/trust", "https://sts.example.com/adfs/ls/"},
		"shibboleth":    {"https://idp.example.com/idp/shibboleth", "https://idp.example.com/idp/profile/SAML2/Redirect/SSO"},
		"simplesamlphp": {"https://sso.example.com/simplesaml/idp", "https://sso.example.com/simplesaml/module.php/saml/idp/singleSignOnService"},
		"":              {"https://sts.windows.net.example.com/", "https://sso.example.com/saml"},
	} {
		if got := maker(at[0], at[1]); got != want {
			t.Errorf("%s is taken for %q, want %q", at[0], got, want)
		}
	}
}
