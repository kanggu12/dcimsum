package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/alerts"
	"github.com/kanggu12/dcimsum/internal/clusters"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/secretstore"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// madeStore answers as a Vault does for the few things that are asked of it here (what a real one says is
// in secretstore/real_test.go). good is the token it takes, and password what it has at secret/dc/bmc.
type madeStore struct {
	*httptest.Server
	good, password string
	version        int
	asked          []string
}

func newMadeStore(t *testing.T) *madeStore {
	m := &madeStore{good: "s.good", password: "from the store", version: 1}
	m.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.asked = append(m.asked, r.Method+" "+r.URL.Path)
		if r.Header.Get("X-Vault-Token") != m.good {
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"errors":["2 errors occurred:\n\t* permission denied\n\t* invalid token\n\n"]}`))
			return
		}
		switch r.URL.Path {
		case "/v1/auth/token/lookup-self":
			w.Write([]byte(`{"data":{"ttl":0,"renewable":false}}`))
		case "/v1/sys/internal/ui/mounts/secret/dc/bmc":
			w.Write([]byte(`{"data":{"path":"secret/","type":"kv","options":{"version":"2"}}}`))
		case "/v1/secret/data/dc/bmc":
			json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"data": map[string]any{"password": m.password},
				"metadata": map[string]any{"version": m.version, "created_time": fmt.Sprintf("2026-01-0%dT00:00:00Z", m.version)}}})
		default:
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"errors":[]}`))
		}
	}))
	t.Cleanup(m.Close)
	return m
}

func TestSecretStores(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.AllowThisHost = true
	log := storetest.Log(t)
	keeper := secretstore.New(secretstore.Options{Store: e.st, Vault: e.srv.vault, Events: events.New(), Log: log, ThisHost: true})
	e.srv.stores = keeper
	a := e.setup()
	m := newMadeStore(t)

	// Only an admin makes one, and the token never comes back.
	o := e.user(a, "otto", "operator")
	in := map[string]any{"name": "Vault", "url": m.URL + "/ui/vault/secrets", "auth": "token", "secret": "s.good"}
	o.do("POST", "/secret-stores", in).want(t, 403)
	a.do("POST", "/secret-stores", map[string]any{"name": "Vault", "url": m.URL, "auth": "token"}).want(t, 422, "required")
	st := a.do("POST", "/secret-stores", in).want(t, 201)
	if st.body["url"] != m.URL || st.body["has_secret"] != true || strings.Contains(string(st.raw), "s.good") {
		t.Fatalf("%s", st.raw)
	}

	// A try says whether it works and what is wrong, and never what it read.
	try := func(more map[string]any) reply {
		body := map[string]any{"name": "Vault", "url": m.URL, "auth": "token", "id": st.body["id"]}
		for k, v := range more {
			body[k] = v
		}
		return a.do("POST", "/secret-stores/test", body)
	}
	good := try(map[string]any{"path": "secret/dc/bmc", "field": "password"}).want(t, 200)
	if good.body["ok"] != true || good.body["version"] != 1.0 || strings.Contains(string(good.raw), m.password) {
		t.Errorf("%s", good.raw)
	}
	if r := try(map[string]any{"path": "secret/dc/bmc", "field": "pass"}).want(t, 200); r.body["ok"] != false || !strings.Contains(r.body["detail"].(string), "it has password") {
		t.Errorf("%s", r.raw)
	}
	// The stored token goes to no other address.
	try(map[string]any{"url": "http://127.0.0.1:1"}).want(t, 422, "required")
	put := map[string]any{"name": "Vault", "url": "http://127.0.0.1:1", "auth": "token"}
	a.do("PUT", fmt.Sprintf("/secret-stores/%v", st.body["id"]), put, "If-Match", `"1"`).want(t, 422, "required")

	// A credential in it has no secret of its own.
	cred := map[string]any{"name": "bmc", "kind": "bmc", "username": "admin", "store_id": st.body["id"], "store_path": "secret/dc/bmc", "store_field": "password"}
	bad := map[string]any{"name": "bmc", "kind": "bmc", "username": "admin", "store_id": st.body["id"], "store_path": "secret/dc/bmc", "store_field": "password", "secret": "here too"}
	a.do("POST", "/credentials", bad).want(t, 422, "invalid")
	c := a.do("POST", "/credentials", cred).want(t, 201)
	if c.body["has_secret"] != true || c.body["store_name"] != "Vault" || c.body["secret_at"] != nil {
		t.Errorf("%s", c.raw)
	}
	read := func() vault.Secret {
		t.Helper()
		v, err := e.st.GetCredential(t.Context(), e.st.Read(), int64(c.body["id"].(float64)))
		if err != nil {
			t.Fatal(err)
		}
		keeper.Fetch(t.Context(), v)
		s, known, err := keeper.Secret(t.Context(), e.st.Read(), v)
		if err != nil || !known {
			t.Fatal(known, err)
		}
		return s
	}
	if got := read(); got.Secret != "from the store" {
		t.Errorf("it is %q", got.Secret)
	}
	// Changed there, it is the new one after the next reading, with the day it was changed.
	m.password, m.version = "changed there", 2
	r := a.do("POST", fmt.Sprintf("/secret-stores/%v/read", st.body["id"]), nil).want(t, 200)
	if r.body["error"] != "" || r.body["used_by"] != 1.0 || r.body["answered_at"] == nil {
		t.Errorf("%s", r.raw)
	}
	if got := read(); got.Secret != "changed there" {
		t.Errorf("after the change it is %q", got.Secret)
	}
	if now := a.do("GET", fmt.Sprintf("/credentials/%v", c.body["id"]), nil).want(t, 200); !strings.HasPrefix(fmt.Sprint(now.body["secret_at"]), "2026-01-02") {
		t.Errorf("%s", now.raw)
	}
	// Refused, the store says so, and the one read before is not used on.
	m.good = "s.another"
	if r := a.do("POST", fmt.Sprintf("/secret-stores/%v/read", st.body["id"]), nil).want(t, 200); r.body["error"] != "auth" {
		t.Errorf("%s", r.raw)
	}
	m.good = "s.good"

	// It stays while a credential is in it.
	a.do("DELETE", fmt.Sprintf("/secret-stores/%v", st.body["id"]), nil, "If-Match", `"1"`).want(t, 409, "in_use")
	// Back to one that is kept here, which has to be given.
	here := map[string]any{"name": "bmc", "kind": "bmc", "username": "admin"}
	at := func() string {
		return fmt.Sprintf(`"%v"`, a.do("GET", fmt.Sprintf("/credentials/%v", c.body["id"]), nil).body["version"])
	}
	a.do("PUT", fmt.Sprintf("/credentials/%v", c.body["id"]), here, "If-Match", at()).want(t, 422, "required")
	here["secret"] = "kept here"
	if now := a.do("PUT", fmt.Sprintf("/credentials/%v", c.body["id"]), here, "If-Match", at()).want(t, 200); now.body["store_id"] != nil || now.body["secret_at"] == nil {
		t.Errorf("%s", now.raw)
	}
	a.do("DELETE", fmt.Sprintf("/secret-stores/%v", st.body["id"]), nil, "If-Match", `"1"`).want(t, 204)
}

// What a credential is used for has the devices that a rule gives it to, and not those with one of their
// own or without an address to use it at.
func TestCredentialUses(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	cred := func(name string) any {
		return a.do("POST", "/credentials", map[string]any{"name": name, "kind": "ssh_password", "username": "root", "secret": "x"}).want(t, 201).body["id"]
	}
	all, own := cred("all"), cred("own")
	a.do("POST", "/credential-rules", map[string]any{"credential_id": all, "purpose": "ssh", "match": "all"}).want(t, 201)
	device := func(name, ip string) any {
		d := map[string]any{"name": name, "kind": "server"}
		if ip != "" {
			d["host_ip"] = ip
		}
		return a.do("POST", "/devices", d).want(t, 201).body["id"]
	}
	device("n10", "192.0.2.10")
	device("n2", "192.0.2.2")
	device("no address", "")
	special := device("special", "192.0.2.3")
	a.do("PUT", fmt.Sprintf("/devices/%v/credentials/ssh", special), map[string]any{"credential_id": own}).want(t, 204)
	got := a.do("GET", fmt.Sprintf("/credentials/%v/uses", all), nil).want(t, 200)
	names := []string{}
	for _, d := range got.body["devices"].([]any) {
		names = append(names, fmt.Sprint(d.(map[string]any)["name"], " ", d.(map[string]any)["via"]))
	}
	if fmt.Sprint(names) != "[n2 rule n10 rule]" || got.body["total"] != 2.0 || len(got.body["rules"].([]any)) != 1 {
		t.Errorf("%s", got.raw)
	}
	got = a.do("GET", fmt.Sprintf("/credentials/%v/uses", own), nil).want(t, 200)
	if got.body["total"] != 1.0 || got.body["devices"].([]any)[0].(map[string]any)["via"] != "device" {
		t.Errorf("%s", got.raw)
	}
}

// Before it is saved, a new password is tried on one device: with what was typed, or else with what is stored.
func TestCredentialTest(t *testing.T) {
	e := newEnv(t)
	e.srv.collect = noBMCs{e}
	a := e.setup()
	dev := a.do("POST", "/devices", map[string]any{"name": "n1", "kind": "server", "host_ip": "192.0.2.10"}).want(t, 201).body["id"]
	id := a.do("POST", "/credentials", map[string]any{"name": "root", "kind": "ssh_password", "username": "root", "secret": "right"}).want(t, 201).body["id"]
	try := func(c *client, body map[string]any) reply {
		body["name"], body["kind"], body["username"], body["device_id"] = "root", "ssh_password", "root", dev
		return c.do("POST", "/credentials/test", body)
	}
	try(e.user(a, "otto", "operator"), map[string]any{"secret": "right"}).want(t, 403)
	if r := try(a, map[string]any{"secret": "wrong"}).want(t, 200); r.body["ok"] != false || r.body["error"] != "auth" {
		t.Errorf("%s", r.raw)
	}
	if r := try(a, map[string]any{"id": id}).want(t, 200); r.body["ok"] != true {
		t.Errorf("the stored one: %s", r.raw)
	}
	if r := try(a, map[string]any{"id": id, "secret": "wrong"}).want(t, 200); r.body["ok"] != false {
		t.Errorf("a new one was not used: %s", r.raw)
	}
	try(a, map[string]any{}).want(t, 422, "required")
}

// What signs in to a cluster can be in a store too: sent as the place that it is at, read from there each
// time, and found among what the store has.
func TestSecretOfAClusterInAStore(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.AllowThisHost = true
	log := storetest.Log(t)
	keeper := secretstore.New(secretstore.Options{Store: e.st, Vault: e.srv.vault, Events: events.New(), Log: log, ThisHost: true})
	e.srv.stores = keeper
	e.srv.clusters = clusters.New(clusters.Options{Store: e.st, Vault: e.srv.vault, Log: log, ThisHost: true, Real: keeper.Real})
	a := e.setup()
	m := newMadeStore(t)
	var got string
	prom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got = r.Header.Get("Authorization"); got != "Bearer "+m.password {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"success","data":{"alerts":[]}}`))
	}))
	t.Cleanup(prom.Close)
	st := a.do("POST", "/secret-stores", map[string]any{"name": "Vault", "url": m.URL, "auth": "token", "secret": "s.good"}).want(t, 201)
	in := func(secret string) map[string]any {
		return map[string]any{"name": "alerts", "kind": "prometheus", "enabled": true, "issues": true, "url": prom.URL, "secret": secret}
	}
	a.do("POST", "/clusters", in("store://Nowhere/secret/dc/bmc#password")).want(t, 422, "invalid")
	if r := a.do("POST", "/clusters/test", in("store://Vault/secret/dc/bmc#password")).want(t, 200); r.body["ok"] != true {
		t.Errorf("%s, it was sent %q", r.raw, got)
	}
	if r := a.do("POST", "/clusters/test", in("store://Vault/secret/dc/bmc#nothing")).want(t, 200); r.body["ok"] != false || r.body["error"] != "secret_store" {
		t.Errorf("%s", r.raw)
	}
	c := a.do("POST", "/clusters", in("store://Vault/secret/dc/bmc#password")).want(t, 201)
	// Another name for the store changes nothing.
	path := fmt.Sprintf("/secret-stores/%v", st.body["id"])
	a.do("PUT", path, map[string]any{"name": "Main", "url": m.URL, "auth": "token"}, "If-Match", fmt.Sprintf(`"%v"`, a.do("GET", path, nil).body["version"])).want(t, 200)
	if r := a.do("POST", fmt.Sprintf("/clusters/%v/read", c.body["id"]), nil).want(t, 200); r.body["error"] != "" || got != "Bearer from the store" {
		t.Errorf("%s, it was sent %q", r.raw, got)
	}
	v := a.do("GET", path, nil).want(t, 200)
	refs := v.body["refs"].([]any)
	if v.body["used_by"] != 1.0 || len(refs) != 1 || refs[0].(map[string]any)["entity"] != "cluster" || refs[0].(map[string]any)["path"] != "secret/dc/bmc" || refs[0].(map[string]any)["field"] != "password" {
		t.Errorf("%s", v.raw)
	}
	a.do("DELETE", path, nil, "If-Match", fmt.Sprintf(`"%v"`, v.body["version"])).want(t, 409, "in_use")
}

// A file's secret stores are held to what the form is, and an address that is only written another way is
// the same one: its token stays.
func TestImportOfSecretStores(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	st := a.do("POST", "/secret-stores", map[string]any{"name": "Vault", "url": "https://vault.example.com:8200", "auth": "token", "secret": "s.x"}).want(t, 201)
	file := func(url string, more map[string]any) map[string]any {
		v := map[string]any{"name": "Vault", "url": url, "auth": "token"}
		for k, x := range more {
			v[k] = x
		}
		return map[string]any{"format": "dcimsum", "version": 1, "secret_stores": []any{v}}
	}
	r := a.do("POST", "/import?mode=update", file("https://vault.example.com:8200/ui/", nil)).want(t, 200)
	if now := a.do("GET", fmt.Sprintf("/secret-stores/%v", st.body["id"]), nil); now.body["has_secret"] != true || r.body["no_token"] != nil {
		t.Errorf("%s, %s", r.raw, now.raw)
	}
	for _, f := range []map[string]any{file("http://169.254.169.254", nil), file("not an address", nil), file("https://vault.example.com", map[string]any{"ca": "x"}), file("https://vault.example.com", map[string]any{"auth": "approle"})} {
		if r := a.do("POST", "/import?mode=update", f); r.body["applied"] == true || r.body["problems"] == nil || len(r.body["problems"].([]any)) != 1 {
			t.Errorf("%v: %s", f, r.raw)
		}
	}
	if r := a.do("POST", "/import?mode=update", file("https://another.example.com", nil)).want(t, 200); fmt.Sprint(r.body["no_token"]) != "[Vault]" {
		t.Errorf("%s", r.raw)
	}
}

// The address of a webhook, which is a password in itself, and the secret that signs its messages can both
// be in a store.
func TestChannelInAStore(t *testing.T) {
	e := newEnv(t)
	e.srv.cfg.AllowThisHost = true
	log := storetest.Log(t)
	keeper := secretstore.New(secretstore.Options{Store: e.st, Vault: e.srv.vault, Events: events.New(), Log: log, ThisHost: true})
	e.srv.stores = keeper
	e.srv.alerts = alerts.New(alerts.Options{Store: e.st, Vault: e.srv.vault, Settings: e.srv.settings, Log: log, Sender: &alerts.Sender{ThisHost: true}, Real: keeper.Real})
	a := e.setup()
	m := newMadeStore(t)
	var got, signed string
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, signed = r.URL.Path, r.Header.Get("X-Dcimsum-Signature")
	}))
	t.Cleanup(hook.Close)
	m.password = hook.URL + "/hooks/its-own-key"
	st := a.do("POST", "/secret-stores", map[string]any{"name": "Vault", "url": m.URL, "auth": "token", "secret": "s.good"}).want(t, 201)
	in := map[string]any{"name": "ops", "kind": "webhook", "enabled": true, "tell_ended": true, "address": "store://Vault/secret/dc/bmc#password", "secret": "store://Vault/secret/dc/bmc#password"}
	a.do("POST", "/alert-channels", map[string]any{"name": "ops", "kind": "webhook", "enabled": true, "tell_ended": true, "address": "store://Vault/bmc#password"}).want(t, 422, "invalid")
	if r := a.do("POST", "/alert-channels/test", in).want(t, 200); r.body["state"] != "sent" || got != "/hooks/its-own-key" || signed == "" {
		t.Errorf("%s, it went to %q", r.raw, got)
	}
	c := a.do("POST", "/alert-channels", in).want(t, 201)
	if c.body["address_hint"] != "secret/dc/bmc" || strings.Contains(string(c.raw), "its-own-key") {
		t.Errorf("%s", c.raw)
	}
	refs := a.do("GET", fmt.Sprintf("/secret-stores/%v", st.body["id"]), nil).want(t, 200).body["refs"].([]any)
	if len(refs) != 2 || refs[0].(map[string]any)["part"] != "address" || refs[1].(map[string]any)["part"] != "secret" || refs[1].(map[string]any)["entity"] != "alert_channel" {
		t.Errorf("%v", refs)
	}
}
