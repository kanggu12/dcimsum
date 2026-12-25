package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/kanggu12/dcimsum/internal/facts"
	"github.com/kanggu12/dcimsum/internal/metrics"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Readings that come later than they were made: a gateway goes on reading while it is cut off, and hands over what it
// read once it is back. Each is stored as of its time, in the order they were made: the graphs have no gap, and a fault
// that came meanwhile began when it did.

type asOfKey struct{}

// asOf is the time that a write is of: now, or that of the reading which is stored later than it was made.
func asOf(ctx context.Context) model.Millis {
	if at, ok := ctx.Value(asOfKey{}).(model.Millis); ok {
		return at
	}
	return model.Now()
}

// LateRun is a reading that came later than it was made.
type LateRun struct {
	// N is its number in the log of the gateway.
	N int64
	// Source is as in runs. From is when it began, and TookMS how long it took.
	Source string
	From   model.Millis
	TookMS int64
	// Obs is what it saw, nil for one that failed, and Outcome, Class and Detail how it ended.
	Obs                    *Observation
	Outcome, Class, Detail string
}

// KeptUpto is the number of the last reading of a device and way that was stored out of a gateway's log, 0 for none.
func (s *Store) KeptUpto(ctx context.Context, q querier, stream string, deviceID int64, way string) (int64, error) {
	var n sql.NullInt64
	err := q.QueryRowContext(ctx, "SELECT max(upto) FROM gateway_taken WHERE stream = ? AND device_id = ? AND source = ?", stream, deviceID, way).Scan(&n)
	return n.Int64, err
}

// StoreLate stores readings of one way to a device out of the log of a gateway, the oldest first. One that is stored
// already is passed over, as the gateway sends again what it was not told had arrived. last says that no more follow.
func (s *Store) StoreLate(ctx context.Context, tx *sql.Tx, stream string, deviceID int64, way string, list []LateRun, last bool) error {
	upto, err := s.KeptUpto(ctx, tx, stream, deviceID, way)
	if err != nil {
		return err
	}
	// What was read since by another way of going there is newer than these.
	var newest sql.NullInt64
	if err := tx.QueryRowContext(ctx, "SELECT max(finished_at) FROM runs WHERE device_id = ? AND "+runsOf(way)+" AND finished_at IS NOT NULL", deviceID).Scan(&newest); err != nil {
		return err
	}
	first := int64(0)
	for i := range list {
		r := &list[i]
		if r.N <= upto {
			continue
		}
		upto = r.N
		at := r.From + model.Millis(r.TookMS)
		if hour := int64(at) / hourMS; first == 0 || hour < first {
			first = hour
		}
		if int64(at) > newest.Int64 {
			newest.Int64 = int64(at)
			run, err := insertID(ctx, tx, "INSERT INTO runs (device_id, source, scope, started_at, late) VALUES (?, ?, 'status', ?, 1)", deviceID, r.Source, r.From)
			if err != nil {
				return err
			}
			if err := s.finishRun(context.WithValue(ctx, asOfKey{}, at), tx, run, deviceID, r.Source, r.Obs, r.Outcome, r.Class, r.Detail, r.TookMS, at); err != nil {
				return err
			}
			continue
		}
		// It says how things were, and not how they are: for the graphs and the log alone. As a run it would be the last
		// one, whose order is that of their ids.
		if r.Obs != nil {
			if err := s.AddSamples(ctx, tx, deviceID, facts.SourceOf(r.Source), at, metrics.From(r.Obs.Facts)); err != nil {
				return err
			}
			if facts.SourceOf(r.Source) == "bmc" {
				if err := noteEvents(ctx, tx, deviceID, r.Source, r.Obs, 0, at); err != nil {
					return err
				}
			}
		}
	}
	if first != 0 {
		if err := s.reopenHours(ctx, tx, first); err != nil {
			return err
		}
	}
	if last {
		// As of now: what depends on the time that has passed since is another than when the last of them was made.
		if err := recheck(ctx, tx, deviceID); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO gateway_taken (stream, device_id, source, upto, at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (stream, device_id, source) DO UPDATE SET upto = excluded.upto, at = excluded.at`, stream, deviceID, way, upto, model.Now())
	return err
}

// KeptFor is how long a gateway keeps a reading that it cannot hand over.
const KeptFor = 24 * time.Hour

// PruneTaken lets go of the numbers of readings that no gateway has any more.
func (s *Store) PruneTaken(ctx context.Context) error {
	before := model.Now() - model.Millis((2 * KeptFor).Milliseconds())
	var old bool
	if err := s.Read().QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM gateway_taken WHERE at < ?)", before).Scan(&old); err != nil || !old {
		return err
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM gateway_taken WHERE at < ?", before)
		return err
	})
}
