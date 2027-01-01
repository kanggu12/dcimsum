package model

// The chain of power above the PDUs: sources (a UPS, a utility feed), the panels they feed, the
// circuits of each panel and the PDUs plugged into them. With the power cables already recorded
// from the outlets of the PDUs to the devices, it says where each device's power comes from, what
// goes dark when a part of it fails, and what the rest then carries.

// PowerSourceKinds are the kinds of source.
var PowerSourceKinds = []string{"ups", "utility"}

// PowerLevels are the parts of the chain, from the top down.
var PowerLevels = []string{"source", "panel", "circuit", "pdu"}

// PowerSourceInput is a UPS or a feed from the utility.
type PowerSourceInput struct {
	Name string `db:"name" json:"name" minLength:"1" maxLength:"100" doc:"The name it has on the drawings, such as UPS-A. Unique."`
	Kind string `db:"kind" json:"kind,omitempty" enum:"ups,utility" default:"ups"`
	// Side is only shown: which devices have two ways is worked out from the sources themselves.
	Side        string `db:"side" json:"side,omitempty" maxLength:"8" doc:"The word the room uses for the way power comes this way, such as A or B."`
	RatedW      *int64 `db:"rated_w" json:"rated_w" required:"false" minimum:"1" maximum:"100000000" doc:"What it can give, in watts; null while nobody has said."`
	DeviceID    *int64 `db:"device_id" json:"device_id" required:"false" minimum:"1" doc:"The UPS as a device that is read over SNMP, whose state is then shown with the source."`
	Description string `db:"description" json:"description,omitempty" maxLength:"10000"`
}

// PowerSource is a stored source.
type PowerSource struct {
	Meta
	PowerSourceInput
	DeviceName string `db:"-" json:"device_name"`
	Panels     int64  `db:"-" json:"panels" doc:"How many panels it feeds."`
}

// PowerPanelInput is a distribution panel.
type PowerPanelInput struct {
	RoomID   int64  `db:"room_id" json:"room_id" minimum:"1" doc:"The room it hangs in, which may be another than that of the racks it feeds."`
	SourceID *int64 `db:"source_id" json:"source_id" required:"false" minimum:"1" doc:"What feeds it; null while that is not recorded."`
	Name     string `db:"name" json:"name" minLength:"1" maxLength:"100" doc:"Unique in its room."`
	// The main breaker's rating, when it is known.
	Volts       *int64 `db:"volts" json:"volts" required:"false" minimum:"1" maximum:"1000" doc:"Its rated voltage, between two phases when it has three."`
	Amps        *int64 `db:"amps" json:"amps" required:"false" minimum:"1" maximum:"10000" doc:"What its main breaker allows."`
	Phases      int64  `db:"phases" json:"phases,omitempty" enum:"1,3" default:"3"`
	Description string `db:"description" json:"description,omitempty" maxLength:"10000"`
}

// PowerPanel is a stored panel.
type PowerPanel struct {
	Meta
	PowerPanelInput
	RoomName   string `db:"-" json:"room_name"`
	SourceName string `db:"-" json:"source_name"`
	Circuits   int64  `db:"-" json:"circuits" doc:"How many circuits it has."`
}

// PowerCircuitInput is a circuit of a panel.
type PowerCircuitInput struct {
	PanelID     int64  `db:"panel_id" json:"panel_id" minimum:"1"`
	Name        string `db:"name" json:"name" minLength:"1" maxLength:"100" doc:"The name on its label. Unique in its panel."`
	Breaker     string `db:"breaker" json:"breaker,omitempty" maxLength:"30" doc:"The number of its breaker in the panel, or the numbers of one of three poles, such as 13,15,17."`
	Volts       int64  `db:"volts" json:"volts" minimum:"1" maximum:"1000" doc:"Its rated voltage, between two phases when it has three."`
	Amps        int64  `db:"amps" json:"amps" minimum:"1" maximum:"1000" doc:"What its breaker allows."`
	Phases      int64  `db:"phases" json:"phases,omitempty" enum:"1,3" default:"1"`
	Description string `db:"description" json:"description,omitempty" maxLength:"10000"`
}

// PowerCircuit is a stored circuit, with the PDUs plugged into it.
type PowerCircuit struct {
	Meta
	PowerCircuitInput
	PanelName  string     `db:"-" json:"panel_name"`
	RoomID     int64      `db:"-" json:"room_id" doc:"The room of its panel."`
	SourceID   *int64     `db:"-" json:"source_id" doc:"What feeds its panel."`
	SourceName string     `db:"-" json:"source_name"`
	PDUs       []PowerRef `db:"-" json:"pdus" nullable:"false" doc:"The PDUs plugged into it."`
	Others     int64      `db:"-" json:"others,omitempty" doc:"How many PDUs are plugged into it that you do not see."`
}

// PowerRef names a part of the chain, or a device. One in a place that the person does not see has its level alone.
type PowerRef struct {
	Level string `json:"level,omitempty" enum:"source,panel,circuit,pdu"`
	ID    int64  `json:"id"`
	Name  string `json:"name"`
}

// PDUCircuitInput plugs a PDU into a circuit, or takes it out of every one.
type PDUCircuitInput struct {
	CircuitID *int64 `json:"circuit_id" required:"true" minimum:"1" doc:"The circuit; null for none."`
}

// PowerBuildInput is what a room's chain of power is made of in one go.
type PowerBuildInput struct {
	RoomID  int64            `json:"room_id" minimum:"1"`
	RackIDs []int64          `json:"rack_ids,omitempty" minItems:"1" maxItems:"1000" doc:"The racks that are fed; all of the room when left out or null."`
	Sides   []PowerBuildSide `json:"sides" minItems:"1" maxItems:"4" nullable:"false" doc:"The ways that power comes to a rack, such as A and B: each rack gets a circuit of each, with a PDU on it."`
	// The circuits are alike, and the PDUs are of what their circuits give.
	Volts   int64  `json:"volts" minimum:"1" maximum:"1000" doc:"The rated voltage of the circuits and their PDUs, between two phases when they have three."`
	Amps    int64  `json:"amps" minimum:"1" maximum:"1000" doc:"What the breaker of each circuit allows."`
	Phases  int64  `json:"phases,omitempty" enum:"1,3" default:"1"`
	Outlets *int64 `json:"outlets,omitempty" minimum:"1" maximum:"200" doc:"How many outlets each new PDU has."`
	NoPDUs  bool   `json:"no_pdus,omitempty" doc:"Make no new PDUs: the circuits, with those PDUs of the racks on them that are plugged in nowhere."`
}

// PowerBuildSide is one way that power comes to the racks of a room.
type PowerBuildSide struct {
	Side       string `json:"side,omitempty" maxLength:"8" doc:"The word the room uses for this way, such as A."`
	Source     string `json:"source" minLength:"1" maxLength:"100" doc:"The name of the source. One that is on record is used, and otherwise it is made."`
	SourceKind string `json:"source_kind,omitempty" enum:"ups,utility" default:"ups" doc:"Of a source that is made."`
	RatedW     *int64 `json:"rated_w,omitempty" minimum:"1" maximum:"100000000" doc:"Of a source that is made: what it can give, in watts."`
	Panel      string `json:"panel" minLength:"1" maxLength:"100" doc:"The name of the panel in the room. One that is there is used when this source feeds it, and otherwise it is made."`
}

// PowerBuilt is what came of it: what was made, and what feeds each rack now.
type PowerBuilt struct {
	Sources  []PowerSource    `json:"sources" nullable:"false" doc:"The sources that were made."`
	Panels   []PowerPanel     `json:"panels" nullable:"false" doc:"The panels that were made."`
	Circuits int64            `json:"circuits" doc:"How many circuits were made."`
	PDUs     int64            `json:"pdus" doc:"How many PDUs were made."`
	Plugged  int64            `json:"plugged" doc:"How many PDUs that were there and plugged in nowhere are on a circuit now."`
	Racks    []PowerBuiltRack `json:"racks" nullable:"false"`
}

// PowerBuiltRack is a rack with what feeds it now.
type PowerBuiltRack struct {
	RackID   int64            `json:"rack_id"`
	RackName string           `json:"rack_name"`
	Feeds    []PowerBuiltFeed `json:"feeds" nullable:"false" doc:"One for each side; without a side for which the rack had enough other feeds."`
}

// PowerBuiltFeed is a side of a rack.
type PowerBuiltFeed struct {
	Side       string    `json:"side"`
	Circuit    *PowerRef `json:"circuit" doc:"The circuit that was made for it, or the one of the rack's name that was there with nothing on it; null where the side fed the rack already."`
	NewCircuit bool      `json:"new_circuit"`
	PDU        *PowerRef `json:"pdu" doc:"The PDU on it, or the UPS; null where there is none. One that the person does not see has its level alone."`
	NewPDU     bool      `json:"new_pdu"`
}

// PowerNode is a part of the chain with what it carries.
type PowerNode struct {
	Level string `json:"level" enum:"source,panel,circuit,pdu"`
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	// Parent is the part above: the source of a panel, the panel of a circuit, the circuit of a
	// PDU.
	ParentID *int64 `json:"parent_id" doc:"The part above it: the source of a panel, the panel of a circuit, the circuit of a PDU; null when it is not recorded."`
	// Side is the side of the source it is under.
	Side   string   `json:"side,omitempty" doc:"The side of the source it is under."`
	RatedW *float64 `json:"rated_w" doc:"What it can give, from its rating; null when that is not recorded."`
	LoadW  float64  `json:"load_w" doc:"What it carries now: for a PDU what it measures, or else the share of each device plugged in whose BMC says what it draws; above, the sum of the parts below."`
	// Known is whether anything was read of what it carries: a load of 0 is else the lack of one.
	Known bool `json:"known" doc:"Whether anything says what it carries: a PDU that measures itself, or a device that says what it draws. When false, load_w is 0 because nothing was read."`
	// Measured is whether LoadW of a PDU is its own reading.
	Measured bool  `json:"measured" doc:"For a PDU: load_w is what it measures itself over SNMP."`
	Devices  int64 `json:"devices" doc:"How many devices it feeds, with one power cable or more."`
	Read     int64 `json:"read" doc:"How many of them say what they draw."`
	// WorstW is the most it would carry when one other part fails, and WorstIf that part.
	WorstW  *float64  `json:"worst_w" doc:"The most it would carry when one other part of the chain fails; null when no failure moves load onto it."`
	WorstIf *PowerRef `json:"worst_if,omitempty" doc:"The part whose failure that is."`
	// Where it is: the room of a panel, the rack of a PDU.
	RoomID   *int64 `json:"room_id" doc:"The room of a panel, or of a PDU's rack."`
	RackID   *int64 `json:"rack_id" doc:"The rack of a PDU."`
	RackName string `json:"rack_name,omitempty"`
	// Partial is a part that others hang on too.
	Partial bool `json:"partial,omitempty" doc:"It also feeds something in a place that you do not see. What it carries is told only of a PDU that measures it itself, and devices are those you see."`
	// UPS is what the device of a source says.
	UPS *UPSState `json:"ups,omitempty" doc:"What the UPS of a source says over SNMP, when it is a device that is read."`
}

// UPSState is what a UPS says of itself.
type UPSState struct {
	DeviceID    int64    `json:"device_id"`
	DeviceName  string   `json:"device_name"`
	OnBattery   *bool    `json:"on_battery" doc:"Whether it runs on its battery; null when it does not say."`
	ChargePct   *float64 `json:"charge_pct" doc:"How full its battery is, in percent."`
	MinutesLeft *float64 `json:"minutes_left" doc:"How long its battery would last at the load it has now."`
	LoadPct     *float64 `json:"load_pct" doc:"Its output load, in percent of what it can give."`
	Status      string   `json:"status,omitempty" doc:"What it says it is doing, such as online or on battery."`
	At          *Millis  `json:"at" doc:"When it said so; null when it does not answer."`
}

// RackPower is how much of its budget a rack has left.
type RackPower struct {
	RackID   int64    `json:"rack_id"`
	RackName string   `json:"rack_name"`
	RoomID   int64    `json:"room_id"`
	RoomName string   `json:"room_name"`
	BudgetW  *float64 `json:"budget_w" doc:"Power the rack may draw; null when nobody has said."`
	LoadW    *float64 `json:"load_w" doc:"What its devices draw, of those whose BMC says; null when none does."`
	Read     int64    `json:"read" doc:"How many devices load_w is the sum of."`
	LeftW    *float64 `json:"left_w" doc:"The budget less the load; null without a budget, while nothing says what the devices in it draw, and with devices of others in it."`
	Others   int64    `json:"others,omitempty" doc:"How many devices are in it that you do not see. What they draw is not in load_w."`
}

// PowerChain is the chain from the sources down to the PDUs, with what each part carries.
type PowerChain struct {
	Nodes []PowerNode `json:"nodes" nullable:"false" doc:"Sources, panels, circuits and PDUs, each with its parent."`
	Racks []RackPower `json:"racks" nullable:"false" doc:"What each rack has left of its budget."`
	// OneSource counts the devices with two power cables or more that all come through one part.
	OneSource int64 `json:"one_source" doc:"Devices with two power cables or more that all come through one source, panel, circuit or PDU."`
	// Unplugged counts the PDUs on no circuit.
	Unplugged int64 `json:"unplugged" doc:"PDUs that are on no circuit."`
}

// PowerFailure is what happens when one part of the chain fails.
type PowerFailure struct {
	Failed PowerRef `json:"failed"`
	// Dark are the devices whose power cables all come through it.
	Dark []PowerDevice `json:"dark" nullable:"false" doc:"Devices whose power cables all come through it, which go dark."`
	// OneWay are the devices that had two ways and are left with one.
	OneWay []PowerDevice `json:"one_way" nullable:"false" doc:"Devices that had two ways or more and are left with one."`
	// Loads are the parts left whose load changes, with their rating.
	Loads []PowerShift `json:"loads" nullable:"false" doc:"The parts left whose load changes."`
	// Racks are the racks with a device that goes dark or is left on one way.
	Racks []PowerRackHit `json:"racks" nullable:"false"`
}

// PowerDevice is a device that a failure reaches.
type PowerDevice struct {
	ID       int64    `json:"id"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	RackID   *int64   `json:"rack_id"`
	RackName string   `json:"rack_name,omitempty"`
	RoomID   *int64   `json:"room_id"`
	PowerW   *float64 `json:"power_w" doc:"What it draws; null when its BMC does not say."`
	Cords    int64    `json:"cords" doc:"How many power cables it has."`
	Left     int64    `json:"left" doc:"How many of them still give it power."`
	// SuppliesOut are its power supplies that have a fault and take in no power: their cables count
	// as giving none.
	SuppliesOut []string `json:"supplies_out" nullable:"false" doc:"Its power supplies that have a fault and take in no power, by the names its BMC gives them. Their cables give it none."`
}

// PowerShift is a part whose load changes when another fails.
type PowerShift struct {
	PowerRef
	BeforeW float64  `json:"before_w"`
	AfterW  float64  `json:"after_w"`
	RatedW  *float64 `json:"rated_w"`
}

// PowerRackHit is a rack with devices that a failure reaches.
type PowerRackHit struct {
	RackID   int64  `json:"rack_id"`
	RackName string `json:"rack_name"`
	RoomID   int64  `json:"room_id"`
	Dark     int64  `json:"dark"`
	OneWay   int64  `json:"one_way"`
}

// DeviceFeeds is where a device's power comes from, power cable by power cable.
type DeviceFeeds struct {
	Cords []PowerCord `json:"cords" nullable:"false" doc:"Its power cables, in the order of its ports."`
	// Shared is the part every cord comes through, when they have one.
	Shared *PowerRef `json:"shared,omitempty" doc:"The part that all its cords that give it power come through, when there is one: what takes all of its power with it."`
}

// PowerCord is a power cord of a device and the way to its source.
type PowerCord struct {
	CableID int64  `json:"cable_id"`
	Port    string `json:"port" doc:"The device's port, such as PSU1."`
	// SupplyOut is the power supply at the port when it has a fault and takes in no power.
	SupplyOut string    `json:"supply_out,omitempty" doc:"The power supply at the port, when it has a fault and takes in no power: the cable gives the device none."`
	PDU       *PowerRef `json:"pdu" doc:"The PDU it is plugged into; null when the other end is no PDU."`
	Outlet    string    `json:"outlet,omitempty"`
	Circuit   *PowerRef `json:"circuit"`
	Panel     *PowerRef `json:"panel"`
	Source    *PowerRef `json:"source"`
	Side      string    `json:"side,omitempty"`
}
