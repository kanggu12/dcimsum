package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// API carries a request of a tool to dcimsum's HTTP API with the caller's own token. The tools know
// nothing else of dcimsum: roles, checks and the audit log are the API's.
type API interface {
	Do(ctx context.Context, r *Request) (*Response, error)
}

// Request is one request to the API.
type Request struct {
	Method string
	// Path is the path below /api/v1, escaped: /devices/7.
	Path  string
	Query url.Values
	// Version is the version a change is made from, sent as If-Match; 0 sends none.
	Version int64
	// Body is JSON, or nothing.
	Body []byte
}

// target is the path with the query.
func (r *Request) target() string {
	if len(r.Query) == 0 {
		return r.Path
	}
	return r.Path + "?" + r.Query.Encode()
}

// Response is what the API answered.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// maxRead is the most that is read of one answer of the API. The largest lists a tool asks for are
// a few megabytes; what is larger is a file, as a copy of the database, which no answer holds.
const maxRead = 32 << 20

// errTooLarge is an answer of the API over maxRead.
var errTooLarge = errors.New("the API's answer is over " + strconv.Itoa(maxRead>>20) + " MB")

// set puts the headers every request to the API has.
func (r *Request) set(h http.Header) {
	h.Set("Accept", "application/json")
	if r.Body != nil {
		h.Set("Content-Type", "application/json")
	}
	if r.Version > 0 {
		h.Set("If-Match", `"`+strconv.FormatInt(r.Version, 10)+`"`)
	}
}

// Remote is the API of a server somewhere else, reached over HTTP.
type Remote struct {
	// Base is where the API is: https://dcimsum.example.net/api/v1.
	Base string
	// Token is the API token the requests are made with.
	Token string
	// Agent names the program to the server, for its list of tokens and sign-ins.
	Agent string
	// Client makes the requests. It must follow no redirects, or the token could be sent on.
	Client *http.Client
}

// Do sends the request.
func (a *Remote) Do(ctx context.Context, r *Request) (*Response, error) {
	var body io.Reader
	if r.Body != nil {
		body = bytes.NewReader(r.Body)
	}
	req, err := http.NewRequestWithContext(ctx, r.Method, a.Base+r.target(), body)
	if err != nil {
		return nil, err
	}
	r.set(req.Header)
	req.Header.Set("Authorization", "Bearer "+a.Token)
	if a.Agent != "" {
		req.Header.Set("User-Agent", a.Agent)
	}
	resp, err := a.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxRead+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxRead {
		return nil, errTooLarge
	}
	return &Response{Status: resp.StatusCode, Header: resp.Header, Body: b}, nil
}

// inProcess is the API of this very server, called without the network.
type inProcess struct {
	handler http.Handler
	// outer is the request to /mcp the calls are made for: they come from where it comes from.
	outer *http.Request
	token string
}

// Do runs the API's handler.
func (a *inProcess) Do(ctx context.Context, r *Request) (*Response, error) {
	// Canceled as well when the answer turns out too large, so that a handler writing a large file
	// ends instead of writing it to nobody.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, r.Method, r.target(), bytes.NewReader(r.Body))
	if err != nil {
		return nil, err
	}
	r.set(req.Header)
	// What the API tells the caller's address by, so that the audit log has the same address as
	// for a request made straight to the API. The cookie is not among them: a page of another
	// site can make a browser send it, and /mcp takes tokens alone.
	req.RemoteAddr, req.TLS, req.Host = a.outer.RemoteAddr, a.outer.TLS, a.outer.Host
	for _, k := range []string{"X-Forwarded-For", "User-Agent"} {
		if v := a.outer.Header.Values(k); len(v) > 0 {
			req.Header[k] = v
		}
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	rec := &recorder{header: http.Header{}, cancel: cancel}
	a.handler.ServeHTTP(rec, req)
	if rec.over {
		return nil, errTooLarge
	}
	// A caller who went away in the middle has no answer, whatever the handler wrote last.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if rec.status == 0 {
		rec.status = http.StatusOK
	}
	return &Response{Status: rec.status, Header: rec.header, Body: rec.body.Bytes()}, nil
}

// recorder keeps what a handler writes.
type recorder struct {
	header http.Header
	status int
	body   bytes.Buffer
	over   bool
	cancel context.CancelFunc
}

func (w *recorder) Header() http.Header { return w.header }

func (w *recorder) WriteHeader(code int) {
	// 1xx are notes on the way, not the status.
	if w.status == 0 && code >= 200 {
		w.status = code
	}
}

func (w *recorder) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if w.over || w.body.Len()+len(b) > maxRead {
		w.over = true
		w.cancel()
		return 0, errTooLarge
	}
	return w.body.Write(b)
}

// apiError is a refusal of the API, in its own words.
type apiError struct {
	Status int    `json:"status"`
	Code   string `json:"code,omitempty"`
	Detail string `json:"detail"`
	// Fields are the fields that were wrong, Blockers what is in the way of a deletion.
	Fields   json.RawMessage `json:"fields,omitempty"`
	Blockers json.RawMessage `json:"blockers,omitempty"`
}

func (e *apiError) Error() string { return e.Detail }

// refusal reads the problem the API answered with.
func refusal(resp *Response) *apiError {
	var p struct {
		Title    string          `json:"title"`
		Code     string          `json:"code"`
		Detail   string          `json:"detail"`
		Fields   json.RawMessage `json:"fields"`
		Blockers json.RawMessage `json:"blockers"`
	}
	e := &apiError{Status: resp.Status}
	// What is no problem of the API's is a proxy's page, of which the status alone says something.
	if json.Unmarshal(resp.Body, &p) == nil {
		e.Code, e.Detail, e.Fields, e.Blockers = p.Code, p.Detail, filled(p.Fields), filled(p.Blockers)
		if e.Detail == "" {
			e.Detail = p.Title
		}
	}
	if e.Detail == "" {
		e.Detail = fmt.Sprintf("The server answered %d %s.", resp.Status, http.StatusText(resp.Status))
	}
	return e
}

// filled is a list with something in it, or nothing.
func filled(raw json.RawMessage) json.RawMessage {
	if s := string(bytes.TrimSpace(raw)); s == "" || s == "null" || s == "[]" {
		return nil
	}
	return raw
}

// call is one call of a tool: the caller's way to the API, and what the tools share.
type call struct {
	api API
	// readOnly refuses every request that could change something, whatever tool makes it.
	readOnly bool
	catalog  *catalog
}

// errReadOnly is a change asked for over a connection that only reads.
var errReadOnly = &argError{Message: "This connection only reads."}

// request sends one request and gives back the answer of one that worked.
func (c *call) request(ctx context.Context, r *Request) (*Response, error) {
	if c.readOnly && r.Method != http.MethodGet {
		return nil, errReadOnly
	}
	resp, err := c.api.Do(ctx, r)
	if err != nil {
		return nil, err
	}
	if resp.Status < 200 || resp.Status > 299 {
		return nil, refusal(resp)
	}
	return resp, nil
}

// get reads a path into out.
func (c *call) get(ctx context.Context, path string, q url.Values, out any) error {
	return c.send(ctx, http.MethodGet, path, q, 0, nil, out)
}

// send makes a request with in as its body, from a version when it is not 0, and reads the answer
// into out. Either may be nil.
func (c *call) send(ctx context.Context, method, path string, q url.Values, version int64, in, out any) error {
	r := &Request{Method: method, Path: path, Query: q, Version: version}
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		r.Body = b
	}
	resp, err := c.request(ctx, r)
	if err != nil || out == nil {
		return err
	}
	if err := json.Unmarshal(resp.Body, out); err != nil {
		return fmt.Errorf("reading the API's answer to %s %s: %w", method, path, err)
	}
	return nil
}

// post sends a body to a path.
func (c *call) post(ctx context.Context, path string, in, out any) error {
	return c.send(ctx, http.MethodPost, path, nil, 0, in, out)
}

// paged is a list as the API answers it.
type paged[T any] struct {
	Items []T   `json:"items"`
	Total int64 `json:"total"`
}

// every reads all pages of a list that is paged by offset.
func every[T any](ctx context.Context, c *call, path string, q url.Values, size int) ([]T, error) {
	if q == nil {
		q = url.Values{}
	}
	q.Set("limit", strconv.Itoa(size))
	var all []T
	for {
		q.Set("offset", strconv.Itoa(len(all)))
		var page paged[T]
		if err := c.get(ctx, path, q, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Items...)
		if len(page.Items) == 0 || int64(len(all)) >= page.Total {
			return all, nil
		}
	}
}

// byID is the path of one thing.
func byID(collection string, id int64, rest ...string) string {
	return collection + "/" + strconv.FormatInt(id, 10) + strings.Join(rest, "")
}

// query makes a query of names and values, leaving out what is empty.
func query(pairs ...string) url.Values {
	q := url.Values{}
	for i := 0; i+1 < len(pairs); i += 2 {
		if v := pairs[i+1]; v != "" && v != "0" && v != "false" {
			q.Set(pairs[i], v)
		}
	}
	return q
}

// num writes a number for a query.
func num[T ~int | ~int64](v T) string { return strconv.FormatInt(int64(v), 10) }

// yes writes a switch for a query.
func yes(v bool) string { return strconv.FormatBool(v) }
