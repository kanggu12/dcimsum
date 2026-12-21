package api

import (
	"context"
	"fmt"
	"sync"
	"testing"
)

// The chain is recorded through the API as any record is: by operators, with versions, and with
// an entry of the audit log for each change, plugging a PDU in included.
func TestPowerChainAPI(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	planOf(a)
	src := a.do("POST", "/power/sources", map[string]any{"name": "UPS-A", "side": "A", "rated_w": 40000}).want(t, 201).body
	if src["kind"] != "ups" || src["side"] != "A" || src["panels"] != float64(0) {
		t.Fatalf("%v", src)
	}
	a.do("POST", "/power/sources", map[string]any{"name": "UPS-B", "kind": "utility", "side": "B"}).want(t, 201)
	panel := a.do("POST", "/power/panels", map[string]any{"room_id": 1, "source_id": 1, "name": "PP-A", "volts": 400, "amps": 125}).want(t, 201).body
	if panel["room_name"] != "Hall" || panel["source_name"] != "UPS-A" || panel["phases"] != float64(3) {
		t.Fatalf("%v", panel)
	}
	a.do("POST", "/power/panels", map[string]any{"room_id": 1, "source_id": 2, "name": "PP-B"}).want(t, 201)
	// What it points at has to be there.
	a.do("POST", "/power/panels", map[string]any{"room_id": 9, "name": "PP-C"}).want(t, 422)
	a.do("POST", "/power/circuits", map[string]any{"panel_id": 1, "name": "A-1", "breaker": "1,3,5", "volts": 400, "amps": 32, "phases": 3}).want(t, 201)
	a.do("POST", "/power/circuits", map[string]any{"panel_id": 2, "name": "B-1", "volts": 230, "amps": 16}).want(t, 201)
	// A circuit has a rating; without one it is refused.
	a.do("POST", "/power/circuits", map[string]any{"panel_id": 2, "name": "B-2"}).want(t, 422)

	pdu := func(name string) {
		a.do("POST", "/devices", map[string]any{"name": name, "kind": "pdu", "rack_id": 1, "height_u": 0, "pdu_volts": 230, "pdu_amps": 16}).want(t, 201)
	}
	pdu("pdu-a")
	pdu("pdu-b")
	a.do("POST", "/devices", map[string]any{"name": "web-01", "kind": "server", "rack_id": 1, "position_u": 1}).want(t, 201)
	for i, at := range []int{1, 2} {
		a.do("POST", "/cables", map[string]any{"kind": "power", "a": map[string]any{"device_id": 3, "port": fmt.Sprintf("psu%d", i+1)}, "b": map[string]any{"device_id": at, "port": "1"}}).want(t, 201)
	}
	a.do("PUT", "/devices/1/circuit", map[string]any{"circuit_id": 1}).want(t, 204)
	a.do("PUT", "/devices/2/circuit", map[string]any{"circuit_id": 2}).want(t, 204)
	// A server is plugged into the outlets of a PDU, and a circuit has to be there.
	a.do("PUT", "/devices/3/circuit", map[string]any{"circuit_id": 1}).want(t, 422)
	a.do("PUT", "/devices/1/circuit", map[string]any{"circuit_id": 99}).want(t, 422)
	a.do("PUT", "/devices/99/circuit", map[string]any{"circuit_id": 1}).want(t, 404)
	rec := a.do("GET", "/audit?limit=1", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)
	if rec["action"] != "device.circuit" || rec["summary"] != "pdu-b" {
		t.Fatalf("%v", rec)
	}

	c := a.do("GET", "/power/circuits?panel_id=1", nil).want(t, 200).body["items"].([]any)[0].(map[string]any)
	if pdus := c["pdus"].([]any); len(pdus) != 1 || pdus[0].(map[string]any)["name"] != "pdu-a" || c["source_name"] != "UPS-A" {
		t.Fatalf("%v", c)
	}
	feeds := a.do("GET", "/devices/3/feeds", nil).want(t, 200).body
	if cords := feeds["cords"].([]any); len(cords) != 2 || cords[1].(map[string]any)["source"].(map[string]any)["name"] != "UPS-B" || feeds["shared"] != nil {
		t.Fatalf("%v", feeds)
	}
	chain := a.do("GET", "/power?room_id=1", nil).want(t, 200).body
	if n := len(chain["nodes"].([]any)); n != 8 || chain["one_source"] != float64(0) || chain["unplugged"] != float64(0) {
		t.Fatalf("%d %v", n, chain)
	}
	out := a.do("GET", "/power/failure?level=source&id=1", nil).want(t, 200).body
	if len(out["dark"].([]any)) != 0 || len(out["one_way"].([]any)) != 1 || out["failed"].(map[string]any)["name"] != "UPS-A" {
		t.Fatalf("%v", out)
	}
	a.do("GET", "/power/failure?level=panel&id=99", nil).want(t, 404)
	a.do("GET", "/power/failure?level=rack&id=1", nil).want(t, 422)

	// A viewer reads all of it and changes none of it.
	v := e.user(a, "vera", "viewer")
	v.do("GET", "/power", nil).want(t, 200)
	v.do("PUT", "/devices/1/circuit", map[string]any{"circuit_id": nil}).want(t, 403)
	v.do("POST", "/power/sources", map[string]any{"name": "UPS-C"}).want(t, 403)

	// Two who change one source at once: the second is told it changed.
	first := a.do("GET", "/power/sources/1", nil).want(t, 200)
	tag := first.header.Get("ETag")
	a.do("PUT", "/power/sources/1", map[string]any{"name": "UPS-A", "side": "A", "rated_w": 50000}, "If-Match", tag).want(t, 200)
	a.do("PUT", "/power/sources/1", map[string]any{"name": "UPS-A1", "side": "A"}, "If-Match", tag).want(t, 409, "version_conflict")
	a.do("PUT", "/power/sources/1", map[string]any{"name": "UPS-A1"}).want(t, 428)

	// Many plug the same PDU in at once: each is a whole change, and it ends on one circuit.
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			r := a.do("PUT", "/devices/1/circuit", map[string]any{"circuit_id": 1 + i%2})
			if r.status != 204 {
				t.Errorf("%d %s", r.status, r.raw)
			}
		})
	}
	wg.Wait()
	if on, err := e.st.PDUCircuit(context.Background(), e.st.Read(), 1); err != nil || on == nil {
		t.Fatalf("%v %v", on, err)
	}
	// Out of every circuit, and the failure of its old one leaves it be.
	a.do("PUT", "/devices/1/circuit", map[string]any{"circuit_id": nil}).want(t, 204)
	if chain := a.do("GET", "/power", nil).want(t, 200).body; chain["unplugged"] != float64(1) {
		t.Fatalf("%v", chain)
	}
	// A panel with circuits goes with them, and a room with a panel stays.
	room := a.do("GET", "/rooms/1", nil).want(t, 200)
	a.do("DELETE", "/rooms/1", nil, "If-Match", room.header.Get("ETag")).want(t, 409)
	p := a.do("GET", "/power/panels/2", nil).want(t, 200)
	a.do("DELETE", "/power/panels/2", nil, "If-Match", p.header.Get("ETag")).want(t, 204)
	if l := a.do("GET", "/power/circuits", nil).want(t, 200).body["items"].([]any); len(l) != 1 {
		t.Fatalf("%v", l)
	}
}
