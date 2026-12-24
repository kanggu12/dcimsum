package importer

// How openDCIM's objects become dcimsum's:
//
//   - A data center is a site, its delivery address the description.
//   - A zone is a room of its data center, named by its description. A data center's cabinets in
//     no zone go to the room of its zone when it has exactly one, and else to a room called "Main
//     room", which is made for them.
//   - A cabinet is a rack: its location is the name, its row the row label, its height, its
//     largest draw (kW) the power budget, its largest weight the weight limit and its notes the
//     description. When every cabinet of a room is on openDCIM's drawing of the data center, the
//     racks stand where the drawing has them and are as large as drawn, turned the way their front
//     edge is: the drawing's scale is taken from its racks, the middle width of those drawn being
//     600 mm. The room is then the zone's area of the drawing when the zone is drawn around them,
//     and else a room that grows to hold them. A room with a cabinet that is not drawn has its racks
//     put in rows by the import, as for NetBox, and a note says so.
//   - Units: openDCIM numbers a cabinet's units from the bottom or the top. dcimsum counts them
//     from the bottom: in a cabinet numbered from the top a device is at the same height under
//     another number, and a note says so on the cabinet.
//   - A device is a device: label, kind (from its type: Server is server, Switch switch, Storage
//     Array storage, CDU pdu, Sensor sensor, Patch Panel patch_panel, the others other), status, cabinet and
//     unit, back side (face rear), half depth, manufacturer and model of its template, weight
//     (its own, else its template's), power supplies, serial, asset tag and notes. Its primary IP is its address,
//     or its host name when it is a name. Status: Production, Test, Development and QA are active,
//     Reserved planned, Spare offline, Disposed decommissioning; any other is active, said in a
//     note. A device in the storage room comes over in no rack. Its warranty's last day is the end
//     of its warranty, the warranty's company its support contract. The days it was made and
//     installed have no field here (dcimsum keeps the day it was bought), and a note counts them.
//   - A chassis and the devices in its slots: the devices take its units side by side, in the
//     order of their slots, as for NetBox; those in its rear slots face the rear and are half
//     deep with those in front. The chassis stays in the cabinet with no units of its own.
//   - A PDU (CDU) is a PDU: its outlets are its power ports, its current the input amperage, and
//     its voltage and phases come from the panel it is on: on a breaker of three poles it has three
//     phases at the panel's voltage, of two poles one phase at it, of one pole one phase at the
//     panel's voltage over the square root of 3, as openDCIM works out what a PDU can draw. The
//     panels, their sources and the PDUs' breakers come over as in opendcim_power.go.
//   - A patch panel's ports are pairs, as openDCIM makes them: front port n is wired to rear port
//     n, numbered -n. It has as many pairs as ports, F1 to Fn and R1 to Rn, and a cable is followed
//     through it; labels of their own are left out, and a note says so.
//   - A connection between two network ports is a cable, once for the two ports that each say it.
//     A port is named by its label, Port and its number without one; a rear port of a patch panel
//     that is not paired has (rear) after its name. The cable's colour is openDCIM's colour code name, its kind comes from
//     the connector (LC, SC and the like are fiber, RJ45 and CAT copper, DAC dac) and its
//     description is the ports' notes.
//   - A connection between a power supply and a PDU's outlet is a power cable from the supply,
//     named PSU and its number unless it has a name of its own, to the outlet's number.
//
// What cannot be carried over is a Problem keyed by the openDCIM object, as "device (id 74)", and
// is left out with everything that points at it: a data center, cabinet or device with no name or
// with the name of another, a port in two connections, a connection to a device that is not
// carried over. A change made on the way is a Note.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/drift"
	"github.com/kanggu12/dcimsum/internal/model"
)

// dnum is a number as openDCIM writes it. PHP sends a number, or the same number in a string, and
// null or "" for none, which is 0 here; text that is no number is 0 too.
type dnum float64

func (n *dnum) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	switch {
	case len(b) == 0, bytes.Equal(b, []byte("null")), bytes.Equal(b, []byte("false")):
		*n = 0
		return nil
	case bytes.Equal(b, []byte("true")):
		*n = 1
		return nil
	case b[0] == '"':
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			f = 0
		}
		*n = dnum(f)
		return nil
	}
	f, err := strconv.ParseFloat(string(b), 64)
	if err != nil {
		return fmt.Errorf("%s is not a number", bound64(b))
	}
	*n = dnum(f)
	return nil
}

// int is the number rounded to a whole one.
func (n dnum) int() int64 { return int64(math.Round(float64(n))) }

// dtext is a text as openDCIM writes it: a string, or a number written as one (a label of digits
// can come as a number), and null for none.
type dtext string

func (t *dtext) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	switch {
	case len(b) == 0, bytes.Equal(b, []byte("null")), bytes.Equal(b, []byte("false")), bytes.Equal(b, []byte("true")):
		*t = ""
		return nil
	case b[0] == '"':
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*t = dtext(s)
		return nil
	case b[0] == '{' || b[0] == '[':
		return fmt.Errorf("%s is not a text", bound64(b))
	}
	*t = dtext(b)
	return nil
}

// s is the text without the spaces at its ends.
func (t dtext) s() string { return strings.TrimSpace(string(t)) }

// bound64 is the start of a value, for a message.
func bound64(b []byte) string {
	if len(b) > 64 {
		return string(b[:64]) + "..."
	}
	return string(b)
}

// What the reader asks openDCIM for, by list, as openDCIM 26.01 names the fields.
type (
	odDataCenter struct {
		DataCenterID    dnum
		Name            dtext
		DeliveryAddress dtext
	}
	odZone struct {
		ZoneID, DataCenterID       dnum
		Description                dtext
		MapX1, MapY1, MapX2, MapY2 dnum
	}
	odRow struct {
		CabRowID, DataCenterID, ZoneID dnum
		Name                           dtext
	}
	odCabinet struct {
		CabinetID, DataCenterID, ZoneID, CabRowID, CabinetHeight dnum
		Location, Model, FrontEdge, Notes, U1Position            dtext
		MaxKW, MaxWeight                                         dnum
		MapX1, MapY1, MapX2, MapY2                               dnum
	}
	odManufacturer struct {
		ManufacturerID dnum
		Name           dtext
	}
	odTemplate struct {
		TemplateID, ManufacturerID, Height, Weight, ChassisSlots, RearChassisSlots dnum
		Model, DeviceType                                                          dtext
	}
	odDevice struct {
		DeviceID, Cabinet, Position, Height, Ports, PowerSupplyCount, TemplateID  dnum
		ChassisSlots, RearChassisSlots, ParentDevice, HalfDepth, BackSide, Weight dnum
		Label, SerialNo, AssetTag, PrimaryIP, DeviceType, Notes, Status           dtext
		MfgDate, InstallDate, WarrantyCo, WarrantyExpire                          dtext
		// What a PDU (CDU) has besides: the panel and breaker it is on, and its input current.
		PanelID, BreakerSize, InputAmperage, PanelID2 dnum
		PanelPole, PanelPole2                         dtext
	}
	odPanel struct {
		PanelID, NumberOfPoles, MainBreakerSize, PanelVoltage, ParentPanelID dnum
		PanelLabel, NumberScheme, ParentBreakerName                          dtext
		// The data center whose drawing it is on, 0 for none, and where on it.
		MapDataCenterID, MapX1, MapX2, MapY1, MapY2 dnum
	}
	odColor struct {
		ColorID dnum
		Name    dtext
	}
	odConnector struct {
		ConnectorID   dnum
		ConnectorType dtext
	}
	odPort struct {
		DeviceID, PortNumber, ConnectorID, ColorID, ConnectedDeviceID, ConnectedPort dnum
		Label, Notes                                                                 dtext
	}
	odPowerPort struct {
		DeviceID, PortNumber, ConnectedDeviceID, ConnectedPort dnum
		Label, Notes                                           dtext
	}
)

// Words openDCIM uses that dcimsum names otherwise.
var (
	// opendcimKind is the kind of each of openDCIM's device types.
	opendcimKind = map[string]string{"Server": "server", "Switch": "switch", "Storage Array": "storage", "CDU": "pdu",
		"Patch Panel": "patch_panel", "Appliance": "other", "Chassis": "other", "Physical Infrastructure": "other", "Sensor": "sensor"}
	// opendcimStatus is dcimsum's status for each of openDCIM's own; people can add more, which are
	// active.
	opendcimStatus = map[string]string{"production": "active", "test": "active", "development": "active", "qa": "active",
		"reserved": "planned", "spare": "offline", "disposed": "decommissioning"}
	// quietStatus are the statuses whose match needs no note.
	quietStatus = map[string]bool{"production": true, "reserved": true, "spare": true, "disposed": true}
)

// connectorKind is the kind of cable a connector is on, "" for one that does not say.
func connectorKind(name string) string {
	w := strings.ToLower(name)
	switch {
	case w == "":
		return ""
	case strings.Contains(w, "dac") || strings.Contains(w, "twinax"):
		return "dac"
	case strings.Contains(w, "aoc"):
		return "aoc"
	case strings.Contains(w, "rj45") || strings.Contains(w, "rj-45") || strings.HasPrefix(w, "cat") || strings.Contains(w, "8p8c") || strings.Contains(w, "copper"):
		return "copper"
	case strings.Contains(w, "fiber") || strings.Contains(w, "fibre") || strings.Contains(w, "optic"):
		return "fiber"
	}
	// Optical connectors by their names, alone or with a polish or a pair: LC, LC/UPC, SC-SC, MPO-12.
	for _, word := range strings.FieldsFunc(w, func(r rune) bool { return (r < 'a' || r > 'z') && (r < '0' || r > '9') }) {
		switch word {
		case "lc", "sc", "st", "fc", "mpo", "mtp", "mpo12", "mpo24":
			return "fiber"
		}
	}
	// Transceiver cages (SFP, QSFP) and anything else say nothing of the cable: dcimsum's default.
	return ""
}

// odRef is what an object of an openDCIM is known by.
func odRef(kind string, id dnum) string { return ref(kind, id.int()) }

// odPlace is where a carried cabinet is, by name, and how openDCIM numbers its units.
type odPlace struct {
	site, room, name string
	height           int64
	top              bool
}

// units turns openDCIM's position of a device in the cabinet into dcimsum's lowest unit. In a
// cabinet numbered from the top, the position is the device's lowest unit counted from the top:
// counted from the bottom it is height - position + 1.
func (p odPlace) units(position int64) int64 {
	if p.top {
		return p.height - position + 1
	}
	return position
}

// odConverter turns what was read into a document, noting what it cannot carry over.
type odConverter struct {
	in  *opendcimData
	out *OpenDCIMRead
	doc *Document
	// By openDCIM id: data center names, zones' rooms, rows' names, carried cabinets, and devices.
	dcName    map[int64]string
	dcGone    map[int64]string
	zoneRoom  map[int64]string
	zoneDC    map[int64]int64
	rowName   map[int64]string
	rackAt    map[int64]odPlace
	rackGone  map[int64]string
	templates map[int64]odTemplate
	makers    map[int64]string
	panels    map[int64]odPanel
	devices   map[int64]odDevice
	devName   map[int64]string
	devGone   map[int64]string
	devKind   map[int64]string
	// The room each carried device in a cabinet is in, and the pairs of each paired patch panel.
	devPlace map[int64]odRoom
	paired   map[int64]int64
	// The custom attributes that come over (opendcim_fields.go).
	custom []odField
}

// problem notes an openDCIM object that cannot be carried over.
func (c *odConverter) problem(key, field, code, message string) {
	// The entity is opendcim, so that a list mixed with the import's own problems shows which side
	// of the move each is on.
	c.out.Problems = append(c.out.Problems, Problem{Entity: "opendcim", Key: key, Field: field, Code: code, Message: message})
}

// note notes a change made on the way.
func (c *odConverter) note(key, code string, values Values, message string) {
	c.out.Notes = append(c.out.Notes, Note{Key: key, Code: code, Values: values, Message: message})
}

// convert turns what was read into a dcimsum file, with what cannot be carried over.
func (d *opendcimData) convert() *OpenDCIMRead {
	c := &odConverter{in: d, doc: &Document{Format: Format, Version: Version},
		dcName: map[int64]string{}, dcGone: map[int64]string{}, zoneRoom: map[int64]string{}, zoneDC: map[int64]int64{}, rowName: map[int64]string{},
		rackAt: map[int64]odPlace{}, rackGone: map[int64]string{}, templates: map[int64]odTemplate{}, makers: map[int64]string{},
		panels: map[int64]odPanel{}, devices: map[int64]odDevice{}, devName: map[int64]string{}, devGone: map[int64]string{}, devKind: map[int64]string{},
		devPlace: map[int64]odRoom{}, paired: map[int64]int64{}}
	c.out = &OpenDCIMRead{Document: c.doc, Problems: []Problem{}, Notes: []Note{}, Counts: map[string]int{
		"data_centers": len(d.dcs), "zones": len(d.zones), "rows": len(d.rows), "cabinets": len(d.cabinets),
		"templates": len(d.templates), "devices": len(d.devices), "power_panels": len(d.panels),
		"ports": d.portCount, "power_ports": d.outletCount}}
	for _, t := range d.templates {
		c.templates[t.TemplateID.int()] = t
	}
	for _, m := range d.makers {
		c.makers[m.ManufacturerID.int()] = m.Name.s()
	}
	for _, p := range d.panels {
		c.panels[p.PanelID.int()] = p
	}
	for _, v := range d.devices {
		c.devices[v.DeviceID.int()] = v
	}
	// Each step needs what the steps before it carried over: rooms their sites, racks their rooms,
	// devices their racks, cables their devices.
	c.fields()
	c.sites()
	c.rooms()
	c.racks()
	c.devicesOver()
	c.cables()
	c.powerCables()
	c.power()
	return c.out
}

// sites carries the data centers over. A name is a site's in dcimsum, whatever its case: of two
// data centers of one name, the one of the lowest id is carried over.
func (c *odConverter) sites() {
	taken := map[string]int64{}
	for _, dc := range sortedBy(c.in.dcs, func(v odDataCenter) int64 { return v.DataCenterID.int() }) {
		id, name := dc.DataCenterID.int(), dc.Name.s()
		key := fmt.Sprintf("data center %s (id %d)", name, id)
		switch other, ok := taken[strings.ToLower(name)]; {
		case name == "":
			key = fmt.Sprintf("data center (id %d)", id)
			c.problem(key, "Name", "invalid", "it has no name, and dcimsum knows sites by name; name it in openDCIM")
			c.dcGone[id] = "it has no name"
			continue
		case ok:
			c.problem(key, "Name", "taken", fmt.Sprintf("data center id %d has the same name, and site names are unique in dcimsum; rename one of them in openDCIM", other))
			c.dcGone[id] = "its name is taken"
			continue
		}
		taken[strings.ToLower(name)] = id
		c.dcName[id] = name
		c.doc.Sites = append(c.doc.Sites, Site{Ref: odRef("datacenter", dc.DataCenterID), Name: name, Description: dc.DeliveryAddress.s()})
	}
}

// sortedBy is a copy of a list in the order of its ids, so that two reads write the same file.
func sortedBy[T any](list []T, id func(T) int64) []T {
	out := append([]T(nil), list...)
	sort.SliceStable(out, func(i, j int) bool { return id(out[i]) < id(out[j]) })
	return out
}

// rooms names a room for every zone of a carried data center. A zone's description is its name; two
// zones of one data center with the same one, or one with none, are told apart by their ids.
func (c *odConverter) rooms() {
	count := map[string]int{}
	for _, z := range c.in.zones {
		count[fmt.Sprint(z.DataCenterID.int(), "/", strings.ToLower(z.Description.s()))]++
	}
	for _, z := range sortedBy(c.in.zones, func(v odZone) int64 { return v.ZoneID.int() }) {
		id, dc := z.ZoneID.int(), z.DataCenterID.int()
		if _, ok := c.dcName[dc]; !ok {
			continue
		}
		name := z.Description.s()
		key := fmt.Sprintf("zone %s (id %d)", name, id)
		switch {
		case name == "":
			name = fmt.Sprintf("Zone %d", id)
			c.note(fmt.Sprintf("zone (id %d)", id), "zone_unnamed", Values{"room": name}, fmt.Sprintf("it has no description, which is a room's name here; the room is called %s", name))
		case count[fmt.Sprint(dc, "/", strings.ToLower(name))] > 1:
			name = fmt.Sprintf("%s (zone %d)", name, id)
			c.note(key, "zone_same_name", Values{"room": name}, fmt.Sprintf("another zone of its data center has the same description; the room is called %s", name))
		}
		c.zoneRoom[id], c.zoneDC[id] = name, dc
	}
	for _, r := range c.in.rows {
		c.rowName[r.CabRowID.int()] = r.Name.s()
	}
}

// drawn says whether a cabinet is on the drawing of its data center.
func drawn(k odCabinet) bool { return k.MapX2 > k.MapX1 && k.MapY2 > k.MapY1 }

// facing is the turn of a cabinet in dcimsum and its width and depth on the drawing, in pixels.
// dcimsum turns a rack with its front down the plan at 0, left at 90, up at 180 and right at 270;
// openDCIM says which edge of the drawn cabinet is its front, the top when it says none.
func facing(k odCabinet) (rotation int64, w, d float64) {
	x, y := float64(k.MapX2-k.MapX1), float64(k.MapY2-k.MapY1)
	switch strings.ToLower(k.FrontEdge.s()) {
	case "bottom":
		return 0, x, y
	case "left":
		return 90, y, x
	case "right":
		return 270, y, x
	}
	return 180, x, y
}

// roundTo is v rounded to a multiple of step.
func roundTo(v float64, step int64) int64 { return int64(math.Round(v/float64(step))) * step }

// odRoomKey is a room of a data center, by its name without case, as dcimsum compares them.
type odRoomKey struct {
	dc   int64
	name string
}

// racks carries the cabinets over, room by room, laid out as the drawing has them when it can be.
func (c *odConverter) racks() {
	var order []odRoomKey
	racksOf := map[odRoomKey][]odCabinet{}
	nameOf, refOf, zoneOf := map[odRoomKey]string{}, map[odRoomKey]string{}, map[odRoomKey]int64{}
	zonesOf := map[int64][]int64{}
	// Every zone is a room, also one with no cabinets: devices may be put there later.
	for _, z := range sortedBy(c.in.zones, func(v odZone) int64 { return v.ZoneID.int() }) {
		id := z.ZoneID.int()
		name, ok := c.zoneRoom[id]
		if !ok {
			continue
		}
		zonesOf[c.zoneDC[id]] = append(zonesOf[c.zoneDC[id]], id)
		k := odRoomKey{c.zoneDC[id], strings.ToLower(name)}
		if _, ok := nameOf[k]; !ok {
			order = append(order, k)
			nameOf[k], refOf[k], zoneOf[k] = name, odRef("zone", z.ZoneID), id
		}
	}
	unplaced := map[int64]int{}
	for _, k := range sortedBy(c.in.cabinets, func(v odCabinet) int64 { return v.CabinetID.int() }) {
		id, dc := k.CabinetID.int(), k.DataCenterID.int()
		if _, ok := c.dcName[dc]; !ok {
			why := c.dcGone[dc]
			if why == "" {
				why = "openDCIM did not list it"
			}
			c.problem(fmt.Sprintf("cabinet %s (id %d)", k.Location.s(), id), "DataCenterID", "not_found", fmt.Sprintf("its data center (id %d) is not carried over: %s", dc, why))
			c.rackGone[id] = "its data center is not carried over"
			continue
		}
		// Its zone's room; else the data center's only zone's; else the main room.
		name, ok := "", false
		if z := k.ZoneID.int(); z > 0 && c.zoneDC[z] == dc {
			name, ok = c.zoneRoom[z]
		}
		if !ok {
			if zs := zonesOf[dc]; len(zs) == 1 {
				name = c.zoneRoom[zs[0]]
			} else {
				name = mainRoom
				unplaced[dc]++
			}
		}
		rk := odRoomKey{dc, strings.ToLower(name)}
		if _, ok := nameOf[rk]; !ok {
			order = append(order, rk)
			nameOf[rk], refOf[rk] = name, odRef("datacenter", k.DataCenterID)+mainRef
		}
		racksOf[rk] = append(racksOf[rk], k)
	}
	for _, dc := range sortedKeys(unplaced) {
		n := unplaced[dc]
		what := fmt.Sprintf("%d cabinets are in no zone, and the data center has not exactly one zone; they are", n)
		if n == 1 {
			what = "1 cabinet is in no zone, and the data center has not exactly one zone; it is"
		}
		c.note(fmt.Sprintf("data center %s (id %d)", c.dcName[dc], dc), "no_zone", Values{"n": n, "room": mainRoom}, fmt.Sprintf("%s in a room called %s", what, mainRoom))
	}
	scale := c.scales()
	zones := map[int64]odZone{}
	for _, z := range c.in.zones {
		zones[z.ZoneID.int()] = z
	}
	for _, rk := range order {
		room := Room{Ref: refOf[rk], Site: c.dcName[rk.dc], Name: nameOf[rk]}
		racks := racksOf[rk]
		laid := c.layout(&room, racks, scale[rk.dc], zones[zoneOf[rk]], zoneOf[rk] != 0)
		seen := map[string]int64{}
		for _, k := range racks {
			c.rack(room, k, laid, seen)
		}
		c.doc.Rooms = append(c.doc.Rooms, room)
	}
}

// sortedKeys are the keys of a map of ids, in order.
func sortedKeys[V any](m map[int64]V) []int64 {
	keys := make([]int64, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}

// scales are the millimetres to a pixel of each data center's drawing, from its cabinets: the
// middle of their widths as drawn is taken as 600 mm, the common width of a rack. A data center
// with no cabinet drawn has none.
func (c *odConverter) scales() map[int64]float64 {
	widths := map[int64][]float64{}
	for _, k := range c.in.cabinets {
		if drawn(k) {
			_, w, _ := facing(k)
			widths[k.DataCenterID.int()] = append(widths[k.DataCenterID.int()], w)
		}
	}
	out := map[int64]float64{}
	for dc, ws := range widths {
		sort.Float64s(ws)
		if mid := ws[len(ws)/2]; mid > 0 {
			out[dc] = 600 / mid
		}
	}
	return out
}

// spot is where a rack stands and how large it is, in millimetres.
type spot struct {
	x, y, w, d, rotation int64
}

// layout is where the racks of a room stand, by cabinet id, when every one of them is on the
// drawing; nil otherwise, and the import puts them in rows. The room gets the zone's size when the
// zone is drawn around them.
func (c *odConverter) layout(room *Room, racks []odCabinet, scale float64, zone odZone, isZone bool) map[int64]spot {
	if len(racks) == 0 || scale <= 0 {
		return nil
	}
	off := 0
	for _, k := range racks {
		if !drawn(k) {
			off++
		}
	}
	if off > 0 {
		key := fmt.Sprintf("zone %s (id %d)", zone.Description.s(), zone.ZoneID.int())
		if !isZone {
			key = fmt.Sprintf("data center %s, room %s", room.Site, room.Name)
		}
		c.note(key, "not_drawn", Values{"n": off, "of": len(racks)}, fmt.Sprintf("%d of its %d cabinets are not on the drawing of the data center; its racks are put in rows at the common size", off, len(racks)))
		return nil
	}
	// The corner the places are counted from: the zone's when it is drawn around every cabinet,
	// else the cabinets' own, 1.2 m in from the room's walls.
	ox, oy := math.Inf(1), math.Inf(1)
	inside := isZone && zone.MapX2 > zone.MapX1 && zone.MapY2 > zone.MapY1
	for _, k := range racks {
		ox, oy = math.Min(ox, float64(k.MapX1)), math.Min(oy, float64(k.MapY1))
		inside = inside && k.MapX1 >= zone.MapX1 && k.MapY1 >= zone.MapY1 && k.MapX2 <= zone.MapX2 && k.MapY2 <= zone.MapY2
	}
	margin := 1200.0
	if inside {
		ox, oy, margin = float64(zone.MapX1), float64(zone.MapY1), 0
		room.WidthMM, room.DepthMM = roundTo(float64(zone.MapX2-zone.MapX1)*scale, 100), roundTo(float64(zone.MapY2-zone.MapY1)*scale, 100)
	}
	out := map[int64]spot{}
	for _, k := range racks {
		rotation, wpx, dpx := facing(k)
		w, d := roundTo(wpx*scale, 50), roundTo(dpx*scale, 50)
		// A cabinet drawn far out of shape keeps the common size, in its place.
		if w < 100 || w > 3000 || d < 100 || d > 3000 {
			w, d = 600, 1200
		}
		// dcimsum keeps the corner of the rack before it is turned: its middle less half its size.
		cx := (float64(k.MapX1+k.MapX2)/2-ox)*scale + margin
		cy := (float64(k.MapY1+k.MapY2)/2-oy)*scale + margin
		out[k.CabinetID.int()] = spot{x: roundTo(cx-float64(w)/2, 10), y: roundTo(cy-float64(d)/2, 10), w: w, d: d, rotation: rotation}
	}
	mm, px := num(math.Round(scale*100)/100), num(math.Round(600/scale*10)/10)
	what := fmt.Sprintf("%s mm to a pixel, a rack drawn %s pixels wide being 600 mm", mm, px)
	key := fmt.Sprintf("zone %s (id %d)", zone.Description.s(), zone.ZoneID.int())
	if !isZone {
		key = fmt.Sprintf("data center %s, room %s", room.Site, room.Name)
	}
	if inside {
		c.note(key, "drawn_zone", Values{"mm": mm, "px": px}, fmt.Sprintf("its racks stand where the drawing of the data center has them, in a room the size of the zone's area: %s", what))
	} else {
		c.note(key, "drawn", Values{"mm": mm, "px": px}, fmt.Sprintf("its racks stand where the drawing of the data center has them: %s", what))
	}
	return out
}

// rack carries one cabinet over, into its room.
func (c *odConverter) rack(room Room, k odCabinet, laid map[int64]spot, seen map[string]int64) {
	id, name := k.CabinetID.int(), k.Location.s()
	key := fmt.Sprintf("cabinet %s (id %d)", name, id)
	if name == "" {
		key = fmt.Sprintf("cabinet (id %d)", id)
		c.problem(key, "Location", "invalid", fmt.Sprintf("it has no location, which is a rack's name; name it in openDCIM (it is in %s, %s)", room.Site, room.Name))
		c.rackGone[id] = "it has no name"
		return
	}
	// Rack names are unique in a room; cabinets of no zone that join a zone's room can meet one of
	// the same name there.
	if other, ok := seen[strings.ToLower(name)]; ok {
		c.problem(key, "Location", "taken", fmt.Sprintf("cabinet id %d has the same location and goes in the same room, %s; rename one of them in openDCIM", other, room.Name))
		c.rackGone[id] = "its name is taken in its room"
		return
	}
	seen[strings.ToLower(name)] = id
	out := Rack{Ref: odRef("cabinet", k.CabinetID), Site: room.Site, Room: room.Name, Name: name, Description: k.Notes.s()}
	if row := c.rowName[k.CabRowID.int()]; row != "" {
		out.RowLabel = &row
	}
	height := k.CabinetHeight.int()
	if height >= 1 && height <= 100 {
		out.HeightU = height
	} else if height != 0 {
		c.note(key, "rack_height", Values{"units": height}, fmt.Sprintf("openDCIM has it %d units high, and a rack here has 1 to 100; it is left at the common height", height))
		height = 42
	} else {
		height = 42
	}
	if kw := float64(k.MaxKW); kw > 0 {
		w := int64(math.Round(kw * 1000))
		out.PowerBudgetW = &w
	}
	if kg := c.kilos(float64(k.MaxWeight)); kg != nil {
		out.MaxWeightKG = kg
	}
	if s, ok := laid[id]; ok {
		x, y, r := s.x, s.y, s.rotation
		out.XMM, out.YMM, out.Rotation, out.WidthMM, out.DepthMM = &x, &y, &r, s.w, s.d
	}
	top := strings.EqualFold(k.U1Position.s(), "top")
	if top {
		c.note(key, "units_from_top", nil, "openDCIM numbers its units from 1 at the top and dcimsum from 1 at the bottom: every device is at the same height in the rack, under another unit number")
	}
	c.rackAt[id] = odPlace{site: room.Site, room: room.Name, name: name, height: height, top: top}
	c.doc.Racks = append(c.doc.Racks, out)
}

// kilos is a weight of openDCIM's in kilograms, nil for none.
func (c *odConverter) kilos(w float64) *float64 {
	if w <= 0 {
		return nil
	}
	if c.in.weights != "kg" {
		w *= 0.45359237
	}
	kg := model.Kilos(w)
	if kg <= 0 {
		return nil
	}
	return &kg
}

// odDeviceKey names an openDCIM device in a problem or a note.
func odDeviceKey(v odDevice) string {
	if v.Label.s() == "" {
		return fmt.Sprintf("device (id %d)", v.DeviceID.int())
	}
	return fmt.Sprintf("device %s (id %d)", v.Label.s(), v.DeviceID.int())
}

// odNode is a chassis and the slot of it a device sits in.
type odNode struct {
	chassis   odDevice
	bays, bay int64
	rear      bool
	// both says the chassis has devices in front and rear slots: they are then all half deep.
	both bool
}

// chassis works out where the devices in the slots of a chassis are, by their ids, and how many
// of them each mounted chassis has. A device's position in a chassis is its slot; those on the back
// side are in the rear slots.
func (c *odConverter) chassis() (map[int64]odNode, map[int64]int) {
	type side struct{ front, rear []odDevice }
	kids := map[int64]*side{}
	for _, v := range sortedBy(c.in.devices, func(v odDevice) int64 { return v.DeviceID.int() }) {
		p := v.ParentDevice.int()
		if p <= 0 {
			continue
		}
		if kids[p] == nil {
			kids[p] = &side{}
		}
		if v.BackSide > 0 {
			kids[p].rear = append(kids[p].rear, v)
		} else {
			kids[p].front = append(kids[p].front, v)
		}
	}
	nodes, count := map[int64]odNode{}, map[int64]int{}
	for _, id := range sortedKeys(kids) {
		p, ok := c.devices[id]
		// A chassis in no unit of a carried cabinet gives its devices no place either.
		if _, mounted := c.rackAt[p.Cabinet.int()]; !ok || !mounted || p.Position.int() <= 0 {
			continue
		}
		s := kids[id]
		both := len(s.front) > 0 && len(s.rear) > 0
		place := func(list []odDevice, slots int64, rear bool) bool {
			if len(list) == 0 {
				return true
			}
			bays := max(slots, int64(len(list)))
			if bays > maxBays {
				c.note(odDeviceKey(p), "too_many_slots", Values{"slots": bays, "most": maxBays}, fmt.Sprintf("it has %d slots on a side and dcimsum puts at most %d side by side; its devices come over without a unit", bays, maxBays))
				return false
			}
			// The slots by number, when each device is in one of its own that the chassis has; in
			// the order of their slots otherwise.
			sort.SliceStable(list, func(i, j int) bool { return list[i].Position < list[j].Position })
			numbers, taken := make([]int64, len(list)), map[int64]bool{}
			for i, k := range list {
				n := k.Position.int()
				if n < 1 || n > bays || taken[n] {
					numbers = nil
					break
				}
				numbers[i], taken[n] = n, true
			}
			for i, k := range list {
				bay := int64(i + 1)
				if numbers != nil {
					bay = numbers[i]
				}
				nodes[k.DeviceID.int()] = odNode{chassis: p, bays: bays, bay: bay, rear: rear, both: both}
			}
			count[id] += len(list)
			return true
		}
		slots := func(device, template dnum) int64 {
			if device > 0 {
				return device.int()
			}
			return template.int()
		}
		t := c.templates[p.TemplateID.int()]
		front := place(s.front, slots(p.ChassisSlots, t.ChassisSlots), false)
		rear := place(s.rear, slots(p.RearChassisSlots, t.RearChassisSlots), true)
		if both && front && rear {
			c.note(odDeviceKey(p), "both_sides", nil, "it has devices in its front and its rear slots: they come over half deep, the rear ones facing the rear")
		}
	}
	return nodes, count
}

// devicesOver carries over every device that has a name of its own.
func (c *odConverter) devicesOver() {
	// Names are unique in dcimsum, whatever the case; openDCIM allows the same label twice. The
	// device of a label with the lowest id is carried over, so that two reads agree.
	first := map[string]int64{}
	byID := sortedBy(c.in.devices, func(v odDevice) int64 { return v.DeviceID.int() })
	for _, v := range byID {
		if n := strings.ToLower(v.Label.s()); n != "" {
			if _, ok := first[n]; !ok {
				first[n] = v.DeviceID.int()
			}
		}
	}
	nodes, chassisNodes := c.chassis()
	statuses := map[string]int{}
	stored := map[int64]int{}
	// How many carried devices have a day they were made, and one they were put in.
	made, installed := 0, 0
	for _, v := range byID {
		id, key, name := v.DeviceID.int(), odDeviceKey(v), v.Label.s()
		if name == "" {
			c.problem(key, "Label", "invalid", fmt.Sprintf("it has no label, and dcimsum knows devices by name; label it in openDCIM (it is a %s)", c.what(v)))
			c.devGone[id] = "it has no name"
			continue
		}
		if other := first[strings.ToLower(name)]; other != id {
			c.problem(key, "Label", "taken", fmt.Sprintf("device id %d has the same label, and device names are unique in dcimsum; rename one of them in openDCIM", other))
			c.devGone[id] = "its name is taken"
			continue
		}
		kind, ok := opendcimKind[v.DeviceType.s()]
		if !ok {
			kind = "other"
		}
		height, full, face := v.Height.int(), v.HalfDepth == 0, "front"
		if v.BackSide > 0 {
			face = "rear"
		}
		out := Device{Ref: odRef("device", v.DeviceID), Name: name, Kind: kind, Face: face, HeightU: &height, FullDepth: &full,
			Has: map[string]bool{"name": true, "kind": true, "height_u": true, "full_depth": true, "face": true}}
		if st := strings.ToLower(v.Status.s()); st != "" {
			s, ok := opendcimStatus[st]
			if !ok {
				s = "active"
			}
			out.Status, out.Has["status"] = s, true
			if !quietStatus[st] {
				statuses[v.Status.s()]++
			}
		}
		if p := v.Cabinet.int(); p > 0 {
			at, ok := c.rackAt[p]
			if !ok {
				why := c.rackGone[p]
				if why == "" {
					why = "openDCIM did not list it"
				}
				c.problem(key, "Cabinet", "not_found", fmt.Sprintf("its cabinet (id %d) is not carried over: %s", p, why))
				c.devGone[id] = "its cabinet is not carried over"
				continue
			}
			out.Site, out.Room, out.Rack = at.site, at.room, at.name
			for _, f := range []string{"site", "room", "rack", "position_u"} {
				out.Has[f] = true
			}
			// Where it is says where a power panel with no place of its own hangs.
			c.devPlace[id] = odRoom{at.site, at.room}
			// Position 0 is no unit: a device that hangs in the cabinet (a PDU), or one not placed
			// yet. In a chassis the position is the slot, worked out below.
			if pos := v.Position.int(); pos > 0 && v.ParentDevice <= 0 {
				lowest := at.units(pos)
				out.PositionU = &lowest
			}
		} else if p == -1 {
			// The storage room of the data center its position names.
			stored[v.Position.int()]++
		}
		if n, ok := nodes[id]; ok {
			// A device in a chassis takes the chassis's units, in its own part of their width.
			at := c.rackAt[n.chassis.Cabinet.int()]
			pos, high := at.units(n.chassis.Position.int()), n.chassis.Height.int()
			deep := n.chassis.HalfDepth == 0 && !n.both
			out.PositionU, out.HeightU, out.FullDepth, out.Bays, out.Bay = &pos, &high, &deep, n.bays, n.bay
			out.Face = "front"
			if n.rear {
				out.Face = "rear"
			}
			out.Has["bays"], out.Has["bay"] = true, true
		}
		if n := chassisNodes[id]; n > 0 {
			// The units are its devices' now: kept on the chassis as well, every one would overlap it.
			zero := int64(0)
			out.HeightU, out.PositionU = &zero, nil
			c.note(key, "chassis", Values{"n": n}, fmt.Sprintf("it is a chassis with %d devices in its slots: they take its units side by side, in the order of the slots, and the chassis is in the rack without units of its own", n))
		}
		set := func(field string, dst *string, value string) {
			if value != "" {
				*dst = value
				out.Has[field] = true
			}
		}
		// The primary IP is an address, or a name that people reach the device by.
		if ip := v.PrimaryIP.s(); net.ParseIP(ip) != nil {
			set("host_ip", &out.HostIP, ip)
		} else {
			set("hostname", &out.Hostname, ip)
		}
		t, hasTemplate := c.templates[v.TemplateID.int()]
		if hasTemplate {
			set("manufacturer", &out.Manufacturer, c.makers[t.ManufacturerID.int()])
			set("model", &out.Model, t.Model.s())
		}
		weight := float64(v.Weight)
		if weight <= 0 && hasTemplate {
			weight = float64(t.Weight)
		}
		if kg := c.kilos(weight); kg != nil {
			out.WeightKG, out.Has["weight_kg"] = kg, true
		}
		set("serial", &out.Serial, v.SerialNo.s())
		set("asset_tag", &out.AssetTag, v.AssetTag.s())
		set("description", &out.Description, v.Notes.s())
		// The warranty: its last day, and the company that gives it as the support contract, the
		// name the device's support is known by. openDCIM has no field for a day it was bought.
		set("warranty_ends", &out.WarrantyEnds, odDay(v.WarrantyExpire.s()))
		set("support_contract", &out.SupportContract, v.WarrantyCo.s())
		out.Fields = c.values(key, id)
		// The days it was made and put in have no place here; how many devices have them is said.
		if odDay(v.MfgDate.s()) != "" {
			made++
		}
		if odDay(v.InstallDate.s()) != "" {
			installed++
		}
		// Of a PDU the same number is its outlets.
		if n := v.PowerSupplyCount.int(); n >= 1 && n <= 32 && kind != "pdu" && kind != "patch_panel" {
			out.PowerInlets, out.Has["power_inlets"] = &n, true
		}
		if kind == "pdu" {
			c.pdu(key, v, &out)
		}
		if kind == "patch_panel" {
			c.pairs(key, v, &out)
		}
		c.devName[id], c.devKind[id] = name, kind
		c.doc.Devices = append(c.doc.Devices, out)
	}
	for _, s := range sortedNames(statuses) {
		n := statuses[s]
		what := fmt.Sprintf("%d devices have", n)
		if n == 1 {
			what = "1 device has"
		}
		c.note("status "+s, "status_active", Values{"n": n, "status": s}, fmt.Sprintf("%s openDCIM's status %s, which is active in dcimsum", what, s))
	}
	for _, dc := range sortedKeys(stored) {
		n, where := stored[dc], "the storage room"
		if name, ok := c.dcName[dc]; ok {
			where = fmt.Sprintf("the storage room of data center %s", name)
		}
		what := fmt.Sprintf("%d devices are in %s; they come over in no rack", n, where)
		if n == 1 {
			what = fmt.Sprintf("1 device is in %s; it comes over in no rack", where)
		}
		c.note(fmt.Sprintf("data center %s (id %d)", c.dcName[dc], dc), "storage_room", Values{"n": n}, what)
	}
	// Once for all devices, by openDCIM's field: a note on each would bury the others.
	for _, d := range []struct {
		field, code, what string
		n                 int
	}{{"MfgDate", "made_on", "the day it was made", made}, {"InstallDate", "installed_on", "the day it was installed", installed}} {
		if d.n == 0 {
			continue
		}
		who := fmt.Sprintf("%d devices have", d.n)
		if d.n == 1 {
			who = "1 device has"
		}
		c.note(d.field, d.code, Values{"n": d.n}, fmt.Sprintf("%s %s in openDCIM; dcimsum keeps the day a device was bought, which openDCIM does not record, so it is left out", who, d.what))
	}
}

// odDay is a day as openDCIM writes it, 2027-03-31, or "" for none. openDCIM writes a day nobody gave
// as the first second of 1970 in its own time zone, 1969-12-31 or 1970-01-01, which is none too.
func odDay(s string) string {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil || t.Before(time.Date(1970, 1, 2, 0, 0, 0, 0, time.UTC)) {
		return ""
	}
	return t.Format(time.DateOnly)
}

// pairs pairs a patch panel's ports as openDCIM has them: its front port n (numbered n) is wired to
// its rear port n (numbered -n). Its ports are then F1 to Fn and R1 to Rn, and a cable is followed
// through it. A panel with a port of no pair, or more pairs than dcimsum keeps, keeps its names.
func (c *odConverter) pairs(key string, v odDevice, out *Device) {
	n := v.Ports.int()
	if n < 1 || n > 512 {
		return
	}
	labelled := 0
	for _, p := range c.in.ports[v.DeviceID.int()] {
		k := p.PortNumber.int()
		if k == 0 || max(k, -k) > n {
			return
		}
		if !odDefaultLabel(p.Label.s(), max(k, -k)) {
			labelled++
		}
	}
	out.PanelPorts, out.Has["panel_ports"] = &n, true
	c.paired[v.DeviceID.int()] = n
	if labelled > 0 {
		which := fmt.Sprintf("%d of its ports have labels of their own", labelled)
		if labelled == 1 {
			which = "1 of its ports has a label of its own"
		}
		c.note(key, "port_labels", Values{"n": labelled, "pairs": n}, fmt.Sprintf("%s; here its ports are F1 to F%d at the front and R1 to R%d at the rear, wired in pairs as in openDCIM, and the labels are left out", which, n, n))
	}
}

// odDefaultLabel says whether a port's label is one openDCIM gives by itself: Port and the number
// (Port1, as it makes them, or Port 1), the number alone, or none.
func odDefaultLabel(label string, n int64) bool {
	l := strings.ToLower(strings.ReplaceAll(label, " ", ""))
	return l == "" || l == strconv.FormatInt(n, 10) || l == "port"+strconv.FormatInt(n, 10)
}

// panelEnd is a paired patch panel's port by openDCIM's number: F3 for 3, R3 for -3.
func panelEnd(n int64) string {
	if n < 0 {
		return "R" + strconv.FormatInt(-n, 10)
	}
	return "F" + strconv.FormatInt(n, 10)
}

// sortedNames are the keys of a map of names, in order.
func sortedNames[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// what says what and where an unlabelled device is, so that it can be found in openDCIM.
func (c *odConverter) what(v odDevice) string {
	s := v.DeviceType.s()
	if t, ok := c.templates[v.TemplateID.int()]; ok && t.Model.s() != "" {
		s = t.Model.s()
	}
	if s == "" {
		s = "device"
	}
	for _, k := range c.in.cabinets {
		if k.CabinetID.int() == v.Cabinet.int() {
			s += " in cabinet " + k.Location.s()
			if p := v.Position.int(); p > 0 {
				s += fmt.Sprintf(", position %d", p)
			}
		}
	}
	return s
}

// pdu fills in what a PDU can give: its outlets, its current, and the voltage and phases of the
// breaker it is on.
func (c *odConverter) pdu(key string, v odDevice, out *Device) {
	outlets := int64(len(c.in.powerPorts[v.DeviceID.int()]))
	if !c.in.powerRead[v.DeviceID.int()] {
		outlets = v.PowerSupplyCount.int()
	}
	if outlets >= 1 && outlets <= 200 {
		out.PDUOutlets, out.Has["pdu_outlets"] = &outlets, true
	}
	amps := v.InputAmperage.int()
	if amps < 1 || amps > 1000 {
		return
	}
	out.PDUAmps, out.Has["pdu_amps"] = &amps, true
	panel, ok := c.panels[v.PanelID.int()]
	volts := panel.PanelVoltage.int()
	if !ok || volts < 1 {
		c.note(key, "no_voltage", nil, "openDCIM has it on no power panel with a voltage, so its voltage is not known here and its rating has no watts")
		return
	}
	// The breaker's voltage and phases, as its circuit has them (opendcim_power.go).
	volts, phases, ok := breakerVolts(volts, v.BreakerSize.int())
	if !ok {
		c.note(key, "breaker_poles", Values{"poles": v.BreakerSize.int()}, fmt.Sprintf("openDCIM has it on a breaker of %d poles, which says nothing of its phases; its voltage is left out", v.BreakerSize.int()))
		return
	}
	if volts < 1 || volts > 1000 {
		return
	}
	out.PDUVolts, out.PDUPhases = &volts, phases
	out.Has["pdu_volts"], out.Has["pdu_phases"] = true, true
}

// odEnd is one end of a connection: a port of a device, by their numbers.
type odEnd struct {
	device, port int64
}

// less orders two ends, so that a connection seen from both of them is one.
func (a odEnd) less(b odEnd) bool {
	if a.device != b.device {
		return a.device < b.device
	}
	return a.port < b.port
}

// portNames are the names of a device's network ports, by number. Two ports whose names are one
// in dcimsum (written apart only in case or spaces, or Eth1 and Ethernet1) get their numbers after
// them, and a note says so.
func (c *odConverter) portNames(device int64) map[int64]string {
	names := map[int64]string{}
	// A paired patch panel's ports are F1 to Fn and R1 to Rn, whatever their labels.
	if _, ok := c.paired[device]; ok {
		for _, p := range c.in.ports[device] {
			names[p.PortNumber.int()] = panelEnd(p.PortNumber.int())
		}
		return names
	}
	byKey := map[string][]int64{}
	ports := sortedBy(c.in.ports[device], func(p odPort) int64 { return p.PortNumber.int() })
	for _, p := range ports {
		n := p.PortNumber.int()
		name := portName(p.Label.s(), n)
		names[n] = name
		byKey[drift.PortKey(name)] = append(byKey[drift.PortKey(name)], n)
	}
	for _, k := range sortedNames(byKey) {
		if nums := byKey[k]; len(nums) > 1 {
			c.note(fmt.Sprintf("device %s (id %d)", c.devName[device], device), "same_ports", Values{"n": len(nums), "name": names[nums[0]]}, fmt.Sprintf("%d of its ports are named %s; each has its number after the name", len(nums), names[nums[0]]))
			for _, n := range nums {
				names[n] = fmt.Sprintf("%s #%d", names[n], n)
			}
		}
	}
	return names
}

// portName is a network port's name: its label, else Port and its number. A patch panel's rear
// port, numbered below 0, has (rear) after it, as its front port has the same label.
func portName(label string, n int64) string {
	if label == "" {
		label = fmt.Sprintf("Port %d", max(n, -n))
	}
	if n < 0 {
		return label + " (rear)"
	}
	return label
}

// cables carries over the connections between network ports, once each.
func (c *odConverter) cables() {
	colors, connectors := map[int64]string{}, map[int64]string{}
	for _, k := range c.in.colors {
		colors[k.ColorID.int()] = k.Name.s()
	}
	for _, k := range c.in.connectors {
		connectors[k.ConnectorID.int()] = k.ConnectorType.s()
	}
	names := map[int64]map[int64]string{}
	nameOf := func(e odEnd) string {
		if names[e.device] == nil {
			names[e.device] = c.portNames(e.device)
		}
		if n, ok := names[e.device][e.port]; ok {
			return n
		}
		// A port openDCIM did not list on its device: named as one with no label.
		if _, ok := c.paired[e.device]; ok {
			return panelEnd(e.port)
		}
		return portName("", e.port)
	}
	byEnd := map[odEnd]odPort{}
	for _, id := range sortedKeys(c.in.ports) {
		for _, p := range c.in.ports[id] {
			byEnd[odEnd{id, p.PortNumber.int()}] = p
		}
	}
	j := newJoins()
	for _, id := range sortedKeys(c.in.ports) {
		ports := sortedBy(c.in.ports[id], func(p odPort) int64 { return p.PortNumber.int() })
		for _, p := range ports {
			if p.ConnectedDeviceID <= 0 {
				continue
			}
			a, b := odEnd{id, p.PortNumber.int()}, odEnd{p.ConnectedDeviceID.int(), p.ConnectedPort.int()}
			if b.less(a) {
				a, b = b, a
			}
			if !c.join(a, b, j, nameOf, "connection") {
				continue
			}
			pa, pb := byEnd[a], byEnd[b]
			out := Cable{Ref: fmt.Sprintf("port/%d/%d-%d/%d", a.device, a.port, b.device, b.port),
				A: End{Device: c.devName[a.device], Port: nameOf(a)}, B: &End{Device: c.devName[b.device], Port: nameOf(b)}}
			// Either end may have the colour and the connector; a's first.
			for _, p := range []odPort{pa, pb} {
				if out.Color == "" {
					out.Color = colors[p.ColorID.int()]
				}
				if out.Kind == "" {
					out.Kind = connectorKind(connectors[p.ConnectorID.int()])
				}
			}
			out.Description = joinNotes(pa.Notes.s(), pb.Notes.s())
			c.doc.Cables = append(c.doc.Cables, out)
		}
	}
	c.out.Counts["connections"] = len(c.doc.Cables)
}

// joinNotes are the notes of the two ends of a connection, once when they say the same.
func joinNotes(a, b string) string {
	switch {
	case a == "" || a == b:
		return b
	case b == "":
		return a
	}
	return a + "; " + b
}

// joins are the connections carried over so far, by each of their ends, and those refused: openDCIM
// keeps a connection on both its ends, so each is met twice.
type joins struct {
	used    map[odEnd]odEnd
	refused map[[2]odEnd]bool
}

func newJoins() *joins { return &joins{used: map[odEnd]odEnd{}, refused: map[[2]odEnd]bool{}} }

// join says whether a connection is to be carried over now: not met before, both devices carried,
// and neither end in another connection. A refusal is said once, as a problem.
func (c *odConverter) join(a, b odEnd, j *joins, nameOf func(odEnd) string, what string) bool {
	pair := [2]odEnd{a, b}
	if j.refused[pair] {
		return false
	}
	// Carried over already, when it was met from its other end.
	if j.used[a] == b && j.used[b] == a {
		return false
	}
	key := func(e odEnd) string {
		if name, ok := c.devName[e.device]; ok {
			return fmt.Sprintf("%s of device %s port %s (id %d, port %d)", what, name, nameOf(e), e.device, e.port)
		}
		return fmt.Sprintf("%s of device id %d port %d", what, e.device, e.port)
	}
	for _, e := range []odEnd{a, b} {
		if _, ok := c.devName[e.device]; !ok {
			why := c.devGone[e.device]
			if why == "" {
				why = "openDCIM did not list it"
			}
			other := a
			if e == a {
				other = b
			}
			c.problem(key(other), "ConnectedDeviceID", "not_found", fmt.Sprintf("the other end is on device id %d, which is not carried over: %s", e.device, why))
			j.refused[pair] = true
			return false
		}
	}
	for _, e := range []odEnd{a, b} {
		if was, ok := j.used[e]; ok {
			other := a
			if e == a {
				other = b
			}
			c.problem(key(e), "ConnectedPort", "taken", fmt.Sprintf("openDCIM has it joined to device %s port %s and also to device %s port %s; a port has one cable, and the first is carried over",
				c.devName[was.device], nameOf(was), c.devName[other.device], nameOf(other)))
			j.refused[pair] = true
			return false
		}
	}
	j.used[a], j.used[b] = b, a
	return true
}

// psuName is the name of a device's power supply: PSU and its number, unless openDCIM has a name
// of its own for it (its default ones are the number and "Power Connection" with the number).
func psuName(label string, n int64) string {
	l := strings.ToLower(label)
	if l == "" || l == strconv.FormatInt(n, 10) || l == "power connection "+strconv.FormatInt(n, 10) {
		return fmt.Sprintf("PSU%d", n)
	}
	return label
}

// powerCables carries over the connections between power supplies and PDU outlets, once each.
func (c *odConverter) powerCables() {
	labels, notes := map[odEnd]string{}, map[odEnd]string{}
	for _, id := range sortedKeys(c.in.powerPorts) {
		for _, p := range c.in.powerPorts[id] {
			labels[odEnd{id, p.PortNumber.int()}], notes[odEnd{id, p.PortNumber.int()}] = p.Label.s(), p.Notes.s()
		}
	}
	// A PDU's end is its outlet's number, which is how dcimsum finds the outlet; another device's
	// is its supply's name.
	nameOf := func(e odEnd) string {
		if c.devKind[e.device] == "pdu" {
			return strconv.FormatInt(e.port, 10)
		}
		return psuName(labels[e], e.port)
	}
	j := newJoins()
	n := 0
	for _, id := range sortedKeys(c.in.powerPorts) {
		ports := sortedBy(c.in.powerPorts[id], func(p odPowerPort) int64 { return p.PortNumber.int() })
		for _, p := range ports {
			if p.ConnectedDeviceID <= 0 {
				continue
			}
			a, b := odEnd{id, p.PortNumber.int()}, odEnd{p.ConnectedDeviceID.int(), p.ConnectedPort.int()}
			// The supply is side A and the outlet side B, as dcimsum draws a cord from the device to
			// its PDU; between two of the same, the lower id first.
			if aPDU, bPDU := c.devKind[a.device] == "pdu", c.devKind[b.device] == "pdu"; aPDU && !bPDU || aPDU == bPDU && b.less(a) {
				a, b = b, a
			}
			if !c.join(a, b, j, nameOf, "power connection") {
				continue
			}
			c.doc.Cables = append(c.doc.Cables, Cable{Ref: fmt.Sprintf("power/%d/%d-%d/%d", a.device, a.port, b.device, b.port), Kind: "power",
				A: End{Device: c.devName[a.device], Port: nameOf(a)}, B: &End{Device: c.devName[b.device], Port: nameOf(b)},
				Description: joinNotes(notes[a], notes[b])})
			n++
		}
	}
	c.out.Counts["power_connections"] = n
}
