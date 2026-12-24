package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// The search for a place for new devices.

// registerSpace declares the search for racks that take new devices.
func (s *Server) registerSpace(api huma.API) {
	type SpaceInput struct {
		Count        int64   `query:"count" minimum:"1" maximum:"500" default:"1" doc:"How many devices."`
		HeightU      int64   `query:"height_u" minimum:"0" maximum:"100" doc:"How many units high each is. Left out it is as the model has it, or 1."`
		PowerW       float64 `query:"power_w" minimum:"0" maximum:"1000000" doc:"What each draws, in watts. Left out it is the most that one of the model drew here in the last 30 days, and without that no rack is left out for its power."`
		WeightKG     float64 `query:"weight_kg" minimum:"0" maximum:"100000" doc:"What each weighs, in kilograms. Left out it is as the model has it."`
		Face         string  `query:"face" enum:"front,rear" default:"front" doc:"The face they are mounted on, with shallow."`
		Shallow      bool    `query:"shallow" doc:"Each takes one face of its units alone, so it goes behind another shallow one."`
		Bays         int64   `query:"bays" minimum:"0" maximum:"24" doc:"How many of them share their units side by side, as the nodes of a chassis do. Left out it is as the model has it, or 1."`
		Manufacturer string  `query:"manufacturer" maxLength:"255"`
		Model        string  `query:"model" maxLength:"255" doc:"A model that devices are recorded with, for what is left out."`
		Device       []int64 `query:"device" maxItems:"100" doc:"Devices on record that a place is looked for, in place of count and height_u: each is as high as it is."`
		Room         int64   `query:"room" minimum:"0" doc:"Only the racks of this room."`
		Rack         int64   `query:"rack" minimum:"0" doc:"Only this rack."`
		Spread       bool    `query:"spread" doc:"Into as few racks as it takes, and not all into one. They are in one room, unless any_room is given."`
		PerRack      int64   `query:"per_rack" minimum:"0" maximum:"500" doc:"With spread: at most so many into one rack; 0 for as many as go in."`
		AnyRoom      bool    `query:"any_room" doc:"With spread: the racks may be of several rooms."`
		TwoFeeds     bool    `query:"two_feeds" doc:"Leave out racks whose power all comes through one part of the chain of power."`
		Cool         bool    `query:"cool" doc:"Leave out racks whose warmest inlet is past the limit where it is a warning."`
		Without      []int64 `query:"without" maxItems:"100" doc:"Reservations whose units count as free: those that a place is looked for."`
		Limit        int     `query:"limit" minimum:"1" maximum:"1000" default:"24" doc:"At most so many racks that take them, and so many of those that do not."`
	}
	find := op("findSpace", http.MethodGet, "/space", viewer, "Find racks that take new devices, with the units they go into and what is left of the rack after them", "Places")
	find.Description += " Units count as taken that hold a device, that are reserved, and that a work order which is not over will fill." +
		" The racks that take the devices come in this order: those whose power holds when one side fails, before those of which that is not known and those that would be over a rating then; those not warmer than their limit; those whose limits are on record; those where the devices stand together without a gap; and of racks alike in all of that, the one with the most left of the limit it is nearest to, which tightest says. The last word has the name of the room and of the rack." +
		" The devices go into the smallest gap that takes all of them, from its lowest unit up." +
		" A rack that does not take them is refused with every reason."
	huma.Register(api, find, func(ctx context.Context, in *SpaceInput) (*struct{ Body model.SpaceAnswer }, error) {
		q := store.SpaceQuery{Count: in.Count, HeightU: in.HeightU, PowerW: in.PowerW, WeightKG: in.WeightKG, Face: in.Face, Shallow: in.Shallow, Bays: in.Bays,
			Manufacturer: in.Manufacturer, Model: in.Model, Devices: in.Device, RoomID: in.Room, RackID: in.Rack, Spread: in.Spread, AnyRoom: in.AnyRoom,
			TwoFeeds: in.TwoFeeds, Cool: in.Cool, Without: in.Without, Limit: in.Limit}
		if in.Spread {
			q.PerRack = in.PerRack
		}
		v, err := s.store.FindSpace(ctx, q)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &struct{ Body model.SpaceAnswer }{Body: *v}, nil
	})

	type DrawInput struct {
		Manufacturer string `query:"manufacturer" maxLength:"255"`
		Model        string `query:"model" minLength:"1" maxLength:"255" required:"true"`
	}
	type DrawOutput struct {
		Body struct {
			Draw *model.ModelDraw `json:"draw" doc:"Null when nothing is known of the model."`
		}
	}
	draw := op("getModelDraw", http.MethodGet, "/device-models/draw", viewer, "The most that one device of a model draws: what was measured here in the last 30 days, or what it may draw", "Devices")
	draw.Description += " From the readings of its devices, or else as entered for the model or as the library has its power supplies."
	huma.Register(api, draw, func(ctx context.Context, in *DrawInput) (*DrawOutput, error) {
		v, err := s.store.ModelDraw(ctx, s.store.Read(), in.Manufacturer, in.Model)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		out := &DrawOutput{}
		out.Body.Draw = v
		return out, nil
	})
}
