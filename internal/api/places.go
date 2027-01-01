package api

import (
	"context"
	"fmt"
	"net/http"
	"time"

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
		RoomID int64  `query:"room_id" minimum:"0" doc:"Only the racks of this room."`
		Team   int64  `query:"team" minimum:"0" doc:"Only the racks of this team."`
		NoTeam bool   `query:"no_team" doc:"Only the racks of no team."`
		Q      string `query:"q" maxLength:"200" doc:"Words that must each be in the rack's name, row, notes, tags or custom fields, or in its room's name."`
		Limit  int    `query:"limit" minimum:"0" maximum:"10000" doc:"At most this many; all of them when left out."`
		FieldFilters
		Stats bool `query:"stats" doc:"With each rack what its devices say together: their power, the warmest air they take in, and how many have an issue, disagree with their record or could not be collected."`
	}
	huma.Register(api, op("listRacks", http.MethodGet, "/racks", viewer, "List racks", "Places"),
		func(ctx context.Context, in *RacksInput) (*List[model.Rack], error) {
			fields, err := store.ParseFieldFilters(in.Field)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			v, err := s.racks.same(ctx, s.store, fmt.Sprintf("%#v", *in), 2*time.Second, func(ctx context.Context) ([]model.Rack, error) {
				q := s.store.Read()
				v, err := s.store.ListRacks(ctx, q, store.RackFilter{RoomID: in.RoomID, TeamID: in.Team, NoTeam: in.NoTeam, Q: in.Q, Fields: fields, Limit: in.Limit})
				if err != nil || !in.Stats {
					return v, err
				}
				stats, err := s.store.RackStatsOf(ctx, q, 0)
				if err != nil {
					return nil, err
				}
				for i := range v {
					// A rack with nothing to say has zeros, so that a reader need not tell it from
					// a list asked for without stats.
					if v[i].Stats = stats[v[i].ID]; v[i].Stats == nil {
						v[i].Stats = &model.RackStats{}
					}
				}
				return v, nil
			})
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
	s.registerPictures(api)
	s.registerPhotos(api)
	s.registerTexts(api)
	s.registerPresence(api)
	s.registerPlanDraw(api)
}

// listOf answers a list read.
func listOf[T any](s *Server, ctx context.Context, items []T, err error) (*List[T], error) {
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	return page(items), nil
}
