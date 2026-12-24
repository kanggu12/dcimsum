package store

import (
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

// twoEnded are the cables with both of their ends on record.
func (s *Store) twoEnded(ctx context.Context, q querier) (map[int64]bool, error) {
	list, err := ids(ctx, q, "SELECT cable_id FROM cable_ends GROUP BY cable_id HAVING count(*) > 1")
	out := make(map[int64]bool, len(list))
	for _, id := range list {
		out[id] = true
	}
	return out, err
}

// CableMap reads the cables of a device, or those with an end in a room, with every device at
// their ends, also those that stand in another room.
func (s *Store) CableMap(ctx context.Context, q querier, f CableMapFilter) (*CableMap, error) {
	scope, args := "SELECT DISTINCT cable_id FROM cable_ends WHERE device_id = ?", []any{f.DeviceID}
	if f.DeviceID == 0 {
		scope, args = `SELECT DISTINCT e.cable_id FROM racks r JOIN devices d ON d.rack_id = r.id JOIN cable_ends e ON e.device_id = d.id WHERE r.room_id = ?`, []any{f.RoomID}
	}
	// Which cables those are is worked out first and once. Within an IN, MySQL did it for every cable of somebody who sees a
	// part of the places, for 12 s with 20,000 devices, once its statistics were new.
	query := `SELECT c.id, c.kind, c.status, a.device_id, a.port, b.device_id, b.port, coalesce(da.observed, db.observed, '')
		FROM (` + scope + `) n JOIN cables c ON c.id = n.cable_id LEFT JOIN cable_ends a ON a.cable_id = c.id AND a.side = 'a' LEFT JOIN cable_ends b ON b.cable_id = c.id AND b.side = 'b'
		LEFT JOIN drift_items da ON da.device_id = a.device_id AND da.kind = 'cable' AND da.field = a.port
		LEFT JOIN drift_items db ON db.device_id = b.device_id AND db.kind = 'cable' AND db.field = b.port`
	if f.Kind != "" {
		query, args = query+" WHERE c.kind = ?", append(args, f.Kind)
	}
	rows, err := q.QueryContext(ctx, query+" ORDER BY c.id", args...)
	if err != nil {
		return nil, err
	}
	out := &CableMap{Devices: []MapDevice{}, Cables: []MapCable{}}
	seen := map[int64]bool{}
	for rows.Next() {
		var c MapCable
		var first, device *int64
		var at, port *string
		if err := rows.Scan(&c.ID, &c.Kind, &c.Status, &first, &at, &device, &port, &c.Differs); err != nil {
			rows.Close()
			return nil, err
		}
		if device != nil && port != nil {
			c.B = &MapEnd{*device, *port}
			seen[*device] = true
		}
		if first != nil && at != nil {
			c.A = MapEnd{*first, *at}
			seen[*first] = true
		} else if c.B != nil {
			// The end that the person does not see is the first one: theirs stands in its place.
			c.A, c.B = *c.B, nil
		} else {
			continue
		}
		out.Cables = append(out.Cables, c)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	if a := AccessOf(ctx); a != nil && a.Narrow() {
		joined, err := (*Store)(nil).twoEnded(Everything(ctx), q)
		if err != nil {
			return nil, err
		}
		for i := range out.Cables {
			out.Cables[i].Elsewhere = out.Cables[i].B == nil && joined[out.Cables[i].ID]
		}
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
