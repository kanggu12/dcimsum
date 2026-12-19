package snmp

import (
	"cmp"
	"math"
	"strings"

	"github.com/gosnmp/gosnmp"

	"github.com/kanggu12/dcimsum/internal/hw/bmc"
)

// ENTITY-MIB: the parts the device is made of, each in another.
const (
	entity       = ".1.3.6.1.2.1.47.1.1.1.1."
	entDescr     = entity + "2"
	entIn        = entity + "4"
	entClass     = entity + "5"
	entName      = entity + "7"
	entFirmware  = entity + "9"
	entSoftware  = entity + "10"
	entSerial    = entity + "11"
	entMaker     = entity + "12"
	entModel     = entity + "13"
	classChassis = 3
	classStack   = 11
)

// ENTITY-SENSOR-MIB: what the parts that are sensors read.
const (
	entitySensor  = ".1.3.6.1.2.1.99.1.1.1."
	sensorType    = entitySensor + "1"
	sensorScale   = entitySensor + "2"
	sensorDigits  = entitySensor + "3"
	sensorValue   = entitySensor + "4"
	sensorOper    = entitySensor + "5"
	sensorDisplay = entitySensor + "6"
)

const (
	// maxParts is the most parts of one device that are read: a chassis full of line cards has
	// each socket, transceiver and sensor in its list.
	maxParts = 20_000
	// maxSensors is the most sensors. A transceiver has five.
	maxSensors = 4096
)

// part is a part of the device.
type part struct {
	index, in                                             uint32
	class                                                 int64
	name, descr, firmware, software, serial, maker, model string
}

// called is the part's name, or what it is for one without.
func (p *part) called() string { return cmp.Or(p.name, p.descr) }

// readParts reads columns of the parts. A part the first column did not have is left out: the
// device changed in between.
func (r *run) readParts(first string, f func(p *part, v gosnmp.SnmpPDU), more ...struct {
	oid string
	f   func(p *part, v gosnmp.SnmpPDU)
}) error {
	parts := map[uint32]*part{}
	if err := r.column(first, maxParts, func(ix []uint32, v gosnmp.SnmpPDU) {
		p := &part{index: ix[0]}
		f(p, v)
		parts[ix[0]] = p
	}); err != nil || len(parts) == 0 {
		return err
	}
	for _, c := range more {
		if err := r.column(c.oid, maxParts, func(ix []uint32, v gosnmp.SnmpPDU) {
			if p := parts[ix[0]]; p != nil {
				c.f(p, v)
			}
		}); err != nil {
			return err
		}
	}
	r.parts = parts
	return nil
}

// col is a column of the parts and where it goes.
func col(oid string, f func(p *part, v gosnmp.SnmpPDU)) struct {
	oid string
	f   func(p *part, v gosnmp.SnmpPDU)
} {
	return struct {
		oid string
		f   func(p *part, v gosnmp.SnmpPDU)
	}{oid, f}
}

// classes are the words for entPhysicalClass; every other kind is "other".
var classes = map[int64]string{3: "chassis", 6: "power_supply", 7: "fan", 9: "module", 10: "port", 11: "stack"}

// inventory reads what the device is: maker, model, serial number and the parts with one of their
// own.
func (r *run) inventory() error {
	keys := []string{"system.manufacturer", "system.product", "system.serial", "snmp.firmware", "snmp.parts"}
	err := r.readParts(entClass, func(p *part, v gosnmp.SnmpPDU) { p.class = number(v) },
		col(entDescr, func(p *part, v gosnmp.SnmpPDU) { p.descr = text(v) }),
		col(entIn, func(p *part, v gosnmp.SnmpPDU) { p.in = uint32(number(v)) }),
		col(entName, func(p *part, v gosnmp.SnmpPDU) { p.name = text(v) }),
		col(entFirmware, func(p *part, v gosnmp.SnmpPDU) { p.firmware = bmc.Clean(text(v)) }),
		col(entSoftware, func(p *part, v gosnmp.SnmpPDU) { p.software = bmc.Clean(text(v)) }),
		col(entSerial, func(p *part, v gosnmp.SnmpPDU) { p.serial = bmc.Clean(text(v)) }),
		col(entMaker, func(p *part, v gosnmp.SnmpPDU) { p.maker = bmc.Clean(text(v)) }),
		col(entModel, func(p *part, v gosnmp.SnmpPDU) { p.model = bmc.Clean(text(v)) }),
	)
	if err != nil {
		return r.miss(err, keys...)
	}
	// The device itself is the first chassis; the first member of a stack stands for it.
	var top *part
	software := ""
	var rows []any
	seen := map[string]int{}
	for _, i := range sortedKeys(r.parts) {
		p := r.parts[i]
		if top == nil && p.class == classChassis {
			top = p
		}
		software = cmp.Or(software, p.software)
		if p.serial != "" {
			class := cmp.Or(classes[p.class], "other")
			rows = append(rows, row{
				"name": uniq(seen, cmp.Or(p.called(), class)), "class": class, "model": p.model, "serial": p.serial, "firmware": cmp.Or(p.software, p.firmware),
			})
		}
	}
	if top != nil {
		r.identify(top.maker, top.model, top.serial, cmp.Or(top.software, software, top.firmware))
	} else {
		r.identify("", "", "", software)
	}
	r.setRows("snmp.parts", rows)
	return r.miss(nil, keys...)
}

// identify stores what the device is, where nothing else said it before. The maker is taken from
// the number in sysObjectID when no list has its name.
func (r *run) identify(maker, product, serial, firmware string) {
	for k, v := range map[string]string{
		"system.manufacturer": cmp.Or(maker, makers[r.enterprise]), "system.product": product, "system.serial": serial, "snmp.firmware": firmware,
	} {
		if _, ok := r.res.Facts[k]; !ok && v != "" {
			r.res.Facts[k] = v
			delete(r.res.Missing, k)
		}
	}
}

// units are the kinds and units of entPhySensorType, as bmc.sensors has them.
var units = map[int64][2]string{
	3: {bmc.Voltage, "volts"}, 4: {bmc.Voltage, "volts"}, 5: {bmc.Current, "amps"}, 6: {bmc.Power, "watts"}, 7: {bmc.Other, "hertz"},
	8: {bmc.Temperature, "celsius"}, 9: {bmc.Other, "percent"}, 10: {bmc.Fan, "rpm"}, 11: {bmc.Other, "cfm"},
}

// reading is a sensor of the standard table.
type reading struct {
	bmc.Sensor
	part uint32
}

// sensors reads the standard table of sensors. The sensors that makers keep in lists of their own
// are read with the PDUs.
func (r *run) sensors() error {
	type raw struct{ typ, scale, digits, value, oper int64 }
	list := map[uint32]*raw{}
	display := map[uint32]string{}
	if err := r.column(sensorType, maxSensors, func(ix []uint32, v gosnmp.SnmpPDU) { list[ix[0]] = &raw{typ: number(v), scale: 9} }); err != nil || len(list) == 0 {
		return r.missSensors(err)
	}
	for _, c := range []struct {
		oid string
		f   func(s *raw, v gosnmp.SnmpPDU)
	}{
		{sensorScale, func(s *raw, v gosnmp.SnmpPDU) { s.scale = number(v) }},
		{sensorDigits, func(s *raw, v gosnmp.SnmpPDU) { s.digits = number(v) }},
		{sensorValue, func(s *raw, v gosnmp.SnmpPDU) { s.value = number(v) }},
		{sensorOper, func(s *raw, v gosnmp.SnmpPDU) { s.oper = number(v) }},
	} {
		if err := r.column(c.oid, maxSensors, func(ix []uint32, v gosnmp.SnmpPDU) {
			if s := list[ix[0]]; s != nil {
				c.f(s, v)
			}
		}); err != nil {
			return r.missSensors(err)
		}
	}
	if err := r.column(sensorDisplay, maxSensors, func(ix []uint32, v gosnmp.SnmpPDU) { display[ix[0]] = text(v) }); err != nil {
		return r.missSensors(err)
	}
	if r.parts == nil {
		// A short reading has no list of parts yet, and the sensors' names are in it.
		if err := r.readParts(entDescr, func(p *part, v gosnmp.SnmpPDU) { p.descr = text(v) },
			col(entName, func(p *part, v gosnmp.SnmpPDU) { p.name = text(v) }),
			col(entIn, func(p *part, v gosnmp.SnmpPDU) { p.in = uint32(number(v)) })); err != nil {
			return r.missSensors(err)
		}
	}
	for _, i := range sortedKeys(list) {
		s := list[i]
		what, ok := units[s.typ]
		if !ok {
			// The light a transceiver sends and gets is "other", with its unit in words.
			what = [2]string{bmc.Other, display[i]}
		}
		// A name of its own, with what it is in: "Temperature" alone says nothing of which.
		name := ""
		if p := r.parts[i]; p != nil {
			name = p.called()
			if up := r.parts[p.in]; up != nil && up.class != classChassis && up.class != classStack && len(name) < 16 && up.called() != "" && !strings.Contains(name, up.called()) {
				name = up.called() + " " + name
			}
		}
		out := bmc.Sensor{Name: cmp.Or(name, what[0]), Kind: what[0], Unit: what[1], Status: bmc.Unknown}
		// 2 is a sensor that gives no value now, as of an empty socket; 3 one that is broken.
		if s.oper == 0 || s.oper == 1 {
			// The scale counts steps of a thousand around 9, which is the unit itself.
			v := float64(s.value) * math.Pow10(int(max(min(3*(s.scale-9), 24), -24))) / math.Pow10(int(max(min(s.digits, 9), -8)))
			out.Value = bmc.Float(v)
		} else if s.oper == 2 {
			continue
		}
		r.readings = append(r.readings, reading{Sensor: out, part: i})
	}
	r.putSensors()
	return nil
}

// missSensors notes that there are no sensors, unless the maker's own list gives some.
func (r *run) missSensors(err error) error { return r.miss(err, "snmp.sensors") }

// putSensors writes the sensors read so far into their fact.
func (r *run) putSensors() {
	rows := make([]any, 0, len(r.readings))
	seen := map[string]int{}
	for _, s := range r.readings {
		s.Name = uniq(seen, s.Name)
		rows = append(rows, s.Row())
	}
	if len(rows) > 0 {
		r.res.Facts["snmp.sensors"] = rows
		delete(r.res.Missing, "snmp.sensors")
	}
}
