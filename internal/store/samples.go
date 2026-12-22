package store

import (
	"context"
	"database/sql"
	"iter"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/metrics"
	"github.com/kanggu12/dcimsum/internal/model"
)

// The readings kept over time, for the graphs. Each run adds one row with all its numbers packed
// (metrics.Pack), and joins them into the row of its hour, which holds the lowest, the average
// and the highest of each. The runs are kept for days and the hours for months: a graph of a week
// or more is drawn from the hours.

// hourMS is an hour in the store's milliseconds.
const hourMS = 3600_000

// seriesIDs gives the ids of series, making those that are new. The ids are shared by all
// devices: "temp.inlet" is one series, and so is the port name eth0.
func (s *Store) seriesIDs(ctx context.Context, tx *sql.Tx, list []metrics.Reading) (map[metrics.Series]uint64, error) {
	out := make(map[metrics.Series]uint64, len(list))
	today := dayOf(time.Now())
	for _, r := range list {
		if _, ok := out[r.Series]; ok {
			continue
		}
		// Found in memory first: the series of a device are the same on every run.
		// The first of each day writes the day down.
		if k, ok := s.series.Load(r.Series); ok && k.(keptSeries).day == today {
			out[r.Series] = k.(keptSeries).id
			continue
		}
		var id int64
		_, err := tx.ExecContext(ctx, `INSERT INTO sample_series (metric, label, used_day) VALUES (?, ?, ?)
			ON CONFLICT (metric, label) DO UPDATE SET used_day = excluded.used_day`, r.Metric, r.Label, today)
		if err == nil {
			err = tx.QueryRowContext(ctx, "SELECT id FROM sample_series WHERE metric = ? AND label = ?", r.Metric, r.Label).Scan(&id)
		}
		if err != nil {
			return nil, err
		}
		out[r.Series] = uint64(id)
		s.newSeries.Store(true)
	}
	return out, nil
}

// keptSeries is a series as memory has it: its id, and the last day written down for it.
type keptSeries struct {
	id  uint64
	day int64
}

// dayOf is the day of a time, in days since 1970.
func dayOf(t time.Time) int64 { return t.Unix() / (24 * 3600) }

// What one run may keep. A device says itself which ports, disks and sensors it has, and one that
// made up new names on every run filled the disk: a switch of 4,000 ports is the most there is.
const (
	maxReadings = 20000
	maxLabel    = 200
)

// sane is the readings of a run that are kept: those past the limits above are left out.
func sane(list []metrics.Reading) []metrics.Reading {
	ok := func(r metrics.Reading) bool { return len(r.Label) <= maxLabel }
	if len(list) <= maxReadings && !slices.ContainsFunc(list, func(r metrics.Reading) bool { return !ok(r) }) {
		return list
	}
	var out []metrics.Reading
	for _, r := range list {
		if ok(r) && len(out) < maxReadings {
			out = append(out, r)
		}
	}
	return out
}

// sampleSources are the ways readings come by, each kept apart.
var sampleSources = []string{"ssh", "bmc", "snmp"}

// AddSamples keeps the readings of one run of a device: source is one of sampleSources.
func (s *Store) AddSamples(ctx context.Context, tx *sql.Tx, deviceID int64, source string, at model.Millis, list []metrics.Reading) error {
	list = sane(list)
	if len(list) == 0 {
		return nil
	}
	ids, err := s.seriesIDs(ctx, tx, list)
	if err != nil {
		return err
	}
	vals := make(metrics.Values, len(list))
	for _, r := range list {
		vals[ids[r.Series]] = float32(r.Value)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO samples (device_id, source, at, data) VALUES (?, ?, ?, ?)
		ON CONFLICT (device_id, source, at) DO UPDATE SET data = excluded.data`, deviceID, source, at, metrics.Pack(vals)); err != nil {
		return err
	}
	hour := int64(at) / hourMS
	var old []byte
	err = tx.QueryRowContext(ctx, "SELECT data FROM sample_hours WHERE device_id = ? AND source = ? AND hour = ?", deviceID, source, hour).Scan(&old)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	spans := make(metrics.Spans, len(vals))
	metrics.EachSpan(old, func(id uint64, sp metrics.Span) { spans[id] = sp })
	for id, v := range vals {
		spans[id] = spans[id].Add(v)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO sample_hours (device_id, source, hour, data) VALUES (?, ?, ?, ?)
		ON CONFLICT (device_id, source, hour) DO UPDATE SET data = excluded.data`, deviceID, source, hour, metrics.PackSpans(spans)); err != nil {
		return err
	}
	return nil
}

// FillSamples keeps the readings of a time before now, as the example does for the weeks it makes
// up: those from since on one by one as well, and all of them in their hours. Nothing else may have
// kept readings of the device at those times.
func (s *Store) FillSamples(ctx context.Context, tx *sql.Tx, deviceID int64, source string, since model.Millis, readings iter.Seq2[model.Millis, []metrics.Reading]) error {
	one, err := tx.PrepareContext(ctx, "INSERT INTO samples (device_id, source, at, data) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING")
	if err != nil {
		return err
	}
	defer one.Close()
	// The device's own series, so that each is looked up once.
	ids := map[metrics.Series]uint64{}
	hours := map[int64]metrics.Spans{}
	for at, list := range readings {
		vals := make(metrics.Values, len(list))
		for _, r := range list {
			id, ok := ids[r.Series]
			if !ok {
				got, err := s.seriesIDs(ctx, tx, []metrics.Reading{r})
				if err != nil {
					return err
				}
				id = got[r.Series]
				ids[r.Series] = id
			}
			vals[id] = float32(r.Value)
		}
		if len(vals) == 0 {
			continue
		}
		hour := int64(at) / hourMS
		if hours[hour] == nil {
			hours[hour] = make(metrics.Spans, len(vals))
		}
		for id, v := range vals {
			hours[hour][id] = hours[hour][id].Add(v)
		}
		if at >= since {
			if _, err := one.ExecContext(ctx, deviceID, source, at, metrics.Pack(vals)); err != nil {
				return err
			}
		}
	}
	hourly, err := tx.PrepareContext(ctx, "INSERT INTO sample_hours (device_id, source, hour, data) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING")
	if err != nil {
		return err
	}
	defer hourly.Close()
	for hour, spans := range hours {
		if _, err := hourly.ExecContext(ctx, deviceID, source, hour, metrics.PackSpans(spans)); err != nil {
			return err
		}
	}
	return nil
}

// keepSeries remembers the series the store has, at start and after a write that may have added
// some: only what is committed is remembered, as a write that was undone took its ids back.
func (s *Store) keepSeries(ctx context.Context) error {
	rows, err := s.Read().QueryContext(ctx, "SELECT id, metric, label, used_day FROM sample_series")
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, day int64
		var se metrics.Series
		if err := rows.Scan(&id, &se.Metric, &se.Label, &day); err != nil {
			rows.Close()
			return err
		}
		s.series.Store(se, keptSeries{uint64(id), day})
	}
	return closeRows(rows)
}

// Line is one line of a graph. The points stand at the times of the Graph they are in; a nil is a
// time with no reading, which the graph leaves open rather than draw a line across.
type Line struct {
	Metric string     `json:"metric"`
	Label  string     `json:"label" doc:"The part the line is of: a port, a mount point, a sensor. Empty for the whole device."`
	Avg    []*float64 `json:"avg" nullable:"false"`
	Min    []*float64 `json:"min" nullable:"false"`
	Max    []*float64 `json:"max" nullable:"false"`
	// Last is the newest reading in the time asked for.
	Last *float64 `json:"last"`
}

// Graph is readings over a time, cut into steps of the same length.
type Graph struct {
	From  model.Millis `json:"from"`
	To    model.Millis `json:"to"`
	Step  int64        `json:"step" doc:"Milliseconds from one point to the next."`
	Count int          `json:"count" doc:"How many points each line has; point i covers from + i * step up to the next."`
	Lines []Line       `json:"lines" nullable:"false"`
}

// rawSpan is the longest time a graph is drawn from the runs themselves; a longer one comes from
// the hours.
const rawSpan = 48 * hourMS

// maxPoints is the most points a line has: about one for every three pixels of a wide graph.
const maxPoints = 360

// steps are the lengths a point may cover, so that they start at round times.
var steps = []int64{60_000, 300_000, 600_000, 900_000, 1800_000, hourMS, 2 * hourMS, 3 * hourMS, 6 * hourMS, 12 * hourMS, 24 * hourMS, 48 * hourMS, 168 * hourMS}

// stepFor is the length of a step for a time: at least least, and few enough of them.
func stepFor(span, least int64) int64 {
	for _, st := range steps {
		if st >= least && span/st <= maxPoints {
			return st
		}
	}
	return steps[len(steps)-1]
}

// DeviceGraph is a device's readings from one time to another. metricKeys keeps only those
// metrics; none is all.
func (s *Store) DeviceGraph(ctx context.Context, q querier, deviceID int64, from, to model.Millis, every int64, metricKeys []string) (*Graph, error) {
	names, err := seriesNames(ctx, q, metricKeys)
	if err != nil {
		return nil, err
	}
	span := int64(to - from)
	raw := span <= rawSpan
	// No finer than the readings come, or a line would be points with gaps between them.
	least := max(every, 60_000)
	if !raw {
		least = hourMS
	}
	step := stepFor(span, least)
	g := &Graph{Step: step, Lines: []Line{}}
	start := int64(from) / step * step
	g.From, g.To = model.Millis(start), to
	g.Count = int((int64(to)-start)/step) + 1
	cells := map[uint64][]metrics.Span{}
	last := map[uint64]float64{}
	put := func(id uint64, at int64, sp metrics.Span) {
		i := int((at - start) / step)
		if _, ok := names[id]; !ok || i < 0 || i >= g.Count {
			return
		}
		if cells[id] == nil {
			cells[id] = make([]metrics.Span, g.Count)
		}
		cells[id][i] = cells[id][i].Join(sp)
		last[id] = sp.Avg()
	}
	if raw {
		err = eachRow(ctx, q, "SELECT at, data FROM samples WHERE device_id = ? AND source = ? AND at >= ? AND at <= ? ORDER BY at", func(at int64, data []byte) {
			metrics.EachValue(data, func(id uint64, v float32) { put(id, at, metrics.Span{N: 1, Min: v, Max: v, Sum: v}) })
		}, deviceID, start, int64(to))
	} else {
		err = eachRow(ctx, q, "SELECT hour, data FROM sample_hours WHERE device_id = ? AND source = ? AND hour >= ? AND hour <= ? ORDER BY hour", func(hour int64, data []byte) {
			metrics.EachSpan(data, func(id uint64, sp metrics.Span) { put(id, hour*hourMS, sp) })
		}, deviceID, start/hourMS, int64(to)/hourMS)
	}
	if err != nil {
		return nil, err
	}
	if !raw {
		// An hour's average is not what the device says now: the newest run is.
		err = eachRow(ctx, q, "SELECT at, data FROM samples WHERE device_id = ? AND source = ? AND at >= ? AND at <= ? ORDER BY at DESC LIMIT 1", func(_ int64, data []byte) {
			metrics.EachValue(data, func(id uint64, v float32) {
				if _, ok := last[id]; ok {
					last[id] = float64(v)
				}
			})
		}, deviceID, start, int64(to))
		if err != nil {
			return nil, err
		}
	}
	for id, c := range cells {
		l := lineOf(names[id], c)
		v := round3(last[id])
		l.Last = &v
		g.Lines = append(g.Lines, l)
	}
	sortLines(g.Lines)
	return g, nil
}

// eachRow runs a query of a device's rows for each source and calls f with them.
func eachRow(ctx context.Context, q querier, query string, f func(at int64, data []byte), device, from, to int64) error {
	for _, source := range sampleSources {
		rows, err := q.QueryContext(ctx, query, device, source, from, to)
		if err != nil {
			return err
		}
		for rows.Next() {
			var at int64
			var data sql.RawBytes
			if err := rows.Scan(&at, &data); err != nil {
				rows.Close()
				return err
			}
			f(at, data)
		}
		if err := closeRows(rows); err != nil {
			return err
		}
	}
	return nil
}

// lineOf makes a line of the spans of its points.
func lineOf(se metrics.Series, c []metrics.Span) Line {
	l := Line{Metric: se.Metric, Label: se.Label, Avg: make([]*float64, len(c)), Min: make([]*float64, len(c)), Max: make([]*float64, len(c))}
	for i, sp := range c {
		if sp.N == 0 {
			continue
		}
		a, lo, hi := round3(sp.Avg()), round3(float64(sp.Min)), round3(float64(sp.Max))
		l.Avg[i], l.Min[i], l.Max[i] = &a, &lo, &hi
	}
	return l
}

// round3 keeps three decimals: the readings are stored in four bytes, and the digits behind
// those are the conversion's.
func round3(v float64) float64 {
	const k = 1000
	if v > 1e9 || v < -1e9 {
		return v
	}
	if v < 0 {
		return float64(int64(v*k-0.5)) / k
	}
	return float64(int64(v*k+0.5)) / k
}

// sortLines puts lines in the order of the catalog, and the parts of a metric in the order a
// person counts them: GPU 2 before GPU 10.
func sortLines(l []Line) {
	order := map[string]int{}
	for i, m := range metrics.All {
		order[m.Key] = i
	}
	sort.Slice(l, func(i, j int) bool {
		if a, b := order[l[i].Metric], order[l[j].Metric]; a != b {
			return a < b
		}
		return model.NaturalLess(l[i].Label, l[j].Label)
	})
}

// seriesNames are the series of some metrics by id; with none named, of all.
func seriesNames(ctx context.Context, q querier, keys []string) (map[uint64]metrics.Series, error) {
	query, args := "SELECT id, metric, label FROM sample_series", []any{}
	if len(keys) > 0 {
		query += " WHERE metric IN (" + marks(len(keys)) + ")"
		for _, k := range keys {
			args = append(args, k)
		}
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	out := map[uint64]metrics.Series{}
	for rows.Next() {
		var id int64
		var se metrics.Series
		if err := rows.Scan(&id, &se.Metric, &se.Label); err != nil {
			rows.Close()
			return nil, err
		}
		out[uint64(id)] = se
	}
	return out, closeRows(rows)
}

// PlaceGraph is the power and the hottest air inlet over the devices of a room or a rack, or of
// everything with neither, from the hours. Power is added up over the devices and temperature is
// the highest among them.
type PlaceGraph struct {
	From  model.Millis `json:"from"`
	To    model.Millis `json:"to"`
	Step  int64        `json:"step"`
	Count int          `json:"count"`
	// Watts is the power added up over the devices that gave a reading in the step; Devices is
	// how many those were. A sum that dropped because fewer answered must not look like power
	// saved.
	Watts   []*float64 `json:"watts" nullable:"false"`
	Devices []int      `json:"devices" nullable:"false"`
	InletC  []*float64 `json:"inlet_c" nullable:"false"`
}

// GetPlaceGraph adds up the devices of a place.
func (s *Store) GetPlaceGraph(ctx context.Context, q querier, roomID, rackID int64, from, to model.Millis) (*PlaceGraph, error) {
	names, err := seriesNames(ctx, q, []string{"power.draw", "temp.inlet"})
	if err != nil {
		return nil, err
	}
	step := stepFor(int64(to-from), hourMS)
	start := int64(from) / step * step
	g := &PlaceGraph{From: model.Millis(start), To: to, Step: step, Count: int((int64(to)-start)/step) + 1}
	g.Watts, g.Devices, g.InletC = make([]*float64, g.Count), make([]int, g.Count), make([]*float64, g.Count)
	// The hours are kept by device, so the devices are always named: without them the query read
	// every hour of every device ever kept.
	where, args := " AND device_id IN (SELECT id FROM devices)", []any{start / hourMS, int64(to) / hourMS}
	switch {
	case rackID != 0:
		where, args = " AND device_id IN (SELECT id FROM devices WHERE rack_id = ?)", append(args, rackID)
	case roomID != 0:
		where, args = " AND device_id IN (SELECT d.id FROM devices d JOIN racks r ON r.id = d.rack_id WHERE r.room_id = ?)", append(args, roomID)
	}
	rows, err := q.QueryContext(ctx, "SELECT device_id, hour, data FROM sample_hours WHERE source = 'bmc' AND hour >= ? AND hour <= ?"+where+" ORDER BY device_id, hour", args...)
	if err != nil {
		return nil, err
	}
	// One device at a time: the average over a step of several hours is the device's own before
	// it is added to the others'.
	var cur int64
	watts := make([]metrics.Span, g.Count)
	flush := func() {
		for i, sp := range watts {
			if sp.N > 0 {
				v := sp.Avg()
				if g.Watts[i] != nil {
					v += *g.Watts[i]
				}
				g.Watts[i] = &v
				g.Devices[i]++
			}
			watts[i] = metrics.Span{}
		}
	}
	for rows.Next() {
		var dev, hour int64
		var data sql.RawBytes
		if err := rows.Scan(&dev, &hour, &data); err != nil {
			rows.Close()
			return nil, err
		}
		if dev != cur {
			flush()
			cur = dev
		}
		i := int((hour*hourMS - start) / step)
		if i < 0 || i >= g.Count {
			continue
		}
		metrics.EachSpan(data, func(id uint64, sp metrics.Span) {
			switch names[id].Metric {
			case "power.draw":
				watts[i] = watts[i].Join(sp)
			case "temp.inlet":
				if hi := float64(sp.Max); g.InletC[i] == nil || hi > *g.InletC[i] {
					g.InletC[i] = &hi
				}
			}
		})
	}
	flush()
	for i, w := range g.Watts {
		if w != nil {
			v := round3(*w)
			g.Watts[i] = &v
		}
	}
	return g, closeRows(rows)
}

// PruneSamples deletes the readings and the hours older than their cut-off times. It goes device
// by device: the tables are kept in that order, and have no index by time alone.
func (s *Store) PruneSamples(ctx context.Context, readings, hours model.Millis) error {
	var ids []int64
	rows, err := s.Read().QueryContext(ctx, "SELECT id FROM devices")
	if err != nil {
		return err
	}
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
	// A day of one device and one source at a time, and as many of those to a write as take about pieceTime:
	// a run that waits to store its own is not held up, also not after the time was made much shorter.
	type part struct {
		device int64
		source string
	}
	var parts []part
	for _, id := range ids {
		for _, source := range sampleSources {
			parts = append(parts, part{id, source})
		}
	}
	const day = int64(24 * 60 * 60 * 1000)
	for _, h := range []struct {
		table, at string
		before    int64
		step      int64
	}{
		{"samples", "at", int64(readings), day},
		// A hundred times fewer rows, each of an hour.
		{"sample_hours", "hour", int64(hours) / hourMS, 30 * 24},
	} {
		oldest := "SELECT min(" + h.at + ") FROM " + h.table + " WHERE device_id = ? AND source = ? AND " + h.at + " < ?"
		remove := "DELETE FROM " + h.table + " WHERE device_id = ? AND source = ? AND " + h.at + " < ?"
		for i := 0; i < len(parts); {
			err := s.Write(ctx, func(tx *sql.Tx) error {
				for began := time.Now(); i < len(parts) && time.Since(began) < pieceTime; {
					p := parts[i]
					var from sql.NullInt64
					if err := tx.QueryRowContext(ctx, oldest, p.device, p.source, h.before).Scan(&from); err != nil {
						return err
					}
					if !from.Valid {
						i++
						continue
					}
					if _, err := tx.ExecContext(ctx, remove, p.device, p.source, min(h.before, from.Int64+h.step)); err != nil {
						return err
					}
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
	}
	// The series no reading is left of. Two days more than the hours are kept: an id is given
	// again once its row is gone, and must not be in any hour by then.
	last := min(int64(hours), int64(readings))/(24*hourMS) - 2
	err = s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM sample_series WHERE used_day < ?", last)
		return err
	})
	if err != nil {
		return err
	}
	// Out of memory too. One used again since has today's day there, and stays.
	s.series.Range(func(k, v any) bool {
		if v.(keptSeries).day < last {
			s.series.CompareAndDelete(k, v)
		}
		return true
	})
	return nil
}

// MetricKeys names every metric, for the API's error about an unknown metric.
func MetricKeys() string {
	keys := make([]string, len(metrics.All))
	for i, m := range metrics.All {
		keys[i] = m.Key
	}
	return strings.Join(keys, ", ")
}
