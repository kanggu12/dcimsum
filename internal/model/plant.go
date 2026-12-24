package model

// What keeps the racks powered and cool, as the units say it themselves: the UPSes and the cooling
// units, read over SNMP, with the room objects that stand for them on the plan.

// CoolingState is what a cooling unit says of itself.
type CoolingState struct {
	Mode    string   `json:"mode,omitempty" doc:"on, idle or standby; empty when it does not say."`
	SupplyC *float64 `json:"supply_c" doc:"The air it gives, in degrees Celsius."`
	ReturnC *float64 `json:"return_c" doc:"The air it takes back."`
	InletC  *float64 `json:"inlet_c" doc:"The air in front of the racks, at its own sensor."`
	FanPct  *float64 `json:"fan_pct" doc:"How fast its fans turn, in percent."`
	OutputW *float64 `json:"output_w" doc:"How much heat it takes away, in watts."`
	Leak    *bool    `json:"leak" doc:"Whether its leak sensor finds water; null when it has none."`
	Alarms  []string `json:"alarms" nullable:"false" doc:"The alarms it has now."`
	At      *Millis  `json:"at" doc:"When it said so; null when it does not answer."`
}

// RoomReading is what a sensor of the room says.
type RoomReading struct {
	Name   string   `json:"name"`
	Probe  string   `json:"probe" doc:"The sensor it is a reading of: one may measure the temperature and the humidity."`
	Kind   string   `json:"kind" enum:"temperature,humidity,dew_point,airflow,pressure,water,smoke,door,motion,vibration,contact,other"`
	Value  *float64 `json:"value" doc:"The number, for one that has one."`
	Unit   string   `json:"unit"`
	State  string   `json:"state" doc:"For one that knows only two states: dry or wet, clear or smoke, closed or open, quiet or detected, normal or alarm."`
	Status string   `json:"status" doc:"ok, warning, critical or unknown, as the device judges it by the limits set on it."`
}

// PlantUnit is a UPS, a cooling unit or a sensor, and where it stands. A PDU is one when a sensor on the plan
// is plugged into it.
type PlantUnit struct {
	DeviceID int64  `json:"device_id"`
	Name     string `json:"name"`
	Kind     string `json:"kind" enum:"ups,cooling,sensor,pdu"`
	Status   string `json:"status" doc:"Its recorded status."`
	// Where it is: the room of its rack, or of a room object that stands for it.
	RoomID  *int64  `json:"room_id" doc:"The room of its rack, or of the room object that stands for it on the plan."`
	RackID  *int64  `json:"rack_id"`
	Objects []int64 `json:"objects" nullable:"false" doc:"The room objects that stand for it on the plan."`
	// Sources are the power sources it is the UPS of.
	Sources []PowerRef    `json:"sources" nullable:"false" doc:"The power sources it is the UPS of."`
	UPS     *UPSState     `json:"ups,omitempty" doc:"What it says, for a UPS."`
	Cooling *CoolingState `json:"cooling,omitempty" doc:"What it says, for a cooling unit."`
	Sensors []RoomReading `json:"sensors" nullable:"false" doc:"What its sensors of the room say, while it answers."`
	Health  string        `json:"health" enum:"ok,warning,critical,unknown" doc:"The worst of its open faults."`
}

// PlantList is the UPSes, the cooling units and the sensors.
type PlantList struct {
	Items []PlantUnit `json:"items" nullable:"false"`
}
