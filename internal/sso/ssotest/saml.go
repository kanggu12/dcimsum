package ssotest

import (
	"bytes"
	"compress/flate"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"encoding/xml"
	"fmt"
	"html/template"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	"github.com/beevik/etree"
	"github.com/crewjam/saml/xmlenc"
	dsig "github.com/russellhaering/goxmldsig"
)

// Signer is a key that a SAML provider signs with, and its certificate.
type Signer struct {
	Key  *rsa.PrivateKey
	Cert *x509.Certificate
}

// PEM is the signer's certificate as a person would paste it.
func (s *Signer) PEM() string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Cert.Raw}))
}

// NewSigner makes a key whose certificate is good for life from a minute ago.
func NewSigner(t TB, name string, life time.Duration) *Signer {
	return NewSignerOf(t, name, life, 2048)
}

// NewSignerOf is NewSigner with a key of so many bits.
func NewSignerOf(t TB, name string, life time.Duration, bits int) *Signer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		t.Fatal(err)
	}
	about := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(life)}
	der, err := x509.CreateCertificate(rand.Reader, about, about, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return &Signer{Key: key, Cert: cert}
}

// Assertion is an answer of a SAML provider before it is written down. A test changes what it wants to be
// wrong; what is left alone is as a provider sends it.
type Assertion struct {
	Issuer, Audience, Recipient, Destination, InResponseTo string
	NameID, Format                                         string
	Attributes                                             []Attribute
	Issued, From, Until                                    time.Time
	// Status is the status code, Success when empty. With another there is no assertion.
	Status string
	// Signed are the elements that are signed, Response and Assertion, and Method the way.
	Signed []string
	Method string
	Signer *Signer
	// EncryptTo is whose certificate the assertion is encrypted to, nil for nobody, and Cipher with what.
	EncryptTo *x509.Certificate
	Cipher    xmlenc.BlockCipher
	// Change changes the assertion's XML before it is signed.
	Change func(string) string
}

// Attribute is one attribute with its values.
type Attribute struct {
	Name, Friendly string
	Values         []string
}

// newID is an ID as XML has it, which does not begin with a digit.
func newID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return "_" + hex.EncodeToString(b)
}

func esc(s string) string {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

// attr is an XML attribute, or nothing when it has no value.
func attr(name, value string) string {
	if value == "" {
		return ""
	}
	return " " + name + `="` + esc(value) + `"`
}

const stamp = "2006-01-02T15:04:05.000Z"

// assertion is the assertion's XML, not signed.
func (a *Assertion) assertion() string {
	var b strings.Builder
	fmt.Fprintf(&b, `<saml:Assertion xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion" ID="%s" Version="2.0" IssueInstant="%s"><saml:Issuer>%s</saml:Issuer>`, newID(), a.Issued.UTC().Format(stamp), esc(a.Issuer))
	fmt.Fprintf(&b, `<saml:Subject><saml:NameID%s>%s</saml:NameID><saml:SubjectConfirmation Method="urn:oasis:names:tc:SAML:2.0:cm:bearer"><saml:SubjectConfirmationData%s%s NotOnOrAfter="%s"/></saml:SubjectConfirmation></saml:Subject>`,
		attr("Format", a.Format), esc(a.NameID), attr("InResponseTo", a.InResponseTo), attr("Recipient", a.Recipient), a.Until.UTC().Format(stamp))
	fmt.Fprintf(&b, `<saml:Conditions NotBefore="%s" NotOnOrAfter="%s">`, a.From.UTC().Format(stamp), a.Until.UTC().Format(stamp))
	if a.Audience != "" {
		fmt.Fprintf(&b, `<saml:AudienceRestriction><saml:Audience>%s</saml:Audience></saml:AudienceRestriction>`, esc(a.Audience))
	}
	fmt.Fprintf(&b, `</saml:Conditions><saml:AuthnStatement AuthnInstant="%s"><saml:AuthnContext><saml:AuthnContextClassRef>urn:oasis:names:tc:SAML:2.0:ac:classes:PasswordProtectedTransport</saml:AuthnContextClassRef></saml:AuthnContext></saml:AuthnStatement>`, a.Issued.UTC().Format(stamp))
	if len(a.Attributes) > 0 {
		b.WriteString(`<saml:AttributeStatement>`)
		for _, v := range a.Attributes {
			fmt.Fprintf(&b, `<saml:Attribute%s%s>`, attr("Name", v.Name), attr("FriendlyName", v.Friendly))
			for _, one := range v.Values {
				fmt.Fprintf(&b, `<saml:AttributeValue>%s</saml:AttributeValue>`, esc(one))
			}
			b.WriteString(`</saml:Attribute>`)
		}
		b.WriteString(`</saml:AttributeStatement>`)
	}
	b.WriteString(`</saml:Assertion>`)
	if a.Change != nil {
		return a.Change(b.String())
	}
	return b.String()
}

// XML is the whole answer, signed and encrypted as a says.
func (a *Assertion) XML(t TB) string {
	t.Helper()
	inner := ""
	if a.Status == "" {
		inner = a.assertion()
		if a.signs("Assertion") {
			inner = Sign(t, inner, a.Signer, a.Method)
		}
		if a.EncryptTo != nil {
			inner = encrypt(t, inner, a.EncryptTo, a.Cipher)
		}
	}
	status := a.Status
	if status == "" {
		status = "urn:oasis:names:tc:SAML:2.0:status:Success"
	}
	out := fmt.Sprintf(`<samlp:Response xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" ID="%s" Version="2.0" IssueInstant="%s"%s%s><saml:Issuer xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion">%s</saml:Issuer><samlp:Status><samlp:StatusCode Value="%s"/></samlp:Status>%s</samlp:Response>`,
		newID(), a.Issued.UTC().Format(stamp), attr("Destination", a.Destination), attr("InResponseTo", a.InResponseTo), esc(a.Issuer), status, inner)
	if a.signs("Response") {
		out = Sign(t, out, a.Signer, a.Method)
	}
	return out
}

func (a *Assertion) signs(what string) bool {
	for _, s := range a.Signed {
		if s == what {
			return true
		}
	}
	return false
}

// Posted is an answer as a browser posts it.
func Posted(answer string) string { return base64.StdEncoding.EncodeToString([]byte(answer)) }

// Sign signs the outer element of some XML and puts the signature after its issuer, where the schema has it.
func Sign(t TB, text string, by *Signer, method string) string {
	t.Helper()
	doc := etree.NewDocument()
	if err := doc.ReadFromString(text); err != nil {
		t.Fatal(err)
	}
	ctx, err := dsig.NewSigningContext(by.Key, [][]byte{by.Cert.Raw})
	if err != nil {
		t.Fatal(err)
	}
	ctx.Canonicalizer = dsig.MakeC14N10ExclusiveCanonicalizerWithPrefixList("")
	if method == "" {
		method = dsig.RSASHA256SignatureMethod
	}
	if err := ctx.SetSignatureMethod(method); err != nil {
		t.Fatal(err)
	}
	signed, err := ctx.SignEnveloped(doc.Root())
	if err != nil {
		t.Fatal(err)
	}
	sig := signed.Child[len(signed.Child)-1]
	signed.RemoveChildAt(len(signed.Child) - 1)
	signed.InsertChildAt(1, sig)
	out := etree.NewDocument()
	out.SetRoot(signed)
	s, err := out.WriteToString()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// encrypt encrypts an assertion to someone's certificate.
func encrypt(t TB, text string, to *x509.Certificate, cipher xmlenc.BlockCipher) string {
	t.Helper()
	e := xmlenc.OAEP()
	e.BlockCipher = xmlenc.AES256GCM
	if cipher != nil {
		e.BlockCipher = cipher
	}
	el, err := e.Encrypt(to, []byte(text), nil)
	if err != nil {
		t.Fatal(err)
	}
	el.CreateAttr("Type", "http://www.w3.org/2001/04/xmlenc#Element")
	doc := etree.NewDocument()
	doc.SetRoot(el)
	s, err := doc.WriteToString()
	if err != nil {
		t.Fatal(err)
	}
	return `<saml:EncryptedAssertion xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion">` + s + `</saml:EncryptedAssertion>`
}

// SAMLProvider is a SAML provider where everybody is signed in already, as Person says.
type SAMLProvider struct {
	*httptest.Server
	t  TB
	mu sync.Mutex
	// signers sign, the first of them, and are all in the metadata.
	signers []*Signer
	person  Assertion
	// asked are the requests that came, by their ID, and read how often the metadata was.
	asked []string
	read  int
}

// NewSAMLProvider starts a provider on this host, ended with the test.
func NewSAMLProvider(t TB) *SAMLProvider {
	t.Helper()
	p := &SAMLProvider{t: t, signers: []*Signer{NewSigner(t, "sso.example.com", 90*24*time.Hour)}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metadata", func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.read++
		p.mu.Unlock()
		w.Header().Set("Content-Type", "application/samlmetadata+xml")
		io.WriteString(w, p.Metadata())
	})
	// A browser posts the form by itself, and a person can press the button.
	page := template.Must(template.New("").Parse(`<!DOCTYPE html><title>Signing in</title><form method="post" action="{{.To}}"><input type="hidden" name="SAMLResponse" value="{{.Answer}}"><input type="hidden" name="RelayState" value="{{.Relay}}"><button>Continue</button></form><script>document.forms[0].submit()</script>`))
	send := func(w http.ResponseWriter, a Assertion, to, relay string) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		page.Execute(w, map[string]string{"To": to, "Answer": Posted(a.XML(p.t)), "Relay": relay})
	}
	mux.HandleFunc("GET /sso", func(w http.ResponseWriter, r *http.Request) {
		a, to, err := p.answer(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		send(w, a, to, r.URL.Query().Get("RelayState"))
	})
	// What someone does who begins at the provider: ?to= is the application's address for answers and
	// &for= its entity ID.
	mux.HandleFunc("GET /apps", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		send(w, p.For(q.Get("for"), q.Get("to"), ""), q.Get("to"), q.Get("relay"))
	})
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Close)
	return p
}

// EntityID is what the provider is called.
func (p *SAMLProvider) EntityID() string { return p.URL + "/metadata" }

// Metadata is the provider's metadata now.
func (p *SAMLProvider) Metadata() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return MetadataOf(p.EntityID(), p.URL+"/sso", p.signers...)
}

// MetadataOf is the metadata of a provider with these certificates.
func MetadataOf(entityID, signIn string, by ...*Signer) string {
	var keys strings.Builder
	for _, s := range by {
		fmt.Fprintf(&keys, `<md:KeyDescriptor use="signing"><ds:KeyInfo xmlns:ds="http://www.w3.org/2000/09/xmldsig#"><ds:X509Data><ds:X509Certificate>%s</ds:X509Certificate></ds:X509Data></ds:KeyInfo></md:KeyDescriptor>`, base64.StdEncoding.EncodeToString(s.Cert.Raw))
	}
	return fmt.Sprintf(`<?xml version="1.0"?>
<md:EntityDescriptor xmlns:md="urn:oasis:names:tc:SAML:2.0:metadata" entityID="%s"><md:IDPSSODescriptor WantAuthnRequestsSigned="true" protocolSupportEnumeration="urn:oasis:names:tc:SAML:2.0:protocol">%s<md:SingleSignOnService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST" Location="%s/post"/><md:SingleSignOnService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Redirect" Location="%s"/></md:IDPSSODescriptor></md:EntityDescriptor>`, esc(entityID), keys.String(), esc(signIn), esc(signIn))
}

// Person sets who signs in from now on: a's name, attributes, and how it is signed and encrypted.
func (p *SAMLProvider) Person(a Assertion) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.person = a
}

// Signers changes the keys: the first signs from now on, and all are in the metadata.
func (p *SAMLProvider) Signers(all ...*Signer) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.signers = all
}

// Read is how often the metadata was read.
func (p *SAMLProvider) Read() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.read
}

// For is the answer for the application called audience, which takes answers at to.
func (p *SAMLProvider) For(audience, to, request string) Assertion {
	p.mu.Lock()
	defer p.mu.Unlock()
	a := p.person
	if a.Signer == nil {
		a.Signer = p.signers[0]
	}
	if a.Signed == nil {
		a.Signed = []string{"Assertion"}
	}
	a.Issuer, a.Audience, a.Recipient, a.Destination, a.InResponseTo = p.EntityID(), audience, to, to, request
	a.Issued = time.Now()
	a.From, a.Until = a.Issued.Add(-time.Minute), a.Issued.Add(5*time.Minute)
	return a
}

// answer is the answer to a request of the binding HTTP-Redirect, and where it goes.
func (p *SAMLProvider) answer(r *http.Request) (a Assertion, to string, err error) {
	id, to, issuer, err := ReadRequest(r.URL.Query().Get("SAMLRequest"))
	if err != nil {
		return a, "", err
	}
	if r.URL.Query().Get("Signature") == "" {
		return a, "", fmt.Errorf("the request is not signed")
	}
	p.mu.Lock()
	p.asked = append(p.asked, id)
	p.mu.Unlock()
	return p.For(issuer, to, id), to, nil
}

// ReadRequest reads a request as it is in an address: its ID, where the answer goes, and who asks.
func ReadRequest(text string) (id, to, issuer string, err error) {
	raw, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return "", "", "", err
	}
	plain, err := io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(raw)), 1<<20))
	if err != nil {
		return "", "", "", err
	}
	var q struct {
		ID     string `xml:"ID,attr"`
		To     string `xml:"AssertionConsumerServiceURL,attr"`
		Issuer string `xml:"Issuer"`
	}
	err = xml.Unmarshal(plain, &q)
	return q.ID, q.To, q.Issuer, err
}
