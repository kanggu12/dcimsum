package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// What is kept of the histories has an end, and is deleted once that has come: a few thousand rows to a
// write, so that nobody who stores something waits for all of them. In one write the runs of an hour kept
// every other write waiting for half a minute, at twenty thousand devices.

// Ends are the times before which each history is deleted; 0 keeps all of it.
type Ends struct {
	// Changes are those of facts, Runs the collection runs and the jobs, ShortRuns the short reads that
	// went well, Audit the audit log and the orders to BMCs and outlets, Issues the ones that are over, and
	// Alerts what was sent and the maintenance windows. Serial is what serial ports printed, and Events what
	// happened to the devices, as their logs tell it.
	Changes, Runs, ShortRuns, Audit, Issues, Alerts, Serial, Events model.Millis
}

// old is one history: the rows of a table that are over, looked for with where and one time.
type old struct {
	table, where string
	// but leaves rows out that where finds. It is asked only when they are looked for: once such a row is
	// free to go it stays so.
	but string
}

// find is the query for the ids of some that are over.
func (h old) find() string {
	q := "SELECT r.id FROM " + h.table + " r WHERE " + h.where
	if h.but != "" {
		q += " AND " + h.but
	}
	return q + " LIMIT ?"
}

// lastOfWay leaves the last finished run of each way: the pages show it, and the failing count looks at it.
const lastOfWay = "EXISTS (SELECT 1 FROM runs n WHERE n.device_id = r.device_id AND n.source = r.source AND n.id > r.id AND n.finished_at IS NOT NULL)"

var (
	oldChanges = old{"fact_changes", "at < ?", ""}
	oldSerial  = old{"serial_log", "at < ?", ""}
	oldEvents  = old{"device_events", "at < ?", ""}
	oldRuns    = old{"runs", "finished_at IS NOT NULL AND finished_at < ?", lastOfWay}
	oldJobs    = old{"jobs", "finished_at IS NOT NULL AND finished_at < ?", ""}
	// There is a short read every few minutes from each device and each way, and nothing looks at it after
	// the next: kept as long as the full runs they were nine rows in ten of the database.
	oldShortRuns = old{"runs", "scope = 'status' AND outcome = 'ok' AND finished_at < ?", lastOfWay}
	oldAudit     = old{"audit", "at < ?", ""}
	oldIssues    = old{"issues", "closed_at IS NOT NULL AND closed_at < ?", ""}
	oldOrders    = old{"power_actions", "finished_at IS NOT NULL AND finished_at < ?", ""}
	// The steps of orders go with their orders; those of putting nodes back, which have none, go by their
	// own time.
	oldSteps = old{"power_steps", "power_action_id IS NULL AND at < ?", ""}
	// A window with a work order in it stays: the work order says by it when it was done.
	// One that comes every week is not over: its times go on to the next week by themselves.
	oldSends = old{"alert_sends", "done_at IS NOT NULL AND done_at < ?", ""}
	// A ticket goes once nothing here is about it any more.
	oldTickets = old{"tickets", "created_at < ?", "NOT EXISTS (SELECT 1 FROM ticket_issues l WHERE l.ticket_id = r.id) AND NOT EXISTS (SELECT 1 FROM work_orders w WHERE w.ticket_id = r.id)"}
	oldQuiet   = old{"quiet_times", "ends_at < ? AND weekdays = '[]'", "NOT EXISTS (SELECT 1 FROM work_orders w WHERE w.quiet_time_id = r.id)"}
)

// Prune deletes what is older than the times it is given, and says how many rows that were.
func (s *Store) Prune(ctx context.Context, e Ends) (int64, error) {
	var all int64
	for _, h := range []struct {
		old
		before model.Millis
	}{
		{oldShortRuns, e.ShortRuns}, {oldChanges, e.Changes}, {oldRuns, e.Runs}, {oldJobs, e.Runs}, {oldAudit, e.Audit},
		{oldIssues, e.Issues}, {oldTickets, e.Issues}, {oldOrders, e.Audit}, {oldSteps, e.Audit}, {oldSends, e.Alerts}, {oldQuiet, e.Alerts}, {oldSerial, e.Serial}, {oldEvents, e.Events},
	} {
		if h.before <= 0 {
			continue
		}
		n, err := s.deleteOld(ctx, h.old, h.before)
		if all += n; err != nil {
			return all, err
		}
	}
	return all, nil
}

// The rows of one write of deleteOld, which settles where one takes about pieceTime.
const (
	pieceMin  = 200
	pieceMax  = 5000
	pieceTime = 60 * time.Millisecond
)

// deleteOld deletes the rows of one history. They are looked for beside the writer, which holds it only
// for the time that deleting them by their ids takes.
func (s *Store) deleteOld(ctx context.Context, h old, before model.Millis) (int64, error) {
	var all int64
	for piece := 1000; ; {
		ids, err := s.ids(ctx, h.find(), before, piece)
		if err != nil || len(ids) == 0 {
			return all, err
		}
		args := append(ids, before)
		began := time.Now()
		var gone int64
		err = s.Write(ctx, func(tx *sql.Tx) error {
			// With the condition again: an order or an issue may have been written to since.
			res, err := tx.ExecContext(ctx, "DELETE FROM "+h.table+" WHERE id IN (?"+strings.Repeat(", ?", len(ids)-1)+") AND "+h.where, args...)
			if err != nil {
				return err
			}
			gone, err = res.RowsAffected()
			return err
		})
		if all += gone; err != nil {
			return all, err
		}
		if len(ids) < piece || gone == 0 {
			return all, nil
		}
		switch took := time.Since(began); {
		case took > pieceTime:
			piece = max(pieceMin, piece/2)
		case took < pieceTime/3:
			piece = min(pieceMax, piece*2)
		}
	}
}

// ids are the ids that a query finds, as arguments of another.
func (s *Store) ids(ctx context.Context, q string, args ...any) ([]any, error) {
	rows, err := s.Read().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	var out []any
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, id)
	}
	return out, closeRows(rows)
}
