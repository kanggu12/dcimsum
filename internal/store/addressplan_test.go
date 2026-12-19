package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// A network keeps its gateway, DHCP range and resolvers in their shortest form, and refuses ones
// that cannot be: outside the network, half a range, a range the wrong way round.
func TestNetworkFields(t *testing.T) {
	in := model.PrefixInput{CIDR: "10.0.0.9/24", Gateway: " 10.0.0.1 ", DHCPStart: "10.0.0.100", DHCPEnd: "10.0.0.199", DNS: model.Tags{"2001:DB8::35", "", "9.9.9.9", "9.9.9.9"}}
	if err := normPrefix(&in); err != nil {
		t.Fatal(err)
	}
	if in.CIDR != "10.0.0.0/24" || in.Gateway != "10.0.0.1" || len(in.DNS) != 2 || in.DNS[0] != "2001:db8::35" {
		t.Fatalf("%+v", in)
	}
	for field, bad := range map[string]model.PrefixInput{
		"cidr":       {CIDR: "10.0.0.0"},
		"gateway":    {CIDR: "10.0.0.0/24", Gateway: "10.0.1.1"},
		"dhcp_start": {CIDR: "10.0.0.0/24", DHCPEnd: "10.0.0.9"},
		"dhcp_end":   {CIDR: "10.0.0.0/24", DHCPStart: "10.0.0.9", DHCPEnd: "10.0.0.8"},
		"dns":        {CIDR: "10.0.0.0/24", DNS: model.Tags{"resolver"}},
	} {
		var fe *FieldError
		if err := normPrefix(&bad); !errors.As(err, &fe) || fe.Field != field {
			t.Errorf("%+v: %v, want an error at %s", bad, err, field)
		}
	}
}

// Two devices at an address clash, and so do a device and an address set aside for something else.
// The same device twice does not, nor does a reservation that names the device that has it, nor the
// network's gateway.
func TestConflicting(t *testing.T) {
	host := func(id int64, name string) AddressUser {
		return AddressUser{Kind: "host", DeviceID: id, DeviceName: name}
	}
	reserved := func(name string, id int64, device string) AddressUser {
		return AddressUser{Kind: "reserved", Name: name, DeviceID: id, DeviceName: device}
	}
	gateway := AddressUser{Kind: "gateway", Name: "Hosts"}
	for name, c := range map[string]struct {
		uses []AddressUser
		want bool
	}{
		"one device, recorded and seen":        {[]AddressUser{host(1, "cn01"), {Kind: "seen", DeviceID: 1, DeviceName: "cn01"}}, false},
		"two devices":                          {[]AddressUser{host(1, "cn01"), host(2, "cn02")}, true},
		"set aside, not used":                  {[]AddressUser{reserved("VIP", 0, "")}, false},
		"set aside without a name, then used":  {[]AddressUser{reserved("", 0, ""), host(1, "cn01")}, true},
		"set aside for another thing":          {[]AddressUser{reserved("VIP", 0, ""), host(1, "cn01")}, true},
		"set aside under the device's name":    {[]AddressUser{reserved("CN01 ", 0, ""), host(1, "cn01")}, false},
		"set aside for the device that has it": {[]AddressUser{reserved("x", 1, "cn01"), host(1, "cn01")}, false},
		"set aside for another device":         {[]AddressUser{reserved("x", 2, "cn02"), host(1, "cn01")}, true},
		"the gateway is a device here":         {[]AddressUser{gateway, host(1, "fw01")}, false},
		"the gateway is also set aside":        {[]AddressUser{gateway, reserved("Gateway", 0, "")}, false},
	} {
		if got := Conflicting(c.uses); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

// The address to offer is one nothing has, not the network's own or its broadcast, and not one
// the DHCP server would hand out.
func TestFirstFree(t *testing.T) {
	used := func(a ...string) map[string][]AddressUser {
		m := map[string][]AddressUser{}
		for _, x := range a {
			m[x] = []AddressUser{{Kind: "host"}}
		}
		return m
	}
	prefix := func(cidr, from, to string) *model.Prefix {
		return &model.Prefix{PrefixInput: model.PrefixInput{CIDR: cidr, DHCPStart: from, DHCPEnd: to}}
	}
	for name, c := range map[string]struct {
		p    *model.Prefix
		used map[string][]AddressUser
		want string
	}{
		"past the network's own":        {prefix("10.0.0.0/24", "", ""), used(), "10.0.0.1"},
		"past the used ones":            {prefix("10.0.0.0/24", "", ""), used("10.0.0.1", "10.0.0.2", "10.0.0.4"), "10.0.0.3"},
		"past the DHCP range":           {prefix("10.0.0.0/24", "10.0.0.2", "10.0.0.200"), used("10.0.0.1"), "10.0.0.201"},
		"none but the broadcast":        {prefix("10.0.0.0/30", "", ""), used("10.0.0.1", "10.0.0.2"), ""},
		"the DHCP range to the end":     {prefix("10.0.0.0/29", "10.0.0.2", "10.0.0.7"), used("10.0.0.1"), ""},
		"a point-to-point link":         {prefix("10.0.0.0/31", "", ""), used("10.0.0.0"), "10.0.0.1"},
		"IPv6":                          {prefix("fd00::/64", "", ""), used("fd00::1"), "fd00::2"},
		"a huge DHCP range in IPv6":     {prefix("fd00::/64", "fd00::1", "fd00::ffff:ffff"), used(), "fd00::1:0:0"},
		"the end of the address space":  {prefix("255.255.255.252/30", "", ""), used("255.255.255.253", "255.255.255.254"), ""},
		"the last address of all, IPv6": {prefix("ffff:ffff:ffff:ffff:ffff:ffff:ffff:fffe/127", "", ""), used("ffff:ffff:ffff:ffff:ffff:ffff:ffff:fffe"), "ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"},
	} {
		if got := FirstFree(c.p, c.used); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// Two hosts that run Docker both have 172.17.0.1 on docker0, which is no clash of the plan; a
// bridge someone made for the machines has an address that is.
func TestHostOnlyInterfaces(t *testing.T) {
	for name, want := range map[string]bool{
		"docker0": true, "br-0a1b2c3d4e5f": true, "virbr0": true, "cni0": true, "flannel.1": true, "cali0123456789a": true,
		"nodelocaldns": true, "kube-ipvs0": true, "podman1": true,
		"br0": false, "br-mgmt": false, "bond0": false, "eth0": false, "vlan100": false, "docker-net": false,
	} {
		if got := hostOnly.MatchString(name); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	s := open(t)
	ctx := context.Background()
	write(t, s, func(tx *sql.Tx) error {
		for _, n := range []string{"cn01", "cn02"} {
			in := device(n)
			id, err := s.CreateDevice(ctx, tx, &in, false)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO observed_addresses (device_id, interface, address, mac, source) VALUES (?, 'docker0', '172.17.0.1', '', 'ssh'), (?, 'eth0', ?, '', 'ssh')`,
				id, id, "10.0.0."+itoa(int(id))); err != nil {
				return err
			}
		}
		_, err := s.CreatePrefix(ctx, tx, &model.PrefixInput{CIDR: "10.0.0.0/24", Gateway: "10.0.0.254"})
		return err
	})
	used, err := AddressesInUse(ctx, s.Read())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := used["172.17.0.1"]; ok || len(used) != 3 {
		t.Fatalf("in use: %v", used)
	}
	if g := used["10.0.0.254"]; len(g) != 1 || g[0].Kind != "gateway" {
		t.Fatalf("gateway: %v", g)
	}
}

// What a network's page asks for: a part of the addresses in address order, found by the address
// or by who has it, or the conflicts alone; and the reservations that no network shows.
func TestAddressesInAndOutside(t *testing.T) {
	p := &model.Prefix{PrefixInput: model.PrefixInput{CIDR: "10.0.0.0/24", DHCPStart: "10.0.0.20", DHCPEnd: "10.0.0.30"}}
	all := map[string][]AddressUser{
		"10.0.0.10": {{Kind: "host", DeviceID: 1, DeviceName: "cn01"}},
		"10.0.0.9":  {{Kind: "host", DeviceID: 2, DeviceName: "CN02"}, {Kind: "host", DeviceID: 1, DeviceName: "cn01"}},
		"10.0.0.25": {{Kind: "reserved", Name: "Printer"}},
		"10.0.1.1":  {{Kind: "host", DeviceID: 3, DeviceName: "cn03"}},
	}
	addrs := func(q string, clashing bool) string {
		s := ""
		for _, u := range AddressesIn(p, all, q, clashing) {
			s += u.Address + " "
		}
		return s
	}
	for _, c := range []struct {
		q        string
		clashing bool
		want     string
	}{
		{"", false, "10.0.0.9 10.0.0.10 10.0.0.25 "},
		{"cn02", false, "10.0.0.9 "},
		{"print", false, "10.0.0.25 "},
		{"0.0.10", false, "10.0.0.10 "},
		{"", true, "10.0.0.9 "},
	} {
		if got := addrs(c.q, c.clashing); got != c.want {
			t.Errorf("%q %v: %q, want %q", c.q, c.clashing, got, c.want)
		}
	}
	if u := AddressesIn(p, all, "print", false); !u[0].DHCP {
		t.Error("an address of the DHCP range does not say so")
	}
	rs := []model.IPReservation{{IPReservationInput: model.IPReservationInput{Address: "10.0.0.5"}}, {IPReservationInput: model.IPReservationInput{Address: "192.0.2.5"}}}
	if out := Outside([]model.Prefix{*p}, rs); len(out) != 1 || out[0].Address != "192.0.2.5" {
		t.Errorf("outside: %v", out)
	}
}
