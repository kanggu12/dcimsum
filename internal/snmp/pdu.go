package snmp

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/gosnmp/gosnmp"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
)

// PDUs by APC (PowerNet-MIB, in its present form and the one before) and Raritan (PDU2-MIB, which
// Server Technology's and Legrand's newer units have too). makers.go says which list is asked for, and
// the other makers have files of their own.

// PowerNet-MIB. rPDU2 is of the units made since 2010 or so; rPDU of those before, and the newer ones
// answer it too.
const (
	apc         = ".1.3.6.1.4.1.318.1.1."
	apcIdent    = apc + "26.2.2.1."
	apcStatus   = apc + "26.4.3.1."
	apcRatings  = apc + "26.4.2.1."
	apcPhase    = apc + "26.6.3.1."
	apcBank     = apc + "26.8.3.1."
	apcBreakers = apc + "26.8.2.1."
	apcSwitched = apc + "26.9.2.3.1."
	apcMetered  = apc + "26.9.4.3.1."
	apcClimate  = apc + "26.10.2.2.1."

	// apcOld is the list of the units before, which CyberPower's has the shape of (oldPDU).
	apcOld        = apc + "12."
	apcOldOutlets = apcOld + "3.5.1.1."
)

// PDU2-MIB. Every table of measurements has the same columns: 2 whether there is a reading, 3 its
// state and 4 its value; and beside it a table of settings with the unit in 6 and the decimals in 7.
const (
	raritan           = ".1.3.6.1.4.1.13742.6."
	raritanNameplate  = raritan + "3.2.1.1."
	raritanFirmware   = raritan + "3.2.3.1.6"
	raritanInletRated = raritan + "3.3.3.1.7"
	raritanInletSet   = raritan + "3.3.4.1."
	raritanInlet      = raritan + "5.2.3.1."
	raritanPoleSet    = raritan + "3.3.6.1."
	raritanPole       = raritan + "5.2.4.1."
	raritanBreakerSet = raritan + "3.4.4.1."
	raritanBreaker    = raritan + "5.3.3.1."
	raritanBreakerTag = raritan + "3.4.3.1.2"
	raritanBreakerCap = raritan + "3.4.3.1.5"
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
	if r.none[root] {
		return out, nil
	}
	defer func() { r.expect = 0 }()
	for i, c := range columns {
		fixed := c < 0
		c = max(c, -c)
		if err := r.readColumn(root+strconv.Itoa(c), fixed, maxOutlets, func(ix []uint32, v gosnmp.SnmpPDU) {
			if out[ix[0]] == nil {
				out[ix[0]] = map[int]gosnmp.SnmpPDU{}
			}
			out[ix[0]][c] = v
		}); err != nil {
			return nil, err
		}
		r.expect = uint32(min(len(out), manyRows))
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

// apcPDU reads an APC PDU, and tells whether this is one. Units linked by their network ports
// answer as one, and their loads are added up.
func (r *run) apcPDU() (bool, error) {
	if err := r.look(apcStatus, apcPhase, apcBank, apcRatings, apcBreakers, apcClimate, apcSwitched, apcMetered); err != nil {
		return false, err
	}
	status, err := r.table(apcStatus, still(2), 4, 5)
	if err != nil {
		return false, err
	}
	if len(status) == 0 {
		return false, nil
	}
	phases, err := r.table(apcPhase, still(2), still(3), 4, 5, 6, 7)
	if err != nil {
		return true, err
	}
	banks, err := r.table(apcBank, still(2), still(3), 4, 5)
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
	// What each unit and each of its breakers may carry, where the model says it. A rating does not
	// change, but the load is held against it every time.
	ratings, err := r.table(apcRatings, still(2), still(12), still(13))
	if err != nil {
		return true, err
	}
	rated := map[int64]map[int]gosnmp.SnmpPDU{}
	for _, p := range ratings {
		rated[number0(p[2])] = p
	}
	breakers, err := r.table(apcBreakers, still(2), still(3), still(5))
	if err != nil {
		return true, err
	}
	var watts *float64
	var loads []load
	for _, i := range sortedKeys(status) {
		s := status[i]
		// In hundredths of a kW.
		if w := amount(s[5], 10); w != nil {
			watts = plus(watts, *w)
			l := load{name: strings.TrimSpace(unit(s[2]) + "Total"), kind: loadInput, watts: w, status: word(apcLoad, s[4])}
			// The rating is in tenths of a kW.
			if most := amount(rated[number0(s[2])][13], 100); most != nil && *most > 0 {
				l.percent = ptr(100 * *w / *most)
			}
			loads = append(loads, l)
		}
	}
	for _, i := range sortedKeys(phases) {
		p := phases[i]
		loads = append(loads, load{name: fmt.Sprintf("%sPhase %d", unit(p[2]), number0(p[3])), kind: loadPhase, amps: amount(p[5], 0.1), rated: amount(rated[number0(p[2])][12], 1),
			volts: amount(p[6], 1), watts: amount(p[7], 10), status: word(apcLoad, p[4])})
	}
	for _, i := range sortedKeys(banks) {
		b := banks[i]
		l := load{name: fmt.Sprintf("%sBank %d", unit(b[2]), number0(b[3])), kind: loadBreaker, amps: amount(b[5], 0.1), status: word(apcLoad, b[4])}
		for _, c := range breakers {
			if number0(c[2]) == number0(b[2]) && number0(c[3]) == number0(b[3]) {
				l.rated = amount(c[5], 1)
			}
		}
		loads = append(loads, l)
	}
	r.setLoads(loads)
	r.total(watts, greatest(loads, loadPhase, loadBreaker))
	climate, err := r.table(apcClimate, 6, still(3), 8, 9, 10, 11)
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
		if number0(c[9]) > 1 {
			r.feels(name, "temperature", roomTemperature, signed(c[8], 0.1), word(apcClimates, c[9]))
		}
		if number0(c[11]) > 1 {
			r.feels(name, "humidity", roomHumidity, amount(c[10], 1), word(apcClimates, c[11]))
		}
	}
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
	switched, err := r.table(apcSwitched, still(2), still(3), still(4), 5)
	if err != nil {
		return err
	}
	metered, err := r.table(apcMetered, still(2), still(3), still(4), 6, 7)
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
func (r *run) apcOldPDU() (bool, error) { return r.oldPDU(apcOld, "APC") }

// oldPDU reads a PDU with the list that APC's had before rPDU2, or one of the same shape under another
// maker's number: what it is under 1, the loads and what they may be under 2, and the outlets under 3.
func (r *run) oldPDU(list, maker string) (bool, error) {
	ident := list + "1."
	if err := r.look(list+"2.3.1.1.", list+"2.1.6.1.", list+"3.5.1.1."); err != nil {
		return false, err
	}
	got, err := r.fixed(ident+"1.0", ident+"3.0", ident+"5.0", ident+"6.0", list+"2.1.1.0")
	if err != nil || len(got) == 0 {
		return false, err
	}
	whole, err := r.get(ident + "16.0")
	if err != nil {
		return false, err
	}
	rows, err := r.table(list+"2.3.1.1.", 2, 3, still(4), still(5), 6, 7)
	if err != nil {
		return true, err
	}
	if len(rows) == 0 && got[ident+"5.0"].Value == nil {
		// Something of the list, and no PDU.
		return false, nil
	}
	r.identify(maker, text(got[ident+"5.0"]), text(got[ident+"6.0"]), text(got[ident+"3.0"]))
	banks, err := r.table(list+"2.1.6.1.", still(2), still(3))
	if err != nil {
		return true, err
	}
	// Some units do not say which phase or bank a row is of. The phases stand before the banks, so the first is
	// the phase.
	unsaid := true
	for _, l := range rows {
		unsaid = unsaid && l[4].Value == nil && l[5].Value == nil
	}
	var watts *float64
	var loads []load
	for n, i := range sortedKeys(rows) {
		l := rows[i]
		// A row is of a phase, or of one of its breakers. The volts and watts are CyberPower's alone.
		at := load{name: fmt.Sprintf("Phase %d", number0(l[4])), kind: loadPhase, amps: amount(l[2], 0.1), rated: amount(got[list+"2.1.1.0"], 1), status: word(apcLoad, l[3])}
		at.volts, at.watts = amount(l[6], 0.1), amount(l[7], 1)
		b := number0(l[5])
		if unsaid {
			at.name, b = "Phase 1", int64(n)
		}
		if b > 0 {
			at.name, at.kind, at.rated = fmt.Sprintf("Bank %d", b), loadBreaker, nil
			for _, c := range banks {
				if number0(c[2]) == b {
					at.rated = amount(c[3], 1)
				}
			}
		} else if at.watts != nil {
			watts = plus(watts, *at.watts)
		}
		loads = append(loads, at)
	}
	// APC's say the watts of the whole; 0 of a unit that has a load is one that does not measure it.
	if w := amount(whole[ident+"16.0"], 1); maker == "APC" && w != nil {
		watts = w
	}
	r.setLoads(loads)
	r.total(watts, greatest(loads, loadPhase, loadBreaker))
	outlets, err := r.table(list+"3.5.1.1.", 4, still(2), 7, 8)
	if err != nil {
		return true, err
	}
	var out []*outlet
	for _, i := range sortedKeys(outlets) {
		o := outlets[i]
		at := &outlet{number: strconv.FormatUint(uint64(i), 10), name: text(o[2]), state: map[int64]string{1: "on", 2: "off"}[number0(o[4])]}
		// 0 is also what a unit that does not measure its outlets answers.
		if a := amount(o[7], 0.1); a != nil && *a > 0 {
			at.amps, at.watts = a, amount(o[8], 1)
		}
		out = append(out, at)
	}
	r.outlets(out)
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
	if r.none[measured] {
		return nil, nil, nil
	}
	for i, oid := range []string{measured + "4", measured + "3", settings + "7"} {
		// Of the dozen kinds of reading that every part has, only the ones that are kept are asked for again.
		if err := r.pick(oid, maxOutlets, func(ix []uint32) (bool, bool) { _, ok := of(ix); return ok, i < 2 }, func(ix []uint32, v gosnmp.SnmpPDU) {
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
	return out, r.readColumn(oid, true, maxOutlets, func(ix []uint32, v gosnmp.SnmpPDU) {
		if len(ix) == 2 {
			out[raritanPart{ix[0], ix[1]}] = text(v)
		}
	})
}

// raritanPDU reads a PDU with Raritan's list, and tells whether this is one.
func (r *run) raritanPDU() (bool, error) {
	if err := r.look(raritanInlet, raritanPole, raritanBreaker, raritanOutlet, raritanProbe, raritanProbeSet); err != nil {
		return false, err
	}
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
	// The ratings are on the nameplate, as text: 32A.
	rated, err := r.names2(raritanInletRated)
	if err != nil {
		return true, err
	}
	// carries is what a part carries, judged by the worse of its current and its power.
	carries := func(name, kind string, got map[uint32]raritanReading, rating string) load {
		l := load{name: name, kind: kind, rated: leading(rating), status: bmc.Unknown}
		if w, ok := got[raritanWatts]; ok {
			l.watts, l.status = &w.value, w.state
		}
		if v, ok := got[raritanVolts]; ok {
			l.volts = &v.value
		}
		if a, ok := got[raritanAmps]; ok {
			l.amps = &a.value
			if l.status == bmc.Unknown || worse(a.state, l.status) {
				l.status = a.state
			}
		}
		return l
	}
	// A unit with one inlet has no need to say which.
	inlet := func(p raritanPart, line string) string {
		name := "Inlet"
		if len(order) > len(units) {
			name = fmt.Sprintf("Inlet %d", p[1])
		}
		if line == "" {
			return unit(p) + name
		}
		if len(order) > len(units) {
			return unit(p) + name + " " + line
		}
		return unit(p) + line
	}
	var watts *float64
	var loads []load
	for _, p := range order {
		if w, ok := inlets[p][raritanWatts]; ok {
			watts = plus(watts, w.value)
		}
		loads = append(loads, carries(inlet(p, ""), loadInput, inlets[p], rated[p]))
	}
	poles, lines, err := r.raritanParts(raritanPoleSet, raritanPole, 3)
	if err != nil {
		return true, err
	}
	for _, p := range lines {
		if p[2] >= 4 {
			// The fourth pole is the neutral, which no breaker of the PDU watches.
			continue
		}
		loads = append(loads, carries(inlet(p, fmt.Sprintf("L%d", p[2])), loadPhase, poles[p], rated[raritanPart{p[0], p[1]}]))
	}
	breakers, list, err := r.raritanParts(raritanBreakerSet, raritanBreaker, 2)
	if err != nil {
		return true, err
	}
	if len(list) > 0 {
		tags, err := r.names2(raritanBreakerTag)
		if err != nil {
			return true, err
		}
		caps, err := r.names2(raritanBreakerCap)
		if err != nil {
			return true, err
		}
		for _, p := range list {
			loads = append(loads, carries(unit(p)+"Breaker "+cmp.Or(tags[p], strconv.FormatUint(uint64(p[1]), 10)), loadBreaker, breakers[p], caps[p]))
		}
	}
	r.setLoads(loads)
	// The inlet's own current is that of its line that carries the most.
	r.total(watts, more(greatest(loads, loadPhase), greatest(loads, loadInput)))
	if err := r.raritanProbes(); err != nil {
		return true, err
	}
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
	order := make([]raritanPart, 0, len(tags))
	for p := range tags {
		order = append(order, p)
	}
	sortParts(order)
	got, err := r.raritanMeters(order)
	if err != nil {
		return err
	}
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

// raritanMeters reads the amps and watts of the outlets by name. An outlet has a dozen kinds of reading more,
// which walking the table would ask for with them. Most units do not measure each outlet, and have none.
func (r *run) raritanMeters(outlets []raritanPart) (map[raritanPart]map[uint32]raritanReading, error) {
	out := map[raritanPart]map[uint32]raritanReading{}
	if r.none[raritanOutlet] {
		return out, nil
	}
	kinds := []uint32{raritanAmps, raritanWatts}
	row := func(p raritanPart, kind uint32) string { return fmt.Sprintf(".%d.%d.%d", p[0], p[1], kind) }
	var values, digits []string
	for _, p := range outlets {
		for _, k := range kinds {
			values = append(values, raritanOutlet+"4"+row(p, k), raritanOutlet+"3"+row(p, k))
			digits = append(digits, raritanOutletSet+"7"+row(p, k))
		}
	}
	got, err := r.get(values...)
	if err != nil {
		return nil, err
	}
	fine, err := r.fixed(digits...)
	if err != nil {
		return nil, err
	}
	for _, p := range outlets {
		for _, k := range kinds {
			v, ok := got[raritanOutlet+"4"+row(p, k)]
			state := got[raritanOutlet+"3"+row(p, k)]
			if !ok || state.Value != nil && number(state) == -1 {
				// Not measured, or not to be had now.
				continue
			}
			if out[p] == nil {
				out[p] = map[uint32]raritanReading{}
			}
			out[p][k] = raritanReading{value: float64(number(v)) * tenths(float64(number0(fine[raritanOutletSet+"7"+row(p, k)]))), state: cmp.Or(raritanStates[number0(state)], bmc.Unknown)}
		}
	}
	return out, nil
}

// raritanRooms are the kinds of the probes in PDU2-MIB (SensorTypeEnumeration) that say something of
// the room, and raritanFound the states of one that knows only two in which it has found what it is
// there to find: detected, alarmed, and yes.
var (
	raritanRooms = map[int64]string{10: roomTemperature, 11: roomHumidity, 12: roomAirflow, 13: roomPressure, 16: roomVibration, 17: roomWater, 18: roomSmoke, 19: roomOther, 20: roomContact, 43: roomDoor, 44: roomContact, 45: roomMotion, 63: roomDewPoint}
	raritanFound = map[int64]bool{9: true, 11: true, 15: true}
)

// raritanProbes reads the probes plugged into a PDU: temperature and humidity, and those that know
// only good and bad, as of water.
func (r *run) raritanProbes() error {
	set, err := r.grid(raritanProbeSet, still(2), still(4), still(17))
	if err != nil || len(set) == 0 {
		return err
	}
	says, err := r.grid(raritanProbe, 3, 4)
	if err != nil {
		return err
	}
	values := byNumber(says)
	for _, p := range set {
		v := values[join(p.ix)]
		kind := raritanRooms[p.state(2)]
		if len(p.ix) != 2 || kind == "" || !v.has(3) || v.state(3) == -1 {
			// No probe, one that is not there now, or a switch that is told and does not tell.
			continue
		}
		name := cmp.Or(p.text(4), fmt.Sprintf("Probe %d", p.ix[1]))
		state := v.state(3)
		if _, two := twoStates[kind]; two && kind != roomVibration {
			// A contact at a door says open and closed, and the others whether they found something.
			r.finds(name, "", kind, kind == roomDoor && state == 0 || raritanFound[state], raritanStates[state])
			continue
		}
		at := r.feels(name, "", kind, v.signed(4, tenths(float64(p.state(17)))), cmp.Or(raritanStates[state], bmc.Unknown))
		if at != nil && kind == roomVibration {
			at.Unit = "g"
		}
	}
	return nil
}

// worse tells whether one status is worse than another.
func worse(a, b string) bool { return statusRank[a] > statusRank[b] }

// statusRank orders the statuses of a sensor.
var statusRank = map[string]int{bmc.Unknown: 0, bmc.OK: 1, bmc.Warning: 2, bmc.Critical: 3}

// leading is the number a text begins with, as of a rating on a nameplate (32A, 16 A); nil when there
// is none.
func leading(s string) *float64 {
	s = strings.TrimSpace(s)
	n := 0
	for n < len(s) && (s[n] >= '0' && s[n] <= '9' || s[n] == '.' && n > 0) {
		n++
	}
	v, err := strconv.ParseFloat(s[:n], 64)
	if err != nil || v <= 0 {
		return nil
	}
	return &v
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
