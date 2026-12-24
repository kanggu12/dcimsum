package api

import (
	"context"
	"database/sql"
	"net/http"
	"net/url"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/plandraw"
	"github.com/kanggu12/dcimsum/internal/store"
)

// registerPlanDraw declares the plan of a room as a picture.
func (s *Server) registerPlanDraw(api huma.API) {
	type DrawInput struct {
		ID    int64    `path:"id" minimum:"1"`
		Paint string   `query:"paint" enum:"health,status,role,team,power,weight,temp,drift,fill,cluster" default:"health" doc:"What the racks are painted by: the health, status, role, team, power, weight, inlet temperature or drift of their devices, the units used, or what the clusters say of them."`
		Lang  string   `query:"lang" enum:"en,ko" default:"en" doc:"The language of the legend."`
		Hide  []string `query:"hide" enum:"racks,walls,units,trays,words,picture" doc:"What to leave out: the racks, the walls with columns, doors and ramps, the equipment, the cable trays, the areas and labels, the picture under the plan."`
	}
	type DrawOutput struct {
		ContentType        string `header:"Content-Type"`
		ContentDisposition string `header:"Content-Disposition"`
		Policy             string `header:"Content-Security-Policy"`
		Body               []byte
	}
	draw := op("drawRoomPlan", http.MethodGet, "/rooms/{id}/plan.svg", viewer, "The plan of a room as an SVG picture, with its names and legend", "Places")
	draw.Responses = map[string]*huma.Response{"200": {Description: "The picture. It needs nothing beside it: the picture under the plan is in it.",
		Content: map[string]*huma.MediaType{"image/svg+xml": {Schema: &huma.Schema{Type: huma.TypeString}}}}}
	huma.Register(api, draw, func(ctx context.Context, in *DrawInput) (*DrawOutput, error) {
		// One read, so that the picture is the room at one moment.
		tx, err := s.store.Read().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		defer tx.Rollback()
		p := plandraw.Plan{Paint: in.Paint, Lang: in.Lang, Hide: in.Hide, At: s.here(time.Now())}
		if p.Room, err = s.store.GetRoom(ctx, store.Seen(tx), in.ID); err != nil {
			return nil, s.fail(ctx, err)
		}
		if p.Racks, err = s.store.ListRacks(ctx, store.Seen(tx), store.RackFilter{RoomID: in.ID}); err != nil {
			return nil, s.fail(ctx, err)
		}
		if p.Objects, err = s.store.ListRoomObjects(ctx, store.Seen(tx), in.ID); err != nil {
			return nil, s.fail(ctx, err)
		}
		if p.Devices, _, err = s.store.ListDevices(ctx, store.Seen(tx), store.DeviceFilter{RoomID: in.ID, NoFields: true}); err != nil {
			return nil, s.fail(ctx, err)
		}
		if p.Kept, err = s.store.ListRackReservations(ctx, store.Seen(tx), store.ReservationFilter{RoomID: in.ID}); err != nil {
			return nil, s.fail(ctx, err)
		}
		limits, err := store.Limits(ctx, tx)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		p.Heat = plandraw.Heat{Warm: limits.InletWarning, Hot: limits.InletCritical}
		if p.Roles, err = s.store.ListRoles(ctx, store.Seen(tx)); err != nil {
			return nil, s.fail(ctx, err)
		}
		if in.Paint == "team" {
			teams, err := s.store.ListTeams(ctx, store.Seen(tx))
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			p.Roles = make([]model.DeviceRole, len(teams))
			for i, t := range teams {
				p.Roles[i].ID, p.Roles[i].Name = t.ID, t.Name
			}
		}
		if p.Room.Picture != nil {
			if p.Picture, _, err = s.store.RoomPictureFile(ctx, tx, in.ID); err != nil {
				return nil, s.fail(ctx, err)
			}
		}
		return &DrawOutput{
			ContentType: "image/svg+xml",
			// A name of other letters than the Latin ones is written as RFC 8187 has it.
			ContentDisposition: "inline; filename*=UTF-8''" + url.PathEscape(plandraw.FileName(p.Room.Name)) + ".svg",
			Policy:             drawingPolicy,
			Body:               plandraw.Draw(p),
		}, nil
	})
}

// here is a time in the installation's own zone, as times are shown.
func (s *Server) here(t time.Time) time.Time {
	if zone, err := time.LoadLocation(s.settings.String("install.timezone")); err == nil {
		return t.In(zone)
	}
	return t.UTC()
}
