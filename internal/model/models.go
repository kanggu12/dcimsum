package model

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
)

// Device models: what each is like as a thing that stands in a rack, entered here once for all its
// devices, or known from the library in the binary (internal/catalog).

// Inlets is how many power supplies a device has.
type Inlets struct {
	PowerInlets *int64 `db:"power_inlets" json:"power_inlets" required:"false" minimum:"1" maximum:"32" doc:"How many power inlets it has, each with a cable of its own; null when nobody has said. Until its BMC names its power supplies, they are PSU1 to PSUn."`
}

// PortGroups are what the ports of a model are for. A rear port of a patch panel is wired to the front
// port at the same place in the list.
var PortGroups = []string{"network", "console", "inlet", "outlet", "front", "rear"}

// ModelPorts is one line of a model's ports: names that count on, written together.
type ModelPorts struct {
	Group string `json:"group" enum:"network,console,inlet,outlet,front,rear" doc:"What they are for: network, console, inlet (power in), outlet (power out), or front and rear of a patch panel."`
	Names string `json:"names" minLength:"1" maxLength:"200" doc:"Their names, a count in brackets: Ethernet1/[1-48] is 48 ports, [01-24] has two digits."`
	Type  string `json:"type,omitempty" maxLength:"60" doc:"What plugs in, by NetBox's name for the type, such as 1000base-t or 10gbase-x-sfpp."`
}

// ModelPortList is a model's ports as one column holds them.
type ModelPortList []ModelPorts

// Value stores the ports as JSON.
func (l ModelPortList) Value() (driver.Value, error) {
	if l == nil {
		return "[]", nil
	}
	b, err := json.Marshal([]ModelPorts(l))
	return string(b), err
}

// Scan reads the JSON the column holds.
func (l *ModelPortList) Scan(src any) error {
	var b []byte
	switch v := src.(type) {
	case string:
		b = []byte(v)
	case []byte:
		b = v
	default:
		return errors.New("ports: not text")
	}
	out := []ModelPorts{}
	if err := json.Unmarshal(b, &out); err != nil {
		return err
	}
	*l = out
	return nil
}

// ModelSpec is what people entered of a model itself. What is null or empty is taken from the library when
// it has the model.
type ModelSpec struct {
	Kind        string        `db:"kind" json:"kind,omitempty" enum:"server,switch,storage,pdu,patch_panel,ups,cooling,sensor,other" doc:"What kind of device it is; left out when nobody has said."`
	PartNumber  string        `db:"part_number" json:"part_number,omitempty" maxLength:"255" doc:"The maker's part number."`
	HeightU     *int64        `db:"height_u" json:"height_u" required:"false" minimum:"0" maximum:"100" doc:"The units one takes; 0 for one that stands along the rack; null when nobody has said."`
	FullDepth   *bool         `db:"full_depth" json:"full_depth" required:"false" doc:"Whether one takes its units on both faces of the rack; null when nobody has said."`
	WeightKG    *float64      `db:"weight_kg" json:"weight_kg" required:"false" exclusiveMinimum:"0" maximum:"10000" doc:"What one weighs as it stands in the rack, in kilograms; null when nobody has said."`
	MaxWatts    *int64        `db:"max_watts" json:"max_watts" required:"false" minimum:"1" maximum:"1000000" doc:"The most power one draws, in watts; null when nobody has said."`
	PowerInlets *int64        `db:"power_inlets" json:"power_inlets" required:"false" minimum:"1" maximum:"32" doc:"How many power inlets one has; null when nobody has said."`
	Airflow     string        `db:"airflow" json:"airflow,omitempty" enum:"front-to-rear,rear-to-front,left-to-right,right-to-left,side-to-rear,rear-to-side,bottom-to-top,top-to-bottom,passive,mixed" doc:"Which way the air goes through it."`
	Ports       ModelPortList `db:"ports" json:"ports,omitempty" nullable:"false" maxItems:"200" doc:"Its ports. A device of the model that nothing is read from has them, so that a cable can be recorded at one by its name. With none, those the library has."`
	// Which model of the library it is, when its own names do not lead there.
	LibraryManufacturer string `db:"library_manufacturer" json:"library_manufacturer,omitempty" maxLength:"255" doc:"The maker of the model of the library that this one is, as the library writes it, where a person has said so."`
	LibraryModel        string `db:"library_model" json:"library_model,omitempty" maxLength:"255" doc:"The name of that model in the library; left out for the one found by the maker and the name."`
}

// Said tells whether anybody entered anything of the model itself.
func (s ModelSpec) Said() bool {
	return s.Kind != "" || s.PartNumber != "" || s.HeightU != nil || s.FullDepth != nil || s.WeightKG != nil || s.MaxWatts != nil || s.PowerInlets != nil || s.Airflow != "" ||
		len(s.Ports) > 0 || s.LibraryModel != ""
}

// Where a value of a model is from.
const (
	FromOwn     = "own"
	FromDevices = "devices"
	FromLibrary = "library"
)

// ModelKnown is what is known of a model beside how its devices are mounted: what was entered here
// before what most of its devices here have, and that before what the library has.
type ModelKnown struct {
	PartNumber  string `json:"part_number,omitempty"`
	MaxWatts    *int64 `json:"max_watts" doc:"The most power one draws, in watts, as entered here or as the library has its power supplies: of several supplies what half of them give. Null when nobody knows."`
	SeenWatts   *int64 `json:"seen_watts" doc:"The most power any of its devices here drew in the last 30 days, in watts, as they said themselves; null when none did."`
	PowerInlets *int64 `json:"power_inlets"`
	PDUOutlets  *int64 `json:"pdu_outlets" doc:"Of a PDU: how many outlets it has."`
	PanelPorts  *int64 `json:"panel_ports" doc:"Of a patch panel: how many pairs of ports it has."`
	Airflow     string `json:"airflow,omitempty"`
	// From is by the names of the fields.
	From map[string]string `json:"from" nullable:"false" doc:"Where each value is from, by the name of its field: own (entered here for the model), devices (as most of its devices here are) or library. A field that is not in it is not known, whatever stands in it."`
	// Library is the model as the library has it, and Likely are guesses, of which nothing is taken.
	Library *LibraryModel  `json:"library,omitempty" doc:"The same model in the library; left out when it has none."`
	Likely  []LibraryModel `json:"likely,omitempty" nullable:"false" doc:"Models of the library that this may be, the closest first, when none is the same. Nothing is taken from them until one is chosen as library_model."`
}

// LibraryModel is a model as the library in the binary has it.
type LibraryModel struct {
	Manufacturer string   `json:"manufacturer"`
	Model        string   `json:"model"`
	PartNumber   string   `json:"part_number,omitempty"`
	Kind         string   `json:"kind"`
	HeightU      *int64   `json:"height_u" doc:"In whole units; null for one that stands in a chassis."`
	FullDepth    bool     `json:"full_depth"`
	WeightKG     *float64 `json:"weight_kg"`
	MaxWatts     *int64   `json:"max_watts"`
	PowerInlets  *int64   `json:"power_inlets"`
	PDUOutlets   *int64   `json:"pdu_outlets"`
	PanelPorts   *int64   `json:"panel_ports"`
	Airflow      string   `json:"airflow,omitempty"`
	// Ports are left out of lists.
	Ports []ModelPorts `json:"ports,omitempty" nullable:"false" doc:"Its ports; only where one model is asked for."`
}

// ModelFacts is everything known of one model, for a new device of it or for finding a place for one.
type ModelFacts struct {
	Manufacturer string `json:"manufacturer"`
	Model        string `json:"model"`
	Devices      int64  `json:"devices" doc:"How many devices here are of it."`
	Kind         string `json:"kind,omitempty" doc:"Left out when not known."`
	// The four that a rack asks for. They are pointers, as 0 units and not known are not the same.
	HeightU   *int64   `json:"height_u" doc:"The units one takes; null when not known."`
	FullDepth *bool    `json:"full_depth" doc:"Null when not known."`
	Bays      int64    `json:"bays" doc:"Into how many bays its units are split, as most of its devices here are; 1 for one as wide as the rack."`
	WeightKG  *float64 `json:"weight_kg" doc:"Null when not known."`
	ModelKnown
	Ports        []ModelPorts `json:"ports" nullable:"false" doc:"Its ports, as entered here or as the library has them."`
	EndOfSale    *string      `json:"end_of_sale" format:"date"`
	EndOfSupport *string      `json:"end_of_support" format:"date"`
}

// ModelGaps are how many devices of a model lack what is known of it, or have it otherwise.
type ModelGaps struct {
	Unweighed   int64 `json:"unweighed" doc:"Devices of it with no weight on record."`
	OtherWeight int64 `json:"other_weight" doc:"Devices whose weight on record is another than the one entered here for the model, or than the library's."`
	OtherHeight int64 `json:"other_height" doc:"Devices whose height on record is another than the one entered here for the model, or than the library's."`
	NoInlets    int64 `json:"no_inlets" doc:"Devices with no number of power inlets on record, of a model whose number is known."`
	Unrecorded  int64 `json:"unrecorded" doc:"Devices with no model on record that say themselves they are of it. Only when asked for with seen."`
}

// ModelMore is what a list of models has of each beside how its devices are mounted.
type ModelMore struct {
	ModelKnown
	ModelGaps
	Own ModelSpec `json:"own" doc:"What was entered here for the model."`
}

// ModelFill asks for what is known of a model to be put into its devices.
type ModelFill struct {
	Manufacturer string `json:"manufacturer,omitempty" maxLength:"255" doc:"The maker, as the list of models has it."`
	Model        string `json:"model" minLength:"1" maxLength:"255"`
	// Fields say what is put in, each for the devices that lack it or have it otherwise.
	Fields []string `json:"fields" minItems:"1" maxItems:"6" nullable:"false" enum:"weight,other_weight,height,inlets,model" doc:"weight: into devices with none; other_weight: into those with another; height: into those with another; inlets: the number of power inlets, into devices with none; model: the maker and the model, into devices that say they are of it and have none on record."`
	DryRun bool     `json:"dry_run,omitempty" doc:"Change nothing, and say what would change."`
	// Items are the devices that were looked at.
	Items []ModelFillItem `json:"items,omitempty" nullable:"false" maxItems:"5000" doc:"Only these devices, each as it was when it was looked at; left out for all of them as they are now."`
}

// ModelFillItem is a device and the version it was looked at.
type ModelFillItem struct {
	ID      int64 `json:"id" minimum:"1"`
	Version int64 `json:"version" minimum:"1"`
}

// ModelFilled is what became of the devices of a model.
type ModelFilled struct {
	Items []ModelFilledDevice `json:"items" nullable:"false" doc:"The devices that changed, or with dry_run would, by their names."`
	Left  []ModelFilledDevice `json:"left" nullable:"false" doc:"The devices that were left as they are, as their new height does not fit where they stand."`
}

// ModelFilledDevice is one device with what changed.
type ModelFilledDevice struct {
	ID        int64         `json:"id"`
	Version   int64         `json:"version" doc:"Its version before the change."`
	Name      string        `json:"name"`
	RackID    *int64        `json:"rack_id"`
	RackName  string        `json:"rack_name,omitempty"`
	RoomName  string        `json:"room_name,omitempty"`
	PositionU *int64        `json:"position_u"`
	Changes   []ModelChange `json:"changes" nullable:"false"`
	// Why is said of one that was left.
	Why string `json:"why,omitempty" doc:"Of one that was left: what is in the way."`
}

// ModelChange is a field of a device before and after, as text; an empty one is none.
type ModelChange struct {
	Field string `json:"field" enum:"weight_kg,height_u,power_inlets,recorded_manufacturer,recorded_model"`
	From  string `json:"from"`
	To    string `json:"to"`
}
