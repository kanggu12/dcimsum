package store

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/facts"
	"github.com/kanggu12/dcimsum/internal/model"
)

// The timeline of a report: what the histories have of its devices around the time of it. It is copied into the report, as
// the histories have an end and a report does not.

// How far back from when something began each history is looked through. What was changed last is the first thing that
// somebody asks for, and was often changed days before.
const (
	gatherLogs    = hourMS
	gatherOrders  = 24 * hourMS
	gatherChanges = 7 * 24 * hourMS
	// gatherAfter is how long past its end all of them are.
	gatherAfter = hourMS / 2
	// mostSaid is how long a value is at most to be kept with the line that says it changed.
	mostSaid = 2000
)

// unasked are the kinds of issues that nothing goes wrong by: a warranty that ends, a check that is due.
func unasked(code string) bool {
	return strings.HasPrefix(code, "life.") || strings.HasPrefix(code, "check.")
}

// gathered is a line that was found, with what it is taken from.
func gathered(ref string, at model.Millis, kind string, device *int64, name, level string, said model.RCASaid) model.RCAEntry {
	return model.RCAEntry{Ref: &ref, At: at, Kind: kind, DeviceID: device, DeviceName: name, Level: level, Said: &said}
}

// GatherRCA fills in the timeline of a report: what it does not have yet is added, and what is no longer of its time goes,
// but for what somebody marked. What people wrote, and what they said of a line, stays.
func (s *Store) GatherRCA(ctx context.Context, tx *sql.Tx, id int64) error {
	if err := mayChange(ctx, tx, "rcas", id); err != nil {
		return err
	}
	// It has the same lines whoever has it filled in. What somebody may not see of them is left out when it is read (GetRCA).
	ctx = Everything(ctx)
	q := seen{tx}
	r, err := s.GetRCA(ctx, q, id, "", true)
	if err != nil {
		return err
	}
	found, err := gatherAll(ctx, q, r)
	if err != nil {
		return err
	}
	at := map[string]bool{}
	for i := range found {
		at[*found[i].Ref] = true
	}
	has := map[string]*model.RCAEntry{}
	var gone []int64
	kept := 0
	for i := range r.Entries {
		e := &r.Entries[i]
		if e.Ref != nil {
			if !at[*e.Ref] && !e.Pinned && !staysIn(r, e, at) {
				gone = append(gone, e.ID)
				continue
			}
			has[*e.Ref] = e
		}
		kept++
	}
	for part := range slices.Chunk(gone, 1000) {
		if _, err := tx.ExecContext(ctx, "DELETE FROM rca_entries WHERE id IN ("+inList(slices.Clone(part))+")"); err != nil {
			return err
		}
	}
	var fresh []model.RCAEntry
	for _, e := range found {
		was := has[*e.Ref]
		if was == nil {
			fresh = append(fresh, e)
			continue
		}
		// The same line may say more by now: how often it was there, how far the work is.
		if a, b := jsonText(was.Said), jsonText(e.Said); a != b || was.At != e.At {
			if _, err := tx.ExecContext(ctx, "UPDATE rca_entries SET said = ?, at = ?, level = ? WHERE id = ?", e.Said, e.At, e.Level, was.ID); err != nil {
				return err
			}
		}
	}
	left := 0
	if room := max(0, model.MostRCAEntries-kept); len(fresh) > room {
		left, fresh = len(fresh)-room, fresh[:room]
	}
	b := batch{tx: tx, into: "INSERT INTO rca_entries (rca_id, at, kind, ref, device_id, device_name, level, said, actor, private)"}
	for _, e := range fresh {
		if err := b.add(ctx, id, e.At, e.Kind, *e.Ref, e.DeviceID, e.DeviceName, e.Level, e.Said, e.Actor, e.Private); err != nil {
			return err
		}
	}
	if len(fresh) > 0 {
		if err := b.write(ctx); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, "UPDATE rcas SET gathered_at = ?, left_out = ? WHERE id = ?", model.Now(), left, id)
	return err
}

// staysIn is whether a line that the histories do not have now belongs into the timeline of a report all the same, as they
// have an end: it is of its time and of one of its devices, or of an issue that is the report's.
func staysIn(r *model.RCA, e *model.RCAEntry, found map[string]bool) bool {
	back := int64(gatherLogs)
	switch e.Kind {
	case "power":
		back = gatherOrders
	case "change", "work":
		back = gatherChanges
	case "issue_opened", "issue_acked", "issue_closed":
		if e.Said == nil || found[fmt.Sprintf("issue:%d:opened", e.Said.IssueID)] {
			// The issue is there, and this is no longer so: somebody took back that they know of it.
			return false
		}
		if slices.Contains(issueIDs(r.Issues), e.Said.IssueID) {
			return true
		}
	}
	return int64(e.At) >= int64(*r.StartedAt)-back && int64(e.At) <= gatherEnd(r) && (e.DeviceID == nil || slices.Contains(devicesIn(r.Things), *e.DeviceID))
}

func jsonText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// gatherEnd is until when the histories are of a report.
func gatherEnd(r *model.RCA) int64 {
	if r.EndedAt != nil {
		return int64(*r.EndedAt) + gatherAfter
	}
	return int64(model.Now()) + hourMS
}

// gatherAll reads the histories for a report, what says most first: of a timeline that gets too long the last of it is
// left out.
func gatherAll(ctx context.Context, q querier, r *model.RCA) ([]model.RCAEntry, error) {
	devices := devicesIn(r.Things)
	if r.StartedAt == nil {
		return nil, nil
	}
	start, to := int64(*r.StartedAt), gatherEnd(r)
	in := inList(slices.Clone(devices))
	out, err := gatherIssues(ctx, q, r, in, start-gatherLogs, to)
	if err != nil || len(devices) == 0 {
		return out, err
	}
	for _, read := range []func() ([]model.RCAEntry, error){
		func() ([]model.RCAEntry, error) { return gatherPower(ctx, q, in, start-gatherOrders, to) },
		func() ([]model.RCAEntry, error) { return gatherWork(ctx, q, in, start-gatherChanges, to) },
		func() ([]model.RCAEntry, error) { return gatherWindows(ctx, q, in, start-gatherLogs, to) },
		func() ([]model.RCAEntry, error) { return gatherFacts(ctx, q, in, start-gatherChanges, to) },
		func() ([]model.RCAEntry, error) { return gatherEvents(ctx, q, in, start-gatherLogs, to) },
	} {
		more, err := read()
		if err != nil {
			return nil, err
		}
		out = append(out, more...)
	}
	return out, nil
}

// gatherIssues are the issues of a report, and the others that its devices had meanwhile: when each began, when somebody
// said that they knew, and when it was over.
func gatherIssues(ctx context.Context, q querier, r *model.RCA, devices string, from, to int64) ([]model.RCAEntry, error) {
	now := model.Now()
	list, err := scanIssues(ctx, q, issueQuery+" WHERE i.id IN ("+inList(issueIDs(r.Issues))+") OR i.device_id IN ("+devices+") AND i.opened_at >= ? AND i.opened_at <= ? ORDER BY i.opened_at, i.id LIMIT 400", now, now, from, to)
	if err != nil {
		return nil, err
	}
	var out []model.RCAEntry
	for i := range list {
		v := &list[i]
		own := slices.Contains(issueIDs(r.Issues), v.ID)
		if !own && unasked(v.Code) {
			continue
		}
		var device *int64
		if v.DeviceID != 0 {
			device = &v.DeviceID
		}
		said := saidBy(v)
		name := firstOf(v.DeviceName, v.RackName, v.RoomName)
		add := func(what string, at model.Millis, by, note string) {
			e := gathered(fmt.Sprintf("issue:%d:%s", v.ID, what), at, "issue_"+what, device, name, v.Level, model.RCASaid{IssueID: v.ID, Issue: &said})
			e.Actor, e.Said.Name = by, note
			out = append(out, e)
		}
		add("opened", v.OpenedAt, "", "")
		if v.AckedAt != nil {
			add("acked", *v.AckedAt, v.AckedBy, v.AckNote)
		}
		if v.ClosedAt != nil {
			add("closed", *v.ClosedAt, "", "")
		}
	}
	return out, nil
}

// gatherPower are the orders to turn the devices on and off that went out, and those that failed.
func gatherPower(ctx context.Context, q querier, devices string, from, to int64) ([]model.RCAEntry, error) {
	var out []model.RCAEntry
	err := each(ctx, q, `SELECT a.id, a.device_id, d.name, a.action, a.state, a.actor, coalesce(a.sent_at, a.created_at) FROM power_actions a JOIN devices d ON d.id = a.device_id
		WHERE a.device_id IN (`+devices+`) AND a.created_at >= ? AND a.created_at <= ? AND a.action NOT IN ('identify_on', 'identify_off', 'boot') AND a.state IN ('running', 'confirmed', 'sent', 'failed', 'interrupted')
		ORDER BY a.created_at, a.id LIMIT 200`, []any{from, to}, func(rows *sql.Rows) error {
		var id, device int64
		var name, action, state, actor string
		var at model.Millis
		if err := rows.Scan(&id, &device, &name, &action, &state, &actor, &at); err != nil {
			return err
		}
		e := gathered(fmt.Sprintf("power:%d", id), at, "power", &device, name, map[bool]string{true: "warning", false: "info"}[state == "failed"], model.RCASaid{Kind: action, State: state})
		e.Actor = actor
		out = append(out, e)
		return nil
	})
	return out, err
}

// gatherWork are the work orders with a step that was done to the devices or in a rack of theirs: somebody was there.
func gatherWork(ctx context.Context, q querier, devices string, from, to int64) ([]model.RCAEntry, error) {
	var out []model.RCAEntry
	err := each(ctx, q, `SELECT w.id, w.title, w.state, max(s.done_at), max(s.done_by), count(*) FROM work_orders w JOIN work_steps s ON s.work_order_id = w.id
		WHERE s.done_at >= ? AND s.done_at <= ? AND s.id IN (SELECT g.step_id FROM work_step_things g WHERE g.kind = 'device' AND g.thing_id IN (`+devices+`)
			OR g.kind = 'rack' AND g.thing_id IN (SELECT d.rack_id FROM devices d WHERE d.id IN (`+devices+`)))
		GROUP BY w.id, w.title, w.state ORDER BY w.id LIMIT 50`, []any{from, to}, func(rows *sql.Rows) error {
		said := model.RCASaid{}
		var at model.Millis
		var by string
		if err := rows.Scan(&said.ID, &said.Name, &said.State, &at, &by, &said.Times); err != nil {
			return err
		}
		e := gathered(fmt.Sprintf("work:%d", said.ID), at, "work", nil, "", "info", said)
		e.Actor = by
		out = append(out, e)
		return nil
	})
	return out, err
}

// gatherWindows are the maintenance windows that held for the devices.
func gatherWindows(ctx context.Context, q querier, devices string, from, to int64) ([]model.RCAEntry, error) {
	var out []model.RCAEntry
	err := each(ctx, q, "SELECT DISTINCT q.id, q.reason, q.created_by, q.starts_at, q.ends_at FROM quiet_times q CROSS JOIN devices d ON 1 = 1 LEFT JOIN racks r ON r.id = d.rack_id LEFT JOIN rooms m ON m.id = "+roomOf+
		" WHERE d.id IN ("+devices+") AND q.starts_at <= ? AND q.ends_at >= ? AND "+quietCovers+" ORDER BY q.starts_at LIMIT 20", []any{to, from}, func(rows *sql.Rows) error {
		said := model.RCASaid{}
		var at model.Millis
		var by string
		if err := rows.Scan(&said.ID, &said.Name, &by, &at, &said.Until); err != nil {
			return err
		}
		e := gathered(fmt.Sprintf("window:%d:%d", said.ID, at), at, "window", nil, "", "info", said)
		e.Actor = by
		out = append(out, e)
		return nil
	})
	return out, err
}

// gatherFacts are the values of the devices that changed: a version, a part, an address. That one was read for the first time
// is no change of the device.
func gatherFacts(ctx context.Context, q querier, devices string, from, to int64) ([]model.RCAEntry, error) {
	var out []model.RCAEntry
	// That a device was turned on or off is in the lines of its logs.
	err := each(ctx, q, `SELECT c.id, c.device_id, d.name, c.key, c.old_value, c.new_value, c.at FROM fact_changes c JOIN devices d ON d.id = c.device_id
		WHERE c.device_id IN (`+devices+`) AND c.at >= ? AND c.at <= ? AND c.key <> 'bmc.power_state' AND c.old_value IS NOT NULL ORDER BY c.at DESC, c.id DESC LIMIT 200`, []any{from, to}, func(rows *sql.Rows) error {
		var id, device int64
		var name string
		var before, after model.RawJSON
		said := model.RCASaid{}
		var at model.Millis
		if err := rows.Scan(&id, &device, &name, &said.Key, &before, &after, &at); err != nil {
			return err
		}
		// The report is read by more people than the columns that are for operators alone.
		said.Old, said.New = model.RawJSON(facts.WithoutPrivate(said.Key, before)), model.RawJSON(facts.WithoutPrivate(said.Key, after))
		if len(said.Old) > mostSaid || len(said.New) > mostSaid {
			said.Old, said.New = nil, nil
		} else if bytes.Equal(said.Old, said.New) {
			return nil
		}
		out = append(out, gathered(fmt.Sprintf("change:%d", id), at, "change", &device, name, "info", said))
		return nil
	})
	return out, err
}

// gatherEvents are the lines of the logs that say something is wrong, and when the devices were turned on and off. One that
// is there again and again is one line, with how often and until when.
func gatherEvents(ctx context.Context, q querier, devices string, from, to int64) ([]model.RCAEntry, error) {
	type same struct {
		device                      int64
		source, kind, part, message string
	}
	at := map[same]int{}
	var out []model.RCAEntry
	err := each(ctx, q, `SELECT e.id, e.device_id, d.name, e.source, e.at, e.kind, e.level, e.part, e.message, e.private FROM device_events e JOIN devices d ON d.id = e.device_id
		WHERE e.device_id IN (`+devices+`) AND e.twin = 0 AND e.at >= ? AND e.at <= ? AND (e.level <> 'info' OR e.kind IN ('on', 'off', 'boot')) ORDER BY e.at, e.id LIMIT 5000`, []any{from, to}, func(rows *sql.Rows) error {
		var id int64
		var k same
		var name, level string
		var when model.Millis
		var private bool
		if err := rows.Scan(&id, &k.device, &name, &k.source, &when, &k.kind, &level, &k.part, &k.message, &private); err != nil {
			return err
		}
		if n, ok := at[k]; ok && k.message != "" {
			out[n].Said.Times, out[n].Said.Last = max(out[n].Said.Times, 1)+1, when
			return nil
		}
		at[k] = len(out)
		e := gathered(fmt.Sprintf("log:%d", id), when, "log", &k.device, name, level, model.RCASaid{Source: k.source, Kind: k.kind, Part: k.part, Message: k.message})
		e.Private = private
		out = append(out, e)
		return nil
	})
	// Where there is no room for all of them those that say least are left out.
	rank := map[string]int{"critical": 0, "warning": 1}
	slices.SortStableFunc(out, func(a, b model.RCAEntry) int {
		of := func(e *model.RCAEntry) int {
			if r, ok := rank[e.Level]; ok {
				return r
			}
			return 2
		}
		return cmp.Compare(of(&a), of(&b))
	})
	return out, err
}

// AddRCAEntry writes a line into the timeline of a report by hand.
func (s *Store) AddRCAEntry(ctx context.Context, tx *sql.Tx, id int64, at model.Millis, actor, text string) error {
	if err := mayChange(ctx, tx, "rcas", id); err != nil {
		return err
	}
	if text = strings.TrimSpace(text); text == "" {
		return &FieldError{Code: "required", Field: "text", Detail: "a line needs its text"}
	}
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM rca_entries WHERE rca_id = ? AND ref IS NULL", id).Scan(&n); err != nil {
		return err
	}
	if n >= model.MostRCAEntries {
		return &FieldError{Code: "invalid", Field: "text", Detail: fmt.Sprintf("a timeline has %d lines at most", model.MostRCAEntries)}
	}
	_, err := insertID(ctx, tx, "INSERT INTO rca_entries (rca_id, at, kind, text, actor) VALUES (?, ?, 'note', ?, ?)", id, at, text, actor)
	return err
}

// RCAEntryChange is what somebody says of a line of a timeline. What is nil stays as it is; the text and the time are those
// of a line that somebody wrote.
type RCAEntryChange struct {
	Pinned, Hidden *bool
	Text           *string
	At             *model.Millis
	// Was is what the line said when somebody began to change it, nil for whatever it says.
	Was *string
}

// ChangeRCAEntry changes a line of the timeline of a report.
func (s *Store) ChangeRCAEntry(ctx context.Context, tx *sql.Tx, id, entry int64, c RCAEntryChange) error {
	if err := mayChange(ctx, tx, "rcas", id); err != nil {
		return err
	}
	e, err := queryOne[model.RCAEntry](ctx, tx, selectFrom[model.RCAEntry]("rca_entries")+" WHERE id = ? AND rca_id = ?", entry, id)
	if err != nil {
		return err
	}
	if (c.Text != nil || c.At != nil) && e.Ref != nil {
		return &FieldError{Code: "invalid", Field: "text", Detail: "what was recorded stays as it was; only a line that somebody wrote is changed"}
	}
	if c.Was != nil && *c.Was != e.Text {
		return &VersionError{Current: e}
	}
	if c.Pinned != nil {
		e.Pinned = *c.Pinned
		// What matters is not hidden, and the other way round.
		e.Hidden = e.Hidden && !e.Pinned
	}
	if c.Hidden != nil {
		e.Hidden = *c.Hidden
		e.Pinned = e.Pinned && !e.Hidden
	}
	if c.Text != nil {
		if e.Text = strings.TrimSpace(*c.Text); e.Text == "" {
			return &FieldError{Code: "required", Field: "text", Detail: "a line needs its text"}
		}
	}
	if c.At != nil {
		e.At = *c.At
	}
	_, err = tx.ExecContext(ctx, "UPDATE rca_entries SET pinned = ?, hidden = ?, text = ?, at = ? WHERE id = ?", e.Pinned, e.Hidden, e.Text, e.At, entry)
	return err
}

// DeleteRCAEntry deletes a line that somebody wrote. One that was recorded is hidden instead: it would be back with the
// next time that the timeline is filled in.
func (s *Store) DeleteRCAEntry(ctx context.Context, tx *sql.Tx, id, entry int64) error {
	if err := mayChange(ctx, tx, "rcas", id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, "DELETE FROM rca_entries WHERE id = ? AND rca_id = ? AND ref IS NULL", entry, id)
	if err != nil {
		return err
	}
	return checkOne(res, func() (any, error) { return nil, ErrNotFound })
}

// nearBy is how long before and after the issues of a report others count as of the same time.
const nearBy = hourMS / 4

// SuggestRCA is what a report of some issues begins with: when and where it was, what else began at the same time and has
// something in common with them, and the reports there are of the like.
func (s *Store) SuggestRCA(ctx context.Context, q querier, named []int64) (*model.RCASuggestion, error) {
	now := model.Now()
	out := &model.RCASuggestion{Severity: "major", Things: []model.RCAThing{}, Near: []model.RCANear{}, Alike: []model.RCAAlike{}}
	var err error
	if out.Issues, err = scanIssues(ctx, q, issueQuery+" WHERE i.id IN ("+inList(slices.Clone(named))+") ORDER BY i.opened_at, i.id", now, now); err != nil {
		return nil, err
	}
	if len(out.Issues) == 0 {
		return nil, ErrNotFound
	}
	draft := &model.RCA{}
	first, last := out.Issues[0].OpenedAt, out.Issues[0].OpenedAt
	critical := false
	for i := range out.Issues {
		v := &out.Issues[i]
		said := saidBy(v)
		one := model.RCAIssue{IssueID: v.ID, DeviceName: v.DeviceName, Code: v.Code, Issue: &said, OpenedAt: v.OpenedAt, AckedAt: v.AckedAt, ClosedAt: v.ClosedAt}
		if v.DeviceID != 0 {
			one.DeviceID = &v.DeviceID
			if !slices.Contains(devicesIn(draft.Things), v.DeviceID) {
				draft.Things = append(draft.Things, model.RCAThing{DeviceID: &v.DeviceID, Name: v.DeviceName, RoomID: v.RoomID})
			}
		} else if v.RoomID != nil && !slices.ContainsFunc(draft.Things, func(t model.RCAThing) bool { return t.DeviceID == nil && *t.RoomID == *v.RoomID }) {
			draft.Things = append(draft.Things, model.RCAThing{RoomID: v.RoomID, Place: v.RoomName})
		}
		draft.Issues = append(draft.Issues, one)
		last, critical = max(last, v.OpenedAt), critical || v.Level == "critical"
	}
	if !critical {
		out.Severity = "minor"
	}
	out.StartedAt, out.NoticedAt, out.EndedAt = timesOfIssues(draft.Issues)
	devices := devicesIn(draft.Things)
	where, err := standing(ctx, q, slices.Clone(devices))
	if err != nil {
		return nil, err
	}
	called, err := modelsOf(ctx, q, devices)
	if err != nil {
		return nil, err
	}
	for i := range draft.Things {
		if t := &draft.Things[i]; t.DeviceID != nil {
			t.Model, t.Place = called[*t.DeviceID][1], where[*t.DeviceID].words
		}
	}
	out.Things = draft.Things
	if out.Near, err = nearIssues(ctx, q, out.Issues, first-nearBy, last+nearBy); err != nil {
		return nil, err
	}
	if out.Alike, err = alikeTo(ctx, q, draft); err != nil {
		return nil, err
	}
	out.Alike = orEmpty(out.Alike)
	has, err := queryAll[struct {
		ID    int64  `db:"id"`
		Title string `db:"title"`
		State string `db:"state"`
	}](ctx, q, "SELECT id, title, state FROM rcas WHERE id IN (SELECT rca_id FROM rca_issues WHERE issue_id IN ("+inList(slices.Clone(named))+")) ORDER BY id DESC LIMIT 1")
	if err != nil {
		return nil, err
	}
	if len(has) > 0 {
		out.Has = &model.RCALink{ID: has[0].ID, Name: has[0].Title, State: has[0].State}
	}
	return out, nil
}

// nearIssues are the other issues that began in a time and have something in common with some, those with most first.
func nearIssues(ctx context.Context, q querier, of []model.Issue, from, to model.Millis) ([]model.RCANear, error) {
	now := model.Now()
	own := make([]int64, len(of))
	for i := range of {
		own[i] = of[i].ID
	}
	list, err := scanIssues(ctx, q, issueQuery+" WHERE i.opened_at >= ? AND i.opened_at <= ? AND i.id NOT IN ("+inList(own)+") ORDER BY i.opened_at, i.id LIMIT 500", now, now, from, to)
	if err != nil {
		return nil, err
	}
	all := slices.Concat(of, list)
	var devices []int64
	for i := range all {
		if all[i].DeviceID != 0 {
			devices = append(devices, all[i].DeviceID)
		}
	}
	fed, err := fedBy(ctx, q, devices)
	if err != nil {
		return nil, err
	}
	has := map[string]bool{}
	marks := func(i *model.Issue) [][2]string {
		out := [][2]string{{"code", i.Code}}
		if i.DeviceID != 0 {
			out = append(out, [2]string{"device", fmt.Sprint(i.DeviceID)})
		}
		if i.RackID != nil {
			out = append(out, [2]string{"rack", fmt.Sprint(*i.RackID)})
		}
		for _, c := range fed[i.DeviceID] {
			out = append(out, [2]string{"circuit", c})
		}
		if i.RoomID != nil {
			out = append(out, [2]string{"room", fmt.Sprint(*i.RoomID)})
		}
		return out
	}
	for i := range of {
		for _, m := range marks(&of[i]) {
			has[m[0]+":"+m[1]] = true
		}
	}
	// What says more comes first, and is worth more than all that comes after it.
	order := []string{"device", "circuit", "rack", "code", "room"}
	out := []model.RCANear{}
	for i := range list {
		if unasked(list[i].Code) {
			continue
		}
		n := model.RCANear{Issue: list[i], Why: []string{}}
		for _, m := range marks(&list[i]) {
			if has[m[0]+":"+m[1]] && !slices.Contains(n.Why, m[0]) {
				n.Why = append(n.Why, m[0])
			}
		}
		// To be in one room says something of what is critical alone.
		if len(n.Why) == 0 || len(n.Why) == 1 && n.Why[0] == "room" && n.Level != "critical" {
			continue
		}
		slices.SortFunc(n.Why, func(a, b string) int { return cmp.Compare(slices.Index(order, a), slices.Index(order, b)) })
		out = append(out, n)
	}
	weight := func(n *model.RCANear) (w int) {
		for _, y := range n.Why {
			w += 1 << (len(order) - slices.Index(order, y))
		}
		return w
	}
	slices.SortStableFunc(out, func(a, b model.RCANear) int { return cmp.Compare(weight(&b), weight(&a)) })
	return out[:min(len(out), 50)], nil
}

// fedBy are the circuits that devices hang on by the cables to their PDUs, and the PDUs of which nobody said that.
func fedBy(ctx context.Context, q querier, devices []int64) (map[int64][]string, error) {
	out := map[int64][]string{}
	in := inList(slices.Clone(devices))
	err := each(ctx, q, `SELECT e.device_id, o.device_id, c.circuit_id FROM cable_ends e JOIN cable_ends o ON o.cable_id = e.cable_id AND o.side <> e.side JOIN devices p ON p.id = o.device_id AND p.kind = 'pdu'
		LEFT JOIN pdu_circuits c ON c.device_id = p.id WHERE e.device_id IN (`+in+`)
		UNION SELECT p.id, p.id, c.circuit_id FROM devices p LEFT JOIN pdu_circuits c ON c.device_id = p.id WHERE p.kind = 'pdu' AND p.id IN (`+in+")", nil, func(rows *sql.Rows) error {
		var device, pdu int64
		var circuit *int64
		if err := rows.Scan(&device, &pdu, &circuit); err != nil {
			return err
		}
		mark := fmt.Sprintf("p%d", pdu)
		if circuit != nil {
			mark = fmt.Sprintf("c%d", *circuit)
		}
		out[device] = append(out[device], mark)
		return nil
	})
	return out, err
}

// alikeTo are the other reports that have something in common with one, those with most first: a device, or a kind of issue,
// which says more when it was of the same model.
func alikeTo(ctx context.Context, q querier, r *model.RCA) ([]model.RCAAlike, error) {
	codes := map[string]bool{}
	for _, i := range r.Issues {
		if i.Issue != nil {
			codes[i.Issue.Code] = true
		}
	}
	devices, models := devicesIn(r.Things), map[string]bool{}
	for _, t := range r.Things {
		if t.Model != "" {
			models[strings.ToLower(t.Model)] = true
		}
	}
	why := map[int64][]string{}
	note := func(id int64, what string) {
		if !slices.Contains(why[id], what) {
			why[id] = append(why[id], what)
		}
	}
	if len(devices) > 0 {
		of, err := ids(ctx, q, "SELECT DISTINCT rca_id FROM rca_things WHERE device_id IN ("+inList(slices.Clone(devices))+") AND rca_id <> ?", r.ID)
		if err != nil {
			return nil, err
		}
		for _, id := range of {
			note(id, "device")
		}
	}
	if len(codes) > 0 {
		var args []any
		cond := oneOf("i.code", sortedKeys(codes), &args)
		if err := each(ctx, q, "SELECT DISTINCT i.rca_id, coalesce(lower(t.model), '') FROM rca_issues i LEFT JOIN rca_things t ON t.rca_id = i.rca_id AND t.device_id = i.device_id WHERE "+cond+" AND i.rca_id <> ?", append(args, r.ID), func(rows *sql.Rows) error {
			var id int64
			var name string
			if err := rows.Scan(&id, &name); err != nil {
				return err
			}
			if models[name] {
				note(id, "model")
			}
			note(id, "issue")
			return nil
		}); err != nil {
			return nil, err
		}
	}
	if len(why) == 0 {
		return nil, nil
	}
	rows, err := queryAll[model.RCA](ctx, q, selectFrom[model.RCA]("rcas")+" WHERE id IN ("+inList(sortedKeys(why))+")")
	if err != nil {
		return nil, err
	}
	out := []model.RCAAlike{}
	for i := range rows {
		o := &rows[i]
		// That they are of one model says all that the kind of issue alone does.
		y := slices.DeleteFunc(why[o.ID], func(w string) bool { return w == "issue" && slices.Contains(why[o.ID], "model") })
		out = append(out, model.RCAAlike{RCALink: model.RCALink{ID: o.ID, Name: o.Title, State: o.State}, StartedAt: *o.StartedAt, Why: y})
	}
	slices.SortFunc(out, func(a, b model.RCAAlike) int {
		return cmp.Or(cmp.Compare(len(b.Why), len(a.Why)), cmp.Compare(slices.Index([]string{"device", "model", "issue"}, a.Why[0]), slices.Index([]string{"device", "model", "issue"}, b.Why[0])), cmp.Compare(b.StartedAt, a.StartedAt))
	})
	return out[:min(len(out), 10)], nil
}
