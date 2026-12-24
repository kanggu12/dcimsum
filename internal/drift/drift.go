// Package drift finds where what people recorded about a device and what collection saw of it
// disagree. It is a pure function of the two sides, so every rule here is tested with plain
// values and no database.
//
// A disagreement is only reported when both sides have a value worth comparing: a field nobody
// filled in, or a placeholder a vendor left in the firmware ("To Be Filled By O.E.M."), is not a
// disagreement, it is a gap, and gaps are shown elsewhere. Nor are two names of one maker or one
// model, which the list of models (internal/catalog) knows.
package drift

import (
	"net"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/catalog"
)

// Recorded is what people said about a device.
type Recorded struct {
	Hostname     string
	Manufacturer string
	Model        string
	Serial       string
	HostIP       string
	// Name is the device's own name: a recorded hostname is compared, and when there is none, a
	// name that looks like a hostname is not (people name devices by rack place too).
	Name string
	// Cables are the recorded cables at this device's ports.
	Cables []Cable
}

// Cable is a recorded cable seen from one end: the local port and what is at the other end.
type Cable struct {
	LocalPort string
	// PeerNames are the names the other device may go by: its own name, its recorded hostname
	// and the hostname collection saw.
	PeerNames []string
	PeerPort  string
	// PeerID is the other device, to compare with a neighbor that was led back to a device.
	PeerID int64
	// PeerAlias is another name of the peer's port, which its neighbor may see it by: that of an
	// InfiniBand adapter, where the cable is on record at the interface on it.
	PeerAlias string
}

// Observed is what collection saw.
type Observed struct {
	// SSHOK says that the last collection over SSH worked, so that the addresses and neighbors
	// below are complete; when it did not, their absence means nothing.
	SSHOK bool
	// SNMPOK says the same of the last collection over SNMP, which gives neighbors. Addresses are
	// not compared by it: a switch leaves the address of its management port out of its list.
	SNMPOK       bool
	Hostname     string
	FQDN         string
	Manufacturer string
	Model        string
	Serial       string
	Addresses    []string
	Neighbors    []Neighbor
}

// Neighbor is what LLDP says is at the other end of a local port, or what answers there over
// InfiniBand.
type Neighbor struct {
	LocalPort  string
	SystemName string
	PortID     string
	PortDescr  string
	// PeerID is the device the neighbor's chassis or management address is known to be of, 0 when
	// neither is known. A switch on record under its place in the rack calls itself something
	// else, and is the same switch.
	PeerID int64
	// InfiniBand says that the port is one: a switch's are numbers there, whatever its own pages
	// call them.
	InfiniBand bool
}

// Item is one disagreement. Kind groups them for filters; Field says which value.
type Item struct {
	Kind     string
	Field    string
	Recorded string
	Observed string
}

// Compute lists the disagreements between r and o, in a stable order.
func Compute(r Recorded, o Observed) []Item {
	var out []Item
	add := func(kind, field, rec, obs string) {
		out = append(out, Item{Kind: kind, Field: field, Recorded: rec, Observed: obs})
	}

	// The identity of the machine: who made it, what model, which one.
	if known(r.Serial) && known(o.Serial) && !sameSerial(r.Serial, o.Serial) {
		add("identity", "serial", r.Serial, o.Serial)
	}
	if known(r.Manufacturer) && known(o.Manufacturer) && !sameVendor(r.Manufacturer, o.Manufacturer) && !catalog.SameMaker(r.Manufacturer, o.Manufacturer) {
		add("identity", "manufacturer", r.Manufacturer, o.Manufacturer)
	}
	if known(r.Model) && known(o.Model) && !sameModel(r.Model, o.Model) && !catalog.SameModel(r.Manufacturer, r.Model, o.Manufacturer, o.Model) {
		add("identity", "model", r.Model, o.Model)
	}

	// The hostname: a recorded one against the short name the system has.
	if known(r.Hostname) && (known(o.Hostname) || known(o.FQDN)) && !sameHost(r.Hostname, o.Hostname, o.FQDN) {
		add("hostname", "hostname", r.Hostname, firstKnown(o.Hostname, o.FQDN))
	}

	// The address dcimsum reaches the system at should be one of the system's own; when it is
	// not, the device is reached through NAT or the record points at another machine.
	if r.HostIP != "" && o.SSHOK && len(o.Addresses) > 0 && !hasAddress(o.Addresses, r.HostIP) {
		add("address", "host_ip", r.HostIP, strings.Join(sortedCopy(o.Addresses), ", "))
	}

	// Cables against LLDP: a recorded cable whose port sees a different neighbor, and a port
	// with a neighbor but no recorded cable.
	if o.SSHOK || o.SNMPOK {
		seen := map[string][]Neighbor{}
		for _, n := range o.Neighbors {
			p := PortKey(n.LocalPort)
			seen[p] = append(seen[p], n)
		}
		cabled := map[string]bool{}
		for _, c := range r.Cables {
			p := PortKey(c.LocalPort)
			cabled[p] = true
			// No LLDP on that port says nothing: the peer may not speak LLDP. Of several neighbors
			// on one port (a switch between that passes LLDP on), one that is the recorded end is
			// enough.
			if ns := seen[p]; len(ns) > 0 && !slices.ContainsFunc(ns, func(n Neighbor) bool { return PeerMatches(c, n) }) {
				add("cable", c.LocalPort, describeCable(c), describeNeighbor(ns[len(ns)-1]))
			}
		}
		for _, n := range o.Neighbors {
			if !cabled[PortKey(n.LocalPort)] && known(n.SystemName) {
				add("neighbor", n.LocalPort, "", describeNeighbor(n))
			}
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Field < out[j].Field
	})
	return out
}

// placeholders are what firmware says when nobody set a value. Compared without case, spaces
// and punctuation.
var placeholders = []string{
	"", "none", "na", "n/a", "unknown", "default", "defaultstring", "notspecified", "notavailable",
	"tobefilledbyoem", "tobefilledbyo.e.m.", "systemserialnumber", "systemproductname", "systemmanufacturer",
	"0123456789", "123456789", "1234567890", "0000000000", "00000000", "0", "xxxxxxxxxx", "invalid", "chassisserialnumber",
}

// saysNothing are the placeholders as squash leaves them. Every name of every device is held against
// them when a rack's uplinks are found: made anew for each name they took a third of that time.
var saysNothing = func() map[string]bool {
	out := map[string]bool{}
	for _, p := range placeholders {
		out[squash(p)] = true
	}
	return out
}()

// squash lowers a value and drops what is not a letter or a digit, so that "Dell Inc." and
// "DELL INC" compare equal.
func squash(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r > 127 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// known tells whether a value is a real one and not empty or a placeholder.
func known(s string) bool { return !saysNothing[squash(s)] }

// firstKnown is the first real value.
func firstKnown(vs ...string) string {
	for _, v := range vs {
		if known(v) {
			return v
		}
	}
	return ""
}

// sameSerial compares serials without case, spaces and dashes.
func sameSerial(a, b string) bool { return squash(a) == squash(b) }

// vendorWords are words in company names that say nothing about which company it is.
var vendorWords = []string{"inc", "incorporated", "corp", "corporation", "co", "company", "ltd", "limited", "llc", "gmbh", "ag", "sa", "plc", "computer", "computers", "technology", "technologies", "international", "enterprise", "development", "lp"}

// words is a name in lower case cut at everything that is not a letter or a digit.
func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r > 127)
	})
}

// vendorWordsOf is a company name's words without those that say nothing about which company.
func vendorWordsOf(s string) []string {
	var keep []string
	for _, w := range words(s) {
		if !slices.Contains(vendorWords, w) {
			keep = append(keep, w)
		}
	}
	return keep
}

// vendorAliases are names one company goes by, each written as its vendorWordsOf in one word:
// "Dell Inc." is "dell", "Hewlett Packard Enterprise" is "hewlettpackard".
var vendorAliases = map[string]string{
	"hp": "hpe", "hewlettpackard": "hpe", "hpe": "hpe",
	"lenovo": "lenovo", "ibm": "lenovo",
	"supermicro": "supermicro", "supermicrocomputer": "supermicro",
	"dell": "dell", "dellemc": "dell",
	"quanta": "quanta", "quantacloud": "quanta",
	"gigabyte": "gigabyte", "gigabytetechnology": "gigabyte",
	"nvidia": "nvidia", "mellanox": "nvidia",
}

// sameVendor compares company names: the same after dropping "Inc." and the like, or the words
// of one the first words of the other ("Dell" and "Dell EMC", not "AS" and "ASUSTeK"), or two
// names of one company.
func sameVendor(a, b string) bool {
	wa, wb := vendorWordsOf(a), vendorWordsOf(b)
	// A name that is only such words ("Computer Corp") names no company to compare with.
	if len(wa) == 0 || len(wb) == 0 {
		return squash(a) == squash(b)
	}
	ka, kb := strings.Join(wa, ""), strings.Join(wb, "")
	if ka == kb || startsWith(wa, wb) || startsWith(wb, wa) {
		return true
	}
	aa, oka := vendorAliases[ka]
	ab, okb := vendorAliases[kb]
	return oka && okb && aa == ab
}

// startsWith tells whether the words of long begin with those of short.
func startsWith(long, short []string) bool {
	return len(short) <= len(long) && slices.Equal(long[:len(short)], short)
}

// sameModel compares model names loosely: firmware often puts the vendor in front ("PowerEdge
// R650" against "Dell PowerEdge R650") or a generation after. The words of one must be whole
// words of the other in a row, so that "R650" is not "R6505".
func sameModel(a, b string) bool {
	// The same letters and digits, written with or without dashes and spaces.
	if squash(a) == squash(b) {
		return true
	}
	wa, wb := words(a), words(b)
	return inARow(wa, wb) || inARow(wb, wa)
}

// inARow tells whether the words of short are words of long, next to each other and in order.
func inARow(long, short []string) bool {
	if len(short) == 0 {
		return false
	}
	for i := 0; i+len(short) <= len(long); i++ {
		if slices.Equal(long[i:i+len(short)], short) {
			return true
		}
	}
	return false
}

// ShortHost is a hostname up to its first dot, lowered.
func ShortHost(s string) string {
	h, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(s)), ".")
	return h
}

// sameHost compares a recorded hostname with the system's, on the short name when either side
// has no domain. When both have a domain, one must be the other or the other with more of its
// domain ("leaf-01.mgmt" and "leaf-01.mgmt.example.net"), so that web1 in one domain is not web1
// in another, even when the system's short hostname is plain web1. A system that calls itself
// localhost says nothing about its name.
func sameHost(rec, host, fqdn string) bool {
	r := strings.ToLower(strings.TrimSpace(rec))
	var seen, withDomain []string
	for _, o := range []string{host, fqdn} {
		o = strings.ToLower(strings.TrimSpace(o))
		// Nothing, or the name every unnamed system has.
		if o == "" || ShortHost(o) == "localhost" {
			continue
		}
		seen = append(seen, o)
		if strings.Contains(o, ".") {
			withDomain = append(withDomain, o)
		}
	}
	// Only localhost was seen: nothing to disagree with.
	if len(seen) == 0 {
		return true
	}
	if strings.Contains(r, ".") && len(withDomain) > 0 {
		// Both with a domain: the same, or one with more of the domain than the other.
		for _, o := range withDomain {
			if r == o || strings.HasPrefix(o, r+".") || strings.HasPrefix(r, o+".") {
				return true
			}
		}
		return false
	}
	// One side without a domain: the short names.
	for _, o := range seen {
		if ShortHost(r) == ShortHost(o) {
			return true
		}
	}
	return false
}

// hasAddress tells whether ip is one of the addresses (which may carry a /prefix).
func hasAddress(addrs []string, ip string) bool {
	want := net.ParseIP(strings.TrimSpace(ip))
	for _, a := range addrs {
		host := a
		if h, _, ok := strings.Cut(a, "/"); ok {
			host = h
		}
		if got := net.ParseIP(host); got != nil && want != nil && got.Equal(want) {
			return true
		}
		if host == ip {
			return true
		}
	}
	return false
}

// sortedCopy is a sorted copy.
func sortedCopy(s []string) []string {
	c := slices.Clone(s)
	sort.Strings(c)
	return c
}

// portAliases are the short names switches use for a kind of port, each with the long one: Eth1/1
// is Ethernet1/1, Gi1/0/1 is GigabitEthernet1/0/1, and so on.
var portAliases = map[string]string{
	"eth": "ethernet", "et": "ethernet", "gi": "gigabitethernet", "te": "tengigabitethernet",
	"twe": "twentyfivegige", "fo": "fortygigabitethernet", "hu": "hundredgige", "fa": "fastethernet",
	"po": "port-channel", "mgmt": "management",
}

// reAdapter is an InfiniBand adapter by its own name, which stands for its first port: mlx5_0 is
// mlx5_0/1.
var reAdapter = regexp.MustCompile(`^(mlx\d+|hfi\d+|qib\d*|bnxt_re\d*|irdma\d*)_\d+$`)

// PortKey is a port's name in the one form all its spellings share: without case and spaces, and
// with the kind of port written out. Two ports of a device with one key are the same port.
func PortKey(s string) string {
	s = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), " ", ""))
	// The letters before the first that is none are the kind.
	end := strings.IndexFunc(s, func(r rune) bool { return r < 'a' || r > 'z' })
	if end < 0 {
		end = len(s)
	}
	if long, ok := portAliases[s[:end]]; ok {
		return long + s[end:]
	}
	// Asked of every port there is, so that few names come to the expression.
	if strings.Contains(s, "_") && reAdapter.MatchString(s) {
		return s + "/1"
	}
	return s
}

// reIBPort is how the port of an InfiniBand switch is written: by its number (5, Port 5), as NVIDIA's
// systems name it (IB1/5, or IB1/3/1 where a cage holds two), or with the module of a director in
// front (L04/5, L04/U1/5).
var reIBPort = regexp.MustCompile(`^(?:(l\d+|s\d+)/(?:u\d+/)?|(?:ib|port)?(1/)?)(\d+)(?:/([12]))?$`)

// IBPortKey is PortKey for the port of an InfiniBand switch: the number the port has on the fabric,
// in all the ways it is written.
func IBPortKey(s string) string {
	k := PortKey(s)
	m := reIBPort.FindStringSubmatch(k)
	switch {
	case m == nil:
		return k
	case m[1] != "" && m[4] == "":
		return m[1] + "/" + strings.TrimLeft(m[3], "0")
	case m[4] == "":
		return strings.TrimLeft(m[3], "0")
	case m[2] == "":
		// Two numbers without the 1/ of the system in front are some other switch's.
		return k
	}
	// The two ports of a cage follow each other: cage 3 has 5 and 6.
	cage, _ := strconv.Atoi(m[3])
	half, _ := strconv.Atoi(m[4])
	return strconv.Itoa(2*(cage-1) + half)
}

// samePort compares two port names with the short and long forms of the same name equal.
func samePort(a, b string) bool { return PortKey(a) == PortKey(b) }

// hardware is a MAC address, which a Linux host's LLDP gives as the id of its port.
var hardware = regexp.MustCompile(`^([0-9A-Fa-f]{2}[:-]){5}[0-9A-Fa-f]{2}$`)

// PeerPort is the name of the port a neighbor is plugged in at: its id, or its description when the
// id is only the port's hardware address, or missing.
func PeerPort(n Neighbor) string {
	id, descr := strings.TrimSpace(n.PortID), strings.TrimSpace(n.PortDescr)
	if descr != "" && (id == "" || hardware.MatchString(id)) {
		return descr
	}
	return id
}

// SameHost tells whether a system name LLDP saw is a device that goes by name; a system that gives
// no name, or only localhost, is none.
func SameHost(name, seen string) bool {
	return known(name) && known(seen) && ShortHost(seen) != "localhost" && sameHost(name, seen, "")
}

// PeerMatches tells whether LLDP's neighbor is the recorded other end: it is the same device, by its
// chassis or by one of the names the peer goes by, and the port is the recorded port by id or by
// description. A peer with no port recorded matches on the device alone.
func PeerMatches(c Cable, n Neighbor) bool {
	nameOK := c.PeerID != 0 && c.PeerID == n.PeerID
	for _, name := range c.PeerNames {
		if known(name) && sameHost(name, n.SystemName, "") {
			nameOK = true
			break
		}
	}
	if !nameOK {
		return false
	}
	if c.PeerPort == "" {
		return true
	}
	if n.InfiniBand && IBPortKey(c.PeerPort) == IBPortKey(n.PortID) {
		return true
	}
	return samePort(c.PeerPort, n.PortID) || samePort(c.PeerPort, n.PortDescr) || c.PeerAlias != "" && samePort(c.PeerAlias, n.PortID)
}

// describeCable is the recorded other end in words, as "sw-01 Ethernet1/7".
func describeCable(c Cable) string {
	name := ""
	if len(c.PeerNames) > 0 {
		name = c.PeerNames[0]
	}
	return strings.TrimSpace(name + " " + c.PeerPort)
}

// describeNeighbor is what LLDP saw in words.
func describeNeighbor(n Neighbor) string {
	return strings.TrimSpace(n.SystemName + " " + PeerPort(n))
}
