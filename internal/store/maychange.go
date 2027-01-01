package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Who changes what. A row that is written through insertRow, updateRow and deleteRow is looked at before and after by
// what the person may change (scope.go), and what is written in another way is looked at with MayChange. A write that
// did neither is refused as a whole: one that forgets to ask changes nothing.

// PlaceError is a change to something that the person sees and may not change, or that would take it to where they may
// not.
type PlaceError struct {
	Detail string
	// Homeless is set where the thing would be in no place at all that is theirs.
	Homeless bool
}

func (e *PlaceError) Error() string { return e.Detail }

// errNotLooked is a write that nobody has said the person may do.
var errNotLooked = &PlaceError{Detail: "This is for those with the operator role everywhere."}

// limited is whether there is something that the person of a context may not change.
func limited(ctx context.Context) bool {
	v := accessingOf(ctx)
	return v != nil && model.RoleRank(v.access.Everywhere) < model.RoleRank("operator")
}

// lookedAt is a write that is refused unless something in it was found to be the person's to change.
func lookedAt(ctx context.Context, fn func(tx *sql.Tx) error) func(tx *sql.Tx) error {
	if !limited(ctx) {
		return fn
	}
	return func(tx *sql.Tx) error {
		w := accessingOf(ctx).write
		w.set(false)
		if err := fn(tx); err != nil {
			return err
		}
		if !w.is() {
			return errNotLooked
		}
		return nil
	}
}

// Theirs says that a write is of the person's own things and nobody else's: their sign-in, their tokens, what they
// asked to be kept for them. The caller has seen to it that it is.
func Theirs(ctx context.Context) {
	if v := accessingOf(ctx); v != nil {
		v.write.set(true)
	}
}

// MayChange is nil when the person may change some rows of a table as they are now, ErrNotFound when one of them is not
// there for them, and a *PlaceError when they see it and may not change it. It is asked before a change, and after one
// that can have taken a thing elsewhere.
func (s *Store) MayChange(ctx context.Context, q querier, table string, ids ...int64) error {
	return mayChange(ctx, q, table, ids...)
}

func mayChange(ctx context.Context, q querier, table string, ids ...int64) error {
	if !limited(ctx) {
		return nil
	}
	if r := tableRules[table]; r.shared || r.sql == "" {
		// The same for every place, and so not for somebody of some places to change.
		return errNotLooked
	}
	ids = slices.Clone(ids)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	in := func(ctx context.Context) (int, error) {
		n := 0
		for part := range slices.Chunk(ids, 1000) {
			var some int
			if err := (seen{q}).QueryRowContext(ctx, "SELECT count(*) FROM "+table+" WHERE id IN ("+inList(slices.Clone(part))+")").Scan(&some); err != nil {
				return 0, err
			}
			n += some
		}
		return n, nil
	}
	n, err := in(Changing(ctx))
	if err != nil {
		return err
	}
	if n == len(ids) {
		accessingOf(ctx).write.set(true)
		return nil
	}
	if n, err = in(seeing(ctx)); err != nil {
		return err
	}
	if n < len(ids) {
		return ErrNotFound
	}
	return &PlaceError{Detail: refusedFor(table)}
}

// mayPutInto is whether the person may put a device into a rack, which takes the role where the rack is: that a device of
// theirs stands in a rack of others gives them no room in it for another.
func mayPutInto(ctx context.Context, q querier, rack *int64) error {
	if rack == nil {
		return nil
	}
	return mayPutIntoAll(ctx, q, *rack)
}

// mayPutIntoAll is mayPutInto for a device into each of several racks.
func mayPutIntoAll(ctx context.Context, q querier, racks ...int64) error {
	if len(racks) == 0 || !limited(ctx) {
		return nil
	}
	err := mayChange(ctx, q, "racks", racks...)
	if errors.Is(err, ErrNotFound) {
		detail := "one of the racks is not there"
		if len(racks) == 1 {
			detail = fmt.Sprintf("there is no rack with id %d", racks[0])
		}
		return &FieldError{Code: "not_found", Field: "rack_id", Detail: detail}
	}
	return err
}

// mayStandIn is whether the person may put a rack into a room, which takes the role for the room: that a rack of their team
// stands there gives them no floor for another. A rack that is there already stays.
func mayStandIn(ctx context.Context, q querier, rack, room int64) error {
	if !limited(ctx) {
		return nil
	}
	if rack != 0 {
		var now int64
		if err := q.QueryRowContext(ctx, "SELECT room_id FROM racks WHERE id = ?", rack).Scan(&now); err != nil || now == room {
			return err
		}
	}
	return mayChange(ctx, q, "rooms", room)
}

// mayReshape is whether the person may save a rack as in says. Where it stands on the floor and how large it is take the
// role for the room, as its first place there does: the team that a rack is of has what it is called and what is in it.
func mayReshape(ctx context.Context, q querier, rack int64, in *model.RackInput) error {
	if !limited(ctx) {
		return nil
	}
	// Before anything is said of what is in it.
	if err := mayChange(ctx, q, "racks", rack); err != nil {
		return err
	}
	var room int64
	was := model.RackInput{}
	if err := q.QueryRowContext(ctx, "SELECT room_id, x_mm, y_mm, rotation, width_mm, depth_mm, height_u, row_label, locked FROM racks WHERE id = ?", rack).
		Scan(&room, &was.XMM, &was.YMM, &was.Rotation, &was.WidthMM, &was.DepthMM, &was.HeightU, &was.RowLabel, &was.Locked); err != nil {
		return err
	}
	if room == in.RoomID && was.XMM == in.XMM && was.YMM == in.YMM && was.Rotation == in.Rotation && was.WidthMM == in.WidthMM && was.DepthMM == in.DepthMM &&
		was.HeightU == in.HeightU && was.RowLabel == in.RowLabel && was.Locked == in.Locked {
		return nil
	}
	err := mayChange(ctx, q, "rooms", room)
	var pe *PlaceError
	if errors.As(err, &pe) || errors.Is(err, ErrNotFound) {
		return &PlaceError{Detail: "Where a rack stands and how large it is takes the operator role for the room, which you do not have there."}
	}
	return err
}

// mayTakeFrom is whether the person may take something with all that is in it from one site to another.
func mayTakeFrom(ctx context.Context, q querier, from, to int64) error {
	err := mayChange(ctx, q, "sites", from, to)
	var pe *PlaceError
	if errors.As(err, &pe) || errors.Is(err, ErrNotFound) {
		return &PlaceError{Detail: "To take a room to another site takes the operator role for both sites."}
	}
	return err
}

// refusedFor is why somebody may not change what they see.
func refusedFor(table string) string {
	switch table {
	case "cables":
		return "This takes the operator role where both ends of the cable are; one of them is in a place where you do not have it."
	case "work_orders", "quiet_times":
		return "This takes the operator role at every place it is about."
	case "prefixes":
		return "This takes the operator role for the whole site."
	}
	return "This takes the operator role for the place it is in, which you do not have there."
}

// mayKeep is whether a device would still be the person's to change out of its rack: when it is of a team of theirs by
// itself, or drawn on the plan of a room of theirs. Of one that is not theirs now it says nothing.
func mayKeep(ctx context.Context, q querier, device int64) error {
	if !limited(ctx) || mayChange(ctx, q, "devices", device) != nil {
		return nil
	}
	n := 0
	err := (seen{q}).QueryRowContext(Changing(ctx), `SELECT count(*) FROM devices d WHERE d.id = ? AND (d.team_id IN (SELECT id FROM teams)
		OR EXISTS (SELECT 1 FROM room_objects o WHERE o.device_id = d.id))`, device).Scan(&n)
	if err != nil || n > 0 {
		return err
	}
	return &PlaceError{Homeless: true, Detail: "Out of its rack the device would be in no place of yours: it is of no team of yours, and would be seen by those alone who see everything. Its record can be deleted with it, or it is given to a team first."}
}

// stays is that a row is still the person's to change after a change of it.
func stays(ctx context.Context, q querier, table string, ids ...int64) error {
	err := mayChange(ctx, q, table, ids...)
	var pe *PlaceError
	if err == nil || !errors.As(err, &pe) && !errors.Is(err, ErrNotFound) {
		return err
	}
	if table == "devices" {
		return &PlaceError{Detail: "It would be in no place where you have the operator role: a device in no rack, or without a team of yours, is seen by those alone who see everything.", Homeless: true}
	}
	return &PlaceError{Detail: "It would be in a place where you do not have the operator role."}
}

// entityTables are the tables of the things that an error or the audit log names.
var entityTables = map[string]string{
	"site": "sites", "room": "rooms", "room_object": "room_objects", "rack": "racks", "device": "devices", "cable": "cables", "photo": "photos",
	"prefix": "prefixes", "reservation": "ip_reservations", "ip_reservation": "ip_reservations", "rack_reservation": "rack_reservations", "spare": "spares",
	"power_source": "power_sources", "power_panel": "power_panels", "power_circuit": "power_circuits", "quiet_time": "quiet_times", "work_order": "work_orders",
	"rack_check": "rack_checks", "issue": "issues", "job": "jobs", "alert_channel": "alert_channels", "credential_rule": "credential_rules", "credential": "credentials",
	"access_path": "access_paths", "gateway": "gateways", "secret_store": "secret_stores", "team": "teams", "view": "saved_views", "token": "tokens",
	"disposal": "disposals", "rma": "rmas", "rca": "rcas",
}

// unseen takes the names out of what is in somebody's way that is not there for them. That something is in the way they
// are told: a unit or a name that is taken is taken for everyone.
func unseen(ctx context.Context, q querier, refs []Ref) ([]Ref, error) {
	v := accessingOf(ctx)
	if v == nil || !v.access.Narrow() {
		return refs, nil
	}
	ids := map[string][]int64{}
	for _, r := range refs {
		ids[r.Entity] = append(ids[r.Entity], r.ID)
	}
	there := map[string]map[int64]bool{}
	for entity, list := range ids {
		table, ok := entityTables[entity]
		if !ok {
			continue
		}
		var err error
		if there[entity], err = visibleIDs(seeing(ctx), seen{q}, table, list); err != nil {
			return nil, err
		}
	}
	out := make([]Ref, 0, len(refs))
	for _, r := range refs {
		if !there[r.Entity][r.ID] {
			r = Ref{Entity: r.Entity, Unseen: true}
		}
		out = append(out, r)
	}
	return out, nil
}

// VisibleIDs are those of some ids of a table that are there for the person of a context.
func (s *Store) VisibleIDs(ctx context.Context, q querier, table string, ids []int64) (map[int64]bool, error) {
	return visibleIDs(ctx, q, table, ids)
}

// AllIDs are the ids of all rows of a table that are there for the person of a context.
func (s *Store) AllIDs(ctx context.Context, q querier, table string) (map[int64]bool, error) {
	list, err := ids(ctx, q, "SELECT id FROM "+table)
	out := make(map[int64]bool, len(list))
	for _, id := range list {
		out[id] = true
	}
	return out, err
}

func visibleIDs(ctx context.Context, q querier, table string, ids []int64) (map[int64]bool, error) {
	out := map[int64]bool{}
	for part := range slices.Chunk(ids, 1000) {
		rows, err := q.QueryContext(ctx, "SELECT id FROM "+table+" WHERE id IN ("+inList(slices.Clone(part))+")")
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			out[id] = true
		}
		if err := closeRows(rows); err != nil {
			return nil, err
		}
	}
	return out, nil
}
