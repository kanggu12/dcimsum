package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/kanggu12/dcimsum/internal/model"
)

// What the steps of work orders name. A step keeps what it is planned with and planned against as JSON, in which there
// are the names of devices and racks: whoever sees the work order sees them. So each step notes the devices and the racks
// it names, and a work order is there for those who see all of them (scope.go). What is deleted then leaves behind where it
// stood and whose it was.

// noteThings notes what a step names. What it named before stays noted while it is not planned anew: a step that is done
// says where a device came from.
func noteThings(ctx context.Context, tx *sql.Tx, step int64) error {
	var kind, plan, was string
	var device, rack, cable *int64
	if err := tx.QueryRowContext(ctx, "SELECT kind, plan, was, device_id, rack_id, cable_id FROM work_steps WHERE id = ?", step).Scan(&kind, &plan, &was, &device, &rack, &cable); err != nil {
		return err
	}
	devices, racks := map[int64]bool{}, map[int64]bool{}
	add := func(to map[int64]bool, ids ...*int64) {
		for _, id := range ids {
			if id != nil && *id != 0 {
				to[*id] = true
			}
		}
	}
	w := wasOf(&model.WorkStep{Was: was})
	add(devices, device)
	add(racks, rack, w.Rack)
	if w.From != nil {
		add(racks, &w.From.RackID)
	}
	for _, e := range w.EndList {
		add(devices, &e.DeviceID)
	}
	switch kind {
	case "install":
		var in model.DeviceInput
		if json.Unmarshal([]byte(plan), &in) == nil {
			add(racks, in.RackID)
		}
	case "connect":
		var c model.StepCable
		if json.Unmarshal([]byte(plan), &c) == nil {
			for _, e := range c.Ends() {
				add(devices, &e.DeviceID)
			}
		}
	}
	if cable != nil {
		ends, err := cableDevices(ctx, tx, *cable)
		if err != nil {
			return err
		}
		for _, id := range ends {
			add(devices, &id)
		}
	}
	// Where the devices stand as well: a device that is deleted later leaves its name in the step.
	for id := range devices {
		var at *int64
		if err := tx.QueryRowContext(ctx, "SELECT rack_id FROM devices WHERE id = ?", id).Scan(&at); err != nil && err != sql.ErrNoRows {
			return err
		}
		add(racks, at)
	}
	b := batch{tx: tx, into: "INSERT INTO work_step_things (step_id, kind, thing_id, room_id, team_id)", after: " ON CONFLICT DO NOTHING"}
	for _, t := range []struct {
		kind string
		ids  map[int64]bool
	}{{"device", devices}, {"rack", racks}} {
		for _, id := range sortedKeys(t.ids) {
			room, team, err := lastPlace(ctx, tx, t.kind, id)
			if err != nil {
				return err
			}
			if err := b.add(ctx, step, t.kind, id, room, team); err != nil {
				return err
			}
		}
	}
	if err := b.write(ctx); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE work_steps SET things_known = 1 WHERE id = ?", step)
	return err
}

// lastPlace is where a device or a rack stood and whose it was that is deleted, by what the audit log has of its end, and
// nothing for one that is there: that is asked where it stands. So the steps from before this was noted have it too.
func lastPlace(ctx context.Context, tx *sql.Tx, kind string, id int64) (room, team *int64, err error) {
	there, err := exists(ctx, tx, entityTables[kind], id)
	if err != nil || there {
		return nil, nil, err
	}
	var before []byte
	err = tx.QueryRowContext(ctx, "SELECT before FROM audit WHERE entity = ? AND entity_id = ? AND verb = 'delete' AND before IS NOT NULL ORDER BY id DESC LIMIT 1", kind, id).Scan(&before)
	if err == sql.ErrNoRows {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var was struct {
		Room *int64 `json:"room_id"`
		Team *int64 `json:"team_id"`
	}
	// One that says something else has nothing to tell.
	if json.Unmarshal(before, &was) != nil {
		return nil, nil, nil
	}
	return was.Room, was.Team, nil
}

// leavePlace notes with the steps that name a device or a rack where it stands and whose it is, for when it is deleted,
// which it is about to be. A device in no rack is in the room whose plan it is drawn on.
func leavePlace(ctx context.Context, tx *sql.Tx, kind string, id int64) error {
	query := "SELECT room_id, team_id FROM racks WHERE id = ?"
	if kind == "device" {
		query = `SELECT coalesce(r.room_id, (SELECT min(o.room_id) FROM room_objects o WHERE o.device_id = d.id)), coalesce(d.team_id, r.team_id)
			FROM devices d LEFT JOIN racks r ON r.id = d.rack_id WHERE d.id = ?`
	}
	var room, team *int64
	if err := tx.QueryRowContext(ctx, query, id).Scan(&room, &team); err != nil {
		if err == sql.ErrNoRows {
			return nil
		}
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE work_step_things SET room_id = ?, team_id = ? WHERE kind = ? AND thing_id = ?", room, team, kind, id)
	return err
}

// noteOldThings notes what the steps name that were there before anybody noted it. Until it has, the work orders with
// such a step are seen by those alone who see everything.
func (s *Store) noteOldThings(ctx context.Context) error {
	for {
		list, err := ids(ctx, s.w, "SELECT id FROM work_steps WHERE things_known = 0 ORDER BY id LIMIT 500")
		if err != nil || len(list) == 0 {
			return err
		}
		if err := s.Write(ctx, func(tx *sql.Tx) error {
			for _, id := range list {
				if err := noteThings(ctx, tx, id); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
}
