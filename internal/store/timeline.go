package store

import (
	"cmp"
	"context"
	"database/sql"
	"math"
	"slices"

	"github.com/kanggu12/dcimsum/internal/facts"
	"github.com/kanggu12/dcimsum/internal/metrics"
	"github.com/kanggu12/dcimsum/internal/model"
)

// What happened when: how a device answered over time and what was wrong with it, how many faults
// began in each hour, and when a file system that fills up is full.

// startOf is where the step a time is in begins. Steps of several hours begin with the day of the
// installation's time zone, and those of weeks on a Monday: a column for each day was from nine in the
// morning to nine in Seoul. zone is how far that is ahead of UTC in milliseconds, in whole hours, as
// the readings of an hour are not cut.
func startOf(at, step, zone int64) int64 {
	if step <= hourMS {
		return at / step * step
	}
	if step == 168*hourMS {
		// The first of January 1970 was a Thursday.
		zone += 3 * 24 * hourMS
	}
	return floorDiv(at+zone, step)*step - zone
}

func floorDiv(a, b int64) int64 {
	q := a / b
	if a%b < 0 {
		q--
	}
	return q
}

// zoneAhead is how far the installation's time zone is ahead of UTC at a time, in whole hours, in
// milliseconds.
func zoneAhead(ctx context.Context, q querier, at model.Millis) (int64, error) {
	z, err := zoneOf(ctx, q)
	if err != nil {
		return 0, err
	}
	_, off := at.Time().In(z).Zone()
	return floorDiv(int64(off), 3600) * hourMS, nil
}

// The states of a device in a step of its timeline, by one way of reading it.
const (
	StateOK     = "ok"
	StatePart   = "part"
	StateFailed = "failed"
	StateOff    = "off"
)

// Timeline is how a device answered over the steps of a graph, and the faults it had in that time.
type Timeline struct {
	From   model.Millis  `json:"from"`
	To     model.Millis  `json:"to"`
	Step   int64         `json:"step" doc:"Milliseconds from one state to the next, the same as of the device's graph over that time."`
	Count  int           `json:"count"`
	Ways   []TimelineWay `json:"ways" nullable:"false" doc:"One for each way the device was read by in that time."`
	Issues []model.Issue `json:"issues" nullable:"false" doc:"The issues that were open at some moment of it, the first to begin first."`
}

// TimelineWay is one way of reading a device.
type TimelineWay struct {
	Source string    `json:"source" enum:"ssh,bmc,snmp"`
	States []*string `json:"states" nullable:"false" doc:"ok: every read went well; part: some failed; failed: all did; off: the BMC said that the device was off; null: it was not read."`
}

// maxTimelineIssues is the most faults a timeline lists.
const maxTimelineIssues = 500

// notTried are the errors of runs that never reached the device: they say nothing of how it was.
const notTried = "'secret_store', 'gateway_offline', 'reach_unconfirmed', 'not_configured', 'internal'"

// DeviceTimeline is how a device answered from one time to another. The reads that went well are known
// by what they read, as the runs themselves are kept for a day; the failures are kept for months.
func (s *Store) DeviceTimeline(ctx context.Context, q querier, deviceID int64, from, to model.Millis, every int64) (*Timeline, error) {
	step, start, count, raw, err := s.deviceFrame(ctx, q, deviceID, from, to, every)
	if err != nil {
		return nil, err
	}
	g := &Timeline{From: model.Millis(start), To: to, Step: step, Count: count, Ways: []TimelineWay{}}
	good, bad := map[string][]int{}, map[string][]int{}
	note := func(into map[string][]int, source string, at int64) {
		i := int((at - start) / step)
		if at < start || i >= count {
			return
		}
		if into[source] == nil {
			into[source] = make([]int, count)
		}
		into[source][i]++
	}
	if raw {
		err = eachRow(ctx, q, "SELECT at, data FROM samples WHERE device_id = ? AND source = ? AND at >= ? AND at <= ?", func(source string, at int64, _ []byte) { note(good, source, at) }, deviceID, start, int64(to))
	} else {
		err = eachRow(ctx, q, "SELECT hour, data FROM sample_hours WHERE device_id = ? AND source = ? AND hour >= ? AND hour <= ?", func(source string, hour int64, _ []byte) { note(good, source, hour*hourMS) }, deviceID, start/hourMS, int64(to)/hourMS)
	}
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, "SELECT source, finished_at, outcome FROM runs WHERE device_id = ? AND started_at >= ? AND started_at <= ? AND finished_at IS NOT NULL AND error_class NOT IN ("+notTried+")", deviceID, start, to)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var source, outcome string
		var at int64
		if err := rows.Scan(&source, &at, &outcome); err != nil {
			rows.Close()
			return nil, err
		}
		if outcome == "failed" {
			note(bad, facts.SourceOf(source), at)
		} else {
			note(good, facts.SourceOf(source), at)
		}
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	off, err := timesOff(ctx, q, deviceID, model.Millis(start), to)
	if err != nil {
		return nil, err
	}
	for _, source := range sampleSources {
		if good[source] == nil && bad[source] == nil {
			continue
		}
		w := TimelineWay{Source: source, States: make([]*string, count)}
		for i := range count {
			ok, failed := 0, 0
			if good[source] != nil {
				ok = good[source][i]
			}
			if bad[source] != nil {
				failed = bad[source][i]
			}
			a := start + int64(i)*step
			b := min(a+step, int64(to))
			state := ""
			switch {
			case off.covers(a, b) && (ok > 0 || failed > 0):
				// Its BMC answers and everything else is silent, and neither is a fault.
				state = StateOff
			case ok > 0 && failed > 0:
				state = StatePart
			case ok > 0:
				state = StateOK
			case failed > 0:
				state = StateFailed
			default:
				continue
			}
			w.States[i] = &state
		}
		g.Ways = append(g.Ways, w)
	}
	now := model.Now()
	g.Issues, err = scanIssues(ctx, q, issueQuery+" WHERE i.device_id = ? AND i.opened_at <= ? AND (i.closed_at IS NULL OR i.closed_at >= ?) ORDER BY i.opened_at, i.id LIMIT "+itoa(maxTimelineIssues), now, now, deviceID, to, start)
	return g, err
}

// spans are times from one moment to another, in order.
type spans [][2]int64

// covers tells whether at least half of a time lies in one of them.
func (l spans) covers(from, to int64) bool {
	for _, s := range l {
		if a, b := max(from, s[0]), min(to, s[1]); b > a && 2*(b-a) >= to-from {
			return true
		}
	}
	return false
}

// timesOff are the times a device was off from one time to another, as its BMC said: what it says now,
// and back from there by the changes of it.
func timesOff(ctx context.Context, q querier, deviceID int64, from, to model.Millis) (spans, error) {
	const off = `"off"`
	var state sql.NullString
	if err := q.QueryRowContext(ctx, "SELECT value FROM facts WHERE device_id = ? AND key = 'bmc.power_state'", deviceID).Scan(&state); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	rows, err := q.QueryContext(ctx, "SELECT at, old_value FROM fact_changes WHERE device_id = ? AND key = 'bmc.power_state' AND at >= ? ORDER BY at DESC, id DESC", deviceID, from)
	if err != nil {
		return nil, err
	}
	var out spans
	end := int64(math.MaxInt64)
	for rows.Next() {
		var at int64
		var old sql.NullString
		if err := rows.Scan(&at, &old); err != nil {
			rows.Close()
			return nil, err
		}
		if state.String == off && at < int64(to) {
			out = append(out, [2]int64{at, end})
		}
		state, end = old, at
	}
	if state.String == off {
		out = append(out, [2]int64{int64(from), end})
	}
	return out, closeRows(rows)
}

// IssuesGraph is how many issues began in each step of a time, by how bad they came to be, and how many
// ended.
type IssuesGraph struct {
	From     model.Millis `json:"from"`
	To       model.Millis `json:"to"`
	Step     int64        `json:"step"`
	Count    int          `json:"count"`
	Critical []int        `json:"critical" nullable:"false" doc:"Issues that began in the step and are or came to be critical."`
	Warning  []int        `json:"warning" nullable:"false" doc:"Issues that began in the step and never were more than a warning."`
	Closed   []int        `json:"closed" nullable:"false" doc:"Issues that ended in the step."`
}

// issueColumns is how many steps a time of faults is cut into at most: they are counted, and a count of
// what happened in five minutes is nearly always none.
const issueColumns = 48

// GetIssuesGraph counts the issues that began and ended over a time, of those f selects.
func (s *Store) GetIssuesGraph(ctx context.Context, q querier, f IssueFilter, from, to model.Millis) (*IssuesGraph, error) {
	step := steps[len(steps)-1]
	for _, st := range steps {
		if st >= 600_000 && int64(to-from)/st < issueColumns {
			step = st
			break
		}
	}
	zone, err := zoneAhead(ctx, q, to)
	if err != nil {
		return nil, err
	}
	start := startOf(int64(from), step, zone)
	g := &IssuesGraph{From: model.Millis(start), To: to, Step: step, Count: stepsTo(start, to, step)}
	g.Critical, g.Warning, g.Closed = make([]int, g.Count), make([]int, g.Count), make([]int, g.Count)
	f.From, f.To = nil, nil
	for _, by := range []struct{ column string }{{"opened_at"}, {"closed_at"}} {
		where, args := f.where()
		and := " WHERE "
		if where != "" {
			and = where + " AND "
		}
		rows, err := q.QueryContext(ctx, "SELECT i."+by.column+", i.level"+issueFrom+and+"i."+by.column+" >= ? AND i."+by.column+" < ?", append(args, start, to)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var at int64
			var level string
			if err := rows.Scan(&at, &level); err != nil {
				rows.Close()
				return nil, err
			}
			i := int((at - start) / step)
			switch {
			case by.column == "closed_at":
				g.Closed[i]++
			case level == "critical":
				g.Critical[i]++
			default:
				g.Warning[i]++
			}
		}
		if err := closeRows(rows); err != nil {
			return nil, err
		}
	}
	return g, nil
}

// Forecast is how a file system of a device fills up, going on as it has.
type Forecast struct {
	Mount string  `json:"mount"`
	Used  float64 `json:"used_percent"`
	// PerDay is how much more of it is used each day, below 0 when it empties; null when it goes up and
	// down more than one way, or was read for too short a time to say.
	PerDay *float64      `json:"percent_per_day" doc:"How much more of it is used with each day; null when that cannot be told, as of one that goes up and down or that was not read for two days yet."`
	FullAt *model.Millis `json:"full_at" doc:"When it is full, going on like that; null for one that is not within a year."`
	Since  *model.Millis `json:"since" doc:"The first of the readings this is worked out from: of the last seven days, or since it was last cleared."`
}

const (
	// forecastSpan is the time a file system's course is taken from, and forecastLeast the least of it.
	forecastSpan  = 7 * 24 * hourMS
	forecastLeast = 48 * hourMS
	// cleared is by how many points less of it is used from one hour to the next when somebody made
	// room: what it did before says nothing of how it goes on.
	cleared = 5
)

// DeviceForecast is how the file systems of a device fill up, the one that is full first in front.
func (s *Store) DeviceForecast(ctx context.Context, q querier, deviceID int64, now model.Millis) ([]Forecast, error) {
	names, err := seriesNames(ctx, q, []string{"filesystem.used"})
	if err != nil {
		return nil, err
	}
	type point struct {
		at   int64
		used float64
	}
	points := map[uint64][]point{}
	if err := eachRow(ctx, q, "SELECT hour, data FROM sample_hours WHERE device_id = ? AND source = ? AND hour >= ? AND hour <= ? ORDER BY hour", func(_ string, hour int64, data []byte) {
		metrics.EachSpan(data, func(id uint64, sp metrics.Span) {
			if _, ok := names[id]; ok {
				points[id] = append(points[id], point{hour * hourMS, sp.Avg()})
			}
		})
	}, deviceID, int64(now-forecastSpan)/hourMS, int64(now)/hourMS); err != nil {
		return nil, err
	}
	out := []Forecast{}
	for _, id := range sortedKeys(points) {
		p := points[id]
		last := p[len(p)-1]
		if int64(now)-last.at > 24*hourMS {
			// Not there any more, or the device is silent: nothing goes on.
			continue
		}
		for i := len(p) - 1; i > 0; i-- {
			if p[i-1].used-p[i].used >= cleared {
				p = p[i:]
				break
			}
		}
		f := Forecast{Mount: names[id].Label, Used: round3(last.used)}
		if span := last.at - p[0].at; span >= forecastLeast {
			// The middle one of the slopes between any two points: an hour in which a job filled the disk
			// and cleaned up after itself does not turn it.
			var slopes []float64
			for i := range p {
				for j := i + 1; j < len(p); j++ {
					if d := float64(p[j].at - p[i].at); d >= 6*hourMS {
						slopes = append(slopes, (p[j].used-p[i].used)/d)
					}
				}
			}
			slope := median(slopes)
			var level, off []float64
			for _, x := range p {
				level = append(level, x.used-slope*float64(x.at-p[0].at))
			}
			base := median(level)
			for _, l := range level {
				off = append(off, math.Abs(l-base))
			}
			// It says something when the way it went is well more than how far it strays from it.
			rise := math.Abs(slope * float64(span))
			if noise := median(off); rise >= 3*noise {
				day := round3(slope * 24 * hourMS)
				since := model.Millis(p[0].at)
				f.PerDay, f.Since = &day, &since
				if rise >= 0.3 && slope > 0 {
					if left := (100 - last.used) / slope; left < 365*24*hourMS {
						at := model.Millis(last.at + int64(max(left, 0)))
						f.FullAt = &at
					}
				}
			}
		}
		out = append(out, f)
	}
	slices.SortStableFunc(out, func(a, b Forecast) int {
		switch {
		case a.FullAt != nil && b.FullAt != nil:
			return cmp.Compare(*a.FullAt, *b.FullAt)
		case a.FullAt != nil:
			return -1
		case b.FullAt != nil:
			return 1
		case model.NaturalLess(a.Mount, b.Mount):
			return -1
		}
		return 1
	})
	return out, nil
}

// median is the middle one of some numbers, 0 of none.
func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	v = slices.Clone(v)
	slices.Sort(v)
	return v[len(v)/2]
}
