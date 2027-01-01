package model

// Units of racks that are reserved for something that is to come.

// ReservationOver is the issue of a rack with a reservation whose day has passed: its units are still held,
// for something that did not come in time.
const ReservationOver = "space.reservation_over"

// RackReservationInput is units of a rack reserved for something. A reservation is as wide as the rack.
type RackReservationInput struct {
	RackID    int64  `db:"rack_id" json:"rack_id" minimum:"1"`
	Name      string `db:"name" json:"name" minLength:"1" maxLength:"100" doc:"What the units are reserved for."`
	PositionU int64  `db:"position_u" json:"position_u" minimum:"1" maximum:"100" doc:"The lowest unit it holds."`
	HeightU   int64  `db:"height_u" json:"height_u,omitempty" minimum:"1" maximum:"100" default:"1" doc:"How many units it holds, from position_u up."`
	Face      string `db:"face" json:"face,omitempty" enum:"front,rear" default:"front" doc:"The face it holds, when full_depth is false."`
	FullDepth bool   `db:"full_depth" json:"full_depth" required:"false" doc:"Whether it holds its units on both faces; it does when left out."`

	// What is to come, so that putting it in needs nothing typed again.
	Devices      int64  `db:"devices" json:"devices,omitempty" minimum:"0" maximum:"500" doc:"How many devices are to come; 0 where nobody has said. Those that came already are not counted."`
	DeviceU      int64  `db:"device_u" json:"device_u,omitempty" minimum:"0" maximum:"100" doc:"How many units high each of them is; 0 where nobody has said."`
	DeviceBays   int64  `db:"device_bays" json:"device_bays,omitempty" minimum:"1" maximum:"24" default:"1" doc:"How many of them share their units side by side."`
	DeviceName   string `db:"device_name" json:"device_name,omitempty" maxLength:"100" doc:"The name of the next device to come; the names of the others count on from it."`
	Kind         string `db:"kind" json:"kind,omitempty" enum:"server,switch,storage,pdu,patch_panel,ups,cooling,sensor,other" default:"server"`
	Manufacturer string `db:"manufacturer" json:"manufacturer,omitempty" maxLength:"255"`
	Model        string `db:"model" json:"model,omitempty" maxLength:"255"`

	PowerW   *int64   `db:"power_w" json:"power_w" required:"false" minimum:"1" maximum:"1000000" doc:"What is to come draws together, in watts; null when nobody has said."`
	WeightKG *float64 `db:"weight_kg" json:"weight_kg" required:"false" exclusiveMinimum:"0" maximum:"100000" doc:"What is to come weighs together, in kilograms; null when nobody has said."`
	Until    *string  `db:"kept_until" json:"until" required:"false" format:"date" doc:"The last day it is reserved for, as 2027-03-31; null for no end. Past it the units are still held, and the rack has the issue space.reservation_over."`
	Note     string   `db:"note" json:"note,omitempty" maxLength:"10000"`
	KeptBy   string   `db:"kept_by" json:"kept_by,omitempty" maxLength:"100" doc:"Whom it is reserved for, a person or a team; the user who reserves it when left out."`
}

// RackReservation is a stored reservation.
type RackReservation struct {
	Meta
	RackReservationInput
	UserID   *int64 `db:"user_id" json:"user_id" doc:"The user who made it, whose devices go into its units without being asked; null when that user is gone."`
	RackName string `db:"-" json:"rack_name"`
	RoomID   int64  `db:"-" json:"room_id"`
	RoomName string `db:"-" json:"room_name"`
	// OpenU is less than HeightU where somebody put a device into its units all the same.
	OpenU int64 `db:"-" json:"open_u" doc:"How many of its units no device takes: fewer than height_u where someone put a device there all the same."`
	Over  bool  `db:"-" json:"over" doc:"Whether its day has passed."`
}
