package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// LayoutMove is a change of a rack or floor object already on the plan: its place always, and the
// rest when it is given. What is left out stays as stored.
type LayoutMove struct {
	Entity   string  `json:"entity" enum:"rack,room_object"`
	ID       int64   `json:"id" minimum:"1"`
	Version  int64   `json:"version" minimum:"1" doc:"The version the change is made from."`
	XMM      int64   `json:"x_mm" minimum:"-1000000" maximum:"2000000"`
	YMM      int64   `json:"y_mm" minimum:"-1000000" maximum:"2000000"`
	Rotation int64   `json:"rotation" enum:"0,90,180,270"`
	WMM      *int64  `json:"w_mm,omitempty" minimum:"1" maximum:"1000000" doc:"The width before the turn. Left out, it stays."`
	DMM      *int64  `json:"d_mm,omitempty" minimum:"1" maximum:"1000000" doc:"The depth before the turn. Left out, it stays."`
	Name     *string `json:"name,omitempty" maxLength:"100" doc:"A rack's name, or the words on a floor object. Left out, it stays."`
	RowLabel *string `json:"row_label,omitempty" maxLength:"50" doc:"The row a rack stands in; of no use to a floor object. Left out, it stays."`
	Locked   *bool   `json:"locked,omitempty" doc:"Whether the plan editor holds it where it is. Left out, it stays as it is."`
	TextSize *string `json:"text_size,omitempty" enum:"small,normal,large,huge" doc:"How big the words of a label or of an area are drawn; of no use to a rack. Left out, it stays."`
	// The rest of a rack that many of them have alike, so that a row is changed in one save. A
	// floor object has none of it.
	HeightU      *int64     `json:"height_u,omitempty" minimum:"1" maximum:"100" doc:"A rack's height in units. Left out, it stays."`
	Status       *string    `json:"status,omitempty" enum:"active,planned,staged,offline,decommissioning,failed" doc:"A rack's status. Left out, it stays."`
	PowerBudgetW *int64     `json:"power_budget_w,omitempty" minimum:"0" doc:"The power a rack may draw, in watts; 0 takes the budget away. Left out, it stays."`
	MaxWeightKG  *float64   `json:"max_weight_kg,omitempty" minimum:"0" maximum:"100000" doc:"What the devices in a rack may weigh together, in kilograms; 0 takes the limit away. Left out, it stays."`
	Tags         model.Tags `json:"tags,omitempty" nullable:"false" maxItems:"50" doc:"All the tags of a rack; an empty list takes them away. Left out, they stay."`

	Fields model.FieldValues `json:"fields,omitempty" doc:"The custom fields of a rack to change, by their keys; null takes a value away, and those left out stay."`
}

// LayoutRemove is a rack or floor object taken off the plan.
type LayoutRemove struct {
	Entity  string `json:"entity" enum:"rack,room_object"`
	ID      int64  `json:"id" minimum:"1"`
	Version int64  `json:"version" minimum:"1" doc:"The version it was read at."`
}

// LayoutConflict is a thing of the plan that someone else changed in the meantime.
type LayoutConflict struct {
	Entity  string `json:"entity"`
	ID      int64  `json:"id"`
	Current any    `json:"current"`
}

// layoutBody is a plan as drawn: what was changed, what was added and what was taken away.
type layoutBody struct {
	Moves      []LayoutMove            `json:"moves,omitempty" maxItems:"5000" nullable:"false" doc:"Racks and floor objects moved, turned, resized or renamed."`
	AddRacks   []model.RackInput       `json:"add_racks,omitempty" maxItems:"5000" nullable:"false" doc:"New racks. Their room is the one in the path."`
	AddObjects []model.RoomObjectInput `json:"add_objects,omitempty" maxItems:"5000" nullable:"false" doc:"New floor objects. Their room is the one in the path."`
	Remove     []LayoutRemove          `json:"remove,omitempty" maxItems:"5000" nullable:"false" doc:"Racks and floor objects to delete. A rack with devices in it is refused."`
}

// maxLayoutBytes is the largest plan taken in one request: 5000 new racks with their notes and
// tags are past the 1 MiB other requests are held to.
const maxLayoutBytes = 8 << 20

// registerLayout declares the save of a plan: the plan editor moves, draws and deletes many racks
// and objects and saves them at once. All of it is saved or none: the earlier tool saved each
// placement on its own, and a plan half saved when one of twenty failed was worse than one not
// saved.
func (s *Server) registerLayout(api huma.API) {
	type LayoutInput struct {
		ID   int64 `path:"id" minimum:"1"`
		Body layoutBody
	}
	type LayoutOutput struct {
		Body struct {
			Racks   []model.Rack       `json:"racks" nullable:"false"`
			Objects []model.RoomObject `json:"objects" nullable:"false"`
			// The ids of what was added, in the order it was sent: the page knows what it drew by
			// its place in the request until then.
			AddedRacks   []int64 `json:"added_racks" nullable:"false" doc:"The ids of add_racks, in their order."`
			AddedObjects []int64 `json:"added_objects" nullable:"false" doc:"The ids of add_objects, in their order."`
		}
	}
	save := op("saveLayout", http.MethodPost, "/rooms/{id}/layout", operator, "Save a room's plan as drawn, all or none", "Places")
	takesUpTo(&save, maxLayoutBytes)
	huma.Register(api, save,
		func(ctx context.Context, in *LayoutInput) (*LayoutOutput, error) {
			b := &in.Body
			if len(b.Moves)+len(b.AddRacks)+len(b.AddObjects)+len(b.Remove) == 0 {
				return nil, problem(http.StatusUnprocessableEntity, "invalid", "There is nothing to save: give moves, add_racks, add_objects or remove.")
			}
			w := &layoutWrite{s: s, room: in.ID}
			if _, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) { return w.run(ctx, tx, b) }); err != nil {
				return nil, err
			}
			// The room's own event says its plan changed. Each thing is told as well: a page shows
			// racks and floor objects by their own kinds, and one that waits for a room_object
			// event (an open plan's objects) heard nothing of a change saved here.
			told := map[string][]int64{"rack": slices.Clone(w.racks), "room_object": slices.Clone(w.objects)}
			for _, m := range b.Moves {
				told[m.Entity] = append(told[m.Entity], m.ID)
			}
			for _, r := range b.Remove {
				told[r.Entity] = append(told[r.Entity], r.ID)
			}
			for entity, ids := range told {
				s.events.ChangedAll(entity, ids)
			}
			out := &LayoutOutput{}
			out.Body.AddedRacks, out.Body.AddedObjects = append([]int64{}, w.racks...), append([]int64{}, w.objects...)
			read := s.store.Read()
			var err error
			if out.Body.Racks, err = s.store.ListRacks(ctx, read, store.RackFilter{RoomID: in.ID}); err != nil {
				return nil, s.fail(ctx, err)
			}
			if out.Body.Objects, err = s.store.ListRoomObjects(ctx, read, in.ID); err != nil {
				return nil, s.fail(ctx, err)
			}
			return out, nil
		})
}

// layoutWrite is one save of a plan under way: what it gathers for the audit log, and the ids of
// what it added.
type layoutWrite struct {
	s              *Server
	room           int64
	before, after  []any
	racks, objects []int64
	// stood are the racks of the room as load read them, by their ids.
	stood map[int64]*model.Rack
}

// load reads the racks of the room at once when more of them are asked for next than are read one by one: 200 racks that
// were moved took 2.2 s, most of it for reading each of them three times, and everybody else who saved something waited.
func (w *layoutWrite) load(ctx context.Context, tx *sql.Tx, asked int) error {
	w.stood = nil
	if asked <= store.FewRacks {
		return nil
	}
	list, err := w.s.store.ListRacks(ctx, store.Seen(tx), store.RackFilter{RoomID: w.room})
	if err != nil {
		return err
	}
	w.stood = make(map[int64]*model.Rack, len(list))
	for i := range list {
		w.stood[list[i].ID] = &list[i]
	}
	return nil
}

// run saves the plan in one write. What goes is deleted first, so that a new rack can take its
// name; then what was changed, then what was added.
func (w *layoutWrite) run(ctx context.Context, tx *sql.Tx, b *layoutBody) (*edit, error) {
	room, err := w.s.store.GetRoom(ctx, store.Seen(tx), w.room)
	if err != nil {
		return nil, err
	}
	racks := 0
	for _, m := range b.Moves {
		if m.Entity == "rack" {
			racks++
		}
	}
	for _, r := range b.Remove {
		if r.Entity == "rack" {
			racks++
		}
	}
	if err := w.load(ctx, tx, racks); err != nil {
		return nil, err
	}
	// What someone else changed in the meantime is told first, all of it at once. It was looked for
	// while the plan was being written, and a name that such a rack had not given up yet stopped
	// the save as taken by someone else, with no way on.
	if err := w.clashes(ctx, tx, b); err != nil {
		return nil, err
	}
	for _, r := range b.Remove {
		if err := w.remove(ctx, tx, r); err != nil {
			return nil, err
		}
	}
	// Racks renamed in one save may pass their names around (a row numbered from its other end),
	// and a name is taken until its rack is renamed: all of them give theirs up first.
	renamed := []int64{}
	was := make([]any, len(b.Moves))
	for i, m := range b.Moves {
		if was[i], err = w.read(ctx, tx, m.Entity, m.ID); err != nil {
			return nil, err
		}
		if r, ok := was[i].(*model.Rack); ok && m.Name != nil && *m.Name != r.Name {
			renamed = append(renamed, m.ID)
		}
	}
	if err := w.s.store.FreeRackNames(ctx, tx, renamed); err != nil {
		return nil, err
	}
	for i, m := range b.Moves {
		if err := w.move(ctx, tx, was[i], m); err != nil {
			return nil, err
		}
	}
	if err := w.load(ctx, tx, racks); err != nil {
		return nil, err
	}
	for i, m := range b.Moves {
		now, err := w.read(ctx, tx, m.Entity, m.ID)
		if err != nil {
			return nil, err
		}
		cb, ca := changedFields(was[i], now)
		w.before, w.after = append(w.before, cb), append(w.after, ca)
	}
	for i := range b.AddRacks {
		b.AddRacks[i].RoomID = w.room
		var id int64
		if err := w.s.store.Try(ctx, tx, func() (err error) {
			id, err = w.s.store.CreateRack(ctx, tx, &b.AddRacks[i])
			return err
		}); err != nil {
			return nil, w.taken(ctx, tx, err, b.AddRacks[i].Name)
		}
		w.racks = append(w.racks, id)
	}
	if err := w.load(ctx, tx, len(w.racks)); err != nil {
		return nil, err
	}
	for _, id := range w.racks {
		if err := w.added(ctx, tx, "rack", id); err != nil {
			return nil, err
		}
	}
	for i := range b.AddObjects {
		b.AddObjects[i].RoomID = w.room
		id, err := w.s.store.CreateRoomObject(ctx, tx, &b.AddObjects[i])
		if err != nil {
			// Which of them it is, as one whose device is gone can come without it.
			var fe *store.FieldError
			if errors.As(err, &fe) {
				one := *fe
				one.Field = fmt.Sprintf("add_objects[%d].%s", i, fe.Field)
				return nil, &one
			}
			return nil, err
		}
		w.objects = append(w.objects, id)
		if err := w.added(ctx, tx, "room_object", id); err != nil {
			return nil, err
		}
	}
	// The record is named by the room, as every other record is by its thing; how many things
	// changed is the length of its before and after, which the page counts in its own language.
	return &edit{Action: "layout", Entity: "room", ID: w.room, Summary: room.Name, Before: w.before, After: w.after}, nil
}

// clashes refuses a plan drawn from older versions of some things than are stored, with what they
// are now, so that the page can show them all at once.
func (w *layoutWrite) clashes(ctx context.Context, tx *sql.Tx, b *layoutBody) error {
	conflicts := []LayoutConflict{}
	type thing struct {
		entity string
		id     int64
	}
	seen := map[thing]bool{}
	look := func(entity string, id, version int64) error {
		// Two changes of one thing have no order between them, and the second would be refused as
		// made from an older version than the first one left.
		if seen[thing{entity, id}] {
			return &store.FieldError{Code: "invalid", Field: "moves", Detail: fmt.Sprintf("%s %d is in moves and remove more than once", entity, id)}
		}
		seen[thing{entity, id}] = true
		now, err := w.read(ctx, tx, entity, id)
		if err != nil {
			return err
		}
		stored := int64(0)
		switch now := now.(type) {
		case *model.Rack:
			stored = now.Version
		case *model.RoomObject:
			stored = now.Version
		}
		if stored != version {
			conflicts = append(conflicts, LayoutConflict{Entity: entity, ID: id, Current: now})
		}
		return nil
	}
	for _, r := range b.Remove {
		if err := look(r.Entity, r.ID, r.Version); err != nil {
			return err
		}
	}
	for _, m := range b.Moves {
		if err := look(m.Entity, m.ID, m.Version); err != nil {
			return err
		}
	}
	if len(conflicts) == 0 {
		return nil
	}
	p := problem(http.StatusConflict, "version_conflict", "Someone else changed some of these in the meantime. Nothing was saved.")
	p.Current = conflicts
	return p
}

// taken names the rack whose name another one has, as the request may hold hundreds: the one in
// the way is given as the blocker.
func (w *layoutWrite) taken(ctx context.Context, tx *sql.Tx, err error, name string) error {
	var fe *store.FieldError
	if !errors.As(err, &fe) || fe.Code != "taken" {
		return err
	}
	out := &store.FieldError{Code: "taken", Field: "name", Detail: fmt.Sprintf("another rack of this room is named %q already", name)}
	if b, err := w.s.store.RackNamed(ctx, tx, w.room, name); err == nil && b != nil {
		out.Blockers = []store.Ref{*b}
	}
	return out
}

// read is a rack or floor object of this room as stored; one of another room is refused.
func (w *layoutWrite) read(ctx context.Context, tx *sql.Tx, entity string, id int64) (any, error) {
	outside := &store.FieldError{Code: "invalid", Field: "moves", Detail: entity + " " + itoa(int(id)) + " is not in this room."}
	if entity == "rack" {
		if r := w.stood[id]; r != nil {
			return r, nil
		}
		r, err := w.s.store.GetRack(ctx, store.Seen(tx), id)
		if err != nil {
			return nil, err
		}
		if r.RoomID != w.room {
			return nil, outside
		}
		return r, nil
	}
	o, err := w.s.store.GetRoomObject(ctx, store.Seen(tx), id)
	if err != nil {
		return nil, err
	}
	if o.RoomID != w.room {
		return nil, outside
	}
	return o, nil
}

// move applies one change to the thing as it was.
func (w *layoutWrite) move(ctx context.Context, tx *sql.Tx, was any, m LayoutMove) error {
	set := func(to *int64, v *int64) {
		if v != nil {
			*to = *v
		}
	}
	switch was := was.(type) {
	case *model.Rack:
		in := was.RackInput
		in.XMM, in.YMM, in.Rotation = m.XMM, m.YMM, m.Rotation
		set(&in.WidthMM, m.WMM)
		set(&in.DepthMM, m.DMM)
		// The size limits of a rack are narrower than those of a floor object, which the request
		// is checked by.
		for field, v := range map[string]int64{"width_mm": in.WidthMM, "depth_mm": in.DepthMM} {
			if v < 100 || v > 3000 {
				return &store.FieldError{Code: "invalid", Field: field, Detail: fmt.Sprintf("rack %q: %d mm is not between 100 and 3000", was.Name, v)}
			}
		}
		if m.Name != nil {
			if *m.Name == "" {
				// A floor object may go without words; a rack has a name.
				return &store.FieldError{Code: "invalid", Field: "name", Detail: fmt.Sprintf("rack %q is left without a name", was.Name)}
			}
			in.Name = *m.Name
		}
		if m.RowLabel != nil {
			in.RowLabel = *m.RowLabel
		}
		set(&in.HeightU, m.HeightU)
		if m.Status != nil {
			in.Status = *m.Status
		}
		if m.PowerBudgetW != nil {
			in.PowerBudgetW = zeroNil(*m.PowerBudgetW)
		}
		if m.MaxWeightKG != nil {
			in.MaxWeightKG = zeroNil(*m.MaxWeightKG)
		}
		if m.Tags != nil {
			in.Tags = m.Tags
		}
		if m.Locked != nil {
			in.Locked = *m.Locked
		}
		if m.Fields != nil {
			in.Fields = in.Fields.With(m.Fields)
		}
		if err := w.s.store.Try(ctx, tx, func() error { return w.s.store.UpdateRack(ctx, tx, m.ID, m.Version, &in) }); err != nil {
			var fe *store.FieldError
			if errors.As(err, &fe) && fe.Code == "too_short" {
				// Which of the racks it is, of all those in the request.
				return &store.FieldError{Code: "too_short", Field: fe.Field, Detail: fmt.Sprintf("rack %q: %s", was.Name, fe.Detail), Blockers: []store.Ref{{Entity: "rack", ID: was.ID, Name: was.Name}}}
			}
			return w.taken(ctx, tx, err, in.Name)
		}
	case *model.RoomObject:
		in := was.RoomObjectInput
		in.XMM, in.YMM, in.Rotation = m.XMM, m.YMM, m.Rotation
		set(&in.WMM, m.WMM)
		set(&in.DMM, m.DMM)
		if m.Name != nil {
			in.Label = *m.Name
		}
		if m.Locked != nil {
			in.Locked = *m.Locked
		}
		if m.TextSize != nil {
			in.TextSize = *m.TextSize
		}
		if err := w.s.store.UpdateRoomObject(ctx, tx, m.ID, m.Version, &in); err != nil {
			return err
		}
	}
	return nil
}

// remove deletes one thing. Its record keeps the whole of it, as the record of any deletion does,
// against nothing after: the two lists stay of one length.
func (w *layoutWrite) remove(ctx context.Context, tx *sql.Tx, r LayoutRemove) error {
	was, err := w.read(ctx, tx, r.Entity, r.ID)
	if err != nil {
		return err
	}
	if r.Entity == "rack" {
		err = w.s.store.DeleteRack(ctx, tx, r.ID, r.Version)
	} else {
		err = w.s.store.DeleteRoomObject(ctx, tx, r.ID, r.Version)
	}
	if err != nil {
		return err
	}
	w.before, w.after = append(w.before, was), append(w.after, nil)
	return nil
}

// added records one new thing: nothing before, the whole of it after.
func (w *layoutWrite) added(ctx context.Context, tx *sql.Tx, entity string, id int64) error {
	now, err := w.read(ctx, tx, entity, id)
	if err != nil {
		return err
	}
	w.before, w.after = append(w.before, nil), append(w.after, now)
	return nil
}
