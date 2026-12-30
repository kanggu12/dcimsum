package model

// The electricity of a month: what the devices of a place drew, what the whole facility took with its cooling and its
// losses, and how the two go together. PUE, power usage effectiveness, is the second over the first.

// EnergyOf is whose energy something is of: a whole site or one room.
type EnergyOf struct {
	SiteID *int64 `db:"site_id" json:"site_id,omitempty" minimum:"1" doc:"A whole site. Either this or room_id."`
	RoomID *int64 `db:"room_id" json:"room_id,omitempty" minimum:"1" doc:"One room."`
}

// EnergyBillInput is a month of a bill as it is sent in.
type EnergyBillInput struct {
	Month string `json:"month" pattern:"^[0-9]{4}-(0[1-9]|1[0-2])$" doc:"The month, as 2027-03."`
	// KWh is a pointer so that a month can be taken away in the same request as others are written.
	KWh  *float64 `json:"kwh" required:"false" minimum:"0" maximum:"10000000000" doc:"The energy that the bill is for, in kilowatt-hours. Null or 0 takes the bill of the month away."`
	Cost *float64 `json:"cost" required:"false" minimum:"0" maximum:"1000000000000" doc:"What it cost, in the currency of the settings; null when it is to be worked out by the price of the settings."`
	Note string   `json:"note,omitempty" maxLength:"500" doc:"A few words on it, as the number of the bill."`
	// Version guards against two people who write the same month.
	Version *int64 `json:"version,omitempty" minimum:"0" doc:"The version of the bill that the change is made from, 0 for a month that had none. Left out, it is written whatever there is."`
}

// EnergyBill is a stored month of a bill.
type EnergyBill struct {
	ID int64 `db:"id" json:"id"`
	EnergyOf
	Month     string   `db:"month" json:"month"`
	KWh       float64  `db:"kwh" json:"kwh"`
	Cost      *float64 `db:"cost" json:"cost" required:"false"`
	Note      string   `db:"note" json:"note"`
	Version   int64    `db:"version" json:"version"`
	UpdatedAt Millis   `db:"updated_at" json:"updated_at"`
}

// EnergyMeter is a device whose power is what a site or a room takes, or a part of it.
type EnergyMeter struct {
	ID int64 `json:"id"`
	EnergyOf
	DeviceID *int64 `json:"device_id" required:"false" doc:"The device; null once it is gone, and for one that you do not see."`
	Name     string `json:"name" doc:"The device's name, or what it was called when it was still there."`
	// Reads and Watts are how it is doing now, From and Until for which hours it counts.
	Reads string   `json:"reads" enum:",input,power,output" doc:"What is taken of it: the input of a UPS; the power that a PDU or a meter measures; or the output of a UPS that does not say its input, which leaves its own losses out. Empty when it says none of them."`
	Watts *float64 `json:"watts" required:"false" doc:"What it says now; null when it does not answer."`
	From  *Millis  `json:"from" required:"false" doc:"Since when it counts; null for as far back as it was read."`
	Until *Millis  `json:"until" required:"false" doc:"Until when it counted; null while it does."`
}

// MeterDevice is a device that can be such a meter: one that says over SNMP what power goes through it.
type MeterDevice struct {
	DeviceID int64    `json:"device_id"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	Model    string   `json:"model"`
	Place    string   `json:"place" doc:"Where it stands: the site, the room and the rack, as far as it is in one."`
	Reads    string   `json:"reads" enum:"input,power,output" doc:"What it says: the input of a UPS, the power that a PDU or a meter measures, or the output of a UPS that does not say its input."`
	Watts    *float64 `json:"watts" required:"false" doc:"What it says now; null when it does not answer."`
}

// EnergyMetersInput is all the meters of a site or a room.
type EnergyMetersInput struct {
	EnergyOf
	Devices []int64 `json:"devices" nullable:"false" maxItems:"200" doc:"The devices, by their ids, whose power added up is what the place takes. An empty list leaves it without."`
	Since   string  `json:"since,omitempty" enum:"now,always" doc:"now: the hours until now stay with the meters that there were, as when a UPS was replaced. always: these are the meters of all hours, as when the wrong one was picked. Left out, it is always for a place that has no meters yet and now for one that has."`
	// Was guards against two people who choose at once.
	Was *[]int64 `json:"was,omitempty" doc:"The devices that were the meters when the choice was made; it is refused when they are others by now. Left out, it is taken whatever there is."`
}

// EnergyUse is the electricity of a place over some time.
type EnergyUse struct {
	ITKWh    float64  `json:"it_kwh" doc:"What the devices drew, in kilowatt-hours, in the hours in which it was read. Nothing is made up for the others."`
	AverageW *float64 `json:"average_w,omitempty" doc:"The average power of the devices, over the hours that were read."`
	PeakW    *float64 `json:"peak_w,omitempty" doc:"The highest power at once."`
	Hours    int64    `json:"hours" doc:"In how many hours the power of the devices was read, and that of every room that is read of a site and of everything."`
	HoursOf  int64    `json:"hours_of" doc:"How many hours there were, as far as they are over."`

	FacilityKWh   *float64 `json:"facility_kwh,omitempty" doc:"What the whole facility took: by its bill, or by its meters in the hours in which all of them were read. Left out when nothing says it."`
	FacilityFrom  string   `json:"facility_from,omitempty" enum:"bill,meters,places,mixed" doc:"Where that is from: its bill, its meters, the places in it added up (the rooms of a site, the sites of everything), or not the same in every month."`
	FacilityHours int64    `json:"facility_hours,omitempty" doc:"Of meters: in how many hours all of them were read."`
	Rooms         int64    `json:"rooms,omitempty" doc:"Of a site and of everything: how many rooms there are to speak of."`
	RoomsKnown    int64    `json:"rooms_known,omitempty" doc:"Of a site and of everything: for how many of them it is known what the facility took."`

	PUE *float64 `json:"pue,omitempty" doc:"What the facility took over what the devices drew, of the same places and the same time: with meters over the hours in which both were read, with a bill over the whole month at the average power of the devices."`
	// What it was worked out of, for whoever checks it.
	PUEFacilityKWh float64 `json:"pue_facility_kwh,omitempty" doc:"The energy of the facility that the PUE is of."`
	PUEITKWh       float64 `json:"pue_it_kwh,omitempty" doc:"The energy of the devices that the PUE is of."`

	TotalKWh   float64 `json:"total_kwh" doc:"The electricity of the place as far as it is known: what the facility took where that is known, and what the devices drew elsewhere."`
	OtherKWh   float64 `json:"other_kwh,omitempty" doc:"Of the total, what did not go to the devices, by the PUE: cooling, losses, light."`
	UnsplitKWh float64 `json:"unsplit_kwh,omitempty" doc:"Of the total, what the facility took while no device was read, of which nobody can say how much went to them."`

	Cost       *float64 `json:"cost,omitempty" doc:"What the total cost: what the bill says, or by the price of the settings. Left out with neither."`
	CostPartly bool     `json:"cost_partly,omitempty" doc:"The cost is of a part of the total: of the rest neither a bill nor the settings say it."`
	CO2KG      *float64 `json:"co2_kg,omitempty" doc:"The carbon dioxide of the total in kilograms, by the grams of the settings."`
}

// EnergyMonth is one month of it.
type EnergyMonth struct {
	Month string `json:"month"`
	EnergyUse
}

// EnergyPlace is the energy of a place, all months together and one by one.
type EnergyPlace struct {
	Kind string `json:"kind" enum:"all,site,room,rest" doc:"Everything, a site or a room; rest is what the devices drew that stand in no room, and what rooms drew that are gone."`
	EnergyOf
	SiteName string `json:"site_name,omitempty" doc:"The site, also of a room."`
	RoomName string `json:"room_name,omitempty"`
	// Both say whether there is something to work a PUE out of, whatever the months asked for have.
	Meters int64 `json:"meters,omitempty" doc:"How many meters it has now."`
	EnergyUse
	MonthsKnown int64         `json:"months_known" doc:"In how many of the months it is known what the facility took."`
	Months      []EnergyMonth `json:"months" nullable:"false"`
}

// EnergyReport is the electricity of everything, of each site and of each room over some months.
type EnergyReport struct {
	From string `json:"from" doc:"The first month, as 2027-01."`
	To   string `json:"to" doc:"The last month."`
	Zone string `json:"zone" doc:"The time zone that the months begin and end in."`
	// The settings that cost and carbon dioxide are worked out by.
	Price    *float64      `json:"price,omitempty" doc:"The price of a kilowatt-hour in the settings (energy.price)."`
	Currency string        `json:"currency,omitempty" doc:"The currency of the settings (energy.currency), as USD."`
	CO2      *float64      `json:"co2,omitempty" doc:"The grams of carbon dioxide of a kilowatt-hour in the settings (energy.co2)."`
	Places   []EnergyPlace `json:"places" nullable:"false" doc:"Everything first, then each site with its rooms after it, by their names, and rest last when there is any."`
}
