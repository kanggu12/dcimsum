//go:build lab

// These tests read the pretend UPS and cooling unit of the lab (lab/plant), by name over a network
// of Docker. Run them as the other lab tests of this package:
//
//	scripts/lab.sh up
//	NET=dcimsum-lab-mgmt scripts/throwaway.sh go test -tags lab -count=1 -run TestLab ./internal/snmp
//	scripts/lab.sh down
package snmp

import (
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// TestLabPlant reads the UPS and the cooling unit over both versions, as lab/README.md says they
// are: the UPS on the utility with a full battery, the unit running, dry and with one alarm.
func TestLabPlant(t *testing.T) {
	for _, d := range []struct {
		name, kind string
		want       map[string]any
	}{
		{"ups1", "ups", map[string]any{"ups.on_battery": false, "ups.charge_pct": 100.0, "ups.runtime_seconds": 38 * 60.0, "ups.output_source": "normal", "ups.output_watts": 36000.0}},
		{"cooling1", "cooling", map[string]any{"cooling.leak": false, "cooling.mode": "on", "cooling.supply_c": 18.5, "system.serial": "LSX24000303"}},
	} {
		for version, target := range map[string]collect.SNMPTarget{"v2c": {Community: labCommunity}, "v3": {User: &labUser}} {
			target.Address, target.Port, target.Kind, target.Scope = d.name, 161, d.kind, collect.Status
			res, err := read(t, target)
			if err != nil {
				t.Errorf("%s over %s: %v", d.name, version, err)
				continue
			}
			for k, v := range d.want {
				if res.Facts[k] != v {
					t.Errorf("%s over %s: %s is %v, want %v", d.name, version, k, res.Facts[k], v)
				}
			}
			if res.Partial {
				t.Errorf("%s over %s: partial: %v", d.name, version, res.Missing)
			}
			if d.kind != "cooling" {
				continue
			}
			alarms, _ := res.Facts["cooling.alarms"].([]any)
			if len(alarms) != 1 {
				t.Errorf("cooling1 over %s: %d alarms, want 1", version, len(alarms))
			}
			// The full read asks for what a cooling unit does not have as well, and is whole.
			target.Scope = collect.Full
			if res, err = read(t, target); err != nil {
				t.Errorf("cooling1 over %s, full: %v", version, err)
			} else if res.Facts["system.product"] != "ACRC301S" {
				t.Errorf("cooling1 over %s: product %v", version, res.Facts["system.product"])
			}
		}
	}
}
