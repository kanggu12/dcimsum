package store

import (
	"context"
	"database/sql"
	"slices"
	"strconv"
	"time"

	"github.com/kanggu12/dcimsum/internal/metrics"
)

// The most power each device drew in the last 30 days (device_peaks), which the list of models says of
// each model. It is kept up from the hours in sample_hours, once each is over: one row for a device, which
// is quick to read for all of them.

// peakHours is for how many hours back the highest is looked for.
const peakHours = 30 * 24

// peaksRolled is where the database keeps the last hour that was looked at.
const peaksRolled = "peaks.rolled"

// peaksAtOnce is how many devices are looked at anew in one go, of those whose highest is too old.
const peaksAtOnce = 200

// drawn is the SQL for whose power counts: what a PDU or a UPS says is what goes through it. A machine says its own to
// its operating system where its BMC does not.
const drawn = "(h.source <> 'snmp' OR d.kind NOT IN ('pdu', 'ups'))"

type peak struct {
	watts float64
	hour  int64
}

// RollPeaks takes the hours that are over and were not looked at yet, a day of them at once, and looks anew
// for the highest of the devices whose highest is more than 30 days ago. more is whether there is more to do.
func (s *Store) RollPeaks(ctx context.Context, now time.Time) (more bool, err error) {
	over := (now.Add(-settled).UnixMilli())/hourMS - 1
	v, err := s.GetMeta(ctx, s.Read(), peaksRolled)
	if err != nil {
		return false, err
	}
	last, _ := strconv.ParseInt(v, 10, 64)
	// The first time, and after a long rest, from 30 days back.
	from := max(last+1, over-peakHours+1)
	if from <= over {
		to := min(over, from+backHours-1)
		if err := s.addPeaks(ctx, v, from, to); err != nil {
			return false, err
		}
		return true, nil
	}
	return s.renewPeaks(ctx, over)
}

// addPeaks looks at some hours and keeps what is higher than what there was. was is the note before it, which
// the example changes when it comes or goes in the middle.
func (s *Store) addPeaks(ctx context.Context, was string, from, to int64) error {
	mark, err := s.GetMeta(ctx, s.Read(), hoursChanged)
	if err != nil {
		return err
	}
	found, err := s.readPeaks(ctx, " AND h.hour >= ? AND h.hour <= ?", from, to)
	if err != nil {
		return err
	}
	for part := range slices.Chunk(sortedKeys(found), 2000) {
		if err := s.Write(ctx, func(tx *sql.Tx) error { return keepPeaks(ctx, tx, part, found) }); err != nil {
			return err
		}
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		if now, err := s.GetMeta(ctx, tx, hoursChanged); err != nil || now != mark {
			return err
		}
		if now, err := s.GetMeta(ctx, tx, peaksRolled); err != nil || now != was {
			return err
		}
		return s.SetMeta(ctx, tx, peaksRolled, strconv.FormatInt(to, 10))
	})
}

// keepPeaks stores the highest of some devices where it is higher than the one there is. The hour comes
// first: MySQL sets the columns one after the other, and each sees what was set before it.
func keepPeaks(ctx context.Context, tx *sql.Tx, devices []int64, found map[int64]peak) error {
	// A device may be gone since its hours were read.
	there, err := namesBy(ctx, tx, "SELECT id, name FROM devices WHERE id IN ("+marks(len(devices))+")", anys(devices)...)
	if err != nil {
		return err
	}
	b := batch{tx: tx, into: "INSERT INTO device_peaks (device_id, watts, hour)",
		after: " ON CONFLICT (device_id) DO UPDATE SET hour = CASE WHEN excluded.watts >= device_peaks.watts THEN excluded.hour ELSE device_peaks.hour END, watts = max(device_peaks.watts, excluded.watts)"}
	for _, id := range devices {
		if _, ok := there[id]; !ok {
			continue
		}
		if err := b.add(ctx, id, round3(found[id].watts), found[id].hour); err != nil {
			return err
		}
	}
	return b.write(ctx)
}

// renewPeaks looks for the highest of the last 30 days again, for the devices whose highest is older.
func (s *Store) renewPeaks(ctx context.Context, over int64) (more bool, err error) {
	oldest := over - peakHours + 1
	old, err := ids(ctx, s.Read(), "SELECT device_id FROM device_peaks WHERE hour < ? ORDER BY device_id LIMIT "+itoa(peaksAtOnce), oldest)
	if err != nil || len(old) == 0 {
		return false, err
	}
	in := "(" + marks(len(old)) + ")"
	found, err := s.readPeaks(ctx, " AND h.hour >= ? AND h.hour <= ? AND h.device_id IN "+in, append([]any{oldest, over}, anys(old)...)...)
	if err != nil {
		return false, err
	}
	return len(old) == peaksAtOnce, s.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM device_peaks WHERE device_id IN "+in, anys(old)...); err != nil {
			return err
		}
		return keepPeaks(ctx, tx, sortedKeys(found), found)
	})
}

// readPeaks is the highest power of each device in the hours that where names.
func (s *Store) readPeaks(ctx context.Context, where string, args ...any) (map[int64]peak, error) {
	names, err := seriesNames(ctx, s.Read(), []string{"power.draw"})
	if err != nil || len(names) == 0 {
		return nil, err
	}
	rows, err := s.Read().QueryContext(ctx, "SELECT h.device_id, h.hour, h.data FROM sample_hours h JOIN devices d ON d.id = h.device_id WHERE "+drawn+where, args...)
	if err != nil {
		return nil, err
	}
	out := map[int64]peak{}
	for rows.Next() {
		var id, hour int64
		var data sql.RawBytes
		if err := rows.Scan(&id, &hour, &data); err != nil {
			rows.Close()
			return nil, err
		}
		metrics.EachSpan(data, func(series uint64, sp metrics.Span) {
			if _, ok := names[series]; !ok {
				return
			}
			if w := float64(sp.Max); w > 0 && w >= out[id].watts {
				out[id] = peak{w, hour}
			}
		})
	}
	return out, closeRows(rows)
}

// forgetPeaks has every hour of the last 30 days looked at again: the example brings its own when it comes.
func (s *Store) forgetPeaks(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM meta WHERE key = '"+peaksRolled+"'")
	return err
}

// anys are ids as the arguments of a query.
func anys(list []int64) []any {
	out := make([]any, len(list))
	for i, id := range list {
		out[i] = id
	}
	return out
}
