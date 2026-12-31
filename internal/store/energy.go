package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/metrics"
	"github.com/kanggu12/dcimsum/internal/model"
)

// The electricity of a month. What the devices drew is in place_hours (placehours.go), by the rules that the graphs go
// by, and is not added up anew. What the whole facility took is said by its meters, whose hours are in energy_hours, or
// by its bills. The arithmetic of the two is in energysum.go.

// meterMetrics are the readings that say what goes through a device, the best first: a UPS takes in what it gives and
// what it loses itself, which is a part of what the facility takes.
var meterMetrics = []string{"ups.input", "ups.output", "power.draw"}

// readsOf is each of them by the word that the API has for it.
var readsOf = map[string]string{"ups.input": "input", "ups.output": "output", "power.draw": "power"}

// energyMeter is a row of energy_meters.
type energyMeter struct {
	ID int64 `db:"id"`
	model.EnergyOf
	DeviceID *int64 `db:"device_id"`
	Name     string `db:"name"`
	From     *int64 `db:"from_hour"`
	Until    *int64 `db:"until_hour"`
	Kept     int64  `db:"kept_hour"`
}

// counts tells whether it is a meter of its place in an hour.
func (m *energyMeter) counts(hour int64) bool {
	return (m.From == nil || hour >= *m.From) && (m.Until == nil || hour <= *m.Until)
}

// whereOf is the SQL for what is of a site or a room.
func whereOf(of model.EnergyOf) (string, []any) {
	if of.SiteID != nil {
		return "site_id = ?", []any{*of.SiteID}
	}
	return "room_id = ?", []any{of.RoomID}
}

// EnergyReport is the electricity of everything, of each site and of each room in the months from one to another, as
// far as the hours are over at now. A person who sees some places has those, and everything is those together.
func (s *Store) EnergyReport(ctx context.Context, q querier, from, to time.Time, now time.Time, price, co2 *float64) (*model.EnergyReport, error) {
	zone, err := zoneOf(ctx, q)
	if err != nil {
		return nil, err
	}
	// As RollPlaces has it: the last readings of an hour are stored a moment after its end.
	over := now.Add(-settled).UnixMilli()/hourMS - 1
	first, n, spans := energySpans(from, to, zone, over)
	out := &model.EnergyReport{From: from.Format("2006-01"), To: to.Format("2006-01"), Zone: zone.String(), Price: price, CO2: co2, Places: []model.EnergyPlace{}}
	sites, err := s.energySites(ctx, q)
	if err != nil {
		return nil, err
	}
	everything := scopeOf(ctx) == nil
	all, err := s.energyHours(Everything(ctx), q, sites, everything, first, n, over)
	if err != nil {
		return nil, err
	}
	if err := s.energyFacilities(ctx, q, sites, first, n); err != nil {
		return nil, err
	}
	out.Places = energyPlaces(sites, all, n, spans, energyRates{price, co2})
	return out, nil
}

// energySites are the sites with their rooms, by name, as far as the person sees all of each: of a room that only a rack
// of theirs stands in there is nothing to tell them.
func (s *Store) energySites(ctx context.Context, q querier) ([]*energySite, error) {
	whole, err := s.AllIDs(Wholly(ctx), q, "sites")
	if err != nil {
		return nil, err
	}
	mine, err := s.AllIDs(Wholly(ctx), q, "rooms")
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, "SELECT s.id, s.name, r.id, r.name FROM sites s LEFT JOIN rooms r ON r.site_id = s.id")
	if err != nil {
		return nil, err
	}
	of := map[int64]*energySite{}
	for rows.Next() {
		var site int64
		var room sql.NullInt64
		var name string
		var roomName sql.NullString
		if err := rows.Scan(&site, &name, &room, &roomName); err != nil {
			rows.Close()
			return nil, err
		}
		if of[site] == nil {
			of[site] = &energySite{id: site, name: name, partly: !whole[site]}
		}
		if room.Valid && mine[room.Int64] {
			of[site].rooms = append(of[site].rooms, &energyRoom{id: room.Int64, name: roomName.String})
		}
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	var out []*energySite
	for _, id := range sortedKeys(of) {
		if st := of[id]; !st.partly || len(st.rooms) > 0 {
			slices.SortStableFunc(st.rooms, func(a, b *energyRoom) int { return naturalCompare(a.name, b.name) })
			out = append(out, st)
		}
	}
	slices.SortStableFunc(out, func(a, b *energySite) int { return naturalCompare(a.name, b.name) })
	return out, nil
}

// emptiedAfter is how long a room that nothing is read of counts as one that ought to be read, while the devices that said
// what they draw still stand in it. After it they are taken for what was turned off and left standing: one such room
// would leave its site without a PUE for good.
const emptiedAfter = 31 * 24

// energyHours reads what the rooms drew in the n hours from first on into them, and what everything did when it is asked
// for. ctx sees everything: the rooms are those that the person may be told of.
func (s *Store) energyHours(ctx context.Context, q querier, sites []*energySite, everything bool, first int64, n int, over int64) (*energyLine, error) {
	rooms := map[int64]*energyRoom{}
	for _, st := range sites {
		for _, r := range st.rooms {
			r.line, r.from, r.to, r.usual = newEnergyLine(n), 1, 0, math.NaN()
			// All of a room is what is read of it: how many of its devices answered its graph says.
			r.line.whole = r.line.watts
			rooms[r.id] = r
		}
	}
	var all *energyLine
	if everything {
		all = newEnergyLine(n)
	}
	put := func(kind string, id, hour int64, watts, peak *float64) {
		line, i := all, int(hour-first)
		if kind == "room" {
			r := rooms[id]
			if r == nil {
				return
			}
			line = r.line
		}
		if line == nil || i < 0 || i >= n {
			return
		}
		line.watts[i], line.peak[i] = math.NaN(), math.NaN()
		if watts != nil {
			line.watts[i] = *watts
		}
		if peak != nil {
			line.peak[i] = *peak
		}
	}
	last := first + int64(n) - 1
	rows, err := q.QueryContext(ctx, `SELECT kind, place_id, hour, watts, peak FROM place_hours WHERE kind = 'room' AND place_id IN (SELECT id FROM rooms) AND hour >= ? AND hour <= ?
		UNION ALL SELECT kind, place_id, hour, watts, peak FROM place_hours WHERE kind = 'all' AND place_id = 0 AND hour >= ? AND hour <= ?`, first, last, first, last)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var kind string
		var id, hour int64
		var watts, peak *float64
		if err := rows.Scan(&kind, &id, &hour, &watts, &peak); err != nil {
			rows.Close()
			return nil, err
		}
		put(kind, id, hour, watts, peak)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	// The hours that are not kept yet: the last one or two, and after a start those that RollPlaces has not come to.
	done, till, err := s.rolledHours(ctx, q)
	if err != nil {
		return nil, err
	}
	todo := [][2]int64{{first, min(last, over)}}
	if done <= till {
		todo = [][2]int64{{first, min(last, done-1)}, {max(first, till+1), min(last, over)}}
	}
	for _, part := range todo {
		if part[0] > part[1] {
			continue
		}
		if part[1]-part[0] > 2*backHours {
			// A year of hours has none before the first reading of all.
			oldest, err := oldestHour(ctx, q)
			if err != nil {
				return nil, err
			}
			if !oldest.Valid {
				continue
			}
			part[0] = max(part[0], oldest.Int64)
		}
		// A month at a time, as each hour of each rack takes its place in memory.
		for lo := part[0]; lo <= part[1]; lo += 30 * 24 {
			more, err := s.addUpPlaces(ctx, q, placeScope{}, lo, min(part[1], lo+30*24-1), true, mostPeakHours)
			if err != nil {
				return nil, err
			}
			for k, v := range more {
				if k.kind == "room" || k.kind == "all" {
					put(k.kind, k.id, k.hour, v.watts, v.peak)
				}
			}
		}
	}
	return all, s.energyLives(ctx, q, rooms, first, n, over)
}

// oldestHour is the first hour that any device was read in, looked up for each by its place in the table.
func oldestHour(ctx context.Context, q querier) (oldest sql.NullInt64, err error) {
	err = q.QueryRowContext(ctx, `SELECT min(h) FROM (SELECT (SELECT min(hour) FROM sample_hours WHERE device_id = d.id AND source = w.source) AS h
		FROM devices d, (SELECT 'bmc' AS source UNION ALL SELECT 'ssh' UNION ALL SELECT 'snmp') w) oldest`).Scan(&oldest)
	return oldest, err
}

// energyLives finds from when to when each room had something that says what it draws: between the two an hour without a
// value is one that was missed.
func (s *Store) energyLives(ctx context.Context, q querier, rooms map[int64]*energyRoom, first int64, n int, over int64) error {
	const hour = "(SELECT h.hour FROM place_hours h WHERE h.kind = 'room' AND h.place_id = r.id AND h.watts IS NOT NULL ORDER BY h.hour"
	rows, err := q.QueryContext(ctx, "SELECT r.id, "+hour+" LIMIT 1), "+hour+` DESC LIMIT 1),
		iif(EXISTS (SELECT 1 FROM racks k JOIN devices d ON d.rack_id = k.id LEFT JOIN device_now w ON w.device_id = d.id
			WHERE k.room_id = r.id AND (w.power_from <> '' OR d.kind = 'pdu' AND EXISTS (SELECT 1 FROM facts f WHERE f.device_id = d.id AND f.key = 'pdu.power_watts'))), 1, 0) FROM rooms r`)
	if err != nil {
		return err
	}
	kept := map[int64]int64{}
	for rows.Next() {
		var id int64
		var from, to sql.NullInt64
		var there bool
		if err := rows.Scan(&id, &from, &to, &there); err != nil {
			rows.Close()
			return err
		}
		if to.Valid {
			kept[id] = to.Int64
		}
		r := rooms[id]
		if r == nil {
			continue
		}
		// Those that were added up just now are not among the kept.
		for i, w := range r.line.watts {
			if hour := first + int64(i); is(w) {
				if !from.Valid || hour < from.Int64 {
					from = sql.NullInt64{Int64: hour, Valid: true}
				}
				if !to.Valid || hour > to.Int64 {
					to = sql.NullInt64{Int64: hour, Valid: true}
				}
			}
		}
		if !from.Valid {
			continue
		}
		if there && over-to.Int64 < emptiedAfter {
			to.Int64 = max(to.Int64, over)
		}
		r.from, r.to = int(from.Int64-first), int(to.Int64-first)
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	for _, id := range sortedKeys(rooms) {
		if err := s.usualOf(ctx, q, rooms[id], kept[id]); err != nil {
			return err
		}
	}
	return nil
}

// usualOf finds what a room that was not read all the time drew on average in the last month that is kept of it, and what
// it did in this report before anything is. Whichever months are asked for, it is the same.
func (s *Store) usualOf(ctx context.Context, q querier, r *energyRoom, last int64) error {
	sum, hours, missed := 0.0, 0, false
	for h, w := range r.line.watts {
		if is(w) {
			sum, hours = sum+w, hours+1
		} else if h >= r.from && h <= r.to {
			missed = true
		}
	}
	if !missed {
		return nil
	}
	if hours > 0 {
		r.usual = sum / float64(hours)
	}
	if last == 0 {
		return nil
	}
	var watts sql.NullFloat64
	if err := q.QueryRowContext(ctx, "SELECT avg(watts) FROM place_hours WHERE kind = 'room' AND place_id = ? AND hour > ? AND hour <= ?", r.id, last-emptiedAfter, last).Scan(&watts); err != nil {
		return err
	}
	if watts.Valid {
		r.usual = watts.Float64
	}
	return nil
}

// energyFacilities reads the bills and the meters of the sites and the rooms.
func (s *Store) energyFacilities(ctx context.Context, q querier, sites []*energySite, first int64, n int) error {
	type place struct {
		fac    *energyFacility
		meters *int64
	}
	bySite, byRoom := map[int64]place{}, map[int64]place{}
	for _, st := range sites {
		if !st.partly {
			bySite[st.id] = place{&st.fac, &st.meters}
		}
		for _, r := range st.rooms {
			byRoom[r.id] = place{&r.fac, &r.meters}
		}
	}
	at := func(of model.EnergyOf) (place, bool) {
		if of.SiteID != nil {
			p, ok := bySite[*of.SiteID]
			return p, ok
		}
		p, ok := byRoom[*of.RoomID]
		return p, ok
	}
	bills, err := s.ListEnergyBills(ctx, q, model.EnergyOf{})
	if err != nil {
		return err
	}
	for i := range bills {
		p, ok := at(bills[i].EnergyOf)
		if !ok {
			continue
		}
		if p.fac.bills == nil {
			p.fac.bills = map[string]*model.EnergyBill{}
		}
		p.fac.bills[bills[i].Month] = &bills[i]
	}
	meters, err := energyMeters(ctx, q, model.EnergyOf{})
	if err != nil {
		return err
	}
	of := map[*energyFacility][]*energyMeter{}
	for i := range meters {
		p, ok := at(meters[i].EnergyOf)
		if !ok {
			continue
		}
		if meters[i].Until == nil {
			*p.meters++
		}
		of[p.fac] = append(of[p.fac], &meters[i])
	}
	for fac, list := range of {
		// What a meter says of the place is the person's to know, also when the device stands where they do not go.
		if fac.meters, err = s.metered(Everything(ctx), q, list, first, n); err != nil {
			return err
		}
	}
	return nil
}

// metered adds up the meters of a place in each of the n hours from first on. An hour in which one of those that count in
// it was not read has no sum: of the others alone it would be a power that nobody took.
func (s *Store) metered(ctx context.Context, q querier, meters []*energyMeter, first int64, n int) ([]float64, error) {
	each := make([][]float64, len(meters))
	for i, m := range meters {
		line, err := s.meterLine(ctx, q, m, first, n)
		if err != nil {
			return nil, err
		}
		each[i] = line
	}
	out := noHours(n)
	for h := range n {
		sum, some, all := 0.0, false, true
		for i, m := range meters {
			if !m.counts(first + int64(h)) {
				continue
			}
			some, all, sum = true, all && is(each[i][h]), sum+each[i][h]
		}
		if some && all {
			out[h] = sum
		}
	}
	return out, nil
}

// meterLine is what a meter says in the n hours from first on: what is kept of it, and what is not yet, read of its
// device.
func (s *Store) meterLine(ctx context.Context, q querier, m *energyMeter, first int64, n int) ([]float64, error) {
	out := noHours(n)
	last := first + int64(n) - 1
	rows, err := q.QueryContext(ctx, "SELECT hour, watts FROM energy_hours WHERE meter_id = ? AND hour >= ? AND hour <= ?", m.ID, first, last)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var hour int64
		var watts float64
		if err := rows.Scan(&hour, &watts); err != nil {
			rows.Close()
			return nil, err
		}
		out[hour-first] = watts
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	if m.DeviceID == nil {
		return out, nil
	}
	fresh, err := s.metersHours(ctx, q, *m.DeviceID, max(first, m.Kept+1), last)
	for hour, watts := range fresh {
		out[hour-first] = watts
	}
	return out, err
}

// metersHours are the average power through a device in the hours from one to another, by the best that it says.
func (s *Store) metersHours(ctx context.Context, q querier, device, from, to int64) (map[int64]float64, error) {
	if from > to {
		return nil, nil
	}
	names, err := seriesNames(ctx, q, meterMetrics)
	if err != nil || len(names) == 0 {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, "SELECT hour, data FROM sample_hours WHERE device_id = ? AND source = 'snmp' AND hour >= ? AND hour <= ?", device, from, to)
	if err != nil {
		return nil, err
	}
	out := map[int64]float64{}
	for rows.Next() {
		var hour int64
		var data sql.RawBytes
		if err := rows.Scan(&hour, &data); err != nil {
			rows.Close()
			return nil, err
		}
		if _, watts, ok := throughOf(data, names); ok {
			out[hour] = watts
		}
	}
	return out, closeRows(rows)
}

// throughOf is the power that an hour of a device says goes through it, and which reading that is.
func throughOf(data []byte, names map[uint64]metrics.Series) (metric string, watts float64, ok bool) {
	best := len(meterMetrics)
	metrics.EachSpan(data, func(id uint64, sp metrics.Span) {
		if i := slices.Index(meterMetrics, names[id].Metric); i >= 0 && i < best {
			best, watts = i, sp.Avg()
		}
	})
	if best == len(meterMetrics) {
		return "", 0, false
	}
	return meterMetrics[best], watts, true
}

// RollEnergy keeps the hours of the meters that are over beside them, for longer than those of their devices are.
func (s *Store) RollEnergy(ctx context.Context, now time.Time) error {
	over := now.Add(-settled).UnixMilli()/hourMS - 1
	todo, err := queryAll[energyMeter](ctx, s.Read(), selectFrom[energyMeter]("energy_meters")+" WHERE device_id IS NOT NULL AND kept_hour < ? AND (until_hour IS NULL OR kept_hour < until_hour) ORDER BY id", over)
	if err != nil {
		return err
	}
	for i := range todo {
		m := &todo[i]
		from, to := m.Kept+1, over
		if m.From != nil {
			from = max(from, *m.From)
		}
		if m.Until != nil {
			to = min(to, *m.Until)
		}
		mark, err := s.GetMeta(ctx, s.Read(), hoursChanged)
		if err != nil {
			return err
		}
		// Read outside of the write, which nothing else has to wait for then.
		hours, err := s.metersHours(ctx, s.Read(), *m.DeviceID, from, to)
		if err != nil {
			return err
		}
		if err := s.Write(ctx, func(tx *sql.Tx) error {
			// Only as it was read: the meter may be gone by now, or its hours be opened again.
			if now, err := s.GetMeta(ctx, tx, hoursChanged); err != nil || now != mark {
				return err
			}
			res, err := tx.ExecContext(ctx, "UPDATE energy_meters SET kept_hour = ? WHERE id = ? AND kept_hour = ?", to, m.ID, m.Kept)
			if err != nil {
				return err
			}
			if changed, err := res.RowsAffected(); err != nil || changed == 0 {
				return err
			}
			return keepMeterHours(ctx, tx, m.ID, hours)
		}); err != nil {
			return err
		}
	}
	return nil
}

// reopenMeters has the hours of the meters from one on read of their devices again. What is kept of them stays until then.
func reopenMeters(ctx context.Context, tx *sql.Tx, hour int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE energy_meters SET kept_hour = ? WHERE kept_hour >= ?", max(0, hour-1), hour)
	return err
}

// leaveMeters ends the meters that a device is, as it is deleted: with the last hour that it was read in, which are kept
// beside them first. The others of a place go on without it; one more that was never read again would have left them
// without a sum for good.
func (s *Store) leaveMeters(ctx context.Context, tx *sql.Tx, device int64) error {
	meters, err := queryAll[energyMeter](Everything(ctx), tx, selectFrom[energyMeter]("energy_meters")+" WHERE device_id = ? AND until_hour IS NULL ORDER BY id", device)
	if err != nil {
		return err
	}
	at := model.Now()
	for i := range meters {
		m := &meters[i]
		from := m.Kept + 1
		if m.From != nil {
			from = max(from, *m.From)
		}
		hours, err := s.metersHours(Everything(ctx), tx, device, from, int64(at)/hourMS)
		if err != nil {
			return err
		}
		if err := keepMeterHours(ctx, tx, m.ID, hours); err != nil {
			return err
		}
		var last sql.NullInt64
		if err := tx.QueryRowContext(ctx, "SELECT max(hour) FROM energy_hours WHERE meter_id = ?", m.ID).Scan(&last); err != nil {
			return err
		}
		if !last.Valid {
			// It never said anything, and stands for nothing.
			_, err = tx.ExecContext(ctx, "DELETE FROM energy_meters WHERE id = ?", m.ID)
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE energy_meters SET kept_hour = ?, until_hour = ?, version = version + 1, updated_at = ? WHERE id = ?", last.Int64, last.Int64, at, m.ID)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func keepMeterHours(ctx context.Context, tx *sql.Tx, meter int64, hours map[int64]float64) error {
	b := batch{tx: tx, into: "INSERT INTO energy_hours (meter_id, hour, watts)", after: " ON CONFLICT (meter_id, hour) DO UPDATE SET watts = excluded.watts"}
	for _, hour := range sortedKeys(hours) {
		if err := b.add(ctx, meter, hour, round3(hours[hour])); err != nil {
			return err
		}
	}
	return b.write(ctx)
}

// pruneEnergy deletes the hours of meters that are older than a time, and the meters that counted before it alone.
func pruneEnergy(ctx context.Context, tx *sql.Tx, before int64) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM energy_hours WHERE meter_id IN (SELECT id FROM energy_meters) AND hour < ?", before); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM energy_meters WHERE until_hour < ?", before)
	return err
}

// Meters

// energyMeters are the rows of a site, of a room, or of all that the person sees with neither.
func energyMeters(ctx context.Context, q querier, of model.EnergyOf) ([]energyMeter, error) {
	where, args := "1 = 1", []any(nil)
	if of.SiteID != nil || of.RoomID != nil {
		where, args = whereOf(of)
	}
	return queryAll[energyMeter](ctx, q, selectFrom[energyMeter]("energy_meters")+" WHERE "+where+" ORDER BY id", args...)
}

// ListEnergyMeters are the meters of a site or a room, or of all of them with neither, those that were replaced as well.
func (s *Store) ListEnergyMeters(ctx context.Context, q querier, of model.EnergyOf) ([]model.EnergyMeter, error) {
	list, err := energyMeters(ctx, q, of)
	if err != nil {
		return nil, err
	}
	var devices []int64
	for _, m := range list {
		if m.DeviceID != nil {
			devices = append(devices, *m.DeviceID)
		}
	}
	seen, err := visibleIDs(ctx, q, "devices", devices)
	if err != nil {
		return nil, err
	}
	now, err := s.meterStates(Everything(ctx), q, devices)
	if err != nil {
		return nil, err
	}
	names, err := namesBy(Everything(ctx), q, "SELECT id, name FROM devices WHERE id IN ("+inList(devices)+")")
	if err != nil {
		return nil, err
	}
	out := []model.EnergyMeter{}
	for _, m := range list {
		v := model.EnergyMeter{ID: m.ID, EnergyOf: m.EnergyOf, Name: m.Name}
		if m.From != nil {
			at := model.Millis(*m.From * hourMS)
			v.From = &at
		}
		if m.Until != nil {
			at := model.Millis((*m.Until + 1) * hourMS)
			v.Until = &at
		}
		if m.DeviceID != nil {
			if seen[*m.DeviceID] {
				v.DeviceID, v.Name = m.DeviceID, names[*m.DeviceID]
			}
			st := now[*m.DeviceID]
			v.Reads, v.Watts = st.reads, st.watts
		}
		out = append(out, v)
	}
	slices.SortStableFunc(out, func(a, b model.EnergyMeter) int { return naturalCompare(a.Name, b.Name) })
	return out, nil
}

// meterState is what a device says of the power that goes through it, and what it says now.
type meterState struct {
	reads string
	watts *float64
}

// meterStates are those of some devices, or of every device that says a power with none named.
func (s *Store) meterStates(ctx context.Context, q querier, devices []int64) (map[int64]meterState, error) {
	names, err := seriesNames(ctx, q, meterMetrics)
	if err != nil {
		return nil, err
	}
	out := map[int64]meterState{}
	// By its last hour, which is there also when it does not answer at the moment.
	where := "1 = 1"
	if devices != nil {
		where = "d.id IN (" + inList(slices.Clone(devices)) + ")"
	}
	last := func(table, by string) string {
		return "(SELECT x.data FROM " + table + " x WHERE x.device_id = d.id AND x.source = 'snmp' ORDER BY x." + by + " DESC LIMIT 1)"
	}
	rows, err := q.QueryContext(ctx, "SELECT d.id, "+last("sample_hours", "hour")+", iif(w.snmp_ok = 1 AND w.snmp_seen_at >= ?, "+last("samples", "at")+
		", NULL) FROM devices d JOIN device_now w ON w.device_id = d.id AND w.snmp_seen_at IS NOT NULL WHERE "+where, seenSince())
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var hour, reading sql.RawBytes
		if err := rows.Scan(&id, &hour, &reading); err != nil {
			rows.Close()
			return nil, err
		}
		metric, _, ok := throughOf(hour, names)
		if !ok {
			continue
		}
		st := meterState{reads: readsOf[metric]}
		metrics.EachValue(reading, func(series uint64, v float32) {
			if names[series].Metric == metric {
				w := float64(v)
				st.watts = &w
			}
		})
		out[id] = st
	}
	return out, closeRows(rows)
}

// ListMeterDevices are the devices that can be a meter: those that say over SNMP what power goes through them.
func (s *Store) ListMeterDevices(ctx context.Context, q querier) ([]model.MeterDevice, error) {
	states, err := s.meterStates(ctx, q, nil)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT d.id, d.name, d.kind, d.recorded_model, ifnull(s.name, ''), ifnull(r.name, ''), ifnull(k.name, '') FROM devices d
		LEFT JOIN racks k ON k.id = d.rack_id LEFT JOIN rooms r ON r.id = k.room_id LEFT JOIN sites s ON s.id = r.site_id WHERE d.id IN (`+inList(sortedKeys(states))+")")
	if err != nil {
		return nil, err
	}
	out := []model.MeterDevice{}
	for rows.Next() {
		var v model.MeterDevice
		var site, room, rack string
		if err := rows.Scan(&v.DeviceID, &v.Name, &v.Kind, &v.Model, &site, &room, &rack); err != nil {
			rows.Close()
			return nil, err
		}
		v.Place = strings.Join(slices.DeleteFunc([]string{site, room, rack}, func(p string) bool { return p == "" }), " / ")
		v.Reads, v.Watts = states[v.DeviceID].reads, states[v.DeviceID].watts
		out = append(out, v)
	}
	slices.SortStableFunc(out, func(a, b model.MeterDevice) int { return naturalCompare(a.Name, b.Name) })
	return out, closeRows(rows)
}

// energyPlace is the name of the site or room that something is written of, which the person may change.
func energyPlace(ctx context.Context, tx *sql.Tx, of model.EnergyOf) (name string, err error) {
	if (of.SiteID == nil) == (of.RoomID == nil) {
		return "", &FieldError{Code: "invalid", Field: "site_id", Detail: "name either a site or a room"}
	}
	table, id, field := "sites", of.SiteID, "site_id"
	if of.RoomID != nil {
		table, id, field = "rooms", of.RoomID, "room_id"
	}
	if err := mustExist(ctx, seen{tx}, table, id, field); err != nil {
		return "", err
	}
	if err := mayChange(ctx, tx, table, *id); err != nil {
		return "", err
	}
	err = tx.QueryRowContext(ctx, "SELECT name FROM "+table+" WHERE id = ?", *id).Scan(&name)
	return name, err
}

// SetEnergyMeters makes some devices the meters of a site or a room, and tells its name and what they were and are.
func (s *Store) SetEnergyMeters(ctx context.Context, tx *sql.Tx, in *model.EnergyMetersInput) (name string, before, after []model.EnergyMeter, err error) {
	if name, err = energyPlace(ctx, tx, in.EnergyOf); err != nil {
		return "", nil, nil, err
	}
	have, err := energyMeters(Everything(ctx), tx, in.EnergyOf)
	if err != nil {
		return "", nil, nil, err
	}
	if before, err = s.ListEnergyMeters(ctx, seen{tx}, in.EnergyOf); err != nil {
		return "", nil, nil, err
	}
	want := slices.Clone(in.Devices)
	// Those that count now, as the person sees them. One that stands where they do not go they can neither name nor take
	// away: it stays.
	var now []int64
	for _, m := range before {
		if m.Until == nil && m.DeviceID != nil {
			now = append(now, *m.DeviceID)
		}
	}
	for _, m := range have {
		if m.Until == nil && m.DeviceID != nil && !slices.Contains(now, *m.DeviceID) {
			want = append(want, *m.DeviceID)
		}
	}
	slices.Sort(now)
	slices.Sort(want)
	want = slices.Compact(want)
	if in.Was != nil {
		was := slices.Clone(*in.Was)
		if slices.Sort(was); !slices.Equal(slices.Compact(was), now) {
			return "", nil, nil, &FieldError{Code: "changed", Field: "devices", Detail: "somebody else has chosen other meters for it since"}
		}
	}
	if err := s.checkMeters(ctx, tx, in, want, have); err != nil {
		return "", nil, nil, err
	}
	always := in.Since == "always" || in.Since == "" && len(have) == 0
	at := model.Now()
	hour := int64(at) / hourMS
	there := map[int64]bool{}
	for i := range have {
		m := &have[i]
		keep := m.Until == nil && m.DeviceID != nil && slices.Contains(want, *m.DeviceID)
		switch {
		case keep:
			there[*m.DeviceID] = true
			if always && m.From != nil {
				// From the first hour on, which are not kept of it yet.
				if _, err := tx.ExecContext(ctx, "UPDATE energy_meters SET from_hour = NULL, kept_hour = 0, version = version + 1, updated_at = ? WHERE id = ?", at, m.ID); err != nil {
					return "", nil, nil, err
				}
			}
		case always, m.Until == nil && m.From != nil && *m.From >= hour:
			// It never was one, or not for an hour.
			if _, err := tx.ExecContext(ctx, "DELETE FROM energy_meters WHERE id = ?", m.ID); err != nil {
				return "", nil, nil, err
			}
		case m.Until == nil:
			if _, err := tx.ExecContext(ctx, "UPDATE energy_meters SET until_hour = ?, version = version + 1, updated_at = ? WHERE id = ?", hour-1, at, m.ID); err != nil {
				return "", nil, nil, err
			}
		}
	}
	names, err := namesBy(Everything(ctx), tx, "SELECT id, name FROM devices WHERE id IN ("+inList(slices.Clone(want))+")")
	if err != nil {
		return "", nil, nil, err
	}
	for _, id := range want {
		if there[id] {
			continue
		}
		var from *int64
		if !always {
			from = &hour
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO energy_meters (site_id, room_id, device_id, name, from_hour, version, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 1, ?, ?)",
			in.SiteID, in.RoomID, id, names[id], from, at, at); err != nil {
			return "", nil, nil, mapError(err)
		}
	}
	after, err = s.ListEnergyMeters(ctx, seen{tx}, in.EnergyOf)
	return name, before, after, err
}

// checkMeters refuses devices that would not say what a place takes: one that says no power, one whose power is of
// another place already, and one that is fed by another of them, whose power that one has in its own.
func (s *Store) checkMeters(ctx context.Context, tx *sql.Tx, in *model.EnergyMetersInput, want []int64, have []energyMeter) error {
	of := in.EnergyOf
	if len(want) == 0 {
		return nil
	}
	refuse := func(id int64, why *FieldError) error {
		why.Field = "devices"
		// One that the person does not see is not among those that they sent.
		if i := slices.Index(in.Devices, id); i >= 0 {
			why.Field += "[" + itoa(i) + "]"
		}
		return why
	}
	visible, err := visibleIDs(ctx, seen{tx}, "devices", want)
	if err != nil {
		return err
	}
	all := Everything(ctx)
	names, err := namesBy(all, tx, "SELECT id, name FROM devices WHERE id IN ("+inList(slices.Clone(want))+")")
	if err != nil {
		return err
	}
	for id := range names {
		if !visible[id] {
			names[id] = "a device that you do not see"
		}
	}
	states, err := s.meterStates(all, tx, want)
	if err != nil {
		return err
	}
	for _, id := range want {
		mine := slices.ContainsFunc(have, func(m energyMeter) bool { return m.Until == nil && m.DeviceID != nil && *m.DeviceID == id })
		switch {
		case mine:
			// It is one, whether the person sees it and whether it answers or not.
		case !visible[id]:
			return refuse(id, &FieldError{Code: "not_found", Detail: fmt.Sprintf("there is no device with id %d", id)})
		case states[id].reads == "":
			return refuse(id, &FieldError{Code: "no_power", Detail: names[id] + " does not say over SNMP what power goes through it"})
		}
	}
	// Of the places beside this one: in both its power would be in the sum of the two twice. A site and its room may
	// have the same, as only one of the two counts.
	beside := "site_id IS NOT NULL AND site_id <> ?"
	id := of.SiteID
	if of.RoomID != nil {
		beside, id = "room_id IS NOT NULL AND room_id <> ?", of.RoomID
	}
	var device int64
	var other model.EnergyOf
	err = tx.QueryRowContext(all, "SELECT device_id, site_id, room_id FROM energy_meters WHERE until_hour IS NULL AND "+beside+
		" AND device_id IN ("+inList(slices.Clone(want))+") ORDER BY device_id LIMIT 1", *id).Scan(&device, &other.SiteID, &other.RoomID)
	if err == nil {
		// By its name if they see it.
		place, query, at := "another site", "SELECT name FROM sites WHERE id = ?", other.SiteID
		if other.RoomID != nil {
			place, query, at = "another room", "SELECT name FROM rooms WHERE id = ?", other.RoomID
		}
		if err := (seen{tx}).QueryRowContext(ctx, query, *at).Scan(&place); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		return refuse(device, &FieldError{Code: "taken", Detail: names[device] + " is a meter of " + place + " already, and would count twice"})
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	// The meters of those places are in the same sums, of the site and of everything: a UPS that is one there has a PDU
	// that is one here in its own.
	others, err := ids(all, tx, "SELECT device_id FROM energy_meters WHERE until_hour IS NULL AND device_id IS NOT NULL AND "+beside, *id)
	if err != nil {
		return err
	}
	lower, upper, err := nested(all, tx, want, others)
	if err != nil || lower == 0 {
		return err
	}
	one, two, way := lower, upper, " is fed by "
	if !slices.Contains(want, lower) {
		one, two, way = upper, lower, " feeds "
	}
	name := names[two]
	if name == "" {
		name = "a meter of another place"
	}
	return refuse(one, &FieldError{Code: "nested", Detail: names[one] + way + name + ", and the power of the one is in that of the other"})
}

// nested finds a device that gets its power through another, by the chain of the power and the power cables: both among
// some devices, or one of them among others. It is 0 when there is none.
func nested(ctx context.Context, q querier, devices, others []int64) (lower, upper int64, err error) {
	among, mine := map[int64]bool{}, map[int64]bool{}
	for _, id := range others {
		among[id] = true
	}
	for _, id := range devices {
		among[id], mine[id] = true, true
	}
	// What feeds what: a PDU on a circuit gets its power from the UPS of the panel's source, and one plugged into a UPS
	// from that.
	up := map[int64][]int64{}
	rows, err := q.QueryContext(ctx, `SELECT c.device_id, s.device_id FROM pdu_circuits c JOIN power_circuits k ON k.id = c.circuit_id JOIN power_panels p ON p.id = k.panel_id
			JOIN power_sources s ON s.id = p.source_id WHERE s.device_id IS NOT NULL
		UNION SELECT x.device_id, e.device_id FROM cables c JOIN cable_ends e ON e.cable_id = c.id JOIN cable_ends x ON x.cable_id = c.id AND x.side <> e.side
			JOIN devices u ON u.id = e.device_id JOIN devices d ON d.id = x.device_id WHERE c.kind = 'power' AND c.status <> 'planned' AND u.kind = 'ups' AND d.kind <> 'ups'`)
	if err != nil {
		return 0, 0, err
	}
	for rows.Next() {
		var a, b int64
		if err := rows.Scan(&a, &b); err != nil {
			rows.Close()
			return 0, 0, err
		}
		if a != b {
			up[a] = append(up[a], b)
		}
	}
	if err := closeRows(rows); err != nil {
		return 0, 0, err
	}
	for _, id := range sortedKeys(among) {
		been := map[int64]bool{id: true}
		for next := []int64{id}; len(next) > 0; {
			at := next[0]
			next = next[1:]
			for _, over := range up[at] {
				if among[over] && over != id && (mine[id] || mine[over]) {
					return id, over, nil
				}
				if !been[over] {
					been[over] = true
					next = append(next, over)
				}
			}
		}
	}
	// Two PDUs or two UPSes on one cable: which is the first cannot be told, and one of them has the other in its own.
	rows, err = q.QueryContext(ctx, `SELECT min(e.device_id), max(e.device_id) FROM cables c JOIN cable_ends e ON e.cable_id = c.id
		WHERE c.kind = 'power' AND c.status <> 'planned' AND e.device_id IN (`+inList(sortedKeys(among))+`) GROUP BY c.id HAVING count(DISTINCT e.device_id) > 1 ORDER BY c.id`)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		if err := rows.Scan(&lower, &upper); err != nil {
			return 0, 0, err
		}
		if mine[lower] || mine[upper] {
			return lower, upper, nil
		}
	}
	return 0, 0, rows.Err()
}

// Bills

// ListEnergyBills are the months that were typed in for a site, for a room, or for all with neither, by month.
func (s *Store) ListEnergyBills(ctx context.Context, q querier, of model.EnergyOf) ([]model.EnergyBill, error) {
	where, args := "1 = 1", []any(nil)
	if of.SiteID != nil || of.RoomID != nil {
		where, args = whereOf(of)
	}
	out, err := queryAll[model.EnergyBill](ctx, q, selectFrom[model.EnergyBill]("energy_months")+" WHERE "+where+" ORDER BY month, id", args...)
	if out == nil {
		out = []model.EnergyBill{}
	}
	return out, err
}

// SetEnergyBills writes some months of a site or a room, all of them or none, and tells its name and what was there of
// these months before and is after.
func (s *Store) SetEnergyBills(ctx context.Context, tx *sql.Tx, of model.EnergyOf, bills []model.EnergyBillInput) (name string, before, after []model.EnergyBill, err error) {
	if name, err = energyPlace(ctx, tx, of); err != nil {
		return "", nil, nil, err
	}
	zone, err := zoneOf(ctx, tx)
	if err != nil {
		return "", nil, nil, err
	}
	have, err := s.ListEnergyBills(Everything(ctx), tx, of)
	if err != nil {
		return "", nil, nil, err
	}
	at := model.Now()
	this := at.Time().In(zone).Format("2006-01")
	named := map[string]bool{}
	where, args := whereOf(of)
	for i, b := range bills {
		field := func(name string) string { return "bills[" + itoa(i) + "]." + name }
		switch {
		case named[b.Month]:
			return "", nil, nil, &FieldError{Code: "duplicate", Field: field("month"), Detail: b.Month + " is there twice"}
		case b.Month > this:
			return "", nil, nil, &FieldError{Code: "out_of_range", Field: field("month"), Detail: b.Month + " has not begun"}
		}
		named[b.Month] = true
		var was *model.EnergyBill
		if j := slices.IndexFunc(have, func(v model.EnergyBill) bool { return v.Month == b.Month }); j >= 0 {
			was = &have[j]
			before = append(before, *was)
		}
		if b.Version != nil {
			// Somebody else wrote the month since it was read, or took it away.
			switch {
			case was != nil && was.Version != *b.Version:
				return "", nil, nil, &VersionError{Current: *was}
			case was == nil && *b.Version != 0:
				return "", nil, nil, &FieldError{Code: "changed", Field: field("month"), Detail: "somebody else has taken away the bill of " + b.Month + " since"}
			}
		}
		if b.KWh == nil || *b.KWh == 0 {
			if b.Cost != nil && *b.Cost > 0 {
				return "", nil, nil, &FieldError{Code: "required", Field: field("kwh"), Detail: "a cost without the energy that it is of"}
			}
			if was != nil {
				_, err = tx.ExecContext(ctx, "DELETE FROM energy_months WHERE id = ?", was.ID)
			}
		} else if was != nil {
			_, err = tx.ExecContext(ctx, "UPDATE energy_months SET kwh = ?, cost = ?, note = ?, version = version + 1, updated_at = ? WHERE id = ?", *b.KWh, b.Cost, b.Note, at, was.ID)
		} else {
			_, err = tx.ExecContext(ctx, "INSERT INTO energy_months (site_id, room_id, month, kwh, cost, note, version, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?)",
				of.SiteID, of.RoomID, b.Month, *b.KWh, b.Cost, b.Note, at, at)
		}
		if err != nil {
			return "", nil, nil, mapError(err)
		}
	}
	months := make([]string, 0, len(named))
	for m := range named {
		months = append(months, m)
		args = append(args, m)
	}
	after, err = queryAll[model.EnergyBill](Everything(ctx), tx, selectFrom[model.EnergyBill]("energy_months")+" WHERE "+where+" AND month IN ("+marks(len(months))+") ORDER BY month", args...)
	return name, before, after, err
}
