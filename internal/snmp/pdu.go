package snmp

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"

	"github.com/gosnmp/gosnmp"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
)

// PDUs. There is no standard list for them, so two makers' own are read: APC's (PowerNet-MIB, in
// its present form and the one before) and Raritan's (PDU2-MIB, which Server Technology's and
// Legrand's newer units have too). A PDU of another maker is read by the standard sensors, where it
// has them.

// PowerNet-MIB. rPDU2 is of the units made since 2010 or so; rPDU of those before, and the newer ones
// answer it too.
const (
	apc         = ".1.3.6.1.4.1.318.1.1."
	apcIdent    = apc + "26.2.2.1."
	apcStatus   = apc + "26.4.3.1."
	apcPhase    = apc + "26.6.3.1."
	apcBank     = apc + "26.8.3.1."
	apcSwitched = apc + "26.9.2.3.1."
	apcMetered  = apc + "26.9.4.3.1."
	apcClimate  = apc + "26.10.2.2.1."

	apcOldIdent   = apc + "12.1."
	apcOldLoad    = apc + "12.2.3.1.1."
	apcOldOutlets = apc + "12.3.5.1.1."
)

// PDU2-MIB. Every table of measurements has the same columns: 2 whether there is a reading, 3 its
// state and 4 its value; and beside it a table of settings with the unit in 6 and the decimals in 7.
const (
	raritan           = ".1.3.6.1.4.1.13742.6."
	raritanNameplate  = raritan + "3.2.1.1."
	raritanFirmware   = raritan + "3.2.3.1.6"
	raritanInletSet   = raritan + "3.3.4.1."
	raritanInlet      = raritan + "5.2.3.1."
	raritanPoleSet    = raritan + "3.3.6.1."
	raritanPole       = raritan + "5.2.4.1."
	raritanBreakerSet = raritan + "3.4.4.1."
	raritanBreaker    = raritan + "5.3.3.1."
	raritanBreakerTag = raritan + "3.4.3.1.2"
	raritanOutletSet  = raritan + "3.5.4.1."
	raritanOutlet     = raritan + "5.4.3.1."
	raritanOutletTag  = raritan + "3.5.3.1.2"
	raritanOutletName = raritan + "3.5.3.1.3"
	raritanSwitch     = raritan + "4.1.2.1.3"
	raritanProbeSet   = raritan + "3.6.3.1."
	raritanProbe      = raritan + "5.5.3.1."
)

const (
	enterpriseAPC     = 318
	enterpriseRaritan = 13742
	// maxOutlets is the most outlets and readings of outlets: eight linked units of 54 outlets
	// with a dozen readings each.
	maxOutlets = 8192
)

// outlet is an outlet of a PDU.
type outlet struct {
	number, name, state string
	amps, watts         *float64
}

// pdu reads what a PDU gives.
func (r *run) pdu() error {
	var found bool
	var err error
	// The number in sysObjectID says whose list to ask for. Units sold under another name have
	// that name's number and the maker's list, so a recorded PDU is asked for both.
	if r.enterprise == enterpriseAPC || r.t.Kind == "pdu" {
		found, err = r.apcPDU()
	}
	if err == nil && !found && (r.enterprise == enterpriseRaritan || r.t.Kind == "pdu") {
		found, err = r.raritanPDU()
	}
	if err == nil && !found && r.t.Kind == "pdu" {
		r.plainPDU()
	}
	if r.t.Kind == "pdu" || found || err != nil {
		return r.miss(err, "pdu.power_watts", "pdu.current_amps", "pdu.outlets")
	}
	return nil
}

// total stores the sum and the greatest current, where there are any.
func (r *run) total(watts, amps *float64) {
	if watts != nil {
		r.res.Facts["pdu.power_watts"] = round(*watts, 1)
	}
	if amps != nil {
		r.res.Facts["pdu.current_amps"] = round(*amps, 2)
	}
}

// outlets stores the outlets in the order the PDU numbers them.
func (r *run) outlets(list []*outlet) {
	var rows []any
	seen := map[string]int{}
	for _, o := range list {
		rows = append(rows, row{"outlet": uniq(seen, o.number), "name": o.name, "state": o.state, "current_amps": opt(o.amps, 2), "power_watts": opt(o.watts, 1)})
	}
	r.setRows("pdu.outlets", rows)
}

// opt is a cell for a number that may not be there.
func opt(v *float64, digits int) any {
	if v == nil {
		return nil
	}
	return round(*v, digits)
}

// plus adds to a sum that may not have begun.
func plus(sum *float64, v float64) *float64 {
	if sum != nil {
		v += *sum
	}
	return &v
}

// most is the greater of a number that may not be there and another.
func most(a *float64, v float64) *float64 {
	if a != nil {
		v = max(v, *a)
	}
	return &v
}

// table reads columns of a table whose rows have one number each, into cells by row and column.
func (r *run) table(root string, columns ...int) (map[uint32]map[int]gosnmp.SnmpPDU, error) {
	out := map[uint32]map[int]gosnmp.SnmpPDU{}
	for i, c := range columns {
		if err := r.column(root+strconv.Itoa(c), maxOutlets, func(ix []uint32, v gosnmp.SnmpPDU) {
			if out[ix[0]] == nil {
				out[ix[0]] = map[int]gosnmp.SnmpPDU{}
			}
			out[ix[0]][c] = v
		}); err != nil {
			return nil, err
		}
		if i == 0 && len(out) == 0 {
			return out, nil
		}
	}
	return out, nil
}

// apcLoad is the words for the state of a load. 1 and 2 are low and normal, or the other way
// around in the older list; a low load is no fault, as nothing trips by it.
var apcLoad = map[int64]string{1: bmc.OK, 2: bmc.OK, 3: bmc.Warning, 4: bmc.Critical}

// apcClimates is the words for the state of a temperature or a humidity.
var apcClimates = map[int64]string{2: bmc.Critical, 3: bmc.Warning, 4: bmc.OK, 5: bmc.Warning, 6: bmc.Critical}

// apcValue is a number in tenths or hundredths; -1 is the unit saying that it does not measure it.
func apcValue(v gosnmp.SnmpPDU, scale float64) (float64, bool) {
	n := number(v)
	return float64(n) * scale, v.Value != nil && n >= 0
}

// word is the status word for a state, unknown for one that has none.
func word(words map[int64]string, v gosnmp.SnmpPDU) string {
	return cmp.Or(words[number0(v)], bmc.Unknown)
}

// number0 is number, and 0 for a cell that is not there.
func number0(v gosnmp.SnmpPDU) int64 {
	if v.Value == nil {
		return 0
	}
	return number(v)
}

// sense adds a reading to the sensors.
func (r *run) sense(name, kind, unit, status string, v float64) {
	r.readings = append(r.readings, reading{Sensor: bmc.Sensor{Name: name, Kind: kind, Unit: unit, Status: status, Value: bmc.Float(round(v, 2))}})
}

// apcPDU reads an APC PDU, and tells whether this is one. Units linked by their network ports
// answer as one, and their loads are added up.
func (r *run) apcPDU() (bool, error) {
	status, err := r.table(apcStatus, 2, 4, 5)
	if err != nil {
		return false, err
	}
	if len(status) == 0 {
		return r.apcOldPDU()
	}
	phases, err := r.table(apcPhase, 2, 3, 4, 5, 6)
	if err != nil {
		return true, err
	}
	banks, err := r.table(apcBank, 2, 3, 4, 5)
	if err != nil {
		return true, err
	}
	// Which unit a row is of, for units linked together.
	unit := func(module gosnmp.SnmpPDU) string {
		if len(status) < 2 {
			return ""
		}
		return fmt.Sprintf("Unit %d ", number0(module))
	}
	var watts, amps *float64
	for _, i := range sortedKeys(status) {
		s := status[i]
		// In hundredths of a kW.
		if w, ok := apcValue(s[5], 10); ok {
			watts = plus(watts, w)
			r.sense(unit(s[2])+"Power", bmc.Power, "watts", word(apcLoad, s[4]), w)
		}
	}
	for _, i := range sortedKeys(phases) {
		p := phases[i]
		name := fmt.Sprintf("%sPhase %d", unit(p[2]), number0(p[3]))
		if a, ok := apcValue(p[5], 0.1); ok {
			amps = most(amps, a)
			r.sense(name+" current", bmc.Current, "amps", word(apcLoad, p[4]), a)
		}
		if v, ok := apcValue(p[6], 1); ok {
			r.sense(name+" voltage", bmc.Voltage, "volts", bmc.Unknown, v)
		}
	}
	for _, i := range sortedKeys(banks) {
		b := banks[i]
		if a, ok := apcValue(b[5], 0.1); ok {
			r.sense(fmt.Sprintf("%sBank %d current", unit(b[2]), number0(b[3])), bmc.Current, "amps", word(apcLoad, b[4]), a)
		}
	}
	r.total(watts, amps)
	climate, err := r.table(apcClimate, 6, 3, 8, 9, 10, 11)
	if err != nil {
		return true, err
	}
	for _, i := range sortedKeys(climate) {
		c := climate[i]
		if number0(c[6]) != 2 {
			// No probe in the socket.
			continue
		}
		name := cmp.Or(text(c[3]), fmt.Sprintf("Probe %d", i))
		if t := number0(c[8]); c[8].Value != nil && number0(c[9]) > 1 {
			r.sense(name+" temperature", bmc.Temperature, "celsius", word(apcClimates, c[9]), float64(t)/10)
		}
		if h, ok := apcValue(c[10], 1); ok && number0(c[11]) > 1 {
			r.sense(name+" humidity", bmc.Other, "percent", word(apcClimates, c[11]), h)
		}
	}
	r.putSensors()
	if r.t.Scope != collect.Status {
		ident, err := r.table(apcIdent, 8, 6, 9)
		if err != nil {
			return true, err
		}
		for _, i := range sortedKeys(ident)[:min(len(ident), 1)] {
			r.identify("APC", text(ident[i][8]), text(ident[i][9]), text(ident[i][6]))
		}
	}
	return true, r.apcOutlets(unit)
}

// apcOutlets reads the outlets: those that can be switched, those that are measured, or both.
func (r *run) apcOutlets(unit func(gosnmp.SnmpPDU) string) error {
	switched, err := r.table(apcSwitched, 2, 3, 4, 5)
	if err != nil {
		return err
	}
	metered, err := r.table(apcMetered, 2, 3, 4, 6, 7)
	if err != nil {
		return err
	}
	all := map[uint32]*outlet{}
	for _, t := range []map[uint32]map[int]gosnmp.SnmpPDU{switched, metered} {
		for i, o := range t {
			if all[i] == nil {
				all[i] = &outlet{number: unit(o[2]) + strconv.FormatInt(number0(o[4]), 10), name: text(o[3])}
			}
		}
	}
	for i, o := range switched {
		all[i].state = map[int64]string{1: "off", 2: "on"}[number0(o[5])]
	}
	for i, o := range metered {
		if a, ok := apcValue(o[6], 0.1); ok {
			all[i].amps = &a
		}
		if w, ok := apcValue(o[7], 1); ok {
			all[i].watts = &w
		}
	}
	var list []*outlet
	for _, i := range sortedKeys(all) {
		list = append(list, all[i])
	}
	r.outlets(list)
	return nil
}

// apcOldPDU reads an APC PDU from before rPDU2.
func (r *run) apcOldPDU() (bool, error) {
	got, err := r.get(apcOldIdent+"1.0", apcOldIdent+"3.0", apcOldIdent+"5.0", apcOldIdent+"6.0", apcOldIdent+"16.0")
	if err != nil || len(got) == 0 {
		return false, err
	}
	r.identify("APC", text(got[apcOldIdent+"5.0"]), text(got[apcOldIdent+"6.0"]), text(got[apcOldIdent+"3.0"]))
	var watts, amps *float64
	if w, ok := apcValue(got[apcOldIdent+"16.0"], 1); ok {
		watts = &w
	}
	loads, err := r.table(apcOldLoad, 2, 3, 4, 5)
	if err != nil {
		return true, err
	}
	for _, i := range sortedKeys(loads) {
		l := loads[i]
		a, ok := apcValue(l[2], 0.1)
		if !ok {
			continue
		}
		// A row is of a phase, or of one of its breakers.
		name := fmt.Sprintf("Phase %d current", number0(l[4]))
		if b := number0(l[5]); b > 0 {
			name = fmt.Sprintf("Bank %d current", b)
		} else {
			amps = most(amps, a)
		}
		r.sense(name, bmc.Current, "amps", word(apcLoad, l[3]), a)
	}
	r.total(watts, amps)
	r.putSensors()
	outlets, err := r.table(apcOldOutlets, 4, 2, 7)
	if err != nil {
		return true, err
	}
	var list []*outlet
	for _, i := range sortedKeys(outlets) {
		o := outlets[i]
		at := &outlet{number: strconv.FormatUint(uint64(i), 10), name: text(o[2]), state: map[int64]string{1: "on", 2: "off"}[number0(o[4])]}
		// 0 is also what a unit that does not measure its outlets answers.
		if a, ok := apcValue(o[7], 0.1); ok && a > 0 {
			at.amps = &a
		}
		list = append(list, at)
	}
	r.outlets(list)
	return true, nil
}

// Kinds of reading in PDU2-MIB that are kept.
const (
	raritanAmps  = 1
	raritanVolts = 4
	raritanWatts = 5
)

// raritanStates is the words for the state of a reading: past a limit someone set, or a sensor that
// knows only good and bad.
var raritanStates = map[int64]string{
	2: bmc.Critical, 3: bmc.Warning, 4: bmc.OK, 5: bmc.Warning, 6: bmc.Critical, 9: bmc.Critical, 10: bmc.OK, 11: bmc.Critical, 12: bmc.OK, 14: bmc.Critical,
}

// raritanPart is an inlet, a phase, a breaker or an outlet: the numbers of its row but the last,
// which is the kind of reading.
type raritanPart [3]uint32

// raritanReading is a value and its state.
type raritanReading struct {
	value float64
	state string
}

// raritanParts reads one of the tables of measurements. parts is how many numbers name a part.
func (r *run) raritanParts(settings, measured string, parts int) (map[raritanPart]map[uint32]raritanReading, []raritanPart, error) {
	type key struct {
		part raritanPart
		kind uint32
	}
	of := func(ix []uint32) (key, bool) {
		var k key
		if len(ix) != parts+1 {
			return k, false
		}
		copy(k.part[:], ix[:parts])
		k.kind = ix[parts]
		return k, k.kind == raritanAmps || k.kind == raritanVolts || k.kind == raritanWatts
	}
	cells := [3]map[key]int64{{}, {}, {}}
	var order []key
	for i, oid := range []string{measured + "4", measured + "3", settings + "7"} {
		if err := r.column(oid, maxOutlets, func(ix []uint32, v gosnmp.SnmpPDU) {
			if k, ok := of(ix); ok {
				cells[i][k] = number(v)
				if i == 0 {
					order = append(order, k)
				}
			}
		}); err != nil {
			return nil, nil, err
		}
		if len(order) == 0 {
			return nil, nil, nil
		}
	}
	out := map[raritanPart]map[uint32]raritanReading{}
	var list []raritanPart
	for _, k := range order {
		// -1 is a reading that cannot be had now.
		if state, ok := cells[1][k]; ok && state == -1 {
			continue
		}
		if out[k.part] == nil {
			out[k.part] = map[uint32]raritanReading{}
			list = append(list, k.part)
		}
		out[k.part][k.kind] = raritanReading{
			value: float64(cells[0][k]) / math.Pow10(int(max(min(cells[2][k], 9), 0))), state: cmp.Or(raritanStates[cells[1][k]], bmc.Unknown),
		}
	}
	return out, list, nil
}

// names2 reads a column of names of parts that two numbers name: the unit and the part.
func (r *run) names2(oid string) (map[raritanPart]string, error) {
	out := map[raritanPart]string{}
	return out, r.column(oid, maxOutlets, func(ix []uint32, v gosnmp.SnmpPDU) {
		if len(ix) == 2 {
			out[raritanPart{ix[0], ix[1]}] = text(v)
		}
	})
}

// raritanPDU reads a PDU with Raritan's list, and tells whether this is one.
func (r *run) raritanPDU() (bool, error) {
	inlets, order, err := r.raritanParts(raritanInletSet, raritanInlet, 2)
	if err != nil || len(order) == 0 {
		return false, err
	}
	// Linked units answer as one, and are told apart by their number.
	units := map[uint32]bool{}
	for _, p := range order {
		units[p[0]] = true
	}
	unit := func(p raritanPart) string {
		if len(units) < 2 {
			return ""
		}
		return fmt.Sprintf("Unit %d ", p[0])
	}
	// put makes the sensors of one part, and returns its current.
	put := func(name string, got map[uint32]raritanReading) *float64 {
		if w, ok := got[raritanWatts]; ok {
			r.sense(name+" power", bmc.Power, "watts", w.state, w.value)
		}
		if v, ok := got[raritanVolts]; ok {
			r.sense(name+" voltage", bmc.Voltage, "volts", v.state, v.value)
		}
		if a, ok := got[raritanAmps]; ok {
			r.sense(name+" current", bmc.Current, "amps", a.state, a.value)
			return &a.value
		}
		return nil
	}
	var watts, amps *float64
	for _, p := range order {
		if a := put(fmt.Sprintf("%sInlet %d", unit(p), p[1]), inlets[p]); a != nil {
			amps = most(amps, *a)
		}
		if w, ok := inlets[p][raritanWatts]; ok {
			watts = plus(watts, w.value)
		}
	}
	poles, order, err := r.raritanParts(raritanPoleSet, raritanPole, 3)
	if err != nil {
		return true, err
	}
	for _, p := range order {
		// The fourth pole is the neutral, which no breaker of the PDU watches.
		if a := put(fmt.Sprintf("%sInlet %d L%d", unit(p), p[1], p[2]), poles[p]); a != nil && p[2] < 4 {
			amps = most(amps, *a)
		}
	}
	r.total(watts, amps)
	breakers, order, err := r.raritanParts(raritanBreakerSet, raritanBreaker, 2)
	if err != nil {
		return true, err
	}
	if len(order) > 0 {
		tags, err := r.names2(raritanBreakerTag)
		if err != nil {
			return true, err
		}
		for _, p := range order {
			put(unit(p)+"Breaker "+cmp.Or(tags[p], strconv.FormatUint(uint64(p[1]), 10)), breakers[p])
		}
	}
	if err := r.raritanProbes(); err != nil {
		return true, err
	}
	r.putSensors()
	if r.t.Scope != collect.Status {
		plate, err := r.table(raritanNameplate, 3, 2, 4)
		if err != nil {
			return true, err
		}
		firmware := ""
		if err := r.column(raritanFirmware, 64, func(_ []uint32, v gosnmp.SnmpPDU) { firmware = cmp.Or(firmware, text(v)) }); err != nil {
			return true, err
		}
		for _, i := range sortedKeys(plate)[:min(len(plate), 1)] {
			r.identify(text(plate[i][2]), text(plate[i][3]), text(plate[i][4]), firmware)
		}
	}
	return true, r.raritanOutlets(unit)
}

// raritanOutlets reads the outlets.
func (r *run) raritanOutlets(unit func(raritanPart) string) error {
	tags, err := r.names2(raritanOutletTag)
	if err != nil || len(tags) == 0 {
		return err
	}
	names, err := r.names2(raritanOutletName)
	if err != nil {
		return err
	}
	// The state of those that can be switched.
	states := map[raritanPart]string{}
	if err := r.column(raritanSwitch, maxOutlets, func(ix []uint32, v gosnmp.SnmpPDU) {
		if len(ix) == 2 {
			states[raritanPart{ix[0], ix[1]}] = map[int64]string{7: "on", 8: "off"}[number(v)]
		}
	}); err != nil {
		return err
	}
	// Most units do not measure each outlet, and have no such rows.
	got, _, err := r.raritanParts(raritanOutletSet, raritanOutlet, 2)
	if err != nil {
		return err
	}
	order := make([]raritanPart, 0, len(tags))
	for p := range tags {
		order = append(order, p)
	}
	sortParts(order)
	var list []*outlet
	for _, p := range order {
		o := &outlet{number: unit(p) + cmp.Or(tags[p], strconv.FormatUint(uint64(p[1]), 10)), name: names[p], state: states[p]}
		if a, ok := got[p][raritanAmps]; ok {
			o.amps = &a.value
		}
		if w, ok := got[p][raritanWatts]; ok {
			o.watts = &w.value
		}
		list = append(list, o)
	}
	r.outlets(list)
	return nil
}

// raritanProbes reads the probes plugged into a PDU: temperature and humidity, and those that know
// only good and bad, as of water.
func (r *run) raritanProbes() error {
	type probe struct {
		kind, digits, state, value int64
		name                       string
	}
	list := map[raritanPart]*probe{}
	var order []raritanPart
	if err := r.column(raritanProbeSet+"2", maxSensors, func(ix []uint32, v gosnmp.SnmpPDU) {
		if len(ix) == 2 {
			p := raritanPart{ix[0], ix[1]}
			list[p] = &probe{kind: number(v), state: -1}
			order = append(order, p)
		}
	}); err != nil || len(list) == 0 {
		return err
	}
	for _, c := range []struct {
		oid string
		f   func(p *probe, v gosnmp.SnmpPDU)
	}{
		{raritanProbeSet + "4", func(p *probe, v gosnmp.SnmpPDU) { p.name = text(v) }},
		{raritanProbeSet + "17", func(p *probe, v gosnmp.SnmpPDU) { p.digits = number(v) }},
		{raritanProbe + "3", func(p *probe, v gosnmp.SnmpPDU) { p.state = number(v) }},
		{raritanProbe + "4", func(p *probe, v gosnmp.SnmpPDU) { p.value = number(v) }},
	} {
		if err := r.column(c.oid, maxSensors, func(ix []uint32, v gosnmp.SnmpPDU) {
			if len(ix) == 2 {
				if p := list[raritanPart{ix[0], ix[1]}]; p != nil {
					c.f(p, v)
				}
			}
		}); err != nil {
			return err
		}
	}
	for _, at := range order {
		p := list[at]
		if p.state == -1 {
			continue
		}
		name := cmp.Or(p.name, fmt.Sprintf("Probe %d", at[1]))
		status := cmp.Or(raritanStates[p.state], bmc.Unknown)
		v := float64(p.value) / math.Pow10(int(max(min(p.digits, 9), 0)))
		switch p.kind {
		case 10:
			r.sense(name, bmc.Temperature, "celsius", status, v)
		case 11:
			r.sense(name, bmc.Other, "percent", status, v)
		default:
			// The state is all there is to say of water, smoke or a door.
			r.readings = append(r.readings, reading{Sensor: bmc.Sensor{Name: name, Kind: bmc.Other, Status: status}})
		}
	}
	return nil
}

// sortParts puts parts in the order of their numbers.
func sortParts(list []raritanPart) {
	slices.SortFunc(list, func(a, b raritanPart) int {
		return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1]), cmp.Compare(a[2], b[2]))
	})
}

// plainPDU works out what a PDU gives from the standard sensors: those nearest to the unit itself
// in the list of parts are of the whole, and those further in are of outlets and breakers.
func (r *run) plainPDU() {
	depth := func(i uint32) int {
		n := 0
		for p := r.parts[i]; p != nil && n < 16; p = r.parts[p.in] {
			n++
		}
		return n
	}
	top := map[string]int{}
	for _, s := range r.readings {
		if d, ok := top[s.Kind]; s.Value != nil && (!ok || depth(s.part) < d) {
			top[s.Kind] = depth(s.part)
		}
	}
	var watts, amps *float64
	for _, s := range r.readings {
		if s.Value == nil || depth(s.part) != top[s.Kind] {
			continue
		}
		switch s.Kind {
		case bmc.Power:
			watts = plus(watts, *s.Value)
		case bmc.Current:
			amps = most(amps, *s.Value)
		}
	}
	r.total(watts, amps)
}
