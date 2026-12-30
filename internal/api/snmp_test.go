package api

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// TestSNMPCredentials is what a community and a version 3 user need, that their secrets are never
// given back, and that a change of one of the user's two passwords keeps the other.
func TestSNMPCredentials(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	for name, body := range map[string]map[string]any{
		"v3 without a user":                     {"kind": "snmp_v3"},
		"signed without a password":             {"kind": "snmp_v3", "username": "reader", "auth_protocol": "sha256"},
		"encrypted without a password for it":   {"kind": "snmp_v3", "username": "reader", "auth_protocol": "sha256", "secret": "auth one", "priv_protocol": "aes"},
		"encrypted and not signed":              {"kind": "snmp_v3", "username": "reader", "priv_protocol": "aes", "passphrase": "priv one"},
		"a protocol nobody has":                 {"kind": "snmp_v3", "username": "reader", "auth_protocol": "rot13", "secret": "auth one"},
		"SNMP's protocols on an SSH credential": {"kind": "ssh_password", "username": "ops", "secret": "pw", "auth_protocol": "sha256"},
	} {
		body["name"] = name
		a.do("POST", "/credentials", body).want(t, 422)
	}
	var raw []string
	keep := func(r reply) reply { raw = append(raw, string(r.raw)); return r }
	keep(a.do("POST", "/credentials", map[string]any{"name": "switches", "kind": "snmp_v2c", "secret": "the-community"}).want(t, 201))
	made := keep(a.do("POST", "/credentials", map[string]any{"name": "reader", "kind": "snmp_v3", "username": "reader", "auth_protocol": "sha256", "secret": "auth one", "priv_protocol": "aes", "passphrase": "priv one"}).want(t, 201)).body
	id, version := int64(made["id"].(float64)), int64(1)
	if made["auth_protocol"] != "sha256" || made["priv_protocol"] != "aes" || made["has_secret"] != true {
		t.Errorf("made: %v", made)
	}
	stored := func() vault.Secret {
		t.Helper()
		sealed, err := e.st.CredentialSecret(context.Background(), e.st.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		v, err := e.srv.vault.OpenSecret(id, sealed)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	change := func(body map[string]any, status int) {
		t.Helper()
		body["name"], body["kind"], body["username"] = "reader", "snmp_v3", "reader"
		keep(a.do("PUT", fmt.Sprintf("/credentials/%d", id), body, "If-Match", etag(version)).want(t, status))
		if status == 200 {
			version++
		}
	}
	change(map[string]any{"auth_protocol": "sha256", "priv_protocol": "aes", "passphrase": "priv two"}, 200)
	if v := stored(); v != (vault.Secret{Secret: "auth one", Passphrase: "priv two"}) {
		t.Errorf("a new privacy password: %+v", v)
	}
	change(map[string]any{"auth_protocol": "sha512", "priv_protocol": "aes", "secret": "auth two"}, 200)
	if v := stored(); v != (vault.Secret{Secret: "auth two", Passphrase: "priv two"}) {
		t.Errorf("a new authentication password: %+v", v)
	}
	// Signed only from here on: the privacy password is gone, and turning encryption on again
	// asks for one.
	change(map[string]any{"auth_protocol": "sha512"}, 200)
	if v := stored(); v != (vault.Secret{Secret: "auth two"}) {
		t.Errorf("no encryption: %+v", v)
	}
	change(map[string]any{"auth_protocol": "sha512", "priv_protocol": "aes"}, 422)
	// A password does not become a community, which is sent as it is written.
	ssh := a.do("POST", "/credentials", map[string]any{"name": "root", "kind": "ssh_password", "username": "root", "secret": "root-password"}).want(t, 201).body
	put := func(body map[string]any, status int) {
		t.Helper()
		body["name"] = "root"
		a.do("PUT", fmt.Sprintf("/credentials/%v", ssh["id"]), body, "If-Match", `"1"`).want(t, status)
	}
	put(map[string]any{"kind": "snmp_v2c"}, 422)
	put(map[string]any{"kind": "ssh_password", "username": "root", "priv_protocol": "aes"}, 422)
	put(map[string]any{"kind": "snmp_v2c", "secret": "another-community"}, 200)

	raw = append(raw, string(a.do("GET", "/credentials", nil).want(t, 200).raw), string(a.do("GET", "/audit?entity=credential", nil).want(t, 200).raw))
	for _, secret := range []string{"the-community", "auth one", "auth two", "priv one", "priv two"} {
		if strings.Contains(strings.Join(raw, "\n"), secret) {
			t.Errorf("an answer holds the secret %q", secret)
		}
	}
}

// TestSNMPOfDevice is turning SNMP on for a device, whom its credential may go to, and the
// addresses learned at its ports.
func TestSNMPOfDevice(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	op := e.user(a, "op", "operator")
	viewer := e.user(a, "vera", "viewer")
	body := map[string]any{"name": "leaf", "kind": "switch", "host_ip": "192.0.2.4", "snmp_enabled": true, "snmp_address": "198.51.100.4:1161"}
	d := a.do("POST", "/devices", body).want(t, 201).body
	id := int64(d["id"].(float64))
	if d["snmp_enabled"] != true || d["snmp_address"] != "198.51.100.4:1161" || d["reach_unconfirmed"] == true {
		t.Errorf("made by an admin: %v", d)
	}
	// An operator who points it elsewhere does not send the community there.
	body["snmp_address"] = "203.0.113.66"
	if d = op.do("PUT", fmt.Sprintf("/devices/%d", id), body, "If-Match", `"1"`).want(t, 200).body; d["reach_unconfirmed"] != true {
		t.Errorf("moved by an operator: %v", d)
	}

	ctx := context.Background()
	if err := e.st.Write(ctx, func(tx *sql.Tx) error {
		run, err := e.st.StartRun(ctx, tx, id, "snmp", "full", nil)
		if err != nil {
			return err
		}
		macs := []model.ObservedMAC{{Port: "Eth1", MAC: "02:00:00:00:00:01"}, {Port: "Eth2", MAC: "02:00:00:00:00:02", VLAN: 20}}
		return e.st.FinishRun(ctx, tx, run, id, "snmp", &store.Observation{Facts: map[string]any{"os.hostname": "leaf"}, Missing: map[string]string{}, MACs: macs}, "ok", "", "", 10)
	}); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/devices/%d/macs", id)
	if r := viewer.do("GET", path, nil).want(t, 200); r.body["total"] != 2.0 || len(r.body["items"].([]any)) != 2 {
		t.Errorf("addresses: %s", r.raw)
	}
	if r := viewer.do("GET", path+"?q=eth2&limit=1", nil).want(t, 200); r.body["total"] != 1.0 || !strings.Contains(string(r.raw), `"vlan":20`) {
		t.Errorf("addresses of a port: %s", r.raw)
	}
	viewer.do("GET", "/devices/999/macs", nil).want(t, 404)
	viewer.do("POST", "/collect", map[string]any{"device_ids": []int64{id}, "sources": []string{"snmp"}}).want(t, 403)
	if r := viewer.do("GET", fmt.Sprintf("/devices/%d/runs?source=snmp", id), nil).want(t, 200); r.body["total"] != 1.0 {
		t.Errorf("runs: %s", r.raw)
	}
}

// asked is a Collector that answers what a person asks a device over SNMP.
type asked struct {
	Collector
	err   error
	walks []string
	tried []model.SNMPEntry
}

func (a *asked) TryDefinition(_ context.Context, _ int64, entries []model.SNMPEntry) (*model.SNMPTryResult, error) {
	a.tried = entries
	return &model.SNMPTryResult{Entries: []model.SNMPTried{{Rows: 1, Answers: []model.SNMPValue{{OID: entries[0].OID, Type: "Integer", Value: "5200"}}, Read: []string{"520 W"}}}, Short: 1, Questions: 1}, a.err
}

func (a *asked) WalkSNMP(_ context.Context, _ int64, below, after string) (*model.SNMPWalk, error) {
	a.walks = append(a.walks, below+" after "+after)
	return &model.SNMPWalk{Values: []model.SNMPValue{{OID: below + ".1.0", Type: "Integer", Value: "7"}}, Next: below + ".1.0"}, a.err
}

// A definition is made, changed and deleted by an admin, read by an operator, and refused with the row that is
// wrong.
func TestSNMPDefinitionsOverTheAPI(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	facts := a.do("GET", "/snmp/facts", nil).want(t, 200).body["items"].([]any)
	if len(facts) < 20 {
		t.Fatalf("%d facts", len(facts))
	}
	entry := func(change map[string]any) map[string]any {
		m := map[string]any{"fact": "outlet.state", "oid": "1.3.6.1.4.1.32473.9.2.4.1.3", "states": map[string]string{"1": "on", "2": "off"}}
		for k, v := range change {
			m[k] = v
		}
		return m
	}
	body := func(entries ...map[string]any) map[string]any {
		return map[string]any{"name": "Example PDU", "object_id": "1.3.6.1.4.1.32473.9", "entries": entries}
	}
	for name, c := range map[string]struct {
		body  map[string]any
		field string
	}{
		"nothing in it":            {body(), "entries"},
		"a fact there is not":      {body(entry(nil), entry(map[string]any{"fact": "pdu.colour"})), "entries[1].fact"},
		"an object that is none":   {body(entry(map[string]any{"oid": "sysDescr"})), "entries[0].oid"},
		"a state without words":    {body(entry(map[string]any{"states": map[string]string{}})), "entries[0].states"},
		"a word there is not":      {body(entry(map[string]any{"states": map[string]string{"1": "lit"}})), "entries[0].states"},
		"a unit of something else": {body(entry(map[string]any{"fact": "pdu.power_watts", "states": map[string]string{}, "unit": "celsius"})), "entries[0].unit"},
	} {
		r := a.do("POST", "/snmp/definitions", c.body).want(t, 422)
		if !strings.Contains(string(r.raw), `"field":"`+c.field+`"`) {
			t.Errorf("%s: %s", name, r.raw)
		}
	}
	made := a.do("POST", "/snmp/definitions", body(entry(nil))).want(t, 201).body
	id := int64(made["id"].(float64))
	path := fmt.Sprintf("/snmp/definitions/%d", id)
	in := body(entry(nil), entry(map[string]any{"fact": "pdu.power_watts", "states": map[string]string{}, "scale": 0.1}))
	a.do("PUT", path, in).want(t, 428)
	a.do("PUT", path, in, "If-Match", etag(1)).want(t, 200)
	a.do("PUT", path, in, "If-Match", etag(1)).want(t, 409)
	if got := a.do("GET", path, nil).want(t, 200).body["entries"].([]any); len(got) != 2 {
		t.Errorf("%v", got)
	}
	a.do("DELETE", path, nil, "If-Match", etag(2)).want(t, 204)
	if n := len(a.do("GET", "/snmp/definitions", nil).want(t, 200).body["items"].([]any)); n != 0 {
		t.Errorf("%d left", n)
	}
}

// What a person asks a device is given back and kept nowhere, but that someone looked, and where, is in the audit
// log; a look that goes on is the same one.
func TestAskingADeviceOverTheAPI(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	id := int64(a.do("POST", "/devices", map[string]any{"name": "pdu-a", "kind": "pdu"}).want(t, 201).body["id"].(float64))
	try := map[string]any{"device_id": id, "entries": []any{map[string]any{"fact": "pdu.power_watts", "oid": "1.3.6.1.4.1.32473.1.0", "scale": 0.1}}}
	walk := func(after string) map[string]any {
		return map[string]any{"device_id": id, "oid": "1.3.6.1.4.1", "after": after}
	}
	a.do("POST", "/snmp/walk", walk("")).want(t, 503)
	c := &asked{}
	e.srv.collect = c
	r := a.do("POST", "/snmp/try", try).want(t, 200)
	if r.header.Get("Cache-Control") != "no-store" || !strings.Contains(string(r.raw), `"520 W"`) || c.tried[0].Scale != 0.1 {
		t.Errorf("%s %v", r.raw, c.tried)
	}
	r = a.do("POST", "/snmp/walk", walk("")).want(t, 200)
	next := r.body["next"].(string)
	a.do("POST", "/snmp/walk", walk(next)).want(t, 200)
	if len(c.walks) != 2 || c.walks[1] != "1.3.6.1.4.1 after "+next {
		t.Errorf("%v", c.walks)
	}
	a.do("POST", "/snmp/walk", map[string]any{"device_id": id, "oid": "enterprises"}).want(t, 422)
	// From a place where none ended, it is another look.
	a.do("POST", "/snmp/walk", walk("1.3.6.1.4.1.5")).want(t, 200)
	// Without the numbers of the requests, which are any: one of them had the value in it that is not to be there.
	log := regexp.MustCompile(`"request_id":"[0-9a-f]*"`).ReplaceAllString(string(a.do("GET", "/audit?entity=device", nil).want(t, 200).raw), "")
	if n := strings.Count(log, `"device.snmp_walk"`); n != 2 || strings.Count(log, `"device.snmp_try"`) != 1 || strings.Contains(log, "5200") {
		t.Errorf("%d looks in the audit log: %s", n, log)
	}
	for class, want := range map[string]string{collect.Busy: "409 snmp_busy", collect.ReachUnconfirmed: "409 reach_unconfirmed", collect.NotConfigured: "409 no_address", collect.Unreachable: "502 snmp_failed"} {
		c.err = collect.Errorf(class, "pdu-a says so")
		for path, body := range map[string]any{"/snmp/try": try, "/snmp/walk": walk("")} {
			r := a.do("POST", path, body)
			if got := fmt.Sprintf("%d %v", r.status, r.body["code"]); got != want {
				t.Errorf("%s %s: %s, want %s", path, class, got, want)
			}
		}
	}
}
