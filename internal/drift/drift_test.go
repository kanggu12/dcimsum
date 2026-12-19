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
		{"eth0", "ETH 0", true},
		{"Po10", "port-channel10", true},
		{"te1/1", "TenGigabitEthernet1/1", true},
		// Not a short form: another kind of port that only starts with the same letters.
		{"team0", "tengigabitethernetam0", false},
	} {
		if got := samePort(c.a, c.b); got != c.want {
			t.Errorf("samePort(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

// A switch on record under another name than it gives itself is the same switch when its chassis
// says so, and a port's other neighbor, passed on by a switch between, is no difference.
func TestCablePeers(t *testing.T) {
	r := Recorded{Cables: []Cable{
		{LocalPort: "eno1", PeerNames: []string{"A01 U42"}, PeerID: 7, PeerPort: "Ethernet1/7"},
		{LocalPort: "eno2", PeerNames: []string{"leaf-02"}, PeerID: 8, PeerPort: "Ethernet1/7"},
	}}
	o := Observed{SSHOK: true, Neighbors: []Neighbor{
		{LocalPort: "eno1", SystemName: "leaf-01", PeerID: 7, PortID: "Ethernet1/7"},
		{LocalPort: "eno2", SystemName: "leaf-02", PortID: "Ethernet1/7"},
		{LocalPort: "eno2", SystemName: "phone", PortID: "1"},
	}}
	if got := Compute(r, o); got != nil {
		t.Errorf("got %+v", got)
	}
	// Another port of the right switch is still a difference, by name or by chassis.
	o.Neighbors[0].PortID = "Ethernet1/8"
	if got := Compute(r, o); len(got) != 1 || got[0].Observed != "leaf-01 Ethernet1/8" {
		t.Errorf("got %+v", got)
	}
}

func TestPeerPort(t *testing.T) {
	for _, c := range []struct {
		id, descr, want string
	}{
		{"Ethernet1/7", "to cn01", "Ethernet1/7"},
		// A Linux host gives its port's hardware address, and the interface as the description.
		{"aa:bb:cc:00:11:22", "eth0", "eth0"},
		{"aa:bb:cc:00:11:22", "", "aa:bb:cc:00:11:22"},
		{"", "eth0", "eth0"},
	} {
		if got := PeerPort(Neighbor{PortID: c.id, PortDescr: c.descr}); got != c.want {
			t.Errorf("%q %q: %q, want %q", c.id, c.descr, got, c.want)
		}
	}
}

func TestSameHost(t *testing.T) {
	for _, c := range []struct {
		name, seen string
		want       bool
	}{
		{"leaf-01", "leaf-01.example.net", true},
		{"Leaf-01.example.net", "leaf-01", true},
		{"leaf-01.a.net", "leaf-01.b.net", false},
		{"leaf-01", "localhost", false},
		{"leaf-01", "", false},
	} {
		if got := SameHost(c.name, c.seen); got != c.want {
			t.Errorf("%q %q: %v", c.name, c.seen, got)
		}
	}
}
