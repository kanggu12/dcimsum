// Package discover looks around the network for machines, for someone who has just installed
// dcimsum and has their servers nowhere but on the network: it knocks on the addresses it is
// given, says what answered, which answers are one machine and which machines are recorded
// already, and helps to record the rest.
package discover

import (
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"unicode"
)

// MaxAddresses is the most addresses one scan looks at: a /20. Anything larger is a typing
// mistake more often than a network full of servers, and takes the better part of an hour.
const MaxAddresses = 4096

// MaxThrough is the most through jump hosts. An address that does not answer keeps a connection
// of the last host's sshd open for two minutes after the scan has given up on it, and sshd has
// 1024 files open at most.
const MaxThrough = 1024

// target is an address to look at, and the name it was asked for by; a name has no address yet.
type target struct {
	addr netip.Addr
	name string
}

// Codes of what is wrong with the targets, for the API.
const (
	BadTarget    = "bad_target"
	TooMany      = "too_many_addresses"
	NothingAsked = "required"
)

// TargetError is a fault in the targets as a person wrote them.
type TargetError struct {
	Code   string
	Detail string
}

func (e *TargetError) Error() string { return e.Detail }

// hostName is a name DNS could have: labels of letters, digits and hyphens. Underscores are in
// many a site's names though DNS has none.
var hostName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9_-]{0,62}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9_-]{0,62}[A-Za-z0-9])?)*\.?$`)

// parse reads the targets: networks, ranges, addresses and names, apart by spaces, commas,
// semicolons or new lines. Each address comes once, in the order it was written. limit is the
// most there may be.
func parse(text string, limit int) ([]target, error) {
	// "192.0.2.10 - 192.0.2.40" is one range, however it is spaced.
	text = regexp.MustCompile(`\s*[-\x{2013}~]\s*`).ReplaceAllStringFunc(text, func(m string) string {
		if strings.TrimSpace(m) == "-" && strings.TrimFunc(m, unicode.IsSpace) == m {
			return m
		}
		return "-"
	})
	var out []target
	seen := map[string]bool{}
	add := func(t target) error {
		key := t.name
		if t.addr.IsValid() {
			key = t.addr.String()
		}
		if seen[key] {
			return nil
		}
		if len(out) >= limit {
			return &TargetError{TooMany, fmt.Sprintf("that is more than %d addresses, the most one scan looks at", limit)}
		}
		seen[key] = true
		out = append(out, t)
		return nil
	}
	words := strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || r == ',' || r == ';' })
	for _, w := range words {
		var err error
		switch {
		case strings.Contains(w, "/"):
			err = network(w, limit, add)
		case isRange(w):
			err = span(w, limit, add)
		default:
			if a, perr := netip.ParseAddr(w); perr == nil {
				if err = usable(a, w); err == nil {
					err = add(target{addr: a.Unmap()})
				}
				break
			}
			// Digits and dots alone are an address with a mistake in it, not a name.
			if !hostName.MatchString(w) || len(w) > 253 || strings.Trim(w, "0123456789.") == "" {
				err = bad(w)
				break
			}
			err = add(target{name: strings.ToLower(strings.TrimSuffix(w, "."))})
		}
		if err != nil {
			return nil, err
		}
	}
	if len(out) == 0 {
		return nil, &TargetError{NothingAsked, "name the addresses to look at"}
	}
	return out, nil
}

// bad is the error for a word that is nothing to look at.
func bad(word string) error {
	if len(word) > 60 {
		word = word[:60] + "..."
	}
	return &TargetError{BadTarget, word}
}

// usable refuses the addresses that no one machine has: those of groups, of everyone and of
// nobody. Asked for one at a time they would be a mistake; a range over them one by another.
func usable(a netip.Addr, word string) error {
	if a.IsMulticast() || a.IsUnspecified() || a == netip.AddrFrom4([4]byte{255, 255, 255, 255}) || a.Zone() != "" {
		return bad(word)
	}
	return nil
}

// network adds the hosts of a network. The first and the last address of an IPv4 network are
// the network itself and everyone in it, which are left out of any but the smallest.
func network(w string, limit int, add func(target) error) error {
	p, err := netip.ParsePrefix(w)
	if err != nil {
		return bad(w)
	}
	p = p.Masked()
	if err := usable(p.Addr(), w); err != nil && p.Bits() != 0 {
		return err
	}
	host := p.Addr().BitLen() - p.Bits()
	// Told by its size before any address is made: a /0 would not end.
	if host > 30 || 1<<host > limit+2 {
		return &TargetError{TooMany, fmt.Sprintf("%s is more than %d addresses, the most one scan looks at", w, limit)}
	}
	n := 1 << host
	a := p.Addr()
	for i := range n {
		edge := a.Is4() && host >= 2 && (i == 0 || i == n-1)
		if !edge {
			if err := add(target{addr: a}); err != nil {
				return err
			}
		}
		a = a.Next()
	}
	return nil
}

// isRange tells a range from a name with a hyphen in it: a range starts with an address.
func isRange(w string) bool {
	first, _, ok := strings.Cut(w, "-")
	if !ok {
		return false
	}
	_, err := netip.ParseAddr(first)
	return err == nil
}

// span adds a range: 192.0.2.10-192.0.2.40, or 192.0.2.10-40 for the last part alone.
func span(w string, limit int, add func(target) error) error {
	first, last, _ := strings.Cut(w, "-")
	from, err := netip.ParseAddr(first)
	if err != nil {
		return bad(w)
	}
	to, err := netip.ParseAddr(last)
	if err != nil {
		// Only the last part, as people write a range within a network.
		cut := strings.LastIndexAny(first, ".:")
		if to, err = netip.ParseAddr(first[:cut+1] + last); err != nil {
			return bad(w)
		}
	}
	from, to = from.Unmap(), to.Unmap()
	if from.BitLen() != to.BitLen() || to.Less(from) || usable(from, w) != nil || usable(to, w) != nil {
		return bad(w)
	}
	n := 0
	for a := from; ; a = a.Next() {
		if n++; n > limit {
			return &TargetError{TooMany, fmt.Sprintf("%s is more than %d addresses, the most one scan looks at", w, limit)}
		}
		if err := add(target{addr: a}); err != nil {
			return err
		}
		if a == to {
			return nil
		}
	}
}
