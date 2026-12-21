// Package opendcimtest serves the openDCIM answers recorded in internal/importer/testdata/opendcim,
// for the tests of every package that reads an openDCIM: the reader, the API and the command line.
package opendcimtest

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

// The user the recorded openDCIM lets in, with the web server's sign-in (Password) or openDCIM's own
// (Key). The key is made up: the recorded answers do not depend on it.
const (
	User     = "reader"
	Password = "reader-2601"
	Key      = "5e8d2c1f0a9b4c7d8e6f5a4b3c2d1e0f"
)

// The ways it lets requests in, as importer names them.
const (
	Basic   = "basic"
	APIKeys = "key"
)

// Refusal is an answer openDCIM gave to a request it did not let in, or did not know.
type Refusal struct {
	Status int    `json:"status"`
	Type   string `json:"content_type"`
	Body   string `json:"body"`
}

// OpenDCIM is an openDCIM that answers what was recorded.
type OpenDCIM struct {
	*httptest.Server
	// Auth is how it lets requests in, Basic or APIKeys; tests may change it before a request.
	Auth string
	// Hook, when set, may answer a request itself instead: it says whether it did.
	Hook func(w http.ResponseWriter, r *http.Request) bool
	mu   sync.Mutex
	// Requests are the requests it was sent, path and query, in order.
	Requests []string
	answers  map[string]json.RawMessage
	refusals map[string]Refusal
}

// folder is the folder of the recorded answers, found from this source file, so that a test of any
// package reads the same one.
func folder() string {
	_, self, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(self), "..", "testdata", "opendcim")
}

// Answers reads the recorded answers: path and query (the query sorted) to the body.
func Answers(t testing.TB) map[string]json.RawMessage {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(folder(), "answers.json"))
	if err != nil {
		t.Fatal(err)
	}
	var answers map[string]json.RawMessage
	if err := json.Unmarshal(b, &answers); err != nil {
		t.Fatal(err)
	}
	return answers
}

// Refusals reads the recorded refusals, by what was wrong: wrong_password, no_password, wrong_key,
// no_key, no_sign_in, no_such_path.
func Refusals(t testing.TB) map[string]Refusal {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(folder(), "refusals.json"))
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]Refusal
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// RequestKey is how a request is looked up: its path, and its query with the names sorted.
func RequestKey(u *url.URL) string {
	if q := u.Query(); len(q) > 0 {
		return u.Path + "?" + q.Encode()
	}
	return u.Path
}

// Set has it answer body to a path with its query (as RequestKey writes it) from then on; nil takes the
// answer away, and the path is then one openDCIM does not have.
func (o *OpenDCIM) Set(key string, body []byte) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if body == nil {
		delete(o.answers, key)
		return
	}
	o.answers[key] = body
}

// Answer is the answer it gives to a path with its query, nil for none.
func (o *OpenDCIM) Answer(key string) []byte {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.answers[key]
}

// Keys are the paths with their queries it has answers for.
func (o *OpenDCIM) Keys() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := make([]string, 0, len(o.answers))
	for k := range o.answers {
		out = append(out, k)
	}
	return out
}

// Sent are the requests it was sent so far.
func (o *OpenDCIM) Sent() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]string(nil), o.Requests...)
}

// refuse answers with a recorded refusal.
func refuse(w http.ResponseWriter, r Refusal) {
	w.Header().Set("Content-Type", r.Type)
	w.WriteHeader(r.Status)
	w.Write([]byte(r.Body))
}

// Serve starts the recorded openDCIM, letting requests in as auth says (Basic or APIKeys). It
// refuses a request without the right user and password or key as openDCIM 26.01 did, and answers
// a path it has no answer for with the API's 404 page.
func Serve(t testing.TB, auth string) *OpenDCIM {
	t.Helper()
	o := &OpenDCIM{Auth: auth, answers: Answers(t), refusals: Refusals(t)}
	o.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o.mu.Lock()
		o.Requests = append(o.Requests, RequestKey(r.URL))
		auth, hook := o.Auth, o.Hook
		body, ok := o.answers[RequestKey(r.URL)]
		o.mu.Unlock()
		if hook != nil && hook(w, r) {
			return
		}
		switch auth {
		case Basic:
			// Apache asks for a user and a password before openDCIM sees the request.
			user, password, given := r.BasicAuth()
			if !given {
				refuse(w, o.refusals["no_password"])
				return
			}
			if user != User || password != Password {
				refuse(w, o.refusals["wrong_password"])
				return
			}
		case APIKeys:
			// openDCIM's API answers Access Denied, with status 200, to a user and key it does not know.
			if r.Header.Get("UserID") == "" || r.Header.Get("APIKey") == "" {
				refuse(w, o.refusals["no_key"])
				return
			}
			if r.Header.Get("UserID") != User || r.Header.Get("APIKey") != Key {
				refuse(w, o.refusals["wrong_key"])
				return
			}
		default:
			// The web server asks for no one, and openDCIM says it needs it to.
			refuse(w, o.refusals["no_sign_in"])
			return
		}
		if !ok {
			refuse(w, o.refusals["no_such_path"])
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
	}))
	t.Cleanup(o.Close)
	return o
}
