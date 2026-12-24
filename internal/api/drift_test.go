package api

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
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
		run, err := e.st.StartRun(ctx, tx, dev, "ssh", "full", nil)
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
	// take names fields of a device with the values its disagreements show now, as the page
	// sends what it showed. A field that does not disagree goes with an empty value.
	take := func(dev map[string]any, fields ...string) map[string]any {
		now := map[string]string{}
		for _, it := range a.do("GET", "/drift", nil).want(t, 200).body["items"].([]any) {
			if x := it.(map[string]any); x["device_id"] == dev["id"] {
				now[x["field"].(string)] = x["observed"].(string)
			}
		}
		seen := map[string]string{}
		for _, f := range fields {
			seen[f] = now[f]
		}
		return map[string]any{"device_id": dev["id"], "version": dev["version"], "seen": seen}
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

	// The entry of one device's taking is in that device's history, and it holds what changed
	// and the names, not the whole rows: 5000 whole rows made one entry of 10 MB.
	var entry map[string]any
	for _, it := range a.do("GET", fmt.Sprintf("/audit?entity=device&entity_id=%v", web3["id"]), nil).want(t, 200).body["items"].([]any) {
		if it.(map[string]any)["action"] == "device.drift_accept" {
			entry = it.(map[string]any)
		}
	}
	if entry == nil {
		t.Fatal("web3's history has no entry of taking its address")
	}
	after := entry["after"].([]any)[0].(map[string]any)
	if _, whole := after["observed"]; whole || after["host_ip"] != "192.0.2.78" || after["name"] != "web3" {
		t.Fatalf("the entry of taking web3's address holds %v", after)
	}

	// A newer collection saw other values after the page showed some. Collection does not move
	// the device's version, and still nothing is taken: what is stored is what the person saw,
	// and an admin's credentials do not go to an address nobody looked at.
	web5 := mk("web5", "192.0.2.14")
	id5 := int64(web5["id"].(float64))
	observe(t, e, id5, map[string]any{"system.serial": "SN-A"}, "192.0.2.90")
	shown := take(web5, "serial", "host_ip")
	observe(t, e, id5, map[string]any{"system.serial": "SN-B"}, "192.0.2.99")
	a.do("POST", "/drift/accept", map[string]any{"items": []any{shown}}).want(t, 409, "conflict")
	if d := a.do("GET", fmt.Sprintf("/devices/%d", id5), nil).want(t, 200).body; d["recorded_serial"] != "SN-OLD-web5" || d["host_ip"] != "192.0.2.14" {
		t.Fatalf("web5 took values nobody saw: %v, %v", d["recorded_serial"], d["host_ip"])
	}

	// A device named twice in one request is taken once, with the fields of both.
	r = a.do("POST", "/drift/accept", map[string]any{"items": []any{take(web5, "serial"), take(web5, "host_ip")}}).want(t, 200)
	if got := r.body["items"].([]any); len(got) != 1 || got[0].(map[string]any)["recorded_serial"] != "SN-B" || got[0].(map[string]any)["host_ip"] != "192.0.2.99" {
		t.Fatalf("web5 named twice: %s", r.raw)
	}
	// Named at two versions, it is a request to fix.
	w5 := a.do("GET", fmt.Sprintf("/devices/%d", id5), nil).want(t, 200).body
	stale := take(w5, "model")
	stale["version"] = web5["version"]
	a.do("POST", "/drift/accept", map[string]any{"items": []any{take(w5, "hostname"), stale}}).want(t, 422, "invalid")

	// Of two devices, the one refused is named, and where it is in the request.
	r = a.do("POST", "/drift/accept", map[string]any{"items": []any{take(web2, "serial"), take(web4, "host_ip")}}).want(t, 422, "invalid")
	if f := r.body["fields"].([]any)[0].(map[string]any); f["field"] != "items[1].seen.host_ip" || !strings.HasPrefix(r.body["detail"].(string), "web4: ") {
		t.Fatalf("the refusal does not name web4: %s", r.raw)
	}
}

// The drift of one room is answered whole, page by page or not: without a limit it was an error of the database.
func TestDriftOfARoom(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	a.do("POST", "/sites", map[string]any{"name": "Main"}).want(t, 201)
	var rooms, devices []float64
	for i, name := range []string{"Hall", "Other"} {
		room := a.do("POST", "/rooms", map[string]any{"site_id": 1, "name": name, "width_mm": 10000, "depth_mm": 8000}).want(t, 201).body["id"].(float64)
		rack := a.do("POST", "/racks", map[string]any{"room_id": room, "name": "R" + name, "x_mm": 0, "y_mm": 0}).want(t, 201).body["id"]
		dev := a.do("POST", "/devices", map[string]any{"name": "in " + name, "kind": "server", "rack_id": rack, "position_u": i + 1, "recorded_serial": "A"}).want(t, 201).body["id"].(float64)
		observe(t, e, int64(dev), map[string]any{"system.serial": "B"})
		rooms, devices = append(rooms, room), append(devices, dev)
	}
	for _, more := range []string{"", "&limit=10"} {
		items := a.do("GET", fmt.Sprintf("/drift?room=%.0f%s", rooms[0], more), nil).want(t, 200).body["items"].([]any)
		if len(items) != 1 || items[0].(map[string]any)["device_id"] != devices[0] {
			t.Errorf("%q: %v", more, items)
		}
	}
}
