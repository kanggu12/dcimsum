package site

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

// here is the machine of these tests: 192.0.2.5 in 192.0.2.0/24, and 2001:db8::5.
func here() []netip.Prefix {
	return []netip.Prefix{netip.MustParsePrefix("127.0.0.1/8"), netip.MustParsePrefix("192.0.2.5/24"), netip.MustParsePrefix("10.0.0.1/8"), netip.MustParsePrefix("2001:db8::5/64")}
}

func policy(t *testing.T, allow ...string) *Policy {
	t.Helper()
	nets, err := ParseNetworks(allow)
	if err != nil {
		t.Fatal(err)
	}
	p := NewPolicy(nets)
	p.own = here
	return p
}

// Where a gateway goes and where it does not, whatever it is told to allow.
func TestCheck(t *testing.T) {
	all := []string{"0.0.0.0/0", "::/0"}
	for _, c := range []struct {
		allow []string
		to    string
		why   string
	}{
		{nil, "10.20.0.4", ""},
		{nil, "172.31.255.254", ""},
		{nil, "192.168.1.1", ""},
		{nil, "fd12::1", ""},
		{nil, "8.8.8.8", "private networks alone"},
		{nil, "172.32.0.1", "private networks alone"},
		{nil, "2001:db8::7", "private networks alone"},
		{[]string{"10.20.0.0/16"}, "10.20.255.1", ""},
		{[]string{"10.20.0.0/16"}, "10.21.0.1", "none of the networks"},
		{[]string{"10.20.0.0/16,192.0.2.7"}, "192.0.2.7", ""},
		{[]string{"10.20.0.0/16,192.0.2.7"}, "192.0.2.8", "none of the networks"},
		{[]string{"private", "203.0.113.0/24"}, "10.21.0.1", ""},
		{[]string{"private", "203.0.113.0/24"}, "fd12::1", ""},
		{[]string{"private,203.0.113.0/24"}, "203.0.113.4", ""},
		{[]string{"private"}, "203.0.113.4", "none of the networks"},
		{[]string{"private"}, "169.254.10.1", "link-local"},
		{all, "203.0.113.4", ""},
		{all, "2001:db8::7", ""},
		{all, "127.0.0.1", "the gateway itself"},
		{all, "127.8.8.8", "the gateway itself"},
		{all, "0.0.0.0", "the gateway itself"},
		{all, "0.1.2.3", "the gateway itself"},
		{all, "::", "the gateway itself"},
		{all, "::1", "the gateway itself"},
		{all, "192.0.2.5", "the gateway itself"},
		{all, "2001:db8::5", "the gateway itself"},
		{all, "169.254.10.1", "link-local"},
		{all, "169.254.169.254", "link-local"},
		{all, "fe80::1", "link-local"},
		{all, "fe80::1%eth0", "one link"},
		{all, "224.0.0.1", "one machine"},
		{all, "255.255.255.255", "one machine"},
		{all, "192.0.2.255", "one machine"},
		{all, "10.255.255.255", "one machine"},
		{all, "ff02::1", "one machine"},
		{all, "fd00:ec2::254", "credentials"},
		{all, "100.100.100.200", "credentials"},
		// Of the private networks that it goes to by itself, where Google's cloud has the metadata and Amazon's the
		// credentials of a pod.
		{nil, "fd20:ce::254", "credentials"},
		{nil, "fd00:ec2::23", "credentials"},
		// The same in the clothes of another family.
		{all, "::ffff:127.0.0.1", "the gateway itself"},
		{all, "::ffff:169.254.169.254", "link-local"},
		{all, "64:ff9b::7f00:1", "the gateway itself"},
		{all, "64:ff9b::a9fe:a9fe", "link-local"},
		{all, "2002:a9fe:a9fe::1", "link-local"},
		{all, "::127.0.0.1", "the gateway itself"},
		{all, "64:ff9b:1:7f00:0:100::", "the gateway itself"},
		{all, "64:ff9b:1:cb00:71:400::", ""},
		{all, "64:ff9b:1::cb00:7104", ""},
		{all, "64:ff9b:1::7f00:1", "the gateway itself"},
		{all, "64:ff9b:1:a9fe:a9:fe00::", "link-local"},
		{all, "2001:0:4136:e378:8000:63bf:80ff:fffe", "the gateway itself"},
		{nil, "::ffff:10.1.1.1", ""},
	} {
		err := policy(t, c.allow...).Check(netip.MustParseAddr(c.to))
		switch {
		case c.why == "" && err != nil:
			t.Errorf("%s with %v: %v", c.to, c.allow, err)
		case c.why != "" && (err == nil || !strings.Contains(err.Error(), c.why)):
			t.Errorf("%s with %v: %v, not %q", c.to, c.allow, err, c.why)
		}
	}
}

// It is where a name leads that is looked at, and that address is the one connected to.
func TestNames(t *testing.T) {
	p := policy(t)
	names := map[string][]string{
		"bmc.example":    {"fd12::9", "10.0.0.9"},
		"mixed.example":  {"203.0.113.9", "127.0.0.1", "10.0.0.9"},
		"itself.example": {"127.0.0.1", "10.0.0.1"},
	}
	asked := 0
	p.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		asked++
		var out []netip.Addr
		for _, a := range names[host] {
			out = append(out, netip.MustParseAddr(a))
		}
		if out == nil {
			return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		}
		return out, nil
	}
	find := func(host string, want ...string) {
		t.Helper()
		got, err := p.Find(t.Context(), host)
		var s []string
		for _, a := range got {
			s = append(s, a.String())
		}
		if err != nil || !slices.Equal(s, want) {
			t.Errorf("%s is %v: %v", host, s, err)
		}
	}
	find("bmc.example", "10.0.0.9", "fd12::9")
	find("mixed.example", "10.0.0.9")
	find("10.0.0.7", "10.0.0.7")
	if asked != 2 {
		t.Errorf("asked %d times", asked)
	}
	var denied *DeniedError
	for _, network := range []string{"tcp", "udp"} {
		if _, err := p.Dial(t.Context(), network, "itself.example:80"); !errors.As(err, &denied) {
			t.Errorf("a name for the gateway itself: %v", err)
		}
	}
	var dns *net.DNSError
	if _, err := p.Find(t.Context(), "nobody.example"); !errors.As(err, &dns) || !dns.IsNotFound {
		t.Errorf("%v", err)
	}
	for _, bad := range []string{"10.0.0.7", "10.0.0.7:0", "10.0.0.7:ssh", "10.0.0.7:70000"} {
		if _, err := p.Dial(t.Context(), "tcp", bad); err == nil {
			t.Errorf("connected to %s", bad)
		}
	}
}

func TestParseNetworks(t *testing.T) {
	got, err := ParseNetworks([]string{"10.20.3.4/16, 192.0.2.7", "2001:db8::/32"})
	if err != nil || len(got) != 3 || got[0].String() != "10.20.0.0/16" || got[1].String() != "192.0.2.7/32" {
		t.Errorf("%v %v", got, err)
	}
	for _, bad := range []string{"10.20.0.0/33", "example.com", "fe80::1%eth0", "::ffff:10.0.0.0/104", "10.20"} {
		if got, err := ParseNetworks([]string{bad}); err == nil {
			t.Errorf("%q is %v", bad, got)
		}
	}
}

// The words of a refusal are read by whoever sees the device, and the networks are for those who may set gateways up.
func TestRefusalNamesNoNetwork(t *testing.T) {
	err := policy(t, "10.44.0.0/16", "192.0.2.0/24").Check(netip.MustParseAddr("10.9.9.9"))
	if err == nil || strings.Contains(err.Error(), "10.44") || strings.Contains(err.Error(), "192.0.2") || !strings.Contains(err.Error(), "10.9.9.9") {
		t.Errorf("%v", err)
	}
}

// A machine that cannot tell its own addresses goes nowhere, as one of them may be asked for.
func TestOwnAddressesUnknown(t *testing.T) {
	p := policy(t)
	p.own = func() []netip.Prefix { return nil }
	if err := p.Check(netip.MustParseAddr("10.0.0.7")); err == nil || !strings.Contains(err.Error(), "its own addresses") {
		t.Errorf("%v", err)
	}
}
