package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/kanggu12/dcimsum/internal/model"
)

// What the steps of work orders name. A step keeps what it is planned with and planned against as JSON, in which there
// are the names of devices and racks: whoever sees the work order sees them. So each step notes the devices and the racks
// it names, and a work order is there for those who see all of them (scope.go).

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
	b := batch{tx: tx, into: "INSERT INTO work_step_things (step_id, kind, thing_id)", after: " ON CONFLICT DO NOTHING"}
	for _, t := range []struct {
		kind string
		ids  map[int64]bool
	}{{"device", devices}, {"rack", racks}} {
		for _, id := range sortedKeys(t.ids) {
			if err := b.add(ctx, step, t.kind, id); err != nil {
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
