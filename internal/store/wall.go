package store

import (
	"context"
	"database/sql"

	"github.com/kanggu12/dcimsum/internal/model"
)

// WallDevice is a device as the drawing of all racks needs it: where it is mounted, whether it is
// well, and how hard it works at this moment. Nothing else, as the front page asks for every one
// of them at once; what is usual or not known is left out of the answer.
type WallDevice struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	RackID    int64  `json:"rack_id"`
	PositionU int64  `json:"u" doc:"The lowest unit it takes."`
	HeightU   int64  `json:"h"`
	Rear      bool   `json:"rear,omitempty" doc:"Mounted at the rear of the rack."`
	Half      bool   `json:"half,omitempty" doc:"Takes one side of the rack only, so that another device can be behind it."`
	Bays      int64  `json:"bays,omitempty" doc:"How many share its units side by side, when more than one."`
	Bay       int64  `json:"bay,omitempty"`
	Kind      string `json:"kind"`
	Status    string `json:"status"`
	Health    string `json:"health" doc:"critical, warning, ok or unknown, as in the list of devices."`
	// What was read last, of the ways that still answer.
	PowerState string   `json:"power_state,omitempty"`
	Watts      *float64 `json:"watts,omitempty"`
	InletC     *float64 `json:"inlet_c,omitempty"`
	// Busy is the share of its processors in use: of its GPUs when it has any, or else of its CPU.
	Busy *float64 `json:"busy,omitempty"`
}

// GetWall lists the mounted devices of a room, or of every room when it is 0, rack by rack from
// the foot up.
func (s *Store) GetWall(ctx context.Context, q querier, roomID int64) ([]WallDevice, error) {
	since := seenSince()
	where, args := "", []any{since, since, since, since, since}
	if roomID != 0 {
		where, args = " AND r.room_id = ?", append(args, roomID)
	}
	// The faults are joined as one list rather than looked up for each device.
	rows, err := q.QueryContext(ctx, `SELECT d.id, d.name, d.rack_id, d.position_u, d.height_u, d.face = 'rear', d.full_depth = 0, d.bays, d.bay, d.kind, d.status,
		CASE WHEN d.status = 'failed' OR i.level = 1 THEN 'critical' WHEN i.level = 0 THEN 'warning' ELSE iif(max(ifnull(n.ssh_seen_at, 0), ifnull(n.bmc_seen_at, 0), ifnull(n.snmp_seen_at, 0)) >= ?, 'ok', 'unknown') END,
		iif(n.bmc_ok = 1 AND n.bmc_seen_at >= ?, (SELECT f.value FROM facts f WHERE f.device_id = d.id AND f.key = 'bmc.power_state'), NULL),
		iif(n.power_ok = 1 AND n.power_seen_at >= ?, n.power_watts, NULL), iif(n.bmc_ok = 1 AND n.bmc_seen_at >= ?, n.inlet_temp, NULL),
		iif(n.ssh_ok = 1 AND n.ssh_seen_at >= ?, ifnull(n.gpu_busy, n.cpu_busy), NULL)
		FROM devices d JOIN racks r ON r.id = d.rack_id LEFT JOIN device_now n ON n.device_id = d.id
		LEFT JOIN (SELECT device_id, max(iif(level = 'critical', 1, 0)) AS level FROM issues WHERE closed_at IS NULL AND acked_at IS NULL GROUP BY device_id) i ON i.device_id = d.id
		WHERE d.position_u IS NOT NULL AND d.height_u > 0`+where+" ORDER BY d.rack_id, d.position_u, d.bay", args...)
	if err != nil {
		return nil, err
	}
	out := []WallDevice{}
	for rows.Next() {
		var d WallDevice
		var power sql.NullString
		if err := rows.Scan(&d.ID, &d.Name, &d.RackID, &d.PositionU, &d.HeightU, &d.Rear, &d.Half, &d.Bays, &d.Bay, &d.Kind, &d.Status, &d.Health, &power, &d.Watts, &d.InletC, &d.Busy); err != nil {
			rows.Close()
			return nil, err
		}
		// As wide as the rack is the usual, and not said.
		if d.Bays == 1 {
			d.Bays, d.Bay = 0, 0
		}
		switch power.String {
		case `"on"`:
			d.PowerState = "on"
		case `"off"`:
			d.PowerState = "off"
		}
		out = append(out, d)
	}
	return out, closeRows(rows)
}

// RackGraph is one measure of every rack over the same steps of time.
type RackGraph struct {
	From  model.Millis `json:"from"`
	To    model.Millis `json:"to"`
	Step  int64        `json:"step"`
	Count int          `json:"count"`
	// Racks are those with a reading in the time asked for, by their ids.
	Racks []RackLine `json:"racks" nullable:"false"`
}

// RackLine is a rack's values, one for each step; null is a step with no reading.
type RackLine struct {
	RackID int64      `json:"rack_id"`
	Values []*float64 `json:"values" nullable:"false"`
}

// RackGraphMetrics are the measures GetRackGraph gives: the hottest inlet among a rack's devices
// and their power added up.
var RackGraphMetrics = map[string]string{"inlet": "temp.inlet", "power": "power.draw"}

// GetRackGraph is how each rack of a room, or of every room when it is 0, was doing over time: the
// hottest inlet of each step, or its power (PlaceGraph).
func (s *Store) GetRackGraph(ctx context.Context, q querier, measure string, roomID int64, from, to model.Millis) (*RackGraph, error) {
	scope := placeScope{room: roomID}
	step, start, count, _, err := s.placeFrame(ctx, q, scope, from, to, 0)
	if err != nil {
		return nil, err
	}
	g := &RackGraph{From: model.Millis(start), To: to, Step: step, Count: count, Racks: []RackLine{}}
	hours, err := s.hoursOfPlaces(ctx, q, "rack", scope, start/hourMS, int64(to)/hourMS)
	if err != nil {
		return nil, err
	}
	leaveYoung(hours, to)
	type cell struct {
		v float64
		n int
	}
	lines := map[int64][]cell{}
	for k, h := range hours {
		v, i := h.inlet, int((k.hour*hourMS-start)/step)
		if measure == "power" {
			v = h.watts
		}
		if v == nil || i < 0 || i >= count {
			continue
		}
		if lines[k.id] == nil {
			lines[k.id] = make([]cell, count)
		}
		c := &lines[k.id][i]
		if c.n++; measure == "power" {
			// The average of the hours that have one.
			c.v += *v
		} else if c.n == 1 || *v > c.v {
			c.v = *v
		}
	}
	for _, rack := range sortedKeys(lines) {
		l := RackLine{RackID: rack, Values: make([]*float64, count)}
		for i, c := range lines[rack] {
			if c.n == 0 {
				continue
			}
			if measure == "power" {
				c.v /= float64(c.n)
			}
			l.Values[i] = rounded(&c.v)
		}
		g.Racks = append(g.Racks, l)
	}
	return g, nil
}
