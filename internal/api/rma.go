package api

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/hwparts"
	"github.com/kanggu12/dcimsum/internal/importer"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// RMAFilters are the filters of a list of returns.
type RMAFilters struct {
	State  string `query:"state" enum:"open,closed,late," doc:"late: those whose old part should have been sent back by now."`
	Room   int64  `query:"room" minimum:"0" doc:"Only those with something of this room."`
	Device int64  `query:"device" minimum:"0" doc:"Only those with something of this device."`
	Spare  int64  `query:"spare" minimum:"0" doc:"Only those where this spare part took the place of something."`
	Q      string `query:"q" maxLength:"200" doc:"Text found in the vendor, a number, the note, or what an item says of its device and part."`
}

func (f *RMAFilters) filter() store.RMAFilter {
	return store.RMAFilter{State: f.State, RoomID: f.Room, DeviceID: f.Device, SpareID: f.Spare, Q: f.Q}
}

func (s *Server) registerRMA(api huma.API) {
	const tag = "RMA"

	type ListInput struct {
		RMAFilters
		Limit  int `query:"limit" minimum:"1" maximum:"5000" default:"500"`
		Offset int `query:"offset" minimum:"0"`
	}
	list := op("listRmas", http.MethodGet, "/rmas", viewer, "List the parts and devices that go back to their maker", tag)
	list.Description += " The open ones come first, those with an old part to send back by its day."
	huma.Register(api, list, func(ctx context.Context, in *ListInput) (*List[model.RMA], error) {
		v, err := s.store.ListRMAs(ctx, s.store.Read(), in.filter())
		return pageOf(s, ctx, v, err, in.Limit, in.Offset)
	})

	file := func(format, name string, list []model.RMA) (*FileOutput, error) {
		var b bytes.Buffer
		if err := importer.WriteRMAs(&b, format, list); err != nil {
			return nil, err
		}
		kind := map[string]string{"csv": typeCSV, "xlsx": typeXLSX}[format]
		return &FileOutput{ContentType: kind, ContentDisposition: `attachment; filename="` + name + "-" + time.Now().UTC().Format("2006-01-02") + "." + format + `"`, Body: b.Bytes()}, nil
	}
	type ExportInput struct {
		RMAFilters
		ID     int64  `query:"id" minimum:"0" doc:"Only this return: its statement as a sheet."`
		Format string `query:"format" enum:"csv,xlsx" default:"csv"`
	}
	ex := fileOp(op("exportRmas", http.MethodGet, "/rmas/export", viewer, "Write returns as a spreadsheet, with a row for each thing that goes back", tag, "Transfer"), typeCSV, typeXLSX)
	huma.Register(api, ex, func(ctx context.Context, in *ExportInput) (*FileOutput, error) {
		name := "rma"
		v, err := s.store.ListRMAs(ctx, s.store.Read(), in.filter())
		if in.ID != 0 {
			var one *model.RMA
			if one, err = s.store.GetRMA(ctx, s.store.Read(), in.ID); err == nil {
				v, name = []model.RMA{*one}, "rma-"+strconv.FormatInt(in.ID, 10)
			}
		}
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return file(in.Format, name, v)
	})

	(&resource[model.RMAInput, model.RMA]{
		entity: "rma", noun: "Rma", path: "/rmas", tag: tag,
		get: s.store.GetRMA, remove: s.store.DeleteRMA,
		update: func(ctx context.Context, tx *sql.Tx, id, version int64, in *model.RMAInput) error {
			before, err := s.store.GetRMA(ctx, store.Seen(tx), id)
			if err != nil {
				return err
			}
			if err := s.store.UpdateRMA(ctx, tx, id, version, in); err != nil {
				return err
			}
			_, err = s.renumber(ctx, tx, before, in)
			return err
		},
		after: func(_ context.Context, before, after *model.RMA) {
			if before == nil || after == nil {
				return
			}
			for i := range after.Items {
				if came(&after.RMAInput, i) != "" {
					s.events.Changed("device", *after.Items[i].DeviceID)
				}
			}
		},
		name: func(r *model.RMA) string { return r.Name }, version: func(r *model.RMA) int64 { return r.Version },
		read: viewer, write: operator, del: operator,
	}).register(s, api)

	// moved are the spare parts that a write moved: whoever has their list open is told.
	told := func(moved []int64) {
		if len(moved) > 0 {
			s.events.ChangedAll("spare", moved)
		}
	}
	// spares moves one of the spare part of each item, out of its room into the device or back.
	spares := func(ctx context.Context, tx *sql.Tx, r *model.RMA, sign int64) ([]int64, error) {
		var moved []int64
		for _, it := range r.Items {
			if it.SpareID == nil || sign > 0 && it.SpareMoved == "put" {
				continue
			}
			move := model.SpareMove{Count: 1, Note: "RMA " + r.Name}
			if sign < 0 {
				move.DeviceID = it.DeviceID
			}
			_, e, err := s.moveSpare(ctx, tx, *it.SpareID, sign, move)
			if err != nil {
				return nil, err
			}
			if err := s.audit(ctx, tx, e); err != nil {
				return nil, err
			}
			moved = append(moved, *it.SpareID)
		}
		if len(moved) == 0 {
			return nil, nil
		}
		mark := "put"
		if sign < 0 {
			mark = "taken"
		}
		return moved, s.store.MarkSpares(ctx, tx, r.ID, mark)
	}

	type CreateInput struct {
		Body struct {
			model.RMAInput
			TakeSpares bool `json:"take_spares,omitempty" doc:"Take one of each item's spare part out of its room, into the item's device."`
		}
	}
	create := op("createRma", http.MethodPost, "/rmas", operator, "Write down that parts or devices go back to their maker", tag)
	create.DefaultStatus = http.StatusCreated
	create.Description += " What the devices are is taken from them. getDeviceParts has the parts of a device with their serial numbers."
	huma.Register(api, create, func(ctx context.Context, in *CreateInput) (*One[model.RMA], error) {
		var out *model.RMA
		var moved []int64
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			id, err := s.store.CreateRMA(ctx, tx, &in.Body.RMAInput)
			if err != nil {
				return nil, err
			}
			if out, err = s.store.GetRMA(ctx, store.Seen(tx), id); err != nil {
				return nil, err
			}
			if in.Body.TakeSpares {
				if moved, err = spares(ctx, tx, out, -1); err != nil {
					return nil, err
				}
				if out, err = s.store.GetRMA(ctx, store.Seen(tx), id); err != nil {
					return nil, err
				}
			}
			return &edit{Action: "create", Entity: "rma", ID: id, Summary: out.Name, After: out}, nil
		})
		if err != nil {
			return nil, err
		}
		told(moved)
		return &One[model.RMA]{ETag: etag(out.Version), Body: out}, nil
	})

	step := op("stepRma", http.MethodPost, "/rmas/{id}/steps", operator, "Say that a step of a return is done, with what is known from then on", tag)
	step.Description += " The steps of its kind and which comes next are in steps and next of getRma. The days themselves are changed with updateRma."
	huma.Register(api, step, func(ctx context.Context, in *WriteInput[model.RMAStep]) (*One[model.RMA], error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		var out *model.RMA
		var moved, renumbered []int64
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			before, err := s.store.GetRMA(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			if err := s.store.StepRMA(ctx, tx, in.ID, version, &in.Body); err != nil {
				return nil, err
			}
			if in.Body.Note != "" {
				if err := s.store.AddRMANote(ctx, tx, in.ID, principal(ctx).Actor(), in.Body.Note); err != nil {
					return nil, err
				}
			}
			if out, err = s.store.GetRMA(ctx, store.Seen(tx), in.ID); err != nil {
				return nil, err
			}
			if renumbered, err = s.renumber(ctx, tx, before, &out.RMAInput); err != nil {
				return nil, err
			}
			if in.Body.PutSpares && in.Body.Step == model.RMAReceived {
				if moved, err = spares(ctx, tx, out, 1); err != nil {
					return nil, err
				}
				if out, err = s.store.GetRMA(ctx, store.Seen(tx), in.ID); err != nil {
					return nil, err
				}
			}
			return &edit{Action: in.Body.Step, Entity: "rma", ID: in.ID, Summary: out.Name, Before: before, After: out}, nil
		})
		if err != nil {
			return nil, err
		}
		told(moved)
		for _, id := range renumbered {
			s.events.Changed("device", id)
		}
		return &One[model.RMA]{ETag: etag(out.Version), Body: out}, nil
	})

	type NoteInput struct {
		ID   int64 `path:"id" minimum:"1"`
		Body struct {
			Text string `json:"text" minLength:"1" maxLength:"10000"`
		}
	}
	// change of the notes gives the return as it is then.
	noted := func(ctx context.Context, id int64, action string, do func(tx *sql.Tx) error) (*One[model.RMA], error) {
		var out *model.RMA
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			if _, err := s.store.GetRMA(ctx, store.Seen(tx), id); err != nil {
				return nil, err
			}
			if err := do(tx); err != nil {
				return nil, err
			}
			var err error
			if out, err = s.store.GetRMA(ctx, store.Seen(tx), id); err != nil {
				return nil, err
			}
			return &edit{Action: action, Entity: "rma", ID: id, Summary: out.Name, After: out.Notes}, nil
		})
		if err != nil {
			return nil, err
		}
		return &One[model.RMA]{ETag: etag(out.Version), Body: out}, nil
	}
	note := op("addRmaNote", http.MethodPost, "/rmas/{id}/notes", operator, "Write something down about a return: a call, an answer", tag)
	note.DefaultStatus = http.StatusCreated
	huma.Register(api, note, func(ctx context.Context, in *NoteInput) (*One[model.RMA], error) {
		return noted(ctx, in.ID, "note", func(tx *sql.Tx) error {
			return s.store.AddRMANote(ctx, tx, in.ID, principal(ctx).Actor(), in.Body.Text)
		})
	})
	huma.Register(api, op("deleteRmaNote", http.MethodDelete, "/rmas/{id}/notes/{note}", operator, "Delete a note of a return", tag),
		func(ctx context.Context, in *struct {
			ID   int64 `path:"id" minimum:"1"`
			Note int64 `path:"note" minimum:"1"`
		}) (*One[model.RMA], error) {
			return noted(ctx, in.ID, "note_delete", func(tx *sql.Tx) error { return s.store.DeleteRMANote(ctx, tx, in.ID, in.Note) })
		})
}

// came is the number of what came for a whole device, once it is there; empty for an item that is none.
func came(r *model.RMAInput, i int) string {
	it := r.Items[i]
	if it.Part != hwparts.Device || it.DeviceID == nil || r.ReceivedOn == nil || it.NewSerial == it.Serial {
		return ""
	}
	return it.NewSerial
}

// renumber gives the record of a device the serial number of the one that came for it, where it has that of the one that went
// back, or that of what came as it was written down before. It gives the devices that it changed. Without it the statement of
// the next return, and the record of its disposal, would be of a machine that is no longer here.
func (s *Server) renumber(ctx context.Context, tx *sql.Tx, before *model.RMA, after *model.RMAInput) ([]int64, error) {
	var out []int64
	for i, it := range after.Items {
		serial := came(after, i)
		if serial == "" {
			continue
		}
		d, err := s.store.GetStoredDevice(ctx, store.Seen(tx), *it.DeviceID)
		if err != nil {
			return nil, err
		}
		old := []string{it.Serial}
		for j := range before.Items {
			if o := before.Items[j]; o.DeviceID != nil && *o.DeviceID == *it.DeviceID && came(&before.RMAInput, j) != "" {
				old = append(old, o.NewSerial)
			}
		}
		if !slices.ContainsFunc(old, func(v string) bool { return hwparts.Same(v, d.RecordedSerial) }) {
			continue
		}
		e, err := s.takeSerial(ctx, tx, d.ID, serial)
		if err != nil {
			return nil, err
		}
		if e == nil {
			continue
		}
		if err := s.audit(ctx, tx, e); err != nil {
			return nil, err
		}
		out = append(out, d.ID)
	}
	return out, nil
}
