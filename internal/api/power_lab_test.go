//go:build lab

package api

import (
	"fmt"
	"testing"
	"time"
)

// Orders through the whole server to the lab's pretend BMCs: the API, the job, the credential
// rules, the trusted certificate and the jump host are those of a real installation. Run it as
// the tests of internal/hw that need the lab.
func TestLabPowerOrders(t *testing.T) {
	e := newCollectEnv(t)
	a := e.setup()
	cred := func(name, kind, user, secret string) any {
		return a.do("POST", "/credentials", map[string]any{"name": name, "kind": kind, "username": user, "secret": secret}).want(t, 201).body["id"]
	}
	rf, ip := cred("redfish", "bmc", "labadmin", "Lab-Redfish-Pass1"), cred("ipmi", "bmc", "labadmin", "Lab-Ipmi-Pass1")
	path := a.do("POST", "/access-paths", map[string]any{"name": "lab jump", "hops": []any{map[string]any{"host": "jump", "port": 22, "credential_id": cred("jump", "ssh_password", "jump", "Lab-Jump-Pass1")}}}).want(t, 201).body["id"]
	ids := map[string]any{}
	add := func(name, addr, protocol string, credential any, more map[string]any) {
		body := map[string]any{"name": name, "kind": "server", "bmc_address": addr, "bmc_protocol": protocol}
		for k, v := range more {
			body[k] = v
		}
		ids[name] = a.do("POST", "/devices", body).want(t, 201).body["id"]
		a.do("PUT", fmt.Sprintf("/devices/%v/credentials/bmc", ids[name]), map[string]any{"credential_id": credential}).want(t, 204)
	}
	add("obeys", "bmc-rf4", "auto", rf, nil)
	add("hangs", "bmc-ipmi2", "ipmi", ip, nil)
	add("readonly", "bmc-rf1", "auto", rf, nil)
	add("behind", "bmc-rf3", "redfish", rf, map[string]any{"bmc_access_path_id": path})
	// A name nobody has: nothing is sent beyond the lab.
	add("nobody", "bmc-nobody", "redfish", rf, nil)

	// order gives one and waits for what became of each device, as "state class".
	order := func(action string, names ...string) map[string]string {
		t.Helper()
		var list []any
		for _, n := range names {
			list = append(list, ids[n])
		}
		job := a.do("POST", "/power", map[string]any{"device_ids": list, "action": action}).want(t, 202).body["job_id"]
		for end := time.Now().Add(3 * time.Minute); ; time.Sleep(200 * time.Millisecond) {
			if a.do("GET", fmt.Sprintf("/jobs/%v", job), nil).want(t, 200).body["finished_at"] != nil {
				break
			}
			if time.Now().After(end) {
				t.Fatalf("%s did not end", action)
			}
		}
		out := map[string]string{}
		for _, x := range a.do("GET", fmt.Sprintf("/power/actions?job_id=%v", job), nil).want(t, 200).body["items"].([]any) {
			p := x.(map[string]any)
			out[p["device_name"].(string)] = fmt.Sprintf("%v %v", p["state"], p["error_class"])
			t.Logf("%s %v: %v %v %v", action, p["device_name"], p["state"], p["error_class"], p["error_detail"])
		}
		return out
	}
	expect := func(got map[string]string, want map[string]string) {
		t.Helper()
		for n, w := range want {
			if got[n] != w {
				t.Errorf("%s: %q, want %q", n, got[n], w)
			}
		}
	}

	if b := a.do("GET", fmt.Sprintf("/devices/%v/power", ids["obeys"]), nil).want(t, 200).body; b["error_class"] != "" || b["source"] != "redfish" {
		t.Fatalf("the state: %v", b)
	}
	order("on", "obeys", "hangs")
	expect(order("shutdown", "obeys", "hangs", "readonly", "behind", "nobody"), map[string]string{
		"obeys": "confirmed ", "hangs": "sent not_seen", "readonly": "failed unsupported", "behind": "failed unsupported", "nobody": "failed unreachable"})
	expect(order("force_off", "obeys", "hangs"), map[string]string{"obeys": "already ", "hangs": "confirmed "})
	expect(order("on", "obeys", "hangs"), map[string]string{"obeys": "confirmed ", "hangs": "confirmed "})
	expect(order("restart", "obeys"), map[string]string{"obeys": "confirmed "})
	order("identify_off", "obeys")
	expect(order("identify_on", "obeys", "hangs"), map[string]string{"obeys": "confirmed "})
	expect(order("bmc_restart", "obeys"), map[string]string{"obeys": "confirmed "})
}
