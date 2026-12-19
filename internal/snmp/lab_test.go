//go:build lab

// These tests read the pretend switch and PDU of the lab (lab/snmp), by name over a network of
// Docker. Run them in a throwaway container on the lab's management network:
//
//	scripts/lab.sh up
//	NET=dcimsum-lab-mgmt scripts/throwaway.sh go test -tags lab -count=1 -run TestLab ./internal/snmp
//	scripts/lab.sh down
package snmp

import (
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// The lab's made-up accounts, as lab/README.md lists them.
const labCommunity = "lab-community"

var labUser = collect.SNMPUser{Name: "labreader", AuthProtocol: "sha256", AuthPassword: "Lab-Snmp-Sign1", PrivProtocol: "aes", PrivPassword: "Lab-Snmp-Encrypt1"}

// TestLabSNMP reads both devices over both versions.
func TestLabSNMP(t *testing.T) {
	for _, d := range []struct {
		name, kind, serial, key string
		rows                    int
	}{
		{"sw1", "switch", "LSX24000301", "switch.ports", 24},
		{"pdu1", "pdu", "LSX24000302", "pdu.outlets", 8},
	} {
		for version, target := range map[string]collect.SNMPTarget{"v2c": {Community: labCommunity}, "v3": {User: &labUser}} {
			target.Address, target.Port, target.Kind, target.Scope = d.name, 161, d.kind, collect.Full
			res, err := read(t, target)
			if err != nil {
				t.Errorf("%s over %s: %v", d.name, version, err)
				continue
			}
			rows, _ := res.Facts[d.key].([]any)
			if res.Facts["system.serial"] != d.serial || len(rows) < d.rows {
				t.Errorf("%s over %s: serial %v, %d rows of %s", d.name, version, res.Facts["system.serial"], len(rows), d.key)
			}
		}
	}
}

// TestLabSNMPRefused signs in with a password the switch does not have.
func TestLabSNMPRefused(t *testing.T) {
	wrong := labUser
	wrong.AuthPassword = "not-the-password"
	_, err := read(t, collect.SNMPTarget{Address: "sw1", Port: 161, Kind: "switch", Scope: collect.Full, User: &wrong})
	if got := collect.ClassOf(err); got != collect.AuthFailed {
		t.Errorf("a wrong password: %s, %v", got, err)
	}
}
