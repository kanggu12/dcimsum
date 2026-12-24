package api

import (
	"context"
	"database/sql"
	"net/http"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// What runs on a device before an order switches it off: its nodes in the clusters, taking them out
// of work first, and putting them back after.

// OrderOptions are the parts of an order that are not for the BMC.
type OrderOptions struct {
	Drain        bool   `json:"drain,omitempty" doc:"For shutdown, restart, force_off and force_restart: first take the device's nodes out of work in the clusters that let dcimsum do so (a drain in Slurm, a cordon and the eviction of its pods in Kubernetes), and switch it only once they run nothing more. A node that still runs work after drain_wait_min fails the order with not_empty, and one that its cluster does not let go with not_drained; nothing is switched then. An order that switches nothing puts back the nodes it took out. Not with via outlet: one outlet is the PDU's, which is a node of no cluster."`
	DrainWaitMin int    `json:"drain_wait_min,omitempty" minimum:"1" maximum:"1440" doc:"With drain: how many minutes to wait for the nodes to empty. 60 when not given."`
	PutBack      bool   `json:"put_back,omitempty" doc:"For on, restart and force_restart: once the device is on and its nodes answer their clusters again, put back into work those that dcimsum took out. Not with via outlet."`
	Via          string `json:"via,omitempty" enum:"bmc,outlets,outlet" doc:"How the order reaches the devices. bmc, the default: through each device's BMC. outlets: through every PDU outlet that a power cable of the device goes to, switched over SNMP with the PDU's credential for switching outlets (snmp_write); for on, force_off and force_restart, which a PDU carries out as off and on again after its own wait. outlet: one outlet of one PDU, named in outlet; device_ids is then that PDU alone."`
	Outlet       string `json:"outlet,omitempty" maxLength:"64" doc:"For via outlet: the outlet, as the PDU's port is named."`
}

// check is the options as the job takes them, or the problem with them for an action.
func (o OrderOptions) check(action string, devices int) (model.PowerOptions, error) {
	out := model.PowerOptions{Via: model.ViaBMC}
	switch o.Via {
	case model.ViaOutlets, model.ViaOutlet:
		if !slices.Contains(collect.OutletOrders, action) {
			return out, fieldProblem("via", "invalid", "Outlets are switched on, off, or off and on again: on, force_off or force_restart.")
		}
		if o.Via == model.ViaOutlet && devices != 1 {
			return out, fieldProblem("device_ids", "invalid", "One outlet is of one PDU: give that PDU alone.")
		}
		if o.Via == model.ViaOutlet && strings.TrimSpace(o.Outlet) == "" {
			return out, fieldProblem("outlet", "required", "Say which outlet of the PDU.")
		}
		// One outlet's order is the PDU's, which is a node of no cluster: drain would look at the
		// PDU, find nothing, and cut the outlet of a node that still runs work.
		if o.Via == model.ViaOutlet && (o.Drain || o.PutBack) {
			field := map[bool]string{true: "drain", false: "put_back"}[o.Drain]
			return out, fieldProblem(field, "invalid", "One outlet of a PDU is switched without taking any node out of work or putting one back. To drain a device first, order the device itself through its outlets (via outlets).")
		}
		out.Via = o.Via
	}
	if o.Outlet != "" && out.Via != model.ViaOutlet {
		return out, fieldProblem("outlet", "invalid", "An outlet goes with via outlet.")
	}
	out.Outlet = strings.TrimSpace(o.Outlet)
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
	if o.Via != "" && o.Via != model.ViaBMC {
		after["via"] = o.Via
	}
	if o.Outlet != "" {
		after["outlet"] = o.Outlet
	}
	if o.Drain {
		after["drain"], after["drain_wait_min"] = true, o.DrainWait/60
	}
	if o.PutBack {
		after["put_back"] = true
	}
}

// switcher is a collector that switches the outlets of PDUs: the collect package's manager.
type switcher interface {
	Switchable(ctx context.Context, list []model.PowerOutlet) error
	CanSwitch(ctx context.Context, pdu *model.Device) (code, why string)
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
	huma.Register(api, nodes, func(ctx context.Context, in *NodesInput) (*List[model.PowerClusterNode], error) {
		v, err := s.store.PowerNodes(ctx, s.store.Read(), uniq(in.Body.DeviceIDs))
		return listOf(s, ctx, v, err)
	})

	// The outlets an order through outlets switches, for the power dialog.
	outlets := op("listPowerOutlets", http.MethodPost, "/power/outlets", viewer, "The PDU outlets that the devices' power cables go to, and whether dcimsum can switch them", "Power")
	outlets.Description += " Changes nothing, and asks no PDU: the states are those of each PDU's last reading. switchable is a PDU with SNMP turned on and a credential for switching outlets (snmp_write); why_code and why say what is missing."
	huma.Register(api, outlets, func(ctx context.Context, in *NodesInput) (*List[model.PowerOutlet], error) {
		v, err := s.store.PowerOutlets(ctx, s.store.Read(), uniq(in.Body.DeviceIDs))
		if err != nil {
			return listOf(s, ctx, v, err)
		}
		if sw, ok := s.collect.(switcher); ok {
			// Of the PDUs that they see; whether one has a credential to be switched with is all that is said of it.
			err = sw.Switchable(store.Program(ctx), v)
		} else {
			for i := range v {
				v[i].WhyCode, v[i].Why = model.SwitchNotCollecting, "this server does not collect"
			}
		}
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
			if err := s.store.MayChange(ctx, tx, "devices", ids...); err != nil {
				return err
			}
			names, err := s.store.DeviceNames(ctx, store.Seen(tx), ids)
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
		if err := s.mayUse(ctx, ids...); err != nil {
			return nil, err
		}
		id, err := pb.PutBack(store.Program(ctx), ids, &p.UserID, p.Actor(), with)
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
