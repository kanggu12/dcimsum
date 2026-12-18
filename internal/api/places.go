package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

func (s *Server) registerPlaces(api huma.API) {
	huma.Register(api, op("listSites", http.MethodGet, "/sites", viewer, "List sites", "Places"),
		func(ctx context.Context, _ *struct{}) (*List[model.Site], error) {
			v, err := s.store.ListSites(ctx, s.store.Read())
			return listOf(s, ctx, v, err)
		})
	(&resource[model.SiteInput, model.Site]{
		entity: "site", noun: "Site", path: "/sites", tag: "Places",
		get: s.store.GetSite, create: s.store.CreateSite, update: s.store.UpdateSite, remove: s.store.DeleteSite,
		name: func(v *model.Site) string { return v.Name }, version: func(v *model.Site) int64 { return v.Version },
		// Deleting a site or a room takes everything planned in it off the map, so it is for admins.
		read: viewer, write: operator, del: admin,
	}).register(s, api)

	type RoomsInput struct {
		SiteID int64 `query:"site_id" minimum:"0" doc:"Only the rooms of this site."`
	}
	huma.Register(api, op("listRooms", http.MethodGet, "/rooms", viewer, "List server rooms", "Places"),
		func(ctx context.Context, in *RoomsInput) (*List[model.Room], error) {
			v, err := s.store.ListRooms(ctx, s.store.Read(), in.SiteID)
			return listOf(s, ctx, v, err)
		})
	(&resource[model.RoomInput, model.Room]{
		entity: "room", noun: "Room", path: "/rooms", tag: "Places",
		get: s.store.GetRoom, create: s.store.CreateRoom, update: s.store.UpdateRoom, remove: s.store.DeleteRoom,
		name: func(v *model.Room) string { return v.Name }, version: func(v *model.Room) int64 { return v.Version },
		read: viewer, write: operator, del: admin,
	}).register(s, api)

	type ObjectsInput struct {
		// Optional, as for racks: the page of all rooms asks once for the floors of all of them.
		RoomID int64 `query:"room_id" minimum:"0" doc:"Only the objects of this room."`
	}
	huma.Register(api, op("listRoomObjects", http.MethodGet, "/room-objects", viewer, "List the things on the rooms' floors that are not racks", "Places"),
		func(ctx context.Context, in *ObjectsInput) (*List[model.RoomObject], error) {
			v, err := s.store.ListRoomObjects(ctx, s.store.Read(), in.RoomID)
			return listOf(s, ctx, v, err)
		})
	(&resource[model.RoomObjectInput, model.RoomObject]{
		entity: "room_object", noun: "RoomObject", path: "/room-objects", tag: "Places",
		get: s.store.GetRoomObject, create: s.store.CreateRoomObject, update: s.store.UpdateRoomObject, remove: s.store.DeleteRoomObject,
		name: func(v *model.RoomObject) string { return v.Kind + " " + v.Label }, version: func(v *model.RoomObject) int64 { return v.Version },
		read: viewer, write: operator, del: operator,
	}).register(s, api)

	type RacksInput struct {
		RoomID int64 `query:"room_id" minimum:"0" doc:"Only the racks of this room."`
	}
	huma.Register(api, op("listRacks", http.MethodGet, "/racks", viewer, "List racks", "Places"),
		func(ctx context.Context, in *RacksInput) (*List[model.Rack], error) {
			v, err := s.store.ListRacks(ctx, s.store.Read(), in.RoomID)
			return listOf(s, ctx, v, err)
		})
	(&resource[model.RackInput, model.Rack]{
		entity: "rack", noun: "Rack", path: "/racks", tag: "Places",
		get: s.store.GetRack, create: s.store.CreateRack, update: s.store.UpdateRack, remove: s.store.DeleteRack,
		name: func(v *model.Rack) string { return v.Name }, version: func(v *model.Rack) int64 { return v.Version },
		read: viewer, write: operator, del: operator,
	}).register(s, api)

	huma.Register(api, op("listRoles", http.MethodGet, "/roles", viewer, "List device roles", "Places"),
		func(ctx context.Context, _ *struct{}) (*List[model.DeviceRole], error) {
			v, err := s.store.ListRoles(ctx, s.store.Read())
			return listOf(s, ctx, v, err)
		})
	(&resource[model.DeviceRoleInput, model.DeviceRole]{
		entity: "role", noun: "Role", path: "/roles", tag: "Places",
		get: s.store.GetRole, create: s.store.CreateRole, update: s.store.UpdateRole, remove: s.store.DeleteRole,
		name: func(v *model.DeviceRole) string { return v.Name }, version: func(v *model.DeviceRole) int64 { return v.Version },
		read: viewer, write: operator, del: operator,
	}).register(s, api)

	s.registerLayout(api)
}

// listOf answers a list read.
func listOf[T any](s *Server, ctx context.Context, items []T, err error) (*List[T], error) {
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	return page(items), nil
}

// LayoutMove is a rack or floor object moved on the plan.
type LayoutMove struct {
	Entity   string `json:"entity" enum:"rack,room_object"`
	ID       int64  `json:"id" minimum:"1"`
	Version  int64  `json:"version" minimum:"1" doc:"The version the move is made from."`
	XMM      int64  `json:"x_mm"`
	YMM      int64  `json:"y_mm"`
	Rotation int64  `json:"rotation" enum:"0,90,180,270"`
}

// LayoutConflict is a moved thing that someone else changed in the meantime.
type LayoutConflict struct {
	Entity  string `json:"entity"`
	ID      int64  `json:"id"`
	Current any    `json:"current"`
}

// registerLayout declares the save of a plan: the plan editor moves many racks and objects and
// saves them at once. All of them are saved or none: the earlier tool saved each placement on
// its own, and a plan half saved when one of twenty failed was worse than one not saved.
func (s *Server) registerLayout(api huma.API) {
	type LayoutInput struct {
		ID   int64 `path:"id" minimum:"1"`
		Body struct {
			Moves []LayoutMove `json:"moves" minItems:"1" maxItems:"2000" nullable:"false"`
		}
	}
	type LayoutOutput struct {
		Body struct {
			Racks   []model.Rack       `json:"racks" nullable:"false"`
			Objects []model.RoomObject `json:"objects" nullable:"false"`
		}
	}
	huma.Register(api, op("saveLayout", http.MethodPost, "/rooms/{id}/layout", operator, "Save moves on a room's plan, all or none", "Places"),
		func(ctx context.Context, in *LayoutInput) (*LayoutOutput, error) {
			var conflicts []LayoutConflict
			_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
				var before, after []any
				for _, m := range in.Body.Moves {
					b, a, err := s.move(ctx, tx, in.ID, m)
					var ve *store.VersionError
					if errors.As(err, &ve) {
						// Every conflict is gathered, so that the page can show them all at once.
						conflicts = append(conflicts, LayoutConflict{Entity: m.Entity, ID: m.ID, Current: ve.Current})
						continue
					}
					if err != nil {
						return nil, err
					}
					cb, ca := changedFields(b, a)
					before, after = append(before, cb), append(after, ca)
				}
				if len(conflicts) > 0 {
					p := problem(http.StatusConflict, "version_conflict", "Someone else changed some of these in the meantime. Nothing was saved.")
					p.Current = conflicts
					return nil, p
				}
				// The record is named by the room, as every other record is by its thing; how many
				// things moved is the length of its before and after, which the page counts in
				// its own language.
				room, err := s.store.GetRoom(ctx, tx, in.ID)
				if err != nil {
					return nil, err
				}
				return &edit{Action: "layout", Entity: "room", ID: in.ID, Summary: room.Name, Before: before, After: after}, nil
			})
			if err != nil {
				return nil, err
			}
			// The room's own event says its plan changed. Each thing moved is told as well: a page
			// shows racks and floor objects by their own kinds, and one that waits for a
			// room_object event (an open plan's objects) heard nothing of a move saved here. A
			// listener that falls behind on a large save gets one resync instead (events.Publish).
			for _, m := range in.Body.Moves {
				s.events.Changed(m.Entity, m.ID)
			}
			var out LayoutOutput
			read := s.store.Read()
			if out.Body.Racks, err = s.store.ListRacks(ctx, read, in.ID); err != nil {
				return nil, s.fail(ctx, err)
			}
			if out.Body.Objects, err = s.store.ListRoomObjects(ctx, read, in.ID); err != nil {
				return nil, s.fail(ctx, err)
			}
			return &out, nil
		})
}

// move applies one move, checking that the thing is in the room.
func (s *Server) move(ctx context.Context, tx *sql.Tx, roomID int64, m LayoutMove) (before, after any, err error) {
	outside := &store.FieldError{Code: "invalid", Field: "moves", Detail: m.Entity + " " + itoa(int(m.ID)) + " is not in this room."}
	switch m.Entity {
	case "rack":
		r, err := s.store.GetRack(ctx, tx, m.ID)
		if err != nil {
			return nil, nil, err
		}
		if r.RoomID != roomID {
			return nil, nil, outside
		}
		in := r.RackInput
		in.XMM, in.YMM, in.Rotation = m.XMM, m.YMM, m.Rotation
		if err := s.store.UpdateRack(ctx, tx, m.ID, m.Version, &in); err != nil {
			return nil, nil, err
		}
		a, err := s.store.GetRack(ctx, tx, m.ID)
		return r, a, err
	default:
		o, err := s.store.GetRoomObject(ctx, tx, m.ID)
		if err != nil {
			return nil, nil, err
		}
		if o.RoomID != roomID {
			return nil, nil, outside
		}
		in := o.RoomObjectInput
		in.XMM, in.YMM, in.Rotation = m.XMM, m.YMM, m.Rotation
		if err := s.store.UpdateRoomObject(ctx, tx, m.ID, m.Version, &in); err != nil {
			return nil, nil, err
		}
		a, err := s.store.GetRoomObject(ctx, tx, m.ID)
		return o, a, err
	}
}
