package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
)

// What follows from the chain of power: where each device's power comes from, what each part of
// the chain carries, what goes dark and what is left on one way when a part fails, and the faults
// of the whole of it.
//
// A device draws its power evenly over its power cords, as PDULoad takes it; when some of them lose
// power, the cords left carry all of it. A PDU that measures itself carries what it measures, and
// what moves onto it in a failure is added to that; a part above carries what the parts below it
// carry. Devices whose BMC does not say what they draw, and whose outlets do not measure it, are
// counted as feeds and not as load: nothing is made up for them.
//
// A cord whose power supply has a fault and takes in no power gives the device none: the device runs
// on its other cords, and goes dark with them. Counted as good, it hid just the devices that a
// failure turns off.

// powerPart is a source, a panel, a circuit, or a device that feeds others from its outlets (a PDU,
// or a UPS of a rack).
type powerPart struct {
	level  string
	id     int64
	name   string
	parent *powerPart
	kids   []*powerPart
	side   string
	rated  *float64
	// now is what it carries now, and measured says that this is a PDU's own reading.
	// known is whether any of that was read.
	now      float64
	known    bool
	measured bool
	// device is the device of a PDU, or the UPS of a source; 0 for none. status is that device's.
	device   int64
	status   string
	roomID   *int64
	rackID   *int64
	rackName string
	// outlets are what a PDU measures at each outlet, by the outlet's name in one spelling.
	outlets map[string]float64
	// fed are the devices with a cord through it, and read those of them whose power is known.
	fed  map[int64]bool
	read int64
	// worst is the most it would carry when another part fails, and worstIf that part.
	worst   *float64
	worstIf *powerPart
}

// key names a part in the maps of a plan.
func (p *powerPart) key() string { return p.level + ":" + itoa(int(p.id)) }

// ref is a part as the API names it.
func (p *powerPart) ref() *model.PowerRef {
	if p == nil {
		return nil
	}
	return &model.PowerRef{Level: p.level, ID: p.id, Name: p.name}
}

// under tells whether p is a or below it.
func (p *powerPart) under(a *powerPart) bool {
	for q := p; q != nil; q = q.parent {
		if q == a {
			return true
		}
	}
	return false
}

// powerCord is a power cord of a device, and the part it is plugged into: nil when the other end
// is not recorded, or is a device that feeds nothing that is known.
type powerCord struct {
	cable  int64
	port   string
	up     *powerPart
	outlet string
	// out is the power supply at the port, when it has a fault and takes in no power.
	out string
}

// has tells whether the cord's power comes through p.
func (c *powerCord) has(p *powerPart) bool { return c.up != nil && c.up.under(p) }

// powerUser is a device with power cords.
type powerUser struct {
	id       int64
	name     string
	kind     string
	status   string
	rackID   *int64
	rackName string
	roomID   *int64
	watts    *float64
	cords    []*powerCord
}

// live are the cords that give the device its power: those whose power supply works. A device that
// draws power with a fault on every one of its supplies runs on one of them, and which is not known:
// all of them count then.
func (u *powerUser) live() []*powerCord {
	if !slices.ContainsFunc(u.cords, func(c *powerCord) bool { return c.out != "" }) {
		return u.cords
	}
	var live []*powerCord
	for _, c := range u.cords {
		if c.out == "" {
			live = append(live, c)
		}
	}
	if len(live) == 0 && u.watts != nil && *u.watts > 0 {
		return u.cords
	}
	return live
}

// out are the power supplies of the device that take in no power, by the names its BMC gives them.
func (u *powerUser) out() []string {
	names := []string{}
	for _, c := range u.cords {
		if c.out != "" && !slices.Contains(names, c.out) {
			names = append(names, c.out)
		}
	}
	return names
}

// oneWay is the part that all the power of a device comes through though it has two cords or more,
// or nil: what its fault of not being redundant names.
func (u *powerUser) oneWay() *powerPart {
	if !usesPower(u.status) || len(u.cords) < 2 {
		return nil
	}
	return shared(u.live())
}

// usesPower is whether the device ought to have power, as the faults of a device take it.
func usesPower(status string) bool { return status == "active" || status == "failed" }

// powerPlan is the whole chain at one moment.
type powerPlan struct {
	parts []*powerPart
	byKey map[string]*powerPart
	users map[int64]*powerUser
	order []*powerUser
	// through are the devices with a cord through each part.
	through map[*powerPart][]*powerUser
}

// shared is the lowest part that every cord comes through: what takes all of the device's power
// with it. nil when there is none, or when a cord goes where nothing is known.
func shared(cords []*powerCord) *powerPart {
	if len(cords) == 0 || cords[0].up == nil {
		return nil
	}
	for p := cords[0].up; p != nil; p = p.parent {
		if !slices.ContainsFunc(cords[1:], func(c *powerCord) bool { return !c.has(p) }) {
			return p
		}
	}
	return nil
}

// twoWays is whether a device's power comes two ways: two cords at least, with no part they all
// come through.
func twoWays(cords []*powerCord) bool { return len(cords) >= 2 && shared(cords) == nil }

// loadPowerPlan reads the chain, the power cords and what is known of the power, and works out
// what each part carries now.
func loadPowerPlan(ctx context.Context, q querier, answers answer) (*powerPlan, error) {
	pl, pdus, sources, err := loadPowerParts(ctx, q)
	if err != nil {
		return nil, err
	}
	if err := readPDUs(ctx, q, pdus, answers); err != nil {
		return nil, err
	}
	if err := readCords(ctx, q, pl, pdus, sources, 0); err != nil {
		return nil, err
	}
	if err := readUsers(ctx, q, pl, answers); err != nil {
		return nil, err
	}
	if err := readSupplies(ctx, q, pl, 0); err != nil {
		return nil, err
	}
	pl.weigh()
	return pl, nil
}

// loadPowerParts reads the parts of the chain as they hang together, without what they carry or
// feed: the PDUs, and the sources that are a UPS on record, by their devices.
func loadPowerParts(ctx context.Context, q querier) (pl *powerPlan, pdus, sources map[int64]*powerPart, err error) {
	pl = &powerPlan{byKey: map[string]*powerPart{}, users: map[int64]*powerUser{}, through: map[*powerPart][]*powerUser{}}
	add := func(p *powerPart) {
		p.fed = map[int64]bool{}
		pl.parts = append(pl.parts, p)
		pl.byKey[p.key()] = p
	}
	// The sources, and the devices that are theirs.
	sources = map[int64]*powerPart{}
	rows, err := q.QueryContext(ctx, "SELECT s.id, s.name, s.side, s.rated_w, s.device_id, ifnull(d.status, '') FROM power_sources s LEFT JOIN devices d ON d.id = s.device_id ORDER BY s.name, s.id")
	if err != nil {
		return nil, nil, nil, err
	}
	for rows.Next() {
		p := &powerPart{level: "source"}
		var rated, device sql.NullInt64
		if err := rows.Scan(&p.id, &p.name, &p.side, &rated, &device, &p.status); err != nil {
			rows.Close()
			return nil, nil, nil, err
		}
		if rated.Valid {
			w := float64(rated.Int64)
			p.rated = &w
		}
		p.device = device.Int64
		if p.device != 0 {
			sources[p.device] = p
		}
		add(p)
	}
	if err := closeRows(rows); err != nil {
		return nil, nil, nil, err
	}
	// The panels, under their sources.
	rows, err = q.QueryContext(ctx, "SELECT id, name, room_id, source_id, volts, amps, phases FROM power_panels ORDER BY name, id")
	if err != nil {
		return nil, nil, nil, err
	}
	for rows.Next() {
		p := &powerPart{level: "panel"}
		var room int64
		var source, volts, amps sql.NullInt64
		var phases int64
		if err := rows.Scan(&p.id, &p.name, &room, &source, &volts, &amps, &phases); err != nil {
			rows.Close()
			return nil, nil, nil, err
		}
		p.roomID = &room
		p.rated = ratedOf(nullInt(volts), nullInt(amps), phases)
		if source.Valid {
			p.parent = pl.byKey["source:"+itoa(int(source.Int64))]
		}
		add(p)
	}
	if err := closeRows(rows); err != nil {
		return nil, nil, nil, err
	}
	// The circuits, under their panels.
	rows, err = q.QueryContext(ctx, "SELECT id, name, panel_id, volts, amps, phases FROM power_circuits ORDER BY name, id")
	if err != nil {
		return nil, nil, nil, err
	}
	for rows.Next() {
		p := &powerPart{level: "circuit"}
		var panel, volts, amps, phases int64
		if err := rows.Scan(&p.id, &p.name, &panel, &volts, &amps, &phases); err != nil {
			rows.Close()
			return nil, nil, nil, err
		}
		p.rated = ratedOf(&volts, &amps, phases)
		p.parent = pl.byKey["panel:"+itoa(int(panel))]
		p.roomID = p.parent.roomID
		add(p)
	}
	if err := closeRows(rows); err != nil {
		return nil, nil, nil, err
	}
	// The PDUs, and the UPSes of racks, under their circuits. One that is a source's own device is
	// that source.
	rows, err = q.QueryContext(ctx, `SELECT d.id, d.name, d.status, d.rack_id, ifnull(r.name, ''), r.room_id, d.pdu_volts, d.pdu_amps, d.pdu_phases, l.circuit_id
		FROM devices d LEFT JOIN racks r ON r.id = d.rack_id LEFT JOIN pdu_circuits l ON l.device_id = d.id
		WHERE d.kind IN ('`+strings.Join(pduKinds, "', '")+`') OR l.circuit_id IS NOT NULL ORDER BY d.name, d.id`)
	if err != nil {
		return nil, nil, nil, err
	}
	pdus = map[int64]*powerPart{}
	for rows.Next() {
		p := &powerPart{level: "pdu"}
		var rack, room, volts, amps, circuit sql.NullInt64
		var phases int64
		if err := rows.Scan(&p.id, &p.name, &p.status, &rack, &p.rackName, &room, &volts, &amps, &phases, &circuit); err != nil {
			rows.Close()
			return nil, nil, nil, err
		}
		if sources[p.id] != nil {
			continue
		}
		p.device, p.rackID, p.roomID = p.id, nullInt(rack), nullInt(room)
		p.rated = ratedOf(nullInt(volts), nullInt(amps), phases)
		if circuit.Valid {
			p.parent = pl.byKey["circuit:"+itoa(int(circuit.Int64))]
		}
		pdus[p.id] = p
		add(p)
	}
	if err := closeRows(rows); err != nil {
		return nil, nil, nil, err
	}
	for _, p := range pl.parts {
		if p.parent != nil {
			p.parent.kids = append(p.parent.kids, p)
		}
	}
	return pl, pdus, sources, nil
}

// nullInt is an integer column as a pointer, nil for null.
func nullInt(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	return &v.Int64
}

// readPDUs adds what each PDU measures over SNMP, while it answers, and of that what it said the
// last time: the whole and each outlet.
func readPDUs(ctx context.Context, q querier, pdus map[int64]*powerPart, answers answer) error {
	ids := make([]any, 0, len(pdus))
	for id := range pdus {
		ids = append(ids, id)
	}
	// By their ids: asked for the PDUs that answer, SQLite went through the facts of every machine.
	for part := range slices.Chunk(ids, fillChunk) {
		rows, err := q.QueryContext(ctx, `SELECT f.device_id, f.key, f.value FROM facts f JOIN device_now n ON n.device_id = f.device_id
			WHERE f.device_id IN (`+marks(len(part))+`) AND f.key IN ('pdu.power_watts', 'pdu.outlets') AND `+counts("snmp")+` AND f.observed_at >= n.snmp_seen_at`,
			append(slices.Clone(part), seenSince(), answers)...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			var key, value string
			if err := rows.Scan(&id, &key, &value); err != nil {
				rows.Close()
				return err
			}
			pdus[id].measures(key, value)
		}
		if err := closeRows(rows); err != nil {
			return err
		}
	}
	return nil
}

// measures takes in one of the facts of a PDU: what it carries, or what each of its outlets does.
func (p *powerPart) measures(key, value string) {
	switch key {
	case "pdu.power_watts":
		var w *float64
		if json.Unmarshal([]byte(value), &w) == nil && w != nil {
			p.now, p.measured, p.known = *w, true, true
		}
	case "pdu.outlets":
		var outlets []struct {
			Outlet string   `json:"outlet"`
			Watts  *float64 `json:"power_watts"`
		}
		if json.Unmarshal([]byte(value), &outlets) != nil {
			return
		}
		p.outlets = map[string]float64{}
		for _, o := range outlets {
			if o.Watts != nil {
				p.outlets[outletKey(o.Outlet)] = *o.Watts
			}
		}
	}
}

// readCords reads every power cable that carries power (one only planned does not), as a cord of
// the device at the end that is not a PDU or a source's UPS, plugged into the one that is. A cable
// between two that both feed others, as one PDU plugged into another, is no cord of a device; a
// cable with one end recorded is a cord that goes where nothing is known. With only, the cables of
// that device alone.
func readCords(ctx context.Context, q querier, pl *powerPlan, pdus, sources map[int64]*powerPart, only int64) error {
	where, args := "", []any{}
	if only != 0 {
		where, args = " AND c.id IN (SELECT cable_id FROM cable_ends WHERE device_id = ?)", []any{only}
	}
	// A row for each cable, with both its ends: a row for each end was twice as many to read. A
	// cable with one end recorded has it on either side.
	rows, err := q.QueryContext(ctx, `SELECT c.id, a.device_id, ifnull(a.port, ''), b.device_id, ifnull(b.port, '') FROM cables c
		LEFT JOIN cable_ends a ON a.cable_id = c.id AND a.side = 'a' LEFT JOIN cable_ends b ON b.cable_id = c.id AND b.side = 'b'
		WHERE c.kind = 'power' AND c.status <> 'planned'`+where+" ORDER BY c.id", args...)
	if err != nil {
		return err
	}
	feeds := func(id int64) *powerPart {
		if p := pdus[id]; p != nil {
			return p
		}
		return sources[id]
	}
	type plug struct {
		device sql.NullInt64
		port   string
	}
	for rows.Next() {
		var cable int64
		var a, b plug
		if err := rows.Scan(&cable, &a.device, &a.port, &b.device, &b.port); err != nil {
			rows.Close()
			return err
		}
		for _, at := range [2][2]plug{{a, b}, {b, a}} {
			here, there := at[0], at[1]
			if !here.device.Valid || feeds(here.device.Int64) != nil {
				// The end at the PDU, which is read from the other end.
				continue
			}
			c := &powerCord{cable: cable, port: here.port, outlet: there.port}
			if there.device.Valid {
				if c.up = feeds(there.device.Int64); c.up == nil {
					// Two devices that feed nothing known, such as a server and a wall socket recorded as a
					// device: whose cord it is cannot be told.
					continue
				}
			}
			u := pl.users[here.device.Int64]
			if u == nil {
				u = &powerUser{id: here.device.Int64}
				pl.users[u.id] = u
				pl.order = append(pl.order, u)
			}
			u.cords = append(u.cords, c)
		}
	}
	return closeRows(rows)
}

// readUsers reads what is known of the devices with cords, and puts them in the order of their
// names.
func readUsers(ctx context.Context, q querier, pl *powerPlan, answers answer) error {
	if len(pl.order) == 0 {
		return nil
	}
	// All the devices with a power cable in one reading, and not some hundred at a time. What a
	// machine draws is in the one row it has of how it is now, while whoever says it answers.
	rows, err := q.QueryContext(ctx, `SELECT d.id, d.name, d.kind, d.status, d.rack_id, ifnull(r.name, ''), r.room_id, n.power_watts
		FROM devices d LEFT JOIN racks r ON r.id = d.rack_id LEFT JOIN device_now n ON n.device_id = d.id AND `+counts("power"), seenSince(), answers)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var rack, room sql.NullInt64
		var watts sql.NullFloat64
		var u powerUser
		if err := rows.Scan(&id, &u.name, &u.kind, &u.status, &rack, &u.rackName, &room, &watts); err != nil {
			rows.Close()
			return err
		}
		at := pl.users[id]
		if at == nil {
			continue
		}
		at.name, at.kind, at.status, at.rackID, at.rackName, at.roomID = u.name, u.kind, u.status, nullInt(rack), u.rackName, nullInt(room)
		if watts.Valid {
			at.watts = &watts.Float64
		}
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	for _, u := range pl.order {
		if u.watts == nil {
			u.watts = measuredAtOutlets(u.cords)
		}
	}
	slices.SortStableFunc(pl.order, func(a, b *powerUser) int {
		if model.NaturalLess(a.name, b.name) {
			return -1
		}
		if model.NaturalLess(b.name, a.name) {
			return 1
		}
		return 0
	})
	return nil
}

// takesPower is what a power supply takes in at least when it gives the device power, in watts: one
// that is out but plugged in still says a few.
const takesPower = 10

// readSupplies finds the cords whose power supply has a fault and takes in no power, of one device
// or, with only 0, of all. A supply with a fault that says it still takes in power gives it. Read
// from the faults that are open, which are few: the supplies of every machine are many to read.
func readSupplies(ctx context.Context, q querier, pl *powerPlan, only int64) error {
	where, args := "", []any{health.PSU}
	if only != 0 {
		where, args = " AND i.device_id = ?", append(args, only)
	}
	rows, err := q.QueryContext(ctx, `SELECT i.device_id, i.subject, ifnull(f.value, '') FROM issues i
		LEFT JOIN facts f ON f.device_id = i.device_id AND f.key = 'bmc.psus' WHERE i.closed_at IS NULL AND i.code = ?`+where, args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var name, value string
		if err := rows.Scan(&id, &name, &value); err != nil {
			rows.Close()
			return err
		}
		u := pl.users[id]
		if u == nil {
			continue
		}
		var supplies []struct {
			Name  string   `json:"name"`
			Input *float64 `json:"input_watts"`
		}
		_ = json.Unmarshal([]byte(value), &supplies)
		fromZero := false
		works := false
		for _, p := range supplies {
			fromZero = fromZero || supplyKey(p.Name) == "0"
			works = works || p.Name == name && p.Input != nil && *p.Input >= takesPower
		}
		if works {
			continue
		}
		key := supplyKey(name)
		// A machine that counts its supplies from 0 has them behind sockets marked from 1.
		if fromZero && !slices.ContainsFunc(u.cords, func(c *powerCord) bool { return supplyKey(c.port) == "0" }) {
			if n, err := strconv.Atoi(key); err == nil {
				key = strconv.Itoa(n + 1)
			}
		}
		for _, c := range u.cords {
			if key != "" && supplyKey(c.port) == key {
				c.out = name
			}
		}
	}
	return closeRows(rows)
}

// supplyMark is the number, or the letter, that tells a power supply from the others in its name.
var supplyMark = regexp.MustCompile(`(?i)(?:psu|ps|pwr|power|supply|bay|slot|unit|inlet|input)[^0-9a-z]*([0-9]+|[a-f]\b)`)

// numbers are the numbers in a name.
var numbers = regexp.MustCompile(`[0-9]+`)

// supplyKey is what a power supply's name and the port a power cable is recorded in have in common:
// "PSU2", "PS 2" and "Power Supply Bay 2" are all "2". Empty when the name tells none.
func supplyKey(name string) string {
	key := ""
	if m := supplyMark.FindStringSubmatch(name); m != nil {
		key = m[1]
	} else if all := numbers.FindAllString(name, 2); len(all) == 1 {
		key = all[0]
	}
	if n, err := strconv.Atoi(key); err == nil {
		return strconv.Itoa(n)
	}
	return strings.ToLower(key)
}

// measuredAtOutlets is what a device draws by the outlets its cords are in, when every one of them
// measures it: a switch has no BMC to say.
func measuredAtOutlets(cords []*powerCord) *float64 {
	var sum float64
	for _, c := range cords {
		if c.up == nil || c.up.outlets == nil {
			return nil
		}
		w, ok := c.up.outlets[outletKey(c.outlet)]
		if !ok {
			return nil
		}
		sum += w
	}
	return &sum
}

// weigh works out what each part carries now and which devices each feeds.
func (pl *powerPlan) weigh() {
	for _, u := range pl.order {
		live := u.live()
		var share float64
		if u.watts != nil && len(live) > 0 {
			share = *u.watts / float64(len(live))
		}
		seen := map[*powerPart]bool{}
		for _, c := range u.cords {
			for p := c.up; p != nil; p = p.parent {
				if !seen[p] {
					seen[p] = true
					p.fed[u.id] = true
					pl.through[p] = append(pl.through[p], u)
					if u.watts != nil {
						p.read++
					}
				}
			}
			// The share of a cord is the load of what it is plugged into, unless that measures
			// itself; the parts above add up the parts below.
			if c.up != nil && !c.up.measured && slices.Contains(live, c) {
				c.up.now += share
				c.up.known = c.up.known || u.watts != nil
			}
		}
	}
	// From the bottom up: a PDU's load goes to its circuit, panel and source. A source carries
	// besides what is plugged into its UPS straight.
	for _, p := range pl.parts {
		if p.level != "pdu" {
			continue
		}
		for q := p.parent; q != nil; q = q.parent {
			q.now += p.now
			q.known = q.known || p.known
		}
	}
}

// failure is what one part's failure does: the change of the load of each part left, and, when
// asked for, the devices that go dark and those left on one way.
type failure struct {
	diff   map[*powerPart]float64
	dark   []*powerUser
	oneWay []*powerUser
}

// fail works out what happens when f fails.
func (pl *powerPlan) fail(f *powerPart, lists bool) failure {
	out := failure{diff: map[*powerPart]float64{}}
	// The change at the parts the cords left are plugged into.
	moved := map[*powerPart]float64{}
	for _, u := range pl.through[f] {
		live := u.live()
		var left []*powerCord
		for _, c := range live {
			if !c.has(f) {
				left = append(left, c)
			}
		}
		if len(left) == len(live) {
			// Only a cord that gives nothing already comes through it.
			continue
		}
		if lists {
			switch {
			case len(left) == 0:
				out.dark = append(out.dark, u)
			case twoWays(live) && !twoWays(left):
				out.oneWay = append(out.oneWay, u)
			}
		}
		if u.watts == nil || len(left) == 0 {
			continue
		}
		was, now := *u.watts/float64(len(live)), *u.watts/float64(len(left))
		for _, c := range left {
			if c.up != nil {
				moved[c.up] += now - was
			}
		}
	}
	// Up the chain: what moved onto a part is carried above it too, and the parts above the one that
	// failed no longer carry what it did.
	for p, d := range moved {
		for q := p; q != nil; q = q.parent {
			out.diff[q] += d
		}
	}
	for q := f.parent; q != nil; q = q.parent {
		out.diff[q] -= f.now
	}
	return out
}

// worst finds for each part the most it would carry when one other part fails.
func (pl *powerPlan) worst() {
	for _, f := range pl.parts {
		for p, d := range pl.fail(f, false).diff {
			// Less than a watt is the rounding of an even split.
			if d < 0.5 {
				continue
			}
			if after := p.now + d; p.worst == nil || after > *p.worst {
				p.worst, p.worstIf = &after, f
			}
		}
	}
}

// issues are the faults of the chain: devices whose cords all come through one part, parts that carry more than
// their rating, and those that would when another fails. open are those there are, and back is how far under its
// rating, in percent, a part has to be before it is no longer over it.
func (pl *powerPlan) issues(open map[place]map[string]openIssue, back float64) []placedIssue {
	var out []placedIssue
	have := map[place]map[string]bool{}
	set := func(at place, i health.Issue) {
		if have[at] == nil {
			have[at] = map[string]bool{}
		}
		if have[at][i.Key()] {
			return
		}
		have[at][i.Key()] = true
		out = append(out, placedIssue{at, i})
	}
	put := func(device int64, i health.Issue) { set(place{device: device}, i) }
	for _, p := range pl.parts {
		if p.rated == nil || !p.known || p.device != 0 && !usesPower(p.status) {
			continue
		}
		i := health.Issue{Code: health.PowerOver, Subject: p.name, Level: health.Critical, Value: whole(p.now), Limit: p.rated, Unit: "watts", Detail: p.level, Part: p.part()}
		// Of the PDU or the UPS itself, or of the room that its panel hangs in, where a circuit has its panel's
		// name as well: every panel has a circuit 1. A source that is no device is the installation's.
		at := place{device: p.device}
		if p.device == 0 && p.roomID != nil {
			at = place{room: *p.roomID}
			if p.level == "circuit" {
				i.Subject = p.parent.name + " / " + p.name
			}
		}
		_, was := open[at][health.Issue{Code: i.Code, Subject: health.Short(i.Subject)}.Key()]
		if p.now > *p.rated || was && p.now > *p.rated*(1-back/100) {
			set(at, i)
		}
	}
	for _, u := range pl.order {
		p := u.oneWay()
		if p == nil {
			continue
		}
		n, detail := float64(len(u.live())), p.level
		// The supplies that are out come after the level: with them, the cords counted are those left.
		if names := u.out(); len(names) > 0 && len(u.live()) < len(u.cords) {
			detail += " " + strings.Join(names, ", ")
		}
		put(u.id, health.Issue{Code: health.PowerSingleSource, Subject: p.name, Level: health.Warning, Value: &n, Detail: detail, Part: p.part()})
	}
	pl.worst()
	for _, p := range pl.parts {
		if p.rated == nil || p.worst == nil || *p.worst <= *p.rated {
			continue
		}
		pct := math.Round(*p.worst / *p.rated * 100)
		i := health.Issue{Code: health.PowerFailoverOver, Subject: p.name, Level: health.Warning, Value: &pct, Unit: "percent", Detail: p.worstIf.name, Part: p.part(), Other: p.worstIf.part()}
		// On every PDU it feeds, which is where a person looks for what is plugged in, and on the UPS
		// of a source.
		var tell func(q *powerPart)
		tell = func(q *powerPart) {
			if q.device != 0 && usesPower(q.status) {
				put(q.device, i)
			}
			for _, k := range q.kids {
				tell(k)
			}
		}
		tell(p)
	}
	return out
}

// part is where a part is kept.
func (p *powerPart) part() health.Part { return health.Part{Level: p.level, ID: p.id} }

// sideOf is the side of the source a part is under.
func sideOf(p *powerPart) string {
	for q := p; q != nil; q = q.parent {
		if q.level == "source" {
			return q.side
		}
	}
	return ""
}

// node is a part as the API gives it.
func (p *powerPart) node() model.PowerNode {
	n := model.PowerNode{Level: p.level, ID: p.id, Name: p.name, Side: sideOf(p), RatedW: p.rated, LoadW: math.Round(p.now*10) / 10,
		Known: p.known, Measured: p.measured, Devices: int64(len(p.fed)), Read: p.read, RoomID: p.roomID, RackID: p.rackID, RackName: p.rackName}
	if p.parent != nil {
		n.ParentID = &p.parent.id
	}
	if p.worst != nil {
		w := math.Round(*p.worst*10) / 10
		n.WorstW, n.WorstIf = &w, p.worstIf.ref()
	}
	return n
}

// PowerChain is the chain with what each part carries and the most it would carry when another
// fails, and what each rack has left of its budget. With a room, only the panels in it, the PDUs
// in its racks and what is above and below them; with a rack, only its PDUs and what is above
// them.
func (s *Store) PowerChain(ctx context.Context, q querier, roomID, rackID int64) (*model.PowerChain, error) {
	pl, err := loadPowerPlan(Everything(ctx), q, answering)
	if err != nil {
		return nil, err
	}
	pl.worst()
	sight, err := sightOf(ctx, q, pl)
	if err != nil {
		return nil, err
	}
	keep := map[*powerPart]bool{}
	all := roomID == 0 && rackID == 0
	var below func(p *powerPart)
	below = func(p *powerPart) {
		keep[p] = true
		for _, k := range p.kids {
			below(k)
		}
	}
	for _, p := range pl.parts {
		switch {
		case all:
			keep[p] = true
		case rackID != 0:
			if p.rackID != nil && *p.rackID == rackID {
				keep[p] = true
			}
		case p.level == "panel" && *p.roomID == roomID:
			below(p)
		case p.level == "pdu" && p.roomID != nil && *p.roomID == roomID:
			keep[p] = true
		}
	}
	for p := range keep {
		for q := p.parent; q != nil; q = q.parent {
			keep[q] = true
		}
	}
	out := &model.PowerChain{Nodes: []model.PowerNode{}, Racks: []model.RackPower{}}
	// The sources whose UPS is a device, by where they are in the list.
	ups := map[int]int64{}
	for _, p := range pl.parts {
		if !keep[p] || !sight.sees(p) {
			continue
		}
		if p.level == "source" && p.device != 0 && (!sight.narrow || sight.users[p.device]) {
			ups[len(out.Nodes)] = p.device
		}
		out.Nodes = append(out.Nodes, sight.node(pl, p))
		if p.level == "pdu" && p.parent == nil {
			out.Unplugged++
		}
	}
	if err := sourceUPS(ctx, q, out.Nodes, ups); err != nil {
		return nil, err
	}
	for _, u := range pl.order {
		if !all && !(rackID != 0 && u.rackID != nil && *u.rackID == rackID || roomID != 0 && u.roomID != nil && *u.roomID == roomID) {
			continue
		}
		if sight.user(u) && u.oneWay() != nil {
			out.OneSource++
		}
	}
	racks, err := rackPower(ctx, q, roomID, rackID)
	if err != nil {
		return nil, err
	}
	out.Racks = racks
	return out, nil
}

// rackPower is what each rack draws against its budget, of one room or rack when asked.
func rackPower(ctx context.Context, q querier, roomID, rackID int64) ([]model.RackPower, error) {
	where, args := "", []any{}
	switch {
	case rackID != 0:
		where, args = " WHERE r.id = ?", []any{rackID}
	case roomID != 0:
		where, args = " WHERE r.room_id = ?", []any{roomID}
	}
	narrow := false
	var whole map[int64]bool
	if a := AccessOf(ctx); a != nil && a.Narrow() {
		// A rack of others that holds a device of theirs is not told of: its budget is not theirs to see.
		narrow = true
		var err error
		if whole, err = (*Store)(nil).AllIDs(Wholly(ctx), q, "racks"); err != nil {
			return nil, err
		}
	}
	rows, err := q.QueryContext(ctx, "SELECT r.id, r.name, r.room_id, m.name, r.power_budget_w FROM racks r JOIN rooms m ON m.id = r.room_id"+where+" ORDER BY m.name, r.name, r.id", args...)
	if err != nil {
		return nil, err
	}
	var out []model.RackPower
	for rows.Next() {
		var r model.RackPower
		var budget sql.NullInt64
		if err := rows.Scan(&r.RackID, &r.RackName, &r.RoomID, &r.RoomName, &budget); err != nil {
			rows.Close()
			return nil, err
		}
		if budget.Valid {
			b := float64(budget.Int64)
			r.BudgetW = &b
		}
		if !narrow || whole[r.RackID] {
			out = append(out, r)
		}
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	stats, err := (*Store)(nil).RackStatsOf(ctx, q, rackID)
	if err != nil {
		return nil, err
	}
	// How many devices each rack has: an empty one draws nothing, and one whose devices say nothing
	// draws what nobody knows.
	in := map[int64]int64{}
	only, given := "", []any{}
	if rackID != 0 {
		only, given = " AND rack_id = ?", []any{rackID}
	}
	count := func(ctx context.Context, n map[int64]int64) error {
		counts, err := q.QueryContext(ctx, "SELECT rack_id, count(*) FROM devices WHERE rack_id IS NOT NULL"+only+" GROUP BY rack_id", given...)
		if err != nil {
			return err
		}
		for counts.Next() {
			var rack, many int64
			if err := counts.Scan(&rack, &many); err != nil {
				counts.Close()
				return err
			}
			n[rack] = many
		}
		return closeRows(counts)
	}
	if err := count(ctx, in); err != nil {
		return nil, err
	}
	all := in
	if narrow {
		all = map[int64]int64{}
		if err := count(Everything(ctx), all); err != nil {
			return nil, err
		}
	}
	for i := range out {
		r := &out[i]
		if st := stats[r.RackID]; st != nil && st.PowerW != nil {
			w := math.Round(*st.PowerW*10) / 10
			r.LoadW, r.Read = &w, st.PowerRead
		} else if in[r.RackID] == 0 {
			r.LoadW = new(float64)
		}
		// With devices of others in it, what is left of its budget is not known to the person.
		r.Others = all[r.RackID] - in[r.RackID]
		if r.BudgetW != nil && r.LoadW != nil && r.Others == 0 {
			left := *r.BudgetW - *r.LoadW
			r.LeftW = &left
		}
	}
	slices.SortStableFunc(out, func(a, b model.RackPower) int {
		if a.RoomName != b.RoomName {
			return strings.Compare(a.RoomName, b.RoomName)
		}
		if model.NaturalLess(a.RackName, b.RackName) {
			return -1
		}
		if model.NaturalLess(b.RackName, a.RackName) {
			return 1
		}
		return 0
	})
	if out == nil {
		out = []model.RackPower{}
	}
	return out, nil
}

// PowerFailure is what happens when one part of the chain fails: level is source, panel, circuit
// or pdu, and id its id (a PDU's is its device's).
func (s *Store) PowerFailure(ctx context.Context, q querier, level string, id int64) (*model.PowerFailure, error) {
	pl, err := loadPowerPlan(Everything(ctx), q, answering)
	if err != nil {
		return nil, err
	}
	sight, err := sightOf(ctx, q, pl)
	if err != nil {
		return nil, err
	}
	f := pl.byKey[level+":"+itoa(int(id))]
	if f == nil || !sight.sees(f) {
		return nil, ErrNotFound
	}
	o := pl.fail(f, true)
	out := &model.PowerFailure{Failed: *f.ref(), Dark: []model.PowerDevice{}, OneWay: []model.PowerDevice{}, Loads: []model.PowerShift{}, Racks: []model.PowerRackHit{}}
	hits := map[int64]*model.PowerRackHit{}
	device := func(u *powerUser, dark bool) model.PowerDevice {
		left := int64(0)
		for _, c := range u.live() {
			if !c.has(f) {
				left++
			}
		}
		if u.rackID != nil {
			h := hits[*u.rackID]
			if h == nil {
				h = &model.PowerRackHit{RackID: *u.rackID, RackName: u.rackName}
				if u.roomID != nil {
					h.RoomID = *u.roomID
				}
				hits[*u.rackID] = h
			}
			if dark {
				h.Dark++
			} else {
				h.OneWay++
			}
		}
		return model.PowerDevice{ID: u.id, Name: u.name, Kind: u.kind, RackID: u.rackID, RackName: u.rackName, RoomID: u.roomID, PowerW: u.watts, Cords: int64(len(u.cords)), Left: left, SuppliesOut: u.out()}
	}
	for _, u := range o.dark {
		if sight.user(u) {
			out.Dark = append(out.Dark, device(u, true))
		}
	}
	for _, u := range o.oneWay {
		if sight.user(u) {
			out.OneWay = append(out.OneWay, device(u, false))
		}
	}
	// In the order of the chain, from the sources down.
	for _, p := range pl.parts {
		d, ok := o.diff[p]
		if !ok || math.Abs(d) < 0.5 || !sight.moves(p) {
			continue
		}
		out.Loads = append(out.Loads, model.PowerShift{PowerRef: *p.ref(), BeforeW: math.Round(p.now*10) / 10, AfterW: math.Round((p.now+d)*10) / 10, RatedW: p.rated})
	}
	for _, h := range hits {
		out.Racks = append(out.Racks, *h)
	}
	slices.SortFunc(out.Racks, func(a, b model.PowerRackHit) int {
		if model.NaturalLess(a.RackName, b.RackName) {
			return -1
		}
		if model.NaturalLess(b.RackName, a.RackName) {
			return 1
		}
		return int(a.RackID - b.RackID)
	})
	return out, nil
}

// DeviceFeeds is where a device's power comes from, cord by cord.
func (s *Store) DeviceFeeds(ctx context.Context, q querier, id int64) (*model.DeviceFeeds, error) {
	if ok, err := exists(ctx, q, "devices", id); err != nil || !ok {
		if err == nil {
			err = ErrNotFound
		}
		return nil, err
	}
	// The cords of this device alone: what everything else draws says nothing of where its power
	// comes from, and took 600 ms of every device's page with 20,000 devices.
	pl, pdus, sources, err := loadPowerParts(Everything(ctx), q)
	if err != nil {
		return nil, err
	}
	if err := readCords(Everything(ctx), q, pl, pdus, sources, id); err != nil {
		return nil, err
	}
	if err := readSupplies(ctx, q, pl, id); err != nil {
		return nil, err
	}
	sight, err := sightOf(ctx, q, pl)
	if err != nil {
		return nil, err
	}
	out := &model.DeviceFeeds{Cords: []model.PowerCord{}}
	u := pl.users[id]
	if u == nil {
		return out, nil
	}
	// Whether it draws power says which cords count when every supply has a fault (live).
	err = q.QueryRowContext(ctx, "SELECT power_watts FROM device_now WHERE device_id = ? AND power_ok = 1 AND power_seen_at >= ?", id, seenSince()).Scan(&u.watts)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	for _, c := range u.cords {
		pc := model.PowerCord{CableID: c.cable, Port: c.port, SupplyOut: c.out}
		if c.up != nil {
			pc.Side = sideOf(c.up)
		}
		for p := c.up; p != nil; p = p.parent {
			switch p.level {
			case "pdu":
				if pc.PDU = sight.ref(p); sight.sees(p) {
					pc.Outlet = c.outlet
				}
			case "circuit":
				pc.Circuit = sight.ref(p)
			case "panel":
				pc.Panel = sight.ref(p)
			case "source":
				pc.Source = sight.ref(p)
			}
		}
		out.Cords = append(out.Cords, pc)
	}
	slices.SortStableFunc(out.Cords, func(a, b model.PowerCord) int {
		if model.NaturalLess(a.Port, b.Port) {
			return -1
		}
		if model.NaturalLess(b.Port, a.Port) {
			return 1
		}
		return 0
	})
	out.Shared = sight.ref(shared(u.live()))
	return out, nil
}

// RecheckPower works out the faults of the chain of power again, as after a reading of power or a
// change of a cable, and opens and closes them. It reads first and writes only what changed, and
// gives the devices whose faults did, 0 among them for those of a room and of the installation.
func (s *Store) RecheckPower(ctx context.Context) ([]int64, error) {
	want, err := chainIssues(ctx, s.Read())
	if err != nil {
		return nil, err
	}
	var changed []int64
	err = s.Write(ctx, func(tx *sql.Tx) error {
		changed, err = syncChainIssues(ctx, tx, want)
		return err
	})
	return changed, err
}

// RecheckPowerIn is RecheckPower inside a write that changes the chain itself, so that what the
// change does to the faults is part of it.
func (s *Store) RecheckPowerIn(ctx context.Context, tx *sql.Tx) ([]int64, error) {
	want, err := chainIssues(ctx, tx)
	if err != nil {
		return nil, err
	}
	return syncChainIssues(ctx, tx, want)
}

// chainIssues finds them.
func chainIssues(ctx context.Context, q querier) ([]placedIssue, error) {
	pl, err := loadPowerPlan(ctx, q, answering)
	if err != nil {
		return nil, err
	}
	limits, err := Limits(ctx, q)
	if err != nil {
		return nil, err
	}
	open, err := openPlaced(ctx, q, health.ChainCodes)
	if err != nil {
		return nil, err
	}
	found := pl.issues(open, limits.RecoverPercent)
	have := map[place]map[string]bool{}
	for _, f := range found {
		if have[f.at] == nil {
			have[f.at] = map[string]bool{}
		}
		have[f.at][health.Issue{Code: f.Code, Subject: health.Short(f.Subject)}.Key()] = true
	}
	over := func(at place, key string) bool { _, ok := open[at][key]; return ok && !have[at][key] }
	gone := false
	for at, list := range open {
		for key := range list {
			gone = gone || over(at, key)
		}
	}
	if !gone {
		return found, nil
	}
	// What is over only because something did not answer this once is not over.
	since, err := answered(ctx, q)
	if err != nil {
		return nil, err
	}
	if pl, err = loadPowerPlan(ctx, q, since); err != nil {
		return nil, err
	}
	for _, f := range pl.issues(open, limits.RecoverPercent) {
		if over(f.at, health.Issue{Code: f.Code, Subject: health.Short(f.Subject)}.Key()) {
			found = append(found, f)
		}
	}
	return found, nil
}

// answer says which readings of power count beside those of what answers now: those of what did not the last time
// it was asked, and had since the time that it is.
type answer = model.Millis

// answering is that none of these does.
const answering answer = math.MaxInt64

// counts is the SQL for whether what a way said of device_now n counts. It takes seenSince and an answer.
func counts(way string) string {
	return "(n." + way + "_ok = 1 AND n." + way + "_seen_at >= ? OR n." + way + "_ok = 0 AND n." + way + "_seen_at >= ?)"
}

// answered is the answer for what missed once: it did not say that it draws nothing. One that missed twice is
// taken at its word, or a machine that was unplugged would go on drawing.
func answered(ctx context.Context, q querier) (answer, error) {
	most := int64(5)
	rows, err := q.QueryContext(ctx, "SELECT value FROM settings WHERE key IN ('collect.bmc_status_interval_min', 'collect.snmp_status_interval_min')")
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return 0, err
		}
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			most = max(most, n)
		}
	}
	// Half of one more, as a round takes its time.
	return model.Now() - answer(most*60_000*5/2), closeRows(rows)
}

// syncChainIssues opens the faults of the chain that are new, changes those that are worse or
// better, and closes those that are gone, as recomputeIssues does for a device's own.
func syncChainIssues(ctx context.Context, tx *sql.Tx, want []placedIssue) ([]int64, error) {
	places, err := syncIssues(ctx, tx, health.ChainCodes, want)
	out := make([]int64, 0, len(places))
	for _, p := range places {
		out = append(out, p.device)
	}
	slices.Sort(out)
	return slices.Compact(out), err
}
