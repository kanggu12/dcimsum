package mcp

import (
	"cmp"
	"context"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// spaceTools find a place for new devices and reserve it.
func spaceTools() []*tool {
	return []*tool{
		define("find_free_space", "Find free space",
			"Finds racks that take new devices of a height, or of a model that others are recorded with, or devices on record, with the exact units they go into and what is left of the rack's units, power and weight after them, and whether its circuits hold when one side fails. Units that are reserved or that a work order will fill count as taken. The best rack is first; those that do not take them come with the reason.",
			reads, viewer, findFreeSpace),
		define("list_reservations", "List reservations",
			"Lists the units of racks that are reserved for something that is to come: what for and whom for, how many devices, until when. over is set on those whose day has passed; their units are still held.",
			reads, viewer, listReservations),
		define("reserve_units", "Reserve units",
			"Reserves units of racks for devices that are to come, in one place or several, all of them or none. Until then devices of others are refused there. add_devices and move_devices end it when the devices come.",
			0, operator, reserveUnits),
		define("update_reservation", "Change a reservation",
			"Changes a reservation: moves it to other units or another rack, gives it another day, or changes what it is for. What is left out stays.",
			repeats, operator, updateReservation),
		define("end_reservations", "Let reserved units go",
			"Ends reservations, all of them or none: anyone may put devices into their units then.",
			destroys, operator, endReservations),
	}
}

type freeSpaceInput struct {
	HeightU      int64    `json:"height_u,omitempty" minimum:"1" maximum:"100" doc:"How many units high each device is; as the model is, or 1, when left out."`
	Count        int64    `json:"count,omitempty" minimum:"1" maximum:"500" default:"1" doc:"How many such devices."`
	Model        string   `json:"model,omitempty" doc:"A model that devices are recorded with: what is left out is as those are, and power_w the most that one of them drew here in the last 30 days."`
	Manufacturer string   `json:"manufacturer,omitempty" doc:"The model's maker, where two have one of the name."`
	Devices      []string `json:"devices,omitempty" maxItems:"100" doc:"Devices on record to find a place for, by name or id, in place of count and height_u."`
	Room         string   `json:"room,omitempty" doc:"Room, by name, SITE/ROOM or id."`
	Spread       bool     `json:"spread,omitempty" doc:"Into as few racks as it takes, and not all into one: the racks in the answer take them together."`
	PerRack      int64    `json:"per_rack,omitempty" minimum:"1" maximum:"500" doc:"With spread: at most so many into one rack."`
	AnyRoom      bool     `json:"any_room,omitempty" doc:"With spread: the racks may be of several rooms."`
	Shallow      bool     `json:"shallow,omitempty" doc:"The device takes one face of its units alone, so it goes behind another shallow one."`
	Face         string   `json:"face,omitempty" enum:"front,rear" default:"front" doc:"The face a shallow device is mounted on."`
	Bays         int64    `json:"bays,omitempty" minimum:"1" maximum:"24" doc:"How many of them share their units side by side, as the nodes of a chassis do."`
	PowerW       float64  `json:"power_w,omitempty" minimum:"0" doc:"What each device draws: only racks whose budget and circuits have that much left."`
	WeightKG     float64  `json:"weight_kg,omitempty" minimum:"0" doc:"What each device weighs, in kilograms: only racks that can still hold that much."`
	TwoFeeds     bool     `json:"two_feeds,omitempty" doc:"Leave out racks whose power all comes through one part."`
	Cool         bool     `json:"cool,omitempty" doc:"Leave out racks that are warmer than their limit."`
	Limit        int      `json:"limit,omitempty" minimum:"1" maximum:"500" default:"20" doc:"How many racks at most."`
}

// spaceLevel is a limit of a rack in the answer of the search.
type spaceLevel struct {
	Limit   *float64 `json:"limit"`
	After   float64  `json:"after"`
	Left    *float64 `json:"left"`
	Unknown int64    `json:"unknown"`
}

// spaceAnswer is what the tools use of the API's answer.
type spaceAnswer struct {
	Wish  map[string]any `json:"wish"`
	Racks []struct {
		ID      int64  `json:"rack_id"`
		Rack    string `json:"rack_name"`
		Room    string `json:"room_name"`
		Status  string `json:"status"`
		Devices int64  `json:"devices"`
		Places  []struct {
			PositionU int64  `json:"position_u"`
			Bay       int64  `json:"bay"`
			Bays      int64  `json:"bays"`
			Name      string `json:"name"`
		} `json:"places"`
		Runs []struct {
			PositionU int64 `json:"position_u"`
			HeightU   int64 `json:"height_u"`
		} `json:"runs"`
		Units, Power, Weight spaceLevel
		Feeds                []struct {
			Level  string  `json:"level"`
			Name   string  `json:"name"`
			RatedW float64 `json:"rated_w"`
			FailsW float64 `json:"fails_w"`
			Holds  bool    `json:"holds"`
		} `json:"feeds"`
		Holds    *bool          `json:"holds"`
		OneFeed  bool           `json:"one_feed"`
		InletC   *float64       `json:"inlet_c"`
		Tightest map[string]any `json:"tightest"`
	} `json:"racks"`
	Total   int64 `json:"total"`
	Missing int64 `json:"missing"`
	Refused []struct {
		Rack    string           `json:"rack_name"`
		Room    string           `json:"room_name"`
		Takes   int64            `json:"takes"`
		Reasons []map[string]any `json:"reasons"`
	} `json:"refused"`
	Reasons []map[string]any `json:"reasons"`
}

func findFreeSpace(ctx context.Context, c *call, in *freeSpaceInput) (any, error) {
	if in.HeightU == 0 && in.Model == "" && len(in.Devices) == 0 {
		return nil, wrong("height_u", "Say how high the devices are, their model, or which devices on record a place is looked for.")
	}
	at := Scope{Room: in.Room}
	_, _, room, err := at.ids(ctx, c)
	if err != nil {
		return nil, err
	}
	number := func(v float64) string {
		if v == 0 {
			return ""
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	limit := cmp.Or(in.Limit, 20)
	q := query("count", num(max(in.Count, 1)), "height_u", num(in.HeightU), "model", in.Model, "manufacturer", in.Manufacturer, "room", num(room),
		"spread", yes(in.Spread), "per_rack", num(in.PerRack), "any_room", yes(in.AnyRoom), "shallow", yes(in.Shallow), "face", in.Face, "bays", num(in.Bays),
		"power_w", number(in.PowerW), "weight_kg", number(in.WeightKG), "two_feeds", yes(in.TwoFeeds), "cool", yes(in.Cool), "limit", num(limit))
	if len(in.Devices) > 0 {
		devs, err := c.devices(ctx, "devices", in.Devices)
		if err != nil {
			return nil, err
		}
		ids := make([]string, len(devs))
		for i, d := range devs {
			ids[i] = num(d.ID)
		}
		q.Set("device", strings.Join(ids, ","))
	}
	var found spaceAnswer
	if err := c.get(ctx, "/space", q, &found); err != nil {
		return nil, err
	}
	type row struct {
		ID     int64  `json:"id"`
		Rack   string `json:"rack"`
		Room   string `json:"room"`
		Status string `json:"status"`
		// Devices is how many go into this one, when they are spread.
		Devices int64 `json:"devices"`
		// FitsAt are the lowest units to give as position_u, one for each device.
		FitsAt []int64  `json:"fits_at"`
		Bays   []string `json:"bays,omitempty"`
		Names  []string `json:"names,omitempty"`
		Units  []string `json:"units"`
		// UnitsLeft and the others are after the devices.
		UnitsLeft    *float64 `json:"units_left"`
		PowerLeftW   *float64 `json:"power_left_w"`
		WeightLeftKG *float64 `json:"weight_left_kg"`
		// WeightLeftKG is more than there is by what the devices without a weight have, and PowerLeftW by those
		// that do not say what they draw.
		Unweighed int64 `json:"devices_without_weight,omitempty"`
		Unread    int64 `json:"devices_without_power,omitempty"`
		// Holds is whether its circuits hold when one side fails, null when that is not known.
		Holds    *bool          `json:"holds_when_one_side_fails"`
		Over     []string       `json:"over_then,omitempty"`
		OneFeed  bool           `json:"one_feed,omitempty"`
		InletC   *float64       `json:"inlet_c"`
		Tightest map[string]any `json:"tightest"`
	}
	out := make([]row, len(found.Racks))
	for i, r := range found.Racks {
		v := row{ID: r.ID, Rack: r.Rack, Room: r.Room, Status: r.Status, Devices: r.Devices, UnitsLeft: r.Units.Left, PowerLeftW: r.Power.Left, WeightLeftKG: r.Weight.Left,
			Unweighed: r.Weight.Unknown, Unread: r.Power.Unknown, Holds: r.Holds, OneFeed: r.OneFeed, InletC: rounded(r.InletC), Tightest: r.Tightest}
		for _, p := range r.Places {
			v.FitsAt = append(v.FitsAt, p.PositionU)
			if p.Bays > 1 {
				v.Bays = append(v.Bays, num(p.Bay)+"/"+num(p.Bays))
			}
			if p.Name != "" {
				v.Names = append(v.Names, p.Name)
			}
		}
		for _, g := range r.Runs {
			v.Units = append(v.Units, spelled([][2]int64{{g.PositionU, g.PositionU + g.HeightU - 1}})...)
		}
		for _, f := range r.Feeds {
			if !f.Holds {
				v.Over = append(v.Over, f.Level+" "+f.Name+": "+strconv.FormatFloat(f.FailsW, 'f', 0, 64)+" of "+strconv.FormatFloat(f.RatedW, 'f', 0, 64)+" W")
			}
		}
		out[i] = v
	}
	head := []any{"wish", found.Wish}
	if in.Spread {
		head = append(head, "without_a_place", found.Missing)
	}
	if len(found.Refused) > 0 {
		// The racks that are nearest to taking them, and how many there are for each reason.
		type no struct {
			Rack    string           `json:"rack"`
			Room    string           `json:"room"`
			Takes   int64            `json:"takes"`
			Reasons []map[string]any `json:"reasons"`
		}
		few := []no{}
		for _, r := range found.Refused[:min(5, len(found.Refused))] {
			few = append(few, no{r.Rack, r.Room, r.Takes, r.Reasons})
		}
		head = append(head, "refused_by_reason", found.Reasons, "refused_nearest", few)
	}
	return &list{head: head, total: found.Total, rows: rows(out), narrow: "limit and room"}, nil
}

// heldUnits is a reservation as the API has it.
type heldUnits struct {
	ID       int64    `json:"id"`
	Version  int64    `json:"version"`
	Name     string   `json:"name"`
	RackID   int64    `json:"rack_id"`
	Rack     string   `json:"rack_name"`
	Room     string   `json:"room_name"`
	Position int64    `json:"position_u"`
	Height   int64    `json:"height_u"`
	Face     string   `json:"face"`
	Deep     bool     `json:"full_depth"`
	Devices  int64    `json:"devices"`
	DeviceU  int64    `json:"device_u"`
	Bays     int64    `json:"device_bays"`
	First    string   `json:"device_name"`
	Kind     string   `json:"kind"`
	Maker    string   `json:"manufacturer"`
	Model    string   `json:"model"`
	PowerW   *int64   `json:"power_w"`
	WeightKG *float64 `json:"weight_kg"`
	Until    *string  `json:"until"`
	Note     string   `json:"note"`
	KeptBy   string   `json:"kept_by"`
	OpenU    int64    `json:"open_u"`
	Over     bool     `json:"over"`
}

// asBody is what the API takes of a reservation.
func (r *heldUnits) asBody() map[string]any {
	return map[string]any{"rack_id": r.RackID, "name": r.Name, "position_u": r.Position, "height_u": r.Height, "face": r.Face, "full_depth": r.Deep, "devices": r.Devices, "device_u": r.DeviceU,
		"device_bays": max(r.Bays, 1), "device_name": r.First, "kind": r.Kind, "manufacturer": r.Maker, "model": r.Model, "power_w": r.PowerW, "weight_kg": r.WeightKG, "until": r.Until, "note": r.Note, "kept_by": r.KeptBy}
}

// reservationRow is a reservation in an answer.
type reservationRow struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	For     string `json:"for"`
	Rack    string `json:"rack"`
	Room    string `json:"room"`
	Units   string `json:"units"`
	Face    string `json:"face,omitempty"`
	Devices int64  `json:"devices,omitempty"`
	DeviceU int64  `json:"device_u,omitempty"`
	First   string `json:"device_name,omitempty"`
	Model   string `json:"model,omitempty"`
	// Open is said where someone put a device into its units all the same.
	Open     *int64   `json:"units_still_free,omitempty"`
	PowerW   *int64   `json:"power_w"`
	WeightKG *float64 `json:"weight_kg"`
	Until    *string  `json:"until"`
	Over     bool     `json:"over,omitempty"`
	Note     string   `json:"note,omitempty"`
}

func reservationRows(all []heldUnits) []reservationRow {
	out := make([]reservationRow, len(all))
	for i, r := range all {
		out[i] = reservationRow{ID: r.ID, Name: r.Name, For: r.KeptBy, Rack: r.Rack, Room: r.Room, Units: spelled([][2]int64{{r.Position, r.Position + r.Height - 1}})[0], Devices: r.Devices,
			DeviceU: r.DeviceU, First: r.First, Model: r.Model, PowerW: r.PowerW, WeightKG: r.WeightKG, Until: r.Until, Over: r.Over, Note: r.Note}
		if !r.Deep {
			out[i].Face = r.Face
		}
		if r.OpenU < r.Height {
			out[i].Open = &r.OpenU
		}
	}
	return out
}

type listReservationsInput struct {
	Query string `json:"query,omitempty" maxLength:"200" doc:"Words in what it is for, whom for, the devices' names or model, the note, the rack or the room."`
	Room  string `json:"room,omitempty" doc:"Room, by name, SITE/ROOM or id."`
	Rack  string `json:"rack,omitempty" doc:"Rack, by name, ROOM/RACK or id."`
	Mine  bool   `json:"mine,omitempty" doc:"Only those the user of this token made."`
	Over  bool   `json:"over,omitempty" doc:"Only those whose day has passed."`
	Pages
}

func listReservations(ctx context.Context, c *call, in *listReservationsInput) (any, error) {
	at := Scope{Room: in.Room, Rack: in.Rack}
	_, rack, room, err := at.ids(ctx, c)
	if err != nil {
		return nil, err
	}
	var page paged[heldUnits]
	if err := c.get(ctx, "/rack-reservations", query("q", in.Query, "room", num(room), "rack", num(rack), "mine", yes(in.Mine), "over", yes(in.Over), "limit", num(in.size()), "offset", num(in.Offset)), &page); err != nil {
		return nil, err
	}
	return &list{total: page.Total, rows: rows(reservationRows(page.Items)), offset: in.Offset, narrow: "limit, room, rack and query"}, nil
}

// reservationsNamed finds reservations by their names or ids. One name may be of several, in several racks: all of
// them are meant, unless one is asked for.
func (c *call) reservationsNamed(ctx context.Context, field string, names []string) ([]heldUnits, error) {
	var page paged[heldUnits]
	if err := c.get(ctx, "/rack-reservations", query("limit", "5000"), &page); err != nil {
		return nil, err
	}
	seen := map[int64]bool{}
	var out []heldUnits
	for _, n := range names {
		n = strings.TrimSpace(n)
		found := slices.DeleteFunc(slices.Clone(page.Items), func(r heldUnits) bool { return !same(r.Name, n) })
		if id := idOf(n); len(found) == 0 && id > 0 {
			found = slices.DeleteFunc(slices.Clone(page.Items), func(r heldUnits) bool { return r.ID != id })
		}
		if len(found) == 0 {
			return nil, wrong(field, "There is no reservation "+strconv.Quote(n)+".")
		}
		for _, r := range found {
			if !seen[r.ID] {
				seen[r.ID] = true
				out = append(out, r)
			}
		}
	}
	return out, nil
}

type reserveUnitsInput struct {
	Name  string `json:"name" minLength:"1" maxLength:"100" doc:"What the units are reserved for."`
	Items []struct {
		Rack       string   `json:"rack" doc:"The rack, by name, ROOM/RACK or id."`
		PositionU  int64    `json:"position_u" minimum:"1" maximum:"100" doc:"The lowest unit."`
		HeightU    int64    `json:"height_u,omitempty" minimum:"1" maximum:"100" default:"1" doc:"How many units, from there up."`
		Devices    int64    `json:"devices,omitempty" minimum:"0" maximum:"500" doc:"How many devices are to come into them."`
		DeviceName string   `json:"device_name,omitempty" doc:"The name of the first of them; the others count on from it."`
		PowerW     *int64   `json:"power_w,omitempty" minimum:"1" doc:"What they draw together, in watts."`
		WeightKG   *float64 `json:"weight_kg,omitempty" exclusiveMinimum:"0" doc:"What they weigh together, in kilograms."`
	} `json:"items" minItems:"1" maxItems:"500"`
	For          string `json:"for,omitempty" maxLength:"100" doc:"Whom for, a person or a team; the user of this token when left out."`
	Until        string `json:"until,omitempty" doc:"The last day they are reserved for, as 2027-03-31; no end when left out."`
	Note         string `json:"note,omitempty" maxLength:"10000"`
	DeviceU      int64  `json:"device_u,omitempty" minimum:"0" maximum:"100" doc:"How many units high each device is."`
	DeviceBays   int64  `json:"device_bays,omitempty" minimum:"1" maximum:"24" doc:"How many of them share their units side by side."`
	Kind         string `json:"kind,omitempty" enum:"server,switch,storage,pdu,patch_panel,ups,cooling,sensor,other"`
	Manufacturer string `json:"manufacturer,omitempty"`
	Model        string `json:"model,omitempty"`
	Shallow      bool   `json:"shallow,omitempty" doc:"One face of the units alone."`
	Face         string `json:"face,omitempty" enum:"front,rear" doc:"With shallow: which face."`
}

func reserveUnits(ctx context.Context, c *call, in *reserveUnitsInput) (any, error) {
	racks, err := c.racks(ctx, nil)
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, len(in.Items))
	for i, it := range in.Items {
		r, err := rackOf("items["+strconv.Itoa(i)+"].rack", it.Rack, racks)
		if err != nil {
			return nil, err
		}
		one := heldUnits{RackID: r.ID, Name: in.Name, Position: it.PositionU, Height: max(it.HeightU, 1), Face: cmp.Or(in.Face, "front"), Deep: !in.Shallow, Devices: it.Devices, DeviceU: in.DeviceU,
			Bays: in.DeviceBays, First: it.DeviceName, Kind: cmp.Or(in.Kind, "server"), Maker: in.Manufacturer, Model: in.Model, PowerW: it.PowerW, WeightKG: it.WeightKG, Note: in.Note, KeptBy: in.For}
		if day := strings.TrimSpace(in.Until); day != "" {
			one.Until = &day
		}
		items[i] = one.asBody()
	}
	var page paged[heldUnits]
	if err := c.post(ctx, "/rack-reservations/batch", map[string]any{"items": items}, &page); err != nil {
		return nil, err
	}
	return &list{head: []any{"reserved", len(page.Items)}, total: -1, rows: rows(reservationRows(page.Items))}, nil
}

type updateReservationInput struct {
	Reservation string   `json:"reservation" minLength:"1" doc:"The reservation, by id, or by its name when there is one of it. An id is needed where a name is of several, but for a new day."`
	Rename      *string  `json:"rename,omitempty" minLength:"1" maxLength:"100" doc:"What it is reserved for from now on."`
	Rack        *string  `json:"rack,omitempty" doc:"The rack it moves to, by name, ROOM/RACK or id."`
	PositionU   *int64   `json:"position_u,omitempty" minimum:"1" maximum:"100" doc:"Its lowest unit."`
	HeightU     *int64   `json:"height_u,omitempty" minimum:"1" maximum:"100"`
	Devices     *int64   `json:"devices,omitempty" minimum:"0" maximum:"500" doc:"How many devices are still to come."`
	DeviceU     *int64   `json:"device_u,omitempty" minimum:"0" maximum:"100"`
	DeviceName  *string  `json:"device_name,omitempty"`
	PowerW      *int64   `json:"power_w,omitempty" minimum:"0" doc:"What is to come draws together, in watts; 0 for not said."`
	WeightKG    *float64 `json:"weight_kg,omitempty" minimum:"0" doc:"What is to come weighs together; 0 for not said."`
	Until       *string  `json:"until,omitempty" doc:"The last day, as 2027-03-31; empty for no end."`
	For         *string  `json:"for,omitempty" maxLength:"100" doc:"Whom for."`
	Note        *string  `json:"note,omitempty" maxLength:"10000"`
}

func updateReservation(ctx context.Context, c *call, in *updateReservationInput) (any, error) {
	found, err := c.reservationsNamed(ctx, "reservation", []string{in.Reservation})
	if err != nil {
		return nil, err
	}
	set := map[string]any{}
	for name, v := range map[string]*int64{"position_u": in.PositionU, "height_u": in.HeightU, "devices": in.Devices, "device_u": in.DeviceU} {
		if v != nil {
			set[name] = *v
		}
	}
	for name, v := range map[string]*string{"name": in.Rename, "device_name": in.DeviceName, "kept_by": in.For, "note": in.Note} {
		if v != nil {
			set[name] = *v
		}
	}
	if in.PowerW != nil {
		if set["power_w"] = *in.PowerW; *in.PowerW == 0 {
			set["power_w"] = nil
		}
	}
	if in.WeightKG != nil {
		if set["weight_kg"] = *in.WeightKG; *in.WeightKG == 0 {
			set["weight_kg"] = nil
		}
	}
	if in.Rack != nil {
		r, err := c.rack(ctx, "rack", *in.Rack)
		if err != nil {
			return nil, err
		}
		set["rack_id"] = r.ID
	}
	if in.Until != nil {
		day := strings.TrimSpace(*in.Until)
		var until any
		if day != "" {
			until = day
		}
		if len(set) == 0 {
			// Of all of the name: what is for one thing gets one day, in every rack it is in.
			var page paged[heldUnits]
			if err := c.post(ctx, "/rack-reservations/extend", map[string]any{"items": reservationVersions(found), "until": until}, &page); err != nil {
				return nil, err
			}
			return &list{head: []any{"changed", len(page.Items)}, total: -1, rows: rows(reservationRows(page.Items))}, nil
		}
		set["until"] = until
	}
	if len(set) == 0 {
		return nil, wrong("", "Nothing to change was given.")
	}
	if len(found) > 1 {
		return nil, wrong("reservation", strconv.Quote(in.Reservation)+" is the name of "+strconv.Itoa(len(found))+" reservations: say which by its id.")
	}
	body := found[0].asBody()
	maps.Copy(body, set)
	var out heldUnits
	if err := c.send(ctx, http.MethodPut, byID("/rack-reservations", found[0].ID), nil, found[0].Version, body, &out); err != nil {
		return nil, err
	}
	return reservationRows([]heldUnits{out})[0], nil
}

// reservationVersions names reservations with the version a change is made from.
func reservationVersions(all []heldUnits) []map[string]any {
	out := make([]map[string]any, len(all))
	for i, r := range all {
		out[i] = map[string]any{"id": r.ID, "version": r.Version}
	}
	return out
}

type endReservationsInput struct {
	Reservations []string `json:"reservations" minItems:"1" maxItems:"500" doc:"The reservations, by name or id; a name that several have means all of them."`
}

func endReservations(ctx context.Context, c *call, in *endReservationsInput) (any, error) {
	found, err := c.reservationsNamed(ctx, "reservations", in.Reservations)
	if err != nil {
		return nil, err
	}
	if err := c.post(ctx, "/rack-reservations/delete", map[string]any{"items": reservationVersions(found)}, nil); err != nil {
		return nil, err
	}
	return &list{head: []any{"ended", len(found)}, total: -1, rows: rows(reservationRows(found))}, nil
}

// comeFor puts the reservations that devices come for into a request.
func (c *call) comeFor(ctx context.Context, body map[string]any, names []string) error {
	if len(names) == 0 {
		return nil
	}
	found, err := c.reservationsNamed(ctx, "reservations", names)
	if err != nil {
		return err
	}
	ids := make([]int64, len(found))
	for i, r := range found {
		ids[i] = r.ID
	}
	body["reservations"] = ids
	return nil
}
