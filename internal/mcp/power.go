package mcp

import (
	"context"
	"encoding/json"
	"slices"
)

// powerTools look at and change the power of devices through their BMCs.
func powerTools() []*tool {
	return []*tool{
		define("get_power", "Get a device's power",
			"Asks a device's BMC for its power state, its boot device and its identify light, and for the orders it takes. Says who was signed in to the device when it was last collected, and what its clusters said last of the nodes it is: the jobs or pods on them and whether they take work. A restart would end all of it.",
			reads|outside, operator, getPower),
		define("set_power", "Turn devices on or off",
			"Turns devices on or off or restarts them through their BMCs or PDU outlets (via, outlet), and waits for the end. shutdown and restart ask the operating system; force_off and force_restart cut the power. bmc_restart restarts the BMC alone. drain takes the nodes out of work in their clusters first; put_back puts them back after.",
			destroys|outside, orders, setPower),
		define("set_boot_device", "Set the boot device",
			"Sets what devices start from the next time, or every time.",
			repeats|outside, orders, setBootDevice),
		define("set_identify_light", "Switch the identify light",
			"Switches the light on or off that tells a device from its neighbors in the rack.",
			repeats|outside, orders, setIdentifyLight),
		// ops.go
		define("put_back_nodes", "Put nodes back into work",
			"Puts the nodes of devices back into work in their clusters where dcimsum took them out before switching the devices off: resumes them in Slurm, uncordons them in Kubernetes. A node that someone else took out of work stays as it is.",
			repeats|outside, orders, putBackNodes),
	}
}

type getPowerInput struct {
	Device string `json:"device" doc:"The device, by name or id."`
}

func getPower(ctx context.Context, c *call, in *getPowerInput) (any, error) {
	d, err := c.device(ctx, "device", in.Device)
	if err != nil {
		return nil, err
	}
	var now json.RawMessage
	if err := c.get(ctx, byID("/devices", d.ID, "/power"), nil, &now); err != nil {
		return nil, err
	}
	var last paged[actionRow]
	if err := c.get(ctx, "/power/actions", query("device_id", num(d.ID), "limit", "5"), &last); err != nil {
		return nil, err
	}
	var who paged[signedInRow]
	if err := c.post(ctx, "/power/signed-in", map[string]any{"device_ids": []int64{d.ID}}, &who); err != nil {
		return nil, err
	}
	// What runs on it, as its clusters said last (ops.go).
	nodes, err := c.powerNodes(ctx, d.ID)
	if err != nil {
		return nil, err
	}
	outlets, err := c.powerOutlets(ctx, d.ID)
	if err != nil {
		return nil, err
	}
	out := struct {
		Device   string          `json:"device"`
		Now      json.RawMessage `json:"now"`
		Last     []actionRow     `json:"last_orders"`
		SignedIn *signedInRow    `json:"signed_in,omitempty"`
		Nodes    []powerNodeRow  `json:"cluster_nodes,omitempty"`
		Outlets  []outletRow     `json:"pdu_outlets,omitempty"`
	}{d.Name, now, last.Items, nil, nodes, outlets}
	if len(who.Items) > 0 {
		out.SignedIn = &who.Items[0]
		out.SignedIn.People = len(out.SignedIn.Users)
	}
	return out, nil
}

// signedInRow is who was signed in to a device when it was last collected.
type signedInRow struct {
	People int      `json:"people"`
	Users  []string `json:"users"`
	AsOf   string   `json:"observed_at"`
}

// actionRow is an order given to one device.
type actionRow struct {
	DeviceName  string `json:"device_name"`
	Action      string `json:"action"`
	State       string `json:"state"`
	BootDevice  string `json:"boot_device"`
	PowerBefore string `json:"power_before"`
	PowerAfter  string `json:"power_after"`
	ErrorClass  string `json:"error_class"`
	ErrorDetail string `json:"error_detail"`
	Actor       string `json:"actor"`
	CreatedAt   string `json:"created_at"`
}

type setPowerInput struct {
	Devices []string `json:"devices,omitempty" maxItems:"1000" doc:"The devices, by name or id."`
	Rack    string   `json:"rack,omitempty" doc:"Instead: every device with a BMC in a rack but planned ones, by the rack's name, ROOM/RACK or id."`
	Action  string   `json:"action" enum:"on,shutdown,restart,force_off,force_restart,bmc_restart"`
	// ops.go
	nodeOptions
	wayOptions
	Wait
}

func setPower(ctx context.Context, c *call, in *setPowerInput) (any, error) {
	if (len(in.Devices) > 0) == (in.Rack != "") {
		return nil, wrong("devices", "Give devices, or a rack.")
	}
	if in.Rack == "" {
		devs, err := c.devices(ctx, "devices", in.Devices)
		if err != nil {
			return nil, err
		}
		return c.order(ctx, devs, in.wayOptions.add(in.nodeOptions.body(in.Action)), in.Wait)
	}
	if in.Outlet != "" {
		return nil, wrong("outlet", "One outlet is of one PDU: give that PDU in devices.")
	}
	r, err := c.rack(ctx, "rack", in.Rack)
	if err != nil {
		return nil, err
	}
	devs, err := every[device](ctx, c, "/devices", query("rack", num(r.ID)), 5000)
	if err != nil {
		return nil, err
	}
	// A planned device is not there yet, and one without a BMC has nothing to ask; through outlets,
	// a PDU is not switched by the outlets of another.
	outlets := in.Via == "outlets"
	devs = slices.DeleteFunc(devs, func(d device) bool {
		return d.Status == "planned" || (outlets && d.Kind == "pdu") || (!outlets && (d.BMCAddress == nil || *d.BMCAddress == ""))
	})
	if len(devs) == 0 && outlets {
		return nil, wrong("rack", "No device in "+r.Name+" is there to switch.")
	}
	if len(devs) == 0 {
		return nil, wrong("rack", "No device in "+r.Name+" has a BMC.")
	}
	return c.order(ctx, devs, in.wayOptions.add(in.nodeOptions.body(in.Action)), in.Wait)
}

// order gives an order to devices and waits for how it went.
func (c *call) order(ctx context.Context, devs []device, body map[string]any, w Wait) (any, error) {
	ids := make([]int64, len(devs))
	for i, d := range devs {
		ids[i] = d.ID
	}
	body["device_ids"] = ids
	var started struct {
		JobID int64 `json:"job_id"`
	}
	if err := c.post(ctx, "/power", body, &started); err != nil {
		return nil, err
	}
	j, err := c.wait(ctx, started.JobID, w)
	if err != nil {
		return nil, err
	}
	return c.jobAnswer(ctx, j)
}

type setBootInput struct {
	Devices []string `json:"devices" minItems:"1" maxItems:"1000" doc:"The devices, by name or id."`
	Boot    string   `json:"boot_device" enum:"none,network,disk,cd,bios" doc:"What to start from; none takes an earlier choice away, and cd is an optical drive or the BMC's virtual media."`
	Always  bool     `json:"always,omitempty" doc:"At every start from now on, not only the next."`
	Wait
}

func setBootDevice(ctx context.Context, c *call, in *setBootInput) (any, error) {
	devs, err := c.devices(ctx, "devices", in.Devices)
	if err != nil {
		return nil, err
	}
	return c.order(ctx, devs, map[string]any{"action": "boot", "boot_device": in.Boot, "boot_always": in.Always}, in.Wait)
}

type setIdentifyInput struct {
	Devices []string `json:"devices" minItems:"1" maxItems:"1000" doc:"The devices, by name or id."`
	On      bool     `json:"on" doc:"true switches the light on, false off."`
	Wait
}

func setIdentifyLight(ctx context.Context, c *call, in *setIdentifyInput) (any, error) {
	devs, err := c.devices(ctx, "devices", in.Devices)
	if err != nil {
		return nil, err
	}
	action := "identify_off"
	if in.On {
		action = "identify_on"
	}
	return c.order(ctx, devs, map[string]any{"action": action}, in.Wait)
}
