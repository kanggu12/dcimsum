//go:build opendcim

package importer

// A test against a running openDCIM, built only with -tags opendcim. It reads the throwaway openDCIM
// of testdata/opendcim (see README.md there) with both of its sign-ins, checks the refusals, takes
// what it read into an empty installation, and with OPENDCIM_RECORD set writes the answers it got
// into that folder as answers.json and refusals.json. From a throwaway container on its network:
//
//	NET=dcimsum-opendcim scripts/throwaway.sh sh -c 'mkdir /tmp/rec && env OPENDCIM_RECORD=/tmp/rec \
//	  OPENDCIM_KEY=... go test -tags opendcim -count=1 -run Live -v ./internal/importer/ >&2 && \
//	  tar -c -C /tmp/rec .' | tar -x -C internal/importer/testdata/opendcim
//
// OPENDCIM_KEY is the API key openDCIM made for the user reader.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// The throwaway openDCIM: its three addresses and the read-only user, as compose.yaml and the
// Dockerfile make them.
const (
	liveWeb      = "http://opendcim"
	liveKeys     = "http://opendcim-keys"
	liveOpen     = "http://opendcim-open"
	liveUser     = "reader"
	livePassword = "reader-2601"
)

// recorder keeps the body of every answer that went through it, by path and sorted query.
type recorder struct {
	next    http.RoundTripper
	mu      sync.Mutex
	answers map[string]json.RawMessage
}

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := r.next.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil {
		return nil, err
	}
	res.Body = io.NopCloser(bytes.NewReader(body))
	if res.StatusCode == http.StatusOK && json.Valid(body) {
		key := req.URL.Path
		if q := req.URL.Query(); len(q) > 0 {
			key += "?" + q.Encode()
		}
		r.mu.Lock()
		r.answers[key] = append(json.RawMessage(nil), body...)
		r.mu.Unlock()
	}
	return res, nil
}

// refusal is an answer openDCIM gave to a request it did not let in, or did not know.
type refusal struct {
	Status int    `json:"status"`
	Type   string `json:"content_type"`
	Body   string `json:"body"`
}

func TestLiveOpenDCIM(t *testing.T) {
	key := os.Getenv("OPENDCIM_KEY")
	if key == "" {
		t.Skip("OPENDCIM_KEY is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	basic := OpenDCIMSource{ThisHost: true, URL: liveWeb, Auth: OpenDCIMBasic, User: liveUser, Secret: livePassword}
	c, err := newOpenDCIMClient(basic)
	if err != nil {
		t.Fatal(err)
	}
	rec := &recorder{next: c.http.Transport, answers: map[string]json.RawMessage{}}
	c.http.Transport = rec
	data, err := c.fetch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	read := data.convert()
	t.Logf("read %v", read.Counts)
	t.Logf("%d problems, %d notes; the file has %d sites, %d rooms, %d racks, %d devices, %d cables",
		len(read.Problems), len(read.Notes), len(read.Document.Sites), len(read.Document.Rooms), len(read.Document.Racks),
		len(read.Document.Devices), len(read.Document.Cables))
	for _, p := range read.Problems {
		t.Logf("problem %s: %s", p.Key, p.Message)
	}
	for _, n := range read.Notes {
		t.Logf("note %s: %s", n.Key, n.Message)
	}
	if read.Counts["devices"] == 0 || len(read.Document.Devices) == 0 {
		t.Fatal("nothing read")
	}

	// The same openDCIM read with an API key, behind openDCIM's own sign-in, reads the same.
	keyed, err := ReadOpenDCIM(ctx, OpenDCIMSource{ThisHost: true, URL: liveKeys + "/api/v1/", Auth: OpenDCIMKey, User: liveUser, Secret: key})
	if err != nil {
		t.Fatalf("with the API key: %v", err)
	}
	if a, b := asJSON(t, keyed), asJSON(t, read); a != b {
		t.Fatal("a read with the API key differs from a read with the password")
	}

	// Each refusal is the field to fix, and says why.
	for _, tc := range []struct {
		name  string
		src   OpenDCIMSource
		field string
	}{
		{"wrong password", OpenDCIMSource{URL: liveWeb, Auth: OpenDCIMBasic, User: liveUser, Secret: "not-the-password"}, "secret"},
		{"wrong key", OpenDCIMSource{URL: liveKeys, Auth: OpenDCIMKey, User: liveUser, Secret: "0123456789abcdef0123456789abcdef"}, "secret"},
		{"key where the web server signs in", OpenDCIMSource{URL: liveWeb, Auth: OpenDCIMKey, User: liveUser, Secret: key}, "auth"},
		{"password where openDCIM signs in", OpenDCIMSource{URL: liveKeys, Auth: OpenDCIMBasic, User: liveUser, Secret: livePassword}, "auth"},
		{"key where nobody signs in", OpenDCIMSource{URL: liveOpen, Auth: OpenDCIMKey, User: liveUser, Secret: key}, "auth"},
		{"password where nobody signs in", OpenDCIMSource{URL: liveOpen, Auth: OpenDCIMBasic, User: liveUser, Secret: livePassword}, "url"},
	} {
		tc.src.ThisHost = true
		_, err := ReadOpenDCIM(ctx, tc.src)
		var oe *OpenDCIMError
		if !errors.As(err, &oe) || oe.Field != tc.field {
			t.Fatalf("%s: %v", tc.name, err)
		}
		t.Logf("%s: %s (%s)", tc.name, err, OpenDCIMClassOf(err))
	}

	// What can be carried over goes into an empty installation whole.
	s := openStore(t)
	res := run(t, s, read.Document, Options{})
	if !res.Applied || len(res.Problems) != 0 {
		t.Fatalf("%s", asJSON(t, res))
	}
	t.Logf("stored: %s", asJSON(t, res.Counts))

	dir := os.Getenv("OPENDCIM_RECORD")
	if dir == "" {
		return
	}
	// The answers openDCIM gives to what it does not let in, and to a path it does not have, as
	// they come: the fake openDCIM of the tests answers with them.
	refusals := map[string]refusal{}
	for name, r := range map[string]struct {
		url, user, password string
		headers             map[string]string
	}{
		"wrong_password": {url: liveWeb + "/api/v1/datacenter", user: liveUser, password: "not-the-password"},
		"no_password":    {url: liveWeb + "/api/v1/datacenter"},
		"wrong_key":      {url: liveKeys + "/api/v1/datacenter", headers: map[string]string{"UserID": liveUser, "APIKey": "0123456789abcdef0123456789abcdef"}},
		"no_key":         {url: liveKeys + "/api/v1/datacenter"},
		"no_sign_in":     {url: liveOpen + "/api/v1/datacenter"},
		"no_such_path":   {url: liveWeb + "/api/v1/nosuchlist", user: liveUser, password: livePassword},
	} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.url, nil)
		if err != nil {
			t.Fatal(err)
		}
		if r.user != "" {
			req.SetBasicAuth(r.user, r.password)
		}
		for k, v := range r.headers {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		refusals[name] = refusal{Status: res.StatusCode, Type: res.Header.Get("Content-Type"), Body: string(body)}
	}
	write := func(name string, v any) {
		b, err := json.MarshalIndent(v, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("answers.json", rec.answers)
	write("refusals.json", refusals)
}
