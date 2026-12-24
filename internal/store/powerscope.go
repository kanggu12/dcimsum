package store

import (
	"context"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The chain of power for a person who sees a part of the places. What fails and what is carried then is worked out with
// all there is, as a UPS feeds more rooms than one. Of that they are told what is about their own: the parts they see,
// and what a part carries where all that hangs on it is theirs to see. Of the others they are told that there is one.

// powerSight is what a person sees of a plan. The zero one is of somebody who sees everything.
type powerSight struct {
	narrow bool
	parts  map[*powerPart]bool
	users  map[int64]bool
	// alone are the parts with nothing below them that the person does not see.
	alone map[*powerPart]bool
}

// partTables are where the parts of each level are.
var partTables = map[string]string{"source": "power_sources", "panel": "power_panels", "circuit": "power_circuits", "pdu": "devices"}

// sightOf finds what the person of a context sees of a plan that was read with everything.
func sightOf(ctx context.Context, q querier, pl *powerPlan) (*powerSight, error) {
	if a := AccessOf(ctx); a == nil || !a.Narrow() {
		return &powerSight{}, nil
	}
	v := &powerSight{narrow: true, parts: map[*powerPart]bool{}, alone: map[*powerPart]bool{}}
	there := map[string]map[int64]bool{}
	for level, table := range partTables {
		list, err := ids(ctx, q, "SELECT id FROM "+table)
		if err != nil {
			return nil, err
		}
		there[level] = make(map[int64]bool, len(list))
		for _, id := range list {
			there[level][id] = true
		}
	}
	v.users = there["pdu"]
	for _, p := range pl.parts {
		v.parts[p] = there[p.level][p.id]
	}
	fed := map[*powerPart]bool{}
	for p, users := range pl.through {
		for _, u := range users {
			// One without an id is made up, for what is still to come.
			fed[p] = fed[p] || u.id != 0 && !v.users[u.id]
		}
	}
	var alone func(p *powerPart) bool
	alone = func(p *powerPart) bool {
		// The UPS or the PDU itself may stand where the person sees nothing: what hangs on it is what counts.
		ok := v.parts[p] && !fed[p]
		for _, k := range p.kids {
			if !alone(k) {
				ok = false
			}
		}
		v.alone[p] = ok
		return ok
	}
	for _, p := range pl.parts {
		if p.parent == nil {
			alone(p)
		}
	}
	return v, nil
}

// sees is whether the person sees a part, by name at least.
func (v *powerSight) sees(p *powerPart) bool { return !v.narrow || v.parts[p] }

// user is whether the person sees a device.
func (v *powerSight) user(u *powerUser) bool { return !v.narrow || v.users[u.id] }

// load is whether the person is told what a part carries: what a PDU of theirs measures, and what is added up when all of
// it is of what they see.
func (v *powerSight) load(p *powerPart) bool {
	return !v.narrow || v.alone[p] || v.parts[p] && p.level == "pdu" && p.measured
}

// moves is whether the person is told what a part would carry when another fails.
func (v *powerSight) moves(p *powerPart) bool { return !v.narrow || v.alone[p] }

// ref names a part; one that the person does not see by its level alone.
func (v *powerSight) ref(p *powerPart) *model.PowerRef {
	if p != nil && !v.sees(p) {
		return &model.PowerRef{Level: p.level}
	}
	return p.ref()
}

// name is the name of a part, empty for one that the person does not see.
func (v *powerSight) name(p *powerPart) string {
	if !v.sees(p) {
		return ""
	}
	return p.name
}

// node is a part as the API gives it to the person.
func (v *powerSight) node(pl *powerPlan, p *powerPart) model.PowerNode {
	n := p.node()
	if !v.narrow {
		return n
	}
	if p.parent != nil && !v.sees(p.parent) {
		n.ParentID = nil
	}
	n.Devices, n.Read = 0, 0
	for _, u := range pl.through[p] {
		if v.user(u) {
			n.Devices++
			if u.watts != nil {
				n.Read++
			}
		}
	}
	n.Partial = !v.alone[p]
	if !v.load(p) {
		n.LoadW, n.Known, n.Measured = 0, false, false
		if p.level == "source" {
			n.RatedW = nil
		}
	}
	if !v.moves(p) {
		n.WorstW, n.WorstIf = nil, nil
	} else if n.WorstIf != nil {
		n.WorstIf = v.ref(p.worstIf)
	}
	return n
}
