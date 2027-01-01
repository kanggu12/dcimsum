package api

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/importer"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// ReliabilityInput is what a report of the reliability is asked for.
type ReliabilityInput struct {
	Month  string `query:"month" pattern:"^[0-9]{4}-(0[1-9]|1[0-2])$" doc:"A month, as 2027-01, or the last of some."`
	Months int    `query:"months" minimum:"1" maximum:"12" default:"1" doc:"How many months up to it."`
	Days   int    `query:"days" minimum:"1" maximum:"366" doc:"The last days up to now, in place of a month; 30 when neither is given."`
	Site   int64  `query:"site" minimum:"0" doc:"Only the devices of this site."`
	Room   int64  `query:"room" minimum:"0" doc:"Only those of this room."`
	Team   int64  `query:"team" minimum:"0" doc:"Only those of this team."`
	Kind   string `query:"kind" enum:"server,switch,storage,pdu,patch_panel,ups,cooling,sensor,other" doc:"Only devices of this kind."`
	Level  string `query:"level" enum:"critical,all" default:"critical" doc:"Which issues are counted: those that were critical at any time, or all."`
}

// reliabilityRules are what the settings say that is counted.
func (s *Server) reliabilityRules() model.ReliabilityRules {
	target, err := strconv.ParseFloat(s.settings.String("reliability.target"), 64)
	if err != nil || target <= 0 || target >= 100 {
		target = 99.9
	}
	return model.ReliabilityRules{Target: target, Measure: s.settings.String("reliability.measure"), Hours: s.settings.String("reliability.hours"),
		WorkDays: s.settings.String("reliability.work_days"), WorkFrom: s.settings.String("reliability.work_from"), WorkTo: s.settings.String("reliability.work_to"),
		BriefMinutes: int64(s.settings.Int("reliability.brief_min", 5)), Planned: s.settings.Bool("reliability.planned")}
}

// reliability is a report with the time and the place that are asked for. whole has every device and outage in it, and not
// only the worst.
func (s *Server) reliability(ctx context.Context, in *ReliabilityInput, whole bool) (*model.Reliability, error) {
	now := time.Now().In(s.zone())
	f := store.ReliabilityFilter{SiteID: in.Site, RoomID: in.Room, TeamID: in.Team, Kind: in.Kind, All: in.Level == "all", Whole: whole}
	switch {
	case in.Month != "" && in.Days != 0:
		return nil, fieldProblem("days", "invalid", "Give a month or a number of days, not both.")
	case in.Month != "":
		t, err := time.Parse("2006-01", in.Month)
		if err != nil {
			return nil, fieldProblem("month", "invalid", "A month is written as 2027-03.")
		}
		f.From = time.Date(t.Year(), t.Month()-time.Month(in.Months-1), 1, 0, 0, 0, 0, now.Location())
		f.To = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, now.Location())
		if time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, now.Location()).After(now) {
			return nil, fieldProblem("month", "invalid", "That month has not begun.")
		}
		if in.Months == 1 {
			f.Month = in.Month
		}
	case in.Months > 1:
		return nil, fieldProblem("months", "invalid", "Give the last of the months too.")
	default:
		days := in.Days
		if days == 0 {
			days = 30
		}
		// Whole days by the calendar, today among them.
		f.From = time.Date(now.Year(), now.Month(), now.Day()-days+1, 0, 0, 0, 0, now.Location())
		f.To = time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location())
	}
	// The same for everybody who asks within a minute while nothing is written: of ten thousand devices it takes half a second.
	r, err := s.dependable.same(ctx, s.store, fmt.Sprintf("%+v %t", *in, whole), time.Minute, func(ctx context.Context) (*model.Reliability, error) {
		return s.store.Reliability(ctx, s.store.Read(), f, s.reliabilityRules(), now)
	})
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	return r, nil
}

// registerReliability declares how dependable the devices were, and what they are to be.
func (s *Server) registerReliability(api huma.API) {
	const tag = "Reliability"
	type ReportOutput struct{ Body *model.Reliability }
	get := op("getReliability", http.MethodGet, "/reliability", viewer, "How dependable the devices were: availability against its target, MTTR, MTTA, MTBF, and what was down for longest", tag)
	get.Description += " A device counts for the time that it was watched, without quiet times and without the time that it was turned off on purpose. " +
		"What is left out is said beside it. The numbers are those of the devices that were there at the time, also of those that are deleted since."
	huma.Register(api, get, func(ctx context.Context, in *ReliabilityInput) (*ReportOutput, error) {
		r, err := s.reliability(ctx, in, false)
		if err != nil {
			return nil, err
		}
		return &ReportOutput{r}, nil
	})

	type ExportInput struct {
		ReliabilityInput
		Sheet  string `query:"sheet" enum:"places,months,devices,outages" doc:"What has a row: each place, each of the twelve months, each device that was down or had an issue, or each time that one was down, the longest first. Left out, a workbook has all four on sheets of their own, and a CSV file the places."`
		Format string `query:"format" enum:"csv,xlsx" default:"csv"`
	}
	ex := fileOp(op("exportReliability", http.MethodGet, "/reliability/export", viewer, "Write how dependable the devices were as a spreadsheet", tag, "Transfer"), typeCSV, typeXLSX)
	huma.Register(api, ex, func(ctx context.Context, in *ExportInput) (*FileOutput, error) {
		r, err := s.reliability(ctx, &in.ReliabilityInput, true)
		if err != nil {
			return nil, err
		}
		var b bytes.Buffer
		if err := importer.WriteReliability(&b, in.Format, in.Sheet, r, s.zone()); err != nil {
			return nil, s.fail(ctx, err)
		}
		name := "reliability-" + r.Month
		if r.Month == "" {
			name = "reliability-" + r.From.Time().In(s.zone()).Format(time.DateOnly) + "-to-" + r.Until.Time().In(s.zone()).Format(time.DateOnly)
		}
		if in.Sheet != "" {
			name += "-" + in.Sheet
		}
		kind := map[string]string{"csv": typeCSV, "xlsx": typeXLSX}[in.Format]
		return &FileOutput{ContentType: kind, ContentDisposition: `attachment; filename="` + name + "." + in.Format + `"`, Body: b.Bytes()}, nil
	})

	lt := op("listReliabilityTargets", http.MethodGet, "/reliability/targets", viewer, "The targets that sites, rooms and teams have of their own", tag)
	huma.Register(api, lt, func(ctx context.Context, _ *struct{}) (*List[model.ReliabilityTarget], error) {
		v, err := s.store.ListReliabilityTargets(ctx, s.store.Read())
		return listOf(s, ctx, v, err)
	})
	type TargetInput struct{ Body model.ReliabilityTargetInput }
	type Target struct {
		Target *float64 `json:"target" required:"false" doc:"The target that it has now; null when it has none of its own."`
	}
	st := op("setReliabilityTarget", http.MethodPut, "/reliability/targets", operator, "Give a site, a room or a team a target of its own, or take it away", tag)
	huma.Register(api, st, func(ctx context.Context, in *TargetInput) (*struct{ Body Target }, error) {
		var now *float64
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			kind, name, id, before, after, err := s.store.SetReliabilityTarget(ctx, tx, &in.Body)
			if err != nil {
				return nil, err
			}
			now = after
			return &edit{Action: "reliability_target", Entity: kind, ID: id, Summary: name, Before: Target{before}, After: Target{after}}, nil
		})
		if err != nil {
			return nil, err
		}
		return &struct{ Body Target }{Target{now}}, nil
	})
}
