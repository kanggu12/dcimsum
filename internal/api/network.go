package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

func (s *Server) registerNetwork(api huma.API) {
	type CablesInput struct {
		DeviceID int64  `query:"device_id" minimum:"0" doc:"Only the cables of this device."`
		RackID   int64  `query:"rack_id" minimum:"0" doc:"Only the cables of the devices in this rack."`
		RoomID   int64  `query:"room_id" minimum:"0" doc:"Only the cables of the devices in this room."`
		Kind     string `query:"kind" enum:",copper,fiber,dac,aoc,infiniband,power,other" doc:"Only cables of this kind."`
		ID       int64  `query:"id" minimum:"0" doc:"Only this cable."`
		Open     bool   `query:"open" doc:"Only cables whose other end is not on record."`
		Q        string `query:"q" maxLength:"200"`
		Limit    int    `query:"limit" minimum:"0" maximum:"10000" default:"1000"`
		Offset   int    `query:"offset" minimum:"0"`
	}
	huma.Register(api, op("listCables", http.MethodGet, "/cables", viewer, "List cables", "Network"),
		func(ctx context.Context, in *CablesInput) (*List[model.Cable], error) {
			items, total, err := s.store.ListCables(ctx, s.store.Read(), store.CableFilter{DeviceID: in.DeviceID, RackID: in.RackID, RoomID: in.RoomID, Kind: in.Kind, ID: in.ID, Open: in.Open, Q: in.Q, Limit: in.Limit, Offset: in.Offset})
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &List[model.Cable]{Body: Page[model.Cable]{Items: nonNil(items), Total: total}}, nil
		})
	(&resource[model.CableInput, model.Cable]{
		entity: "cable", noun: "Cable", path: "/cables", tag: "Network",
		get: s.store.GetCable, create: s.store.CreateCable, update: s.store.UpdateCable, remove: s.store.DeleteCable,
		name: func(v *model.Cable) string {
			return v.EndNames(":")
		},
		version: func(v *model.Cable) int64 { return v.Version },
		read:    viewer, write: operator, del: operator,
	}).register(s, api)

	huma.Register(api, op("listPrefixes", http.MethodGet, "/prefixes", viewer, "List networks with how much of each is used", "Network"),
		func(ctx context.Context, _ *struct{}) (*List[model.Prefix], error) {
			v, err := s.store.ListPrefixes(ctx, s.store.Read())
			return listOf(s, ctx, v, err)
		})
	(&resource[model.PrefixInput, model.Prefix]{
		entity: "prefix", noun: "Prefix", path: "/prefixes", tag: "Network",
		get: s.store.GetPrefix, create: s.store.CreatePrefix, update: s.store.UpdatePrefix, remove: s.store.DeletePrefix,
		name: func(v *model.Prefix) string { return v.CIDR }, version: func(v *model.Prefix) int64 { return v.Version },
		read: viewer, write: operator, del: operator,
	}).register(s, api)

	type AddressesInput struct {
		ID        int64  `path:"id" minimum:"1"`
		Q         string `query:"q" maxLength:"200" doc:"Only addresses that contain this, or whose device, interface or reservation does."`
		Conflicts bool   `query:"conflicts" doc:"Only addresses that more than one thing claims."`
		Limit     int    `query:"limit" minimum:"0" maximum:"10000" default:"1000"`
		Offset    int    `query:"offset" minimum:"0"`
	}
	type AddressesOutput struct {
		Body struct {
			Prefix model.Prefix       `json:"prefix"`
			Items  []store.AddressUse `json:"items" nullable:"false"`
			// Total counts the addresses that match, of which items is one page.
			Total int `json:"total"`
			// Conflicts counts the addresses of the whole network that more than one thing claims.
			Conflicts int `json:"conflicts"`
			// FirstFree is the address to offer for something new: the lowest one nothing has,
			// outside the DHCP range. Empty when the network is full.
			FirstFree string `json:"first_free"`
		}
	}
	huma.Register(api, op("listPrefixAddresses", http.MethodGet, "/prefixes/{id}/addresses", viewer, "The addresses in a network that something has, who has each, and the first free one", "Network"),
		func(ctx context.Context, in *AddressesInput) (*AddressesOutput, error) {
			q := s.store.Read()
			p, err := s.store.GetPrefix(ctx, q, in.ID)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			all, err := store.AddressesInUse(ctx, q)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			used, err := store.UsedAddresses(ctx, q)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			found := store.AddressesIn(p, all, in.Q, in.Conflicts)
			out := &AddressesOutput{}
			out.Body.Prefix = *p
			out.Body.Total = len(found)
			out.Body.Conflicts = int(p.Conflicts)
			out.Body.FirstFree = store.FirstFree(p, used)
			from := min(in.Offset, len(found))
			to := len(found)
			if in.Limit > 0 {
				to = min(from+in.Limit, len(found))
			}
			out.Body.Items = nonNil(found[from:to])
			return out, nil
		})

	type ReservationsInput struct {
		Outside bool `query:"outside" doc:"Only the reservations that are in no recorded network, which no network's addresses show."`
	}
	huma.Register(api, op("listReservations", http.MethodGet, "/reservations", viewer, "List reserved addresses", "Network"),
		func(ctx context.Context, in *ReservationsInput) (*List[model.IPReservation], error) {
			v, err := s.store.ListReservations(ctx, s.store.Read())
			if err != nil || !in.Outside {
				return listOf(s, ctx, v, err)
			}
			prefixes, err := s.store.ListPrefixes(ctx, s.store.Read())
			return listOf(s, ctx, store.Outside(prefixes, v), err)
		})
	(&resource[model.IPReservationInput, model.IPReservation]{
		entity: "reservation", noun: "Reservation", path: "/reservations", tag: "Network",
		get: s.store.GetReservation, create: s.store.CreateReservation, update: s.store.UpdateReservation, remove: s.store.DeleteReservation,
		name: func(v *model.IPReservation) string { return v.Address }, version: func(v *model.IPReservation) int64 { return v.Version },
		read: viewer, write: operator, del: operator,
	}).register(s, api)
}
