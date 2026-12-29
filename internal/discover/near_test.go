package discover

import (
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestNear(t *testing.T) {
	at := func(name, kind string, addrs ...string) link {
		l := link{name: name, kind: kind}
		for _, a := range addrs {
			l.addrs = append(l.addrs, netip.MustParsePrefix(a))
		}
		return l
	}
	for _, c := range []struct {
		what  string
		links []link
		want  []string
	}{
		{"a host with two cards, a VLAN and a bridge of its own", []link{
			at("eno1", "", "10.20.4.17/24", "fe80::1/64"), at("eno2", "", "10.9.0.5/22"), at("bond0.40", "vlan", "192.168.40.2/25"), at("br0", "bridge", "172.20.1.1/24"),
		}, []string{"10.9.0.0/22", "10.20.4.0/24", "172.20.1.0/24", "192.168.40.0/25"}},
		{"a network too large to look through is the part around the server", []link{at("eth0", "", "10.20.4.17/8"), at("eth1", "", "10.20.4.18/16")}, []string{"10.20.4.0/24"}},
		{"what containers, machines and tunnels made is left out", []link{
			at("docker0", "bridge", "172.17.0.1/16"), at("br-0a1b2c3d4e5f", "bridge", "172.18.0.1/16"), at("virbr0", "bridge", "192.168.122.1/24"), at("tun0", "", "10.8.0.2/24"), at("cni0", "bridge", "10.244.0.1/24"),
			at("incusbr0", "bridge", "10.7.1.1/24"), at("cbr0", "bridge", "10.244.1.1/24"), at("vmnet8", "", "192.168.88.1/24"), at("vboxnet0", "", "192.168.56.1/24"), at("ovn-k8s-mp0", "", "10.128.0.2/23"), at("antrea-gw0", "", "10.10.1.1/24"),
		}, nil},
		{"a container with a network of its own", []link{at("eth0", "veth", "172.17.0.2/16")}, nil},
		{"public addresses, a single one and a pair", []link{at("eth0", "", "203.0.113.7/24", "10.0.0.1/32", "10.0.0.4/31")}, nil},
	} {
		if got := near(c.links, false); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, not %v", c.what, got, c.want)
		}
	}
	// One that runs a whole system has its card on the network of the machines, and the containers in it are left out.
	if got := near([]link{at("eth0", "veth", "192.168.1.40/24"), at("docker0", "bridge", "172.17.0.1/16")}, true); !slices.Equal(got, []string{"192.168.1.0/24"}) {
		t.Errorf("a container of a system: %v", got)
	}
}

func TestKindOf(t *testing.T) {
	for _, c := range []struct{ uevent, index, link, want string }{
		{"INTERFACE=eno1\nIFINDEX=2\n", "2", "2", ""},
		{"INTERFACE=eth0\nIFINDEX=2\n", "2", "41", "veth"},
		{"DEVTYPE=vlan\nINTERFACE=bond0.40\nIFINDEX=9\n", "9", "4", "vlan"},
	} {
		dir := t.TempDir()
		for name, text := range map[string]string{"uevent": c.uevent, "ifindex": c.index + "\n", "iflink": c.link + "\n"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if got := kindOf(dir); got != c.want {
			t.Errorf("%q: %q, not %q", c.uevent, got, c.want)
		}
	}
}
