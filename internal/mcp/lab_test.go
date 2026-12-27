package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/examples"
	"github.com/kanggu12/dcimsum/internal/alerts"
	"github.com/kanggu12/dcimsum/internal/api"
	"github.com/kanggu12/dcimsum/internal/backup"
	"github.com/kanggu12/dcimsum/internal/clusters"
	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/collect/sshx"
	"github.com/kanggu12/dcimsum/internal/discover"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/example"
	"github.com/kanggu12/dcimsum/internal/hw"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/netboxes"
	"github.com/kanggu12/dcimsum/internal/settings"
	"github.com/kanggu12/dcimsum/internal/snmp"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
	"github.com/kanggu12/dcimsum/internal/vault"
)

const labCode = "mcp-test-code-0123456789"

// lab is a server of its own with the records of the example installation and a token of each role.
type lab struct {
	// query is what follows the address, as ?tools=devices.
	query string
	t     *testing.T
	url   string
	// tokens are the API tokens by role.
	tokens map[string]string
	mcp    *Server

	mu sync.Mutex
	// asked are the API requests the tools made since it was last emptied: method and path.
	asked [][2]string
}

// newLab starts the server, with the API under /api/v1 and the tools at /mcp as dcimsum serve has
// them. Requests from this machine may say where they come from, as behind a proxy.
func newLab(t *testing.T) *lab {
	t.Helper()
	return labOf(t, false)
}

// livingLab is newLab whose machines answer, out of memory, and have a history of readings. That
// takes seconds to write, so only the tests that look at it have one.
func livingLab(t *testing.T) *lab {
	t.Helper()
	return labOf(t, true)
}

func labOf(t *testing.T, living bool) *lab {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(ctx, storetest.Where(t, filepath.Join(dir, "dcimsum.db")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	v, err := vault.Load(filepath.Join(dir, "secret.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	log := storetest.Log(t)
	ev := events.New()
	jm, err := jobs.New(ctx, st, ev, log)
	if err != nil {
		t.Fatal(err)
	}
	// Before the database closes.
	t.Cleanup(func() { jm.Shutdown(context.Background()) })
	sc, err := settings.NewCache(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	bmcs := hw.NewReader(log)
	m := collect.New(st, v, jm, ev, sshx.New(), bmcs, func(_ string, def int) int { return def })
	m.SetSNMP(snmp.New())
	var world *example.World
	if living {
		if world, err = example.New(examples.Example, st.MadeByExample); err != nil {
			t.Fatal(err)
		}
		world.SetPace(time.Millisecond)
		m.SetStandin(world)
	}
	// Alerts go to this machine, where a test's own receiver is, and scans look only at the
	// loopback of the container the test runs in.
	alerter := alerts.New(alerts.Options{Store: st, Vault: v, Settings: sc, Log: log, Sender: &alerts.Sender{ThisHost: true}})
	// Read when it is asked for, so that a test knows what it finds.
	reader := clusters.Options{Store: st, Vault: v, Log: log}
	if world != nil {
		world.Know(st)
		reader.Standin = world
	}
	_, h := api.New(api.Config{AllowThisHost: true, Version: "test", SetupCode: labCode, Example: examples.Example, Machines: world,
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}},
		api.Deps{Store: st, Vault: v, Jobs: jm, Events: ev, Settings: sc, Log: log, Collector: m, Alerts: alerter, Clusters: clusters.New(reader),
			NetBoxes: netboxes.New(netboxes.Options{Store: st, Vault: v, Jobs: jm, Events: ev, Log: log, ThisHost: true}),
			Scans:    discover.New(st, jm, ev, m, bmcs, log), Backups: backup.NewKeeper(st, dir, "", sc, log, func() {})})

	l := &lab{t: t, tokens: map[string]string{}, mcp: New("test", log)}
	mux := http.NewServeMux()
	mux.Handle("/api/v1/", http.StripPrefix("/api/v1", h))
	mux.Handle("/mcp", l.mcp.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l.mu.Lock()
		l.asked = append(l.asked, [2]string{r.Method, r.URL.Path})
		l.mu.Unlock()
		h.ServeHTTP(w, r)
	}), "https://dcimsum.example.net"))
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	l.url = ts.URL
	l.signUp()
	return l
}

// signUp sets the server up with the example and makes a user and a token of each role.
func (l *lab) signUp() {
	l.t.Helper()
	const password = "correct horse battery"
	session := func() func(method, path string, in, out any) {
		jar, _ := cookiejar.New(nil)
		client, csrf := &http.Client{Jar: jar}, ""
		return func(method, path string, in, out any) {
			l.t.Helper()
			b, _ := json.Marshal(in)
			req, _ := http.NewRequest(method, l.url+"/api/v1"+path, bytes.NewReader(b))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-CSRF-Token", csrf)
			resp, err := client.Do(req)
			if err != nil {
				l.t.Fatal(err)
			}
			defer resp.Body.Close()
			b, _ = io.ReadAll(resp.Body)
			if resp.StatusCode > 299 {
				l.t.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, b)
			}
			var me struct {
				CSRF string `json:"csrf"`
			}
			if json.Unmarshal(b, &me); me.CSRF != "" {
				csrf = me.CSRF
			}
			if out != nil {
				if err := json.Unmarshal(b, out); err != nil {
					l.t.Fatal(err)
				}
			}
		}
	}
	first := session()
	first("POST", "/setup/admin", map[string]any{"code": labCode, "username": "admin", "password": password}, nil)
	first("PUT", "/setup/install", map[string]any{"name": "Lab", "timezone": "UTC"}, nil)
	first("POST", "/setup/finish", map[string]any{"start": "example"}, nil)
	for _, role := range []string{viewer, operator, admin} {
		do := first
		if role != admin {
			first("POST", "/users", map[string]any{"username": "the." + role, "password": password, "role": role}, nil)
			do = session()
			do("POST", "/auth/login", map[string]any{"username": "the." + role, "password": password}, nil)
		}
		var made struct {
			Text string `json:"text"`
		}
		do("POST", "/tokens", map[string]any{"name": "test", "scope": role}, &made)
		if made.Text == "" {
			l.t.Fatal("no token came")
		}
		l.tokens[role] = made.Text
	}
}

// remote is the API over HTTP with the token of a role, as "dcimsum mcp" has it.
func (l *lab) remote(role string) API {
	return &Remote{Base: l.url + "/api/v1", Token: l.tokens[role], Agent: "test", Client: http.DefaultClient}
}

// api makes a request straight to the API, for what a test prepares.
func (l *lab) api(method, path string, in any) map[string]any {
	l.t.Helper()
	r := &Request{Method: method, Path: path}
	if in != nil {
		r.Body, _ = json.Marshal(in)
	}
	resp, err := l.remote(admin).Do(context.Background(), r)
	if err != nil || resp.Status > 299 {
		l.t.Fatalf("%s %s: %v %s", method, path, err, resp.Body)
	}
	out := map[string]any{}
	json.Unmarshal(resp.Body, &out)
	return out
}

// answered is what came back from /mcp.
type answered struct {
	status int
	header http.Header
	raw    string
	ID     any            `json:"id"`
	Result map[string]any `json:"result"`
	Error  *struct {
		Code    int            `json:"code"`
		Message string         `json:"message"`
		Data    map[string]any `json:"data"`
	} `json:"error"`
}

// post sends a body to /mcp as a role, or as nobody for "". Headers come by turns, a name and a
// value, and take the place of the usual ones; an empty value leaves one out.
func (l *lab) post(role, body string, headers ...string) *answered {
	l.t.Helper()
	return l.send("POST", role, body, headers...)
}

func (l *lab) send(method, role, body string, headers ...string) *answered {
	l.t.Helper()
	req, err := http.NewRequest(method, l.url+"/mcp"+l.query, strings.NewReader(body))
	if err != nil {
		l.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if role != "" {
		req.Header.Set("Authorization", "Bearer "+l.tokens[role])
	}
	for i := 0; i+1 < len(headers); i += 2 {
		if headers[i+1] == "" {
			req.Header.Del(headers[i])
		} else {
			req.Header.Set(headers[i], headers[i+1])
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		l.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		l.t.Fatal(err)
	}
	a := &answered{status: resp.StatusCode, header: resp.Header, raw: string(b)}
	if len(b) > 0 && b[0] == '{' {
		if err := json.Unmarshal(b, a); err != nil {
			l.t.Fatalf("%v: %s", err, b)
		}
	}
	return a
}

// request writes a request of an older revision.
func request(id any, method string, params any) string {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	return string(b)
}

// textOf takes the text out of a tool's result, and tells whether it is an error.
func textOf(t *testing.T, result map[string]any) (string, bool) {
	t.Helper()
	items, _ := result["content"].([]any)
	if len(items) != 1 {
		t.Fatalf("no one text in %v", result)
	}
	bad, _ := result["isError"].(bool)
	return items[0].(map[string]any)["text"].(string), bad
}

// tool calls a tool over HTTP as a role.
func (l *lab) tool(role, name string, args any) (string, bool) {
	l.t.Helper()
	a := l.post(role, request(1, "tools/call", map[string]any{"name": name, "arguments": args}))
	if a.status != 200 || a.Error != nil {
		l.t.Fatalf("%s: %d %s", name, a.status, a.raw)
	}
	return textOf(l.t, a.Result)
}

// works calls a tool that has to work, and wants texts in its answer.
func (l *lab) works(role, name string, args any, wants ...string) string {
	l.t.Helper()
	text, bad := l.tool(role, name, args)
	if bad {
		l.t.Errorf("%s %v failed: %s", name, args, text)
		return text
	}
	if !json.Valid([]byte(text)) {
		l.t.Errorf("%s %v: not JSON: %.300s", name, args, text)
	}
	for _, w := range wants {
		if !strings.Contains(text, w) {
			l.t.Errorf("%s %v: no %q in %.3000s", name, args, w, text)
		}
	}
	return text
}

// fails calls a tool that has to fail, and wants texts in its error.
func (l *lab) fails(role, name string, args any, wants ...string) string {
	l.t.Helper()
	text, bad := l.tool(role, name, args)
	if !bad {
		l.t.Fatalf("%s %v worked: %.1000s", name, args, text)
	}
	for _, w := range wants {
		if !strings.Contains(text, w) {
			l.t.Errorf("%s %v: no %q in %s", name, args, w, text)
		}
	}
	return text
}

// obj is an object of JSON.
type obj = map[string]any

// in reads a value out of an answer: at(text, "items", 0, "id").
func in(t *testing.T, text string, path ...any) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatalf("%v: %.300s", err, text)
	}
	for _, p := range path {
		switch p := p.(type) {
		case string:
			m, _ := v.(map[string]any)
			v = m[p]
		case int:
			s, _ := v.([]any)
			if p >= len(s) {
				t.Fatalf("no %v in %.600s", path, text)
			}
			v = s[p]
		}
	}
	return v
}
