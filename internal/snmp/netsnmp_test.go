package snmp

import (
	"net"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// TestNetSNMP reads a real agent, Net-SNMP's, with each pair of protocols it has, in a container
// that is gone after:
//
//	scripts/throwaway.sh sh internal/snmp/testdata/netsnmp.sh
//
// The pretend agent of the other tests is written from the same documents as the reader's
// library; this one is what most Linux based switches and PDUs run.
func TestNetSNMP(t *testing.T) {
	at := os.Getenv("DCIMSUM_SNMPD")
	if at == "" {
		t.Skip("needs the agent that testdata/netsnmp.sh starts")
	}
	host, p, err := net.SplitHostPort(at)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(p)
	target := collect.SNMPTarget{Address: host, Port: port, Community: "lab-community", Kind: "switch", Scope: collect.Full}
	good := func(name string, target collect.SNMPTarget) {
		t.Run(name, func(t *testing.T) {
			res, err := read(t, target)
			if err != nil {
				t.Fatal(err)
			}
			if res.Facts["os.hostname"] != "net-snmp.example" || res.Facts["snmp.location"] != "Row B" || res.Facts["net.interfaces"] == nil || res.Counters == nil {
				t.Errorf("%v", res.Facts)
			}
		})
	}
	good("v2c", target)
	for _, u := range strings.Fields(os.Getenv("DCIMSUM_SNMPD_USERS")) {
		auth, priv, _ := strings.Cut(u, "-")
		v3 := target
		v3.Community = ""
		v3.User = &collect.SNMPUser{Name: u, AuthProtocol: auth, AuthPassword: "auth-password", PrivProtocol: priv, PrivPassword: "priv-password"}
		good(u, v3)
		wrong := *v3.User
		wrong.AuthPassword = "not-the-password"
		v3.User = &wrong
		t.Run(u+" wrong", func(t *testing.T) {
			if _, err := read(t, v3); class(err) != collect.AuthFailed {
				t.Errorf("%v (%s)", err, class(err))
			}
		})
	}
	nobody := target
	nobody.Community, nobody.User = "", &collect.SNMPUser{Name: "nobody", AuthProtocol: "sha", AuthPassword: "auth-password"}
	if _, err := read(t, nobody); class(err) != collect.AuthFailed || !strings.Contains(err.Error(), "does not know this user") {
		t.Errorf("%v", err)
	}
	// Asked without a credential, version 3 answers that it knows no such user: it is there.
	if err := New().Knock(t.Context(), collect.SNMPTarget{Address: host, Port: port}); class(err) != collect.AuthFailed {
		t.Errorf("knock: %v", err)
	}
}
