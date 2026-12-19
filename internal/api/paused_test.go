package api

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
)

// A paused credential is listed with its device, an operator releases it, and a new secret
// releases it everywhere by itself while a changed description does not.
func TestPausedAndReleased(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	a := e.setup()
	cred := a.do("POST", "/credentials", map[string]any{"name": "ops", "kind": "ssh_password", "username": "ops", "secret": "pw one is long"}).want(t, 201).body
	id := int64(cred["id"].(float64))
	var devices []int64
	for _, name := range []string{"n1", "n2"} {
		devices = append(devices, int64(a.do("POST", "/devices", map[string]any{"name": name, "kind": "server"}).want(t, 201).body["id"].(float64)))
	}
	refuse := func() {
		t.Helper()
		if err := e.st.Write(ctx, func(tx *sql.Tx) error {
			for _, d := range devices {
				for range 3 {
					if _, err := e.st.AddAuthStrike(ctx, tx, d, id); err != nil {
						return err
					}
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	op, viewer := e.user(a, "op", "operator"), e.user(a, "vera", "viewer")
	count := func() int {
		t.Helper()
		return len(op.do("GET", "/credentials/paused", nil).want(t, 200).body["items"].([]any))
	}
	refuse()
	if n := count(); n != 2 {
		t.Fatalf("%d paused", n)
	}
	path := fmt.Sprintf("/credentials/%d/release", id)
	viewer.do("GET", "/credentials/paused", nil).want(t, 403)
	viewer.do("POST", path, map[string]any{}).want(t, 403)
	if r := op.do("POST", path, map[string]any{"device_ids": devices[:1]}).want(t, 200); r.body["released"] != 1.0 || count() != 1 {
		t.Errorf("one device: %v, %d left", r.body, count())
	}
	if r := op.do("POST", path, map[string]any{}).want(t, 200); r.body["released"] != 1.0 || count() != 0 {
		t.Errorf("the rest: %v, %d left", r.body, count())
	}
	op.do("POST", "/credentials/999/release", map[string]any{}).want(t, 404)
	if x := a.do("GET", "/audit?entity=credential", nil).want(t, 200).body["items"].([]any)[0].(map[string]any); x["action"] != "credential.release" {
		t.Errorf("audit: %v", x)
	}

	refuse()
	change := func(version int, body map[string]any) {
		t.Helper()
		body["name"], body["kind"], body["username"] = "ops", "ssh_password", "ops"
		a.do("PUT", fmt.Sprintf("/credentials/%d", id), body, "If-Match", etag(int64(version))).want(t, 200)
	}
	change(1, map[string]any{"description": "said more"})
	if n := count(); n != 2 {
		t.Errorf("a new description left %d paused", n)
	}
	change(2, map[string]any{"secret": "pw two is long"})
	if n := count(); n != 0 {
		t.Errorf("a new secret left %d paused", n)
	}
}

// A preview stores nothing and is refused for a value that means nothing.
func TestPreviewRule(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	a.do("POST", "/devices", map[string]any{"name": "gpu1", "kind": "server"}).want(t, 201)
	r := a.do("POST", "/credential-rules/preview", map[string]any{"purpose": "ssh", "match": "name_glob", "value": "gpu*"}).want(t, 200).body
	if r["matched"] != 1.0 || r["used"] != 1.0 || r["no_address"] != 1.0 {
		t.Errorf("preview: %v", r)
	}
	a.do("POST", "/credential-rules/preview", map[string]any{"purpose": "ssh", "match": "cidr", "value": "10.0.0"}).want(t, 422)
	if n := len(a.do("GET", "/credential-rules", nil).want(t, 200).body["items"].([]any)); n != 0 {
		t.Errorf("%d rules stored", n)
	}
	e.user(a, "vera", "viewer").do("POST", "/credential-rules/preview", map[string]any{"purpose": "ssh", "match": "all"}).want(t, 403)
}
