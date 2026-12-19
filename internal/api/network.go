package api

import (
	"context"
	"net/http"
	"net/netip"
	"sort"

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
		Q        string `query:"q" maxLength:"200"`
		Limit    int    `query:"limit" minimum:"0" maximum:"10000" default:"1000"`
		Offset   int    `query:"offset" minimum:"0"`
	}
	huma.Register(api, op("listCables", http.MethodGet, "/cables", viewer, "List cables", "Network"),
		func(ctx context.Context, in *CablesInput) (*List[model.Cable], error) {
			items, total, err := s.store.ListCables(ctx, s.store.Read(), store.CableFilter{DeviceID: in.DeviceID, RackID: in.RackID, RoomID: in.RoomID, Kind: in.Kind, Q: in.Q, Limit: in.Limit, Offset: in.Offset})
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &List[model.Cable]{Body: Page[model.Cable]{Items: nonNil(items), Total: total}}, nil
		})
	(&resource[model.CableInput, model.Cable]{
		entity: "cable", noun: "Cable", path: "/cables", tag: "Network",
		get: s.store.GetCable, create: s.store.CreateCable, update: s.store.UpdateCable, remove: s.store.DeleteCable,
		name: func(v *model.Cable) string {
			return v.A.DeviceName + ":" + v.A.Port + " - " + v.B.DeviceName + ":" + v.B.Port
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

	type AddressesOutput struct {
		Body struct {
			Prefix model.Prefix       `json:"prefix"`
			Items  []store.AddressUse `json:"items" nullable:"false"`
			// Conflicts counts addresses that more than one thing has.
			Conflicts int `json:"conflicts"`
		}
	}
	huma.Register(api, op("listPrefixAddresses", http.MethodGet, "/prefixes/{id}/addresses", viewer, "Every address in a network that something has, and who has it", "Network"),
		func(ctx context.Context, in *IDInput) (*AddressesOutput, error) {
			q := s.store.Read()
			p, err := s.store.GetPrefix(ctx, q, in.ID)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			net, err := netip.ParsePrefix(p.CIDR)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			all, err := store.AddressesInUse(ctx, q)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			out := &AddressesOutput{}
			out.Body.Prefix = *p
			out.Body.Items = []store.AddressUse{}
			for a, uses := range all {
				addr, err := netip.ParseAddr(a)
				if err != nil || !net.Contains(addr) {
					continue
				}
				out.Body.Items = append(out.Body.Items, store.AddressUse{Address: a, Uses: uses})
				if conflicting(uses) {
					out.Body.Conflicts++
				}
			}
			// In address order, not text order: 10.0.0.9 comes before 10.0.0.10.
			sort.Slice(out.Body.Items, func(i, j int) bool {
				a, _ := netip.ParseAddr(out.Body.Items[i].Address)
				b, _ := netip.ParseAddr(out.Body.Items[j].Address)
				return a.Less(b)
			})
			return out, nil
		})

	huma.Register(api, op("listReservations", http.MethodGet, "/reservations", viewer, "List reserved addresses", "Network"),
		func(ctx context.Context, _ *struct{}) (*List[model.IPReservation], error) {
			v, err := s.store.ListReservations(ctx, s.store.Read())
			return listOf(s, ctx, v, err)
		})
	(&resource[model.IPReservationInput, model.IPReservation]{
		entity: "reservation", noun: "Reservation", path: "/reservations", tag: "Network",
		get: s.store.GetReservation, create: s.store.CreateReservation, update: s.store.UpdateReservation, remove: s.store.DeleteReservation,
		name: func(v *model.IPReservation) string { return v.Address }, version: func(v *model.IPReservation) int64 { return v.Version },
		read: viewer, write: operator, del: operator,
	}).register(s, api)
}

// conflicting tells whether an address's uses clash: two devices, or a device and a
// reservation for something else. One device that has it as host_ip and was also seen with it
// is one use, not a clash.
func conflicting(uses []store.AddressUser) bool {
	devices := map[int64]bool{}
	reserved := 0
	for _, u := range uses {
		if u.Kind == "reserved" {
			reserved++
			if u.DeviceID != 0 {
				devices[u.DeviceID] = true
			}
			continue
		}
		devices[u.DeviceID] = true
	}
	return len(devices) > 1 || reserved > 1
}
