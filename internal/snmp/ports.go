package snmp

import (
	"fmt"
	"net"
	"net/netip"
	"sort"
	"strings"
	"time"

	"github.com/gosnmp/gosnmp"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
)

// IF-MIB: the interfaces. The columns of ifTable, then those of ifXTable, which has the names
// people use and the counters of 64 bits.
const (
	ifTable      = ".1.3.6.1.2.1.2.2.1."
	ifDescr      = ifTable + "2"
	ifType       = ifTable + "3"
	ifMtu        = ifTable + "4"
	ifSpeed      = ifTable + "5"
	ifPhys       = ifTable + "6"
	ifAdmin      = ifTable + "7"
	ifOper       = ifTable + "8"
	ifLastChange = ifTable + "9"
	ifInDrops    = ifTable + "13"
	ifInErrors   = ifTable + "14"
	ifOutDrops   = ifTable + "19"
	ifOutErrors  = ifTable + "20"

	ifXTable    = ".1.3.6.1.2.1.31.1.1.1."
	ifName      = ifXTable + "1"
	ifInOctets  = ifXTable + "6"
	ifOutOctets = ifXTable + "10"
	ifHighSpeed = ifXTable + "15"
	ifAlias     = ifXTable + "18"

	// ifDuplex is dot3StatsDuplexStatus of EtherLike-MIB, and lagOf the port channel a port is in
	// (dot3adAggPortAttachedAggID of IEEE8023-LAG-MIB).
	ifDuplex = ".1.3.6.1.2.1.10.7.2.1.19"
	lagOf    = ".1.2.840.10006.300.43.1.2.1.1.13"

	// IP-MIB: the addresses, by the address itself.
	ipIfIndex = ".1.3.6.1.2.1.4.20.1.2"
	ipMask    = ".1.3.6.1.2.1.4.20.1.3"
)

// maxPorts is the most interfaces of one device that are read. The largest chassis have a few
// thousand with all their subinterfaces.
const maxPorts = 8192

// port is an interface of the device.
type port struct {
	index                    uint32
	name, descr, alias, mac  string
	typ, admin, oper, duplex int64
	mtu, speed               int64
	changed                  float64
	lag                      uint32
	addrs                    []string
	count                    collect.NetCount
	// counted says that the 64-bit counters are there. Those of 32 bits go around in half a
	// minute at 1 Gbps, and say nothing of five.
	counted bool
}

// Words for ifOperStatus and ifAdminStatus, those Linux uses for the same.
var states = map[int64]string{1: "up", 2: "down", 3: "testing", 4: "unknown", 5: "dormant", 6: "notpresent", 7: "lowerlayerdown"}

// kindOf is what an interface is, in the words ip link uses; empty for a socket on the front.
func (p *port) kindOf() string {
	low := strings.ToLower(p.name)
	switch p.typ {
	case 161:
		return "bond"
	case 135, 136:
		return "vlan"
	case 131:
		return "tunnel"
	case 209:
		return "bridge"
	case 53:
		// propVirtual is whatever its maker made of it; the name says which.
		switch {
		case strings.HasPrefix(low, "vl"):
			return "vlan"
		case strings.HasPrefix(low, "po"), strings.HasPrefix(low, "lag"), strings.HasPrefix(low, "ae"), strings.HasPrefix(low, "bond"), strings.HasPrefix(low, "trk"):
			return "bond"
		}
		return "virtual"
	case 6:
		if strings.HasPrefix(low, "vlan") {
			return "vlan"
		}
	}
	return ""
}

// each reads a column of the interfaces into the ports it has rows of.
func (r *run) each(oid string, f func(p *port, v gosnmp.SnmpPDU)) error {
	return r.column(oid, maxPorts, func(ix []uint32, v gosnmp.SnmpPDU) {
		if p := r.ports[ix[0]]; p != nil {
			f(p, v)
		}
	})
}

// interfaces reads the ports and how each is.
func (r *run) interfaces() error {
	// ifDescr is in every agent and says which interfaces there are.
	err := r.column(ifDescr, maxPorts, func(ix []uint32, v gosnmp.SnmpPDU) {
		if r.ports[ix[0]] == nil {
			r.ports[ix[0]] = &port{index: ix[0], descr: text(v)}
			r.order = append(r.order, ix[0])
		}
	})
	if err != nil || len(r.ports) == 0 {
		r.ports, r.order = map[uint32]*port{}, nil
		return r.miss(err, "net.interfaces", "switch.ports")
	}
	for _, c := range []struct {
		oid string
		f   func(p *port, v gosnmp.SnmpPDU)
	}{
		{ifName, func(p *port, v gosnmp.SnmpPDU) { p.name = text(v) }},
		{ifAlias, func(p *port, v gosnmp.SnmpPDU) { p.alias = text(v) }},
		{ifType, func(p *port, v gosnmp.SnmpPDU) { p.typ = number(v) }},
		{ifMtu, func(p *port, v gosnmp.SnmpPDU) { p.mtu = number(v) }},
		{ifSpeed, func(p *port, v gosnmp.SnmpPDU) { p.speed = number(v) / 1e6 }},
		// In Mbps, as ifSpeed stops at 4.2 Gbps. An agent without it keeps the other.
		{ifHighSpeed, func(p *port, v gosnmp.SnmpPDU) {
			if n := number(v); n > 0 {
				p.speed = n
			}
		}},
		{ifPhys, func(p *port, v gosnmp.SnmpPDU) {
			b, _ := v.Value.([]byte)
			p.mac = mac(b)
		}},
		{ifAdmin, func(p *port, v gosnmp.SnmpPDU) { p.admin = number(v) }},
		{ifOper, func(p *port, v gosnmp.SnmpPDU) { p.oper = number(v) }},
		{ifLastChange, func(p *port, v gosnmp.SnmpPDU) { p.changed = float64(number(v)) / 100 }},
		{ifDuplex, func(p *port, v gosnmp.SnmpPDU) { p.duplex = number(v) }},
		{lagOf, func(p *port, v gosnmp.SnmpPDU) { p.lag = uint32(number(v)) }},
	} {
		// A table with a hole in it would look like ports that changed: all of it or none.
		if err := r.each(c.oid, c.f); err != nil {
			r.ports, r.order = map[uint32]*port{}, nil
			return r.miss(err, "net.interfaces", "switch.ports")
		}
	}
	r.namePorts()
	if err := r.addresses(); err != nil {
		return r.miss(err, "net.interfaces", "switch.ports")
	}
	r.portFacts()
	return nil
}

// namePorts gives every port one name that no other has: what the device calls it for short, or
// else its description.
func (r *run) namePorts() {
	short := map[string]int{}
	for _, p := range r.ports {
		short[p.name]++
	}
	seen := map[string]int{}
	for _, i := range r.order {
		p := r.ports[i]
		if p.name == "" || short[p.name] > 1 && p.descr != "" {
			p.name = p.descr
		}
		if p.name == "" {
			p.name = fmt.Sprintf("port %d", p.index)
		}
		p.name = uniq(seen, p.name)
	}
}

// addresses reads the addresses of the interfaces. Many switches list only those of the part that
// forwards, and not the management port's.
func (r *run) addresses() error {
	type addr struct {
		at   uint32
		bits int
	}
	list := map[netip.Addr]*addr{}
	ip := func(ix []uint32) (netip.Addr, bool) {
		if len(ix) != 4 || ix[0] > 255 || ix[1] > 255 || ix[2] > 255 || ix[3] > 255 {
			return netip.Addr{}, false
		}
		return netip.AddrFrom4([4]byte{byte(ix[0]), byte(ix[1]), byte(ix[2]), byte(ix[3])}), true
	}
	err := r.column(ipIfIndex, maxPorts, func(ix []uint32, v gosnmp.SnmpPDU) {
		if a, ok := ip(ix); ok && !a.IsLoopback() && !a.IsUnspecified() {
			list[a] = &addr{at: uint32(number(v)), bits: 32}
		}
	})
	if err != nil {
		return err
	}
	if err := r.column(ipMask, maxPorts, func(ix []uint32, v gosnmp.SnmpPDU) {
		a, ok := ip(ix)
		if !ok || list[a] == nil {
			return
		}
		if s, _ := v.Value.(string); net.ParseIP(s).To4() != nil {
			list[a].bits, _ = net.IPMask(net.ParseIP(s).To4()).Size()
		}
	}); err != nil {
		return err
	}
	all := make([]netip.Addr, 0, len(list))
	for a := range list {
		all = append(all, a)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Less(all[j]) })
	for _, a := range all {
		if p := r.ports[list[a].at]; p != nil {
			p.addrs = append(p.addrs, fmt.Sprintf("%s/%d", a, list[a].bits))
		}
	}
	return nil
}

// listed tells whether an interface goes into the lists: not the ones that are only inside the
// device.
func (p *port) listed() bool {
	return p.typ != 24 && !strings.HasPrefix(strings.ToLower(p.name), "null")
}

// portFacts makes the facts and the address index of the ports.
func (r *run) portFacts() {
	var ifaces, more []any
	addrs := []model.ObservedAddress{}
	for _, i := range r.order {
		p := r.ports[i]
		if !p.listed() {
			continue
		}
		master := ""
		if l := r.ports[p.lag]; l != nil && l != p && l.kindOf() == "bond" {
			master = l.name
		}
		list := make([]any, 0, len(p.addrs))
		for _, a := range p.addrs {
			list = append(list, a)
			addrs = append(addrs, addressRow(p.name, a, p.mac))
		}
		if len(p.addrs) == 0 && p.mac != "" {
			addrs = append(addrs, addressRow(p.name, "", p.mac))
		}
		ifaces = append(ifaces, row{
			"name": p.name, "mac": p.mac, "permanent_mac": "", "mtu": p.mtu, "state": states[p.oper], "speed_mbps": p.speed,
			"duplex": map[int64]string{2: "half", 3: "full"}[p.duplex], "driver": "", "kind": p.kindOf(), "master": master, "pci_slot": "", "addresses": list,
		})
		// A port that has been as it is since the device started counts 0.
		changed := ""
		if p.changed > 0 && p.changed <= r.uptime {
			changed = r.now.Add(-time.Duration((r.uptime - p.changed) * float64(time.Second))).UTC().Format(time.RFC3339)
		}
		more = append(more, row{"port": p.name, "alias": p.alias, "admin_state": states[p.admin], "last_change": changed})
	}
	r.setRows("net.interfaces", ifaces)
	r.setRows("switch.ports", more)
	r.res.Addresses = addrs
}

// traffic reads the counters of the sockets that are up and of the port channels. What went
// through since the reading before is worked out by who keeps that one.
func (r *run) traffic() error {
	if len(r.ports) == 0 {
		return nil
	}
	for _, c := range []struct {
		oid string
		f   func(p *port, v float64)
	}{
		{ifInOctets, func(p *port, v float64) { p.count.RxBytes, p.counted = v, true }},
		{ifOutOctets, func(p *port, v float64) { p.count.TxBytes = v }},
		{ifInErrors, func(p *port, v float64) { p.count.RxErrors = v }},
		{ifOutErrors, func(p *port, v float64) { p.count.TxErrors = v }},
		{ifInDrops, func(p *port, v float64) { p.count.RxDropped = v }},
		{ifOutDrops, func(p *port, v float64) { p.count.TxDropped = v }},
	} {
		err := r.each(c.oid, func(p *port, v gosnmp.SnmpPDU) {
			n, _ := gosnmp.ToBigInt(v.Value).Float64()
			c.f(p, n)
		})
		if err != nil {
			return r.miss(err, "net.traffic")
		}
	}
	n := &collect.Counters{Uptime: r.uptime, Net: map[string]collect.NetCount{}}
	for _, p := range r.ports {
		if k := p.kindOf(); p.counted && p.oper == 1 && p.listed() && (k == "" || k == "bond") {
			n.Net[p.name] = p.count
		}
	}
	if len(n.Net) == 0 {
		return r.miss(nil, "net.traffic")
	}
	r.res.Counters = n
	return nil
}
