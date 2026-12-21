//go:build lab

package api

import (
	"fmt"
	"image/color"
	"testing"
)

// The graphical console of the lab's kvm1 (lab/kvm: Xvfb and x11vnc, one blue on 800 by 600) through
// the whole server: the credential, the access path over the jump host, the sign-in to a real VNC
// server with its password, and the stream to a viewer. Run it as the tests of internal/hw that
// need the lab.
func TestLabGraphicalConsole(t *testing.T) {
	e := newCollectEnv(t)
	t.Cleanup(e.srv.CloseConsoles)
	a := e.setup()
	a.consoles(t, "admin")
	cred := func(name, kind, user, secret string) any {
		return a.do("POST", "/credentials", map[string]any{"name": name, "kind": kind, "username": user, "secret": secret}).want(t, 201).body["id"]
	}
	path := a.do("POST", "/access-paths", map[string]any{"name": "lab jump", "hops": []any{map[string]any{"host": "jump", "port": 22, "credential_id": cred("jump", "ssh_password", "jump", "Lab-Jump-Pass1")}}}).want(t, 201).body["id"]
	vnc := cred("kvm1", "bmc", "admin", "Lab-Kvm-Pass1")
	add := func(name string, more map[string]any) string {
		body := map[string]any{"name": name, "kind": "server", "bmc_address": "kvm1", "bmc_protocol": "redfish"}
		for k, v := range more {
			body[k] = v
		}
		id := a.do("POST", "/devices", body).want(t, 201).body["id"]
		a.do("PUT", fmt.Sprintf("/devices/%v/credentials/bmc", id), map[string]any{"credential_id": vnc}).want(t, 204)
		return fmt.Sprintf("/devices/%v/kvm", id)
	}
	behind := add("behind", map[string]any{"bmc_access_path_id": path})
	straight := add("straight", nil)

	s := a.do("POST", behind, map[string]any{"way": "vnc"}).want(t, 201).body
	c, code := a.screen(t, s["id"].(string))
	if code != 0 {
		t.Fatalf("the stream: %d", code)
	}
	if got := look(t, c); got != (color.NRGBA{0x2f, 0x6f, 0x9f, 0xff}) {
		t.Errorf("the screen is %v", got)
	}
	c.Close()

	// A password of one's own that x11vnc refuses; and kvm1 is on the inner network only, which
	// nothing reaches but through the jump host.
	r := a.do("POST", behind, map[string]any{"way": "vnc", "password": "Not-The-Pass"}).want(t, 502, "console_failed")
	if r.body["class"] != "auth" {
		t.Errorf("a wrong password: %v", r.body)
	}
	r = a.do("POST", straight, map[string]any{"way": "vnc"}).want(t, 502, "console_failed")
	if r.body["class"] != "unreachable" && r.body["class"] != "timeout" {
		t.Errorf("straight to the inner network: %v", r.body)
	}
	// A port where nothing listens on kvm1, through the jump host.
	r = a.do("POST", behind, map[string]any{"way": "vnc", "port": 5999}).want(t, 502, "console_failed")
	t.Logf("a port where nothing listens: %v %v", r.body["class"], r.body["detail"])
}
