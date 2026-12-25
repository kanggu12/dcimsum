//go:build lab

package site

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw"
	"github.com/kanggu12/dcimsum/internal/snmp"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// moving are the facts that are another at each reading of the lab.
var moving = map[string]bool{"os.uptime_seconds": true, "os.boot_time": true, "bmc.time": true, "net.traffic": true, "bmc.clock_offset_seconds": true}

// TestLabThroughAGateway reads the devices of the lab straight, over the way from a gateway and at it, and has each say
// the same:
//
//	NET=dcimsum-lab-mgmt scripts/throwaway.sh go test -tags lab -run TestLab ./internal/gateway/site
func TestLabThroughAGateway(t *testing.T) {
	f := newFront(t, nil)
	// Where it goes is as in a real network: the lab's addresses are private.
	f.run(f.site(func(s *site) { s.policy.lets = nil }))
	until(t, "the gateway is connected", f.linked)
	bmcs := hw.NewReader(storetest.Log(t))
	type read func(g *collect.Gateway) (*collect.Result, error)
	snmpOf := func(address, kind string) read {
		return func(g *collect.Gateway) (*collect.Result, error) {
			return snmp.New().Read(t.Context(), collect.SNMPTarget{DeviceID: 1, Name: address, Kind: kind, Address: address, Port: 161, Community: "lab-community", Gateway: g})
		}
	}
	bmcOf := func(address, protocol, password string) read {
		return func(g *collect.Gateway) (*collect.Result, error) {
			target := collect.BMCTarget{DeviceID: 1, Name: address, Address: address, Protocol: protocol, TLS: "insecure", Username: "labadmin", Password: password, Gateway: g}
			if g != nil {
				target.Dial = g.Dial
			}
			_, res, err := bmcs.Read(t.Context(), target, collect.Full)
			return res, err
		}
	}
	for name, one := range map[string]read{
		"sw1": snmpOf("sw1", "switch"), "pdu1": snmpOf("pdu1", "pdu"), "ups1": snmpOf("ups1", "ups"),
		"bmc-ipmi1": bmcOf("bmc-ipmi1", "auto", "Lab-Ipmi-Pass1"), "bmc-rf1": bmcOf("bmc-rf1", "auto", "Lab-Redfish-Pass1"),
	} {
		t.Run(name, func(t *testing.T) {
			want, err := one(nil)
			if err != nil {
				t.Fatal(err)
			}
			over := f.hub.Gateway(f.id, "Busan")
			over.Reader = nil
			for how, g := range map[string]*collect.Gateway{"at the gateway": f.hub.Gateway(f.id, "Busan"), "over the way": over} {
				began := time.Now()
				got, err := one(g)
				if err != nil {
					t.Fatalf("%s: %v", how, err)
				}
				t.Logf("%s: %d facts in %s", how, len(got.Facts), time.Since(began).Round(time.Millisecond))
				if len(got.Facts) != len(want.Facts) || len(got.Missing) != len(want.Missing) {
					t.Errorf("%s: %d facts and %d missing, not %d and %d", how, len(got.Facts), len(got.Missing), len(want.Facts), len(want.Missing))
				}
				for k, v := range want.Facts {
					if moving[k] || strings.HasSuffix(k, ".sensors") {
						continue
					}
					is, _ := json.Marshal(got.Facts[k])
					if should, _ := json.Marshal(v); string(is) != string(should) {
						t.Errorf("%s: %s is %.200s and not %.200s", how, k, is, should)
					}
				}
			}
		})
	}
}
