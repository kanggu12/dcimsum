package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Checks of racks done at the racks: a person goes through a rack with a phone from its top unit
// to its bottom and marks each device on record as there as recorded, missing, or different, and
// adds what is there and not on record. What a check found is settled from the drift page.

// CheckList is a page of checks, with what all the checks asked for have left to settle.
type CheckList struct {
	Body struct {
		Items []model.RackCheck `json:"items" nullable:"false"`
		Total int64             `json:"total"`
		Open  int64             `json:"open" doc:"What all the checks asked for found that is not as recorded and is not settled yet, of every page."`
	}
}

// CheckListInput narrows the list of checks.
type CheckListInput struct {
	Rack      int64  `query:"rack" minimum:"0" doc:"Only the checks of this rack."`
	Device    int64  `query:"device" minimum:"0" doc:"Only the checks that found something of this device that is not as recorded; with unsettled only those where that is not settled yet."`
	State     string `query:"state" enum:"open,done," doc:"open: being done; done: ended; empty for both."`
	Found     bool   `query:"found" doc:"Only those that found something not as recorded."`
	Unsettled bool   `query:"unsettled" doc:"Only those with a finding not settled yet."`
	Limit     int    `query:"limit" minimum:"1" maximum:"500" default:"50"`
	Offset    int    `query:"offset" minimum:"0"`
}

// CheckStart is the rack a check is begun at.
type CheckStart struct {
	RackID int64 `json:"rack_id" minimum:"1"`
}

// CheckStarted is a check begun, or the one being done that the caller joined (200, joined).
type CheckStarted struct {
	Status int
	ETag   string `header:"ETag"`
	Body   *model.RackCheck
}

// CheckPath names a check.
type CheckPath struct {
	ID int64 `path:"id" minimum:"1"`
}

// CheckMarkInput marks a device of the rack.
type CheckMarkInput struct {
	CheckPath
	Device  int64  `path:"device" minimum:"1"`
	IfMatch string `header:"If-Match" doc:"The version of the device's mark as it was read, to mark it again; left out for a device not marked yet. A device marked already is marked again only with it: the answer to the second of two people is version_conflict, with the first one's mark in current."`
	Body    model.CheckMark
}

// CheckItemPath names a mark of a check.
type CheckItemPath struct {
	CheckPath
	Item int64 `path:"item" minimum:"1"`
}

// CheckEnd is how a check is ended.
type CheckEnd struct {
	Rest string `json:"rest,omitempty" enum:"as_recorded,leave," doc:"as_recorded marks the devices not marked yet as there as recorded. leave ends it with them not marked: the check is partial, keeps how many in unmarked, and does not count as the rack checked. Left out, a check with devices not marked is not ended: the answer is unmarked, with them in current."`
}

// CheckSettle is how a finding was settled.
type CheckSettle struct {
	How      string `json:"how" enum:"serial,added,left" doc:"serial: the serial read from the label goes into the device's record (different); added: the device was added to the records, device_id (added); left: nothing is changed from here (any)."`
	DeviceID *int64 `json:"device_id,omitempty" minimum:"1" doc:"added: the device that was added to the records for it."`
}

func (s *Server) registerChecks(api huma.API) {
	huma.Register(api, op("listRackChecks", http.MethodGet, "/rack-checks", viewer, "List checks of racks done at the racks, with what each found", "Checks"),
		func(ctx context.Context, in *CheckListInput) (*CheckList, error) {
			f := store.CheckFilter{RackID: in.Rack, DeviceID: in.Device, State: in.State, Found: in.Found, Unsettled: in.Unsettled, Limit: in.Limit, Offset: in.Offset}
			items, total, err := s.store.ListChecks(ctx, s.store.Read(), f)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			open, err := s.store.OpenFindings(ctx, s.store.Read(), f)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			out := &CheckList{}
			out.Body.Items, out.Body.Total, out.Body.Open = items, total, open
			return out, nil
		})

	type RackCheckedInput struct {
		Rack int64 `query:"rack" minimum:"0" doc:"Only this rack."`
	}
	huma.Register(api, op("listRacksChecked", http.MethodGet, "/rack-checks/racks", viewer, "When each rack was last checked at the rack", "Checks"),
		func(ctx context.Context, in *RackCheckedInput) (*List[model.RackChecked], error) {
			items, err := s.store.RacksChecked(ctx, s.store.Read(), in.Rack, s.rackCheckDays())
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &List[model.RackChecked]{Body: Page[model.RackChecked]{Items: items, Total: int64(len(items))}}, nil
		})

	huma.Register(api, op("getRackCheck", http.MethodGet, "/rack-checks/{id}", viewer, "Get a check with every mark and the devices still to mark", "Checks"),
		func(ctx context.Context, in *CheckPath) (*One[model.RackCheck], error) {
			c, err := s.store.GetCheck(ctx, s.store.Read(), in.ID)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &One[model.RackCheck]{ETag: etag(c.Version), Body: c}, nil
		})

	start := op("startRackCheck", http.MethodPost, "/rack-checks", operator, "Begin a check of a rack, or join the one being done", "Checks")
	start.DefaultStatus = http.StatusCreated
	start.Description += " A rack has one check at a time: a second person at the rack joins it, and the answer is 200 with it."
	huma.Register(api, start, func(ctx context.Context, in *CreateInput[CheckStart]) (*CheckStarted, error) {
		var c *model.RackCheck
		var joined bool
		err := s.store.Write(ctx, func(tx *sql.Tx) error {
			id, j, err := s.store.StartCheck(ctx, tx, in.Body.RackID, principal(ctx).Actor())
			if err != nil {
				return err
			}
			joined = j
			if c, err = s.store.GetCheck(ctx, store.Seen(tx), id); err != nil {
				return err
			}
			// Joining one changes nothing, and is not in the log.
			if joined {
				return nil
			}
			return s.audit(ctx, tx, &edit{Action: "start", Entity: "rack_check", ID: id, Summary: c.RackName, After: map[string]any{"rack_id": c.RackID}})
		})
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		status := http.StatusCreated
		if joined {
			status = http.StatusOK
		} else {
			s.checkChanged(c.ID, c.RackID)
		}
		return &CheckStarted{Status: status, ETag: etag(c.Version), Body: c}, nil
	})

	mark := op("markRackCheck", http.MethodPut, "/rack-checks/{id}/marks/{device}", operator, "Mark a device of the rack in a check", "Checks")
	mark.Description += " different takes the serial read from the label, a note or a photo (added to the device through /photos first)."
	huma.Register(api, mark, func(ctx context.Context, in *CheckMarkInput) (*One[model.RackCheckItem], error) {
		var version int64
		if strings.TrimSpace(in.IfMatch) != "" {
			v, err := ifMatch(in.IfMatch)
			if err != nil {
				return nil, err
			}
			version = v
		}
		var out *model.RackCheckItem
		var rack int64
		_, err := s.checkChange(ctx, func(tx *sql.Tx) (*edit, error) {
			var err error
			if out, err = s.store.MarkDevice(ctx, tx, in.ID, in.Device, version, &in.Body, principal(ctx).Actor()); err != nil {
				return nil, err
			}
			c, err := s.store.GetCheck(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			rack = c.RackID
			return &edit{Action: "mark", Entity: "rack_check", ID: in.ID, Summary: c.RackName + ": " + out.Name + " " + words(out.Verdict), After: out}, nil
		})
		if err != nil {
			return nil, err
		}
		s.events.Changed("rack", rack)
		return &One[model.RackCheckItem]{ETag: etag(out.Version), Body: out}, nil
	})

	found := op("addRackCheckFound", http.MethodPost, "/rack-checks/{id}/found", operator, "Add a device a check found that is not on record", "Checks")
	found.DefaultStatus = http.StatusCreated
	type FoundInput struct {
		CheckPath
		Body model.CheckFound
	}
	huma.Register(api, found, func(ctx context.Context, in *FoundInput) (*One[model.RackCheckItem], error) {
		var out *model.RackCheckItem
		_, err := s.checkChange(ctx, func(tx *sql.Tx) (*edit, error) {
			var err error
			if out, err = s.store.AddFound(ctx, tx, in.ID, &in.Body, principal(ctx).Actor()); err != nil {
				return nil, err
			}
			c, err := s.store.GetCheck(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			return &edit{Action: "found", Entity: "rack_check", ID: in.ID, Summary: c.RackName + ": " + placeWords(out) + " not on record", After: out}, nil
		})
		if err != nil {
			return nil, err
		}
		return &One[model.RackCheckItem]{ETag: etag(out.Version), Body: out}, nil
	})

	unmark := op("deleteRackCheckItem", http.MethodDelete, "/rack-checks/{id}/items/{item}", operator, "Take a mark of a check back while it is being done", "Checks")
	unmark.DefaultStatus = http.StatusNoContent
	type UnmarkInput struct {
		CheckItemPath
		IfMatch string `header:"If-Match" doc:"The version of the mark as it was read. Required."`
	}
	huma.Register(api, unmark, func(ctx context.Context, in *UnmarkInput) (*Empty, error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		_, err = s.checkChange(ctx, func(tx *sql.Tx) (*edit, error) {
			c, err := s.store.GetCheck(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			var was *model.RackCheckItem
			for i := range c.Items {
				if c.Items[i].ID == in.Item {
					was = &c.Items[i]
				}
			}
			if was == nil {
				return nil, store.ErrNotFound
			}
			if err := s.store.DeleteCheckItem(ctx, tx, in.ID, in.Item, version); err != nil {
				return nil, err
			}
			return &edit{Action: "unmark", Entity: "rack_check", ID: in.ID, Summary: c.RackName + ": " + placeWords(was), Before: was}, nil
		})
		return nil, err
	})

	end := op("endRackCheck", http.MethodPost, "/rack-checks/{id}/end", operator, "End a check, keeping who, when and what was found", "Checks")
	end.Description += " Racks not checked in time (health.rack_check_days) are looked at again at once."
	type EndInput struct {
		CheckPath
		Body *CheckEnd
	}
	huma.Register(api, end, func(ctx context.Context, in *EndInput) (*One[model.RackCheck], error) {
		rest := ""
		if in.Body != nil {
			rest = in.Body.Rest
		}
		var out *model.RackCheck
		var issues bool
		_, err := s.checkChange(ctx, func(tx *sql.Tx) (*edit, error) {
			err := s.store.EndCheck(ctx, tx, in.ID, rest, principal(ctx).Actor())
			var u *store.UnmarkedError
			if errors.As(err, &u) {
				p := problem(http.StatusConflict, "unmarked", fmt.Sprintf("%s. Mark them, or end it with rest as_recorded or leave.", strings.ToUpper(u.Error()[:1])+u.Error()[1:]))
				p.Current = u.Devices
				return nil, p
			}
			if err != nil {
				return nil, err
			}
			if out, err = s.store.GetCheck(ctx, store.Seen(tx), in.ID); err != nil {
				return nil, err
			}
			// The rack was checked now: a fault of it for a check that was due is over.
			if issues, err = s.store.RecheckOverdue(ctx, tx, s.rackCheckDays()); err != nil {
				return nil, err
			}
			return &edit{Action: "end", Entity: "rack_check", ID: in.ID, Summary: out.RackName + ": " + foundWords(out), After: map[string]any{
				"as_recorded": out.AsRecorded, "missing": out.Missing, "different": out.Different, "added": out.Added, "unmarked": out.Unmarked}}, nil
		})
		if err != nil {
			return nil, err
		}
		s.events.Changed("rack", out.RackID)
		if issues {
			s.events.ChangedAll("issue", nil)
		}
		return &One[model.RackCheck]{ETag: etag(out.Version), Body: out}, nil
	})

	drop := op("deleteRackCheck", http.MethodDelete, "/rack-checks/{id}", operator, "Delete a check that is being done, with its marks", "Checks")
	drop.DefaultStatus = http.StatusNoContent
	drop.Description += " One that was ended is the record of what was found, and stays."
	huma.Register(api, drop, func(ctx context.Context, in *DeleteInput) (*Empty, error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		_, err = s.checkChange(ctx, func(tx *sql.Tx) (*edit, error) {
			before, err := s.store.GetCheck(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			if err := s.store.DeleteCheck(ctx, tx, in.ID, version); err != nil {
				return nil, err
			}
			return &edit{Action: "delete", Entity: "rack_check", ID: in.ID, Summary: before.RackName, Before: before}, nil
		})
		return nil, err
	})

	settle := op("settleRackCheckItem", http.MethodPost, "/rack-checks/{id}/items/{item}/settle", operator, "Settle a finding of an ended check", "Checks")
	settle.Description += " serial puts the serial read from the label into the device's record, as an edit of the device with its own entry in the audit log."
	type SettleInput struct {
		CheckItemPath
		IfMatch string `header:"If-Match" doc:"The version of the finding as it was read. Required."`
		Body    CheckSettle
	}
	huma.Register(api, settle, func(ctx context.Context, in *SettleInput) (*One[model.RackCheckItem], error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		var out *model.RackCheckItem
		var made []*edit
		err = s.store.Write(ctx, func(tx *sql.Tx) error {
			made = nil
			c, err := s.store.GetCheck(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return err
			}
			if err := s.store.SettleItem(ctx, tx, in.ID, in.Item, version, in.Body.How, in.Body.DeviceID, principal(ctx).Actor()); err != nil {
				return err
			}
			if out, err = s.store.GetCheckItem(ctx, store.Seen(tx), in.ID, in.Item); err != nil {
				return err
			}
			if in.Body.How == "serial" {
				// The serial goes into the record as an edit of the device would put it there.
				e, err := s.takeSerial(ctx, tx, *out.DeviceID, out.Serial)
				if err != nil {
					return err
				}
				if e != nil {
					made = append(made, e)
				}
			}
			made = append(made, &edit{Action: "settle", Entity: "rack_check", ID: in.ID, Summary: c.RackName + ": " + placeWords(out) + " " + in.Body.How, After: out})
			for _, e := range made {
				if err := s.audit(ctx, tx, e); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return nil, s.fail(ctx, workProblem(err))
		}
		for _, e := range made {
			s.events.Changed(e.Entity, e.ID)
		}
		s.audited()
		return &One[model.RackCheckItem]{ETag: etag(out.Version), Body: out}, nil
	})
}

// checkChange is change for a check, with a check that was ended as closed.
func (s *Server) checkChange(ctx context.Context, fn func(tx *sql.Tx) (*edit, error)) (*edit, error) {
	return s.workChange(ctx, fn)
}

// checkChanged tells open pages of a check and its rack.
func (s *Server) checkChanged(id, rack int64) {
	s.events.Changed("rack_check", id)
	s.events.Changed("rack", rack)
}

// rackCheckDays are the days a rack may go without a check before that is a fault of it; 0 is off.
func (s *Server) rackCheckDays() int {
	return s.settings.Int("health.rack_check_days", 0)
}

// recheckRacks looks at every rack against the days of the setting, as after a change of it.
func (s *Server) recheckRacks(ctx context.Context) error {
	var changed bool
	err := s.store.Write(ctx, func(tx *sql.Tx) error {
		var err error
		changed, err = s.store.RecheckOverdue(ctx, tx, s.rackCheckDays())
		return err
	})
	if changed {
		s.events.ChangedAll("issue", nil)
		s.events.ChangedAll("rack", nil)
	}
	return err
}

// takeSerial puts a serial read at the rack into a device's record, and gives the audit entry of
// that edit; none when the record has it already.
func (s *Server) takeSerial(ctx context.Context, tx *sql.Tx, device int64, serial string) (*edit, error) {
	d, err := s.store.GetStoredDevice(ctx, store.Seen(tx), device)
	if err != nil {
		return nil, err
	}
	if d.RecordedSerial == serial {
		return nil, nil
	}
	in := d.DeviceInput
	in.RecordedSerial = serial
	if err := s.store.UpdateDevice(ctx, tx, device, d.Version, &in, false); err != nil {
		return nil, err
	}
	return &edit{Action: "update", Entity: "device", ID: device, Summary: d.Name,
		Before: map[string]any{"recorded_serial": d.RecordedSerial}, After: map[string]any{"recorded_serial": serial}}, nil
}

// words is a verdict in words, for the audit log.
func words(verdict string) string { return strings.ReplaceAll(verdict, "_", " ") }

// placeWords names a mark: its device, or where one not on record is.
func placeWords(i *model.RackCheckItem) string {
	if i.Name != "" {
		return i.Name
	}
	if i.PositionU != nil {
		return fmt.Sprintf("U%d", *i.PositionU)
	}
	return "a device in no unit"
}

// foundWords is what a check found, for the audit log.
func foundWords(c *model.RackCheck) string {
	var words string
	switch {
	case c.Missing+c.Different+c.Added > 0:
		words = fmt.Sprintf("%d missing, %d different, %d not on record", c.Missing, c.Different, c.Added)
	case c.Unmarked > 0:
		// What it did not look at is not said to be as recorded.
		words = "nothing found"
	default:
		words = "all as recorded"
	}
	if c.Unmarked > 0 {
		words += fmt.Sprintf("; partial, %d not checked", c.Unmarked)
	}
	return words
}
