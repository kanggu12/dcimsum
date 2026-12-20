package api

import (
	"context"
	"testing"
)

// Under a path, a browser is sent nowhere but below it, and its cookies go nowhere else.
func TestBelowThePath(t *testing.T) {
	s, _ := New(Config{PublicURL: "https://example.com/dcim"}, Deps{})
	for next, want := range map[string]string{
		"/dcim/racks/3?x=1": "/dcim/racks/3?x=1",
		"/dcim/":            "/dcim/",
		"":                  "/dcim/",
		"/dcim":             "/dcim/",
		// Another program at the same name.
		"/wiki/":                  "/dcim/",
		"/dcimsum/":               "/dcim/",
		"/dcim/../wiki/":          "/dcim/",
		"/dcim/%2e%2e/wiki/":      "/dcim/",
		"/dcim/..":                "/dcim/",
		"/dcim/api/v1/auth/me":    "/dcim/",
		"//evil.example/dcim/":    "/dcim/",
		"/dcim/\\evil.example/":   "/dcim/",
		"https://evil.example/":   "/dcim/",
		"/dcim/devices?q=a%2F..b": "/dcim/devices?q=a%2F..b",
	} {
		if got := s.ownPage(next); got != want {
			t.Errorf("%q leads to %q, not %q", next, got, want)
		}
	}
	ctx := context.Background()
	if c := s.cookie(ctx, "x", 1); c.Path != "/dcim" || !c.Secure {
		t.Errorf("the session is for %q, secure %v", c.Path, c.Secure)
	}
	if c := s.try(ctx, "x", 1); c.Path != "/dcim"+tryPath {
		t.Errorf("a sign-in on its way is for %q", c.Path)
	}
	if got := s.notSignedIn(ctx, busy()).Location; got != "/dcim/?sign_in="+busy().Code {
		t.Errorf("a refused sign-in leads to %q", got)
	}
	if got := s.API().OpenAPI().Servers[0].URL; got != "/dcim/api/v1" {
		t.Errorf("the description says the API is at %q", got)
	}
	// And the whole address for one that has it.
	s, _ = New(Config{PublicURL: "https://dcim.example.com"}, Deps{})
	if c := s.cookie(ctx, "x", 1); c.Path != "/" || s.ownPage("/racks/3") != "/racks/3" || s.ownPage("/wiki/../..") != "/" {
		t.Errorf("at the root: the session is for %q", c.Path)
	}
}
