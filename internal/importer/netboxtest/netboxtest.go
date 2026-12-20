// Package netboxtest serves the NetBox answers recorded in internal/importer/testdata/netbox, for
// the tests of every package that reads a NetBox: the reader, the API and the command line.
package netboxtest

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Token is the token the recorded NetBox takes: a v2 token, which goes as Bearer.
const Token = "nbt_k3yForTests.0123456789abcdefghijklmnopqrstuvwxyzABCD"

// PageSize is the page size the answers were recorded with: a reader that asks for it gets the
// pages as NetBox sent them, links and all.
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
	answers map[string]json.RawMessage
	joined  map[string]*list
}

// Change has the NetBox answer something else from then on: do gets the objects of a list, such as
// dcim/devices, as the recorded answers have them, and gives them back changed.
func (nb *NetBox) Change(t testing.TB, name string, do func([]map[string]any) []map[string]any) {
	t.Helper()
	nb.mu.Lock()
	defer nb.mu.Unlock()
	path := "/api/" + name + "/"
	found := false
	for key, l := range nb.joined {
		if !strings.HasPrefix(key, path+"?") {
			continue
		}
		found = true
		objects := make([]map[string]any, len(l.results))
		for i, b := range l.results {
			if err := json.Unmarshal(b, &objects[i]); err != nil {
				t.Fatal(err)
			}
		}
		l.results = nil
		for _, o := range do(objects) {
			b, err := json.Marshal(o)
			if err != nil {
				t.Fatal(err)
			}
			l.results = append(l.results, b)
		}
	}
	if !found {
		t.Fatalf("no list %s was recorded", name)
	}
	// The pages as they were recorded are not true any more.
	maps.DeleteFunc(nb.answers, func(key string, _ json.RawMessage) bool { return strings.HasPrefix(key, path+"?") })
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

// list is the objects of one list as recorded, all pages in order.
type list struct {
	results []json.RawMessage
}

// lists joins the recorded pages of each list, by path and fields, so that a reader asking for
// another page size than the recorded one is answered with the same objects.
func lists(t testing.TB, answers map[string]json.RawMessage) map[string]*list {
	t.Helper()
	type page struct {
		offset  int
		results []json.RawMessage
	}
	pages := map[string][]page{}
	for key, body := range answers {
		u, err := url.Parse(key)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if !q.Has("limit") {
			// The status page is not a list.
			continue
		}
		var p struct {
			Results []json.RawMessage `json:"results"`
		}
		if err := json.Unmarshal(body, &p); err != nil {
			t.Fatal(err)
		}
		offset, _ := strconv.Atoi(q.Get("offset"))
		name := u.Path + "?" + q.Get("fields")
		pages[name] = append(pages[name], page{offset, p.Results})
	}
	out := map[string]*list{}
	for name, ps := range pages {
		sort.Slice(ps, func(i, j int) bool { return ps[i].offset < ps[j].offset })
		l := &list{}
		for _, p := range ps {
			l.results = append(l.results, p.results...)
		}
		out[name] = l
	}
	return out
}

// page answers a page of a list the way NetBox does: a count, the next page's link (with
// NetBox's own address, as the recorded links have), and the objects.
func (l *list) page(u *url.URL) []byte {
	q := u.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	if limit <= 0 {
		limit = PageSize
	}
	end := min(offset+limit, len(l.results))
	var next *string
	if end < len(l.results) {
		q.Set("offset", strconv.Itoa(end))
		link := "http://netbox.example" + u.Path + "?" + q.Encode()
		next = &link
	}
	b, _ := json.Marshal(map[string]any{"count": len(l.results), "next": next, "previous": nil, "results": l.results[min(offset, end):end]})
	return b
}

// Serve starts the recorded NetBox. It refuses a request without Token as NetBox 4.7 does, and
// answers a request it has no answer for with NetBox's 404 page. A page of a size other than the
// recorded one is cut from the recorded objects.
func Serve(t testing.TB) *NetBox {
	t.Helper()
	answers := Answers(t)
	nb := &NetBox{Auth: "Bearer " + Token, answers: answers, joined: lists(t, answers)}
	nb.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nb.mu.Lock()
		nb.Requests = append(nb.Requests, Key(r.URL))
		nb.Headers = append(nb.Headers, r.Header.Get("Authorization"))
		want := nb.Auth
		body, ok := nb.answers[Key(r.URL)]
		if l := nb.joined[r.URL.Path+"?"+r.URL.Query().Get("fields")]; !ok && l != nil {
			body, ok = l.page(r.URL), true
		}
		nb.mu.Unlock()
		if r.Header.Get("Authorization") != want {
			// NetBox 4.7.7's answer to a wrong v2 token.
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"detail":"Invalid v2 token"}`))
			return
		}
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
