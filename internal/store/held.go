package store

import (
	"context"

	"github.com/kanggu12/dcimsum/internal/model"
)

// fillHeld counts, for each job, the devices whose runs were refused because their connection
// waits for an admin to confirm it. Such a device has every way it is collected refused, so a
// device with one refused run is a device held; one query serves the whole list.
func fillHeld(ctx context.Context, q querier, jobs ...*model.Job) error {
	if len(jobs) == 0 {
		return nil
	}
	ids := make([]any, len(jobs))
	by := make(map[int64]*model.Job, len(jobs))
	for i, j := range jobs {
		ids[i] = j.ID
		by[j.ID] = j
	}
	rows, err := q.QueryContext(ctx, `SELECT job_id, count(DISTINCT device_id) FROM runs
		WHERE job_id IN (`+marks(len(ids))+`) AND error_class = 'reach_unconfirmed' GROUP BY job_id`, ids...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, n int64
		if err := rows.Scan(&id, &n); err != nil {
			return err
		}
		if j := by[id]; j != nil {
			j.Held = n
		}
	}
	return rows.Err()
}
