package store

import (
	"fmt"
	"testing"
)

// TestSNMPEndpoint takes what people write as an address apart, and refuses what is none.
func TestSNMPEndpoint(t *testing.T) {
	for in, want := range map[string]string{
		"192.0.2.1":           "192.0.2.1 161",
		" 192.0.2.1:1161 ":    "192.0.2.1 1161",
		"2001:db8::1":         "2001:db8::1 161",
		"[2001:db8::1]":       "2001:db8::1 161",
		"[2001:db8::1]:1161":  "2001:db8::1 1161",
		"leaf-01.example.net": "leaf-01.example.net 161",
		"leaf_01:1161":        "leaf_01 1161",
		"":                    "",
		"not an address!":     "",
		"192.0.2.1:":          "",
		"192.0.2.1:0":         "",
		"192.0.2.1:70000":     "",
		"192.0.2.1:snmp":      "",
		"udp://192.0.2.1":     "",
	} {
		got := ""
		if host, port, ok := SNMPEndpoint(in); ok {
			got = fmt.Sprint(host, " ", port)
		}
		if got != want {
			t.Errorf("%q is %q, want %q", in, got, want)
		}
	}
}
