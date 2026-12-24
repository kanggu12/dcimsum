package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Quiet times: while one holds, the alerts of what it covers are not sent. The faults are found
// and listed as always, marked as in a quiet time.

// quietNow is the SQL from FROM on for the quiet times that cover device d in rack r and room m (or
// rack r alone, for a fault of the rack) at a time, which is its two arguments.
const quietNow = "FROM quiet_times q WHERE q.starts_at <= ? AND q.ends_at > ? AND " + quietCovers

// quietCovers is the SQL for whether quiet time q is for them.
const quietCovers = `(q.device_id = d.id OR q.rack_id = r.id OR q.room_id = m.id OR q.many = 0 AND coalesce(q.device_id, q.rack_id, q.room_id) IS NULL
			OR q.many = 1 AND EXISTS (SELECT 1 FROM quiet_targets g WHERE g.quiet_time_id = q.id AND (g.device_id = d.id OR g.rack_id = r.id OR g.room_id = m.id)))`

// quietRow is the stored part of a quiet time: what is sent in, and who sent it.
type quietRow struct {
	model.QuietTimeInput
	By   string `db:"created_by"`
	Many bool   `db:"many"`
	model.Weekly
}

// quietChange is what a change of one stores.
type quietChange struct {
	model.QuietTimeInput
	Many bool `db:"many"`
	model.Weekly
}

// QuietFilter selects quiet times.
type QuietFilter struct {
	// Past also gives those that are over.
	Past bool
	// DeviceID keeps those that cover a device: its own, its rack's, its room's and everything's.
	DeviceID int64
	Limit    int
}

// ListQuietTimes lists quiet times: those that hold now and that are to come, the soonest to end
// first, and with Past those that are over after them, the last one first.
func (s *Store) ListQuietTimes(ctx context.Context, q querier, f QuietFilter) ([]model.QuietTime, error) {
	now := model.Now()
	where, args := " WHERE 1 = 1", []any{}
	if !f.Past {
		where += " AND ends_at > ?"
		args = append(args, now)
	}
	if f.DeviceID != 0 {
		const covers = `device_id = ? OR rack_id = (SELECT rack_id FROM devices WHERE id = ?)
			OR room_id = (SELECT ` + roomOf + ` FROM devices d LEFT JOIN racks r ON r.id = d.rack_id WHERE d.id = ?)`
		where += " AND (" + covers + " OR many = 0 AND coalesce(device_id, rack_id, room_id) IS NULL OR id IN (SELECT quiet_time_id FROM quiet_targets WHERE " + covers + "))"
		for range 6 {
			args = append(args, f.DeviceID)
		}
	}
	args = append(args, now)
	out, err := queryAll[model.QuietTime](ctx, q, selectFrom[model.QuietTime]("quiet_times")+where+
		" ORDER BY ends_at <= ?, abs(ends_at - "+itoa(int(now))+"), id LIMIT "+itoa(pageLimit(f.Limit, MaxPage)), args...)
	if err != nil {
		return nil, err
	}
	return out, fillQuiet(ctx, q, out, now)
}

// fillQuiet adds what each covers, by name, whether it holds now, and the work orders in it.
func fillQuiet(ctx context.Context, q querier, list []model.QuietTime, now model.Millis) error {
	if err := fillQuietWork(ctx, q, list); err != nil {
		return err
	}
	for i := range list {
		v := &list[i]
		switch {
		case v.StartsAt > now:
			v.State = "coming"
		case v.EndsAt > now:
			v.State = "now"
		default:
			v.State = "over"
		}
		var id int64
		switch {
		case v.Many:
			v.Scope = "many"
			if err := fillTargets(ctx, q, v); err != nil {
				return err
			}
			continue
		case v.DeviceID != nil:
			v.Scope, id = "device", *v.DeviceID
		case v.RackID != nil:
			v.Scope, id = "rack", *v.RackID
		case v.RoomID != nil:
			v.Scope, id = "room", *v.RoomID
		default:
			v.Scope = "all"
			continue
		}
		// One look-up each: there are a handful of them.
		if err := q.QueryRowContext(ctx, quietNames[v.Scope]+" = ?", id).Scan(&v.Name, &v.Place, &id); err != nil {
			return err
		}
	}
	return nil
}

// quietNames are the names and places of what a quiet time is for, by its scope and up to the ids.
var quietNames = map[string]string{
	"device": "SELECT d.name, ifnull(m.name || ' / ', '') || ifnull(r.name, ''), d.id FROM devices d LEFT JOIN racks r ON r.id = d.rack_id LEFT JOIN rooms m ON m.id = r.room_id WHERE d.id",
	"rack":   "SELECT r.name, ifnull(m.name, ''), r.id FROM racks r LEFT JOIN rooms m ON m.id = r.room_id WHERE r.id",
	"room":   "SELECT m.name, '', m.id FROM rooms m WHERE m.id",
}

// fillTargets adds what one for several is for: the rooms, the racks and the devices, by name.
func fillTargets(ctx context.Context, q querier, v *model.QuietTime) error {
	v.Targets = []model.QuietTarget{}
	for _, l := range []struct {
		scope string
		ids   *[]int64
	}{{"room", &v.RoomIDs}, {"rack", &v.RackIDs}, {"device", &v.DeviceIDs}} {
		rows, err := q.QueryContext(ctx, quietNames[l.scope]+" IN (SELECT "+l.scope+"_id FROM quiet_targets WHERE quiet_time_id = ?) ORDER BY 1, 3", v.ID)
		if err != nil {
			return err
		}
		*l.ids = []int64{}
		for rows.Next() {
			t := model.QuietTarget{Scope: l.scope}
			if err := rows.Scan(&t.Name, &t.Place, &t.ID); err != nil {
				rows.Close()
				return err
			}
			v.Targets = append(v.Targets, t)
			*l.ids = append(*l.ids, t.ID)
		}
		if err := closeRows(rows); err != nil {
			return err
		}
	}
	names := make([]string, 0, 3)
	for _, t := range v.Targets[:min(len(v.Targets), 3)] {
		names = append(names, t.Name)
	}
	if v.Name = strings.Join(names, ", "); len(v.Targets) > 3 {
		v.Name += " +" + itoa(len(v.Targets)-3)
	}
	return nil
}

// fillQuietWork names the work orders that are to be done in each window, for whoever is about to
// end it: one query for all of them.
func fillQuietWork(ctx context.Context, q querier, list []model.QuietTime) error {
	if len(list) == 0 {
		return nil
	}
	at, ids := map[int64]*model.QuietTime{}, make([]any, len(list))
	for i := range list {
		list[i].WorkOrders = []model.WorkRef{}
		at[list[i].ID], ids[i] = &list[i], list[i].ID
	}
	rows, err := q.QueryContext(ctx, "SELECT quiet_time_id, id, title FROM work_orders WHERE quiet_time_id IN ("+marks(len(ids))+") AND state NOT IN "+closedStates+" ORDER BY title, id", ids...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var w model.WorkRef
		if err := rows.Scan(&id, &w.ID, &w.Title); err != nil {
			rows.Close()
			return err
		}
		at[id].WorkOrders = append(at[id].WorkOrders, w)
	}
	return closeRows(rows)
}

// keepWorkTimes gives the work orders in the quiet times that cond finds (on quiet_times t) the
// time and the end of theirs as their own, before those quiet times go. The reference is only
// emptied by the database: a planned work order went out of the calendar without a word when its
// window was called off, and lost when it was for with it. Each has a new version and an entry in
// the audit log, which says what window it was in.
func (s *Store) keepWorkTimes(ctx context.Context, tx *sql.Tx, cond string, args ...any) error {
	rows, err := tx.QueryContext(ctx, `SELECT w.id, w.title, t.id, t.reason, t.starts_at, t.ends_at FROM work_orders w JOIN quiet_times t ON t.id = w.quiet_time_id
		WHERE `+cond+" ORDER BY w.id", args...)
	if err != nil {
		return err
	}
	type kept struct {
		id, window    int64
		title, reason string
		from, to      model.Millis
	}
	var list []kept
	for rows.Next() {
		var k kept
		if err := rows.Scan(&k.id, &k.title, &k.window, &k.reason, &k.from, &k.to); err != nil {
			rows.Close()
			return err
		}
		list = append(list, k)
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	who, _ := writerOf(ctx)
	for _, k := range list {
		now := model.Now()
		if _, err := tx.ExecContext(ctx, "UPDATE work_orders SET quiet_time_id = NULL, starts_at = ?, ends_at = ?, version = version + 1, updated_at = ? WHERE id = ?", k.from, k.to, now, k.id); err != nil {
			return err
		}
		before, err := json.Marshal(map[string]any{"quiet_time_id": k.window, "window": k.reason})
		if err != nil {
			return err
		}
		after, err := json.Marshal(map[string]any{"starts_at": k.from, "ends_at": k.to})
		if err != nil {
			return err
		}
		if err := s.AddAudit(ctx, tx, &model.AuditEntry{Actor: who.Name, Action: "work_order.update", Entity: "work_order", EntityID: &k.id, Summary: k.title, Before: before, After: after}); err != nil {
			return err
		}
	}
	return nil
}

// GetQuietTime is one quiet time.
func (s *Store) GetQuietTime(ctx context.Context, q querier, id int64) (*model.QuietTime, error) {
	v, err := queryOne[model.QuietTime](ctx, q, selectFrom[model.QuietTime]("quiet_times")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	one := []model.QuietTime{*v}
	err = fillQuiet(ctx, q, one, model.Now())
	return &one[0], err
}

// checkQuiet makes sure a quiet time covers one thing that is there, and ends after it starts. was is the one it
// changes, nil for a new one. For one that comes every week it gives when that is.
func checkQuiet(ctx context.Context, tx *sql.Tx, in *model.QuietTimeInput, was *model.QuietTime) (week model.Weekly, err error) {
	named := 0
	for _, l := range []struct {
		ids          *[]int64
		table, field string
	}{{&in.RoomIDs, "rooms", "room_ids"}, {&in.RackIDs, "racks", "rack_ids"}, {&in.DeviceIDs, "devices", "device_ids"}} {
		slices.Sort(*l.ids)
		*l.ids = slices.Compact(*l.ids)
		for _, id := range *l.ids {
			if err := mustExist(ctx, tx, l.table, &id, l.field); err != nil {
				return week, err
			}
			named = 1
		}
	}
	// One thing in a list is that one thing.
	if len(in.RoomIDs)+len(in.RackIDs)+len(in.DeviceIDs) == 1 && in.RoomID == nil && in.RackID == nil && in.DeviceID == nil {
		first := func(ids []int64) *int64 {
			if len(ids) == 0 {
				return nil
			}
			return &ids[0]
		}
		in.RoomID, in.RackID, in.DeviceID = first(in.RoomIDs), first(in.RackIDs), first(in.DeviceIDs)
		in.RoomIDs, in.RackIDs, in.DeviceIDs, named = nil, nil, nil, 0
	}
	slices.Sort(in.Weekdays)
	in.Weekdays = slices.Compact(in.Weekdays)
	for _, t := range []struct {
		id           *int64
		table, field string
	}{{in.RoomID, "rooms", "room_id"}, {in.RackID, "racks", "rack_id"}, {in.DeviceID, "devices", "device_id"}} {
		if t.id == nil {
			continue
		}
		if named++; named > 1 {
			return week, &FieldError{Code: "invalid", Field: t.field, Detail: "a quiet time is for one room, one rack or one device, or for those of the lists"}
		}
		if err := mustExist(ctx, tx, t.table, t.id, t.field); err != nil {
			return week, err
		}
	}
	if in.EndsAt <= in.StartsAt {
		return week, &FieldError{Code: "invalid", Field: "ends_at", Detail: "it has to end after it starts"}
	}
	if len(in.Weekdays) == 0 {
		return week, nil
	}
	if in.EndsAt-in.StartsAt > 24*hourMS {
		return week, &FieldError{Code: "invalid", Field: "ends_at", Detail: "one that comes every week is a day long at most"}
	}
	zone, err := zoneOf(ctx, tx)
	if err != nil {
		return week, err
	}
	// It starts on the first of its days that has not passed, at the time of day given.
	at := in.StartsAt.Time().In(zone)
	week = model.Weekly{Clock: clockOf(at), Lasts: int64(in.EndsAt - in.StartsAt)}
	// As long as the clock says: set in a night in which it changes, it was an hour more or less than in all others.
	_, before := at.Zone()
	_, after := in.EndsAt.Time().In(zone).Zone()
	if long := week.Lasts + int64(after-before)*1000; long > 0 {
		week.Lasts = long
	}
	if was != nil && len(was.Weekdays) > 0 && was.StartsAt == in.StartsAt {
		if was.EndsAt == in.EndsAt {
			// Something else of it was changed.
			week = was.Weekly
		} else if now := model.Now(); in.EndsAt >= now-60_000 && in.EndsAt <= now+60_000 {
			// This one is ended, and the ones after it are as long as before.
			return was.Weekly, nil
		}
	}
	if starts, ends := nextQuiet(in.StartsAt, week, in.Weekdays, zone, model.Now(), true); starts != in.StartsAt {
		in.StartsAt, in.EndsAt = starts, ends
	}
	return week, nil
}

// clockOf is the time of day of a moment, in seconds.
func clockOf(at time.Time) int64 { return int64(at.Hour()*3600 + at.Minute()*60 + at.Second()) }

// moveQuietTimes has those that come every week go on at the times that the pages show them at in another time zone,
// into which the installation is moved: at another time of day there, and maybe on the days before or after.
func (s *Store) moveQuietTimes(ctx context.Context, tx *sql.Tx, from, to *time.Location) error {
	list, err := queryAll[model.QuietTime](ctx, tx, selectFrom[model.QuietTime]("quiet_times")+" WHERE weekdays <> '[]' ORDER BY id")
	if err != nil {
		return err
	}
	for i := range list {
		v := &list[i]
		// When it begins by its clock on the day of the next one, in the zone it was made in.
		day := v.StartsAt.Time().In(from)
		was := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, int(v.Clock), 0, from)
		now := was.In(to)
		shift := int64(now.Weekday()-was.Weekday()+7) % 7
		days := make(model.Weekdays, len(v.Weekdays))
		for j, d := range v.Weekdays {
			days[j] = (d-1+shift)%7 + 1
		}
		slices.Sort(days)
		if _, err := tx.ExecContext(ctx, "UPDATE quiet_times SET clock = ?, weekdays = ?, version = version + 1 WHERE id = ?", clockOf(now), days, v.ID); err != nil {
			return err
		}
	}
	return nil
}

// nextQuiet is when one that comes on some days of every week is on or comes next, from the day it began on: at
// the time of day it has, by the clock of the zone, also when that is set forward or back. With this, the one
// that began then may be it.
func nextQuiet(from model.Millis, w model.Weekly, days []int64, zone *time.Location, now model.Millis, this bool) (model.Millis, model.Millis) {
	start, long := from.Time().In(zone), model.Millis(w.Lasts)
	for n := range 366 * 60 {
		at := time.Date(start.Year(), start.Month(), start.Day()+n, 0, 0, int(w.Clock), 0, zone)
		// A time that the clocks skip on that day is given as one before or after it. It is the later one: what
		// begins in the night still does so on that day.
		want := time.Date(start.Year(), start.Month(), start.Day()+n, 0, 0, int(w.Clock), 0, time.UTC)
		if early := want.Sub(time.Date(at.Year(), at.Month(), at.Day(), at.Hour(), at.Minute(), at.Second(), 0, time.UTC)); early > 0 {
			at = at.Add(early)
		}
		day := int64(at.Weekday())
		if day == 0 {
			day = 7
		}
		begins := model.Millis(at.UnixMilli())
		if slices.Contains(days, day) && begins+long > now && (this || begins > from) {
			return begins, begins + long
		}
	}
	return from, from + long
}

// QuietAhead are the times after its own at which one that comes every week comes again, up to until.
func QuietAhead(v *model.QuietTime, zone *time.Location, until model.Millis) [][2]model.Millis {
	var out [][2]model.Millis
	from, to := v.StartsAt, v.EndsAt
	for len(v.Weekdays) > 0 {
		next, end := nextQuiet(from, v.Weekly, v.Weekdays, zone, to, false)
		if next <= from || next > until {
			break
		}
		out, from, to = append(out, [2]model.Millis{next, end}), next, end
	}
	return out
}

// writeQuietTargets puts what one for several is for in place of what it was for.
func writeQuietTargets(ctx context.Context, tx *sql.Tx, id int64, in *model.QuietTimeInput) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM quiet_targets WHERE quiet_time_id = ?", id); err != nil {
		return err
	}
	for _, l := range []struct {
		column string
		ids    []int64
	}{{"room_id", in.RoomIDs}, {"rack_id", in.RackIDs}, {"device_id", in.DeviceIDs}} {
		for _, v := range l.ids {
			if _, err := tx.ExecContext(ctx, "INSERT INTO quiet_targets (quiet_time_id, "+l.column+") VALUES (?, ?)", id, v); err != nil {
				return mapError(err)
			}
		}
	}
	return nil
}

// isMany is whether it is for what its lists name.
func isMany(in *model.QuietTimeInput) bool {
	return len(in.RoomIDs)+len(in.RackIDs)+len(in.DeviceIDs) > 0
}

// RollQuietTimes puts the next one in place of each that comes every week and is over: a new one, so that the one
// that was stays in the list of those that are over, and work orders planned in it stay with it. It gives how
// many there were.
func (s *Store) RollQuietTimes(ctx context.Context, tx *sql.Tx, now model.Millis) (int, error) {
	list, err := queryAll[model.QuietTime](ctx, tx, selectFrom[model.QuietTime]("quiet_times")+" WHERE ends_at <= ? AND weekdays <> '[]' ORDER BY id", now)
	if err != nil || len(list) == 0 {
		return 0, err
	}
	zone, err := zoneOf(ctx, tx)
	if err != nil {
		return 0, err
	}
	for i := range list {
		v := &list[i]
		if v.Many {
			if err := fillTargets(ctx, tx, v); err != nil {
				return 0, err
			}
			// What it was for is gone, by a version before that left it there.
			if len(v.Targets) == 0 {
				if _, err := tx.ExecContext(ctx, "UPDATE quiet_times SET weekdays = '[]' WHERE id = ?", v.ID); err != nil {
					return 0, err
				}
				continue
			}
		}
		next := quietRow{QuietTimeInput: v.QuietTimeInput, By: v.By, Many: v.Many, Weekly: v.Weekly}
		next.StartsAt, next.EndsAt = nextQuiet(v.StartsAt, v.Weekly, v.Weekdays, zone, now, false)
		id, err := insertRow(ctx, tx, "quiet_times", &next)
		if err != nil {
			return 0, err
		}
		if err := writeQuietTargets(ctx, tx, id, &next.QuietTimeInput); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE quiet_times SET weekdays = '[]' WHERE id = ?", v.ID); err != nil {
			return 0, err
		}
	}
	return len(list), nil
}

// HasQuietToRoll is whether RollQuietTimes would have something to do.
func (s *Store) HasQuietToRoll(ctx context.Context, now model.Millis) (yes bool, err error) {
	err = s.Read().QueryRowContext(ctx, "SELECT count(*) > 0 FROM quiet_times WHERE ends_at <= ? AND weekdays <> '[]'", now).Scan(&yes)
	return yes, err
}

// CreateQuietTime adds a quiet time from by. One with no start starts now.
func (s *Store) CreateQuietTime(ctx context.Context, tx *sql.Tx, in *model.QuietTimeInput, by string) (int64, error) {
	if in.StartsAt == 0 {
		in.StartsAt = model.Now()
	}
	week, err := checkQuiet(ctx, tx, in, nil)
	if err != nil {
		return 0, err
	}
	// One that is over already would do nothing, and a wrong date is the likely cause.
	if in.EndsAt <= model.Now() {
		return 0, &FieldError{Code: "invalid", Field: "ends_at", Detail: "that time has passed"}
	}
	id, err := insertPart(ctx, tx, "quiet_times", &quietRow{QuietTimeInput: *in, By: by, Many: isMany(in), Weekly: week})
	if err != nil {
		return 0, err
	}
	if err := writeQuietTargets(ctx, tx, id, in); err != nil {
		return 0, err
	}
	return id, stays(ctx, tx, "quiet_times", id)
}

// UpdateQuietTime replaces a quiet time if it is still at version. An end that is now ends it.
func (s *Store) UpdateQuietTime(ctx context.Context, tx *sql.Tx, id, version int64, in *model.QuietTimeInput) error {
	if err := mayChange(ctx, tx, "quiet_times", id); err != nil {
		return err
	}
	was, err := s.GetQuietTime(ctx, tx, id)
	if err != nil {
		return err
	}
	if in.StartsAt == 0 {
		in.StartsAt = was.StartsAt
	}
	week, err := checkQuiet(ctx, tx, in, was)
	if err != nil {
		return err
	}
	// Its targets first: the row alone would be of everything for as long as they are the ones before. What it is of is not
	// asked for between the two, as it is of nothing then when its lists were emptied; updateAsked asks at the end.
	if err := writeQuietTargets(ctx, tx, id, in); err != nil {
		return err
	}
	return updateAsked(ctx, tx, "quiet_times", id, version, &quietChange{QuietTimeInput: *in, Many: isMany(in), Weekly: week}, func() (any, error) { return s.GetQuietTime(ctx, seen{tx}, id) })
}

// EndQuietTime ends a quiet time now. One that has not started would end before it does, and is
// deleted, its work orders keeping its time; one that is over stays as it was. One that comes every week and is on
// comes again on its next day (RollQuietTimes); one that is not on goes altogether.
func (s *Store) EndQuietTime(ctx context.Context, tx *sql.Tx, id int64) error {
	if err := mayChange(ctx, tx, "quiet_times", id); err != nil {
		return err
	}
	now := model.Now()
	if err := s.keepWorkTimes(ctx, tx, "t.id = ? AND t.starts_at >= ?", id, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM quiet_times WHERE id = ? AND starts_at >= ?", id, now); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE quiet_times SET ends_at = ?, version = version + 1, updated_at = ? WHERE id = ? AND ends_at > ?", now, now, id, now)
	return err
}

// endQuietOf ends the quiet times that would be for nothing once a room, a rack or a device (by its column) is
// gone: its own, which the database takes with it, and those for several of which it is the last one left.
func (s *Store) endQuietOf(ctx context.Context, tx *sql.Tx, column string, id int64) error {
	if err := s.keepWorkTimes(ctx, tx, "t."+column+" = ?", id); err != nil {
		return err
	}
	gone, err := ids(ctx, tx, `SELECT t.id FROM quiet_times t WHERE t.many = 1 AND EXISTS (SELECT 1 FROM quiet_targets g WHERE g.quiet_time_id = t.id AND g.`+column+` = ?)
		AND NOT EXISTS (SELECT 1 FROM quiet_targets g WHERE g.quiet_time_id = t.id AND (g.`+column+` IS NULL OR g.`+column+` <> ?)) ORDER BY t.id`, id, id)
	if err != nil {
		return err
	}
	for _, q := range gone {
		if err := s.keepWorkTimes(ctx, tx, "t.id = ?", q); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM quiet_times WHERE id = ?", q); err != nil {
			return err
		}
	}
	return nil
}

// DeleteQuietTime deletes a quiet time; what it held back is told then, if it is still wrong. Its
// work orders keep its time.
func (s *Store) DeleteQuietTime(ctx context.Context, tx *sql.Tx, id, version int64) error {
	if err := s.keepWorkTimes(ctx, tx, "t.id = ?", id); err != nil {
		return err
	}
	return deleteRow(ctx, tx, "quiet_times", id, version, func() (any, error) { return s.GetQuietTime(ctx, seen{tx}, id) })
}
