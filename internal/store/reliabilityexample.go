package store

import (
	"context"
	"database/sql"
	"strconv"
	"time"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/reliability"
)

// PastFault is an issue of a device that is over, for the year before the example.
type PastFault struct {
	DeviceID int64
	health.Issue
	Opened, Closed model.Millis
	// Acked is when somebody said that they knew of it; 0 for never.
	Acked model.Millis
}

// PastFaults adds them, known by whoever set the installation up.
func (s *Store) PastFaults(ctx context.Context, tx *sql.Tx, list []PastFault) error {
	var who string
	if err := tx.QueryRowContext(ctx, "SELECT username FROM users ORDER BY id LIMIT 1").Scan(&who); err != nil && err != sql.ErrNoRows {
		return err
	}
	b := batch{tx: tx, into: "INSERT INTO issues (device_id, code, subject, level, unit, detail, opened_at, closed_at, acked_at, acked_by)"}
	for i := range list {
		v := &list[i]
		var acked any
		by := ""
		if v.Acked != 0 && who != "" {
			acked, by = v.Acked, who
		}
		if err := b.add(ctx, v.DeviceID, v.Code, v.Subject, v.Level, v.Unit, v.Detail, v.Opened, v.Closed, acked, by); err != nil {
			return err
		}
	}
	return b.write(ctx)
}

// FillExampleReliability has the machines of the example watched since a time long before they were made, with the evenings
// that they were worked on, for the numbers of reliability to have a year in them.
func (s *Store) FillExampleReliability(ctx context.Context, from, now time.Time, serviced func(d *model.Device) [][2]time.Time) error {
	at := model.Millis(now.UnixMilli())
	list, err := ids(ctx, s.Read(), "SELECT DISTINCT d.id FROM devices d JOIN example_items e ON e.entity = 'device' AND e.id = d.id JOIN runs r ON r.device_id = d.id WHERE "+watchedStatus)
	if err != nil || len(list) == 0 {
		return err
	}
	devices, _, err := s.ListDevices(ctx, s.Read(), DeviceFilter{NoFields: true})
	if err != nil {
		return err
	}
	byID := map[int64]*model.Device{}
	for i := range devices {
		byID[devices[i].ID] = &devices[i]
	}
	found := map[spanOf][]reliability.Span{}
	if err := offIn(ctx, s.Read(), found, 0, model.Millis(from.UnixMilli()), at); err != nil {
		return err
	}
	if err := plannedIn(ctx, s.Read(), found, 0, model.Millis(from.UnixMilli()), at); err != nil {
		return err
	}
	mine := map[spanOf][]reliability.Span{}
	for _, id := range list {
		mine[spanOf{id, spanWatched}] = []reliability.Span{{From: from.UnixMilli(), To: now.UnixMilli()}}
		if l := found[spanOf{id, spanOff}]; len(l) > 0 {
			mine[spanOf{id, spanOff}] = l
		}
		planned := found[spanOf{id, spanPlanned}]
		if d := byID[id]; d != nil {
			for _, t := range serviced(d) {
				planned = append(planned, reliability.Span{From: max(t[0].UnixMilli(), from.UnixMilli()), To: t[1].UnixMilli()})
			}
		}
		if len(planned) > 0 {
			mine[spanOf{id, spanPlanned}] = planned
		}
	}
	// The hours until now are in it. Where there is nothing but the example, that is all there is to look at.
	var others int64
	if err := s.Read().QueryRowContext(ctx, "SELECT count(*) FROM devices d WHERE NOT EXISTS (SELECT 1 FROM example_items e WHERE e.entity = 'device' AND e.id = d.id)").Scan(&others); err != nil {
		return err
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		if err := s.forgetExampleReliability(ctx, tx); err != nil {
			return err
		}
		write := func(fn func(tx *sql.Tx) error) error { return fn(tx) }
		if err := s.keepReliabilityDevices(ctx, tx, write, 0, at); err != nil {
			return err
		}
		issues, err := queryAll[issueNow](ctx, tx, selectFrom[issueNow]("issues")+" WHERE device_id IN (SELECT id FROM example_items WHERE entity = 'device')")
		if err != nil {
			return err
		}
		all := make([]*issueNow, len(issues))
		for i := range issues {
			all[i] = &issues[i]
		}
		if err := setUsed(ctx, tx, all); err != nil {
			return err
		}
		kept := make([]reliabilityIssue, 0, len(issues))
		for i := range issues {
			kept = append(kept, issues[i].follow(nil, at))
		}
		if err := putReliabilityIssues(ctx, tx, kept); err != nil {
			return err
		}
		if err := keepSpans(ctx, tx, mine, int64(watchGap/time.Millisecond)); err != nil {
			return err
		}
		if others > 0 {
			return nil
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM meta WHERE key = '"+reliabilityFill+"'"); err != nil {
			return err
		}
		return s.SetMeta(ctx, tx, reliabilityRolled, strconv.FormatInt(now.Add(-settled).UnixMilli()/hourMS-1, 10))
	})
}

// forgetExampleReliability takes out what is kept of the machines of the example.
func (s *Store) forgetExampleReliability(ctx context.Context, tx *sql.Tx) error {
	const own = "(SELECT id FROM example_items WHERE entity = 'device')"
	for _, q := range []string{
		"DELETE FROM reliability_spans WHERE device_id IN " + own,
		"DELETE FROM reliability_issues WHERE device_id IN " + own,
		"DELETE FROM reliability_devices WHERE id IN " + own,
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}
