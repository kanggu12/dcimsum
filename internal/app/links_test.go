package app

import (
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/config"
)

// ips is a list of addresses.
func ips(list ...string) []netip.Addr {
	var out []netip.Addr
	for _, s := range list {
		out = append(out, netip.MustParseAddr(s))
	}
	return out
}

// The addresses to print are those another machine reaches this one at: not the networks of its
// containers and virtual machines, not more than three, and an IPv6 one among many of IPv4.
func TestPickAddresses(t *testing.T) {
	for _, c := range []struct {
		name   string
		ifaces []iface
		want   []netip.Addr
	}{
		{"a server as most are", []iface{
			{name: "docker0", bridge: true, addrs: ips("172.17.0.1")},
			{name: "eth0", wayOut: true, addrs: ips("192.0.2.10", "2001:db8::10", "fe80::1")},
			{name: "br-0a1b2c3d4e5f", bridge: true, addrs: ips("172.18.0.1")},
			{name: "veth12ab34c", addrs: ips("169.254.10.1")},
		}, ips("192.0.2.10", "2001:db8::10")},
		{"a host of virtual machines, whose own address is on the bridge", []iface{
			{name: "eno1"},
			{name: "br0", bridge: true, wayOut: true, addrs: ips("192.0.2.20")},
			{name: "virbr0", bridge: true, addrs: ips("192.168.122.1")},
		}, ips("192.0.2.20")},
		{"the way out first, then the rest", []iface{
			{name: "eth0", addrs: ips("198.51.100.1")},
			{name: "eth1", wayOut: true, addrs: ips("192.0.2.10")},
		}, ips("192.0.2.10", "198.51.100.1")},
		{"many addresses", []iface{
			{name: "eth0", wayOut: true, addrs: ips("192.0.2.1", "192.0.2.2", "192.0.2.3", "192.0.2.4", "2001:db8::1", "2001:db8::2")},
		}, ips("192.0.2.1", "2001:db8::1", "192.0.2.2")},
		{"a network with no way out", []iface{
			{name: "eth0", addrs: ips("2001:db8::1", "192.0.2.1")},
			{name: "br1", bridge: true, addrs: ips("203.0.113.1")},
		}, ips("192.0.2.1", "2001:db8::1")},
		{"none", []iface{{name: "eth0", wayOut: true, addrs: ips("fe80::1", "169.254.1.1")}}, nil},
	} {
		if got := pickAddresses(c.ifaces); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// The machine's addresses are printed only when a browser elsewhere gets an answer there.
func TestAddresses(t *testing.T) {
	machine := func() []netip.Addr { return ips("192.0.2.10", "2001:db8::10") }
	for _, c := range []struct {
		name      string
		c         config.Config
		container bool
		here      string
		elsewhere []string
	}{
		{"on every address", config.Config{Listen: ":8740"}, false, "http://localhost:8740", []string{"http://192.0.2.10:8740", "http://[2001:db8::10]:8740"}},
		{"on every address, said as 0.0.0.0", config.Config{Listen: "0.0.0.0:8740"}, false, "http://localhost:8740", []string{"http://192.0.2.10:8740", "http://[2001:db8::10]:8740"}},
		{"with a certificate", config.Config{Listen: "[::]:8740", TLSCert: "c", TLSKey: "k"}, false, "https://localhost:8740", []string{"https://192.0.2.10:8740", "https://[2001:db8::10]:8740"}},
		{"on this machine alone", config.Config{Listen: "127.0.0.1:8740"}, false, "http://127.0.0.1:8740", nil},
		{"on one address", config.Config{Listen: "192.0.2.10:8740"}, false, "http://192.0.2.10:8740", nil},
		{"with a public address", config.Config{Listen: ":8740", PublicURL: "https://dcim.example.com"}, false, "https://dcim.example.com", nil},
		{"in a container", config.Config{Listen: ":8740"}, true, "http://localhost:8740", nil},
	} {
		here, elsewhere := addresses(&c.c, "8740", c.container, machine)
		if here != c.here || !slices.Equal(elsewhere, c.elsewhere) {
			t.Errorf("%s: %s and %q, want %s and %q", c.name, here, elsewhere, c.here, c.elsewhere)
		}
	}
}

// What the first start prints, as docs/install.md shows it.
func TestSetupLinksAsTheDocsShowThem(t *testing.T) {
	var out strings.Builder
	writeSetupLinks(&out, "http://localhost:8740", []string{"http://192.0.2.10:8740"}, "k7m2-x9qd-4hrt-0bvn-c3ws", "/var/lib/dcimsum/setup-code", "dcimsum setup")
	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "install.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(doc), "```text"+out.String()[:len(out.String())-1]+"```") {
		t.Errorf("docs/install.md does not have this:\n%s", out.String())
	}
	// On one address there is nothing else to open.
	out.Reset()
	writeSetupLinks(&out, "http://127.0.0.1:8740", nil, "x", "f", "c")
	if strings.Contains(out.String(), "another machine") {
		t.Errorf("%s", out.String())
	}
}

// The command that sets the server up without a browser finds this server, wherever it is.
func TestSetupFlags(t *testing.T) {
	own := config.DefaultData()
	for _, c := range []struct {
		name      string
		c         config.Config
		port      string
		container string
		want      []string
	}{
		{"as started with nothing", config.Config{Data: own, Listen: ":8740"}, "8740", "", []string{"setup"}},
		{"on another port", config.Config{Data: own, Listen: ":8741"}, "8741", "", []string{"setup", "--server", "http://127.0.0.1:8741"}},
		{"on another address and folder", config.Config{Data: "/srv/x", Listen: "192.0.2.10:8740"}, "8740", "", []string{"setup", "--data", "/srv/x", "--server", "http://192.0.2.10:8740"}},
		{"with a certificate", config.Config{Data: own, Listen: ":443", TLSCert: "c", PublicURL: "https://dcim.example.com"}, "443", "", []string{"setup", "--server", "https://dcim.example.com"}},
		// The proxy in front is not needed on the machine itself.
		{"behind a proxy", config.Config{Data: own, Listen: "127.0.0.1:8740", PublicURL: "https://dcim.example.com"}, "8740", "", []string{"setup"}},
		{"in the image", config.Config{Data: "/data", Listen: ":8740"}, "8740", "/data", []string{"setup"}},
	} {
		t.Setenv("DCIMSUM_DATA", c.container)
		if got := setupFlags(&c.c, c.port, c.container != ""); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// The machine the test runs on has its files read without a fault, whatever it has in them.
func TestMachineAddressesHere(t *testing.T) {
	for _, a := range MachineAddresses() {
		if !a.IsGlobalUnicast() {
			t.Errorf("%v is no address for another machine", a)
		}
	}
}
