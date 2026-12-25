package outbound

import (
	"net/netip"
	"net/url"
	"testing"
)

// Which addresses are open.
func TestClosedAddresses(t *testing.T) {
	for ip, open := range map[string]bool{
		"192.0.2.7": true, "10.1.2.3": true, "172.16.0.9": true, "192.168.1.1": true, "fd00::7": true, "2001:db8::1": true,
		"127.0.0.1": false, "127.9.9.9": false, "::1": false, "0.0.0.0": false, "0.1.2.3": false, "::": false, "::ffff:127.0.0.1": false,
		"169.254.169.254": false, "169.254.0.1": false, "fe80::1": false, "fe80::1%eth0": false, "::ffff:169.254.169.254": false, "64:ff9b::a9fe:a9fe": false, "64:ff9b::7f00:1": false,
		"fd00:ec2::254": false, "fd00:ec2::23": false, "fd20:ce::254": false, "100.100.100.200": false, "168.63.129.16": false, "224.0.0.1": false, "255.255.255.255": false, "ff02::1": false,
	} {
		if err := checkIP(netip.MustParseAddr(ip), false); (err == nil) != open {
			t.Errorf("%s: %v", ip, err)
		}
	}
	// The host itself can be opened, link-local not.
	if err := checkIP(netip.MustParseAddr("127.0.0.1"), true); err != nil {
		t.Error(err)
	}
	if err := checkIP(netip.MustParseAddr("169.254.169.254"), true); err == nil {
		t.Error("link-local is open")
	}
	for address, ok := range map[string]bool{
		"https://hooks.example/x": true, "http://10.0.0.5:8065/hooks/x": true, "http://localhost/x": false, "http://LOCALHOST.:80/x": false,
		"http://[::1]/x": false, "http://127.0.0.1/x": false, "file:///etc/passwd": false, "https:///x": false,
	} {
		if _, err := CheckURL(address, false); (err == nil) != ok {
			t.Errorf("%s: %v", address, err)
		}
	}
}

// A proxy named when the server was started takes the connection, also from this host.
func TestThroughAProxy(t *testing.T) {
	if got := hostPort(&url.URL{Scheme: "http", Host: "proxy.example"}); got != "proxy.example:80" {
		t.Error(got)
	}
	if got := hostPort(&url.URL{Scheme: "http", Host: "proxy.example:3128"}); got != "proxy.example:3128" {
		t.Error(got)
	}
}
