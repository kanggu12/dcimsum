package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// The outlets of PDUs that "dcimsum power" switches instead of a BMC: those of the devices' power
// cables, or one outlet of a PDU.

// wayFlags are the flags of "dcimsum power" for how an order reaches the devices.
type wayFlags struct {
	outlets *bool
	outlet  *string
}

// addWayFlags declares them.
func addWayFlags(fs *flag.FlagSet) wayFlags {
	return wayFlags{
		outlets: fs.Bool("outlets", false, "on, force-off and force-restart: switch the PDU outlets that the devices' power cables go to, instead of their BMCs"),
		outlet:  fs.String("outlet", "", "on, force-off and force-restart: switch this one outlet of the PDU named, alone"),
	}
}

// outletOrders are the orders that outlets take.
var outletOrders = map[string]bool{"on": true, "force_off": true, "force_restart": true}

// add puts the way into the request of an order, or says why it does not go with it.
func (f wayFlags) add(b map[string]any, devs []mounted) error {
	if !*f.outlets && *f.outlet == "" {
		return nil
	}
	if *f.outlets && *f.outlet != "" {
		return errors.New("--outlets and --outlet do not go together: one is every outlet of the devices, the other one outlet of a PDU")
	}
	if action, _ := b["action"].(string); !outletOrders[action] {
		return errors.New("an outlet is switched on, off or off and on again: on, force-off or force-restart")
	}
	if *f.outlets {
		b["via"] = "outlets"
		return nil
	}
	if len(devs) != 1 {
		return errors.New("--outlet is an outlet of one PDU: name that PDU alone")
	}
	// The order is the PDU's, which is a node of no cluster: the device in the outlet would not be
	// drained.
	if b["drain"] == true || b["put_back"] == true {
		return errors.New("--outlet switches one outlet without taking any node out of work or putting one back: to drain a device first, name the device with --outlets")
	}
	b["via"], b["outlet"] = "outlet", strings.TrimSpace(*f.outlet)
	return nil
}

// powerOutlet is an outlet that a power cable of a device goes to.
type powerOutlet struct {
	DeviceID   int64  `json:"device_id"`
	DeviceName string `json:"device_name"`
	DevicePort string `json:"device_port"`
	PDUName    string `json:"pdu_name"`
	Outlet     string `json:"outlet"`
	State      string `json:"state"`
	Switchable bool   `json:"switchable"`
	Why        string `json:"why"`
}

// outlets says which outlets an order through them switches, before it is given; and what cannot be
// switched, and why.
func (c *apiClient) outlets(devs []mounted, stderr io.Writer) {
	ids := make([]int64, len(devs))
	for i, d := range devs {
		ids[i] = d.ID
	}
	var page struct {
		Items []powerOutlet `json:"items"`
	}
	if _, err := c.do(http.MethodPost, "/power/outlets", map[string]any{"device_ids": ids}, &page); err != nil {
		fmt.Fprintf(stderr, "Which outlets they are on is not known: %v\n", err)
		return
	}
	on := map[int64]bool{}
	for _, o := range page.Items {
		on[o.DeviceID] = true
		fmt.Fprintf(stderr, "%s %s is in %s outlet %s%s\n", visible(o.DeviceName), visible(o.DevicePort), visible(o.PDUName), visible(o.Outlet), outletWords(o))
	}
	for _, d := range devs {
		if !on[d.ID] {
			fmt.Fprintf(stderr, "%s has no power cable on record that goes to a PDU\n", visible(d.Name))
		}
	}
}

// outletWords is how an outlet is, after its name.
func outletWords(o powerOutlet) string {
	var says []string
	if o.State != "" {
		says = append(says, o.State)
	}
	if !o.Switchable {
		says = append(says, "cannot be switched: "+visible(o.Why))
	}
	if len(says) == 0 {
		return ""
	}
	return " (" + strings.Join(says, ", ") + ")"
}
