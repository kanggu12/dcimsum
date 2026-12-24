package sso

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/crewjam/saml"
	dsig "github.com/russellhaering/goxmldsig"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Where a SAML provider and a browser reach dcimsum, under its public address. The address of the
// metadata is also what dcimsum is called there (its entity ID).
const (
	SAMLPath     = "/api/v1/auth/saml"
	metadataPath = SAMLPath + "/metadata"
	answerPath   = SAMLPath + "/acs"
)

// How far a provider's clock may be off, and how old an answer may be when it arrives. The two are
// short because an answer goes straight from the provider to here through the browser.
const (
	clockSkew = 2 * time.Minute
	answerAge = 5 * time.Minute
)

// Limits on the XML that is read. An answer comes from whoever sends it.
const (
	maxDepth  = 64
	maxTokens = 200_000
	// maxAttributes is how many attributes of an assertion are kept, each with maxGroups values at most.
	maxAttributes = 200
	// minRSA is the shortest RSA key that a provider may sign with.
	minRSA = 2048
)

// The names that are looked at here and not in the library.
const (
	protocolNS  = "urn:oasis:names:tc:SAML:2.0:protocol"
	assertionNS = "urn:oasis:names:tc:SAML:2.0:assertion"

	persistentID = "urn:oasis:names:tc:SAML:2.0:nameid-format:persistent"
	transientID  = "urn:oasis:names:tc:SAML:2.0:nameid-format:transient"
	emailID      = "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress"
)

// NameID is what the fields for attributes have for the identifier of the person itself, which is in
// every assertion and is no attribute.
const NameID = "NameID"

var (
	// ErrProviderRefused is an answer in which the provider says that it did not sign the person in.
	ErrProviderRefused = errors.New("the provider refused the sign-in")
	// ErrUnknownKey is an answer that none of the provider's certificates vouches for, as it is after a
	// provider has changed its certificate, and when someone else made the answer or changed it.
	ErrUnknownKey = errors.New("the signature of the answer is by none of the provider's certificates")
)

// SAMLKey is a key of dcimsum's own, with the certificate that shows it to the providers.
type SAMLKey struct {
	Certificate *x509.Certificate
	key         *rsa.PrivateKey
}

// samlKeyLife is how long the certificate of a key says that it is good.
const samlKeyLife = 10 * 365 * 24 * time.Hour

// NewSAMLKey makes a key: the certificate in PEM, and the private key to be sealed.
func NewSAMLKey(now time.Time) (certificate string, private []byte, err error) {
	key, err := rsa.GenerateKey(rand.Reader, 3072)
	if err != nil {
		return "", nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return "", nil, err
	}
	about := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "dcimsum SAML"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(samlKeyLife),
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, about, about, &key.PublicKey, key)
	if err != nil {
		return "", nil, err
	}
	private, err = x509.MarshalPKCS8PrivateKey(key)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), private, err
}

// OpenSAMLKey is a key as NewSAMLKey made it.
func OpenSAMLKey(certificate string, private []byte) (SAMLKey, error) {
	certs, err := Certificates(certificate)
	if err != nil {
		return SAMLKey{}, err
	}
	key, err := x509.ParsePKCS8PrivateKey(private)
	if err != nil {
		return SAMLKey{}, err
	}
	k, ok := key.(*rsa.PrivateKey)
	if !ok || len(certs) != 1 {
		return SAMLKey{}, errors.New("the stored SAML key is not one that dcimsum made")
	}
	return SAMLKey{Certificate: certs[0], key: k}, nil
}

// Here is dcimsum as the SAML providers know it: the public address, and its keys, the oldest first.
type Here struct {
	Base string
	Keys []SAMLKey
}

// EntityID is what dcimsum is called at a provider, and where its metadata is.
func (h Here) EntityID() string { return h.Base + metadataPath }

// AnswerAddress is where providers send their answers.
func (h Here) AnswerAddress() string { return h.Base + answerPath }

// service is dcimsum as the library knows it.
func (h Here) service() (*saml.ServiceProvider, error) {
	if len(h.Keys) == 0 {
		return nil, errors.New("there is no key to sign with")
	}
	id, err := url.Parse(h.EntityID())
	if err != nil {
		return nil, err
	}
	back, err := url.Parse(h.AnswerAddress())
	if err != nil {
		return nil, err
	}
	sp := &saml.ServiceProvider{
		EntityID: h.EntityID(), MetadataURL: *id, AcsURL: *back,
		Key: h.Keys[0].key, Certificate: h.Keys[0].Certificate, SignatureMethod: dsig.RSASHA256SignatureMethod,
		AssertionConsumerServiceBindings: []string{saml.HTTPPostBinding},
		// A file of it is uploaded and kept at most providers; an end of two days would be its end there.
		MetadataOmitValidUntil: true,
		// Which name the provider gives is set there.
		AuthnNameIDFormat: saml.UnspecifiedNameIDFormat,
		MaxClockSkew:      clockSkew, MaxIssueDelay: answerAge,
		RejectSHA1Signatures: true, RejectUnknownConditions: true,
		// AES-CBC has no seal: what is encrypted with it can be changed and sent again until its content
		// is known by the answers (Jager and Somorovsky, 2011). It is decrypted only where the provider
		// has signed the answer around it, which nobody else can change then (saml-core, erratum 93).
		RequireSignedResponseForCBC: true,
	}
	for _, k := range h.Keys[1:] {
		sp.DecryptionKeys = append(sp.DecryptionKeys, k.key)
	}
	return sp, nil
}

// Metadata is what a provider wants to know of dcimsum, as XML.
func (h Here) Metadata() ([]byte, error) {
	sp, err := h.service()
	if err != nil {
		return nil, err
	}
	m := sp.Metadata()
	role := &m.SPSSODescriptors[0]
	// Each key is there for both uses: a provider that has read of the next one before it is used
	// notices nothing of the change.
	var methods []saml.EncryptionMethod
	for _, k := range role.KeyDescriptors {
		if k.Use != "encryption" {
			continue
		}
		// Those with a seal are asked for. A provider that knows only AES-CBC does not read this.
		methods = slices.DeleteFunc(k.EncryptionMethods, func(m saml.EncryptionMethod) bool { return strings.HasSuffix(m.Algorithm, "-cbc") })
	}
	role.KeyDescriptors = nil
	for _, use := range []string{"signing", "encryption"} {
		for _, k := range h.Keys {
			d := saml.KeyDescriptor{Use: use, KeyInfo: saml.KeyInfo{X509Data: saml.X509Data{X509Certificates: []saml.X509Certificate{{Data: base64.StdEncoding.EncodeToString(k.Certificate.Raw)}}}}}
			if use == "encryption" {
				d.EncryptionMethods = methods
			}
			role.KeyDescriptors = append(role.KeyDescriptors, d)
		}
	}
	out, err := xml.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), append(out, '\n')...), nil
}

// SAML signs people in with a SAML 2.0 provider: the browser is sent there with a signed request and
// brings back an answer that the provider has signed.
type SAML struct {
	fields *model.IdentityProviderFields
	sp     *saml.ServiceProvider
}

// Provider is a provider with the settings f.
func (h Here) Provider(f *model.IdentityProviderFields) (*SAML, error) {
	sp, err := h.service()
	if err != nil {
		return nil, err
	}
	certs, err := Certificates(f.Certificates)
	if err != nil {
		return nil, err
	}
	d := saml.KeyDescriptor{Use: "signing"}
	for _, c := range certs {
		d.KeyInfo.X509Data.X509Certificates = append(d.KeyInfo.X509Data.X509Certificates, saml.X509Certificate{Data: base64.StdEncoding.EncodeToString(c.Raw)})
	}
	sp.IDPMetadata = &saml.EntityDescriptor{EntityID: f.Issuer, IDPSSODescriptors: []saml.IDPSSODescriptor{{
		SSODescriptor:        saml.SSODescriptor{RoleDescriptor: saml.RoleDescriptor{KeyDescriptors: []saml.KeyDescriptor{d}}},
		SingleSignOnServices: []saml.Endpoint{{Binding: saml.HTTPRedirectBinding, Location: f.SignInURL}},
	}}}
	sp.AllowIDPInitiated = f.AllowUnsolicited
	return &SAML{fields: f, sp: sp}, nil
}

// Address is where the browser goes to sign in, and the ID of the request it takes there. The provider
// sends relay back with its answer, as it is.
func (p *SAML) Address(relay string) (address, request string, err error) {
	r, err := p.sp.MakeAuthenticationRequest(p.fields.SignInURL, saml.HTTPRedirectBinding, saml.HTTPPostBinding)
	if err != nil {
		return "", "", err
	}
	u, err := r.Redirect(relay, p.sp)
	if err != nil {
		return "", "", err
	}
	return u.String(), r.ID, nil
}

// Answer is what an assertion says of a person.
type Answer struct {
	// ID is the assertion's, which is good once, and Until when it could not be taken any more.
	ID    string    `json:"-"`
	Until time.Time `json:"-"`
	// Request is the request the provider answers; empty when nobody asked.
	Request string `json:"request,omitempty"`
	// Subject is what the provider calls the person, and Format of which kind that is.
	Subject string `json:"subject,omitempty"`
	Format  string `json:"format,omitempty"`
	// Encrypted is whether the assertion came encrypted.
	Encrypted  bool                  `json:"encrypted,omitempty"`
	Attributes []model.SAMLAttribute `json:"attributes"`
}

// Outside is what an answer says before anything of it is checked: which provider to check it with.
type Outside struct {
	Issuer string
	// request is the InResponseTo of the answer itself, which only a signature makes true.
	request string
	raw     []byte
	hidden  bool
}

// Open reads the outside of an answer as a browser posts it. It refuses what no provider sends and
// what attacks are made of: a document type with entities, more than one assertion, and XML that is
// deeper or longer than any answer.
func Open(posted string) (*Outside, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.Map(func(r rune) rune {
		// Some providers break the lines.
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, posted))
	if err != nil {
		return nil, errors.New("the answer is not base64")
	}
	o := &Outside{raw: raw}
	assertions := 0
	var path []xml.Name
	err = plain(raw, func(depth int, t xml.Token) {
		switch t := t.(type) {
		case xml.StartElement:
			path = append(path[:depth], t.Name)
			if depth == 0 {
				for _, a := range t.Attr {
					if a.Name.Space == "" && a.Name.Local == "InResponseTo" {
						o.request = a.Value
					}
				}
			}
			// By their names alone: one that is in no namespace, or in another, is as much out of place.
			if t.Name.Local == "Assertion" || t.Name.Local == "EncryptedAssertion" {
				assertions++
				o.hidden = t.Name.Local == "EncryptedAssertion"
			}
		case xml.CharData:
			if depth == 2 && path[1] == (xml.Name{Space: assertionNS, Local: "Issuer"}) {
				o.Issuer += string(t)
			}
		}
	})
	if err != nil {
		return nil, err
	}
	o.Issuer = strings.TrimSpace(o.Issuer)
	if path[0] != (xml.Name{Space: protocolNS, Local: "Response"}) {
		return nil, errors.New("this is no SAML answer")
	}
	// An answer that says why nobody was signed in has none.
	if assertions > 1 {
		return nil, errors.New("the answer has more than one assertion")
	}
	return o, nil
}

// plain reads XML once from its start to its end, and gives every token with how deep it is.
func plain(raw []byte, each func(depth int, t xml.Token)) error {
	d := xml.NewDecoder(bytes.NewReader(raw))
	depth, seen := 0, 0
	for n := 0; ; n++ {
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			if seen == 0 {
				return errors.New("there is no XML in it")
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("the XML cannot be read: %w", err)
		}
		if n > maxTokens {
			return errors.New("the XML is too long")
		}
		switch t := t.(type) {
		case xml.Directive:
			// <!DOCTYPE and <!ENTITY. SAML has no use for either.
			return errors.New("the XML has a document type, which is not read")
		case xml.ProcInst:
			if t.Target != "xml" {
				return errors.New("the XML has an instruction for another program")
			}
		case xml.StartElement:
			if depth == 0 {
				seen++
			}
			if depth >= maxDepth || seen > 1 {
				return errors.New("the XML is not in the form of an answer")
			}
			each(depth, t)
			depth++
			continue
		case xml.EndElement:
			depth--
		}
		each(depth, t)
	}
}

// Read checks an answer and says what is in it. What is given back comes out of the part that the
// provider signed, and from nowhere else.
func (p *SAML) Read(o *Outside) (*Answer, error) {
	if o.Issuer != "" && o.Issuer != p.fields.Issuer {
		return nil, fmt.Errorf("the answer is from %q, and the entity ID here is %q", o.Issuer, p.fields.Issuer)
	}
	// The library asks which requests the answer may be to. Which it is to is known here only when the
	// browser that began it comes with its cookie (Answer.Request): what it says itself is given back,
	// and the library holds the signed part against it.
	var mayBe []string
	if o.request != "" {
		mayBe = []string{o.request}
	}
	sp := *p.sp
	once := &noted{}
	sp.ReplayCache = once
	a, err := sp.ParseXMLResponse(o.raw, mayBe, sp.AcsURL)
	if err != nil {
		return nil, says(err)
	}
	out := &Answer{ID: once.id, Until: once.until, Encrypted: o.hidden}
	if a.Subject == nil || out.ID == "" {
		return nil, errors.New("the assertion does not say who it is about")
	}
	// One confirmation and no choice: which of several was the one that counted would be a guess.
	if n := len(a.Subject.SubjectConfirmations); n != 1 {
		return nil, fmt.Errorf("the assertion has %d confirmations of its subject, and one is expected", n)
	}
	out.Request = a.Subject.SubjectConfirmations[0].SubjectConfirmationData.InResponseTo
	if out.Request == "" && !p.fields.AllowUnsolicited {
		return nil, errors.New("nobody asked for this answer")
	}
	if id := a.Subject.NameID; id != nil {
		out.Subject, out.Format = strings.TrimSpace(id.Value), id.Format
	}
	for _, s := range a.AttributeStatements {
		for _, v := range s.Attributes {
			if len(out.Attributes) >= maxAttributes {
				break
			}
			out.Attributes = append(out.Attributes, attribute(&v))
		}
	}
	return out, nil
}

// attribute is one attribute with its values as text.
func attribute(v *saml.Attribute) model.SAMLAttribute {
	out := model.SAMLAttribute{Name: v.Name, Friendly: v.FriendlyName, Values: []string{}}
	for _, one := range v.Values {
		if len(out.Values) >= maxGroups {
			break
		}
		text := one.Value
		if one.NameID != nil {
			text = one.NameID.Value
		}
		if text = strings.TrimSpace(text); text != "" {
			out.Values = append(out.Values, text)
		}
	}
	return out
}

// noted takes down the ID of the assertion that the library took. Whether it was taken before is for the
// database to say, which all servers of the installation share.
type noted struct {
	id    string
	until time.Time
}

func (n *noted) Consume(id string, until time.Time) error {
	n.id, n.until = id, until
	return nil
}

// says is why the library refused an answer. Its own words for it say nothing, as they could go to
// whoever sent the answer; these go to the log and to the admin who tries a provider out.
func says(err error) error {
	var why *saml.InvalidResponseError
	if errors.As(err, &why) && why.PrivateErr != nil {
		err = why.PrivateErr
	}
	var status saml.ErrBadStatus
	switch {
	case errors.As(err, &status):
		return fmt.Errorf("%w: %w", ErrProviderRefused, err)
	case strings.Contains(err.Error(), "RequireSignedResponseForCBC"):
		return errors.New("the assertion is encrypted with AES-CBC, which is taken only in an answer that is signed itself; AES-GCM is taken in any")
	case errors.Is(err, saml.ErrDecryptionFailed):
		return errors.New("the assertion could not be decrypted; the provider may have another certificate of dcimsum than this one")
	case errors.Is(err, saml.ErrCertificateNotValidNow):
		return errors.New("the certificate that the answer is signed with has ended, or has not begun")
	case errors.Is(err, saml.ErrUntrustedCertificate),
		// Without its certificate beside it, a signature by a new key is only one that does not fit.
		errors.Is(err, saml.ErrInvalidSignature) && !errors.Is(err, saml.ErrUnsupported):
		return fmt.Errorf("%w (%w)", ErrUnknownKey, err)
	case strings.Contains(err.Error(), "signature element not present"):
		// The library has no kind for it.
		return errors.New("neither the answer nor the assertion in it is signed")
	}
	return err
}

// Certificates reads certificates in PEM. A bare one in base64 is taken too, as providers show theirs.
func Certificates(text string) ([]*x509.Certificate, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("the certificate is missing")
	}
	if !strings.Contains(text, "-----BEGIN") {
		c, err := certificate(text)
		if err != nil {
			return nil, err
		}
		return []*x509.Certificate{c}, nil
	}
	var out []*x509.Certificate
	for rest := []byte(text); ; {
		var b *pem.Block
		if b, rest = pem.Decode(rest); b == nil {
			break
		}
		if b.Type != "CERTIFICATE" {
			return nil, errors.New("this has something other than certificates in it")
		}
		c, err := x509.ParseCertificate(b.Bytes)
		if err != nil {
			return nil, errors.New("this is not a certificate in PEM")
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil, errors.New("this is not a certificate in PEM")
	}
	return out, nil
}

// certificate reads one in base64, with or without breaks in it.
func certificate(text string) (*x509.Certificate, error) {
	der, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(text), ""))
	if err == nil {
		var c *x509.Certificate
		if c, err = x509.ParseCertificate(der); err == nil {
			return c, nil
		}
	}
	return nil, errors.New("this is not a certificate")
}

// CheckSigning says what is wrong with the certificates a provider is to sign with. One that has ended is
// in order: it is shown with its end, and nothing signed with it is taken.
func CheckSigning(text string) (pemText string, err error) {
	certs, err := Certificates(text)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	for _, c := range certs {
		if k, ok := c.PublicKey.(*rsa.PublicKey); ok && k.N.BitLen() < minRSA {
			return "", fmt.Errorf("the key of %s has %d bits, and %d are the least that is taken", subject(c), k.N.BitLen(), minRSA)
		}
		pem.Encode(&out, &pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})
	}
	return out.String(), nil
}
