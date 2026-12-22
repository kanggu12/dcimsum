package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Quiet times: while one holds, the alerts of what it covers are not sent. The faults are found
// and listed as always, marked as in a quiet time.

// quietNow is the SQL from FROM on for the quiet times that cover device d in rack r and room m (or
// rack r alone, for a fault of the rack) at a time, which is its two arguments.
const quietNow = `FROM quiet_times q WHERE q.starts_at <= ? AND q.ends_at > ?
		AND (q.device_id = d.id OR q.rack_id = r.id OR q.room_id = m.id OR coalesce(q.device_id, q.rack_id, q.room_id) IS NULL)`

// quietRow is the stored part of a quiet time: what is sent in, and who sent it.
type quietRow struct {
	model.QuietTimeInput
	By string `db:"created_by"`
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
		where += ` AND (device_id = ? OR rack_id = (SELECT rack_id FROM devices WHERE id = ?)
			OR room_id = (SELECT ` + roomOf + ` FROM devices d LEFT JOIN racks r ON r.id = d.rack_id WHERE d.id = ?)
			OR coalesce(device_id, rack_id, room_id) IS NULL)`
		args = append(args, f.DeviceID, f.DeviceID, f.DeviceID)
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
		var query string
		switch {
		case v.DeviceID != nil:
			v.Scope, id = "device", *v.DeviceID
			query = `SELECT d.name, ifnull(m.name || ' / ', '') || ifnull(r.name, '') FROM devices d LEFT JOIN racks r ON r.id = d.rack_id LEFT JOIN rooms m ON m.id = r.room_id WHERE d.id = ?`
		case v.RackID != nil:
			v.Scope, id = "rack", *v.RackID
			query = "SELECT r.name, ifnull(m.name, '') FROM racks r LEFT JOIN rooms m ON m.id = r.room_id WHERE r.id = ?"
		case v.RoomID != nil:
			v.Scope, id = "room", *v.RoomID
			query = "SELECT name, '' FROM rooms WHERE id = ?"
		default:
			v.Scope = "all"
			continue
		}
		// One look-up each: there are a handful of them.
		if err := q.QueryRowContext(ctx, query, id).Scan(&v.Name, &v.Place); err != nil {
			return err
		}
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

// checkQuiet makes sure a quiet time covers one thing that is there, and ends after it starts.
func checkQuiet(ctx context.Context, tx *sql.Tx, in *model.QuietTimeInput) error {
	named := 0
	for _, t := range []struct {
		id           *int64
		table, field string
	}{{in.RoomID, "rooms", "room_id"}, {in.RackID, "racks", "rack_id"}, {in.DeviceID, "devices", "device_id"}} {
		if t.id == nil {
			continue
		}
		if named++; named > 1 {
			return &FieldError{Code: "invalid", Field: t.field, Detail: "a quiet time is for one room, one rack or one device"}
		}
		if err := mustExist(ctx, tx, t.table, t.id, t.field); err != nil {
			return err
		}
	}
	if in.EndsAt <= in.StartsAt {
		return &FieldError{Code: "invalid", Field: "ends_at", Detail: "it has to end after it starts"}
	}
	return nil
}

// CreateQuietTime adds a quiet time from by. One with no start starts now.
func (s *Store) CreateQuietTime(ctx context.Context, tx *sql.Tx, in *model.QuietTimeInput, by string) (int64, error) {
	if in.StartsAt == 0 {
		in.StartsAt = model.Now()
	}
	if err := checkQuiet(ctx, tx, in); err != nil {
		return 0, err
	}
	// One that is over already would do nothing, and a wrong date is the likely cause.
	if in.EndsAt <= model.Now() {
		return 0, &FieldError{Code: "invalid", Field: "ends_at", Detail: "that time has passed"}
	}
	return insertRow(ctx, tx, "quiet_times", &quietRow{QuietTimeInput: *in, By: by})
}

// UpdateQuietTime replaces a quiet time if it is still at version. An end that is now ends it.
func (s *Store) UpdateQuietTime(ctx context.Context, tx *sql.Tx, id, version int64, in *model.QuietTimeInput) error {
	if in.StartsAt == 0 {
		cur, err := s.GetQuietTime(ctx, tx, id)
		if err != nil {
			return err
		}
		in.StartsAt = cur.StartsAt
	}
	if err := checkQuiet(ctx, tx, in); err != nil {
		return err
	}
	return updateRow(ctx, tx, "quiet_times", id, version, in, func() (any, error) { return s.GetQuietTime(ctx, tx, id) })
}

// EndQuietTime ends a quiet time now. One that has not started would end before it does, and is
// deleted, its work orders keeping its time; one that is over stays as it was.
func (s *Store) EndQuietTime(ctx context.Context, tx *sql.Tx, id int64) error {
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

// DeleteQuietTime deletes a quiet time; what it held back is told then, if it is still wrong. Its
// work orders keep its time.
func (s *Store) DeleteQuietTime(ctx context.Context, tx *sql.Tx, id, version int64) error {
	if err := s.keepWorkTimes(ctx, tx, "t.id = ?", id); err != nil {
		return err
	}
	return deleteRow(ctx, tx, "quiet_times", id, version, func() (any, error) { return s.GetQuietTime(ctx, tx, id) })
}
