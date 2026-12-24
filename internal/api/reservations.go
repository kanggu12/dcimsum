package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/importer"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// The units of racks that are reserved for something that is to come.

const typeJSON = "application/json"

// bothFaces turns on full_depth of a reservation where the request left it out: a default in the schema would be filled
// in over a false that was sent (switchesOn).
func bothFaces(raw []byte, in *model.RackReservationInput) {
	var keys map[string]json.RawMessage
	if json.Unmarshal(raw, &keys) != nil {
		return
	}
	if _, ok := keys["full_depth"]; !ok {
		in.FullDepth = true
	}
}

// ReservationFilters are what the list of reservations is narrowed by, the same for the list and for its file.
type ReservationFilters struct {
	Room int64  `query:"room" minimum:"0" doc:"Only those in this room."`
	Rack int64  `query:"rack" minimum:"0" doc:"Only those in this rack."`
	Mine bool   `query:"mine" doc:"Only those the user who asks made."`
	Over bool   `query:"over" doc:"Only those whose day has passed."`
	Q    string `query:"q" maxLength:"200" doc:"Words that are each in what it is for, whom for, the devices' names or model, the note, the rack or the room."`
}

func (f *ReservationFilters) filter(ctx context.Context) store.ReservationFilter {
	out := store.ReservationFilter{RoomID: f.Room, RackID: f.Rack, Over: f.Over, Q: f.Q}
	if f.Mine {
		out.UserID = principal(ctx).UserID
	}
	return out
}

func (s *Server) registerReservations(api huma.API) {
	const tag = "Reservations"

	type ListInput struct {
		ReservationFilters
		Limit  int `query:"limit" minimum:"1" maximum:"5000" default:"5000"`
		Offset int `query:"offset" minimum:"0"`
	}
	huma.Register(api, op("listRackReservations", http.MethodGet, "/rack-reservations", viewer, "List the units of racks that are reserved for something: those whose day comes first at the top", tag),
		func(ctx context.Context, in *ListInput) (*List[model.RackReservation], error) {
			v, err := s.store.ListRackReservations(ctx, s.store.Read(), in.filter(ctx))
			return pageOf(s, ctx, v, err, in.Limit, in.Offset)
		})

	type ExportInput struct {
		ReservationFilters
		Format string `query:"format" enum:"csv,xlsx,json" default:"csv"`
	}
	ex := fileOp(op("exportRackReservations", http.MethodGet, "/rack-reservations/export", viewer, "Write the reservations a filter finds as a file", tag, "Transfer"), typeCSV, typeXLSX, typeJSON)
	ex.Description += " As json it is a dcimsum file with the reservations alone, which an import takes back."
	huma.Register(api, ex, func(ctx context.Context, in *ExportInput) (*FileOutput, error) {
		q := s.store.Read()
		list, err := s.store.ListRackReservations(ctx, q, in.filter(ctx))
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		sites, err := s.store.SiteNames(ctx, q)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		var b bytes.Buffer
		if err := importer.WriteReservations(&b, in.Format, list, sites, time.Now()); err != nil {
			return nil, s.fail(ctx, err)
		}
		kind := map[string]string{"csv": typeCSV, "xlsx": typeXLSX, "json": typeJSON}[in.Format]
		return &FileOutput{ContentType: kind, ContentDisposition: `attachment; filename="reservations-` + time.Now().UTC().Format("2006-01-02") + "." + in.Format + `"`, Body: b.Bytes()}, nil
	})

	(&resource[model.RackReservationInput, model.RackReservation]{
		entity: "rack_reservation", noun: "RackReservation", path: "/rack-reservations", tag: tag,
		get: s.store.GetRackReservation, remove: s.store.DeleteRackReservation,
		name: store.ReservationName, version: func(v *model.RackReservation) int64 { return v.Version },
		read: viewer, del: operator,
	}).register(s, api)

	type CreateOne struct {
		Body    model.RackReservationInput
		RawBody []byte
	}
	create := op("createRackReservation", http.MethodPost, "/rack-reservations", operator, "Reserve units of a rack", tag)
	create.DefaultStatus = http.StatusCreated
	create.Description += " From then on they count as taken in the search for a place, and what is to come draws and weighs counts toward what is left of the rack. The devices of the user who reserved them go into them without being asked, and take them out of the reservation; the last one ends it. A device of anyone else is refused (reserved, with whose they are), unless force is given with it."
	huma.Register(api, create, func(ctx context.Context, in *CreateOne) (*One[model.RackReservation], error) {
		bothFaces(in.RawBody, &in.Body)
		var out *model.RackReservation
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			id, err := s.store.CreateRackReservation(ctx, tx, &in.Body, false)
			if err != nil {
				return nil, err
			}
			if out, err = s.store.GetRackReservation(ctx, store.Seen(tx), id); err != nil {
				return nil, err
			}
			return &edit{Action: "create", Entity: "rack_reservation", ID: id, Summary: store.ReservationName(out), After: out}, nil
		})
		if err != nil {
			return nil, err
		}
		return &One[model.RackReservation]{ETag: etag(out.Version), Body: out}, nil
	})

	type CreateMany struct {
		Body struct {
			Items []model.RackReservationInput `json:"items" minItems:"1" maxItems:"500" nullable:"false"`
		}
		RawBody []byte
	}
	many := op("createRackReservations", http.MethodPost, "/rack-reservations/batch", operator, "Reserve units in several places, all of them or none", tag)
	many.DefaultStatus = http.StatusCreated
	huma.Register(api, many, func(ctx context.Context, in *CreateMany) (*List[model.RackReservation], error) {
		var raw struct {
			Items []json.RawMessage `json:"items"`
		}
		if json.Unmarshal(in.RawBody, &raw) == nil && len(raw.Items) == len(in.Body.Items) {
			for i := range raw.Items {
				bothFaces(raw.Items[i], &in.Body.Items[i])
			}
		}
		var out []model.RackReservation
		err := s.store.Write(ctx, func(tx *sql.Tx) error {
			out = nil
			ids, err := s.store.CreateRackReservations(ctx, tx, in.Body.Items)
			if err != nil {
				return err
			}
			for _, id := range ids {
				r, err := s.store.GetRackReservation(ctx, store.Seen(tx), id)
				if err != nil {
					return err
				}
				if err := s.audit(ctx, tx, &edit{Action: "create", Entity: "rack_reservation", ID: id, Summary: store.ReservationName(r), After: r}); err != nil {
					return err
				}
				out = append(out, *r)
			}
			return nil
		})
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		s.reservationsChanged(out)
		return page(out), nil
	})

	type UpdateOne struct {
		WriteInput[model.RackReservationInput]
		RawBody []byte
	}
	huma.Register(api, op("updateRackReservation", http.MethodPut, "/rack-reservations/{id}", operator, "Replace a reservation: move it, change it or give it another day", tag),
		func(ctx context.Context, in *UpdateOne) (*One[model.RackReservation], error) {
			version, err := ifMatch(in.IfMatch)
			if err != nil {
				return nil, err
			}
			bothFaces(in.RawBody, &in.Body)
			var out *model.RackReservation
			_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
				before, err := s.store.GetRackReservation(ctx, store.Seen(tx), in.ID)
				if err != nil {
					return nil, err
				}
				if err := s.store.UpdateRackReservation(ctx, tx, in.ID, version, &in.Body); err != nil {
					return nil, err
				}
				if out, err = s.store.GetRackReservation(ctx, store.Seen(tx), in.ID); err != nil {
					return nil, err
				}
				return &edit{Action: "update", Entity: "rack_reservation", ID: in.ID, Summary: store.ReservationName(out), Before: before, After: out}, nil
			})
			if err != nil {
				return nil, err
			}
			return &One[model.RackReservation]{ETag: etag(out.Version), Body: out}, nil
		})

	// What is reserved for one thing is often in several racks: extended, or let go of, together.
	type ExtendInput struct {
		Body struct {
			Items []BulkItem `json:"items" minItems:"1" maxItems:"500" nullable:"false"`
			Until *string    `json:"until" required:"true" format:"date" doc:"The last day they are reserved for from now on, as 2027-03-31; null for no end."`
		}
	}
	huma.Register(api, op("extendRackReservations", http.MethodPost, "/rack-reservations/extend", operator, "Give reservations another day, all of them or none", tag),
		func(ctx context.Context, in *ExtendInput) (*List[model.RackReservation], error) {
			var out []model.RackReservation
			err := s.eachReservation(ctx, in.Body.Items, "extended", func(tx *sql.Tx, r *model.RackReservation) error {
				to := r.RackReservationInput
				to.Until = in.Body.Until
				if err := s.store.UpdateRackReservation(ctx, tx, r.ID, r.Version, &to); err != nil {
					return err
				}
				now, err := s.store.GetRackReservation(ctx, store.Seen(tx), r.ID)
				if err != nil {
					return err
				}
				out = append(out, *now)
				x, y := changedFields(r, now)
				return s.audit(ctx, tx, &edit{Action: "update", Entity: "rack_reservation", ID: r.ID, Summary: store.ReservationName(now), Before: x, After: y})
			})
			if err != nil {
				return nil, err
			}
			s.reservationsChanged(out)
			return page(out), nil
		})

	type EndInput struct {
		Body struct {
			Items []BulkItem `json:"items" minItems:"1" maxItems:"500" nullable:"false"`
		}
	}
	end := op("deleteRackReservations", http.MethodPost, "/rack-reservations/delete", operator, "Let the units of reservations go, all of them or none", tag)
	end.DefaultStatus = http.StatusNoContent
	huma.Register(api, end, func(ctx context.Context, in *EndInput) (*Empty, error) {
		var gone []model.RackReservation
		err := s.eachReservation(ctx, in.Body.Items, "ended", func(tx *sql.Tx, r *model.RackReservation) error {
			gone = append(gone, *r)
			if err := s.store.DeleteRackReservation(ctx, tx, r.ID, r.Version); err != nil {
				return err
			}
			return s.audit(ctx, tx, &edit{Action: "delete", Entity: "rack_reservation", ID: r.ID, Summary: store.ReservationName(r), Before: r})
		})
		if err != nil {
			return nil, err
		}
		s.reservationsChanged(gone)
		return nil, nil
	})
}

// eachReservation changes the reservations of a list in one write, if every one is still at its version; done is the
// word for what was not done otherwise.
func (s *Server) eachReservation(ctx context.Context, list []BulkItem, done string, change func(tx *sql.Tx, r *model.RackReservation) error) error {
	items, err := oneEach(list)
	if err != nil {
		return err
	}
	err = s.store.Write(ctx, func(tx *sql.Tx) error {
		var conflicts []LayoutConflict
		var all []*model.RackReservation
		for _, it := range items {
			r, err := s.store.GetRackReservation(ctx, store.Seen(tx), it.ID)
			if err != nil {
				return err
			}
			if r.Version != it.Version {
				conflicts = append(conflicts, LayoutConflict{Entity: "rack_reservation", ID: it.ID, Current: r})
			}
			all = append(all, r)
		}
		if len(conflicts) > 0 {
			p := problem(http.StatusConflict, "version_conflict", "Someone else changed some of these reservations in the meantime. Nothing was "+done+".")
			p.Current = conflicts
			return p
		}
		for _, r := range all {
			if err := change(tx, r); err != nil {
				return err
			}
		}
		return nil
	})
	return s.fail(ctx, err)
}

// reservationsChanged tells open pages of reservations that were changed together.
func (s *Server) reservationsChanged(list []model.RackReservation) {
	ids := make([]int64, len(list))
	for i := range list {
		ids[i] = list[i].ID
	}
	s.events.ChangedAll("rack_reservation", ids)
	s.audited()
}

// comeFor stores devices that come for reservations, and ends those that all came for.
func (s *Server) comeFor(ctx context.Context, tx *sql.Tx, ids []int64, racks []*int64, store func(ctx context.Context) error) error {
	return s.store.StoreFor(ctx, tx, ids, store, func(rack int64) int64 {
		return int64(len(slices.DeleteFunc(slices.Clone(racks), func(r *int64) bool { return r == nil || *r != rack })))
	})
}
