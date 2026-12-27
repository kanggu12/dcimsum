package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A secret store from the command line, and what is done with one credential: its uses, a try on a device,
// and another secret, which is stored only when the device takes it.
func TestStoresAndCredentials(t *testing.T) {
	vault := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("X-Vault-Token") != "s.good":
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"errors":["permission denied","invalid token"]}`))
		case r.URL.Path == "/v1/auth/token/lookup-self":
			w.Write([]byte(`{"data":{"ttl":0,"renewable":false}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"errors":[]}`))
		}
	}))
	t.Cleanup(vault.Close)
	col := &fakeCollector{}
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", serverWith(t, col)); code != 0 {
		t.Fatalf("sign in: %d %s", code, errs)
	}
	c, err := loadClient()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.do("POST", "/credentials", map[string]any{"name": "wide", "kind": "ssh_password", "username": "root", "secret": "made-up-password"}, nil); err != nil {
		t.Fatal(err)
	}
	says := func(want string, args ...string) {
		t.Helper()
		if out, errs, code := cli(t, "", args...); code != 0 || !strings.Contains(out+errs, want) {
			t.Errorf("%q: %d %s %s, want %q", args, code, out, errs, want)
		}
	}
	fails := func(want string, args ...string) {
		t.Helper()
		if out, errs, code := cli(t, "", args...); code != 1 || !strings.Contains(errs, want) {
			t.Errorf("%q: %d %s %s, want %q", args, code, out, errs, want)
		}
	}
	file := func(text string) string {
		p := filepath.Join(t.TempDir(), "secret")
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	good, wrong := file("s.good\n"), file("s.wrong\n")
	add := []string{"stores", "add", "Vault", "--address", vault.URL, "--secret-file"}
	fails("auth", append(add, wrong, "--dry-run")...)
	says("Signed in. Nothing was stored.", append(add, good, "--dry-run")...)
	fails("there is no secret store", "stores", "read", "Vault")
	says("Vault gave the secrets of 0 credentials.", append(add, good)...)
	says(vault.URL, "stores", "list")
	fails("again", "stores", "set", "vault", "--address", vault.URL+"/other", "--name", "Moved")
	says("Changed Main.", "stores", "set", "vault", "--name", "Main")
	fails("nobody answered", "stores", "remove", "main")
	says("Deleted Main.", "stores", "remove", "main", "--yes")

	says("Signed in to cn001.", "credentials", "try", "wide", "--device", "cn001")
	fails("--device NAME", "credentials", "try", "wide")
	fails("--secret-file FILE", "credentials", "replace", "wide")
	says("wide has the new secret.", "credentials", "replace", "wide", "--secret-file", good, "--device", "cn001")
	col.refuse = true
	fails("Nothing was stored.", "credentials", "replace", "wide", "--secret-file", wrong, "--device", "cn001")
	says("WHAT", "credentials", "uses", "wide")
	says("wide is used for ssh on 1 device that had another.", "credentials", "use", "wide", "--device", "cn001")
	says("wide is used for ssh on 0 devices that had another.", "credentials", "use", "wide", "--device", "cn001")
	if _, err := c.do(http.MethodPost, "/credentials", map[string]any{"name": "root 100% sure", "kind": "ssh_password", "username": "root", "secret": "made-up-password"}, nil); err != nil {
		t.Fatal(err)
	}
	says("root 100% sure is used for ssh on 1 device that had another.", "credentials", "use", "root 100% sure", "--device", "cn001")
	says("The rules give a credential for ssh again to 1 device.", "credentials", "use", "--rules", "--for", "ssh", "--device", "cn001")
	fails("is a credential for ssh, and not for bmc", "credentials", "use", "wide", "--for", "bmc", "--device", "cn001")
	fails("goes with --for", "credentials", "use", "--rules", "--device", "cn001")
	fails("name the devices", "credentials", "use", "wide")
	fails("there is no device", "credentials", "use", "wide", "--device", "nowhere")
	fails("there is no credential", "credentials", "uses", "nobody's")
}

func TestStorageCommand(t *testing.T) {
	signedIn(t)
	want(t, []string{"storage"}, "DATA", "The database has")
	want(t, []string{"storage", "--measure"}, "readings", "7 days", "always")
	wantError(t, []string{"storage", "--measure", "--compact"}, "either")
	if out, errs, code := cli(t, "", "storage", "--compact"); code != 0 && !strings.Contains(errs, "looks after its own files") {
		t.Errorf("%d %s %s", code, out, errs)
	}
}
