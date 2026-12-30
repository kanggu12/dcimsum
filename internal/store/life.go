package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
)

// How long devices are kept and looked after: the days of a device's life, the days kept once for
// each model, and the spare parts kept in each room.

// modelOfDevice is the SQL that holds a row of device_models, as m, to the maker and model a device,
// as d, is recorded with: in any case, as the list of models takes them. lower() on both sides, as
// PostgreSQL compares its case-blind type with plain text by the letters' case.
const modelOfDevice = "lower(m.manufacturer) = lower(d.recorded_manufacturer) AND lower(m.model) = lower(d.recorded_model) AND d.recorded_model <> ''"

// zones are the time zones read so far by name: a recheck of every device asks for the day once
// for each of them, and reading a zone reads a file.
var zones sync.Map

// today is the installation's day, in the time zone of its settings, as days are written.
func today(ctx context.Context, q querier) (string, error) {
	zone, err := zoneOf(ctx, q)
	if err != nil {
		return "", err
	}
	return model.Day(time.Now(), zone), nil
}

// DayIn is the installation's day as a write sees it, in the time zone of its settings.
func (s *Store) DayIn(ctx context.Context, q querier) (string, error) { return today(ctx, q) }

// zoneOf is the time zone of the settings.
func zoneOf(ctx context.Context, q querier) (*time.Location, error) {
	var raw string
	err := q.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = 'install.timezone'").Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	var name string
	zone := time.UTC
	// A zone that cannot be read is UTC, as the settings' own default is.
	if json.Unmarshal([]byte(raw), &name) == nil && name != "" {
		if z, ok := zones.Load(name); ok {
			zone = z.(*time.Location)
		} else if z, err := time.LoadLocation(name); err == nil {
			zones.Store(name, z)
			zone = z
		}
	}
	return zone, nil
}

// Today is the installation's day, in the time zone of its settings, as 2027-03-31.
func (s *Store) Today(ctx context.Context) (string, error) { return today(ctx, s.Read()) }

// dayAfter is the day n days after a day, as days are written.
func dayAfter(day string, n int) string {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return day
	}
	return t.AddDate(0, 0, n).Format(time.DateOnly)
}

// cleanDay takes the spaces off a day and makes an empty one none; a day that is not one, as
// 2027-02-30, is refused with the field it is of.
func cleanDay(day **string, field string) error {
	if *day == nil {
		return nil
	}
	s := strings.TrimSpace(**day)
	if s == "" {
		*day = nil
		return nil
	}
	t, err := time.Parse(time.DateOnly, s)
	// Parse takes a day of the month past its end for an error, and a year of five digits never
	// gets here: the text has ten letters.
	if err != nil || t.Year() < 1900 || t.Year() > 2200 {
		return &FieldError{Code: "invalid", Field: field, Detail: "not a day written as 2027-03-31"}
	}
	*day = &s
	return nil
}

// doneDay is cleanDay for the day that something was done on: one that has come. The day after today's passes as well, as
// somebody can be on the other side of midnight than the installation.
func doneDay(day **string, field, today string) error {
	if err := cleanDay(day, field); err != nil || *day == nil {
		return err
	}
	last := today
	if t, err := time.Parse(time.DateOnly, today); err == nil {
		last = t.AddDate(0, 0, 1).Format(time.DateOnly)
	}
	if **day > last {
		return &FieldError{Code: "future", Field: field, Detail: "that day has not come yet"}
	}
	if **day < "1990" {
		return &FieldError{Code: "out_of_range", Field: field, Detail: "that is longer ago than any of this"}
	}
	return nil
}

// checkLife checks the days of a device's life and tidies its contract.
func checkLife(l *model.DeviceLife) error {
	if err := cleanDay(&l.BoughtOn, "bought_on"); err != nil {
		return err
	}
	if err := cleanDay(&l.WarrantyEnds, "warranty_ends"); err != nil {
		return err
	}
	l.SupportContract, l.SupportNumber = strings.TrimSpace(l.SupportContract), strings.TrimSpace(l.SupportNumber)
	return nil
}

// lifeOf is what the health rules need of a device's life: the end of its warranty, its model and
// the end of the model's support, and the day it is.
func lifeOf(ctx context.Context, q querier, deviceID int64) (health.Life, error) {
	var r lifeRow
	err := q.QueryRowContext(ctx, "SELECT "+lifeColumns+" FROM devices d WHERE d.id = ?", deviceID).Scan(&r.warranty, &r.maker, &r.model, &r.support)
	if errors.Is(err, sql.ErrNoRows) {
		return health.Life{}, nil
	}
	if err != nil {
		return health.Life{}, err
	}
	l := r.life()
	owed, err := owedBy(ctx, q, []int64{deviceID})
	if err != nil {
		return l, err
	}
	l.Returns = owed[deviceID]
	// The day is read only for a device that has one to hold against it.
	if dated(l) {
		if l.Today, err = today(ctx, q); err != nil {
			return l, err
		}
	}
	return l, nil
}

// lifeColumns are what a device d has of its life, in the order that a lifeRow is read in.
const lifeColumns = "d.warranty_ends, d.recorded_manufacturer, d.recorded_model, (SELECT m.end_of_support FROM device_models m WHERE " + modelOfDevice + " LIMIT 1)"

type lifeRow struct {
	warranty, support sql.NullString
	maker, model      string
}

func (r lifeRow) life() health.Life {
	return health.Life{WarrantyEnds: r.warranty.String, SupportEnds: r.support.String, Model: strings.TrimSpace(r.maker + " " + r.model)}
}

// dated is whether there is a day to hold today's against.
func dated(l health.Life) bool {
	return l.WarrantyEnds != "" || l.SupportEnds != "" || len(l.Returns) > 0
}

// modelKey is how a model is told from another: its maker and its name in any case.
func modelKey(maker, name string) string { return strings.ToLower(maker + "\x00" + name) }

// fillModelDates gives each device the days kept for its model.
func fillModelDates(ctx context.Context, q querier, devs []model.Device) error {
	if len(devs) == 0 {
		return nil
	}
	kept, err := keptModels(ctx, q)
	if err != nil {
		return err
	}
	for i := range devs {
		d := &devs[i]
		if m, ok := kept[modelKey(d.RecordedManufacturer, d.RecordedModel)]; ok && d.RecordedModel != "" {
			d.EndOfSale, d.EndOfSupport = m.EndOfSale, m.EndOfSupport
		}
	}
	return nil
}

// keptModels are the rows of device_models by modelKey. There are as many as models were given a
// day, which is a few hundred at the most.
func keptModels(ctx context.Context, q querier) (map[string]model.StoredModel, error) {
	all, err := queryAll[model.StoredModel](ctx, q, selectFrom[model.StoredModel]("device_models"))
	if err != nil {
		return nil, err
	}
	out := make(map[string]model.StoredModel, len(all))
	for _, m := range all {
		out[modelKey(m.Manufacturer, m.Model)] = m
	}
	return out, nil
}

// checkModel tidies what is kept of a model and checks its days.
func checkModel(in *model.DeviceModelInput) error {
	in.Manufacturer, in.Model = strings.TrimSpace(in.Manufacturer), strings.TrimSpace(in.Model)
	if in.Model == "" {
		return &FieldError{Code: "required", Field: "model", Detail: "a model needs its name"}
	}
	if err := cleanDay(&in.EndOfSale, "end_of_sale"); err != nil {
		return err
	}
	if err := cleanDay(&in.EndOfSupport, "end_of_support"); err != nil {
		return err
	}
	return checkSpec(&in.ModelSpec)
}

// GetStoredModel is what is kept of one model, with how many devices are of it.
func (s *Store) GetStoredModel(ctx context.Context, q querier, id int64) (*model.StoredModel, error) {
	m, err := queryOne[model.StoredModel](ctx, q, selectFrom[model.StoredModel]("device_models")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	err = q.QueryRowContext(ctx, "SELECT count(*) FROM devices d JOIN device_models m ON "+modelOfDevice+" WHERE m.id = ?", id).Scan(&m.Devices)
	return m, err
}

// CreateStoredModel keeps days for a model, and finds the issues of its devices again.
func (s *Store) CreateStoredModel(ctx context.Context, tx *sql.Tx, in *model.DeviceModelInput) (int64, error) {
	if err := checkModel(in); err != nil {
		return 0, err
	}
	id, err := insertRow(ctx, tx, "device_models", in)
	if err != nil {
		return 0, err
	}
	return id, recheckModel(ctx, tx, in.Manufacturer, in.Model)
}

// UpdateStoredModel replaces what is kept of a model if it is still at version, and finds the
// issues of its devices again, and of those of its name before when it was renamed.
func (s *Store) UpdateStoredModel(ctx context.Context, tx *sql.Tx, id, version int64, in *model.DeviceModelInput) error {
	if err := checkModel(in); err != nil {
		return err
	}
	before, err := s.GetStoredModel(ctx, tx, id)
	if err != nil {
		return err
	}
	if err := updateRow(ctx, tx, "device_models", id, version, in, func() (any, error) { return s.GetStoredModel(ctx, seen{tx}, id) }); err != nil {
		return err
	}
	if modelKey(before.Manufacturer, before.Model) != modelKey(in.Manufacturer, in.Model) {
		if err := recheckModel(ctx, tx, before.Manufacturer, before.Model); err != nil {
			return err
		}
	}
	return recheckModel(ctx, tx, in.Manufacturer, in.Model)
}

// DeleteStoredModel forgets the days of a model, and the issues of its devices that came of them.
func (s *Store) DeleteStoredModel(ctx context.Context, tx *sql.Tx, id, version int64) error {
	before, err := s.GetStoredModel(ctx, tx, id)
	if err != nil {
		return err
	}
	if err := deleteRow(ctx, tx, "device_models", id, version, func() (any, error) { return s.GetStoredModel(ctx, seen{tx}, id) }); err != nil {
		return err
	}
	return recheckModel(ctx, tx, before.Manufacturer, before.Model)
}

// StoredModelID finds the days kept for a model by its maker and its name, in any case.
func (s *Store) StoredModelID(ctx context.Context, q querier, maker, name string) (int64, error) {
	return idBy(ctx, q, "SELECT id FROM device_models WHERE manufacturer = ? AND model = ?", strings.TrimSpace(maker), strings.TrimSpace(name))
}

// ListStoredModels is every model days are kept for, by its name.
func (s *Store) ListStoredModels(ctx context.Context, q querier) ([]model.StoredModel, error) {
	return queryAll[model.StoredModel](ctx, q, selectFrom[model.StoredModel]("device_models")+" ORDER BY model, manufacturer, id")
}

// recheckModel finds the faults of the devices of a model again: the end of its support is one.
func recheckModel(ctx context.Context, tx *sql.Tx, maker, name string) error {
	rows, err := tx.QueryContext(ctx, "SELECT id FROM devices WHERE lower(recorded_manufacturer) = lower(?) AND lower(recorded_model) = lower(?)", maker, name)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	later := gatheredOf(ctx)
	for _, id := range ids {
		if later != nil {
			later[id] = true
			continue
		}
		if err := recomputeIssues(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

// RecheckLife finds again the faults of the devices whose life issues can change as a day begins:
// a warranty that comes within the days of the settings or ends, a model whose support ends, an old part that
// is to be sent back, and every device that has one open. It gives the devices whose faults changed.
func (s *Store) RecheckLife(ctx context.Context) ([]int64, error) {
	r := s.Read()
	day, err := today(ctx, r)
	if err != nil {
		return nil, err
	}
	limits, err := Limits(ctx, r)
	if err != nil {
		return nil, err
	}
	// From yesterday, so that a warranty whose last day was yesterday has its issue closed.
	rows, err := r.QueryContext(ctx, `SELECT id FROM devices WHERE warranty_ends >= ? AND warranty_ends <= ?
		UNION SELECT device_id FROM issues WHERE closed_at IS NULL AND code IN (?, ?, ?)
		UNION SELECT d.id FROM devices d JOIN device_models m ON `+modelOfDevice+` WHERE m.end_of_support < ?
		UNION SELECT i.device_id FROM rma_items i JOIN rmas t ON t.id = i.rma_id WHERE i.device_id IS NOT NULL AND `+rmaOwes+` AND t.return_due <= ?`,
		dayAfter(day, -1), dayAfter(day, int(limits.WarrantyDays)), health.WarrantyEnding, health.EndOfSupport, health.ReturnDue, day, dayAfter(day, health.ReturnDays))
	if err != nil {
		return nil, err
	}
	var devs []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		devs = append(devs, id)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	return s.recheckDevices(ctx, devs)
}

// setToday reads the installation's day into a filter that needs one.
func (f *DeviceFilter) setToday(ctx context.Context, q querier) error {
	if f.Today != "" || f.WarrantyWithin == 0 && !f.WarrantyEnded && !f.SupportEnded {
		return nil
	}
	var err error
	f.Today, err = today(ctx, q)
	return err
}

// lifeWhere are the conditions of a filter on the days of devices' lives.
func (f DeviceFilter) lifeWhere() ([]string, []any) {
	var conds []string
	var args []any
	day := f.Today
	if day == "" {
		day = model.Day(time.Now(), time.UTC)
	}
	if f.WarrantyWithin > 0 {
		conds, args = append(conds, "d.warranty_ends >= ? AND d.warranty_ends <= ?"), append(args, day, dayAfter(day, f.WarrantyWithin))
	}
	if f.WarrantyMonth != "" {
		// From the month's first day to its last: the days are kept as text in every database,
		// 2027-03-31, so they compare as days do. A range, not LIKE '2027-03%', is the same SQL
		// on every database, and stays right should the column ever be a date.
		if first, err := time.Parse("2006-01", f.WarrantyMonth); err == nil {
			conds, args = append(conds, "d.warranty_ends >= ? AND d.warranty_ends <= ?"), append(args, first.Format(time.DateOnly), first.AddDate(0, 1, -1).Format(time.DateOnly))
		} else {
			// A month that is none matches no device, not every device: the API refuses one, and
			// a list of all would read as the month's.
			conds = append(conds, "1 = 0")
		}
	}
	if f.WarrantyEnded {
		conds, args = append(conds, "d.warranty_ends < ?"), append(args, day)
	}
	if f.SupportEnded {
		conds, args = append(conds, "d.id IN (SELECT d.id FROM devices d JOIN device_models m ON "+modelOfDevice+" WHERE m.end_of_support < ?)"), append(args, day)
	}
	return conds, args
}

// Spare parts

// SpareFilter narrows a list of spare parts. Zero values do not filter.
type SpareFilter struct {
	RoomID int64
	// Low is those with fewer than the fewest to keep.
	Low bool
	// Q is words to find in the name, the maker, the part number, the place and the description.
	Q string
}

// spareLow is the SQL for a part, as p, of which there are fewer than the fewest to keep.
const spareLow = "p.minimum > 0 AND p.quantity < p.minimum"

// ListSpares lists the spare parts that match f, by room and name.
func (s *Store) ListSpares(ctx context.Context, q querier, f SpareFilter) ([]model.Spare, error) {
	var conds []string
	var args []any
	if f.RoomID != 0 {
		conds, args = append(conds, "p.room_id = ?"), append(args, f.RoomID)
	}
	if f.Low {
		conds = append(conds, spareLow)
	}
	for _, w := range strings.Fields(f.Q) {
		like := "%" + likeEscape(w) + "%"
		conds = append(conds, `(p.name LIKE ? ESCAPE '\' OR p.manufacturer LIKE ? ESCAPE '\' OR p.part_number LIKE ? ESCAPE '\' OR p.location LIKE ? ESCAPE '\' OR p.description LIKE ? ESCAPE '\')`)
		args = append(args, like, like, like, like, like)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	cols := columnsOf(reflect.TypeFor[model.Spare]())
	list := make([]string, len(cols))
	for i, c := range cols {
		list[i] = "p." + c.name
	}
	out, err := queryAll[model.Spare](ctx, q, "SELECT "+strings.Join(list, ", ")+" FROM spares p"+where, args...)
	if err != nil {
		return nil, err
	}
	if err := fillSpares(ctx, q, out); err != nil {
		return nil, err
	}
	// Each room's together, also where two sites have one of the same name.
	slices.SortFunc(out, func(a, b model.Spare) int {
		return cmp.Or(naturalCompare(a.RoomName, b.RoomName), naturalCompare(a.SiteName, b.SiteName), cmp.Compare(a.RoomID, b.RoomID), naturalCompare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

// fillSpares adds the names of the room and site of each part, and whether it runs low.
func fillSpares(ctx context.Context, q querier, list []model.Spare) error {
	if len(list) == 0 {
		return nil
	}
	rooms, err := namesBy(ctx, q, "SELECT id, name FROM rooms")
	if err != nil {
		return err
	}
	sites, err := namesBy(ctx, q, "SELECT r.id, s.name FROM rooms r JOIN sites s ON s.id = r.site_id")
	if err != nil {
		return err
	}
	for i := range list {
		p := &list[i]
		p.RoomName, p.SiteName = rooms[p.RoomID], sites[p.RoomID]
		p.Low = p.Minimum > 0 && p.Quantity < p.Minimum
	}
	return nil
}

// GetSpare is one spare part.
func (s *Store) GetSpare(ctx context.Context, q querier, id int64) (*model.Spare, error) {
	p, err := queryOne[model.Spare](ctx, q, selectFrom[model.Spare]("spares")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	one := []model.Spare{*p}
	if err := fillSpares(ctx, q, one); err != nil {
		return nil, err
	}
	return &one[0], nil
}

// Warranties counts the devices by when their warranties end: in each month of the year to come,
// within the days of the settings, ended, and not on record.
func (s *Store) Warranties(ctx context.Context, q querier) (*model.Warranties, error) {
	day, err := today(ctx, q)
	if err != nil {
		return nil, err
	}
	limits, err := Limits(ctx, q)
	if err != nil {
		return nil, err
	}
	out := &model.Warranties{Today: day, Days: int64(limits.WarrantyDays), Months: []model.WarrantyMonth{}}
	first, err := time.Parse(time.DateOnly, day[:8]+"01")
	if err != nil {
		return nil, err
	}
	at := map[string]int{}
	for i := range 12 {
		m := first.AddDate(0, i, 0).Format("2006-01")
		at[m] = i
		out.Months = append(out.Months, model.WarrantyMonth{Month: m})
	}
	// The days compare as text, and the first seven letters of one are its month. Whole months, this
	// one from its first day: a month's column leads to the list of its devices (DeviceFilter's
	// WarrantyMonth), and from today on the column said 3 where the list held 5. What ended before
	// today is in the ended count as well.
	rows, err := q.QueryContext(ctx, `SELECT substr(warranty_ends, 1, 7), count(*) FROM devices
		WHERE warranty_ends >= ? AND warranty_ends < ? GROUP BY substr(warranty_ends, 1, 7)`, first.Format(time.DateOnly), first.AddDate(0, 12, 0).Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var m string
		var n int64
		if err := rows.Scan(&m, &n); err != nil {
			rows.Close()
			return nil, err
		}
		if i, ok := at[m]; ok {
			out.Months[i].Devices = n
		}
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	err = q.QueryRowContext(ctx, `SELECT
		COALESCE(sum(CASE WHEN warranty_ends >= ? AND warranty_ends <= ? THEN 1 ELSE 0 END), 0),
		COALESCE(sum(CASE WHEN warranty_ends < ? THEN 1 ELSE 0 END), 0),
		COALESCE(sum(CASE WHEN warranty_ends IS NULL THEN 1 ELSE 0 END), 0) FROM devices`,
		day, dayAfter(day, int(limits.WarrantyDays)), day).Scan(&out.Soon, &out.Ended, &out.None)
	return out, err
}

// SpareIDByName finds a spare part of a room by its name, in any case.
func (s *Store) SpareIDByName(ctx context.Context, q querier, roomID int64, name string) (int64, error) {
	return idBy(ctx, q, "SELECT id FROM spares WHERE room_id = ? AND name = ?", roomID, strings.TrimSpace(name))
}

// checkSpare tidies a spare part and checks its room.
func checkSpare(ctx context.Context, tx *sql.Tx, in *model.SpareInput) error {
	in.Manufacturer, in.PartNumber, in.Location = strings.TrimSpace(in.Manufacturer), strings.TrimSpace(in.PartNumber), strings.TrimSpace(in.Location)
	return mustExist(ctx, tx, "rooms", &in.RoomID, "room_id")
}

// CreateSpare adds a spare part to a room.
func (s *Store) CreateSpare(ctx context.Context, tx *sql.Tx, in *model.SpareInput) (int64, error) {
	if err := checkSpare(ctx, tx, in); err != nil {
		return 0, err
	}
	return insertRow(ctx, tx, "spares", in)
}

// UpdateSpare replaces a spare part if it is still at version.
func (s *Store) UpdateSpare(ctx context.Context, tx *sql.Tx, id, version int64, in *model.SpareInput) error {
	if err := checkSpare(ctx, tx, in); err != nil {
		return err
	}
	return updateRow(ctx, tx, "spares", id, version, in, func() (any, error) { return s.GetSpare(ctx, seen{tx}, id) })
}

// DeleteSpare deletes a spare part.
func (s *Store) DeleteSpare(ctx context.Context, tx *sql.Tx, id, version int64) error {
	return deleteRow(ctx, tx, "spares", id, version, func() (any, error) { return s.GetSpare(ctx, seen{tx}, id) })
}

// maxSpares is the most of one part a room keeps, as the API takes it.
const maxSpares = 1000000

// MoveSpare takes parts out of a room, with a negative by, or puts them in. The count changes in
// the database itself, so that two people who take the last one at once do not both get it. The
// device they went into must be on record.
func (s *Store) MoveSpare(ctx context.Context, tx *sql.Tx, id, by int64, deviceID *int64) error {
	if err := mayChange(ctx, tx, "spares", id); err != nil {
		return err
	}
	if err := mustExist(ctx, tx, "devices", deviceID, "device_id"); err != nil {
		return err
	}
	if deviceID != nil {
		// Its page says which parts went into it.
		if err := mayChange(ctx, tx, "devices", *deviceID); err != nil {
			return err
		}
	}
	res, err := tx.ExecContext(ctx, "UPDATE spares SET quantity = quantity + ?, version = version + 1, updated_at = ? WHERE id = ? AND quantity + ? >= 0 AND quantity + ? <= ?",
		by, model.Now(), id, by, by, maxSpares)
	if err != nil {
		return mapError(err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		return err
	}
	p, err := s.GetSpare(ctx, tx, id)
	if err != nil {
		return err
	}
	if by < 0 {
		return &FieldError{Code: "too_many", Field: "count", Detail: fmt.Sprintf("there are %d of %s in %s, fewer than %d", p.Quantity, p.Name, p.RoomName, -by)}
	}
	return &FieldError{Code: "invalid", Field: "count", Detail: fmt.Sprintf("a room keeps at most %d of one part", maxSpares)}
}

// SpareMovesFilter narrows the moves of spare parts to those of one part, of the parts of one room, or
// into and out of one device.
type SpareMovesFilter struct {
	SpareID, DeviceID int64
	// RoomID is only those of the parts that are kept in this room.
	RoomID int64
	// Before is only those with an id below it, for the next page.
	Before int64
	Limit  int
}

// ListSpareMoves lists when parts were taken out and put back, the last first. They are read from the
// audit log, which keeps how many, of or into which device and why with each: a table of their own
// would say the same twice, and as long as the log is kept.
func (s *Store) ListSpareMoves(ctx context.Context, q querier, f SpareMovesFilter) ([]model.SpareMoved, error) {
	// Somebody of some places reads the moves of the parts that are theirs, with what these say of a device that is not
	// theirs left out below.
	from, self := "audit", int64(0)
	if sc := scopeOf(ctx); sc != nil {
		from, self = "spare_moves", sc.user
		if f.DeviceID != 0 {
			// Whether a part went into a device is not said of one that is not there for them.
			there, err := visibleIDs(ctx, q, "devices", []int64{f.DeviceID})
			if err != nil || !there[f.DeviceID] {
				return []model.SpareMoved{}, err
			}
		}
	}
	query := `SELECT a.id, a.at, a.actor, a.verb, a.entity_id, a.summary, ifnull(a.after, '{}'), ifnull(p.name, ''), ifnull(m.name, ''), ifnull(a.user_id, 0)
		FROM ` + from + ` a LEFT JOIN spares p ON p.id = a.entity_id LEFT JOIN rooms m ON m.id = p.room_id
		WHERE a.entity = 'spare' AND a.verb IN ('take', 'put')`
	var args []any
	if f.SpareID != 0 {
		query, args = query+" AND a.entity_id = ?", append(args, f.SpareID)
	}
	if f.RoomID != 0 {
		query, args = query+" AND p.room_id = ?", append(args, f.RoomID)
	}
	if f.DeviceID != 0 {
		// The entry is JSON of this program's own writing: the key, its number and the comma after it.
		// Text in it cannot look so, as its quotes are escaped.
		query, args = query+" AND a.after LIKE ?", append(args, `%"device_id":`+strconv.FormatInt(f.DeviceID, 10)+`,%`)
	}
	if f.Before != 0 {
		query, args = query+" AND a.id < ?", append(args, f.Before)
	}
	rows, err := q.QueryContext(ctx, query+" ORDER BY a.id DESC LIMIT "+itoa(pageLimit(f.Limit, 100)), args...)
	if err != nil {
		return nil, err
	}
	out := []model.SpareMoved{}
	var by []int64
	for rows.Next() {
		var v model.SpareMoved
		var summary, after string
		var who int64
		if err := rows.Scan(&v.ID, &v.At, &v.Actor, &v.Way, &v.SpareID, &summary, &after, &v.Spare, &v.RoomName, &who); err != nil {
			rows.Close()
			return nil, err
		}
		var said struct {
			Count      int64  `json:"count"`
			Quantity   int64  `json:"quantity"`
			DeviceID   *int64 `json:"device_id"`
			DeviceName string `json:"device_name"`
			Note       string `json:"note"`
			Part       string `json:"part"`
			Room       string `json:"room"`
		}
		if err := json.Unmarshal([]byte(after), &said); err != nil {
			rows.Close()
			return nil, err
		}
		v.Count, v.Quantity, v.DeviceID, v.DeviceName, v.Note = said.Count, said.Quantity, said.DeviceID, said.DeviceName, said.Note
		// A part that was deleted is called as it was then.
		if v.Spare == "" {
			v.Spare, v.RoomName = cmp.Or(said.Part, summary), said.Room
		}
		out, by = append(out, v), append(by, who)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	// A device is called as it is now, and one that was deleted as it was then, with no id to follow.
	var ids []any
	for _, v := range out {
		if v.DeviceID != nil {
			ids = append(ids, *v.DeviceID)
		}
	}
	names, err := namesBy(ctx, q, "SELECT id, name FROM devices WHERE id IN ("+marks(len(ids))+")", ids...)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if d := out[i].DeviceID; d != nil {
			if name, ok := names[*d]; ok {
				out[i].DeviceName = name
			} else {
				out[i].DeviceID = nil
				if self != 0 && by[i] != self {
					// Deleted, or not theirs: nobody can say which. What was noted with it can name it too.
					out[i].DeviceName, out[i].Note = "", ""
				}
			}
		}
	}
	return out, nil
}
