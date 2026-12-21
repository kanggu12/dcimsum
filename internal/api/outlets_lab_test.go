//go:build lab

package api

import (
	"fmt"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/snmp"
)

// A device on an outlet of the lab's pdu1 (lab/snmp: an APC rack PDU whose agent switches outlets
// for its write community) switched through the whole server: the two credentials, the order, the
// SET, the reading back and the steps; and a write community the PDU does not take, and the read
// one in its place. Run it as the tests of internal/snmp that need the lab.
func TestLabPowerOutlets(t *testing.T) {
	e := newCollectEnv(t)
	e.srv.collect.(*collect.Manager).SetSNMP(snmp.New())
	a := e.setup()
	cred := func(name, community string) any {
		return a.do("POST", "/credentials", map[string]any{"name": name, "kind": "snmp_v2c", "secret": community}).want(t, 201).body["id"]
	}
	read, write, wrong := cred("pdu1 read", "lab-community"), cred("pdu1 write", "lab-write-community"), cred("pdu1 wrong", "Not-The-Community")
	pdu := a.do("POST", "/devices", map[string]any{"name": "pdu1", "kind": "pdu", "snmp_enabled": true, "snmp_address": "pdu1", "pdu_outlets": 8}).want(t, 201).body["id"]
	give := func(purpose string, cred any) {
		a.do("PUT", fmt.Sprintf("/devices/%v/credentials/%s", pdu, purpose), map[string]any{"credential_id": cred}).want(t, 204)
	}
	give("snmp", read)
	give("snmp_write", write)
	st := a.do("POST", "/devices", map[string]any{"name": "st-lab", "kind": "storage"}).want(t, 201).body["id"]
	a.do("POST", "/cables", map[string]any{"kind": "power", "a": map[string]any{"device_id": st, "port": "PSU1"}, "b": map[string]any{"device_id": pdu, "port": "2"}}).want(t, 201)

	// order gives an order through the outlets and waits for its end, which reads the outlet back.
	order := func(action string) (map[string]any, []string) {
		t.Helper()
		job := a.do("POST", "/power", map[string]any{"device_ids": []any{st}, "action": action, "via": "outlets"}).want(t, 202).body["job_id"]
		deadline := time.Now().Add(90 * time.Second)
		for a.do("GET", fmt.Sprintf("/jobs/%v", job), nil).want(t, 200).body["finished_at"] == nil {
			if time.Now().After(deadline) {
				t.Fatalf("%s: the job did not end", action)
			}
			time.Sleep(200 * time.Millisecond)
		}
		got := a.do("GET", fmt.Sprintf("/power/actions?job_id=%v", job), nil).want(t, 200).body["items"].([]any)
		var steps []string
		for _, s := range a.do("GET", fmt.Sprintf("/power/steps?job_id=%v", job), nil).want(t, 200).body["items"].([]any) {
			s := s.(map[string]any)
			steps = append(steps, fmt.Sprint(s["step"], " ", s["target"], " ", s["state"]))
		}
		return got[0].(map[string]any), steps
	}
	outlets := func() map[string]any {
		return a.do("POST", "/power/outlets", map[string]any{"device_ids": []any{st}}).want(t, 200).body["items"].([]any)[0].(map[string]any)
	}
	if o := outlets(); o["switchable"] != true {
		t.Fatalf("%v", o)
	}

	got, steps := order("force_off")
	if got["state"] != "confirmed" || got["power_before"] != "on" || got["power_after"] != "off" || got["source"] != "snmp" {
		t.Fatalf("%v", got)
	}
	if len(steps) != 2 || steps[0] != "outlet_off pdu1/2 done" || steps[1] != "read_back pdu1/2 done" {
		t.Errorf("%q", steps)
	}
	// The PDU was read again after it: its outlet is off on record.
	if o := outlets(); o["state"] != "off" {
		t.Errorf("after the order: %v", o)
	}
	if got, _ = order("force_off"); got["state"] != "already" {
		t.Errorf("off again: %v", got)
	}
	if got, steps = order("on"); got["state"] != "confirmed" || got["power_after"] != "on" {
		t.Errorf("on: %v %q", got, steps)
	}
	if got, steps = order("force_restart"); got["state"] != "confirmed" || len(steps) != 2 || steps[0] != "outlet_cycle pdu1/2 done" {
		t.Errorf("cycle: %v %q", got, steps)
	}
	t.Logf("cycle: %q", steps)

	// A community the PDU does not take: it answers the read one, so that is what is said, and
	// nothing went out.
	give("snmp_write", wrong)
	got, steps = order("force_off")
	if got["state"] != "failed" || got["error_class"] != "auth" || got["sent_at"] != nil {
		t.Errorf("a wrong community: %v %q", got, steps)
	}
	// The read community for writing: the PDU says no to the SET.
	give("snmp_write", read)
	got, steps = order("force_off")
	if got["state"] != "failed" || got["error_class"] != "permission" {
		t.Errorf("the read community: %v %q", got, steps)
	}
}
