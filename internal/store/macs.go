package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The MAC addresses switches have learned, and the devices they say are at their ports. A server
// that speaks no LLDP is found this way: it has to send something now and then, and the switch
// it is plugged into notes at which port that came in.

// saveMACs replaces what a switch has learned at its ports.
func saveMACs(ctx context.Context, tx *sql.Tx, deviceID int64, list []model.ObservedMAC) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM observed_macs WHERE device_id = ?", deviceID); err != nil {
		return err
	}
	if len(list) == 0 {
		return nil
	}
	// Prepared, as a large switch has thousands.
	st, err := tx.PrepareContext(ctx, "INSERT INTO observed_macs (device_id, port, mac, vlan) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING")
	if err != nil {
		return err
	}
	defer st.Close()
	for _, m := range list {
		if _, err := st.ExecContext(ctx, deviceID, m.Port, strings.ToLower(m.MAC), m.VLAN); err != nil {
			return err
		}
	}
	return nil
}

// ListMACs lists the addresses a switch has learned, port by port as people number them. q keeps
// those with the words in the address or the port. Ports that learned more than are kept (the way
// to another switch) are only in the fact switch.macs, with how many there are.
func (s *Store) ListMACs(ctx context.Context, q querier, deviceID int64, words string) ([]model.LearnedMAC, error) {
	query, args := selectFrom[model.ObservedMAC]("observed_macs")+" WHERE device_id = ?", []any{deviceID}
	if words = strings.TrimSpace(words); words != "" {
		like := "%" + likeEscape(strings.ToLower(words)) + "%"
		query, args = query+` AND (mac LIKE ? ESCAPE '\' OR lower(port) LIKE ? ESCAPE '\')`, append(args, like, like)
	}
	rows, err := queryAll[model.ObservedMAC](ctx, q, query+" ORDER BY port, vlan, mac", args...)
	if err != nil || len(rows) == 0 {
		return []model.LearnedMAC{}, err
	}
	macs := make([]string, len(rows))
	for i, r := range rows {
		macs[i] = r.MAC
	}
	slices.Sort(macs)
	owners, err := macOwners(ctx, q, slices.Compact(macs))
	if err != nil {
		return nil, err
	}
	names := map[int64]string{}
	for _, of := range owners {
		for _, o := range of {
			names[o.device] = ""
		}
	}
	ids, _ := json.Marshal(slices.Collect(maps.Keys(names)))
	devs, err := q.QueryContext(ctx, "SELECT id, name FROM devices WHERE id IN (SELECT CAST(value AS INTEGER) FROM json_each(?))", string(ids))
	if err != nil {
		return nil, err
	}
	for devs.Next() {
		var id int64
		var name string
		if err := devs.Scan(&id, &name); err != nil {
			devs.Close()
			return nil, err
		}
		names[id] = name
	}
	if err := closeRows(devs); err != nil {
		return nil, err
	}
	out := make([]model.LearnedMAC, len(rows))
	for i, r := range rows {
		out[i].ObservedMAC = r
		// Several owners are the interfaces of one device: a bond gives its ports one address.
		if of := owners[r.MAC]; len(of) > 0 {
			out[i].OwnerID, out[i].OwnerName, out[i].Interface = &of[0].device, names[of[0].device], of[0].iface
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return model.NaturalLess(out[i].Port, out[j].Port) })
	return out, nil
}

// macOwner is a device with an address on one of its interfaces.
type macOwner struct {
	device int64
	iface  string
}

// MACLinks finds the devices at the ports of switches by the MAC addresses the switches learned:
// where a device is plugged in, or what is plugged into it when it is a switch. With device 0 it
// finds all of them.
//
// The same address is learned at every switch on the way to it, so a port is only taken for where
// a device is plugged in when nothing else says otherwise:
//   - LLDP does not name a neighbor at the port. Where it does, it says more than this can.
//   - No other recorded device is behind the port.
//   - No other port with the address has learned fewer: the nearest switch sees the least.
func (s *Store) MACLinks(ctx context.Context, q querier, device int64) ([]model.MACLink, error) {
	learned, err := learnedMACs(ctx, q, device)
	if err != nil || len(learned) == 0 {
		return []model.MACLink{}, err
	}
	var macs []string
	switches := map[int64]bool{}
	for p, at := range learned {
		switches[p.device] = true
		for mac := range at {
			macs = append(macs, mac)
		}
	}
	slices.Sort(macs)
	macs = slices.Compact(macs)
	owners, err := macOwners(ctx, q, macs)
	if err != nil {
		return nil, err
	}
	// The interfaces of the switches, and of the devices that have the addresses.
	about := map[int64]bool{}
	for p := range learned {
		about[p.device] = true
	}
	for _, list := range owners {
		for _, o := range list {
			about[o.device] = true
		}
	}
	ifaces, err := interfacesOf(ctx, q, about)
	if err != nil {
		return nil, err
	}
	named, err := namedPorts(ctx, q, switches)
	if err != nil {
		return nil, err
	}
	// The one device behind each port, and the ports that have more than one or that LLDP knows.
	behind := map[portAt]int64{}
	for p, at := range learned {
		if named[p] || slices.ContainsFunc(ifaces[p.device].members(p.port), func(m string) bool { return named[portAt{p.device, m}] }) {
			continue
		}
		var only int64
		several := false
		for mac := range at {
			for _, o := range owners[mac] {
				// A switch lists its own address at some port of its own.
				if o.device == p.device {
					continue
				}
				several = several || only != 0 && only != o.device
				only = o.device
			}
		}
		if only != 0 && !several {
			behind[p] = only
		}
	}
	// How few addresses a port that has each one has learned, over all its ports.
	least := map[string]int{}
	for _, at := range learned {
		for mac := range at {
			if n, ok := least[mac]; !ok || len(at) < n {
				least[mac] = len(at)
			}
		}
	}
	ids := map[int64]bool{}
	out := []model.MACLink{}
	for p, d := range behind {
		if device != 0 && p.device != device && d != device {
			continue
		}
		for mac, vlan := range learned[p] {
			var has []string
			for _, o := range owners[mac] {
				if o.device == d {
					has = append(has, o.iface)
				}
			}
			if len(has) == 0 || len(learned[p]) > least[mac] {
				continue
			}
			of := ifaces[p.device].members(p.port)
			if of == nil {
				of = []string{}
			}
			ids[p.device], ids[d] = true, true
			out = append(out, model.MACLink{SwitchID: p.device, Port: p.port, Members: of, DeviceID: d, Interfaces: ifaces[d].ports(has), MAC: mac, VLAN: vlan, MACs: int64(len(learned[p]))})
		}
	}
	if err := nameMACLinks(ctx, q, ids, out); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := &out[i], &out[j]
		if a.SwitchID != b.SwitchID {
			return model.NaturalLess(strings.ToLower(a.SwitchName), strings.ToLower(b.SwitchName))
		}
		if a.Port != b.Port {
			return model.NaturalLess(a.Port, b.Port)
		}
		return a.MAC < b.MAC
	})
	return out, nil
}

// learnedMACs are the addresses at ports of switches, with the VLAN each was learned in. For one
// device they are those at every port that learned an address the device has, or that the device
// learned: what MACLinks needs to judge the ports by, and no more.
func learnedMACs(ctx context.Context, q querier, device int64) (map[portAt]map[string]int64, error) {
	query, args := "SELECT device_id, port, mac, vlan FROM observed_macs", []any{}
	if device != 0 {
		query = `WITH near(mac) AS (
				SELECT mac FROM observed_macs WHERE device_id = ?
				UNION SELECT mac FROM observed_addresses WHERE device_id = ? AND mac <> ''
				UNION SELECT lower(json_extract(n.value, '$.mac')) FROM facts f, json_each(f.value) n WHERE f.device_id = ? AND f.key = 'bmc.nics'
				UNION SELECT lower(json_extract(value, '$')) FROM facts WHERE device_id = ? AND key = 'bmc.mac'),
			ports(device_id, port) AS (SELECT DISTINCT m.device_id, m.port FROM near JOIN observed_macs m ON m.mac = near.mac)
			SELECT m.device_id, m.port, m.mac, m.vlan FROM ports p JOIN observed_macs m ON m.device_id = p.device_id AND m.port = p.port`
		args = []any{device, device, device, device}
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	out := map[portAt]map[string]int64{}
	for rows.Next() {
		var p portAt
		var mac string
		var vlan int64
		if err := rows.Scan(&p.device, &p.port, &mac, &vlan); err != nil {
			rows.Close()
			return nil, err
		}
		if out[p] == nil {
			out[p] = map[string]int64{}
		}
		// An address learned in several VLANs is one address; the lowest VLAN stands for it.
		if v, ok := out[p][mac]; !ok || vlan < v {
			out[p][mac] = vlan
		}
	}
	return out, closeRows(rows)
}

// macOwners are the devices that have each address: as their operating system or agent lists it,
// or as their BMC does for a server that only its BMC is read of. An address several devices have
// (a bridge's that a distribution ships, a copied virtual machine's) tells none of them apart and
// is left out.
func macOwners(ctx context.Context, q querier, macs []string) (map[string][]macOwner, error) {
	list, err := json.Marshal(macs)
	if err != nil {
		return nil, err
	}
	out := map[string][]macOwner{}
	for _, query := range []string{
		"SELECT device_id, interface, mac FROM observed_addresses WHERE mac IN (SELECT value FROM json_each(?))",
		// From the devices, so that each one's fact is looked up by its key.
		`SELECT d.id, json_extract(n.value, '$.name'), lower(json_extract(n.value, '$.mac')) FROM devices d
			JOIN facts f ON f.device_id = d.id AND f.key = 'bmc.nics', json_each(f.value) n
			WHERE lower(json_extract(n.value, '$.mac')) IN (SELECT value FROM json_each(?))`,
		// The BMC's own port.
		`SELECT d.id, 'bmc', lower(json_extract(f.value, '$')) FROM devices d JOIN facts f ON f.device_id = d.id AND f.key = 'bmc.mac'
			WHERE lower(json_extract(f.value, '$')) IN (SELECT value FROM json_each(?))`,
	} {
		rows, err := q.QueryContext(ctx, query, string(list))
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var o macOwner
			var mac string
			var iface sql.NullString
			if err := rows.Scan(&o.device, &iface, &mac); err != nil {
				rows.Close()
				return nil, err
			}
			o.iface = iface.String
			// The operating system's name for a port stands when both name it.
			if slices.ContainsFunc(out[mac], func(a macOwner) bool { return a.device == o.device && strings.HasPrefix(query, "SELECT d.id") }) {
				continue
			}
			out[mac] = append(out[mac], o)
		}
		if err := closeRows(rows); err != nil {
			return nil, err
		}
	}
	for mac, list := range out {
		for _, o := range list {
			if o.device != list[0].device {
				delete(out, mac)
				break
			}
		}
	}
	return out, nil
}

// iface is an interface as the fact net.interfaces has it.
type iface struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Master string `json:"master"`
}

// ifaceList is the interfaces of one device.
type ifaceList []iface

// members are the ports a port channel or a bond is made of; nil for a plain port.
func (l ifaceList) members(port string) []string {
	var out []string
	for _, i := range l {
		if i.Master == port {
			out = append(out, i.Name)
		}
	}
	return out
}

// ports are the sockets an address may be of, given the interfaces that have it. A bond, a VLAN and
// a bridge carry the address of a port below them. The ports of a bond all send with the bond's
// address, so any of them may be the one.
func (l ifaceList) ports(has []string) []string {
	var out []string
	for _, i := range l {
		if i.Kind != "" || !slices.Contains(has, i.Name) {
			continue
		}
		if m := slices.IndexFunc(l, func(m iface) bool { return m.Name == i.Master && (m.Kind == "bond" || m.Kind == "team") }); m >= 0 {
			out = append(out, l.members(i.Master)...)
		} else {
			out = append(out, i.Name)
		}
	}
	if out == nil {
		// Nothing more is known of them.
		out = slices.Clone(has)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// interfacesOf reads the interfaces of devices.
func interfacesOf(ctx context.Context, q querier, devices map[int64]bool) (map[int64]ifaceList, error) {
	out := map[int64]ifaceList{}
	for chunk := range slices.Chunk(anyIDs(devices), fillChunk) {
		rows, err := q.QueryContext(ctx, "SELECT device_id, value FROM facts WHERE key = 'net.interfaces' AND device_id IN ("+marks(len(chunk))+")", chunk...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var v string
			if err := rows.Scan(&id, &v); err != nil {
				rows.Close()
				return nil, err
			}
			var list ifaceList
			if json.Unmarshal([]byte(v), &list) == nil {
				out[id] = list
			}
		}
		if err := closeRows(rows); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// namedPorts are the ports LLDP names a neighbor at. A neighbor without a name is the chip of a
// network card speaking for itself.
func namedPorts(ctx context.Context, q querier, switches map[int64]bool) (map[portAt]bool, error) {
	out := map[portAt]bool{}
	for chunk := range slices.Chunk(anyIDs(switches), fillChunk) {
		rows, err := q.QueryContext(ctx, "SELECT device_id, local_port FROM observed_neighbors WHERE system_name <> '' AND device_id IN ("+marks(len(chunk))+")", chunk...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var p portAt
			if err := rows.Scan(&p.device, &p.port); err != nil {
				rows.Close()
				return nil, err
			}
			out[p] = true
		}
		if err := closeRows(rows); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// anyIDs are ids as arguments of a query.
func anyIDs(ids map[int64]bool) []any {
	out := make([]any, 0, len(ids))
	for id := range ids {
		out = append(out, id)
	}
	return out
}

// nameMACLinks fills in the names of the devices and when each switch was asked.
func nameMACLinks(ctx context.Context, q querier, ids map[int64]bool, links []model.MACLink) error {
	type dev struct {
		name, kind string
		at         model.Millis
	}
	devs := map[int64]dev{}
	for chunk := range slices.Chunk(anyIDs(ids), fillChunk) {
		rows, err := q.QueryContext(ctx, `SELECT d.id, d.name, d.kind, ifnull((SELECT observed_at FROM facts WHERE device_id = d.id AND key = 'switch.macs'), 0)
			FROM devices d WHERE d.id IN (`+marks(len(chunk))+")", chunk...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			var d dev
			if err := rows.Scan(&id, &d.name, &d.kind, &d.at); err != nil {
				rows.Close()
				return err
			}
			devs[id] = d
		}
		if err := closeRows(rows); err != nil {
			return err
		}
	}
	for i := range links {
		l := &links[i]
		l.SwitchName, l.SeenAt = devs[l.SwitchID].name, devs[l.SwitchID].at
		l.DeviceName, l.DeviceKind = devs[l.DeviceID].name, devs[l.DeviceID].kind
	}
	return nil
}
