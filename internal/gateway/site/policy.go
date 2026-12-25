// Package site is the program at the other end of a gateway: it runs in another site or a management network, connects
// outwards to dcimsum, and opens the connections to the devices there for it. It makes the readings that go back and
// forth too often for a long line, and goes on reading while the line is cut (package gateway says what goes over it).
package site

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/outbound"
)

// Policy is where a gateway goes: to the networks that it was started with, or to private ones, and in no case to
// itself, to link-local addresses or to those where a cloud keeps the credentials of a machine. Whoever takes over the
// server gets no further than that, and it is said here, where the server has no word in it.
type Policy struct {
	allow []netip.Prefix
	given bool

	// lookup and own are the resolver and the addresses of this machine; tests give others.
	lookup func(ctx context.Context, host string) ([]netip.Addr, error)
	own    func() []netip.Prefix
	// lets has a test connect to its devices on this machine.
	lets func(ip netip.Addr) bool

	mu    sync.Mutex
	mine  []netip.Prefix
	since time.Time
}

// private are the networks that a gateway goes to when it is told none (RFC 1918 and RFC 4193).
var private = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12"), netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("fc00::/7"),
}

// ownKept is how long the addresses of this machine are taken for the same.
const ownKept = 5 * time.Second

// NewPolicy goes to some networks, or to the private ones with none.
func NewPolicy(allow []netip.Prefix) *Policy {
	p := &Policy{allow: allow, given: len(allow) > 0, own: interfaces,
		lookup: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}}
	if !p.given {
		p.allow = private
	}
	return p
}

// ParseNetworks reads networks as they are written behind --allow: 10.20.0.0/16, an address alone, or the word private for
// those that a gateway goes to when it is told none.
func ParseNetworks(list []string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, one := range list {
		for _, s := range strings.FieldsFunc(one, func(r rune) bool { return r == ',' || r == ' ' }) {
			if s == "private" {
				out = append(out, private...)
				continue
			}
			p, err := netip.ParsePrefix(s)
			if err != nil {
				a, aerr := netip.ParseAddr(s)
				if aerr != nil || a.Zone() != "" {
					return nil, fmt.Errorf("%q is not a network like 10.20.0.0/16, an address, or private for the private ones", s)
				}
				p = netip.PrefixFrom(a, a.BitLen())
			}
			if p.Addr().Is4In6() {
				return nil, fmt.Errorf("%q: write an IPv4 network as one", s)
			}
			out = append(out, p.Masked())
		}
	}
	return out, nil
}

// interfaces are the addresses of this machine, each with its network.
func interfaces() []netip.Prefix {
	list, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var out []netip.Prefix
	for _, a := range list {
		if n, ok := a.(*net.IPNet); ok {
			if ip, ok := netip.AddrFromSlice(n.IP); ok {
				ones, _ := n.Mask.Size()
				out = append(out, netip.PrefixFrom(ip.Unmap(), ones))
			}
		}
	}
	return out
}

// Networks are where it goes, for people.
func (p *Policy) Networks() []string {
	out := make([]string, len(p.allow))
	for i, n := range p.allow {
		out[i] = n.String()
	}
	return out
}

// DeniedError is an address that the gateway does not go to.
type DeniedError struct {
	Address string
	Why     string
	// Itself is one of the machine that the gateway runs on.
	Itself bool
}

func (e *DeniedError) Error() string { return "not to " + e.Address + ": " + e.Why }

// Check says why an address is not gone to, nil when it is.
func (p *Policy) Check(ip netip.Addr) error {
	ip = ip.Unmap()
	if p.lets != nil && p.lets(ip) {
		return nil
	}
	no := func(why string) error { return &DeniedError{Address: ip.String(), Why: why} }
	own := &DeniedError{Address: ip.String(), Why: "it is the gateway itself", Itself: true}
	itself := p.itself()
	if len(itself) == 0 {
		// It has one at least, which a connection may be meant for.
		return no("it cannot tell its own addresses, and so goes nowhere")
	}
	if ip.Zone() != "" {
		return no("an address of one link is not gone to")
	}
	for _, a := range append(within(ip), ip) {
		switch {
		case a.IsLoopback(), a.IsUnspecified(), a.Is4() && a.As4()[0] == 0:
			return own
		case a.IsLinkLocalUnicast():
			return no("it is a link-local address")
		case a.IsMulticast(), a == netip.AddrFrom4([4]byte{255, 255, 255, 255}):
			return no("it is not the address of one machine")
		case outbound.CheckHost(a.String(), false) != nil:
			return no("it is where a cloud keeps the credentials of its machines")
		}
		for _, one := range itself {
			if one.Addr() == a {
				return own
			}
			if a == broadcast(one) {
				return no("it is not the address of one machine")
			}
		}
	}
	if !slices.ContainsFunc(p.allow, func(n netip.Prefix) bool { return n.Contains(ip) }) {
		if p.given {
			// Not which they are: whoever sees the device reads this, and those are for who may set gateways up.
			return no("it is in none of the networks that it goes to")
		}
		return no("it goes to private networks alone unless it is started with --allow")
	}
	return nil
}

// within are the IPv4 addresses inside of an IPv6 one, which something on the way turns back: NAT64, 6to4, and the
// forms of Teredo and from before those.
func within(ip netip.Addr) []netip.Addr {
	if !ip.Is6() {
		return nil
	}
	b := ip.As16()
	v4 := func(at int) netip.Addr { return netip.AddrFrom4([4]byte(b[at : at+4])) }
	switch {
	case netip.MustParsePrefix("64:ff9b::/96").Contains(ip), netip.MustParsePrefix("::/96").Contains(ip) && ip != netip.IPv6Unspecified() && ip != netip.IPv6Loopback():
		return []netip.Addr{v4(12)}
	case netip.MustParsePrefix("64:ff9b:1::/48").Contains(ip):
		// Behind the 96 bits of a network of one's own, or behind these 48 with a byte of zeros in between (RFC 6052).
		if short := netip.AddrFrom4([4]byte{b[6], b[7], b[9], b[10]}); !short.IsUnspecified() {
			return []netip.Addr{short}
		}
		return []netip.Addr{v4(12)}
	case netip.MustParsePrefix("2001::/32").Contains(ip):
		// Teredo has it turned over.
		return []netip.Addr{netip.AddrFrom4([4]byte{^b[12], ^b[13], ^b[14], ^b[15]})}
	case netip.MustParsePrefix("2002::/16").Contains(ip):
		return []netip.Addr{v4(2)}
	}
	return nil
}

// broadcast is the address of everybody in an IPv4 network, and none for one of IPv6 or of two addresses.
func broadcast(n netip.Prefix) netip.Addr {
	if !n.Addr().Is4() || n.Bits() > 30 {
		return netip.Addr{}
	}
	b := n.Addr().As4()
	for i := n.Bits(); i < 32; i++ {
		b[i/8] |= 1 << (7 - i%8)
	}
	return netip.AddrFrom4(b)
}

// itself are the addresses of this machine, which may get others while it runs.
func (p *Policy) itself() []netip.Prefix {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.since.IsZero() || time.Since(p.since) > ownKept {
		p.mine, p.since = p.own(), time.Now()
	}
	return p.mine
}

// lookupTime is how long a name may take to be found.
const lookupTime = 5 * time.Second

// Find gives the addresses behind a host that are gone to: IPv4 first, as servers' machines are reached on it when they
// have both. What a name leads to is looked at here, after it was found, and it is that address and not the name that is
// connected to.
func (p *Policy) Find(ctx context.Context, host string) ([]netip.Addr, error) {
	if a, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{a.Unmap()}, p.Check(a)
	}
	lctx, cancel := context.WithTimeout(ctx, lookupTime)
	defer cancel()
	all, err := p.lookup(lctx, host)
	if err != nil {
		return nil, err
	}
	var out []netip.Addr
	var denied error
	for _, a := range all {
		if err := p.Check(a); err != nil {
			if denied == nil {
				denied = err
			}
			continue
		}
		out = append(out, a.Unmap())
	}
	if len(out) == 0 {
		if denied != nil {
			return nil, denied
		}
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	slices.SortStableFunc(out, func(a, b netip.Addr) int {
		switch {
		case a.Is4() == b.Is4():
			return 0
		case a.Is4():
			return -1
		}
		return 1
	})
	return out, nil
}

// dialTime is how long a connection may take to be made.
const dialTime = 10 * time.Second

// Dial connects to a host and port that is gone to (collect.Dialer).
func (p *Policy) Dial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return nil, errors.New("no port to connect to")
	}
	list, err := p.Find(ctx, host)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, dialTime)
	defer cancel()
	d := &net.Dialer{KeepAlive: 30 * time.Second}
	var first error
	for i, a := range list {
		// Those that are left share the time.
		one, stop := ctx, context.CancelFunc(func() {})
		if end, ok := ctx.Deadline(); ok && i < len(list)-1 {
			one, stop = context.WithTimeout(ctx, time.Until(end)/time.Duration(len(list)-i))
		}
		c, err := d.DialContext(one, network, netip.AddrPortFrom(a, uint16(n)).String())
		stop()
		if err == nil {
			return c, nil
		}
		if first == nil {
			first = err
		}
	}
	return nil, first
}
