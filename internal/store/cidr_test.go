package store

import (
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// A network rule for BMC credentials holds a BMC whatever form its address is written in: the
// device form takes an address, an address and port, or a URL.
func TestNetworkRuleOnBMCAddresses(t *testing.T) {
	v4 := model.CredentialRuleInput{Match: "cidr", Value: "192.0.2.0/24", Purpose: "bmc"}
	v6 := model.CredentialRuleInput{Match: "cidr", Value: "2001:db8::/64", Purpose: "bmc"}
	for _, c := range []struct {
		rule model.CredentialRuleInput
		addr string
		want bool
	}{
		{v4, "192.0.2.10", true},
		{v4, "192.0.2.10:8443", true},
		{v4, "https://192.0.2.10", true},
		{v4, "https://192.0.2.10:8443/redfish/v1", true},
		{v4, "https://198.51.100.10", false},
		{v6, "2001:db8::5", true},
		{v6, "[2001:db8::5]", true},
		{v6, "https://[2001:db8::5]:8443/", true},
		{v6, "https://[2001:db8:1::5]/", false},
	} {
		d := &model.Device{}
		d.BMCAddress = ptr(c.addr)
		if got := RuleMatches(c.rule, d); got != c.want {
			t.Errorf("%s in %s: %v, want %v", c.addr, c.rule.Value, got, c.want)
		}
	}
}
