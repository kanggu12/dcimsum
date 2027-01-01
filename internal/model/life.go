package model

import "time"

// How long devices are kept and looked after, and the spare parts kept for them.

// DeviceLife is a device's life on record: when it was bought, when its warranty ends and the
// support contract it is under. A day is written as 2027-03-31, with no time and no zone.
type DeviceLife struct {
	BoughtOn     *string `db:"bought_on" json:"bought_on" required:"false" format:"date" doc:"The day it was bought, as 2027-03-31; null when nobody has said."`
	WarrantyEnds *string `db:"warranty_ends" json:"warranty_ends" required:"false" format:"date" doc:"The last day of its warranty, as 2027-03-31; null when nobody has said."`
	// The contract is free text: whoever supports the device has their own way of naming it.
	SupportContract string `db:"support_contract" json:"support_contract,omitempty" maxLength:"200" doc:"The support contract it is under, by the name people know it by."`
	SupportNumber   string `db:"support_number" json:"support_number,omitempty" maxLength:"100" doc:"The contract's number with whoever supports it."`
}

// ModelDates are the days of a device's model, which are kept once for all its devices and not on
// each of them: a device shows those of its model.
type ModelDates struct {
	EndOfSale    *string `db:"-" json:"end_of_sale" format:"date" doc:"The day its model is no longer sold, kept for the model; null when nobody has said."`
	EndOfSupport *string `db:"-" json:"end_of_support" format:"date" doc:"The last day its model is supported, kept for the model; null when nobody has said."`
}

// DeviceModelInput is what is entered of a model for all its devices. A model is a maker and a model
// name as devices are recorded with them, in any case.
type DeviceModelInput struct {
	Manufacturer string  `db:"manufacturer" json:"manufacturer" maxLength:"255" doc:"The maker, as devices are recorded with it; empty for devices recorded with none."`
	Model        string  `db:"model" json:"model" minLength:"1" maxLength:"255" doc:"The model name, as devices are recorded with it."`
	EndOfSale    *string `db:"end_of_sale" json:"end_of_sale" required:"false" format:"date" doc:"The day the maker stops selling it; null when nobody has said."`
	EndOfSupport *string `db:"end_of_support" json:"end_of_support" required:"false" format:"date" doc:"The last day the maker supports it; null when nobody has said. Every device of the model has an issue from the day after."`
	// What the model itself is like (models.go).
	ModelSpec
}

// StoredModel is what is kept of a model, with how many devices are of it.
type StoredModel struct {
	Meta
	DeviceModelInput
	Devices int64 `db:"-" json:"devices" doc:"How many devices are recorded with this maker and model."`
}

// ModelRecord is what a list of models says of the days kept for each.
type ModelRecord struct {
	ID           int64   `json:"id" doc:"The id of what is kept of the model, for getDeviceModel and updateDeviceModel; 0 when nothing is kept yet."`
	Version      int64   `json:"version" doc:"Its version; 0 when nothing is kept yet."`
	EndOfSale    *string `json:"end_of_sale" format:"date" doc:"The day the maker stops selling it; null when nobody has said."`
	EndOfSupport *string `json:"end_of_support" format:"date" doc:"The last day the maker supports it; null when nobody has said."`
}

// SpareInput is a spare part kept in a room.
type SpareInput struct {
	RoomID       int64  `db:"room_id" json:"room_id" minimum:"1" doc:"The room it is kept in."`
	Name         string `db:"name" json:"name" minLength:"1" maxLength:"200" doc:"What the part is. Unique in its room."`
	Manufacturer string `db:"manufacturer" json:"manufacturer,omitempty" maxLength:"255"`
	PartNumber   string `db:"part_number" json:"part_number,omitempty" maxLength:"255" doc:"Its model or part number."`
	// Quantity is set when the part is first counted, and when a count finds another number;
	// what is taken out and put in goes through takeSpare and putSpare.
	Quantity    int64  `db:"quantity" json:"quantity" minimum:"0" maximum:"1000000" doc:"How many there are."`
	Minimum     int64  `db:"minimum" json:"minimum,omitempty" minimum:"0" maximum:"1000000" doc:"The minimum to keep; 0 for none."`
	Location    string `db:"location" json:"location,omitempty" maxLength:"200" doc:"Where in the room they are kept: a shelf, a cabinet, a box."`
	Description string `db:"description" json:"description,omitempty" maxLength:"10000"`
}

// Spare is a stored spare part.
type Spare struct {
	Meta
	SpareInput
	RoomName string `db:"-" json:"room_name"`
	SiteName string `db:"-" json:"site_name"`
	// Low is fewer than the minimum to keep.
	Low bool `db:"-" json:"low" doc:"There are fewer than the minimum to keep."`
}

// Warranties are when the warranties of the devices end, by month, for planning what to renew.
type Warranties struct {
	Today string `json:"today" doc:"The installation's day, in the time zone of its settings."`
	Days  int64  `json:"days" doc:"From how many days before its end a warranty is an issue (setting health.warranty_days)."`
	// Months are this month and the eleven after it: a year of renewals.
	Months []WarrantyMonth `json:"months" nullable:"false" doc:"This month and the eleven after it, with how many warranties end in each: the whole month, as the list of devices with warranty_month has them, so this month's count holds those that ended before today too."`
	Soon   int64           `json:"soon" doc:"Warranties that end within the days."`
	Ended  int64           `json:"ended" doc:"Devices whose warranty has ended."`
	None   int64           `json:"none" doc:"Devices with no end of warranty on record."`
}

// WarrantyMonth is how many warranties end in one month.
type WarrantyMonth struct {
	Month   string `json:"month" doc:"The month, as 2027-03."`
	Devices int64  `json:"devices"`
}

// SpareMove is some parts taken out of the room or put back in.
type SpareMove struct {
	Count    int64  `json:"count" minimum:"1" maximum:"10000" doc:"How many."`
	DeviceID *int64 `json:"device_id" required:"false" minimum:"1" doc:"The device they went into or came out of; null for none."`
	Note     string `json:"note,omitempty" maxLength:"500" doc:"Why, in a few words, for the audit log."`
}

// SpareMoved is one time that parts were taken out of their room or put back, as the audit log has it.
type SpareMoved struct {
	ID    int64  `json:"id" doc:"The entry's id in the audit log."`
	At    Millis `json:"at"`
	Actor string `json:"actor"`
	Way   string `json:"way" enum:"take,put" doc:"take: out of the room; put: back into it."`
	Count int64  `json:"count"`
	// Quantity is how many there were after it.
	Quantity int64  `json:"quantity" doc:"How many were left in the room after it."`
	SpareID  int64  `json:"spare_id"`
	Spare    string `json:"spare" doc:"The part's name, as it is now; as it was for a part that was deleted."`
	RoomName string `json:"room_name"`
	DeviceID *int64 `json:"device_id" doc:"The device they went into or came out of; null for none, and for one that was deleted."`
	// The device as it is called now, or as it was then when it is gone.
	DeviceName string `json:"device_name,omitempty"`
	Note       string `json:"note,omitempty"`
}

// Day is the day a time falls on in a zone, as the days are written.
func Day(t time.Time, zone *time.Location) string {
	if zone == nil {
		zone = time.UTC
	}
	return t.In(zone).Format(time.DateOnly)
}

// DaysBetween is how many days lie from one day to another, both written as 2027-03-31: 0 for the
// same day, negative when the second is before the first. ok is false when either is not a day.
func DaysBetween(from, to string) (n int, ok bool) {
	a, err := time.Parse(time.DateOnly, from)
	if err != nil {
		return 0, false
	}
	b, err := time.Parse(time.DateOnly, to)
	if err != nil {
		return 0, false
	}
	// Both are midnight in UTC, which has no summer time: the hours are a whole number of days.
	return int(b.Sub(a).Hours() / 24), true
}
