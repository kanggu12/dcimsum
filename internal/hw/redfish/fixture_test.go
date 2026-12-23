package redfish

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// The fixture's made-up credential.
const fxUser, fxPass = "labadmin", "Lab-Redfish-Pass1"

// sessionsPath is where the fixture opens sessions, as the DMTF mockups link it.
const sessionsPath = "/redfish/v1/SessionService/Sessions"

// recorded is one recorded answer of a lab BMC (see TestLabRecordFixtures in internal/hw).
type recorded struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body,omitempty"`
	Text   string          `json:"text,omitempty"`
}

// fixture is a Redfish service that plays back the answers recorded from the lab's mockup
// BMCs, and plays the session service itself: logins, tokens and logouts, counted.
type fixture struct {
	t   *testing.T
	srv *httptest.Server
	// responses are the recorded answers by request URI.
	responses map[string]recorded
	// loginStatus, when set, is the answer to every login.
	loginStatus int
	// hook, when set, sees each request first and answers it by returning true.
	hook func(w http.ResponseWriter, r *http.Request) bool

	mu       sync.Mutex
	sessions map[string]string // session id to token
	logins   int
	logouts  int
	basic    int // requests signed with basic auth
	requests []string
	misses   []string
	next     int
}

// newFixture starts a fixture with a recorded mockup from testdata.
func newFixture(t *testing.T, file string) *fixture {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", file))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Responses map[string]recorded `json:"responses"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	f := &fixture{t: t, responses: doc.Responses, sessions: map[string]string{}}
	f.srv = httptest.NewTLSServer(f)
	t.Cleanup(f.srv.Close)
	return f
}

// newFixtureOwnCert is a fixture with a certificate of its own. Every httptest server shows
// the same built-in certificate, so two of them look like one BMC to a pin.
func newFixtureOwnCert(t *testing.T, file string) *fixture {
	t.Helper()
	f := newFixture(t, file)
	f.srv.Close()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "bmc"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	f.srv = httptest.NewUnstartedServer(f)
	f.srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	f.srv.StartTLS()
	t.Cleanup(f.srv.Close)
	return f
}

// addr is the fixture's host:port.
func (f *fixture) addr() string { return f.srv.Listener.Addr().String() }

// target is a target for the fixture, pinned to its certificate.
func (f *fixture) target() collect.BMCTarget {
	return collect.BMCTarget{Name: "fixture", Address: f.addr(), Protocol: "redfish", TLS: "pin", Username: fxUser, Password: fxPass, Pins: newPins()}
}

// counts are the logins and the requests signed with basic auth so far. The tests read them
// through here: the race detector does not see the network as an ordering.
func (f *fixture) counts() (logins, basic int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.logins, f.basic
}

// requested says whether a request URI was asked for.
func (f *fixture) requested(prefix string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.requests {
		if strings.HasPrefix(r, prefix) {
			return true
		}
	}
	return false
}

// askedFor says whether a request URI with a part in it was asked for.
func (f *fixture) askedFor(part string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.requests {
		if strings.Contains(r, part) {
			return true
		}
	}
	return false
}

// done checks what every read must leave behind: no session open, no request for an answer
// that was not recorded (the reader asked for something the real service was not asked for).
func (f *fixture) done() {
	f.t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.sessions) != 0 {
		f.t.Errorf("%d sessions left open", len(f.sessions))
	}
	if f.logins != f.logouts {
		f.t.Errorf("%d logins, %d logouts", f.logins, f.logouts)
	}
	if len(f.misses) != 0 {
		f.t.Errorf("requests not in the recording: %v", f.misses)
	}
}

func (f *fixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	uri := r.URL.RequestURI()
	f.mu.Lock()
	f.requests = append(f.requests, r.Method+" "+uri)
	f.mu.Unlock()
	if f.hook != nil && f.hook(w, r) {
		return
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == sessionsPath:
		f.login(w, r)
	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, sessionsPath+"/"):
		f.logout(w, r)
	case r.Method == http.MethodGet:
		// The service root is open; everything else needs a session or basic auth.
		if r.URL.Path != "/redfish/v1/" && r.URL.Path != "/redfish/v1" && !f.authorized(r) {
			answer(w, http.StatusUnauthorized, `{"error":{"code":"Base.1.0.NoValidSession","message":"no valid session"}}`)
			return
		}
		rec, ok := f.responses[uri]
		if !ok {
			f.mu.Lock()
			f.misses = append(f.misses, uri)
			f.mu.Unlock()
			answer(w, http.StatusNotFound, `{"error":{"code":"Base.1.0.ResourceMissingAtURI","message":"not recorded"}}`)
			return
		}
		if rec.Body != nil {
			answer(w, rec.Status, string(rec.Body))
		} else {
			w.WriteHeader(rec.Status)
			fmt.Fprint(w, rec.Text)
		}
	default:
		answer(w, http.StatusMethodNotAllowed, `{"error":{"code":"Base.1.0.OperationNotAllowed","message":"read-only"}}`)
	}
}

// login plays the session service.
func (f *fixture) login(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logins++
	if f.loginStatus != 0 {
		// Counted as a login that did not open a session.
		f.logouts++
		answer(w, f.loginStatus, `{"error":{"code":"Base.1.0.SessionLimitExceeded","message":"refused"}}`)
		return
	}
	var body struct{ UserName, Password string }
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.UserName != fxUser || body.Password != fxPass {
		f.logouts++
		answer(w, http.StatusUnauthorized, `{"error":{"code":"Base.1.0.ResourceAtUriUnauthorized","message":"bad credential"}}`)
		return
	}
	f.next++
	id, token := fmt.Sprint(f.next), fmt.Sprintf("token-%d", f.next)
	f.sessions[id] = token
	w.Header().Set("Location", sessionsPath+"/"+id)
	w.Header().Set("X-Auth-Token", token)
	answer(w, http.StatusCreated, fmt.Sprintf(`{"@odata.id":%q,"Id":%q,"UserName":%q}`, sessionsPath+"/"+id, id, fxUser))
}

// logout closes a session, only with its own token.
func (f *fixture) logout(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := strings.TrimPrefix(r.URL.Path, sessionsPath+"/")
	token, ok := f.sessions[id]
	if !ok || r.Header.Get("X-Auth-Token") != token {
		answer(w, http.StatusUnauthorized, `{"error":{"code":"Base.1.0.NoValidSession","message":"no valid session"}}`)
		return
	}
	delete(f.sessions, id)
	f.logouts++
	w.WriteHeader(http.StatusNoContent)
}

// authorized checks a request's token or basic auth.
func (f *fixture) authorized(r *http.Request) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if tok := r.Header.Get("X-Auth-Token"); tok != "" {
		for _, t := range f.sessions {
			if t == tok {
				return true
			}
		}
		return false
	}
	if u, p, ok := r.BasicAuth(); ok && u == fxUser && p == fxPass {
		f.basic++
		return true
	}
	return false
}

// answer writes a JSON answer.
func answer(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	fmt.Fprint(w, body)
}

// pins is an in-memory pin store that trusts the first certificate seen for an address.
type pins struct {
	mu     sync.Mutex
	m      map[string][32]byte
	checks int
}

// count is the number of checks so far.
func (p *pins) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.checks
}

func newPins() *pins { return &pins{m: map[string][32]byte{}} }

func (p *pins) Check(_ context.Context, address string, port int, cert *x509.Certificate) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.checks++
	k := net.JoinHostPort(address, fmt.Sprint(port))
	sum := sha256.Sum256(cert.Raw)
	if old, ok := p.m[k]; ok && old != sum {
		return collect.Errorf(collect.TLSPinChanged, "the certificate of %s changed", k)
	}
	p.m[k] = sum
	return nil
}
