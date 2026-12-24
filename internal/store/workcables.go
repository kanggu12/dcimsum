package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Many steps at once, and the cables of a device that moves to another rack: what it has plugged
// in, and the steps that take each cable out before the move and put it in again after it.

// AddWorkSteps plans several steps at the end of a work order, all of them or none.
func (s *Store) AddWorkSteps(ctx context.Context, tx *sql.Tx, order int64, in []model.WorkStepInput) ([]int64, error) {
	ids := make([]int64, len(in))
	for i := range in {
		id, err := s.AddWorkStep(ctx, tx, order, &in[i])
		if err != nil {
			var fe *FieldError
			if errors.As(err, &fe) {
				c := *fe
				c.Field = fmt.Sprintf("steps[%d].%s", i, c.Field)
				return nil, &c
			}
			return nil, err
		}
		ids[i] = id
	}
	return ids, nil
}

// DeviceThere says whether a device is on record.
func (s *Store) DeviceThere(ctx context.Context, q querier, id int64) (bool, error) {
	return exists(ctx, q, "devices", id)
}

// leaves is whether a move step still to be done takes its device to another rack than it is in:
// the cables it has are then no longer where they are.
func leaves(st *model.WorkStep, d *stepDevice) bool {
	return st.Kind == "move" && st.DoneAt == nil && d != nil && d.RackID != nil && st.RackID != nil && *d.RackID != *st.RackID
}

// plugsOf are the cables of a device as a step that moves it says them, by its ports, with the
// steps of the work order that disconnect them.
func plugsOf(ctx context.Context, q querier, order, device int64) ([]model.StepPlug, error) {
	rows, err := q.QueryContext(ctx, `SELECT c.id, c.kind, e.port, coalesce(d.name, ''), coalesce(o.port, ''),
		(SELECT min(s.id) FROM work_steps s WHERE s.work_order_id = ? AND s.kind = 'disconnect' AND s.done_at IS NULL AND s.cable_id = c.id)
		FROM cable_ends e JOIN cables c ON c.id = e.cable_id
		LEFT JOIN cable_ends o ON o.cable_id = e.cable_id AND o.side <> e.side LEFT JOIN devices d ON d.id = o.device_id
		WHERE e.device_id = ?`, order, device)
	if err != nil {
		return nil, err
	}
	out := []model.StepPlug{}
	for rows.Next() {
		var p model.StepPlug
		var name, port string
		if err := rows.Scan(&p.CableID, &p.Kind, &p.Port, &name, &port, &p.StepID); err != nil {
			rows.Close()
			return nil, err
		}
		if name != "" {
			p.To = name + " " + port
		}
		out = append(out, p)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b model.StepPlug) int { return naturalCompare(a.Port, b.Port) })
	return out, nil
}

// PlanMoveCables plans the steps around a move for the cables its device has: each is disconnected
// before the move and connected again after it, to the port it was in. A power cable goes to the
// PDU of the new rack that stands for the one it was in, into its first free outlet, and has its far
// end left open where there is none: at the old PDU it would hold the device to a circuit it is no
// longer fed by. The steps
// are changed as any others where a cable goes elsewhere. A cable that a step disconnects already
// is left to it. It gives how many cables it planned the steps for.
func (s *Store) PlanMoveCables(ctx context.Context, tx *sql.Tx, order, id int64) (int, error) {
	if _, err := s.openWorkOrder(ctx, tx, order); err != nil {
		return 0, err
	}
	st, err := s.GetWorkStep(ctx, tx, order, id)
	if err != nil {
		return 0, err
	}
	d, err := deviceOfStep(ctx, tx, st.DeviceID)
	if err != nil {
		return 0, err
	}
	if !leaves(st, d) {
		return 0, &FieldError{Code: "invalid", Field: "step", Detail: "only a move to another rack that is not done takes a device away from its cables"}
	}
	var before, after []model.WorkStepInput
	used := map[string]bool{}
	went := map[int64]bool{}
	for _, p := range st.Plugged {
		if p.StepID != nil {
			continue
		}
		// One that goes to a device of others is not theirs to take out, and they do not see where it goes.
		if err := mayChange(ctx, tx, "cables", p.CableID); err != nil {
			return 0, err
		}
		c, err := s.GetCable(ctx, tx, p.CableID)
		if err != nil {
			return 0, err
		}
		// The device's own end first, as the step reads from the device that moves.
		in := model.StepOf(&c.CableInput)
		if in.A.DeviceID != d.ID && in.B != nil {
			in.A, *in.B = *in.B, in.A
		}
		if in.Kind == "power" && in.B != nil {
			ok, err := s.beside(ctx, tx, in.B, order, *d.RackID, *st.RackID, used, went)
			if err != nil {
				return 0, err
			}
			if !ok {
				// Nobody knows yet where it goes. Planned back into the PDU of the old rack, the step
				// would leave the device on record as fed from there.
				in.B = nil
			}
		}
		cable := c.ID
		before = append(before, model.WorkStepInput{Kind: "disconnect", CableID: &cable})
		after = append(after, model.WorkStepInput{Kind: "connect", Cable: in})
	}
	if len(before) == 0 {
		return 0, nil
	}
	// The steps in their order now, for the new ones to be put around the move.
	steps, err := stepIDs(ctx, tx, order)
	if err != nil {
		return 0, err
	}
	out, err := s.AddWorkSteps(ctx, tx, order, before)
	if err != nil {
		return 0, err
	}
	in, err := s.AddWorkSteps(ctx, tx, order, after)
	if err != nil {
		return 0, err
	}
	at := slices.Index(steps, id)
	list := slices.Concat(steps[:at], out, []int64{id}, in, steps[at+1:])
	for i, step := range list {
		if _, err := tx.ExecContext(ctx, "UPDATE work_steps SET seq = ? WHERE id = ?", i+1, step); err != nil {
			return 0, err
		}
	}
	return len(before), nil
}

// stepIDs are the steps of a work order in their order.
func stepIDs(ctx context.Context, q querier, order int64) ([]int64, error) {
	rows, err := q.QueryContext(ctx, "SELECT id FROM work_steps WHERE work_order_id = ? ORDER BY seq, id", order)
	if err != nil {
		return nil, err
	}
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, id)
	}
	return out, closeRows(rows)
}

// beside turns the end of a power cable at a PDU of the rack a device leaves, or at a UPS in it, into
// one at the PDU of the rack it goes to: the one on the same side of the power (A or B), and of several
// on that side the one in the same place among them, or else the one that stands in the same place
// among the PDUs of its rack, by their names. One that another cord of the device went to already
// (went) is passed over while there is another: cords that are in two PDUs stay in two. It takes the
// first outlet with no cable and none planned; used keeps those of the steps being made now. The end
// stays as it is where the far device is none of the old rack's, or the same work order takes it along
// to the new one, and ok is false where the new rack has no such PDU or no free outlet.
func (s *Store) beside(ctx context.Context, tx *sql.Tx, e *model.StepEnd, order, from, to int64, used map[string]bool, went map[int64]bool) (ok bool, err error) {
	var along bool
	if err := tx.QueryRowContext(ctx, `SELECT count(*) > 0 FROM work_steps WHERE work_order_id = ? AND kind = 'move' AND done_at IS NULL AND device_id = ? AND rack_id = ?`, order, e.DeviceID, to).Scan(&along); err != nil || along {
		return along, err
	}
	type pdu struct {
		id      int64
		rack    int64
		kind    string
		name    string
		side    string
		outlets sql.NullInt64
	}
	// Those that the person sees: a PDU of others in the new rack is not one to plug into.
	rows, err := (seen{tx}).QueryContext(ctx, `SELECT d.id, d.rack_id, d.kind, d.name, coalesce(u.side, ''), d.pdu_outlets FROM devices d
		LEFT JOIN pdu_circuits l ON l.device_id = d.id LEFT JOIN power_circuits c ON c.id = l.circuit_id
		LEFT JOIN power_panels p ON p.id = c.panel_id LEFT JOIN power_sources u ON u.id = p.source_id
		WHERE d.kind IN ('pdu', 'ups') AND d.rack_id IN (?, ?)`, from, to)
	if err != nil {
		return false, err
	}
	var old, there []pdu
	for rows.Next() {
		var p pdu
		if err := rows.Scan(&p.id, &p.rack, &p.kind, &p.name, &p.side, &p.outlets); err != nil {
			rows.Close()
			return false, err
		}
		switch {
		case p.rack == from:
			old = append(old, p)
		// A UPS in the new rack may feed the PDUs beside it, and is not picked for a device.
		case p.kind == "pdu":
			there = append(there, p)
		}
	}
	if err := closeRows(rows); err != nil {
		return false, err
	}
	byName := func(a, b pdu) int { return naturalCompare(a.name, b.name) }
	slices.SortFunc(old, byName)
	slices.SortFunc(there, byName)
	at := slices.IndexFunc(old, func(p pdu) bool { return p.id == e.DeviceID })
	if at < 0 {
		return true, nil
	}
	was := old[at]
	same := func(all []pdu) (out []pdu) {
		for _, p := range all {
			if was.side != "" && p.side == was.side {
				out = append(out, p)
			}
		}
		return out
	}
	// The one that stands for it, and after it those that could: of its side, and then any.
	var picks []pdu
	if of := same(there); len(of) > 0 {
		n := slices.Index(same(old), was) % len(of)
		picks = slices.Concat(of[n:], of[:n])
	} else if at < len(there) {
		picks = append(picks, there[at])
	}
	if len(picks) == 0 {
		return false, nil
	}
	for _, p := range there {
		if !slices.Contains(picks, p) {
			picks = append(picks, p)
		}
	}
	dest := picks[0]
	if n := slices.IndexFunc(picks, func(p pdu) bool { return !went[p.id] }); n >= 0 {
		dest = picks[n]
	}
	went[dest.id] = true
	// A PDU whose outlets nobody counted is taken for one of the most common size.
	most := int64(24)
	if dest.outlets.Valid {
		most = dest.outlets.Int64
	}
	taken, err := outletsTaken(ctx, tx, dest.id)
	if err != nil {
		return false, err
	}
	for n := int64(1); n <= most; n++ {
		key := itoa(int(dest.id)) + "/" + itoa(int(n))
		if taken[itoa(int(n))] || used[key] {
			continue
		}
		used[key] = true
		e.DeviceID, e.Port = dest.id, itoa(int(n))
		return true, nil
	}
	return false, nil
}

// outletsTaken are the outlets of a PDU, as outletKey spells them, that hold a cable or that a
// connect step still to be done, of any work order that is not over, is planned for.
func outletsTaken(ctx context.Context, q querier, pdu int64) (map[string]bool, error) {
	out := map[string]bool{}
	rows, err := q.QueryContext(ctx, "SELECT port FROM cable_ends WHERE device_id = ?", pdu)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var port string
		if err := rows.Scan(&port); err != nil {
			rows.Close()
			return nil, err
		}
		out[outletKey(port)] = true
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	steps, err := queryAll[model.WorkStep](ctx, q, selectFrom[model.WorkStep]("work_steps")+" WHERE kind = 'connect' AND done_at IS NULL AND work_order_id IN (SELECT id FROM work_orders WHERE state NOT IN "+closedStates+")")
	if err != nil {
		return nil, err
	}
	for i := range steps {
		c, err := cableOf(&steps[i])
		if err != nil || c == nil {
			// A plan that cannot be read takes no outlet.
			continue
		}
		for _, e := range c.Ends() {
			if e.DeviceID == pdu {
				out[outletKey(e.Port)] = true
			}
		}
	}
	return out, nil
}
