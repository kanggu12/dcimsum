package mcp

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// rcaTools are of root cause analyses: what went wrong, why, and what is done so that it does not come again.
func rcaTools() []*tool {
	return []*tool{
		define("suggest_rca", "What a root cause analysis begins with",
			"Tells what an analysis of some issues would begin with: its time, its devices, the other issues that began within minutes of these with what they have in common (the device, the rack, the circuit, the kind), and the analyses there are of the like. It writes nothing down.",
			reads, viewer, suggestRCA),
		define("list_rcas", "List root cause analyses",
			"Lists what went wrong, why, and how far it is settled: those not done first, then the last to begin. get_rca has the timeline of one.",
			reads, viewer, listRCAs),
		define("get_rca", "Get a root cause analysis",
			"All of one analysis: what was written, causes, actions, devices, and its timeline a page at a time, with the issues, logs, changed values, power orders, work and maintenance windows that were recorded.",
			reads, viewer, getRCA),
		define("add_rca", "Write down a root cause analysis",
			"Writes one down for some issues, or for a time. Its devices and times come from the issues, and its timeline fills itself in from what is recorded. Read suggest_rca first to see which issues belong together.",
			0, operator, addRCA),
		define("update_rca", "Write in a root cause analysis",
			"Changes what is given and leaves the rest. causes and actions replace all that are there, so send back those that stay; issues_add and devices_add add to them.",
			0, operator, updateRCA),
		define("edit_rca_timeline", "Write in the timeline of an analysis",
			"Writes a line of its own into a timeline, marks lines that matter, and hides those that have nothing to do with it. What was recorded keeps its words and its time.",
			0, operator, editRCATimeline),
		define("list_rca_actions", "List the actions of the analyses",
			"Lists what is to be done so that it does not come again, of all analyses: those to be done first, by their day.",
			reads, viewer, listRCAActions),
		define("step_rca_action", "Change one action of an analysis",
			"Says that an action is done, who sees to it and by when, or ties it to a work order or an RMA. One that is tied to a work order is done once that is.",
			0, operator, stepRCAAction),
		define("analyze_rcas", "What the analyses come to",
			"Adds up the analyses of some months: the kinds of causes, the months, how long it took to notice and to end, what was there more than once, and how many actions are open, late or were done by their day.",
			reads, viewer, analyzeRCAs),
	}
}

// rcaLine is a line of a timeline in an answer.
type rcaLine struct {
	ID     int64        `json:"id"`
	At     model.Millis `json:"at"`
	Kind   string       `json:"kind"`
	Device string       `json:"device,omitempty"`
	Level  string       `json:"level,omitempty"`
	Text   string       `json:"text"`
	Times  int64        `json:"times,omitempty"`
	By     string       `json:"by,omitempty"`
	Pinned bool         `json:"pinned,omitempty"`
	Hidden bool         `json:"hidden,omitempty"`
}

// rcaNamed finds an analysis by its title or its id, and reads all of it.
func (c *call) rcaNamed(ctx context.Context, name string) (*model.RCA, error) {
	all, err := every[model.RCA](ctx, c, "/rcas", nil, 5000)
	if err != nil {
		return nil, err
	}
	r, err := pick("rca", "root cause analysis", strings.TrimPrefix(strings.TrimSpace(name), "#"), all, func(r *model.RCA) int64 { return r.ID },
		func(r *model.RCA) bool { return same(r.Title, name) },
		func(r *model.RCA) string { return r.Title + " (id " + num(r.ID) + ")" })
	if err != nil {
		return nil, err
	}
	var one model.RCA
	return &one, c.get(ctx, byID("/rcas", r.ID), nil, &one)
}

type suggestRCAInput struct {
	Issues []int64 `json:"issues" minItems:"1" maxItems:"200" doc:"The ids of the issues, from list_issues."`
}

func suggestRCA(ctx context.Context, c *call, in *suggestRCAInput) (any, error) {
	list := make([]string, len(in.Issues))
	for i, id := range in.Issues {
		list[i] = num(id)
	}
	q := query()
	q.Set("issue", strings.Join(list, ","))
	var out model.RCASuggestion
	return &out, c.get(ctx, "/rcas/suggest", q, &out)
}

type listRCAsInput struct {
	Query    string `json:"query,omitempty" maxLength:"200" doc:"Words in the title, in what was written, in a cause or an action, or in the name of a device."`
	State    string `json:"state,omitempty" enum:"draft,review,done,open,late" doc:"open: not done; late: with an action that should have been done by now."`
	Severity string `json:"severity,omitempty" enum:"minor,major,critical"`
	Cause    string `json:"cause,omitempty" enum:"hardware,firmware,software,config,network,power,cooling,work,capacity,design,external,unknown" doc:"Only those with a cause of this kind."`
	Device   string `json:"device,omitempty" doc:"Only those of this device."`
	Issue    int64  `json:"issue,omitempty" doc:"Only those that this issue belongs to."`
	Pages
}

func listRCAs(ctx context.Context, c *call, in *listRCAsInput) (any, error) {
	q := query("q", in.Query, "state", in.State, "severity", in.Severity, "cause", in.Cause, "issue", num(in.Issue), "limit", num(in.size()), "offset", num(in.Offset))
	if in.Device != "" {
		d, err := c.device(ctx, "device", in.Device)
		if err != nil {
			return nil, err
		}
		q.Set("device", num(d.ID))
	}
	var page paged[model.RCA]
	if err := c.get(ctx, "/rcas", q, &page); err != nil {
		return nil, err
	}
	out := make([]rcaRow, len(page.Items))
	for i := range page.Items {
		out[i] = rcaRowOf(&page.Items[i])
	}
	return &list{total: page.Total, rows: rows(out), offset: in.Offset, narrow: "limit, state, severity, cause, device and query"}, nil
}

type getRCAInput struct {
	RCA    string `json:"rca" minLength:"1" doc:"The analysis, by its title or its id."`
	Marked bool   `json:"marked,omitempty" doc:"Of the timeline only the lines that are marked as mattering and those somebody wrote."`
	Hidden bool   `json:"hidden,omitempty" doc:"Of the timeline also the lines that were hidden."`
	Pages
}

func getRCA(ctx context.Context, c *call, in *getRCAInput) (any, error) {
	r, err := c.rcaNamed(ctx, in.RCA)
	if err != nil {
		return nil, err
	}
	return rcaAnswer(r, in), nil
}

// rcaRow is an analysis in a list: what it is of in names, and its issues counted.
type rcaRow struct {
	ID        int64            `json:"id"`
	Title     string           `json:"title"`
	State     string           `json:"state"`
	Severity  string           `json:"severity"`
	StartedAt *model.Millis    `json:"started_at"`
	NoticedAt *model.Millis    `json:"noticed_at"`
	EndedAt   *model.Millis    `json:"ended_at"`
	Summary   string           `json:"summary,omitempty"`
	Of        []string         `json:"of,omitempty"`
	OfMore    int              `json:"of_more,omitempty"`
	Issues    int              `json:"issues,omitempty"`
	Causes    []model.RCACause `json:"causes,omitempty"`
	Numbers   model.RCANumbers `json:"numbers"`
	By        string           `json:"by,omitempty"`
}

func rcaRowOf(r *model.RCA) rcaRow {
	v := rcaRow{ID: r.ID, Title: r.Title, State: r.State, Severity: r.Severity, StartedAt: r.StartedAt, NoticedAt: r.NoticedAt, EndedAt: r.EndedAt, Summary: r.Summary, Issues: len(r.Issues), Causes: r.Causes, Numbers: r.Numbers, By: r.By}
	for _, t := range r.Things {
		if len(v.Of) == 10 {
			v.OfMore = len(r.Things) - len(v.Of)
			break
		}
		v.Of = append(v.Of, cmp.Or(t.Name, t.Place))
	}
	return v
}

// rcaAnswer is an analysis with a page of its timeline. Its devices and its issues are a line each: a rack full of them
// was most of the answer.
func rcaAnswer(r *model.RCA, in *getRCAInput) any {
	lines := make([]rcaLine, 0, len(r.Entries))
	for i := range r.Entries {
		e := &r.Entries[i]
		if e.Hidden && !in.Hidden || in.Marked && !e.Pinned && e.Kind != "note" {
			continue
		}
		l := rcaLine{ID: e.ID, At: e.At, Kind: e.Kind, Device: e.DeviceName, Level: e.Level, Text: e.Line(), By: e.Actor, Pinned: e.Pinned, Hidden: e.Hidden}
		if e.Said != nil {
			l.Times = e.Said.Times
		}
		lines = append(lines, l)
	}
	type thing struct {
		Name  string `json:"name,omitempty"`
		Model string `json:"model,omitempty"`
		Place string `json:"place,omitempty"`
		DownS int64  `json:"down_s,omitempty"`
	}
	type issue struct {
		ID       int64         `json:"id"`
		Device   string        `json:"device,omitempty"`
		Code     string        `json:"code"`
		Subject  string        `json:"subject,omitempty"`
		OpenedAt model.Millis  `json:"opened_at"`
		ClosedAt *model.Millis `json:"closed_at,omitempty"`
	}
	whole := struct {
		rcaRow
		Impact  string            `json:"impact,omitempty"`
		Lessons string            `json:"lessons,omitempty"`
		Of      []thing           `json:"of,omitempty"`
		Issues  []issue           `json:"issues,omitempty"`
		Actions []model.RCAAction `json:"actions,omitempty"`
		Alike   []model.RCAAlike  `json:"alike,omitempty"`
		Returns []model.RCALink   `json:"returns,omitempty"`
		LeftOut int64             `json:"left_out_of_timeline,omitempty"`
	}{rcaRow: rcaRowOf(r), Impact: r.Impact, Lessons: r.Lessons, Actions: r.Actions, Alike: r.Alike, Returns: r.Returns, LeftOut: r.LeftOut}
	whole.OfMore = 0
	for _, t := range r.Things {
		whole.Of = append(whole.Of, thing{t.Name, t.Model, t.Place, t.DownS})
	}
	for _, i := range r.Issues {
		of := issue{ID: i.IssueID, Device: i.DeviceName, OpenedAt: i.OpenedAt, ClosedAt: i.ClosedAt}
		if i.Issue != nil {
			of.Code, of.Subject = i.Issue.Code, i.Issue.Subject
		}
		whole.Issues = append(whole.Issues, of)
	}
	return &list{head: []any{"rca", whole}, total: int64(len(lines)), rows: rows(cutTo(&in.Pages, lines)), offset: in.Offset, narrow: "marked and limit"}
}

// RCAText is what is written in an analysis, and when it was.
type RCAText struct {
	State     string `json:"state,omitempty" enum:"draft,review,done"`
	Severity  string `json:"severity,omitempty" enum:"minor,major,critical" doc:"How bad it was for those who use what stands there."`
	StartedAt string `json:"started_at,omitempty" doc:"When it began, as 2027-03-31T18:00:00Z; that of its first issue when left out of a new one."`
	NoticedAt string `json:"noticed_at,omitempty" doc:"When somebody knew of it."`
	EndedAt   string `json:"ended_at,omitempty" doc:"When it was over."`
	Summary   string `json:"summary,omitempty" maxLength:"10000" doc:"What happened, for whoever reads nothing else."`
	Impact    string `json:"impact,omitempty" maxLength:"10000" doc:"What that did, and to whom."`
	Lessons   string `json:"lessons,omitempty" maxLength:"10000" doc:"What is known since."`
	Causes    []struct {
		Role string   `json:"role,omitempty" enum:"root,trigger,factor" default:"root" doc:"trigger: what set it off; root: without which it would not have been; factor: what made it likelier, longer or worse."`
		Kind string   `json:"kind,omitempty" enum:"hardware,firmware,software,config,network,power,cooling,work,capacity,design,external,unknown" default:"unknown"`
		Text string   `json:"text" minLength:"1" maxLength:"10000"`
		Whys []string `json:"whys,omitempty" maxItems:"10" doc:"The answers to one \"why\" after the other, the last of them the deepest."`
	} `json:"causes,omitempty" maxItems:"50"`
	Actions []struct {
		Kind        string `json:"kind,omitempty" enum:"fix,prevent,detect" default:"prevent" doc:"fix: what ended it; prevent: so that it does not come again; detect: so that it is noticed sooner."`
		Text        string `json:"text" minLength:"1" maxLength:"10000"`
		Owner       string `json:"owner,omitempty" maxLength:"200"`
		DueOn       string `json:"due_on,omitempty" doc:"The day it is to be done by, as 2027-03-31."`
		DoneOn      string `json:"done_on,omitempty" doc:"The day it was done."`
		WorkOrderID int64  `json:"work_order_id,omitempty" doc:"The work order that it was made into."`
		RMAID       int64  `json:"rma_id,omitempty" doc:"The return that it is about."`
	} `json:"actions,omitempty" maxItems:"100"`
}

// into writes what is given into an analysis.
func (x *RCAText) into(ctx context.Context, c *call, in *model.RCAInput, issues []int64, devices []string) error {
	for to, from := range map[*string]string{&in.State: x.State, &in.Severity: x.Severity, &in.Summary: x.Summary, &in.Impact: x.Impact, &in.Lessons: x.Lessons} {
		if from != "" {
			*to = from
		}
	}
	for field, v := range map[string]struct {
		to   **model.Millis
		from string
	}{"started_at": {&in.StartedAt, x.StartedAt}, "noticed_at": {&in.NoticedAt, x.NoticedAt}, "ended_at": {&in.EndedAt, x.EndedAt}} {
		if v.from == "" {
			continue
		}
		t, err := moment(field, v.from, time.Now(), false)
		if err != nil {
			return err
		}
		at := model.Millis(t.UnixMilli())
		*v.to = &at
	}
	if x.Causes != nil {
		in.Causes = nil
		for _, k := range x.Causes {
			in.Causes = append(in.Causes, model.RCACause{Role: k.Role, Kind: k.Kind, Text: k.Text, Whys: k.Whys})
		}
	}
	if x.Actions != nil {
		in.Actions = nil
		for _, k := range x.Actions {
			a := model.RCAAction{Kind: k.Kind, Text: k.Text, Owner: k.Owner}
			if k.DueOn != "" {
				a.DueOn = &k.DueOn
			}
			if k.DoneOn != "" {
				a.DoneOn = &k.DoneOn
			}
			if k.WorkOrderID != 0 {
				a.WorkOrderID = &k.WorkOrderID
			}
			if k.RMAID != 0 {
				a.RMAID = &k.RMAID
			}
			in.Actions = append(in.Actions, a)
		}
	}
	for _, id := range issues {
		if !slices.ContainsFunc(in.Issues, func(i model.RCAIssue) bool { return i.IssueID == id }) {
			in.Issues = append(in.Issues, model.RCAIssue{IssueID: id})
		}
	}
	if len(devices) == 0 {
		return nil
	}
	list, err := c.devices(ctx, "devices", devices)
	if err != nil {
		return err
	}
	for _, d := range list {
		if !slices.ContainsFunc(in.Things, func(t model.RCAThing) bool { return t.DeviceID != nil && *t.DeviceID == d.ID }) {
			in.Things = append(in.Things, model.RCAThing{DeviceID: &d.ID})
		}
	}
	return nil
}

type addRCAInput struct {
	Title   string   `json:"title" minLength:"1" maxLength:"200" doc:"What happened, in one line."`
	Issues  []int64  `json:"issues,omitempty" maxItems:"500" doc:"The ids of the issues that belong to it, from list_issues."`
	Devices []string `json:"devices,omitempty" maxItems:"500" doc:"Devices that it was of besides those of the issues, by name, serial number, address or id."`
	RCAText
}

func addRCA(ctx context.Context, c *call, in *addRCAInput) (any, error) {
	if len(in.Issues) == 0 && in.StartedAt == "" {
		return nil, wrong("issues", "Say which issues it is of, or with started_at when it began.")
	}
	body := model.RCAInput{Title: in.Title}
	if err := in.into(ctx, c, &body, in.Issues, in.Devices); err != nil {
		return nil, err
	}
	var out model.RCA
	if err := c.post(ctx, "/rcas", body, &out); err != nil {
		return nil, err
	}
	return rcaAnswer(&out, &getRCAInput{}), nil
}

type updateRCAInput struct {
	RCA        string   `json:"rca" minLength:"1" doc:"The analysis, by its title or its id."`
	Title      string   `json:"title,omitempty" maxLength:"200"`
	IssuesAdd  []int64  `json:"issues_add,omitempty" maxItems:"500" doc:"The ids of more issues that belong to it."`
	DevicesAdd []string `json:"devices_add,omitempty" maxItems:"500"`
	RCAText
}

func updateRCA(ctx context.Context, c *call, in *updateRCAInput) (any, error) {
	r, err := c.rcaNamed(ctx, in.RCA)
	if err != nil {
		return nil, err
	}
	body := r.RCAInput
	if in.Title != "" {
		body.Title = in.Title
	}
	if err := in.into(ctx, c, &body, in.IssuesAdd, in.DevicesAdd); err != nil {
		return nil, err
	}
	var out model.RCA
	if err := c.send(ctx, http.MethodPut, byID("/rcas", r.ID), nil, r.Version, body, &out); err != nil {
		return nil, err
	}
	return rcaAnswer(&out, &getRCAInput{Marked: true}), nil
}

type editRCATimelineInput struct {
	RCA  string  `json:"rca" minLength:"1" doc:"The analysis, by its title or its id."`
	Note string  `json:"note,omitempty" maxLength:"10000" doc:"A line to write into it."`
	At   string  `json:"at,omitempty" doc:"When that was, as 2027-03-31T18:00:00Z; now when left out."`
	Mark []int64 `json:"mark,omitempty" maxItems:"100" doc:"The ids of lines that matter, from get_rca."`
	Hide []int64 `json:"hide,omitempty" maxItems:"100" doc:"The ids of lines that have nothing to do with it."`
	Show []int64 `json:"show,omitempty" maxItems:"100" doc:"The ids of lines that are as they were: neither marked nor hidden."`
}

func editRCATimeline(ctx context.Context, c *call, in *editRCATimelineInput) (any, error) {
	if strings.TrimSpace(in.Note) == "" && len(in.Mark)+len(in.Hide)+len(in.Show) == 0 {
		return nil, wrong("note", "Give a note to write down, or lines to mark, hide or show.")
	}
	r, err := c.rcaNamed(ctx, in.RCA)
	if err != nil {
		return nil, err
	}
	lines := byID("/rcas", r.ID, "/entries")
	if strings.TrimSpace(in.Note) != "" {
		at := time.Now()
		if in.At != "" {
			if at, err = moment("at", in.At, at, false); err != nil {
				return nil, err
			}
		}
		if err := c.post(ctx, lines, map[string]any{"at": model.Millis(at.UnixMilli()), "text": in.Note}, nil); err != nil {
			return nil, err
		}
	}
	for _, what := range []struct {
		lines          []int64
		pinned, hidden bool
	}{{in.Mark, true, false}, {in.Hide, false, true}, {in.Show, false, false}} {
		for _, id := range what.lines {
			if err := c.post(ctx, byID(lines, id), map[string]any{"pinned": what.pinned, "hidden": what.hidden}, nil); err != nil {
				return nil, err
			}
		}
	}
	return map[string]any{"rca": r.Title, "marked": len(in.Mark), "hidden": len(in.Hide), "shown": len(in.Show), "written": strings.TrimSpace(in.Note) != ""}, nil
}

type listRCAActionsInput struct {
	Query string `json:"query,omitempty" maxLength:"200"`
	State string `json:"state,omitempty" enum:"open,late,done" doc:"open: not done; late: those of them that should be."`
	Pages
}

func listRCAActions(ctx context.Context, c *call, in *listRCAActionsInput) (any, error) {
	var page paged[model.RCATask]
	if err := c.get(ctx, "/rcas/actions", query("q", in.Query, "state", in.State, "limit", num(in.size()), "offset", num(in.Offset)), &page); err != nil {
		return nil, err
	}
	return &list{total: page.Total, rows: rows(page.Items), offset: in.Offset, narrow: "limit, state and query"}, nil
}

type stepRCAActionInput struct {
	RCA         string  `json:"rca" minLength:"1" doc:"The analysis, by its title or its id."`
	Nr          int64   `json:"nr" minimum:"1" doc:"Which of its actions, from 1."`
	Done        *bool   `json:"done,omitempty" doc:"Whether it is done."`
	DoneOn      *string `json:"done_on,omitempty" doc:"The day it was done, as 2027-03-31; today when left out."`
	Owner       *string `json:"owner,omitempty" maxLength:"200"`
	DueOn       *string `json:"due_on,omitempty" doc:"The day it is to be done by, as 2027-03-31; empty for none."`
	WorkOrderID *int64  `json:"work_order_id,omitempty" minimum:"0" doc:"The work order that it was made into; 0 for none."`
	RMAID       *int64  `json:"rma_id,omitempty" minimum:"0" doc:"The return that it is about; 0 for none."`
	NewWork     bool    `json:"new_work,omitempty" doc:"Makes the action into a new work order, which has its words; it is done once that is."`
}

func stepRCAAction(ctx context.Context, c *call, in *stepRCAActionInput) (any, error) {
	r, err := c.rcaNamed(ctx, in.RCA)
	if err != nil {
		return nil, err
	}
	if in.Nr > int64(len(r.Actions)) {
		return nil, wrong("nr", "It has "+num(int64(len(r.Actions)))+" actions.")
	}
	var out model.RCA
	step := model.RCAActionStep{Done: in.Done, DoneOn: in.DoneOn, Owner: in.Owner, DueOn: in.DueOn, WorkOrderID: in.WorkOrderID, RMAID: in.RMAID}
	if in.NewWork {
		step.NewWork = &model.RCAWork{}
	}
	if err := c.send(ctx, http.MethodPost, byID("/rcas", r.ID, "/actions/"+num(in.Nr)), nil, r.Version, step, &out); err != nil {
		return nil, err
	}
	return map[string]any{"rca": out.Title, "nr": in.Nr, "action": out.Actions[in.Nr-1], "open": out.Numbers.Open, "late": out.Numbers.Late}, nil
}

type analyzeRCAsInput struct {
	Months int    `json:"months,omitempty" minimum:"1" maximum:"60" doc:"How many months back, this one among them; 12 when left out."`
	Cause  string `json:"cause,omitempty" enum:"hardware,firmware,software,config,network,power,cooling,work,capacity,design,external,unknown"`
	Device string `json:"device,omitempty" doc:"Only those of this device."`
}

func analyzeRCAs(ctx context.Context, c *call, in *analyzeRCAsInput) (any, error) {
	q := query("months", num(int64(in.Months)), "cause", in.Cause)
	if in.Device != "" {
		d, err := c.device(ctx, "device", in.Device)
		if err != nil {
			return nil, err
		}
		q.Set("device", num(d.ID))
	}
	var out model.RCAAnalysis
	return &out, c.get(ctx, "/rcas/analysis", q, &out)
}
