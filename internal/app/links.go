package app

import (
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/shell"
)

// everywhere is whether an address to listen on is every address of the machine.
func everywhere(listen string) bool {
	host, _, _ := net.SplitHostPort(listen)
	return host == "" || host == "0.0.0.0" || host == "::"
}

// Addresses are where a browser opens a server started with c that got port: here, which is right
// on this machine or is the public address, and elsewhere for browsers on others. elsewhere is
// empty when here is all there is to say: a public address was given, the server listens on one
// address, or it is in a container, whose own addresses nobody outside its host reaches.
func Addresses(c *config.Config, port string) (here string, elsewhere []string) {
	return addresses(c, port, InContainer(), MachineAddresses)
}

// addresses is Addresses for any machine.
func addresses(c *config.Config, port string, container bool, machine func() []netip.Addr) (string, []string) {
	here := publicAddress(c, port)
	if c.PublicURL != "" || container || !everywhere(c.Listen) {
		return here, nil
	}
	scheme, _, _ := strings.Cut(here, "://")
	var elsewhere []string
	for _, a := range machine() {
		elsewhere = append(elsewhere, scheme+"://"+net.JoinHostPort(a.String(), port))
	}
	return here, elsewhere
}

// WriteSetupLinks prints the links that set a server up, plainly and outside the log's format, so
// that they can be clicked. program is what runs dcimsum, for the command that does it without a
// browser.
func WriteSetupLinks(w io.Writer, c *config.Config, port, code string, program ...string) {
	here, elsewhere := Addresses(c, port)
	command := shell.Line(append(program, setupFlags(c, port, InContainer())...)...)
	writeSetupLinks(w, here, elsewhere, code, filepath.Join(c.Data, setupCodeFile), command)
}

// writeSetupLinks is WriteSetupLinks for addresses that are known.
func writeSetupLinks(w io.Writer, here string, elsewhere []string, code, file, command string) {
	link := func(at string) string { return shell.Tint(w, at+"/setup?code="+code) }
	fmt.Fprintf(w, "\nSet up dcimsum by opening:\n\n    %s\n\n", link(here))
	if len(elsewhere) > 0 {
		fmt.Fprint(w, "or, in a browser on another machine:\n\n")
		for _, a := range elsewhere {
			fmt.Fprintf(w, "    %s\n", link(a))
		}
		fmt.Fprintln(w)
	}
	fmt.Fprintf(w, "The code is also in %s. Without a browser, this sets it up in a terminal:\n\n    %s\n\n", file, shell.Tint(w, command))
}

// setupFlags are the "setup" that finds a server started with c, and the flags for what it does not
// look for by itself.
func setupFlags(c *config.Config, port string, container bool) []string {
	words := []string{"setup"}
	// In a container the variable that names the folder is in the environment of every command run
	// there. Elsewhere it may be that of this server alone, such as a service's.
	if c.Data != config.DefaultData() && !(container && os.Getenv("DCIMSUM_DATA") == c.Data) {
		words = append(words, "--data", c.Data)
	}
	if server := localAddress(c, port); server != config.LocalServer {
		words = append(words, "--server", server)
	}
	return words
}

// localAddress is where a command on this machine reaches the server: at its public address when it
// serves https itself, since its certificate is for that name.
func localAddress(c *config.Config, port string) string {
	if c.TLSCert != "" {
		return publicAddress(c, port)
	}
	host, _, _ := net.SplitHostPort(c.Listen)
	if everywhere(c.Listen) {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// SetupCode is the setup code that a server left in a data folder, or "" when there is none: it is
// set up, or none was started there.
func SetupCode(data string) (string, error) {
	b, err := os.ReadFile(filepath.Join(data, setupCodeFile))
	if os.IsNotExist(err) {
		return "", nil
	}
	return strings.TrimSpace(string(b)), err
}

// isSetupCode tells a whole setup code from a file that was cut short.
func isSetupCode(code string) bool { return len(auth.NormalizeCode(code)) >= 16 }

// InContainer is whether this program runs in a container of Docker's, Podman's or Kubernetes':
// as the first process there is, or with the file that the first two put in each.
func InContainer() bool {
	for _, f := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(f); err == nil {
			return true
		}
	}
	return os.Getpid() == 1
}

// maxAddresses is how many of the machine's addresses are printed: a server with many has its
// own names for them, and the first line of a start is not the place to list them.
const maxAddresses = 3

// iface is a network interface as far as it matters for whose addresses to print.
type iface struct {
	name string
	// bridge is whether it is a bridge, and wayOut whether the machine's default route leaves by
	// it.
	bridge, wayOut bool
	addrs          []netip.Addr
}

// MachineAddresses are the addresses that other machines most likely reach this one at, at most
// three.
func MachineAddresses() []netip.Addr {
	list, err := net.Interfaces()
	if err != nil {
		return nil
	}
	wayOut, passing := defaultRoutes(), passingAddresses()
	var ifaces []iface
	for _, i := range list {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		_, err := os.Stat(filepath.Join("/sys/class/net", i.Name, "bridge"))
		f := iface{name: i.Name, bridge: err == nil, wayOut: slices.Contains(wayOut, i.Name)}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if p, err := netip.ParsePrefix(a.String()); err == nil && !passing[p.Addr()] {
				f.addrs = append(f.addrs, p.Addr().Unmap())
			}
		}
		ifaces = append(ifaces, f)
	}
	return pickAddresses(ifaces)
}

// virtual are the starts of the names that container and virtual machine software gives the
// interfaces it makes for its guests.
var virtual = []string{"docker", "br-", "veth", "virbr", "vnet", "lxc", "lxdbr", "incusbr", "podman", "cni", "flannel", "cali", "cilium", "kube", "nodelocaldns"}

// pickAddresses chooses the addresses to print: those of the interface that the default route leaves
// by first, and of each the IPv4 address first, since it is the one people type. Link-local ones
// need the name of an interface beside them and are left out.
func pickAddresses(ifaces []iface) []netip.Addr {
	// In the order they are: the first IPv4 and the first IPv6 address of the way out, so that
	// many of the one kind do not leave out the other, then every other address.
	var v4, v6, rest []netip.Addr
	for _, way := range []bool{true, false} {
		for _, i := range ifaces {
			// A bridge is the guests' own network, unless the machine itself is on it: a host of
			// virtual machines has its address on the bridge that its network card is part of.
			guests := i.bridge || slices.ContainsFunc(virtual, func(p string) bool { return strings.HasPrefix(i.name, p) })
			if i.wayOut != way || guests && !way {
				continue
			}
			for _, a := range i.addrs {
				switch {
				case !a.IsGlobalUnicast():
				case way && a.Is4() && v4 == nil:
					v4 = append(v4, a)
				case way && a.Is6() && v6 == nil:
					v6 = append(v6, a)
				default:
					rest = append(rest, a)
				}
			}
		}
	}
	// A list of its own for the sort: IPv4 before IPv6, and otherwise as they came.
	slices.SortStableFunc(rest, func(a, b netip.Addr) int { return a.BitLen() - b.BitLen() })
	all := slices.Concat(v4, v6, rest)
	return all[:min(len(all), maxAddresses)]
}

// passingAddresses are the IPv6 addresses that the machine has for now only, such as the ones it
// makes for its own outgoing connections and changes every day: a link with one soon goes nowhere.
func passingAddresses() map[netip.Addr]bool {
	// The kernel's flags for an address that is temporary, was found to be taken, is on its way out
	// or is still being tried.
	const temporary, dadFailed, deprecated, tentative = 0x01, 0x08, 0x20, 0x40
	out := map[netip.Addr]bool{}
	b, _ := os.ReadFile("/proc/net/if_inet6")
	// The address in hexadecimal, the number of its interface, the prefix length, the scope, the
	// flags and the interface's name.
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 6 {
			continue
		}
		raw, err := hex.DecodeString(f[0])
		flags, ferr := strconv.ParseUint(f[4], 16, 32)
		if a, ok := netip.AddrFromSlice(raw); ok && err == nil && ferr == nil {
			out[a] = flags&(temporary|dadFailed|deprecated|tentative) != 0
		}
	}
	return out
}

// defaultRoutes are the interfaces that the machine's default routes leave by, as the kernel lists
// them. A network with no way out has none, and that is fine.
func defaultRoutes() []string {
	var out []string
	b, _ := os.ReadFile("/proc/net/route")
	// Iface Destination Gateway Flags RefCnt Use Metric Mask: the default route has neither
	// destination nor mask.
	for _, line := range strings.Split(string(b), "\n") {
		if f := strings.Fields(line); len(f) > 7 && f[1] == "00000000" && f[7] == "00000000" {
			out = append(out, f[0])
		}
	}
	b, _ = os.ReadFile("/proc/net/ipv6_route")
	// Destination, its prefix length, five more, and the interface last. The kernel also lists a
	// route to nowhere on lo, which has no address to print.
	for _, line := range strings.Split(string(b), "\n") {
		if f := strings.Fields(line); len(f) > 9 && strings.Trim(f[0], "0") == "" && f[1] == "00" {
			out = append(out, f[len(f)-1])
		}
	}
	return out
}
