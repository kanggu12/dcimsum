package api

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/importer"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/prose"
	"github.com/kanggu12/dcimsum/internal/store"
)

// RCAPlace is which reports are meant by what they are of.
type RCAPlace struct {
	Room   int64  `query:"room" minimum:"0" doc:"Only those with something of this room."`
	Device int64  `query:"device" minimum:"0" doc:"Only those of this device."`
	Cause  string `query:"cause" enum:"hardware,firmware,software,config,network,power,cooling,work,capacity,design,external,unknown" doc:"Only those with a cause of this kind."`
	Q      string `query:"q" maxLength:"200" doc:"Text found in the title, in what was written, in a cause or an action, or in the name of what it is of."`
}

// RCAFilters are the filters of a list of reports.
type RCAFilters struct {
	RCAPlace
	State    string `query:"state" enum:"draft,review,done,open,late" doc:"open: those that are not done; late: those with an action that should have been done by now."`
	Severity string `query:"severity" enum:"minor,major,critical"`
	Issue    int64  `query:"issue" minimum:"0" doc:"Only those that this issue belongs to."`
}

func (p *RCAPlace) filter(s *Server) store.RCAFilter {
	return store.RCAFilter{RoomID: p.Room, DeviceID: p.Device, Cause: p.Cause, Q: p.Q, Measure: s.reliabilityRules().Measure}
}

func (f *RCAFilters) filter(s *Server) store.RCAFilter {
	out := f.RCAPlace.filter(s)
	out.State, out.Severity, out.IssueID = f.State, f.Severity, f.Issue
	return out
}

// getRCA is a report as the person who asks may read it: the words of a kernel are for the operators of its devices.
func (s *Server) getRCA(ctx context.Context, q store.Querier, id int64) (*model.RCA, error) {
	r, err := s.store.GetRCA(ctx, q, id, s.reliabilityRules().Measure, true)
	if err != nil {
		return nil, err
	}
	var devices []int64
	for _, t := range r.Things {
		if t.DeviceID != nil {
			devices = append(devices, *t.DeviceID)
		}
	}
	if !s.seesPrivate(ctx, devices...) {
		r.HidePrivate()
	}
	return r, nil
}

// writtenRCA is a report within a write of it. Who may change it operates all that it is of.
func (s *Server) writtenRCA(ctx context.Context, tx *sql.Tx, id int64) (*model.RCA, error) {
	return s.store.GetRCA(ctx, store.Seen(tx), id, s.reliabilityRules().Measure, true)
}

// loggedRCA is what the audit log has of a report: what somebody wrote. Its timeline is a copy of histories, up to hundreds
// of lines of it with each entry.
func loggedRCA(r *model.RCA) any {
	v := *r
	v.Entries, v.Alike, v.Returns = nil, nil, nil
	return &v
}

// workOfAction makes an action of a report into a work order.
func (s *Server) workOfAction(ctx context.Context, tx *sql.Tx, id int64, nr int, w *model.RCAWork) (int64, error) {
	r, err := s.writtenRCA(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if nr > len(r.Actions) {
		return 0, store.ErrNotFound
	}
	a := &r.Actions[nr-1]
	if a.WorkOrderID != nil {
		return 0, &store.FieldError{Code: "invalid", Field: "new_work", Detail: "the action is a work order already"}
	}
	in := model.WorkOrderInput{Title: cmp.Or(strings.TrimSpace(w.Title), prose.Line(a.Text)), Kind: "other", State: "planned", Notes: cmp.Or(w.Notes, "RCA: "+r.Title+"\n\n"+a.Text)}
	if t := []rune(in.Title); len(t) > 200 {
		in.Title = string(t[:200])
	}
	order, err := s.store.CreateWorkOrder(ctx, tx, &in, principal(ctx).Actor())
	if err != nil {
		return 0, err
	}
	return order, s.audit(ctx, tx, &edit{Action: "create", Entity: "work_order", ID: order, Summary: in.Title, After: in})
}

func (s *Server) registerRCA(api huma.API) {
	const tag = "RCA"

	type ListInput struct {
		RCAFilters
		Limit  int `query:"limit" minimum:"1" maximum:"5000" default:"500"`
		Offset int `query:"offset" minimum:"0"`
	}
	list := op("listRcas", http.MethodGet, "/rcas", viewer, "List the root cause analyses: what went wrong, why, and what is done about it", tag)
	list.Description += " Those that are not done come first, and of each the last to begin. getRca alone has the timeline."
	huma.Register(api, list, func(ctx context.Context, in *ListInput) (*List[model.RCA], error) {
		v, err := s.store.ListRCAs(ctx, s.store.Read(), in.filter(s))
		return pageOf(s, ctx, v, err, in.Limit, in.Offset)
	})

	type ExportInput struct {
		RCAFilters
		ID     int64  `query:"id" minimum:"0" doc:"Only this one, with its timeline."`
		Sheet  string `query:"sheet" enum:"reports,causes,actions,timeline" doc:"What has a row: each report, each cause, each action, or with id each line of the timeline. Left out, a workbook has all of them on sheets of their own, and a CSV file the reports, or with id the timeline."`
		Format string `query:"format" enum:"csv,xlsx" default:"csv"`
	}
	ex := fileOp(op("exportRcas", http.MethodGet, "/rcas/export", viewer, "Write root cause analyses as a spreadsheet", tag, "Transfer"), typeCSV, typeXLSX)
	huma.Register(api, ex, func(ctx context.Context, in *ExportInput) (*FileOutput, error) {
		name := "rca"
		var v []model.RCA
		var err error
		if in.ID != 0 {
			var one *model.RCA
			if one, err = s.getRCA(ctx, s.store.Read(), in.ID); err == nil {
				v, name = []model.RCA{*one}, "rca-"+strconv.FormatInt(in.ID, 10)
			}
		} else {
			v, err = s.store.ListRCAs(ctx, s.store.Read(), in.filter(s))
		}
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		if in.Sheet == "timeline" && in.ID == 0 {
			return nil, fieldProblem("sheet", "invalid", "A timeline is of one report: say which with id.")
		}
		var b bytes.Buffer
		if err := importer.WriteRCAs(&b, in.Format, in.Sheet, v, in.ID != 0, s.zone()); err != nil {
			return nil, s.fail(ctx, err)
		}
		if in.Sheet != "" {
			name += "-" + in.Sheet
		}
		kind := map[string]string{"csv": typeCSV, "xlsx": typeXLSX}[in.Format]
		return &FileOutput{ContentType: kind, ContentDisposition: `attachment; filename="` + name + "-" + time.Now().In(s.zone()).Format(time.DateOnly) + "." + in.Format + `"`, Body: b.Bytes()}, nil
	})

	suggest := op("suggestRca", http.MethodGet, "/rcas/suggest", viewer, "What a root cause analysis of some issues begins with", tag)
	suggest.Description += " When it began and ended, what it is of, the other issues that began at about the same time and have something in common with these, " +
		"and the analyses there are of the like. Nothing is written down: that is createRca, which fills in the timeline by itself."
	huma.Register(api, suggest, func(ctx context.Context, in *struct {
		Issue []int64 `query:"issue" required:"true" minItems:"1" maxItems:"200" doc:"The issues, by their ids with commas between."`
	}) (*struct{ Body *model.RCASuggestion }, error) {
		v, err := s.store.SuggestRCA(ctx, s.store.Read(), in.Issue)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &struct{ Body *model.RCASuggestion }{v}, nil
	})

	type ActionsInput struct {
		RCAPlace
		State  string `query:"state" enum:"open,late,done" doc:"open: those that are not done; late: those of them that should be."`
		Limit  int    `query:"limit" minimum:"1" maximum:"5000" default:"500"`
		Offset int    `query:"offset" minimum:"0"`
	}
	acts := op("listRcaActions", http.MethodGet, "/rcas/actions", viewer, "List the actions of all root cause analyses: what is to be done so that it does not come again", tag)
	acts.Description += " Those to be done come first, by their day, then those that are done, the last first. stepRcaAction changes one."
	huma.Register(api, acts, func(ctx context.Context, in *ActionsInput) (*List[model.RCATask], error) {
		v, err := s.store.RCATasks(ctx, s.store.Read(), in.filter(s), in.State)
		return pageOf(s, ctx, v, err, in.Limit, in.Offset)
	})

	type AnalysisInput struct {
		RCAPlace
		Months int `query:"months" minimum:"1" maximum:"60" default:"12" doc:"How many months back, this one among them."`
	}
	an := op("analyzeRcas", http.MethodGet, "/rcas/analysis", viewer, "What the root cause analyses of some months come to: the kinds of causes, what was there again, and what is still to be done", tag)
	huma.Register(api, an, func(ctx context.Context, in *AnalysisInput) (*struct{ Body *model.RCAAnalysis }, error) {
		now := time.Now().In(s.zone())
		from := model.Millis(time.Date(now.Year(), now.Month()-time.Month(in.Months-1), 1, 0, 0, 0, 0, now.Location()).UnixMilli())
		to := model.Millis(time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, now.Location()).UnixMilli())
		f := in.filter(s)
		f.From, f.To = &from, &to
		v, err := s.store.AnalyzeRCAs(ctx, s.store.Read(), f)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &struct{ Body *model.RCAAnalysis }{v}, nil
	})

	(&resource[model.RCAInput, model.RCA]{
		entity: "rca", noun: "Rca", path: "/rcas", tag: tag,
		get: s.getRCA, in: s.writtenRCA, logged: loggedRCA,
		create: s.store.CreateRCA, update: s.store.UpdateRCA, remove: s.store.DeleteRCA,
		name: func(r *model.RCA) string { return r.Title }, version: func(r *model.RCA) int64 { return r.Version },
		read: viewer, write: operator, del: operator,
	}).register(s, api)

	// written does something to a report and gives it as it is then. what is what the audit log has of it.
	written := func(ctx context.Context, id int64, action string, what func(before, after *model.RCA) (any, any), do func(tx *sql.Tx) error) (*One[model.RCA], error) {
		var out *model.RCA
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			before, err := s.writtenRCA(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			if err := do(tx); err != nil {
				return nil, err
			}
			if out, err = s.writtenRCA(ctx, tx, id); err != nil {
				return nil, err
			}
			e := &edit{Action: action, Entity: "rca", ID: id, Summary: out.Title}
			e.Before, e.After = what(before, out)
			return e, nil
		})
		if err != nil {
			return nil, err
		}
		return &One[model.RCA]{ETag: etag(out.Version), Body: out}, nil
	}

	gather := op("gatherRca", http.MethodPost, "/rcas/{id}/gather", operator, "Fill in the timeline of a root cause analysis again from what is recorded", tag)
	gather.Description += " That is done by itself when it is written down and when its time, its devices or its issues change. " +
		"What somebody wrote, hid or marked stays as it is."
	huma.Register(api, gather, func(ctx context.Context, in *IDInput) (*One[model.RCA], error) {
		return written(ctx, in.ID, "gather", func(before, after *model.RCA) (any, any) {
			return map[string]int{"entries": len(before.Entries)}, map[string]int{"entries": len(after.Entries)}
		}, func(tx *sql.Tx) error { return s.store.GatherRCA(ctx, tx, in.ID) })
	})

	step := op("stepRcaAction", http.MethodPost, "/rcas/{id}/actions/{nr}", operator, "Change one action of a root cause analysis: done, by whom, by when, or the work order that it was made into", tag)
	huma.Register(api, step, func(ctx context.Context, in *struct {
		WriteInput[model.RCAActionStep]
		Nr int `path:"nr" minimum:"1" doc:"Which of its actions, from 1."`
	}) (*One[model.RCA], error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		one := func(r *model.RCA) any {
			if in.Nr > len(r.Actions) {
				return nil
			}
			return r.Actions[in.Nr-1]
		}
		order := int64(0)
		out, err := written(ctx, in.ID, "action", func(before, after *model.RCA) (any, any) { return one(before), one(after) },
			func(tx *sql.Tx) error {
				if in.Body.NewWork != nil {
					var err error
					if order, err = s.workOfAction(ctx, tx, in.ID, in.Nr, in.Body.NewWork); err != nil {
						return err
					}
					in.Body.WorkOrderID = &order
				}
				return s.store.StepRCAAction(ctx, tx, in.ID, version, in.Nr, &in.Body)
			})
		if err == nil && order != 0 {
			s.events.Changed("work_order", order)
		}
		return out, err
	})

	type EntryPath struct {
		ID    int64 `path:"id" minimum:"1"`
		Entry int64 `path:"entry" minimum:"1"`
	}
	line := func(id int64) func(before, after *model.RCA) (any, any) {
		find := func(r *model.RCA) any {
			for _, e := range r.Entries {
				if e.ID == id {
					return e
				}
			}
			return nil
		}
		return func(before, after *model.RCA) (any, any) { return find(before), find(after) }
	}
	add := op("addRcaEntry", http.MethodPost, "/rcas/{id}/entries", operator, "Write a line into the timeline of a root cause analysis", tag)
	add.DefaultStatus = http.StatusCreated
	huma.Register(api, add, func(ctx context.Context, in *struct {
		ID   int64 `path:"id" minimum:"1"`
		Body struct {
			At   model.Millis `json:"at" doc:"When it was."`
			Text string       `json:"text" minLength:"1" maxLength:"10000"`
		}
	}) (*One[model.RCA], error) {
		return written(ctx, in.ID, "entry", func(_, _ *model.RCA) (any, any) { return nil, in.Body },
			func(tx *sql.Tx) error {
				return s.store.AddRCAEntry(ctx, tx, in.ID, in.Body.At, principal(ctx).Actor(), in.Body.Text)
			})
	})
	up := op("updateRcaEntry", http.MethodPost, "/rcas/{id}/entries/{entry}", operator, "Mark a line of a timeline as one that matters, hide it, or change one that somebody wrote", tag)
	up.Description += " What is left out stays as it is. What was recorded keeps its words and its time."
	huma.Register(api, up, func(ctx context.Context, in *struct {
		EntryPath
		Body struct {
			Pinned *bool         `json:"pinned,omitempty" doc:"Whether it matters. One that does is not hidden."`
			Hidden *bool         `json:"hidden,omitempty" doc:"Whether it has nothing to do with it."`
			Text   *string       `json:"text,omitempty" minLength:"1" maxLength:"10000"`
			At     *model.Millis `json:"at,omitempty"`
			Was    *string       `json:"was,omitempty" maxLength:"10000" doc:"What the line said when you began to change it. Where somebody else has changed it since, nothing is changed, and the answer is a 409 with the line as it is now."`
		}
	}) (*One[model.RCA], error) {
		return written(ctx, in.ID, "entry", line(in.Entry), func(tx *sql.Tx) error {
			return s.store.ChangeRCAEntry(ctx, tx, in.ID, in.Entry, store.RCAEntryChange{Pinned: in.Body.Pinned, Hidden: in.Body.Hidden, Text: in.Body.Text, At: in.Body.At, Was: in.Body.Was})
		})
	})
	huma.Register(api, op("deleteRcaEntry", http.MethodDelete, "/rcas/{id}/entries/{entry}", operator, "Delete a line of a timeline that somebody wrote; what was recorded is hidden instead", tag),
		func(ctx context.Context, in *EntryPath) (*One[model.RCA], error) {
			return written(ctx, in.ID, "entry_delete", line(in.Entry), func(tx *sql.Tx) error { return s.store.DeleteRCAEntry(ctx, tx, in.ID, in.Entry) })
		})
}
