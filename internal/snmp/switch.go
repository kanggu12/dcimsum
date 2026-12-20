package snmp

import (
	"cmp"
	"encoding/hex"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/gosnmp/gosnmp"

	"github.com/kanggu12/dcimsum/internal/model"
)

// LLDP-MIB: the neighbors, by a time mark, the number of the local port and the number of the
// neighbor at it; and what the numbers of the local ports mean.
const (
	lldpRem          = ".1.0.8802.1.1.2.1.4.1.1."
	lldpChassisType  = lldpRem + "4"
	lldpChassis      = lldpRem + "5"
	lldpPortType     = lldpRem + "6"
	lldpPort         = lldpRem + "7"
	lldpPortDescr    = lldpRem + "8"
	lldpSysName      = lldpRem + "9"
	lldpSysDescr     = lldpRem + "10"
	lldpMgmt         = ".1.0.8802.1.1.2.1.4.2.1.3"
	lldpLocPortType  = ".1.0.8802.1.1.2.1.3.7.1.2"
	lldpLocPort      = ".1.0.8802.1.1.2.1.3.7.1.3"
	lldpLocPortDescr = ".1.0.8802.1.1.2.1.3.7.1.4"
)

// BRIDGE-MIB and Q-BRIDGE-MIB: the interface of each port as the bridge numbers them, the VLANs
// and the addresses learned.
const (
	basePortIfIndex = ".1.3.6.1.2.1.17.1.4.1.2"
	bridgeMACs      = ".1.3.6.1.2.1.17.4.3.1.2"
	vlanMACs        = ".1.3.6.1.2.1.17.7.1.2.2.1.2"
	vlanFilterID    = ".1.3.6.1.2.1.17.7.1.4.2.1.3"
	vlanTagged      = ".1.3.6.1.2.1.17.7.1.4.2.1.4"
	vlanUntagged    = ".1.3.6.1.2.1.17.7.1.4.2.1.5"
	vlanName        = ".1.3.6.1.2.1.17.7.1.4.3.1.1"
	portVLAN        = ".1.3.6.1.2.1.17.7.1.4.5.1.1"
	// Cisco's own list of VLANs (CISCO-VTP-MIB), for switches that do not have the one above.
	ciscoVLANName = ".1.3.6.1.4.1.9.9.46.1.3.1.1.4"
)

// POWER-ETHERNET-MIB: what each port gives, and the power of each supply in all.
const (
	poeDetection = ".1.3.6.1.2.1.105.1.1.1.6"
	poeClass     = ".1.3.6.1.2.1.105.1.1.1.10"
	poeBudget    = ".1.3.6.1.2.1.105.1.3.1.1.2"
	poeUsed      = ".1.3.6.1.2.1.105.1.3.1.1.4"
)

const (
	maxNeighbors = 4096
	maxVLANs     = 4096
	// maxMACs is the most learned addresses that are read: a core switch can hold more, and they
	// are behind ports to other switches, where they say nothing of what is plugged in.
	maxMACs = 100_000
	// portMACs is the most addresses of one port that are kept one by one. A host with its virtual
	// machines has fewer; a port with more is the way to another switch.
	portMACs = 64
	// ciscoVLANs is how many VLANs of a Cisco switch are asked one after another.
	ciscoVLANs = 128
)

// neighbor is what LLDP heard at a port.
type neighbor struct {
	local                        uint32
	chassisType, portType        int64
	chassis, port                []byte
	portDescr, name, descr, mgmt string
}

// neighbors reads what LLDP heard.
func (r *run) neighbors() error {
	list := map[[3]uint32]*neighbor{}
	var order [][3]uint32
	at := func(ix []uint32) *neighbor {
		if len(ix) < 3 {
			return &neighbor{}
		}
		k := [3]uint32{ix[0], ix[1], ix[2]}
		if list[k] == nil {
			list[k] = &neighbor{local: ix[1]}
			order = append(order, k)
		}
		return list[k]
	}
	raw := func(v gosnmp.SnmpPDU) []byte { b, _ := v.Value.([]byte); return b }
	for i, c := range []struct {
		oid string
		f   func(n *neighbor, v gosnmp.SnmpPDU)
	}{
		{lldpChassisType, func(n *neighbor, v gosnmp.SnmpPDU) { n.chassisType = number(v) }},
		{lldpChassis, func(n *neighbor, v gosnmp.SnmpPDU) { n.chassis = raw(v) }},
		{lldpPortType, func(n *neighbor, v gosnmp.SnmpPDU) { n.portType = number(v) }},
		{lldpPort, func(n *neighbor, v gosnmp.SnmpPDU) { n.port = raw(v) }},
		{lldpPortDescr, func(n *neighbor, v gosnmp.SnmpPDU) { n.portDescr = text(v) }},
		{lldpSysName, func(n *neighbor, v gosnmp.SnmpPDU) { n.name = text(v) }},
		{lldpSysDescr, func(n *neighbor, v gosnmp.SnmpPDU) { n.descr = text(v) }},
	} {
		if err := r.column(c.oid, maxNeighbors, func(ix []uint32, v gosnmp.SnmpPDU) { c.f(at(ix), v) }); err != nil {
			return r.miss(err, "lldp.neighbors")
		}
		if i == 0 && len(list) == 0 {
			break
		}
	}
	names, err := r.lldpPorts()
	if err != nil {
		return r.miss(err, "lldp.neighbors")
	}
	if len(names) == 0 && len(list) == 0 {
		// No neighbor and no local port either: the device does not speak LLDP.
		return r.miss(nil, "lldp.neighbors")
	}
	// The management address is in the row's index: its kind, its length and itself.
	if len(list) > 0 {
		if err := r.column(lldpMgmt, 4*maxNeighbors, func(ix []uint32, _ gosnmp.SnmpPDU) {
			if len(ix) < 5 {
				return
			}
			n := list[[3]uint32{ix[0], ix[1], ix[2]}]
			b := make([]byte, 0, len(ix)-5)
			for _, x := range ix[5:] {
				b = append(b, byte(x))
			}
			// The first IPv4 one, as a device gives one of each.
			if a, ok := netip.AddrFromSlice(b); ok && n != nil && (n.mgmt == "" || a.Is4() && strings.Contains(n.mgmt, ":")) {
				n.mgmt = a.String()
			}
		}); err != nil {
			return r.miss(err, "lldp.neighbors")
		}
	}
	rows := []any{}
	obs := []model.ObservedNeighbor{}
	seen := map[string]int{}
	for _, k := range order {
		n := list[k]
		local := cmp.Or(names[n.local], strconv.FormatUint(uint64(n.local), 10))
		chassis, port := lldpID(n.chassisType, 4, 5, n.chassis), lldpID(n.portType, 3, 4, n.port)
		rows = append(rows, row{
			// Two neighbors at one port (through a switch that does not stop LLDP) get #2.
			"local_port": uniq(seen, local), "protocol": "LLDP", "chassis_id": chassis, "system_name": n.name, "system_description": n.descr,
			"port_id": port, "port_description": n.portDescr, "mgmt_address": n.mgmt,
		})
		obs = append(obs, model.ObservedNeighbor{LocalPort: local, ChassisID: chassis, SystemName: n.name, PortID: port, PortDescr: n.portDescr, MgmtAddress: n.mgmt})
	}
	r.res.Facts["lldp.neighbors"] = rows
	r.res.Neighbors = obs
	return nil
}

// lldpID writes the name of a chassis or a port by its type: a MAC address, a network address, or
// text. Chassis and ports number the types differently.
func lldpID(typ, macType, netType int64, b []byte) string {
	switch typ {
	case macType:
		if s := mac(b); s != "" {
			return s
		}
	case netType:
		// The first byte says which kind of address it is.
		if len(b) > 1 {
			if a, ok := netip.AddrFromSlice(b[1:]); ok {
				return a.String()
			}
		}
	}
	if printable(b) {
		return text(gosnmp.SnmpPDU{Value: b})
	}
	return hex.EncodeToString(b)
}

// lldpPorts are the names of the local ports by LLDP's numbers for them. The standard lets a device
// number them as it likes, and says only how each calls itself.
func (r *run) lldpPorts() (map[uint32]string, error) {
	type local struct {
		typ   int64
		id    []byte
		descr string
	}
	list := map[uint32]*local{}
	at := func(ix []uint32) *local {
		if list[ix[0]] == nil {
			list[ix[0]] = &local{}
		}
		return list[ix[0]]
	}
	for _, c := range []struct {
		oid string
		f   func(l *local, v gosnmp.SnmpPDU)
	}{
		{lldpLocPortType, func(l *local, v gosnmp.SnmpPDU) { l.typ = number(v) }},
		{lldpLocPort, func(l *local, v gosnmp.SnmpPDU) { l.id, _ = v.Value.([]byte) }},
		{lldpLocPortDescr, func(l *local, v gosnmp.SnmpPDU) { l.descr = text(v) }},
	} {
		if err := r.column(c.oid, maxPorts, func(ix []uint32, v gosnmp.SnmpPDU) { c.f(at(ix), v) }); err != nil {
			return nil, err
		}
	}
	// The ports by each thing they may be called by.
	byName, byMAC := map[string]*port{}, map[string]*port{}
	for _, i := range r.order {
		p := r.ports[i]
		for _, s := range []string{p.name, p.descr} {
			if s != "" && byName[s] == nil {
				byName[s] = p
			}
		}
		if p.mac != "" && p.kindOf() == "" {
			if byMAC[p.mac] != nil {
				// Switches that give all their ports one address: it tells none apart.
				byMAC[p.mac] = &port{}
			} else {
				byMAC[p.mac] = p
			}
		}
	}
	out := map[uint32]string{}
	for n, l := range list {
		id := lldpID(l.typ, 3, 4, l.id)
		p := byName[id]
		if p == nil {
			p = byName[l.descr]
		}
		if p == nil && l.typ == 3 && byMAC[id] != nil && byMAC[id].name != "" {
			p = byMAC[id]
		}
		if p == nil {
			// Most number them as IF-MIB does.
			p = r.ports[n]
		}
		if p != nil {
			out[n] = p.name
		} else {
			out[n] = cmp.Or(id, l.descr)
		}
	}
	// A device may give neighbors and no list of its ports.
	if len(list) == 0 {
		for n, p := range r.ports {
			if p.listed() {
				out[n] = p.name
			}
		}
		if r.res.Neighbors == nil && len(out) > 0 {
			return out, nil
		}
	}
	return out, nil
}

// basePorts reads the interface of each port of the bridge, once.
func (r *run) basePorts() error {
	if r.base != nil {
		return nil
	}
	base := map[uint32]uint32{}
	if err := r.column(basePortIfIndex, maxPorts, func(ix []uint32, v gosnmp.SnmpPDU) { base[ix[0]] = uint32(number(v)) }); err != nil {
		return err
	}
	r.base = base
	return nil
}

// bridged is the name of a port of the bridge; empty for one that is none of the interfaces.
func (r *run) bridged(n uint32) string {
	if p := r.ports[r.base[n]]; p != nil {
		return p.name
	}
	return ""
}

// vlans reads the VLANs and which each port is in.
func (r *run) vlans() error {
	keys := []string{"switch.vlans", "switch.port_vlans"}
	if err := r.basePorts(); err != nil {
		return r.miss(err, keys...)
	}
	if len(r.base) == 0 {
		// It bridges nothing: it has no VLANs either.
		return r.miss(nil, keys...)
	}
	names := map[int64]string{}
	last := func(ix []uint32) int64 { return int64(ix[len(ix)-1]) }
	if err := r.column(vlanName, maxVLANs, func(ix []uint32, v gosnmp.SnmpPDU) { names[last(ix)] = text(v) }); err != nil {
		return r.miss(err, keys...)
	}
	if len(names) == 0 && r.enterprise == 9 {
		if err := r.column(ciscoVLANName, maxVLANs, func(ix []uint32, v gosnmp.SnmpPDU) { names[last(ix)] = text(v) }); err != nil {
			return r.miss(err, keys...)
		}
	}
	pvid := map[uint32]int64{}
	if err := r.column(portVLAN, maxPorts, func(ix []uint32, v gosnmp.SnmpPDU) { pvid[ix[0]] = number(v) }); err != nil {
		return r.miss(err, keys...)
	}
	in := map[uint32]map[int64]bool{}
	if err := r.column(vlanTagged, maxVLANs, func(ix []uint32, v gosnmp.SnmpPDU) {
		b, _ := v.Value.([]byte)
		if _, ok := names[last(ix)]; !ok {
			names[last(ix)] = ""
		}
		portSet(b, func(p uint32) {
			// A bit for a port the bridge does not have says nothing, and 64 KB of them in
			// every VLAN took gigabytes.
			if _, ok := r.base[p]; !ok {
				return
			}
			if in[p] == nil {
				in[p] = map[int64]bool{}
			}
			in[p][last(ix)] = true
		})
	}); err != nil {
		return r.miss(err, keys...)
	}
	// What a port sends without a tag is in both lists: the rest goes out tagged.
	if err := r.column(vlanUntagged, maxVLANs, func(ix []uint32, v gosnmp.SnmpPDU) {
		b, _ := v.Value.([]byte)
		portSet(b, func(p uint32) { delete(in[p], last(ix)) })
	}); err != nil {
		return r.miss(err, keys...)
	}
	var ids []int64
	for id := range names {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var rows []any
	for _, id := range ids {
		rows = append(rows, row{"vlan": id, "name": names[id]})
	}
	r.setRows("switch.vlans", rows)
	rows = nil
	for _, n := range sortedKeys(r.base) {
		name := r.bridged(n)
		if _, ok := pvid[n]; name == "" || !ok && len(in[n]) == 0 {
			continue
		}
		var tagged []int64
		for id := range in[n] {
			tagged = append(tagged, id)
		}
		rows = append(rows, row{"port": name, "vlan": pvid[n], "tagged": ranges(tagged)})
	}
	r.setRows("switch.port_vlans", rows)
	return r.miss(nil, keys...)
}

// sortedKeys are a map's keys in order, so that a device reads the same twice.
func sortedKeys[T any](m map[uint32]T) []uint32 {
	out := make([]uint32, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// learned is the addresses each port has learned, with the VLANs of each.
type learned map[string]map[string][]int64

func (l learned) add(port, mac string, vlan int64) {
	if port == "" || mac == "" {
		return
	}
	if l[port] == nil {
		l[port] = map[string][]int64{}
	}
	if !slices.Contains(l[port][mac], vlan) {
		l[port][mac] = append(l[port][mac], vlan)
	}
}

// macs reads the addresses the switch learned at its ports.
func (r *run) macs() error {
	if err := r.basePorts(); err != nil {
		return r.miss(err, "switch.macs")
	}
	// The table counts VLANs by a number of its own, which most switches make the VLAN itself.
	vlanOf := map[int64]int64{}
	if err := r.column(vlanFilterID, maxVLANs, func(ix []uint32, v gosnmp.SnmpPDU) { vlanOf[number(v)] = int64(ix[len(ix)-1]) }); err != nil {
		return r.miss(err, "switch.macs")
	}
	all := learned{}
	err := r.column(vlanMACs, maxMACs, func(ix []uint32, v gosnmp.SnmpPDU) {
		if len(ix) != 7 {
			return
		}
		id, ok := vlanOf[int64(ix[0])]
		if !ok {
			id = int64(ix[0])
		}
		// Port 0 is the switch itself, or a port it does not know any more.
		all.add(r.bridged(uint32(number(v))), macOf(ix), id)
	})
	if err == nil && len(all) == 0 && r.enterprise == 9 {
		err = r.ciscoMACs(all)
	}
	if err == nil && len(all) == 0 {
		// A bridge without VLANs has the plain table.
		err = r.column(bridgeMACs, maxMACs, func(ix []uint32, v gosnmp.SnmpPDU) { all.add(r.bridged(uint32(number(v))), macOf(ix), 0) })
	}
	// What was read of a table that is longer than that is still right for the ports it names,
	// but not how many there are: a port cut short would look like one with a server.
	if err != nil {
		return r.miss(err, "switch.macs")
	}
	if len(r.base) == 0 && len(all) == 0 {
		return r.miss(nil, "switch.macs")
	}
	rows, few := []any{}, []model.ObservedMAC{}
	for _, i := range r.order {
		name := r.ports[i].name
		at := all[name]
		if len(at) == 0 {
			continue
		}
		var vlans []int64
		for mac, in := range at {
			for _, v := range in {
				if v != 0 {
					vlans = append(vlans, v)
				}
				if len(at) <= portMACs {
					few = append(few, model.ObservedMAC{Port: name, MAC: mac, VLAN: v})
				}
			}
		}
		rows = append(rows, row{"port": name, "macs": int64(len(at)), "vlans": ranges(vlans)})
	}
	r.res.Facts["switch.macs"] = rows
	r.res.MACs = few
	return nil
}

// ciscoMACs reads the addresses of a Cisco switch that keeps a table for each VLAN: it answers
// with the table of VLAN 10 to the community "name@10", or in the context "vlan-10" with version
// 3.
func (r *run) ciscoMACs(all learned) error {
	var ids []uint32
	if err := r.column(ciscoVLANName, maxVLANs, func(ix []uint32, _ gosnmp.SnmpPDU) {
		// 1002 to 1005 are Token Ring's and FDDI's, which every switch lists and none has.
		if id := ix[len(ix)-1]; id < 1002 || id > 1005 {
			ids = append(ids, id)
		}
	}); err != nil {
		return err
	}
	for _, id := range ids[:min(len(ids), ciscoVLANs)] {
		if err := r.ciscoVLAN(all, id); err != nil {
			// A VLAN with no port has no table, and no answer either. The switch itself not
			// answering is another thing.
			if lost(err) || errors.Is(err, errSilent) {
				if !r.alive() {
					return errSilent
				}
				continue
			}
			return err
		}
	}
	return nil
}

// ciscoVLAN reads the table of one VLAN.
func (r *run) ciscoVLAN(all learned, id uint32) error {
	c, end, err := dialAs(r.ctx, r.t, strconv.FormatUint(uint64(id), 10))
	if err != nil {
		return err
	}
	defer end()
	c.rows = r.rows
	// Each VLAN numbers its own ports.
	base := map[uint32]uint32{}
	if err := c.column(basePortIfIndex, maxPorts, func(ix []uint32, v gosnmp.SnmpPDU) { base[ix[0]] = uint32(number(v)) }); err != nil {
		return err
	}
	err = c.column(bridgeMACs, maxMACs, func(ix []uint32, v gosnmp.SnmpPDU) {
		if p := r.ports[base[uint32(number(v))]]; p != nil {
			all.add(p.name, macOf(ix), int64(id))
		}
	})
	r.raw.Write(c.raw.Bytes()[:min(c.raw.Len(), max(maxRaw-r.raw.Len(), 0))])
	return err
}

// poe reads the power a switch gives over its ports. Most give none, and have no such table.
func (r *run) poe() error {
	type at struct{ group, port uint32 }
	state, class := map[at]int64{}, map[at]int64{}
	var order []at
	if err := r.column(poeDetection, maxPorts, func(ix []uint32, v gosnmp.SnmpPDU) {
		if len(ix) == 2 {
			state[at{ix[0], ix[1]}] = number(v)
			order = append(order, at{ix[0], ix[1]})
		}
	}); err != nil || len(order) == 0 {
		return err
	}
	if err := r.column(poeClass, maxPorts, func(ix []uint32, v gosnmp.SnmpPDU) {
		if len(ix) == 2 {
			class[at{ix[0], ix[1]}] = number(v)
		}
	}); err != nil {
		return err
	}
	sum := func(oid string) (float64, error) {
		var w float64
		return w, r.column(oid, 64, func(_ []uint32, v gosnmp.SnmpPDU) { w += float64(number(v)) })
	}
	budget, err := sum(poeBudget)
	if err != nil {
		return err
	}
	used, err := sum(poeUsed)
	if err != nil {
		return err
	}
	var rows []any
	seen := map[string]int{}
	for _, k := range order {
		s := map[int64]string{1: "off", 2: "searching", 3: "delivering", 4: "fault", 5: "searching", 6: "fault"}[state[k]]
		// Classes are told as 1 for class 0, and mean something only for a port that gives power.
		n := int64(0)
		if state[k] == 3 && class[k] > 0 {
			n = class[k] - 1
		}
		rows = append(rows, row{"port": uniq(seen, r.poePort(k.group, k.port)), "state": s, "class": n})
	}
	r.setRows("switch.poe", rows)
	r.res.Facts["switch.poe_watts"] = used
	if budget > 0 {
		r.res.Facts["switch.poe_budget_watts"] = budget
	}
	return nil
}

// poePort is the name of a port that gives power. The table numbers them by group and port, and
// leaves open how those are the interfaces'; the numbers of IF-MIB and of the bridge are what
// switches use, and a stack's are its ports' names.
func (r *run) poePort(group, n uint32) string {
	if p := r.ports[n]; p != nil && p.kindOf() == "" {
		return p.name
	}
	if name := r.bridged(n); name != "" {
		return name
	}
	g, m := strconv.FormatUint(uint64(group), 10), strconv.FormatUint(uint64(n), 10)
	for _, i := range r.order {
		// Gi2/0/7 is port 7 of group 2.
		name := r.ports[i].name
		digits := strings.IndexFunc(name, func(c rune) bool { return c >= '0' && c <= '9' })
		if digits >= 0 && strings.Contains(name, "/") && strings.HasPrefix(name[digits:], g+"/") && strings.HasSuffix(name, "/"+m) {
			return name
		}
	}
	return g + "/" + m
}
