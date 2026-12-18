package api

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// observe stores a finished SSH run of a device that saw these facts and addresses, as the
// collector does; drift is worked out again in the same write.
func observe(t *testing.T, e *env, dev int64, facts map[string]any, addrs ...string) {
	t.Helper()
	ctx := context.Background()
	err := e.st.Write(ctx, func(tx *sql.Tx) error {
		run, err := e.st.StartRun(ctx, tx, dev, "ssh", nil)
		if err != nil {
			return err
		}
		obs := &store.Observation{Facts: facts, Addresses: []model.ObservedAddress{}}
		for i, a := range addrs {
			obs.Addresses = append(obs.Addresses, model.ObservedAddress{Interface: fmt.Sprintf("eth%d", i), Address: a})
		}
		return e.st.FinishRun(ctx, tx, run, dev, "ssh", obs, "ok", "", "", 900)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// driftOf lists a device's disagreements as "kind field".
func driftOf(t *testing.T, c *client, dev float64) []string {
	t.Helper()
	var out []string
	for _, it := range c.do("GET", "/drift", nil).want(t, 200).body["items"].([]any) {
		x := it.(map[string]any)
		if x["device_id"] == dev {
			out = append(out, x["kind"].(string)+" "+x["field"].(string))
		}
	}
	return out
}

// TestDriftAccept: what collection saw goes into the record for the fields named, from the
// version looked at, for all the devices or none; a value that stopped differing is not taken;
// and a host address taken by an operator waits for an admin, as one typed in the form does.
func TestDriftAccept(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	o := e.user(a, "otto", "operator")
	v := e.user(a, "vera", "viewer")
	mk := func(name, ip string) map[string]any {
		return a.do("POST", "/devices", map[string]any{"name": name, "kind": "server", "host_ip": ip,
			"recorded_serial": "SN-OLD-" + name, "recorded_hostname": name + "-old", "recorded_model": "R650"}).want(t, 201).body
	}
	web1, web2 := mk("web1", "192.0.2.10"), mk("web2", "192.0.2.11")
	id1, id2 := web1["id"].(float64), web2["id"].(float64)
	// The board of web1 was swapped and the host renamed; it answers on another address, the one
	// its interface has (the record's is a NAT address).
	observe(t, e, int64(id1), map[string]any{"system.serial": "SN-NEW-1", "os.hostname": "web1", "system.product": "R650"}, "192.0.2.77")
	observe(t, e, int64(id2), map[string]any{"system.serial": "SN-NEW-2"}, "192.0.2.11")
	if got := fmt.Sprint(driftOf(t, a, id1)); got != "[address host_ip hostname hostname identity serial]" {
		t.Fatalf("web1 disagrees on %s", got)
	}
	take := func(dev map[string]any, fields ...string) map[string]any {
		return map[string]any{"device_id": dev["id"], "version": dev["version"], "fields": fields}
	}

	// A viewer reads drift and takes nothing.
	v.do("POST", "/drift/accept", map[string]any{"items": []any{take(web1, "serial")}}).want(t, 403)

	// The operator takes the serial and the hostname of web1.
	r := o.do("POST", "/drift/accept", map[string]any{"items": []any{take(web1, "serial", "hostname")}}).want(t, 200)
	got := r.body["items"].([]any)[0].(map[string]any)
	if got["recorded_serial"] != "SN-NEW-1" || got["recorded_hostname"] != "web1" || got["recorded_model"] != "R650" || got["reach_unconfirmed"] != false {
		t.Fatalf("web1 after taking its serial and hostname: %s", r.raw)
	}
	if left := fmt.Sprint(driftOf(t, a, id1)); left != "[address host_ip]" {
		t.Fatalf("web1 still disagrees on %s, want the address only", left)
	}

	// The same request again names a version that is gone: nothing is taken, and the device
	// comes back as it is now.
	r = o.do("POST", "/drift/accept", map[string]any{"items": []any{take(web1, "host_ip")}}).want(t, 409, "version_conflict")
	cur := r.body["current"].([]any)[0].(map[string]any)
	if cur["id"] != id1 || cur["current"].(map[string]any)["version"] != got["version"] {
		t.Fatalf("the conflict does not carry web1 as it is: %s", r.raw)
	}
	web1 = got

	// One device's value no longer differs: neither device changes.
	o.do("POST", "/drift/accept", map[string]any{"items": []any{take(web2, "serial"), take(web1, "serial")}}).want(t, 409, "conflict")
	if d := a.do("GET", fmt.Sprintf("/devices/%v", id2), nil).want(t, 200).body; d["recorded_serial"] != "SN-OLD-web2" || d["version"] != web2["version"] {
		t.Fatalf("web2 changed in a request that was refused: %v", d["recorded_serial"])
	}

	// The operator takes web1's address: it is stored, and it waits for an admin, so that an
	// operator cannot send an admin's credentials to an address of their choosing by way of
	// drift any more than by way of the form.
	r = o.do("POST", "/drift/accept", map[string]any{"items": []any{take(web1, "host_ip")}}).want(t, 200)
	got = r.body["items"].([]any)[0].(map[string]any)
	if got["host_ip"] != "192.0.2.77" || got["reach_unconfirmed"] != true || got["reach_changed_by"] != "otto" {
		t.Fatalf("web1 after the operator took its address: %s", r.raw)
	}
	if left := driftOf(t, a, id1); len(left) != 0 {
		t.Fatalf("web1 still disagrees on %v", left)
	}

	// An admin taking an address confirms it as it is taken.
	web3 := mk("web3", "192.0.2.12")
	observe(t, e, int64(web3["id"].(float64)), map[string]any{}, "192.0.2.78")
	r = a.do("POST", "/drift/accept", map[string]any{"items": []any{take(web3, "host_ip")}}).want(t, 200)
	if got := r.body["items"].([]any)[0].(map[string]any); got["host_ip"] != "192.0.2.78" || got["reach_unconfirmed"] != false {
		t.Fatalf("web3 after an admin took its address: %s", r.raw)
	}

	// A system with several addresses leaves the choice to the form.
	web4 := mk("web4", "192.0.2.13")
	observe(t, e, int64(web4["id"].(float64)), map[string]any{}, "192.0.2.80", "192.0.2.81")
	a.do("POST", "/drift/accept", map[string]any{"items": []any{take(web4, "host_ip")}}).want(t, 422, "invalid")
	// Only the fields of the record can take what was seen.
	a.do("POST", "/drift/accept", map[string]any{"items": []any{take(web4, "eth0")}}).want(t, 422)

	// Each taking is in the audit log with the devices before and after.
	var found int
	for _, it := range a.do("GET", "/audit?entity=device", nil).want(t, 200).body["items"].([]any) {
		if it.(map[string]any)["action"] == "device.drift_accept" {
			found++
		}
	}
	if found != 3 {
		t.Fatalf("%d audit entries of taking drift, want 3", found)
	}
}
