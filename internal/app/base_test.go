package app

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// A request is answered the same with the path in front and without it, and the rest of it stays.
func TestUnder(t *testing.T) {
	for _, c := range []struct{ base, asked, path, raw string }{
		{"/dcim", "/dcim/api/v1/info?standby=ok", "/api/v1/info", ""},
		{"/dcim", "/api/v1/info?standby=ok", "/api/v1/info", ""},
		{"/dcim", "/dcim", "/", ""},
		{"/dcim", "/dcim/", "/", ""},
		{"/dcim", "/dcimsum", "/dcimsum", ""},
		{"/dcim", "/dcim/backups/a%2Fb", "/backups/a/b", "/backups/a%2Fb"},
		{"/a/b", "/a/b/racks/3", "/racks/3", ""},
		{"", "/racks/3", "/racks/3", ""},
	} {
		var got *http.Request
		h := under(c.base, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r }))
		r := httptest.NewRequest("GET", c.asked, nil)
		whole := r.URL.Path
		h.ServeHTTP(httptest.NewRecorder(), r)
		if got.URL.Path != c.path || got.URL.RawPath != c.raw || got.URL.RawQuery != r.URL.RawQuery {
			t.Errorf("%s under %q: %q, %q, %q", c.asked, c.base, got.URL.Path, got.URL.RawPath, got.URL.RawQuery)
		}
		if r.URL.Path != whole {
			t.Errorf("%s: the caller's request became %s", c.asked, r.URL.Path)
		}
	}
}
