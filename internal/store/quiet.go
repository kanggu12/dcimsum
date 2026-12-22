package store

import (
	"context"
	"database/sql"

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

// fillQuiet adds what each covers, by name, and whether it holds now.
func fillQuiet(ctx context.Context, q querier, list []model.QuietTime, now model.Millis) error {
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
// deleted; one that is over stays as it was.
func (s *Store) EndQuietTime(ctx context.Context, tx *sql.Tx, id int64) error {
	now := model.Now()
	if _, err := tx.ExecContext(ctx, "DELETE FROM quiet_times WHERE id = ? AND starts_at >= ?", id, now); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE quiet_times SET ends_at = ?, version = version + 1, updated_at = ? WHERE id = ? AND ends_at > ?", now, now, id, now)
	return err
}

// DeleteQuietTime deletes a quiet time; what it held back is told then, if it is still wrong.
func (s *Store) DeleteQuietTime(ctx context.Context, tx *sql.Tx, id, version int64) error {
	return deleteRow(ctx, tx, "quiet_times", id, version, func() (any, error) { return s.GetQuietTime(ctx, tx, id) })
}
