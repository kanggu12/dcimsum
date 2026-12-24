package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Checks of racks done at the racks: someone goes through a rack from its top unit to its bottom
// and says of each device on record whether it is there as recorded. What they found that is not
// stays with the check until the records were set right from it, or it was left as it is.

// maxAdded is how many devices not on record one check may add: more than a rack holds, and few
// enough that a script that went wrong does not fill the table.
const maxAdded = 200

// UnmarkedError is a check that is to be ended while devices of the rack were not marked yet.
type UnmarkedError struct{ Devices []model.CheckDevice }

func (e *UnmarkedError) Error() string {
	return fmt.Sprintf("%d devices of the rack were not marked", len(e.Devices))
}

// CheckFilter narrows the list of checks.
type CheckFilter struct {
	RackID int64
	// DeviceID is only the checks that found something of this device that is not as recorded, and
	// with Unsettled only those where that is not settled yet.
	DeviceID int64
	// State is open (being done), done (ended), or empty for both.
	State string
	// Found is only those that found something not as recorded; Unsettled only those with a
	// finding that was not settled yet.
	Found, Unsettled bool
	Limit, Offset    int
}

// checkColumns are what a check is read as, with the name of its rack.
const checkColumns = "c.id, c.version, c.created_at, c.updated_at, c.rack_id, r.name, c.started_by, c.ended_at, c.ended_by, c.unmarked"

// scanChecks reads checks as checkColumns has them.
func scanChecks(rows *sql.Rows) ([]model.RackCheck, error) {
	out := []model.RackCheck{}
	for rows.Next() {
		var c model.RackCheck
		if err := rows.Scan(&c.ID, &c.Version, &c.CreatedAt, &c.UpdatedAt, &c.RackID, &c.RackName, &c.StartedBy, &c.EndedAt, &c.EndedBy, &c.Unmarked); err != nil {
			rows.Close()
			return nil, err
		}
		c.Findings = []model.RackCheckItem{}
		out = append(out, c)
	}
	return out, closeRows(rows)
}

// ListChecks lists checks: those being done first, then the last ended first, each with what it
// found, and how many there are before the page is cut.
func (s *Store) ListChecks(ctx context.Context, q querier, f CheckFilter) ([]model.RackCheck, int64, error) {
	where, args := checkWhere(f)
	const from = " FROM rack_checks c JOIN racks r ON r.id = c.rack_id"
	var total int64
	if err := q.QueryRowContext(ctx, "SELECT count(*)"+from+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	query := "SELECT " + checkColumns + from + where + " ORDER BY c.ended_at IS NOT NULL, coalesce(c.ended_at, c.created_at) DESC, c.id DESC"
	if f.Limit > 0 {
		query += " LIMIT " + itoa(f.Limit) + " OFFSET " + itoa(max(f.Offset, 0))
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	out, err := scanChecks(rows)
	if err != nil {
		return nil, 0, err
	}
	return out, total, s.fillFindings(ctx, q, out)
}

// OpenFindings counts what the checks f gives found that is not as recorded and is not settled,
// of all of them and not of one page: what is left to see to.
func (s *Store) OpenFindings(ctx context.Context, q querier, f CheckFilter) (int64, error) {
	where, args := checkWhere(f)
	if where == "" {
		where = " WHERE 1 = 1"
	}
	var n int64
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM rack_check_items x JOIN rack_checks c ON c.id = x.rack_check_id JOIN racks r ON r.id = c.rack_id`+
		where+" AND x.verdict <> 'as_recorded' AND x.settled_at IS NULL", args...).Scan(&n)
	return n, err
}

// checkWhere is the condition of the checks f gives, on rack_checks c, with its arguments.
func checkWhere(f CheckFilter) (string, []any) {
	var conds []string
	var args []any
	add := func(cond string, of ...any) { conds, args = append(conds, cond), append(args, of...) }
	if f.RackID != 0 {
		add("c.rack_id = ?", f.RackID)
	}
	switch f.State {
	case "open":
		add("c.ended_at IS NULL")
	case "done":
		add("c.ended_at IS NOT NULL")
	}
	if f.DeviceID != 0 {
		cond := "c.id IN (SELECT x.rack_check_id FROM rack_check_items x WHERE x.device_id = ? AND x.verdict <> 'as_recorded'"
		if f.Unsettled {
			cond += " AND x.settled_at IS NULL"
		}
		add(cond+")", f.DeviceID)
	}
	if f.Found {
		add("EXISTS (SELECT 1 FROM rack_check_items x WHERE x.rack_check_id = c.id AND x.verdict <> 'as_recorded')")
	}
	if f.Unsettled {
		add("EXISTS (SELECT 1 FROM rack_check_items x WHERE x.rack_check_id = c.id AND x.verdict <> 'as_recorded' AND x.settled_at IS NULL)")
	}
	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// fillFindings counts the marks of each check and puts in what it found that is not as recorded.
func (s *Store) fillFindings(ctx context.Context, q querier, checks []model.RackCheck) error {
	if len(checks) == 0 {
		return nil
	}
	ids := make([]any, len(checks))
	at := map[int64]*model.RackCheck{}
	for i := range checks {
		ids[i] = checks[i].ID
		at[checks[i].ID] = &checks[i]
	}
	items, err := checkItems(ctx, q, "i.rack_check_id IN ("+marks(len(ids))+")", ids...)
	if err != nil {
		return err
	}
	for _, it := range items {
		c := at[it.CheckID]
		switch it.Verdict {
		case "as_recorded":
			c.AsRecorded++
			continue
		case "missing":
			c.Missing++
		case "different":
			c.Different++
		case "added":
			c.Added++
		}
		if it.SettledAt == nil {
			c.Open++
		}
		c.Findings = append(c.Findings, it)
	}
	return nil
}

// itemColumns are what a mark is read as, with the serial the record of its device has now and
// whether the record still has the device in the rack and unit of the mark.
const itemColumns = `i.id, i.version, i.created_at, i.updated_at, i.rack_check_id, i.device_id, i.verdict, i.name, i.position_u, i.height_u,
	ifnull(d.bays, 1), ifnull(d.bay, 1), i.model, i.serial, i.note, i.photo_id, i.marked_by, i.settled_at, i.settled_by, i.settled_how, ifnull(d.recorded_serial, ''),
	CASE WHEN d.rack_id = (SELECT k.rack_id FROM rack_checks k WHERE k.id = i.rack_check_id)
		AND (d.position_u = i.position_u OR (d.position_u IS NULL AND i.position_u IS NULL)) THEN 1 ELSE 0 END`

// checkItems reads marks by a condition on i, top to bottom: by their top unit, and those in no
// unit at the end.
func checkItems(ctx context.Context, q querier, cond string, args ...any) ([]model.RackCheckItem, error) {
	rows, err := q.QueryContext(ctx, "SELECT "+itemColumns+" FROM rack_check_items i LEFT JOIN devices d ON d.id = i.device_id WHERE "+cond+
		" ORDER BY i.rack_check_id, i.position_u IS NULL, i.position_u + i.height_u DESC, i.position_u DESC, ifnull(d.bay, 1), i.name, i.id", args...)
	if err != nil {
		return nil, err
	}
	out := []model.RackCheckItem{}
	for rows.Next() {
		var i model.RackCheckItem
		if err := rows.Scan(&i.ID, &i.Version, &i.CreatedAt, &i.UpdatedAt, &i.CheckID, &i.DeviceID, &i.Verdict, &i.Name, &i.PositionU, &i.HeightU,
			&i.Bays, &i.Bay, &i.Model, &i.Serial, &i.Note, &i.PhotoID, &i.MarkedBy, &i.SettledAt, &i.SettledBy, &i.SettledHow, &i.RecordedSerial, &i.StillRecorded); err != nil {
			rows.Close()
			return nil, err
		}
		// The serial on record is said beside the one read only where the two are compared, and
		// where the record has the device only of one missing.
		if i.Verdict != "different" {
			i.RecordedSerial = ""
		}
		if i.Verdict != "missing" {
			i.StillRecorded = false
		}
		out = append(out, i)
	}
	return out, closeRows(rows)
}

// GetCheck is one check with every mark, and, while it is open, the devices still to mark. Of one
// ended with some not marked it gives those of the rack now that it did not mark: only how many
// they were is kept.
func (s *Store) GetCheck(ctx context.Context, q querier, id int64) (*model.RackCheck, error) {
	rows, err := q.QueryContext(ctx, "SELECT "+checkColumns+" FROM rack_checks c JOIN racks r ON r.id = c.rack_id WHERE c.id = ?", id)
	if err != nil {
		return nil, err
	}
	list, err := scanChecks(rows)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	c := &list[0]
	if err := s.fillFindings(ctx, q, list); err != nil {
		return nil, err
	}
	if c.Items, err = checkItems(ctx, q, "i.rack_check_id = ?", id); err != nil {
		return nil, err
	}
	c.ToCheck = []model.CheckDevice{}
	if c.EndedAt == nil || c.Unmarked > 0 {
		if c.ToCheck, err = unmarked(ctx, q, c.ID, c.RackID); err != nil {
			return nil, err
		}
	}
	if c.EndedAt != nil {
		// Not those put on record since, which it could not have marked.
		since := map[int64]bool{}
		rows, err := q.QueryContext(ctx, "SELECT id FROM devices WHERE rack_id = ? AND created_at > ?", c.RackID, *c.EndedAt)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			since[id] = true
		}
		if err := closeRows(rows); err != nil {
			return nil, err
		}
		c.ToCheck = slices.DeleteFunc(c.ToCheck, func(d model.CheckDevice) bool { return since[d.ID] })
	}
	return c, nil
}

// unmarked are the devices of a rack a check has not marked yet, top to bottom, those in no unit
// (along the side of the rack) last.
func unmarked(ctx context.Context, q querier, check, rack int64) ([]model.CheckDevice, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, name, position_u, height_u, bays, bay, face, kind, recorded_model, recorded_serial, asset_tag FROM devices
		WHERE rack_id = ? AND id NOT IN (SELECT device_id FROM rack_check_items WHERE rack_check_id = ? AND device_id IS NOT NULL)
		ORDER BY position_u IS NULL, position_u + height_u DESC, position_u DESC, bay, name, id`, rack, check)
	if err != nil {
		return nil, err
	}
	out := []model.CheckDevice{}
	for rows.Next() {
		var d model.CheckDevice
		if err := rows.Scan(&d.ID, &d.Name, &d.PositionU, &d.HeightU, &d.Bays, &d.Bay, &d.Face, &d.Kind, &d.Model, &d.Serial, &d.AssetTag); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, d)
	}
	return out, closeRows(rows)
}

// openCheck is the rack of a check that is still being done; one that was ended is a
// *ClosedError, as what it found is kept as it was found.
func openCheck(ctx context.Context, q querier, id int64) (int64, error) {
	var rack int64
	var ended sql.NullInt64
	err := q.QueryRowContext(ctx, "SELECT rack_id, ended_at FROM rack_checks WHERE id = ?", id).Scan(&rack, &ended)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	if ended.Valid {
		return 0, &ClosedError{Detail: "the check was ended; what it found is kept as it was found"}
	}
	return rack, nil
}

// touchCheck counts a check's version up for a mark, so that its end is made from all of them.
func touchCheck(ctx context.Context, tx *sql.Tx, id int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE rack_checks SET version = version + 1, updated_at = ? WHERE id = ?", model.Now(), id)
	return err
}

// StartCheck begins a check of a rack, or gives the one that is being done, which a second person
// at the same rack joins: joined says which.
func (s *Store) StartCheck(ctx context.Context, tx *sql.Tx, rack int64, by string) (id int64, joined bool, err error) {
	if err := mustExist(ctx, tx, "racks", &rack, "rack_id"); err != nil {
		return 0, false, err
	}
	if err := mayChange(ctx, tx, "racks", rack); err != nil {
		return 0, false, err
	}
	err = tx.QueryRowContext(ctx, "SELECT id FROM rack_checks WHERE open_rack = ?", rack).Scan(&id)
	if err == nil {
		return id, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, false, err
	}
	now := model.Now()
	id, err = insertID(ctx, tx, "INSERT INTO rack_checks (rack_id, open_rack, started_by, ended_by, version, created_at, updated_at) VALUES (?, ?, ?, '', 1, ?, ?)",
		rack, rack, by, now, now)
	return id, false, err
}

// checkPhoto refuses a photo that is not there, or is of something other than the device (or, for
// a device not on record, the rack) that it is to show.
func checkPhoto(ctx context.Context, q querier, photo *int64, device *int64, rack int64) error {
	if photo == nil {
		return nil
	}
	var dev, of sql.NullInt64
	err := (seen{q}).QueryRowContext(ctx, "SELECT device_id, rack_id FROM photos WHERE id = ?", *photo).Scan(&dev, &of)
	if errors.Is(err, sql.ErrNoRows) {
		return &FieldError{Code: "not_found", Field: "photo_id", Detail: fmt.Sprintf("there is no photo with id %d", *photo)}
	}
	if err != nil {
		return err
	}
	if device != nil && dev.Int64 == *device || device == nil && !dev.Valid && of.Int64 == rack {
		return nil
	}
	return &FieldError{Code: "invalid", Field: "photo_id", Detail: "the photo is of something else; add it to the device, or to the rack for a device not on record"}
}

// MarkDevice says what a check found of a device of the rack. A device marked already is marked
// again only from the version of its mark that was read (version; 0 for none): the second of two
// people who mark it at once is told what the first said, as a *VersionError.
func (s *Store) MarkDevice(ctx context.Context, tx *sql.Tx, check, device, version int64, m *model.CheckMark, by string) (*model.RackCheckItem, error) {
	rack, err := openCheck(ctx, tx, check)
	if err != nil {
		return nil, err
	}
	// A device of others in the rack is not there for them to mark.
	if err := mayChange(ctx, tx, "devices", device); err != nil {
		return nil, err
	}
	var name string
	var at sql.NullInt64
	var pos *int64
	var height int64
	err = tx.QueryRowContext(ctx, "SELECT name, rack_id, position_u, height_u FROM devices WHERE id = ?", device).Scan(&name, &at, &pos, &height)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	// What a mark says: a different device says how, and only it has a serial and a photo.
	if m.Verdict != "different" {
		m.Serial, m.PhotoID = "", nil
	} else if strings.TrimSpace(m.Serial) == "" && strings.TrimSpace(m.Note) == "" && m.PhotoID == nil {
		return nil, &FieldError{Code: "invalid", Field: "note", Detail: "say what is different: the serial on its label, a note or a photo"}
	}
	if m.Verdict == "as_recorded" {
		m.Note = ""
	}
	if err := checkPhoto(ctx, tx, m.PhotoID, &device, rack); err != nil {
		return nil, err
	}
	var item int64
	var was int64
	err = tx.QueryRowContext(ctx, "SELECT id, version FROM rack_check_items WHERE rack_check_id = ? AND device_id = ?", check, device).Scan(&item, &was)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// A device moved out of the rack since it was shown is not this rack's to mark.
		if !at.Valid || at.Int64 != rack {
			return nil, &FieldError{Code: "invalid", Field: "device_id", Detail: name + " is not in the rack of the check"}
		}
		now := model.Now()
		item, err = insertID(ctx, tx, `INSERT INTO rack_check_items (rack_check_id, device_id, verdict, name, position_u, height_u, serial, note, photo_id, marked_by, version, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?)`, check, device, m.Verdict, name, pos, height, strings.TrimSpace(m.Serial), m.Note, m.PhotoID, by, now, now)
		if err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	default:
		if version != was {
			cur, err := s.checkItem(ctx, seen{tx}, check, item)
			if err != nil {
				return nil, err
			}
			return nil, &VersionError{Current: cur}
		}
		// What it is marked against is the record as it is now: with the unit it had at the first mark,
		// a device whose record moved since looked set right already. One moved out of the rack
		// keeps where the check saw it.
		if at.Valid && at.Int64 == rack {
			if _, err := tx.ExecContext(ctx, "UPDATE rack_check_items SET name = ?, position_u = ?, height_u = ? WHERE id = ?", name, pos, height, item); err != nil {
				return nil, err
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE rack_check_items SET verdict = ?, serial = ?, note = ?, photo_id = ?, marked_by = ?, version = version + 1, updated_at = ? WHERE id = ?",
			m.Verdict, strings.TrimSpace(m.Serial), m.Note, m.PhotoID, by, model.Now(), item); err != nil {
			return nil, err
		}
	}
	if err := touchCheck(ctx, tx, check); err != nil {
		return nil, err
	}
	return s.checkItem(ctx, tx, check, item)
}

// GetCheckItem is one mark of a check.
func (s *Store) GetCheckItem(ctx context.Context, q querier, check, id int64) (*model.RackCheckItem, error) {
	return s.checkItem(ctx, q, check, id)
}

// checkItem is one mark of a check.
func (s *Store) checkItem(ctx context.Context, q querier, check, id int64) (*model.RackCheckItem, error) {
	list, err := checkItems(ctx, q, "i.rack_check_id = ? AND i.id = ?", check, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return &list[0], nil
}

// AddFound adds a device a check found in the rack that is not on record.
func (s *Store) AddFound(ctx context.Context, tx *sql.Tx, check int64, f *model.CheckFound, by string) (*model.RackCheckItem, error) {
	if err := mayChange(ctx, tx, "rack_checks", check); err != nil {
		return nil, err
	}
	rack, err := openCheck(ctx, tx, check)
	if err != nil {
		return nil, err
	}
	var n int64
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM rack_check_items WHERE rack_check_id = ? AND verdict = 'added'", check).Scan(&n); err != nil {
		return nil, err
	}
	if n >= maxAdded {
		return nil, &FieldError{Code: "too_many", Detail: fmt.Sprintf("a check adds %d devices at most", maxAdded)}
	}
	var units int64
	if err := tx.QueryRowContext(ctx, "SELECT height_u FROM racks WHERE id = ?", rack).Scan(&units); err != nil {
		return nil, err
	}
	if f.HeightU < 1 {
		f.HeightU = 1
	}
	if f.PositionU != nil && *f.PositionU+f.HeightU-1 > units {
		return nil, &FieldError{Code: "invalid", Field: "position_u", Detail: fmt.Sprintf("the rack has %d units", units)}
	}
	if err := checkPhoto(ctx, tx, f.PhotoID, nil, rack); err != nil {
		return nil, err
	}
	now := model.Now()
	id, err := insertID(ctx, tx, `INSERT INTO rack_check_items (rack_check_id, verdict, position_u, height_u, model, serial, note, photo_id, marked_by, version, created_at, updated_at)
		VALUES (?, 'added', ?, ?, ?, ?, ?, ?, ?, 1, ?, ?)`, check, f.PositionU, f.HeightU, strings.TrimSpace(f.Model), strings.TrimSpace(f.Serial), f.Note, f.PhotoID, by, now, now)
	if err != nil {
		return nil, err
	}
	if err := touchCheck(ctx, tx, check); err != nil {
		return nil, err
	}
	return s.checkItem(ctx, tx, check, id)
}

// DeleteCheckItem takes a mark back while the check is open: the device is to mark again, or one
// added is not there after all.
func (s *Store) DeleteCheckItem(ctx context.Context, tx *sql.Tx, check, id, version int64) error {
	if err := mayChange(ctx, tx, "rack_checks", check); err != nil {
		return err
	}
	if _, err := s.checkItem(ctx, seen{tx}, check, id); err != nil {
		return err
	}
	if _, err := openCheck(ctx, tx, check); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, "DELETE FROM rack_check_items WHERE id = ? AND rack_check_id = ? AND version = ?", id, check, version)
	if err != nil {
		return err
	}
	if err := checkOne(res, func() (any, error) { return s.checkItem(ctx, seen{tx}, check, id) }); err != nil {
		return err
	}
	return touchCheck(ctx, tx, check)
}

// EndCheck ends a check. The devices of the rack it did not mark are refused as an
// *UnmarkedError; with rest "as_recorded" they are marked as there as recorded first, as a person
// who went through the rack and found nothing else says so once; with rest "leave" they stay not
// marked, and the check is partial: it keeps how many, and does not count as the rack checked. Devices of others in the
// rack, which who ends it does not see, stay not marked either way.
func (s *Store) EndCheck(ctx context.Context, tx *sql.Tx, check int64, rest, by string) error {
	if err := mayChange(ctx, tx, "rack_checks", check); err != nil {
		return err
	}
	rack, err := openCheck(ctx, tx, check)
	if err != nil {
		return err
	}
	all, err := unmarked(ctx, tx, check, rack)
	if err != nil {
		return err
	}
	left, err := unmarked(ctx, seen{tx}, check, rack)
	if err != nil {
		return err
	}
	now := model.Now()
	// How many are left not marked: none, unless they are left so.
	leftOut := len(all) - len(left)
	switch {
	case len(left) == 0:
	case rest == "as_recorded":
		for _, d := range left {
			if _, err := tx.ExecContext(ctx, `INSERT INTO rack_check_items (rack_check_id, device_id, verdict, name, position_u, height_u, marked_by, version, created_at, updated_at)
				VALUES (?, ?, 'as_recorded', ?, ?, ?, ?, 1, ?, ?)`, check, d.ID, d.Name, d.PositionU, d.HeightU, by, now, now); err != nil {
				return mapError(err)
			}
		}
	case rest == "leave":
		leftOut = len(all)
	default:
		return &UnmarkedError{Devices: left}
	}
	_, err = tx.ExecContext(ctx, "UPDATE rack_checks SET open_rack = NULL, ended_at = ?, ended_by = ?, unmarked = ?, version = version + 1, updated_at = ? WHERE id = ?",
		now, by, leftOut, now, check)
	return err
}

// DeleteCheck deletes a check that is being done, with its marks: begun at the wrong rack. One
// that was ended is the record of what was found, and stays.
func (s *Store) DeleteCheck(ctx context.Context, tx *sql.Tx, id, version int64) error {
	if _, err := openCheck(ctx, tx, id); err != nil {
		return err
	}
	return deleteRow(ctx, tx, "rack_checks", id, version, func() (any, error) { return s.GetCheck(ctx, seen{tx}, id) })
}

// SettleHows are the ways a finding is settled, and the verdicts each is for.
var SettleHows = map[string][]string{
	// The serial read from the label goes into the device's record.
	"serial": {"different"},
	// A device found that is not on record was added to the records.
	"added": {"added"},
	// Nothing is changed from here: it was put right in another way, or it stays as it is.
	"left": {"missing", "different", "added"},
}

// SettleItem notes that a finding of an ended check was settled, and how. device is the device
// added to the records for a finding of one not on record ("added"). Changing the records (the
// serial) is for the caller, in the same write.
func (s *Store) SettleItem(ctx context.Context, tx *sql.Tx, check, id, version int64, how string, device *int64, by string) error {
	if err := mayChange(ctx, tx, "rack_checks", check); err != nil {
		return err
	}
	it, err := s.checkItem(ctx, seen{tx}, check, id)
	if err != nil {
		return err
	}
	var ended sql.NullInt64
	if err := tx.QueryRowContext(ctx, "SELECT ended_at FROM rack_checks WHERE id = ?", check).Scan(&ended); err != nil {
		return err
	}
	if !ended.Valid {
		return &ClosedError{Detail: "the check is still being done; its findings are settled once it is ended"}
	}
	if it.SettledAt != nil {
		return &ClosedError{Detail: "the finding was settled already, by " + it.SettledBy}
	}
	verdicts, ok := SettleHows[how]
	if !ok || !slices.Contains(verdicts, it.Verdict) {
		return &FieldError{Code: "invalid", Field: "how", Detail: fmt.Sprintf("a finding of a device that is %s is not settled by %q", strings.ReplaceAll(it.Verdict, "_", " "), how)}
	}
	if how == "serial" && (it.DeviceID == nil || it.Serial == "") {
		return &FieldError{Code: "invalid", Field: "how", Detail: "the finding has no serial, or its device was deleted"}
	}
	keep := it.DeviceID
	if how == "added" {
		if device == nil {
			return &FieldError{Code: "required", Field: "device_id", Detail: "the device that was added to the records"}
		}
		if err := mustExist(ctx, tx, "devices", device, "device_id"); err != nil {
			return err
		}
		keep = device
	}
	now := model.Now()
	res, err := tx.ExecContext(ctx, "UPDATE rack_check_items SET device_id = ?, settled_at = ?, settled_by = ?, settled_how = ?, version = version + 1, updated_at = ? WHERE id = ? AND version = ?",
		keep, now, by, how, now, id, version)
	if err != nil {
		return mapError(err)
	}
	return checkOne(res, func() (any, error) { return s.checkItem(ctx, seen{tx}, check, id) })
}

// RacksChecked is when each rack was last checked (of one rack, with rack not 0), and whether that
// is longer ago than days allow (0: never). Only a check that marked every device of the rack
// counts: a partial one that came after it is given beside it, and leaves the rack as due as it
// was. A rack with no device in it is never due: there is nothing to check against the records.
func (s *Store) RacksChecked(ctx context.Context, q querier, rack int64, days int) ([]model.RackChecked, error) {
	only, args := "", []any{}
	if rack != 0 {
		only, args = " WHERE r.id = ?", append(args, rack)
	}
	rows, err := q.QueryContext(ctx, `SELECT r.id, r.name, c.id, c.ended_at, ifnull(c.ended_by, ''),
		(SELECT count(*) FROM rack_check_items x WHERE x.rack_check_id = c.id AND x.verdict <> 'as_recorded'),
		(SELECT count(*) FROM rack_check_items x WHERE x.rack_check_id = c.id AND x.verdict <> 'as_recorded' AND x.settled_at IS NULL),
		(SELECT o.id FROM rack_checks o WHERE o.open_rack = r.id),
		(SELECT count(*) FROM devices d WHERE d.rack_id = r.id)
		FROM racks r LEFT JOIN rack_checks c ON c.id = (SELECT l.id FROM rack_checks l WHERE l.rack_id = r.id AND l.ended_at IS NOT NULL AND l.unmarked = 0
			ORDER BY l.ended_at DESC, l.id DESC LIMIT 1)`+only+`
		ORDER BY r.name, r.id`, args...)
	if err != nil {
		return nil, err
	}
	out := []model.RackChecked{}
	since := model.Now() - model.Millis(days)*24*hourMS
	for rows.Next() {
		var r model.RackChecked
		var devices int64
		if err := rows.Scan(&r.RackID, &r.RackName, &r.CheckID, &r.EndedAt, &r.EndedBy, &r.Found, &r.Open, &r.Checking, &devices); err != nil {
			rows.Close()
			return nil, err
		}
		r.Overdue = days > 0 && devices > 0 && (r.EndedAt == nil || *r.EndedAt < since)
		out = append(out, r)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	// The last partial check of each rack, given where it is later than the last whole one.
	rows, err = q.QueryContext(ctx, `SELECT r.id, p.id, p.ended_at, p.ended_by, p.unmarked FROM racks r
		JOIN rack_checks p ON p.id = (SELECT l.id FROM rack_checks l WHERE l.rack_id = r.id AND l.ended_at IS NOT NULL AND l.unmarked > 0
			ORDER BY l.ended_at DESC, l.id DESC LIMIT 1)`+only, args...)
	if err != nil {
		return nil, err
	}
	partial := map[int64]*model.CheckPartial{}
	for rows.Next() {
		var id int64
		var p model.CheckPartial
		if err := rows.Scan(&id, &p.CheckID, &p.EndedAt, &p.EndedBy, &p.Unmarked); err != nil {
			rows.Close()
			return nil, err
		}
		partial[id] = &p
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	for i := range out {
		if p := partial[out[i].RackID]; p != nil && (out[i].EndedAt == nil || p.EndedAt > *out[i].EndedAt) {
			out[i].Partial = p
		}
	}
	return out, nil
}

// RecheckOverdue opens a fault of each rack not checked within days (check.overdue), keeps the
// days since in those that are open, and closes those of racks checked since; with days 0 it
// closes them all. It gives whether any opened or closed.
func (s *Store) RecheckOverdue(ctx context.Context, tx *sql.Tx, days int) (bool, error) {
	open := map[int64]int64{}
	rows, err := tx.QueryContext(ctx, "SELECT id, rack_id FROM issues WHERE rack_id IS NOT NULL AND code = ? AND closed_at IS NULL", model.CheckOverdue)
	if err != nil {
		return false, err
	}
	for rows.Next() {
		var id, rack int64
		if err := rows.Scan(&id, &rack); err != nil {
			rows.Close()
			return false, err
		}
		open[rack] = id
	}
	if err := closeRows(rows); err != nil {
		return false, err
	}
	var racks []model.RackChecked
	if days > 0 {
		if racks, err = s.RacksChecked(ctx, tx, 0, days); err != nil {
			return false, err
		}
	}
	now := model.Now()
	changed := false
	for _, r := range racks {
		if !r.Overdue {
			continue
		}
		// Whole days since its last check; none for a rack never checked, which detail says.
		var since *float64
		detail := "never"
		if r.EndedAt != nil {
			d := float64((now - *r.EndedAt) / (24 * hourMS))
			since, detail = &d, ""
		}
		if id, ok := open[r.RackID]; ok {
			delete(open, r.RackID)
			if _, err := tx.ExecContext(ctx, "UPDATE issues SET value = ?, detail = ? WHERE id = ?", since, detail, id); err != nil {
				return false, err
			}
			continue
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO issues (rack_id, code, subject, level, value, unit, detail, opened_at) VALUES (?, ?, '', 'warning', ?, '', ?, ?)",
			r.RackID, model.CheckOverdue, since, detail, now); err != nil {
			return false, err
		}
		changed = true
	}
	for _, id := range open {
		if _, err := tx.ExecContext(ctx, "UPDATE issues SET closed_at = ? WHERE id = ?", now, id); err != nil {
			return false, err
		}
		changed = true
	}
	return changed, nil
}

// DateCheck gives an ended check and its marks the time they were made, as the example does for the
// checks it makes up: begun at began and ended a quarter of an hour later.
func (s *Store) DateCheck(ctx context.Context, tx *sql.Tx, id int64, began model.Millis) error {
	ended := began + 15*60*1000
	if _, err := tx.ExecContext(ctx, "UPDATE rack_check_items SET created_at = ?, updated_at = ? WHERE rack_check_id = ?", began, ended, id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE rack_checks SET created_at = ?, updated_at = ?, ended_at = ? WHERE id = ? AND ended_at IS NOT NULL", began, ended, ended, id)
	return err
}
