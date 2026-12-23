package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/kanggu12/dcimsum/internal/drift"
	"github.com/kanggu12/dcimsum/internal/model"
)

// What is done with the devices of a rack together: moving many at once, adding many at once,
// copying a rack, and what a rack as a whole draws, how warm it is and where its cables go.

// Move is a new place for a device.
type Move struct {
	ID        int64
	Version   int64
	RackID    *int64
	PositionU *int64
	Face      string
	Bays      int64
	Bay       int64
}

// inItem is err with its field named as that of the i-th thing of a list, so that a form of many
// shows the error at the one it is about.
func inItem(i int, err error) error {
	var fe *FieldError
	if !errors.As(err, &fe) {
		return err
	}
	c := *fe
	c.Field = "items[" + itoa(i) + "]." + fe.Field
	return &c
}

// MoveDevices gives each device its new place. The places are judged once all of them are
// written: two devices that trade places would each be in the other's way in either order. A
// device that overlaps where it ends up is refused unless force is set, and with it all of them.
func (s *Store) MoveDevices(ctx context.Context, tx *sql.Tx, moves []Move, force bool) error {
	placed := make([]*model.DeviceInput, len(moves))
	for i, m := range moves {
		d, err := s.GetStoredDevice(ctx, tx, m.ID)
		if err != nil {
			return err
		}
		in := d.DeviceInput
		in.RackID, in.PositionU, in.Face, in.Bays, in.Bay = m.RackID, m.PositionU, m.Face, m.Bays, m.Bay
		// One that stays where it is keeps an overlap it was given on purpose.
		stays, err := staysPut(ctx, tx, m.ID, &in)
		if err != nil {
			return err
		}
		if !stays {
			placed[i] = &in
		}
		if err := s.UpdateDevice(ctx, tx, m.ID, m.Version, &in, true); err != nil {
			return inItem(i, err)
		}
	}
	if force {
		return nil
	}
	for i, in := range placed {
		if in == nil {
			continue
		}
		if err := checkPlacement(ctx, tx, moves[i].ID, in, false); err != nil {
			return inItem(i, err)
		}
	}
	return nil
}

// CreateDevices adds devices in their order, all of them or none, and returns their ids. One
// that takes the space of another of the list is refused like one over a device that is there.
func (s *Store) CreateDevices(ctx context.Context, tx *sql.Tx, in []model.DeviceInput, force bool) ([]int64, error) {
	ids := make([]int64, len(in))
	made := map[int64]bool{}
	for i := range in {
		id, err := s.CreateDevice(ctx, tx, &in[i], force)
		if err != nil {
			var fe *FieldError
			if errors.As(err, &fe) {
				// The ones added before it are gone with the write, so they are named without an
				// id: a link to one would lead nowhere.
				for j, b := range fe.Blockers {
					if b.Entity == "device" && made[b.ID] {
						fe.Blockers[j].ID = 0
					}
				}
			}
			return nil, inItem(i, err)
		}
		ids[i], made[id] = id, true
	}
	return ids, nil
}

// rackDraw is what a rack draws now: what its devices say added up, how many of them do, and where all
// of its PDUs measure what they carry that, which has the switches and all else in it that has no BMC.
type rackDraw struct {
	said    float64
	read    int64
	metered bool
	watts   float64
}

// rackDraws is what the racks draw now, of one rack when only is not 0. Racks of which nothing is known
// are left out.
func rackDraws(ctx context.Context, q querier, only int64, answers answer) (map[int64]*rackDraw, error) {
	where, args := "", []any{seenSince(), answers}
	if only != 0 {
		where, args = " AND d.rack_id = ?", append(args, only)
	}
	out := map[int64]*rackDraw{}
	at := func(rack int64) *rackDraw {
		if out[rack] == nil {
			out[rack] = &rackDraw{}
		}
		return out[rack]
	}
	rows, err := q.QueryContext(ctx, `SELECT d.rack_id, count(n.power_watts), sum(n.power_watts) FROM devices d JOIN device_now n ON n.device_id = d.id
		WHERE d.rack_id IS NOT NULL AND n.power_watts IS NOT NULL AND `+counts("bmc")+where+" GROUP BY d.rack_id", args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var rack, n int64
		var w float64
		if err := rows.Scan(&rack, &n, &w); err != nil {
			rows.Close()
			return nil, err
		}
		r := at(rack)
		r.read, r.said, r.watts = n, w, w
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	// Every PDU in use of each rack, with what it said the last time while it answers.
	rows, err = q.QueryContext(ctx, `SELECT d.rack_id, meter.value FROM devices d LEFT JOIN device_now n ON n.device_id = d.id AND `+counts("snmp")+`
		LEFT JOIN facts meter ON meter.device_id = n.device_id AND meter.key = 'pdu.power_watts' AND meter.observed_at >= n.snmp_seen_at WHERE `+ofPDUs+where, args...)
	if err != nil {
		return nil, err
	}
	type meters struct {
		pdus, read int
		watts      float64
	}
	by := map[int64]*meters{}
	for rows.Next() {
		var rack int64
		var value sql.NullString
		if err := rows.Scan(&rack, &value); err != nil {
			rows.Close()
			return nil, err
		}
		if by[rack] == nil {
			by[rack] = &meters{}
		}
		by[rack].pdus++
		var w *float64
		if value.Valid && json.Unmarshal([]byte(value.String), &w) == nil && w != nil {
			by[rack].read, by[rack].watts = by[rack].read+1, by[rack].watts+*w
		}
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	var across map[int64]bool
	if len(by) > 0 {
		if across, err = fedAcross(ctx, q, only); err != nil {
			return nil, err
		}
	}
	for rack, m := range by {
		if across[rack] {
			continue
		}
		said := 0.0
		if out[rack] != nil {
			said = out[rack].said
		}
		if byPDUs(m.pdus, m.read, m.watts, said) {
			r := at(rack)
			r.metered, r.watts = true, m.watts
		}
	}
	return out, nil
}

// RackStatsOf works out what the devices of racks say together, of one rack when only is not 0:
// the power they draw, the warmest air they take in, and how many of them have an issue, disagree
// with their record or could not be collected. Power and air are of the BMCs that still answer, or the
// power of the PDUs where all of a rack's measure it (rackDraws).
func (s *Store) RackStatsOf(ctx context.Context, q querier, only int64) (map[int64]*model.RackStats, error) {
	out := map[int64]*model.RackStats{}
	at := func(rack int64) *model.RackStats {
		if out[rack] == nil {
			out[rack] = &model.RackStats{}
		}
		return out[rack]
	}
	where, args := "", []any{}
	if only != 0 {
		where, args = " AND d.rack_id = ?", []any{only}
	}
	now := append([]any{seenSince()}, args...)
	// From the one row each device has of how it is now, and not from its facts: with 20,000 devices
	// that took 200 ms of every look at the chain of power.
	rows, err := q.QueryContext(ctx, `SELECT d.rack_id, max(n.inlet_temp) FROM devices d JOIN device_now n ON n.device_id = d.id
		WHERE d.rack_id IS NOT NULL AND n.inlet_temp IS NOT NULL AND n.bmc_ok = 1 AND n.bmc_seen_at >= ?`+where+" GROUP BY d.rack_id", now...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var rack int64
		var inlet float64
		if err := rows.Scan(&rack, &inlet); err != nil {
			rows.Close()
			return nil, err
		}
		at(rack).InletMaxC = &inlet
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	draws, err := rackDraws(ctx, q, only, answering)
	if err != nil {
		return nil, err
	}
	for rack, d := range draws {
		st := at(rack)
		st.PowerW, st.PowerRead, st.PowerMetered = &d.watts, d.read, d.metered
	}
	for _, c := range []struct {
		add func(*model.RackStats, int64)
		sql string
	}{
		{func(st *model.RackStats, n int64) { st.Critical = n }, isCritical},
		{func(st *model.RackStats, n int64) { st.Warning = n }, isWarning},
		{func(st *model.RackStats, n int64) { st.Drift = n }, "EXISTS (SELECT 1 FROM drift_items x WHERE x.device_id = d.id)"},
		// The same failures the device list filters by, so that a count leads to a list of as many.
		{func(st *model.RackStats, n int64) { st.Failing = n }, "d.id IN (" + failing + ")"},
	} {
		counts, err := countBy(ctx, q, "SELECT d.rack_id, count(*) FROM devices d WHERE d.rack_id IS NOT NULL AND "+c.sql+where+" GROUP BY d.rack_id", args...)
		if err != nil {
			return nil, err
		}
		for rack, n := range counts {
			c.add(at(rack), n)
		}
	}
	return out, nil
}

// Power of a PDU

// PDULoad is a PDU's outlets with what is plugged into them, and what that draws against what
// the PDU can give. A device with two power cables on two PDUs draws part of its power from
// each, taken as even parts; if the other PDU fails it draws all of it from this one.
func (s *Store) PDULoad(ctx context.Context, q querier, id int64) (*model.PDULoad, error) {
	d, err := s.GetDevice(ctx, q, id)
	if err != nil {
		return nil, err
	}
	out := &model.PDULoad{Outlets: []model.PDUOutlet{}, RatedW: ratedWatts(&d.DeviceInput), Count: d.PDUOutlets}
	rows, err := q.QueryContext(ctx, `SELECT e.port, e.cable_id, c.label, o.port, p.id, p.name, p.kind,
		(SELECT value FROM facts f WHERE f.device_id = p.id AND f.key = 'bmc.power_watts' AND p.id IN (`+powerKnown+`)),
		(SELECT count(*) FROM cable_ends x JOIN cables y ON y.id = x.cable_id WHERE x.device_id = p.id AND y.kind = 'power')
		FROM cable_ends e JOIN cables c ON c.id = e.cable_id JOIN cable_ends o ON o.cable_id = e.cable_id AND o.side <> e.side
		JOIN devices p ON p.id = o.device_id WHERE e.device_id = ? AND c.kind = 'power'`, seenSince(), id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var v model.PDUOutlet
		var watts sql.NullString
		if err := rows.Scan(&v.Port, &v.CableID, &v.Label, &v.DevicePort, &v.DeviceID, &v.DeviceName, &v.DeviceKind, &watts, &v.Cords); err != nil {
			rows.Close()
			return nil, err
		}
		if watts.Valid {
			json.Unmarshal([]byte(watts.String), &v.PowerW)
		}
		if v.PowerW != nil {
			out.Read++
		}
		out.Outlets = append(out.Outlets, v)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	users, err := pluggedIn(ctx, q, out.Outlets)
	if err != nil {
		return nil, err
	}
	// A device's power is split over the cables that give it some. One with a dead power supply draws
	// nothing here through that one, and would not if this PDU fed it alone. alone has each device
	// once however many of its cables are here.
	alone := map[int64]float64{}
	for i := range out.Outlets {
		v := &out.Outlets[i]
		live, share := v.Cords, true
		if u := users[v.DeviceID]; u != nil {
			on := u.live()
			live, share = int64(len(on)), slices.ContainsFunc(on, func(c *powerCord) bool { return c.cable == v.CableID })
			for _, c := range u.cords {
				if c.cable == v.CableID {
					v.SupplyOut = c.out
				}
			}
		}
		if v.PowerW != nil && share {
			out.LoadW += *v.PowerW / float64(max(live, 1))
			alone[v.DeviceID] = *v.PowerW
		}
	}
	for _, w := range alone {
		out.AloneW += w
	}
	sort.SliceStable(out.Outlets, func(i, j int) bool { return model.NaturalLess(out.Outlets[i].Port, out.Outlets[j].Port) })
	return out, measuredLoad(ctx, q, id, out)
}

// pluggedIn are the devices in a PDU's outlets that have a dead power supply, with all their power
// cables and which of them give nothing (powerplan.go). The others are left out: there is nothing to
// say of them.
func pluggedIn(ctx context.Context, q querier, outlets []model.PDUOutlet) (map[int64]*powerUser, error) {
	pl := &powerPlan{users: map[int64]*powerUser{}}
	args := []any{}
	for _, o := range outlets {
		if pl.users[o.DeviceID] == nil {
			pl.users[o.DeviceID] = &powerUser{id: o.DeviceID, watts: o.PowerW}
			args = append(args, o.DeviceID)
		}
	}
	if len(args) == 0 {
		return nil, nil
	}
	rows, err := q.QueryContext(ctx, `SELECT e.device_id, e.cable_id, e.port FROM cable_ends e JOIN cables c ON c.id = e.cable_id
		WHERE c.kind = 'power' AND c.status <> 'planned' AND e.device_id IN (`+marks(len(args))+") ORDER BY e.cable_id", args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		c := &powerCord{}
		if err := rows.Scan(&id, &c.cable, &c.port); err != nil {
			rows.Close()
			return nil, err
		}
		pl.users[id].cords = append(pl.users[id].cords, c)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	if err := readSupplies(ctx, q, pl, 0); err != nil {
		return nil, err
	}
	for id, u := range pl.users {
		if len(u.out()) == 0 {
			delete(pl.users, id)
		}
	}
	return pl.users, nil
}

// measuredLoad adds what the PDU says itself over SNMP, while it answers, and of that what it said
// the last time: a reading it left out then is not what it is now.
func measuredLoad(ctx context.Context, q querier, id int64, out *model.PDULoad) error {
	rows, err := q.QueryContext(ctx, `SELECT f.key, f.value, f.observed_at FROM facts f JOIN device_now n ON n.device_id = f.device_id
		WHERE f.device_id = ? AND f.key IN ('pdu.power_watts', 'pdu.current_amps', 'pdu.outlets')
		AND n.snmp_ok = 1 AND n.snmp_seen_at >= ? AND f.observed_at >= n.snmp_seen_at`, id, seenSince())
	if err != nil {
		return err
	}
	var outlets []struct {
		Outlet string   `json:"outlet"`
		State  string   `json:"state"`
		Watts  *float64 `json:"power_watts"`
	}
	for rows.Next() {
		var key, value string
		var at model.Millis
		if err := rows.Scan(&key, &value, &at); err != nil {
			rows.Close()
			return err
		}
		switch key {
		case "pdu.power_watts":
			err, out.MeasuredAt = json.Unmarshal([]byte(value), &out.MeasuredW), &at
		case "pdu.current_amps":
			err, out.MeasuredAt = json.Unmarshal([]byte(value), &out.MeasuredA), &at
		case "pdu.outlets":
			err = json.Unmarshal([]byte(value), &outlets)
		}
		if err != nil {
			rows.Close()
			return err
		}
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	for _, o := range outlets {
		for i := range out.Outlets {
			if at := &out.Outlets[i]; outletKey(at.Port) == outletKey(o.Outlet) {
				at.State, at.MeasuredW = o.State, o.Watts
			}
		}
	}
	return nil
}

// outletKey is an outlet's name in the one spelling that compares: 7, outlet 7 and Outlet-07 are
// one.
func outletKey(s string) string {
	s = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "outlet")
	return strings.TrimLeft(s, " #_-0")
}

// ratedWatts is what a PDU can give in watts, nil when its label is not recorded. With three
// phases the voltage is between two of them, and the power is the square root of 3 times theirs.
func ratedWatts(in *model.DeviceInput) *float64 {
	if in.PDUVolts == nil || in.PDUAmps == nil {
		return nil
	}
	w := float64(*in.PDUVolts) * float64(*in.PDUAmps)
	if in.PDUPhases == 3 {
		w *= math.Sqrt(3)
	}
	w = math.Round(w)
	return &w
}

// Uplinks

// RackUplinks lists where the network of a rack goes: each port of a device in it that is joined
// to something outside it, by a recorded cable, by what LLDP saw, or by both. Power cables are
// left out, and so are links between two devices of the rack.
func (s *Store) RackUplinks(ctx context.Context, q querier, rack int64) ([]model.RackUplink, error) {
	type device struct {
		id         int64
		name, kind string
		rack       sql.NullInt64
		rackName   string
	}
	// Every device by the names it goes by, to tell whose port LLDP saw. Two devices of one name
	// say nothing about which it was.
	byID := map[int64]device{}
	byName := map[string]int64{}
	goes := func(id int64, name string) {
		k := drift.HostKey(name)
		if k == "" {
			return
		}
		if other, ok := byName[k]; ok && other != id {
			byName[k] = 0
		} else {
			byName[k] = id
		}
	}
	rows, err := q.QueryContext(ctx, "SELECT d.id, d.name, d.kind, d.rack_id, ifnull(r.name, ''), d.recorded_hostname FROM devices d LEFT JOIN racks r ON r.id = d.rack_id")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var d device
		var recorded string
		if err := rows.Scan(&d.id, &d.name, &d.kind, &d.rack, &d.rackName, &recorded); err != nil {
			rows.Close()
			return nil, err
		}
		byID[d.id] = d
		goes(d.id, d.name)
		goes(d.id, recorded)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	// The names the systems give themselves, in one reading of an index (as newPeerFinder's) and not
	// one for each device.
	rows, err = q.QueryContext(ctx, `SELECT device_id, ifnull(json_extract(value, '$'), '') FROM facts
		WHERE key IN ('os.hostname', 'os.fqdn', 'system.serial', 'bmc.system.serial', 'system.product') AND key = 'os.hostname'`)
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
		goes(id, name)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	inside := func(id int64) bool { d, ok := byID[id]; return ok && d.rack.Valid && d.rack.Int64 == rack }
	out := []model.RackUplink{}
	// The ports with a recorded cable, also those that stay in the rack: what LLDP sees there is
	// not an uplink without a cable.
	type port struct {
		name string
		at   int // in out, -1 for a cable that stays in the rack
	}
	cabled := map[int64][]port{}
	rows, err = q.QueryContext(ctx, `SELECT e.device_id, e.port, e.cable_id, c.kind, c.status, o.device_id, o.port FROM devices d
		JOIN cable_ends e ON e.device_id = d.id JOIN cables c ON c.id = e.cable_id
		JOIN cable_ends o ON o.cable_id = e.cable_id AND o.side <> e.side
		WHERE d.rack_id = ? AND c.kind <> 'power' ORDER BY e.device_id, e.port`, rack)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var u model.RackUplink
		var cable, peer int64
		if err := rows.Scan(&u.DeviceID, &u.Port, &cable, &u.CableKind, &u.CableStatus, &peer, &u.PeerPort); err != nil {
			rows.Close()
			return nil, err
		}
		if inside(peer) {
			cabled[u.DeviceID] = append(cabled[u.DeviceID], port{u.Port, -1})
			continue
		}
		p := byID[peer]
		u.CableID, u.PeerID, u.PeerName, u.PeerRack = &cable, &peer, p.name, p.rackName
		cabled[u.DeviceID] = append(cabled[u.DeviceID], port{u.Port, len(out)})
		out = append(out, u)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	seen, err := queryAll[model.ObservedNeighbor](ctx, q, selectFrom[model.ObservedNeighbor]("observed_neighbors")+
		" WHERE device_id IN (SELECT id FROM devices WHERE rack_id = ?) ORDER BY device_id, local_port", rack)
	if err != nil {
		return nil, err
	}
	if err := nameAsCabled(ctx, q, func(yield func(*model.ObservedNeighbor) bool) {
		for i := range seen {
			if !yield(&seen[i]) {
				return
			}
		}
	}); err != nil {
		return nil, err
	}
	// The nodes of the fabric that have no name there, each looked up once.
	nodes := map[string]int64{}
	for i := range seen {
		n := &seen[i]
		u := model.RackUplink{DeviceID: n.DeviceID, Port: n.LocalPort, PeerName: n.SystemName}
		peer := byName[drift.HostKey(u.PeerName)]
		if n.Medium == model.InfiniBand && peer == 0 {
			id, ok := nodes[n.ChassisID]
			if !ok {
				if id, err = deviceByGUID(ctx, q, n.ChassisID); err != nil {
					return nil, err
				}
				nodes[n.ChassisID] = id
			}
			peer = id
		}
		known := false
		for _, p := range cabled[u.DeviceID] {
			if !drift.SamePort(p.name, u.Port) {
				continue
			}
			known = true
			if p.at >= 0 {
				// The cable is recorded: LLDP saw the same device at its end, or another one.
				out[p.at].Seen = true
				if c := out[p.at]; peer != 0 && c.PeerID != nil && peer != *c.PeerID {
					out[p.at].SeenPeer = u.PeerName
				}
			}
		}
		if known || (peer != 0 && inside(peer)) {
			continue
		}
		u.Seen, u.PeerPort = true, firstOf(n.PortID, n.PortDescr)
		if peer != 0 {
			p := byID[peer]
			u.PeerID, u.PeerName, u.PeerRack = &peer, p.name, p.rackName
		}
		out = append(out, u)
	}
	// What the interface itself says about its link: up or down, and how fast it runs.
	rows, err = q.QueryContext(ctx, `SELECT d.id, json_extract(i.value, '$.name'), ifnull(json_extract(i.value, '$.state'), ''), json_extract(i.value, '$.speed_mbps')
		FROM devices d JOIN facts f ON f.device_id = d.id AND f.key = 'net.interfaces', json_each(f.value) i WHERE d.rack_id = ?`, rack)
	if err != nil {
		return nil, err
	}
	type link struct {
		state string
		speed sql.NullFloat64
	}
	links := map[int64]map[string]link{}
	for rows.Next() {
		var id int64
		var name sql.NullString
		var l link
		if err := rows.Scan(&id, &name, &l.state, &l.speed); err != nil {
			rows.Close()
			return nil, err
		}
		if links[id] == nil {
			links[id] = map[string]link{}
		}
		links[id][strings.ToLower(name.String)] = l
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	for i := range out {
		u := &out[i]
		u.DeviceName, u.DeviceKind = byID[u.DeviceID].name, byID[u.DeviceID].kind
		if l, ok := links[u.DeviceID][strings.ToLower(u.Port)]; ok {
			u.State = l.state
			if l.speed.Valid && l.speed.Float64 > 0 {
				n := int64(l.speed.Float64)
				u.SpeedMbps = &n
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.DeviceName != b.DeviceName {
			return model.NaturalLess(a.DeviceName, b.DeviceName)
		}
		return model.NaturalLess(a.Port, b.Port)
	})
	return out, nil
}

// Copying a rack

// DeviceCopy is a device to copy and the name of its copy.
type DeviceCopy struct {
	ID   int64
	Name string
}

// CopyRack adds a rack like another one, next to it in its room, and with it copies of the
// devices named: each in the same units, planned, with what says which machine it is (its
// addresses, serial, asset tag and hostname) and who reads it left out.
func (s *Store) CopyRack(ctx context.Context, tx *sql.Tx, id int64, name string, devices []DeviceCopy) (rack int64, made []int64, err error) {
	from, err := s.GetRack(ctx, tx, id)
	if err != nil {
		return 0, nil, err
	}
	in := from.RackInput
	in.Name = name
	if in.XMM, in.YMM, err = s.placeBeside(ctx, tx, from); err != nil {
		return 0, nil, err
	}
	if rack, err = s.CreateRack(ctx, tx, &in); err != nil {
		return 0, nil, err
	}
	for i, c := range devices {
		d, err := s.GetStoredDevice(ctx, tx, c.ID)
		if err != nil {
			return 0, nil, err
		}
		if d.RackID == nil || *d.RackID != id {
			return 0, nil, inDevice(i, &FieldError{Code: "invalid", Field: "id", Detail: d.Name + " is not in the rack"})
		}
		n := model.DeviceInput{Name: c.Name, Kind: d.Kind, RoleID: d.RoleID, Status: "planned", RackID: &rack, PositionU: d.PositionU,
			HeightU: d.HeightU, Face: d.Face, FullDepth: d.FullDepth, StandSide: d.StandSide, Bays: d.Bays, Bay: d.Bay, WeightKG: d.WeightKG, SSHPort: d.SSHPort, BMCSSHPort: d.BMCSSHPort,
			BMCProtocol: d.BMCProtocol, BMCTLS: d.BMCTLS, RecordedManufacturer: d.RecordedManufacturer, RecordedModel: d.RecordedModel,
			Tags: d.Tags, PDUVolts: d.PDUVolts, PDUAmps: d.PDUAmps, PDUPhases: d.PDUPhases, PDUOutlets: d.PDUOutlets,
			PanelPairs: d.PanelPairs}
		// Two devices the first rack holds in one place on purpose are in one place in the copy.
		did, err := s.CreateDevice(ctx, tx, &n, true)
		if err != nil {
			return 0, nil, inDevice(i, err)
		}
		made = append(made, did)
	}
	return rack, made, nil
}

// RackShape is what new racks are like. What is left at 0 or empty is as on the rack they stand
// beside, or as a rack usually is in a room that has none.
type RackShape struct {
	WidthMM, DepthMM, HeightU int64
	Status                    string
}

// AddRacks adds racks to a room where there is floor for them: beside its last one by name, each
// next to the one before, or from the corner of a room that has none.
func (s *Store) AddRacks(ctx context.Context, tx *sql.Tx, roomID int64, names []string, shape RackShape) ([]int64, error) {
	room, err := s.GetRoom(ctx, tx, roomID)
	if err != nil {
		return nil, err
	}
	racks, err := s.ListRacks(ctx, tx, RackFilter{RoomID: roomID})
	if err != nil {
		return nil, err
	}
	last := model.Rack{RackInput: model.RackInput{RoomID: roomID, XMM: room.TileMM, YMM: room.TileMM, WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active"}}
	if n := len(racks); n > 0 {
		last = racks[n-1]
		last.Status = "active"
	}
	for _, f := range []struct{ to, from *int64 }{{&last.WidthMM, &shape.WidthMM}, {&last.DepthMM, &shape.DepthMM}, {&last.HeightU, &shape.HeightU}} {
		if *f.from != 0 {
			*f.to = *f.from
		}
	}
	if shape.Status != "" {
		last.Status = shape.Status
	}
	ids := make([]int64, len(names))
	for i, name := range names {
		in := last.RackInput
		// What is said of one rack alone is not said of the next.
		in.Name, in.Description, in.Tags, in.Locked = name, "", nil, false
		if in.XMM, in.YMM, err = s.placeBeside(ctx, tx, &last); err != nil {
			return nil, err
		}
		// The name of a row goes on only along the row.
		if along := in.YMM == last.YMM; along != (in.Rotation%180 == 0) {
			in.RowLabel = ""
		}
		if ids[i], err = s.CreateRack(ctx, tx, &in); err != nil {
			return nil, inName(i, err)
		}
		last.RackInput = in
	}
	return ids, nil
}

// inName is err with its field named as that of the i-th name of a list.
func inName(i int, err error) error {
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Field != "name" {
		return err
	}
	c := *fe
	c.Field = "names[" + itoa(i) + "]"
	return &c
}

// inDevice is err with its field named as that of the i-th device of a copied rack.
func inDevice(i int, err error) error {
	var fe *FieldError
	if !errors.As(err, &fe) {
		return err
	}
	c := *fe
	c.Field = "devices[" + itoa(i) + "]." + fe.Field
	return &c
}

// box is a rectangle of a room's floor in millimetres.
type box struct{ x, y, w, d int64 }

// footprint is the floor a thing covers: its size turned about its middle.
func footprint(x, y, w, d, rotation int64) box {
	if rotation%180 == 0 {
		return box{x, y, w, d}
	}
	return box{x + (w-d)/2, y + (d-w)/2, d, w}
}

func (b box) meets(o box) bool {
	return b.x < o.x+o.w && o.x < b.x+b.w && b.y < o.y+o.d && o.y < b.y+b.d
}

// placeBeside is the free place of a room nearest to a rack for another of its size, turned the
// same way: on along its row first, then in any row. A room with no such place is said so.
func (s *Store) placeBeside(ctx context.Context, tx *sql.Tx, r *model.Rack) (x, y int64, err error) {
	room, err := s.GetRoom(ctx, tx, r.RoomID)
	if err != nil {
		return 0, 0, err
	}
	racks, err := s.ListRacks(ctx, tx, RackFilter{RoomID: r.RoomID})
	if err != nil {
		return 0, 0, err
	}
	things, err := s.ListRoomObjects(ctx, tx, r.RoomID)
	if err != nil {
		return 0, 0, err
	}
	var taken []box
	for _, k := range racks {
		taken = append(taken, footprint(k.XMM, k.YMM, k.WidthMM, k.DepthMM, k.Rotation))
	}
	for _, o := range things {
		// A zone or a label marks the floor and takes none of it.
		if o.Kind == "zone" || o.Kind == "label" {
			continue
		}
		taken = append(taken, footprint(o.XMM, o.YMM, o.WMM, o.DMM, o.Rotation))
	}
	me := footprint(r.XMM, r.YMM, r.WidthMM, r.DepthMM, r.Rotation)
	// The way along the row is the way the rack is wide.
	stepX, stepY := me.w, room.TileMM
	if r.Rotation%180 != 0 {
		stepX, stepY = room.TileMM, me.d
	}
	free := func(b box) bool {
		if b.x < 0 || b.y < 0 || b.x+b.w > room.WidthMM || b.y+b.d > room.DepthMM {
			return false
		}
		for _, t := range taken {
			if b.meets(t) {
				return false
			}
		}
		return true
	}
	along, off := room.WidthMM/stepX, room.DepthMM/stepY
	if r.Rotation%180 != 0 {
		along, off = off, along
	}
	for a, o := range nearest(along, off) {
		dx, dy := a, o
		if r.Rotation%180 != 0 {
			dx, dy = o, a
		}
		if b := (box{me.x + dx*stepX, me.y + dy*stepY, me.w, me.d}); free(b) {
			return r.XMM + dx*stepX, r.YMM + dy*stepY, nil
		}
	}
	return 0, 0, &FieldError{Code: "no_place", Field: "room_id", Detail: fmt.Sprintf("%s has no free place for another rack of this size", room.Name)}
}

// nearest gives the places in steps from a rack, up to along on its row and off beside it either way,
// the nearest first; a step off its row counts as ten along it, so that the row it stands in fills
// before another one starts. Of two as near, the one on to the right comes first, then the one
// nearer to the row, then the one further down. They are found as they are asked for: a room of a
// kilometer has 66 million, which took the server 6 GB and half a minute to list before it looked at
// the first.
func nearest(along, off int64) iter.Seq2[int64, int64] {
	return func(yield func(a, o int64) bool) {
		for far := int64(0); far <= along+10*off; far++ {
			for _, back := range []bool{false, true} {
				for rows := int64(0); rows <= min(off, far/10); rows++ {
					a := far - 10*rows
					if a > along {
						continue
					}
					// On to the right, or back: straight across from the rack, further down or up.
					for i, at := range [][2]int64{{a, rows}, {a, -rows}, {-a, rows}, {-a, -rows}} {
						// On the row itself, or straight across, two of the four are one.
						if rows == 0 && i%2 == 1 || a == 0 && i >= 2 {
							continue
						}
						if (at[0] < 0 || at[0] == 0 && at[1] < 0) != back {
							continue
						}
						if !yield(at[0], at[1]) {
							return
						}
					}
				}
			}
		}
	}
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// maxModels is the most models listed: a form offers them, and nobody reads past that.
const maxModels = 1000

// DeviceModels lists the models devices are recorded with, the most used first, each as the most
// of its devices are mounted. A model written in two cases (PowerEdge, POWEREDGE) is one, in the
// way most devices have it.
func (s *Store) DeviceModels(ctx context.Context, q querier) ([]model.DeviceModel, error) {
	rows, err := q.QueryContext(ctx, `SELECT recorded_manufacturer, recorded_model, kind, height_u, full_depth, bays, count(*) AS n
		FROM devices WHERE recorded_model <> '' GROUP BY 1, 2, 3, 4, 5, 6 ORDER BY n DESC, 2, 1, 3, 4, 5, 6`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.DeviceModel
	at := map[string]int{}
	for rows.Next() {
		var m model.DeviceModel
		if err := rows.Scan(&m.Manufacturer, &m.Model, &m.Kind, &m.HeightU, &m.FullDepth, &m.Bays, &m.Devices); err != nil {
			return nil, err
		}
		key := strings.ToLower(m.Manufacturer + "\x00" + m.Model)
		// The first of a model is how the most of them are; the others only count.
		if i, ok := at[key]; ok {
			out[i].Devices += m.Devices
			continue
		}
		if len(out) < maxModels {
			at[key] = len(out)
			out = append(out, m)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Closed here: the weights are asked for on the same connection where this is a write.
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := modelWeights(ctx, q, func(maker, name string) *model.DeviceModel {
		if i, ok := at[strings.ToLower(maker+"\x00"+name)]; ok {
			return &out[i]
		}
		return nil
	}); err != nil {
		return nil, err
	}
	// The days kept for each, and the models kept that no device is of (life.go).
	if out, err = addKeptModels(ctx, q, out, at); err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Devices > out[j].Devices })
	return out, nil
}

// modelWeights gives each model the weight that most of its devices with one have. Not all of them
// have one, so it is counted apart from how they are mounted.
func modelWeights(ctx context.Context, q querier, find func(maker, name string) *model.DeviceModel) error {
	rows, err := q.QueryContext(ctx, `SELECT recorded_manufacturer, recorded_model, weight_kg, count(*) AS n
		FROM devices WHERE recorded_model <> '' AND weight_kg IS NOT NULL GROUP BY 1, 2, 3 ORDER BY n DESC, 2, 1, 3`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var maker, name string
		var kg float64
		var n int64
		if err := rows.Scan(&maker, &name, &kg, &n); err != nil {
			rows.Close()
			return err
		}
		if m := find(maker, name); m != nil && m.WeightKG == nil {
			m.WeightKG = &kg
		}
	}
	return closeRows(rows)
}
