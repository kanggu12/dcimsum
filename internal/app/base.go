package app

import (
	"net/http"
	"net/url"
	"strings"
)

// under serves h below a path, as behind a proxy that gives every program one of its own. A proxy
// either passes the path on or takes it away, and a probe or a command on this machine asks without
// it, so h is served both ways: which of the two a proxy does is nothing to set.
func under(base string, h http.Handler) http.Handler {
	if base == "" {
		return h
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, ok := cutBase(r.URL.Path, base)
		if !ok {
			h.ServeHTTP(w, r)
			return
		}
		// A copy, as the caller may still read the request: the log has the whole path.
		in := new(http.Request)
		*in = *r
		in.URL = new(url.URL)
		*in.URL = *r.URL
		in.URL.Path = path
		// The base has plain letters only, so it is the same in a path as it was sent.
		if raw, ok := cutBase(r.URL.RawPath, base); ok && r.URL.RawPath != "" {
			in.URL.RawPath = raw
		}
		h.ServeHTTP(w, in)
		// What the router noted of the request (the pattern it took) goes back to the original.
		r.Pattern = in.Pattern
	})
}

// cutBase is path without base in front, and whether it was there. /dcimsum is not under /dcim.
func cutBase(path, base string) (string, bool) {
	rest, ok := strings.CutPrefix(path, base)
	switch {
	case !ok:
		return path, false
	case rest == "":
		return "/", true
	case rest[0] != '/':
		return path, false
	}
	return rest, true
}
