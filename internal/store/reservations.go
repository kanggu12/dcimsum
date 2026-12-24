package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/series"
)

// Reservations: units of a rack that are held for something that is to come. A device that comes for one takes
// its units out of it, and the last one ends it. Anyone else is told whose the units are.

// namedKey keys the reservations that the devices of a write come for.
type namedKey struct{}

// ForReservations is ctx for a write of devices that come for these reservations, whoever made them: the
// devices go into their units without being asked.
func ForReservations(ctx context.Context, ids []int64) context.Context {
	if len(ids) == 0 {
		return ctx
	}
	have, _ := ctx.Value(namedKey{}).([]int64)
	return context.WithValue(ctx, namedKey{}, slices.Concat(have, ids))
}

// comesFor is whether a write of ctx may put devices into the units of a reservation: it is made by the user who
// reserved them, or names the reservation.
func comesFor(ctx context.Context, r *model.RackReservation) bool {
	if named, _ := ctx.Value(namedKey{}).([]int64); slices.Contains(named, r.ID) {
		return true
	}
	return madeBy(ctx, r)
}

// madeBy is whether the user who writes made the reservation.
func madeBy(ctx context.Context, r *model.RackReservation) bool {
	w, ok := writerOf(ctx)
	return ok && w.UserID != 0 && r.UserID != nil && *r.UserID == w.UserID
}

// holds is the space a reservation takes: its units over the whole width of the rack.
func holds(r *model.RackReservationInput) Placement {
	return Placement{PositionU: r.PositionU, HeightU: r.HeightU, Face: r.Face, FullDepth: r.FullDepth, Bays: 1, Bay: 1}
}

// unitsOf writes a reservation's units as people say them: U5-U20.
func unitsOf(r *model.RackReservationInput) string {
	if r.HeightU <= 1 {
		return fmt.Sprintf("U%d", r.PositionU)
	}
	return fmt.Sprintf("U%d-U%d", r.PositionU, r.PositionU+r.HeightU-1)
}

// reservationQuery selects reservations, as v.
var reservationQuery = func() string {
	cols := columnsOf(reflect.TypeFor[model.RackReservation]())
	list := make([]string, len(cols))
	for i, c := range cols {
		list[i] = "v." + c.name
	}
	return "SELECT " + strings.Join(list, ", ") + " FROM rack_reservations v"
}()

// ReservationFilter is which reservations ListRackReservations gives; what is empty leaves nothing out.
type ReservationFilter struct {
	RoomID, RackID int64
	// UserID is only those this user made.
	UserID int64
	// Over is only those whose day has passed.
	Over bool
	// Q is words that are each in what it is for, whom for, the devices' names or model, the note, the rack or
	// the room.
	Q string
}

// ListRackReservations lists reservations: those whose day comes first at the top, and those without a day last.
func (s *Store) ListRackReservations(ctx context.Context, q querier, f ReservationFilter) ([]model.RackReservation, error) {
	day, err := today(ctx, q)
	if err != nil {
		return nil, err
	}
	var conds []string
	var args []any
	if f.RoomID != 0 {
		conds, args = append(conds, "k.room_id = ?"), append(args, f.RoomID)
	}
	if f.RackID != 0 {
		conds, args = append(conds, "v.rack_id = ?"), append(args, f.RackID)
	}
	if f.UserID != 0 {
		conds, args = append(conds, "v.user_id = ?"), append(args, f.UserID)
	}
	if f.Over {
		conds, args = append(conds, "v.kept_until < ?"), append(args, day)
	}
	for _, w := range strings.Fields(f.Q) {
		like := "%" + likeEscape(w) + "%"
		conds = append(conds, `(v.name LIKE ? ESCAPE '\' OR v.kept_by LIKE ? ESCAPE '\' OR v.device_name LIKE ? ESCAPE '\' OR v.manufacturer LIKE ? ESCAPE '\'
			OR v.model LIKE ? ESCAPE '\' OR v.note LIKE ? ESCAPE '\' OR k.name LIKE ? ESCAPE '\' OR m.name LIKE ? ESCAPE '\')`)
		for range 8 {
			args = append(args, like)
		}
	}
	query := reservationQuery + " JOIN racks k ON k.id = v.rack_id JOIN rooms m ON m.id = k.room_id"
	if len(conds) > 0 {
		query += " WHERE " + strings.Join(conds, " AND ")
	}
	out, err := queryAll[model.RackReservation](ctx, q, query, args...)
	if err != nil {
		return nil, err
	}
	if err := fillReservations(ctx, q, out, day); err != nil {
		return nil, err
	}
	slices.SortStableFunc(out, func(a, b model.RackReservation) int {
		x, y := a.Until, b.Until
		switch {
		case x == nil && y != nil:
			return 1
		case x != nil && y == nil:
			return -1
		case x != nil && *x != *y:
			return cmp.Compare(*x, *y)
		}
		return cmp.Or(naturalCompare(a.RoomName, b.RoomName), naturalCompare(a.RackName, b.RackName), cmp.Compare(a.PositionU, b.PositionU), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

// GetRackReservation is one reservation.
func (s *Store) GetRackReservation(ctx context.Context, q querier, id int64) (*model.RackReservation, error) {
	v, err := queryOne[model.RackReservation](ctx, q, reservationQuery+" WHERE v.id = ?", id)
	if err != nil {
		return nil, err
	}
	day, err := today(ctx, q)
	if err != nil {
		return nil, err
	}
	one := []model.RackReservation{*v}
	err = fillReservations(ctx, q, one, day)
	return &one[0], err
}

// fillReservations adds the names of the racks and rooms, whether the day has passed, and how many of the units
// are free of devices.
func fillReservations(ctx context.Context, q querier, list []model.RackReservation, day string) error {
	if len(list) == 0 {
		return nil
	}
	const theirs = " WHERE k.id IN (SELECT rack_id FROM rack_reservations)"
	rows, err := q.QueryContext(ctx, "SELECT k.id, k.name, m.id, m.name FROM racks k JOIN rooms m ON m.id = k.room_id"+theirs)
	if err != nil {
		return err
	}
	type place struct {
		rack, room string
		roomID     int64
	}
	at := map[int64]place{}
	for rows.Next() {
		var id int64
		var p place
		if err := rows.Scan(&id, &p.rack, &p.roomID, &p.room); err != nil {
			rows.Close()
			return err
		}
		at[id] = p
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	racks := map[int64]bool{}
	for i := range list {
		racks[list[i].RackID] = true
	}
	mounted, err := mountedIn(ctx, q, racks)
	if err != nil {
		return err
	}
	for i := range list {
		r := &list[i]
		p := at[r.RackID]
		r.RackName, r.RoomID, r.RoomName = p.rack, p.roomID, p.room
		r.Over = r.Until != nil && *r.Until < day
		r.OpenU = int64(len(openUnits(&r.RackReservationInput, mounted[r.RackID])))
	}
	return nil
}

// mountedIn are the devices in units of these racks, by rack.
func mountedIn(ctx context.Context, q querier, racks map[int64]bool) (map[int64][]Placement, error) {
	if len(racks) == 0 {
		return nil, nil
	}
	// Those of the racks with a reservation, asked for by the reservations and not by a list of ids; of one rack
	// its own.
	where, args := "IN (SELECT rack_id FROM rack_reservations)", []any{}
	if len(racks) == 1 {
		for id := range racks {
			where, args = "= ?", []any{id}
		}
	}
	rows, err := q.QueryContext(ctx, `SELECT rack_id, id, name, position_u, height_u, face, full_depth, bays, bay FROM devices
		WHERE position_u IS NOT NULL AND height_u > 0 AND rack_id `+where, args...)
	if err != nil {
		return nil, err
	}
	out := map[int64][]Placement{}
	for rows.Next() {
		var rack int64
		var p Placement
		if err := rows.Scan(&rack, &p.ID, &p.Name, &p.PositionU, &p.HeightU, &p.Face, &p.FullDepth, &p.Bays, &p.Bay); err != nil {
			rows.Close()
			return nil, err
		}
		if racks[rack] {
			out[rack] = append(out[rack], p)
		}
	}
	return out, closeRows(rows)
}

// openUnits are the units of a reservation that no device takes. One that devices share side by side is taken once
// they fill its width.
func openUnits(r *model.RackReservationInput, mounted []Placement) []int64 {
	var out []int64
	for u := r.PositionU; u < r.PositionU+r.HeightU; u++ {
		one := Placement{PositionU: u, HeightU: 1, Face: r.Face, FullDepth: r.FullDepth, Bays: 1, Bay: 1}
		wide := 0.0
		for _, d := range mounted {
			if Overlaps(one, d) {
				wide += 1 / float64(max(d.Bays, 1))
			}
		}
		// Three thirds do not add up to one exactly.
		if wide < 0.999 {
			out = append(out, u)
		}
	}
	return out
}

// reserved is what the reservations of a rack hold, together.
type reserved struct {
	n int64
	// units are those that no device takes.
	units int64
	watts float64
	kg    float64
}

// reservedIn is what the reservations of the racks hold, of one rack when only is not 0. One whose units are taken
// by others in part holds as much less of the power and the weight.
func reservedIn(ctx context.Context, q querier, only int64) (map[int64]reserved, error) {
	query, args := reservationQuery, []any{}
	if only != 0 {
		query, args = query+" WHERE v.rack_id = ?", append(args, only)
	}
	list, err := queryAll[model.RackReservation](ctx, q, query, args...)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	racks := map[int64]bool{}
	for i := range list {
		racks[list[i].RackID] = true
	}
	mounted, err := mountedIn(ctx, q, racks)
	if err != nil {
		return nil, err
	}
	out := map[int64]reserved{}
	// A unit held on its front by one and on its rear by another is one unit.
	seen := map[[2]int64]bool{}
	for i := range list {
		r := &list[i]
		at := out[r.RackID]
		at.n++
		open := openUnits(&r.RackReservationInput, mounted[r.RackID])
		for _, u := range open {
			// One with a device on its other face counts as used already (unitsUsed).
			if k := [2]int64{r.RackID, u}; !seen[k] && !slices.ContainsFunc(mounted[r.RackID], func(d Placement) bool { return d.PositionU <= u && u < d.PositionU+d.HeightU }) {
				seen[k] = true
				at.units++
			}
		}
		w, kg := heldBy(&r.RackReservationInput, int64(len(open)))
		at.watts, at.kg = at.watts+w, model.Kilos(at.kg+kg)
		out[r.RackID] = at
	}
	return out, nil
}

// heldBy is the power and the weight that a reservation holds with so many of its units free.
func heldBy(r *model.RackReservationInput, open int64) (watts, kg float64) {
	share := float64(open) / float64(max(r.HeightU, 1))
	if r.PowerW != nil {
		watts = math.Round(float64(*r.PowerW) * share)
	}
	if r.WeightKG != nil {
		kg = model.Kilos(*r.WeightKG * share)
	}
	return watts, kg
}

// checkReservation tidies a reservation and makes sure that it fits: into its rack, with the devices it is for in
// it, and, unless force is set, where no device is. Units that another reservation holds are refused with whose
// they are, whatever is set: two reservations of one unit would hold it for neither.
func checkReservation(ctx context.Context, tx *sql.Tx, id int64, in *model.RackReservationInput, force bool) error {
	in.Name, in.DeviceName, in.KeptBy = strings.TrimSpace(in.Name), strings.TrimSpace(in.DeviceName), strings.TrimSpace(in.KeptBy)
	in.HeightU, in.DeviceBays = max(in.HeightU, 1), max(in.DeviceBays, 1)
	for field, v := range map[string]string{"device_name": in.DeviceName, "kept_by": in.KeptBy} {
		if strings.ContainsFunc(v, hidden) {
			return &FieldError{Code: "invalid", Field: field, Detail: "it has a line break or another character that does not show"}
		}
	}
	if err := cleanDay(&in.Until, "until"); err != nil {
		return err
	}
	var height int64
	err := (seen{tx}).QueryRowContext(ctx, "SELECT height_u FROM racks WHERE id = ?", in.RackID).Scan(&height)
	if errors.Is(err, sql.ErrNoRows) {
		return &FieldError{Code: "not_found", Field: "rack_id", Detail: fmt.Sprintf("there is no rack with id %d", in.RackID)}
	}
	if err != nil {
		return err
	}
	// Before anything is said of what the rack has.
	if err := mayPutInto(ctx, tx, &in.RackID); err != nil {
		return err
	}
	if in.PositionU < 1 || in.PositionU > height {
		return &FieldError{Code: "out_of_rack", Field: "position_u", Detail: fmt.Sprintf("the rack has units 1 to %d; %d is not one of them", height, in.PositionU)}
	}
	if top := in.PositionU + in.HeightU - 1; in.HeightU > maxHeightU || top > height {
		return &FieldError{Code: "out_of_rack", Field: "height_u", Detail: fmt.Sprintf("the rack has %d units; the reservation would reach unit %d", height, top)}
	}
	// So many devices of such a height have to go into the units, or turning it into devices would fail.
	if in.Devices > 0 && in.DeviceU > 0 {
		if rows := (in.Devices + in.DeviceBays - 1) / in.DeviceBays; rows*in.DeviceU > in.HeightU {
			return &FieldError{Code: "invalid", Field: "devices", Detail: fmt.Sprintf("%d devices of %d units need %d units, and %d are reserved", in.Devices, in.DeviceU, rows*in.DeviceU, in.HeightU)}
		}
	}
	others, err := reservationsAt(ctx, tx, in.RackID, holds(in), id)
	if err != nil {
		return err
	}
	if len(others) > 0 {
		return reservedError(ctx, tx, others)
	}
	if force {
		return nil
	}
	way, err := inWayOf(ctx, tx, in.RackID, holds(in))
	if err != nil {
		return err
	}
	if len(way) > 0 {
		return &FieldError{Code: "overlap", Field: "position_u", Detail: "a device takes these units", Blockers: way}
	}
	return nil
}

// reservationsAt are the reservations of a rack that hold some of a space, but for the one with id not.
func reservationsAt(ctx context.Context, q querier, rack int64, p Placement, not int64) ([]model.RackReservation, error) {
	if p.HeightU == 0 || p.PositionU == 0 {
		return nil, nil
	}
	list, err := queryAll[model.RackReservation](ctx, q, reservationQuery+" WHERE v.rack_id = ? AND v.id <> ? ORDER BY v.position_u, v.id", rack, not)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(list, func(r model.RackReservation) bool { return !Overlaps(p, holds(&r.RackReservationInput)) }), nil
}

// reservedError is the refusal of units that others reserved: whose they are, what for and until when. Of a reservation
// that the person does not see it says the units.
func reservedError(ctx context.Context, q querier, list []model.RackReservation) error {
	refs := make([]Ref, len(list))
	words := make([]string, len(list))
	for i := range list {
		r := &list[i]
		refs[i] = Ref{Entity: "rack_reservation", ID: r.ID, Name: r.Name, By: r.KeptBy}
	}
	refs, err := unseen(ctx, q, refs)
	if err != nil {
		return err
	}
	for i := range list {
		r := &list[i]
		if words[i] = unitsOf(&r.RackReservationInput); refs[i].Unseen {
			continue
		}
		words[i] += " for " + r.Name
		if r.KeptBy != "" {
			words[i] += " by " + r.KeptBy
		}
		if r.Until != nil {
			words[i] += " until " + *r.Until
		}
	}
	return &FieldError{Code: "reserved", Field: "position_u", Detail: "these units are reserved: " + strings.Join(words, ", "), Blockers: refs}
}

// keptFrom are the reservations that hold some of the space of a device and that it does not come for.
func keptFrom(ctx context.Context, q querier, rack int64, p Placement) ([]model.RackReservation, error) {
	list, err := reservationsAt(ctx, q, rack, p, 0)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(list, func(r model.RackReservation) bool { return comesFor(ctx, &r) }), nil
}

// reservationRow is a reservation as it is stored, with who made it.
type reservationRow struct {
	model.RackReservationInput
	UserID *int64 `db:"user_id"`
}

// CreateRackReservation reserves units, for the user of ctx's writer. force reserves them although a device is in
// some of them, as an import does with what was so.
func (s *Store) CreateRackReservation(ctx context.Context, tx *sql.Tx, in *model.RackReservationInput, force bool) (int64, error) {
	if err := checkReservation(ctx, tx, 0, in, force); err != nil {
		return 0, err
	}
	row := reservationRow{RackReservationInput: *in}
	if w, ok := writerOf(ctx); ok && w.UserID != 0 {
		row.UserID = &w.UserID
		// Nobody said whom for: for the one who reserves them, by the name the others know them by.
		if row.KeptBy == "" {
			if err := tx.QueryRowContext(ctx, "SELECT iif(display_name <> '', display_name, username) FROM users WHERE id = ?", w.UserID).Scan(&row.KeptBy); err != nil && !errors.Is(err, sql.ErrNoRows) {
				return 0, err
			}
		}
	}
	id, err := insertRow(ctx, tx, "rack_reservations", &row)
	if err != nil {
		return 0, err
	}
	return id, recheckReservations(ctx, tx)
}

// CreateRackReservations reserves units in several places, all of them or none, and returns their ids.
func (s *Store) CreateRackReservations(ctx context.Context, tx *sql.Tx, in []model.RackReservationInput) ([]int64, error) {
	ids := make([]int64, len(in))
	for i := range in {
		id, err := s.CreateRackReservation(ctx, tx, &in[i], false)
		if err != nil {
			return nil, inItem(i, err)
		}
		ids[i] = id
	}
	return ids, nil
}

// UpdateRackReservation replaces a reservation if it is still at version. It stays its maker's, whoever changes it.
func (s *Store) UpdateRackReservation(ctx context.Context, tx *sql.Tx, id, version int64, in *model.RackReservationInput) error {
	was, err := s.GetRackReservation(ctx, seen{tx}, id)
	if err != nil {
		return err
	}
	// One that keeps its place keeps the devices that someone put into it all the same.
	stays := was.RackID == in.RackID && was.PositionU == in.PositionU && was.HeightU == max(in.HeightU, 1) && was.Face == in.Face && was.FullDepth == in.FullDepth
	if err := checkReservation(ctx, tx, id, in, stays); err != nil {
		return err
	}
	if err := updateRow(ctx, tx, "rack_reservations", id, version, in, func() (any, error) { return s.GetRackReservation(ctx, seen{tx}, id) }); err != nil {
		return err
	}
	return recheckReservations(ctx, tx)
}

// DeleteRackReservation lets the units of a reservation go.
func (s *Store) DeleteRackReservation(ctx context.Context, tx *sql.Tx, id, version int64) error {
	if err := deleteRow(ctx, tx, "rack_reservations", id, version, func() (any, error) { return s.GetRackReservation(ctx, seen{tx}, id) }); err != nil {
		return err
	}
	return recheckReservations(ctx, tx)
}

// StoreFor stores devices that come for the reservations named, with store, and ends each reservation for which as
// many came as it is for: came is how many of the devices stored are in a rack. Those that take its units leave it
// one by one as they are stored; one whose devices went to other units of its rack ends here. A reservation that is
// gone by now is passed over: its units are free, or somebody else's. So is one that the person does not see.
func (s *Store) StoreFor(ctx context.Context, tx *sql.Tx, ids []int64, store func(ctx context.Context) error, came func(rack int64) int64) error {
	var named []*model.RackReservation
	var theirs []int64
	for _, id := range ids {
		r, err := s.GetRackReservation(ctx, seen{tx}, id)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		// To come for one is to change it.
		if err := mayChange(ctx, tx, "rack_reservations", id); err != nil {
			return err
		}
		named, theirs = append(named, r), append(theirs, id)
	}
	if err := store(ForReservations(ctx, theirs)); err != nil {
		return err
	}
	ended := false
	for _, r := range named {
		if n := came(r.RackID); n == 0 || r.Devices == 0 || n < r.Devices {
			// Of one that does not say for how many it is, nobody knows that the last one came: it ends with its last unit.
			continue
		}
		left, err := s.GetRackReservation(ctx, tx, r.ID)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if err := endReservation(ctx, tx, left); err != nil {
			return err
		}
		ended = true
	}
	if !ended {
		return nil
	}
	return recheckReservations(ctx, tx)
}

// endReservation deletes a reservation whose devices are all there, and writes so into the audit log: it ends with
// a write of devices, which has no entry about it.
func endReservation(ctx context.Context, tx *sql.Tx, r *model.RackReservation) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM rack_reservations WHERE id = ?", r.ID); err != nil {
		return err
	}
	return noteReservation(ctx, tx, "filled", r, r, nil)
}

// noteReservation writes an entry about a reservation into the audit log, in the name of ctx's writer.
func noteReservation(ctx context.Context, tx *sql.Tx, action string, r *model.RackReservation, before, after any) error {
	w, _ := writerOf(ctx)
	e := &model.AuditEntry{Action: "rack_reservation." + action, Entity: "rack_reservation", EntityID: &r.ID, Summary: reservationName(r), Actor: w.Name}
	if w.UserID != 0 {
		e.UserID = &w.UserID
	}
	for to, v := range map[*model.RawJSON]any{&e.Before: before, &e.After: after} {
		if v == nil {
			continue
		}
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		*to = b
	}
	return (*Store)(nil).AddAudit(ctx, tx, e)
}

// ReservationName names a reservation in the audit log: what for, and where.
func ReservationName(r *model.RackReservation) string { return reservationName(r) }

func reservationName(r *model.RackReservation) string {
	return r.Name + " (" + strings.TrimSpace(r.RackName+" "+unitsOf(&r.RackReservationInput)) + ")"
}

// arrive takes the space of a device that was just put into a rack out of the reservations it came for: units at
// the edges of a reservation that are taken now leave it, a device that was not in them before is one fewer to come, and
// with the last one the reservation ends. A reservation of others that the device was put into all the same stays as
// it is, and says how many of its units are left. from is where in this rack the device was, nil when it was not in it.
func (s *Store) arrive(ctx context.Context, tx *sql.Tx, in *model.DeviceInput, from *Placement) error {
	if in.RackID == nil || in.PositionU == nil || in.HeightU == 0 {
		return nil
	}
	me := Placement{PositionU: *in.PositionU, HeightU: in.HeightU, Face: in.Face, FullDepth: in.FullDepth, Bays: in.Bays, Bay: in.Bay}
	list, err := reservationsAt(ctx, tx, *in.RackID, me, 0)
	if err != nil {
		return err
	}
	list = slices.DeleteFunc(list, func(r model.RackReservation) bool { return !comesFor(ctx, &r) })
	if len(list) == 0 {
		return nil
	}
	day, err := today(ctx, tx)
	if err != nil {
		return err
	}
	if err := fillReservations(ctx, tx, list, day); err != nil {
		return err
	}
	mounted, err := mountedIn(ctx, tx, map[int64]bool{*in.RackID: true})
	if err != nil {
		return err
	}
	for i := range list {
		r := &list[i]
		left := r.RackReservationInput
		open := openUnits(&left, mounted[r.RackID])
		if len(open) == 0 {
			left.HeightU = 0
		} else {
			left.PositionU, left.HeightU = open[0], open[len(open)-1]-open[0]+1
		}
		// From other units of the same rack is as good as from anywhere.
		fresh := from == nil || !Overlaps(*from, holds(&r.RackReservationInput))
		if r.Devices > 0 && fresh {
			left.Devices--
		}
		if r.Devices > 0 && r.DeviceU > 0 {
			// One that is higher than was planned takes the place of others too.
			left.Devices = min(left.Devices, int64(len(open))/r.DeviceU*max(r.DeviceBays, 1))
		}
		switch {
		case r.Devices > 0 && fresh:
			// Those that are still to come draw and weigh their part.
			share(&left, float64(left.Devices)/float64(r.Devices))
			if left.DeviceName != "" && strings.EqualFold(left.DeviceName, in.Name) {
				if left.DeviceName, err = nextFree(ctx, tx, in.Name); err != nil {
					return err
				}
			}
		case r.Devices == 0 && left.HeightU != r.HeightU:
			share(&left, float64(left.HeightU)/float64(r.HeightU))
		}
		if left.HeightU == 0 || r.Devices > 0 && left.Devices == 0 {
			if err := endReservation(ctx, tx, r); err != nil {
				return err
			}
			continue
		}
		if left == r.RackReservationInput {
			continue
		}
		if err := updateRow(ctx, tx, "rack_reservations", r.ID, r.Version, &left, func() (any, error) { return s.GetRackReservation(ctx, seen{tx}, r.ID) }); err != nil {
			return err
		}
		if err := noteReservation(ctx, tx, "update", r, r.RackReservationInput, left); err != nil {
			return err
		}
	}
	return recheckReservations(ctx, tx)
}

// share leaves a reservation this part of the power and the weight it holds.
func share(r *model.RackReservationInput, part float64) {
	if r.PowerW != nil {
		w := int64(math.Round(float64(*r.PowerW) * part))
		if r.PowerW = &w; w <= 0 {
			r.PowerW = nil
		}
	}
	if r.WeightKG != nil {
		kg := model.Kilos(*r.WeightKG * part)
		if r.WeightKG = &kg; kg <= 0 {
			r.WeightKG = nil
		}
	}
}

// nextFree is the next name after one, counting on, that no device has.
func nextFree(ctx context.Context, q querier, name string) (string, error) {
	const far = 1000
	for _, next := range series.Names(name, far)[1:] {
		var id int64
		err := q.QueryRowContext(ctx, "SELECT id FROM devices WHERE name = ?", next).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return next, nil
		}
		if err != nil {
			return "", err
		}
	}
	return "", nil
}

// reservationsOver are the issues of the racks with a reservation whose day has passed.
func reservationsOver(ctx context.Context, q querier) ([]placedIssue, error) {
	day, err := today(ctx, q)
	if err != nil {
		return nil, err
	}
	list, err := queryAll[model.RackReservation](ctx, q, reservationQuery+" WHERE v.kept_until < ? ORDER BY v.kept_until, v.id", day)
	if err != nil {
		return nil, err
	}
	var out []placedIssue
	said := map[string]bool{}
	for i := range list {
		r := &list[i]
		i := health.Issue{Code: model.ReservationOver, Subject: r.Name, Level: health.Warning, Unit: "days", Detail: *r.Until}
		// Two of one name in a rack are told apart by their units: an issue is open once for each subject.
		key := itoa(int(r.RackID)) + "\x00" + strings.ToLower(health.Short(r.Name))
		if said[key] {
			i.Subject = r.Name + " " + unitsOf(&r.RackReservationInput)
		}
		said[key] = true
		if n, ok := model.DaysBetween(*r.Until, day); ok {
			days := float64(n)
			i.Value = &days
		}
		out = append(out, placedIssue{place{rack: r.RackID}, i})
	}
	return out, nil
}

// recheckReservations opens and closes the issues of reservations whose day has passed, in the write that changes
// one: extended, it is no longer over at once and not a minute later.
func recheckReservations(ctx context.Context, tx *sql.Tx) error {
	found, err := reservationsOver(ctx, tx)
	if err != nil {
		return err
	}
	_, err = syncIssues(ctx, tx, []string{model.ReservationOver}, found)
	return err
}

// SiteNames is the name of the site of each room, by the room's id.
func (s *Store) SiteNames(ctx context.Context, q querier) (map[int64]string, error) {
	return namesBy(ctx, q, "SELECT r.id, s.name FROM rooms r JOIN sites s ON s.id = r.site_id")
}

// RackReservationID finds a reservation by its rack, its lowest unit and its face, as a file names it.
func (s *Store) RackReservationID(ctx context.Context, q querier, rack, unit int64, name string) (int64, error) {
	return idBy(ctx, q, "SELECT id FROM rack_reservations WHERE rack_id = ? AND position_u = ? AND name = ?", rack, unit, name)
}
