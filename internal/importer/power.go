package importer

import (
	"context"
	"errors"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// The chain of power in a file: the sources, the panels they feed, and the circuits of the panels
// with the PDUs plugged into each. They come after the devices, as a source may be a UPS that is
// a device, and a circuit names the PDUs on it.

// PowerSource is a UPS or a feed from the utility.
type PowerSource struct {
	Name        string `json:"name"`
	Kind        string `json:"kind,omitempty" doc:"ups or utility; ups when left out."`
	Side        string `json:"side,omitempty" doc:"The word the room uses for this way of power, such as A."`
	RatedW      *int64 `json:"rated_w,omitempty" doc:"What it can give, in watts."`
	Device      string `json:"device,omitempty" doc:"The UPS as a device of the file or of the installation, by its name."`
	Description string `json:"description,omitempty"`
}

// PowerPanel is a distribution panel in a room.
type PowerPanel struct {
	// Site and Room may be left out when there is only one.
	Site        string `json:"site,omitempty"`
	Room        string `json:"room,omitempty"`
	Name        string `json:"name"`
	Source      string `json:"source,omitempty" doc:"What feeds it, by the source's name."`
	Volts       *int64 `json:"volts,omitempty"`
	Amps        *int64 `json:"amps,omitempty" doc:"What its main breaker allows."`
	Phases      int64  `json:"phases,omitempty" doc:"1 or 3; 3 when left out."`
	Description string `json:"description,omitempty"`
}

// PowerCircuit is a circuit of a panel, with the PDUs plugged into it.
type PowerCircuit struct {
	// Site and Room are those of its panel, and may be left out when there is only one room.
	Site        string   `json:"site,omitempty"`
	Room        string   `json:"room,omitempty"`
	Panel       string   `json:"panel"`
	Name        string   `json:"name"`
	Breaker     string   `json:"breaker,omitempty"`
	Volts       int64    `json:"volts"`
	Amps        int64    `json:"amps"`
	Phases      int64    `json:"phases,omitempty" doc:"1 or 3; 1 when left out."`
	Description string   `json:"description,omitempty"`
	PDUs        []string `json:"pdus,omitempty" nullable:"false" doc:"The PDUs plugged into it, by their names."`
}

func (p *PowerPanel) key() string { return strings.Trim(p.Site+"/"+p.Room+"/"+p.Name, "/") }
func (c *PowerCircuit) key() string {
	return strings.Trim(c.Site+"/"+c.Room+"/"+c.Panel+"/"+c.Name, "/")
}

// tidyPower takes the spaces off the ends of the names of the chain, as tidyNames does for the rest.
func (d *Document) tidyPower() {
	trim := func(names ...*string) {
		for _, n := range names {
			*n = strings.TrimSpace(*n)
		}
	}
	for i := range d.PowerSources {
		trim(&d.PowerSources[i].Name, &d.PowerSources[i].Device)
	}
	for i := range d.PowerPanels {
		p := &d.PowerPanels[i]
		trim(&p.Site, &p.Room, &p.Name, &p.Source)
	}
	for i := range d.PowerCircuits {
		c := &d.PowerCircuits[i]
		trim(&c.Site, &c.Room, &c.Panel, &c.Name)
		for k := range c.PDUs {
			trim(&c.PDUs[k])
		}
	}
}

// exportPower writes the chain into a file. Of one room, the panels in it, the circuits of those,
// the sources that feed them, and of the PDUs and UPSes only those the file has.
func exportPower(ctx context.Context, st *store.Store, q store.Querier, d *Document, roomID int64, roomOf func(int64) (string, string)) error {
	sources, err := st.ListPowerSources(ctx, q)
	if err != nil {
		return err
	}
	panels, err := st.ListPowerPanels(ctx, q, roomID)
	if err != nil {
		return err
	}
	circuits, err := st.ListPowerCircuits(ctx, q, 0)
	if err != nil {
		return err
	}
	inFile := map[string]bool{}
	for _, v := range d.Devices {
		inFile[v.Name] = true
	}
	fed := map[int64]bool{}
	panelAt := map[int64]PowerPanel{}
	for _, p := range panels {
		site, room := roomOf(p.RoomID)
		out := PowerPanel{Site: site, Room: room, Name: p.Name, Source: p.SourceName, Volts: p.Volts, Amps: p.Amps, Phases: p.Phases, Description: p.Description}
		d.PowerPanels = append(d.PowerPanels, out)
		panelAt[p.ID] = out
		if p.SourceID != nil {
			fed[*p.SourceID] = true
		}
	}
	for _, s := range sources {
		if roomID != 0 && !fed[s.ID] {
			continue
		}
		out := PowerSource{Name: s.Name, Kind: s.Kind, Side: s.Side, RatedW: s.RatedW, Description: s.Description}
		if inFile[s.DeviceName] {
			out.Device = s.DeviceName
		}
		d.PowerSources = append(d.PowerSources, out)
	}
	for _, c := range circuits {
		p, ok := panelAt[c.PanelID]
		if !ok {
			continue
		}
		out := PowerCircuit{Site: p.Site, Room: p.Room, Panel: p.Name, Name: c.Name, Breaker: c.Breaker, Volts: c.Volts, Amps: c.Amps,
			Phases: c.Phases, Description: c.Description}
		for _, pdu := range c.PDUs {
			if inFile[pdu.Name] {
				out.PDUs = append(out.PDUs, pdu.Name)
			}
		}
		d.PowerCircuits = append(d.PowerCircuits, out)
	}
	return nil
}

func (a *applier) powerSources(d *Document) error {
	for _, s := range d.PowerSources {
		in := model.PowerSourceInput{Name: s.Name, Kind: orStr(s.Kind, "ups"), Side: strings.TrimSpace(s.Side), RatedW: limit(s.RatedW), Description: s.Description}
		if s.Device != "" {
			id, err := a.deviceID("power_source", s.Name, "device", s.Device)
			if err != nil {
				return err
			}
			// A device that is not there was noted as a problem by deviceID; the other sources go on,
			// so that a dry run lists the problems of all of them and counts the rest.
			if id == 0 {
				continue
			}
			in.DeviceID = &id
		}
		_, _, err := a.put("power_source", s.Name, source{},
			func() (int64, error) { return idBy(a.ctx, a.tx, "SELECT id FROM power_sources WHERE name = ?", s.Name) },
			func() (int64, error) { return a.st.CreatePowerSource(a.ctx, a.tx, &in) },
			func(id int64) (int64, any, error) {
				v, err := a.st.GetPowerSource(a.ctx, a.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return v.Version, v.PowerSourceInput, nil
			},
			func(id, version int64) error { return a.st.UpdatePowerSource(a.ctx, a.tx, id, version, &in) }, &in)
		if err != nil {
			return err
		}
	}
	return nil
}

// sourceID is a source by its name, of the file or of the installation.
func (a *applier) sourceID(entity, key, name string) (int64, error) {
	id, err := idBy(a.ctx, a.tx, "SELECT id FROM power_sources WHERE name = ?", name)
	if err == nil || !isMissing(err) {
		return id, err
	}
	a.unknown(entity, key, "source", "source", name, err)
	return 0, nil
}

// isMissing is a name that leads to nothing, a problem of the file and not of the database.
func isMissing(err error) bool {
	return errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrAmbiguous)
}

func (a *applier) powerPanels(d *Document) error {
	for _, p := range d.PowerPanels {
		key := p.key()
		room, err := a.roomID("power_panel", key, p.Site, p.Room)
		if err != nil || room == 0 {
			if err != nil {
				return err
			}
			continue
		}
		in := model.PowerPanelInput{RoomID: room, Name: p.Name, Volts: p.Volts, Amps: p.Amps, Phases: orInt(p.Phases, 3), Description: p.Description}
		if p.Source != "" {
			id, err := a.sourceID("power_panel", key, p.Source)
			if err != nil {
				return err
			}
			if id == 0 {
				continue
			}
			in.SourceID = &id
		}
		_, _, err = a.put("power_panel", key, source{},
			func() (int64, error) {
				return idBy(a.ctx, a.tx, "SELECT id FROM power_panels WHERE room_id = ? AND name = ?", room, p.Name)
			},
			func() (int64, error) { return a.st.CreatePowerPanel(a.ctx, a.tx, &in) },
			func(id int64) (int64, any, error) {
				v, err := a.st.GetPowerPanel(a.ctx, a.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return v.Version, v.PowerPanelInput, nil
			},
			func(id, version int64) error { return a.st.UpdatePowerPanel(a.ctx, a.tx, id, version, &in) }, &in)
		if err != nil {
			return err
		}
	}
	return nil
}

func (a *applier) powerCircuits(d *Document) error {
	for _, c := range d.PowerCircuits {
		key := c.key()
		room, err := a.roomID("power_circuit", key, c.Site, c.Room)
		if err != nil || room == 0 {
			if err != nil {
				return err
			}
			continue
		}
		panel, err := idBy(a.ctx, a.tx, "SELECT id FROM power_panels WHERE room_id = ? AND name = ?", room, c.Panel)
		if isMissing(err) {
			a.unknown("power_circuit", key, "panel", "panel", c.Panel, err)
			continue
		}
		if err != nil {
			return err
		}
		in := model.PowerCircuitInput{PanelID: panel, Name: c.Name, Breaker: strings.TrimSpace(c.Breaker), Volts: c.Volts, Amps: c.Amps,
			Phases: orInt(c.Phases, 1), Description: c.Description}
		id, _, err := a.put("power_circuit", key, source{},
			func() (int64, error) {
				return idBy(a.ctx, a.tx, "SELECT id FROM power_circuits WHERE panel_id = ? AND name = ?", panel, c.Name)
			},
			func() (int64, error) { return a.st.CreatePowerCircuit(a.ctx, a.tx, &in) },
			func(id int64) (int64, any, error) {
				v, err := a.st.GetPowerCircuit(a.ctx, a.tx, id)
				if err != nil {
					return 0, nil, err
				}
				return v.Version, v.PowerCircuitInput, nil
			},
			func(id, version int64) error { return a.st.UpdatePowerCircuit(a.ctx, a.tx, id, version, &in) }, &in)
		if err != nil {
			return err
		}
		if id == 0 {
			continue
		}
		for _, name := range c.PDUs {
			if err := a.plug(key, name, id); err != nil {
				return err
			}
		}
	}
	return nil
}

// plug puts a PDU on a circuit. A PDU on no circuit is plugged in either way; one on another
// circuit is moved only by an update, as any other value a file changes.
func (a *applier) plug(key, name string, circuit int64) error {
	pdu, err := a.deviceID("power_circuit", key, "pdus", name)
	if err != nil || pdu == 0 {
		return err
	}
	was, err := a.st.PDUCircuit(a.ctx, a.tx, pdu)
	if err != nil {
		return err
	}
	switch {
	case was != nil && *was == circuit:
		a.count("pdu_circuit").Unchanged++
		return nil
	case was != nil && a.opts.Mode != "update":
		a.count("pdu_circuit").Skipped++
		return nil
	}
	if err := a.try(func() error { return a.st.SetPDUCircuit(a.ctx, a.tx, pdu, &circuit) }); err != nil {
		return a.fail("power_circuit", key, err)
	}
	if was == nil {
		a.count("pdu_circuit").Created++
	} else {
		a.count("pdu_circuit").Updated++
	}
	return a.env.Audit(a.tx, "device", "circuit", pdu, name, map[string]*int64{"circuit_id": was}, map[string]*int64{"circuit_id": &circuit})
}

// powerCarried finds what taking the example's chain out would change of someone's own: a circuit
// of their own on an example panel goes with the panel, a PDU of their own plugged into an example
// circuit is unplugged, and a panel of their own fed by an example source is left fed by nothing.
func (r *remover) powerCarried() error {
	ctx, tx, st := r.ctx, r.tx, r.st
	ours := func(entity string, id int64) bool { return r.ours[entity][id] }
	circuits, err := st.ListPowerCircuits(ctx, tx, 0)
	if err != nil {
		return err
	}
	for _, c := range circuits {
		if !ours("power_circuit", c.ID) && ours("power_panel", c.PanelID) {
			r.problem("power_circuit", c.PanelName+"/"+c.Name, "in_use", "it is a circuit of the example's panel "+c.PanelName+" and is not part of the example")
		}
		if !ours("power_circuit", c.ID) {
			continue
		}
		for _, p := range c.PDUs {
			if !ours("device", p.ID) {
				r.problem("device", p.Name, "in_use", "it is plugged into the example's circuit "+c.Name+" and is not part of the example")
			}
		}
	}
	panels, err := st.ListPowerPanels(ctx, tx, 0)
	if err != nil {
		return err
	}
	for _, p := range panels {
		if !ours("power_panel", p.ID) && p.SourceID != nil && ours("power_source", *p.SourceID) {
			r.problem("power_panel", p.Name, "in_use", "it is fed by the example's source "+p.SourceName+" and is not part of the example")
		}
	}
	return nil
}

// findPower reads a part of the chain of power, and gives the delete for it.
func (r *remover) findPower(entity string, id int64) (thing, func(version int64) error, error) {
	ctx, tx, st := r.ctx, r.tx, r.st
	switch entity {
	case "power_circuit":
		x, err := st.GetPowerCircuit(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		return thing{x.Version, x.PanelName + "/" + x.Name, x.PowerCircuitInput}, func(v int64) error { return st.DeletePowerCircuit(ctx, tx, id, v) }, nil
	case "power_panel":
		x, err := st.GetPowerPanel(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		return thing{x.Version, x.Name, x.PowerPanelInput}, func(v int64) error { return st.DeletePowerPanel(ctx, tx, id, v) }, nil
	case "power_source":
		x, err := st.GetPowerSource(ctx, tx, id)
		if err != nil {
			return thing{}, nil, err
		}
		return thing{x.Version, x.Name, x.PowerSourceInput}, func(v int64) error { return st.DeletePowerSource(ctx, tx, id, v) }, nil
	}
	return thing{}, nil, store.ErrNotFound
}
