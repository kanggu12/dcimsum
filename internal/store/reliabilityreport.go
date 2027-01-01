package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/reliability"
)

// ReliabilityFilter is what a report of the reliability is of.
type ReliabilityFilter struct {
	// From is its beginning and To its end, in the time zone of the installation. Month is set when it is a month.
	From, To time.Time
	Month    string
	SiteID   int64
	RoomID   int64
	TeamID   int64
	Kind     string
	// All counts every issue, and not only those that were critical.
	All bool
	// Whole has every device, model and outage in it, as a file is to have, and not only the worst.
	Whole bool
}

// How many of the devices, models and outages a report has at most, where it is not asked for whole.
const (
	mostWeak    = 50
	mostOutages = 50
	// dayParts is for how many days at most a report is told by the day.
	dayParts = 92
)

// away are the kinds of issues that are of a device that is not there: it does not answer, or is off.
var away = map[string]bool{health.NoSSH: true, health.NoSNMP: true, health.PoweredOff: true}

// workOf reads the hours of work out of the rules; nil for all hours.
func workOf(r *model.ReliabilityRules, zone *time.Location) (*reliability.Work, error) {
	if r.Hours != "work" {
		return nil, nil
	}
	days, err := reliability.Days(r.WorkDays)
	if err != nil {
		return nil, err
	}
	minute := func(s string) int {
		t, err := time.Parse("15:04", s)
		if err != nil {
			return 0
		}
		return t.Hour()*60 + t.Minute()
	}
	return &reliability.Work{Days: days, From: minute(r.WorkFrom), To: minute(r.WorkTo), Zone: zone}, nil
}

// watchedDevice is a device with all that is known of it in the time of a report.
type watchedDevice struct {
	reliabilityDevice
	reliability.Device
	// life is from when it was read first until now, or until it was deleted.
	life reliability.Span
	down reliability.Spans
}

// stretch is a part of the time with the hours of it that count, up to now.
type stretch struct {
	reliability.Span
	hours reliability.Spans
	// whole is how long all of it is, with what is still to come.
	whole int64
}

// Reliability works out how dependable the devices were.
func (s *Store) Reliability(ctx context.Context, q querier, f ReliabilityFilter, rules model.ReliabilityRules, now time.Time) (*model.Reliability, error) {
	zone, err := zoneOf(ctx, q)
	if err != nil {
		return nil, err
	}
	work, err := workOf(&rules, zone)
	if err != nil {
		return nil, err
	}
	at := now.UnixMilli()
	r := &reliability.Rules{Measure: rules.Measure, Brief: rules.BriefMinutes * 60_000, Planned: rules.Planned, Work: work, Now: at, Away: func(code string) bool { return away[code] },
		Counts: func(v *reliability.Issue) bool { return f.All || v.Critical != 0 }}
	cut := func(from, to time.Time) stretch {
		part := reliability.Span{From: from.UnixMilli(), To: to.UnixMilli()}
		in := func(sp reliability.Span) reliability.Spans {
			if work != nil {
				return work.In(sp)
			}
			return reliability.Of(sp)
		}
		return stretch{part, in(reliability.Span{From: part.From, To: min(part.To, at)}), in(part).Len()}
	}
	period := cut(f.From, f.To)
	before := cut(f.From.Add(f.From.Sub(f.To)), f.From)
	if f.Month != "" {
		before = cut(f.From.AddDate(0, -1, 0), f.From)
	}
	out := &model.Reliability{From: model.Millis(period.From), To: model.Millis(period.To), Until: model.Millis(min(period.To, at)), Month: f.Month, Zone: zone.String(), Rules: rules, Level: "critical",
		Months: []model.ReliabilityMonth{}, Starts: []model.Millis{}, Parts: []*float64{}, Places: []model.ReliabilityPlace{}, Devices: []model.ReliabilityDevice{}, Models: []model.ReliabilityModel{},
		Kinds: []model.ReliabilityKind{}, Outages: []model.ReliabilityOutage{}}
	if f.All {
		out.Level = "all"
	}
	// The twelve months up to the one that the time ends in, or up to now.
	last := f.To.Add(-time.Millisecond).In(zone)
	if last.After(now) {
		last = now.In(zone)
	}
	var months []stretch
	for i := -11; i <= 0; i++ {
		m := time.Date(last.Year(), last.Month()+time.Month(i), 1, 0, 0, 0, 0, zone)
		months = append(months, cut(m, m.AddDate(0, 1, 0)))
		out.Months = append(out.Months, model.ReliabilityMonth{Month: m.Format("2006-01")})
	}
	// The parts that the time is told by.
	var parts []stretch
	out.PartOf = "day"
	first := f.From.In(zone)
	step := func(n int) time.Time { return time.Date(first.Year(), first.Month(), first.Day()+n, 0, 0, 0, 0, zone) }
	if f.To.Sub(f.From) > (dayParts+1)*24*time.Hour {
		out.PartOf = "month"
		step = func(n int) time.Time {
			return time.Date(first.Year(), first.Month()+time.Month(n), 1, 0, 0, 0, 0, zone)
		}
	}
	for n := 0; step(n).Before(f.To); n++ {
		a, b := step(n), step(n+1)
		if a.Before(f.From) {
			a = f.From
		}
		if b.After(f.To) {
			b = f.To
		}
		parts = append(parts, cut(a, b))
		out.Starts = append(out.Starts, model.Millis(a.UnixMilli()))
	}

	oldest := min(before.From, months[0].From, period.From)
	devices, err := s.watchedDevices(ctx, q, f, oldest, max(period.To, months[11].To), at, out)
	if err != nil {
		return nil, err
	}
	targets, err := targetsOf(ctx, q)
	if err != nil {
		return nil, err
	}
	called, err := placeNames(ctx, q)
	if err != nil {
		return nil, err
	}

	general := rules.Target
	var all, past reliability.Tally
	byMonth := make([]reliability.Tally, len(months))
	byPart := make([]reliability.Tally, len(parts))
	type placeSum struct {
		placeName
		reliability.Tally
		parts []reliability.Tally
	}
	places := map[placeKey]*placeSum{}
	type modelKey struct{ maker, model string }
	type modelSum struct {
		reliability.Tally
	}
	models := map[modelKey]*modelSum{}
	type kindSum struct {
		issues  int64
		devices map[int64]bool
		repair  []int64
	}
	kinds := map[string]*kindSum{}
	for _, d := range devices {
		d.down = d.Down(r)
		// A device counts from when it was read first until it was deleted: before and after there was nothing to watch.
		own := func(p *stretch) reliability.Spans { return p.hours.In(d.life) }
		t := d.Count(r, period.Span, own(&period), d.down)
		was := d.Count(r, before.Span, own(&before), d.down)
		for i := range months {
			m := d.Count(r, months[i].Span, own(&months[i]), d.down)
			countOnce(&m)
			byMonth[i].Add(&m)
		}
		countOnce(&was)
		past.Add(&was)
		if countOnce(&t); t.Devices == 0 && t.Issues == 0 && t.Brief == 0 && t.InPlanned == 0 {
			continue
		}
		all.Add(&t)
		var in []*placeSum
		put := func(kind string, id *int64) {
			if id == nil {
				return
			}
			k := placeKey{kind, *id}
			if places[k] == nil {
				// By the name that it has now, which is not that of the last row of a device that is deleted since. A place that
				// is gone has no name to tell it by: another can be called as it was.
				name, ok := called[k]
				if !ok {
					return
				}
				places[k] = &placeSum{placeName: name, parts: make([]reliability.Tally, len(parts))}
			}
			places[k].Add(&t)
			in = append(in, places[k])
		}
		put("site", d.SiteID)
		put("room", d.RoomID)
		put("team", d.TeamID)
		if d.RoomID != nil {
			if n, ok := called[placeKey{"room", *d.RoomID}]; ok {
				d.Room, d.Site = n.name, n.site
			}
		}
		for i := range parts {
			p := d.Times(r, own(&parts[i]), d.down)
			byPart[i].Add(&p)
			for _, v := range in {
				v.parts[i].Add(&p)
			}
		}
		if d.Model != "" {
			k := modelKey{d.Maker, d.Model}
			if models[k] == nil {
				models[k] = &modelSum{}
			}
			models[k].Add(&t)
		}
		for i := range d.Issues {
			v := &d.Issues[i]
			if d.Class(r, v, period.Span) != reliability.Counts {
				continue
			}
			k := kinds[v.Code]
			if k == nil {
				k = &kindSum{devices: map[int64]bool{}}
				kinds[v.Code] = k
			}
			k.issues++
			k.devices[d.reliabilityDevice.ID] = true
			if v.Closed != 0 && !v.Gone {
				k.repair = append(k.repair, v.Closed-v.Opened)
			}
		}
		if t.Down > 0 || t.Issues > 0 {
			out.Devices = append(out.Devices, model.ReliabilityDevice{ID: d.reliabilityDevice.ID, Name: d.Name, Kind: d.Kind, Maker: d.Maker, Model: d.Model, Rack: d.Rack, RoomID: d.RoomID, Room: d.Room, Gone: d.GoneAt != nil,
				Availability: availability(&t), DownS: t.Down / 1000, Issues: t.Issues, Repair: lasted(t.Repair)})
		}
		out.Outages = append(out.Outages, d.outages(r, period.hours.In(d.life))...)
	}

	target := func(kind string, id, site int64) (float64, bool) {
		if v, ok := targets[targetOf{kind, id}]; ok {
			return v, true
		}
		if v, ok := targets[targetOf{"site", site}]; ok && kind == "room" {
			return v, false
		}
		return general, false
	}
	mine := general
	switch {
	case f.RoomID != 0:
		mine, _ = target("room", f.RoomID, called[placeKey{"room", f.RoomID}].siteID)
	case f.SiteID != 0:
		mine, _ = target("site", f.SiteID, 0)
	case f.TeamID != 0:
		mine, _ = target("team", f.TeamID, 0)
	}
	out.All = dependable(&all, mine, &period)
	if past.Measured > 0 {
		n := dependable(&past, mine, &before)
		out.Before = &n
	}
	for i := range months {
		out.Months[i].ReliabilityNumbers = dependable(&byMonth[i], mine, &months[i])
	}
	for i := range parts {
		out.Parts = append(out.Parts, availability(&byPart[i]))
	}
	for k, p := range places {
		goal, own := target(k.kind, k.id, p.siteID)
		v := model.ReliabilityPlace{Kind: k.kind, ID: k.id, Name: p.name, SiteName: p.site, Own: own, ReliabilityNumbers: dependable(&p.Tally, goal, &period), Parts: make([]*float64, len(parts))}
		for i := range p.parts {
			v.Parts[i] = availability(&p.parts[i])
		}
		out.Places = append(out.Places, v)
	}
	// The rooms after their sites.
	order := map[string]int{"site": 0, "room": 1, "team": 2}
	slices.SortFunc(out.Places, func(a, b model.ReliabilityPlace) int {
		return cmp.Or(cmp.Compare(order[a.Kind], order[b.Kind]), naturalCompare(a.SiteName, b.SiteName), naturalCompare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	for k, m := range models {
		if m.Issues == 0 && m.Down == 0 {
			continue
		}
		out.Models = append(out.Models, model.ReliabilityModel{Maker: k.maker, Model: k.model, Devices: m.Devices, Availability: availability(&m.Tally), DownS: m.Down / 1000, Issues: m.Issues, BetweenS: between(&m.Tally)})
	}
	for code, k := range kinds {
		out.Kinds = append(out.Kinds, model.ReliabilityKind{Code: code, Issues: k.issues, Devices: int64(len(k.devices)), Repair: lasted(k.repair)})
	}
	slices.SortFunc(out.Devices, func(a, b model.ReliabilityDevice) int {
		return cmp.Or(cmp.Compare(b.DownS, a.DownS), cmp.Compare(b.Issues, a.Issues), naturalCompare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	slices.SortFunc(out.Models, func(a, b model.ReliabilityModel) int {
		// By how often one of them has an issue: the model that there is most of would always be the first.
		return cmp.Or(cmp.Compare(apiece(b.Issues, b.Devices), apiece(a.Issues, a.Devices)), cmp.Compare(apiece(b.DownS, b.Devices), apiece(a.DownS, a.Devices)), naturalCompare(a.Maker+" "+a.Model, b.Maker+" "+b.Model))
	})
	slices.SortFunc(out.Kinds, func(a, b model.ReliabilityKind) int {
		return cmp.Or(cmp.Compare(b.Issues, a.Issues), cmp.Compare(a.Code, b.Code))
	})
	slices.SortFunc(out.Outages, func(a, b model.ReliabilityOutage) int {
		return cmp.Or(cmp.Compare(b.Seconds, a.Seconds), cmp.Compare(a.From, b.From), cmp.Compare(a.DeviceID, b.DeviceID))
	})
	if !f.Whole {
		out.Devices, out.Models, out.Outages = out.Devices[:min(len(out.Devices), mostWeak)], out.Models[:min(len(out.Models), mostWeak)], out.Outages[:min(len(out.Outages), mostOutages)]
	}
	return out, nil
}

func apiece(n, of int64) float64 { return float64(n) / float64(max(1, of)) }

// countOnce has a device count among the devices of a time only when some of it counts.
func countOnce(t *reliability.Tally) {
	if t.Measured == 0 {
		t.Devices = 0
	}
}

// availability is that of a tally, to a hundred-thousandth of a percent; nil when no time counts.
func availability(t *reliability.Tally) *float64 {
	v, ok := t.Availability()
	if !ok {
		return nil
	}
	// Rounded down: what was away for a second was not there all the time.
	v = math.Floor(v*1e5) / 1e5
	return &v
}

func lasted(list []int64) *model.Lasted {
	if len(list) == 0 {
		return nil
	}
	mean, median, p90 := reliability.Lasted(list)
	return &model.Lasted{Count: int64(len(list)), MeanS: mean / 1000, MedianS: median / 1000, P90S: p90 / 1000}
}

func between(t *reliability.Tally) *int64 {
	if t.Issues == 0 || t.Measured == 0 {
		return nil
	}
	v := t.Between() / 1000
	return &v
}

// dependable are the numbers of a tally over a stretch of time, against a target.
func dependable(t *reliability.Tally, target float64, over *stretch) model.ReliabilityNumbers {
	n := model.ReliabilityNumbers{Devices: t.Devices, Availability: availability(t), Target: target, CountedS: t.Measured / 1000, DownS: t.Down / 1000, PlannedS: t.Planned / 1000, OffS: t.Off / 1000, UnwatchedS: t.Unwatched / 1000,
		Issues: t.Issues, Open: t.Open, Brief: t.Brief, InPlanned: t.InPlanned, Unacked: t.Unacked, Repair: lasted(t.Repair), Ack: lasted(t.Ack), BetweenS: between(t)}
	lets := 1 - target/100
	n.AllowedEachS = round3(lets * float64(over.whole) / 1000)
	if t.Measured > 0 {
		down := float64(t.Down) / float64(t.Measured)
		n.DownEachS = round3(down * float64(over.hours.Len()) / 1000)
		n.Burn = round3(down / lets)
	}
	return n
}

// outages are the times that a device was down, as far as they count in some hours.
func (d *watchedDevice) outages(r *reliability.Rules, hours reliability.Spans) []model.ReliabilityOutage {
	var out []model.ReliabilityOutage
	for _, sp := range d.down {
		t := d.Times(r, hours.In(sp), reliability.Spans{sp})
		if t.Down < 1000 {
			continue
		}
		// What it began with.
		var first reliability.Issue
		for i := range d.Issues {
			if v, ok := r.Downs(&d.Issues[i]); ok && v.From == sp.From {
				first = d.Issues[i]
				break
			}
		}
		o := model.ReliabilityOutage{DeviceID: d.reliabilityDevice.ID, Device: d.Name, Rack: d.Rack, RoomID: d.RoomID, Room: d.Room, Gone: d.GoneAt != nil, IssueID: first.ID, Code: first.Code, From: model.Millis(sp.From), Seconds: t.Down / 1000}
		if sp.To < r.Now {
			to := model.Millis(sp.To)
			o.To = &to
		}
		out = append(out, o)
	}
	return out
}

// watchedDevices reads the devices of a report with their spans and issues since a time, and up to now what is not kept yet.
func (s *Store) watchedDevices(ctx context.Context, q querier, f ReliabilityFilter, since, until, now int64, out *model.Reliability) ([]*watchedDevice, error) {
	where, args := " WHERE 1 = 1", []any{}
	only := func(cond string, v any) { where, args = where+" AND "+cond, append(args, v) }
	if f.SiteID != 0 {
		only("site_id = ?", f.SiteID)
	}
	if f.RoomID != 0 {
		only("room_id = ?", f.RoomID)
	}
	if f.TeamID != 0 {
		only("team_id = ?", f.TeamID)
	}
	if f.Kind != "" {
		only("kind = ?", f.Kind)
	}
	list, err := queryAll[reliabilityDevice](ctx, q, selectFrom[reliabilityDevice]("reliability_devices")+where, args...)
	if err != nil {
		return nil, err
	}
	all := make(map[int64]*watchedDevice, len(list))
	for i := range list {
		d := &watchedDevice{reliabilityDevice: list[i]}
		d.life.To = now
		if d.GoneAt != nil {
			d.life.To = int64(*d.GoneAt)
		}
		all[list[i].ID] = d
	}
	// Since when each was watched, also when that was long before the time of the report.
	err = each(ctx, q, "SELECT device_id, min(from_at), max(to_at) FROM reliability_spans WHERE kind = 'watched' GROUP BY device_id", nil, func(rows *sql.Rows) error {
		var id, from, to int64
		if err := rows.Scan(&id, &from, &to); err != nil {
			return err
		}
		if d := all[id]; d != nil {
			d.life.From = from
			if out.Since == nil || from < int64(*out.Since) {
				at := model.Millis(from)
				out.Since = &at
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	used, err := ids(ctx, q, "SELECT d.id FROM devices d WHERE "+watchedStatus)
	if err != nil {
		return nil, err
	}
	for _, id := range used {
		if d := all[id]; d != nil && d.life.From == 0 {
			out.Unread++
		}
	}
	fill, err := s.GetMeta(ctx, q, reliabilityFill)
	if err != nil {
		return nil, err
	}
	out.Filling = fill != ""

	found := map[spanOf][]reliability.Span{}
	if err := each(ctx, q, "SELECT device_id, kind, from_at, to_at FROM reliability_spans WHERE to_at > ? AND from_at < ?", []any{since, until}, func(rows *sql.Rows) error {
		var k spanOf
		var sp reliability.Span
		if err := rows.Scan(&k.device, &k.kind, &sp.From, &sp.To); err != nil {
			return err
		}
		found[k] = append(found[k], sp)
		return nil
	}); err != nil {
		return nil, err
	}
	issues := map[int64]*reliabilityIssue{}
	kept, err := queryAll[reliabilityIssue](ctx, q, selectFrom[reliabilityIssue]("reliability_issues")+" WHERE opened_at < ? AND (closed_at IS NULL OR closed_at > ?)", until, since)
	if err != nil {
		return nil, err
	}
	for i := range kept {
		issues[kept[i].ID] = &kept[i]
	}

	// What happened since the last hour that is kept. It is worked out for everyone and told of the devices above alone.
	if until >= now {
		v, err := s.GetMeta(ctx, q, reliabilityRolled)
		if err != nil {
			return nil, err
		}
		if rolled, err := strconv.ParseInt(v, 10, 64); err == nil {
			over := (rolled + 1) * hourMS
			for k, l := range found {
				// One that was read until then is taken to be so still, until the hour is over.
				if d := all[k.device]; k.kind != spanWatched || d == nil || d.GoneAt != nil {
					continue
				}
				for i := range l {
					if l[i].To >= over-int64(watchGap/time.Millisecond) {
						l[i].To = max(l[i].To, now)
					}
				}
			}
			everyone := Everything(ctx)
			if err := errors.Join(offIn(everyone, q, found, 0, model.Millis(over), model.Millis(now)), plannedIn(everyone, q, found, 0, model.Millis(over), model.Millis(now))); err != nil {
				return nil, err
			}
			fresh, _, _, err := s.issuesSince(everyone, q, 0, model.Millis(now))
			if err != nil {
				return nil, err
			}
			for i := range fresh {
				issues[fresh[i].ID] = &fresh[i]
			}
		}
	}
	for k, l := range found {
		d := all[k.device]
		if d == nil {
			continue
		}
		switch k.kind {
		case spanWatched:
			d.Watched = reliability.Of(l...)
		case spanPlanned:
			d.Planned = reliability.Of(l...)
		case spanOff:
			d.Off = reliability.Of(l...)
		}
	}
	or := func(v *model.Millis) int64 {
		if v == nil {
			return 0
		}
		return int64(*v)
	}
	for _, v := range issues {
		if d := all[v.DeviceID]; d != nil {
			d.Issues = append(d.Issues, reliability.Issue{ID: v.ID, Code: v.Code, Opened: int64(v.Opened), Critical: or(v.Critical), Eased: or(v.Eased), Acked: or(v.Acked), Closed: or(v.Closed), Gone: v.Gone})
		}
	}
	devices := make([]*watchedDevice, 0, len(all))
	for _, id := range sortedKeys(all) {
		if d := all[id]; d.life.From != 0 {
			slices.SortFunc(d.Issues, func(a, b reliability.Issue) int {
				return cmp.Or(cmp.Compare(a.Opened, b.Opened), cmp.Compare(a.ID, b.ID))
			})
			devices = append(devices, d)
		}
	}
	return devices, nil
}

// placeKey is a site, a room or a team, and placeName what it is called, a room with its site.
type placeKey struct {
	kind string
	id   int64
}

type placeName struct {
	name, site string
	siteID     int64
}

// placeNames are the places that there are, by what they are called now. Somebody who sees a device is told where it stands,
// so these are all of them: a report names those alone that devices of it are in.
func placeNames(ctx context.Context, q querier) (map[placeKey]placeName, error) {
	out := map[placeKey]placeName{}
	return out, each(Everything(ctx), q, "SELECT 'site', s.id, s.name, '', 0 FROM sites s UNION ALL SELECT 'room', m.id, m.name, s.name, s.id FROM rooms m JOIN sites s ON s.id = m.site_id UNION ALL SELECT 'team', t.id, t.name, '', 0 FROM teams t", nil,
		func(rows *sql.Rows) error {
			var k placeKey
			var n placeName
			if err := rows.Scan(&k.kind, &k.id, &n.name, &n.site, &n.siteID); err != nil {
				return err
			}
			out[k] = n
			return nil
		})
}

// targetOf is what a target is of.
type targetOf struct {
	kind string
	id   int64
}

func ofTarget(t *model.ReliabilityTargetInput) (targetOf, error) {
	var out []targetOf
	for _, v := range []struct {
		kind string
		id   *int64
	}{{"site", t.SiteID}, {"room", t.RoomID}, {"team", t.TeamID}} {
		if v.id != nil {
			out = append(out, targetOf{v.kind, *v.id})
		}
	}
	if len(out) != 1 {
		return targetOf{}, &FieldError{Code: "invalid", Field: "site_id", Detail: "name a site, a room or a team"}
	}
	return out[0], nil
}

// targetsOf are the targets that places have of their own.
func targetsOf(ctx context.Context, q querier) (map[targetOf]float64, error) {
	list, err := queryAll[model.ReliabilityTarget](ctx, q, selectFrom[model.ReliabilityTarget]("reliability_targets"))
	if err != nil {
		return nil, err
	}
	out := map[targetOf]float64{}
	for i := range list {
		of, err := ofTarget(&list[i].ReliabilityTargetInput)
		if err != nil {
			return nil, err
		}
		out[of] = list[i].Target
	}
	return out, nil
}

// ListReliabilityTargets lists the targets that sites, rooms and teams have of their own.
func (s *Store) ListReliabilityTargets(ctx context.Context, q querier) ([]model.ReliabilityTarget, error) {
	list, err := queryAll[model.ReliabilityTarget](ctx, q, selectFrom[model.ReliabilityTarget]("reliability_targets"))
	if err != nil {
		return nil, err
	}
	names := map[string]map[int64]string{}
	for kind, table := range map[string]string{"site": "sites", "room": "rooms", "team": "teams"} {
		if names[kind], err = namesBy(ctx, q, "SELECT id, name FROM "+table); err != nil {
			return nil, err
		}
	}
	for i := range list {
		of, err := ofTarget(&list[i].ReliabilityTargetInput)
		if err != nil {
			return nil, err
		}
		list[i].Name = names[of.kind][of.id]
	}
	slices.SortFunc(list, func(a, b model.ReliabilityTarget) int {
		return cmp.Or(naturalCompare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return list, nil
}

// SetReliabilityTarget gives a site, a room or a team a target of its own, or with 0 takes it away: it goes by its site's
// or by the settings' then. It says what the place is and is called, and what its target was before and is now, nil for none.
func (s *Store) SetReliabilityTarget(ctx context.Context, tx *sql.Tx, in *model.ReliabilityTargetInput) (kind, name string, id int64, before, after *float64, err error) {
	of, err := ofTarget(in)
	if err != nil {
		return "", "", 0, nil, nil, err
	}
	// kind is one of the three above, not input.
	if err := mustExist(ctx, seen{tx}, of.kind+"s", &of.id, of.kind+"_id"); err != nil {
		return "", "", 0, nil, nil, err
	}
	if err := mayChange(ctx, tx, of.kind+"s", of.id); err != nil {
		return "", "", 0, nil, nil, err
	}
	if err := tx.QueryRowContext(ctx, "SELECT name FROM "+of.kind+"s WHERE id = ?", of.id).Scan(&name); err != nil {
		return "", "", 0, nil, nil, err
	}
	all, err := targetsOf(Everything(ctx), tx)
	if err != nil {
		return "", "", 0, nil, nil, err
	}
	if v, ok := all[of]; ok {
		before = &v
	}
	switch {
	case in.Target == 0:
		_, err = tx.ExecContext(ctx, "DELETE FROM reliability_targets WHERE "+of.kind+"_id = ?", of.id)
	case before != nil:
		_, err = tx.ExecContext(ctx, "UPDATE reliability_targets SET target = ?, version = version + 1, updated_at = ? WHERE "+of.kind+"_id = ?", in.Target, model.Now(), of.id)
		after = &in.Target
	default:
		now := model.Now()
		_, err = tx.ExecContext(ctx, "INSERT INTO reliability_targets ("+of.kind+"_id, target, version, created_at, updated_at) VALUES (?, ?, 1, ?, ?)", of.id, in.Target, now, now)
		after = &in.Target
	}
	if err != nil {
		return "", "", 0, nil, nil, fmt.Errorf("writing the target: %w", mapError(err))
	}
	return of.kind, name, of.id, before, after, nil
}
