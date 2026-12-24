package store

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"math"
	"math/big"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Cables

// CableFilter narrows a cable list.
type CableFilter struct {
	DeviceID int64
	// RackID and RoomID are where a device at one of its ends is.
	RackID int64
	RoomID int64
	Kind   string
	// ID is one cable, for a link to it from elsewhere.
	ID int64
	// Open keeps the cables whose other end is not on record.
	Open   bool
	Q      string
	Limit  int
	Offset int
}

// ListCables lists cables with both ends, the total before the page is cut.
func (s *Store) ListCables(ctx context.Context, q querier, f CableFilter) ([]model.Cable, int64, error) {
	var conds []string
	var args []any
	if f.DeviceID != 0 {
		conds, args = append(conds, "c.id IN (SELECT cable_id FROM cable_ends WHERE device_id = ?)"), append(args, f.DeviceID)
	}
	if f.RackID != 0 {
		conds, args = append(conds, "c.id IN (SELECT e.cable_id FROM cable_ends e JOIN devices d ON d.id = e.device_id WHERE d.rack_id = ?)"), append(args, f.RackID)
	}
	if f.RoomID != 0 {
		conds, args = append(conds, "c.id IN (SELECT e.cable_id FROM cable_ends e JOIN devices d ON d.id = e.device_id JOIN racks k ON k.id = d.rack_id WHERE k.room_id = ?)"), append(args, f.RoomID)
	}
	if f.ID != 0 {
		conds, args = append(conds, "c.id = ?"), append(args, f.ID)
	}
	if f.Open {
		conds = append(conds, "c.id NOT IN (SELECT cable_id FROM cable_ends WHERE side = 'b')")
	}
	if f.Kind != "" {
		conds, args = append(conds, "c.kind = ?"), append(args, f.Kind)
	}
	for _, w := range strings.Fields(f.Q) {
		like := "%" + likeEscape(w) + "%"
		conds = append(conds, `(c.label LIKE ? ESCAPE '\' OR c.description LIKE ? ESCAPE '\' OR c.id IN (SELECT e.cable_id FROM cable_ends e JOIN devices d ON d.id = e.device_id
			WHERE e.port LIKE ? ESCAPE '\' OR d.name LIKE ? ESCAPE '\'))`)
		args = append(args, like, like, like, like)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	cols := []string{}
	for _, c := range columnsOf(typeFor[model.Cable]()) {
		cols = append(cols, "c."+c.name)
	}
	query := "SELECT " + strings.Join(cols, ", ") + " FROM cables c" + where + " ORDER BY c.id"
	if f.Limit > 0 {
		query += " LIMIT " + itoa(f.Limit) + " OFFSET " + itoa(max(f.Offset, 0))
	}
	out, err := queryAll[model.Cable](ctx, q, query, args...)
	if err != nil {
		return nil, 0, err
	}
	total, ok := counted(len(out), f.Limit, f.Offset)
	if !ok {
		if err := q.QueryRowContext(ctx, "SELECT count(*) FROM cables c"+where, args...).Scan(&total); err != nil {
			return nil, 0, err
		}
	}
	return out, total, fillCables(ctx, q, out)
}

// GetCable is one cable.
func (s *Store) GetCable(ctx context.Context, q querier, id int64) (*model.Cable, error) {
	return cableByID(ctx, q, id)
}

// cableByID is GetCable, for what is no method of the store: the way through panels is walked
// while drift is worked out.
func cableByID(ctx context.Context, q querier, id int64) (*model.Cable, error) {
	v, err := queryOne[model.Cable](ctx, q, selectFrom[model.Cable]("cables")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	one := []model.Cable{*v}
	err = fillCables(ctx, q, one)
	return &one[0], err
}

// fillCables adds both ends of each cable, fillChunk cables per query: each cable is a variable
// of the query, and SQLite takes at most 32766 in one statement, fewer than the cables of a
// large site that the export and an unpaged list read.
func fillCables(ctx context.Context, q querier, cables []model.Cable) error {
	for start := 0; start < len(cables); start += fillChunk {
		if err := fillSomeCables(ctx, q, cables[start:min(start+fillChunk, len(cables))]); err != nil {
			return err
		}
	}
	return nil
}

// fillSomeCables is fillCables for at most fillChunk cables.
func fillSomeCables(ctx context.Context, q querier, cables []model.Cable) error {
	if len(cables) == 0 {
		return nil
	}
	pos := map[int64]int{}
	ids := make([]any, len(cables))
	for i, c := range cables {
		pos[c.ID] = i
		ids[i] = c.ID
	}
	rows, err := q.QueryContext(ctx, `SELECT e.cable_id, e.side, e.device_id, e.port, d.name, coalesce(k.id, 0), coalesce(k.name, ''), coalesce(r.id, 0), coalesce(r.name, '')
		FROM cable_ends e JOIN devices d ON d.id = e.device_id LEFT JOIN racks k ON k.id = d.rack_id LEFT JOIN rooms r ON r.id = k.room_id
		WHERE e.cable_id IN (`+marks(len(ids))+`)`, ids...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var side string
		var end model.CableEnd
		if err := rows.Scan(&id, &side, &end.DeviceID, &end.Port, &end.DeviceName, &end.RackID, &end.RackName, &end.RoomID, &end.RoomName); err != nil {
			rows.Close()
			return err
		}
		if side == "a" {
			cables[pos[id]].A = end
		} else {
			cables[pos[id]].B = &end
		}
	}
	if err := closeRows(rows); err != nil || scopeOf(ctx) == nil {
		return err
	}
	// Those of which the person sees one end: that end is the first of the two for them.
	both, err := countBy(Everything(ctx), q, "SELECT cable_id, count(*) FROM cable_ends WHERE cable_id IN ("+marks(len(ids))+") GROUP BY cable_id", ids...)
	if err != nil {
		return err
	}
	for i := range cables {
		c := &cables[i]
		if c.A.DeviceID != 0 && c.B != nil || both[c.ID] < 2 {
			continue
		}
		c.Elsewhere = true
		if c.A.DeviceID == 0 && c.B != nil {
			c.A, c.B = *c.B, nil
		}
	}
	return nil
}

// cableRow is the stored part of a cable; the ends are a table of their own.
type cableRow struct {
	Kind        string   `db:"kind"`
	Status      string   `db:"status"`
	LengthM     *float64 `db:"length_m"`
	Color       string   `db:"color"`
	Label       string   `db:"label"`
	Description string   `db:"description"`
}

// rowOf is the stored part of a cable input.
func rowOf(in *model.CableInput) *cableRow {
	return &cableRow{Kind: in.Kind, Status: in.Status, LengthM: in.LengthM, Color: in.Color, Label: in.Label, Description: in.Description}
}

// cableSide is one end to store, with the side it is.
type cableSide struct {
	side string
	end  model.CableEnd
}

// plugged is the cable in a port of a device, 0 when there is none. A port is the same however its
// name is written: Eth1 is Ethernet1, and Outlet 7 of a PDU is 7. Of two cables on record in one
// socket, one is wrong.
func plugged(ctx context.Context, tx querier, device int64, port string) (int64, error) {
	var kind string
	if err := tx.QueryRowContext(ctx, "SELECT kind FROM devices WHERE id = ?", device).Scan(&kind); err != nil {
		return 0, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT cable_id, port FROM cable_ends WHERE device_id = ?", device)
	if err != nil {
		return 0, err
	}
	want, cable := portKey(kind, port), int64(0)
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return 0, err
		}
		if cable == 0 && portKey(kind, name) == want {
			cable = id
		}
	}
	return cable, closeRows(rows)
}

// oneCablePerOutlet refuses to make a device a PDU while two of its cables are in ports that are one
// outlet of a PDU (7, Outlet 7, outlet-07). The error names the cables, so they can be put right.
func oneCablePerOutlet(ctx context.Context, tx *sql.Tx, device int64) error {
	rows, err := tx.QueryContext(ctx, "SELECT cable_id, port FROM cable_ends WHERE device_id = ? ORDER BY cable_id", device)
	if err != nil {
		return err
	}
	// The first cable seen in each outlet and its port's name, and the cables of the outlets that
	// have two, with the two names.
	type outlet struct {
		cable int64
		port  string
	}
	first := map[string]outlet{}
	var twice []int64
	var ports []string
	for rows.Next() {
		var id int64
		var port string
		if err := rows.Scan(&id, &port); err != nil {
			rows.Close()
			return err
		}
		key := portKey("pdu", port)
		if was, ok := first[key]; ok && was.cable != id {
			if !slices.Contains(twice, was.cable) {
				twice = append(twice, was.cable)
			}
			twice, ports = append(twice, id), append(ports, was.port+" and "+port)
			continue
		}
		first[key] = outlet{id, port}
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	if len(twice) == 0 {
		return nil
	}
	// Each cable by its two ends, as the refusal of a taken port names it.
	refs := make([]Ref, 0, len(twice))
	for _, id := range twice {
		var names []string
		// The ends that the person sees: a cable of theirs can go to a device of others.
		ends, err := (seen{tx}).QueryContext(ctx, "SELECT d.name, e.port FROM cable_ends e JOIN devices d ON d.id = e.device_id WHERE e.cable_id = ? ORDER BY e.side", id)
		if err != nil {
			return err
		}
		for ends.Next() {
			var dev, port string
			if err := ends.Scan(&dev, &port); err != nil {
				ends.Close()
				return err
			}
			names = append(names, dev+" "+port)
		}
		if err := closeRows(ends); err != nil {
			return err
		}
		refs = append(refs, Ref{Entity: "cable", ID: id, Name: strings.Join(names, " - ")})
	}
	return &FieldError{Code: "taken", Field: "kind", Blockers: refs,
		Detail: "a PDU's ports are its outlets, and two of its cables would be in one outlet: " + strings.Join(ports, "; ") + "; move or delete one of them first"}
}

// writeEnds replaces the ends of a cable, the other one only when it is on record. A port that
// already has a cable is refused; the error names the port.
func writeEnds(ctx context.Context, tx *sql.Tx, id int64, a model.CableEnd, b *model.CableEnd) error {
	ends := []cableSide{{"a", a}}
	if b != nil {
		ends = append(ends, cableSide{"b", *b})
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM cable_ends WHERE cable_id = ?", id); err != nil {
		return err
	}
	for _, e := range ends {
		if err := mustExist(ctx, tx, "devices", &e.end.DeviceID, e.side+".device_id"); err != nil {
			return err
		}
		port := strings.TrimSpace(e.end.Port)
		// As a name is held to (tidyName): two ports that differ in what does not show are one to every
		// reader, and to MySQL.
		if strings.ContainsFunc(port, hidden) {
			return &FieldError{Code: "invalid", Field: e.side + ".port", Detail: "the port has a line break or another character that does not show"}
		}
		// A patch panel with paired ports has its ports in one form, F3 and R3 (patch.go).
		pairs, err := pairsOf(ctx, tx, e.end.DeviceID)
		if err != nil {
			return err
		}
		if pairs > 0 {
			if port, err = cleanPanelPort(port, pairs); err != nil {
				return &FieldError{Code: "invalid", Field: e.side + ".port", Detail: err.Error()}
			}
		}
		other, err := plugged(ctx, tx, e.end.DeviceID, port)
		if err != nil {
			return err
		}
		if other == id {
			return &FieldError{Code: "invalid", Field: "b.port", Detail: "both ends are the same port"}
		}
		if other != 0 {
			// The cable by its two ends: the port alone was the one just typed.
			var ends string
			if err := tx.QueryRowContext(ctx, "SELECT group_concat(d.name || ' ' || e.port, ' - ' ORDER BY e.side) FROM cable_ends e JOIN devices d ON d.id = e.device_id WHERE e.cable_id = ?", other).Scan(&ends); err != nil {
				return err
			}
			if limited(ctx) {
				// The names of the ends that they see.
				if err := (seen{tx}).QueryRowContext(ctx, "SELECT coalesce(group_concat(d.name || ' ' || e.port, ' - ' ORDER BY e.side), '') FROM cable_ends e JOIN devices d ON d.id = e.device_id WHERE e.cable_id = ?", other).Scan(&ends); err != nil {
					return err
				}
			}
			return &FieldError{Code: "taken", Field: e.side + ".port", Detail: "another cable is plugged into this port",
				Blockers: []Ref{{Entity: "cable", ID: other, Name: ends}}}
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO cable_ends (cable_id, side, device_id, port) VALUES (?, ?, ?, ?)", id, e.side, e.end.DeviceID, port); err != nil {
			return mapError(err)
		}
	}
	return nil
}

// cableDevices are the devices at the ends of a cable as stored now.
func cableDevices(ctx context.Context, q querier, id int64) ([]int64, error) {
	rows, err := q.QueryContext(ctx, "SELECT device_id FROM cable_ends WHERE cable_id = ?", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var d int64
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// recomputeFor works out the drift of every device given once.
func recomputeFor(ctx context.Context, tx *sql.Tx, ids ...int64) error {
	seen := map[int64]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if err := recheck(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

// networkPort is how a port of a PDU or a UPS that is no outlet is named: the one it is on the
// network with, or its console.
var networkPort = regexp.MustCompile(`(?i)^\s*(?:eth|en[opsx]?\d|lan|net|nic|mgmt|management|wan|ser|con|com|usb)`)

// kindOfCable gives a cable that was written without its kind the one its ends say: power when one of
// them is in an outlet of a PDU or a UPS, and copper for others. Taken for copper, a server's cable to
// its PDU was no feed of it, and the server was missing from every sum of the power.
func kindOfCable(ctx context.Context, q querier, in *model.CableInput) error {
	if in.Kind != "" {
		return nil
	}
	ends := []model.CableEnd{in.A}
	if in.B != nil {
		ends = append(ends, *in.B)
	}
	in.Kind = "copper"
	for _, e := range ends {
		var kind string
		// One that is not there is said for the end it is, where the ends are written.
		if err := q.QueryRowContext(ctx, "SELECT kind FROM devices WHERE id = ?", e.DeviceID).Scan(&kind); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if inOutlet(kind, e.Port) {
			in.Kind = "power"
		}
	}
	return nil
}

// inOutlet is whether a port of a device of a kind is an outlet: the cable in it is a power cable.
func inOutlet(kind, port string) bool {
	return slices.Contains(pduKinds, kind) && !networkPort.MatchString(port)
}

// CreateCable adds a cable between two ports.
func (s *Store) CreateCable(ctx context.Context, tx *sql.Tx, in *model.CableInput) (int64, error) {
	if err := kindOfCable(ctx, tx, in); err != nil {
		return 0, err
	}
	id, err := insertPart(ctx, tx, "cables", rowOf(in))
	if err != nil {
		return 0, err
	}
	if err := writeEnds(ctx, tx, id, in.A, in.B); err != nil {
		return 0, err
	}
	if err := stays(ctx, tx, "cables", id); err != nil {
		return 0, err
	}
	// Plugged into a patch panel, it joins a way whose far ends are devices of their own.
	ways, err := tracedEnds(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	return id, recomputeFor(ctx, tx, append(in.EndDevices(), ways...)...)
}

// cableWays are the devices at the ends of a cable as stored now, and at the ends of the way it
// is part of.
func cableWays(ctx context.Context, tx *sql.Tx, id int64) ([]int64, error) {
	ends, err := cableDevices(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	ways, err := tracedEnds(ctx, tx, id)
	return append(ends, ways...), err
}

// UpdateCable replaces a cable and its ends if it is still at version.
func (s *Store) UpdateCable(ctx context.Context, tx *sql.Tx, id, version int64, in *model.CableInput) error {
	if err := kindOfCable(ctx, tx, in); err != nil {
		return err
	}
	before, err := cableWays(ctx, tx, id)
	if err != nil {
		return err
	}
	if err := updateRow(ctx, tx, "cables", id, version, rowOf(in), func() (any, error) { return s.GetCable(ctx, seen{tx}, id) }); err != nil {
		return err
	}
	if err := writeEnds(ctx, tx, id, in.A, in.B); err != nil {
		return err
	}
	if err := stays(ctx, tx, "cables", id); err != nil {
		return err
	}
	after, err := tracedEnds(ctx, tx, id)
	if err != nil {
		return err
	}
	return recomputeFor(ctx, tx, append(append(before, in.EndDevices()...), after...)...)
}

// DeleteCable deletes a cable if it is still at version.
func (s *Store) DeleteCable(ctx context.Context, tx *sql.Tx, id, version int64) error {
	before, err := cableWays(ctx, tx, id)
	if err != nil {
		return err
	}
	if err := deleteRow(ctx, tx, "cables", id, version, func() (any, error) { return s.GetCable(ctx, seen{tx}, id) }); err != nil {
		return err
	}
	return recomputeFor(ctx, tx, before...)
}

// Address plans

// ListPrefixes lists networks with how many addresses are known to be in use in each.
func (s *Store) ListPrefixes(ctx context.Context, q querier) ([]model.Prefix, error) {
	out, err := queryAll[model.Prefix](ctx, q, selectFrom[model.Prefix]("prefixes"))
	if err != nil {
		return nil, err
	}
	return out, fillPrefixes(ctx, q, out)
}

// GetPrefix is one network.
func (s *Store) GetPrefix(ctx context.Context, q querier, id int64) (*model.Prefix, error) {
	v, err := queryOne[model.Prefix](ctx, q, selectFrom[model.Prefix]("prefixes")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	one := []model.Prefix{*v}
	err = fillPrefixes(ctx, q, one)
	return &one[0], err
}

// GetStoredPrefix is a network as it is stored, without the site name, size and count of
// addresses in use that GetPrefix works out: for comparing it with what a file says. Counting
// reads every address there is, and doing that for each network of a file took 10 s of the
// preview of 162 networks, all of it holding the write.
func (s *Store) GetStoredPrefix(ctx context.Context, q querier, id int64) (*model.Prefix, error) {
	return queryOne[model.Prefix](ctx, q, selectFrom[model.Prefix]("prefixes")+" WHERE id = ?", id)
}

// fillPrefixes adds site names, sizes and counts of addresses in use, and sorts the networks by
// address (text order puts 10.0.10.0 before 10.0.2.0).
func fillPrefixes(ctx context.Context, q querier, prefixes []model.Prefix) error {
	sites, err := namesBy(ctx, q, "SELECT id, name FROM sites")
	if err != nil {
		return err
	}
	used, err := AddressesInUse(ctx, q)
	if err != nil {
		return err
	}
	// Every address in use read once and sorted, so that each network counts its own by a
	// search: reading every address again for every network took 410 ms for 162 networks and
	// the addresses of 20,000 devices.
	addrs := make([]netip.Addr, 0, len(used))
	for a := range used {
		if ip, err := netip.ParseAddr(a); err == nil {
			addrs = append(addrs, ip)
		}
	}
	slices.SortFunc(addrs, netip.Addr.Compare)
	for i := range prefixes {
		p := &prefixes[i]
		if p.SiteID != nil {
			p.SiteName = sites[*p.SiteID]
		}
		pfx, err := netip.ParsePrefix(p.CIDR)
		if err != nil {
			continue
		}
		bits := pfx.Addr().BitLen() - pfx.Bits()
		// More than 2^62 addresses (a /64) does not fit; the size is capped, the page says "many".
		if bits >= 62 {
			p.Size = math.MaxInt64
		} else {
			p.Size = new(big.Int).Lsh(big.NewInt(1), uint(bits)).Int64()
		}
		// Where the taken ones lie: each run holds 2^step addresses.
		step := max(0, bits-spreadBits)
		p.Spread = []int64{}
		if bits <= 52 {
			p.Spread = make([]int64, 1<<(bits-step))
		}
		// The addresses of a network are next to each other in that order, from its first.
		first, _ := slices.BinarySearchFunc(addrs, pfx.Masked().Addr(), netip.Addr.Compare)
		for _, ip := range addrs[first:] {
			if !pfx.Contains(ip) {
				break
			}
			p.Used++
			if len(p.Spread) > 0 {
				p.Spread[offsetIn(pfx, ip)>>step]++
			}
			if Conflicting(used[ip.String()]) {
				p.Conflicts++
			}
		}
	}
	sort.Slice(prefixes, func(i, j int) bool {
		a, ea := netip.ParsePrefix(prefixes[i].CIDR)
		b, eb := netip.ParsePrefix(prefixes[j].CIDR)
		if ea != nil || eb != nil {
			return prefixes[i].CIDR < prefixes[j].CIDR
		}
		if c := a.Addr().Compare(b.Addr()); c != 0 {
			return c < 0
		}
		return a.Bits() < b.Bits()
	})
	return nil
}

// spreadBits makes a network's spread 64 runs.
const spreadBits = 6

// offsetIn is how far into a network an address is. The network has at most 2^52 addresses, so the
// address's last eight bytes hold all of it that the network leaves open.
func offsetIn(p netip.Prefix, a netip.Addr) uint64 {
	low := func(x netip.Addr) uint64 {
		b := x.As16()
		return binary.BigEndian.Uint64(b[8:])
	}
	return low(a) - low(p.Masked().Addr())
}

// CanonicalCIDR is a network as it is stored (10.0.0.5/24 is 10.0.0.0/24, 2001:DB8::/64 is
// 2001:db8::/64), or s as it is when it is no network: for finding one by what someone wrote.
func CanonicalCIDR(s string) string {
	p, err := netip.ParsePrefix(strings.TrimSpace(s))
	if err != nil {
		return s
	}
	return p.Masked().String()
}

// CanonicalAddress is an address as it is stored (2001:DB8::1 is 2001:db8::1, ::ffff:10.0.0.1
// is 10.0.0.1), or s as it is when it is no address.
func CanonicalAddress(s string) string {
	a, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil {
		return s
	}
	return a.Unmap().String()
}

// CreatePrefix adds a network.
func (s *Store) CreatePrefix(ctx context.Context, tx *sql.Tx, in *model.PrefixInput) (int64, error) {
	if err := normPrefix(in); err != nil {
		return 0, err
	}
	if err := mustExist(ctx, tx, "sites", in.SiteID, "site_id"); err != nil {
		return 0, err
	}
	if err := mayTakeIn(ctx, tx, 0, in.CIDR); err != nil {
		return 0, err
	}
	return insertRow(ctx, tx, "prefixes", in)
}

// mayTakeIn is whether the person may give the network id, 0 for a new one, this range: a network says which of its
// addresses are in use, and one that takes in a network of another site would say so of that site. They are not told which
// network it is.
func mayTakeIn(ctx context.Context, tx *sql.Tx, id int64, cidr string) error {
	if !limited(ctx) {
		return nil
	}
	wide, err := netip.ParsePrefix(cidr)
	if err != nil {
		return nil
	}
	if id != 0 {
		if err := mayChange(ctx, tx, "prefixes", id); err != nil {
			return err
		}
	}
	rows, err := tx.QueryContext(ctx, "SELECT id, cidr, site_id FROM prefixes WHERE site_id IS NOT NULL")
	if err != nil {
		return err
	}
	sites := []int64{}
	for rows.Next() {
		var other, site int64
		var c string
		if err := rows.Scan(&other, &c, &site); err != nil {
			rows.Close()
			return err
		}
		if other == id {
			if c == cidr {
				// It has the range already.
				return rows.Close()
			}
			continue
		}
		if p, err := netip.ParsePrefix(c); err == nil && wide.Bits() <= p.Bits() && wide.Contains(p.Addr()) {
			sites = append(sites, site)
		}
	}
	if err := closeRows(rows); err != nil || len(sites) == 0 {
		return err
	}
	err = mayChange(ctx, tx, "sites", sites...)
	var pe *PlaceError
	if errors.As(err, &pe) || errors.Is(err, ErrNotFound) {
		return &PlaceError{Detail: "The network takes in one of a site where you do not have the operator role."}
	}
	return err
}

// UpdatePrefix replaces a network if it is still at version.
func (s *Store) UpdatePrefix(ctx context.Context, tx *sql.Tx, id, version int64, in *model.PrefixInput) error {
	if err := normPrefix(in); err != nil {
		return err
	}
	if err := mustExist(ctx, tx, "sites", in.SiteID, "site_id"); err != nil {
		return err
	}
	if err := mayTakeIn(ctx, tx, id, in.CIDR); err != nil {
		return err
	}
	return updateRow(ctx, tx, "prefixes", id, version, in, func() (any, error) { return s.GetPrefix(ctx, seen{tx}, id) })
}

// DeletePrefix deletes a network; the addresses in it are not touched.
func (s *Store) DeletePrefix(ctx context.Context, tx *sql.Tx, id, version int64) error {
	return deleteRow(ctx, tx, "prefixes", id, version, func() (any, error) { return s.GetPrefix(ctx, seen{tx}, id) })
}

// AddressUse is an address in use and what uses it.
type AddressUse struct {
	Address string `json:"address"`
	// Uses are the things that have the address.
	Uses []AddressUser `json:"uses" nullable:"false"`
	// Conflict says that the uses clash: two devices have the address, or it is set aside for
	// something else than the device that has it.
	Conflict bool `json:"conflict"`
	// DHCP says that the address is in the range the network's DHCP server hands out.
	DHCP bool `json:"dhcp"`
}

// AddressUser is one thing that has an address.
type AddressUser struct {
	// Kind is host (a device's host_ip), bmc (its BMC address), snmp (where it answers SNMP, when
	// that is an address of its own), seen (collection saw the device have it), reserved, or
	// gateway (the network's record names it as its router), or elsewhere (something in a place that the person does not
	// see).
	Kind       string `json:"kind" enum:"host,bmc,snmp,seen,reserved,gateway,elsewhere"`
	DeviceID   int64  `json:"device_id,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
	Interface  string `json:"interface,omitempty"`
	Name       string `json:"name,omitempty"`
}

// AddressesInUse gathers every address something has: devices' host, BMC and SNMP addresses, what
// collection saw on interfaces, reservations, and the networks' gateways. An address that is in use in a place that the
// person does not see is in use for them too, and by what is not said. One in a network of a site that they do not see is
// left out, whatever wider or narrower network of theirs it is in as well.
func AddressesInUse(ctx context.Context, q querier) (map[string][]AddressUser, error) {
	a := AccessOf(ctx)
	if a == nil || !a.Narrow() {
		return addressesInUse(ctx, q)
	}
	all, err := addressesInUse(Everything(ctx), q)
	if err != nil {
		return nil, err
	}
	theirs, err := addressesInUse(ctx, q)
	if err != nil {
		return nil, err
	}
	others, err := networksElsewhere(ctx, q)
	if err != nil {
		return nil, err
	}
	for address, uses := range all {
		own := theirs[address]
		// Several users of one address elsewhere are one here. Beside one of their own it is said when the two clash, and
		// not when it is a reservation for that device or the network's word for its router.
		if len(own) == 0 || len(own) < len(uses) && Conflicting(uses) {
			ip, err := netip.ParseAddr(address)
			if err == nil && !slices.ContainsFunc(others, func(p netip.Prefix) bool { return p.Contains(ip) }) {
				own = append(own, AddressUser{Kind: "elsewhere"})
			}
		}
		if all[address] = own; len(own) == 0 {
			delete(all, address)
		}
	}
	return all, nil
}

// networksElsewhere are the networks of the sites that the person does not see.
func networksElsewhere(ctx context.Context, q querier) ([]netip.Prefix, error) {
	sites, err := ids(ctx, q, "SELECT id FROM sites")
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(Everything(ctx), "SELECT cidr FROM prefixes WHERE site_id IS NOT NULL AND site_id NOT IN ("+inList(append(sites, 0))+")")
	if err != nil {
		return nil, err
	}
	var out []netip.Prefix
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			rows.Close()
			return nil, err
		}
		if p, err := netip.ParsePrefix(c); err == nil {
			out = append(out, p)
		}
	}
	return out, closeRows(rows)
}

func addressesInUse(ctx context.Context, q querier) (map[string][]AddressUser, error) {
	out := map[string][]AddressUser{}
	rows, err := q.QueryContext(ctx, `SELECT id, name, host_ip, bmc_address, CASE snmp_enabled WHEN 1 THEN snmp_address END FROM devices
		WHERE host_ip IS NOT NULL OR bmc_address IS NOT NULL OR snmp_address IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var name string
		var host, bmc, snmp sql.NullString
		if err := rows.Scan(&id, &name, &host, &bmc, &snmp); err != nil {
			rows.Close()
			return nil, err
		}
		if host.Valid {
			a := canonIP(host.String)
			out[a] = append(out[a], AddressUser{Kind: "host", DeviceID: id, DeviceName: name})
		}
		if bmc.Valid {
			// A BMC address may be a name or carry a port; only an IP takes part.
			if a := canonIP(bmcHost(bmc.String)); net.ParseIP(a) != nil {
				out[a] = append(out[a], AddressUser{Kind: "bmc", DeviceID: id, DeviceName: name})
			}
		}
		if snmp.Valid {
			// The same address written again, as the host's, is one use.
			a := canonIP(bmcHost(snmp.String))
			mine := slices.ContainsFunc(out[a], func(u AddressUser) bool { return u.DeviceID == id })
			if net.ParseIP(a) != nil && !mine {
				out[a] = append(out[a], AddressUser{Kind: "snmp", DeviceID: id, DeviceName: name})
			}
		}
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	rows, err = q.QueryContext(ctx, `SELECT o.device_id, d.name, o.interface, o.address FROM observed_addresses o JOIN devices d ON d.id = o.device_id WHERE o.address <> ''`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var u AddressUser
		var addr string
		if err := rows.Scan(&u.DeviceID, &u.DeviceName, &u.Interface, &addr); err != nil {
			rows.Close()
			return nil, err
		}
		a := canonIP(addr)
		ip := net.ParseIP(a)
		// Loopback and link-local addresses are on every machine, and those of a container
		// engine's own bridges too; they are not in a plan.
		if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || hostOnly.MatchString(u.Interface) {
			continue
		}
		// A device seen with the address it is recorded to have is one use, not two.
		dup := false
		for _, e := range out[a] {
			if e.DeviceID == u.DeviceID {
				dup = true
			}
		}
		if !dup {
			u.Kind = "seen"
			out[a] = append(out[a], u)
		}
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	rows, err = q.QueryContext(ctx, `SELECT r.address, r.name, ifnull(r.device_id, 0), ifnull(d.name, '') FROM ip_reservations r LEFT JOIN devices d ON d.id = r.device_id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var addr string
		u := AddressUser{Kind: "reserved"}
		if err := rows.Scan(&addr, &u.Name, &u.DeviceID, &u.DeviceName); err != nil {
			rows.Close()
			return nil, err
		}
		a := canonIP(addr)
		out[a] = append(out[a], u)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	// The gateways the networks name: taken, whether or not the router is a device here.
	rows, err = q.QueryContext(ctx, "SELECT gateway, name FROM prefixes WHERE gateway <> ''")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var addr string
		u := AddressUser{Kind: "gateway"}
		if err := rows.Scan(&addr, &u.Name); err != nil {
			return nil, err
		}
		out[addr] = append(out[addr], u)
	}
	return out, rows.Err()
}

// canonIP writes an address the one way (no /prefix, IPv6 compressed), so that the same address
// typed two ways is one key.
func canonIP(s string) string {
	s = strings.TrimSpace(s)
	if h, _, ok := strings.Cut(s, "/"); ok {
		s = h
	}
	if a, err := netip.ParseAddr(s); err == nil {
		return a.Unmap().String()
	}
	return s
}

// bmcHost is the host part of a BMC address that may have a port or be a URL.
func bmcHost(s string) string {
	s = strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://")
	s, _, _ = strings.Cut(s, "/")
	if h, _, err := net.SplitHostPort(s); err == nil {
		return h
	}
	return strings.Trim(s, "[]")
}

// ListReservations lists the addresses set aside by hand.
func (s *Store) ListReservations(ctx context.Context, q querier) ([]model.IPReservation, error) {
	out, err := queryAll[model.IPReservation](ctx, q, selectFrom[model.IPReservation]("ip_reservations")+" ORDER BY address")
	if err != nil {
		return nil, err
	}
	names, err := namesBy(ctx, q, "SELECT id, name FROM devices WHERE id IN (SELECT device_id FROM ip_reservations)")
	if err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].DeviceID != nil {
			out[i].DeviceName = names[*out[i].DeviceID]
		}
	}
	return out, nil
}

// GetReservation is one reservation.
func (s *Store) GetReservation(ctx context.Context, q querier, id int64) (*model.IPReservation, error) {
	v, err := queryOne[model.IPReservation](ctx, q, selectFrom[model.IPReservation]("ip_reservations")+" WHERE id = ?", id)
	if err != nil || v.DeviceID == nil {
		return v, err
	}
	err = q.QueryRowContext(ctx, "SELECT name FROM devices WHERE id = ?", *v.DeviceID).Scan(&v.DeviceName)
	return v, err
}

// normAddress makes a reservation's address canonical or says why it cannot.
func normAddress(in *model.IPReservationInput) error {
	a, err := netip.ParseAddr(strings.TrimSpace(in.Address))
	if err != nil || !model.CleanIP(a.String()) {
		return &FieldError{Code: "invalid", Field: "address", Detail: "not an IP address"}
	}
	in.Address = a.Unmap().String()
	return nil
}

// CreateReservation sets an address aside.
func (s *Store) CreateReservation(ctx context.Context, tx *sql.Tx, in *model.IPReservationInput) (int64, error) {
	if err := normAddress(in); err != nil {
		return 0, err
	}
	if err := mustExist(ctx, tx, "devices", in.DeviceID, "device_id"); err != nil {
		return 0, err
	}
	return insertRow(ctx, tx, "ip_reservations", in)
}

// UpdateReservation replaces a reservation if it is still at version.
func (s *Store) UpdateReservation(ctx context.Context, tx *sql.Tx, id, version int64, in *model.IPReservationInput) error {
	if err := normAddress(in); err != nil {
		return err
	}
	if err := mustExist(ctx, tx, "devices", in.DeviceID, "device_id"); err != nil {
		return err
	}
	return updateRow(ctx, tx, "ip_reservations", id, version, in, func() (any, error) { return s.GetReservation(ctx, seen{tx}, id) })
}

// DeleteReservation frees an address.
func (s *Store) DeleteReservation(ctx context.Context, tx *sql.Tx, id, version int64) error {
	return deleteRow(ctx, tx, "ip_reservations", id, version, func() (any, error) { return s.GetReservation(ctx, seen{tx}, id) })
}
