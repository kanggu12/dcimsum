package mcp

import (
	"context"
)

// What runs on devices that orders switch off: their nodes in the clusters, taking them out of work
// first, and putting them back.

// nodeOptions are what set_power does besides the order.
type nodeOptions struct {
	Drain        bool `json:"drain,omitempty" doc:"For shutdown, restart, force_off and force_restart: first take the devices' nodes out of work in the clusters that let dcimsum do so, and switch a device only once they run nothing more. A device whose nodes still run work after drain_wait_min is not switched (not_empty), nor is one whose nodes its cluster does not let go (not_drained)."`
	DrainWaitMin int  `json:"drain_wait_min,omitempty" minimum:"1" maximum:"1440" doc:"With drain: how many minutes to wait for the nodes to empty; 60 when left out."`
	PutBack      bool `json:"put_back,omitempty" doc:"For on, restart and force_restart: put the nodes that dcimsum took out of work back once the device is on again."`
}

// wayOptions say how an order reaches devices: through their BMCs, or the outlets of PDUs.
type wayOptions struct {
	Via    string `json:"via,omitempty" enum:"bmc,outlets" doc:"bmc, the default: through each device's BMC. outlets: through every PDU outlet that a power cable of the device goes to, for on, force_off and force_restart (off, then on again after the PDU's own wait). The PDU needs SNMP and a credential for switching outlets (snmp_write)."`
	Outlet string `json:"outlet,omitempty" maxLength:"64" doc:"Instead of via: one outlet of a PDU, as its port is named, for on, force_off and force_restart. The one device given is then the PDU."`
}

// add puts the way into the request of an order.
func (o wayOptions) add(b map[string]any) map[string]any {
	switch {
	case o.Outlet != "":
		b["via"], b["outlet"] = "outlet", o.Outlet
	case o.Via != "":
		b["via"] = o.Via
	}
	return b
}

// outletRow is an outlet that a power cable of a device goes to.
type outletRow struct {
	PDU        string `json:"pdu"`
	Outlet     string `json:"outlet"`
	DevicePort string `json:"device_port"`
	State      string `json:"state,omitempty"`
	Switchable bool   `json:"switchable"`
	WhyCode    string `json:"why_code,omitempty"`
	Why        string `json:"why,omitempty"`
}

// powerOutlets are the outlets that a device's power cables go to, and whether they can be switched.
func (c *call) powerOutlets(ctx context.Context, device int64) ([]outletRow, error) {
	var got paged[struct {
		PDUName    string `json:"pdu_name"`
		Outlet     string `json:"outlet"`
		DevicePort string `json:"device_port"`
		State      string `json:"state"`
		Switchable bool   `json:"switchable"`
		WhyCode    string `json:"why_code"`
		Why        string `json:"why"`
	}]
	if err := c.post(ctx, "/power/outlets", map[string]any{"device_ids": []int64{device}}, &got); err != nil {
		return nil, err
	}
	out := make([]outletRow, len(got.Items))
	for i, o := range got.Items {
		out[i] = outletRow{o.PDUName, o.Outlet, o.DevicePort, o.State, o.Switchable, o.WhyCode, o.Why}
	}
	return out, nil
}

// body is the request of an order with the options that are set.
func (o nodeOptions) body(action string) map[string]any {
	b := map[string]any{"action": action}
	if o.Drain {
		b["drain"] = true
	}
	if o.DrainWaitMin > 0 {
		b["drain_wait_min"] = o.DrainWaitMin
	}
	if o.PutBack {
		b["put_back"] = true
	}
	return b
}

// powerNodeRow is a node that a device is, as its cluster said last.
type powerNodeRow struct {
	Cluster    string `json:"cluster"`
	Kind       string `json:"kind"`
	Node       string `json:"node"`
	State      string `json:"state"`
	Says       string `json:"says"`
	Jobs       *int64 `json:"jobs,omitempty"`
	Pods       *int64 `json:"pods,omitempty"`
	OutOfWork  bool   `json:"out_of_work"`
	Ours       bool   `json:"ours"`
	CanDrain   bool   `json:"can_drain"`
	AnsweredAt string `json:"answered_at"`
	Stale      bool   `json:"stale"`
}

// powerNodes are the nodes a device is.
func (c *call) powerNodes(ctx context.Context, device int64) ([]powerNodeRow, error) {
	var nodes paged[powerNodeRow]
	if err := c.post(ctx, "/power/nodes", map[string]any{"device_ids": []int64{device}}, &nodes); err != nil {
		return nil, err
	}
	return nodes.Items, nil
}

// powerStepRow is a step of an order besides the switch itself.
type powerStepRow struct {
	At     string `json:"at"`
	Step   string `json:"step"`
	Target string `json:"target"`
	State  string `json:"state"`
	Detail string `json:"detail"`
}

// jobSteps are the steps of a job, for its answer.
func (c *call) jobSteps(ctx context.Context, job int64) ([]powerStepRow, error) {
	var steps paged[powerStepRow]
	if err := c.get(ctx, "/power/steps", query("job_id", num(job)), &steps); err != nil {
		return nil, err
	}
	return steps.Items, nil
}

type putBackInput struct {
	Devices []string `json:"devices" minItems:"1" maxItems:"1000" doc:"The devices, by name or id."`
	Wait
}

func putBackNodes(ctx context.Context, c *call, in *putBackInput) (any, error) {
	devs, err := c.devices(ctx, "devices", in.Devices)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(devs))
	for i, d := range devs {
		ids[i] = d.ID
	}
	var started struct {
		JobID int64 `json:"job_id"`
	}
	if err := c.post(ctx, "/power/put-back", map[string]any{"device_ids": ids}, &started); err != nil {
		return nil, err
	}
	j, err := c.wait(ctx, started.JobID, in.Wait)
	if err != nil {
		return nil, err
	}
	return c.jobAnswer(ctx, j)
}
