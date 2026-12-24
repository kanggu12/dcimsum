package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/elevation"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// DeviceMove is a device and its new place.
type DeviceMove struct {
	ID        int64  `json:"id" minimum:"1"`
	Version   int64  `json:"version" minimum:"1" doc:"The version the move is made from."`
	RackID    *int64 `json:"rack_id" required:"false" minimum:"1" doc:"The rack it goes to; null or left out takes it out of its rack."`
	PositionU *int64 `json:"position_u" required:"false" minimum:"1" maximum:"100" doc:"The lowest unit it takes there; null or left out for in the rack without a unit."`
	Face      string `json:"face,omitempty" enum:"front,rear" doc:"Left out, it stays."`
	Bays      int64  `json:"bays,omitempty" minimum:"1" maximum:"24" doc:"Left out, it stays."`
	Bay       int64  `json:"bay,omitempty" minimum:"1" maximum:"24" doc:"Left out, it stays."`
}

// maxBatchBytes is the largest list of new devices taken in one request: 500 with their notes
// and tags can be past the 1 MiB other requests are held to.
const maxBatchBytes = 8 << 20

// registerRacks declares what is done with racks as a whole, beside their plain reads and writes.
func (s *Server) registerRacks(api huma.API) {
	s.registerMove(api)
	s.registerBatch(api)
	s.registerCopyRack(api)
	s.registerAddRacks(api)

	huma.Register(api, op("listRackUplinks", http.MethodGet, "/racks/{id}/uplinks", viewer,
		"List the ports in a rack that are joined to something outside it, by a recorded cable or by what LLDP saw", "Places"),
		func(ctx context.Context, in *IDInput) (*List[model.RackUplink], error) {
			q := s.store.Read()
			if _, err := s.store.GetRack(ctx, q, in.ID); err != nil {
				return nil, s.fail(ctx, err)
			}
			v, err := s.store.RackUplinks(ctx, q, in.ID)
			return listOf(s, ctx, v, err)
		})

	type ImageInput struct {
		ID   int64  `path:"id" minimum:"1"`
		Face string `query:"face" enum:"both,front,rear" default:"both"`
		Lang string `query:"lang" enum:"en,ko" default:"en" doc:"The language of the drawing's own words."`
		Name bool   `query:"name" default:"true" doc:"Whether the rack's name and room stand over the drawing."`
	}
	type ImageOutput struct {
		ContentType string `header:"Content-Type"`
		Policy      string `header:"Content-Security-Policy"`
		Body        []byte
	}
	huma.Register(api, op("getRackImage", http.MethodGet, "/racks/{id}/image", viewer, "A drawing of a rack and its devices, as SVG", "Places"),
		func(ctx context.Context, in *ImageInput) (*ImageOutput, error) {
			q := s.store.Read()
			r, err := s.store.GetRack(ctx, q, in.ID)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			devices, _, err := s.store.ListDevices(ctx, q, store.DeviceFilter{RackID: in.ID})
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			roles, err := s.store.ListRoles(ctx, q)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			kept, err := s.store.ListRackReservations(ctx, q, store.ReservationFilter{RackID: in.ID})
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			colours := map[int64]string{}
			for _, v := range roles {
				colours[v.ID] = v.Color
			}
			return &ImageOutput{ContentType: "image/svg+xml; charset=utf-8", Policy: drawingPolicy,
				Body: elevation.SVG(r, devices, elevation.Options{Face: in.Face, Lang: in.Lang, NoName: !in.Name, Colours: colours, Kept: kept})}, nil
		})

	huma.Register(api, op("listDeviceModels", http.MethodGet, "/device-models", viewer,
		"List the models devices are recorded with, the most used first, and how they are mounted", "Devices"),
		func(ctx context.Context, _ *struct{}) (*List[model.DeviceModel], error) {
			v, err := s.store.DeviceModels(ctx, s.store.Read())
			return listOf(s, ctx, v, err)
		})

	huma.Register(api, op("getPDULoad", http.MethodGet, "/devices/{id}/pdu", viewer,
		"What is plugged into a PDU's outlets, and what that draws against what the PDU can give", "Devices"),
		func(ctx context.Context, in *IDInput) (*struct{ Body model.PDULoad }, error) {
			v, err := s.store.PDULoad(ctx, s.store.Read(), in.ID)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			// Whether its page offers to switch an outlet (ops.go).
			v.SwitchCode, v.SwitchWhy = model.SwitchNotCollecting, "this server does not collect"
			if sw, ok := s.collect.(switcher); ok {
				if d, err := s.store.GetDevice(ctx, s.store.Read(), in.ID); err == nil {
					v.SwitchCode, v.SwitchWhy = sw.CanSwitch(ctx, d)
					v.Switchable = v.SwitchCode == ""
				}
			}
			return &struct{ Body model.PDULoad }{Body: *v}, nil
		})
}

// registerMove declares the move of many devices at once: the drag of one or several in a rack,
// sending them to another rack, mounting those in no rack, and taking any of it back, which is a
// move to where they were. All of them move or none does.
func (s *Server) registerMove(api huma.API) {
	type MoveInput struct {
		Body struct {
			Items []DeviceMove `json:"items" minItems:"1" maxItems:"500" nullable:"false"`
			Force bool         `json:"force,omitempty" doc:"Move them even where they overlap another device, both are kept and shown overlapping, or where units are reserved for something else."`
			// Reservations are what the devices come for.
			Reservations []int64 `json:"reservations,omitempty" maxItems:"100" nullable:"false" doc:"The reservations of units that the devices come for: they take their units out of them, and the last device ends each."`
		}
	}
	huma.Register(api, op("moveDevices", http.MethodPost, "/devices/move", operator, "Move devices to other units or another rack, all of them or none", "Devices"),
		func(ctx context.Context, in *MoveInput) (*List[model.Device], error) {
			items := in.Body.Items
			seen := map[int64]bool{}
			ids := make([]int64, len(items))
			for i, it := range items {
				// A device has one place: named twice, the list says two things about it.
				if seen[it.ID] {
					return nil, fieldProblem("items["+itoa(i)+"].id", "invalid", "Device "+itoa(int(it.ID))+" is in the list twice.")
				}
				seen[it.ID], ids[i] = true, it.ID
			}
			var out []model.Device
			err := s.store.Write(ctx, func(tx *sql.Tx) error {
				var conflicts []LayoutConflict
				var before []*model.Device
				moves := make([]store.Move, len(items))
				for i, it := range items {
					d, err := s.store.GetDevice(ctx, tx, it.ID)
					if err != nil {
						return err
					}
					if d.Version != it.Version {
						conflicts = append(conflicts, LayoutConflict{Entity: "device", ID: it.ID, Current: d})
						continue
					}
					before = append(before, d)
					m := store.Move{ID: it.ID, Version: it.Version, RackID: it.RackID, PositionU: it.PositionU, Face: d.Face, Bays: d.Bays, Bay: d.Bay}
					if it.Face != "" {
						m.Face = it.Face
					}
					if it.Bays != 0 {
						m.Bays = it.Bays
					}
					if it.Bay != 0 {
						m.Bay = it.Bay
					}
					moves[i] = m
				}
				if len(conflicts) > 0 {
					p := problem(http.StatusConflict, "version_conflict", "Someone else changed some of these devices in the meantime. Nothing was moved.")
					p.Current = conflicts
					return p
				}
				racks := make([]*int64, len(moves))
				for i := range moves {
					racks[i] = moves[i].RackID
				}
				if err := s.comeFor(ctx, tx, in.Body.Reservations, racks, func(ctx context.Context) error { return s.store.MoveDevices(ctx, tx, moves, in.Body.Force) }); err != nil {
					return err
				}
				var was, is []any
				for _, b := range before {
					a, err := s.store.GetDevice(ctx, tx, b.ID)
					if err != nil {
						return err
					}
					x, y := changedFields(b, a)
					was, is, out = append(was, x), append(is, y), append(out, *a)
				}
				return s.audit(ctx, tx, &edit{Action: "move", Entity: "device", ID: soleDevice(out), Summary: deviceNames(out), Before: was, After: is})
			})
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			s.events.ChangedAll("device", ids)
			s.audited()
			return page(out), nil
		})
}

// registerBatch declares the adding of many devices at once: the nodes of a row of chassis, the
// servers of a new rack. All of them are added or none is.
func (s *Server) registerBatch(api huma.API) {
	type BatchInput struct {
		Body struct {
			Items []model.DeviceInput `json:"items" minItems:"1" maxItems:"500" nullable:"false"`
			Force bool                `json:"force,omitempty" doc:"Mount them even where they overlap another device, or each other, or where units are reserved for something else."`
			// Reservations are what the devices come for.
			Reservations []int64 `json:"reservations,omitempty" maxItems:"100" nullable:"false" doc:"The reservations of units that the devices come for: they take their units out of them, and the last device ends each."`
		}
		RawBody []byte
	}
	create := op("createDevices", http.MethodPost, "/devices/batch", operator, "Create many devices at once, all of them or none", "Devices")
	create.DefaultStatus = http.StatusCreated
	takesUpTo(&create, maxBatchBytes)
	huma.Register(api, create, func(ctx context.Context, in *BatchInput) (*List[model.Device], error) {
		// Each device's own JSON, for the switches that are on unless it says otherwise.
		var raw struct {
			Items []json.RawMessage `json:"items"`
		}
		if json.NewDecoder(bytes.NewReader(in.RawBody)).Decode(&raw) == nil && len(raw.Items) == len(in.Body.Items) {
			for i := range raw.Items {
				switchesOn(raw.Items[i], &in.Body.Items[i])
			}
		}
		var out []model.Device
		var ids []int64
		err := s.store.Write(ctx, func(tx *sql.Tx) error {
			out = nil
			racks := make([]*int64, len(in.Body.Items))
			for i := range in.Body.Items {
				racks[i] = in.Body.Items[i].RackID
			}
			err := s.comeFor(ctx, tx, in.Body.Reservations, racks, func(ctx context.Context) (err error) {
				ids, err = s.store.CreateDevices(ctx, tx, in.Body.Items, in.Body.Force)
				return err
			})
			if err != nil {
				return err
			}
			for _, id := range ids {
				d, err := s.store.GetDevice(ctx, tx, id)
				if err != nil {
					return err
				}
				// An entry for each, as for a device added alone: its history starts there.
				if err := s.audit(ctx, tx, &edit{Action: "create", Entity: "device", ID: id, Summary: d.Name, After: d}); err != nil {
					return err
				}
				out = append(out, *d)
			}
			return nil
		})
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		s.events.ChangedAll("device", ids)
		s.audited()
		return page(out), nil
	})
}

// registerAddRacks declares the adding of racks without a place: the list of racks and the command
// line add them so, and the plan is where they are moved.
func (s *Server) registerAddRacks(api huma.API) {
	type AddInput struct {
		ID   int64 `path:"id" minimum:"1"`
		Body struct {
			Names   []string `json:"names" minItems:"1" maxItems:"50" nullable:"false" doc:"The names of the racks, each of 1 to 100 characters."`
			WidthMM int64    `json:"width_mm,omitempty" minimum:"100" maximum:"3000" doc:"As wide as the room's last rack when left out."`
			DepthMM int64    `json:"depth_mm,omitempty" minimum:"100" maximum:"3000" doc:"As deep as the room's last rack when left out."`
			HeightU int64    `json:"height_u,omitempty" minimum:"1" maximum:"100" doc:"As high as the room's last rack when left out."`
			Status  string   `json:"status,omitempty" enum:"active,planned,staged,offline,decommissioning,failed" default:"active"`
		}
	}
	add := op("addRacks", http.MethodPost, "/rooms/{id}/racks", operator, "Add racks to the nearest free places beside a room's last rack, all of them or none", "Places")
	add.DefaultStatus = http.StatusCreated
	huma.Register(api, add, func(ctx context.Context, in *AddInput) (*List[model.Rack], error) {
		for i, name := range in.Body.Names {
			if n := utf8.RuneCountInString(name); n < 1 || n > 100 {
				return nil, fieldProblem("names["+itoa(i)+"]", "invalid", "A rack's name has 1 to 100 characters.")
			}
		}
		var out []model.Rack
		var ids []int64
		err := s.store.Write(ctx, func(tx *sql.Tx) (err error) {
			b := &in.Body
			if ids, err = s.store.AddRacks(ctx, tx, in.ID, b.Names, store.RackShape{WidthMM: b.WidthMM, DepthMM: b.DepthMM, HeightU: b.HeightU, Status: b.Status}); err != nil {
				return err
			}
			for _, id := range ids {
				r, err := s.store.GetRack(ctx, tx, id)
				if err != nil {
					return err
				}
				// An entry for each, as for a rack added alone: its history starts there.
				if err := s.audit(ctx, tx, &edit{Action: "create", Entity: "rack", ID: id, Summary: r.Name, After: r}); err != nil {
					return err
				}
				out = append(out, *r)
			}
			return nil
		})
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		s.events.ChangedAll("rack", ids)
		s.audited()
		return page(out), nil
	})
}

// registerCopyRack declares the copy of a rack.
func (s *Server) registerCopyRack(api huma.API) {
	type CopyItem struct {
		ID   int64  `json:"id" minimum:"1" doc:"A device in the rack."`
		Name string `json:"name" minLength:"1" maxLength:"100" doc:"The name of its copy."`
	}
	type CopyInput struct {
		ID   int64 `path:"id" minimum:"1"`
		Body struct {
			Name    string     `json:"name" minLength:"1" maxLength:"100" doc:"The new rack's name."`
			Devices []CopyItem `json:"devices,omitempty" maxItems:"500" nullable:"false" doc:"The devices to copy with it, into the same units. A copy is planned and has no address, serial, asset tag or hostname."`
		}
	}
	type CopyOutput struct {
		ETag string `header:"ETag"`
		Body struct {
			Rack    model.Rack `json:"rack"`
			Devices []int64    `json:"devices" nullable:"false" doc:"The ids of the copies, in the order they were named."`
		}
	}
	cp := op("copyRack", http.MethodPost, "/racks/{id}/copy", operator, "Copy a rack, with the devices named, to the nearest free place in its room", "Places")
	cp.DefaultStatus = http.StatusCreated
	huma.Register(api, cp, func(ctx context.Context, in *CopyInput) (*CopyOutput, error) {
		devices := make([]store.DeviceCopy, len(in.Body.Devices))
		for i, d := range in.Body.Devices {
			devices[i] = store.DeviceCopy{ID: d.ID, Name: d.Name}
		}
		var out CopyOutput
		err := s.store.Write(ctx, func(tx *sql.Tx) error {
			id, made, err := s.store.CopyRack(ctx, tx, in.ID, in.Body.Name, devices)
			if err != nil {
				return err
			}
			r, err := s.store.GetRack(ctx, tx, id)
			if err != nil {
				return err
			}
			if err := s.audit(ctx, tx, &edit{Action: "create", Entity: "rack", ID: id, Summary: r.Name, After: r}); err != nil {
				return err
			}
			for _, did := range made {
				d, err := s.store.GetDevice(ctx, tx, did)
				if err != nil {
					return err
				}
				if err := s.audit(ctx, tx, &edit{Action: "create", Entity: "device", ID: did, Summary: d.Name, After: d}); err != nil {
					return err
				}
			}
			out.ETag, out.Body.Rack, out.Body.Devices = etag(r.Version), *r, nonNil(made)
			return nil
		})
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		s.events.Changed("rack", out.Body.Rack.ID)
		if len(out.Body.Devices) > 0 {
			s.events.ChangedAll("device", out.Body.Devices)
		}
		s.audited()
		return &out, nil
	})
}
