package store

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/reliability"
)

// What the numbers of reliability are worked out of: when each device was watched, when a quiet time held for it, when it
// was turned off, and its issues. The readings, the runs and the issues themselves go after months, and with their device;
// a month that is over keeps its numbers, and so these are kept beside them, for years. RollReliability does that every few
// minutes, each hour once it is over, and at first what was collected before there was any of this.

const (
	// reliabilityRolled is where the database keeps the last hour that is in the spans.
	reliabilityRolled = "reliability.rolled"
	// reliabilityIssues is where it keeps the last issue that was looked at, which everything before it was too. What is kept
	// of the issues does not tell: a device that is deleted has its newest put there before those of the others.
	reliabilityIssues = "reliability.issues"
	// reliabilityFill is where it keeps how far the past is read, while it is: the last device, and the hour up to which.
	reliabilityFill = "reliability.fill"
	// watchGap is how long a device may not have been read and counts as watched all the same.
	watchGap = 2 * time.Hour
	// soonWorse is how soon after its beginning an issue that gets critical was so all along: the second time that a device
	// does not answer makes it critical, and it was away since the first.
	soonWorse = int64(30 * time.Minute / time.Millisecond)
)

// watchedStatus is the SQL for the devices that somebody counts on: those of which it is an issue when they are away.
const watchedStatus = "d.status IN ('active', 'failed')"

// reliabilityDevice is a device as its last row has it.
type reliabilityDevice struct {
	ID     int64         `db:"id"`
	Name   string        `db:"name"`
	Kind   string        `db:"kind"`
	Maker  string        `db:"maker"`
	Model  string        `db:"model"`
	RackID *int64        `db:"rack_id"`
	Rack   string        `db:"rack"`
	RoomID *int64        `db:"room_id"`
	Room   string        `db:"room"`
	SiteID *int64        `db:"site_id"`
	Site   string        `db:"site"`
	TeamID *int64        `db:"team_id"`
	GoneAt *model.Millis `db:"gone_at"`
}

func (d *reliabilityDevice) same(o *reliabilityDevice) bool {
	eq := func(a, b *int64) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
	return d.Name == o.Name && d.Kind == o.Kind && d.Maker == o.Maker && d.Model == o.Model && d.Rack == o.Rack && d.Room == o.Room && d.Site == o.Site &&
		eq(d.RackID, o.RackID) && eq(d.RoomID, o.RoomID) && eq(d.SiteID, o.SiteID) && eq(d.TeamID, o.TeamID) && (d.GoneAt == nil) == (o.GoneAt == nil)
}

// keepReliabilityDevices brings the names and the places of the devices up to date, of one of them or with 0 of all, and
// marks those that are gone.
func (s *Store) keepReliabilityDevices(ctx context.Context, q querier, write func(func(tx *sql.Tx) error) error, device int64, now model.Millis) error {
	where, gone, args := "", "", []any{}
	if device != 0 {
		where, gone, args = " WHERE d.id = ?", " WHERE id = ?", []any{device}
	}
	live, err := queryAll[reliabilityDevice](ctx, q, "SELECT d.id, d.name, d.kind, d.recorded_manufacturer, d.recorded_model, d.rack_id, coalesce(r.name, ''), m.id, coalesce(m.name, ''), m.site_id, coalesce(s.name, ''), "+
		teamOf+", NULL FROM devices d LEFT JOIN racks r ON r.id = d.rack_id LEFT JOIN rooms m ON m.id = "+roomOf+" LEFT JOIN sites s ON s.id = m.site_id"+where, args...)
	if err != nil {
		return err
	}
	kept, err := queryAll[reliabilityDevice](ctx, q, selectFrom[reliabilityDevice]("reliability_devices")+gone, args...)
	if err != nil {
		return err
	}
	was := make(map[int64]*reliabilityDevice, len(kept))
	for i := range kept {
		was[kept[i].ID] = &kept[i]
	}
	var put []*reliabilityDevice
	for i := range live {
		d := &live[i]
		if o := was[d.ID]; o == nil || !o.same(d) {
			put = append(put, d)
		}
		delete(was, d.ID)
	}
	var left []any
	for id, d := range was {
		if d.GoneAt == nil {
			left = append(left, id)
		}
	}
	if len(put) == 0 && len(left) == 0 {
		return nil
	}
	for piece := range slices.Chunk(put, 2000) {
		if err := write(func(tx *sql.Tx) error {
			b := batch{tx: tx, into: "INSERT INTO reliability_devices (id, name, kind, maker, model, rack_id, rack, room_id, room, site_id, site, team_id)",
				after: " ON CONFLICT (id) DO UPDATE SET name = excluded.name, kind = excluded.kind, maker = excluded.maker, model = excluded.model, rack_id = excluded.rack_id, rack = excluded.rack," +
					" room_id = excluded.room_id, room = excluded.room, site_id = excluded.site_id, site = excluded.site, team_id = excluded.team_id, gone_at = NULL"}
			for _, d := range piece {
				if err := b.add(ctx, d.ID, d.Name, d.Kind, d.Maker, d.Model, d.RackID, d.Rack, d.RoomID, d.Room, d.SiteID, d.Site, d.TeamID); err != nil {
					return err
				}
			}
			return b.write(ctx)
		}); err != nil {
			return err
		}
	}
	for piece := range slices.Chunk(left, 500) {
		if err := write(func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, "UPDATE reliability_devices SET gone_at = ? WHERE gone_at IS NULL AND id IN ("+marks(len(piece))+")", append([]any{now}, piece...)...)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

// reliabilityIssue is an issue as it is kept.
type reliabilityIssue struct {
	ID       int64         `db:"id"`
	DeviceID int64         `db:"device_id"`
	Code     string        `db:"code"`
	Opened   model.Millis  `db:"opened_at"`
	Critical *model.Millis `db:"critical_at"`
	Eased    *model.Millis `db:"eased_at"`
	Acked    *model.Millis `db:"acked_at"`
	Closed   *model.Millis `db:"closed_at"`
	Gone     bool          `db:"gone"`
}

// issueNow is an issue as it stands in the list of them.
type issueNow struct {
	ID       int64         `db:"id"`
	DeviceID int64         `db:"device_id"`
	Code     string        `db:"code"`
	Level    string        `db:"level"`
	Opened   model.Millis  `db:"opened_at"`
	Acked    *model.Millis `db:"acked_at"`
	Closed   *model.Millis `db:"closed_at"`
	// Used is whether its device is one that somebody counts on (setUsed).
	Used bool `db:"-"`
}

// goneWith is what becomes of an issue that is not there any more: it ended, and nobody repaired it. The same is said of one
// that ended as its device was taken out of use.
func (i reliabilityIssue) goneWith(now model.Millis) reliabilityIssue {
	i.Closed, i.Gone = &now, true
	return i
}

// follow is what is kept of an issue after one more look at it. was is what was kept before, nil for nothing.
func (v *issueNow) follow(was *reliabilityIssue, now model.Millis) reliabilityIssue {
	out := reliabilityIssue{ID: v.ID, DeviceID: v.DeviceID, Code: v.Code, Opened: v.Opened, Acked: v.Acked, Closed: v.Closed}
	if was != nil {
		out.Critical, out.Eased, out.Gone = was.Critical, was.Eased, was.Gone
		if was.Critical != nil && *was.Critical == was.Opened {
			// Also when it was dated anew, as the example does.
			out.Critical = &v.Opened
		}
		if was.Acked != nil {
			// The first time that somebody knew. One that got worse is news again in the list.
			out.Acked = was.Acked
		}
	}
	if v.Closed == nil {
		// Open again, as the example has it.
		out.Gone = false
	} else if (was == nil || was.Closed == nil) && !v.Used {
		out.Gone = true
	}
	switch critical := v.Level == health.Critical; {
	case critical && out.Critical == nil:
		at := now
		if was == nil || int64(now-v.Opened) <= soonWorse {
			at = v.Opened
		}
		if v.Closed != nil {
			at = min(at, *v.Closed)
		}
		out.Critical = &at
	case critical:
		out.Eased = nil
	case out.Critical != nil && out.Eased == nil:
		out.Eased = &now
	}
	return out
}

func (i *reliabilityIssue) same(o *reliabilityIssue) bool {
	eq := func(a, b *model.Millis) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
	return i.Opened == o.Opened && i.Gone == o.Gone && eq(i.Critical, o.Critical) && eq(i.Eased, o.Eased) && eq(i.Acked, o.Acked) && eq(i.Closed, o.Closed)
}

// issuesSince are the issues that are not kept yet as they are now: those that were open, and some of those that are new. last
// is up to where all of them were looked at then, and 0 where it is as it was. Of one device it has all there are.
func (s *Store) issuesSince(ctx context.Context, q querier, device int64, now model.Millis) (out []reliabilityIssue, last int64, more bool, err error) {
	// Two writes at once can end in another order than they took their ids in, with a database on a server.
	const behind, most = 200, 5000
	of, args := "", []any{}
	if device != 0 {
		of, args = " AND r.device_id = ?", []any{device}
	}
	kept, err := queryAll[reliabilityIssue](ctx, q, selectFrom[reliabilityIssue]("reliability_issues")+" r WHERE r.closed_at IS NULL"+of, args...)
	if err != nil {
		return nil, 0, false, err
	}
	mark, err := s.GetMeta(ctx, q, reliabilityIssues)
	if err != nil {
		return nil, 0, false, err
	}
	var seen int64
	if mark != "" {
		if seen, err = strconv.ParseInt(mark, 10, 64); err != nil {
			return nil, 0, false, fmt.Errorf("the last issue that the reliability has: %w", err)
		}
	}
	columns := selectFrom[issueNow]("issues") + " i WHERE device_id IS NOT NULL"
	// In pieces, by their ids: most of what is open was so the last time.
	open := map[int64]*issueNow{}
	for piece := range slices.Chunk(kept, 500) {
		named := make([]any, len(piece))
		for i := range piece {
			named[i] = piece[i].ID
		}
		list, err := queryAll[issueNow](ctx, q, columns+" AND id IN ("+marks(len(named))+")", named...)
		if err != nil {
			return nil, 0, false, err
		}
		for i := range list {
			open[list[i].ID] = &list[i]
		}
	}
	query, args := columns+" AND id > ? ORDER BY id LIMIT "+itoa(most+behind), []any{seen - behind}
	if device != 0 {
		query, args = columns+" AND device_id = ? ORDER BY id", []any{device}
	}
	fresh, err := queryAll[issueNow](ctx, q, query, args...)
	if err != nil {
		return nil, 0, false, err
	}
	had := map[int64]bool{}
	for piece := range slices.Chunk(fresh, 500) {
		named := make([]any, len(piece))
		for i := range piece {
			named[i] = piece[i].ID
		}
		list, err := ids(ctx, q, "SELECT id FROM reliability_issues WHERE id IN ("+marks(len(named))+")", named...)
		if err != nil {
			return nil, 0, false, err
		}
		for _, id := range list {
			had[id] = true
		}
	}
	if device == 0 && len(fresh) > 0 {
		more = len(fresh) == most+behind
		if at := fresh[len(fresh)-1].ID; at > seen {
			last = at
		}
	}
	both := slices.Collect(maps.Values(open))
	for i := range fresh {
		both = append(both, &fresh[i])
	}
	if err := setUsed(ctx, q, both); err != nil {
		return nil, 0, false, err
	}
	for i := range kept {
		k := &kept[i]
		next := k.goneWith(now)
		if v := open[k.ID]; v != nil {
			next = v.follow(k, now)
		}
		if !next.same(k) {
			out = append(out, next)
		}
	}
	for i := range fresh {
		if v := &fresh[i]; !had[v.ID] {
			out = append(out, v.follow(nil, now))
		}
	}
	return out, last, more, nil
}

// setUsed says of issues that are over whether their device is one that somebody counts on: what was wrong with another one
// did not end by being repaired.
func setUsed(ctx context.Context, q querier, list []*issueNow) error {
	devices := map[int64]bool{}
	for _, v := range list {
		if v.Closed != nil {
			devices[v.DeviceID] = true
		}
	}
	used := map[int64]bool{}
	for piece := range slices.Chunk(sortedKeys(devices), 500) {
		named := make([]any, len(piece))
		for i, id := range piece {
			named[i] = id
		}
		found, err := ids(ctx, q, "SELECT d.id FROM devices d WHERE "+watchedStatus+" AND d.id IN ("+marks(len(named))+")", named...)
		if err != nil {
			return err
		}
		for _, id := range found {
			used[id] = true
		}
	}
	for _, v := range list {
		v.Used = used[v.DeviceID]
	}
	return nil
}

// putReliabilityIssues writes issues as they are now.
func putReliabilityIssues(ctx context.Context, tx *sql.Tx, list []reliabilityIssue) error {
	b := batch{tx: tx, into: "INSERT INTO reliability_issues (id, device_id, code, opened_at, critical_at, eased_at, acked_at, closed_at, gone)",
		after: " ON CONFLICT (id) DO UPDATE SET opened_at = excluded.opened_at, critical_at = excluded.critical_at, eased_at = excluded.eased_at, acked_at = excluded.acked_at, closed_at = excluded.closed_at, gone = excluded.gone"}
	for i := range list {
		v := &list[i]
		if err := b.add(ctx, v.ID, v.DeviceID, v.Code, v.Opened, v.Critical, v.Eased, v.Acked, v.Closed, v.Gone); err != nil {
			return err
		}
	}
	return b.write(ctx)
}

// Kinds of spans.
const (
	spanWatched = "watched"
	spanPlanned = "planned"
	spanOff     = "off"
)

// spanOf is one kind of span of a device.
type spanOf struct {
	device int64
	kind   string
}

// watchedIn is when devices were read in some hours, the first and the last of them, of one device or with 0 of all: each
// hour in which a device gave a reading or in which it was tried and did not answer.
func watchedIn(ctx context.Context, q querier, into map[spanOf][]reliability.Span, device, from, to int64, now model.Millis) error {
	of, args := "", []any{}
	if device != 0 {
		of, args = " AND d.id = ?", []any{device}
	}
	add := func(device int64, created model.Millis, hour int64) {
		// No longer than it is here, and not past now.
		sp := reliability.Span{From: max(hour*hourMS, int64(created)), To: min((hour+1)*hourMS, int64(now))}
		if k := (spanOf{device, spanWatched}); sp.To > sp.From {
			if l := into[k]; len(l) == 0 || l[len(l)-1] != sp {
				into[k] = append(l, sp)
			}
		}
	}
	each := func(query string, scale int64, args ...any) error {
		rows, err := q.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id, at int64
			var created model.Millis
			if err := rows.Scan(&id, &created, &at); err != nil {
				rows.Close()
				return err
			}
			add(id, created, at/scale)
		}
		return closeRows(rows)
	}
	// Device by device, as the tables are kept in that order. SQLite by itself would go through all there is.
	if err := each("SELECT DISTINCT d.id, d.created_at, h.hour FROM devices d CROSS JOIN sample_hours h ON h.device_id = d.id WHERE h.source IN ('ssh', 'bmc', 'snmp') AND h.hour >= ? AND h.hour <= ? AND "+watchedStatus+of,
		1, append([]any{from, to}, args...)...); err != nil {
		return err
	}
	return each("SELECT d.id, d.created_at, r.started_at FROM devices d CROSS JOIN runs r ON r.device_id = d.id WHERE r.started_at >= ? AND r.started_at < ? AND r.outcome = 'failed' AND r.error_class NOT IN ("+notTried+") AND "+watchedStatus+of,
		hourMS, append([]any{from * hourMS, (to + 1) * hourMS}, args...)...)
}

// offIn is when BMCs said that their devices were off, from one time to another: what they say now, and back from there by
// the changes of it.
func offIn(ctx context.Context, q querier, into map[spanOf][]reliability.Span, device int64, from, to model.Millis) error {
	of, args := "", []any{}
	if device != 0 {
		of, args = " AND device_id = ?", []any{device}
	}
	const off = `"off"`
	now, err := ids(ctx, q, "SELECT device_id FROM facts WHERE key = 'bmc.power_state' AND value = '"+off+"'"+of, args...)
	if err != nil {
		return err
	}
	// Until when each was off, as far as it is read back.
	until := make(map[int64]int64, len(now))
	for _, id := range now {
		until[id] = int64(to)
	}
	rows, err := q.QueryContext(ctx, "SELECT device_id, at, old_value FROM fact_changes WHERE key = 'bmc.power_state' AND at >= ?"+of+" ORDER BY device_id, at DESC, id DESC", append([]any{from}, args...)...)
	if err != nil {
		return err
	}
	add := func(id, a, b int64) {
		if b = min(b, int64(to)); b > a {
			k := spanOf{id, spanOff}
			into[k] = append(into[k], reliability.Span{From: a, To: b})
		}
	}
	for rows.Next() {
		var id, at int64
		var old sql.NullString
		if err := rows.Scan(&id, &at, &old); err != nil {
			rows.Close()
			return err
		}
		if end, was := until[id]; was {
			add(id, at, end)
			delete(until, id)
		}
		if old.String == off {
			until[id] = at
		}
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	for id, end := range until {
		add(id, int64(from), end)
	}
	return nil
}

// plannedIn is when quiet times held for devices that hold or ended since a time, each from its own beginning on.
func plannedIn(ctx context.Context, q querier, into map[spanOf][]reliability.Span, device int64, since, to model.Millis) error {
	of, args := "", []any{to, since}
	if device != 0 {
		of, args = " AND d.id = ?", append(args, device)
	}
	rows, err := q.QueryContext(ctx, "SELECT d.id, q.starts_at, q.ends_at FROM quiet_times q CROSS JOIN devices d ON 1 = 1 LEFT JOIN racks r ON r.id = d.rack_id LEFT JOIN rooms m ON m.id = "+roomOf+
		" WHERE q.starts_at < ? AND q.ends_at > ? AND "+quietCovers+of, args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, a, b int64
		if err := rows.Scan(&id, &a, &b); err != nil {
			rows.Close()
			return err
		}
		k := spanOf{id, spanPlanned}
		into[k] = append(into[k], reliability.Span{From: a, To: min(b, int64(to))})
	}
	return closeRows(rows)
}

// keepSpans joins spans to those that are kept.
func keepSpans(ctx context.Context, tx *sql.Tx, found map[spanOf][]reliability.Span, gap int64) error {
	devices := map[int64]bool{}
	first := int64(1<<63 - 1)
	for k, l := range found {
		devices[k.device] = true
		for _, sp := range l {
			first = min(first, sp.From)
		}
	}
	type row struct {
		id int64
		reliability.Span
	}
	put := batch{tx: tx, into: "INSERT INTO reliability_spans (device_id, kind, from_at, to_at)", after: " ON CONFLICT (device_id, kind, from_at) DO UPDATE SET to_at = excluded.to_at"}
	var drop []any
	for piece := range slices.Chunk(sortedKeys(devices), 500) {
		args := make([]any, 0, len(piece)+1)
		for _, id := range piece {
			args = append(args, id)
		}
		rows, err := tx.QueryContext(ctx, "SELECT id, device_id, kind, from_at, to_at FROM reliability_spans WHERE device_id IN ("+marks(len(piece))+") AND to_at >= ?", append(args, first-gap)...)
		if err != nil {
			return err
		}
		had := map[spanOf][]row{}
		for rows.Next() {
			var k spanOf
			var r row
			if err := rows.Scan(&r.id, &k.device, &k.kind, &r.From, &r.To); err != nil {
				rows.Close()
				return err
			}
			had[k] = append(had[k], r)
		}
		if err := closeRows(rows); err != nil {
			return err
		}
		for _, id := range piece {
			for _, kind := range []string{spanWatched, spanPlanned, spanOff} {
				k := spanOf{id, kind}
				if len(found[k]) == 0 {
					continue
				}
				near := int64(0)
				if kind == spanWatched {
					near = gap
				}
				all := slices.Clone(found[k])
				old := map[reliability.Span]bool{}
				for _, r := range had[k] {
					all, old[r.Span] = append(all, r.Span), true
				}
				joined := reliability.Near(near, all...)
				begins := map[int64]bool{}
				for _, sp := range joined {
					begins[sp.From] = true
					if !old[sp] {
						if err := put.add(ctx, id, kind, sp.From, sp.To); err != nil {
							return err
						}
					}
				}
				for _, r := range had[k] {
					if !begins[r.From] {
						drop = append(drop, r.id)
					}
				}
			}
		}
	}
	if err := put.write(ctx); err != nil {
		return err
	}
	for piece := range slices.Chunk(drop, 500) {
		if _, err := tx.ExecContext(ctx, "DELETE FROM reliability_spans WHERE id IN ("+marks(len(piece))+")", piece...); err != nil {
			return err
		}
	}
	return nil
}

// RollReliability keeps what is known since the last time of when the devices were watched and what was wrong with them.
// gap is how far apart two reads of a device may be for it to have been watched in between. It tells whether there is more
// to do at once: of the past, a piece is done at a time.
func (s *Store) RollReliability(ctx context.Context, now time.Time, gap time.Duration) (more bool, err error) {
	at, near := model.Millis(now.UnixMilli()), int64(max(gap, watchGap)/time.Millisecond)
	write := func(fn func(tx *sql.Tx) error) error { return s.Write(ctx, fn) }
	if err := s.keepReliabilityDevices(ctx, s.Read(), write, 0, at); err != nil {
		return false, err
	}
	list, last, more, err := s.issuesSince(ctx, s.Read(), 0, at)
	if err != nil {
		return false, err
	}
	for piece := range slices.Chunk(list, 1000) {
		if err := write(func(tx *sql.Tx) error { return putReliabilityIssues(ctx, tx, piece) }); err != nil {
			return false, err
		}
	}
	if last != 0 {
		if err := write(func(tx *sql.Tx) error { return s.SetMeta(ctx, tx, reliabilityIssues, strconv.FormatInt(last, 10)) }); err != nil {
			return false, err
		}
	}

	over := now.Add(-settled).UnixMilli()/hourMS - 1
	mark, err := s.GetMeta(ctx, s.Read(), reliabilityRolled)
	if err != nil {
		return false, err
	}
	rolled, err := strconv.ParseInt(mark, 10, 64)
	if err != nil {
		// The first time: from here on by the hour, and what there is of before device by device.
		rolled = over
		if err := write(func(tx *sql.Tx) error {
			if err := s.SetMeta(ctx, tx, reliabilityFill, fmt.Sprintf("0 %d", over)); err != nil {
				return err
			}
			return s.SetMeta(ctx, tx, reliabilityRolled, strconv.FormatInt(over, 10))
		}); err != nil {
			return false, err
		}
	}
	if rolled < over {
		to := min(over, rolled+24)
		end := model.Millis((to + 1) * hourMS)
		found := map[spanOf][]reliability.Span{}
		since := model.Millis((rolled + 1) * hourMS)
		if err := watchedIn(ctx, s.Read(), found, 0, rolled+1, to, at); err != nil {
			return false, err
		}
		if err := offIn(ctx, s.Read(), found, 0, since, end); err != nil {
			return false, err
		}
		if err := plannedIn(ctx, s.Read(), found, 0, since, end); err != nil {
			return false, err
		}
		if err := s.writeSpans(ctx, found, near); err != nil {
			return false, err
		}
		if err := write(func(tx *sql.Tx) error {
			// Something was stored in these hours since: they are looked at again.
			if now, err := s.GetMeta(ctx, tx, reliabilityRolled); err != nil || now != mark {
				return err
			}
			return s.SetMeta(ctx, tx, reliabilityRolled, strconv.FormatInt(to, 10))
		}); err != nil {
			return false, err
		}
		more = more || to < over
	}
	if err := s.beginWatched(ctx, over, at, near); err != nil {
		return false, err
	}
	again, err := s.fillReliability(ctx, near, at)
	return more || again, err
}

// writeSpans is keepSpans of many devices, some at a time so that others can write in between.
func (s *Store) writeSpans(ctx context.Context, found map[spanOf][]reliability.Span, gap int64) error {
	piece := map[spanOf][]reliability.Span{}
	flush := func() error {
		if len(piece) == 0 {
			return nil
		}
		err := s.Write(ctx, func(tx *sql.Tx) error { return keepSpans(ctx, tx, piece, gap) })
		clear(piece)
		return err
	}
	for k, l := range found {
		if piece[k] = l; len(piece) == 2000 {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	return flush()
}

// beginWatched has devices that are read for the first time, or again, in it at once, and not an hour later: a report goes
// on from what is kept until now.
func (s *Store) beginWatched(ctx context.Context, over int64, now model.Millis, gap int64) error {
	found := map[spanOf][]reliability.Span{}
	if err := watchedIn(ctx, s.Read(), found, 0, over+1, int64(now)/hourMS, now); err != nil {
		return err
	}
	live, err := ids(ctx, s.Read(), "SELECT DISTINCT device_id FROM reliability_spans WHERE kind = 'watched' AND to_at >= ?", (over+1)*hourMS-gap)
	if err != nil {
		return err
	}
	for _, id := range live {
		delete(found, spanOf{id, spanWatched})
	}
	return s.writeSpans(ctx, found, gap)
}

// fillReliability reads what was collected before any of this was kept, of some devices at a time.
func (s *Store) fillReliability(ctx context.Context, gap int64, now model.Millis) (more bool, err error) {
	v, err := s.GetMeta(ctx, s.Read(), reliabilityFill)
	if err != nil || v == "" {
		return false, err
	}
	var last, upto int64
	if _, err := fmt.Sscanf(v, "%d %d", &last, &upto); err != nil {
		return false, fmt.Errorf("how far the past of the devices is read: %w", err)
	}
	next, err := ids(ctx, s.Read(), "SELECT d.id FROM devices d WHERE d.id > ? ORDER BY d.id LIMIT 200", last)
	if err != nil {
		return false, err
	}
	found := map[spanOf][]reliability.Span{}
	began := time.Now()
	for _, id := range next {
		one := map[spanOf][]reliability.Span{}
		if err := watchedIn(ctx, s.Read(), one, id, 0, upto, now); err != nil {
			return false, err
		}
		if l := one[spanOf{id, spanWatched}]; len(l) > 0 {
			first := l[0].From
			for _, sp := range l {
				first = min(first, sp.From)
			}
			end := model.Millis((upto + 1) * hourMS)
			if err := offIn(ctx, s.Read(), one, id, model.Millis(first), end); err != nil {
				return false, err
			}
			if err := plannedIn(ctx, s.Read(), one, id, model.Millis(first), end); err != nil {
				return false, err
			}
			maps.Copy(found, one)
		}
		// Others have their turn in between.
		if last = id; time.Since(began) > 300*time.Millisecond {
			break
		}
	}
	return len(next) > 0, s.Write(ctx, func(tx *sql.Tx) error {
		if err := keepSpans(ctx, tx, found, gap); err != nil {
			return err
		}
		if len(next) == 0 {
			_, err := tx.ExecContext(ctx, "DELETE FROM meta WHERE key = '"+reliabilityFill+"'")
			return err
		}
		return s.SetMeta(ctx, tx, reliabilityFill, fmt.Sprintf("%d %d", last, upto))
	})
}

// reopenReliability has the hours from one on looked at again: something was stored in them after they were over.
func (s *Store) reopenReliability(ctx context.Context, tx *sql.Tx, hour int64) error {
	v, err := s.GetMeta(ctx, tx, reliabilityRolled)
	if err != nil {
		return err
	}
	if rolled, err := strconv.ParseInt(v, 10, 64); err == nil && rolled >= hour {
		return s.SetMeta(ctx, tx, reliabilityRolled, strconv.FormatInt(hour-1, 10))
	}
	return nil
}

// leaveReliability keeps what there is of a device up to now, as it is deleted.
func (s *Store) leaveReliability(ctx context.Context, tx *sql.Tx, device int64) error {
	ctx = Everything(ctx)
	now := model.Now()
	write := func(fn func(tx *sql.Tx) error) error { return fn(tx) }
	if err := s.keepReliabilityDevices(ctx, tx, write, device, now); err != nil {
		return err
	}
	list, _, _, err := s.issuesSince(ctx, tx, device, now)
	if err != nil {
		return err
	}
	if err := putReliabilityIssues(ctx, tx, list); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE reliability_issues SET closed_at = ?, gone = 1 WHERE device_id = ? AND closed_at IS NULL", now, device); err != nil {
		return err
	}
	// The hours since the last one that was looked at.
	v, err := s.GetMeta(ctx, tx, reliabilityRolled)
	if err != nil {
		return err
	}
	if rolled, err := strconv.ParseInt(v, 10, 64); err == nil {
		found := map[spanOf][]reliability.Span{}
		since := model.Millis((rolled + 1) * hourMS)
		if err := watchedIn(ctx, tx, found, device, rolled+1, int64(now)/hourMS, now); err != nil {
			return err
		}
		if err := offIn(ctx, tx, found, device, since, now); err != nil {
			return err
		}
		if err := plannedIn(ctx, tx, found, device, since, now); err != nil {
			return err
		}
		if err := keepSpans(ctx, tx, found, int64(watchGap/time.Millisecond)); err != nil {
			return err
		}
	}
	// It was watched until now when it was read a while ago.
	if _, err := tx.ExecContext(ctx, "UPDATE reliability_spans SET to_at = ? WHERE device_id = ? AND kind = 'watched' AND to_at >= ? AND to_at < ?", now, device, int64(now)-int64(watchGap/time.Millisecond), now); err != nil {
		return err
	}
	// Of one that there is nothing of, nothing stays.
	_, err = tx.ExecContext(ctx, "DELETE FROM reliability_devices WHERE id = ? AND NOT EXISTS (SELECT 1 FROM reliability_spans p WHERE p.device_id = reliability_devices.id) AND NOT EXISTS (SELECT 1 FROM reliability_issues i WHERE i.device_id = reliability_devices.id)", device)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE reliability_devices SET gone_at = ? WHERE id = ?", now, device)
	return err
}

// PruneReliability deletes what was over before a time.
func (s *Store) PruneReliability(ctx context.Context, before model.Millis) error {
	if before <= 0 {
		return nil
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{
			"DELETE FROM reliability_spans WHERE to_at < ?",
			"DELETE FROM reliability_issues WHERE closed_at IS NOT NULL AND closed_at < ?",
			"DELETE FROM reliability_devices WHERE gone_at IS NOT NULL AND gone_at < ?",
		} {
			if _, err := tx.ExecContext(ctx, q, before); err != nil {
				return err
			}
		}
		return nil
	})
}
