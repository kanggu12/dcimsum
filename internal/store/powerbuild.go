package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/kanggu12/dcimsum/internal/model"
)

// A room's chain of power made in one go. A room of twelve racks with two feeds is two sources, two
// panels, 24 circuits and 24 PDUs: 52 records, and 24 PDUs to plug in, that are alike but for their
// names. What is there already is used and left as it is, so that it can be run again when racks have
// come to the room.

// BuildPower gives every rack a circuit of each side, with a PDU on it. All of it is made or none.
func (s *Store) BuildPower(ctx context.Context, tx *sql.Tx, in *model.PowerBuildInput) (*model.PowerBuilt, error) {
	if err := mustExist(ctx, tx, "rooms", &in.RoomID, "room_id"); err != nil {
		return nil, err
	}
	racks, all, err := s.racksToFeed(ctx, tx, in)
	if err != nil {
		return nil, err
	}
	b := &powerBuild{s: s, tx: tx, in: in, out: &model.PowerBuilt{Sources: []model.PowerSource{}, Panels: []model.PowerPanel{}, Racks: []model.PowerBuiltRack{}}, racks: map[string]bool{}}
	for _, r := range all {
		b.racks[strings.ToLower(r.Name)] = true
	}
	if err := b.above(ctx); err != nil {
		return nil, err
	}
	if err := b.read(ctx); err != nil {
		return nil, err
	}
	b.out.Racks = make([]model.PowerBuiltRack, 0, len(racks))
	for i := range racks {
		if err := b.rack(ctx, &racks[i]); err != nil {
			return nil, err
		}
	}
	if err := b.write(ctx); err != nil {
		return nil, err
	}
	// With what they feed now: a source was read before it had its panel, and a panel before its circuits.
	for i, v := range b.out.Sources {
		now, err := s.GetPowerSource(ctx, tx, v.ID)
		if err != nil {
			return nil, err
		}
		b.out.Sources[i] = *now
	}
	for i, v := range b.out.Panels {
		now, err := s.GetPowerPanel(ctx, tx, v.ID)
		if err != nil {
			return nil, err
		}
		b.out.Panels[i] = *now
	}
	if b.out.Circuits+b.out.PDUs+b.out.Plugged == 0 {
		// All of it was there, so nothing was asked of the person's place and nothing is written: it is no write to refuse.
		Theirs(ctx)
	}
	return b.out, nil
}

// racksToFeed are the racks that were named, or all of the room, in the order that people count them in, and then all of the
// room in any case.
func (s *Store) racksToFeed(ctx context.Context, tx *sql.Tx, in *model.PowerBuildInput) (asked, all []model.Rack, err error) {
	if all, err = s.ListRacks(ctx, seen{tx}, RackFilter{RoomID: in.RoomID}); err != nil {
		return nil, nil, err
	}
	sortNatural(all, func(r model.Rack) (int64, string) { return 0, r.Name })
	if in.RackIDs == nil {
		if len(all) == 0 {
			return nil, nil, &FieldError{Code: "invalid", Field: "room_id", Detail: "there is no rack in the room yet"}
		}
		return all, all, nil
	}
	for i, id := range in.RackIDs {
		if !slices.ContainsFunc(all, func(r model.Rack) bool { return r.ID == id }) {
			return nil, nil, &FieldError{Code: "not_found", Field: "rack_ids[" + itoa(i) + "]", Detail: fmt.Sprintf("there is no rack with id %d in the room", id)}
		}
	}
	return slices.DeleteFunc(slices.Clone(all), func(r model.Rack) bool { return !slices.Contains(in.RackIDs, r.ID) }), all, nil
}

// powerBuild is one such run.
type powerBuild struct {
	s     *Store
	tx    *sql.Tx
	in    *model.PowerBuildInput
	out   *model.PowerBuilt
	sides []buildSide
	// pdus are the PDUs of each rack.
	pdus map[int64][]rackPDU
	// names are the names of devices that are taken, and racks those of the room's racks, in small letters.
	names, racks map[string]bool
	// What the racks are to get, written when all of them were gone through: a room of a thousand racks took 84,000
	// statements one by one, each of them a way to the server of the database and back.
	circuits []newCircuit
	strips   []newStrip
	plugs    []plug
}

// newCircuit and newStrip are a circuit and a PDU to be made, with where the answer names them: their ids come with the
// rows. plug is a PDU to go on a circuit.
type (
	newCircuit struct {
		in  *model.PowerCircuitInput
		ref *model.PowerRef
	}
	newStrip struct {
		in  *model.DeviceInput
		ref *model.PowerRef
	}
	plug struct{ pdu, circuit *model.PowerRef }
)

// write makes the circuits and the PDUs of all racks and plugs them in.
func (b *powerBuild) write(ctx context.Context) error {
	if len(b.circuits) > 0 {
		if err := b.writeCircuits(ctx); err != nil {
			return err
		}
	}
	if len(b.strips) > 0 {
		in := make([]*model.DeviceInput, len(b.strips))
		for i, v := range b.strips {
			in[i] = v.in
		}
		ids, err := createStanding(ctx, b.tx, in)
		if err != nil {
			return err
		}
		for i, v := range b.strips {
			v.ref.ID = ids[i]
		}
	}
	if len(b.plugs) == 0 {
		return nil
	}
	// As SetPDUCircuit, for PDUs that were found on no circuit.
	pdus, circuits := make([]int64, len(b.plugs)), make([]int64, len(b.plugs))
	for i, v := range b.plugs {
		pdus[i], circuits[i] = v.pdu.ID, v.circuit.ID
	}
	if err := mayChange(ctx, b.tx, "devices", pdus...); err != nil {
		return err
	}
	if err := mayChange(ctx, b.tx, "power_circuits", circuits...); err != nil {
		if errors.Is(err, ErrNotFound) {
			err = &PlaceError{Detail: refusedFor("power_circuits")}
		}
		return err
	}
	rows := batch{tx: b.tx, into: "INSERT INTO pdu_circuits (device_id, circuit_id)"}
	for i := range pdus {
		if err := rows.add(ctx, pdus[i], circuits[i]); err != nil {
			return err
		}
	}
	return rows.write(ctx)
}

// writeCircuits makes the circuits.
func (b *powerBuild) writeCircuits(ctx context.Context) error {
	type key struct {
		panel int64
		name  string
	}
	in, panels := make([]*model.PowerCircuitInput, len(b.circuits)), []int64{}
	for i, v := range b.circuits {
		in[i] = v.in
		if !slices.Contains(panels, v.in.PanelID) {
			panels = append(panels, v.in.PanelID)
		}
	}
	if err := insertRows(ctx, b.tx, "power_circuits", in); err != nil {
		return err
	}
	named := map[key]int64{}
	err := each(ctx, b.tx, "SELECT id, panel_id, name FROM power_circuits WHERE panel_id IN ("+inList(panels)+")", nil, func(rows *sql.Rows) error {
		var id int64
		var k key
		err := rows.Scan(&id, &k.panel, &k.name)
		named[k] = id
		return err
	})
	if err != nil {
		return err
	}
	ids := make([]int64, len(b.circuits))
	for i, v := range b.circuits {
		if ids[i] = named[key{v.in.PanelID, strings.TrimSpace(v.in.Name)}]; ids[i] == 0 {
			return fmt.Errorf("the new circuit %s is not there", v.in.Name)
		}
		v.ref.ID = ids[i]
	}
	return stays(ctx, b.tx, "power_circuits", ids...)
}

// buildSide is a side with its source and its panel, nil for one that is not there. It is made for the first rack that needs
// it, and so not at all where every rack is fed.
type buildSide struct {
	*model.PowerBuildSide
	source *model.PowerSource
	panel  *model.PowerPanel
	// taken are the names of the panel's circuits, in small letters, and empty those of them that nothing is plugged into.
	taken map[string]bool
	empty map[string]*model.PowerCircuit
}

// field names a value of the side at i, for an error about it.
func (b *powerBuild) field(i int) func(string) string {
	return func(name string) string { return "sides[" + itoa(i) + "]." + name }
}

// rackPDU is a PDU that stands in a rack, or a UPS, with what feeds it.
type rackPDU struct {
	id      int64
	name    string
	kind    string
	status  string
	circuit int64
	panel   int64
	source  int64
	side    string
	// behind is one that has its power from another PDU or a UPS, over a cable that is on record.
	behind bool
	// hidden is one that the person does not see: it feeds its rack all the same, and is not named and not theirs to plug in.
	hidden bool
}

// above finds the source and the panel of each side by their names.
func (b *powerBuild) above(ctx context.Context) error {
	sources, err := b.s.ListPowerSources(ctx, seen{b.tx})
	if err != nil {
		return err
	}
	panels, err := b.s.ListPowerPanels(ctx, seen{b.tx}, b.in.RoomID)
	if err != nil {
		return err
	}
	for i := range b.in.Sides {
		side := buildSide{PowerBuildSide: &b.in.Sides[i], taken: map[string]bool{}, empty: map[string]*model.PowerCircuit{}}
		side.Side, side.Source, side.Panel = strings.TrimSpace(side.Side), strings.TrimSpace(side.Source), strings.TrimSpace(side.Panel)
		field := b.field(i)
		for _, f := range []struct{ name, v string }{{"source", side.Source}, {"panel", side.Panel}} {
			if f.v == "" {
				return &FieldError{Code: "required", Field: field(f.name), Detail: "the " + f.name + " has no name"}
			}
		}
		if at := slices.IndexFunc(sources, func(v model.PowerSource) bool { return strings.EqualFold(v.Name, side.Source) }); at >= 0 {
			side.source = &sources[at]
		}
		if at := slices.IndexFunc(panels, func(v model.PowerPanel) bool { return strings.EqualFold(v.Name, side.Panel) }); at >= 0 {
			side.panel = &panels[at]
		}
		// A panel that hangs on something else is another panel than the one that was meant.
		if p := side.panel; p != nil && (side.source == nil || p.SourceID == nil || *p.SourceID != side.source.ID) {
			what := "nothing that is on record"
			if p.SourceID != nil {
				what = p.SourceName
			}
			return &FieldError{Code: "invalid", Field: field("panel"), Detail: fmt.Sprintf("the panel %s is there already and is fed by %s", p.Name, what)}
		}
		if slices.ContainsFunc(b.sides, func(o buildSide) bool { return strings.EqualFold(o.Panel, side.Panel) }) {
			return &FieldError{Code: "taken", Field: field("panel"), Detail: "two sides have the same panel"}
		}
		b.sides = append(b.sides, side)
	}
	return nil
}

// ready makes the source and the panel of a side that are not there.
func (b *powerBuild) ready(ctx context.Context, i int) error {
	side := &b.sides[i]
	if side.panel != nil {
		return nil
	}
	// Two sides may be of one source, which the other one had made.
	for _, o := range b.sides {
		if side.source == nil && o.source != nil && strings.EqualFold(o.Source, side.Source) {
			side.source = o.source
		}
	}
	if side.source == nil {
		// A source without a panel is in no place, and so of nobody who has the role in some places alone. It is said before the
		// name is tried, which would tell whether a source that they do not see has it.
		if limited(ctx) {
			return &PlaceError{Detail: "The source " + side.Source + " would be new, and making one takes the operator role everywhere."}
		}
		id, err := b.s.CreatePowerSource(ctx, b.tx, &model.PowerSourceInput{Name: side.Source, Kind: side.SourceKind, Side: side.Side, RatedW: side.RatedW})
		if err != nil {
			return inSide(b.field(i), "source", err)
		}
		if side.source, err = b.s.GetPowerSource(ctx, b.tx, id); err != nil {
			return err
		}
		b.out.Sources = append(b.out.Sources, *side.source)
	}
	id, err := b.s.CreatePowerPanel(ctx, b.tx, &model.PowerPanelInput{RoomID: b.in.RoomID, SourceID: &side.source.ID, Name: side.Panel, Phases: 3})
	if err != nil {
		return inSide(b.field(i), "panel", err)
	}
	if side.panel, err = b.s.GetPowerPanel(ctx, b.tx, id); err != nil {
		return err
	}
	b.out.Panels = append(b.out.Panels, *side.panel)
	return nil
}

// inSide is err with its field named as that of a side, where it is of the name.
func inSide(field func(string) string, name string, err error) error {
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Field != "name" {
		return err
	}
	c := *fe
	c.Field = field(name)
	return &c
}

// read reads what is there of the circuits and the PDUs, and which names are taken.
func (b *powerBuild) read(ctx context.Context) error {
	for i := range b.sides {
		side := &b.sides[i]
		if side.panel == nil {
			continue
		}
		list, err := b.s.ListPowerCircuits(ctx, b.tx, side.panel.ID)
		if err != nil {
			return err
		}
		for k, c := range list {
			name := strings.ToLower(c.Name)
			side.taken[name] = true
			if len(c.PDUs) == 0 && c.Others == 0 {
				side.empty[name] = &list[k]
			}
		}
	}
	b.names = map[string]bool{}
	// strips are all that give power on, the PDUs and the UPSs of every room.
	strips := map[int64]bool{}
	err := each(ctx, b.tx, "SELECT id, name, kind FROM devices", nil, func(rows *sql.Rows) error {
		var id int64
		var name, kind string
		if err := rows.Scan(&id, &name, &kind); err != nil {
			return err
		}
		b.names[strings.ToLower(name)] = true
		if slices.Contains(pduKinds, kind) {
			strips[id] = true
		}
		return nil
	})
	if err != nil {
		return err
	}
	// The circuits, what is plugged into them and the PDUs of the room are put together here. As one query PostgreSQL went
	// through every pair of them for minutes, where it had counted the tables before a large room was made in them.
	type feed struct {
		panel, source int64
		side          string
	}
	feeds, on := map[int64]feed{}, map[int64]int64{}
	err = each(ctx, b.tx, "SELECT c.id, c.panel_id, ifnull(p.source_id, 0), ifnull(s.side, '') FROM power_circuits c JOIN power_panels p ON p.id = c.panel_id LEFT JOIN power_sources s ON s.id = p.source_id", nil, func(rows *sql.Rows) error {
		var id int64
		var f feed
		err := rows.Scan(&id, &f.panel, &f.source, &f.side)
		feeds[id] = f
		return err
	})
	if err != nil {
		return err
	}
	err = each(ctx, b.tx, "SELECT device_id, circuit_id FROM pdu_circuits", nil, func(rows *sql.Rows) error {
		var id, circuit int64
		err := rows.Scan(&id, &circuit)
		on[id] = circuit
		return err
	})
	if err != nil {
		return err
	}
	behind, err := b.behind(ctx, strips, on)
	if err != nil {
		return err
	}
	seeing := map[int64]bool{}
	err = each(ctx, seen{b.tx}, "SELECT id FROM devices WHERE kind IN ('"+strings.Join(pduKinds, "', '")+"')", nil, func(rows *sql.Rows) error {
		var id int64
		err := rows.Scan(&id)
		seeing[id] = true
		return err
	})
	if err != nil {
		return err
	}
	b.pdus = map[int64][]rackPDU{}
	return each(ctx, b.tx, "SELECT d.rack_id, d.id, d.name, d.kind, d.status FROM devices d JOIN racks r ON r.id = d.rack_id WHERE d.kind IN ('"+strings.Join(pduKinds, "', '")+"') AND r.room_id = ? ORDER BY d.name, d.id", []any{b.in.RoomID}, func(rows *sql.Rows) error {
		var rack int64
		var p rackPDU
		if err := rows.Scan(&rack, &p.id, &p.name, &p.kind, &p.status); err != nil {
			return err
		}
		p.circuit, p.behind, p.hidden = on[p.id], behind[p.id], !seeing[p.id]
		p.panel, p.source, p.side = feeds[p.circuit].panel, feeds[p.circuit].source, feeds[p.circuit].side
		b.pdus[rack] = append(b.pdus[rack], p)
		return nil
	})
}

// each reads the rows of a query one after the other.
func each(ctx context.Context, q querier, query string, args []any, row func(*sql.Rows) error) error {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := row(rows); err != nil {
			return err
		}
	}
	return closeRows(rows)
}

// behind are the PDUs and UPSs that have their power from another one, over the cables on record that carry any: followed
// from those that are on a circuit and the UPSs of the sources. Two that are cabled together and hang on nothing say nothing
// of which of them feeds the other.
func (b *powerBuild) behind(ctx context.Context, strips map[int64]bool, on map[int64]int64) (map[int64]bool, error) {
	links := map[int64][]int64{}
	err := each(ctx, b.tx, `SELECT a.device_id, b.device_id FROM cables c JOIN cable_ends a ON a.cable_id = c.id AND a.side = 'a' JOIN cable_ends b ON b.cable_id = c.id AND b.side = 'b'
		WHERE c.kind = 'power' AND c.status <> 'planned'`, nil, func(rows *sql.Rows) error {
		var one, other int64
		if err := rows.Scan(&one, &other); err != nil {
			return err
		}
		if strips[one] && strips[other] {
			links[one], links[other] = append(links[one], other), append(links[other], one)
		}
		return nil
	})
	if err != nil || len(links) == 0 {
		return nil, err
	}
	fed, next := map[int64]bool{}, []int64{}
	from := func(id int64) {
		if !fed[id] {
			fed[id], next = true, append(next, id)
		}
	}
	for id := range on {
		from(id)
	}
	err = each(ctx, b.tx, "SELECT device_id FROM power_sources WHERE device_id IS NOT NULL", nil, func(rows *sql.Rows) error {
		var id int64
		err := rows.Scan(&id)
		from(id)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := map[int64]bool{}
	for len(next) > 0 {
		id := next[0]
		next = next[1:]
		for _, to := range links[id] {
			if !fed[to] {
				out[to] = true
				from(to)
			}
		}
	}
	return out, nil
}

// sideOf is the side that a PDU on a circuit feeds its rack from: that of its panel, or else of its source where one side
// alone has it, or else the one with the word of its source. -1 is none of them.
func (b *powerBuild) sideOf(p rackPDU) int {
	if at := slices.IndexFunc(b.sides, func(s buildSide) bool { return s.panel != nil && s.panel.ID == p.panel }); at >= 0 {
		return at
	}
	of := func(s buildSide) bool { return s.source != nil && s.source.ID == p.source }
	if at := slices.IndexFunc(b.sides, of); at >= 0 && !slices.ContainsFunc(b.sides[at+1:], of) {
		return at
	}
	return slices.IndexFunc(b.sides, func(s buildSide) bool { return s.Side != "" && strings.EqualFold(s.Side, p.side) })
}

// rack feeds one rack from the sides that do not feed it yet.
func (b *powerBuild) rack(ctx context.Context, r *model.Rack) error {
	row := model.PowerBuiltRack{RackID: r.ID, RackName: r.Name, Feeds: []model.PowerBuiltFeed{}}
	var free []rackPDU
	// on is what feeds the rack of each side, and ways how many ways its power comes: two PDUs of one side are one.
	on, ways := map[int]rackPDU{}, map[string]bool{}
	for _, p := range b.pdus[r.ID] {
		side := b.sideOf(p)
		switch {
		case p.circuit == 0:
			// A UPS that is plugged in nowhere may hang on a PDU, one behind another has its power from that, and what is on
			// its way out is not plugged in again.
			if p.kind == "pdu" && !p.behind && p.status != "decommissioning" && p.status != "failed" && !p.hidden {
				free = append(free, p)
			}
		case side >= 0:
			if _, ok := on[side]; !ok {
				on[side] = p
			}
			ways["asked "+itoa(side)] = true
		case p.side != "":
			ways["side "+strings.ToLower(p.side)] = true
		case p.source != 0:
			ways["source "+strconv.FormatInt(p.source, 10)] = true
		default:
			ways["panel "+strconv.FormatInt(p.panel, 10)] = true
		}
	}
	for i := range b.sides {
		// A side that feeds the rack already stays, and so do as many ways as were asked for, whatever they are called.
		if p, ok := on[i]; ok {
			ref := &model.PowerRef{Level: "pdu"}
			if !p.hidden {
				ref.ID, ref.Name = p.id, p.name
			}
			row.Feeds = append(row.Feeds, model.PowerBuiltFeed{Side: b.sides[i].Side, PDU: ref})
			continue
		}
		if len(ways) >= len(b.sides) {
			continue
		}
		feed, err := b.feed(ctx, r, i, &free)
		if err != nil {
			return err
		}
		row.Feeds = append(row.Feeds, *feed)
		ways["asked "+itoa(i)] = true
	}
	b.out.Racks = append(b.out.Racks, row)
	return nil
}

// feed gives a rack a circuit of a side, and a PDU on it: one of the rack's that is plugged in nowhere, or a new one.
func (b *powerBuild) feed(ctx context.Context, r *model.Rack, i int, free *[]rackPDU) (*model.PowerBuiltFeed, error) {
	side := &b.sides[i]
	feed := &model.PowerBuiltFeed{Side: side.Side}
	volts, amps, phases := b.in.Volts, b.in.Amps, b.in.Phases
	// The circuit has the name of the rack that it goes to, as its label on the panel does. One of that name with nothing on it
	// is this rack's, from a time without PDUs: it stays as it is, and a new PDU is of what it gives.
	if c := b.emptyOf(side, r.Name); c != nil {
		volts, amps, phases = c.Volts, c.Amps, c.Phases
		feed.Circuit = &model.PowerRef{Level: "circuit", ID: c.ID, Name: c.Name}
	} else {
		if err := b.ready(ctx, i); err != nil {
			return nil, err
		}
		name := b.freeCircuit(side, r.Name)
		feed.Circuit, feed.NewCircuit = &model.PowerRef{Level: "circuit", Name: name}, true
		b.circuits = append(b.circuits, newCircuit{&model.PowerCircuitInput{PanelID: side.panel.ID, Name: name, Volts: volts, Amps: amps, Phases: phases}, feed.Circuit})
		b.out.Circuits++
	}
	if at := b.mine(*free, i); at >= 0 {
		p := (*free)[at]
		*free = slices.Delete(slices.Clone(*free), at, at+1)
		feed.PDU = &model.PowerRef{Level: "pdu", ID: p.id, Name: p.name}
		b.plugs = append(b.plugs, plug{feed.PDU, feed.Circuit})
		b.out.Plugged++
		return feed, nil
	}
	if b.in.NoPDUs {
		return feed, nil
	}
	end := "-PDU"
	if side.Side != "" {
		end += "-" + side.Side
	}
	// In a rack that is still to come they are too. A rack that failed or is on its way out says nothing about a new PDU.
	status := "active"
	if r.Status == "planned" || r.Status == "staged" {
		status = r.Status
	}
	d := &model.DeviceInput{Name: freeName(b.names, cutTo(r.Name, 100-len([]rune(end)))+end, 100), Kind: "pdu", Status: status, RackID: &r.ID, FullDepth: true, CollectEnabled: true,
		PDUVolts: &volts, PDUAmps: &amps, PDUPhases: phases, PDUOutlets: b.in.Outlets}
	d.Face, d.SSHPort, d.BMCProtocol, d.BMCTLS = "rear", 22, "auto", "pin"
	// The first side at the left of the rack's rear and the second at its right; the others go where fewer are.
	if len(b.sides) > 1 && i < 2 {
		d.StandSide = [2]string{"left", "right"}[i]
	}
	feed.PDU, feed.NewPDU = &model.PowerRef{Level: "pdu", Name: d.Name}, true
	b.strips, b.plugs = append(b.strips, newStrip{d, feed.PDU}), append(b.plugs, plug{feed.PDU, feed.Circuit})
	b.out.PDUs++
	return feed, nil
}

// emptyOf takes the circuit of a rack's name that nothing is plugged into, if there is one. Where that name is taken by one
// that feeds something else, it is the one that was counted on from it, but for the name of another rack.
func (b *powerBuild) emptyOf(side *buildSide, rack string) *model.PowerCircuit {
	for n := 1; ; n++ {
		name := strings.ToLower(nameNo(rack, n, 100))
		if n > 1 && b.racks[name] {
			continue
		}
		if !side.taken[name] {
			return nil
		}
		if c := side.empty[name]; c != nil {
			delete(side.empty, name)
			return c
		}
	}
}

// freeCircuit is a name for a new circuit to a rack, counted on where that of the rack is taken, but not to the name of
// another rack: emptyOf goes by the same names.
func (b *powerBuild) freeCircuit(side *buildSide, rack string) string {
	for n := 1; ; n++ {
		name := nameNo(rack, n, 100)
		if low := strings.ToLower(name); !side.taken[low] && (n == 1 || !b.racks[low]) {
			side.taken[low] = true
			return name
		}
	}
}

// mine is which of the PDUs that are plugged in nowhere belongs to a side: the one whose name ends in the side's words, or
// else the first one whose name ends in no other side's. -1 is none of them.
func (b *powerBuild) mine(free []rackPDU, i int) int {
	words := func(name string) []string {
		return strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	}
	is := func(p rackPDU, side string) bool {
		of, end := words(p.name), words(side)
		ends := func(of []string) bool {
			return len(end) > 0 && len(of) >= len(end) && slices.EqualFunc(of[len(of)-len(end):], end, strings.EqualFold)
		}
		if ends(of) {
			return true
		}
		// A name that was taken has a number after it, as in A01-PDU-A-2.
		if n := len(of); n > 1 {
			if _, err := strconv.Atoi(of[n-1]); err == nil {
				return ends(of[:n-1])
			}
		}
		return false
	}
	if at := slices.IndexFunc(free, func(p rackPDU) bool { return is(p, b.sides[i].Side) }); at >= 0 {
		return at
	}
	return slices.IndexFunc(free, func(p rackPDU) bool {
		return !slices.ContainsFunc(b.sides, func(s buildSide) bool { return is(p, s.Side) })
	})
}

// freeName is a name that is not taken, counted on from the one that was wanted, and takes it.
func freeName(taken map[string]bool, name string, most int) string {
	n := 1
	for taken[strings.ToLower(nameNo(name, n, most))] {
		n++
	}
	taken[strings.ToLower(nameNo(name, n, most))] = true
	return nameNo(name, n, most)
}

// nameNo is the nth of a name: A01, A01-2, A01-3.
func nameNo(name string, n, most int) string {
	if n == 1 {
		return name
	}
	end := "-" + itoa(n)
	return cutTo(name, most-len(end)) + end
}

// cutTo is the first n characters of a text.
func cutTo(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
