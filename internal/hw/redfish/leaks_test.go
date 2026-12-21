package redfish

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// The coolant distribution unit of the DMTF mockup public-cooling-unit (testdata/cooling-unit.json,
// see its "about"): a chassis with no system, whose two leak detectors, a moisture sensor and a
// float switch of the reservoir, are linked from the chassis as LeakDetectors.

func TestLeakDetectors(t *testing.T) {
	t.Run("dry", func(t *testing.T) {
		f := newFixture(t, "cooling-unit.json")
		res := read(t, f.target(), collect.Status)
		rows := table(res, "bmc.leaks")
		if len(rows) != 2 {
			t.Fatalf("%v", rows)
		}
		if r := find(rows, "name", "Moisture Leak Detector"); r == nil || r["kind"] != "moisture" || r["state"] != "ok" || r["place"] != "Chassis Moisture Detector" {
			t.Errorf("%v", rows)
		}
		if r := find(rows, "kind", "float_switch"); r == nil || r["state"] != "ok" {
			t.Errorf("%v", rows)
		}
		if _, ok := res.Missing["bmc.leaks"]; ok || res.Partial {
			t.Errorf("missing %v, partial %v", res.Missing, res.Partial)
		}
		f.done()
	})
	t.Run("a leak", func(t *testing.T) {
		// The same answer with the detector saying what Redfish says of water: Critical.
		f := newFixture(t, "cooling-unit.json")
		uri := "/redfish/v1/Chassis/CDU/LeakDetectors/Moisture"
		rec := f.responses[uri]
		var body map[string]any
		if err := json.Unmarshal(rec.Body, &body); err != nil || body["DetectorState"] != "OK" {
			t.Fatalf("the recorded answer has no DetectorState to change: %v, %s", err, rec.Body)
		}
		body["DetectorState"] = "Critical"
		rec.Body, _ = json.Marshal(body)
		f.responses[uri] = rec
		res := read(t, f.target(), collect.Status)
		if r := find(table(res, "bmc.leaks"), "name", "Moisture Leak Detector"); r == nil || r["state"] != "critical" {
			t.Errorf("%v", res.Facts["bmc.leaks"])
		}
		f.done()
	})
	t.Run("a detector that cannot be read", func(t *testing.T) {
		// One of the two answers with a fault: none of them is kept, and the read goes on, partial.
		f := newFixture(t, "cooling-unit.json")
		f.hook = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/redfish/v1/Chassis/CDU/LeakDetectors/Overflow" {
				answer(w, http.StatusInternalServerError, `{"error":{"code":"Base.1.0.InternalError","message":"busy"}}`)
				return true
			}
			return false
		}
		res := read(t, f.target(), collect.Status)
		if _, ok := res.Facts["bmc.leaks"]; ok || res.Missing["bmc.leaks"] != "error" || !res.Partial {
			t.Errorf("leaks %v, missing %v, partial %v", res.Facts["bmc.leaks"], res.Missing, res.Partial)
		}
		f.done()
	})
	t.Run("not asked of a BMC without detectors", func(t *testing.T) {
		f := newFixture(t, "liquid-cooled.json")
		res := read(t, f.target(), collect.Status)
		if _, ok := res.Facts["bmc.leaks"]; ok || f.requested("GET /redfish/v1/Chassis/1U/LeakDetectors") {
			t.Errorf("leaks %v", res.Facts["bmc.leaks"])
		}
		f.done()
	})
}
