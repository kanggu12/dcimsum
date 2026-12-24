package store

// Patch panels whose ports come in pairs, and the way a cable takes through them: from a device's
// port over a cable to a panel, out of the port paired with the one it went in at, over the next
// cable, and on, until a device's port or whatever stops the way.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// panelWords are the ways people write the side of a panel's port, front first. The letter alone
// is how the ports are stored.
var panelWords = map[string]bool{"f": true, "front": true, "앞": true, "r": false, "rear": false, "back": false, "b": false, "뒤": false}

// panelPort reads a port of a patch panel whose ports are paired: F3 and R3, and also front 3,
// rear 3, back 3, f-3 and the Korean words. ok is false for anything else, a bare number among
// them: it does not say which of the two ports of the pair it is.
func panelPort(name string) (front bool, n int64, ok bool) {
	s := strings.ToLower(strings.TrimSpace(name))
	cut := strings.IndexFunc(s, func(r rune) bool { return r >= '0' && r <= '9' })
	if cut <= 0 {
		return false, 0, false
	}
	word := strings.TrimRight(strings.TrimSpace(s[:cut]), "-_ ")
	front, known := panelWords[word]
	if !known {
		return false, 0, false
	}
	n, err := strconv.ParseInt(s[cut:], 10, 64)
	if err != nil || n < 1 {
		return false, 0, false
	}
	return front, n, true
}

// panelPortName is a panel's port as it is stored: F3 at the front, R3 at the rear.
func panelPortName(front bool, n int64) string {
	if front {
		return "F" + strconv.FormatInt(n, 10)
	}
	return "R" + strconv.FormatInt(n, 10)
}

// cleanPanelPort is a port of a panel with pairs ports as it is stored, or why it is not one.
func cleanPanelPort(name string, pairs int64) (string, error) {
	front, n, ok := panelPort(name)
	if !ok || n > pairs {
		return "", fmt.Errorf("the ports of this patch panel are F1 to F%d at the front and R1 to R%d at the rear", pairs, pairs)
	}
	return panelPortName(front, n), nil
}

// matePort is the port wired to a panel's port inside it: R3 for F3, F3 for R3.
func matePort(name string, pairs int64) (string, bool) {
	front, n, ok := panelPort(name)
	if !ok || n > pairs {
		return "", false
	}
	return panelPortName(!front, n), true
}

// panelPorts lists every port of a panel with pairs ports, the front ones first.
func panelPorts(pairs int64) []string {
	out := make([]string, 0, 2*pairs)
	for _, front := range []bool{true, false} {
		for n := int64(1); n <= pairs; n++ {
			out = append(out, panelPortName(front, n))
		}
	}
	return out
}

// pairsOf is how many paired ports a device has: -1 for one that is no patch panel, 0 for a
// panel whose ports are not paired. A device that is not there is ErrNotFound.
func pairsOf(ctx context.Context, q querier, device int64) (int64, error) {
	var kind string
	var pairs sql.NullInt64
	if err := q.QueryRowContext(ctx, "SELECT kind, panel_ports FROM devices WHERE id = ?", device).Scan(&kind, &pairs); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, err
	}
	if kind != "patch_panel" {
		return -1, nil
	}
	return pairs.Int64, nil
}

// checkPanel refuses paired ports on what is not a patch panel: a server has no front and rear
// ports wired to each other.
func checkPanel(in *model.DeviceInput) error {
	if in.PanelPorts != nil && in.Kind != "patch_panel" {
		return &FieldError{Code: "invalid", Field: "panel_ports", Detail: "only a patch panel has paired ports"}
	}
	return nil
}

// panelCables holds the cables of a device that is about to be written against the ports it will
// have: with paired ports, each cable must be in one of them, and its port is then stored in the
// one form (front 3 becomes F3). It gives the devices at the ends of every way through the panel,
// before the write, whose drift is worked out again once it is done: their far ends may change.
func panelCables(ctx context.Context, tx *sql.Tx, id int64, in *model.DeviceInput) ([]int64, error) {
	pairs, err := pairsOf(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	var next int64 = -1
	if in.Kind == "patch_panel" {
		next = 0
		if in.PanelPorts != nil {
			next = *in.PanelPorts
		}
	}
	if pairs == next {
		return nil, nil
	}
	ends, err := waysThrough(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if next <= 0 {
		return ends, nil
	}
	type at struct {
		cable      int64
		side, port string
	}
	var all []at
	rows, err := tx.QueryContext(ctx, "SELECT cable_id, side, port FROM cable_ends WHERE device_id = ? ORDER BY cable_id, side", id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var a at
		if err := rows.Scan(&a.cable, &a.side, &a.port); err != nil {
			rows.Close()
			return nil, err
		}
		all = append(all, a)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	// Every cable is checked before any is renamed, so that a refusal leaves all as they were;
	// the transaction would undo it anyway, but the error names the first cable in the way.
	clean := make([]string, len(all))
	taken := map[string]int64{}
	for i, a := range all {
		name, err := cleanPanelPort(a.port, next)
		if err == nil {
			// Two cables in front 3 and F3 were two ports before, and are one now.
			if other, ok := taken[name]; ok && other != a.cable {
				err = fmt.Errorf("two cables would be in port %s", name)
			}
			taken[name] = a.cable
		}
		if err != nil {
			// By the ends that the person sees: the other one can be at a device of others.
			var names string
			if err := (seen{tx}).QueryRowContext(ctx, "SELECT coalesce(group_concat(d.name || ' ' || e.port, ' - ' ORDER BY e.side), '') FROM cable_ends e JOIN devices d ON d.id = e.device_id WHERE e.cable_id = ?", a.cable).Scan(&names); err != nil {
				return nil, err
			}
			return nil, &FieldError{Code: "invalid", Field: "panel_ports", Detail: fmt.Sprintf("a cable is in port %s: %v", a.port, err),
				Blockers: []Ref{{Entity: "cable", ID: a.cable, Name: names}}}
		}
		clean[i] = name
	}
	for i, a := range all {
		if clean[i] == a.port {
			continue
		}
		if _, err := tx.ExecContext(ctx, "UPDATE cable_ends SET port = ? WHERE cable_id = ? AND side = ?", clean[i], a.cable, a.side); err != nil {
			return nil, err
		}
	}
	return ends, nil
}

// panelChanged works out again the drift of the devices at the ends of the ways through a panel,
// those of before its write and those of after it.
func panelChanged(ctx context.Context, tx *sql.Tx, id int64, before []int64) error {
	if before == nil {
		return nil
	}
	after, err := waysThrough(ctx, tx, id)
	if err != nil {
		return err
	}
	return recomputeFor(ctx, tx, append(before, after...)...)
}

// waysThrough are the devices at the two ends of every way over a cable of a device that goes
// through a patch panel. A cable between two devices that are no panels is its own way, and its
// ends are the cable's peers, which are not walked: a delete of thousands of devices would.
func waysThrough(ctx context.Context, q querier, device int64) ([]int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT e.cable_id FROM cable_ends e JOIN devices me ON me.id = e.device_id
		LEFT JOIN cable_ends o ON o.cable_id = e.cable_id AND o.side <> e.side LEFT JOIN devices od ON od.id = o.device_id
		WHERE e.device_id = ? AND (me.kind = 'patch_panel' OR od.kind = 'patch_panel')`, device)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	out := []int64{}
	for _, id := range ids {
		ends, err := tracedEnds(ctx, q, id)
		if err != nil {
			return nil, err
		}
		out = append(out, ends...)
	}
	return out, nil
}

// tracedEnds are the devices at the two ends of the way a cable is part of: where a panel is
// between them, what each of them sees is held against the other one.
func tracedEnds(ctx context.Context, q querier, cable int64) ([]int64, error) {
	t, err := traceCable(ctx, q, cable)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []int64
	if first := t.Hops[0].From; first != nil {
		out = append(out, first.DeviceID)
	}
	if last := t.Hops[len(t.Hops)-1].To; last != nil {
		out = append(out, last.DeviceID)
	}
	return out, nil
}

// tracer walks the ways, with what it has read of the devices kept for the walk.
type tracer struct {
	ctx   context.Context
	q     querier
	pairs map[int64]int64
	seen  map[int64]bool
}

func newTracer(ctx context.Context, q querier) *tracer {
	return &tracer{ctx: ctx, q: q, pairs: map[int64]int64{}, seen: map[int64]bool{}}
}

// pairsOf is pairsOf, read once a device for a walk.
func (t *tracer) pairsOf(device int64) (int64, error) {
	if n, ok := t.pairs[device]; ok {
		return n, nil
	}
	n, err := pairsOf(t.ctx, t.q, device)
	if err != nil {
		return 0, err
	}
	t.pairs[device] = n
	return n, nil
}

// cableAt is the cable in a port of a panel with paired ports, nil when there is none. The ports
// of such a panel are stored in one form, so the name is matched as it is.
func (t *tracer) cableAt(device int64, port string) (*model.Cable, error) {
	var id int64
	err := t.q.QueryRowContext(t.ctx, "SELECT cable_id FROM cable_ends WHERE device_id = ? AND port = ?", device, port).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return cableByID(t.ctx, t.q, id)
}

// follow goes on from the end of a cable: when it is a port of a panel with paired ports, through
// the panel to the cable in the other port of the pair, and on from that cable's far end. It
// gives the cables it went over, each from its end at the panel, and why it stopped.
func (t *tracer) follow(at model.CableEnd) ([]model.TraceHop, string, error) {
	var hops []model.TraceHop
	for {
		pairs, err := t.pairsOf(at.DeviceID)
		if err != nil {
			return nil, "", err
		}
		if pairs < 0 {
			return hops, model.TraceDevice, nil
		}
		mate, ok := matePort(at.Port, pairs)
		if !ok {
			return hops, model.TraceUnpaired, nil
		}
		c, err := t.cableAt(at.DeviceID, mate)
		if err != nil {
			return nil, "", err
		}
		if c == nil {
			return hops, model.TraceLoose, nil
		}
		if t.seen[c.ID] {
			return hops, model.TraceLoop, nil
		}
		t.seen[c.ID] = true
		// The end at the panel is the near one, whichever end the cable was written with; a
		// cable from one port of the panel to another has its own end at the mate.
		near, far := c.A, c.B
		if near.DeviceID != at.DeviceID || !strings.EqualFold(near.Port, mate) {
			near, far = *c.B, &c.A
		}
		hops = append(hops, model.TraceHop{Cable: traced(c), From: &near, To: far})
		if far == nil {
			return hops, model.TraceOpen, nil
		}
		at = *far
	}
}

// traced is what a way says of a cable.
func traced(c *model.Cable) model.TracedCable {
	return model.TracedCable{ID: c.ID, Kind: c.Kind, Status: c.Status, Label: c.Label, Color: c.Color, LengthM: c.LengthM, Elsewhere: c.Elsewhere}
}

// TraceCable is the whole way a cable is part of, from one end to the other: the cable itself,
// and on each side of it the cables beyond the patch panels it is plugged into. The way starts at
// the cable's first end.
func (s *Store) TraceCable(ctx context.Context, q querier, id int64) (*model.Trace, error) {
	return traceCable(ctx, q, id)
}

// traceCable is TraceCable, also for what is no method of the store.
func traceCable(ctx context.Context, q querier, id int64) (*model.Trace, error) {
	c, err := cableByID(ctx, q, id)
	if err != nil {
		return nil, err
	}
	t := newTracer(ctx, q)
	t.seen[c.ID] = true
	back, start, err := t.follow(c.A)
	if err != nil {
		return nil, err
	}
	fwd, end := []model.TraceHop(nil), model.TraceOpen
	if c.B != nil {
		if fwd, end, err = t.follow(*c.B); err != nil {
			return nil, err
		}
	}
	a := c.A
	out := &model.Trace{Start: start, End: end, Hops: make([]model.TraceHop, 0, len(back)+1+len(fwd))}
	// What lies behind the first end, walked from the cable outward, is read the other way.
	for i := len(back) - 1; i >= 0; i-- {
		out.Hops = append(out.Hops, model.TraceHop{Cable: back[i].Cable, From: back[i].To, To: back[i].From})
	}
	out.Hops = append(out.Hops, model.TraceHop{Cable: traced(c), From: &a, To: c.B})
	out.Hops = append(out.Hops, fwd...)
	// A way open at its start is turned round, so that the end not on record comes last, as on a
	// single cable.
	if start == model.TraceOpen && end != model.TraceOpen {
		reverse(out)
	}
	out.LengthM = lengthOf(out.Hops)
	return out, nil
}

// reverse turns a way round.
func reverse(t *model.Trace) {
	h := t.Hops
	for i, j := 0, len(h)-1; i < j; i, j = i+1, j-1 {
		h[i], h[j] = h[j], h[i]
	}
	for i := range h {
		h[i].From, h[i].To = h[i].To, h[i].From
	}
	t.Start, t.End = t.End, t.Start
}

// lengthOf is the cables' lengths added up, nil when one of them has none.
func lengthOf(hops []model.TraceHop) *float64 {
	var sum float64
	for _, h := range hops {
		if h.Cable.LengthM == nil {
			return nil
		}
		sum += *h.Cable.LengthM
	}
	// Tenths of a meter added up are a hair off what they come to on paper.
	sum = float64(int64(sum*1000+0.5)) / 1000
	return &sum
}

// TraceFrom is the way from a port of a device: the way of the cable in it, started at that port.
// For a port of a panel with paired ports and no cable, it is the way from the other port of the
// pair, started at the panel. A port with neither is ErrNotFound.
func (s *Store) TraceFrom(ctx context.Context, q querier, device int64, port string) (*model.Trace, error) {
	pairs, err := pairsOf(ctx, q, device)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(port)
	if pairs > 0 {
		if clean, err := cleanPanelPort(name, pairs); err == nil {
			name = clean
		}
	}
	id, at, err := cableIn(ctx, q, device, name)
	if err != nil {
		return nil, err
	}
	if id == 0 && pairs > 0 {
		if mate, ok := matePort(name, pairs); ok {
			if id, at, err = cableIn(ctx, q, device, mate); err != nil {
				return nil, err
			}
		}
	}
	if id == 0 {
		return nil, ErrNotFound
	}
	t, err := traceCable(ctx, q, id)
	if err != nil {
		return nil, err
	}
	// The way starts at the device: turned round when it is at its far end.
	if last := t.Hops[len(t.Hops)-1].To; last != nil && last.DeviceID == device && strings.EqualFold(last.Port, at) {
		reverse(t)
	}
	return t, nil
}

// cableIn is the cable in a port of a device, however the port's name is written, and the name
// the port is on record by; 0 when there is none.
func cableIn(ctx context.Context, q querier, device int64, port string) (int64, string, error) {
	var kind string
	if err := q.QueryRowContext(ctx, "SELECT kind FROM devices WHERE id = ?", device).Scan(&kind); err != nil {
		return 0, "", err
	}
	rows, err := q.QueryContext(ctx, "SELECT cable_id, port FROM cable_ends WHERE device_id = ? ORDER BY cable_id", device)
	if err != nil {
		return 0, "", err
	}
	want := portKey(kind, port)
	var id int64
	var at string
	for rows.Next() {
		var c int64
		var name string
		if err := rows.Scan(&c, &name); err != nil {
			rows.Close()
			return 0, "", err
		}
		if id == 0 && portKey(kind, name) == want {
			id, at = c, name
		}
	}
	return id, at, closeRows(rows)
}

// farEnd is where a cable comes out beyond the patch panels it goes through, seen from one of its
// ends: the device's port the way ends at. It is nil when the cable's other end is no panel with
// paired ports, and when the way stops anywhere but at a device.
func farEnd(ctx context.Context, q querier, cable, device int64, port string) (*model.CableEnd, error) {
	t, err := traceCable(ctx, q, cable)
	if err != nil {
		return nil, err
	}
	if len(t.Hops) < 2 {
		return nil, nil
	}
	first, last := t.Hops[0].From, t.Hops[len(t.Hops)-1].To
	at := func(e *model.CableEnd) bool {
		return e != nil && e.DeviceID == device && strings.EqualFold(e.Port, port)
	}
	switch {
	case at(first) && t.End == model.TraceDevice:
		return last, nil
	case at(last) && t.Start == model.TraceDevice:
		return first, nil
	}
	return nil, nil
}
