package model

// The search for a rack that takes new devices.

// SpaceWish is what a place is looked for, with what was filled in from the model or the devices named.
type SpaceWish struct {
	Count        int64      `json:"count" doc:"How many devices."`
	HeightU      int64      `json:"height_u" doc:"How many units high each is; 0 for devices of several heights."`
	PowerW       *float64   `json:"power_w" doc:"What each draws, in watts; null when it was not said, and then no rack is left out for its power."`
	WeightKG     *float64   `json:"weight_kg" doc:"What each weighs, in kilograms; null when it was not said."`
	Face         string     `json:"face" enum:"front,rear"`
	FullDepth    bool       `json:"full_depth"`
	Bays         int64      `json:"bays" doc:"How many of them share their units side by side."`
	Manufacturer string     `json:"manufacturer"`
	Model        string     `json:"model"`
	Kind         string     `json:"kind"`
	PowerInlets  *int64     `json:"power_inlets" doc:"How many power inlets each has, as is known of the model; null when it is not."`
	PowerFrom    *ModelDraw `json:"power_from" doc:"What is known of the model, when power_w is from there; null when it was said, or when nothing is known."`
}

// FromMeasured is a draw that devices here had; the others are those of a model's facts.
const FromMeasured = "measured"

// ModelDraw is the most that devices of a model drew here, or what one may draw when none was measured.
type ModelDraw struct {
	Manufacturer string  `json:"manufacturer"`
	Model        string  `json:"model"`
	Watts        float64 `json:"watts" doc:"The most that one of them drew, or may draw."`
	From         string  `json:"from" enum:"measured,own,library" doc:"measured: by the devices of it here; own: as entered here for the model; library: as the library has its power supplies. What follows is of what was measured."`
	Devices      int64   `json:"devices" doc:"How many devices of the model it was read from."`
	Days         int64   `json:"days" doc:"Over how many days back."`
	DeviceID     int64   `json:"device_id" doc:"The device that drew it; 0 when none was measured."`
	DeviceName   string  `json:"device_name"`
}

// SpaceAnswer is which racks take the devices asked for.
type SpaceAnswer struct {
	Wish SpaceWish `json:"wish"`
	// Spread says how Racks is read: with it they take the devices together, without it each takes all of them.
	Spread  bool         `json:"spread" doc:"With it the racks take the devices together, each a part of them; without it every rack listed takes all of them."`
	Racks   []SpaceRack  `json:"racks" nullable:"false" doc:"The racks that take them, the best first."`
	Total   int64        `json:"total" doc:"How many racks take them, also those past the limit; with spread, how many take at least one."`
	Missing int64        `json:"missing" doc:"With spread: how many devices no place was found for."`
	Refused []SpaceNo    `json:"refused" nullable:"false" doc:"Racks that do not take them, those that are nearest to it first, at most as many as the limit."`
	Reasons []SpaceCount `json:"reasons" nullable:"false" doc:"How many racks do not take them, by the first reason of each."`
}

// SpacePlace is where one of the devices goes.
type SpacePlace struct {
	PositionU int64 `json:"position_u" doc:"Its lowest unit."`
	HeightU   int64 `json:"height_u"`
	Bay       int64 `json:"bay" doc:"Which part of the width, 1 the leftmost from the front."`
	Bays      int64 `json:"bays"`
	// DeviceID and Name are of a device on record that a place was looked for.
	DeviceID int64  `json:"device_id,omitempty"`
	Name     string `json:"name,omitempty"`
}

// SpaceRun is units without a gap that the devices take.
type SpaceRun struct {
	PositionU int64 `json:"position_u" doc:"Its lowest unit."`
	HeightU   int64 `json:"height_u"`
	Devices   int64 `json:"devices"`
}

// SpaceLevel is how far a limit of a rack is used, now and with the devices.
type SpaceLevel struct {
	Limit *float64 `json:"limit" doc:"What the rack has or may have; null when it is not on record."`
	Now   float64  `json:"now" doc:"What its devices take of it now."`
	Held  float64  `json:"held" doc:"What is still to come: reservations, open work orders, and of the power the devices that do not say what they draw, as another one of their model does."`
	Adds  float64  `json:"adds" doc:"What the devices asked for take."`
	After float64  `json:"after"`
	Left  *float64 `json:"left" doc:"What is left of the limit after them; null without a limit."`
	// Unknown is how many devices are left out of Now and Held.
	Unknown int64 `json:"unknown" doc:"How many devices of the rack are not in these numbers, as nobody knows what they draw or weigh."`
}

// SpaceFeed is a part of the chain of power that the rack hangs on: a PDU, its circuit, panel or source.
type SpaceFeed struct {
	PowerRef
	Panel  string  `json:"panel,omitempty" doc:"The panel of a circuit."`
	Side   string  `json:"side"`
	RatedW float64 `json:"rated_w"`
	NowW   float64 `json:"now_w" doc:"What it carries now, with what is still to come."`
	AfterW float64 `json:"after_w" doc:"What it carries with the devices."`
	// FailsW is with another part gone, which is IfFails.
	FailsW  float64   `json:"fails_w" doc:"The most it carries with the devices when another part fails."`
	IfFails *PowerRef `json:"if_fails" doc:"The part whose failure that is; null when no failure puts more on it."`
	Holds   bool      `json:"holds" doc:"Whether fails_w is within its rating."`
}

// SpaceStep is units that a step of an open work order will fill.
type SpaceStep struct {
	WorkOrderID int64  `json:"work_order_id" doc:"0 for a work order that you do not see, of which only the units are told."`
	WorkOrder   string `json:"work_order" doc:"Its title."`
	Name        string `json:"name" doc:"The device's."`
	PositionU   int64  `json:"position_u" doc:"Its lowest unit."`
	HeightU     int64  `json:"height_u"`
	Face        string `json:"face" enum:"front,rear"`
	FullDepth   bool   `json:"full_depth"`
}

// SpaceTight is the limit a rack is nearest to with the devices in it.
type SpaceTight struct {
	What    string `json:"what" enum:"units,power,weight,feed"`
	Name    string `json:"name,omitempty" doc:"The part of the chain of power, for feed."`
	LeftPct int64  `json:"left_pct" doc:"How much of it is left, in percent."`
}

// SpaceRack is a rack that takes the devices, with what is left of it after them.
type SpaceRack struct {
	RackID    int64        `json:"rack_id"`
	RackName  string       `json:"rack_name"`
	RoomID    int64        `json:"room_id"`
	RoomName  string       `json:"room_name"`
	RowLabel  string       `json:"row_label"`
	Status    string       `json:"status"`
	HeightU   int64        `json:"height_u"`
	Devices   int64        `json:"devices" doc:"How many of the devices it takes."`
	Places    []SpacePlace `json:"places" nullable:"false" doc:"Where each of them goes, from the bottom up."`
	Runs      []SpaceRun   `json:"runs" nullable:"false" doc:"The units they take, one run when they stand together."`
	Planned   []SpaceStep  `json:"planned" nullable:"false" doc:"The units that open work orders will fill, which count as taken; those that lie in a reservation are left out, as it has them."`
	Units     SpaceLevel   `json:"units"`
	Power     SpaceLevel   `json:"power"`
	Weight    SpaceLevel   `json:"weight"`
	Feeds     []SpaceFeed  `json:"feeds" nullable:"false" doc:"The parts of the chain of power it hangs on that have a rating, when the power of the devices is known."`
	Holds     *bool        `json:"holds" doc:"Whether every one of them stays within its rating when one side fails; null when that is not known."`
	OneFeed   bool         `json:"one_feed" doc:"All its power comes through one part."`
	InletC    *float64     `json:"inlet_c" doc:"The warmest air a device in it takes in."`
	InletMaxC float64      `json:"inlet_max_c" doc:"Where that is a warning in its room."`
	Tightest  SpaceTight   `json:"tightest" doc:"The limit it is nearest to with the devices in it. Of racks that are alike otherwise, the one with the most left of its tightest limit is first."`
}

// SpaceReason is why a rack does not take the devices.
type SpaceReason struct {
	Code string `json:"code" enum:"status,no_units,weight,power,one_feed,warm" doc:"status: it is failed or being taken out; no_units: no units free that they fit in; weight, power: over a limit of the rack, with the devices or as it is, or of a part of the chain of power that it hangs on; one_feed: all its power comes through one part; warm: its air is warmer than its limit."`
	What string `json:"what,omitempty" doc:"Of power: rack for its budget, or the level of the part (pdu, circuit, panel, source). Of status: which."`
	Name string `json:"name,omitempty" doc:"The part's name."`
	// Need and Left are in the unit of the limit: units, kilograms, watts, degrees.
	Need *float64 `json:"need,omitempty" doc:"What the devices need, or how warm the air is; left out for a rack that is over the limit as it is."`
	Left *float64 `json:"left,omitempty" doc:"What the rack has left of it before them, below 0 for one that is over it, or where air is too warm."`
}

// SpaceNo is a rack that does not take the devices.
type SpaceNo struct {
	RackID   int64  `json:"rack_id"`
	RackName string `json:"rack_name"`
	RoomID   int64  `json:"room_id"`
	RoomName string `json:"room_name"`
	// Takes is how many it would take, for those who can do with fewer.
	Takes   int64         `json:"takes" doc:"How many of the devices it would take."`
	Reasons []SpaceReason `json:"reasons" nullable:"false" doc:"Every reason, the first one that counts first."`
}

// SpaceCount is how many racks have a reason.
type SpaceCount struct {
	Code  string `json:"code"`
	Racks int64  `json:"racks"`
}
