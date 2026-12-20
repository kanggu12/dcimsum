package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// placeTools look at racks and what is in them, and change racks.
func placeTools() []*tool {
	return []*tool{
		define("list_racks", "List racks",
			"Lists racks with how full they are, their power and weight against their limits, their warmest inlet and how their devices are.",
			reads, viewer, listRacks),
		define("get_rack", "Get a rack",
			"Shows one rack with its devices from the top down, its free units and the links that lead out of it.",
			reads, viewer, getRack),
		define("find_free_space", "Find free space",
			"Finds racks with room for a device of a given height, with the units it fits at, and the power and weight left of their limits.",
			reads, viewer, findFreeSpace),
		define("add_racks", "Add racks",
			"Adds racks to a room, each at the nearest free place beside its last rack, all of them or none. Sizes left out are the last rack's.",
			0, operator, addRacks),
		define("update_racks", "Change racks",
			"Changes racks one after another; what is left out stays. The name, the room's place and the like are changed on one rack at a time.",
			repeats, operator, updateRacks),
	}
}

type listRacksInput struct {
	Query string `json:"query,omitempty" maxLength:"200" doc:"Words in the rack's name, row, notes or tags, or its room's name."`
	Room  string `json:"room,omitempty" doc:"Room, by name, SITE/ROOM or id."`
	Sort  string `json:"sort,omitempty" enum:"place,power,weight,inlet,used,free" default:"place" doc:"place is by room and name; the others put the most first."`
	Pages
}

// rackRow is a rack in an answer.
type rackRow struct {
	ID      int64  `json:"id"`
	Rack    string `json:"rack"`
	Room    string `json:"room"`
	Row     string `json:"row"`
	Status  string `json:"status"`
	HeightU int64  `json:"height_u"`
	UsedU   int64  `json:"used_u"`
	Devices int64  `json:"devices"`
	PowerW  any    `json:"power_w"`
	BudgetW *int64 `json:"power_budget_w"`
	// WeightKG is of the devices whose weight is recorded; Unweighed counts the others.
	WeightKG  *float64 `json:"weight_kg"`
	MaxKG     *float64 `json:"max_weight_kg"`
	Unweighed int64    `json:"devices_without_weight,omitempty"`
	InletC    any      `json:"inlet_max_c"`
	Health    string   `json:"worst_health"`
	Critical  int64    `json:"critical,omitempty"`
	Warning   int64    `json:"warning,omitempty"`
	Failing   int64    `json:"failing,omitempty"`
	// Drift is how many of its devices' records disagree with what collection saw.
	Drift       int64    `json:"drift,omitempty"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
}

func rackRows(racks []rack) []rackRow {
	out := make([]rackRow, len(racks))
	for i, r := range racks {
		out[i] = rackRow{ID: r.ID, Rack: r.Name, Room: r.RoomName, Row: r.RowLabel, Status: r.Status, HeightU: r.HeightU, UsedU: r.UsedU,
			Devices: r.Devices, BudgetW: r.PowerBudgetW, WeightKG: r.WeightKG, MaxKG: r.MaxWeightKG, Unweighed: r.Unweighed, Health: r.WorstHealth, Description: r.Description, Tags: r.Tags}
		if s := r.Stats; s != nil {
			out[i].PowerW, out[i].InletC = rounded(s.PowerW), rounded(s.InletMaxC)
			out[i].Critical, out[i].Warning, out[i].Failing, out[i].Drift = s.Critical, s.Warning, s.Failing, s.Drift
		}
	}
	return out
}

func listRacks(ctx context.Context, c *call, in *listRacksInput) (any, error) {
	at := Scope{Room: in.Room}
	_, _, room, err := at.ids(ctx, c)
	if err != nil {
		return nil, err
	}
	all, err := c.racks(ctx, query("q", in.Query, "room_id", num(room), "stats", "true"))
	if err != nil {
		return nil, err
	}
	by := map[string]func(*rack) float64{
		"power":  func(r *rack) float64 { return orZero(r.Stats.PowerW) },
		"weight": func(r *rack) float64 { return orZero(r.WeightKG) },
		"inlet":  func(r *rack) float64 { return orZero(r.Stats.InletMaxC) },
		"used":   func(r *rack) float64 { return float64(r.UsedU) },
		"free":   func(r *rack) float64 { return float64(r.HeightU - r.UsedU) },
	}[in.Sort]
	if by != nil {
		slices.SortStableFunc(all, func(a, b rack) int { return cmp.Compare(by(&b), by(&a)) })
	}
	return &list{total: int64(len(all)), rows: rows(rackRows(cutTo(&in.Pages, all))), offset: in.Offset, narrow: "limit, room and query"}, nil
}

// orZero is a number, and 0 for none.
func orZero(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

// The faces of a unit that are taken, as bits.
const (
	frontFace = 1 << iota
	rearFace
	bothFaces = frontFace | rearFace
)

// faces are the faces a device takes its units on.
func faces(face string, fullDepth bool) int {
	switch {
	case fullDepth:
		return bothFaces
	case face == "rear":
		return rearFace
	}
	return frontFace
}

// taken is what is taken of each unit of a rack; the first is unit 1. A unit that devices share
// side by side counts as taken, as a device as wide as the rack does not go in.
func taken(height int64, in []device) []int {
	units := make([]int, height)
	for _, d := range in {
		if d.PositionU == nil {
			continue
		}
		for u := *d.PositionU; u < *d.PositionU+d.HeightU; u++ {
			if u >= 1 && u <= height {
				units[u-1] |= faces(d.Face, d.FullDepth)
			}
		}
	}
	return units
}

// runs are the stretches of units free on the faces asked for, as first and last unit.
func runs(units []int, need int) [][2]int64 {
	var out [][2]int64
	for i, t := range units {
		u := int64(i) + 1
		switch {
		case t&need != 0:
		case len(out) > 0 && out[len(out)-1][1] == u-1:
			out[len(out)-1][1] = u
		default:
			out = append(out, [2]int64{u, u})
		}
	}
	return out
}

// spelled writes stretches of units: 1-4, 9.
func spelled(all [][2]int64) []string {
	out := make([]string, len(all))
	for i, r := range all {
		out[i] = num(r[0])
		if r[1] > r[0] {
			out[i] += "-" + num(r[1])
		}
	}
	return out
}

type getRackInput struct {
	Rack string `json:"rack" doc:"The rack, by name, ROOM/RACK or id."`
}

func getRack(ctx context.Context, c *call, in *getRackInput) (any, error) {
	r, err := c.rack(ctx, "rack", in.Rack)
	if err != nil {
		return nil, err
	}
	var record json.RawMessage
	if err := c.get(ctx, byID("/racks", r.ID), nil, &record); err != nil {
		return nil, err
	}
	devs, err := every[device](ctx, c, "/devices", query("rack", num(r.ID)), 5000)
	if err != nil {
		return nil, err
	}
	// From the top down, as one stands before it; those beside the units come last.
	slices.SortStableFunc(devs, func(a, b device) int {
		at := func(d *device) int64 {
			if d.PositionU == nil {
				return 0
			}
			return *d.PositionU
		}
		return cmp.Or(cmp.Compare(at(&b), at(&a)), cmp.Compare(a.Face, b.Face), cmp.Compare(a.Bay, b.Bay))
	})
	var links paged[json.RawMessage]
	if err := c.get(ctx, byID("/racks", r.ID, "/uplinks"), nil, &links); err != nil {
		return nil, err
	}
	type place struct {
		Units string `json:"units"`
		Face  string `json:"face,omitempty"`
		Bay   string `json:"bay,omitempty"`
		deviceInRack
	}
	places := make([]place, len(devs))
	power := 0.0
	for i, d := range devs {
		p := place{deviceInRack: inRack(&d)}
		if d.PositionU != nil && d.HeightU > 0 {
			p.Units = spelled([][2]int64{{*d.PositionU, *d.PositionU + d.HeightU - 1}})[0]
		}
		// A device that fills its units is on both faces and needs no word for it.
		if !d.FullDepth {
			p.Face = d.Face
		}
		if d.Bays > 1 {
			p.Bay = num(d.Bay) + "/" + num(d.Bays)
		}
		places[i], power = p, power+orZero(d.Observed.PowerWatts)
	}
	units := taken(r.HeightU, devs)
	head := []any{"rack", record, "power_w", rounded(&power), "free_units", spelled(runs(units, bothFaces))}
	// Where one face alone is free a shallow device still goes in.
	for _, only := range []struct {
		name string
		need int
	}{{"free_front_only", frontFace}, {"free_rear_only", rearFace}} {
		half := slices.Clone(units)
		for i, t := range half {
			if t == 0 {
				half[i] = bothFaces
			}
		}
		if free := runs(half, only.need); len(free) > 0 {
			head = append(head, only.name, spelled(free))
		}
	}
	head = append(head, "uplinks", links.Items)
	return &list{head: head, total: int64(len(devs)), rows: rows(places)}, nil
}

// deviceInRack is a device in the answer about its rack, which says the place apart.
type deviceInRack struct {
	ID     int64    `json:"id"`
	Name   string   `json:"name"`
	Kind   string   `json:"kind"`
	Status string   `json:"status"`
	Model  string   `json:"model"`
	Health string   `json:"health"`
	Issues []string `json:"issues"`
	Power  string   `json:"power"`
	PowerW *float64 `json:"power_w"`
}

func inRack(d *device) deviceInRack {
	r := deviceRows([]device{*d})[0]
	return deviceInRack{r.ID, r.Name, r.Kind, r.Status, r.Model, r.Health, r.Issues, r.Power, r.PowerW}
}

type freeSpaceInput struct {
	HeightU  int64   `json:"height_u" minimum:"1" maximum:"100" doc:"How many units high the device is."`
	Count    int64   `json:"count,omitempty" minimum:"1" maximum:"100" default:"1" doc:"How many such devices one rack has to take."`
	Room     string  `json:"room,omitempty" doc:"Room, by name, SITE/ROOM or id."`
	Shallow  bool    `json:"shallow,omitempty" doc:"The device takes one face of its units alone, so it goes behind another shallow one."`
	Face     string  `json:"face,omitempty" enum:"front,rear" default:"front" doc:"The face a shallow device is mounted on."`
	PowerW   int64   `json:"power_w,omitempty" minimum:"1" doc:"What each device draws: only racks whose budget has that much left. Racks without a budget are left out."`
	WeightKG float64 `json:"weight_kg,omitempty" exclusiveMinimum:"0" doc:"What each device weighs, in kilograms: only racks that can still hold that much. Racks without a weight limit are left out."`
	Pages
}

func findFreeSpace(ctx context.Context, c *call, in *freeSpaceInput) (any, error) {
	at := Scope{Room: in.Room}
	_, _, room, err := at.ids(ctx, c)
	if err != nil {
		return nil, err
	}
	racks, err := c.racks(ctx, query("room_id", num(room), "stats", "true"))
	if err != nil {
		return nil, err
	}
	devs, err := every[device](ctx, c, "/devices", query("room", num(room), "mounted", "true"), 5000)
	if err != nil {
		return nil, err
	}
	in.Count = max(in.Count, 1)
	inside := map[int64][]device{}
	for _, d := range devs {
		if d.RackID != nil {
			inside[*d.RackID] = append(inside[*d.RackID], d)
		}
	}
	type row struct {
		ID     int64  `json:"id"`
		Rack   string `json:"rack"`
		Room   string `json:"room"`
		Status string `json:"status"`
		// FitsAt are the lowest units to give as position_u, one for each device asked for.
		FitsAt     []int64  `json:"fits_at"`
		Fits       int64    `json:"fits"`
		FreeUnits  []string `json:"free_units"`
		PowerLeftW *float64 `json:"power_left_w"`
		// WeightLeftKG is more than there is by what the devices without a weight have.
		WeightLeftKG *float64 `json:"weight_left_kg"`
		Unweighed    int64    `json:"devices_without_weight,omitempty"`
	}
	var found []row
	for _, r := range racks {
		free := runs(taken(r.HeightU, inside[r.ID]), faces(in.Face, !in.Shallow))
		var at []int64
		for _, run := range free {
			for u := run[0]; u+in.HeightU-1 <= run[1]; u += in.HeightU {
				at = append(at, u)
			}
		}
		if int64(len(at)) < in.Count {
			continue
		}
		var left *float64
		if r.PowerBudgetW != nil {
			w := float64(*r.PowerBudgetW) - orZero(r.Stats.PowerW)
			left = &w
		}
		if in.PowerW > 0 && (left == nil || *left < float64(in.PowerW*in.Count)) {
			continue
		}
		var holds *float64
		if r.MaxWeightKG != nil {
			w := *r.MaxWeightKG - orZero(r.WeightKG)
			holds = rounded(&w)
		}
		if in.WeightKG > 0 && (holds == nil || *holds < in.WeightKG*float64(in.Count)) {
			continue
		}
		found = append(found, row{r.ID, r.Name, r.RoomName, r.Status, at[:in.Count], int64(len(at)), spelled(free), rounded(left), holds, r.Unweighed})
	}
	return &list{total: int64(len(found)), rows: rows(cutTo(&in.Pages, found)), offset: in.Offset, narrow: "limit and room"}, nil
}

type addRacksInput struct {
	Room    string   `json:"room" doc:"The room, by name, SITE/ROOM or id."`
	Names   []string `json:"names" minItems:"1" maxItems:"200" doc:"The racks' names."`
	HeightU int64    `json:"height_u,omitempty" minimum:"1" maximum:"100"`
	WidthMM int64    `json:"width_mm,omitempty" minimum:"1"`
	DepthMM int64    `json:"depth_mm,omitempty" minimum:"1"`
	Status  string   `json:"status,omitempty" enum:"active,planned,staged,offline,decommissioning,failed"`
}

func addRacks(ctx context.Context, c *call, in *addRacksInput) (any, error) {
	r, err := c.room(ctx, "room", in.Room)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"names": in.Names}
	for name, v := range map[string]int64{"height_u": in.HeightU, "width_mm": in.WidthMM, "depth_mm": in.DepthMM} {
		if v > 0 {
			body[name] = v
		}
	}
	if in.Status != "" {
		body["status"] = in.Status
	}
	var page paged[rack]
	if err := c.post(ctx, byID("/rooms", r.ID, "/racks"), body, &page); err != nil {
		return nil, err
	}
	return &list{head: []any{"added", len(page.Items)}, total: -1, rows: rows(rackRows(page.Items))}, nil
}

type updateRacksInput struct {
	Racks       []string `json:"racks" minItems:"1" maxItems:"500" doc:"The racks, by name, ROOM/RACK or id."`
	Name        *string  `json:"name,omitempty" minLength:"1" doc:"A new name, for one rack."`
	Room        *string  `json:"room,omitempty" doc:"The room it moves to, by name, SITE/ROOM or id."`
	Row         *string  `json:"row,omitempty" doc:"The label of its row."`
	Status      *string  `json:"status,omitempty" enum:"active,planned,staged,offline,decommissioning,failed"`
	HeightU     *int64   `json:"height_u,omitempty" minimum:"1" maximum:"100"`
	BudgetW     *int64   `json:"power_budget_w,omitempty" minimum:"0" doc:"The power it may draw, in watts; 0 for none on record."`
	MaxKG       *float64 `json:"max_weight_kg,omitempty" minimum:"0" doc:"What its devices may weigh together, in kilograms; 0 for no limit on record."`
	Description *string  `json:"description,omitempty"`
	TagsAdd     []string `json:"tags_add,omitempty"`
	TagsOff     []string `json:"tags_remove,omitempty"`
}

func updateRacks(ctx context.Context, c *call, in *updateRacksInput) (any, error) {
	set := map[string]any{}
	for name, v := range map[string]*string{"name": in.Name, "row_label": in.Row, "status": in.Status, "description": in.Description} {
		if v != nil {
			set[name] = *v
		}
	}
	if in.HeightU != nil {
		set["height_u"] = *in.HeightU
	}
	if in.BudgetW != nil {
		set["power_budget_w"] = *in.BudgetW
		if *in.BudgetW == 0 {
			set["power_budget_w"] = nil
		}
	}
	if in.MaxKG != nil {
		set["max_weight_kg"] = *in.MaxKG
		if *in.MaxKG == 0 {
			set["max_weight_kg"] = nil
		}
	}
	if in.Room != nil {
		r, err := c.room(ctx, "room", *in.Room)
		if err != nil {
			return nil, err
		}
		set["room_id"] = r.ID
	}
	if len(set) == 0 && len(in.TagsAdd) == 0 && len(in.TagsOff) == 0 {
		return nil, wrong("", "Nothing to change was given.")
	}
	if in.Name != nil && len(in.Racks) > 1 {
		return nil, wrong("name", "A name is given to one rack at a time.")
	}
	all, err := c.racks(ctx, nil)
	if err != nil {
		return nil, err
	}
	// All names are looked up before anything changes, so that a wrong one changes nothing.
	var targets []*rack
	for _, name := range in.Racks {
		r, err := rackOf("racks", name, all)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(targets, func(t *rack) bool { return t.ID == r.ID }) {
			targets = append(targets, r)
		}
	}
	var changed []rack
	for _, r := range targets {
		var after rack
		err := c.replace(ctx, byID("/racks", r.ID), "RackInput", func(record map[string]any) {
			maps.Copy(record, set)
			record["tags"] = retagged(record["tags"], in.TagsAdd, in.TagsOff)
		}, &after)
		if err != nil {
			return nil, partly(err, r.Name, "changed", names(changed, func(r rack) string { return r.Name }))
		}
		changed = append(changed, after)
	}
	return &list{head: []any{"changed", len(changed)}, total: -1, rows: rows(rackRows(changed))}, nil
}

// names are the names of some things.
func names[T any](items []T, name func(T) string) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = name(it)
	}
	return out
}

// partly says of a refusal in the middle of several changes at which one it came and which were
// made before it.
func partly(err error, at, what string, done []string) error {
	e, ok := err.(*apiError)
	if !ok {
		return err
	}
	out := *e
	out.Detail = at + ": " + e.Detail
	if len(done) > 0 {
		out.Detail += " Before it, " + strconv.Itoa(len(done)) + " were " + what + ": " + strings.Join(done, ", ") + "."
	}
	return &out
}
