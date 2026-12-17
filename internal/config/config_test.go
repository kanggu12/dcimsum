package config

import (
	"io"
	"strings"
	"testing"
)

func TestFlagsWinOverEnvironment(t *testing.T) {
	c, err := Parse([]string{"--listen", "127.0.0.1:9000"}, []string{"DCIMSUM_LISTEN=:1", "DCIMSUM_DATA=/srv/d", "PATH=/bin"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:9000" || c.Data != "/srv/d" {
		t.Fatalf("%+v", c)
	}
}

func TestUnknownIsRefused(t *testing.T) {
	// A typo in a variable name stops the start instead of being ignored.
	_, err := Parse(nil, []string{"DCIMSUM_PUBLIC_ULR=https://x"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "DCIMSUM_PUBLIC_ULR") {
		t.Fatalf("got %v", err)
	}
	if _, err := Parse([]string{"--lisen", ":1"}, nil, io.Discard); err == nil {
		t.Fatal("an unknown flag was accepted")
	}
}

func TestChecks(t *testing.T) {
	for _, args := range [][]string{
		{"--public-url", "dcim.example.com"},
		{"--public-url", "https://x.example/sub"},
		{"--trusted-proxies", "10.0.0.0/33"},
		{"--tls-cert", "a.pem"},
		{"--log-format", "xml"},
	} {
		if _, err := Parse(args, nil, io.Discard); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
	c, err := Parse([]string{"--trusted-proxies", "10.0.0.1, 192.168.0.0/16", "--public-url", "https://dcim.example.com/"}, nil, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.TrustedProxies) != 2 || c.TrustedProxies[0].String() != "10.0.0.1/32" || c.PublicURL != "https://dcim.example.com" {
		t.Fatalf("%+v", c)
	}
}
