package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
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
	racks, err := s.racksToFeed(ctx, tx, in)
	if err != nil {
		return nil, err
	}
	b := &powerBuild{s: s, tx: tx, in: in, out: &model.PowerBuilt{Sources: []model.PowerSource{}, Panels: []model.PowerPanel{}, Racks: []model.PowerBuiltRack{}}}
	if err := b.above(ctx); err != nil {
		return nil, err
	}
	if err := b.read(ctx); err != nil {
		return nil, err
	}
	for i := range racks {
		if err := b.rack(ctx, &racks[i]); err != nil {
			return nil, err
		}
	}
	return b.out, nil
}

// racksToFeed are the racks that were named, or all of the room, in the order that people count them in.
func (s *Store) racksToFeed(ctx context.Context, tx *sql.Tx, in *model.PowerBuildInput) ([]model.Rack, error) {
	all, err := s.ListRacks(ctx, seen{tx}, RackFilter{RoomID: in.RoomID})
	if err != nil {
		return nil, err
	}
	sortNatural(all, func(r model.Rack) (int64, string) { return 0, r.Name })
	if len(in.RackIDs) == 0 {
		if len(all) == 0 {
			return nil, &FieldError{Code: "invalid", Field: "room_id", Detail: "there is no rack in the room yet"}
		}
		return all, nil
	}
	for i, id := range in.RackIDs {
		if !slices.ContainsFunc(all, func(r model.Rack) bool { return r.ID == id }) {
			return nil, &FieldError{Code: "not_found", Field: "rack_ids[" + itoa(i) + "]", Detail: fmt.Sprintf("there is no rack with id %d in the room", id)}
		}
	}
	return slices.DeleteFunc(all, func(r model.Rack) bool { return !slices.Contains(in.RackIDs, r.ID) }), nil
}

// powerBuild is one such run.
type powerBuild struct {
	s   *Store
	tx  *sql.Tx
	in  *model.PowerBuildInput
	out *model.PowerBuilt
	// panels are the ids of the panels of the sides, in their order.
	panels []int64
	// circuits are the names that are taken in each of the panels, in small letters.
	circuits []map[string]bool
	// pdus are the PDUs of each rack.
	pdus map[int64][]rackPDU
	// names are the names of devices that are taken, in small letters.
	names map[string]bool
}

// rackPDU is a PDU that stands in a rack, with what feeds it.
type rackPDU struct {
	id      int64
	name    string
	circuit int64
	panel   int64
	side    string
}

// above finds the source and the panel of each side by their names, and makes those that are not there.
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
		side := &b.in.Sides[i]
		side.Side, side.Source, side.Panel = strings.TrimSpace(side.Side), strings.TrimSpace(side.Source), strings.TrimSpace(side.Panel)
		field := func(name string) string { return "sides[" + itoa(i) + "]." + name }
		for _, f := range []struct{ name, v string }{{"source", side.Source}, {"panel", side.Panel}} {
			if f.v == "" {
				return &FieldError{Code: "required", Field: field(f.name), Detail: "the " + f.name + " has no name"}
			}
		}
		at := slices.IndexFunc(sources, func(v model.PowerSource) bool { return strings.EqualFold(v.Name, side.Source) })
		if at < 0 {
			id, err := b.s.CreatePowerSource(ctx, b.tx, &model.PowerSourceInput{Name: side.Source, Kind: side.SourceKind, Side: side.Side, RatedW: side.RatedW})
			if err != nil {
				return inSide(field, "source", err)
			}
			v, err := b.s.GetPowerSource(ctx, b.tx, id)
			if err != nil {
				return err
			}
			sources, at = append(sources, *v), len(sources)
			b.out.Sources = append(b.out.Sources, *v)
		}
		source := sources[at]
		at = slices.IndexFunc(panels, func(v model.PowerPanel) bool { return strings.EqualFold(v.Name, side.Panel) })
		if at < 0 {
			id, err := b.s.CreatePowerPanel(ctx, b.tx, &model.PowerPanelInput{RoomID: b.in.RoomID, SourceID: &source.ID, Name: side.Panel, Phases: 3})
			if err != nil {
				return inSide(field, "panel", err)
			}
			v, err := b.s.GetPowerPanel(ctx, b.tx, id)
			if err != nil {
				return err
			}
			panels, at = append(panels, *v), len(panels)
			b.out.Panels = append(b.out.Panels, *v)
		}
		panel := panels[at]
		// A panel that hangs on something else is another panel than the one that was meant.
		if panel.SourceID == nil || *panel.SourceID != source.ID {
			what := "nothing that is on record"
			if panel.SourceID != nil {
				what = panel.SourceName
			}
			return &FieldError{Code: "invalid", Field: field("panel"), Detail: fmt.Sprintf("the panel %s is there already and is fed by %s", panel.Name, what)}
		}
		if slices.Contains(b.panels, panel.ID) {
			return &FieldError{Code: "taken", Field: field("panel"), Detail: "two sides have the same panel"}
		}
		b.panels = append(b.panels, panel.ID)
	}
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
	for _, id := range b.panels {
		list, err := b.s.ListPowerCircuits(ctx, b.tx, id)
		if err != nil {
			return err
		}
		taken := map[string]bool{}
		for _, c := range list {
			taken[strings.ToLower(c.Name)] = true
		}
		b.circuits = append(b.circuits, taken)
	}
	b.names = map[string]bool{}
	rows, err := b.tx.QueryContext(ctx, "SELECT name FROM devices")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		b.names[strings.ToLower(name)] = true
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	b.pdus = map[int64][]rackPDU{}
	rows, err = b.tx.QueryContext(ctx, `SELECT d.rack_id, d.id, d.name, ifnull(pc.circuit_id, 0), ifnull(c.panel_id, 0), ifnull(s.side, '') FROM devices d
		JOIN racks r ON r.id = d.rack_id LEFT JOIN pdu_circuits pc ON pc.device_id = d.id LEFT JOIN power_circuits c ON c.id = pc.circuit_id
		LEFT JOIN power_panels p ON p.id = c.panel_id LEFT JOIN power_sources s ON s.id = p.source_id WHERE d.kind = 'pdu' AND r.room_id = ? ORDER BY d.name, d.id`, b.in.RoomID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var rack int64
		var p rackPDU
		if err := rows.Scan(&rack, &p.id, &p.name, &p.circuit, &p.panel, &p.side); err != nil {
			return err
		}
		b.pdus[rack] = append(b.pdus[rack], p)
	}
	return rows.Err()
}

// rack feeds one rack from the sides that do not feed it yet.
func (b *powerBuild) rack(ctx context.Context, r *model.Rack) error {
	row := model.PowerBuiltRack{RackID: r.ID, RackName: r.Name, Feeds: []model.PowerBuiltFeed{}}
	all := b.pdus[r.ID]
	var free []rackPDU
	fed := 0
	for _, p := range all {
		if p.circuit == 0 {
			free = append(free, p)
		} else {
			fed++
		}
	}
	for i := range b.in.Sides {
		side := &b.in.Sides[i]
		// A side that feeds the rack already stays, and so do as many feeds as were asked for, whatever they are called.
		on := slices.IndexFunc(all, func(p rackPDU) bool {
			return p.panel == b.panels[i] || p.circuit != 0 && side.Side != "" && strings.EqualFold(p.side, side.Side)
		})
		if on >= 0 {
			row.Feeds = append(row.Feeds, model.PowerBuiltFeed{Side: side.Side, PDU: &model.PowerRef{Level: "pdu", ID: all[on].id, Name: all[on].name}})
			continue
		}
		if fed >= len(b.in.Sides) {
			continue
		}
		feed, err := b.feed(ctx, r, i, &free)
		if err != nil {
			return err
		}
		row.Feeds = append(row.Feeds, *feed)
		fed++
	}
	b.out.Racks = append(b.out.Racks, row)
	return nil
}

// feed gives a rack a circuit of a side, and a PDU on it: one of the rack's that is plugged in nowhere, or a new one.
func (b *powerBuild) feed(ctx context.Context, r *model.Rack, i int, free *[]rackPDU) (*model.PowerBuiltFeed, error) {
	side := &b.in.Sides[i]
	// The circuit has the name of the rack that it goes to, as its label on the panel does.
	name := freeName(b.circuits[i], r.Name, 100)
	id, err := b.s.CreatePowerCircuit(ctx, b.tx, &model.PowerCircuitInput{PanelID: b.panels[i], Name: name, Volts: b.in.Volts, Amps: b.in.Amps, Phases: b.in.Phases})
	if err != nil {
		return nil, err
	}
	b.out.Circuits++
	feed := &model.PowerBuiltFeed{Side: side.Side, Circuit: &model.PowerRef{Level: "circuit", ID: id, Name: name}}
	at := b.mine(*free, i)
	if at >= 0 {
		p := (*free)[at]
		*free = slices.Delete(slices.Clone(*free), at, at+1)
		feed.PDU = &model.PowerRef{Level: "pdu", ID: p.id, Name: p.name}
		b.out.Plugged++
		return feed, b.s.SetPDUCircuit(ctx, b.tx, p.id, &id)
	}
	if b.in.NoPDUs {
		return feed, nil
	}
	end := "-PDU"
	if side.Side != "" {
		end += "-" + side.Side
	}
	d := model.DeviceInput{Name: freeName(b.names, cutTo(r.Name, 100-len([]rune(end)))+end, 100), Kind: "pdu", Status: r.Status, RackID: &r.ID, FullDepth: true, CollectEnabled: true,
		PDUVolts: &b.in.Volts, PDUAmps: &b.in.Amps, PDUPhases: b.in.Phases, PDUOutlets: b.in.Outlets}
	d.Face, d.SSHPort, d.BMCProtocol, d.BMCTLS = "rear", 22, "auto", "pin"
	// The first side at the left of the rack's rear and the second at its right; the others go where fewer are.
	if len(b.in.Sides) > 1 && i < 2 {
		d.StandSide = [2]string{"left", "right"}[i]
	}
	pdu, err := b.s.CreateDevice(ctx, b.tx, &d, false)
	if err != nil {
		return nil, err
	}
	b.out.PDUs++
	feed.PDU, feed.NewPDU = &model.PowerRef{Level: "pdu", ID: pdu, Name: d.Name}, true
	return feed, b.s.SetPDUCircuit(ctx, b.tx, pdu, &id)
}

// mine is which of the PDUs that are plugged in nowhere belongs to a side: the one whose name ends in the side's word, or
// else the first one whose name ends in no other side's. -1 is none of them.
func (b *powerBuild) mine(free []rackPDU, i int) int {
	last := func(name string) string {
		words := strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		if len(words) == 0 {
			return ""
		}
		return words[len(words)-1]
	}
	is := func(p rackPDU, side string) bool { return side != "" && strings.EqualFold(last(p.name), side) }
	if at := slices.IndexFunc(free, func(p rackPDU) bool { return is(p, b.in.Sides[i].Side) }); at >= 0 {
		return at
	}
	return slices.IndexFunc(free, func(p rackPDU) bool {
		return !slices.ContainsFunc(b.in.Sides, func(s model.PowerBuildSide) bool { return is(p, s.Side) })
	})
}

// freeName is a name that is not taken, counted on from the one that was wanted, and takes it.
func freeName(taken map[string]bool, name string, most int) string {
	try := name
	for n := 2; taken[strings.ToLower(try)]; n++ {
		end := "-" + itoa(n)
		try = cutTo(name, most-len(end)) + end
	}
	taken[strings.ToLower(try)] = true
	return try
}

// cutTo is the first n characters of a text.
func cutTo(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
