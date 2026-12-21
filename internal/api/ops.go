package api

import (
	"context"
	"database/sql"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// What runs on a device before an order switches it off: its nodes in the clusters, taking them out
// of work first, and putting them back after.

// OrderOptions are the parts of an order that are not for the BMC.
type OrderOptions struct {
	Drain        bool `json:"drain,omitempty" doc:"For shutdown, restart, force_off and force_restart: first take the device's nodes out of work in the clusters that let dcimsum do so (a drain in Slurm, a cordon and the eviction of its pods in Kubernetes), and switch it only once they run nothing more. A node that still runs work after drain_wait_min fails the order with not_empty, and nothing is switched."`
	DrainWaitMin int  `json:"drain_wait_min,omitempty" minimum:"1" maximum:"1440" doc:"With drain: how many minutes to wait for the nodes to empty. 60 when not given."`
	PutBack      bool `json:"put_back,omitempty" doc:"For on, restart and force_restart: once the device is on and its nodes answer their clusters again, put back into work those that dcimsum took out."`
}

// check is the options as the job takes them, or the problem with them for an action.
func (o OrderOptions) check(action string) (model.PowerOptions, error) {
	out := model.PowerOptions{Via: model.ViaBMC}
	switch action {
	case collect.OrderShutdown, collect.OrderRestart, collect.OrderForceOff, collect.OrderForceRestart:
	default:
		if o.Drain {
			return out, fieldProblem("drain", "invalid", "Only an order that ends what runs on a device takes its nodes out of work.")
		}
	}
	if o.DrainWaitMin != 0 && !o.Drain {
		return out, fieldProblem("drain_wait_min", "invalid", "A time to wait goes with drain.")
	}
	switch action {
	case collect.OrderOn, collect.OrderRestart, collect.OrderForceRestart:
	default:
		if o.PutBack {
			return out, fieldProblem("put_back", "invalid", "Only an order that leaves a device on puts its nodes back into work.")
		}
	}
	out.Drain, out.PutBack = o.Drain, o.PutBack
	if o.Drain {
		out.DrainWait = 60 * 60
		if o.DrainWaitMin > 0 {
			out.DrainWait = int64(o.DrainWaitMin) * 60
		}
	}
	return out, nil
}

// noteOptions writes the options of an order into its entry in the audit log, those that are set.
func noteOptions(after map[string]any, o model.PowerOptions) {
	if o.Drain {
		after["drain"], after["drain_wait_min"] = true, o.DrainWait/60
	}
	if o.PutBack {
		after["put_back"] = true
	}
}

// registerOps declares the nodes of devices in their clusters, and putting them back into work.
func (s *Server) registerOps(api huma.API) {
	type NodesInput struct {
		Body struct {
			DeviceIDs []int64 `json:"device_ids" minItems:"1" maxItems:"10000" nullable:"false"`
		}
	}
	// Asked with a list in the body, as the power dialog asks for all the devices it switches.
	nodes := op("listPowerNodes", http.MethodPost, "/power/nodes", viewer, "What the clusters say runs on devices: their nodes, the jobs and pods on them, and whether they take work", "Power")
	nodes.Description += " Changes nothing; it is the last reading of each cluster, which answered_at dates. can_drain is a cluster that lets dcimsum take the node out of work before an order switches the device off."
	huma.Register(api, nodes, func(ctx context.Context, in *NodesInput) (*List[model.PowerNode], error) {
		v, err := s.store.PowerNodes(ctx, s.store.Read(), uniq(in.Body.DeviceIDs))
		return listOf(s, ctx, v, err)
	})

	type PutBackInput struct {
		Body struct {
			DeviceIDs []int64 `json:"device_ids" minItems:"1" maxItems:"1000" nullable:"false"`
		}
	}
	type JobStarted struct {
		Body struct {
			JobID int64 `json:"job_id"`
		}
	}
	back := op("putBackNodes", http.MethodPost, "/power/put-back", operator, "Put the nodes of devices that dcimsum took out of work back into work", "Power")
	back.DefaultStatus = http.StatusAccepted
	back.Description += " Needs the role that the power.role setting names. Resumes a node in Slurm, or uncordons it in Kubernetes, when dcimsum drained or cordoned it; one that someone else took out of work is left as it is."
	back.Description += " The work is a job; GET /power/steps lists what became of each node."
	huma.Register(api, back, func(ctx context.Context, in *PutBackInput) (*JobStarted, error) {
		if !s.roleCanPower(principal(ctx).Role) {
			return nil, problem(http.StatusForbidden, "forbidden", "Orders to devices need the "+s.settings.String("power.role")+" role.")
		}
		pb, ok := s.collect.(interface {
			PutBack(ctx context.Context, deviceIDs []int64, userID *int64, actor string, with func(tx *sql.Tx, jobID int64) error) (int64, error)
		})
		if s.collect == nil || !ok {
			return nil, problem(http.StatusServiceUnavailable, "stopping", "Collection is not running in this server, and neither are orders to devices.")
		}
		ids := uniq(in.Body.DeviceIDs)
		with := func(tx *sql.Tx, jobID int64) error {
			names, err := s.store.DeviceNames(ctx, tx, ids)
			if err != nil {
				return err
			}
			devs := make([]model.Device, len(ids))
			for i := range names {
				devs[i].Name = names[i]
			}
			e := &edit{Action: "power_put_back", Entity: "device", ID: ids[0], Summary: names[0], After: map[string]any{"job_id": jobID}}
			if len(ids) > 1 {
				e.ID, e.Summary = 0, deviceNames(devs)
				e.After = map[string]any{"job_id": jobID, "device_ids": ids}
			}
			return s.audit(ctx, tx, e)
		}
		p := principal(ctx)
		id, err := pb.PutBack(ctx, ids, &p.UserID, p.Actor(), with)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		s.audited()
		out := &JobStarted{}
		out.Body.JobID = id
		return out, nil
	})

	type StepsInput struct {
		DeviceID int64 `query:"device_id" minimum:"1"`
		JobID    int64 `query:"job_id" minimum:"1"`
		ActionID int64 `query:"power_action_id" minimum:"1"`
	}
	steps := op("listPowerSteps", http.MethodGet, "/power/steps", viewer, "What orders did besides switching: the nodes they took out of work, the waits, and the nodes they put back", "Power")
	steps.Description += " Those of a job or an order as they happened, or the last 100 of a device. One of device_id, job_id and power_action_id is needed."
	huma.Register(api, steps, func(ctx context.Context, in *StepsInput) (*List[model.PowerStep], error) {
		if in.DeviceID == 0 && in.JobID == 0 && in.ActionID == 0 {
			return nil, fieldProblem("device_id", "required", "Say whose steps to list: device_id, job_id or power_action_id.")
		}
		v, err := s.store.ListPowerSteps(ctx, s.store.Read(), store.PowerStepFilter{DeviceID: in.DeviceID, JobID: in.JobID, ActionID: in.ActionID})
		return listOf(s, ctx, v, err)
	})
}
