package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"iter"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/catalog"
	"github.com/kanggu12/dcimsum/internal/drift"
	"github.com/kanggu12/dcimsum/internal/model"
)

// What LLDP says about who is plugged in where, led back to the devices on record: which device a
// neighbor is, a device's ports as it and the others see them, and the links that no cable on
// record stands for.

// peerFinder leads what LLDP saw at the other end of a port back to a device on record. Made once
// for a request: it reads the names every device goes by, and the rest as it is asked.
type peerFinder struct {
	ctx context.Context
	q   querier
	// names are the devices by the short form of each name they go by, and all the names of each
	// device; kinds and shown are the kind and the name on record of each.
	names map[string][]goesBy
	all   map[int64][]string
	kinds map[int64]string
	shown map[int64]string
	// What was found by a chassis or an address, kept: the 48 ports of an unknown switch ask 48
	// times.
	byMAC, byAddr map[string]int64
}

type goesBy struct {
	id   int64
	name string
}

func newPeerFinder(ctx context.Context, q querier) (*peerFinder, error) {
	f := &peerFinder{ctx: ctx, q: q, names: map[string][]goesBy{}, all: map[int64][]string{}, kinds: map[int64]string{}, shown: map[int64]string{},
		byMAC: map[string]int64{}, byAddr: map[string]int64{}}
	add := func(id int64, name string) {
		if short := drift.ShortHost(name); short != "" {
			f.names[short] = append(f.names[short], goesBy{id, name})
			f.all[id] = append(f.all[id], name)
		}
	}
	rows, err := q.QueryContext(ctx, "SELECT id, kind, name, recorded_hostname FROM devices")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var kind, name, rec string
		if err := rows.Scan(&id, &kind, &name, &rec); err != nil {
			rows.Close()
			return nil, err
		}
		f.kinds[id], f.shown[id] = kind, name
		add(id, name)
		add(id, rec)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	// The list of keys is the index's own (facts_search), in its order, so that SQLite can use it.
	rows, err = q.QueryContext(ctx, `SELECT device_id, ifnull(json_extract(value, '$'), '') FROM facts
		WHERE key IN ('os.hostname', 'os.fqdn', 'system.serial', 'bmc.system.serial', 'system.product') AND (key = 'os.hostname' OR key = 'os.fqdn')`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return nil, err
		}
		add(id, name)
	}
	return f, closeRows(rows)
}

// find is the device a neighbor is, or 0 when none on record is, or when several could be.
func (f *peerFinder) find(n *model.ObservedNeighbor) (int64, error) {
	var ids []int64
	for _, g := range f.names[drift.ShortHost(n.SystemName)] {
		if !slices.Contains(ids, g.id) && drift.SameHost(g.name, n.SystemName) {
			ids = append(ids, g.id)
		}
	}
	if len(ids) == 1 {
		return ids[0], nil
	}
	// No device of that name, or two (web1 in two domains): the chassis and the address settle it.
	id, err := f.byHardware(n.ChassisID, n.MgmtAddress)
	if err != nil || len(ids) == 0 || slices.Contains(ids, id) {
		return id, err
	}
	return 0, nil
}

// byHardware is the device that has a chassis's address on one of its interfaces, or answers at a
// management address.
func (f *peerFinder) byHardware(chassis, mgmt string) (int64, error) {
	mac := strings.ToLower(strings.TrimSpace(chassis))
	if mac != "" {
		id, ok := f.byMAC[mac]
		if !ok {
			var err error
			if strings.HasPrefix(mac, "0x") {
				id, err = deviceByGUID(f.ctx, f.q, mac)
			} else {
				id, err = deviceByMAC(f.ctx, f.q, mac)
			}
			if err != nil {
				return 0, err
			}
			f.byMAC[mac] = id
		}
		if id != 0 {
			return id, nil
		}
	}
	if mgmt == "" {
		return 0, nil
	}
	id, ok := f.byAddr[mgmt]
	if !ok {
		var err error
		if id, err = deviceByAddress(f.ctx, f.q, mgmt); err != nil {
			return 0, err
		}
		f.byAddr[mgmt] = id
	}
	return id, nil
}

// sole is the one device a query finds, or 0 when it finds none or several.
func sole(ctx context.Context, q querier, query string, args ...any) (int64, error) {
	rows, err := q.QueryContext(ctx, query+" LIMIT 2", args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil || len(ids) != 1 {
		return 0, err
	}
	return ids[0], nil
}

// deviceByMAC is the device collection saw a hardware address on.
func deviceByMAC(ctx context.Context, q querier, mac string) (int64, error) {
	return sole(ctx, q, "SELECT DISTINCT device_id FROM observed_addresses WHERE mac = ?", mac)
}

// deviceByGUID is the device an InfiniBand node is, by the cables on record: the one that most of the
// cables lead to whose ports see the node. A switch that nobody gave a name on the fabric is known
// this way from its first cable on. Two devices with as many say nothing.
func deviceByGUID(ctx context.Context, q querier, guid string) (int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT n.local_port, n.local_alias, e.port, o.device_id FROM observed_neighbors n
		JOIN cable_ends e ON e.device_id = n.device_id JOIN cable_ends o ON o.cable_id = e.cable_id AND o.side <> e.side
		WHERE n.chassis_key = ?`, guid)
	if err != nil {
		return 0, err
	}
	votes := map[int64]int{}
	for rows.Next() {
		var local, alias, port string
		var peer int64
		if err := rows.Scan(&local, &alias, &port, &peer); err != nil {
			rows.Close()
			return 0, err
		}
		if k := drift.PortKey(port); k == drift.PortKey(local) || alias != "" && k == drift.PortKey(alias) {
			votes[peer]++
		}
	}
	if err := closeRows(rows); err != nil {
		return 0, err
	}
	var best int64
	most, tied := 0, false
	for id, n := range votes {
		switch {
		case n > most:
			best, most, tied = id, n, false
		case n == most:
			tied = true
		}
	}
	if tied {
		return 0, nil
	}
	return best, nil
}

// deviceByAddress is the device reached at an address, or that collection saw have it. Addresses
// seen are stored with their prefix length ("10.0.0.5/24"), and '0' follows '/'.
func deviceByAddress(ctx context.Context, q querier, addr string) (int64, error) {
	return sole(ctx, q, `SELECT id FROM devices WHERE host_ip = ? OR bmc_address = ? OR snmp_address = ?
		UNION SELECT device_id FROM observed_addresses WHERE address = ? OR (address > ? || '/' AND address < ? || '0')`, addr, addr, addr, addr, addr, addr)
}

// peerOf is what drift asks for one neighbor: its device by hardware alone, as the names are
// compared there.
func peerOf(ctx context.Context, q querier, chassis, mgmt string) (int64, error) {
	f := peerFinder{ctx: ctx, q: q, byMAC: map[string]int64{}, byAddr: map[string]int64{}}
	return f.byHardware(chassis, mgmt)
}

// SeenPeer is what LLDP sees at the far side of a port, or what answers there over InfiniBand.
type SeenPeer struct {
	// DeviceID is the device on record it is, 0 when none is known to be.
	DeviceID   int64  `json:"device_id"`
	DeviceName string `json:"device_name"`
	// SystemName is the name the neighbor gives itself.
	SystemName  string `json:"system_name"`
	Port        string `json:"port"`
	ChassisID   string `json:"chassis_id"`
	MgmtAddress string `json:"mgmt_address"`
	// By is whose LLDP says so: own (the device whose port it is), peer (the one at the far side,
	// which sees itself plugged in here) or both. mac is not LLDP's word: the switch of the two has
	// learned the other's MAC address at its port, so it is somewhere behind that port, and
	// something without a record may be in between.
	By string `json:"by" enum:"own,peer,both,mac"`
	// Medium is what the link is: the cable to record for it is of that kind.
	Medium string `json:"medium" enum:"ethernet,infiniband"`
	// Stale is set when the last collection of the device that saw it failed, so it may be gone.
	Stale bool `json:"stale"`
}

// DevicePort is one port of a device, with the cable on record and what LLDP says is there, from
// this device and from the devices that see themselves plugged into it. A switch that is not
// collected from has its ports from the second.
type DevicePort struct {
	Port  string       `json:"port"`
	Cable *model.Cable `json:"cable,omitempty"`
	// Peer is the cable's other end; left out when it is not on record.
	Peer *model.CableEnd `json:"peer,omitempty"`
	// Far is where the way goes on to beyond the patch panels at the peer: the device's port it
	// ends at. LLDP sees through a panel, and what is seen is held against this end.
	Far  *model.CableEnd `json:"far,omitempty" doc:"Where the cable's way ends beyond the patch panels with paired ports it goes through: the device's port at its far end. Left out when the peer is no such panel, or the way stops before a device."`
	Seen []SeenPeer      `json:"seen" nullable:"false" doc:"What LLDP says is at the port, from either side, or where it says nothing, what a switch's MAC table does."`
	// State compares the two: matches, differs, unrecorded (LLDP sees a neighbor, and no cable or
	// only its near end is on record), learned (the same, by a MAC table alone) or unseen (a
	// cable, and nothing to hold against it). A MAC table can match a cable, and never differs.
	// free is a port with nothing at it, given only when asked for.
	State string `json:"state" enum:"matches,differs,unrecorded,learned,unseen,free"`
	// Type is known of a port that nothing was read from, by the device's model.
	Type string `json:"type,omitempty" doc:"What plugs in, by NetBox's name for the type, for a port that is known from the device's model. Only when the free ports are asked for."`
}

// seenAt is one neighbor with the device that saw it and whether its last collection worked.
type seenAt struct {
	model.ObservedNeighbor
	stale bool
}

// neighbors reads what LLDP saw, with whether the last run that reads it worked, the device's SSH
// run or its SNMP run: after a failed one the neighbors kept are the ones of before.
func neighbors(ctx context.Context, q querier, where string, args ...any) ([]seenAt, error) {
	// Whether the last run worked is in the row a device has of how it is now: asked of its runs, it
	// was a query for each device.
	rows, err := q.QueryContext(ctx, `SELECT n.device_id, n.local_port, n.chassis_id, n.system_name, n.port_id, n.port_descr, n.mgmt_address, n.source, n.medium, n.local_alias,
		ifnull(CASE n.source WHEN 'ssh' THEN w.ssh_ok WHEN 'snmp' THEN w.snmp_ok ELSE w.bmc_ok END, 0) = 0
		FROM observed_neighbors n LEFT JOIN device_now w ON w.device_id = n.device_id`+where+` ORDER BY n.device_id, n.source, n.local_port`, args...)
	if err != nil {
		return nil, err
	}
	var out []seenAt
	for rows.Next() {
		var n seenAt
		if err := rows.Scan(&n.DeviceID, &n.LocalPort, &n.ChassisID, &n.SystemName, &n.PortID, &n.PortDescr, &n.MgmtAddress, &n.Source, &n.Medium, &n.LocalAlias, &n.stale); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, n)
	}
	if err := closeRows(rows); err != nil || len(out) == 0 {
		return nil, err
	}
	if err := nameAsCabled(ctx, q, func(yield func(*model.ObservedNeighbor) bool) {
		for i := range out {
			if !yield(&out[i].ObservedNeighbor) {
				return
			}
		}
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// nameAsCabled calls the local port of each neighbor what its cable on record calls it, where the port
// goes by two names and the cable is at the other one.
func nameAsCabled(ctx context.Context, q querier, seen iter.Seq[*model.ObservedNeighbor]) error {
	devices := map[int64]bool{}
	for n := range seen {
		if n.LocalAlias != "" {
			devices[n.DeviceID] = true
		}
	}
	if len(devices) == 0 {
		return nil
	}
	cabled := map[portAt]bool{}
	for chunk := range slices.Chunk(anyIDs(devices), fillChunk) {
		rows, err := q.QueryContext(ctx, "SELECT device_id, port FROM cable_ends WHERE device_id IN ("+marks(len(chunk))+")", chunk...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			var port string
			if err := rows.Scan(&id, &port); err != nil {
				rows.Close()
				return err
			}
			cabled[portAt{id, drift.PortKey(port)}] = true
		}
		if err := closeRows(rows); err != nil {
			return err
		}
	}
	for n := range seen {
		if n.LocalAlias != "" && cabled[portAt{n.DeviceID, drift.PortKey(n.LocalAlias)}] && !cabled[portAt{n.DeviceID, drift.PortKey(n.LocalPort)}] {
			n.LocalPort, n.LocalAlias = n.LocalAlias, n.LocalPort
		}
	}
	return nil
}

// aliases lead the other name of a port to the one it has here, for a neighbor that sees it by that.
func aliases(lists ...[]seenAt) map[portAt]string {
	out := map[portAt]string{}
	for _, l := range lists {
		for i := range l {
			if n := &l[i]; n.LocalAlias != "" {
				out[portAt{n.DeviceID, drift.PortKey(n.LocalAlias)}] = n.LocalPort
			}
		}
	}
	return out
}

// farPort is the name of the port a neighbor is plugged in at on a device.
func farPort(n *model.ObservedNeighbor, device int64, known map[portAt]string) string {
	far := drift.PeerPort(lldp(n, device))
	if name, ok := known[portAt{device, drift.PortKey(far)}]; ok && n.Medium == model.InfiniBand {
		return name
	}
	return far
}

// lldp is a neighbor as the drift rules take it.
func lldp(n *model.ObservedNeighbor, peer int64) drift.Neighbor {
	return drift.Neighbor{LocalPort: n.LocalPort, SystemName: n.SystemName, PortID: n.PortID, PortDescr: n.PortDescr, PeerID: peer, InfiniBand: n.Medium == model.InfiniBand}
}

// seesDevice reads the neighbors other devices saw that may be this one, by a name it goes by, its
// chassis or an address; find says which of them are.
func (f *peerFinder) seesDevice(d *model.Device) ([]seenAt, error) {
	var names, macs, addrs []any
	for _, n := range f.all[d.ID] {
		names = append(names, drift.ShortHost(n))
	}
	if d.HostIP != nil {
		addrs = append(addrs, *d.HostIP)
	}
	rows, err := f.q.QueryContext(f.ctx, "SELECT mac, address FROM observed_addresses WHERE device_id = ?", d.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var mac, addr string
		if err := rows.Scan(&mac, &addr); err != nil {
			rows.Close()
			return nil, err
		}
		if mac != "" {
			macs = append(macs, mac)
		}
		if host, _, _ := strings.Cut(addr, "/"); host != "" {
			addrs = append(addrs, host)
		}
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	// An InfiniBand switch by its GUIDs, which the far ends of its cables see.
	rows, err = f.q.QueryContext(f.ctx, `SELECT DISTINCT n.chassis_key FROM cable_ends e JOIN cable_ends o ON o.cable_id = e.cable_id AND o.side <> e.side
		JOIN observed_neighbors n ON n.device_id = o.device_id WHERE e.device_id = ? AND n.medium = 'infiniband'`, d.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var guid string
		if err := rows.Scan(&guid); err != nil {
			rows.Close()
			return nil, err
		}
		macs = append(macs, guid)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	// Three lookups by index instead of one reading of every neighbor of the installation.
	where := ` WHERE n.id IN (
		SELECT id FROM observed_neighbors WHERE short_name IN (` + marks(len(names)) + `)
		UNION SELECT id FROM observed_neighbors WHERE chassis_key IN (` + marks(len(macs)) + `)
		UNION SELECT id FROM observed_neighbors WHERE mgmt_address IN (` + marks(len(addrs)) + `))`
	found, err := neighbors(f.ctx, f.q, where, slices.Concat(names, macs, addrs)...)
	if err != nil {
		return nil, err
	}
	var out []seenAt
	for _, n := range found {
		id, err := f.find(&n.ObservedNeighbor)
		if err != nil {
			return nil, err
		}
		if id == d.ID {
			out = append(out, n)
		}
	}
	return out, nil
}

// DevicePorts is every port of a device something is known about, in the order of their names.
// port narrows it to one, in any spelling of its name. free adds the ports with nothing at them, as
// far as the device is known to have them: those are the ones the next cable goes into.
func (s *Store) DevicePorts(ctx context.Context, q querier, d *model.Device, port string, free bool) ([]DevicePort, error) {
	cables, _, err := s.ListCables(ctx, q, CableFilter{DeviceID: d.ID})
	if err != nil {
		return nil, err
	}
	f, err := newPeerFinder(ctx, q)
	if err != nil {
		return nil, err
	}
	own, err := neighbors(ctx, q, " WHERE n.device_id = ?", d.ID)
	if err != nil {
		return nil, err
	}
	others, err := f.seesDevice(d)
	if err != nil {
		return nil, err
	}

	named := map[string]*DevicePort{}
	at := func(name string) *DevicePort {
		k := portKey(d.Kind, name)
		p := named[k]
		if p == nil {
			p = &DevicePort{Port: name, Seen: []SeenPeer{}}
			named[k] = p
		}
		return p
	}
	// The cables first, so that a port is called what it is on record.
	for i := range cables {
		c := &cables[i]
		// A cable between two ports of this device is at both of them.
		if c.A.DeviceID == d.ID {
			p := at(c.A.Port)
			p.Cable, p.Peer = c, c.B
		}
		if c.B != nil && c.B.DeviceID == d.ID {
			p := at(c.B.Port)
			p.Cable, p.Peer = c, &c.A
		}
	}
	// Beyond a patch panel with paired ports, the way goes on to the port at its far end
	// (patch.go). A panel's own ports have no neighbors to hold against it.
	pairs := map[int64]int64{}
	for _, p := range named {
		if p.Peer == nil || d.Kind == "patch_panel" {
			continue
		}
		n, ok := pairs[p.Peer.DeviceID]
		if !ok {
			if n, err = pairsOf(ctx, q, p.Peer.DeviceID); err != nil {
				return nil, err
			}
			pairs[p.Peer.DeviceID] = n
		}
		if n > 0 {
			if p.Far, err = farEnd(ctx, q, p.Cable.ID, d.ID, p.Port); err != nil {
				return nil, err
			}
		}
	}
	known := aliases(own, others)
	want := portKey(d.Kind, port)
	if name, ok := known[portAt{d.ID, want}]; ok {
		want = portKey(d.Kind, name)
	}
	// An InfiniBand switch's port is a number on the fabric, and may be on record by another
	// spelling of it.
	byNumber := map[string]string{}
	for _, p := range named {
		byNumber[drift.IBPortKey(p.Port)] = p.Port
	}
	// What holds against the record: what each side saw in a collection that worked.
	peers, by := map[*DevicePort][]drift.Neighbor{}, map[*DevicePort][]portAt{}
	for i := range own {
		n := &own[i]
		id, err := f.find(&n.ObservedNeighbor)
		if err != nil {
			return nil, err
		}
		p := at(n.LocalPort)
		nb := lldp(&n.ObservedNeighbor, id)
		p.Seen = append(p.Seen, SeenPeer{DeviceID: id, DeviceName: f.shown[id], SystemName: n.SystemName, Port: farPort(&n.ObservedNeighbor, id, known),
			ChassisID: n.ChassisID, MgmtAddress: n.MgmtAddress, By: "own", Medium: n.Medium, Stale: n.stale})
		if !n.stale {
			peers[p] = append(peers[p], nb)
		}
	}
	for i := range others {
		n := &others[i]
		mine := farPort(&n.ObservedNeighbor, d.ID, known)
		if mine == "" {
			continue
		}
		if name, ok := byNumber[drift.IBPortKey(mine)]; ok && n.Medium == model.InfiniBand {
			mine = name
		}
		p := at(mine)
		// The one this device sees there too is the same neighbor, said once.
		if i := slices.IndexFunc(p.Seen, func(x SeenPeer) bool {
			return x.DeviceID == n.DeviceID && drift.PortKey(x.Port) == drift.PortKey(n.LocalPort)
		}); i >= 0 {
			p.Seen[i].By, p.Seen[i].Port, p.Seen[i].Stale = "both", n.LocalPort, p.Seen[i].Stale && n.stale
		} else {
			p.Seen = append(p.Seen, SeenPeer{DeviceID: n.DeviceID, DeviceName: f.shown[n.DeviceID], SystemName: f.shown[n.DeviceID], Port: n.LocalPort, By: "peer", Medium: n.Medium, Stale: n.stale})
		}
		if !n.stale {
			by[p] = append(by[p], portAt{n.DeviceID, drift.PortKey(n.LocalPort)})
		}
	}
	// What a switch's MAC table says, at the ports where LLDP says nothing.
	learned, err := s.MACLinks(ctx, q, d.ID)
	if err != nil {
		return nil, err
	}
	for i := range learned {
		l := &learned[i]
		// The port is the switch's, or the device's own where it is known which of several it is.
		// The links of a bond are told apart by neither side.
		mine, far := l.Port, SeenPeer{DeviceID: l.DeviceID, DeviceName: l.DeviceName, SystemName: l.DeviceName, Port: l.Interface(), By: "mac", Medium: model.Ethernet}
		if l.SwitchID != d.ID {
			mine, far = l.Interface(), SeenPeer{DeviceID: l.SwitchID, DeviceName: l.SwitchName, SystemName: l.SwitchName, Port: l.Port, By: "mac", Medium: model.Ethernet}
		}
		if mine == "" {
			mine = strings.Join(l.Interfaces, ", ")
		}
		p := at(mine)
		if !slices.ContainsFunc(p.Seen, func(x SeenPeer) bool { return !x.Stale && (x.By != "mac" || x.DeviceID == far.DeviceID) }) {
			p.Seen = append(p.Seen, far)
		}
	}

	if free {
		has, err := s.portsOf(ctx, q, d)
		if err != nil {
			return nil, err
		}
		for _, h := range has {
			// The type is its model's word, for a port that nothing is read from.
			if p := at(h.name); p.Type == "" {
				p.Type = h.kind
			}
		}
	}

	list := make([]DevicePort, 0, len(named))
	for k, p := range named {
		if port != "" && k != want {
			continue
		}
		if p.State = "free"; p.Cable != nil || len(p.Seen) > 0 {
			p.State = p.compare(f, known, peers[p], by[p])
		}
		list = append(list, *p)
	}
	slices.SortFunc(list, func(a, b DevicePort) int { return naturalCompare(a.Port, b.Port) })
	return list, nil
}

// hasPort is a port a device has, with what plugs in where its model says so.
type hasPort struct{ name, kind string }

// portsOf is the ports a device is known to have: a switch's own list, or the network ports a machine has
// that are real ones; the outlets of a PDU, by its own names or as many as are on record; and the power
// supplies. Of a device that nothing is read from they are those of its model (models.go).
func (s *Store) portsOf(ctx context.Context, q querier, d *model.Device) ([]hasPort, error) {
	rows, err := q.QueryContext(ctx, "SELECT key, value FROM facts WHERE device_id = ? AND key IN ('switch.ports', 'net.interfaces', 'ib.ports', 'pdu.outlets', 'bmc.psus')", d.ID)
	if err != nil {
		return nil, err
	}
	said := map[string][]map[string]any{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			rows.Close()
			return nil, err
		}
		var list []map[string]any
		// What is not a table, from an older server, names no ports.
		if json.Unmarshal([]byte(value), &list) == nil {
			said[key] = list
		}
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	var out []hasPort
	add := func(key, column string) {
		for _, r := range said[key] {
			if name, _ := r[column].(string); name != "" {
				out = append(out, hasPort{name: name})
			}
		}
	}
	// A bond, a VLAN or a bridge has no socket. A switch lists its own among its ports, and says
	// what each is in the list of its interfaces.
	made := map[string]bool{}
	for _, r := range said["net.interfaces"] {
		name, _ := r["name"].(string)
		kind, _ := r["kind"].(string)
		made[name] = kind != "" && !socket(name, kind)
	}
	for key, column := range map[string]string{"switch.ports": "port", "net.interfaces": "name"} {
		said[key] = slices.DeleteFunc(said[key], func(r map[string]any) bool {
			name, _ := r[column].(string)
			return made[name]
		})
	}
	if add("switch.ports", "port"); len(out) == 0 {
		add("net.interfaces", "name")
	}
	// An InfiniBand port by its adapter, where the system has no interface on it: one that has ends
	// its hardware address in the port's GUID.
	for _, p := range said["ib.ports"] {
		port, _ := p["port"].(string)
		guid, _ := p["port_guid"].(string)
		tail := strings.TrimPrefix(guid, "0x")
		if port == "" || p["link_layer"] == "Ethernet" || len(tail) == 16 && slices.ContainsFunc(said["net.interfaces"], func(r map[string]any) bool {
			mac, _ := r["mac"].(string)
			return strings.HasSuffix(strings.ReplaceAll(mac, ":", ""), tail)
		}) {
			continue
		}
		out = append(out, hasPort{name: port})
	}
	// What its model has, where the device itself said nothing. A server that is read has other names for its
	// ports than the ones on its back, so that those of the model are for one that is not reached.
	of, err := s.modelPorts(ctx, q, d)
	if err != nil {
		return nil, err
	}
	group := func(groups ...string) []hasPort {
		var list []hasPort
		for _, p := range of {
			if slices.Contains(groups, p.Group) {
				for _, name := range catalog.Unfold(p.Names) {
					list = append(list, hasPort{name, p.Type})
				}
			}
		}
		return list
	}
	if len(out) == 0 && (d.Kind != "server" || d.HostIP == nil) {
		out = append(out, group("network", "console")...)
	}
	n := len(out)
	if add("pdu.outlets", "outlet"); len(out) == n {
		// As many as are on record, by the names its model has for them when it has as many.
		named := group("outlet")
		switch {
		case d.PDUOutlets == nil || int64(len(named)) == *d.PDUOutlets:
			out = append(out, named...)
		default:
			for i := range *d.PDUOutlets {
				out = append(out, hasPort{name: strconv.FormatInt(i+1, 10)})
			}
		}
	}
	n = len(out)
	if add("bmc.psus", "name"); len(out) == n && d.Kind != "pdu" {
		// Whatever its model calls them, they are numbered as a power cable is: PSU1.
		inlets := int64(len(group("inlet")))
		if d.PowerInlets != nil {
			inlets = *d.PowerInlets
		}
		for i := range inlets {
			out = append(out, hasPort{name: "PSU" + strconv.FormatInt(i+1, 10)})
		}
	}
	// A patch panel with paired ports has them all, front and rear (patch.go). One whose ports are not
	// paired has them by its model's names.
	if d.Kind == "patch_panel" {
		if d.PanelPorts != nil {
			for _, name := range panelPorts(*d.PanelPorts) {
				out = append(out, hasPort{name: name})
			}
		} else {
			out = append(out, group("front", "rear")...)
		}
	}
	return out, nil
}

// socket tells whether an interface that says it is of a kind is a port on the machine all the
// same: Linux gives an InfiniBand port the kind ipoib, as it does the ones made on it, which have
// the key of their partition after a dot (ib0.8001).
func socket(name, kind string) bool { return kind == "ipoib" && !strings.Contains(name, ".") }

// portKey is drift.PortKey for a port of a device of this kind. On a PDU it is the outlet: 7,
// Outlet 7 and outlet-07 are one.
func portKey(kind, name string) string {
	k := drift.PortKey(name)
	if kind == "pdu" {
		if o := outletKey(k); o != "" {
			return o
		}
	}
	return k
}

// compare holds the cable on record against what LLDP says from either side, by the rules the
// drift list uses. What a failed collection left behind says nothing.
func (p *DevicePort) compare(f *peerFinder, known map[portAt]string, own []drift.Neighbor, by []portAt) string {
	// Through patch panels, the neighbor is the device at the far end of the way.
	if p.Far != nil {
		far := *p
		far.Peer, far.Far = p.Far, nil
		return far.compare(f, known, own, by)
	}
	// A device behind the port is no proof of what is plugged into it: the MAC table proposes a
	// cable, and never says that one on record is wrong.
	if (p.Cable == nil || p.Peer == nil) && len(own)+len(by) == 0 && slices.ContainsFunc(p.Seen, func(x SeenPeer) bool { return x.By == "mac" }) {
		return "learned"
	}
	if p.Cable == nil || p.Peer == nil && len(own)+len(by) > 0 {
		return "unrecorded"
	}
	if len(own)+len(by) == 0 {
		// The cable's own two ends, as the switch has them: there is nothing left to look at.
		if slices.ContainsFunc(p.Seen, func(x SeenPeer) bool {
			return x.By == "mac" && x.DeviceID == p.Peer.DeviceID && drift.PortKey(x.Port) == drift.PortKey(p.Peer.Port)
		}) {
			return "matches"
		}
		return "unseen"
	}
	c := drift.Cable{PeerNames: f.all[p.Peer.DeviceID], PeerID: p.Peer.DeviceID, PeerPort: p.Peer.Port}
	for at, name := range known {
		if at.device == p.Peer.DeviceID && drift.SamePort(name, p.Peer.Port) {
			c.PeerAlias = at.port
		}
	}
	if len(own) > 0 && !slices.ContainsFunc(own, func(n drift.Neighbor) bool { return drift.PeerMatches(c, n) }) {
		return "differs"
	}
	if len(by) > 0 && !slices.Contains(by, portAt{p.Peer.DeviceID, drift.PortKey(p.Peer.Port)}) {
		return "differs"
	}
	return "matches"
}

// CableLink is two ports that LLDP, or a switch's MAC table, says are joined, with no cable on
// record between them.
type CableLink struct {
	A model.CableEnd `json:"a"`
	B model.CableEnd `json:"b"`
	// CableID is a cable that is plugged into one of the two with its other end not on record: the
	// link is that cable.
	CableID int64 `json:"cable_id,omitempty"`
	// Both is set when each side's LLDP sees the other.
	Both bool `json:"both"`
	// By is lldp for ports that tell of each other, also over InfiniBand, or mac for what only a
	// switch's MAC table says: A is behind the port B, and something without a record may be in
	// between.
	By string `json:"by" enum:"lldp,mac"`
	// Medium is what the link is: the cable to record for it is of that kind.
	Medium string `json:"medium" enum:"ethernet,infiniband"`
}

// portAt names a port of a device in the one spelling that compares.
type portAt struct {
	device int64
	port   string
}

// cabledPorts are the ports with a cable on record: the id of the cable when its other end is not
// on record, 0 when it is.
//
// numbers leads the number of an InfiniBand switch's port to the name a cable is on record at, where
// fabric says that there is InfiniBand at all.
func cabledPorts(ctx context.Context, q querier, fabric bool) (cabled map[portAt]int64, numbers map[portAt]string, err error) {
	rows, err := q.QueryContext(ctx, "SELECT cable_id, device_id, port FROM cable_ends ORDER BY cable_id, side")
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	cabled, numbers = map[portAt]int64{}, map[portAt]string{}
	// The two ends of a cable come one after the other: the second one says that the first has one.
	var last int64
	var first portAt
	for rows.Next() {
		var cable, d int64
		var port string
		if err := rows.Scan(&cable, &d, &port); err != nil {
			return nil, nil, err
		}
		at := portAt{d, drift.PortKey(port)}
		if cable == last {
			cabled[first], cabled[at] = 0, 0
		} else {
			cabled[at] = cable
		}
		last, first = cable, at
		if fabric {
			numbers[portAt{d, drift.IBPortKey(port)}] = port
		}
	}
	return cabled, numbers, rows.Err()
}

// CableLinks lists the links LLDP sees that no cable on record stands for, each once however many
// sides saw it, and after them in the same order those that only a switch's MAC table shows. A
// port that LLDP sees two different neighbors at is left out: which of the two the cable leads to
// is not known. deviceID keeps the links of one device.
func (s *Store) CableLinks(ctx context.Context, q querier, deviceID int64) ([]CableLink, error) {
	f, err := newPeerFinder(ctx, q)
	if err != nil {
		return nil, err
	}
	all, err := neighbors(ctx, q, "")
	if err != nil {
		return nil, err
	}
	fabric := slices.ContainsFunc(all, func(n seenAt) bool { return n.Medium == model.InfiniBand })
	cabled, numbers, err := cabledPorts(ctx, q, fabric)
	if err != nil {
		return nil, err
	}
	known := aliases(all)
	type pair struct{ a, b portAt }
	type found struct {
		link CableLink
		pair pair
		from int64
	}
	var links []*found
	by := map[pair]*found{}
	for i := range all {
		n := &all[i]
		if n.stale {
			continue
		}
		id, err := f.find(&n.ObservedNeighbor)
		if err != nil {
			return nil, err
		}
		far := farPort(&n.ObservedNeighbor, id, known)
		if name, ok := numbers[portAt{id, drift.IBPortKey(far)}]; ok && n.Medium == model.InfiniBand {
			far = name
		}
		here, there := portAt{n.DeviceID, drift.PortKey(n.LocalPort)}, portAt{id, drift.PortKey(far)}
		if id == 0 || there.port == "" || here == there {
			continue
		}
		// One key for a link seen from either side.
		k := pair{here, there}
		if there.device < here.device || there.device == here.device && there.port < here.port {
			k = pair{there, here}
		}
		if l := by[k]; l != nil {
			// The other side says the same; the port is called what its own device calls it.
			if l.from != n.DeviceID {
				l.link.Both = true
				if l.link.B.DeviceID == n.DeviceID {
					l.link.B.Port = n.LocalPort
				} else {
					l.link.A.Port = n.LocalPort
				}
			}
			continue
		}
		l := &found{pair: k, from: n.DeviceID, link: CableLink{By: "lldp", Medium: n.Medium,
			A: model.CableEnd{DeviceID: n.DeviceID, Port: n.LocalPort, DeviceName: f.shown[n.DeviceID]},
			B: model.CableEnd{DeviceID: id, Port: far, DeviceName: f.shown[id]},
		}}
		// Written from the machine to the switch, as people say it, whichever of the two saw it.
		if f.kinds[n.DeviceID] == "switch" && f.kinds[id] != "switch" {
			l.link.A, l.link.B = l.link.B, l.link.A
		}
		by[k] = l
		links = append(links, l)
	}
	// How many links claim each port: one that both sides see wins over those of one side.
	claims := map[portAt][]*found{}
	for _, l := range links {
		claims[l.pair.a] = append(claims[l.pair.a], l)
		claims[l.pair.b] = append(claims[l.pair.b], l)
	}
	settled := func(l *found) bool {
		for _, at := range []portAt{l.pair.a, l.pair.b} {
			for _, o := range claims[at] {
				if o != l && (o.link.Both || !l.link.Both) {
					return false
				}
			}
		}
		return true
	}
	out := []CableLink{}
	for _, l := range links {
		if deviceID != 0 && l.link.A.DeviceID != deviceID && l.link.B.DeviceID != deviceID || !settled(l) {
			continue
		}
		ca, hasA := cabled[l.pair.a]
		cb, hasB := cabled[l.pair.b]
		switch {
		case hasA && ca == 0 || hasB && cb == 0:
			// A cable on record with both ends: LLDP agrees with it, or it is a difference.
			continue
		case hasA && hasB:
			// Two cables, each with one end: which of them it is nobody can tell from here.
			continue
		case hasA:
			l.link.CableID = ca
		case hasB:
			l.link.CableID = cb
		}
		out = append(out, l.link)
	}
	learned, err := s.MACLinks(ctx, q, deviceID)
	if err != nil {
		return nil, err
	}
	// Only a link with one port on each side can be a cable, and only where neither port has one
	// nor LLDP says anything: what it says goes first.
	taken := map[pair]bool{}
	for i := range learned {
		l := &learned[i]
		iface := l.Interface()
		if iface == "" || len(l.Members) > 0 {
			continue
		}
		k := pair{portAt{l.DeviceID, drift.PortKey(iface)}, portAt{l.SwitchID, drift.PortKey(l.Port)}}
		_, hasA := cabled[k.a]
		_, hasB := cabled[k.b]
		if hasA || hasB || len(claims[k.a])+len(claims[k.b]) > 0 || taken[k] {
			continue
		}
		taken[k] = true
		out = append(out, CableLink{By: "mac", Medium: model.Ethernet,
			A: model.CableEnd{DeviceID: l.DeviceID, Port: iface, DeviceName: l.DeviceName},
			B: model.CableEnd{DeviceID: l.SwitchID, Port: l.Port, DeviceName: l.SwitchName},
		})
	}
	slices.SortStableFunc(out, func(a, b CableLink) int {
		if a.By != b.By {
			return strings.Compare(a.By, b.By)
		}
		if c := naturalCompare(a.A.DeviceName, b.A.DeviceName); c != 0 {
			return c
		}
		return naturalCompare(a.A.Port, b.A.Port)
	})
	return out, nil
}

// ConnectPorts records a cable between two ports and gives back its id. When a cable with its
// other end not on record is plugged into one of them, that one gets the end and keeps everything
// else it says, and was is the cable as it was.
func (s *Store) ConnectPorts(ctx context.Context, tx *sql.Tx, in *model.CableInput) (id int64, was *model.Cable, err error) {
	if in.B == nil {
		return 0, nil, &FieldError{Code: "required", Field: "b", Detail: "give both ports"}
	}
	// Before anything is looked for in their ports: whether there is a cable in one is not said of a device that is not
	// there for the person.
	if err := mustExist(ctx, tx, "devices", &in.A.DeviceID, "a.device_id"); err != nil {
		return 0, nil, err
	}
	if err := mustExist(ctx, tx, "devices", &in.B.DeviceID, "b.device_id"); err != nil {
		return 0, nil, err
	}
	for i, e := range []model.CableEnd{in.A, *in.B} {
		id, err := s.CableIDByEnd(ctx, tx, e.DeviceID, e.Port)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return 0, nil, err
		}
		was, err := s.GetCable(ctx, tx, id)
		if err != nil {
			return 0, nil, err
		}
		// A cable with both ends stays in the way, and CreateCable below says so.
		if was.B != nil {
			continue
		}
		other := in.B
		if i == 1 {
			other = &in.A
		}
		set := was.CableInput
		set.B = &model.CableEnd{DeviceID: other.DeviceID, Port: other.Port}
		return id, was, s.UpdateCable(ctx, tx, id, was.Version, &set)
	}
	id, err = s.CreateCable(ctx, tx, in)
	return id, nil, err
}
