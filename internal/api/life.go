package api

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// How long devices are kept and looked after: the days kept for each model, and the spare parts
// kept in each room. The days of a device itself are fields of the device.

// LifeFilters narrow a list of devices by the days of their lives.
type LifeFilters struct {
	WarrantyWithin int `query:"warranty_within" minimum:"0" maximum:"3650" doc:"Only devices whose warranty ends from today to this many days on; 0 for any."`
	// A month of the chart of warranties (/warranties): its column leads to its devices.
	WarrantyMonth string `query:"warranty_month" pattern:"^[0-9]{4}-(0[1-9]|1[0-2])$" doc:"Only devices whose warranty ends in this month, as 2027-03: from its first day to its last."`
	WarrantyEnded bool   `query:"warranty_ended" doc:"Only devices whose warranty has ended."`
	SupportEnded  bool   `query:"support_ended" doc:"Only devices whose model is no longer supported by its maker."`
}

// BulkLife sets the days of many devices' lives at once: the devices bought together have one
// warranty and one contract. An empty text takes the field away; a field left out stays.
type BulkLife struct {
	BoughtOn        *string `json:"bought_on,omitempty" maxLength:"10" doc:"The day they were bought, as 2027-03-31; empty takes it away."`
	WarrantyEnds    *string `json:"warranty_ends,omitempty" maxLength:"10" doc:"The last day of their warranty, as 2027-03-31; empty takes it away."`
	SupportContract *string `json:"support_contract,omitempty" maxLength:"200" doc:"The support contract they are under; empty takes it away."`
	SupportNumber   *string `json:"support_number,omitempty" maxLength:"100" doc:"The contract's number; empty takes it away."`
}

// applyLife changes the days of a device's life as a bulk edit says. A day that is not one is
// refused by the store, which checks every write of a device.
func applyLife(d *model.DeviceLife, set BulkLife) {
	if set.BoughtOn != nil {
		d.BoughtOn = set.BoughtOn
	}
	if set.WarrantyEnds != nil {
		d.WarrantyEnds = set.WarrantyEnds
	}
	if set.SupportContract != nil {
		d.SupportContract = *set.SupportContract
	}
	if set.SupportNumber != nil {
		d.SupportNumber = *set.SupportNumber
	}
}

// SparesInput narrows the list of spare parts.
type SparesInput struct {
	Room   int64  `query:"room" minimum:"0" doc:"Only the parts kept in this room."`
	Low    bool   `query:"low" doc:"Only the parts of which there are fewer than the fewest to keep."`
	Q      string `query:"q" maxLength:"200" doc:"Text found in the name, the maker, the part number, the place or the description."`
	Limit  int    `query:"limit" minimum:"1" maximum:"5000" default:"500"`
	Offset int    `query:"offset" minimum:"0"`
}

// SpareMoveInput is some parts of one kind taken out of the room or put back in.
type SpareMoveInput struct {
	ID   int64 `path:"id" minimum:"1"`
	Body model.SpareMove
}

func (s *Server) registerLife(api huma.API) {
	// What is kept of a model is changed by whoever changes devices: it is what their devices say.
	(&resource[model.DeviceModelInput, model.StoredModel]{
		entity: "device_model", noun: "DeviceModel", path: "/device-models", tag: "Devices",
		get: s.store.GetStoredModel, create: s.store.CreateStoredModel, update: s.store.UpdateStoredModel, remove: s.store.DeleteStoredModel,
		name:    func(m *model.StoredModel) string { return strings.TrimSpace(m.Manufacturer + " " + m.Model) },
		version: func(m *model.StoredModel) int64 { return m.Version },
		read:    viewer, write: operator, del: operator,
	}).register(s, api)

	huma.Register(api, op("warranties", http.MethodGet, "/warranties", viewer, "Count the devices by when their warranties end, month by month for a year", "Devices"),
		func(ctx context.Context, _ *struct{}) (*One[model.Warranties], error) {
			v, err := s.store.Warranties(ctx, s.store.Read())
			if err != nil {
				return nil, err
			}
			return &One[model.Warranties]{Body: v}, nil
		})

	huma.Register(api, op("listSpares", http.MethodGet, "/spares", viewer, "List the spare parts kept in each room, by room and name", "Spare parts"),
		func(ctx context.Context, in *SparesInput) (*List[model.Spare], error) {
			v, err := s.store.ListSpares(ctx, s.store.Read(), store.SpareFilter{RoomID: in.Room, Low: in.Low, Q: in.Q})
			return pageOf(s, ctx, v, err, in.Limit, in.Offset)
		})
	(&resource[model.SpareInput, model.Spare]{
		entity: "spare", noun: "Spare", path: "/spares", tag: "Spare parts",
		get: s.store.GetSpare, create: s.store.CreateSpare, update: s.store.UpdateSpare, remove: s.store.DeleteSpare,
		name:    func(p *model.Spare) string { return p.Name + " (" + p.RoomName + ")" },
		version: func(p *model.Spare) int64 { return p.Version },
		read:    viewer, write: operator, del: operator,
	}).register(s, api)

	type SpareMovesInput struct {
		Spare  int64 `query:"spare" minimum:"0" doc:"Only of this part."`
		Room   int64 `query:"room" minimum:"0" doc:"Only of the parts that are kept in this room."`
		Device int64 `query:"device" minimum:"0" doc:"Only into or out of this device."`
		Before int64 `query:"before" minimum:"0" doc:"Only those with an id below this, for the next page."`
		Limit  int   `query:"limit" minimum:"1" maximum:"500" default:"50"`
	}
	sm := op("listSpareMoves", http.MethodGet, "/spares/moves", viewer, "When spare parts were taken out and put back, by whom, how many and into which device, the last first", "Spare parts")
	// A viewer reads them too, as who did a step of a work order or marked a rack is no secret either:
	// the log itself, with everything everyone changed, is an operator's.
	sm.Description += " They are read from the audit log, and go back as far as it is kept."
	huma.Register(api, sm, func(ctx context.Context, in *SpareMovesInput) (*List[model.SpareMoved], error) {
		v, err := s.store.ListSpareMoves(ctx, s.store.Read(), store.SpareMovesFilter{SpareID: in.Spare, RoomID: in.Room, DeviceID: in.Device, Before: in.Before, Limit: in.Limit})
		return listOf(s, ctx, v, err)
	})

	// Taking out and putting in count from what is there when the step is saved, and not from what
	// a page showed: no If-Match, as two people who each take one have taken two.
	move := func(id, path, summary string, sign int64) {
		huma.Register(api, op(id, http.MethodPost, "/spares/{id}/"+path, operator, summary, "Spare parts"),
			func(ctx context.Context, in *SpareMoveInput) (*One[model.Spare], error) {
				var out *model.Spare
				_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
					var e *edit
					var err error
					out, e, err = s.moveSpare(ctx, tx, in.ID, sign, in.Body)
					return e, err
				})
				if err != nil {
					return nil, err
				}
				return &One[model.Spare]{ETag: etag(out.Version), Body: out}, nil
			})
	}
	move("takeSpare", "take", "Take spare parts out of their room, into a device or not", -1)
	move("putSpare", "put", "Put spare parts back into their room, out of a device or not", 1)
}

// moveSpare takes parts out of their room with a sign of -1, or puts them in with 1, and gives the part as it is then
// with its line for the audit log.
func (s *Server) moveSpare(ctx context.Context, tx *sql.Tx, id, sign int64, move model.SpareMove) (*model.Spare, *edit, error) {
	before, err := s.store.GetSpare(ctx, store.Seen(tx), id)
	if err != nil {
		return nil, nil, err
	}
	if err := s.store.MoveSpare(ctx, tx, id, sign*move.Count, move.DeviceID); err != nil {
		return nil, nil, err
	}
	out, err := s.store.GetSpare(ctx, store.Seen(tx), id)
	if err != nil {
		return nil, nil, err
	}
	// The entry says how many, to or from which device and why, beside the count
	// before and after: the history of a part is its entries.
	after := map[string]any{"quantity": out.Quantity, "count": move.Count, "note": move.Note, "part": out.Name, "room": out.RoomName}
	// The line of the log says the same in short: it named the part alone, and how many went
	// where took opening it.
	said := strconv.FormatInt(move.Count, 10) + " × " + out.Name + " (" + out.RoomName + ")"
	if move.DeviceID != nil {
		d, err := s.store.GetStoredDevice(ctx, store.Seen(tx), *move.DeviceID)
		if err != nil {
			return nil, nil, err
		}
		after["device_id"], after["device_name"] = d.ID, d.Name
		said += map[int64]string{-1: " → ", 1: " ← "}[sign] + d.Name
	}
	return out, &edit{Action: map[int64]string{-1: "take", 1: "put"}[sign], Entity: "spare", ID: id, Summary: said,
		Before: map[string]any{"quantity": before.Quantity}, After: after}, nil
}
