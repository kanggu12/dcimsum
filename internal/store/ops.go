package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The steps of orders besides the switch itself, and what the clusters say of the devices an order
// switches off.

// AddPowerStep writes a step of an order, with its entry in the audit log: who gave the order is the
// actor of both.
func (s *Store) AddPowerStep(ctx context.Context, tx *sql.Tx, st *model.PowerStep, actor, deviceName string) error {
	if st.At == 0 {
		st.At = model.Now()
	}
	st.Detail = truncate(st.Detail, 2000)
	id, err := insertID(ctx, tx, "INSERT INTO power_steps (job_id, device_id, power_action_id, at, step, target, state, detail) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		st.JobID, st.DeviceID, st.PowerActionID, st.At, st.Step, st.Target, st.State, st.Detail)
	if err != nil {
		return err
	}
	st.ID = id
	after := map[string]any{"step": st.Step, "target": st.Target, "state": st.State}
	if st.JobID != nil {
		after["job_id"] = *st.JobID
	}
	if st.Detail != "" {
		after["detail"] = st.Detail
	}
	b, err := json.Marshal(after)
	if err != nil {
		return err
	}
	e := &model.AuditEntry{
		Actor: actor, Action: "device.power_" + st.Step, Entity: "device", EntityID: &st.DeviceID, Summary: deviceName, After: b,
	}
	// The one who started the job is the one of the step, as of the order's own entry.
	if st.JobID != nil {
		var user sql.NullInt64
		if err := tx.QueryRowContext(ctx, "SELECT created_by FROM jobs WHERE id = ?", *st.JobID).Scan(&user); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if user.Valid {
			e.UserID = &user.Int64
		}
	}
	return s.AddAudit(ctx, tx, e)
}

// PowerStepFilter selects steps.
type PowerStepFilter struct {
	JobID    int64
	DeviceID int64
	ActionID int64
	Limit    int
}

// ListPowerSteps lists steps in the order they happened.
func (s *Store) ListPowerSteps(ctx context.Context, q querier, f PowerStepFilter) ([]model.PowerStep, error) {
	var where []string
	var args []any
	add := func(cond string, v any) { where, args = append(where, cond), append(args, v) }
	if f.JobID > 0 {
		add("job_id = ?", f.JobID)
	}
	if f.DeviceID > 0 {
		add("device_id = ?", f.DeviceID)
	}
	if f.ActionID > 0 {
		add("power_action_id = ?", f.ActionID)
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	// A device's own are the newest ones, of the last orders; a job's are all of it, in order.
	var list []model.PowerStep
	var err error
	if f.JobID == 0 && f.ActionID == 0 {
		list, err = queryAll[model.PowerStep](ctx, q, selectFrom[model.PowerStep]("power_steps")+cond+" ORDER BY id DESC LIMIT "+itoa(pageLimit(f.Limit, 100)), args...)
		slices.Reverse(list)
	} else {
		list, err = queryAll[model.PowerStep](ctx, q, selectFrom[model.PowerStep]("power_steps")+cond+" ORDER BY id LIMIT "+itoa(pageLimit(f.Limit, 1000)), args...)
	}
	if err != nil || len(list) == 0 {
		return list, err
	}
	// With the names of their devices, which a job that puts nodes back has nowhere else.
	var ids []any
	for _, st := range list {
		if !slices.Contains(ids, any(st.DeviceID)) {
			ids = append(ids, st.DeviceID)
		}
	}
	names, err := namesBy(ctx, q, "SELECT id, name FROM devices WHERE id IN ("+marks(len(ids))+")", ids...)
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].DeviceName = names[list[i].DeviceID]
	}
	return list, nil
}

// PowerNodes are the nodes of Kubernetes and Slurm clusters that the devices are, in the order of
// the devices and with the worst state first. A cluster that is not read any more says nothing.
func (s *Store) PowerNodes(ctx context.Context, q querier, deviceIDs []int64) ([]model.PowerClusterNode, error) {
	var out []model.PowerClusterNode
	for part := range slices.Chunk(deviceIDs, 500) {
		args := make([]any, len(part))
		for i, id := range part {
			args[i] = id
		}
		rows, err := q.QueryContext(ctx, `SELECT n.device_id, c.id, c.name, c.kind, n.name, n.state, n.says, n.about, c.drain, c.answered_at, c.error <> ''
			FROM cluster_nodes n JOIN clusters c ON c.id = n.cluster_id
			WHERE c.enabled = 1 AND c.kind IN ('kubernetes', 'slurm') AND n.device_id IN (`+marks(len(args))+`) ORDER BY `+nodeRank+", c.name, n.name", args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var n model.PowerClusterNode
			var about model.NodeAbout
			if err := rows.Scan(&n.DeviceID, &n.ClusterID, &n.Cluster, &n.Kind, &n.Node, &n.State, &n.Says, &about, &n.CanDrain, &n.AnsweredAt, &n.Stale); err != nil {
				rows.Close()
				return nil, err
			}
			n.Stale = n.Stale || isStale(n.AnsweredAt)
			n.Jobs, n.Pods, n.OutOfWork, n.Ours = about.Jobs, about.Pods, about.Drained, about.Ours && about.Drained
			out = append(out, n)
		}
		if err := closeRows(rows); err != nil {
			return nil, err
		}
	}
	// In the order the devices were asked for.
	at := map[int64]int{}
	for i, id := range deviceIDs {
		if _, ok := at[id]; !ok {
			at[id] = i
		}
	}
	slices.SortStableFunc(out, func(a, b model.PowerClusterNode) int { return at[a.DeviceID] - at[b.DeviceID] })
	return out, nil
}

// DeviceNodesOf are the nodes that a device is in the Kubernetes and Slurm clusters that are read,
// for an order: only of those that let dcimsum take nodes out of work, when drain says so.
func (s *Store) DeviceNodesOf(ctx context.Context, q querier, device int64, drain bool) ([]model.PowerClusterNode, error) {
	list, err := s.PowerNodes(ctx, q, []int64{device})
	if err != nil || !drain {
		return list, err
	}
	return slices.DeleteFunc(list, func(n model.PowerClusterNode) bool { return !n.CanDrain }), nil
}
