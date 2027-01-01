package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/reliability"
)

// RCA: reports of what went wrong, why, and what is done about it. A report is of the places that the things in it are of,
// as a return is: whoever sees all of them sees it.

// RCAFilter narrows a list of reports. Zero values do not filter.
type RCAFilter struct {
	// State is one of the states of a report, open for those that are not done, or late for those with an action that should
	// have been done by now.
	State, Severity string
	// Cause is what one of its causes is of.
	Cause                     string
	RoomID, DeviceID, IssueID int64
	// From and To are when it began.
	From, To *model.Millis
	// Q is words that are each in the title, in what was written, or in the name of something that it is of.
	Q string
	// Measure is what a device is down by, as the settings of the reliability have it.
	Measure string
}

// rcaText are the columns of a report that a word is looked for in.
var rcaText = []string{"t.title", "t.summary", "t.impact", "t.lessons"}

// actionOpen is the SQL of an action, as a, that is not done: neither itself nor the work order that it was made into.
const actionOpen = "a.done_on IS NULL AND NOT EXISTS (SELECT 1 FROM work_orders w WHERE w.id = a.work_order_id AND w.state = 'done')"

// ListRCAs lists the reports that match f, without their timelines: those that are not done first, and of each the last
// to begin.
func (s *Store) ListRCAs(ctx context.Context, q querier, f RCAFilter) ([]model.RCA, error) {
	day, err := today(ctx, q)
	if err != nil {
		return nil, err
	}
	var conds []string
	var args []any
	add := func(cond string, a ...any) { conds, args = append(conds, cond), append(args, a...) }
	switch f.State {
	case "":
	case "open":
		add("t.state <> 'done'")
	case "late":
		add("EXISTS (SELECT 1 FROM rca_actions a WHERE a.rca_id = t.id AND a.due_on < ? AND "+actionOpen+")", day)
	default:
		add("t.state = ?", f.State)
	}
	if f.Severity != "" {
		add("t.severity = ?", f.Severity)
	}
	if f.Cause != "" {
		add("EXISTS (SELECT 1 FROM rca_causes c WHERE c.rca_id = t.id AND c.kind = ?)", f.Cause)
	}
	if f.RoomID != 0 {
		add("EXISTS (SELECT 1 FROM rca_things i WHERE i.rca_id = t.id AND "+isIn("i")+")", f.RoomID, f.RoomID)
	}
	if f.DeviceID != 0 {
		add("EXISTS (SELECT 1 FROM rca_things i WHERE i.rca_id = t.id AND i.device_id = ?)", f.DeviceID)
	}
	if f.IssueID != 0 {
		add("EXISTS (SELECT 1 FROM rca_issues i WHERE i.rca_id = t.id AND i.issue_id = ?)", f.IssueID)
	}
	if f.From != nil {
		add("t.started_at >= ?", *f.From)
	}
	if f.To != nil {
		add("t.started_at < ?", *f.To)
	}
	for _, w := range strings.Fields(f.Q) {
		own, a := anyIn([]string{w}, rcaText...)
		thing, b := anyIn([]string{w}, "i.name", "i.model")
		cause, c := anyIn([]string{w}, "i.text")
		act, d := anyIn([]string{w}, "i.text", "i.owner")
		add("("+own+" OR EXISTS (SELECT 1 FROM rca_things i WHERE i.rca_id = t.id AND "+thing+") OR EXISTS (SELECT 1 FROM rca_causes i WHERE i.rca_id = t.id AND "+cause+
			") OR EXISTS (SELECT 1 FROM rca_actions i WHERE i.rca_id = t.id AND "+act+"))", slices.Concat(a, b, c, d)...)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	out, err := queryAll[model.RCA](ctx, q, selectFrom[model.RCA]("rcas")+" t"+where+" ORDER BY CASE WHEN t.state = 'done' THEN 1 ELSE 0 END, t.started_at DESC, t.id DESC", args...)
	if err != nil {
		return nil, err
	}
	return out, fillRCAs(ctx, q, out, day, f.Measure)
}

// rcaPart reads the rows of a table of the parts of reports, by the report.
func rcaPart[T interface{ Report() int64 }](ctx context.Context, q querier, table, order string, ids []int64) (map[int64][]T, error) {
	out := map[int64][]T{}
	for part := range slices.Chunk(ids, 1000) {
		rows, err := queryAll[T](ctx, q, selectFrom[T](table)+" WHERE rca_id IN ("+inList(slices.Clone(part))+") ORDER BY rca_id, "+order+", id")
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			out[r.Report()] = append(out[r.Report()], r)
		}
	}
	return out, nil
}

// fillRCAs adds to reports what they are of, their issues as these are now, causes and actions, and what that comes to.
func fillRCAs(ctx context.Context, q querier, list []model.RCA, day, measure string) error {
	if len(list) == 0 {
		return nil
	}
	people, err := namesBy(ctx, q, "SELECT id, username FROM users")
	if err != nil {
		return err
	}
	ids := make([]int64, len(list))
	for i := range list {
		ids[i] = list[i].ID
	}
	things, err := rcaPart[model.RCAThing](ctx, q, "rca_things", "seq", ids)
	if err != nil {
		return err
	}
	issues, err := rcaPart[model.RCAIssue](ctx, q, "rca_issues", "opened_at, issue_id", ids)
	if err != nil {
		return err
	}
	causes, err := rcaPart[model.RCACause](ctx, q, "rca_causes", "seq", ids)
	if err != nil {
		return err
	}
	actions, err := rcaPart[model.RCAAction](ctx, q, "rca_actions", "seq", ids)
	if err != nil {
		return err
	}
	var devices, named, orders, returns []int64
	for _, l := range things {
		for _, t := range l {
			if t.DeviceID != nil {
				devices = append(devices, *t.DeviceID)
			}
		}
	}
	for _, l := range issues {
		for _, i := range l {
			named = append(named, i.IssueID)
		}
	}
	for _, l := range actions {
		for _, a := range l {
			if a.WorkOrderID != nil {
				orders = append(orders, *a.WorkOrderID)
			}
			if a.RMAID != nil {
				returns = append(returns, *a.RMAID)
			}
		}
	}
	where, err := standing(ctx, q, devices)
	if err != nil {
		return err
	}
	now, err := issuesNow(ctx, q, named)
	if err != nil {
		return err
	}
	works, err := workLinks(ctx, q, orders)
	if err != nil {
		return err
	}
	rmas, err := rmaLinks(ctx, q, returns)
	if err != nil {
		return err
	}
	rooms, err := namesBy(ctx, q, "SELECT id, name FROM rooms")
	if err != nil {
		return err
	}
	for i := range list {
		r := &list[i]
		if r.UserID != nil {
			r.By = people[*r.UserID]
		}
		r.Things, r.Issues, r.Causes, r.Actions = orEmpty(things[r.ID]), orEmpty(issues[r.ID]), orEmpty(causes[r.ID]), orEmpty(actions[r.ID])
		for j := range r.Things {
			t := &r.Things[j]
			if t.DeviceID != nil {
				w := where[*t.DeviceID]
				t.RoomID, t.Place, t.TeamID = w.room, w.words, w.team
			} else if t.Name == "" && t.RoomID != nil {
				// A whole room is called as it is now.
				t.Place = firstOf(rooms[*t.RoomID], t.Place)
			}
		}
		for j := range r.Issues {
			r.Issues[j] = now[r.Issues[j].IssueID].onto(r.Issues[j], r.EndedAt)
		}
		for j := range r.Causes {
			r.Causes[j].Whys = orEmpty(r.Causes[j].Whys)
		}
		for j := range r.Actions {
			a := &r.Actions[j]
			if a.WorkOrderID != nil {
				if w, ok := works[*a.WorkOrderID]; ok {
					a.Work = &w.RCALink
					if a.DoneOn == nil && w.State == "done" {
						a.DoneOn = &w.day
					}
				}
			}
			if a.RMAID != nil {
				if l, ok := rmas[*a.RMAID]; ok {
					a.RMA = &l
				}
			}
			if a.DoneOn == nil {
				r.Numbers.Open++
				if a.Late = a.DueOn != nil && *a.DueOn < day; a.Late {
					r.Numbers.Late++
				}
			}
		}
		count(r, now, measure)
		if confined(ctx) {
			for j := range r.Issues {
				if i := &r.Issues[j]; !now[i.IssueID].there {
					i.Issue = hidePower(i.Issue, nil)
				}
			}
		}
	}
	return nil
}

// confined is whether what is read is for somebody who sees some places alone.
func confined(ctx context.Context) bool {
	v := accessingOf(ctx)
	return v != nil && v.sees != nil
}

// hidePower leaves out of what a report has kept of a fault of the power what the list of issues does not tell somebody of
// some places: such a fault names a part of the chain, which can hang in another room, and says what it carries for others.
// now is the issue as they are told of it, nil for one that is there no more: of that nobody can say it.
func hidePower(kept, now *model.RMAIssue) *model.RMAIssue {
	if kept == nil || !slices.Contains(health.ChainCodes, kept.Code) {
		return kept
	}
	out := *kept
	out.Subject, out.Detail, out.Reading = "", "", nil
	if now != nil {
		out.Subject, out.Detail, out.Reading = now.Subject, now.Detail, now.Reading
	}
	return &out
}

func orEmpty[L ~[]T, T any](l L) L {
	if l == nil {
		return L{}
	}
	return l
}

// issueAt is an issue as it is now, or as the reliability has kept it when it is there no more.
type issueAt struct {
	there, kept     bool
	issue           model.RMAIssue
	opened          model.Millis
	acked, closed   *model.Millis
	critical, eased *model.Millis
}

// onto gives what a report has of an issue the times and the words that it has now. An issue that is there no more, and of
// which nobody kept the end, was over when the whole thing was.
func (n issueAt) onto(i model.RCAIssue, over *model.Millis) model.RCAIssue {
	switch {
	case n.there:
		i.Issue, i.OpenedAt, i.AckedAt, i.ClosedAt = &n.issue, n.opened, n.acked, n.closed
	case n.kept:
		if i.AckedAt == nil {
			i.AckedAt = n.acked
		}
		if i.ClosedAt == nil {
			i.ClosedAt = n.closed
		}
	}
	if !n.there && i.ClosedAt == nil {
		i.ClosedAt = over
	}
	return i
}

// issuesNow are issues by their ids, with since when each was critical.
func issuesNow(ctx context.Context, q querier, ids []int64) (map[int64]issueAt, error) {
	out := map[int64]issueAt{}
	slices.Sort(ids)
	for part := range slices.Chunk(slices.Compact(ids), 1000) {
		now := model.Now()
		in := inList(slices.Clone(part))
		list, err := scanIssues(ctx, q, issueQuery+" WHERE i.id IN ("+in+")", now, now)
		if err != nil {
			return nil, err
		}
		for i := range list {
			v := &list[i]
			out[v.ID] = issueAt{there: true, issue: saidBy(v), opened: v.OpenedAt, acked: v.AckedAt, closed: v.ClosedAt}
		}
		rows, err := q.QueryContext(ctx, "SELECT id, acked_at, closed_at, critical_at, eased_at FROM reliability_issues WHERE id IN ("+in+")")
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var acked, closed, critical, eased *model.Millis
			if err := rows.Scan(&id, &acked, &closed, &critical, &eased); err != nil {
				rows.Close()
				return nil, err
			}
			n := out[id]
			if n.kept = true; !n.there {
				n.acked, n.closed = acked, closed
			}
			n.critical, n.eased = critical, eased
			out[id] = n
		}
		if err := closeRows(rows); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// saidBy is what an issue says, to keep.
func saidBy(i *model.Issue) model.RMAIssue {
	return model.RMAIssue{Code: i.Code, Subject: i.Subject, Level: i.Level, Reading: i.Value, Limit: i.Limit, Unit: i.Unit, Detail: i.Detail}
}

// count works out what a report comes to.
func count(r *model.RCA, now map[int64]issueAt, measure string) {
	n := &r.Numbers
	at := int64(model.Now())
	rules := reliability.Rules{Measure: firstOf(measure, reliability.Answers), Away: func(code string) bool { return away[code] }, Now: at}
	// A device that is deleted since is known by its name, which both the report and its issues have kept.
	type called struct {
		id   int64
		name string
	}
	whose := func(id *int64, name string) called {
		if id != nil {
			return called{id: *id}
		}
		return called{name: name}
	}
	down := map[called]reliability.Device{}
	for _, i := range r.Issues {
		of := whose(i.DeviceID, i.DeviceName)
		if of == (called{}) || i.Issue == nil {
			continue
		}
		v := reliability.Issue{ID: i.IssueID, Code: i.Issue.Code, Opened: int64(i.OpenedAt)}
		if i.ClosedAt != nil {
			v.Closed = int64(*i.ClosedAt)
		}
		k := now[i.IssueID]
		switch {
		case k.critical != nil:
			v.Critical = int64(*k.critical)
			if k.eased != nil {
				v.Eased = int64(*k.eased)
			}
		case i.Issue.Level == "critical":
			v.Critical = v.Opened
		}
		d := down[of]
		d.Issues = append(d.Issues, v)
		down[of] = d
	}
	rooms := map[int64]bool{}
	for j := range r.Things {
		t := &r.Things[j]
		if t.RoomID != nil {
			rooms[*t.RoomID] = true
		}
		if t.DeviceID == nil && t.Name == "" {
			continue
		}
		n.Devices++
		of := whose(t.DeviceID, t.Name)
		d := down[of]
		t.DownS = d.Down(&rules).Len() / 1000
		n.DownS += t.DownS
		// Of two that were called the same it counts once.
		delete(down, of)
	}
	n.Rooms = int64(len(rooms))
	if r.StartedAt == nil {
		return
	}
	end := at
	if r.EndedAt != nil {
		end = int64(*r.EndedAt)
	}
	n.LastedS = max(0, end-int64(*r.StartedAt)) / 1000
	if r.NoticedAt != nil {
		v := max(0, int64(*r.NoticedAt-*r.StartedAt)) / 1000
		n.NoticedS = &v
	}
}

// workLink is a work order with the day that it was done.
type workLink struct {
	model.RCALink
	day string
}

func workLinks(ctx context.Context, q querier, ids []int64) (map[int64]workLink, error) {
	out := map[int64]workLink{}
	if len(ids) == 0 {
		return out, nil
	}
	zone, err := zoneOf(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, "SELECT id, title, state, coalesce(done_at, updated_at) FROM work_orders WHERE id IN ("+inList(ids)+")")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var l workLink
		var at model.Millis
		if err := rows.Scan(&l.ID, &l.Name, &l.State, &at); err != nil {
			rows.Close()
			return nil, err
		}
		l.day = model.Day(at.Time(), zone)
		out[l.ID] = l
	}
	return out, closeRows(rows)
}

func rmaLinks(ctx context.Context, q querier, ids []int64) (map[int64]model.RCALink, error) {
	out := map[int64]model.RCALink{}
	if len(ids) == 0 {
		return out, nil
	}
	list, err := queryAll[model.RMA](ctx, q, selectFrom[model.RMA]("rmas")+" WHERE id IN ("+inList(ids)+")")
	for i := range list {
		r := &list[i]
		r.Fill("")
		out[r.ID] = model.RCALink{ID: r.ID, Name: r.Name, State: r.Stage}
	}
	return out, err
}

// GetRCA is one report with its timeline, the returns of its devices since, and the reports that have something in common
// with it. Only with private has it the words of kernels.
func (s *Store) GetRCA(ctx context.Context, q querier, id int64, measure string, private bool) (*model.RCA, error) {
	r, err := queryOne[model.RCA](ctx, q, selectFrom[model.RCA]("rcas")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	day, err := today(ctx, q)
	if err != nil {
		return nil, err
	}
	one := []model.RCA{*r}
	if err := fillRCAs(ctx, q, one, day, measure); err != nil {
		return nil, err
	}
	r = &one[0]
	if r.Entries, err = queryAll[model.RCAEntry](ctx, q, selectFrom[model.RCAEntry]("rca_entries")+" WHERE rca_id = ? ORDER BY at, id", id); err != nil {
		return nil, err
	}
	if !private {
		r.HidePrivate()
	}
	if confined(ctx) {
		if err := errors.Join(hideWork(ctx, q, r.Entries), hideIssues(ctx, q, r.Entries)); err != nil {
			return nil, err
		}
	}
	if r.Alike, err = alikeTo(ctx, q, r); err != nil {
		return nil, err
	}
	r.Returns, err = returnsOf(ctx, q, r)
	return r, err
}

// hideWork takes out of a timeline what the work and the maintenance windows were that somebody of some places does not see:
// those may be of other places besides. One that is there no more is of nobody's places.
func hideWork(ctx context.Context, q querier, list []model.RCAEntry) error {
	for kind, table := range map[string]string{"work": "work_orders", "window": "quiet_times"} {
		var named []int64
		for i := range list {
			if list[i].Kind == kind && list[i].Said != nil {
				named = append(named, list[i].Said.ID)
			}
		}
		if len(named) == 0 {
			continue
		}
		there, err := ids(ctx, q, "SELECT id FROM "+table+" WHERE id IN ("+inList(named)+")")
		if err != nil {
			return err
		}
		for i := range list {
			if e := &list[i]; e.Kind == kind && e.Said != nil && !slices.Contains(there, e.Said.ID) {
				e.Said.ID, e.Said.Name, e.Actor = 0, "", ""
			}
		}
	}
	return nil
}

// hideIssues is hidePower for the lines of a timeline.
func hideIssues(ctx context.Context, q querier, list []model.RCAEntry) error {
	var named []int64
	for i := range list {
		if s := list[i].Said; s != nil && s.Issue != nil && slices.Contains(health.ChainCodes, s.Issue.Code) {
			named = append(named, s.IssueID)
		}
	}
	if len(named) == 0 {
		return nil
	}
	now, err := issuesNow(ctx, q, named)
	if err != nil {
		return err
	}
	for i := range list {
		s := list[i].Said
		if s == nil {
			continue
		}
		var told *model.RMAIssue
		if n := now[s.IssueID]; n.there {
			told = &n.issue
		}
		s.Issue = hidePower(s.Issue, told)
	}
	return nil
}

// returnsOf are the returns of the devices of a report since it began, and those of its issues.
func returnsOf(ctx context.Context, q querier, r *model.RCA) ([]model.RCALink, error) {
	devices, issues := devicesIn(r.Things), issueIDs(r.Issues)
	if len(devices) == 0 || r.StartedAt == nil {
		return nil, nil
	}
	zone, err := zoneOf(ctx, q)
	if err != nil {
		return nil, err
	}
	of, err := ids(ctx, q, "SELECT DISTINCT t.id FROM rmas t JOIN rma_items i ON i.rma_id = t.id WHERE i.device_id IN ("+inList(devices)+") AND (i.issue_id IN ("+inList(issues)+") OR t.requested_on >= ? OR t.requested_on IS NULL AND t.created_at >= ?) ORDER BY t.id LIMIT 50",
		model.Day(r.StartedAt.Time(), zone), *r.StartedAt)
	if err != nil || len(of) == 0 {
		return nil, err
	}
	links, err := rmaLinks(ctx, q, of)
	out := []model.RCALink{}
	for _, id := range sortedKeys(links) {
		out = append(out, links[id])
	}
	return out, err
}

// devicesIn are the devices that a report is of, each once.
func devicesIn(list []model.RCAThing) []int64 {
	var out []int64
	for _, t := range list {
		if t.DeviceID != nil && !slices.Contains(out, *t.DeviceID) {
			out = append(out, *t.DeviceID)
		}
	}
	return out
}

func issueIDs(list []model.RCAIssue) []int64 {
	out := make([]int64, len(list))
	for i := range list {
		out[i] = list[i].IssueID
	}
	return out
}

// checkRCA tidies a report: it reads what its issues say, adds their devices to what it is of, and takes from those what
// they are.
func (s *Store) checkRCA(ctx context.Context, tx *sql.Tx, in *model.RCAInput, was *model.RCA) error {
	for _, v := range []*string{&in.Title, &in.Summary, &in.Impact, &in.Lessons} {
		*v = strings.TrimSpace(*v)
	}
	if in.Title = strings.Join(strings.Fields(in.Title), " "); in.Title == "" {
		return &FieldError{Code: "required", Field: "title", Detail: "a report needs a line that says what happened"}
	}
	in.State, in.Severity = firstOf(in.State, model.RCADraft), firstOf(in.Severity, "major")
	if err := s.takeIssues(ctx, tx, in, was); err != nil {
		return err
	}
	if was == nil {
		start, noticed, end := timesOfIssues(in.Issues)
		if in.StartedAt == nil {
			in.StartedAt = start
			if in.NoticedAt == nil {
				in.NoticedAt = noticed
			}
			if in.EndedAt == nil {
				in.EndedAt = end
			}
		}
	}
	now := model.Now()
	// A clock that is a little ahead is no reason to refuse what somebody wrote down.
	late := now + model.Millis(time.Hour/time.Millisecond)
	switch {
	case in.StartedAt == nil:
		return &FieldError{Code: "required", Field: "started_at", Detail: "a report without issues needs when it began"}
	case *in.StartedAt > late:
		return &FieldError{Code: "invalid", Field: "started_at", Detail: "it has not begun yet"}
	case in.EndedAt != nil && *in.EndedAt < *in.StartedAt:
		return &FieldError{Code: "invalid", Field: "ended_at", Detail: "it was over before it began"}
	case in.EndedAt != nil && *in.EndedAt > late:
		return &FieldError{Code: "invalid", Field: "ended_at", Detail: "that time has not come yet"}
	case in.NoticedAt != nil && *in.NoticedAt > late:
		return &FieldError{Code: "invalid", Field: "noticed_at", Detail: "that time has not come yet"}
	}
	if err := s.takeThings(ctx, tx, in); err != nil {
		return err
	}
	for i := range in.Causes {
		c := &in.Causes[i]
		c.Text, c.Role, c.Kind = strings.TrimSpace(c.Text), firstOf(c.Role, "root"), firstOf(c.Kind, "unknown")
		if c.Text == "" {
			return &FieldError{Code: "required", Field: "causes", Detail: "a cause needs what it was"}
		}
		whys := model.Lines{}
		for _, w := range c.Whys {
			if w = strings.TrimSpace(w); w != "" {
				whys = append(whys, w)
			}
		}
		c.Whys = whys
	}
	day, err := today(ctx, tx)
	if err != nil {
		return err
	}
	for i := range in.Actions {
		a := &in.Actions[i]
		a.Text, a.Owner, a.Kind = strings.TrimSpace(a.Text), strings.TrimSpace(a.Owner), firstOf(a.Kind, "prevent")
		if a.Text == "" {
			return &FieldError{Code: "required", Field: "actions", Detail: "an action needs what is to be done"}
		}
		if err := cleanDay(&a.DueOn, "due_on"); err != nil {
			return err
		}
		if err := doneDay(&a.DoneOn, "done_on", day); err != nil {
			return err
		}
		// What the report has named already stays, also where somebody else named it who sees more.
		if !linked(was, a.WorkOrderID, func(a *model.RCAAction) *int64 { return a.WorkOrderID }) {
			if err := mustExist(ctx, tx, "work_orders", a.WorkOrderID, "work_order_id"); err != nil {
				return err
			}
		}
		if !linked(was, a.RMAID, func(a *model.RCAAction) *int64 { return a.RMAID }) {
			if err := mustExist(ctx, tx, "rmas", a.RMAID, "rma_id"); err != nil {
				return err
			}
		}
	}
	return nil
}

// linked is whether an action of a report has a link already.
func linked(was *model.RCA, id *int64, of func(a *model.RCAAction) *int64) bool {
	return was != nil && id != nil && slices.ContainsFunc(was.Actions, func(a model.RCAAction) bool { v := of(&a); return v != nil && *v == *id })
}

// takeIssues reads what the issues of a report say. One that it has already stays as it was kept when it is there no more.
func (s *Store) takeIssues(ctx context.Context, tx *sql.Tx, in *model.RCAInput, was *model.RCA) error {
	kept := map[int64]model.RCAIssue{}
	// What is kept is what it says to those who see all of it: each reader is told their part of that (hidePower).
	everyone := Everything(ctx)
	if was != nil {
		had, err := rcaPart[model.RCAIssue](everyone, tx, "rca_issues", "issue_id", []int64{was.ID})
		if err != nil {
			return err
		}
		for _, i := range had[was.ID] {
			kept[i.IssueID] = i
		}
	}
	now := model.Now()
	named := issueIDs(in.Issues)
	theirs, err := ids(ctx, seen{tx}, "SELECT i.id FROM issues i WHERE i.id IN ("+inList(slices.Clone(named))+")")
	if err != nil {
		return err
	}
	list, err := scanIssues(everyone, tx, issueQuery+" WHERE i.id IN ("+inList(slices.Clone(theirs))+")", now, now)
	if err != nil {
		return err
	}
	there := map[int64]*model.Issue{}
	for i := range list {
		there[list[i].ID] = &list[i]
	}
	out := []model.RCAIssue{}
	done := map[int64]bool{}
	for _, id := range named {
		if done[id] {
			continue
		}
		done[id] = true
		if i := there[id]; i != nil {
			v := model.RCAIssue{IssueID: id, DeviceName: i.DeviceName, Code: i.Code, OpenedAt: i.OpenedAt, AckedAt: i.AckedAt, ClosedAt: i.ClosedAt}
			said := saidBy(i)
			if v.Issue = &said; i.DeviceID != 0 {
				v.DeviceID = &i.DeviceID
			} else if i.RoomID != nil {
				in.Things = append(in.Things, model.RCAThing{RoomID: i.RoomID})
			}
			out = append(out, v)
			continue
		}
		v, ok := kept[id]
		if !ok {
			return &FieldError{Code: "not_found", Field: "issues", Detail: fmt.Sprintf("there is no issue with id %d", id)}
		}
		out = append(out, v)
	}
	slices.SortStableFunc(out, func(a, b model.RCAIssue) int {
		return cmp.Or(cmp.Compare(a.OpenedAt, b.OpenedAt), cmp.Compare(a.IssueID, b.IssueID))
	})
	in.Issues = out
	return nil
}

// timesOfIssues are when the first of some issues began, when the first was known of, and when the last was over if all are.
func timesOfIssues(list []model.RCAIssue) (start, noticed, end *model.Millis) {
	for i := range list {
		v := &list[i]
		if start == nil || v.OpenedAt < *start {
			start = &v.OpenedAt
		}
		if v.AckedAt != nil && (noticed == nil || *v.AckedAt < *noticed) {
			noticed = v.AckedAt
		}
		if v.ClosedAt != nil && (end == nil || *v.ClosedAt > *end) {
			end = v.ClosedAt
		}
	}
	if slices.ContainsFunc(list, func(i model.RCAIssue) bool { return i.ClosedAt == nil }) {
		end = nil
	}
	return start, noticed, end
}

// takeThings looks at what a report is of: each once, the devices of its issues among them, as they are now.
func (s *Store) takeThings(ctx context.Context, tx *sql.Tx, in *model.RCAInput) error {
	for _, i := range in.Issues {
		if i.DeviceID != nil {
			in.Things = append(in.Things, model.RCAThing{DeviceID: i.DeviceID})
		}
	}
	out := []model.RCAThing{}
	has := func(t *model.RCAThing) bool {
		return slices.ContainsFunc(out, func(o model.RCAThing) bool {
			if t.DeviceID != nil {
				return o.DeviceID != nil && *o.DeviceID == *t.DeviceID
			}
			return o.DeviceID == nil && o.Name == t.Name && (o.RoomID != nil || t.RoomID != nil || o.Place == t.Place) && (o.RoomID == nil) == (t.RoomID == nil) && (o.RoomID == nil || *o.RoomID == *t.RoomID)
		})
	}
	var fresh []int64
	for i := range in.Things {
		t := in.Things[i]
		t.Name, t.Model, t.Place = strings.TrimSpace(t.Name), strings.TrimSpace(t.Model), strings.TrimSpace(t.Place)
		if has(&t) {
			continue
		}
		// A room that is deleted since has where it was left.
		if t.DeviceID == nil && t.RoomID == nil && t.Name == "" && t.Place == "" {
			return &FieldError{Code: "required", Field: "things", Detail: "say which device or which room"}
		}
		if t.DeviceID != nil {
			fresh = append(fresh, *t.DeviceID)
		} else if err := mustExist(ctx, tx, "rooms", t.RoomID, "room_id"); err != nil {
			return err
		}
		out = append(out, t)
	}
	if len(out) > model.MostRCAThings {
		return &FieldError{Code: "invalid", Field: "things", Detail: fmt.Sprintf("a report is of %d devices and rooms at most", model.MostRCAThings)}
	}
	where, err := standing(ctx, seen{tx}, slices.Clone(fresh))
	if err != nil {
		return err
	}
	called, err := modelsOf(ctx, seen{tx}, fresh)
	if err != nil {
		return err
	}
	for i := range out {
		t := &out[i]
		if t.DeviceID == nil {
			continue
		}
		d, ok := called[*t.DeviceID]
		if !ok {
			return &FieldError{Code: "not_found", Field: "device_id", Detail: fmt.Sprintf("there is no device with id %d", *t.DeviceID)}
		}
		w := where[*t.DeviceID]
		t.Name, t.Model, t.RoomID, t.Place = d[0], d[1], w.room, w.words
	}
	in.Things = out
	return nil
}

// modelsOf are the name and the model of devices, what is recorded before what was seen.
func modelsOf(ctx context.Context, q querier, ids []int64) (map[int64][2]string, error) {
	out := map[int64][2]string{}
	for part := range slices.Chunk(ids, 1000) {
		in := inList(slices.Clone(part))
		saw := map[int64]map[string]string{}
		if err := each(ctx, q, "SELECT device_id, key, ifnull(json_extract(value, '$'), '') FROM facts WHERE device_id IN ("+in+") AND key IN ('system.manufacturer', 'system.product', 'bmc.system.manufacturer', 'bmc.system.model')", nil, func(rows *sql.Rows) error {
			var id int64
			var key, value string
			if err := rows.Scan(&id, &key, &value); err != nil {
				return err
			}
			if saw[id] == nil {
				saw[id] = map[string]string{}
			}
			saw[id][key] = value
			return nil
		}); err != nil {
			return nil, err
		}
		if err := each(ctx, q, "SELECT id, name, recorded_manufacturer, recorded_model FROM devices WHERE id IN ("+in+")", nil, func(rows *sql.Rows) error {
			var id int64
			var name, maker, kind string
			if err := rows.Scan(&id, &name, &maker, &kind); err != nil {
				return err
			}
			f := saw[id]
			maker, kind = firstOf(maker, f["system.manufacturer"], f["bmc.system.manufacturer"]), firstOf(kind, f["system.product"], f["bmc.system.model"])
			out[id] = [2]string{name, strings.TrimSpace(maker + " " + kind)}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// writeRCAParts replaces what a report is of, its issues, causes and actions.
func writeRCAParts(ctx context.Context, tx *sql.Tx, id int64, in *model.RCAInput) error {
	for _, t := range []string{"rca_things", "rca_issues", "rca_causes", "rca_actions"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+t+" WHERE rca_id = ?", id); err != nil {
			return err
		}
	}
	for i := range in.Things {
		in.Things[i].Of = id
	}
	for i := range in.Issues {
		in.Issues[i].Of = id
	}
	for i := range in.Causes {
		in.Causes[i].Of = id
	}
	for i := range in.Actions {
		in.Actions[i].Of = id
	}
	return cmp.Or(writeParts(ctx, tx, "rca_things", in.Things, true), writeParts(ctx, tx, "rca_issues", in.Issues, false),
		writeParts(ctx, tx, "rca_causes", in.Causes, true), writeParts(ctx, tx, "rca_actions", in.Actions, true))
}

// writeParts writes rows of a report, in their order where the table has one.
func writeParts[T any](ctx context.Context, tx *sql.Tx, table string, list []T, ordered bool) error {
	var b batch
	for i := range list {
		cols, args := values(&list[i])
		more := ""
		if ordered {
			more, args = ", seq", append(args, i)
		}
		if i == 0 {
			b = batch{tx: tx, into: "INSERT INTO " + table + " (" + names(cols) + more + ")"}
		}
		if err := b.add(ctx, args...); err != nil {
			return err
		}
	}
	if len(list) == 0 {
		return nil
	}
	return b.write(ctx)
}

// rcaRow is the stored part of a report.
type rcaRow struct {
	model.RCAInput
	DoneAt *model.Millis `db:"done_at"`
}

// CreateRCA writes down a report and fills in its timeline.
func (s *Store) CreateRCA(ctx context.Context, tx *sql.Tx, in *model.RCAInput) (int64, error) {
	if err := s.checkRCA(ctx, tx, in, nil); err != nil {
		return 0, err
	}
	row := struct {
		rcaRow
		UserID *int64 `db:"user_id"`
	}{rcaRow: rcaRow{RCAInput: *in}}
	if in.State == model.RCADone {
		now := model.Now()
		row.DoneAt = &now
	}
	if w, ok := writerOf(ctx); ok && w.UserID != 0 {
		row.UserID = &w.UserID
	}
	id, err := insertPart(ctx, tx, "rcas", &row)
	if err != nil {
		return 0, err
	}
	if err := writeRCAParts(ctx, tx, id, in); err != nil {
		return 0, err
	}
	// It is of the places of its things, which are there from here on.
	if err := stays(ctx, tx, "rcas", id); err != nil {
		return 0, err
	}
	return id, s.GatherRCA(ctx, tx, id)
}

// UpdateRCA replaces a report if it is still at version. Where it is of other things or of another time, its timeline is
// filled in again.
func (s *Store) UpdateRCA(ctx context.Context, tx *sql.Tx, id, version int64, in *model.RCAInput) error {
	if err := mayChange(ctx, tx, "rcas", id); err != nil {
		return err
	}
	was, err := s.GetRCA(ctx, seen{tx}, id, "", true)
	if err != nil {
		return err
	}
	if was.Version != version {
		return &VersionError{Current: was}
	}
	if in.StartedAt == nil {
		in.StartedAt = was.StartedAt
	}
	if err := s.checkRCA(ctx, tx, in, was); err != nil {
		return err
	}
	row := rcaRow{RCAInput: *in, DoneAt: was.DoneAt}
	switch {
	case in.State != model.RCADone:
		row.DoneAt = nil
	case was.State != model.RCADone:
		now := model.Now()
		row.DoneAt = &now
	}
	// That an action is done by its work order is said anew each time: written down it would stay when that is opened again.
	for i := range in.Actions {
		a := &in.Actions[i]
		if a.WorkOrderID == nil || a.DoneOn == nil {
			continue
		}
		for _, o := range was.Actions {
			if o.WorkOrderID != nil && *o.WorkOrderID == *a.WorkOrderID && o.Work != nil && o.Work.State == "done" && o.DoneOn != nil && *o.DoneOn == *a.DoneOn {
				a.DoneOn = nil
				break
			}
		}
	}
	if err := writeRCAParts(ctx, tx, id, in); err != nil {
		return err
	}
	if err := updateAsked(ctx, tx, "rcas", id, version, &row, func() (any, error) { return s.GetRCA(ctx, seen{tx}, id, "", true) }); err != nil {
		return err
	}
	if sameSpan(was, in) && slices.Equal(devicesIn(was.Things), devicesIn(in.Things)) && slices.Equal(issueIDs(was.Issues), issueIDs(in.Issues)) {
		return nil
	}
	return s.GatherRCA(ctx, tx, id)
}

// sameSpan is whether a report is still of the time that it was.
func sameSpan(was *model.RCA, in *model.RCAInput) bool {
	same := func(a, b *model.Millis) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
	return same(was.StartedAt, in.StartedAt) && same(was.EndedAt, in.EndedAt)
}

// StepRCAAction changes one action of a report, the nr-th from 1, where the report is still at version.
func (s *Store) StepRCAAction(ctx context.Context, tx *sql.Tx, id, version int64, nr int, step *model.RCAActionStep) error {
	r, err := s.GetRCA(ctx, seen{tx}, id, "", true)
	if err != nil {
		return err
	}
	if nr < 1 || nr > len(r.Actions) {
		return ErrNotFound
	}
	in := r.RCAInput
	a := &in.Actions[nr-1]
	if step.DoneOn != nil {
		a.DoneOn = step.DoneOn
	}
	if step.Done != nil {
		switch {
		case !*step.Done:
			a.DoneOn = nil
		case a.DoneOn == nil:
			day, err := today(ctx, tx)
			if err != nil {
				return err
			}
			a.DoneOn = &day
		}
	}
	if step.Owner != nil {
		a.Owner = *step.Owner
	}
	if step.DueOn != nil {
		a.DueOn = step.DueOn
	}
	link := func(to **int64, v *int64) {
		if v != nil {
			if *to = v; *v == 0 {
				*to = nil
			}
		}
	}
	link(&a.WorkOrderID, step.WorkOrderID)
	link(&a.RMAID, step.RMAID)
	return s.UpdateRCA(ctx, tx, id, version, &in)
}

// DeleteRCA deletes a report with its timeline.
func (s *Store) DeleteRCA(ctx context.Context, tx *sql.Tx, id, version int64) error {
	return deleteRow(ctx, tx, "rcas", id, version, func() (any, error) { return s.GetRCA(ctx, seen{tx}, id, "", true) })
}

// loses readies the reports and the returns that name something for its being deleted. They have a new version then: whoever has
// one of them open gets their change put onto what it is without that, and is not told that there is no such thing.
func loses(ctx context.Context, tx *sql.Tx, what string, id int64) error {
	for _, query := range map[string][]string{
		"device": {"UPDATE rcas SET version = version + 1 WHERE id IN (SELECT rca_id FROM rca_things WHERE device_id = ?)",
			"UPDATE rmas SET version = version + 1 WHERE id IN (SELECT rma_id FROM rma_items WHERE device_id = ?)"},
		// A whole room is kept by its name.
		"room": {"UPDATE rca_things SET place = (SELECT m.name FROM rooms m WHERE m.id = rca_things.room_id) WHERE room_id = ? AND device_id IS NULL AND name = ''",
			"UPDATE rcas SET version = version + 1 WHERE id IN (SELECT rca_id FROM rca_things WHERE room_id = ?)"},
		"rma":  {"UPDATE rcas SET version = version + 1 WHERE id IN (SELECT rca_id FROM rca_actions WHERE rma_id = ?)"},
		"work": {"UPDATE rcas SET version = version + 1 WHERE id IN (SELECT rca_id FROM rca_actions WHERE work_order_id = ?)"},
	}[what] {
		if _, err := tx.ExecContext(ctx, query, id); err != nil {
			return err
		}
	}
	return nil
}

// RCATasks are the actions of all reports: those to be done first, by their day, and then those done, the last first.
func (s *Store) RCATasks(ctx context.Context, q querier, f RCAFilter, state string) ([]model.RCATask, error) {
	list, err := s.ListRCAs(ctx, q, f)
	if err != nil {
		return nil, err
	}
	out := []model.RCATask{}
	for i := range list {
		r := &list[i]
		for j, a := range r.Actions {
			t := model.RCATask{RCAAction: a, RCA: model.RCALink{ID: r.ID, Name: r.Title, State: r.State}, Nr: j + 1, Severity: r.Severity, Done: a.DoneOn != nil, Version: r.Version}
			if state == "open" && t.Done || state == "done" && !t.Done || state == "late" && !t.Late {
				continue
			}
			out = append(out, t)
		}
	}
	// A large day stands for none, and comes last of those to be done.
	day := func(d *string) string {
		if d == nil {
			return "9"
		}
		return *d
	}
	slices.SortStableFunc(out, func(a, b model.RCATask) int {
		switch {
		case a.Done != b.Done:
			if a.Done {
				return 1
			}
			return -1
		case a.Done:
			return cmp.Compare(*b.DoneOn, *a.DoneOn)
		}
		return cmp.Compare(day(a.DueOn), day(b.DueOn))
	})
	return out, nil
}
