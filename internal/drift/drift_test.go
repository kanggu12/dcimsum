package drift

import (
	"reflect"
	"testing"
)

func TestIdentity(t *testing.T) {
	cases := []struct {
		name string
		r    Recorded
		o    Observed
		want []Item
	}{
		{"same serial in other case and with dashes",
			Recorded{Serial: "ab-12 cd"}, Observed{Serial: "AB12CD"}, nil},
		{"serials differ",
			Recorded{Serial: "J0001"}, Observed{Serial: "J0002"},
			[]Item{{"identity", "serial", "J0001", "J0002"}}},
		{"firmware placeholder is a gap, not a difference",
			Recorded{Serial: "J0001", Manufacturer: "Dell"}, Observed{Serial: "To Be Filled By O.E.M.", Manufacturer: "Default string"}, nil},
		{"nothing recorded is a gap",
			Recorded{}, Observed{Serial: "J0002", Manufacturer: "Dell Inc.", Model: "PowerEdge R650"}, nil},
		{"company suffixes and names of one company",
			Recorded{Manufacturer: "HPE", Model: "ProLiant DL380 Gen11"}, Observed{Manufacturer: "Hewlett Packard Enterprise", Model: "HPE ProLiant DL380 Gen11"}, nil},
		{"Dell Inc. and Dell",
			Recorded{Manufacturer: "Dell"}, Observed{Manufacturer: "Dell Inc."}, nil},
		{"another vendor",
			Recorded{Manufacturer: "Lenovo"}, Observed{Manufacturer: "Supermicro"},
			[]Item{{"identity", "manufacturer", "Lenovo", "Supermicro"}}},
		{"another model",
			Recorded{Model: "R650"}, Observed{Model: "PowerEdge R750"},
			[]Item{{"identity", "model", "R650", "PowerEdge R750"}}},
	}
	for _, c := range cases {
		if got := Compute(c.r, c.o); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestHostname(t *testing.T) {
	if got := Compute(Recorded{Hostname: "gpu01.example.net"}, Observed{Hostname: "gpu01"}); got != nil {
		t.Errorf("short and full name of one host: %+v", got)
	}
	if got := Compute(Recorded{Hostname: "gpu01"}, Observed{Hostname: "localhost", FQDN: "gpu01.cluster"}); got != nil {
		t.Errorf("the full name matches: %+v", got)
	}
	got := Compute(Recorded{Hostname: "gpu01"}, Observed{Hostname: "gpu02"})
	want := []Item{{"hostname", "hostname", "gpu01", "gpu02"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestAddress(t *testing.T) {
	o := Observed{SSHOK: true, Addresses: []string{"10.0.0.5/24", "fe80::1/64"}}
	if got := Compute(Recorded{HostIP: "10.0.0.5"}, o); got != nil {
		t.Errorf("address among the system's: %+v", got)
	}
	got := Compute(Recorded{HostIP: "192.0.2.9"}, o)
	if len(got) != 1 || got[0].Kind != "address" {
		t.Errorf("address not among the system's: %+v", got)
	}
	// After a failed run the list of addresses is not known, so nothing is said.
	if got := Compute(Recorded{HostIP: "192.0.2.9"}, Observed{Addresses: []string{"10.0.0.5/24"}}); got != nil {
		t.Errorf("failed run: %+v", got)
	}
}

func TestCables(t *testing.T) {
	r := Recorded{Cables: []Cable{
		{LocalPort: "eno1", PeerNames: []string{"leaf-01", "leaf-01.mgmt"}, PeerPort: "Ethernet1/7"},
		{LocalPort: "eno2", PeerNames: []string{"leaf-02"}, PeerPort: "Ethernet1/7"},
		{LocalPort: "ib0", PeerNames: []string{"ib-sw-01"}, PeerPort: "1"},
	}}
	o := Observed{SSHOK: true, Neighbors: []Neighbor{
		// The short form of the recorded port and the switch's full name: a match.
		{LocalPort: "eno1", SystemName: "leaf-01.mgmt.example.net", PortID: "Eth1/7"},
		// Another switch than recorded.
		{LocalPort: "eno2", SystemName: "leaf-03", PortID: "Ethernet1/7"},
		// A port with a neighbor and no cable recorded.
		{LocalPort: "eno3", SystemName: "leaf-04", PortID: "Ethernet1/9"},
	}}
	got := Compute(r, o)
	want := []Item{
		{"cable", "eno2", "leaf-02 Ethernet1/7", "leaf-03 Ethernet1/7"},
		{"neighbor", "eno3", "", "leaf-04 Ethernet1/9"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestSamePort(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"Ethernet1/1", "Eth1/1", true},
		{"Eth1/1", "ethernet1/1", true},
		{"GigabitEthernet1/0/1", "Gi1/0/1", true},
		{"Ethernet1/1", "Ethernet1/10", false},
		{"swp1", "swp1", true},
		{"swp1", "swp2", false},
	} {
		if got := samePort(c.a, c.b); got != c.want {
			t.Errorf("samePort(%q, %q) = %v", c.a, c.b, got)
		}
	}
}
