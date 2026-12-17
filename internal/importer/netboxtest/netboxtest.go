// Package netboxtest serves the NetBox answers recorded in internal/importer/testdata/netbox, for
// the tests of every package that reads a NetBox: the reader, the API and the command line.
package netboxtest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

// Token is the token the recorded NetBox takes: a v2 token, which goes as Bearer.
const Token = "nbt_k3yForTests.0123456789abcdefghijklmnopqrstuvwxyzABCD"

// PageSize is the page size the answers were recorded with; a reader has to ask for it to find
// them.
const PageSize = 50

// NetBox is a NetBox that answers what was recorded.
type NetBox struct {
	*httptest.Server
	// Auth is the Authorization header it takes; tests may change it before the first request.
	Auth string
	mu   sync.Mutex
	// Requests are the requests it was sent, path and query, in order.
	Requests []string
	// Headers are the Authorization headers it was sent, in order.
	Headers []string
}

// Answers reads the recorded answers: path and query (the query sorted) to the body.
func Answers(t testing.TB) map[string]json.RawMessage {
	t.Helper()
	// The file is found from this source file, so that a test of any package reads the same one.
	_, self, _, _ := runtime.Caller(0)
	b, err := os.ReadFile(filepath.Join(filepath.Dir(self), "..", "testdata", "netbox", "answers.json"))
	if err != nil {
		t.Fatal(err)
	}
	var answers map[string]json.RawMessage
	if err := json.Unmarshal(b, &answers); err != nil {
		t.Fatal(err)
	}
	return answers
}

// Key is how a request is looked up: its path, and its query with the names sorted.
func Key(u *url.URL) string {
	if q := u.Query(); len(q) > 0 {
		return u.Path + "?" + q.Encode()
	}
	return u.Path
}

// Serve starts the recorded NetBox. It refuses a request without Token as NetBox 4.7 does, and
// answers a request it has no answer for with NetBox's 404 page.
func Serve(t testing.TB) *NetBox {
	t.Helper()
	answers := Answers(t)
	nb := &NetBox{Auth: "Bearer " + Token}
	nb.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nb.mu.Lock()
		nb.Requests = append(nb.Requests, Key(r.URL))
		nb.Headers = append(nb.Headers, r.Header.Get("Authorization"))
		want := nb.Auth
		nb.mu.Unlock()
		if r.Header.Get("Authorization") != want {
			// NetBox 4.7.7's answer to a wrong v2 token.
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"detail":"Invalid v2 token"}`))
			return
		}
		body, ok := answers[Key(r.URL)]
		if !ok {
			// NetBox answers an API path it does not have with its HTML 404 page.
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte("<!DOCTYPE html>\n<html lang=\"en\"><head><title>Page Not Found | NetBox</title></head><body></body></html>\n"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
	}))
	t.Cleanup(nb.Close)
	return nb
}
