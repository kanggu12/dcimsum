package model

// Devices that a person describes: which device a description is for, what each of its objects is, and what
// came back when it was tried.

// SNMPFacts are what an entry of a definition can be, with the unit that its numbers are kept in; the words
// of the ones that are states are in SNMPStates.
var SNMPFacts = []string{
	"system.manufacturer", "system.product", "system.serial", "snmp.firmware",
	"pdu.power_watts", "pdu.current_amps",
	"outlet.name", "outlet.state", "outlet.power_watts", "outlet.current_amps",
	"phase.name", "phase.current_amps", "phase.rated_amps", "phase.voltage", "phase.power_watts", "phase.status",
	"breaker.name", "breaker.current_amps", "breaker.rated_amps", "breaker.power_watts", "breaker.status",
	"ups.output_source", "ups.on_battery", "ups.battery_status", "ups.battery_replace", "ups.charge_pct", "ups.runtime_seconds", "ups.load_pct", "ups.output_watts", "ups.input_watts", "ups.input_volts", "ups.output_volts", "ups.temperature_c",
	"cooling.mode", "cooling.supply_c", "cooling.return_c", "cooling.inlet_c", "cooling.humidity_pct", "cooling.fan_pct", "cooling.output_watts", "cooling.leak",
	"room.temperature", "room.humidity", "room.dew_point", "room.airflow", "room.water", "room.smoke", "room.door", "room.motion", "room.contact",
}

// SNMPStates are the words that the numbers of a state stand for.
var SNMPStates = map[string][]string{
	"outlet.state": {"on", "off"}, "phase.status": {"ok", "warning", "critical"}, "breaker.status": {"ok", "warning", "critical"},
	"ups.output_source": {"normal", "battery", "bypass", "booster", "reducer", "none", "other"}, "ups.on_battery": {"yes", "no"}, "ups.battery_status": {"normal", "low", "depleted", "unknown"}, "ups.battery_replace": {"yes", "no"},
	"cooling.mode": {"on", "idle", "standby"}, "cooling.leak": {"yes", "no"},
	"room.water": {"dry", "wet"}, "room.smoke": {"clear", "smoke"}, "room.door": {"closed", "open"}, "room.motion": {"quiet", "detected"}, "room.contact": {"normal", "alarm"},
}

// The most of a definition: its entries, and the values that a short reading asks a device for by it.
const (
	MaxSNMPEntries = 60
	MaxSNMPShort   = 200
	MaxSNMPRows    = 64
)

// SNMPEntry is what one object of a device is.
type SNMPEntry struct {
	Fact string `json:"fact" enum:"system.manufacturer,system.product,system.serial,snmp.firmware,pdu.power_watts,pdu.current_amps,outlet.name,outlet.state,outlet.power_watts,outlet.current_amps,phase.name,phase.current_amps,phase.rated_amps,phase.voltage,phase.power_watts,phase.status,breaker.name,breaker.current_amps,breaker.rated_amps,breaker.power_watts,breaker.status,ups.output_source,ups.on_battery,ups.battery_status,ups.battery_replace,ups.charge_pct,ups.runtime_seconds,ups.load_pct,ups.output_watts,ups.input_watts,ups.input_volts,ups.output_volts,ups.temperature_c,cooling.mode,cooling.supply_c,cooling.return_c,cooling.inlet_c,cooling.humidity_pct,cooling.fan_pct,cooling.output_watts,cooling.leak,room.temperature,room.humidity,room.dew_point,room.airflow,room.water,room.smoke,room.door,room.motion,room.contact" doc:"What it is. An outlet, a phase or a breaker has several, each a column of the device's table; those with the same row number are of the same one."`
	OID  string `json:"oid" minLength:"3" maxLength:"255" pattern:"^\\.?[0-9]+(\\.[0-9]+)+$" doc:"The object: a single value with its .0, or a column of a table without the row."`
	Name string `json:"name,omitempty" maxLength:"100" doc:"For a sensor of the room: what it is called, as Cold aisle. Of a column its rows are numbered after it."`
	// NameOID is the column of a table that has the names of its rows.
	NameOID string            `json:"name_oid,omitempty" maxLength:"255" pattern:"^(\\.?[0-9]+(\\.[0-9]+)+)?$" doc:"For sensors of the room in a table: the column with their names."`
	Scale   float64           `json:"scale,omitempty" minimum:"0" maximum:"1000000" doc:"What to multiply the number by: 0.1 for tenths. Left out, 1."`
	Unit    string            `json:"unit,omitempty" enum:",celsius,fahrenheit,kelvin,watts,kilowatts,amps,milliamps,volts,millivolts,percent,seconds,minutes,ticks" doc:"The unit that the device has it in, after the scale; ticks are hundredths of a second. Left out, it is the one it is kept in: watts, amps, volts, percent, seconds, degrees Celsius."`
	Many    string            `json:"many,omitempty" enum:",first,sum,highest,lowest" doc:"What of a column is taken for a fact that is one number, as the watts of three phases: the first, which is what is meant when it is left out, their sum, the highest or the lowest."`
	States  map[string]string `json:"states,omitempty" doc:"For a state: the word for each number or text that the device answers, as 1 for on and 2 for off. The words of each fact are in GET /snmp/facts."`
}

// SNMPDefinitionInput is how to read a device that no list of a maker here fits.
type SNMPDefinitionInput struct {
	Name        string      `db:"name" json:"name" minLength:"1" maxLength:"100"`
	Description string      `db:"description" json:"description,omitempty" maxLength:"10000"`
	ObjectID    string      `db:"object_id" json:"object_id,omitempty" maxLength:"255" pattern:"^(\\.?[0-9]+(\\.[0-9]+)+)?$" doc:"What the sysObjectID of the devices it is for begins with. Empty when they are picked by hand alone. Of several that fit the longest is taken."`
	DeviceIDs   []int64     `db:"-" json:"device_ids,omitempty" nullable:"false" maxItems:"1000" doc:"The devices it is for whatever their sysObjectID. A device is picked by one definition at most."`
	Entries     []SNMPEntry `db:"-" json:"entries" nullable:"false" maxItems:"60"`
}

// SNMPDefinition is a stored one.
type SNMPDefinition struct {
	Meta
	SNMPDefinitionInput
	Devices []Ref64 `db:"-" json:"devices" nullable:"false" doc:"The devices picked by hand, with their names."`
	// Fits counts the devices whose sysObjectID, as last read, it fits.
	Fits int64 `db:"-" json:"fits" doc:"How many devices have a sysObjectID, as they last said it, that it fits, those picked by hand not counted."`
}

// Ref64 names a device.
type Ref64 struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// SNMPValue is one value a device answered.
type SNMPValue struct {
	OID   string `json:"oid"`
	Type  string `json:"type" doc:"The type SNMP gives it: Integer, OctetString, Gauge32, ObjectIdentifier and so on."`
	Value string `json:"value" doc:"As text; bytes that are no text in hexadecimal."`
}

// SNMPTried is what became of one entry when it was tried.
type SNMPTried struct {
	Answers []SNMPValue `json:"answers" nullable:"false" doc:"What came back, the first 5 of a column."`
	Rows    int         `json:"rows" doc:"How many rows a column has; 1 for a single value and 0 for none."`
	Read    []string    `json:"read" nullable:"false" doc:"What it was read as, with its unit, for each of the answers."`
	Problem string      `json:"problem,omitempty" enum:",no_answer,not_there,no_number,no_word,too_many" doc:"Why nothing was read: the device has nothing there (not_there), or fell silent (no_answer); the answer is no number (no_number), or has no word in states (no_word); the column has more rows than are read (too_many), and the first 64 are."`
}

// SNMPTryResult is a definition tried on a device.
type SNMPTryResult struct {
	Entries []SNMPTried `json:"entries" nullable:"false" doc:"In the order of the definition's."`
	// What it would cost the device.
	Questions int    `json:"questions" doc:"How many questions the device was asked."`
	Took      int64  `json:"took_ms" doc:"How long that took, in milliseconds."`
	Short     int    `json:"short_values" doc:"How many values a short reading would ask for, every few minutes: up to 200 of them are read."`
	Error     string `json:"error,omitempty" doc:"Why the device did not answer, when it did not."`
}

// SNMPWalk is a part of what a device answers.
type SNMPWalk struct {
	Values []SNMPValue `json:"values" nullable:"false"`
	// Next is where to go on, empty at the end.
	Next      string `json:"next,omitempty" doc:"The last object given, to go on after, when there is more under the one asked for."`
	Questions int    `json:"questions"`
	Took      int64  `json:"took_ms"`
}
