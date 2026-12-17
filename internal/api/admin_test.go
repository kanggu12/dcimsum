package api

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"
)

// TestAuditFilters: the audit log narrows by time and by person, and names the people in it to
// operators, who cannot list users.
func TestAuditFilters(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	op := e.user(a, "olga", "operator")
	op.do("POST", "/sites", map[string]any{"name": "North"}).want(t, 201)
	a.do("POST", "/sites", map[string]any{"name": "South"}).want(t, 201)

	// Everyone with entries is named, the newest first; the operator may ask.
	r := op.do("GET", "/audit/actors", nil).want(t, 200)
	items := r.body["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("actors: %s", r.raw)
	}
	first := items[0].(map[string]any)
	if first["name"] != "admin" || first["entries"].(float64) < 2 {
		t.Fatalf("newest actor: %s", r.raw)
	}
	// Operators still cannot list users.
	op.do("GET", "/users", nil).want(t, 403)

	// A window that ends before anything happened is empty; one that starts before has it all.
	past := url.QueryEscape(time.Now().Add(-time.Hour).UTC().Format(time.RFC3339))
	future := url.QueryEscape(time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	if r := op.do("GET", "/audit?until="+past, nil).want(t, 200); len(r.body["items"].([]any)) != 0 {
		t.Fatalf("until an hour ago: %s", r.raw)
	}
	all := op.do("GET", "/audit?since="+past+"&until="+future, nil).want(t, 200)
	if n := len(all.body["items"].([]any)); n < 3 {
		t.Fatalf("since an hour ago: %d entries: %s", n, all.raw)
	}
	if r := op.do("GET", "/audit?since="+future, nil).want(t, 200); len(r.body["items"].([]any)) != 0 {
		t.Fatalf("since an hour ahead: %s", r.raw)
	}
	// A time that is not a time is a field problem, not a 500.
	op.do("GET", "/audit?since=yesterday", nil).want(t, 422)
}

// TestCableKindFilter: the cable list narrows by kind, and the total counts only that kind.
func TestCableKindFilter(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	for _, name := range []string{"node1", "sw1"} {
		a.do("POST", "/devices", map[string]any{"name": name, "kind": "server"}).want(t, 201)
	}
	a.do("POST", "/cables", map[string]any{"kind": "fiber", "a": map[string]any{"device_id": 1, "port": "eno1"}, "b": map[string]any{"device_id": 2, "port": "Ethernet1"}}).want(t, 201)
	a.do("POST", "/cables", map[string]any{"kind": "copper", "a": map[string]any{"device_id": 1, "port": "eno2"}, "b": map[string]any{"device_id": 2, "port": "Ethernet2"}}).want(t, 201)
	r := a.do("GET", "/cables?kind=fiber", nil).want(t, 200)
	if r.body["total"].(float64) != 1 || r.body["items"].([]any)[0].(map[string]any)["kind"] != "fiber" {
		t.Fatalf("fiber only: %s", r.raw)
	}
	if r := a.do("GET", "/cables", nil).want(t, 200); r.body["total"].(float64) != 2 {
		t.Fatalf("all cables: %s", r.raw)
	}
	a.do("GET", "/cables?kind=string", nil).want(t, 422)
}

// TestCredentialBlockersNameRules: a credential that rules still use names them by what they
// do, with a role by its name, so the refusal can be read.
func TestCredentialBlockersNameRules(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	role := a.do("POST", "/roles", map[string]any{"name": "GPU"}).want(t, 201)
	cred := a.do("POST", "/credentials", map[string]any{"name": "root", "kind": "ssh_password", "username": "root", "secret": "pw"}).want(t, 201)
	id := cred.body["id"].(float64)
	a.do("POST", "/credential-rules", map[string]any{"purpose": "ssh", "match": "all", "credential_id": id}).want(t, 201)
	a.do("POST", "/credential-rules", map[string]any{"purpose": "ssh", "match": "role", "value": fmt.Sprint(role.body["id"]), "credential_id": id, "priority": 5}).want(t, 201)
	r := a.do("DELETE", fmt.Sprintf("/credentials/%v", id), nil, "If-Match", `"1"`).want(t, 409, "in_use")
	var names []string
	for _, b := range r.body["blockers"].([]any) {
		names = append(names, b.(map[string]any)["name"].(string))
	}
	if strings.Join(names, "|") != "ssh role GPU|ssh all" {
		t.Fatalf("blockers: %s", r.raw)
	}
}
