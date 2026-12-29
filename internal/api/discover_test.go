package api

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/pretend"
	"github.com/kanggu12/dcimsum/internal/store"
)

// plant stores a finished scan with what it found, as if it had run. The addresses are ones kept
// for documentation, and nothing is sent to them.
func (e *env) plant(scan model.ScanInput, finds ...model.ScanFind) []model.ScanFind {
	e.t.Helper()
	scan.Targets, scan.SSH, scan.BMC, scan.SSHPort = "192.0.2.0/24", true, true, 22
	err := e.st.Write(e.t.Context(), func(tx *sql.Tx) error {
		job, err := e.st.CreateJob(e.t.Context(), tx, "scan", nil, "admin", 254, nil)
		if err != nil {
			return err
		}
		id, err := e.st.CreateScan(e.t.Context(), tx, &model.Scan{JobID: job, ScanInput: scan, Addresses: 254})
		if err != nil {
			return err
		}
		for i := range finds {
			finds[i].ScanID = id
			if finds[i].Port == 0 {
				finds[i].Port = map[string]int64{"ssh": 22, "bmc": 443}[finds[i].Side]
			}
			if err := e.st.AddFind(e.t.Context(), tx, &finds[i]); err != nil {
				return err
			}
		}
		_, err = tx.Exec("UPDATE jobs SET state = 'done', done = 254, finished_at = created_at WHERE id = ?", job)
		return err
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return finds
}

// machines are the machines of the last scan by what they would be called.
func (c *client) machines() map[string]map[string]any {
	c.e.t.Helper()
	out := map[string]map[string]any{}
	for _, m := range c.do("GET", "/scan", nil).want(c.e.t, 200).body["machines"].([]any) {
		v := m.(map[string]any)
		out[v["name"].(string)] = v
	}
	return out
}

// problems are the codes of what is wrong with a row of an answer.
func problems(r reply, i int) string {
	var out []string
	for _, p := range r.body["items"].([]any)[i].(map[string]any)["problems"].([]any) {
		out = append(out, p.(map[string]any)["code"].(string))
	}
	return strings.Join(out, " ")
}

func TestScanRoles(t *testing.T) {
	e := newCollectEnv(t)
	a := e.setup()
	v, o := e.user(a, "look", "viewer"), e.user(a, "work", "operator")
	v.do("GET", "/scan", nil).want(t, 403, "forbidden")
	if r := o.do("GET", "/scan", nil).want(t, 200); r.body["scan"] != nil || len(r.body["machines"].([]any)) != 0 {
		t.Errorf("before the first scan: %s", r.raw)
	}
	// Sending an admin's credentials to addresses nobody confirmed is an admin's to ask for, and
	// so is trying out what would be sent.
	for _, dry := range []bool{true, false} {
		o.do("POST", "/scan", map[string]any{"targets": "192.0.2.1", "dry_run": dry}).want(t, 403, "forbidden")
	}
	v.do("POST", "/scan/add", map[string]any{"items": []any{map[string]any{"ssh": 1}}}).want(t, 403, "forbidden")
	v.do("POST", "/scan/addresses", map[string]any{"device_ids": []int{1}}).want(t, 403, "forbidden")
}

func TestScanRefusals(t *testing.T) {
	e := newCollectEnv(t)
	a := e.setup()
	if r := a.do("POST", "/scan", map[string]any{"targets": "192.0.2.0/24, web01", "dry_run": true}).want(t, 202); r.body["addresses"] != 255.0 || r.body["scan"] != nil {
		t.Errorf("a dry run: %s", r.raw)
	}
	a.do("POST", "/credentials", map[string]any{"name": "empty", "kind": "bmc", "username": "admin"}).want(t, 201)
	for _, c := range []struct {
		body        map[string]any
		code, field string
	}{
		{map[string]any{"targets": "192.0.2.0/33"}, "bad_target", "targets"},
		{map[string]any{"targets": "10.0.0.0/8"}, "too_many_addresses", "targets"},
		{map[string]any{"targets": " , "}, "required", "targets"},
		{map[string]any{"targets": "192.0.2.1", "access_path_id": 9}, "unusable", "access_path_id"},
		// No secret, and the wrong kind.
		{map[string]any{"targets": "192.0.2.1", "bmc_credential_id": 1}, "unusable", "bmc_credential_id"},
		{map[string]any{"targets": "192.0.2.1", "ssh_credential_id": 1}, "unusable", "ssh_credential_id"},
	} {
		r := a.do("POST", "/scan", c.body).want(t, 422, c.code)
		if f := r.body["fields"].([]any)[0].(map[string]any); f["field"] != c.field {
			t.Errorf("%v: %s", c.body, r.raw)
		}
	}
	if r := a.do("GET", "/scan", nil); r.body["scan"] != nil {
		t.Error("a refused scan is stored")
	}

	// A server that sends nothing to devices looks for none.
	off := newEnv(t)
	off.setup().do("POST", "/scan", map[string]any{"targets": "192.0.2.1"}).want(t, 503, "stopping")
}

// The way of someone who just installed: a range, a credential, the machines, the devices.
func TestScanAndAdd(t *testing.T) {
	e := newCollectEnv(t)
	a := e.setup()
	const port = 20022
	for i, h := range []string{"127.0.3.1", "127.0.3.2"} {
		s, err := pretend.SSH(fmt.Sprintf("%s:%d", h, port), pretend.Machine{Hostname: fmt.Sprintf("cn%02d.example.com", i+1), Serial: fmt.Sprintf("S%d", i), User: "root", Password: sshSecret})
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
	}
	a.do("POST", "/credentials", map[string]any{"name": "root", "kind": "ssh_password", "username": "root", "secret": sshSecret}).want(t, 201)
	r := a.do("POST", "/scan", map[string]any{"targets": "127.0.3.1-4", "ssh": true, "ssh_port": port, "ssh_credential_id": 1}).want(t, 202)
	if s := r.body["scan"].(map[string]any); s["ssh_credential_name"] != "root" || s["addresses"] != 4.0 {
		t.Errorf("%s", r.raw)
	}
	if !eventually(func() bool {
		return a.do("GET", "/scan", nil).body["scan"].(map[string]any)["state"] == "done"
	}) {
		t.Fatal("the scan did not end")
	}
	found := a.machines()
	if len(found) != 2 || found["cn01"]["state"] != "new" || found["cn01"]["serial"] != "S0" {
		t.Fatalf("%v", found)
	}
	items := []any{}
	for _, n := range []string{"cn01", "cn02"} {
		items = append(items, map[string]any{"ssh": found[n]["ssh"].(map[string]any)["id"]})
	}
	body := map[string]any{"items": items, "tags": []string{"new"}, "collect": true, "dry_run": true}
	r = a.do("POST", "/scan/add", body).want(t, 200)
	row := r.body["items"].([]any)[0].(map[string]any)
	if row["name"] != "cn01" || problems(r, 0) != "" || row["device_id"] != nil || row["ssh_credential"].(map[string]any)["from"] != "scan" {
		t.Errorf("the preview: %s", r.raw)
	}
	if n := a.do("GET", "/devices", nil).body["total"]; n != 0.0 {
		t.Fatalf("the preview made %v devices", n)
	}
	delete(body, "dry_run")
	r = a.do("POST", "/scan/add", body).want(t, 200)
	if r.body["added"] != 2.0 || r.body["unconfirmed"] != 0.0 || r.body["job_id"] == nil {
		t.Fatalf("%s", r.raw)
	}
	// Collected from with the credential the scan got in with, at the key that was seen then.
	first := int64(a.machines()["cn01"]["device"].(map[string]any)["id"].(float64))
	if !eventually(func() bool { return e.runsOK(first) }) {
		t.Error("the new device was not collected from")
	}
	if keys, _ := e.st.HostKeysFor(t.Context(), e.st.Read(), "", "127.0.3.1", port); len(keys) != 1 {
		t.Errorf("%d trusted keys", len(keys))
	}
	if m := a.machines()["cn01"]; m["state"] != "recorded" || m["device"].(map[string]any)["name"] != "cn01" {
		t.Errorf("afterwards: %v", m)
	}
	// Once more: said, and nothing is made.
	r = a.do("POST", "/scan/add", body).want(t, 200)
	if problems(r, 0) != "recorded" || r.body["added"] != 0.0 {
		t.Errorf("again: %s", r.raw)
	}
	// The audit log names the scan and the credential, and never the secret.
	if r = a.do("GET", "/audit", nil); !strings.Contains(string(r.raw), "scan.start") || strings.Contains(string(r.raw), sshSecret) {
		t.Errorf("the audit log: %s", r.raw)
	}
}

// runsOK tells whether a device was read.
func (e *env) runsOK(id int64) bool {
	var n int
	e.st.Read().QueryRowContext(e.t.Context(), "SELECT count(*) FROM runs WHERE device_id = ? AND outcome IN ('ok', 'partial')", id).Scan(&n)
	return n > 0
}

// What signed in to a machine is what it is given, also where a rule for every device has another: that was never tried on
// it. An admin can leave it to the rules.
func TestAddFoundKeepsWhatSignedIn(t *testing.T) {
	e := newCollectEnv(t)
	a := e.setup()
	for _, name := range []string{"here", "there"} {
		a.do("POST", "/credentials", map[string]any{"name": name, "kind": "ssh_password", "username": "root", "secret": sshSecret}).want(t, 201)
	}
	a.do("POST", "/credential-rules", map[string]any{"priority": 10, "purpose": "ssh", "credential_id": 1, "match": "all"}).want(t, 201)
	there := int64(2)
	f := e.plant(model.ScanInput{SSHCredentialID: &there},
		model.ScanFind{Side: "ssh", Address: "192.0.2.1", Hostname: "cn01", SignIn: "ok"},
		model.ScanFind{Side: "ssh", Address: "192.0.2.2", Hostname: "cn02", SignIn: "refused"},
	)
	body := map[string]any{"items": []any{map[string]any{"ssh": f[0].ID}, map[string]any{"ssh": f[1].ID}}, "dry_run": true}
	given := func(r reply, i int) string {
		c := r.body["items"].([]any)[i].(map[string]any)["ssh_credential"].(map[string]any)
		return fmt.Sprintf("%v by %v", c["name"], c["from"])
	}
	if r := a.do("POST", "/scan/add", body).want(t, 200); given(r, 0) != "there by scan" || given(r, 1) != "here by rule" {
		t.Errorf("the one that signed in and the one that did not: %s, %s", given(r, 0), given(r, 1))
	}
	body["rules_only"] = true
	if r := a.do("POST", "/scan/add", body).want(t, 200); given(r, 0) != "here by rule" {
		t.Errorf("left to the rules: %s", given(r, 0))
	}
	delete(body, "rules_only")
	delete(body, "dry_run")
	r := a.do("POST", "/scan/add", body).want(t, 200)
	id := r.body["items"].([]any)[0].(map[string]any)["device_id"]
	if r = a.do("GET", fmt.Sprintf("/devices/%v/credentials", id), nil).want(t, 200); !strings.Contains(string(r.raw), `"name":"there"`) {
		t.Errorf("the device has another: %s", r.raw)
	}
	// The same one by a rule is the rule's, so that the device goes on with what the rule says later.
	a.do("POST", "/credential-rules", map[string]any{"priority": 20, "purpose": "ssh", "credential_id": 2, "match": "name_glob", "value": "cn*"}).want(t, 201)
	f = e.plant(model.ScanInput{SSHCredentialID: &there}, model.ScanFind{Side: "ssh", Address: "192.0.2.3", Hostname: "cn03", SignIn: "ok"})
	if r = a.do("POST", "/scan/add", map[string]any{"items": []any{map[string]any{"ssh": f[0].ID}}, "dry_run": true}).want(t, 200); given(r, 0) != "there by rule" {
		t.Errorf("the same by a rule: %s", given(r, 0))
	}
}

// While the scan is still to sign in, a machine is not recorded: its BMC would be another device.
func TestAddFoundTooSoon(t *testing.T) {
	e := newCollectEnv(t)
	a := e.setup()
	a.do("POST", "/credentials", map[string]any{"name": "scan", "kind": "ssh_password", "username": "root", "secret": sshSecret}).want(t, 201)
	cred := int64(1)
	f := e.plant(model.ScanInput{SSHCredentialID: &cred}, model.ScanFind{Side: "ssh", Address: "192.0.2.1"})
	state := func(is string) {
		if err := e.st.Write(t.Context(), func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE jobs SET state = ?, done = 8 WHERE kind = 'scan'", is)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	body := map[string]any{"items": []any{map[string]any{"ssh": f[0].ID}}}
	state("running")
	if m := a.machines()["192.0.2.1"]; m["pending"] != true {
		t.Errorf("the machine: %v", m)
	}
	if r := a.do("POST", "/scan/add", body).want(t, 200); problems(r, 0) != "pending" || r.body["added"] != 0.0 {
		t.Errorf("while it looks: %s", r.raw)
	}
	// Stopped, it is as much as there is to know.
	state("canceled")
	if r := a.do("POST", "/scan/add", body).want(t, 200); problems(r, 0) != "" || r.body["added"] != 1.0 {
		t.Errorf("stopped: %s", r.raw)
	}
}

func TestAddFoundRows(t *testing.T) {
	e := newCollectEnv(t)
	a := e.setup()
	o := e.user(a, "work", "operator")
	a.do("POST", "/credentials", map[string]any{"name": "scan", "kind": "ssh_password", "username": "root", "secret": sshSecret}).want(t, 201)
	a.do("POST", "/credentials", map[string]any{"name": "bmcs", "kind": "bmc", "username": "admin", "secret": bmcSecret}).want(t, 201)
	a.do("POST", "/credential-rules", map[string]any{"priority": 10, "purpose": "bmc", "credential_id": 2, "match": "all"}).want(t, 201)
	a.do("POST", "/devices", map[string]any{"name": "Node03", "kind": "server"}).want(t, 201)
	cred := int64(1)
	f := e.plant(model.ScanInput{SSHCredentialID: &cred},
		model.ScanFind{Side: "ssh", Address: "192.0.2.1", Hostname: "web", Serial: "S1", SignIn: "ok"},
		model.ScanFind{Side: "ssh", Address: "192.0.2.2", Hostname: "web", Serial: "S2", SignIn: "refused"},
		model.ScanFind{Side: "bmc", Address: "192.0.2.3", Redfish: "1.6.0", Serial: "S3"},
	)
	item := func(i int, name string) map[string]any { return map[string]any{f[i].Side: f[i].ID, "name": name} }
	// Two would be called web; the third has no name but its address.
	body := map[string]any{"items": []any{item(0, ""), item(1, ""), item(2, "")}, "dry_run": true}
	r := a.do("POST", "/scan/add", body).want(t, 200)
	if problems(r, 0) != "name_twice" || problems(r, 1) != "name_twice" || problems(r, 2) != "" || r.body["items"].([]any)[2].(map[string]any)["name"] != "192.0.2.3" {
		t.Errorf("%s", r.raw)
	}
	// Numbered, the name that is in use is passed over.
	body["naming"] = map[string]any{"from": "number", "prefix": "node", "start": 2}
	r = a.do("POST", "/scan/add", body).want(t, 200)
	var names []string
	for i := range 3 {
		names = append(names, r.body["items"].([]any)[i].(map[string]any)["name"].(string))
	}
	if strings.Join(names, " ") != "node02 node04 node05" {
		t.Errorf("numbered: %v", names)
	}
	// Without a first number they count on from the highest.
	body["naming"] = map[string]any{"from": "number", "prefix": "node"}
	if r = a.do("POST", "/scan/add", body).want(t, 200); r.body["items"].([]any)[0].(map[string]any)["name"] != "node04" {
		t.Errorf("counted on: %s", r.raw)
	}
	// What every device would have wrong is said once.
	body["role_id"] = 99
	if r = a.do("POST", "/scan/add", body); r.status/100 != 4 || r.body["fields"].([]any)[0].(map[string]any)["field"] != "role_id" {
		t.Errorf("a role there is not: %s", r.raw)
	}
	delete(body, "role_id")

	// An operator records them: a name in use stays behind, the others are made and wait.
	r = o.do("POST", "/scan/add", map[string]any{"items": []any{item(0, "web1"), item(1, "node03"), item(2, "web3"), map[string]any{"ssh": 12345}}, "collect": true}).want(t, 200)
	if r.body["added"] != 2.0 || r.body["unconfirmed"] != 2.0 || r.body["job_id"] != nil || problems(r, 0) != "" || problems(r, 1) != "name_taken" || problems(r, 3) != "gone" {
		t.Errorf("an operator's: %s", r.raw)
	}
	row := r.body["items"].([]any)[0].(map[string]any)
	if row["ssh_credential"] != nil {
		t.Errorf("an operator gave a device the scan's credential: %v", row)
	}
	if c := r.body["items"].([]any)[2].(map[string]any)["bmc_credential"]; c == nil || c.(map[string]any)["from"] != "rule" || c.(map[string]any)["name"] != "bmcs" {
		t.Errorf("the rule's credential: %v", c)
	}
	d := o.do("GET", fmt.Sprintf("/devices/%v", row["device_id"]), nil).want(t, 200)
	if d.body["reach_unconfirmed"] != true || d.body["host_ip"] != "192.0.2.1" || d.body["recorded_serial"] != "S1" || d.body["recorded_hostname"] != "web" || d.body["bmc_address"] != nil {
		t.Errorf("%s", d.raw)
	}
	// The one that stayed behind goes in with another name.
	if r = o.do("POST", "/scan/add", map[string]any{"items": []any{item(1, "web2")}}).want(t, 200); r.body["added"] != 1.0 {
		t.Errorf("%s", r.raw)
	}
}

// Machines that changed places, and one whose new address another device still has.
func TestTakeFoundAddresses(t *testing.T) {
	e := newCollectEnv(t)
	a := e.setup()
	o := e.user(a, "work", "operator")
	for i, serial := range []string{"S1", "S2", "S3"} {
		a.do("POST", "/devices", map[string]any{"name": fmt.Sprintf("n%d", i+1), "kind": "server", "host_ip": fmt.Sprintf("192.0.2.%d", i+1), "recorded_serial": serial}).want(t, 201)
	}
	// The key trusted at the first address is the machine's that left it.
	if err := e.st.Write(t.Context(), func(tx *sql.Tx) error {
		return e.st.TrustHostKey(t.Context(), tx, "", "192.0.2.1", 22, "ssh-ed25519", "SHA256:old", []byte("old"))
	}); err != nil {
		t.Fatal(err)
	}
	ssh := func(address, serial string) model.ScanFind {
		return model.ScanFind{Side: "ssh", Address: address, Serial: serial, Hostname: "h" + serial, SignIn: "ok", KeyType: "ssh-ed25519", Fingerprint: "SHA256:" + serial, PublicKey: []byte(serial)}
	}
	e.plant(model.ScanInput{}, ssh("192.0.2.1", "S2"), ssh("192.0.2.2", "S1"))
	found := a.machines()
	if m := found["hS1"]; m["state"] != "moved" || m["by"] != "serial" || m["changes"].([]any)[0].(map[string]any)["in_use"].(map[string]any)["name"] != "n2" {
		t.Fatalf("%v", m)
	}
	// One of two that changed places cannot go alone, and a device that did not move is none.
	a.do("POST", "/scan/addresses", map[string]any{"device_ids": []int{1}, "other_keys": true}).want(t, 409, "taken")
	// The first shows another key than the one trusted for it: a serial number anyone can say.
	if found["hS1"]["trusted"] != "SHA256:old" || found["hS2"]["trusted"] != nil {
		t.Errorf("trusted: %v, %v", found["hS1"]["trusted"], found["hS2"]["trusted"])
	}
	a.do("POST", "/scan/addresses", map[string]any{"device_ids": []int{1, 2}}).want(t, 409, "other_key")
	a.do("POST", "/scan/addresses", map[string]any{"device_ids": []int{1, 2, 3}, "other_keys": true}).want(t, 409, "not_moved")
	if d := a.do("GET", "/devices/1", nil); d.body["host_ip"] != "192.0.2.1" {
		t.Fatalf("a refused change left %v", d.body["host_ip"])
	}
	r := a.do("POST", "/scan/addresses", map[string]any{"device_ids": []int{1, 2}, "other_keys": true}).want(t, 200)
	for i, want := range []string{"192.0.2.2", "192.0.2.1"} {
		if d := r.body["items"].([]any)[i].(map[string]any); d["host_ip"] != want || d["reach_unconfirmed"] != false {
			t.Errorf("%v", d)
		}
	}
	if keys, _ := e.st.HostKeysFor(t.Context(), e.st.Read(), "", "192.0.2.1", 22); len(keys) != 1 || keys[0].Fingerprint != "SHA256:S2" {
		t.Errorf("the key at the first address: %+v", keys)
	}
	if m := a.machines()["hS1"]; m["state"] != "recorded" {
		t.Errorf("afterwards: %v", m)
	}

	// An operator's waits for an admin, and leaves the key that is trusted there.
	e.plant(model.ScanInput{}, ssh("192.0.2.9", "S3"), ssh("192.0.2.8", "S1"))
	if err := e.st.Write(t.Context(), func(tx *sql.Tx) error {
		return e.st.TrustHostKey(t.Context(), tx, "", "192.0.2.9", 22, "ssh-ed25519", "SHA256:old", []byte("old"))
	}); err != nil {
		t.Fatal(err)
	}
	r = o.do("POST", "/scan/addresses", map[string]any{"device_ids": []int{3}}).want(t, 200)
	if d := r.body["items"].([]any)[0].(map[string]any); d["host_ip"] != "192.0.2.9" || d["reach_unconfirmed"] != true {
		t.Errorf("an operator's: %v", d)
	}
	if keys, _ := e.st.HostKeysFor(t.Context(), e.st.Read(), "", "192.0.2.9", 22); len(keys) != 1 || keys[0].Fingerprint != "SHA256:old" {
		t.Errorf("an operator replaced a trusted key: %+v", keys)
	}
}

// More machines than one write takes, with one among them that is refused: the others are made, each as itself.
func TestScanAddMany(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	const n = addedAtOnce*2 + 7
	finds := make([]model.ScanFind, n)
	for i := range finds {
		finds[i] = model.ScanFind{Side: "ssh", Address: fmt.Sprintf("192.0.2.%d", i+1), Port: 22, SignIn: "ok", Serial: fmt.Sprintf("S%03d", i), Hostname: fmt.Sprintf("cn%03d", i)}
	}
	e.plant(model.ScanInput{}, finds...)
	items := make([]map[string]any, n)
	for name, m := range a.machines() {
		var i int
		if _, err := fmt.Sscanf(name, "cn%d", &i); err != nil {
			t.Fatal(name, err)
		}
		items[i] = map[string]any{"ssh": m["ssh"].(map[string]any)["id"]}
	}
	// A name that no list shows as it is.
	const odd = addedAtOnce + 3
	items[odd]["name"] = "cn\u202eodd"
	r := a.do("POST", "/scan/add", map[string]any{"items": items}).want(t, 200)
	if r.body["added"] != float64(n-1) {
		t.Fatalf("%v added", r.body["added"])
	}
	ids := map[any]bool{}
	for i, v := range r.body["items"].([]any) {
		row := v.(map[string]any)
		if i == odd {
			if row["device_id"] != nil || problems(r, i) == "" {
				t.Errorf("the odd one: %v", row)
			}
			continue
		}
		d := a.do("GET", fmt.Sprintf("/devices/%v", row["device_id"]), nil).want(t, 200).body
		if want := fmt.Sprintf("cn%03d", i); d["name"] != want || d["recorded_serial"] != fmt.Sprintf("S%03d", i) || row["name"] != want || ids[d["id"]] {
			t.Fatalf("%d: %v for %v", i, d["name"], row)
		}
		ids[d["id"]] = true
	}
	if got := a.do("GET", "/devices", nil).body["total"]; got != float64(n-1) {
		t.Errorf("%v devices", got)
	}
	if got := len(a.do("GET", "/audit?entity=device&action=create&limit=500", nil).want(t, 200).body["items"].([]any)); got != n-1 {
		t.Errorf("%d entries of the audit log", got)
	}
	// All of them again: every one is on record, and nothing is made.
	if r := a.do("POST", "/scan/add", map[string]any{"items": items[:5]}).want(t, 200); r.body["added"] != 0.0 {
		t.Errorf("again: %s", r.raw)
	}
}

// Another program on the same MySQL and a write of found machines are in each other's way, and the database undoes the
// smaller: the machines are recorded all the same, one by one, and each that is not says why.
func TestScanAddUndone(t *testing.T) {
	e := newEnv(t)
	if k := e.st.Kind(); k != store.MySQL && k != store.MariaDB {
		t.Skip("the others let one write wait for the other")
	}
	a := e.setup()
	role := a.do("POST", "/roles", map[string]any{"name": "GPU"}).want(t, 201).body["id"]
	const n = 6
	finds := make([]model.ScanFind, n)
	for i := range finds {
		finds[i] = model.ScanFind{Side: "ssh", Address: fmt.Sprintf("192.0.2.%d", i+1), SignIn: "ok", Serial: fmt.Sprintf("S%d", i), Hostname: fmt.Sprintf("cn%d", i)}
	}
	items := make([]map[string]any, n)
	for i, f := range e.plant(model.ScanInput{}, finds...) {
		items[i] = map[string]any{"ssh": f.ID}
	}
	// The odd one is the first: what is wrong with it is not said of the others, nor theirs of it.
	items[0]["name"] = "cn\u202eodd"
	other, err := e.st.Read().BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Rollback() }()
	// It is the larger of the two, and holds the role that the devices are to have.
	for i := range 400 {
		if _, err := other.Exec("INSERT INTO settings (key, value, updated_at, updated_by) VALUES (?, '1', 1, 'x')", fmt.Sprintf("other%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := other.Exec("UPDATE device_roles SET version = version + 1 WHERE id = ?", role); err != nil {
		t.Fatal(err)
	}
	done := make(chan reply)
	go func() { done <- a.do("POST", "/scan/add", map[string]any{"items": items, "role_id": role}) }()
	// Until the write has its turn and waits for the role.
	time.Sleep(2 * time.Second)
	if _, err := other.Exec("UPDATE meta SET value = value WHERE key LIKE 'writes:%'"); err != nil {
		t.Fatalf("the other was undone: %v", err)
	}
	if err := other.Commit(); err != nil {
		t.Fatal(err)
	}
	r := (<-done).want(t, 200)
	if r.body["added"] != float64(n-1) || problems(r, 0) != "failed" {
		t.Fatalf("%s", r.raw)
	}
}
