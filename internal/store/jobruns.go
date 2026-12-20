package store

import (
	"context"

	"github.com/kanggu12/dcimsum/internal/model"
)

// JobRun is a run that a job started, with the name of its device: the page of a job lists
// what happened on each device, and a run alone only has the id.
type JobRun struct {
	model.Run
	DeviceName string `db:"-" json:"device_name"`
}

// JobRunFilter narrows the runs of a job.
type JobRunFilter struct {
	// Failed keeps only the runs that failed: in a job of a thousand devices, those are the
	// ones someone has to look at.
	Failed bool
	Limit  int
	Offset int
}

// ListJobRuns lists the runs of a job, the newest first, and how many there are in all.
func (s *Store) ListJobRuns(ctx context.Context, q querier, jobID int64, f JobRunFilter) ([]JobRun, int64, error) {
	f.Limit = pageLimit(f.Limit, 100)
	where := " WHERE job_id = ?"
	args := []any{jobID}
	if f.Failed {
		where += " AND outcome = 'failed'"
	}
	var total int64
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM runs"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	runs, err := queryAll[model.Run](ctx, q, selectFrom[model.Run]("runs")+where+" ORDER BY id DESC LIMIT "+itoa(f.Limit)+" OFFSET "+itoa(f.Offset), args...)
	if err != nil {
		return nil, 0, err
	}
	// The names of the devices of this page only; a deleted device takes its runs with it, so
	// every run has a name.
	names, err := namesBy(ctx, q, "SELECT id, name FROM devices WHERE id IN (SELECT device_id FROM (SELECT device_id FROM runs"+where+" ORDER BY id DESC LIMIT "+itoa(f.Limit)+" OFFSET "+itoa(f.Offset)+") page)", args...)
	if err != nil {
		return nil, 0, err
	}
	out := make([]JobRun, len(runs))
	for i, r := range runs {
		out[i] = JobRun{Run: r, DeviceName: names[r.DeviceID]}
	}
	return out, total, nil
}
