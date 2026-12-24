package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// PowerState is what a device's BMC says now of the things an order changes.
type PowerState struct {
	DeviceID    int64    `json:"device_id"`
	Source      string   `json:"source" doc:"The protocol the BMC answered: redfish or ipmi."`
	Power       string   `json:"power" doc:"on, off, turning_on, turning_off, or empty when the BMC does not say."`
	BootDevice  string   `json:"boot_device" doc:"What the next start is set to: none, network, disk, cd, bios, other, or empty when the BMC does not say."`
	BootAlways  bool     `json:"boot_always" doc:"The boot device is for every start, not only the next."`
	BootDevices []string `json:"boot_devices" nullable:"false" doc:"The boot devices this BMC takes."`
	Identify    string   `json:"identify" doc:"The identify light: on, off, or empty when the BMC does not say."`
	Actions     []string `json:"actions" nullable:"false" doc:"The orders this BMC takes."`
	// ErrorClass and ErrorDetail say why nothing could be read, in the words of a collection run.
	ErrorClass  string `json:"error_class"`
	ErrorDetail string `json:"error_detail"`
}

// roleCanPower tells whether a role may give orders to devices: the power.role setting says from
// which one on.
func (s *Server) roleCanPower(role string) bool {
	return (&auth.Principal{Role: role}).Can(s.settings.String("power.role"))
}

// registerPower declares the orders to devices' BMCs.
func (s *Server) registerPower(api huma.API) {
	off := func() error {
		// The same switch as collection: a copy of a database opened to look at must not turn
		// off the machines it lists.
		return problem(http.StatusServiceUnavailable, "stopping", "Collection is not running in this server, and neither are orders to devices.")
	}
	get := op("getDevicePower", http.MethodGet, "/devices/{id}/power", operator, "Ask a device's BMC for its power state, boot device and light", "Power")
	get.Description += " The BMC is asked now. A BMC that cannot be read is an answer with error_class, not a problem."
	huma.Register(api, get, func(ctx context.Context, in *struct {
		ID int64 `path:"id" minimum:"1"`
	}) (*struct{ Body PowerState }, error) {
		if s.collect == nil {
			return nil, off()
		}
		d, err := s.store.GetDevice(ctx, s.store.Read(), in.ID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		out := PowerState{DeviceID: d.ID, BootDevices: []string{}, Actions: []string{}}
		source, st, err := s.collect.BMCNow(store.Program(ctx), d)
		if err != nil {
			out.ErrorClass, out.ErrorDetail = collect.ClassOf(err), err.Error()
			return &struct{ Body PowerState }{out}, nil
		}
		out.Source, out.Power, out.BootDevice, out.BootAlways = source, st.Power, st.BootDevice, st.BootAlways
		out.BootDevices, out.Identify, out.Actions = nonNil(st.BootDevices), st.Identify, nonNil(st.Actions)
		return &struct{ Body PowerState }{out}, nil
	})

	type WhoInput struct {
		Body struct {
			DeviceIDs []int64 `json:"device_ids" minItems:"1" maxItems:"10000" nullable:"false"`
		}
	}
	// Asked with a list in the body, as an address has no room for the ids of a whole room.
	who := op("listSignedIn", http.MethodPost, "/power/signed-in", operator, "Who was signed in to devices when they were last collected", "Power")
	who.Description += " Changes nothing. A device whose operating system has not told is left out; one with nobody signed in has no users."
	huma.Register(api, who, func(ctx context.Context, in *WhoInput) (*List[model.SignedIn], error) {
		// Who works on a machine is for its operators.
		v, err := s.store.SignedIn(store.Changing(ctx), s.store.Read(), uniq(in.Body.DeviceIDs))
		return listOf(s, ctx, v, err)
	})

	type OrderInput struct {
		Body struct {
			DeviceIDs  []int64 `json:"device_ids" minItems:"1" maxItems:"10000" nullable:"false"`
			Action     string  `json:"action" enum:"on,shutdown,restart,force_off,force_restart,boot,identify_on,identify_off,bmc_restart" doc:"shutdown and restart ask the operating system; force_off and force_restart do not. boot sets what the machine starts from. bmc_restart restarts the BMC alone."`
			BootDevice string  `json:"boot_device,omitempty" enum:"none,network,disk,cd,bios" doc:"For boot: what to start from. cd is an optical drive or the BMC's virtual media; none takes an earlier choice away."`
			BootAlways bool    `json:"boot_always,omitempty" doc:"For boot: at every start from now on, not only the next."`
			// What happens besides the order (ops.go).
			OrderOptions
		}
	}
	type JobStarted struct {
		Body struct {
			JobID int64 `json:"job_id"`
		}
	}
	order := op("orderPower", http.MethodPost, "/power", operator, "Turn devices on or off, restart them, or set their boot device and light", "Power")
	order.DefaultStatus = http.StatusAccepted
	order.Description += " Needs the role that the power.role setting names (admin unless it was changed)."
	order.Description += " The work is a job; GET /power/actions lists what became of each device."
	order.Description += " Nothing is sent to a device that is already as asked. A device that has an order going on refuses the whole request (power_busy)."
	huma.Register(api, order, func(ctx context.Context, in *OrderInput) (*JobStarted, error) {
		if !s.roleCanPower(principal(ctx).Role) {
			return nil, problem(http.StatusForbidden, "forbidden", "Orders to devices need the "+s.settings.String("power.role")+" role.")
		}
		if s.collect == nil {
			return nil, off()
		}
		b := &in.Body
		if b.Action == collect.OrderBoot && b.BootDevice == "" {
			return nil, fieldProblem("boot_device", "required", "Say what to start from.")
		}
		if b.Action != collect.OrderBoot && (b.BootDevice != "" || b.BootAlways) {
			return nil, fieldProblem("boot_device", "invalid", "Only the boot action takes a boot device.")
		}
		opts, err := b.OrderOptions.check(b.Action, len(uniq(b.DeviceIDs)))
		if err != nil {
			return nil, err
		}
		if opts.Via == model.ViaOutlet {
			// One outlet is the PDU's own: said here, before a job that could only fail.
			d, err := s.store.GetDevice(ctx, s.store.Read(), b.DeviceIDs[0])
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			if d.Kind != "pdu" {
				return nil, fieldProblem("device_ids", "invalid", d.Name+" is not a PDU; via outlets switches the outlets its power cables go to.")
			}
		}
		ids := uniq(b.DeviceIDs)
		// Written with the job, in one change: no order goes out that the audit log does not know of.
		with := func(tx *sql.Tx, jobID int64) error {
			// Again within the write: a device may have been moved since.
			if err := s.store.MayChange(ctx, tx, "devices", ids...); err != nil {
				return err
			}
			names, err := s.store.DeviceNames(ctx, store.Seen(tx), ids)
			if err != nil {
				return err
			}
			e := &edit{Action: "power_" + b.Action, Entity: "device", ID: ids[0], Summary: names[0]}
			after := map[string]any{"job_id": jobID}
			if len(ids) > 1 {
				devs := make([]model.Device, len(ids))
				for i := range names {
					devs[i].Name = names[i]
				}
				e.ID, e.Summary = 0, deviceNames(devs)
				after["device_ids"] = ids
			}
			if b.Action == collect.OrderBoot {
				after["boot_device"], after["boot_always"] = b.BootDevice, b.BootAlways
			}
			noteOptions(after, opts)
			e.After = after
			return s.audit(ctx, tx, e)
		}
		p := principal(ctx)
		if err := s.mayUse(ctx, ids...); err != nil {
			return nil, err
		}
		id, err := s.collect.Power(store.Program(ctx), ids, collect.Order{Action: b.Action, Device: b.BootDevice, Always: b.BootAlways, Options: opts}, &p.UserID, p.Actor(), with)
		var busy *store.PowerBusyError
		if errors.As(err, &busy) {
			return nil, problem(http.StatusConflict, "power_busy", "Nothing was sent: "+busy.Error()+".")
		}
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		s.audited()
		out := &JobStarted{}
		out.Body.JobID = id
		return out, nil
	})

	type ActionsInput struct {
		DeviceID int64 `query:"device_id" minimum:"1"`
		JobID    int64 `query:"job_id" minimum:"1"`
		Open     bool  `query:"open" doc:"Only those going on."`
		Limit    int   `query:"limit" minimum:"1" maximum:"1000" default:"100"`
		Offset   int   `query:"offset" minimum:"0"`
	}
	huma.Register(api, op("listPowerActions", http.MethodGet, "/power/actions", viewer, "The orders given to devices and how they went: the newest first, or those of one job as they were asked for", "Power"),
		func(ctx context.Context, in *ActionsInput) (*List[model.PowerAction], error) {
			items, total, err := s.store.ListPowerActions(ctx, s.store.Read(), store.PowerActionFilter{DeviceID: in.DeviceID, JobID: in.JobID, Open: in.Open, Limit: in.Limit, Offset: in.Offset})
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &List[model.PowerAction]{Body: Page[model.PowerAction]{Items: nonNil(items), Total: total}}, nil
		})
}
