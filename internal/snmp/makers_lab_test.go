//go:build lab

// These tests read the pretend devices of every maker in the lab (lab/makers), by name over a network of Docker. Run
// them as the other lab tests of this package:
//
//	scripts/lab.sh up
//	NET=dcimsum-lab-mgmt scripts/throwaway.sh go test -tags lab -count=1 -run TestLab ./internal/snmp
//	scripts/lab.sh down
package snmp

import (
	"context"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/snmp/agent"
)

// TestLabMakers reads the device of each maker over both versions, in full and then shortly, and an outlet of one of
// each PDU is switched off and on.
func TestLabMakers(t *testing.T) {
	// What says that a kind was read at all.
	telling := map[string]string{"pdu": "pdu.loads", "ups": "ups.charge_pct", "cooling": "cooling.return_c", "sensor": "env.sensors"}
	for i, d := range agent.Lab {
		t.Run(d.Name, func(t *testing.T) {
			t.Parallel()
			for version, target := range map[string]collect.SNMPTarget{"v2c": {Community: labCommunity}, "v3": {User: &labUser}} {
				target.DeviceID, target.Address, target.Port, target.Kind = int64(i+1), "makers", d.Port, d.Kind
				if d.Name == "undescribed" {
					target.Definitions = []model.SNMPDefinition{definition()}
				}
				rd := New()
				for _, scope := range []collect.Scope{collect.Full, collect.Status} {
					ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
					target.Scope = scope
					start := time.Now()
					res, err := rd.Read(ctx, target)
					cancel()
					if err != nil || res.Partial {
						t.Fatalf("over %s: %v", version, err)
					}
					if res.Facts[telling[d.Kind]] == nil {
						t.Errorf("over %s: no %s in %v", version, telling[d.Kind], res.Facts)
					}
					if took := time.Since(start); scope == collect.Status && took > time.Second {
						t.Errorf("a short reading over %s took %s", version, took)
					}
				}
			}
			if d.Kind != "pdu" || d.Name == "undescribed" || d.Name == "rittal-pdu" {
				return
			}
			reading := collect.SNMPTarget{Address: "makers", Port: d.Port, Kind: "pdu", Community: labCommunity, Scope: collect.Status}
			write := collect.SNMPTarget{Address: "makers", Port: d.Port, Community: "lab-write-community"}
			res, err := New().Read(t.Context(), reading)
			if err != nil {
				t.Fatal(err)
			}
			// One that is only measured is passed over.
			for _, o := range res.Facts["pdu.outlets"].([]any) {
				o := o.(map[string]any)
				if o["state"] != "on" {
					continue
				}
				name := o["outlet"].(string)
				got, err := switchOutlets(t, write, reading, OutletOff, name)
				if err != nil {
					t.Fatal(err)
				}
				if got[0].Err != nil && got[0].Err.Class == collect.NotConfigured {
					continue
				}
				if got[0].Err != nil || got[0].After != OutletOff {
					t.Fatalf("outlet %s off: %+v", name, got)
				}
				if got, err = switchOutlets(t, write, reading, OutletOn, name); err != nil || got[0].Err != nil || got[0].After != OutletOn {
					t.Fatalf("outlet %s on: %+v %v", name, got, err)
				}
				return
			}
			t.Error("no outlet is on")
		})
	}
}
