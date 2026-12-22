package store

import (
	"context"
	"encoding/json"

	"github.com/kanggu12/dcimsum/internal/model"
)

// fillDevice names the device of each job that is an order to one alone, by its name now, so that a
// list of jobs says what each was for. One query serves the whole list; a job for several has their
// count, and a device that is gone has no name.
func fillDevice(ctx context.Context, q querier, jobs ...*model.Job) error {
	by := map[int64][]*model.Job{}
	ids := []any{}
	for _, j := range jobs {
		if j.Kind != "power" && j.Kind != "put_back" {
			continue
		}
		var p struct {
			DeviceIDs []int64 `json:"device_ids"`
		}
		// Params that cannot be read name nothing; they are the server's own words.
		if json.Unmarshal(j.Params, &p) != nil || len(p.DeviceIDs) != 1 {
			continue
		}
		if id := p.DeviceIDs[0]; by[id] == nil {
			ids = append(ids, id)
			by[id] = []*model.Job{j}
		} else {
			by[id] = append(by[id], j)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := q.QueryContext(ctx, "SELECT id, name FROM devices WHERE id IN ("+marks(len(ids))+")", ids...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return err
		}
		for _, j := range by[id] {
			j.Device = name
		}
	}
	return rows.Err()
}

// JobAtWork is whether a job of a kind is waiting or running that was asked for with an id under a
// name.
func (s *Store) JobAtWork(ctx context.Context, q querier, kind, name string, id int64) (yes bool, err error) {
	// The name is one of the program's own, and a path of JSON is no parameter.
	err = q.QueryRowContext(ctx, "SELECT count(*) > 0 FROM jobs WHERE kind = ? AND state IN ('queued', 'running') AND CAST(json_extract(params, '$."+name+"') AS INTEGER) = ?", kind, id).Scan(&yes)
	return yes, err
}
