//go:build lab

package hw_test

import (
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw"
)

// TestLabLeakDetectors reads the leak detectors of the lab BMC that has them (bmc-rf4, with
// LAB_LEAKS) in a status read, and finds none where the mockup has none (bmc-rf1).
func TestLabLeakDetectors(t *testing.T) {
	r := hw.New(nil)
	_, res := read(t, r, target("rf4", rf4, "redfish", rfUser, rfPass, newPins()), collect.Status)
	onlyStatus(t, res)
	got := rows(res, "bmc.leaks")
	want := []map[string]any{
		{"name": "Moisture Leak Detector", "kind": "moisture", "state": "ok", "place": "Chassis Moisture Detector"},
		{"name": "Fluid Level Overflow", "kind": "float_switch", "state": "ok", "place": "Reservoir Overflow Switch"},
	}
	if len(got) != len(want) {
		t.Fatalf("%d detectors: %v", len(got), got)
	}
	for i, w := range want {
		for k, v := range w {
			if got[i][k] != v {
				t.Errorf("detector %d: %s is %v, want %v", i, k, got[i][k], v)
			}
		}
	}
	if n := sessions(t, rf4, nil); n != 0 {
		t.Errorf("%d sessions left open", n)
	}

	_, res = read(t, r, target("rf1", rf1, "redfish", rfUser, rfPass, newPins()), collect.Status)
	if _, ok := res.Facts["bmc.leaks"]; ok {
		t.Errorf("leaks on a BMC without detectors: %v", res.Facts["bmc.leaks"])
	}
}
