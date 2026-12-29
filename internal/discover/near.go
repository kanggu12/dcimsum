package discover

import (
	"net"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strings"
)

// Where to begin looking. On the first day nothing is on record, and the network that the server
// stands in is the one address range that is known: it is offered, and nothing is sent to it before
// somebody asks for a scan.

// link is a network interface as far as it says which networks the server is in.
type link struct {
	name string
	// kind is what the kernel says that it is: veth, vlan, bridge and the like; empty for a card.
	kind  string
	addrs []netip.Prefix
}

// inside are the names of the bridges and tunnels that containers, virtual machines and VPNs make on a host: what is
// behind them is no equipment. A bridge that somebody made for the network of the host is called otherwise.
var inside = regexp.MustCompile(`^(docker|br-[0-9a-f]{12}$|virbr|lxcbr|lxdbr|incusbr|vmnet|vboxnet|podman|cni|cbr\d|flannel|cali|cilium|kube|nodelocaldns|weave|ovn|antrea|tun|tap|wg|tailscale|zt|ppp)`)

// Nearby are the networks that this server stands in, by address, as targets of a scan. One of more than a /20 is given as
// the /24 around the server: a scan takes 4096 addresses. In a container of an application, with a network of its own, there
// are none; one that runs a whole system, as those of Proxmox do, is on the network as a machine is.
func Nearby() []string {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	// systemd says there what kind of container it runs in, and says nothing on a machine.
	b, _ := os.ReadFile("/run/systemd/container")
	system := strings.TrimSpace(string(b)) == "lxc"
	var links []link
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		list, err := i.Addrs()
		if err != nil {
			continue
		}
		l := link{name: i.Name, kind: kindOf("/sys/class/net/" + i.Name)}
		for _, a := range list {
			if p, err := netip.ParsePrefix(a.String()); err == nil {
				l.addrs = append(l.addrs, p)
			}
		}
		links = append(links, l)
	}
	return near(links, system)
}

// kindOf reads what an interface is. The end of a container's own network says nothing of itself but that it has a peer:
// its other end has another number.
func kindOf(dir string) string {
	read := func(name string) string {
		b, _ := os.ReadFile(dir + "/" + name)
		return strings.TrimSpace(string(b))
	}
	for line := range strings.Lines(read("uevent")) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "DEVTYPE="); ok {
			return v
		}
	}
	if a, b := read("ifindex"), read("iflink"); a != "" && b != "" && a != b {
		return "veth"
	}
	return ""
}

// near sorts the networks out of the interfaces. In a container that runs a whole system the end of a pair is its card.
func near(links []link, system bool) []string {
	var out []netip.Prefix
	for _, l := range links {
		if l.kind == "veth" && !system || inside.MatchString(l.name) {
			continue
		}
		for _, p := range l.addrs {
			a := p.Addr().Unmap()
			// Public addresses are other people's as well: they are looked at when somebody writes them.
			if !a.Is4() || !a.IsPrivate() || p.Bits() > 30 {
				continue
			}
			bits := p.Bits()
			if bits < 20 {
				bits = 24
			}
			n := netip.PrefixFrom(a, bits).Masked()
			if !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	slices.SortFunc(out, func(a, b netip.Prefix) int { return a.Addr().Compare(b.Addr()) })
	names := make([]string, len(out))
	for i, p := range out {
		names[i] = p.String()
	}
	return names
}
