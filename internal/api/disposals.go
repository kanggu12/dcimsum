package api

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/hwparts"
	"github.com/kanggu12/dcimsum/internal/importer"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Devices that leave, and the parts that a device is made of.

// DisposalFilters are the filters of a list of disposals.
type DisposalFilters struct {
	State  string `query:"state" enum:"open,done," doc:"open: planned, and still here; done: those that have left."`
	Room   int64  `query:"room" minimum:"0" doc:"Only devices that stood in this room."`
	Device int64  `query:"device" minimum:"0" doc:"Only the records of this device."`
	From   string `query:"from" pattern:"^[0-9]{4}-[0-9]{2}-[0-9]{2}$" doc:"Only those that left on this day or after it, as 2027-03-31."`
	To     string `query:"to" pattern:"^[0-9]{4}-[0-9]{2}-[0-9]{2}$" doc:"Only those that left on this day or before it."`
	Q      string `query:"q" maxLength:"200" doc:"Text found in what the device was, in who got it, in the number of a paper, in the note or in the model or serial number of a disk."`
}

func (f *DisposalFilters) filter() store.DisposalFilter {
	return store.DisposalFilter{State: f.State, RoomID: f.Room, DeviceID: f.Device, From: f.From, To: f.To, Q: f.Q}
}

func (s *Server) registerDisposals(api huma.API) {
	const tag = "Disposals"

	type PartsOutput struct {
		Body struct {
			Parts []hwparts.Part `json:"parts" nullable:"false"`
		}
	}
	po := op("getDeviceParts", http.MethodGet, "/devices/{id}/parts", viewer, "List the parts of a device with their serial numbers, those that are not well first", "Devices")
	po.Description += " From what collection saw over SSH, the BMC and SNMP; a part that two of them tell of is there once."
	huma.Register(api, po, func(ctx context.Context, in *IDInput) (*PartsOutput, error) {
		q := s.store.Read()
		if _, err := s.store.GetDevice(ctx, q, in.ID); err != nil {
			return nil, s.fail(ctx, err)
		}
		list, err := s.store.DeviceParts(ctx, q, in.ID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		out := &PartsOutput{}
		out.Body.Parts = nonNil(list)
		return out, nil
	})

	type DisposalsInput struct {
		DisposalFilters
		Limit  int `query:"limit" minimum:"1" maximum:"5000" default:"500"`
		Offset int `query:"offset" minimum:"0"`
	}
	list := op("listDisposals", http.MethodGet, "/disposals", viewer, "List the devices that are to leave and those that have left", tag)
	list.Description += " Those that are to leave come first, by their day; then those that have left, the last first. The disks are counted here, and listed by getDisposal."
	huma.Register(api, list, func(ctx context.Context, in *DisposalsInput) (*List[model.Disposal], error) {
		v, err := s.store.ListDisposals(ctx, s.store.Read(), in.filter())
		return pageOf(s, ctx, v, err, in.Limit, in.Offset)
	})

	type ExportInput struct {
		DisposalFilters
		Rows   string `query:"rows" enum:"devices,disks" default:"devices" doc:"One row for each device, or one for each of their disks with what was done with it."`
		Format string `query:"format" enum:"csv,xlsx" default:"csv"`
	}
	huma.Register(api, fileOp(op("exportDisposals", http.MethodGet, "/disposals/export", viewer, "Write the disposals a filter finds as a spreadsheet", tag, "Transfer"), typeCSV, typeXLSX),
		func(ctx context.Context, in *ExportInput) (*FileOutput, error) {
			q := s.store.Read()
			v, err := s.store.ListDisposals(ctx, q, in.filter())
			if err == nil && in.Rows == "disks" {
				err = store.FillDisks(ctx, q, v)
			}
			var b bytes.Buffer
			if err == nil {
				err = importer.WriteDisposals(&b, in.Format, in.Rows == "disks", v)
			}
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			kind := map[string]string{"csv": typeCSV, "xlsx": typeXLSX}[in.Format]
			name := map[string]string{"devices": "disposals", "disks": "disposed-disks"}[in.Rows]
			return &FileOutput{ContentType: kind, ContentDisposition: `attachment; filename="` + name + "-" + time.Now().UTC().Format("2006-01-02") + "." + in.Format + `"`, Body: b.Bytes()}, nil
		})

	(&resource[model.DisposalInput, model.Disposal]{
		entity: "disposal", noun: "Disposal", path: "/disposals", tag: tag,
		get: s.store.GetDisposal, create: s.store.CreateDisposal, update: s.store.UpdateDisposal, remove: s.store.DeleteDisposal,
		name: func(d *model.Disposal) string { return d.Name }, version: func(d *model.Disposal) int64 { return d.Version },
		read: viewer, write: operator, del: operator,
	}).register(s, api)

	type PlanInput struct {
		Body struct {
			DeviceIDs []int64 `json:"device_ids" minItems:"1" maxItems:"1000" nullable:"false"`
			model.DisposalFate
		}
	}
	many := op("createDisposals", http.MethodPost, "/disposals/batch", operator, "Write down that many devices are to leave, all of them or none", tag)
	many.DefaultStatus = http.StatusCreated
	many.Description += " What each of them is and its disks are taken from the device."
	huma.Register(api, many, func(ctx context.Context, in *PlanInput) (*List[model.Disposal], error) {
		var out []model.Disposal
		err := s.store.Write(ctx, func(tx *sql.Tx) error {
			out = nil
			var there []store.Ref
			for _, id := range uniq(in.Body.DeviceIDs) {
				open, err := s.store.ListDisposals(ctx, store.Seen(tx), store.DisposalFilter{State: "open", DeviceID: id})
				if err != nil {
					return err
				}
				if len(open) > 0 {
					// All of those that are to leave already are told at once.
					there = append(there, store.Ref{Entity: "disposal", ID: open[0].ID, Name: open[0].Name})
					continue
				}
				d, err := s.addDisposal(ctx, tx, &model.DisposalInput{DeviceID: &id, DisposalFate: in.Body.DisposalFate})
				if err != nil {
					return err
				}
				out = append(out, *d)
			}
			if len(there) > 0 {
				return &store.InUseError{Detail: "some of the devices are to leave already", Blockers: there}
			}
			return nil
		})
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		s.disposalsChanged(out)
		return page(out), nil
	})

	type FinishDisposalsInput struct {
		Body struct {
			Items    []BulkItem `json:"items" minItems:"1" maxItems:"1000" nullable:"false"`
			DoneOn   string     `json:"done_on,omitempty" format:"date" doc:"The day they left, as 2027-03-31; today when it is left out."`
			DoneBy   string     `json:"done_by,omitempty" maxLength:"200" doc:"Who handed them over; what is in a record stays when this is empty."`
			Receiver string     `json:"receiver,omitempty" maxLength:"200" doc:"Who got them; what is in a record stays when this is empty."`
			Document string     `json:"document,omitempty" maxLength:"200" doc:"The number of the paper they gave for them; what is in a record stays when this is empty."`
			// A device that has left is no longer in its rack: its record there ends with it.
			KeepDevices bool `json:"keep_devices,omitempty" doc:"Leave the devices on record. Without this they are deleted, and the disposals stay."`
			WithCables  bool `json:"with_cables,omitempty" doc:"Delete the devices' cables too; without this nothing is done when one of them has cables."`
		}
	}
	finish := op("finishDisposals", http.MethodPost, "/disposals/finish", operator, "Say that devices have left, and take them off the record, all of them or none", tag)
	huma.Register(api, finish, func(ctx context.Context, in *FinishDisposalsInput) (*List[model.Disposal], error) {
		items, err := oneEach(in.Body.Items)
		if err != nil {
			return nil, err
		}
		var out []model.Disposal
		var gone []model.Device
		err = s.store.Write(ctx, func(tx *sql.Tx) error {
			out, gone = nil, nil
			var conflicts []LayoutConflict
			var cables []store.Ref
			var had []*model.Disposal
			for _, it := range items {
				d, err := s.store.GetDisposal(ctx, store.Seen(tx), it.ID)
				if err != nil {
					return err
				}
				if d.Version != it.Version {
					conflicts = append(conflicts, LayoutConflict{Entity: "disposal", ID: it.ID, Current: d})
					continue
				}
				had = append(had, d)
				if d.DeviceID == nil || in.Body.KeepDevices || in.Body.WithCables {
					continue
				}
				c, err := s.store.DeviceCables(ctx, tx, *d.DeviceID)
				if err != nil {
					return err
				}
				cables = append(cables, c...)
			}
			if len(conflicts) > 0 {
				p := problem(http.StatusConflict, "version_conflict", "Someone else changed some of these disposals in the meantime. Nothing was done.")
				p.Current = conflicts
				return p
			}
			if cables = uniq(cables); len(cables) > 0 {
				return &store.InUseError{Detail: "the devices have cables; delete them with them, or first", Blockers: cables}
			}
			for _, d := range had {
				after := d.DisposalInput
				after.DoneOn = &in.Body.DoneOn
				if in.Body.DoneOn == "" {
					day, err := s.store.DayIn(ctx, tx)
					if err != nil {
						return err
					}
					after.DoneOn = &day
				}
				for at, v := range map[*string]string{&after.DoneBy: in.Body.DoneBy, &after.Receiver: in.Body.Receiver, &after.Document: in.Body.Document} {
					if v != "" {
						*at = v
					}
				}
				// Its disks stay as they are. A record without any, as of a device that was not collected from yet when it was
				// written down, gets those that were seen since: what was collected goes with the device.
				after.Disks = nil
				if d.DiskCount == 0 && len(d.Unlisted) > 0 {
					after.Disks = &d.Unlisted
				}
				if err := s.store.UpdateDisposal(ctx, tx, d.ID, d.Version, &after); err != nil {
					return err
				}
				if d.DeviceID != nil && !in.Body.KeepDevices {
					dev, err := s.store.GetDevice(ctx, store.Seen(tx), *d.DeviceID)
					if err != nil {
						return err
					}
					if err := s.store.DeleteDevice(ctx, tx, dev.ID, dev.Version, true); err != nil {
						return err
					}
					gone = append(gone, *dev)
				}
				now, err := s.store.GetDisposal(ctx, store.Seen(tx), d.ID)
				if err != nil {
					return err
				}
				if err := s.audit(ctx, tx, &edit{Action: "finish", Entity: "disposal", ID: d.ID, Summary: now.Name, Before: d, After: now}); err != nil {
					return err
				}
				out = append(out, *now)
			}
			if len(gone) == 0 {
				return nil
			}
			before := make([]any, len(gone))
			for i := range gone {
				before[i] = gone[i]
			}
			return s.audit(ctx, tx, &edit{Action: "delete", Entity: "device", ID: soleDevice(gone), Summary: deviceNames(gone), Before: before})
		})
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		if len(gone) > 0 {
			s.events.ChangedAll("device", idsOf(gone))
		}
		s.disposalsChanged(out)
		return page(out), nil
	})
}

// addDisposal writes down one disposal and its line of the audit log.
func (s *Server) addDisposal(ctx context.Context, tx *sql.Tx, in *model.DisposalInput) (*model.Disposal, error) {
	id, err := s.store.CreateDisposal(ctx, tx, in)
	if err != nil {
		return nil, err
	}
	d, err := s.store.GetDisposal(ctx, store.Seen(tx), id)
	if err != nil {
		return nil, err
	}
	return d, s.audit(ctx, tx, &edit{Action: "create", Entity: "disposal", ID: id, Summary: d.Name, After: d})
}

func (s *Server) disposalsChanged(list []model.Disposal) {
	ids := make([]int64, len(list))
	for i := range list {
		ids[i] = list[i].ID
	}
	s.events.ChangedAll("disposal", ids)
	s.audited()
}
