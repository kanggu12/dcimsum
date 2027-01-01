// Package model has the things dcimsum keeps: where equipment stands, what it is, how to reach it,
// and what collection saw. The same types are stored and sent over the API, so a column and its
// field cannot drift apart: the store maps columns to fields by their db tags, and a test checks
// that every column of the schema has a field.
//
// A type ending in Input is what a client sends to create or replace a thing; the type without the
// suffix is what it gets back, with the id, version and times the server keeps.
package model

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
)

// Millis is a time as whole milliseconds since 1970 in UTC. It is stored as a number, so that
// every query compares times as numbers, and sent as RFC 3339 text, which every client reads.
type Millis int64

// Now is the current time as Millis.
func Now() Millis { return Millis(time.Now().UnixMilli()) }

// Time is m as a time.Time in UTC.
func (m Millis) Time() time.Time { return time.UnixMilli(int64(m)).UTC() }

// MarshalJSON writes m as RFC 3339 text with milliseconds.
func (m Millis) MarshalJSON() ([]byte, error) {
	return json.Marshal(m.Time().Format("2006-01-02T15:04:05.000Z07:00"))
}

// UnmarshalJSON reads RFC 3339 text, as MarshalJSON writes it.
func (m *Millis) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return err
	}
	*m = Millis(t.UnixMilli())
	return nil
}

// Schema tells the API description that a Millis is a date-time string, not a number.
func (Millis) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{Type: huma.TypeString, Format: "date-time"}
}

// Tags are short words that group things, stored as a JSON array in one column.
type Tags []string

// Value stores tags as a JSON array; no tags is an empty array, never NULL, as the schema checks.
func (t Tags) Value() (driver.Value, error) {
	if t == nil {
		return "[]", nil
	}
	plain := make([]string, len(t))
	for i, tag := range t {
		// PostgreSQL reads no JSON with a zero byte in it.
		plain[i] = strings.ReplaceAll(tag, "\x00", "")
	}
	b, err := json.Marshal(plain)
	return string(b), err
}

// Scan reads the JSON array the column holds.
func (t *Tags) Scan(src any) error {
	var b []byte
	switch v := src.(type) {
	case string:
		b = []byte(v)
	case []byte:
		b = v
	default:
		return errors.New("tags: not text")
	}
	var out []string
	if err := json.Unmarshal(b, &out); err != nil {
		return err
	}
	// An empty array reads as an empty list, so the API sends [] and never null.
	if out == nil {
		out = []string{}
	}
	*t = out
	return nil
}

// RawJSON is a JSON value kept as it is, for facts and the rows in the audit log.
type RawJSON json.RawMessage

// MarshalJSON writes the value as it is; an empty one is null.
func (r RawJSON) MarshalJSON() ([]byte, error) {
	if len(r) == 0 {
		return []byte("null"), nil
	}
	return r, nil
}

// UnmarshalJSON keeps a copy of the value.
func (r *RawJSON) UnmarshalJSON(b []byte) error {
	*r = append((*r)[:0], b...)
	return nil
}

// Value stores the JSON text; an empty value is NULL.
func (r RawJSON) Value() (driver.Value, error) {
	if len(r) == 0 {
		return nil, nil
	}
	return string(r), nil
}

// Scan reads JSON text, or NULL as an empty value.
func (r *RawJSON) Scan(src any) error {
	switch v := src.(type) {
	case nil:
		*r = nil
	case string:
		*r = RawJSON(v)
	case []byte:
		*r = append(RawJSON(nil), v...)
	default:
		return errors.New("json: not text")
	}
	return nil
}

// Schema tells the API description that the value can be any JSON.
func (RawJSON) Schema(huma.Registry) *huma.Schema { return &huma.Schema{} }

// Meta is what every edited thing has besides its own fields. Version counts the changes: a
// change names the version it was made from, and the store refuses it when that is not the
// version stored any more, instead of overwriting what someone else saved in between.
type Meta struct {
	ID        int64  `db:"id" json:"id"`
	Version   int64  `db:"version" json:"version"`
	CreatedAt Millis `db:"created_at" json:"created_at"`
	UpdatedAt Millis `db:"updated_at" json:"updated_at"`
}

// The six states of a device or rack, as the people who used the earlier tool settled them.
var Statuses = []string{"active", "planned", "staged", "offline", "decommissioning", "failed"}

// SiteInput is a site: a building or campus with server rooms.
type SiteInput struct {
	Name        string `db:"name" json:"name" minLength:"1" maxLength:"100"`
	Description string `db:"description" json:"description,omitempty" maxLength:"10000"`
}

// Site is a stored site.
type Site struct {
	Meta
	SiteInput
	// Rooms is how many server rooms the site has.
	Rooms int64 `db:"-" json:"rooms"`
}

// RoomInput is a server room: a floor of a size, drawn on a grid of raised-floor tiles.
type RoomInput struct {
	SiteID      int64  `db:"site_id" json:"site_id" minimum:"1"`
	Name        string `db:"name" json:"name" minLength:"1" maxLength:"100"`
	WidthMM     int64  `db:"width_mm" json:"width_mm" minimum:"1000" maximum:"1000000" doc:"Width of the floor in millimetres, along x."`
	DepthMM     int64  `db:"depth_mm" json:"depth_mm" minimum:"1000" maximum:"1000000" doc:"Depth of the floor in millimetres, along y."`
	TileMM      int64  `db:"tile_mm" json:"tile_mm,omitempty" minimum:"100" maximum:"5000" default:"600" doc:"Size of a floor tile, the grid of the plan."`
	Description string `db:"description" json:"description,omitempty" maxLength:"10000"`
}

// Room is a stored server room.
type Room struct {
	Meta
	RoomInput
	SiteName string `db:"-" json:"site_name"`
	Racks    int64  `db:"-" json:"racks"`
	// Picture is the background picture of its plan, when it has one.
	Picture *RoomPicture `db:"-" json:"picture,omitempty" doc:"The picture under the plan; left out for a room without one. The file itself is at /rooms/{id}/picture."`
}

// RoomPictureInput is where the picture under a plan lies on the floor, and how faint it is.
type RoomPictureInput struct {
	XMM     int64 `db:"x_mm" json:"x_mm" minimum:"-1000000" maximum:"2000000" doc:"Its left edge on the floor, in millimetres."`
	YMM     int64 `db:"y_mm" json:"y_mm" minimum:"-1000000" maximum:"2000000" doc:"Its top edge on the floor, in millimetres."`
	WidthMM int64 `db:"width_mm" json:"width_mm" minimum:"10" maximum:"2000000" doc:"How wide it is on the floor, in millimetres; its depth follows."`
	Opacity int64 `db:"opacity" json:"opacity" minimum:"5" maximum:"100" doc:"In percent."`
}

// RoomPicture is what is stored of the picture under a plan, without the file. Its id is the
// room's.
type RoomPicture struct {
	Meta
	RoomPictureInput
	Type string `db:"type" json:"type" enum:"image/png,image/jpeg,image/webp"`
	WPx  int64  `db:"w_px" json:"w_px"`
	HPx  int64  `db:"h_px" json:"h_px"`
	Hash string `db:"hash" json:"hash" doc:"What the file is known by; another file has another."`
}

// PhotoInput is what a person says of a photo.
type PhotoInput struct {
	Caption string `db:"caption" json:"caption" maxLength:"500" doc:"What is to be seen on it."`
}

// Photo is what is stored of a photo of a rack or a device, without its files.
type Photo struct {
	Meta
	PhotoInput
	// DeviceID is the device it is of; nil for a photo of a rack.
	DeviceID *int64 `db:"device_id" json:"device_id" doc:"The device it is of; null for a photo of a rack."`
	// RackID is the rack it is of, or the one its device is in: filled in from the device then.
	RackID *int64 `db:"rack_id" json:"rack_id" doc:"The rack it is of, or the one its device is in; null for a device in no rack."`
	Type   string `db:"type" json:"type" enum:"image/png,image/jpeg,image/webp"`
	WPx    int64  `db:"w_px" json:"w_px" doc:"Its width in pixels, as it is seen."`
	HPx    int64  `db:"h_px" json:"h_px"`
	Bytes  int64  `db:"bytes" json:"bytes" doc:"The size of the file."`
	Hash   string `db:"hash" json:"hash" doc:"What the file is known by. A photo's file never changes."`
	By     string `db:"created_by" json:"created_by" doc:"Who added it."`
	// The names of where it is, for lists.
	DeviceName string `db:"-" json:"device_name"`
	RackName   string `db:"-" json:"rack_name"`
	RoomID     *int64 `db:"-" json:"room_id" doc:"The room of that rack."`
	RoomName   string `db:"-" json:"room_name"`
}

// TextSizes is how big the words of a label or of an area are drawn on the plan.
var TextSizes = []string{"small", "normal", "large", "huge"}

// Kinds of the things on a floor that are not racks.
var RoomObjectKinds = []string{"cooling", "ups", "door", "column", "wall", "zone", "label", "other", "tile", "tray", "panel", "fan", "sensor", "ramp", "arrow"}

// RoomObjectInput is something on a floor that is not a rack.
type RoomObjectInput struct {
	RoomID   int64  `db:"room_id" json:"room_id" minimum:"1"`
	Kind     string `db:"kind" json:"kind" enum:"cooling,ups,door,column,wall,zone,label,other,tile,tray,panel,fan,sensor,ramp,arrow" doc:"tile is a perforated floor tile, tray a cable tray overhead, panel a distribution panel, fan an air circulator; an arrow points along x before it is turned."`
	Label    string `db:"label" json:"label,omitempty" maxLength:"100"`
	XMM      int64  `db:"x_mm" json:"x_mm" minimum:"-1000000" maximum:"2000000"`
	YMM      int64  `db:"y_mm" json:"y_mm" minimum:"-1000000" maximum:"2000000"`
	WMM      int64  `db:"w_mm" json:"w_mm" minimum:"1" maximum:"1000000"`
	DMM      int64  `db:"d_mm" json:"d_mm" minimum:"1" maximum:"1000000"`
	Rotation int64  `db:"rotation" json:"rotation,omitempty" enum:"0,90,180,270"`
	Locked   bool   `db:"locked" json:"locked" required:"false" doc:"Held where it is in the plan editor, which does not move, resize or delete it until it is unlocked. A request does."`
	TextSize string `db:"text_size" json:"text_size,omitempty" enum:"small,normal,large,huge" default:"normal" doc:"How big the words of a label or of an area are drawn."`
	DeviceID *int64 `db:"device_id" json:"device_id" required:"false" minimum:"1" doc:"For a cooling unit or a UPS: the device it is, of the same kind, whose readings the plan shows with it. For a sensor: the device it is, or the one it is plugged into: a sensor, a PDU, a UPS or a cooling unit."`
	Probe    string `db:"probe" json:"probe,omitempty" maxLength:"200" doc:"For a sensor whose device has several: which of them it is, by the name the device has for it. Empty is all that the device has."`
}

// RoomObject is a stored floor object.
type RoomObject struct {
	Meta
	RoomObjectInput
}

// RackInput is a rack on a floor. x and y are the corner with the smallest values, before the
// rack is turned; rotation turns it about its middle.
type RackInput struct {
	RoomID       int64    `db:"room_id" json:"room_id" minimum:"1"`
	Name         string   `db:"name" json:"name" minLength:"1" maxLength:"100"`
	RowLabel     string   `db:"row_label" json:"row_label,omitempty" maxLength:"50"`
	XMM          int64    `db:"x_mm" json:"x_mm" minimum:"-1000000" maximum:"2000000"`
	YMM          int64    `db:"y_mm" json:"y_mm" minimum:"-1000000" maximum:"2000000"`
	Rotation     int64    `db:"rotation" json:"rotation,omitempty" enum:"0,90,180,270"`
	WidthMM      int64    `db:"width_mm" json:"width_mm,omitempty" minimum:"100" maximum:"3000" default:"600"`
	DepthMM      int64    `db:"depth_mm" json:"depth_mm,omitempty" minimum:"100" maximum:"3000" default:"1200"`
	HeightU      int64    `db:"height_u" json:"height_u,omitempty" minimum:"1" maximum:"100" default:"42"`
	Status       string   `db:"status" json:"status,omitempty" enum:"active,planned,staged,offline,decommissioning,failed" default:"active"`
	PowerBudgetW *int64   `db:"power_budget_w" json:"power_budget_w" required:"false" minimum:"1" doc:"Power the rack may draw, in watts; null when nobody has said."`
	MaxWeightKG  *float64 `db:"max_weight_kg" json:"max_weight_kg" required:"false" exclusiveMinimum:"0" maximum:"100000" doc:"What the devices in the rack may weigh together, in kilograms; null when nobody has said."`
	Description  string   `db:"description" json:"description,omitempty" maxLength:"10000"`
	Tags         Tags     `db:"tags" json:"tags,omitempty" nullable:"false" maxItems:"50"`
	Locked       bool     `db:"locked" json:"locked" required:"false" doc:"Held where it is in the plan editor, which does not move, resize or delete it until it is unlocked. A request does."`
	// Whose it is (teams.go).
	Owner
	// Its custom fields (fields.go).
	Fields FieldValues `db:"-" json:"fields,omitempty" doc:"The values of the custom fields of racks, by their keys (/fields). Left out of a change, they stay; otherwise these are all there are, and one left out or null is taken away."`
}

// Rack is a stored rack.
type Rack struct {
	Meta
	RackInput
	RoomName string `db:"-" json:"room_name"`
	// Whose it is, and what a person who does not see everything is not shown of it (teams.go).
	RackOfOthers
	// UsedU is how many units mounted devices take, counting a unit once on each face.
	UsedU   int64 `db:"-" json:"used_u"`
	Devices int64 `db:"-" json:"devices"`
	// WeightKG is a sum over those of its devices whose weight is recorded, so it comes with how many
	// are left out of it.
	WeightKG  *float64 `db:"-" json:"weight_kg" required:"false" doc:"What the devices in it weigh together, in kilograms, of those whose weight is recorded; null when none is."`
	Unweighed int64    `db:"-" json:"unweighed" doc:"How many devices in it have no weight recorded."`
	// WorstStatus is the worst status of its devices, the rack's own left out.
	WorstStatus string `db:"-" json:"worst_status" doc:"The worst status of the devices in it; empty for a rack without any."`
	// WorstHealth is the worst that is open on its devices and nobody has said they know of.
	WorstHealth string `db:"-" json:"worst_health" doc:"The worst health of the devices in it, critical or warning; ok when nothing is wrong that is known of, unknown when nothing is known of any, and empty for a rack without devices."`
	// OwnHealth is what is open on the rack itself and on none of its devices, as a check at the rack
	// that is overdue: the devices' health does not say it.
	OwnHealth string   `db:"-" json:"own_health" enum:",warning,critical" doc:"The worst issue open on the rack itself and not on a device in it, such as a check at the rack that is overdue (check.overdue), that nobody has said they know of; empty when there is none."`
	OwnIssues []string `db:"-" json:"own_issues" nullable:"false" doc:"The kinds of those issues, as the codes in /issues."`
	// What is reserved in it counts toward what is left of it (space.go).
	Reservations int64   `db:"-" json:"reservations" doc:"How many reservations there are in it."`
	ReservedU    int64   `db:"-" json:"reserved_u" doc:"How many units are reserved that no device takes; they are not in used_u."`
	ReservedW    float64 `db:"-" json:"reserved_w" doc:"What the devices they are reserved for will draw together, in watts, of those reservations that say so."`
	ReservedKG   float64 `db:"-" json:"reserved_kg" doc:"What those will weigh together, in kilograms."`
	// PDUPowerW is there for a rack whose PDUs all measure: what it draws, with the switches and all else
	// in it that has no BMC. Of any other rack the devices added up are the best there is.
	PDUPowerW *float64 `db:"-" json:"pdu_power_w" required:"false" doc:"What the rack's PDUs measure together, when all of them do and they feed all of it and no other rack; null otherwise, and then its power is its devices added up."`
	// Stats are worked out from what collection saw, so they come only where they are asked for.
	Stats *RackStats `db:"-" json:"stats,omitempty" doc:"What the rack's devices say together, when the list is asked for with stats."`
}

// RackStats is what the devices of a rack say together.
type RackStats struct {
	PowerW    *float64 `json:"power_w" required:"false" doc:"What the rack draws: what its PDUs measure when all of them do and feed no other rack, or else its devices added up, of those whose BMC says; null when neither is known."`
	PowerRead int64    `json:"power_read" doc:"How many of its devices say what they draw."`
	// PowerMetered is that power_w is what the PDUs measure, with all in the rack that has no BMC.
	PowerMetered bool     `json:"power_metered" doc:"Whether power_w is what the rack's PDUs measure and not its devices added up."`
	InletMaxC    *float64 `json:"inlet_max_c" required:"false" doc:"The warmest air a device in it takes in, in degrees Celsius."`
	Critical     int64    `json:"critical" doc:"Devices with a critical issue open, or recorded as failed."`
	Warning      int64    `json:"warning" doc:"Devices with a warning open and nothing critical."`
	Drift        int64    `json:"drift" doc:"Devices whose record disagrees with what collection saw."`
	Failing      int64    `json:"failing" doc:"Devices whose last collection failed."`
}

// RackUplink is a port of a device in a rack that is joined to something outside it.
type RackUplink struct {
	DeviceID   int64  `json:"device_id"`
	DeviceName string `json:"device_name"`
	DeviceKind string `json:"device_kind"`
	Port       string `json:"port"`
	// State and SpeedMbps are what the interface says, when the device is collected over SSH.
	State     string `json:"state,omitempty"`
	SpeedMbps *int64 `json:"speed_mbps" required:"false"`
	PeerID    *int64 `json:"peer_id" required:"false" doc:"The device at the other end, when it is a recorded one."`
	PeerName  string `json:"peer_name"`
	PeerPort  string `json:"peer_port"`
	PeerRack  string `json:"peer_rack,omitempty"`
	// CableID is the recorded cable, and Seen whether LLDP sees a neighbor at the port.
	CableID     *int64 `json:"cable_id" required:"false" doc:"The recorded cable; null for a link only LLDP saw."`
	CableKind   string `json:"cable_kind,omitempty"`
	CableStatus string `json:"cable_status,omitempty"`
	Seen        bool   `json:"seen" doc:"Whether LLDP sees a neighbor at the port."`
	SeenPeer    string `json:"seen_peer,omitempty" doc:"The device LLDP sees there, when it is another than the cable's."`
}

// PDULoad is what is plugged into a PDU, and what that draws against what the PDU can give.
type PDULoad struct {
	RatedW *float64 `json:"rated_w" required:"false" doc:"What the PDU can give, from its rated volts, amps and phases; null when they are not recorded."`
	Count  *int64   `json:"count" required:"false" doc:"How many outlets the PDU has; null when it is not recorded."`
	LoadW  float64  `json:"load_w" doc:"What the devices plugged in draw from this PDU: a device's power is split evenly over its power cables, but for those in a power supply that is out."`
	AloneW float64  `json:"alone_w" doc:"What this PDU would carry if it fed these devices alone, as when the PDU of their other cables fails."`
	Read   int64    `json:"read" doc:"How many of the outlets have a device whose BMC says what it draws."`

	MeasuredW  *float64 `json:"measured_w" required:"false" doc:"What the PDU itself measures, all its outlets together, read over SNMP; null when it is not read or no longer answers."`
	MeasuredA  *float64 `json:"measured_a" required:"false" doc:"The current of its phase that carries the most."`
	MeasuredAt *Millis  `json:"measured_at" required:"false" doc:"When the PDU said so."`

	Outlets []PDUOutlet `json:"outlets" nullable:"false" doc:"The outlets with a power cable in them, in order."`

	// Switchable, SwitchCode and SwitchWhy say whether an order can switch its outlets (ops.go).
	Switchable bool   `json:"switchable" doc:"dcimsum can switch its outlets: it has SNMP turned on and a credential for switching outlets (snmp_write)."`
	SwitchCode string `json:"switch_why_code,omitempty" enum:"no_snmp,no_udp,no_credential,no_write_credential,unconfirmed,unsupported,not_collecting,other" doc:"Why its outlets cannot be switched, as why_code of an outlet of POST /power/outlets."`
	SwitchWhy  string `json:"switch_why,omitempty" doc:"The same in an English sentence."`
}

// PDUOutlet is an outlet with a power cable in it.
type PDUOutlet struct {
	Port       string   `json:"port"`
	CableID    int64    `json:"cable_id"`
	Label      string   `json:"label,omitempty"`
	DeviceID   int64    `json:"device_id"`
	DeviceName string   `json:"device_name"`
	DeviceKind string   `json:"device_kind"`
	DevicePort string   `json:"device_port"`
	SupplyOut  string   `json:"supply_out,omitempty" doc:"The device's power supply at that port, when it has a fault and takes in no power: the cable gives the device none."`
	PowerW     *float64 `json:"power_w" required:"false" doc:"What the whole device draws; null when its BMC does not say."`
	Cords      int64    `json:"cords" doc:"How many power cables the device has, on this PDU and others."`
	MeasuredW  *float64 `json:"measured_w" required:"false" doc:"What the PDU measures at this outlet; null when it does not measure each."`
	State      string   `json:"state,omitempty" enum:"on,off" doc:"Whether the PDU has the outlet switched on; left out when it does not say."`
}

// WorstFirst is the statuses of a device or rack from the worst to the best: what is made of
// several things shows the worst of theirs.
var WorstFirst = []string{"failed", "decommissioning", "offline", "staged", "planned", "active"}

// DeviceRoleInput is what a kind of device is for, in the words of those who run it.
type DeviceRoleInput struct {
	Name        string `db:"name" json:"name" minLength:"1" maxLength:"100"`
	Color       string `db:"color" json:"color,omitempty" pattern:"^(#[0-9a-fA-F]{6})?$" doc:"A color for the plan, as #rrggbb."`
	Description string `db:"description" json:"description,omitempty" maxLength:"10000"`
}

// DeviceRole is a stored role.
type DeviceRole struct {
	Meta
	DeviceRoleInput
	Devices int64 `db:"-" json:"devices"`
}

// Kinds of device. The kind decides which ways of collecting apply.
var DeviceKinds = []string{"server", "switch", "storage", "pdu", "patch_panel", "ups", "cooling", "sensor", "other"}

// DeviceInput is a device: what it is, where it is mounted, and how to reach it.
type DeviceInput struct {
	Name   string `db:"name" json:"name" minLength:"1" maxLength:"100" doc:"The name people call it by. Unique."`
	Kind   string `db:"kind" json:"kind" enum:"server,switch,storage,pdu,patch_panel,ups,cooling,sensor,other"`
	RoleID *int64 `db:"role_id" json:"role_id" required:"false" minimum:"1"`
	Status string `db:"status" json:"status,omitempty" enum:"active,planned,staged,offline,decommissioning,failed" default:"active"`
	RackID *int64 `db:"rack_id" json:"rack_id" required:"false" minimum:"1"`
	// PositionU is the lowest unit the device takes in its rack; null when it is in the rack but
	// not in a unit (a vertical PDU, or one not placed yet).
	PositionU *int64 `db:"position_u" json:"position_u" required:"false" minimum:"1" maximum:"100"`
	// HeightU is 0 for a device that takes no unit (a PDU along the side of the rack), so a 0 is
	// written out as any other height is.
	HeightU   int64  `db:"height_u" json:"height_u" required:"false" minimum:"0" maximum:"100" default:"1"`
	Face      string `db:"face" json:"face,omitempty" enum:"front,rear" default:"front"`
	FullDepth bool   `db:"full_depth" json:"full_depth" required:"false" doc:"Takes the unit on both faces of the rack. Left out, true."`
	// StandSide is for a device of no height, which stands along the rack at its rear.
	StandSide string `db:"stand_side" json:"stand_side,omitempty" enum:"auto,left,right" default:"auto" doc:"For a device of no height, as a vertical PDU: which side of the rack it stands along, seen from the rear. auto goes by its name (one that ends in -l or -right is on that side) and then to the side with fewer."`
	// Bays and Bay are for devices that share their units side by side: the nodes of a chassis
	// (2U with four nodes across is four devices, 2 units high, in bays 1 to 4 of 4) and
	// half-width gear. A device as wide as the rack is in bay 1 of 1.
	Bays int64 `db:"bays" json:"bays,omitempty" minimum:"1" maximum:"24" default:"1" doc:"Into how many bays its units are split across; 1 for a device as wide as the rack."`
	Bay  int64 `db:"bay" json:"bay,omitempty" minimum:"1" maximum:"24" default:"1" doc:"Which of those bays it is in, 1 the leftmost seen from the front of the rack."`
	// WeightKG is the device as it stands in the rack, with what is in it.
	WeightKG *float64 `db:"weight_kg" json:"weight_kg" required:"false" exclusiveMinimum:"0" maximum:"10000" doc:"What it weighs, in kilograms; null when nobody has said."`

	HostIP          *string `db:"host_ip" json:"host_ip" required:"false" format:"ip" doc:"The address to reach the device's operating system over SSH."`
	SSHPort         int64   `db:"ssh_port" json:"ssh_port,omitempty" minimum:"1" maximum:"65535" default:"22"`
	AccessPathID    *int64  `db:"access_path_id" json:"access_path_id" required:"false" minimum:"1" doc:"Hosts to go through to reach host_ip; null to reach it straight."`
	BMCAddress      *string `db:"bmc_address" json:"bmc_address" required:"false" maxLength:"255" doc:"The BMC's address (IP or name, with :port for a port that is not the usual)."`
	BMCProtocol     string  `db:"bmc_protocol" json:"bmc_protocol,omitempty" enum:"auto,redfish,ipmi,none" default:"auto"`
	BMCTLS          string  `db:"bmc_tls" json:"bmc_tls,omitempty" enum:"pin,verify,insecure" default:"pin"`
	BMCAccessPathID *int64  `db:"bmc_access_path_id" json:"bmc_access_path_id" required:"false" minimum:"1"`
	// BMCSSHPort is for a BMC whose command line was moved, or stands behind a forwarded port.
	BMCSSHPort *int64 `db:"bmc_ssh_port" json:"bmc_ssh_port" required:"false" minimum:"1" maximum:"65535" doc:"The port the BMC has its command line at over SSH, for the BMC console and the serial port over SSH; null for the usual one: 22, and 2200 for the serial port of OpenBMC."`
	// SNMP goes over UDP, which a gateway passes on and no SSH host does.
	SNMPEnabled bool    `db:"snmp_enabled" json:"snmp_enabled" required:"false" doc:"Read the device over SNMP, as switches and PDUs are. The SNMP credential it gets says which version."`
	SNMPAddress *string `db:"snmp_address" json:"snmp_address" required:"false" maxLength:"255" doc:"Where it answers SNMP (IP or name, with :port for a port that is not 161); null for host_ip. It is reached from the gateway of access_path_id when that path has one, and from this server otherwise."`

	RecordedHostname     string `db:"recorded_hostname" json:"recorded_hostname,omitempty" maxLength:"255"`
	RecordedManufacturer string `db:"recorded_manufacturer" json:"recorded_manufacturer,omitempty" maxLength:"255"`
	RecordedModel        string `db:"recorded_model" json:"recorded_model,omitempty" maxLength:"255"`
	RecordedSerial       string `db:"recorded_serial" json:"recorded_serial,omitempty" maxLength:"255"`
	AssetTag             string `db:"asset_tag" json:"asset_tag,omitempty" maxLength:"100"`
	Description          string `db:"description" json:"description,omitempty" maxLength:"10000"`
	Tags                 Tags   `db:"tags" json:"tags,omitempty" nullable:"false" maxItems:"50"`

	CollectEnabled     bool   `db:"collect_enabled" json:"collect_enabled" required:"false" doc:"Collect from this device on the schedule. Left out, true."`
	SerialLog          bool   `db:"serial_log" json:"serial_log" required:"false" doc:"Keep what its serial port prints, read through the BMC all the time. A BMC gives the port to one: other programs find it in use."`
	CollectIntervalMin *int64 `db:"collect_interval_min" json:"collect_interval_min" required:"false" minimum:"5" maximum:"10080" doc:"Minutes between collections over SSH, a week at most; null for the setting of the installation."`

	// What a PDU can give, from its label. Power in watts is volts times amps, times the square
	// root of 3 with three phases, whose volts are between two phases.
	PDUVolts   *int64 `db:"pdu_volts" json:"pdu_volts" required:"false" minimum:"1" maximum:"1000" doc:"For a PDU: its rated voltage, between two phases when it has three."`
	PDUAmps    *int64 `db:"pdu_amps" json:"pdu_amps" required:"false" minimum:"1" maximum:"1000" doc:"For a PDU: its rated current."`
	PDUPhases  int64  `db:"pdu_phases" json:"pdu_phases,omitempty" enum:"1,3" default:"1" doc:"For a PDU: 1 or 3 phases."`
	PDUOutlets *int64 `db:"pdu_outlets" json:"pdu_outlets" required:"false" minimum:"1" maximum:"200" doc:"For a PDU: how many outlets it has."`

	// When it was bought, its warranty and its support contract (life.go).
	DeviceLife
	// How many paired ports a patch panel has (patch.go).
	PanelPairs
	// How many power supplies it has (models.go).
	Inlets
	// Whose it is (teams.go).
	Owner
	// Its custom fields (fields.go).
	Fields FieldValues `db:"-" json:"fields,omitempty" doc:"The values of the custom fields of devices, by their keys (/fields). Left out of a change, they stay; otherwise these are all there are, and one left out or null is taken away."`
}

// Device is a stored device, with the names of what it points at and a short view of what
// collection saw, so that a list needs no second request.
type Device struct {
	Meta
	DeviceInput
	// ReachUnconfirmed says that someone who is not an admin chose how the device is reached
	// (host_ip, ssh_port, access_path_id or a BMC field), or changed a field a credential rule
	// picks by (tags, role, room, name) so that the device gets another credential, and no admin
	// has confirmed it since. Collection sends no credential to the device until an admin does:
	// whoever chooses the address, or the credential, gets what is sent to it. It is not part
	// of DeviceInput, so no write sets it.
	ReachUnconfirmed bool `db:"reach_unconfirmed" json:"reach_unconfirmed" doc:"Someone who is not an admin changed how the device is reached, or which credential it gets, and no admin has confirmed it: collection sends the device no credential until one does, with confirmDeviceReach or a change of their own."`
	// ReachChangedBy is who made that change, as the audit log names them.
	ReachChangedBy string `db:"reach_changed_by" json:"reach_changed_by" doc:"Who made the change that waits; empty when none does."`
	RoleName       string `db:"-" json:"role_name"`
	RackName       string `db:"-" json:"rack_name"`
	RoomID         *int64 `db:"-" json:"room_id" doc:"The room of its rack, or of the plan it stands on where it is in no rack."`
	RoomName       string `db:"-" json:"room_name"`
	AccessPathName string `db:"-" json:"access_path_name"`
	// BMCAccessPathName names bmc_access_path_id's path, empty when the BMC is reached straight.
	BMCAccessPathName string `db:"-" json:"bmc_access_path_name"`
	// BMCBehindHosts says whether there are jump hosts on that path. One that begins at a gateway and has none passes on
	// UDP as well.
	BMCBehindHosts bool `db:"-" json:"bmc_behind_hosts" doc:"Whether there are jump hosts on the way to the BMC, which pass on no UDP: IPMI and its serial console are not reached then."`
	// Gateways are those that its paths begin at.
	Gateways   []GatewayRef `db:"-" json:"gateways" nullable:"false" doc:"The gateways that it is reached through, the one to its own address first. While one is not connected, the device is not read through it, and nothing of that counts as a failure of the device."`
	Observed   Glance       `db:"-" json:"observed"`
	DriftCount int64        `db:"-" json:"drift_count"`
	// Health is the worst of Issues nobody has said they know of: critical, warning, ok when
	// there are none, or unknown when nothing was read of the device in the last day. One whose
	// status is failed is critical whatever is read of it.
	Health string        `db:"-" json:"health" enum:"ok,warning,critical,unknown"`
	Issues []DeviceIssue `db:"-" json:"issues" nullable:"false"`
	// Nodes are what the clusters say of it, the worst first.
	Nodes []DeviceNode `db:"-" json:"nodes" nullable:"false" doc:"What the clusters that are read say of it, the worst first."`
	// The days kept for its model (life.go).
	ModelDates
	// The team it is of, its own or that of its rack.
	Team *TeamRef `db:"-" json:"team" required:"false" doc:"The team it is of, its own or that of its rack; null for none."`
}

// Glance is what collection saw of a device, the few values a list shows.
type Glance struct {
	Hostname     string   `json:"hostname"`
	Manufacturer string   `json:"manufacturer"`
	Model        string   `json:"model"`
	Serial       string   `json:"serial"`
	OS           string   `json:"os"`
	CPU          string   `json:"cpu"`
	MemoryBytes  int64    `json:"memory_bytes"`
	PowerState   string   `json:"power_state" doc:"on, off or empty when no BMC has said."`
	PowerWatts   *float64 `json:"power_watts" doc:"What it draws now, as its BMC says or, where that gives none or does not answer, its own system; null where neither does."`
	PowerFrom    string   `json:"power_from" enum:",bmc,ssh" doc:"Who says what it draws: its BMC, or its own system over SSH."`
	InletC       *float64 `json:"inlet_c"`
	// PowerStale says that the BMC no longer answers: the power state and the temperature are what it
	// said last, not what they are.
	PowerStale bool `json:"power_stale"`
	// ReadingStale says the same of SSH: the load, the memory, the disks and the GPUs are what they
	// were when the device last answered.
	ReadingStale bool `json:"reading_stale" doc:"The device does not answer over SSH, or its BMC has said since that it is off: its load, memory, disks and GPUs are what they were when it last answered."`
	// SNMPStale says the same of SNMP: the ports, the traffic and the sensors of a switch or a PDU.
	SNMPStale bool `json:"snmp_stale" doc:"The device does not answer over SNMP, or its BMC has said since that it is off: its ports, traffic and sensors are what they were when it last answered."`
	// TurnedOffAt and TurnedOffBy are set while a device that was turned off from here has not
	// been seen on since.
	TurnedOffAt *Millis `json:"turned_off_at" doc:"When the device was turned off from here, while it has not been on since: it is off on purpose."`
	TurnedOffBy string  `json:"turned_off_by"`
	Reading
	// LastSSH and LastBMC are the outcome of the last run of each: ok, partial, failed or empty.
	LastSSH      string  `json:"last_ssh"`
	LastSSHAt    *Millis `json:"last_ssh_at"`
	LastSSHError string  `json:"last_ssh_error"`
	LastBMC      string  `json:"last_bmc"`
	LastBMCAt    *Millis `json:"last_bmc_at"`
	LastBMCError string  `json:"last_bmc_error"`
	// LastSNMP is the same for SNMP.
	LastSNMP      string  `json:"last_snmp"`
	LastSNMPAt    *Millis `json:"last_snmp_at"`
	LastSNMPError string  `json:"last_snmp_error"`
	// The same for the last full run of each: between them the runs read only how the device is
	// doing. The schedule goes by these, and so does nothing else.
	LastSSHFull      string  `json:"-"`
	LastSSHFullAt    *Millis `json:"last_ssh_full_at" doc:"When everything was last read over SSH, not only how the device is doing."`
	LastSSHFullError string  `json:"-"`
	LastBMCFull      string  `json:"-"`
	LastBMCFullAt    *Millis `json:"last_bmc_full_at" doc:"When everything was last read from the BMC."`
	LastBMCFullError string  `json:"-"`

	LastSNMPFull      string  `json:"-"`
	LastSNMPFullAt    *Millis `json:"last_snmp_full_at" doc:"When everything was last read over SNMP."`
	LastSNMPFullError string  `json:"-"`
}

// Reading is how a device is doing, in the few numbers a list can show: each in percent, but the
// load and the temperatures. A nil was never read.
type Reading struct {
	SSHSeenAt  *Millis  `json:"ssh_seen_at" doc:"When the operating system was last read."`
	BMCSeenAt  *Millis  `json:"bmc_seen_at" doc:"When the BMC was last read."`
	SNMPSeenAt *Millis  `json:"snmp_seen_at" doc:"When the device was last read over SNMP."`
	CPUBusy    *float64 `json:"cpu_busy"`
	Load       *float64 `json:"load_1m"`
	MemoryUsed *float64 `json:"memory_used"`
	DiskUsed   *float64 `json:"disk_used" doc:"The fullest filesystem, and disk_mount which one it is."`
	DiskMount  string   `json:"disk_mount"`
	CPUTemp    *float64 `json:"cpu_temp"`
	GPUBusy    *float64 `json:"gpu_busy" doc:"Averaged over the GPUs, as is gpu_memory."`
	GPUMemory  *float64 `json:"gpu_memory"`
	GPUTemp    *float64 `json:"gpu_temp" doc:"The hottest GPU."`
}

// DeviceIssue is an open fault of a device, as the device carries it.
type DeviceIssue struct {
	ID       int64    `json:"id"`
	Code     string   `json:"code"`
	Subject  string   `json:"subject"`
	Level    string   `json:"level" enum:"warning,critical"`
	Value    *float64 `json:"value"`
	Limit    *float64 `json:"limit" doc:"What the value went past; null for a fault that is no reading."`
	Unit     string   `json:"unit"`
	Detail   string   `json:"detail"`
	OpenedAt Millis   `json:"opened_at"`
	Acked    bool     `json:"acked" doc:"Someone said they know of it: it no longer counts."`
	Tickets  []Ticket `json:"tickets" nullable:"false" doc:"The tickets that alert channels opened for it."`
}

// Issue is a fault with where it is, open or over: of a device, of a rack, of a room, or of the
// installation as a whole.
type Issue struct {
	ID         int64  `json:"id"`
	DeviceID   int64  `json:"device_id" doc:"The device; 0 for a fault of a rack, such as check.overdue, which rack_id names, of a room and of the installation."`
	DeviceName string `json:"device_name"`
	RackID     *int64 `json:"rack_id"`
	RackName   string `json:"rack_name"`
	// PositionU is the lowest unit of the device, for who goes to it; null when it is in none.
	PositionU *int64   `json:"position_u"`
	RoomID    *int64   `json:"room_id" doc:"The room it is in; null for a fault of the installation, and of a device in no room."`
	RoomName  string   `json:"room_name"`
	Code      string   `json:"code"`
	Subject   string   `json:"subject"`
	Level     string   `json:"level" enum:"warning,critical"`
	Value     *float64 `json:"value"`
	Limit     *float64 `json:"limit" doc:"What the value went past; null for a fault that is no reading."`
	Unit      string   `json:"unit"`
	Detail    string   `json:"detail"`
	OpenedAt  Millis   `json:"opened_at"`
	ClosedAt  *Millis  `json:"closed_at"`
	AckedAt   *Millis  `json:"acked_at"`
	AckedBy   string   `json:"acked_by"`
	AckNote   string   `json:"ack_note"`
	// QuietUntil is when the quiet time the device is in ends; null when it is in none.
	QuietUntil *Millis `json:"quiet_until"`
	// Tickets are those that channels opened for it: one of each channel that does, so mostly one or none.
	Tickets []Ticket `json:"tickets" nullable:"false" doc:"The tickets about it, one of each channel that opens tickets for it."`
}

// PlaceLimits are the limits a room or a device has in place of those of the settings.
type PlaceLimits struct {
	Scope string `json:"scope" enum:"all,room,device"`
	ID    int64  `json:"id" doc:"The room's or the device's; 0 for all."`
	Name  string `json:"name"`
	Place string `json:"place" doc:"Where a device is."`
	// Limits are by the settings' names without "health.", as memory_warning_percent; 0 is no limit.
	Limits    map[string]float64 `json:"limits" doc:"By the names of the settings without \"health.\", as memory_warning_percent. 0 is no limit at all. What is not here is as the room or the settings have it."`
	By        string             `json:"updated_by"`
	UpdatedAt Millis             `json:"updated_at"`
	Version   int64              `json:"version" doc:"For If-Match of a change of them. A room or a device with none of its own, which is not listed, is at 1."`
}

// AccessPathInput is a list of hosts to go through, in order, to reach devices that this server
// cannot reach straight. It may begin at a gateway, and then needs no host.
type AccessPathInput struct {
	Name        string `db:"name" json:"name" minLength:"1" maxLength:"100"`
	Description string `db:"description" json:"description,omitempty" maxLength:"10000"`
	GatewayID   *int64 `db:"gateway_id" json:"gateway_id" required:"false" minimum:"1" doc:"The gateway the path begins at; null to begin at this server. With one and no hosts, the devices are reached from the gateway, over UDP as well."`
	Hops        []Hop  `db:"-" json:"hops" maxItems:"8" nullable:"false" doc:"The SSH hosts to go through, in order. A path has a gateway, hosts, or both. SSH hosts pass on TCP alone, so that IPMI and SNMP do not go through them."`
}

// Hop is one host of an access path.
type Hop struct {
	Host         string `json:"host" minLength:"1" maxLength:"255"`
	Port         int64  `json:"port,omitempty" minimum:"1" maximum:"65535" default:"22"`
	CredentialID int64  `json:"credential_id" minimum:"1"`
	// CredentialName is filled in on the way out.
	CredentialName string `json:"credential_name,omitempty" readOnly:"true"`
}

// AccessPath is a stored access path.
type AccessPath struct {
	Meta
	AccessPathInput
	GatewayName string `db:"-" json:"gateway_name"`
	Devices     int64  `db:"-" json:"devices"`
}

// Kinds of credential.
var CredentialKinds = []string{"ssh_password", "ssh_key", "bmc", "snmp_v2c", "snmp_v3"}

// CredentialInput is a secret and the name it goes by. The secret goes in and never comes back
// out of the API: a client that needs it again has to be given it again.
type CredentialInput struct {
	Name     string `json:"name" minLength:"1" maxLength:"100"`
	Kind     string `json:"kind" enum:"ssh_password,ssh_key,bmc,snmp_v2c,snmp_v3"`
	Username string `json:"username,omitempty" maxLength:"255"`
	// Secret is the password, the private key in OpenSSH or PEM form, or the SNMP community.
	// When a credential is replaced, an empty secret keeps the one stored.
	Secret string `json:"secret,omitempty" maxLength:"65536" writeOnly:"true"`
	// Passphrase opens an encrypted private key. For an SNMPv3 user, whose secret is the password
	// its messages are signed with, it is the one they are encrypted with.
	Passphrase string `json:"passphrase,omitempty" maxLength:"1024" writeOnly:"true"`
	Sudo       string `json:"sudo,omitempty" enum:"none,nopasswd,password" default:"none"`
	// How an SNMPv3 user's messages are signed and encrypted; left out, they are not.
	AuthProtocol string `json:"auth_protocol,omitempty" enum:",md5,sha,sha224,sha256,sha384,sha512" doc:"For snmp_v3: how messages are signed, with secret as the password. Left out, they are not."`
	PrivProtocol string `json:"priv_protocol,omitempty" enum:",des,aes,aes192,aes256,aes192c,aes256c" doc:"For snmp_v3: how messages are encrypted, with passphrase as the password. Left out, they are not. aes192c and aes256c are the key derivation Cisco and others use."`
	Description  string `json:"description,omitempty" maxLength:"10000"`
	// With a store the secret is there and none is sent.
	SecretPlace
}

// Credential is a stored credential, without its secret.
type Credential struct {
	Meta
	Name     string `db:"name" json:"name"`
	Kind     string `db:"kind" json:"kind"`
	Username string `db:"username" json:"username"`
	Sudo     string `db:"sudo" json:"sudo"`
	// How an SNMPv3 user's messages are signed and encrypted; empty for not at all, and for every
	// other kind.
	AuthProtocol string  `db:"auth_protocol" json:"auth_protocol" enum:",md5,sha,sha224,sha256,sha384,sha512"`
	PrivProtocol string  `db:"priv_protocol" json:"priv_protocol" enum:",des,aes,aes192,aes256,aes192c,aes256c"`
	Description  string  `db:"description" json:"description"`
	LastUsedAt   *Millis `db:"last_used_at" json:"last_used_at"`
	SecretAt     *Millis `db:"secret_at" json:"secret_at" doc:"When the secret was last changed: here, or in its store as that says. Null for one that is older than dcimsum 0.6.0."`
	SecretPlace
	// StoreName is the store's, when the secret is in one.
	StoreName string `db:"-" json:"store_name"`
	// Old is whether that is longer ago than the setting health.secret_days.
	Old bool `db:"-" json:"old" doc:"Whether the secret was not changed for longer than the setting health.secret_days says."`
	// HasSecret says whether a secret is stored; the secret itself is never sent.
	HasSecret bool `db:"-" json:"has_secret" doc:"Whether there is a secret: one that is stored here, or a place in a store."`
	// UsedBy counts the devices, rules and access paths that name it. The devices that get it by a rule are not
	// in it.
	UsedBy      int64 `db:"-" json:"used_by" doc:"How many devices, rules and access paths name it. Those that get it by a rule are not counted."`
	UsedByRules int64 `db:"-" json:"used_by_rules" doc:"How many of these are rules."`
	UsedByPaths int64 `db:"-" json:"used_by_paths" doc:"How many of them are access paths."`
}

// CredentialRuleInput gives a credential to every device it matches.
type CredentialRuleInput struct {
	CredentialID int64  `db:"credential_id" json:"credential_id" minimum:"1"`
	Purpose      string `db:"purpose" json:"purpose" enum:"ssh,bmc,snmp,snmp_write"`
	Match        string `db:"match" json:"match" enum:"all,role,tag,room,name_glob,cidr"`
	Value        string `db:"value" json:"value,omitempty" maxLength:"255" doc:"The role id, tag, room id, name pattern or network the rule matches; empty for all."`
	Priority     int64  `db:"priority" json:"priority,omitempty" doc:"Of two rules that match, the higher priority wins."`
}

// CredentialRule is a stored rule.
type CredentialRule struct {
	Meta
	CredentialRuleInput
	CredentialName string `db:"-" json:"credential_name"`
}

// HostKey is an SSH host key that was trusted the first time its host was seen.
type HostKey struct {
	ID                 int64   `db:"id" json:"id"`
	Via                string  `db:"via" json:"via" doc:"The way the address is reached on, empty when that is straight: gateway#3 for the gateway with the id 3, and jump hosts as host:port, one after the other with > between them."`
	Gateway            string  `db:"-" json:"gateway" doc:"The name of the gateway that via begins at, empty for none."`
	Address            string  `db:"address" json:"address"`
	Port               int64   `db:"port" json:"port"`
	KeyType            string  `db:"key_type" json:"key_type"`
	Fingerprint        string  `db:"fingerprint" json:"fingerprint"`
	PublicKey          []byte  `db:"public_key" json:"-"`
	FirstSeenAt        Millis  `db:"first_seen_at" json:"first_seen_at"`
	LastSeenAt         Millis  `db:"last_seen_at" json:"last_seen_at"`
	State              string  `db:"state" json:"state" enum:"trusted,changed"`
	OfferedKey         []byte  `db:"offered_key" json:"-"`
	OfferedFingerprint *string `db:"offered_fingerprint" json:"offered_fingerprint"`
	OfferedAt          *Millis `db:"offered_at" json:"offered_at"`
}

// TLSPin is a BMC certificate that was trusted the first time its BMC was seen.
type TLSPin struct {
	ID                 int64   `db:"id" json:"id"`
	Via                string  `db:"via" json:"via" doc:"The way the address is reached on, empty when that is straight: gateway#3 for the gateway with the id 3, and jump hosts as host:port, one after the other with > between them."`
	Gateway            string  `db:"-" json:"gateway" doc:"The name of the gateway that via begins at, empty for none."`
	Address            string  `db:"address" json:"address"`
	Port               int64   `db:"port" json:"port"`
	Fingerprint        string  `db:"fingerprint" json:"fingerprint"`
	Subject            string  `db:"subject" json:"subject"`
	FirstSeenAt        Millis  `db:"first_seen_at" json:"first_seen_at"`
	LastSeenAt         Millis  `db:"last_seen_at" json:"last_seen_at"`
	State              string  `db:"state" json:"state" enum:"trusted,changed"`
	OfferedFingerprint *string `db:"offered_fingerprint" json:"offered_fingerprint"`
	OfferedSubject     *string `db:"offered_subject" json:"offered_subject"`
	OfferedAt          *Millis `db:"offered_at" json:"offered_at"`
}

// CableInput is a cable between two ports.
type CableInput struct {
	Kind        string   `db:"kind" json:"kind,omitempty" enum:"copper,fiber,dac,aoc,infiniband,power,other" doc:"Left out, power when an end is in an outlet of a PDU or a UPS, and copper for others."`
	Status      string   `db:"status" json:"status,omitempty" enum:"planned,connected,decommissioning" default:"connected"`
	LengthM     *float64 `db:"length_m" json:"length_m" required:"false" exclusiveMinimum:"0"`
	Color       string   `db:"color" json:"color,omitempty" maxLength:"30"`
	Label       string   `db:"label" json:"label,omitempty" maxLength:"100"`
	Description string   `db:"description" json:"description,omitempty" maxLength:"10000"`
	A           CableEnd `db:"-" json:"a"`
	// B is nil when the other end is not on record: a cable found plugged into a switch is worth
	// writing down before anyone has followed it to the far end.
	B *CableEnd `db:"-" json:"b,omitempty" doc:"The other end; left out when it is not on record."`
}

// EndNames is both ends of a cable in words, device and port apart by sep: "cn01 eth0 - sw01 7",
// and "cn01 eth0 - ?" when the other end is not on record.
func (c *CableInput) EndNames(sep string) string {
	b := "?"
	if c.B != nil {
		b = c.B.DeviceName + sep + c.B.Port
	}
	return c.A.DeviceName + sep + c.A.Port + " - " + b
}

// EndDevices are the devices the cable's recorded ends are at.
func (c *CableInput) EndDevices() []int64 {
	if c.B == nil {
		return []int64{c.A.DeviceID}
	}
	return []int64{c.A.DeviceID, c.B.DeviceID}
}

// CableEnd is one end of a cable: a port of a device.
type CableEnd struct {
	DeviceID   int64  `json:"device_id" minimum:"1"`
	Port       string `json:"port" minLength:"1" maxLength:"100"`
	DeviceName string `json:"device_name,omitempty" readOnly:"true"`
	// Where the device stands, so that the plan can draw the cable without asking for the devices
	// of the other rooms.
	RackID   int64  `json:"rack_id,omitempty" readOnly:"true" doc:"The rack the device is in; left out for a device in none."`
	RackName string `json:"rack_name,omitempty" readOnly:"true"`
	RoomID   int64  `json:"room_id,omitempty" readOnly:"true"`
	RoomName string `json:"room_name,omitempty" readOnly:"true"`
}

// Cable is a stored cable.
type Cable struct {
	Meta
	CableInput
	// Elsewhere is for somebody who sees one end of it.
	Elsewhere bool `db:"-" json:"elsewhere,omitempty" doc:"Its other end is at a device that you do not see: it is said that there is one and nothing of it."`
}

// PrefixInput is a network of an address plan.
type PrefixInput struct {
	CIDR        string `db:"cidr" json:"cidr" minLength:"3" maxLength:"64" doc:"The network, as 10.0.0.0/24 or fd00::/64."`
	Name        string `db:"name" json:"name,omitempty" maxLength:"100"`
	VLAN        *int64 `db:"vlan" json:"vlan" required:"false" minimum:"1" maximum:"4094"`
	VLANName    string `db:"vlan_name" json:"vlan_name,omitempty" maxLength:"100"`
	Gateway     string `db:"gateway" json:"gateway,omitempty" maxLength:"64" doc:"The router's address in the network."`
	DHCPStart   string `db:"dhcp_start" json:"dhcp_start,omitempty" maxLength:"64" doc:"The first address a DHCP server hands out; with dhcp_end, or neither."`
	DHCPEnd     string `db:"dhcp_end" json:"dhcp_end,omitempty" maxLength:"64" doc:"The last address a DHCP server hands out."`
	DNS         Tags   `db:"dns" json:"dns,omitempty" maxItems:"8" doc:"The resolvers of the network, in the order they are asked."`
	SiteID      *int64 `db:"site_id" json:"site_id" required:"false" minimum:"1"`
	Description string `db:"description" json:"description,omitempty" maxLength:"10000"`
}

// Prefix is a stored network with what is known to be in use in it.
type Prefix struct {
	Meta
	PrefixInput
	SiteName string `db:"-" json:"site_name"`
	// Size is how many addresses the network has (capped for IPv6) and Used how many are taken.
	Size int64 `db:"-" json:"size"`
	Used int64 `db:"-" json:"used"`
	// Conflicts counts the addresses of the network that more than one thing claims.
	Conflicts int64 `db:"-" json:"conflicts"`
	// Spread is where in the network the addresses in use lie: the network cut into equal runs,
	// 64 of them or one for each address of a smaller one, with how many are taken in each. Empty
	// for a network of more than 2^52 addresses, where every run would look empty.
	Spread []int64 `db:"-" json:"spread" nullable:"false" doc:"The network cut into up to 64 equal runs, with how many addresses are taken in each. Empty for a huge one."`
}

// IPReservationInput sets an address aside by hand.
type IPReservationInput struct {
	Address     string `db:"address" json:"address" format:"ip"`
	Name        string `db:"name" json:"name,omitempty" maxLength:"100"`
	Description string `db:"description" json:"description,omitempty" maxLength:"10000"`
	DeviceID    *int64 `db:"device_id" json:"device_id" required:"false" minimum:"1"`
}

// IPReservation is a stored reservation.
type IPReservation struct {
	Meta
	IPReservationInput
	DeviceName string `db:"-" json:"device_name"`
}

// Job is long work, such as collecting from many devices, that outlives the request that started
// it.
type Job struct {
	ID         int64   `db:"id" json:"id"`
	Kind       string  `db:"kind" json:"kind"`
	State      string  `db:"state" json:"state" enum:"queued,running,done,failed,canceled,interrupted"`
	CreatedBy  *int64  `db:"created_by" json:"created_by"`
	Actor      string  `db:"actor" json:"actor"`
	CreatedAt  Millis  `db:"created_at" json:"created_at"`
	StartedAt  *Millis `db:"started_at" json:"started_at"`
	FinishedAt *Millis `db:"finished_at" json:"finished_at"`
	Total      int64   `db:"total" json:"total"`
	Done       int64   `db:"done" json:"done"`
	Failed     int64   `db:"failed" json:"failed"`
	// Held counts the devices of failed that were not tried because their connection waits for
	// an admin to confirm it. Read from the runs, not stored: a page tells them apart from the
	// devices that broke, which need another kind of look.
	Held int64 `db:"-" json:"held"`
	// Device is the device of an order to one alone (jobdevice.go in the store), by its name now.
	Device  string  `db:"-" json:"device,omitempty" doc:"For power and put_back with one device: its name. Left out for several, which params names by their ids, and for a device that is gone."`
	Params  RawJSON `db:"params" json:"params"`
	Summary RawJSON `db:"summary" json:"summary"`
}

// Run is one collection from one device by one way.
type Run struct {
	ID          int64   `db:"id" json:"id"`
	DeviceID    int64   `db:"device_id" json:"device_id"`
	Source      string  `db:"source" json:"source" enum:"ssh,redfish,ipmi,snmp"`
	Scope       string  `db:"scope" json:"scope" enum:"full,status" doc:"full read everything; status only how the device is doing."`
	JobID       *int64  `db:"job_id" json:"job_id"`
	StartedAt   Millis  `db:"started_at" json:"started_at"`
	FinishedAt  *Millis `db:"finished_at" json:"finished_at"`
	Outcome     *string `db:"outcome" json:"outcome"`
	ErrorClass  string  `db:"error_class" json:"error_class"`
	ErrorDetail string  `db:"error_detail" json:"error_detail"`
	SudoUsed    bool    `db:"sudo_used" json:"sudo_used"`
	DurationMS  *int64  `db:"duration_ms" json:"duration_ms"`
	Late        bool    `db:"late" json:"late" doc:"A gateway made it while it was cut off, and handed it over later."`
}

// PowerAction is one order to a device's BMC, and how far it got.
type PowerAction struct {
	ID          int64   `db:"id" json:"id"`
	DeviceID    int64   `db:"device_id" json:"device_id"`
	DeviceName  string  `db:"-" json:"device_name"`
	JobID       *int64  `db:"job_id" json:"job_id"`
	Action      string  `db:"action" json:"action" enum:"on,shutdown,restart,force_off,force_restart,boot,identify_on,identify_off,bmc_restart"`
	BootDevice  string  `db:"boot_device" json:"boot_device" doc:"What a boot order sets: none, network, disk, cd or bios."`
	BootAlways  bool    `db:"boot_always" json:"boot_always" doc:"For every start from then on, not only the next."`
	State       string  `db:"state" json:"state" enum:"queued,running,already,confirmed,sent,failed,canceled,interrupted" doc:"confirmed: the BMC showed the change afterwards. sent: the BMC took the order and the change was not seen. already: it was that way before, and nothing was sent. interrupted: the server stopped meanwhile, and nothing was sent again."`
	Source      string  `db:"source" json:"source" doc:"The protocol the BMC was talked to with: redfish, ipmi or empty."`
	PowerBefore string  `db:"power_before" json:"power_before" doc:"What the BMC said of the power before: on, off, turning_on, turning_off, or empty when it did not say."`
	PowerAfter  string  `db:"power_after" json:"power_after" doc:"The same at the end."`
	ErrorClass  string  `db:"error_class" json:"error_class"`
	ErrorDetail string  `db:"error_detail" json:"error_detail"`
	Actor       string  `db:"actor" json:"actor"`
	CreatedAt   Millis  `db:"created_at" json:"created_at"`
	SentAt      *Millis `db:"sent_at" json:"sent_at" doc:"When the order went out; none when nothing was sent."`
	FinishedAt  *Millis `db:"finished_at" json:"finished_at"`
	// PowerOptions is how the order reaches the device and what it does besides (ops.go).
	PowerOptions
}

// Fact is a value collection saw on a device.
type Fact struct {
	DeviceID   int64   `db:"device_id" json:"-"`
	Key        string  `db:"key" json:"key"`
	Value      RawJSON `db:"value" json:"value"`
	Source     string  `db:"source" json:"source"`
	RunID      int64   `db:"run_id" json:"run_id"`
	ObservedAt Millis  `db:"observed_at" json:"observed_at"`
	ChangedAt  Millis  `db:"changed_at" json:"changed_at"`
}

// SignedIn is who was signed in to a device when it was last collected.
type SignedIn struct {
	DeviceID   int64    `json:"device_id"`
	Users      []string `json:"users" nullable:"false" doc:"The names, each once."`
	Sessions   int      `json:"sessions" doc:"How many times they are signed in, all together."`
	ObservedAt Millis   `json:"observed_at" doc:"When the device was asked."`
}

// FactChange is a change of a fact between two runs.
type FactChange struct {
	ID       int64   `db:"id" json:"id"`
	DeviceID int64   `db:"device_id" json:"device_id"`
	Key      string  `db:"key" json:"key"`
	OldValue RawJSON `db:"old_value" json:"old_value"`
	NewValue RawJSON `db:"new_value" json:"new_value"`
	RunID    int64   `db:"run_id" json:"run_id"`
	At       Millis  `db:"at" json:"at"`
}

// FactMissing is a fact the last run could not read, and why.
type FactMissing struct {
	DeviceID int64  `db:"device_id" json:"-"`
	Key      string `db:"key" json:"key"`
	Reason   string `db:"reason" json:"reason" enum:"needs_root,not_installed,unsupported,error,forbidden"`
	Source   string `db:"source" json:"source"`
	RunID    int64  `db:"run_id" json:"run_id"`
}

// AuditEntry is one change someone made.
type AuditEntry struct {
	ID        int64   `db:"id" json:"id"`
	At        Millis  `db:"at" json:"at"`
	UserID    *int64  `db:"user_id" json:"user_id"`
	TokenID   *int64  `db:"token_id" json:"token_id"`
	Actor     string  `db:"actor" json:"actor"`
	Action    string  `db:"action" json:"action"`
	Entity    string  `db:"entity" json:"entity"`
	EntityID  *int64  `db:"entity_id" json:"entity_id"`
	Summary   string  `db:"summary" json:"summary"`
	Before    RawJSON `db:"before" json:"before"`
	After     RawJSON `db:"after" json:"after"`
	RequestID string  `db:"request_id" json:"request_id"`
	IP        string  `db:"ip" json:"ip"`
	// Items is how many things a saved plan moved, worked out when the entry is read: the list
	// leaves after out, and a plan's record is one entry for many moves.
	Items *int64 `db:"items" json:"items,omitempty"`
}

// Roles of the people who sign in, from least to most.
var UserRoles = []string{"viewer", "operator", "admin"}

// RoleRank orders the roles: a higher rank may do all a lower one may. Unknown is -1.
func RoleRank(role string) int {
	for i, r := range UserRoles {
		if r == role {
			return i
		}
	}
	return -1
}

// User is a person who signs in. The password hash stays in the store.
type User struct {
	Meta
	Username     string `db:"username" json:"username"`
	DisplayName  string `db:"display_name" json:"display_name"`
	PasswordHash string `db:"password_hash" json:"-"`
	Role         string `db:"role" json:"role" enum:"viewer,operator,admin"`
	Locale       string `db:"locale" json:"locale"`
	Theme        string `db:"theme" json:"theme" enum:",light,dark"`
	Disabled     bool   `db:"disabled" json:"disabled"`
	// ProviderID is the identity provider the user signs in with; Subject is what that one calls
	// the person.
	ProviderID  *int64  `db:"provider_id" json:"provider_id" doc:"The identity provider the user signs in with; null for one with a password here."`
	Subject     string  `db:"subject" json:"-"`
	LastLoginAt *Millis `db:"last_login_at" json:"last_login_at"`
	SecondStep  bool    `db:"-" json:"second_step" doc:"Whether signing in takes a code from the user's phone beside the password."`
	// Everywhere and what follows are where the role holds (teams.go).
	Everywhere bool `db:"everywhere" json:"everywhere" doc:"Whether the role holds in every place. Without it, it holds for the racks and devices of their teams, and in places what those say."`
	// SSOGroups are the groups their provider named at the last sign-in, as a JSON array.
	SSOGroups string    `db:"sso_groups" json:"-"`
	Places    []Place   `db:"-" json:"places" nullable:"false" doc:"The sites and rooms that are given to the user, with what they may do there."`
	Teams     []TeamRef `db:"-" json:"teams" nullable:"false" doc:"The teams they are of."`
}

// Token is a token for scripts, without its secret.
type Token struct {
	ID         int64   `db:"id" json:"id"`
	UserID     int64   `db:"user_id" json:"user_id"`
	Name       string  `db:"name" json:"name"`
	Prefix     string  `db:"prefix" json:"prefix"`
	SecretHash string  `db:"secret_hash" json:"-"`
	Scope      string  `db:"scope" json:"scope" enum:"viewer,operator,admin"`
	CreatedAt  Millis  `db:"created_at" json:"created_at"`
	LastUsedAt *Millis `db:"last_used_at" json:"last_used_at"`
	ExpiresAt  *Millis `db:"expires_at" json:"expires_at"`
	RevokedAt  *Millis `db:"revoked_at" json:"revoked_at"`
	Username   string  `db:"-" json:"username"`
}

// DriftItem is a place where what a person recorded and what collection saw disagree.
type DriftItem struct {
	DeviceID   int64  `db:"device_id" json:"device_id"`
	Kind       string `db:"kind" json:"kind" enum:"identity,hostname,address,cable,neighbor"`
	Field      string `db:"field" json:"field"`
	Recorded   string `db:"recorded" json:"recorded"`
	Observed   string `db:"observed" json:"observed"`
	Since      Millis `db:"since" json:"since"`
	DeviceName string `db:"-" json:"device_name"`
}

// ObservedAddress is an address or MAC collection saw on an interface of a device.
type ObservedAddress struct {
	DeviceID  int64  `db:"device_id" json:"-"`
	Interface string `db:"interface" json:"interface"`
	Address   string `db:"address" json:"address"`
	MAC       string `db:"mac" json:"mac"`
	Source    string `db:"source" json:"source"`
}

// Media of a link between two ports, which two networks of their own go over.
const (
	Ethernet   = "ethernet"
	InfiniBand = "infiniband"
)

// ObservedNeighbor is what is at the other end of a port of a device: what LLDP said for Ethernet,
// and what answered there for InfiniBand.
type ObservedNeighbor struct {
	DeviceID    int64  `db:"device_id" json:"-"`
	LocalPort   string `db:"local_port" json:"local_port"`
	ChassisID   string `db:"chassis_id" json:"chassis_id"`
	SystemName  string `db:"system_name" json:"system_name"`
	PortID      string `db:"port_id" json:"port_id"`
	PortDescr   string `db:"port_descr" json:"port_descr"`
	MgmtAddress string `db:"mgmt_address" json:"mgmt_address"`
	Source      string `db:"source" json:"source"`
	// Medium is ethernet or infiniband.
	Medium string `db:"medium" json:"medium" enum:"ethernet,infiniband"`
	// LocalAlias is another name of the local port: an InfiniBand adapter's (mlx5_0/1) where the
	// system has an interface on it (ib0).
	LocalAlias string `db:"local_alias" json:"local_alias,omitempty"`
}

// ObservedMAC is a MAC address a switch has learned at one of its ports.
type ObservedMAC struct {
	DeviceID int64  `db:"device_id" json:"-"`
	Port     string `db:"port" json:"port"`
	MAC      string `db:"mac" json:"mac"`
	VLAN     int64  `db:"vlan" json:"vlan" doc:"The VLAN it was learned in; 0 when the switch does not say."`
}

// LearnedMAC is an address a switch has learned, with the device that has it.
type LearnedMAC struct {
	ObservedMAC
	OwnerID   *int64 `json:"owner_id" required:"false" doc:"The recorded device that has this address; null when collection has seen it on none, or on several."`
	OwnerName string `json:"owner_name,omitempty"`
	Interface string `json:"interface,omitempty" doc:"That device's interface with the address."`
}

// MACLink is a device found at a port of a switch, as the switch learned one of the device's MAC
// addresses there. LLDP says what is at the other end of a cable; this only says that the device
// is somewhere behind the port, so it is the weaker of the two.
type MACLink struct {
	SwitchID   int64    `json:"switch_id"`
	SwitchName string   `json:"switch_name"`
	Port       string   `json:"port" doc:"The switch's port, or the link of several ports (a port channel) that learned the address."`
	Members    []string `json:"members" nullable:"false" doc:"The ports of a port channel; empty for a plain port."`
	DeviceID   int64    `json:"device_id"`
	DeviceName string   `json:"device_name"`
	DeviceKind string   `json:"device_kind"`
	Interfaces []string `json:"interfaces" nullable:"false" doc:"The device's ports it may be: several for a bond, whose ports share one address, and bmc for its BMC's own."`
	MAC        string   `json:"mac"`
	VLAN       int64    `json:"vlan" doc:"The VLAN it was learned in; 0 when the switch does not say."`
	MACs       int64    `json:"macs" doc:"How many addresses the port has learned in all: more than one is a device with virtual machines, or another switch in between."`
	SeenAt     Millis   `json:"seen_at" doc:"When the switch was asked."`
}

// Interface is the one port of the device that the address is of, empty when it may be several.
func (l *MACLink) Interface() string {
	if len(l.Interfaces) != 1 {
		return ""
	}
	return l.Interfaces[0]
}

// DeviceModel is a model that devices here are recorded with, and how the most of them are
// mounted, so that another one can start from that.
type DeviceModel struct {
	Manufacturer string   `json:"manufacturer"`
	Model        string   `json:"model"`
	Kind         string   `json:"kind"`
	HeightU      int64    `json:"height_u"`
	FullDepth    bool     `json:"full_depth"`
	Bays         int64    `json:"bays"`
	Devices      int64    `json:"devices" doc:"How many devices are of this model."`
	WeightKG     *float64 `json:"weight_kg" required:"false" doc:"What one weighs, in kilograms: as entered here for the model, or what most of its devices with a weight weigh, or as the library has it; null when nobody knows. So are kind, height_u and full_depth; from says which it is."`
	// The days kept for the model (life.go).
	ModelRecord
	// What it is like itself, and which of its devices are not on record so (models.go).
	ModelMore
}

// Kilos is a sum of weights to the gram: tenths of a kilogram added up are a hair more or less than
// what they come to on paper, and a rack loaded to its limit exactly is not over it.
func Kilos(sum float64) float64 { return math.Round(sum*1000) / 1000 }
