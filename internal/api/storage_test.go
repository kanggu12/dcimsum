package api

import "testing"

// What the data takes, with the times it is kept from the settings, and the backups beside it.
func TestStorage(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	o := e.user(a, "otto", "operator")
	o.do("GET", "/storage", nil).want(t, 403)
	if r := a.do("GET", "/storage", nil).want(t, 200); r.body["at"] != nil || len(r.body["kinds"].([]any)) != 0 {
		t.Errorf("%s", r.raw)
	}
	r := a.do("POST", "/storage/measure", nil).want(t, 200)
	kinds := map[string]map[string]any{}
	for _, k := range r.body["kinds"].([]any) {
		kinds[k.(map[string]any)["kind"].(string)] = k.(map[string]any)
	}
	if r.body["at"] == nil || kinds["readings"]["keep_days"] != 7.0 || kinds["readings"]["setting"] != "retention.samples_days" || kinds["record"]["keep_days"] != nil || r.body["bytes"].(float64) <= 0 {
		t.Errorf("%s", r.raw)
	}
	if r.body["can_compact"] != true {
		// The database is on a server.
		a.do("POST", "/storage/compact", nil).want(t, 409)
		return
	}
	if c := a.do("POST", "/storage/compact", nil).want(t, 200); c.body["compacting"] != false {
		t.Errorf("%s", c.raw)
	}
}
