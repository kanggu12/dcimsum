package mcp

import (
	"cmp"
	"context"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// chainTools look at the chain of power above the PDUs: what each part carries, where a device's
// power comes from, and what a failure of one part does. A room's chain is made in one go; its parts
// are changed one at a time with api_call, as the Power page does it.
func chainTools() []*tool {
	return []*tool{
		define("get_power_chain", "Get the power chain",
			"Shows the sources, panels, circuits and PDUs, each under the part that feeds it, with what it carries against its rating and the most it would carry when another part fails; and what each rack has left of its power budget.",
			reads, viewer, getPowerChain),
		define("what_if_power_fails", "What if a power part fails",
			"Says what happens when one source, panel, circuit or PDU fails: the devices that go dark, those down to one feed, the racks they are in, and the load that moves onto the parts left, against their ratings.",
			reads, viewer, whatIfPowerFails),
		define("get_power_feeds", "Get where a device's power comes from",
			"Follows each power cable of a device to its PDU and outlet, circuit, panel and source, and names the part all of its power cables come through, when there is one.",
			reads, viewer, getPowerFeeds),
		define("get_plant", "Get the UPSes, cooling units and room sensors",
			"Lists the UPSes, cooling units and room sensors with what each says over SNMP while it answers: a UPS on its battery, its charge and the minutes left; the air a cooling unit gives and takes back, its fans, a leak and its alarms; temperature, humidity, water, smoke and doors; with the power sources and plan objects each stands for.",
			reads, viewer, getPlant),
		define("build_power_chain", "Make a room's power chain",
			"Makes the power chain of a room in one go, all of it or none: the sources and panels that are not there yet, and for every rack a circuit of each side with a PDU on it. PDUs of the racks that are plugged in nowhere are used before new ones are made, and what feeds a rack already stays, so it can be run again when racks have come. With dry_run it says what would be made and changes nothing.",
			repeats, operator, buildPowerChain),
	}
}

type buildPowerChainInput struct {
	Room    string           `json:"room" doc:"The room, by name, SITE/ROOM or id."`
	Racks   []string         `json:"racks,omitempty" nullable:"false" minItems:"1" maxItems:"200" doc:"Only these racks of it, by name or id; all of them when left out."`
	Sides   []buildPowerSide `json:"sides" minItems:"1" maxItems:"4" doc:"The ways that power comes to a rack; two for racks with two feeds."`
	Volts   int64            `json:"volts" minimum:"1" maximum:"1000" doc:"The voltage of the circuits, between two phases when they have three."`
	Amps    int64            `json:"amps" minimum:"1" maximum:"1000" doc:"What the breaker of each circuit allows."`
	Phases  int64            `json:"phases,omitempty" enum:"1,3" doc:"1 when left out."`
	Outlets int64            `json:"outlets,omitempty" minimum:"1" maximum:"200" doc:"How many outlets each new PDU has."`
	NoPDUs  bool             `json:"no_pdus,omitempty" doc:"Make no new PDUs."`
	DryRun  bool             `json:"dry_run,omitempty" doc:"Change nothing, and say what would be made."`
}

type buildPowerSide struct {
	Side   string `json:"side" maxLength:"8" doc:"The word for it, such as A."`
	Source string `json:"source,omitempty" maxLength:"100" doc:"The name of its UPS or other source; UPS and the side when left out, as UPS-A."`
	Kind   string `json:"kind,omitempty" enum:"ups,utility" doc:"Of a source that is made; ups when left out."`
	RatedW int64  `json:"rated_w,omitempty" minimum:"1" doc:"Of a source that is made: what it can give, in watts."`
	Panel  string `json:"panel,omitempty" maxLength:"100" doc:"The name of its panel; PDP and the side when left out, as PDP-A."`
}

func buildPowerChain(ctx context.Context, c *call, in *buildPowerChainInput) (any, error) {
	at := Scope{Room: in.Room}
	_, _, room, err := at.ids(ctx, c)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"room_id": room, "volts": in.Volts, "amps": in.Amps, "no_pdus": in.NoPDUs, "dry_run": in.DryRun}
	if in.Phases != 0 {
		body["phases"] = in.Phases
	}
	if in.Outlets != 0 {
		body["outlets"] = in.Outlets
	}
	if in.Racks != nil {
		// Of the room alone: a rack of the same name in another room is not the one that is meant.
		all, err := c.racks(ctx, query("room_id", num(room)))
		if err != nil {
			return nil, err
		}
		ids := make([]int64, len(in.Racks))
		for i, name := range in.Racks {
			r, err := rackOf("racks", name, all)
			if err != nil {
				return nil, err
			}
			ids[i] = r.ID
		}
		body["rack_ids"] = ids
	}
	sides := make([]map[string]any, len(in.Sides))
	for i, s := range in.Sides {
		row := map[string]any{"side": s.Side, "source": cmp.Or(s.Source, "UPS-"+s.Side), "panel": cmp.Or(s.Panel, "PDP-"+s.Side)}
		if s.Kind != "" {
			row["source_kind"] = s.Kind
		}
		if s.RatedW != 0 {
			row["rated_w"] = s.RatedW
		}
		sides[i] = row
	}
	body["sides"] = sides
	var v model.PowerBuilt
	if err := c.post(ctx, "/power/build", body, &v); err != nil {
		return nil, err
	}
	sources, panels := make([]string, len(v.Sources)), make([]string, len(v.Panels))
	for i, s := range v.Sources {
		sources[i] = s.Name
	}
	for i, p := range v.Panels {
		panels[i] = p.Name
	}
	racks := make([]map[string]any, len(v.Racks))
	for i, r := range v.Racks {
		feeds := make([]map[string]any, len(r.Feeds))
		for k, f := range r.Feeds {
			row := map[string]any{"side": f.Side, "new": f.NewCircuit}
			if f.Circuit != nil {
				row["circuit"] = f.Circuit.Name
			}
			if f.PDU != nil {
				row["pdu"], row["new_pdu"] = f.PDU.Name, f.NewPDU
			}
			feeds[k] = row
		}
		racks[i] = map[string]any{"rack": r.RackName, "feeds": feeds}
	}
	return map[string]any{"dry_run": in.DryRun, "made": map[string]any{"sources": sources, "panels": panels, "circuits": v.Circuits, "pdus": v.PDUs}, "pdus_plugged_in": v.Plugged, "racks": racks}, nil
}

type getPlantInput struct {
	Room string `json:"room,omitempty" doc:"Only those in this room, by name, SITE/ROOM or id: in its racks, or standing for an object on its plan."`
}

func getPlant(ctx context.Context, c *call, in *getPlantInput) (any, error) {
	at := Scope{Room: in.Room}
	_, _, room, err := at.ids(ctx, c)
	if err != nil {
		return nil, err
	}
	var v model.PlantList
	if err := c.get(ctx, "/plant", query("room_id", num(room)), &v); err != nil {
		return nil, err
	}
	out := make([]map[string]any, len(v.Items))
	for i, u := range v.Items {
		sources := make([]string, len(u.Sources))
		for k, s := range u.Sources {
			sources[k] = s.Name
		}
		row := map[string]any{"device": u.Name, "kind": u.Kind, "health": u.Health, "power_sources": sources, "plan_objects": len(u.Objects)}
		switch {
		case u.UPS != nil && u.UPS.At != nil:
			row["ups"] = upsRow{Device: u.Name, Status: u.UPS.Status, OnBattery: u.UPS.OnBattery, ChargePct: rounded(u.UPS.ChargePct), MinutesLeft: rounded(u.UPS.MinutesLeft), LoadPct: rounded(u.UPS.LoadPct)}
		case u.Cooling != nil && u.Cooling.At != nil:
			k := u.Cooling
			row["cooling"] = map[string]any{"mode": k.Mode, "supply_c": rounded(k.SupplyC), "return_c": rounded(k.ReturnC), "inlet_c": rounded(k.InletC), "fan_pct": rounded(k.FanPct),
				"output_w": rounded(k.OutputW), "leak": k.Leak, "alarms": k.Alarms}
		case len(u.Sensors) > 0:
		default:
			// What it said before it went silent is not how it is doing now.
			row["answering"] = false
		}
		if len(u.Sensors) > 0 {
			row["sensors"] = readingRows(u.Sensors)
		}
		out[i] = row
	}
	return map[string]any{"units": out}, nil
}

// readingRows are the readings of sensors of the room, short.
func readingRows(list []model.RoomReading) []map[string]any {
	out := make([]map[string]any, len(list))
	for i, r := range list {
		out[i] = map[string]any{"name": r.Name, "kind": r.Kind, "status": r.Status}
		if r.Value != nil {
			out[i]["value"], out[i]["unit"] = rounded(r.Value), r.Unit
		} else {
			out[i]["state"] = r.State
		}
	}
	return out
}

type getPowerChainInput struct {
	Room string `json:"room,omitempty" doc:"Only the panels in this room and the PDUs in its racks, by name, SITE/ROOM or id."`
	Rack string `json:"rack,omitempty" doc:"Only the PDUs in this rack and what is above them, by name, ROOM/RACK or id."`
}

// chainRow is a part of the chain in an answer, with the names of what is above it.
type chainRow struct {
	Level    string  `json:"level"`
	Name     string  `json:"name"`
	Under    string  `json:"under,omitempty"`
	Side     string  `json:"side,omitempty"`
	Rack     string  `json:"rack,omitempty"`
	LoadW    any     `json:"load_w"`
	Measured bool    `json:"measured,omitempty"`
	RatedW   any     `json:"rated_w"`
	UsePct   any     `json:"use_pct"`
	WorstW   any     `json:"worst_w,omitempty"`
	WorstIf  string  `json:"worst_if,omitempty"`
	Over     bool    `json:"over_if_another_fails,omitempty"`
	Devices  int64   `json:"devices"`
	Read     int64   `json:"devices_read"`
	UPS      *upsRow `json:"ups,omitempty"`
}

// upsRow is what the UPS of a source says.
type upsRow struct {
	Device      string `json:"device"`
	Status      string `json:"status,omitempty"`
	OnBattery   *bool  `json:"on_battery"`
	ChargePct   any    `json:"charge_pct"`
	MinutesLeft any    `json:"minutes_left"`
	LoadPct     any    `json:"load_pct"`
}

func getPowerChain(ctx context.Context, c *call, in *getPowerChainInput) (any, error) {
	at := Scope{Room: in.Room, Rack: in.Rack}
	_, rack, room, err := at.ids(ctx, c)
	if err != nil {
		return nil, err
	}
	var v model.PowerChain
	if err := c.get(ctx, "/power", query("room_id", num(room), "rack_id", num(rack)), &v); err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, n := range v.Nodes {
		names[n.Level+strconv.FormatInt(n.ID, 10)] = n.Name
	}
	above := map[string]string{"panel": "source", "circuit": "panel", "pdu": "circuit"}
	parts := make([]chainRow, len(v.Nodes))
	for i, n := range v.Nodes {
		r := chainRow{Level: n.Level, Name: n.Name, Side: n.Side, Rack: n.RackName, Measured: n.Measured,
			RatedW: rounded(n.RatedW), Devices: n.Devices, Read: n.Read, WorstW: rounded(n.WorstW)}
		if n.ParentID != nil {
			r.Under = names[above[n.Level]+strconv.FormatInt(*n.ParentID, 10)]
		}
		// Left out while nothing was read: a load of 0 would say that it is there and idle.
		if n.Known {
			r.LoadW = rounded(&n.LoadW)
		}
		if n.RatedW != nil && *n.RatedW > 0 {
			if n.Known {
				pct := n.LoadW / *n.RatedW * 100
				r.UsePct = rounded(&pct)
			}
			r.Over = n.WorstW != nil && *n.WorstW > *n.RatedW
		}
		if n.WorstIf != nil {
			r.WorstIf = n.WorstIf.Level + " " + n.WorstIf.Name
		}
		if u := n.UPS; u != nil {
			r.UPS = &upsRow{Device: u.DeviceName, Status: u.Status, OnBattery: u.OnBattery, ChargePct: rounded(u.ChargePct),
				MinutesLeft: rounded(u.MinutesLeft), LoadPct: rounded(u.LoadPct)}
		}
		parts[i] = r
	}
	racks := make([]map[string]any, len(v.Racks))
	for i, r := range v.Racks {
		racks[i] = map[string]any{"rack": r.RackName, "room": r.RoomName, "budget_w": rounded(r.BudgetW), "load_w": rounded(r.LoadW),
			"devices_read": r.Read, "left_w": rounded(r.LeftW)}
	}
	return map[string]any{"parts": parts, "racks": racks, "devices_on_one_part": v.OneSource, "pdus_on_no_circuit": v.Unplugged}, nil
}

type whatIfInput struct {
	Level string `json:"level" enum:"source,panel,circuit,pdu" doc:"What kind of part fails."`
	Name  string `json:"name" doc:"Its name, or its id. A panel may be ROOM/PANEL and a circuit PANEL/CIRCUIT where the name alone is not enough; a PDU is its device's name."`
}

func whatIfPowerFails(ctx context.Context, c *call, in *whatIfInput) (any, error) {
	id, err := c.chainPart(ctx, in.Level, in.Name)
	if err != nil {
		return nil, err
	}
	var v model.PowerFailure
	if err := c.get(ctx, "/power/failure", query("level", in.Level, "id", num(id)), &v); err != nil {
		return nil, err
	}
	devices := func(list []model.PowerDevice) []map[string]any {
		out := make([]map[string]any, len(list))
		for i, d := range list {
			out[i] = map[string]any{"device": d.Name, "kind": d.Kind, "rack": d.RackName, "power_w": rounded(d.PowerW), "cords": d.Cords, "cords_left": d.Left}
			// A power supply that gives nothing is why a device with a cable elsewhere goes dark.
			if len(d.SuppliesOut) > 0 {
				out[i]["power_supplies_out"] = d.SuppliesOut
			}
		}
		return out
	}
	loads := make([]map[string]any, len(v.Loads))
	for i, l := range v.Loads {
		row := map[string]any{"level": l.Level, "name": l.Name, "before_w": rounded(&l.BeforeW), "after_w": rounded(&l.AfterW), "rated_w": rounded(l.RatedW)}
		if l.RatedW != nil && *l.RatedW > 0 {
			pct := l.AfterW / *l.RatedW * 100
			row["use_after_pct"], row["over"] = rounded(&pct), l.AfterW > *l.RatedW
		}
		loads[i] = row
	}
	racks := make([]map[string]any, len(v.Racks))
	for i, r := range v.Racks {
		racks[i] = map[string]any{"rack": r.RackName, "dark": r.Dark, "one_way": r.OneWay}
	}
	return map[string]any{"failed": in.Level + " " + v.Failed.Name, "dark": devices(v.Dark), "left_on_one_way": devices(v.OneWay), "racks": racks, "loads": loads}, nil
}

// chainPart finds a part of the chain by its name or id; a PDU is found as a device.
func (c *call) chainPart(ctx context.Context, level, name string) (int64, error) {
	if level == "pdu" {
		d, err := c.device(ctx, "name", name)
		if err != nil {
			return 0, err
		}
		return d.ID, nil
	}
	path := map[string]string{"source": "/power/sources", "panel": "/power/panels", "circuit": "/power/circuits"}[level]
	var page paged[struct {
		ID         int64  `json:"id"`
		Name       string `json:"name"`
		RoomName   string `json:"room_name"`
		PanelName  string `json:"panel_name"`
		SourceName string `json:"source_name"`
	}]
	if err := c.get(ctx, path, nil, &page); err != nil {
		return 0, err
	}
	var found []int64
	var names []string
	for _, p := range page.Items {
		full := p.Name
		switch level {
		case "panel":
			full = p.RoomName + "/" + p.Name
		case "circuit":
			full = p.PanelName + "/" + p.Name
		}
		if strconv.FormatInt(p.ID, 10) == name || strings.EqualFold(p.Name, name) || strings.EqualFold(full, name) {
			found = append(found, p.ID)
			names = append(names, full)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return 0, wrong("name", "There is no "+level+" of this name.")
	}
	return 0, wrong("name", "More than one "+level+" has this name: give one of "+strings.Join(names, ", ")+".")
}

type getPowerFeedsInput struct {
	Device string `json:"device" doc:"The device, by name or id."`
}

func getPowerFeeds(ctx context.Context, c *call, in *getPowerFeedsInput) (any, error) {
	d, err := c.device(ctx, "device", in.Device)
	if err != nil {
		return nil, err
	}
	var v model.DeviceFeeds
	if err := c.get(ctx, byID("/devices", d.ID, "/feeds"), nil, &v); err != nil {
		return nil, err
	}
	name := func(r *model.PowerRef) string {
		if r == nil {
			return ""
		}
		return r.Name
	}
	cords := make([]map[string]any, len(v.Cords))
	for i, k := range v.Cords {
		cords[i] = map[string]any{"port": k.Port, "pdu": name(k.PDU), "outlet": k.Outlet, "circuit": name(k.Circuit), "panel": name(k.Panel),
			"source": name(k.Source), "side": k.Side}
		if k.SupplyOut != "" {
			cords[i]["power_supply_out"] = k.SupplyOut
		}
	}
	out := map[string]any{"device": d.Name, "cords": cords}
	if v.Shared != nil {
		out["all_through"] = v.Shared.Level + " " + v.Shared.Name
	}
	return out, nil
}
