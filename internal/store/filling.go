package store

import (
	"context"
	"database/sql"
	"math"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
)

// The file systems that will be full soon. How one fills up is worked out from a week of its readings
// (DeviceForecast), which is too much to do for every device each time one is read. So the devices are gone
// through a few at a time, all of them a few times a day (app/filling.go): a disk that has days left does not
// need to be found within the minute.

// stillFilling is by how much more than the days of the setting a file system must have left before its issue
// is over: the course of a disk is not straight, and one at the limit would be a new issue every few hours.
const stillFilling = 1.5

// RecheckFilling looks at the next devices after one, by their ids, and gives the last it looked at, 0 when
// there were none left, with the devices whose issues changed.
func (s *Store) RecheckFilling(ctx context.Context, after int64, n int) (last int64, changed []int64, err error) {
	return s.recheckFilling(ctx, "d.id > ?", after, n)
}

// RecheckOpenFilling looks at all devices with such an issue, for when the days of the setting are others: one
// that is turned off is not to stay for hours.
func (s *Store) RecheckOpenFilling(ctx context.Context) ([]int64, error) {
	_, changed, err := s.recheckFilling(ctx, "d.id IN (SELECT device_id FROM issues WHERE code = ? AND closed_at IS NULL)", health.FilesystemFilling, 1<<30)
	return changed, err
}

func (s *Store) recheckFilling(ctx context.Context, where string, arg any, n int) (last int64, changed []int64, err error) {
	limits, err := Limits(ctx, s.Read())
	if err != nil {
		return 0, nil, err
	}
	// A disk of a device that does not answer is as full as it was, and goes on filling as far as anybody
	// knows: its issue stays until the device is read again, or is not to be read any more. An hour sooner than
	// its course has an end (DeviceForecast), which counts from the start of the hour of the last reading.
	rows, err := s.Read().QueryContext(ctx, `SELECT d.id, d.collect_enabled = 1 AND d.host_ip IS NOT NULL AND ifnull(n.ssh_seen_at, 0) < ? FROM devices d
		LEFT JOIN device_now n ON n.device_id = d.id WHERE `+where+" ORDER BY d.id LIMIT ?", append([]any{model.Now() - 23*hourMS, arg}, n)...)
	if err != nil {
		return 0, nil, err
	}
	var ids []int64
	silent := map[int64]bool{}
	for rows.Next() {
		var id int64
		var is bool
		if err := rows.Scan(&id, &is); err != nil {
			rows.Close()
			return 0, nil, err
		}
		ids, silent[id] = append(ids, id), is
	}
	if err := closeRows(rows); err != nil || len(ids) == 0 {
		return 0, nil, err
	}
	open, err := openPlaced(ctx, s.Read(), []string{health.FilesystemFilling})
	if err != nil {
		return 0, nil, err
	}
	now := model.Now()
	found := map[int64][]health.Issue{}
	for _, id := range ids {
		if limits.DiskFullDays <= 0 {
			continue
		}
		list, err := s.DeviceForecast(ctx, s.Read(), id, now)
		if err != nil {
			return 0, nil, err
		}
		for _, f := range list {
			if f.FullAt == nil {
				continue
			}
			i := health.Issue{Code: health.FilesystemFilling, Subject: health.Short(f.Mount), Level: health.Warning, Unit: "days"}
			most := limits.DiskFullDays
			if _, was := open[place{device: id}][i.Key()]; was {
				most *= stillFilling
			}
			days := math.Floor(max(float64(*f.FullAt-now), 0) / (24 * hourMS))
			if days > most {
				continue
			}
			limit := limits.DiskFullDays
			i.Value, i.Limit = &days, &limit
			found[id] = append(found[id], i)
		}
	}
	// Those that are as they were need no turn to write.
	var differ []int64
	for _, id := range ids {
		if silent[id] && limits.DiskFullDays > 0 {
			continue
		}
		was, is := open[place{device: id}], found[id]
		same := len(was) == len(is)
		for _, i := range is {
			o, ok := was[i.Key()]
			same = same && ok && o.same(&i)
		}
		if !same {
			differ = append(differ, id)
		}
	}
	if len(differ) == 0 {
		return ids[len(ids)-1], nil, nil
	}
	err = s.Write(ctx, func(tx *sql.Tx) error {
		// Read again in here: somebody may have said since that they know of one, or deleted the device.
		open, err := openPlaced(ctx, tx, []string{health.FilesystemFilling})
		if err != nil {
			return err
		}
		changed = nil
		for _, id := range differ {
			at := place{device: id}
			if there, err := at.exists(ctx, tx); err != nil {
				return err
			} else if !there {
				continue
			}
			if err := saveIssues(ctx, tx, at, open[at], found[id], now); err != nil {
				return err
			}
			changed = append(changed, id)
		}
		return nil
	})
	return ids[len(ids)-1], changed, err
}

// CountDevices is how many devices there are.
func (s *Store) CountDevices(ctx context.Context, q querier) (n int64, err error) {
	err = q.QueryRowContext(ctx, "SELECT count(*) FROM devices").Scan(&n)
	return n, err
}
