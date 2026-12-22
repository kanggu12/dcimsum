package api

import (
	"testing"
)

// A panel's circuits are added in one go: alike but for their names and breakers, of the voltage and
// the amps of the one before them, all of them or none.
func TestAddCircuits(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	planOf(a)
	a.do("POST", "/power/panels", map[string]any{"room_id": 1, "name": "PP-A", "volts": 380, "amps": 125}).want(t, 201)
	many := func(body map[string]any, status int) reply {
		t.Helper()
		return a.do("POST", "/power/panels/1/circuits", body).want(t, status)
	}
	// The first ones of a panel take its voltage, between a phase and neutral; their amps are said.
	if r := many(map[string]any{"names": []string{"A-1"}}, 422); r.body["fields"].([]any)[0].(map[string]any)["field"] != "amps" {
		t.Fatalf("%v", r.body)
	}
	items := many(map[string]any{"names": []string{"A-1", "A-2"}, "breakers": []string{"1", "2"}, "amps": 20}, 201).body["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("%v", items)
	}
	if c := items[1].(map[string]any); c["name"] != "A-2" || c["breaker"] != "2" || c["volts"] != float64(220) || c["amps"] != float64(20) || c["phases"] != float64(1) || c["panel_name"] != "PP-A" {
		t.Fatalf("%v", c)
	}
	// The next are as the last one is.
	a.do("POST", "/power/circuits", map[string]any{"panel_id": 1, "name": "A-3", "volts": 208, "amps": 32, "phases": 3}).want(t, 201)
	if c := many(map[string]any{"names": []string{"A-4"}}, 201).body["items"].([]any)[0].(map[string]any); c["volts"] != float64(208) || c["amps"] != float64(32) || c["phases"] != float64(3) {
		t.Fatalf("%v", c)
	}
	// A name that is taken takes none of them in, and is said with its place.
	r := many(map[string]any{"names": []string{"A-5", "a-2"}}, 409)
	if f := r.body["fields"].([]any)[0].(map[string]any); f["field"] != "names[1]" || f["code"] != "taken" {
		t.Fatalf("%v", r.body)
	}
	many(map[string]any{"names": []string{"A-5", "A-6"}, "breakers": []string{"9"}}, 422)
	if n := len(a.do("GET", "/power/circuits?panel_id=1", nil).want(t, 200).body["items"].([]any)); n != 4 {
		t.Fatalf("%d circuits", n)
	}
	a.do("POST", "/power/panels/9/circuits", map[string]any{"names": []string{"A-1"}, "amps": 16}).want(t, 404)
	rec := a.do("GET", "/audit?entity=power_circuit&limit=10", nil).want(t, 200).body["items"].([]any)
	if len(rec) != 4 {
		t.Fatalf("%d entries of the audit log", len(rec))
	}
	e.user(a, "vera", "viewer").do("POST", "/power/panels/1/circuits", map[string]any{"names": []string{"A-7"}}).want(t, 403)
}
