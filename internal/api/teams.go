package api

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/importer"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// UsageTime is the time that the use of teams is asked for.
type UsageTime struct {
	Month string `query:"month" pattern:"^[0-9]{4}-(0[1-9]|1[0-2])$" doc:"A month of the installation's time zone, as 2026-12; the one that is under way when neither this nor from is given."`
	From  int64  `query:"from" minimum:"0" doc:"The start, in milliseconds since 1970, instead of a month."`
	To    int64  `query:"to" minimum:"0" doc:"The end, in milliseconds since 1970; now when left out."`
}

// span is the start and the end, in the installation's zone.
func (s *Server) usageSpan(t *UsageTime) (from, to time.Time, err error) {
	zone, err := time.LoadLocation(s.settings.String("install.timezone"))
	if err != nil {
		zone = time.UTC
	}
	now := time.Now().In(zone)
	if t.From != 0 && t.Month == "" {
		from, to = time.UnixMilli(t.From).In(zone), now
		if t.To != 0 {
			to = time.UnixMilli(t.To).In(zone)
		}
		if !from.Before(to) || from.After(now) {
			return from, to, fieldProblem("from", "invalid", "The start has to be before the end, and not after now.")
		}
		if to.Sub(from) > maxGraphSpan {
			return from, to, fieldProblem("from", "invalid", "It covers ten years at most.")
		}
		return from, to, nil
	}
	from = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, zone)
	if t.Month != "" {
		if from, err = time.ParseInLocation("2006-01", t.Month, zone); err != nil {
			return from, to, fieldProblem("month", "invalid", "A month is written as 2026-12.")
		}
	}
	return from, from.AddDate(0, 1, 0), nil
}

// registerTeams declares the teams: who is in them, what they are given, and what their racks and devices come to.
func (s *Server) registerTeams(api huma.API) {
	const tag = "Teams"
	list := op("listTeams", http.MethodGet, "/teams", viewer, "List the teams with what they have", tag)
	list.Description += " Somebody who does not see everything gets their own teams, and those that something they see is of."
	huma.Register(api, list, func(ctx context.Context, _ *struct{}) (*List[model.Team], error) {
		v, err := s.store.ListTeams(ctx, s.store.Read())
		return listOf(s, ctx, v, err)
	})
	(&resource[model.TeamInput, model.Team]{
		entity: "team", noun: "Team", path: "/teams", tag: tag,
		get: s.store.GetTeam, create: s.store.CreateTeam, update: s.store.UpdateTeam, remove: s.store.DeleteTeam,
		name: func(v *model.Team) string { return v.Name }, version: func(v *model.Team) int64 { return v.Version },
		read: viewer, write: admin, del: admin,
	}).register(s, api)

	s.registerAssign(api, tag)

	type UsageOutput struct {
		Body struct {
			From  model.Millis      `json:"from"`
			To    model.Millis      `json:"to"`
			Items []model.TeamUsage `json:"items" nullable:"false"`
		}
	}
	use := op("listTeamUsage", http.MethodGet, "/teams/usage", viewer, "What the devices of each team drew and took over a time, to share the costs of a room by", tag)
	use.Description += " By the hours that are over. The energy is what the devices say that they draw, or what the PDUs of a rack measure when all of it is of one team."
	huma.Register(api, use, func(ctx context.Context, in *UsageTime) (*UsageOutput, error) {
		from, to, err := s.usageSpan(in)
		if err != nil {
			return nil, err
		}
		out := &UsageOutput{}
		out.Body.From, out.Body.To = millisOf(from), millisOf(to)
		if out.Body.Items, err = s.store.TeamsUsage(ctx, s.store.Read(), out.Body.From, min(out.Body.To, model.Now())); err != nil {
			return nil, s.fail(ctx, err)
		}
		return out, nil
	})

	type ExportInput struct {
		UsageTime
		Format string `query:"format" enum:"csv,xlsx" default:"csv"`
	}
	ex := fileOp(op("exportTeamUsage", http.MethodGet, "/teams/usage/export", viewer, "Write what each team drew and took as a spreadsheet", tag, "Transfer"), typeCSV, typeXLSX)
	huma.Register(api, ex, func(ctx context.Context, in *ExportInput) (*FileOutput, error) {
		from, to, err := s.usageSpan(&in.UsageTime)
		if err != nil {
			return nil, err
		}
		items, err := s.store.TeamsUsage(ctx, s.store.Read(), millisOf(from), min(millisOf(to), model.Now()))
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		var b bytes.Buffer
		if err := importer.WriteTeams(&b, in.Format, items, from.Format("2006-01-02 15:04"), to.Format("2006-01-02 15:04")); err != nil {
			return nil, s.fail(ctx, err)
		}
		kind := map[string]string{"csv": typeCSV, "xlsx": typeXLSX}[in.Format]
		return &FileOutput{ContentType: kind, ContentDisposition: `attachment; filename="teams-` + from.Format("2006-01") + "." + in.Format + `"`, Body: b.Bytes()}, nil
	})
}

// registerAssign declares giving many racks and devices to a team at once.
func (s *Server) registerAssign(api huma.API, tag string) {
	type AssignInput struct {
		Body struct {
			TeamID  int64   `json:"team_id" minimum:"0" doc:"The team; 0 takes them from the one they are of."`
			Racks   []int64 `json:"racks,omitempty" maxItems:"5000" nullable:"false" doc:"Racks, by their ids. The devices in them that have no team of their own go with them."`
			Devices []int64 `json:"devices,omitempty" maxItems:"5000" nullable:"false" doc:"Devices, by their ids, to be of the team whatever rack they are in."`
		}
	}
	type AssignOutput struct {
		Body struct {
			Racks   int `json:"racks" doc:"How many racks are of another team than before."`
			Devices int `json:"devices" doc:"How many devices are."`
		}
	}
	as := op("assignTeam", http.MethodPost, "/teams/assign", operator, "Give racks and devices to a team, all of them or none", tag)
	huma.Register(api, as, func(ctx context.Context, in *AssignInput) (*AssignOutput, error) {
		if len(in.Body.Racks)+len(in.Body.Devices) == 0 {
			return nil, fieldProblem("racks", "required", "Name the racks or the devices.")
		}
		team := zeroNil(in.Body.TeamID)
		same := func(a *int64) bool { return a == nil && team == nil || a != nil && team != nil && *a == *team }
		var racks []int64
		var devices []model.Device
		err := s.store.Write(ctx, func(tx *sql.Tx) error {
			for _, id := range in.Body.Racks {
				before, err := s.store.GetRack(ctx, store.Seen(tx), id)
				if err != nil {
					return err
				}
				if same(before.TeamID) {
					// Asked for what is so already, they may still not have the right to say so.
					if err := s.store.MayChange(ctx, tx, "racks", id); err != nil {
						return err
					}
					continue
				}
				k := before.RackInput
				k.TeamID = team
				if err := s.store.UpdateRack(ctx, tx, id, before.Version, &k); err != nil {
					return err
				}
				after, err := s.store.GetRack(ctx, store.Seen(tx), id)
				if err != nil {
					return err
				}
				racks = append(racks, id)
				if err := s.audit(ctx, tx, &edit{Action: "update", Entity: "rack", ID: id, Summary: after.Name, Before: before, After: after}); err != nil {
					return err
				}
			}
			before, err := s.store.GetDevices(ctx, store.Seen(tx), uniq(in.Body.Devices))
			if err != nil {
				return err
			}
			var changed []model.Device
			var ids []int64
			for _, d := range before {
				if same(d.TeamID) {
					if err := s.store.MayChange(ctx, tx, "devices", d.ID); err != nil {
						return err
					}
					continue
				}
				to := d.DeviceInput
				to.TeamID = team
				if err := s.store.UpdateDevice(ctx, tx, d.ID, d.Version, &to, true); err != nil {
					return err
				}
				changed, ids = append(changed, d), append(ids, d.ID)
			}
			if devices, err = s.store.GetDevices(ctx, store.Seen(tx), ids); err != nil {
				return err
			}
			var was, is []any
			for i := range devices {
				b, a := changedFields(&changed[i], &devices[i])
				was, is = append(was, b), append(is, a)
			}
			if len(devices) == 0 {
				return nil
			}
			return s.audit(ctx, tx, &edit{Action: "bulk", Entity: "device", ID: soleDevice(devices), Summary: deviceNames(devices), Before: was, After: is})
		})
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		if len(racks) > 0 {
			s.events.ChangedAll("rack", racks)
		}
		if len(devices) > 0 {
			ids := make([]int64, len(devices))
			for i, d := range devices {
				ids[i] = d.ID
			}
			s.events.ChangedAll("device", ids)
		}
		s.audited()
		out := &AssignOutput{}
		out.Body.Racks, out.Body.Devices = len(racks), len(devices)
		return out, nil
	})
}

// checkWhere makes sure of where a role is to hold: that of an admin holds everywhere.
func checkWhere(role string, everywhere bool, places []model.PlaceInput) error {
	if role == admin && (!everywhere || len(places) > 0) {
		return fieldProblem("everywhere", "invalid", "An admin is one everywhere, and is given no places.")
	}
	return nil
}
