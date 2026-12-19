package drift

import "strings"

// SamePort tells whether two names are one port, the short and the long form of a switch's port
// name alike: Eth1/1 is Ethernet1/1. It is what a recorded cable is compared with LLDP by, so a
// page that shows the two side by side joins them the same way.
func SamePort(a, b string) bool { return samePort(a, b) }

// HostKey is a name reduced to what one host is found by among many: its short name in small
// letters. It is empty for a name that says nothing, as a system that calls itself localhost.
func HostKey(s string) string {
	h := shortHost(s)
	if h == "localhost" || !known(strings.TrimSpace(s)) {
		return ""
	}
	return h
}
