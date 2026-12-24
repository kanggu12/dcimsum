package store

import (
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The rules of an address plan that need no database: what a network's own fields may hold, which
// addresses clash, and which one to offer next.

// parseAddress reads an address the way it is stored, or says that it is none.
func parseAddress(s string) (netip.Addr, bool) {
	a, err := netip.ParseAddr(strings.TrimSpace(s))
	// An address with a zone ("fe80::1%eth0") is one machine's, not a plan's.
	if err != nil || a.Zone() != "" {
		return netip.Addr{}, false
	}
	return a.Unmap(), true
}

// normPrefix makes a network and the addresses it names canonical (10.0.0.5/24 is 10.0.0.0/24) or
// says which of them is wrong.
func normPrefix(in *model.PrefixInput) error {
	p, err := netip.ParsePrefix(strings.TrimSpace(in.CIDR))
	if err != nil {
		return &FieldError{Code: "invalid", Field: "cidr", Detail: "not a network as 10.0.0.0/24 or fd00::/64"}
	}
	p = p.Masked()
	in.CIDR = p.String()
	// An address of the network in a field, '' when the field is empty.
	inside := func(field string, v *string) (netip.Addr, error) {
		if *v = strings.TrimSpace(*v); *v == "" {
			return netip.Addr{}, nil
		}
		a, ok := parseAddress(*v)
		if !ok {
			return a, &FieldError{Code: "invalid", Field: field, Detail: "not an IP address"}
		}
		if !p.Contains(a) {
			return a, &FieldError{Code: "outside", Field: field, Detail: a.String() + " is not in " + in.CIDR}
		}
		*v = a.String()
		return a, nil
	}
	if _, err := inside("gateway", &in.Gateway); err != nil {
		return err
	}
	first, err := inside("dhcp_start", &in.DHCPStart)
	if err != nil {
		return err
	}
	last, err := inside("dhcp_end", &in.DHCPEnd)
	if err != nil {
		return err
	}
	// Half a range says nothing about what a DHCP server hands out.
	if first.IsValid() != last.IsValid() {
		field := "dhcp_end"
		if !first.IsValid() {
			field = "dhcp_start"
		}
		return &FieldError{Code: "required", Field: field, Detail: "give both ends of the DHCP range, or neither"}
	}
	if first.IsValid() && last.Less(first) {
		return &FieldError{Code: "invalid", Field: "dhcp_end", Detail: "the DHCP range ends before it starts"}
	}
	// Resolvers may be anywhere; each is kept once, in the order given.
	dns := model.Tags{}
	seen := map[string]bool{}
	for _, v := range in.DNS {
		if strings.TrimSpace(v) == "" {
			continue
		}
		a, ok := parseAddress(v)
		if !ok {
			return &FieldError{Code: "invalid", Field: "dns", Detail: v + " is not an IP address"}
		}
		if s := a.String(); !seen[s] {
			seen[s] = true
			dns = append(dns, s)
		}
	}
	in.DNS = dns
	return nil
}

// hostOnly are the interfaces container engines, virtual machine managers and cluster networks
// make on a host for themselves. Their addresses are the same on every host (172.17.0.1 on docker0)
// or belong to an overlay: none is in an address plan, and counted as used they clash with each
// other as soon as two hosts run Docker.
var hostOnly = regexp.MustCompile(`^(docker0|docker_gwbridge|br-[0-9a-f]{12}|veth.*|virbr\d+|lxcbr\d+|lxdbr\d+|incusbr\d+|podman\d+|cni\d+|cni-podman\d+|flannel.*|cali.*|vxlan\.calico|tunl0|cilium.*|lxc.*|kube-ipvs0|kube-bridge|nodelocaldns|weave|antrea.*|ovn-k8s-.*)$`)

// Conflicting tells whether the uses of an address clash: two devices have it, or it is set aside
// for one thing and another has it. One device that has it as its host address and was also seen
// with it is one use. A reservation that names no device is for the device of its own name when
// there is one, and else for something other than the devices that have the address. The network's
// gateway is an address some device has, not a claim on it.
func Conflicting(uses []AddressUser) bool {
	devices := map[int64]bool{}
	names := map[string]bool{}
	for _, u := range uses {
		if u.DeviceID != 0 {
			devices[u.DeviceID] = true
			names[strings.ToLower(u.DeviceName)] = true
		}
	}
	holders := len(devices)
	for _, u := range uses {
		if u.Kind == "reserved" && u.DeviceID == 0 && !names[strings.ToLower(strings.TrimSpace(u.Name))] || u.Kind == "elsewhere" {
			holders++
		}
	}
	return holders > 1
}

// inDHCP tells whether an address is in the range a network's DHCP server hands out.
func inDHCP(p *model.Prefix, a netip.Addr) bool {
	first, ok := parseAddress(p.DHCPStart)
	last, ok2 := parseAddress(p.DHCPEnd)
	return ok && ok2 && !a.Less(first) && !last.Less(a)
}

// AddressesIn is a network's part of the addresses in use, in address order: those that hold q in
// themselves or in who has them, and of those only the conflicts when clashing is set.
func AddressesIn(p *model.Prefix, all map[string][]AddressUser, q string, clashing bool) []AddressUse {
	pfx, err := netip.ParsePrefix(p.CIDR)
	if err != nil {
		return nil
	}
	q = strings.ToLower(strings.TrimSpace(q))
	type at struct {
		ip  netip.Addr
		use AddressUse
	}
	var found []at
	for a, uses := range all {
		ip, err := netip.ParseAddr(a)
		if err != nil || !pfx.Contains(ip) {
			continue
		}
		u := AddressUse{Address: a, Uses: uses, Conflict: Conflicting(uses), DHCP: inDHCP(p, ip)}
		if clashing && !u.Conflict || q != "" && !u.matches(q) {
			continue
		}
		found = append(found, at{ip, u})
	}
	// In address order, not text order: 10.0.0.9 comes before 10.0.0.10.
	slices.SortFunc(found, func(a, b at) int { return a.ip.Compare(b.ip) })
	out := make([]AddressUse, len(found))
	for i, f := range found {
		out[i] = f.use
	}
	return out
}

// matches tells whether an address or anything that has it holds q, which is in lower case.
func (u *AddressUse) matches(q string) bool {
	if strings.Contains(u.Address, q) {
		return true
	}
	for _, x := range u.Uses {
		if strings.Contains(strings.ToLower(x.DeviceName), q) || strings.Contains(strings.ToLower(x.Name), q) || strings.Contains(strings.ToLower(x.Interface), q) {
			return true
		}
	}
	return false
}

// Outside is the reservations that none of the networks holds.
func Outside(prefixes []model.Prefix, reservations []model.IPReservation) []model.IPReservation {
	var nets []netip.Prefix
	for _, p := range prefixes {
		if n, err := netip.ParsePrefix(p.CIDR); err == nil {
			nets = append(nets, n)
		}
	}
	out := []model.IPReservation{}
	for _, r := range reservations {
		a, ok := parseAddress(r.Address)
		if !ok || !slices.ContainsFunc(nets, func(n netip.Prefix) bool { return n.Contains(a) }) {
			out = append(out, r)
		}
	}
	return out
}

// freeWalk is how many addresses FirstFree looks at: in a huge network the first free one is near
// the start, and a /8 with 65536 used addresses in a row is not worth reading to the end.
const freeWalk = 1 << 16

// FirstFree is the lowest address of a network to offer for something new: one nothing has, past
// the network's own address, short of its broadcast, and outside the DHCP range, whose server
// would hand the same address to another machine. Empty when there is none near.
func FirstFree(p *model.Prefix, used map[string][]AddressUser) string {
	pfx, err := netip.ParsePrefix(p.CIDR)
	if err != nil {
		return ""
	}
	pfx = pfx.Masked()
	// A point-to-point network (/31, /32, /127, /128) uses all of its addresses.
	small := pfx.Addr().BitLen()-pfx.Bits() <= 1
	a := pfx.Addr()
	if !small {
		a = a.Next()
	}
	last, _ := parseAddress(p.DHCPEnd)
	for range freeWalk {
		if !a.IsValid() || !pfx.Contains(a) {
			return ""
		}
		if inDHCP(p, a) {
			// Past the whole range at once: it may be most of the network.
			a = last.Next()
			continue
		}
		next := a.Next()
		// The last address of an IPv4 network is its broadcast.
		if broadcast := a.Is4() && !small && !(next.IsValid() && pfx.Contains(next)); !broadcast {
			if _, taken := used[a.String()]; !taken {
				return a.String()
			}
		}
		a = next
	}
	return ""
}
