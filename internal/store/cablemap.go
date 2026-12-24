package store

import (
	"cmp"
	"context"
	"slices"
)

// CableMap is the cabling of one room or one device as a drawing needs it: the devices with where
// they stand, and the cables between them.
type CableMap struct {
	Devices []MapDevice `json:"devices" nullable:"false"`
	Cables  []MapCable  `json:"cables" nullable:"false"`
}

// MapDevice is a device with a cable of the map in it.
type MapDevice struct {
	FleetDevice
	Kind   string `json:"kind" enum:"server,switch,storage,pdu,patch_panel,ups,cooling,sensor,other"`
	RackID *int64 `json:"rack_id"`
}

// MapCable is a cable of the map.
type MapCable struct {
	ID     int64   `json:"id"`
	Kind   string  `json:"kind" enum:"copper,fiber,dac,aoc,infiniband,power,other"`
	Status string  `json:"status" enum:"planned,connected,decommissioning"`
	A      MapEnd  `json:"a"`
	B      *MapEnd `json:"b,omitempty" doc:"Left out when the other end is not on record."`
	// Elsewhere is as in model.Cable.
	Elsewhere bool `json:"elsewhere,omitempty" doc:"Its other end is at a device that you do not see."`
	// Differs is what LLDP sees at one of its ports, where that is not the other end on record.
	Differs string `json:"differs,omitempty" doc:"What LLDP sees at one of its ports, where that is not the end on record."`
}

// MapEnd is one end of it. The device's name is in the map's devices.
type MapEnd struct {
	DeviceID int64  `json:"device_id"`
	Port     string `json:"port"`
}

// CableMapFilter is what a map is of: one device, or the room with this id.
type CableMapFilter struct {
	DeviceID int64
	RoomID   int64
	Kind     string
}

// mapSight is what somebody who does not see everything sees of the devices: those there are for them, and those of them
// that a map is of.
type mapSight struct{ devices, within map[int64]bool }

// seenOnly is what the person of a context sees for a map, nil for everything.
func (s *Store) seenOnly(ctx context.Context, q querier, f CableMapFilter) (*mapSight, error) {
	if a := AccessOf(ctx); a == nil || !a.Narrow() {
		return nil, nil
	}
	devices, err := s.AllIDs(ctx, q, "devices")
	if err != nil {
		return nil, err
	}
	out := &mapSight{devices: devices, within: map[int64]bool{f.DeviceID: devices[f.DeviceID]}}
	if f.DeviceID != 0 {
		return out, nil
	}
	list, err := ids(ctx, q, "SELECT d.id FROM devices d JOIN racks r ON r.id = d.rack_id WHERE r.room_id = ?", f.RoomID)
	for _, id := range list {
		out.within[id] = true
	}
	return out, err
}

// differing is what LLDP sees at the ports of whose cable something else is on record.
func differing(ctx context.Context, q querier) (map[MapEnd]string, error) {
	rows, err := q.QueryContext(ctx, "SELECT device_id, field, observed FROM drift_items WHERE kind = 'cable'")
	if err != nil {
		return nil, err
	}
	out := map[MapEnd]string{}
	for rows.Next() {
		var e MapEnd
		var observed string
		if err := rows.Scan(&e.DeviceID, &e.Port, &observed); err != nil {
			rows.Close()
			return nil, err
		}
		out[e] = observed
	}
	return out, closeRows(rows)
}

// CableMap reads the cables of a device, or those with an end in a room, with every device at
// their ends, also those that stand in another room.
func (s *Store) CableMap(ctx context.Context, q querier, f CableMapFilter) (*CableMap, error) {
	// The cables are read as they are for everybody, and what somebody does not see of them is left out below: with the views
	// of what a person sees in the statement, MySQL took seconds for it.
	scope, args := "SELECT DISTINCT cable_id FROM cable_ends WHERE device_id = ?", []any{f.DeviceID}
	if f.DeviceID == 0 {
		scope, args = `SELECT DISTINCT e.cable_id FROM racks r JOIN devices d ON d.rack_id = r.id JOIN cable_ends e ON e.device_id = d.id WHERE r.room_id = ?`, []any{f.RoomID}
	}
	query := `SELECT c.id, c.kind, c.status, a.device_id, a.port, b.device_id, b.port
		FROM (` + scope + `) n JOIN cables c ON c.id = n.cable_id LEFT JOIN cable_ends a ON a.cable_id = c.id AND a.side = 'a' LEFT JOIN cable_ends b ON b.cable_id = c.id AND b.side = 'b'`
	if f.Kind != "" {
		query, args = query+" WHERE c.kind = ?", append(args, f.Kind)
	}
	sight, err := s.seenOnly(ctx, q, f)
	if err != nil {
		return nil, err
	}
	differs, err := differing(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(Everything(ctx), query+" ORDER BY c.id", args...)
	if err != nil {
		return nil, err
	}
	out := &CableMap{Devices: []MapDevice{}, Cables: []MapCable{}}
	seen := map[int64]bool{}
	for rows.Next() {
		var c MapCable
		var first, device *int64
		var at, port *string
		if err := rows.Scan(&c.ID, &c.Kind, &c.Status, &first, &at, &device, &port); err != nil {
			rows.Close()
			return nil, err
		}
		ends := make([]MapEnd, 0, 2)
		// One of those the map is of has to be theirs: a cable that only passes them is not in it.
		within := sight == nil
		for _, e := range []struct {
			id   *int64
			port *string
		}{{first, at}, {device, port}} {
			switch {
			case e.id == nil || e.port == nil:
			case sight != nil && !sight.devices[*e.id]:
				c.Elsewhere = true
			default:
				ends, within = append(ends, MapEnd{*e.id, *e.port}), within || sight.within[*e.id]
			}
		}
		if len(ends) == 0 || !within {
			continue
		}
		// An end that the person does not see can be the first one: theirs stands in its place.
		if c.A = ends[0]; len(ends) > 1 {
			c.B = &ends[1]
		}
		for _, e := range ends {
			seen[e.DeviceID] = true
			c.Differs = cmp.Or(c.Differs, differs[e])
		}
		out.Cables = append(out.Cables, c)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	// A device alone is in its own map, also with no cable.
	if f.DeviceID != 0 {
		seen[f.DeviceID] = true
	}
	ids := make([]any, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	for part := range slices.Chunk(ids, fillChunk) {
		rows, err := q.QueryContext(ctx, `SELECT d.id, d.name, d.status, ifnull(m.name, ''), ifnull(r.name, ''), d.position_u, d.kind, d.rack_id
			FROM devices d LEFT JOIN racks r ON r.id = d.rack_id LEFT JOIN rooms m ON m.id = r.room_id WHERE d.id IN (`+marks(len(part))+`)`, part...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var d MapDevice
			if err := rows.Scan(&d.ID, &d.Name, &d.Status, &d.RoomName, &d.RackName, &d.Position, &d.Kind, &d.RackID); err != nil {
				rows.Close()
				return nil, err
			}
			out.Devices = append(out.Devices, d)
		}
		if err := closeRows(rows); err != nil {
			return nil, err
		}
	}
	slices.SortFunc(out.Devices, func(a, b MapDevice) int { return naturalCompare(a.Name, b.Name) })
	return out, nil
}
