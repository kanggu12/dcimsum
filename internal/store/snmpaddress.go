package store

import (
	"net"
	"net/netip"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// snmpPort is where agents listen.
const snmpPort = 161

// SNMPEndpoint takes a device's SNMP address apart: an IP address or a name, with :port when the
// agent listens on another port than the usual one. ok is false for what is neither.
func SNMPEndpoint(address string) (host string, port int, ok bool) {
	host, port = strings.TrimSpace(address), snmpPort
	if h, p, err := net.SplitHostPort(host); err == nil {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return "", 0, false
		}
		host, port = h, n
	} else {
		// An IPv6 address stands in brackets in front of a port, and may without one.
		host = strings.Trim(host, "[]")
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return host, port, model.CleanIP(host)
	}
	// A name: the characters resolvers take, and no colon, as "switch:" is a port left out.
	if host == "" || strings.ContainsFunc(host, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '.' && r != '_'
	}) {
		return "", 0, false
	}
	return host, port, true
}
