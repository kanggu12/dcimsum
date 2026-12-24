package snmp

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/gosnmp/gosnmp"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
)

// Rittal's CMC III (RITTAL-CMC-III-MIB, enterprise 2606.7), which is in its monitoring units, in the
// controllers of its rack PDUs and in its liquid cooling packages. Whatever it is, it answers with one
// list of variables, each with a name in several parts (Phase L1.Current.Value), its value as text with
// the unit in it, and how good it is.

const (
	cmc = ".1.3.6.1.4.1.2606.7."
	// cmcIIIUnitFWRev and cmcIIIUnitSerial.
	cmcFirmware = cmc + "2.4.0"
	cmcSerial   = cmc + "2.6.0"
	// cmcIIIDevTable: 2 the name of what is plugged in.
	cmcDevice = cmc + "4.1.2.1.2"
	// cmcIIIVarTable: 3 cmcIIIVarName, 10 cmcIIIVarValueStr, 14 cmcIIIVarQuality (undefined(1), ok(2),
	// warning(3), alarm(4), info(5)).
	cmcVariable = cmc + "4.2.2.1."
)

// cmcStates are the words for the quality of a variable.
var cmcStates = map[int64]string{2: bmc.OK, 3: bmc.Warning, 4: bmc.Critical, 5: bmc.OK}

// cmcThing is what the variables of one name but its last part say: Phase L1.Current has a DescName, a
// Value and a Status.
type cmcThing struct {
	device uint32
	name   string
	parts  map[string]string
	status string
}

// value is the number a thing has, of what its text begins with: 20.90 degree C.
func (t *cmcThing) value() *float64 {
	s, _, _ := strings.Cut(strings.TrimSpace(t.parts["Value"]), " ")
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	return &v
}

// cmcThings reads the list of variables, and gives the things in it in their order, those that wanted takes
// by their names. The list has several hundred variables, most of them limits and texts of the unit's own
// pages.
func (r *run) cmcThings(wanted func(name string) bool) ([]*cmcThing, error) {
	if err := r.look(cmcVariable); err != nil || r.none[cmcVariable] {
		return nil, err
	}
	split := func(name string) (string, string) {
		i := strings.LastIndexByte(name, '.')
		if i < 0 {
			return name, ""
		}
		return name[:i], name[i+1:]
	}
	// The names are read whole once, and of the values those that say something here, by their rows.
	type variable struct {
		row, of, part string
		device        uint32
	}
	var list []variable
	if err := r.pick(cmcVariable+"3", maxOutlets, func([]uint32) (bool, bool) { return true, false }, func(ix []uint32, v gosnmp.SnmpPDU) {
		if of, part := split(text(v)); len(ix) == 2 && wanted(of) && slices.Contains([]string{"DescName", "Value", "Status"}, part) {
			list = append(list, variable{join(ix), of, part, ix[0]})
		}
	}); err != nil || len(list) == 0 {
		return nil, err
	}
	var names, values []string
	for _, v := range list {
		switch v.part {
		case "DescName":
			names = append(names, cmcVariable+"10."+v.row)
		case "Value":
			values = append(values, cmcVariable+"10."+v.row)
		default:
			values = append(values, cmcVariable+"10."+v.row, cmcVariable+"14."+v.row)
		}
	}
	got, err := r.get(values...)
	if err != nil {
		return nil, err
	}
	called, err := r.fixed(names...)
	if err != nil {
		return nil, err
	}
	var out []*cmcThing
	at := map[string]*cmcThing{}
	for _, v := range list {
		k := strconv.FormatUint(uint64(v.device), 10) + " " + v.of
		if at[k] == nil {
			at[k] = &cmcThing{device: v.device, name: v.of, parts: map[string]string{}, status: bmc.Unknown}
			out = append(out, at[k])
		}
		value := cmcVariable + "10." + v.row
		if v.part == "DescName" {
			at[k].parts[v.part] = text(called[value])
			continue
		}
		at[k].parts[v.part] = text(got[value])
		if v.part == "Status" {
			at[k].status = cmp.Or(cmcStates[number0(got[cmcVariable+"14."+v.row])], bmc.Unknown)
		}
	}
	return out, nil
}

// cmcIdentify says what the unit is, by the first of the devices in it.
func (r *run) cmcIdentify() error {
	if r.t.Scope == collect.Status {
		return nil
	}
	got, err := r.get(cmcFirmware, cmcSerial)
	if err != nil {
		return err
	}
	model := ""
	if err := r.column(cmcDevice, 64, func(_ []uint32, v gosnmp.SnmpPDU) { model = cmp.Or(model, text(v)) }); err != nil {
		return err
	}
	r.identify("Rittal", model, text(got[cmcSerial]), text(got[cmcFirmware]))
	return nil
}

// phaseOf and socketOf take the names of a PDU's phases and sockets apart.
var (
	phaseOf  = regexp.MustCompile(`^(.*?)(Phase L[1-3])\.(Voltage|Current|Power\.Active|Fuses\..*)$`)
	socketOf = regexp.MustCompile(`^(.*?)Sockets\.([^.]+)\.(General|Current|Power\.Active)$`)
)

// cmcPDU reads a rack PDU with a CMC III controller, and tells whether this is one.
func (r *run) cmcPDU() (bool, error) {
	things, err := r.cmcThings(func(name string) bool {
		return name == "Total.Power.Active" || phaseOf.MatchString(name) || socketOf.MatchString(name) || cmcKind(name) != ""
	})
	if err != nil {
		return false, err
	}
	var watts *float64
	phases := map[string]*load{}
	sockets := map[string]*outlet{}
	var loads []*load
	var fuses []load
	var out []*outlet
	for _, t := range things {
		if t.name == "Total.Power.Active" {
			if v := t.value(); v != nil {
				watts = plus(watts, *v)
			}
			continue
		}
		if m := phaseOf.FindStringSubmatch(t.name); m != nil {
			k := strconv.FormatUint(uint64(t.device), 10) + m[1] + m[2]
			p := phases[k]
			if p == nil {
				p = &load{name: strings.TrimPrefix(m[2], "Phase "), kind: loadPhase, status: bmc.Unknown}
				phases[k] = p
				loads = append(loads, p)
			}
			switch m[3] {
			case "Voltage":
				p.volts = t.value()
			case "Current":
				p.amps, p.status = t.value(), t.status
			case "Power.Active":
				p.watts = t.value()
			default:
				// A fuse says only whether it is whole.
				if levelled(t.status) {
					fuses = append(fuses, load{name: cmp.Or(t.parts["DescName"], m[3]), kind: loadBreaker, status: bmc.Critical, percent: ptr(0)})
				}
			}
			continue
		}
		if m := socketOf.FindStringSubmatch(t.name); m != nil {
			k := strconv.FormatUint(uint64(t.device), 10) + m[1] + m[2]
			o := sockets[k]
			if o == nil {
				// Socket 01 is socket 1.
				o = &outlet{number: strings.TrimLeft(strings.TrimPrefix(m[2], "Socket "), "0")}
				sockets[k] = o
				out = append(out, o)
			}
			switch m[3] {
			case "General":
				if name := t.parts["DescName"]; name != m[2] {
					o.name = name
				}
				o.state = map[string]string{"on": "on", "off": "off"}[strings.ToLower(t.parts["Status"])]
			case "Current":
				o.amps = t.value()
			case "Power.Active":
				o.watts = t.value()
			}
		}
	}
	if len(loads) == 0 && watts == nil {
		return false, nil
	}
	list := make([]load, 0, len(loads)+len(fuses))
	for _, p := range loads {
		list = append(list, *p)
	}
	r.setLoads(append(list, fuses...))
	r.total(watts, greatest(list, loadPhase))
	r.outlets(out)
	r.cmcRoom(things)
	return true, r.cmcIdentify()
}

// levelled tells whether a status is a fault.
func levelled(status string) bool { return status == bmc.Warning || status == bmc.Critical }

// cmcRooms are the names of the sensors of the room, by what they begin with, and the kind of each.
var cmcRooms = []struct{ name, kind string }{
	{"Temperature", roomTemperature}, {"Humidity", roomHumidity}, {"Dew Point", roomDewPoint}, {"Leakage", roomWater}, {"Smoke", roomSmoke}, {"Access", roomDoor}, {"Motion", roomMotion}, {"Vandalism", roomVibration},
	{"Vibration", roomVibration}, {"Air Flow", roomAirflow}, {"Airflow", roomAirflow}, {"Differential Pressure", roomPressure}, {"Input", roomContact},
}

// cmcKind is the kind of sensor of the room that a variable is of, empty for any other.
func cmcKind(name string) string {
	for _, k := range cmcRooms {
		if name == k.name || strings.HasPrefix(name, k.name+" ") {
			return k.kind
		}
	}
	return ""
}

// cmcRoom adds the sensors of the room among the variables: those with a plain name. The unit's own
// temperatures and voltages are under System.
func (r *run) cmcRoom(things []*cmcThing) {
	for _, t := range things {
		kind := cmcKind(t.name)
		if kind == "" {
			continue
		}
		said := t.parts["Status"]
		if w := strings.ToLower(said); w == "" || w == "n.a." || w == "inactive" || w == "off" {
			// Nothing is plugged in there, or someone turned it off.
			continue
		}
		name := cmp.Or(t.parts["DescName"], t.name)
		if _, two := twoStates[kind]; !two {
			r.feels(name, "", kind, t.value(), t.status)
			continue
		}
		if kind == roomDoor {
			r.says(name, "", kind, said, "")
			continue
		}
		r.finds(name, "", kind, levelled(t.status), t.status)
	}
}

// cmcSensors reads a monitoring unit, and tells whether this is one.
func (r *run) cmcSensors() (bool, error) {
	things, err := r.cmcThings(func(name string) bool { return cmcKind(name) != "" })
	if err != nil || len(things) == 0 {
		return false, err
	}
	r.cmcRoom(things)
	return true, r.cmcIdentify()
}

// cmcCooling reads a liquid cooling package, and tells whether this is one.
func (r *run) cmcCooling() (bool, error) {
	things, err := r.cmcThings(func(name string) bool {
		part, _, _ := strings.Cut(name, ".")
		return slices.Contains([]string{"Air Temp", "Air Temperatures", "Fans", "Water", "Cooling Capacity", "Leakage Sensor", "Leakage", "Condensate Sensor", "Condensate Pump", "Control Valve"}, part)
	})
	if err != nil {
		return false, err
	}
	found, leak, sensed := false, false, false
	var fan *float64
	rows := []any{}
	seen := map[string]int{}
	for _, t := range things {
		switch {
		case t.name == "Air Temp.Server In.Average" || t.name == "Air Temperatures.Server In.Average":
			// The air it gives to the servers, and the air it takes back from them.
			found = true
			r.sayNumber("cooling.supply_c", t.value(), 1)
		case t.name == "Air Temp.Server Out.Average" || t.name == "Air Temperatures.Server Out.Average":
			found = true
			r.sayNumber("cooling.return_c", t.value(), 1)
		case t.name == "Cooling Capacity":
			found = true
			r.sayNumber("cooling.output_watts", t.value(), 0)
		case strings.HasPrefix(t.name, "Fans.Current Speed."):
			if v := t.value(); v != nil {
				fan = most(fan, *v)
			}
		case t.name == "Leakage Sensor" || t.name == "Leakage":
			sensed = sensed || t.status != bmc.Unknown
			leak = leak || levelled(t.status)
		}
		if levelled(t.status) {
			said := t.parts["Status"]
			// Which of several of one name it is stands in the name of the variable.
			rows = append(rows, row{"alarm": uniq(seen, strings.TrimSpace(t.name+": "+said)), "code": int64(0)})
		}
	}
	if !found {
		return false, nil
	}
	if fan != nil {
		r.sayNumber("cooling.fan_pct", fan, 1)
		mode := "on"
		if *fan == 0 {
			mode = "idle"
		}
		r.say("cooling.mode", mode)
	}
	if sensed {
		r.say("cooling.leak", leak)
	}
	r.res.Facts["cooling.alarms"] = rows
	return true, r.cmcIdentify()
}
