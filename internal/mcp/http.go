package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
)

// maxMessage is the largest message taken, over HTTP and on a line of standard input.
const maxMessage = 4 << 20

// maxBatch is how many messages an old client may send in one.
const maxBatch = 100

// Handler serves the tools over HTTP, at one path: every message is a request of its own, and the
// answer is JSON. There are no sessions and no streams, so nothing is kept between two requests.
//
// api is the handler of the API, as it is served under /api/v1. publicURL is the address people
// open dcimsum at, when one is set.
func (s *Server) Handler(api http.Handler, publicURL string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The specification asks for this check first: a page of another site whose name was led to
		// this address must not reach it with someone's browser.
		if o := r.Header.Get("Origin"); o != "" && !ownOrigin(o, r.Host, publicURL) {
			answerHTTP(w, http.StatusForbidden, failed(nil, codeRequest, "The Origin "+o+" is not that of this server."))
			return
		}
		if r.Method != http.MethodPost {
			// GET would open a stream and DELETE end a session; there are neither.
			w.Header().Set("Allow", http.MethodPost)
			answerHTTP(w, http.StatusMethodNotAllowed, failed(nil, codeRequest, "Send messages with POST."))
			return
		}
		kind, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		token = strings.TrimSpace(token)
		if !strings.EqualFold(kind, "Bearer") || token == "" {
			w.Header().Set("WWW-Authenticate", `Bearer realm="dcimsum"`)
			answerHTTP(w, http.StatusUnauthorized, failed(nil, codeRequest, "Send an API token as Authorization: Bearer."))
			return
		}
		if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
			answerHTTP(w, http.StatusUnsupportedMediaType, failed(nil, codeRequest, "Send the message as JSON, with Content-Type: application/json."))
			return
		}
		c := &caller{api: &inProcess{handler: api, outer: r, token: token}}
		// Whose token it is, before its message is read: the API's own check, so that a revoked one
		// is refused here as it is there.
		var me struct {
			Role string `json:"role"`
		}
		if err := (&call{api: c.api}).get(r.Context(), "/auth/me", nil, &me); err != nil {
			s.refuse(w, err)
			return
		}
		c.readOnly = me.Role == viewer
		var err error
		if c.parts, err = PartsOf(r.URL.Query().Get("tools")); err != nil {
			answerHTTP(w, http.StatusBadRequest, failed(nil, codeRequest, err.Error()))
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxMessage))
		if err != nil {
			var large *http.MaxBytesError
			if errors.As(err, &large) {
				answerHTTP(w, http.StatusRequestEntityTooLarge, failed(nil, codeRequest, "The message is over 4 MB."))
			}
			// Otherwise the client went away in the middle of it.
			return
		}
		s.serve(w, r, c, bytes.TrimSpace(raw))
	})
}

// refuse answers a request whose token the API did not take.
func (s *Server) refuse(w http.ResponseWriter, err error) {
	var api *apiError
	if !errors.As(err, &api) {
		answerHTTP(w, http.StatusInternalServerError, failed(nil, codeInternal, "The token could not be checked."))
		return
	}
	if api.Status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", `Bearer realm="dcimsum", error="invalid_token"`)
	}
	answerHTTP(w, api.Status, failed(nil, codeRequest, api.Detail))
}

// serve answers the message of a request whose caller is known.
func (s *Server) serve(w http.ResponseWriter, r *http.Request, c *caller, raw []byte) {
	version := r.Header.Get("MCP-Protocol-Version")
	if len(raw) > 0 && raw[0] == '[' {
		// Several messages in one, which the first two revisions had.
		if version != "" && version != silentVersion && version != "2024-11-05" {
			answerHTTP(w, http.StatusBadRequest, failed(nil, codeRequest, "Send one message at a time."))
			return
		}
		replies, bad := s.batch(r.Context(), c, raw)
		switch {
		case bad != nil:
			answerHTTP(w, http.StatusBadRequest, bad)
		case len(replies) == 0:
			w.WriteHeader(http.StatusAccepted)
		default:
			answerHTTP(w, http.StatusOK, replies)
		}
		return
	}
	m, p, bad := read(raw)
	if bad != nil {
		answerHTTP(w, http.StatusBadRequest, bad)
		return
	}
	modern := isModern(m, p) || m.Method != "initialize" && version != "" && !slices.Contains(legacyVersions, version)
	if modern {
		if bad := checkHeaders(r.Header, version, m, p); bad != nil {
			answerHTTP(w, http.StatusBadRequest, bad)
			return
		}
	}
	if !m.asks() {
		// A notification. What there is to notify of, that a request was given up, the end of its
		// connection has said already.
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if modern {
		if bad := checkModern(m, p); bad != nil {
			answerHTTP(w, http.StatusBadRequest, bad)
			return
		}
	}
	out := s.answer(r.Context(), c, m, p, modern)
	if r.Context().Err() != nil {
		return
	}
	status := http.StatusOK
	if modern {
		status = statusOf(out)
	}
	answerHTTP(w, status, out)
}

// isModern tells whether a message says by itself which revision it is of. One that names an
// older revision there is answered as that revision is.
func isModern(m *message, p *params) bool {
	v := p.metaText(metaVersion)
	return v != "" && !slices.Contains(legacyVersions, v) || v == "" && m.Method == "server/discover"
}

// checkHeaders compares the headers of a modern request with its message. They say the same thing,
// so that a proxy can tell requests apart without reading them; a request whose two halves differ
// is not one to guess at.
func checkHeaders(h http.Header, version string, m *message, p *params) *reply {
	v := p.metaText(metaVersion)
	if v == "" {
		v = version
	}
	if v != "" && v != modernVersion {
		r := failed(m.ID, codeNotVersion, "Unsupported protocol version")
		r.Error.Data = map[string]any{"supported": supported, "requested": v}
		return r
	}
	if !m.asks() {
		return nil
	}
	want := [][2]string{{"MCP-Protocol-Version", v}, {"Mcp-Method", m.Method}}
	if m.Method == "tools/call" {
		want = append(want, [2]string{"Mcp-Name", p.Name})
	}
	for _, x := range want {
		if got := headerText(h.Get(x[0])); got != x[1] {
			text := "The " + x[0] + " header is missing."
			if got != "" {
				text = "The " + x[0] + " header does not say what the message does."
			}
			return failed(m.ID, codeHeaders, text)
		}
	}
	return nil
}

// headerText reads the value of a header. One that a header cannot hold as it is comes in base64,
// between marks.
func headerText(v string) string {
	if t, ok := strings.CutPrefix(v, "=?base64?"); ok {
		if t, ok = strings.CutSuffix(t, "?="); ok {
			if b, err := base64.StdEncoding.DecodeString(t); err == nil {
				return string(b)
			}
		}
	}
	return v
}

// batch answers several messages of an old client in one go, in their order.
func (s *Server) batch(ctx context.Context, c *caller, raw []byte) ([]*reply, *reply) {
	var all []json.RawMessage
	if json.Unmarshal(raw, &all) != nil {
		return nil, failed(nil, codeParse, "The message is not JSON.")
	}
	if len(all) == 0 || len(all) > maxBatch {
		return nil, failed(nil, codeRequest, "A batch has 1 to 100 messages.")
	}
	out := make([]*reply, len(all))
	var wait sync.WaitGroup
	// A few at a time, as a browser would ask.
	turn := make(chan struct{}, 8)
	for i, one := range all {
		m, p, bad := read(one)
		if bad != nil {
			out[i] = bad
			continue
		}
		if !m.asks() {
			continue
		}
		wait.Add(1)
		go func() {
			defer wait.Done()
			turn <- struct{}{}
			defer func() { <-turn }()
			out[i] = s.answer(ctx, c, m, p, false)
		}()
	}
	wait.Wait()
	return slices.DeleteFunc(out, func(r *reply) bool { return r == nil }), nil
}

// answerHTTP writes an answer.
func answerHTTP(w http.ResponseWriter, status int, v any) {
	b, err := marshal(v)
	if err != nil {
		http.Error(w, "The answer could not be written.", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	w.Write(b)
}

// ownOrigin tells whether a page may call this server: one of the public address, or one opened at
// the address the request went to, when that is an IP address or this computer itself. A name is
// not taken from the request: whoever owns a name can lead it here for a moment, and their page
// then has the name as its origin and the request has it as its host.
func ownOrigin(origin, host, publicURL string) bool {
	o, err := url.Parse(origin)
	if err != nil || o.Host == "" || o.Scheme != "http" && o.Scheme != "https" {
		return false
	}
	if p, err := url.Parse(publicURL); err == nil && p.Host != "" && p.Scheme == o.Scheme && withPort(p) == withPort(o) {
		return true
	}
	if !strings.EqualFold(o.Host, host) {
		return false
	}
	if strings.EqualFold(o.Hostname(), "localhost") {
		return true
	}
	_, err = netip.ParseAddr(o.Hostname())
	return err == nil
}

// withPort is an address's host with its port, written out when it is the usual one.
func withPort(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	return strings.ToLower(u.Hostname()) + ":" + port
}
