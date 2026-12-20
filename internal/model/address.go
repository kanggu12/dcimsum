package model

import (
	"net/netip"
	"strings"
	"unicode"
)

// CleanHost tells whether s is an IP address or a host's name with nothing in it that a file or a
// command line could take for more than that. Go's netip takes any bytes after the % of an IPv6
// address, line ends too: written into an ssh_config, what came after one was a line of its own.
func CleanHost(s string) bool {
	if a, err := netip.ParseAddr(s); err == nil {
		return cleanZone(a.Zone())
	}
	if s == "" || s[0] == '-' {
		return false
	}
	// Letters of any script, as a name can be written in one; the resolver has the last word.
	return !strings.ContainsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '.' && r != '_'
	})
}

// CleanIP is CleanHost for where only an address will do.
func CleanIP(s string) bool {
	a, err := netip.ParseAddr(s)
	return err == nil && cleanZone(a.Zone())
}

// cleanZone is whether a zone is the name or the number of a network interface, or none.
func cleanZone(z string) bool {
	return len(z) <= 64 && !strings.ContainsFunc(z, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '.' && r != '_'
	})
}
