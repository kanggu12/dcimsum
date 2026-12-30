// Package importer moves an inventory in and out of dcimsum: its own JSON file, which another
// installation can read back, and device lists from spreadsheets (CSV, XLSX).
//
// The file names things instead of numbering them. A rack is "Hall A" in "North campus", not
// rack 17: ids only mean something in the database they came from, and a file people edit by
// hand or write from another tool cannot know them.
package importer

import (
	"encoding/json"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Format and Version say what a file is, so that a file of another kind, or of a later version
// this build does not know, is refused instead of half read.
const (
	Format  = "dcimsum"
	Version = 1
)

// Document is an installation's inventory: what people recorded, not what collection saw (that
// comes back by itself) and not users, sessions or settings. Credentials come without their
// secrets; a file that sets a secret may be imported, but an export never writes one.
type Document struct {
	Format     string `json:"format" doc:"Always dcimsum."`
	Version    int    `json:"version" doc:"The version of the file's form; this build reads 1."`
	ExportedAt string `json:"exported_at,omitempty" doc:"When the file was written, RFC 3339."`

	Sites           []Site           `json:"sites,omitempty" nullable:"false"`
	Rooms           []Room           `json:"rooms,omitempty" nullable:"false"`
	RoomObjects     []RoomObject     `json:"room_objects,omitempty" nullable:"false"`
	Roles           []Role           `json:"roles,omitempty" nullable:"false"`
	Teams           []Team           `json:"teams,omitempty" nullable:"false"`
	Racks           []Rack           `json:"racks,omitempty" nullable:"false"`
	SecretStores    []SecretStore    `json:"secret_stores,omitempty" nullable:"false"`
	Credentials     []Credential     `json:"credentials,omitempty" nullable:"false"`
	Gateways        []Gateway        `json:"gateways,omitempty" nullable:"false"`
	AccessPaths     []AccessPath     `json:"access_paths,omitempty" nullable:"false"`
	CredentialRules []CredentialRule `json:"credential_rules,omitempty" nullable:"false"`
	Devices         []Device         `json:"devices,omitempty" nullable:"false"`
	Cables          []Cable          `json:"cables,omitempty" nullable:"false"`
	Prefixes        []Prefix         `json:"prefixes,omitempty" nullable:"false"`
	Reservations    []Reservation    `json:"reservations,omitempty" nullable:"false"`
	// The days kept for models, and the spare parts of the rooms (life.go).
	Models []Model `json:"models,omitempty" nullable:"false"`
	Spares []Spare `json:"spares,omitempty" nullable:"false"`
	// The firmware that is wanted on the models (firmware.go).
	Firmware []Firmware `json:"firmware,omitempty" nullable:"false" doc:"The baselines: which version of the firmware is wanted on every part of a model."`
	// The units of racks that are reserved (reservations.go); Reservations are of addresses.
	RackReservations []RackReservation `json:"rack_reservations,omitempty" nullable:"false"`
	// What the custom fields are that racks and devices have values in (fields.go).
	Fields []FieldDefinition `json:"fields,omitempty" nullable:"false" doc:"The custom fields. One that is here already, by its key, gets the choices and the targets that only the file has."`
	// The chain of power above the PDUs (power.go).
	PowerSources  []PowerSource  `json:"power_sources,omitempty" nullable:"false"`
	PowerPanels   []PowerPanel   `json:"power_panels,omitempty" nullable:"false"`
	PowerCircuits []PowerCircuit `json:"power_circuits,omitempty" nullable:"false"`
}

// Site is a site.
type Site struct {
	// Ref is what the source calls the thing inside, such as site/3, for a source that is followed. The
	// others have one too.
	Ref         string `json:"-"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// Room is a server room of a site.
type Room struct {
	Ref string `json:"-"`
	// Site may be left out when there is only one.
	Site        string `json:"site,omitempty"`
	Name        string `json:"name"`
	WidthMM     int64  `json:"width_mm,omitempty" doc:"The room's size. Left out, a new room starts at 12 by 9 metres and grows to hold the racks put in it, and a room there already keeps its size."`
	DepthMM     int64  `json:"depth_mm,omitempty"`
	TileMM      int64  `json:"tile_mm,omitempty" doc:"Left out, a room there already keeps its tiles, and a new one gets 600 mm."`
	Description string `json:"description,omitempty"`
	// Picture is the background picture of its plan.
	Picture *Picture `json:"picture,omitempty"`
}

// Picture is the picture under a room's plan, with the file itself.
type Picture struct {
	File    []byte `json:"file" doc:"PNG, JPEG or WebP, in base64."`
	XMM     *int64 `json:"x_mm,omitempty" doc:"Where it lies and how wide it is on the floor. Left out, it is put in the middle of the room, as large as it goes in whole."`
	YMM     *int64 `json:"y_mm,omitempty"`
	WidthMM *int64 `json:"width_mm,omitempty"`
	Opacity *int64 `json:"opacity,omitempty" doc:"In percent; 50 when left out."`
}

// RoomObject is something on a floor that is not a rack.
type RoomObject struct {
	// Site and Room may be left out when there is only one.
	Site     string `json:"site,omitempty"`
	Room     string `json:"room,omitempty"`
	Kind     string `json:"kind"`
	Label    string `json:"label,omitempty"`
	XMM      int64  `json:"x_mm"`
	YMM      int64  `json:"y_mm"`
	WMM      int64  `json:"w_mm"`
	DMM      int64  `json:"d_mm"`
	Rotation int64  `json:"rotation,omitempty"`
	Locked   bool   `json:"locked,omitempty"`
	TextSize string `json:"text_size,omitempty" doc:"small, normal, large or huge; normal when left out."`
	Device   string `json:"device,omitempty" doc:"For a cooling unit or a UPS: the name of the device it stands for, of the same kind. For a sensor: the device it is, or is plugged into."`
	Probe    string `json:"probe,omitempty" doc:"For a sensor whose device has several: which of them it is, by the device's name for it."`
}

// Role is a device role.
type Role struct {
	Ref         string `json:"-"`
	Name        string `json:"name"`
	Color       string `json:"color,omitempty"`
	Description string `json:"description,omitempty"`
}

// Team is a team that racks and devices are of. Who is in it and which places it is given are of the installation and
// stay there, as its users do.
type Team struct {
	Ref         string `json:"-"`
	Name        string `json:"name"`
	Mark        string `json:"mark,omitempty" doc:"A few letters for it where its name has no room; left out, a team there already keeps its own."`
	Description string `json:"description,omitempty"`
}

// Rack is a rack in a room.
type Rack struct {
	Ref string `json:"-"`
	// Site and Room may be left out when there is only one.
	Site         string     `json:"site,omitempty"`
	Room         string     `json:"room,omitempty"`
	Name         string     `json:"name"`
	RowLabel     *string    `json:"row_label,omitempty" doc:"Left out, as are rotation, width, depth, height, status, power budget and weight limit, a rack there already keeps its own, and a new rack gets none, 0, 600, 1200, 42, active, none and none."`
	XMM          *int64     `json:"x_mm,omitempty" doc:"Where the rack stands. Left out, a new rack goes in the next free place of a row behind the room's racks, and a rack there already stays where it is."`
	YMM          *int64     `json:"y_mm,omitempty"`
	Rotation     *int64     `json:"rotation,omitempty"`
	WidthMM      int64      `json:"width_mm,omitempty"`
	DepthMM      int64      `json:"depth_mm,omitempty"`
	HeightU      int64      `json:"height_u,omitempty"`
	Status       string     `json:"status,omitempty"`
	PowerBudgetW *int64     `json:"power_budget_w,omitempty" doc:"In watts; 0 says the rack has none."`
	MaxWeightKG  *float64   `json:"max_weight_kg,omitempty" doc:"What the devices in it may weigh together, in kilograms; 0 says the rack has no limit."`
	Description  string     `json:"description,omitempty"`
	Tags         model.Tags `json:"tags,omitempty"`
	Locked       *bool      `json:"locked,omitempty" doc:"Held where it is in the plan editor. Left out, a rack there already stays as it is."`
	Team         *string    `json:"team,omitempty" doc:"The team that it is of; empty for none. Left out, a rack there already keeps its own."`

	Fields model.FieldValues `json:"fields,omitempty" doc:"The values of its custom fields, by their keys; null takes one away, and those left out stay."`
}

// Credential is a credential. Secret and Passphrase are only ever read, never written.
type Credential struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Username string `json:"username,omitempty"`
	Sudo     string `json:"sudo,omitempty"`
	// AuthProtocol and PrivProtocol are how an SNMPv3 user signs and encrypts.
	AuthProtocol string `json:"auth_protocol,omitempty"`
	PrivProtocol string `json:"priv_protocol,omitempty"`
	Description  string `json:"description,omitempty"`
	Secret       string `json:"secret,omitempty" writeOnly:"true"`
	Passphrase   string `json:"passphrase,omitempty" writeOnly:"true"`
	// Store is the secret store that has it, by name, and the rest is where in it.
	Store           string `json:"store,omitempty" doc:"The name of the secret store that has the secret. Left out, a credential that is there already keeps the place it has, unless the file has a secret for it."`
	StorePath       string `json:"store_path,omitempty"`
	StoreField      string `json:"store_field,omitempty"`
	PassphraseField string `json:"store_passphrase_field,omitempty"`
}

// SecretStore is a Vault or an OpenBao that credentials have their secrets in. What signs in to it is never
// written, and has to be given in the installation that the file is read into.
type SecretStore = model.SecretStoreFields

// Gateway is a gateway that access paths begin at. Its token is never written: in the installation that the file is read
// into a new one is made, and the program is started with that.
type Gateway = model.GatewayInput

// AccessPath is a chain of hosts to go through, from a gateway or from the server.
type AccessPath struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Gateway is a pointer so that a file which says nothing of it, as one from before there were gateways, leaves a path
	// where it begins.
	Gateway *string `json:"gateway,omitempty" doc:"The name of the gateway that the path begins at, empty for the server itself."`
	Hops    []Hop   `json:"hops"`
}

// Hop is one host of an access path, and the credential to log in to it with.
type Hop struct {
	Host       string `json:"host"`
	Port       int64  `json:"port,omitempty"`
	Credential string `json:"credential"`
}

// CredentialRule gives a credential to the devices it matches. Value is a role's name for
// match=role, and "site/room" for match=room; otherwise as in the API.
type CredentialRule struct {
	Credential string `json:"credential"`
	Purpose    string `json:"purpose"`
	Match      string `json:"match"`
	Value      string `json:"value,omitempty"`
	Priority   int64  `json:"priority,omitempty"`
}

// Device is a device. On an update, only the fields the file has are changed: a spreadsheet of
// serial numbers does not wipe the addresses of the devices it names.
type Device struct {
	Ref    string `json:"-"`
	Name   string `json:"name"`
	Kind   string `json:"kind,omitempty"`
	Role   string `json:"role,omitempty"`
	Status string `json:"status,omitempty"`
	Team   string `json:"team,omitempty" doc:"The team that it is of. Left out, it is of the one that its rack is of."`
	// Site, Room and Rack say where it is mounted; Room and Site may be left out when the rack's
	// name is the only one of its name.
	Site      string `json:"site,omitempty"`
	Room      string `json:"room,omitempty"`
	Rack      string `json:"rack,omitempty"`
	PositionU *int64 `json:"position_u,omitempty"`
	HeightU   *int64 `json:"height_u,omitempty"`
	Face      string `json:"face,omitempty"`
	FullDepth *bool  `json:"full_depth,omitempty"`
	StandSide string `json:"stand_side,omitempty" doc:"For a device of no height: the side of the rack it stands along, left or right seen from the rear; left out, its name says."`
	// Bays and Bay are the part of the rack's width it takes: bay 2 of 4 for the second of four
	// nodes side by side.
	Bays int64 `json:"bays,omitempty" doc:"Into how many bays its units are split across; left out, a new device is as wide as the rack."`
	Bay  int64 `json:"bay,omitempty" doc:"Which of those bays it is in, 1 the leftmost seen from the front."`
	// WeightKG is left out of an export where nobody has said.
	WeightKG *float64 `json:"weight_kg,omitempty" doc:"In kilograms."`
	// Force mounts the device even where a device before it in the file is: an export says so
	// of a device that was mounted that way on purpose.
	Force bool `json:"force,omitempty" doc:"Mount the device even where a device before it in the file is."`

	HostIP        string `json:"host_ip,omitempty"`
	SSHPort       int64  `json:"ssh_port,omitempty"`
	AccessPath    string `json:"access_path,omitempty"`
	BMCAddress    string `json:"bmc_address,omitempty"`
	BMCProtocol   string `json:"bmc_protocol,omitempty"`
	BMCTLS        string `json:"bmc_tls,omitempty"`
	BMCAccessPath string `json:"bmc_access_path,omitempty"`
	BMCSSHPort    *int64 `json:"bmc_ssh_port,omitempty" doc:"Left out for the usual port."`
	// SNMPAddress is left out when it answers at the host's address.
	SNMPEnabled *bool  `json:"snmp_enabled,omitempty"`
	SNMPAddress string `json:"snmp_address,omitempty"`
	// Credentials are the device's own credentials by purpose (ssh, bmc, snmp), over the rules.
	Credentials map[string]string `json:"credentials,omitempty"`

	Hostname     string     `json:"hostname,omitempty"`
	Manufacturer string     `json:"manufacturer,omitempty"`
	Model        string     `json:"model,omitempty"`
	Serial       string     `json:"serial,omitempty"`
	AssetTag     string     `json:"asset_tag,omitempty"`
	Description  string     `json:"description,omitempty"`
	Tags         model.Tags `json:"tags,omitempty"`

	CollectEnabled     *bool  `json:"collect_enabled,omitempty"`
	SerialLog          bool   `json:"serial_log,omitempty" doc:"Keep what its serial port prints; left out, it is not."`
	CollectIntervalMin *int64 `json:"collect_interval_min,omitempty"`

	// What a PDU can give and how many outlets it has, from its label.
	PDUVolts   *int64 `json:"pdu_volts,omitempty"`
	PDUAmps    *int64 `json:"pdu_amps,omitempty"`
	PDUPhases  int64  `json:"pdu_phases,omitempty"`
	PDUOutlets *int64 `json:"pdu_outlets,omitempty"`

	PowerInlets *int64 `json:"power_inlets,omitempty" doc:"How many power supplies with a cable of their own it has."`

	// How many paired ports a patch panel has, F1 to Fn and R1 to Rn.
	PanelPorts *int64 `json:"panel_ports,omitempty" doc:"For a patch panel: how many pairs of front and rear ports it has."`

	// When it was bought, the last day of its warranty and its support contract (life.go).
	BoughtOn        string `json:"bought_on,omitempty" doc:"Written as 2027-03-31."`
	WarrantyEnds    string `json:"warranty_ends,omitempty" doc:"The last day of its warranty, written as 2027-03-31."`
	SupportContract string `json:"support_contract,omitempty"`
	SupportNumber   string `json:"support_number,omitempty"`

	Fields model.FieldValues `json:"fields,omitempty" doc:"The values of its custom fields, by their keys; null takes one away, and those left out stay."`

	// KindGuessed is a kind that is a guess (from the words of a NetBox role or type): it is given
	// to a new device and does not change the kind of one that is there, which people set.
	KindGuessed bool `json:"-"`

	// row is the row of the sheet it was read from, 0 for one of no sheet.
	row int

	// Has names the fields the source gave, by their JSON names; an update changes only these.
	// Read from JSON it is filled in by itself; a spreadsheet fills it with its mapped columns.
	Has map[string]bool `json:"-"`
}

// UnmarshalJSON reads a device and notes which fields it had.
func (d *Device) UnmarshalJSON(b []byte) error {
	type plain Device
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(b, &keys); err != nil {
		return err
	}
	p.Has = make(map[string]bool, len(keys))
	for k := range keys {
		p.Has[k] = true
	}
	*d = Device(p)
	return nil
}

// Cable is a cable between two ports.
type Cable struct {
	Ref         string   `json:"-"`
	Kind        string   `json:"kind,omitempty"`
	Status      string   `json:"status,omitempty"`
	LengthM     *float64 `json:"length_m,omitempty"`
	Color       string   `json:"color,omitempty"`
	Label       string   `json:"label,omitempty"`
	Description string   `json:"description,omitempty"`
	A           End      `json:"a"`
	// B is left out when the other end is not on record.
	B *End `json:"b,omitempty"`
	// AWas and BWas are the names the source gives the ports of the two ends, where they come over
	// named otherwise: NetBox's names of a patch panel's ports, which are F1 and R1 here. A cable
	// taken in before under those names, by a dcimsum that did not read pairs, is found by them.
	AWas, BWas string `json:"-"`
}

// End is a port of a device, by the device's name.
type End struct {
	Device string `json:"device"`
	Port   string `json:"port"`
}

// Prefix is a network of the address plan.
type Prefix struct {
	Ref         string   `json:"-"`
	CIDR        string   `json:"cidr"`
	Name        string   `json:"name,omitempty"`
	VLAN        *int64   `json:"vlan,omitempty"`
	VLANName    string   `json:"vlan_name,omitempty"`
	Gateway     string   `json:"gateway,omitempty"`
	DHCPStart   string   `json:"dhcp_start,omitempty"`
	DHCPEnd     string   `json:"dhcp_end,omitempty"`
	DNS         []string `json:"dns,omitempty" nullable:"false"`
	Site        string   `json:"site,omitempty"`
	Description string   `json:"description,omitempty"`
}

// Reservation is an address set aside by hand.
type Reservation struct {
	Ref         string `json:"-"`
	Address     string `json:"address"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	Device      string `json:"device,omitempty"`
}

// tidyNames takes the spaces off the ends of every name in the file, and of every place that
// points at one: they are stored without (store.tidyName), so "Seoul " written the same way all
// through a file would be a site that its own rooms did not find.
func (d *Document) tidyNames() {
	trim := func(names ...*string) {
		for _, n := range names {
			*n = strings.TrimSpace(*n)
		}
	}
	for i := range d.Sites {
		trim(&d.Sites[i].Name)
	}
	for i := range d.Rooms {
		trim(&d.Rooms[i].Site, &d.Rooms[i].Name)
	}
	for i := range d.RoomObjects {
		trim(&d.RoomObjects[i].Site, &d.RoomObjects[i].Room)
	}
	for i := range d.Teams {
		trim(&d.Teams[i].Name, &d.Teams[i].Mark)
	}
	for i := range d.Roles {
		trim(&d.Roles[i].Name)
	}
	for i := range d.Racks {
		trim(&d.Racks[i].Site, &d.Racks[i].Room, &d.Racks[i].Name)
	}
	for i := range d.Credentials {
		trim(&d.Credentials[i].Name, &d.Credentials[i].Store)
	}
	for i := range d.SecretStores {
		trim(&d.SecretStores[i].Name)
	}
	for i := range d.Gateways {
		trim(&d.Gateways[i].Name)
	}
	for i := range d.AccessPaths {
		trim(&d.AccessPaths[i].Name)
		if g := d.AccessPaths[i].Gateway; g != nil {
			trim(g)
		}
		for k := range d.AccessPaths[i].Hops {
			trim(&d.AccessPaths[i].Hops[k].Credential)
		}
	}
	for i := range d.CredentialRules {
		r := &d.CredentialRules[i]
		trim(&r.Credential)
		switch r.Match {
		case "role":
			trim(&r.Value)
		case "room":
			// "site/room": the two names, each with its own spaces.
			site, room, two := strings.Cut(r.Value, "/")
			trim(&site, &room)
			if r.Value = site; two {
				r.Value += "/" + room
			}
		}
	}
	for i := range d.Devices {
		v := &d.Devices[i]
		trim(&v.Name, &v.Role, &v.Team, &v.Site, &v.Room, &v.Rack, &v.AccessPath, &v.BMCAccessPath)
		for purpose, name := range v.Credentials {
			v.Credentials[purpose] = strings.TrimSpace(name)
		}
	}
	for i := range d.Cables {
		trim(&d.Cables[i].A.Device)
		if d.Cables[i].B != nil {
			trim(&d.Cables[i].B.Device)
		}
	}
	for i := range d.Prefixes {
		trim(&d.Prefixes[i].Name, &d.Prefixes[i].Site)
	}
	for i := range d.Reservations {
		trim(&d.Reservations[i].Name, &d.Reservations[i].Device)
	}
	for i := range d.Models {
		trim(&d.Models[i].Manufacturer, &d.Models[i].Model)
	}
	for i := range d.Spares {
		trim(&d.Spares[i].Site, &d.Spares[i].Room, &d.Spares[i].Name)
	}
	for i := range d.Firmware {
		trim(&d.Firmware[i].Part, &d.Firmware[i].Manufacturer, &d.Firmware[i].Model, &d.Firmware[i].Version)
	}
	for i := range d.RackReservations {
		trim(&d.RackReservations[i].Site, &d.RackReservations[i].Room, &d.RackReservations[i].Rack, &d.RackReservations[i].Name)
	}
	d.tidyPower()
}
