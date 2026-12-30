package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/outbound"
	"github.com/kanggu12/dcimsum/internal/sso"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Sign-in with SAML 2.0 (internal/sso reads and checks what providers send). The browser takes a signed
// request to the provider and is sent back from a page there, with the answer in a form. A browser sends no
// cookie of dcimsum with a form that another site made. So the answer is checked and put aside first, and
// the browser led on to an address where it does send them; there the answer is held against the
// cookie that the sign-in was begun with, and the person signed in.

const (
	// samlCookie keeps a sign-in that is on its way in the browser that began it.
	samlCookie = "dcimsum_saml"
	// pickUp is how long an answer waits for its browser, which comes at once.
	pickUp = 2 * time.Minute
	// tryKeep is how long what came of a try can be looked at.
	tryKeep = 30 * time.Minute
	// readEvery is how often the metadata of a provider is read by itself, and readSoon how long is left
	// between two readings that something else is the reason for: a reading that failed, or an answer
	// signed with a certificate that is not known, which anyone can send.
	readEvery = 24 * time.Hour
	readSoon  = 10 * time.Minute
)

// samlKeys are dcimsum's own keys as they were opened last. Opening one takes a while.
type samlKeys struct {
	mu   sync.Mutex
	of   string
	keys []sso.SAMLKey
}

// samlOnTheWay is what samlCookie holds, with a seal: that the browser has it shows that this
// installation sent it off with this very request.
type samlOnTheWay struct {
	Request  string `json:"r"`
	Provider int64  `json:"p"`
	Next     string `json:"t"`
	// Until is in seconds.
	Until int64 `json:"e"`
}

// waiting is what is kept of an answer until it is fetched.
type waiting struct {
	sso.Answer
	// Next is the page that a sign-in begun at the provider asks for.
	Next string `json:"next,omitempty"`
	// Why is why the answer to a try was refused; empty when it was not.
	Why string `json:"why,omitempty"`
}

// SAMLKey is a key of dcimsum's own, without its private part.
type SAMLKey struct {
	ID int64 `json:"id"`
	model.SAMLCertificate
	InUse     bool         `json:"in_use" doc:"Whether requests are signed with it: the oldest does. Assertions can be encrypted to any of them."`
	CreatedAt model.Millis `json:"created_at"`
}

// SAMLSelf is dcimsum as SAML providers know it.
type SAMLSelf struct {
	EntityID      string    `json:"entity_id" doc:"What dcimsum is called at a provider, which is also the address of its metadata."`
	MetadataURL   string    `json:"metadata_url"`
	AnswerAddress string    `json:"answer_address" doc:"Where providers send people back to, by POST (the assertion consumer service)."`
	Keys          []SAMLKey `json:"keys" nullable:"false"`
}

// SAMLRead is what the metadata of a provider says, before it is stored.
type SAMLRead struct {
	Issuer       string          `json:"issuer" doc:"The provider's entity ID."`
	SignInURL    string          `json:"sign_in_url"`
	Certificates string          `json:"certificates" doc:"In PEM."`
	About        model.SAMLAbout `json:"about"`
}

// SAMLTry is what came of a try.
type SAMLTry struct {
	Done bool `json:"done" doc:"Whether the provider answered yet."`
	OK   bool `json:"ok" doc:"Whether the person of the answer could sign in."`
	// Detail is why not.
	Detail string       `json:"detail,omitempty"`
	Found  *FoundPerson `json:"found,omitempty"`
	Email  string       `json:"email,omitempty"`
	// NameID and Format are the identifier the provider gives the person.
	NameID     string                `json:"name_id,omitempty"`
	Format     string                `json:"format,omitempty"`
	Encrypted  bool                  `json:"encrypted"`
	Attributes []model.SAMLAttribute `json:"attributes" nullable:"false"`
}

func noPublicURL() *Problem {
	return problem(http.StatusConflict, "no_public_url", "SAML needs the address people open dcimsum at. Start the server with --public-url.")
}

func (s *Server) registerSAML(api huma.API) {
	const tag = "Users"
	huma.Register(api, op("getSAML", http.MethodGet, "/saml", admin, "What a SAML provider is told of dcimsum: its entity ID, its addresses and its certificates", tag),
		func(ctx context.Context, _ *struct{}) (*struct{ Body SAMLSelf }, error) {
			v, err := s.samlSelf(ctx)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &struct{ Body SAMLSelf }{Body: *v}, nil
		})

	ak := op("addSAMLKey", http.MethodPost, "/saml/keys", admin, "Make the key that dcimsum will have for SAML after the one it has", tag)
	ak.DefaultStatus = http.StatusCreated
	ak.Description += " Its certificate is in the metadata from now on, beside the one in use, so that providers know it before it is used. It is used once the older one is deleted." + notWithToken
	huma.Register(api, ak, func(ctx context.Context, _ *struct{}) (*struct{ Body SAMLSelf }, error) {
		if err := fromSession(ctx); err != nil {
			return nil, err
		}
		// The first is made with the rest of what a provider is told.
		if _, err := s.samlHere(ctx); err != nil {
			return nil, s.fail(ctx, err)
		}
		cert, private, err := sso.NewSAMLKey(time.Now())
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			have, err := s.store.SAMLKeys(ctx, tx)
			if err != nil {
				return nil, err
			}
			if len(have) > 1 {
				return nil, problem(http.StatusConflict, "in_use", "There is a next key already. Delete the one in use first.")
			}
			id, err := s.store.AddSAMLKey(ctx, tx, cert, func(id int64) ([]byte, error) { return s.vault.SealSAML(id, private) })
			return &edit{Action: "create", Entity: "saml_key", ID: id, Summary: fingerprint(cert)}, err
		})
		if err != nil {
			return nil, err
		}
		v, err := s.samlSelf(ctx)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &struct{ Body SAMLSelf }{Body: *v}, nil
	})

	dk := op("deleteSAMLKey", http.MethodDelete, "/saml/keys/{id}", admin, "Delete a key of dcimsum's own for SAML", tag)
	dk.DefaultStatus = http.StatusNoContent
	dk.Description += " With the one in use gone, the next is used. The only one stays." + notWithToken
	huma.Register(api, dk, func(ctx context.Context, in *IDInput) (*Empty, error) {
		if err := fromSession(ctx); err != nil {
			return nil, err
		}
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			have, err := s.store.SAMLKeys(ctx, tx)
			if err != nil {
				return nil, err
			}
			for _, k := range have {
				if k.ID != in.ID {
					continue
				}
				if len(have) == 1 {
					return nil, problem(http.StatusConflict, "in_use", "This is the only key. Make the next one first.")
				}
				return &edit{Action: "delete", Entity: "saml_key", ID: k.ID, Summary: fingerprint(k.Certificate)}, s.store.DeleteSAMLKey(ctx, tx, k.ID)
			}
			return nil, store.ErrNotFound
		})
		return nil, err
	})

	type ReadInput struct {
		Body struct {
			URL string `json:"url,omitempty" maxLength:"2048" doc:"Where the provider's metadata is."`
			XML string `json:"xml,omitempty" doc:"The metadata itself, in place of its address."`
			CA  string `json:"ca,omitempty" maxLength:"65536" doc:"Certificates in PEM to trust for the address beside the system's."`
		}
	}
	rm := op("readSAMLMetadata", http.MethodPost, "/saml/metadata", admin, "Read the metadata of a SAML provider and say what is in it; nothing is stored", tag)
	rm.Description += notWithToken
	takesUpTo(&rm, 5<<20)
	huma.Register(api, rm, func(ctx context.Context, in *ReadInput) (*struct{ Body SAMLRead }, error) {
		if err := fromSession(ctx); err != nil {
			return nil, err
		}
		at, text := strings.TrimSpace(in.Body.URL), strings.TrimSpace(in.Body.XML)
		var m *sso.SAMLMetadata
		var err error
		switch {
		case (at == "") == (text == ""):
			return nil, fieldProblem("url", "required", "Send the address of the metadata, or the metadata itself.")
		case at != "":
			if m, err = sso.FetchMetadata(ctx, at, in.Body.CA, s.cfg.AllowThisHost, time.Now()); err != nil {
				return nil, fieldProblem("url", "unusable", truncate(plainError(err), 1000))
			}
		default:
			if m, err = sso.ReadMetadata([]byte(text), time.Now()); err != nil {
				return nil, fieldProblem("xml", "unusable", upperFirst(truncate(err.Error(), 1000))+".")
			}
		}
		out := SAMLRead{Issuer: m.EntityID, SignInURL: m.SignInURL, Certificates: m.Certificates}
		out.About = *sso.About(&model.IdentityProviderFields{Issuer: m.EntityID, SignInURL: m.SignInURL, Certificates: m.Certificates})
		return &struct{ Body SAMLRead }{Body: out}, nil
	})

	type Begun struct {
		Address string `json:"address" doc:"Where the browser goes to sign in at the provider."`
		Try     string `json:"try" doc:"What the answer is asked for with."`
	}
	tr := op("tryIdentityProvider", http.MethodPost, "/identity-providers/{id}/tries", admin, "Begin a try of a SAML provider: a sign-in that signs nobody in and shows what the provider sends", tag)
	tr.DefaultStatus = http.StatusCreated
	tr.Description += " It works for a provider that is off too. After the sign-in there the browser is led to the page Users, which shows what came." + notWithToken
	huma.Register(api, tr, func(ctx context.Context, in *IDInput) (*struct{ Body Begun }, error) {
		if err := fromSession(ctx); err != nil {
			return nil, err
		}
		p, err := s.samlProvider(ctx, in.ID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		side, err := s.samlSide(ctx, p)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		out := Begun{Try: auth.Random(24)}
		var request string
		if out.Address, request, err = side.Address(out.Try); err != nil {
			return nil, s.fail(ctx, err)
		}
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			return &edit{Action: "try", Entity: "identity_provider", ID: p.ID, Summary: p.Name},
				s.store.AddSAMLAnswer(ctx, tx, &store.SAMLAnswer{TokenHash: auth.HashToken(out.Try), ProviderID: p.ID, UserID: &principal(ctx).UserID, Request: request, ExpiresAt: later(tryKeep)})
		})
		if err != nil {
			return nil, err
		}
		return &struct{ Body Begun }{Body: out}, nil
	})

	type TryInput struct {
		ID  int64  `path:"id" minimum:"1"`
		Try string `path:"try" maxLength:"100"`
	}
	gt := op("getIdentityProviderTry", http.MethodGet, "/identity-providers/{id}/tries/{try}", admin, "What came of a try of a SAML provider", tag)
	gt.Description += " Only for the admin who began it, for half an hour. It is read with the provider's settings as they are now."
	huma.Register(api, gt, func(ctx context.Context, in *TryInput) (*struct{ Body SAMLTry }, error) {
		p, err := s.samlProvider(ctx, in.ID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		row, err := s.store.GetSAMLAnswer(ctx, s.store.Read(), auth.HashToken(in.Try))
		if err == nil && (row.ProviderID != p.ID || row.UserID == nil || *row.UserID != principal(ctx).UserID) {
			err = store.ErrNotFound
		}
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		out, err := s.triedSAML(ctx, p, row.Answer)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &struct{ Body SAMLTry }{Body: out}, nil
	})

	s.registerSAMLWay(api)
}

// registerSAMLWay are the addresses a browser and a provider come to.
func (s *Server) registerSAMLWay(api huma.API) {
	const tag = "Sign-in"
	mo := op("getSAMLMetadata", http.MethodGet, "/auth/saml/metadata", public, "dcimsum's metadata for SAML providers, as XML", tag)
	mo.Description = "The address is also dcimsum's entity ID."
	type MetadataOutput struct {
		ContentType string `header:"Content-Type"`
		Disposition string `header:"Content-Disposition"`
		Body        []byte
	}
	mo.Responses = map[string]*huma.Response{"200": {Description: "The metadata", Content: map[string]*huma.MediaType{"application/samlmetadata+xml": {}}}}
	huma.Register(api, mo, func(ctx context.Context, _ *struct{}) (*MetadataOutput, error) {
		here, err := s.samlHere(ctx)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		b, err := here.Metadata()
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &MetadataOutput{ContentType: "application/samlmetadata+xml", Disposition: `inline; filename="dcimsum-saml.xml"`, Body: b}, nil
	})

	type StartInput struct {
		ID   int64  `path:"id" minimum:"1"`
		Next string `query:"next" maxLength:"2000" doc:"The page to come back to."`
	}
	st := op("startSAML", http.MethodGet, "/auth/saml/{id}/start", public, "Go to a SAML provider to sign in", tag)
	st.DefaultStatus = http.StatusSeeOther
	st.Description = "For a browser: the answer leads to the provider, and that one back here. Scripts use a token."
	huma.Register(api, st, func(ctx context.Context, in *StartInput) (*Away, error) {
		p, err := s.samlProvider(ctx, in.ID)
		if err == nil && !p.Enabled {
			err = store.ErrNotFound
		}
		if errors.Is(err, store.ErrNotFound) {
			err = problem(http.StatusNotFound, "provider_failed", "Nobody can sign in with this provider now.")
		}
		if err != nil {
			return s.samlRefused(ctx, err), nil
		}
		// A signature takes a few milliseconds, and anyone can ask for one.
		if err := outsideGate.Enter(from(ctx)); err != nil {
			return s.samlRefused(ctx, busy()), nil
		}
		defer outsideGate.Leave(from(ctx))
		side, err := s.samlSide(ctx, p)
		if err != nil {
			s.log.Error("beginning a sign-in with SAML", "provider", p.Name, "error", err)
			return s.samlRefused(ctx, err), nil
		}
		at, request, err := side.Address("")
		if err != nil {
			s.log.Error("beginning a sign-in with SAML", "provider", p.Name, "error", err)
			return s.samlRefused(ctx, providerFailed()), nil
		}
		return &Away{Status: http.StatusSeeOther, Location: at, SetCookie: []http.Cookie{
			s.samlCookie(ctx, s.sealWay(samlOnTheWay{Request: request, Provider: p.ID, Next: s.ownPage(in.Next), Until: time.Now().Add(tryTime).Unix()}), int(tryTime.Seconds()))}}, nil
	})

	ac := op("takeSAML", http.MethodPost, "/auth/saml/acs", public, "Take the answer of a SAML provider (the assertion consumer service)", tag)
	ac.DefaultStatus = http.StatusSeeOther
	ac.Description = "The address to give a provider, which has the browser post a form with SAMLResponse here. The answer is checked and put aside, and the browser is led on to fetch it."
	ac.Metadata["form"] = true
	type FormInput struct {
		RawBody []byte `contentType:"application/x-www-form-urlencoded"`
	}
	huma.Register(api, ac, func(ctx context.Context, in *FormInput) (*Away, error) {
		form, err := url.ParseQuery(string(in.RawBody))
		if err != nil {
			return s.samlRefused(ctx, problem(http.StatusBadRequest, "bad_request", "This is not a form.")), nil
		}
		if err := outsideGate.Enter(from(ctx)); err != nil {
			return s.samlRefused(ctx, busy()), nil
		}
		defer outsideGate.Leave(from(ctx))
		return s.takeSAML(ctx, form.Get("SAMLResponse"), form.Get("RelayState")), nil
	})

	type BackInput struct {
		Token string `query:"t" maxLength:"100"`
		Way   string `cookie:"dcimsum_saml"`
	}
	fi := op("finishSAML", http.MethodGet, "/auth/saml/finish", public, "Fetch the answer of a SAML provider and be signed in", tag)
	fi.DefaultStatus = http.StatusSeeOther
	fi.Description = "Where the browser is led after the answer was taken. It answers with a session cookie and leads to the page the sign-in was begun on, or to the sign-in page with the reason."
	huma.Register(api, fi, func(ctx context.Context, in *BackInput) (*Away, error) {
		return s.finishSAML(ctx, in.Token, in.Way), nil
	})
}

// later is so long from now.
func later(d time.Duration) model.Millis { return model.Millis(time.Now().Add(d).UnixMilli()) }

// withAbout is a provider with what its settings come to, for a SAML one.
func withAbout(p *model.IdentityProvider) *model.IdentityProvider {
	if p != nil && p.Kind == "saml" {
		p.SAML = sso.About(&p.IdentityProviderFields)
	}
	return p
}

// provider is one provider as the API shows it.
func (s *Server) provider(ctx context.Context, q store.Querier, id int64) (*model.IdentityProvider, error) {
	p, err := s.store.GetIdentityProvider(ctx, q, id)
	return withAbout(p), err
}

// samlProvider is a provider that speaks SAML.
func (s *Server) samlProvider(ctx context.Context, id int64) (*model.IdentityProvider, error) {
	p, err := s.store.GetIdentityProvider(ctx, s.store.Read(), id)
	if err == nil && p.Kind != "saml" {
		return nil, store.ErrNotFound
	}
	return p, err
}

// fingerprint names a key in the audit log.
func fingerprint(certificate string) string {
	a := sso.About(&model.IdentityProviderFields{Certificates: certificate})
	if len(a.Certificates) == 0 {
		return ""
	}
	return a.Certificates[0].SHA256
}

// samlHere is dcimsum with its keys. The first key is made when it is first asked for. The address is the
// one the server was started with, never the one a request says it was sent to: whoever sends an
// answer could otherwise say that dcimsum is the application the answer is for.
func (s *Server) samlHere(ctx context.Context) (*sso.Here, error) {
	if s.cfg.PublicURL == "" {
		return nil, noPublicURL()
	}
	s.saml.mu.Lock()
	defer s.saml.mu.Unlock()
	rows, err := s.store.SAMLKeys(ctx, s.store.Read())
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		cert, private, err := sso.NewSAMLKey(time.Now())
		if err != nil {
			return nil, err
		}
		err = s.store.Write(ctx, func(tx *sql.Tx) error {
			// Another server may have made one in the meantime.
			if rows, err = s.store.SAMLKeys(ctx, tx); err != nil || len(rows) > 0 {
				return err
			}
			if _, err = s.store.AddSAMLKey(ctx, tx, cert, func(id int64) ([]byte, error) { return s.vault.SealSAML(id, private) }); err != nil {
				return err
			}
			rows, err = s.store.SAMLKeys(ctx, tx)
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	of := ""
	for _, r := range rows {
		of += r.Certificate
	}
	if of != s.saml.of {
		var keys []sso.SAMLKey
		for _, r := range rows {
			private, err := s.vault.OpenSAML(r.ID, r.Sealed)
			if err != nil {
				return nil, err
			}
			k, err := sso.OpenSAMLKey(r.Certificate, private)
			if err != nil {
				return nil, err
			}
			keys = append(keys, k)
		}
		s.saml.of, s.saml.keys = of, keys
	}
	return &sso.Here{Base: strings.TrimRight(s.cfg.PublicURL, "/"), Keys: s.saml.keys}, nil
}

// samlSelf is what providers are told.
func (s *Server) samlSelf(ctx context.Context) (*SAMLSelf, error) {
	here, err := s.samlHere(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.store.SAMLKeys(ctx, s.store.Read())
	if err != nil {
		return nil, err
	}
	out := &SAMLSelf{EntityID: here.EntityID(), MetadataURL: here.EntityID(), AnswerAddress: here.AnswerAddress(), Keys: []SAMLKey{}}
	for i, r := range rows {
		k := SAMLKey{ID: r.ID, InUse: i == 0, CreatedAt: r.CreatedAt}
		if a := sso.About(&model.IdentityProviderFields{Certificates: r.Certificate}); len(a.Certificates) > 0 {
			k.SAMLCertificate = a.Certificates[0]
		}
		out.Keys = append(out.Keys, k)
	}
	return out, nil
}

func (s *Server) samlSide(ctx context.Context, p *model.IdentityProvider) (*sso.SAML, error) {
	here, err := s.samlHere(ctx)
	if err != nil {
		return nil, err
	}
	return here.Provider(&p.IdentityProviderFields)
}

// checkSAML says what is wrong with a SAML provider's fields. With the address of the metadata alone, the
// rest is read from there.
func (s *Server) checkSAML(ctx context.Context, f *model.IdentityProviderFields) error {
	if s.cfg.PublicURL == "" {
		return noPublicURL()
	}
	f.MetadataURL, f.Issuer, f.SignInURL, f.Certificates = strings.TrimSpace(f.MetadataURL), strings.TrimSpace(f.Issuer), strings.TrimSpace(f.SignInURL), strings.TrimSpace(f.Certificates)
	if f.MetadataURL != "" {
		if _, err := outbound.CheckURL(f.MetadataURL, s.cfg.AllowThisHost); err != nil {
			return fieldProblem("metadata_url", "invalid", upperFirst(err.Error())+".")
		}
		if f.Issuer == "" && f.SignInURL == "" && f.Certificates == "" {
			m, err := sso.FetchMetadata(ctx, f.MetadataURL, f.CA, s.cfg.AllowThisHost, time.Now())
			if err != nil {
				return fieldProblem("metadata_url", "unusable", truncate(plainError(err), 1000))
			}
			f.Issuer, f.SignInURL, f.Certificates = m.EntityID, m.SignInURL, m.Certificates
		}
	}
	if f.Issuer == "" {
		return fieldProblem("issuer", "required", "The provider's entity ID is missing.")
	}
	if f.SignInURL == "" {
		return fieldProblem("sign_in_url", "required", "The address to sign in at is missing.")
	}
	if err := sso.CheckSignIn(f.SignInURL); err != nil {
		return fieldProblem("sign_in_url", "invalid", upperFirst(err.Error())+".")
	}
	certs, err := sso.CheckSigning(f.Certificates)
	if err != nil {
		return fieldProblem("certificates", "invalid", upperFirst(err.Error())+".")
	}
	f.Certificates = certs
	return nil
}

// noteRead notes that a provider's metadata was read just now, when what is stored of it is new: whoever
// stored it read it a moment ago.
func (s *Server) noteRead(ctx context.Context, tx *sql.Tx, id int64, f *model.IdentityProviderFields, before *model.IdentityProvider) error {
	if f.Kind != "saml" || f.MetadataURL == "" || before != nil && before.MetadataURL == f.MetadataURL && before.Certificates == f.Certificates {
		return nil
	}
	_, err := s.store.ReadMetadata(ctx, tx, id, f.SignInURL, f.Certificates, "")
	return err
}

// testSAML is whether a provider's metadata can be read and is of it, and whether one of its certificates is
// good today. Where the metadata has no address there is nobody to ask.
func (s *Server) testSAML(ctx context.Context, p *model.IdentityProvider) error {
	if p.MetadataURL != "" {
		m, err := sso.FetchMetadata(ctx, p.MetadataURL, p.CA, s.cfg.AllowThisHost, time.Now())
		if err != nil {
			return err
		}
		if m.EntityID != p.Issuer {
			return fmt.Errorf("the metadata is of another provider, %q", m.EntityID)
		}
	}
	now := model.Now()
	for _, c := range sso.About(&p.IdentityProviderFields).Certificates {
		if c.NotBefore <= now && now < c.NotAfter {
			return nil
		}
	}
	return errors.New("none of the provider's certificates is good today")
}

// oneOfIssuer refuses a second SAML provider with the same entity ID: an answer says which provider it is
// from by that alone.
func (s *Server) oneOfIssuer(ctx context.Context, tx *sql.Tx, id int64, f *model.IdentityProviderFields) error {
	if f.Kind != "saml" {
		return nil
	}
	all, err := s.store.ListIdentityProviders(ctx, store.Seen(tx))
	if err != nil {
		return err
	}
	for _, p := range all {
		if p.ID != id && p.Kind == "saml" && p.Issuer == f.Issuer {
			return fieldProblem("issuer", "taken", "The provider "+p.Name+" has this entity ID.")
		}
	}
	return nil
}

// readAgain reads a provider's metadata from its address and stores what it says now. changed is whether
// that is something else than before.
func (s *Server) readAgain(ctx context.Context, p *model.IdentityProvider) (changed bool, err error) {
	m, failed := sso.FetchMetadata(ctx, p.MetadataURL, p.CA, s.cfg.AllowThisHost, time.Now())
	if failed == nil && m.EntityID != p.Issuer {
		failed = fmt.Errorf("the metadata is of another provider now, %q", m.EntityID)
	}
	if failed != nil {
		m = &sso.SAMLMetadata{}
	}
	err = s.store.Write(ctx, func(tx *sql.Tx) error {
		why := ""
		if failed != nil {
			why = truncate(failed.Error(), 1000)
		}
		before, err := s.store.GetIdentityProvider(ctx, store.Seen(tx), p.ID)
		if err != nil {
			return err
		}
		if before.MetadataURL != p.MetadataURL || before.Issuer != p.Issuer {
			// It was set up anew while the other was read.
			return nil
		}
		if changed, err = s.store.ReadMetadata(ctx, tx, p.ID, m.SignInURL, m.Certificates, why); err != nil || !changed {
			return err
		}
		after, err := s.store.GetIdentityProvider(ctx, store.Seen(tx), p.ID)
		if err != nil {
			return err
		}
		return s.audit(ctx, tx, &edit{Action: "update", Entity: "identity_provider", ID: p.ID, Summary: p.Name + " (metadata)", Before: before, After: after})
	})
	if err != nil {
		return false, err
	}
	if changed {
		s.audited()
	}
	s.events.Changed("identity_provider", p.ID)
	return changed, failed
}

// readsByItself is whether a provider's metadata is read without anyone asking. Over http whoever is on the way
// could put a certificate of their own into it, and sign in as anybody.
func readsByItself(p *model.IdentityProvider) bool {
	return p.Kind == "saml" && strings.HasPrefix(strings.ToLower(p.MetadataURL), "https://")
}

// readBefore is whether the metadata was read, or tried to, within d.
func readBefore(p *model.IdentityProvider, d time.Duration) bool {
	return p.MetadataAt != nil && time.Since(p.MetadataAt.Time()) < d
}

// KeepSAML does every hour until ctx ends what is to be done for sign-ins with SAML by itself: it deletes
// what was kept of them for a moment, and with read it reads the metadata of the providers that is a day
// old.
func (s *Server) KeepSAML(ctx context.Context, read bool) {
	hourly := time.NewTicker(time.Hour)
	defer hourly.Stop()
	for {
		if err := s.store.Write(ctx, func(tx *sql.Tx) error { return s.store.DeleteOldSAML(ctx, tx) }); err != nil && ctx.Err() == nil {
			s.log.Warn("deleting the answers of SAML providers that nobody fetched", "error", err)
		}
		if read {
			s.readOldMetadata(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-hourly.C:
		}
	}
}

// readOldMetadata reads the metadata that is a day old, and that whose last reading failed.
func (s *Server) readOldMetadata(ctx context.Context) {
	all, err := s.store.ListIdentityProviders(ctx, s.store.Read())
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("looking for SAML providers", "error", err)
		}
		return
	}
	for i := range all {
		p := &all[i]
		if !readsByItself(p) || readBefore(p, readEvery) && p.MetadataError == "" || readBefore(p, readSoon) {
			continue
		}
		if changed, err := s.readAgain(ctx, p); err != nil && ctx.Err() == nil {
			s.log.Warn("reading the metadata of a SAML provider", "provider", p.Name, "error", err)
		} else if changed {
			s.log.Info("a SAML provider has another certificate or address now", "provider", p.Name)
		}
	}
}

// readSAML checks an answer with its provider's settings. When it is signed with a certificate that is not
// known, the metadata is read again first: the provider may have changed it today.
func (s *Server) readSAML(ctx context.Context, p *model.IdentityProvider, o *sso.Outside) (*sso.Answer, error) {
	side, err := s.samlSide(ctx, p)
	if err != nil {
		return nil, err
	}
	a, err := side.Read(o)
	if !errors.Is(err, sso.ErrUnknownKey) || !readsByItself(p) || readBefore(p, readSoon) {
		return a, err
	}
	// On a morning with a new certificate many come at once. One of them has the metadata read, and the others wait for it.
	s.rereading.Lock()
	defer s.rereading.Unlock()
	now, gerr := s.store.GetIdentityProvider(ctx, s.store.Read(), p.ID)
	if gerr != nil {
		return nil, gerr
	}
	if !readBefore(now, readSoon) {
		// Whoever sent the answer did not do this.
		quiet := context.WithValue(ctx, principalKey, (*auth.Principal)(nil))
		if _, rerr := s.readAgain(quiet, now); rerr != nil {
			return a, err
		}
		// Also when nothing was changed by it: another server may have read them, and written them down, meanwhile.
		if now, gerr = s.store.GetIdentityProvider(ctx, s.store.Read(), p.ID); gerr != nil {
			return nil, gerr
		}
	}
	if now.Certificates == p.Certificates {
		return a, err
	}
	if side, err = s.samlSide(ctx, now); err != nil {
		return nil, err
	}
	return side.Read(o)
}

// takeSAML checks what a provider had a browser post, and puts it aside for that browser.
func (s *Server) takeSAML(ctx context.Context, posted, relay string) *Away {
	o, err := sso.Open(posted)
	// A try is known by what the provider was given to send back, whatever else is wrong with its answer:
	// what that is, is what the admin wants to know.
	if relay != "" && len(relay) <= 100 {
		row, rerr := s.store.GetSAMLAnswer(ctx, s.store.Read(), auth.HashToken(relay))
		if rerr == nil && row.UserID != nil {
			return s.takeTry(ctx, row, relay, o, err)
		}
	}
	refuse := func(provider string, why error) *Away {
		s.refusals.add("", request(ctx).IP, "SAML"+provider+": "+truncate(why.Error(), 500))
		if errors.Is(why, sso.ErrProviderRefused) {
			return s.samlRefused(ctx, problem(http.StatusForbidden, "provider_refused", "The provider did not sign you in."))
		}
		var p *Problem
		if errors.As(why, &p) {
			return s.samlRefused(ctx, p)
		}
		return s.samlRefused(ctx, providerFailed())
	}
	if err != nil {
		return refuse("", err)
	}
	all, err := s.store.ListIdentityProviders(ctx, s.store.Read())
	if err != nil {
		return s.samlRefused(ctx, err)
	}
	var p *model.IdentityProvider
	for i := range all {
		if all[i].Kind == "saml" && all[i].Enabled && all[i].Issuer == o.Issuer {
			p = &all[i]
		}
	}
	if p == nil {
		return refuse("", fmt.Errorf("nobody signs in here with the provider %q", truncate(o.Issuer, 200)))
	}
	a, err := s.readSAML(ctx, p, o)
	if err != nil {
		return refuse(" "+p.Name, err)
	}
	w := waiting{Answer: *a}
	if a.Request == "" {
		w.Next = s.ownPage(relay)
	}
	b, err := json.Marshal(w)
	if err != nil {
		return s.samlRefused(ctx, err)
	}
	token := auth.Random(32)
	err = s.store.Write(ctx, func(tx *sql.Tx) error {
		if err := s.useAssertion(ctx, tx, p.ID, a); err != nil {
			return err
		}
		return s.store.AddSAMLAnswer(ctx, tx, &store.SAMLAnswer{TokenHash: auth.HashToken(token), ProviderID: p.ID, Request: a.Request, Answer: string(b), ExpiresAt: later(pickUp)})
	})
	if errors.Is(err, store.ErrUsed) {
		s.refusals.add("", request(ctx).IP, "SAML "+p.Name+": "+err.Error())
		return s.samlRefused(ctx, problem(http.StatusConflict, "sign_in_expired", "This answer was used before; sign in again."))
	}
	if err != nil {
		return s.samlRefused(ctx, err)
	}
	return &Away{Status: http.StatusSeeOther, Location: s.base + sso.SAMLPath + "/finish?t=" + url.QueryEscape(token)}
}

// useAssertion takes an assertion down as used.
func (s *Server) useAssertion(ctx context.Context, tx *sql.Tx, provider int64, a *sso.Answer) error {
	sum := sha256.Sum256([]byte(a.ID))
	// A little longer than it could be taken, as the servers' clocks differ too.
	return s.store.UseAssertion(ctx, tx, provider, hex.EncodeToString(sum[:]), model.Millis(a.Until.Add(time.Minute).UnixMilli()))
}

// takeTry keeps what came of an admin's try, or why it was refused, and leads back to the page that shows
// it. Nobody is signed in by it.
func (s *Server) takeTry(ctx context.Context, row *store.SAMLAnswer, relay string, o *sso.Outside, err error) *Away {
	var w waiting
	var p *model.IdentityProvider
	if err == nil {
		p, err = s.samlProvider(ctx, row.ProviderID)
	}
	if err == nil {
		var a *sso.Answer
		if a, err = s.readSAML(ctx, p, o); err == nil {
			w.Answer = *a
			if a.Request != row.Request {
				err = errors.New("this is the answer to another request than the one of this try")
			}
		}
	}
	werr := s.store.Write(ctx, func(tx *sql.Tx) error {
		if err == nil {
			if err = s.useAssertion(ctx, tx, p.ID, &w.Answer); err != nil && !errors.Is(err, store.ErrUsed) {
				return err
			}
		}
		if err != nil {
			w = waiting{Why: truncate(err.Error(), 1000)}
		}
		b, err := json.Marshal(w)
		if err != nil {
			return err
		}
		return s.store.FillSAMLAnswer(ctx, tx, row.TokenHash, string(b))
	})
	if werr != nil {
		return s.samlRefused(ctx, werr)
	}
	return &Away{Status: http.StatusSeeOther, Location: s.base + "/users/providers?" + url.Values{"provider": {itoa(int(row.ProviderID))}, "try": {relay}}.Encode()}
}

// triedSAML is what came of a try, read with the settings of now.
func (s *Server) triedSAML(ctx context.Context, p *model.IdentityProvider, answer string) (SAMLTry, error) {
	out := SAMLTry{Attributes: []model.SAMLAttribute{}}
	var w waiting
	if answer == "" || json.Unmarshal([]byte(answer), &w) != nil {
		return out, nil
	}
	out.Done, out.Detail = true, w.Why
	if w.Why != "" {
		return out, nil
	}
	out.NameID, out.Format, out.Encrypted = w.Subject, w.Format, w.Encrypted
	out.Attributes = append(out.Attributes, w.Attributes...)
	who, email, err := w.Person(&p.IdentityProviderFields)
	out.Email = email
	found, ferr := s.foundPerson(ctx, p, who)
	if ferr != nil {
		return out, ferr
	}
	out.Found = found
	if err != nil {
		out.Detail = err.Error()
		return out, nil
	}
	out.OK = out.Found.Role != ""
	return out, nil
}

// finishSAML signs in the browser that comes for an answer, if it is the one that asked for it.
func (s *Server) finishSAML(ctx context.Context, token, way string) *Away {
	expired := problem(http.StatusBadRequest, "sign_in_expired", "This sign-in was begun too long ago or in another browser.")
	var row *store.SAMLAnswer
	err := s.store.Write(ctx, func(tx *sql.Tx) (err error) {
		row, err = s.store.TakeSAMLAnswer(ctx, tx, auth.HashToken(token))
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		err = expired
	}
	if err != nil {
		return s.samlRefused(ctx, err)
	}
	var w waiting
	if err := json.Unmarshal([]byte(row.Answer), &w); err != nil {
		return s.samlRefused(ctx, err)
	}
	p, err := s.store.GetIdentityProvider(ctx, s.store.Read(), row.ProviderID)
	if err != nil {
		return s.samlRefused(ctx, err)
	}
	next := w.Next
	if row.Request != "" || !p.AllowUnsolicited {
		t, ok := s.openWay(way)
		if !ok || t.Request != row.Request || t.Provider != p.ID {
			return s.samlRefused(ctx, expired)
		}
		next = t.Next
	}
	who, _, err := w.Person(&p.IdentityProviderFields)
	if err != nil {
		s.log.Error("a sign-in with an identity provider failed", "provider", p.Name, "ip", request(ctx).IP, "error", err)
		return s.samlRefused(ctx, problem(http.StatusForbidden, "no_name", "The provider gives no user name that can be used here."))
	}
	cookie, _, err := s.welcome(ctx, p, who, nil)
	if err != nil {
		s.refusals.add(who.Username, request(ctx).IP, codeIn(err))
		return s.samlRefused(ctx, err)
	}
	return &Away{Status: http.StatusSeeOther, Location: s.ownPage(next), SetCookie: []http.Cookie{cookie, s.samlCookie(ctx, "", -1)}}
}

// samlRefused leads to the sign-in page with the reason.
func (s *Server) samlRefused(ctx context.Context, err error) *Away {
	out := s.notSignedIn(ctx, err)
	out.SetCookie = []http.Cookie{s.samlCookie(ctx, "", -1)}
	return out
}

// samlCookie makes the cookie of a sign-in on its way. It is Lax as the others are: the browser brings it
// when it is led from the answer to where that is fetched.
func (s *Server) samlCookie(ctx context.Context, value string, maxAge int) http.Cookie {
	c := s.cookie(ctx, value, maxAge)
	c.Name, c.Path = samlCookie, s.base+sso.SAMLPath
	return c
}

// sealWay writes a sign-in on its way with a seal that only this installation can make.
func (s *Server) sealWay(t samlOnTheWay) string {
	b, _ := json.Marshal(t)
	return base64.RawURLEncoding.EncodeToString(b) + "." + base64.RawURLEncoding.EncodeToString(s.waySeal(b))
}

func (s *Server) waySeal(b []byte) []byte {
	h := hmac.New(sha256.New, s.vault.Derive("sign-in with SAML"))
	h.Write(b)
	return h.Sum(nil)
}

// openWay reads what sealWay wrote. One that is changed, made by someone else or too old is none.
func (s *Server) openWay(text string) (t samlOnTheWay, ok bool) {
	body, seal, _ := strings.Cut(text, ".")
	b, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return t, false
	}
	have, err := base64.RawURLEncoding.DecodeString(seal)
	if err != nil || !hmac.Equal(have, s.waySeal(b)) || json.Unmarshal(b, &t) != nil {
		return t, false
	}
	return t, t.Request != "" && time.Now().Unix() < t.Until
}
