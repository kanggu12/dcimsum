package api

import (
	"bytes"
	"strings"
	"testing"
)

// The files of a device list hold what its filter finds; the two that name the jump hosts are for
// an operator, and no file holds a secret or a user name.
func TestDeviceFiles(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	v, o := e.user(a, "vera", "viewer"), e.user(a, "otto", "operator")
	cred := a.do("POST", "/credentials", map[string]any{"name": "jump-login", "kind": "ssh_password", "username": "jumper", "secret": "hunter2-secret"}).want(t, 201)
	path := a.do("POST", "/access-paths", map[string]any{"name": "dmz", "hops": []any{map[string]any{"host": "jump.example.net", "credential_id": cred.body["id"]}}}).want(t, 201)
	a.do("POST", "/devices", map[string]any{"name": "web1", "kind": "server", "host_ip": "192.0.2.10", "access_path_id": path.body["id"], "tags": []string{"web"}}).want(t, 201)
	a.do("POST", "/devices", map[string]any{"name": "db1", "kind": "storage", "host_ip": "192.0.2.11"}).want(t, 201)

	r := v.do("GET", "/devices/export?tag=web", nil).want(t, 200)
	if s := string(r.raw); !strings.Contains(s, "web1") || strings.Contains(s, "db1") {
		t.Errorf("the list of one tag: %s", s)
	}
	if r := v.do("GET", "/devices/export?format=xlsx&kind=storage", nil).want(t, 200); !bytes.HasPrefix(r.raw, []byte("PK\x03\x04")) {
		t.Errorf("a workbook starts with %q", r.raw[:min(8, len(r.raw))])
	}
	v.do("GET", "/devices/export?format=pdf", nil).want(t, 422)
	for _, p := range []string{"/export/ssh-config", "/export/ansible"} {
		v.do("GET", p, nil).want(t, 403)
		s := string(o.do("GET", p+"?kind=server", nil).want(t, 200).raw)
		if !strings.Contains(s, "192.0.2.10") || strings.Contains(s, "192.0.2.11") || !strings.Contains(s, "ProxyJump") || !strings.Contains(s, "jump.example.net") {
			t.Errorf("%s: %s", p, s)
		}
		if strings.Contains(s, "hunter2") || strings.Contains(s, "jumper") {
			t.Errorf("%s tells a sign-in: %s", p, s)
		}
	}
}
