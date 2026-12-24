package snmp

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gosnmp/gosnmp"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Devices that a person described (model.SNMPDefinition): each entry says what one object of the device is.
// What it says goes before what a maker's list here found, as whoever wrote it did so because that was wrong
// or missing. It is read and never set.
//
// A short reading asks for what moves alone, and for model.MaxSNMPShort values at most: a definition that
// names more is read up to there, in the order of its entries.

// steadyEntries are the facts that do not move between two full readings.
var steadyEntries = []string{"system.manufacturer", "system.product", "system.serial", "snmp.firmware", "outlet.name", "phase.name", "phase.rated_amps", "breaker.name", "breaker.rated_amps"}

// textEntries are those that are text.
var textEntries = []string{"system.manufacturer", "system.product", "system.serial", "snmp.firmware", "outlet.name", "phase.name", "breaker.name"}

// tableEntries are what the facts of a table begin with: a row of a column is of one outlet.
var tableEntries = []string{"outlet.", "phase.", "breaker."}

// InTable tells whether an entry is a column of outlets, phases or breakers.
func InTable(fact string) bool {
	return slices.ContainsFunc(tableEntries, func(p string) bool { return strings.HasPrefix(fact, p) })
}

// unitFactor is what to multiply a number of a unit by to have it in the unit that is kept. Temperatures
// are apart (degrees).
var unitFactor = map[string]float64{"kilowatts": 1000, "milliamps": 0.001, "millivolts": 0.001, "minutes": 60, "ticks": 0.01}

// definitionFor is the definition a device is read by: the one it was picked by, or the one whose object_id
// is the longest that its own begins with.
func definitionFor(list []model.SNMPDefinition, picked int64, id string) *model.SNMPDefinition {
	var best *model.SNMPDefinition
	for i := range list {
		d := &list[i]
		if picked != 0 {
			if d.ID == picked {
				return d
			}
			continue
		}
		at := strings.TrimPrefix(d.ObjectID, ".")
		if at == "" || id != at && !strings.HasPrefix(id, at+".") {
			continue
		}
		if best == nil || len(at) > len(strings.TrimPrefix(best.ObjectID, ".")) {
			best = d
		}
	}
	return best
}

// definitionsKey names the definitions a device may be read by, so that a changed one begins anew.
func definitionsKey(list []model.SNMPDefinition, picked int64) string {
	var b strings.Builder
	fmt.Fprint(&b, picked)
	for _, d := range list {
		fmt.Fprintf(&b, " %d.%d", d.ID, d.Version)
	}
	return b.String()
}

// said is what the device answered to one entry.
type said struct {
	// rows are the values, by the row for a column and with one row for a single value.
	rows []saidRow
	// problem is why there is none, as model.SNMPTried has it.
	problem string
}

type saidRow struct {
	ix    []uint32
	value gosnmp.SnmpPDU
}

// defined reads a device by the definition that fits it.
func (r *run) defined() error {
	id, _ := r.res.Facts["snmp.object_id"].(string)
	d := definitionFor(r.t.Definitions, r.t.Picked, id)
	if d == nil {
		return nil
	}
	answers := make([]said, len(d.Entries))
	left := model.MaxSNMPShort
	for i, e := range d.Entries {
		steady := slices.Contains(steadyEntries, e.Fact)
		most := model.MaxSNMPRows
		if !steady {
			most = min(most, left)
		}
		if most == 0 {
			break
		}
		s, err := r.sayOf(e, steady, most)
		if err != nil {
			return err
		}
		if !steady {
			left -= len(s.rows)
		}
		answers[i] = s
	}
	if r.define(d.Entries, answers) {
		r.found = true
	}
	return nil
}

// sayOf asks for what one entry names: a single value, or a column of a table.
func (r *run) sayOf(e model.SNMPEntry, steady bool, most int) (said, error) {
	oid := "." + strings.TrimPrefix(e.OID, ".")
	if !InTable(e.Fact) {
		got, err := r.values(steady, []string{oid})
		if err != nil {
			return said{}, err
		}
		if v, ok := got[oid]; ok {
			return said{rows: []saidRow{{value: v}}}, nil
		}
	}
	var out said
	n := 0
	r.expect = uint32(most)
	defer func() { r.expect = 0 }()
	err := r.pick(oid, most+1, func([]uint32) (bool, bool) { n++; return n <= most, !steady }, func(ix []uint32, v gosnmp.SnmpPDU) {
		out.rows = append(out.rows, saidRow{ix, v})
	})
	if err == errTooMany {
		// The first rows are read, and that there are more is said where it is tried.
		out.problem, err = "too_many", nil
		if r.memory != nil && !r.recalling {
			kept := &recalled{}
			for _, row := range out.rows {
				kept.ix = append(kept.ix, row.ix)
				if steady {
					kept.still = append(kept.still, row.value)
				} else {
					kept.still = append(kept.still, gosnmp.SnmpPDU{})
				}
			}
			r.memory.columns[oid] = kept
		}
	}
	if err == nil && len(out.rows) == 0 {
		out.problem = "not_there"
	}
	return out, err
}

// numberOf is the number of an answer as an entry has it: scaled, and in the unit that is kept.
func numberOf(e model.SNMPEntry, v gosnmp.SnmpPDU) (float64, bool) {
	n, ok := numeric(v)
	if !ok {
		return 0, false
	}
	if e.Scale > 0 {
		n *= e.Scale
	}
	switch e.Unit {
	case "fahrenheit":
		n = (n - 32) / 1.8
	case "kelvin":
		n -= 273.15
	default:
		if f := unitFactor[e.Unit]; f > 0 {
			n *= f
		}
	}
	return n, true
}

// wordOf is the word that an entry has for an answer: by the number, or by the text.
func wordOf(e model.SNMPEntry, v gosnmp.SnmpPDU) (string, bool) {
	keys := []string{text(v)}
	if n, ok := numeric(v); ok {
		keys = append(keys, strconv.FormatFloat(n, 'f', -1, 64))
	}
	for _, k := range keys {
		if w, ok := e.States[strings.TrimSpace(k)]; ok && k != "" {
			return w, true
		}
	}
	return "", false
}

// described is an outlet, a phase or a breaker as the entries of a definition say it.
type described struct {
	ix     []uint32
	name   string
	status string
	amps   *float64
	rated  *float64
	volts  *float64
	watts  *float64
}

// define puts what a device answered to a definition into its facts, and tells whether there was any.
func (r *run) define(entries []model.SNMPEntry, answers []said) bool {
	f := r.res.Facts
	set := func(key string, v any) {
		f[key] = v
		delete(r.res.Missing, key)
	}
	any := false
	tables := map[string][]*described{}
	rowOf := func(table string, ix []uint32) *described {
		for _, p := range tables[table] {
			if slices.Equal(p.ix, ix) {
				return p
			}
		}
		p := &described{ix: ix}
		tables[table] = append(tables[table], p)
		return p
	}
	for i, e := range entries {
		rows := answers[i].rows
		if len(rows) == 0 {
			continue
		}
		table, column, _ := strings.Cut(e.Fact, ".")
		switch {
		case slices.Contains(tableEntries, table+"."):
			for _, row := range rows {
				p := rowOf(table, row.ix)
				if column == "name" {
					p.name, any = text(row.value), true
					continue
				}
				if len(model.SNMPStates[e.Fact]) > 0 {
					if w, ok := wordOf(e, row.value); ok {
						p.status, any = w, true
					}
					continue
				}
				if n, ok := numberOf(e, row.value); ok && n >= 0 {
					any = true
					*map[string]**float64{"current_amps": &p.amps, "rated_amps": &p.rated, "voltage": &p.volts, "power_watts": &p.watts}[column] = &n
				}
			}
		case table == "room":
			any = r.defineRoom(e, column, rows) || any
		case slices.Contains(textEntries, e.Fact):
			if s := bmc.Clean(text(rows[0].value)); s != "" {
				set(e.Fact, s)
				any = true
			}
		case len(model.SNMPStates[e.Fact]) > 0:
			if w, ok := wordOf(e, rows[0].value); ok {
				any = true
				if w == "yes" || w == "no" {
					set(e.Fact, w == "yes")
				} else {
					set(e.Fact, w)
				}
			}
		default:
			if n := together(e, rows); n != nil {
				set(e.Fact, round(*n, 2))
				any = true
			}
		}
	}
	// A source of the output says whether it is the battery, where nothing else does.
	if w, ok := f["ups.output_source"].(string); ok && f["ups.on_battery"] == nil {
		set("ups.on_battery", w == "battery")
	}
	r.defineParts(tables)
	return any
}

// together is the one number of a fact out of what came back.
func together(e model.SNMPEntry, rows []saidRow) *float64 {
	var out *float64
	for _, row := range rows {
		n, ok := numberOf(e, row.value)
		if !ok {
			continue
		}
		switch {
		case out == nil:
			out = &n
		case e.Many == "sum":
			out = plus(out, n)
		case e.Many == "highest":
			out = most(out, n)
		case e.Many == "lowest" && n < *out:
			out = &n
		}
		if e.Many == "" || e.Many == "first" {
			break
		}
	}
	return out
}

// defineRoom adds a sensor of the room, or one for each row of a column.
func (r *run) defineRoom(e model.SNMPEntry, kind string, rows []saidRow) bool {
	any := false
	names := map[string]string{}
	if e.NameOID != "" && len(rows) > 0 && rows[0].ix != nil {
		root := "." + strings.TrimPrefix(e.NameOID, ".")
		var ask []string
		for _, row := range rows {
			ask = append(ask, root+"."+join(row.ix))
		}
		// A name that does not come is a sensor with a number.
		if got, err := r.fixed(ask...); err == nil {
			for i, row := range rows {
				names[join(row.ix)] = text(got[ask[i]])
			}
		}
	}
	for i, row := range rows {
		name := names[join(row.ix)]
		if name == "" {
			name = e.Name
			if name == "" {
				name = strings.ToUpper(kind[:1]) + strings.ReplaceAll(kind[1:], "_", " ")
			}
			if len(rows) > 1 {
				name += " " + strconv.Itoa(i+1)
			}
		}
		if _, two := twoStates[kind]; two {
			if w, ok := wordOf(e, row.value); ok {
				r.finds(name, "", kind, w == twoStates[kind][1], bmc.Warning)
				any = true
			}
			continue
		}
		if n, ok := numberOf(e, row.value); ok {
			r.feels(name, "", kind, &n, "")
			any = true
		}
	}
	return any
}

// defineParts stores the outlets, the phases and the breakers, and what they come to where the definition
// has no entry for the whole.
func (r *run) defineParts(tables map[string][]*described) {
	name := func(p *described, what string) string {
		if p.name != "" {
			return p.name
		}
		return what + " " + strconv.FormatUint(uint64(p.ix[len(p.ix)-1]), 10)
	}
	var loads []load
	var watts *float64
	for _, p := range tables["phase"] {
		loads = append(loads, load{name: name(p, "Phase"), kind: loadPhase, amps: p.amps, rated: p.rated, volts: p.volts, watts: p.watts, status: p.status})
		if p.watts != nil {
			watts = plus(watts, *p.watts)
		}
	}
	for _, p := range tables["breaker"] {
		loads = append(loads, load{name: name(p, "Breaker"), kind: loadBreaker, amps: p.amps, rated: p.rated, watts: p.watts, status: p.status})
	}
	if len(loads) > 0 {
		r.setLoads(loads)
		delete(r.res.Missing, "pdu.loads")
		if r.res.Facts["pdu.power_watts"] == nil {
			r.total(watts, nil)
		}
		if r.res.Facts["pdu.current_amps"] == nil {
			r.total(nil, greatest(loads, loadPhase, loadBreaker))
		}
	}
	var out []*outlet
	for _, p := range tables["outlet"] {
		out = append(out, &outlet{number: join(p.ix), name: p.name, state: p.status, amps: p.amps, watts: p.watts})
	}
	if len(out) > 0 {
		r.outlets(out)
		delete(r.res.Missing, "pdu.outlets")
	}
	for _, k := range []string{"pdu.power_watts", "pdu.current_amps"} {
		if r.res.Facts[k] != nil {
			delete(r.res.Missing, k)
		}
	}
}

// Bounds of a try-out and of a look around in a device. Both ask gently, as every reading of such a device.
const (
	exploreTime = 20 * time.Second
	// walkRows is the most values one look gives.
	walkRows = 200
	// triedRows is how many answers of a column are shown of a try-out.
	triedRows = 5
)

// explore makes a run for a person who looks at what a device answers: gentle, and with nothing kept. The
// answers of a device of the example are played, as nothing answers at its address.
func explore(ctx context.Context, t collect.SNMPTarget, now time.Time) (*run, func(), error) {
	ctx, cancel := context.WithTimeout(ctx, exploreTime)
	r := &run{t: t, now: now, ports: map[uint32]*port{}, res: &collect.Result{Facts: map[string]any{}, Missing: map[string]string{}}}
	if t.Answers != nil {
		r.client = played(ctx, t.Answers)
		return r, cancel, nil
	}
	c, end, err := dial(ctx, t)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	c.gentle()
	r.client = c
	return r, func() { end(); cancel() }, nil
}

// TryDefinition asks a device for what the entries of a definition name, and says what came back and what it
// was read as. Nothing is stored.
func (rd *Reader) TryDefinition(ctx context.Context, t collect.SNMPTarget, entries []model.SNMPEntry) (*model.SNMPTryResult, error) {
	r, end, err := explore(ctx, t, rd.now())
	if err != nil {
		return nil, err
	}
	defer end()
	start := time.Now()
	out := &model.SNMPTryResult{Entries: make([]model.SNMPTried, len(entries))}
	for i := range out.Entries {
		out.Entries[i] = model.SNMPTried{Answers: []model.SNMPValue{}, Read: []string{}}
	}
	for i, e := range entries {
		at := &out.Entries[i]
		steady := slices.Contains(steadyEntries, e.Fact)
		s, err := r.sayOf(e, steady, model.MaxSNMPRows)
		if err != nil {
			// What did not get its turn did not answer either.
			why := failure(err, r.conn)
			if i == 0 && !r.answered {
				return nil, why
			}
			for j := i; j < len(entries); j++ {
				out.Entries[j].Problem = "no_answer"
			}
			out.Error = why.Detail
			break
		}
		at.Rows, at.Problem = len(s.rows), s.problem
		if !steady {
			out.Short += len(s.rows)
		}
		oid := strings.TrimPrefix(e.OID, ".")
		for _, row := range s.rows[:min(len(s.rows), triedRows)] {
			name := oid
			if row.ix != nil {
				name += "." + join(row.ix)
			}
			at.Answers = append(at.Answers, model.SNMPValue{OID: name, Type: row.value.Type.String(), Value: r.shown(row.value)})
			read, problem := readAs(e, row.value)
			at.Read = append(at.Read, read)
			if at.Problem == "" {
				at.Problem = problem
			}
		}
	}
	out.Questions, out.Took = r.asked, time.Since(start).Milliseconds()
	return out, nil
}

// keptIn are the units that the numbers of the entries are kept in, as they are written behind one.
var keptIn = map[string]string{
	"power_watts": "W", "output_watts": "W", "current_amps": "A", "rated_amps": "A", "voltage": "V", "input_volts": "V", "output_volts": "V", "charge_pct": "%", "load_pct": "%", "humidity_pct": "%", "fan_pct": "%", "humidity": "%",
	"runtime_seconds": "s", "temperature_c": "°C", "supply_c": "°C", "return_c": "°C", "inlet_c": "°C", "temperature": "°C", "dew_point": "°C",
}

// UnitOf is the unit that the numbers of a fact are kept in, empty for one that is no number.
func UnitOf(fact string) string {
	_, column, _ := strings.Cut(fact, ".")
	return keptIn[column]
}

// readAs is what one answer is as an entry has it, in words, and what is wrong with it when it is nothing.
func readAs(e model.SNMPEntry, v gosnmp.SnmpPDU) (string, string) {
	if slices.Contains(textEntries, e.Fact) {
		return text(v), ""
	}
	if len(model.SNMPStates[e.Fact]) > 0 {
		if w, ok := wordOf(e, v); ok {
			return w, ""
		}
		return "", "no_word"
	}
	n, ok := numberOf(e, v)
	if !ok {
		return "", "no_number"
	}
	return strings.TrimSpace(strconv.FormatFloat(round(n, 2), 'f', -1, 64) + " " + UnitOf(e.Fact)), ""
}

// shown is a value as it is shown to a person. Some devices have the community they answer to among their
// values, and nobody gets to see that here.
func (r *run) shown(v gosnmp.SnmpPDU) string {
	s := asText(v)
	if r.t.Community != "" && s == r.t.Community {
		return "(community)"
	}
	return s
}

// Walk gives what a device answers below a place in the tree, or after the last one of a look before: a
// bounded part of it, for a person who looks for the objects of a definition.
func (rd *Reader) Walk(ctx context.Context, t collect.SNMPTarget, below, afterOID string) (*model.SNMPWalk, error) {
	r, end, err := explore(ctx, t, rd.now())
	if err != nil {
		return nil, err
	}
	defer end()
	start := time.Now()
	out := &model.SNMPWalk{Values: []model.SNMPValue{}}
	root := "." + strings.Trim(below, ".")
	from := root
	if afterOID != "" {
		from = "." + strings.Trim(afterOID, ".")
	}
	err = r.walk(root, from, walkRows, func(v gosnmp.SnmpPDU) {
		out.Values = append(out.Values, model.SNMPValue{OID: strings.TrimPrefix(v.Name, "."), Type: v.Type.String(), Value: r.shown(v)})
	})
	out.Questions, out.Took = r.asked, time.Since(start).Milliseconds()
	if err == errTooMany || err != nil && len(out.Values) > 0 && err != errLoop {
		// There is more, or it stopped answering on the way: what came is given, and it can be gone on.
		out.Next, err = out.Values[len(out.Values)-1].OID, nil
	}
	if err != nil {
		return nil, failure(err, r.conn)
	}
	return out, nil
}

// walk reads what is below root and after from, up to most values.
func (c *client) walk(root, from string, most int, f func(v gosnmp.SnmpPDU)) error {
	next, n := from, 0
	last, _ := under(root, from)
	for {
		res, err := c.ask(func() (*gosnmp.SnmpPacket, error) {
			many := min(c.rows, uint32(most-n+1))
			if c.play != nil {
				return c.play.after(next, int(many)), nil
			}
			return c.g.GetBulk([]string{next}, 0, many)
		})
		if err != nil {
			if lost(err) && c.silent {
				return errSilent
			}
			if lost(err) {
				// Once more, with fewer at a time.
				c.rows = fewRows
				continue
			}
			return err
		}
		if res.Error == gosnmp.TooBig && c.rows > 1 {
			c.rows /= 2
			continue
		}
		if res.Error != gosnmp.NoError || len(res.Variables) == 0 {
			return nil
		}
		for _, v := range res.Variables {
			ix, ok := under(root, v.Name)
			if !ok || v.Type == gosnmp.EndOfMibView || v.Type == gosnmp.NoSuchObject || v.Type == gosnmp.NoSuchInstance {
				return nil
			}
			if !after(last, ix) {
				return errLoop
			}
			if n++; n > most {
				return errTooMany
			}
			last = ix
			f(v)
		}
		next = res.Variables[len(res.Variables)-1].Name
	}
}

// played is a client that answers out of a list, for a device of the example.
func played(ctx context.Context, answers []collect.SNMPAnswer) *client {
	c := &client{ctx: ctx, conn: &listener{}, rows: manyRows, answered: true}
	list := make([]gosnmp.SnmpPDU, 0, len(answers))
	for _, a := range answers {
		v := gosnmp.SnmpPDU{Name: "." + strings.TrimPrefix(a.OID, "."), Type: gosnmp.Integer}
		switch x := a.Value.(type) {
		case string:
			v.Type, v.Value = gosnmp.OctetString, []byte(x)
		case int:
			v.Value = x
		case int64:
			v.Value = int(x)
		}
		list = append(list, v)
	}
	slices.SortFunc(list, func(a, b gosnmp.SnmpPDU) int { return compareOIDs(a.Name, b.Name) })
	c.play = &player{list: list}
	return c
}

// player answers the two questions that are asked out of a list in the order of the tree.
type player struct{ list []gosnmp.SnmpPDU }

func (p *player) get(oids []string) *gosnmp.SnmpPacket {
	out := &gosnmp.SnmpPacket{}
	for _, oid := range oids {
		v := gosnmp.SnmpPDU{Name: oid, Type: gosnmp.NoSuchInstance}
		if i := slices.IndexFunc(p.list, func(x gosnmp.SnmpPDU) bool { return x.Name == "."+strings.TrimPrefix(oid, ".") }); i >= 0 {
			v = p.list[i]
		}
		out.Variables = append(out.Variables, v)
	}
	return out
}

func (p *player) after(oid string, rows int) *gosnmp.SnmpPacket {
	i := slices.IndexFunc(p.list, func(x gosnmp.SnmpPDU) bool { return compareOIDs(x.Name, oid) > 0 })
	if i < 0 {
		return &gosnmp.SnmpPacket{Variables: []gosnmp.SnmpPDU{{Name: oid, Type: gosnmp.EndOfMibView}}}
	}
	return &gosnmp.SnmpPacket{Variables: p.list[i:min(i+rows, len(p.list))]}
}

// unitsFor are the units that a number may be in, by the unit it is kept in.
var unitsFor = map[string][]string{
	"°C": {"celsius", "fahrenheit", "kelvin"}, "W": {"watts", "kilowatts"}, "A": {"amps", "milliamps"}, "V": {"volts", "millivolts"},
	"%": {"percent"}, "s": {"seconds", "minutes", "ticks"},
}

// CheckEntries holds a definition to what can be read by it: every state has words, of those its fact has, and
// the unit of a number is one of what it measures.
func CheckEntries(entries []model.SNMPEntry) (at int, field, why string) {
	for i, e := range entries {
		words := model.SNMPStates[e.Fact]
		if len(words) == 0 {
			if kept := UnitOf(e.Fact); e.Unit != "" && !slices.Contains(unitsFor[kept], e.Unit) {
				return i, "unit", fmt.Sprintf("%s is not in %s: it may be in %s", e.Fact, e.Unit, cmp.Or(strings.Join(unitsFor[kept], ", "), "no unit"))
			}
			continue
		}
		if len(e.States) == 0 {
			b, _ := json.Marshal(words)
			return i, "states", fmt.Sprintf("%s is a state: say which of %s each number means", e.Fact, b)
		}
		for k, w := range e.States {
			if !slices.Contains(words, w) {
				return i, "states", fmt.Sprintf("%s means %q, which is no word of %s: it has %s", k, w, e.Fact, strings.Join(words, ", "))
			}
		}
	}
	return -1, "", ""
}
