package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The identity providers as the command line shows them, of a server that answers as the API does: a
// certificate that ends, one that has ended, and dcimsum's own metadata as a file.
func TestProviders(t *testing.T) {
	end := func(d time.Duration) model.Millis { return model.Millis(time.Now().Add(d).UnixMilli()) }
	saml := model.IdentityProvider{Users: 3, IdentityProviderFields: model.IdentityProviderFields{Name: "Company", Kind: "saml", Enabled: true, DefaultRole: "none",
		Issuer: "https://sso.example.com/idp", SignInURL: "https://sso.example.com/sso", UsernameClaim: "account", AdminGroups: model.Tags{"dcim-admins", "infra"}},
		SAML: &model.SAMLAbout{Certificates: []model.SAMLCertificate{{Subject: "old", SHA256: "AA:BB", NotAfter: end(-time.Hour)}, {Subject: "new", SHA256: "CC:DD", NotAfter: end(1000 * time.Hour)}}, Names: model.SAMLNames{Username: "uid", Groups: "groups"}}}
	ldap := model.IdentityProvider{IdentityProviderFields: model.IdentityProviderFields{Name: "Office", Kind: "ldap", DefaultRole: "viewer", Servers: model.Tags{"dc1", "dc2"}, BaseDN: "dc=example,dc=com"}}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/identity-providers":
			json.NewEncoder(w).Encode(map[string]any{"items": []any{saml, ldap}, "total": 2})
		case "/api/v1/auth/saml/metadata":
			w.Header().Set("Content-Type", "application/samlmetadata+xml")
			w.Write([]byte("<EntityDescriptor/>\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", ts.URL)
	t.Setenv("DCIMSUM_TOKEN", "dcs_made_up")
	run := func(want int, args ...string) string {
		t.Helper()
		out, errs, code := cli(t, "", append([]string{"providers"}, args...)...)
		if code != want {
			t.Fatalf("%q: %d %s %s", args, code, out, errs)
		}
		return out + errs
	}
	has := func(out string, all ...string) {
		t.Helper()
		for _, want := range all {
			if !strings.Contains(out, want) {
				t.Errorf("%q is not in\n%s", want, out)
			}
		}
	}
	has(run(0, "list"), "Company", "SAML 2.0", "https://sso.example.com/idp", "until "+saml.SAML.Certificates[1].NotAfter.Time().Format(time.DateOnly), "dc1, dc2", "off", "2 identity providers")
	has(run(0, "show", "company"), "https://sso.example.com/sso", "old, ended ", "new, until ", "CC:DD", "account", "dcim-admins, infra", "cannot sign in")
	has(run(0, "show", "Office"), "dc=example,dc=com", "viewer")
	has(run(0, "show", "Company", "--json"), `"issuer": "https://sso.example.com/idp"`)
	has(run(1, "show", "Nobody"), "there is no identity provider")
	has(run(1, "add"), "providers has no", "web interface")
	has(run(0, "metadata"), "<EntityDescriptor/>")
	file := filepath.Join(t.TempDir(), "dcimsum.xml")
	has(run(0, "metadata", "--out", file), "Wrote ")
	if b, err := os.ReadFile(file); err != nil || string(b) != "<EntityDescriptor/>\n" {
		t.Errorf("%q %v", b, err)
	}
}
