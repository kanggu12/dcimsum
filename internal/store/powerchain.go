package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The chain of power above the PDUs, as people record it: sources, the panels they feed, the
// circuits of each panel, and which circuit each PDU is plugged into. What follows from it (what
// each part carries, and what goes dark when one fails) is in powerplan.go.

// pduKinds are the kinds of device that can be plugged into a circuit and feed devices from their
// outlets: a PDU, and a UPS of a rack with outlets of its own.
var pduKinds = []string{"pdu", "ups"}

// Sources

// ListPowerSources lists every source by name, with the name of its device and how many panels it
// feeds.
func (s *Store) ListPowerSources(ctx context.Context, q querier) ([]model.PowerSource, error) {
	out, err := queryAll[model.PowerSource](ctx, q, selectFrom[model.PowerSource]("power_sources")+" ORDER BY name, id")
	if err != nil {
		return nil, err
	}
	return out, fillSources(ctx, q, out)
}

// GetPowerSource is one source.
func (s *Store) GetPowerSource(ctx context.Context, q querier, id int64) (*model.PowerSource, error) {
	v, err := queryOne[model.PowerSource](ctx, q, selectFrom[model.PowerSource]("power_sources")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	one := []model.PowerSource{*v}
	err = fillSources(ctx, q, one)
	return &one[0], err
}

// fillSources adds the names of the devices and the counts of panels.
func fillSources(ctx context.Context, q querier, list []model.PowerSource) error {
	if len(list) == 0 {
		return nil
	}
	names, err := namesBy(ctx, q, "SELECT id, name FROM devices WHERE id IN (SELECT device_id FROM power_sources)")
	if err != nil {
		return err
	}
	counts, err := countBy(ctx, q, "SELECT source_id, count(*) FROM power_panels WHERE source_id IS NOT NULL GROUP BY source_id")
	if err != nil {
		return err
	}
	for i := range list {
		if d := list[i].DeviceID; d != nil {
			list[i].DeviceName = names[*d]
		}
		list[i].Panels = counts[list[i].ID]
	}
	return nil
}

// tidySource takes the spaces off the side, which is shown as a word of its own.
func tidySource(ctx context.Context, tx *sql.Tx, in *model.PowerSourceInput) error {
	in.Side = strings.TrimSpace(in.Side)
	return mustExist(ctx, tx, "devices", in.DeviceID, "device_id")
}

// CreatePowerSource adds a source.
func (s *Store) CreatePowerSource(ctx context.Context, tx *sql.Tx, in *model.PowerSourceInput) (int64, error) {
	if err := tidySource(ctx, tx, in); err != nil {
		return 0, err
	}
	return insertRow(ctx, tx, "power_sources", in)
}

// UpdatePowerSource replaces a source if it is still at version.
func (s *Store) UpdatePowerSource(ctx context.Context, tx *sql.Tx, id, version int64, in *model.PowerSourceInput) error {
	if err := tidySource(ctx, tx, in); err != nil {
		return err
	}
	return updateRow(ctx, tx, "power_sources", id, version, in, func() (any, error) { return s.GetPowerSource(ctx, seen{tx}, id) })
}

// DeletePowerSource deletes a source. The panels it fed stay, fed by nothing that is recorded: a
// panel is still where it is, and what it feeds has not changed.
func (s *Store) DeletePowerSource(ctx context.Context, tx *sql.Tx, id, version int64) error {
	return deleteRow(ctx, tx, "power_sources", id, version, func() (any, error) { return s.GetPowerSource(ctx, seen{tx}, id) })
}

// Panels

// ListPowerPanels lists the panels, of one room when roomID is not 0, by room and name.
func (s *Store) ListPowerPanels(ctx context.Context, q querier, roomID int64) ([]model.PowerPanel, error) {
	query, args := selectFrom[model.PowerPanel]("power_panels"), []any{}
	if roomID != 0 {
		query, args = query+" WHERE room_id = ?", append(args, roomID)
	}
	out, err := queryAll[model.PowerPanel](ctx, q, query+" ORDER BY room_id, name, id", args...)
	if err != nil {
		return nil, err
	}
	return out, fillPanels(ctx, q, out)
}

// GetPowerPanel is one panel.
func (s *Store) GetPowerPanel(ctx context.Context, q querier, id int64) (*model.PowerPanel, error) {
	v, err := queryOne[model.PowerPanel](ctx, q, selectFrom[model.PowerPanel]("power_panels")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	one := []model.PowerPanel{*v}
	err = fillPanels(ctx, q, one)
	return &one[0], err
}

// fillPanels adds the names of the rooms and sources, and the counts of circuits.
func fillPanels(ctx context.Context, q querier, list []model.PowerPanel) error {
	if len(list) == 0 {
		return nil
	}
	rooms, err := namesBy(ctx, q, "SELECT id, name FROM rooms")
	if err != nil {
		return err
	}
	sources, err := namesBy(ctx, q, "SELECT id, name FROM power_sources")
	if err != nil {
		return err
	}
	counts, err := countBy(ctx, q, "SELECT panel_id, count(*) FROM power_circuits GROUP BY panel_id")
	if err != nil {
		return err
	}
	for i := range list {
		list[i].RoomName = rooms[list[i].RoomID]
		if p := list[i].SourceID; p != nil {
			list[i].SourceName = sources[*p]
		}
		list[i].Circuits = counts[list[i].ID]
	}
	return nil
}

// checkPowerPanel says which of the rows a panel points at are not there.
func checkPowerPanel(ctx context.Context, tx *sql.Tx, in *model.PowerPanelInput) error {
	if err := mustExist(ctx, tx, "rooms", &in.RoomID, "room_id"); err != nil {
		return err
	}
	return mustExist(ctx, tx, "power_sources", in.SourceID, "source_id")
}

// CreatePowerPanel adds a panel.
func (s *Store) CreatePowerPanel(ctx context.Context, tx *sql.Tx, in *model.PowerPanelInput) (int64, error) {
	if err := checkPowerPanel(ctx, tx, in); err != nil {
		return 0, err
	}
	return insertRow(ctx, tx, "power_panels", in)
}

// UpdatePowerPanel replaces a panel if it is still at version.
func (s *Store) UpdatePowerPanel(ctx context.Context, tx *sql.Tx, id, version int64, in *model.PowerPanelInput) error {
	if err := checkPowerPanel(ctx, tx, in); err != nil {
		return err
	}
	return updateRow(ctx, tx, "power_panels", id, version, in, func() (any, error) { return s.GetPowerPanel(ctx, seen{tx}, id) })
}

// DeletePowerPanel deletes a panel with its circuits. The PDUs that were plugged into them stay,
// on no circuit.
func (s *Store) DeletePowerPanel(ctx context.Context, tx *sql.Tx, id, version int64) error {
	return deleteRow(ctx, tx, "power_panels", id, version, func() (any, error) { return s.GetPowerPanel(ctx, seen{tx}, id) })
}

// Circuits

// circuitQuery selects circuits; the names and PDUs are filled in by fillCircuits.
var circuitQuery = selectFrom[model.PowerCircuit]("power_circuits")

// ListPowerCircuits lists the circuits, of one panel when panelID is not 0, by panel and in the
// order of their names as people count them.
func (s *Store) ListPowerCircuits(ctx context.Context, q querier, panelID int64) ([]model.PowerCircuit, error) {
	query, args := circuitQuery, []any{}
	if panelID != 0 {
		query, args = query+" WHERE panel_id = ?", append(args, panelID)
	}
	out, err := queryAll[model.PowerCircuit](ctx, q, query+" ORDER BY panel_id, id", args...)
	if err != nil {
		return nil, err
	}
	sortNatural(out, func(c model.PowerCircuit) (int64, string) { return c.PanelID, c.Name })
	return out, fillCircuits(ctx, q, out)
}

// GetPowerCircuit is one circuit.
func (s *Store) GetPowerCircuit(ctx context.Context, q querier, id int64) (*model.PowerCircuit, error) {
	v, err := queryOne[model.PowerCircuit](ctx, q, circuitQuery+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	one := []model.PowerCircuit{*v}
	err = fillCircuits(ctx, q, one)
	return &one[0], err
}

// sortNatural puts a list in the order of a group and then of a name as people count, so that
// circuit 2 comes before circuit 10.
func sortNatural[T any](list []T, key func(T) (int64, string)) {
	slices.SortStableFunc(list, func(a, b T) int {
		ga, na := key(a)
		gb, nb := key(b)
		switch {
		case ga != gb:
			return cmp.Compare(ga, gb)
		case model.NaturalLess(na, nb):
			return -1
		case model.NaturalLess(nb, na):
			return 1
		}
		return 0
	})
}

// fillCircuits adds the names of the panels and sources, and the PDUs plugged in.
func fillCircuits(ctx context.Context, q querier, list []model.PowerCircuit) error {
	if len(list) == 0 {
		return nil
	}
	type panel struct {
		ID       int64          `db:"id"`
		Name     string         `db:"name"`
		RoomID   int64          `db:"room_id"`
		SourceID *int64         `db:"source_id"`
		Source   sql.NullString `db:"source"`
	}
	panels, err := queryAll[panel](ctx, q, "SELECT p.id, p.name, p.room_id, p.source_id, s.name AS source FROM power_panels p LEFT JOIN power_sources s ON s.id = p.source_id")
	if err != nil {
		return err
	}
	of := map[int64]panel{}
	for _, p := range panels {
		of[p.ID] = p
	}
	type plug struct {
		Circuit int64  `db:"circuit_id"`
		ID      int64  `db:"device_id"`
		Name    string `db:"name"`
	}
	plugs, err := queryAll[plug](ctx, q, "SELECT l.circuit_id, l.device_id, d.name FROM pdu_circuits l JOIN devices d ON d.id = l.device_id ORDER BY d.name")
	if err != nil {
		return err
	}
	pdus := map[int64][]model.PowerRef{}
	for _, p := range plugs {
		pdus[p.Circuit] = append(pdus[p.Circuit], model.PowerRef{Level: "pdu", ID: p.ID, Name: p.Name})
	}
	others := map[int64]int64{}
	if a := AccessOf(ctx); a != nil && a.Narrow() {
		// A circuit that a PDU elsewhere is on is not free.
		if others, err = countBy(Everything(ctx), q, "SELECT circuit_id, count(*) FROM pdu_circuits GROUP BY circuit_id"); err != nil {
			return err
		}
	}
	for i := range list {
		c := &list[i]
		c.Others = max(0, others[c.ID]-int64(len(pdus[c.ID])))
		p := of[c.PanelID]
		c.PanelName, c.RoomID, c.SourceID, c.SourceName = p.Name, p.RoomID, p.SourceID, p.Source.String
		c.PDUs = pdus[c.ID]
		if c.PDUs == nil {
			c.PDUs = []model.PowerRef{}
		}
	}
	return nil
}

// CreatePowerCircuit adds a circuit to a panel.
func (s *Store) CreatePowerCircuit(ctx context.Context, tx *sql.Tx, in *model.PowerCircuitInput) (int64, error) {
	if err := mustExist(ctx, tx, "power_panels", &in.PanelID, "panel_id"); err != nil {
		return 0, err
	}
	in.Breaker = strings.TrimSpace(in.Breaker)
	return insertRow(ctx, tx, "power_circuits", in)
}

// CircuitShape is what circuits added together have in common, 0 for what is left out.
type CircuitShape struct {
	Volts, Amps, Phases int64
	Description         string
}

// phaseVolts is the voltage between a phase and neutral of the three-phase systems that have a name
// for it: what a circuit of one phase has on a panel of three.
var phaseVolts = map[int64]int64{380: 220, 400: 230, 415: 240}

// AddCircuits adds circuits to a panel, all of them or none: a name each, and a breaker each when
// breakers is given. What the shape leaves out is as the panel's last circuit has it, and the voltage
// of the first ones, and of those of other phases than the last, that of the panel. A name that is taken is said with its place in the list.
func (s *Store) AddCircuits(ctx context.Context, tx *sql.Tx, panelID int64, names, breakers []string, shape CircuitShape) ([]int64, error) {
	panel, err := s.GetPowerPanel(ctx, tx, panelID)
	if err != nil {
		return nil, err
	}
	if len(breakers) > 0 && len(breakers) != len(names) {
		return nil, &FieldError{Code: "invalid", Field: "breakers", Detail: fmt.Sprintf("%d breakers for %d circuits: give one for each name, or none", len(breakers), len(names))}
	}
	var last model.PowerCircuitInput
	err = tx.QueryRowContext(ctx, "SELECT volts, amps, phases FROM power_circuits WHERE panel_id = ? ORDER BY id DESC LIMIT 1", panelID).Scan(&last.Volts, &last.Amps, &last.Phases)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if shape.Phases != 0 && shape.Phases != last.Phases {
		// The voltage of one phase is not that of three.
		last.Volts = 0
	}
	in := model.PowerCircuitInput{PanelID: panelID, Volts: cmp.Or(shape.Volts, last.Volts), Amps: cmp.Or(shape.Amps, last.Amps), Phases: cmp.Or(shape.Phases, last.Phases, 1), Description: shape.Description}
	if in.Volts == 0 && panel.Volts != nil {
		in.Volts = *panel.Volts
		if v, ok := phaseVolts[in.Volts]; ok && in.Phases == 1 && panel.Phases == 3 {
			in.Volts = v
		}
	}
	for _, f := range []struct {
		name string
		v    int64
	}{{"volts", in.Volts}, {"amps", in.Amps}} {
		if f.v == 0 {
			return nil, &FieldError{Code: "required", Field: f.name, Detail: "the panel has nothing to take the " + f.name + " from: say it"}
		}
	}
	ids := make([]int64, len(names))
	for i, name := range names {
		one := in
		one.Name = name
		if len(breakers) > 0 {
			one.Breaker = breakers[i]
		}
		if ids[i], err = s.CreatePowerCircuit(ctx, tx, &one); err != nil {
			return nil, inName(i, err)
		}
	}
	return ids, nil
}

// UpdatePowerCircuit replaces a circuit if it is still at version. The PDUs plugged in stay.
func (s *Store) UpdatePowerCircuit(ctx context.Context, tx *sql.Tx, id, version int64, in *model.PowerCircuitInput) error {
	if err := mustExist(ctx, tx, "power_panels", &in.PanelID, "panel_id"); err != nil {
		return err
	}
	in.Breaker = strings.TrimSpace(in.Breaker)
	return updateRow(ctx, tx, "power_circuits", id, version, in, func() (any, error) { return s.GetPowerCircuit(ctx, seen{tx}, id) })
}

// DeletePowerCircuit deletes a circuit. The PDUs that were plugged into it stay, on no circuit.
func (s *Store) DeletePowerCircuit(ctx context.Context, tx *sql.Tx, id, version int64) error {
	return deleteRow(ctx, tx, "power_circuits", id, version, func() (any, error) { return s.GetPowerCircuit(ctx, seen{tx}, id) })
}

// PDUs on circuits

// PDUCircuit is the circuit a PDU is plugged into, nil for none.
func (s *Store) PDUCircuit(ctx context.Context, q querier, deviceID int64) (*int64, error) {
	var id int64
	err := q.QueryRowContext(ctx, "SELECT circuit_id FROM pdu_circuits WHERE device_id = ?", deviceID).Scan(&id)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// SetPDUCircuit plugs a PDU into a circuit, out of the one it was in, or out of every one when
// circuitID is nil. Only a PDU, or a UPS with outlets, is plugged in: the cords of the other
// devices are the cables to the outlets.
func (s *Store) SetPDUCircuit(ctx context.Context, tx *sql.Tx, deviceID int64, circuitID *int64) error {
	if err := mayChange(ctx, tx, "devices", deviceID); err != nil {
		return err
	}
	var kind string
	err := tx.QueryRowContext(ctx, "SELECT kind FROM devices WHERE id = ?", deviceID).Scan(&kind)
	if err == sql.ErrNoRows {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	// Out of a circuit as into one: it takes the role where the panel hangs, as a cable takes it at both ends.
	was, err := s.PDUCircuit(ctx, tx, deviceID)
	if err != nil {
		return err
	}
	if was != nil && !sameID(was, circuitID) {
		err := mayChange(ctx, tx, "power_circuits", *was)
		if errors.Is(err, ErrNotFound) {
			err = &PlaceError{Detail: refusedFor("power_circuits")}
		}
		if err != nil {
			return err
		}
	}
	if circuitID == nil {
		_, err = tx.ExecContext(ctx, "DELETE FROM pdu_circuits WHERE device_id = ?", deviceID)
		return err
	}
	if !slices.Contains(pduKinds, kind) {
		return &FieldError{Code: "invalid", Field: "circuit_id", Detail: "only a PDU or a UPS is plugged into a circuit; a " + kind + " is plugged into the outlets of one"}
	}
	if err := mustExist(ctx, tx, "power_circuits", circuitID, "circuit_id"); err != nil {
		return err
	}
	if err := mayChange(ctx, tx, "power_circuits", *circuitID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO pdu_circuits (device_id, circuit_id) VALUES (?, ?)
		ON CONFLICT (device_id) DO UPDATE SET circuit_id = excluded.circuit_id`, deviceID, *circuitID)
	return err
}

// ratedOf is what a rating of volts, amps and phases gives in watts, nil without volts or amps.
// With three phases the voltage is between two of them, and the power the square root of 3 times
// theirs.
func ratedOf(volts, amps *int64, phases int64) *float64 {
	if volts == nil || amps == nil {
		return nil
	}
	w := float64(*volts) * float64(*amps)
	if phases == 3 {
		w *= math.Sqrt(3)
	}
	w = math.Round(w)
	return &w
}
