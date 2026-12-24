package redfish

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kanggu12/dcimsum/internal/bound"
	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
)

const (
	// probeTimeout bounds the first look at /redfish/v1: an address with nothing on 443 should
	// move on to IPMI soon, not after the whole read's time.
	probeTimeout = 8 * time.Second
	// dialTimeout bounds one TCP connect when no access path dials for us.
	dialTimeout = 5 * time.Second
	// logoutTimeout bounds the session logout, which runs even when the read was stopped:
	// a session left open holds one of the few the BMC has.
	logoutTimeout = 10 * time.Second
	// maxBody is the most one reply may hold. A sensors collection of a large server is a
	// few hundred KiB; anything near this is not a BMC answering.
	maxBody = 8 << 20
	// maxLook is the same for what nobody signed in to: the service root is a few kilobytes, and a
	// scan asks many addresses at once that may be anything.
	maxLook = 256 << 10
	// maxObjects is the most JSON objects and values in lists one reply may hold (bound.Items),
	// and maxAllObjects all the replies of one read. Read into gofish's types an object can take kilobytes whatever it holds, so
	// 8 MiB of "{}" took all the memory of the machine. A page of a long log is a few thousand.
	maxObjects    = 10_000
	maxAllObjects = 60_000
	// maxReplies is the most replies one read may take: a large server takes a few hundred, and a
	// list whose next page never ends would be read until the time is up.
	maxReplies = 3000
)

// errTooMuch is for a BMC that answers more than any BMC has to say.
var errTooMuch = errors.New("the BMC answered more than a BMC has to say; the rest was not read")

// ErrNoService marks a read that found no Redfish service at the address: nothing answered,
// or what answered is not Redfish. In auto mode the reader tries IPMI after it.
var ErrNoService = errors.New("no Redfish service")

// conn is one read's connection to a BMC: its own transport, so nothing (connections, TLS
// state, a session token) is shared between devices or between reads.
type conn struct {
	t    collect.BMCTarget
	log  *slog.Logger
	base *url.URL
	host string
	port int
	hc   *http.Client
	tr   *http.Transport
	raw  *rawLog
	// most is the most one reply may hold, maxBody when it is zero.
	most int64
	// token and session are the open session's token and URI; empty when using basic auth.
	token   string
	session string
	// basic says the BMC has no session service and each request carries the password.
	basic bool
	// proven says the BMC took the credential: a login opened a session, or a request signed
	// with it was answered for a resource the service shows only to accounts. Under basic auth
	// there is no login, and a 403 before this is the credential refused.
	proven atomic.Bool
	root   serviceRoot
	// told is the service root as it was read to see whether Redfish is there, for the library to read once more.
	told []byte
	// pins caches the pin check per certificate for this read: a read makes several TLS
	// connections, and asking the store each time would only repeat the same answer.
	pinMu sync.Mutex
	pins  map[[32]byte]error
}

// serviceRoot is the part of /redfish/v1 the reader uses.
type serviceRoot struct {
	ODataID        string `json:"@odata.id"`
	RedfishVersion string `json:"RedfishVersion"`
	Vendor         string `json:"Vendor"`
	Product        string `json:"Product"`
	// Oem has the maker's own part, under the maker's name.
	Oem   map[string]json.RawMessage `json:"Oem"`
	Links struct {
		Sessions link `json:"Sessions"`
	} `json:"Links"`
	ProtocolFeaturesSupported struct {
		ExpandQuery struct {
			ExpandAll bool `json:"ExpandAll"`
			Levels    bool `json:"Levels"`
			NoLinks   bool `json:"NoLinks"`
		} `json:"ExpandQuery"`
		TopSkipQuery bool `json:"TopSkipQuery"`
	} `json:"ProtocolFeaturesSupported"`
}

// link is a reference to another resource.
type link struct {
	ID string `json:"@odata.id"`
}

// newConn sets up the transport for one read. Nothing is sent yet.
func newConn(t collect.BMCTarget, log *slog.Logger, wrap func(http.RoundTripper) http.RoundTripper, tickets tls.ClientSessionCache) (*conn, error) {
	addr, err := bmc.ParseAddress(t.Address)
	if err != nil {
		// A bad address is a setting to fix, not a device fault.
		return nil, &collect.Error{Class: collect.NotConfigured, Detail: "BMC address", Err: err}
	}
	if t.Username == "" {
		// Found before anything is sent: without a credential nothing can be read, over
		// Redfish or IPMI.
		return nil, collect.Errorf(collect.NotConfigured, "no BMC credential")
	}
	scheme := addr.Scheme
	if scheme == "" {
		// A bare address means HTTPS: Redfish over plain HTTP is only for labs.
		scheme = "https"
	}
	def := 443
	if scheme == "http" {
		def = 80
	}
	c := &conn{t: t, log: log, host: addr.Host, port: addr.PortOr(def), pins: map[[32]byte]error{}}
	c.base = &url.URL{Scheme: scheme, Host: addr.HostPort(def)}

	tlsConf, err := c.tlsConfig()
	if err != nil {
		return nil, err
	}
	tlsConf.ClientSessionCache = tickets
	tr := &http.Transport{
		// Never through an HTTP proxy from the environment: the BMC network is not the
		// internet, and a proxy would also see the session token.
		Proxy:               nil,
		TLSClientConfig:     tlsConf,
		TLSHandshakeTimeout: 10 * time.Second,
		// One read talks to one BMC; a few idle connections are plenty and BMC web
		// servers are small.
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     30 * time.Second,
		// Wait for the headers no longer than this; a BMC that accepted the connection
		// and then says nothing is stuck.
		ResponseHeaderTimeout: 60 * time.Second,
	}
	if t.Dial != nil {
		// Through the access path (a jump host): the dialer opens the TCP stream there.
		tr.DialContext = t.Dial
	} else {
		tr.DialContext = (&net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}).DialContext
	}
	c.tr = tr
	// The raw log keeps what the BMC said, for parsing again later. Below it, nothing leaves
	// for another place than the BMC.
	c.raw = &rawLog{next: &proof{ok: &c.proven, next: &sameOrigin{base: c.base, next: tr}}}
	var rt http.RoundTripper = c.raw
	if wrap != nil {
		// Tests watch the requests here.
		rt = wrap(rt)
	}
	c.hc = &http.Client{Transport: &toldRoot{c: c, next: rt}, CheckRedirect: c.checkRedirect}
	return c, nil
}

// toldRoot answers the library's own question for the service root with what the BMC said a moment before: of the eight
// requests of a short read it was one that told nothing new.
type toldRoot struct {
	c    *conn
	next http.RoundTripper
}

func (r *toldRoot) RoundTrip(req *http.Request) (*http.Response, error) {
	body := r.c.told
	if body == nil || req.Method != http.MethodGet || strings.TrimSuffix(req.URL.Path, "/") != "/redfish/v1" || req.URL.RawQuery != "" {
		return r.next.RoundTrip(req)
	}
	r.c.told = nil
	return &http.Response{Status: "200 OK", StatusCode: http.StatusOK, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1, Request: req,
		Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body))}, nil
}

// checkRedirect follows a redirect only to the same scheme, host and port. A token or a
// password must never go to another host, and Go forwards custom headers such as
// X-Auth-Token on a redirect.
func (c *conn) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		// A loop of redirects is a broken BMC.
		return errors.New("too many redirects")
	}
	if req.URL.Scheme != c.base.Scheme || req.URL.Host != c.base.Host {
		// Stop and hand back the redirect itself; the caller sees a 3xx and gives up.
		return http.ErrUseLastResponse
	}
	return nil
}

// sameOrigin sends a request on only when it goes to the BMC: the same scheme, host and port,
// and no user in the URL. gofish makes each URL by gluing the endpoint and a link from the BMC's
// JSON, and a link written as "@host/..." names another host ("https://bmc:443@host/..."): the
// session token, or the password, would go there. That is not a redirect, so checkRedirect
// does not see it.
type sameOrigin struct {
	base *url.URL
	next http.RoundTripper
}

// proof notes in ok that the BMC took the credential: an answer of 2xx to a request that carried
// it, for a resource other than those a service shows to anyone (its root and the documents
// describing it), where an answer says nothing of the credential.
type proof struct {
	ok   *atomic.Bool
	next http.RoundTripper
}

func (p *proof) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := p.next.RoundTrip(req)
	if err == nil && resp.StatusCode/100 == 2 && !openPaths[strings.TrimSuffix(req.URL.Path, "/")] &&
		(req.Header.Get("Authorization") != "" || req.Header.Get("X-Auth-Token") != "") {
		p.ok.Store(true)
	}
	return resp, err
}

// openPaths are the resources Redfish serves without a sign-in, without a trailing slash.
var openPaths = map[string]bool{"/redfish": true, "/redfish/v1": true, "/redfish/v1/odata": true, "/redfish/v1/$metadata": true}

// errOtherHost is the failure of a request that would have left the BMC.
var errOtherHost = errors.New("the BMC linked to another host")

func (o *sameOrigin) RoundTrip(req *http.Request) (*http.Response, error) {
	u := req.URL
	if u.User != nil || u.Scheme != o.base.Scheme || u.Host != o.base.Host {
		if req.Body != nil {
			// A RoundTripper closes the body, also when it sends nothing.
			req.Body.Close()
		}
		return nil, &collect.Error{Class: collect.Protocol, Detail: "a link points to " + u.Redacted() + ", not to the BMC", Err: errOtherHost}
	}
	return o.next.RoundTrip(req)
}

// tlsConfig is the TLS setting the target asks for.
// TLSConfig is how the certificate of a BMC's HTTPS server at host and port is checked for
// another service than Redfish on the same server, such as its KVM: as Redfish checks it, against
// the same pins.
func TLSConfig(t collect.BMCTarget, host string, port int) (*tls.Config, error) {
	c := &conn{t: t, host: host, port: port, pins: map[[32]byte]error{}}
	return c.tlsConfig()
}

func (c *conn) tlsConfig() (*tls.Config, error) {
	switch c.t.TLS {
	case "verify":
		// Checked against the system's roots, for BMCs with certificates from a real CA.
		return &tls.Config{ServerName: c.host, MinVersion: tls.VersionTLS12}, nil
	case "insecure":
		// No check at all, by the admin's choice for this device.
		return &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12, CipherSuites: oldSuites()}, nil
	case "pin", "":
		// Pinning: any chain is accepted, and the leaf must be the one trusted for this
		// address (the first one seen is trusted). Self-signed certificates are the rule on
		// BMCs, so this is the default.
		if c.t.Pins == nil {
			return nil, collect.Errorf(collect.Internal, "no certificate pin store for TLS pinning")
		}
		return &tls.Config{
			InsecureSkipVerify: true,
			MinVersion:         tls.VersionTLS12,
			CipherSuites:       oldSuites(),
			VerifyConnection:   c.verifyPin,
		}, nil
	default:
		return nil, collect.Errorf(collect.NotConfigured, "unknown BMC TLS mode %q", c.t.TLS)
	}
}

// oldSuites are Go's cipher suites plus those with RSA key exchange, which Go leaves out by
// default and which older BMC firmware still offers alone. They are used only where the
// certificate is pinned or not checked, never in verify mode.
func oldSuites() []uint16 {
	var ids []uint16
	for _, s := range tls.CipherSuites() {
		ids = append(ids, s.ID)
	}
	// Only the AES ones: RC4 and 3DES stay out even here.
	return append(ids,
		tls.TLS_RSA_WITH_AES_128_GCM_SHA256, tls.TLS_RSA_WITH_AES_256_GCM_SHA384,
		tls.TLS_RSA_WITH_AES_128_CBC_SHA, tls.TLS_RSA_WITH_AES_256_CBC_SHA)
}

// verifyPin checks the BMC's leaf certificate against the pin store.
func (c *conn) verifyPin(cs tls.ConnectionState) error {
	if len(cs.PeerCertificates) == 0 {
		// TLS without a certificate cannot be pinned.
		return collect.Errorf(collect.Protocol, "the BMC sent no TLS certificate")
	}
	leaf := cs.PeerCertificates[0]
	sum := sha256.Sum256(leaf.Raw)
	c.pinMu.Lock()
	defer c.pinMu.Unlock()
	if err, ok := c.pins[sum]; ok {
		// Already answered for this certificate in this read.
		return err
	}
	// The store call must not fail because the read was cancelled while a logout still
	// needs a connection.
	err := c.t.Pins.Check(context.Background(), c.host, c.port, leaf)
	c.pins[sum] = err
	return err
}

// abs is the absolute URL of a path on the BMC.
func (c *conn) abs(path string) string {
	u := *c.base
	if p, q, ok := strings.Cut(path, "?"); ok {
		// Keep a query as it is: Redfish queries carry $ and parentheses.
		u.Path, u.RawQuery = p, q
	} else {
		u.Path = path
	}
	return u.String()
}

// send sends a signed change, made from the version etag when there is one.
func (c *conn) send(ctx context.Context, method, path string, body []byte, etag string) (int, []byte, error) {
	status, _, data, err := c.request(ctx, method, path, body, true, etag)
	return status, data, err
}

// do sends a request and reads the whole reply.
func (c *conn) do(ctx context.Context, method, path string, body []byte, auth bool) (int, http.Header, []byte, error) {
	return c.request(ctx, method, path, body, auth, "")
}

func (c *conn) request(ctx context.Context, method, path string, body []byte, auth bool, etag string) (int, http.Header, []byte, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.abs(path), rd)
	if err != nil {
		return 0, nil, nil, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if etag != "" {
		req.Header.Set("If-Match", etag)
	}
	// Redfish services may refuse a request without this.
	req.Header.Set("OData-Version", "4.0")
	if auth {
		c.authorize(req)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	most := cmp.Or(c.most, maxBody)
	data, err := io.ReadAll(io.LimitReader(resp.Body, most+1))
	if err != nil {
		return 0, nil, nil, err
	}
	if int64(len(data)) > most {
		return 0, nil, nil, collect.Errorf(collect.Protocol, "the BMC sent a reply over %d KiB for %s", most>>10, path)
	}
	return resp.StatusCode, resp.Header, data, nil
}

// authorize adds the session token, or the password when the BMC has no sessions.
func (c *conn) authorize(req *http.Request) {
	if c.token != "" {
		req.Header.Set("X-Auth-Token", c.token)
	} else if c.basic {
		req.SetBasicAuth(c.t.Username, c.t.Password)
	}
}

// probe reads /redfish/v1 without signing in, to learn whether Redfish is there at all.
func (c *conn) probe(ctx context.Context) error {
	pctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	status, _, body, err := c.do(pctx, http.MethodGet, "/redfish/v1/", nil, false)
	if err != nil {
		e := classify(err, "connecting to "+c.base.Host)
		if !absent(e) {
			return e
		}
		// Nothing usable answered: in auto mode IPMI is next. A copy is marked, as the
		// error may be the access path's own.
		cause := ErrNoService
		if e.Err != nil {
			cause = fmt.Errorf("%w: %w", ErrNoService, e.Err)
		}
		return &collect.Error{Class: e.Class, Detail: e.Detail, Err: cause}
	}
	switch {
	case status == http.StatusOK:
		// Fall through to reading the root below.
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		// The root is meant to be open, but some firmware guards it. Redfish is there;
		// signing in comes next and the default paths are used.
		return nil
	case status == http.StatusNotFound || (status >= 300 && status < 400):
		// A web server without Redfish, or one that sends us to its login page.
		return noService(collect.Unsupported, fmt.Sprintf("%s answered %d for /redfish/v1", c.base.Host, status))
	default:
		return collect.Errorf(collect.Protocol, "%s answered %d for /redfish/v1", c.base.Host, status)
	}
	if err := json.Unmarshal(body, &c.root); err != nil {
		// HTML or anything else that is not JSON: not a Redfish service.
		return noService(collect.Unsupported, c.base.Host+" answered /redfish/v1 with something that is not Redfish")
	}
	if c.root.RedfishVersion == "" && !strings.HasPrefix(c.root.ODataID, "/redfish/v1") {
		// JSON, but not a service root.
		return noService(collect.Unsupported, c.base.Host+" answered /redfish/v1 with JSON that is not a Redfish service root")
	}
	var links struct{ Systems, Chassis, Managers *link }
	if json.Unmarshal(body, &links) == nil && links.Systems != nil && links.Chassis != nil && links.Managers != nil {
		// Some show less of it before the sign-in.
		c.told = body
	}
	return nil
}

// noService is a failure that means no Redfish service is at the address.
func noService(class, detail string) error {
	return &collect.Error{Class: class, Detail: detail, Err: ErrNoService}
}

// login opens a session. When the BMC has no session service the requests carry the
// password instead (basic auth).
func (c *conn) login(ctx context.Context) error {
	path := c.root.Links.Sessions.ID
	if path == "" {
		// The standard place, for roots that do not link it.
		path = "/redfish/v1/SessionService/Sessions"
	}
	body, err := json.Marshal(map[string]string{"UserName": c.t.Username, "Password": c.t.Password})
	if err != nil {
		return collect.Errorf(collect.Internal, "login body: %v", err)
	}
	status, hdr, data, err := c.do(ctx, http.MethodPost, path, body, false)
	if err != nil {
		if !notSent(err) {
			// The login went out and no answer came: the BMC may have opened a session whose
			// token and place never arrived. It cannot be named, so it cannot be closed, and it
			// stays until the BMC's own session timeout. Listing the BMC's sessions to find it
			// would take another sign-in, and the list cannot tell it from a person's session.
			c.log.Warn("a Redfish login got no answer; the BMC may keep a session until it times out", "device", c.t.Name, "err", err)
		}
		return classify(err, "signing in")
	}
	switch status {
	case http.StatusOK, http.StatusCreated, http.StatusNoContent:
		c.proven.Store(true)
		c.token = hdr.Get("X-Auth-Token")
		c.session = c.sessionPath(hdr.Get("Location"), data)
		if c.token == "" {
			// A session without a token is useless; use basic auth and still close the
			// session below if it has a URI.
			c.basic = true
		}
		return nil
	case http.StatusUnauthorized, http.StatusForbidden:
		// Only one try: the BMC may lock the account after a few failures.
		return collect.Errorf(collect.AuthFailed, "the BMC refused the user name or password (%d)", status)
	case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		// No session service: basic auth on each request.
		c.basic = true
		return nil
	case http.StatusServiceUnavailable:
		// Every session slot is taken, often by tools that never logged out.
		return collect.Errorf(collect.Protocol, "the BMC has no free Redfish session (503); close some on the BMC or wait for them to time out")
	default:
		return collect.Errorf(collect.Protocol, "the BMC answered %d to the login", status)
	}
}

// notSent tells whether a request failed before it reached the BMC's web server: no connection,
// no TLS, or refused here before sending.
func notSent(err error) bool {
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return true
	}
	var ce *collect.Error
	var rh tls.RecordHeaderError
	var alert tls.AlertError
	return errors.As(err, &ce) || isCertError(err) || errors.As(err, &rh) || errors.As(err, &alert)
}

// sessionPath is the path of the new session, from the Location header or the reply body.
// Only the path is kept: the session is always closed on the host it was opened on.
func (c *conn) sessionPath(location string, body []byte) string {
	if location != "" {
		if u, err := url.Parse(location); err == nil && strings.HasPrefix(u.Path, "/redfish/") {
			return u.Path
		}
	}
	var s link
	if json.Unmarshal(body, &s) == nil && strings.HasPrefix(s.ID, "/redfish/") {
		return s.ID
	}
	// The session exists but cannot be named; it will time out on the BMC.
	c.log.Warn("the BMC opened a Redfish session without saying where; it cannot be closed", "device", c.t.Name)
	return ""
}

// logout closes the session. It runs whatever happened before, with a context of its own, so
// a stopped or failed read still gives the session back.
func (c *conn) logout(ctx context.Context) {
	if c.session == "" {
		return
	}
	lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), logoutTimeout)
	defer cancel()
	status, _, _, err := c.do(lctx, http.MethodDelete, c.session, nil, true)
	switch {
	case err != nil:
		c.log.Warn("closing the Redfish session failed", "device", c.t.Name, "err", err)
	case status == http.StatusNotFound:
		// Already gone (the BMC timed it out): nothing left to give back.
	case status >= 300:
		c.log.Warn("closing the Redfish session failed", "device", c.t.Name, "status", status)
	}
	// Forget the token whatever the answer: it must not be used after this.
	c.session, c.token = "", ""
	c.close()
}

// close lets go of every connection of the read, now or when it falls idle. The transport is
// asked itself: the client passes the wish on only to a transport that can do it, and ours is
// wrapped, so connections stayed open for half a minute, each holding a place on a jump host.
func (c *conn) close() { c.tr.CloseIdleConnections() }

// rawLog keeps the JSON the BMC sent for GET requests, up to the size a result may hold.
type rawLog struct {
	next http.RoundTripper
	// off keeps nothing and counts nothing: a session for orders asks the same small resource
	// again and again while it waits for a change, and what it heard is of no use later.
	off bool
	// most is the most one reply may hold, maxBody when it is zero.
	most  int64
	mu    sync.Mutex
	items []rawItem
	size  int
	cut   bool
	// replies and objects count what the read has taken in, against its limits.
	replies, objects int
}

// rawItem is one reply in the raw log.
type rawItem struct {
	URI    string          `json:"uri"`
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body,omitempty"`
}

// RoundTrip passes the request on and keeps a copy of a JSON reply to a GET.
func (r *rawLog) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := r.next.RoundTrip(req)
	if err != nil || r.off || req.Method != http.MethodGet {
		// Logins and logouts are not kept: their bodies hold names and tokens.
		return resp, err
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, cmp.Or(r.most, maxBody)+1))
	resp.Body.Close()
	if err != nil {
		return nil, err
	}
	// Counted before anything is made of it.
	n := bound.Items(data, maxObjects+1)
	r.mu.Lock()
	r.replies++
	r.objects += n
	over := n > maxObjects || r.objects > maxAllObjects || r.replies > maxReplies
	r.mu.Unlock()
	if over {
		return nil, errTooMuch
	}
	// Hand the body on unchanged.
	resp.Body = io.NopCloser(bytes.NewReader(data))
	if !json.Valid(data) {
		return resp, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.size+len(data)+256 > bmc.MaxRaw-1024 {
		// Over the limit: keep what fits and say it was cut.
		r.cut = true
		return resp, nil
	}
	r.size += len(data) + len(req.URL.RequestURI()) + 32
	r.items = append(r.items, rawItem{URI: req.URL.RequestURI(), Status: resp.StatusCode, Body: data})
	return resp, nil
}

// bytes is the raw log as one JSON document.
func (r *rawLog) bytes() []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	out, err := json.Marshal(struct {
		Protocol  string    `json:"protocol"`
		Truncated bool      `json:"truncated,omitempty"`
		Responses []rawItem `json:"responses"`
	}{"redfish", r.cut, r.items})
	if err != nil {
		return nil
	}
	return out
}
