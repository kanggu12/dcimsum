package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// registerPowerChain declares the chain of power above the PDUs: the sources, the panels they feed,
// the circuits of the panels and which circuit each PDU is plugged into, and what follows from it:
// what each part carries, where a device's power comes from, and what a failure of one part does.
// They are recorded as racks are, by operators.
func (s *Server) registerPowerChain(api huma.API) {
	// What the UPSes and cooling units say, which the page of power shows too.
	s.registerPlant(api)
	type ChainInput struct {
		RoomID int64 `query:"room_id" minimum:"0" doc:"Only the panels in this room, the PDUs in its racks, and what is above and below them."`
		RackID int64 `query:"rack_id" minimum:"0" doc:"Only the PDUs in this rack and what is above them."`
	}
	huma.Register(api, op("getPowerChain", http.MethodGet, "/power", viewer,
		"The chain of power from the sources down to the PDUs, with what each part carries against its rating and what each rack has left of its budget", "Power chain"),
		func(ctx context.Context, in *ChainInput) (*struct{ Body model.PowerChain }, error) {
			v, err := s.store.PowerChain(ctx, s.store.Read(), in.RoomID, in.RackID)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &struct{ Body model.PowerChain }{Body: *v}, nil
		})

	type FailureInput struct {
		Level string `query:"level" required:"true" enum:"source,panel,circuit,pdu" doc:"What kind of part fails."`
		ID    int64  `query:"id" required:"true" minimum:"1" doc:"Its id; a PDU's is the id of its device."`
	}
	huma.Register(api, op("getPowerFailure", http.MethodGet, "/power/failure", viewer,
		"What goes dark when a source, panel, circuit or PDU fails, what is left on one way, and the load that moves onto the rest", "Power chain"),
		func(ctx context.Context, in *FailureInput) (*struct{ Body model.PowerFailure }, error) {
			v, err := s.store.PowerFailure(ctx, s.store.Read(), in.Level, in.ID)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &struct{ Body model.PowerFailure }{Body: *v}, nil
		})

	huma.Register(api, op("getDeviceFeeds", http.MethodGet, "/devices/{id}/feeds", viewer,
		"Where a device's power comes from, cord by cord: the PDU and outlet, the circuit, the panel and the source", "Power chain"),
		func(ctx context.Context, in *IDInput) (*struct{ Body model.DeviceFeeds }, error) {
			v, err := s.store.DeviceFeeds(ctx, s.store.Read(), in.ID)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &struct{ Body model.DeviceFeeds }{Body: *v}, nil
		})

	huma.Register(api, op("listPowerSources", http.MethodGet, "/power/sources", viewer, "List the sources of power: the UPSes and the feeds from the utility", "Power chain"),
		func(ctx context.Context, _ *struct{}) (*List[model.PowerSource], error) {
			v, err := s.store.ListPowerSources(ctx, s.store.Read())
			return listOf(s, ctx, v, err)
		})
	(&resource[model.PowerSourceInput, model.PowerSource]{
		entity: "power_source", noun: "PowerSource", path: "/power/sources", tag: "Power chain",
		get: s.store.GetPowerSource, create: s.store.CreatePowerSource, update: s.store.UpdatePowerSource, remove: s.store.DeletePowerSource,
		name: func(v *model.PowerSource) string { return v.Name }, version: func(v *model.PowerSource) int64 { return v.Version },
		read: viewer, write: operator, del: operator,
	}).register(s, api)

	type PanelsInput struct {
		RoomID int64 `query:"room_id" minimum:"0" doc:"Only the panels in this room."`
	}
	huma.Register(api, op("listPowerPanels", http.MethodGet, "/power/panels", viewer, "List the distribution panels", "Power chain"),
		func(ctx context.Context, in *PanelsInput) (*List[model.PowerPanel], error) {
			v, err := s.store.ListPowerPanels(ctx, s.store.Read(), in.RoomID)
			return listOf(s, ctx, v, err)
		})
	(&resource[model.PowerPanelInput, model.PowerPanel]{
		entity: "power_panel", noun: "PowerPanel", path: "/power/panels", tag: "Power chain",
		get: s.store.GetPowerPanel, create: s.store.CreatePowerPanel, update: s.store.UpdatePowerPanel, remove: s.store.DeletePowerPanel,
		name: func(v *model.PowerPanel) string { return v.Name }, version: func(v *model.PowerPanel) int64 { return v.Version },
		read: viewer, write: operator, del: operator,
	}).register(s, api)

	type CircuitsInput struct {
		PanelID int64 `query:"panel_id" minimum:"0" doc:"Only the circuits of this panel."`
	}
	huma.Register(api, op("listPowerCircuits", http.MethodGet, "/power/circuits", viewer, "List the circuits of the panels, with the PDUs plugged into each", "Power chain"),
		func(ctx context.Context, in *CircuitsInput) (*List[model.PowerCircuit], error) {
			v, err := s.store.ListPowerCircuits(ctx, s.store.Read(), in.PanelID)
			return listOf(s, ctx, v, err)
		})
	(&resource[model.PowerCircuitInput, model.PowerCircuit]{
		entity: "power_circuit", noun: "PowerCircuit", path: "/power/circuits", tag: "Power chain",
		get: s.store.GetPowerCircuit, create: s.store.CreatePowerCircuit, update: s.store.UpdatePowerCircuit, remove: s.store.DeletePowerCircuit,
		name: func(v *model.PowerCircuit) string { return v.PanelName + " " + v.Name }, version: func(v *model.PowerCircuit) int64 { return v.Version },
		read: viewer, write: operator, del: operator,
	}).register(s, api)

	s.registerAddCircuits(api)
	s.registerBuildPower(api)

	// Plugging a PDU in is a value of the PDU and no thing of its own to be replaced: it is set, as a
	// device's own credential is, and the entry of the audit log says what it was before.
	type PlugInput struct {
		ID   int64 `path:"id" minimum:"1"`
		Body model.PDUCircuitInput
	}
	plug := op("setPDUCircuit", http.MethodPut, "/devices/{id}/circuit", operator, "Plug a PDU into a circuit, or take it out of the one it is in", "Power chain")
	plug.DefaultStatus = http.StatusNoContent
	huma.Register(api, plug, func(ctx context.Context, in *PlugInput) (*Empty, error) {
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			d, err := s.store.GetStoredDevice(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			before, err := s.store.PDUCircuit(ctx, tx, in.ID)
			if err != nil {
				return nil, err
			}
			if err := s.store.SetPDUCircuit(ctx, tx, in.ID, in.Body.CircuitID); err != nil {
				return nil, err
			}
			return &edit{Action: "circuit", Entity: "device", ID: in.ID, Summary: d.Name,
				Before: map[string]*int64{"circuit_id": before}, After: map[string]*int64{"circuit_id": in.Body.CircuitID}}, nil
		})
		if err == nil {
			// The circuits list their PDUs, and the power page is built of them.
			s.events.Changed("power_circuit", 0)
		}
		return nil, err
	})
}

// registerAddCircuits declares adding several circuits to a panel at once: a panel has a row of them,
// alike but for their names and breakers, and one at a time that was the longest part of recording a
// chain.
func (s *Server) registerAddCircuits(api huma.API) {
	type AddInput struct {
		ID   int64 `path:"id" minimum:"1"`
		Body struct {
			Names       []string `json:"names" minItems:"1" maxItems:"100" nullable:"false" doc:"The names of the circuits, each of 1 to 100 characters."`
			Breakers    []string `json:"breakers,omitempty" maxItems:"100" doc:"The breaker of each, in the order of the names, or none at all."`
			Volts       int64    `json:"volts,omitempty" minimum:"1" maximum:"1000" doc:"As the panel's last circuit when left out, and for its first ones as the panel."`
			Amps        int64    `json:"amps,omitempty" minimum:"1" maximum:"1000" doc:"As the panel's last circuit when left out."`
			Phases      int64    `json:"phases,omitempty" enum:"1,3" doc:"As the panel's last circuit when left out, and 1 for its first ones."`
			Description string   `json:"description,omitempty" maxLength:"10000"`
		}
	}
	add := op("addPowerCircuits", http.MethodPost, "/power/panels/{id}/circuits", operator, "Add circuits to a panel, all of them or none", "Power chain")
	add.DefaultStatus = http.StatusCreated
	huma.Register(api, add, func(ctx context.Context, in *AddInput) (*List[model.PowerCircuit], error) {
		b := &in.Body
		for i, name := range b.Names {
			if n := utf8.RuneCountInString(name); n < 1 || n > 100 {
				return nil, fieldProblem("names["+itoa(i)+"]", "invalid", "A circuit's name has 1 to 100 characters.")
			}
		}
		for i, v := range b.Breakers {
			if utf8.RuneCountInString(v) > 30 {
				return nil, fieldProblem("breakers["+itoa(i)+"]", "invalid", "A breaker has 30 characters at most.")
			}
		}
		var out []model.PowerCircuit
		var ids []int64
		err := s.store.Write(ctx, func(tx *sql.Tx) (err error) {
			if ids, err = s.store.AddCircuits(ctx, tx, in.ID, b.Names, b.Breakers, store.CircuitShape{Volts: b.Volts, Amps: b.Amps, Phases: b.Phases, Description: b.Description}); err != nil {
				return err
			}
			out = out[:0]
			for _, id := range ids {
				c, err := s.store.GetPowerCircuit(ctx, store.Seen(tx), id)
				if err != nil {
					return err
				}
				// An entry for each, as for a circuit added alone: its history starts there.
				if err := s.audit(ctx, tx, &edit{Action: "create", Entity: "power_circuit", ID: id, Summary: c.PanelName + " " + c.Name, After: c}); err != nil {
					return err
				}
				out = append(out, *c)
			}
			return nil
		})
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		s.events.ChangedAll("power_circuit", ids)
		s.audited()
		return page(out), nil
	})
}

// registerBuildPower declares making the whole chain of a room at once: with a source, a panel, a
// circuit and a PDU at a time, a room of twelve racks took 52 forms.
func (s *Server) registerBuildPower(api huma.API) {
	type BuildInput struct {
		Body struct {
			model.PowerBuildInput
			DryRun bool `json:"dry_run,omitempty" doc:"Work it all out and store nothing: the answer says what would be made."`
		}
	}
	errDry := errors.New("dry run")
	build := op("buildPower", http.MethodPost, "/power/build", operator, "Make a room's chain of power in one go: its sources and panels, and a circuit and a PDU of each side for every rack", "Power chain")
	build.Description += " All of it is made or none. What is there already is used and stays as it is: a source and a panel of the name given, a circuit of the rack's name with nothing on it, a PDU of the rack that is plugged in nowhere (neither into a circuit nor with a power cable into another PDU or a UPS), and the feeds a rack has. So it can be run again when racks have come to the room." +
		" A circuit is called as its rack is, and a PDU as the rack and the side, such as A01-PDU-B. Made in a dry run, nothing has an id that will last."
	huma.Register(api, build, func(ctx context.Context, in *BuildInput) (*struct{ Body model.PowerBuilt }, error) {
		var out *model.PowerBuilt
		var circuits, pdus []int64
		err := s.store.Write(ctx, func(tx *sql.Tx) (err error) {
			circuits, pdus = nil, nil
			b := in.Body.PowerBuildInput
			if out, err = s.store.BuildPower(ctx, tx, &b); err != nil {
				return err
			}
			if in.Body.DryRun {
				return errDry
			}
			// An entry for each, as for one that is made alone: its history starts there. All are read and written together.
			var edits []*edit
			for i := range out.Sources {
				v := &out.Sources[i]
				edits = append(edits, &edit{Action: "create", Entity: "power_source", ID: v.ID, Summary: v.Name, After: v})
			}
			for i := range out.Panels {
				v := &out.Panels[i]
				edits = append(edits, &edit{Action: "create", Entity: "power_panel", ID: v.ID, Summary: v.Name, After: v})
			}
			made, err := s.madeInBuild(ctx, tx, out)
			if err != nil {
				return err
			}
			for _, r := range out.Racks {
				for _, f := range r.Feeds {
					// One that was there without anything on it is left as it is where it still has nothing.
					if f.Circuit == nil || !f.NewCircuit && f.PDU == nil {
						continue
					}
					if f.NewPDU {
						d := made.pdus[f.PDU.ID]
						if d == nil {
							return store.ErrNotFound
						}
						edits = append(edits, &edit{Action: "create", Entity: "device", ID: d.ID, Summary: d.Name, After: d})
					}
					if f.PDU != nil {
						edits = append(edits, &edit{Action: "circuit", Entity: "device", ID: f.PDU.ID, Summary: f.PDU.Name,
							Before: map[string]*int64{"circuit_id": nil}, After: map[string]*int64{"circuit_id": &f.Circuit.ID}})
					}
					if f.NewCircuit {
						c := made.circuits[f.Circuit.ID]
						if c == nil {
							return store.ErrNotFound
						}
						edits = append(edits, &edit{Action: "create", Entity: "power_circuit", ID: c.ID, Summary: c.PanelName + " " + c.Name, After: c})
					}
					circuits = append(circuits, f.Circuit.ID)
					if f.PDU != nil {
						pdus = append(pdus, f.PDU.ID)
					}
				}
			}
			return s.audit(ctx, tx, edits...)
		})
		if err != nil && !errors.Is(err, errDry) {
			return nil, s.fail(ctx, err)
		}
		if !in.Body.DryRun {
			for _, v := range out.Sources {
				s.events.Changed("power_source", v.ID)
			}
			for _, v := range out.Panels {
				s.events.Changed("power_panel", v.ID)
			}
			s.events.ChangedAll("power_circuit", circuits)
			s.events.ChangedAll("device", pdus)
			s.audited()
		}
		return &struct{ Body model.PowerBuilt }{Body: *out}, nil
	})
}

// builtChain is what a build made, by their ids: the circuits with the PDUs that are on them.
type builtChain struct {
	circuits map[int64]*model.PowerCircuit
	pdus     map[int64]*model.Device
}

// madeInBuild reads the new circuits and PDUs of a build back, some hundred at a time.
func (s *Server) madeInBuild(ctx context.Context, tx *sql.Tx, out *model.PowerBuilt) (*builtChain, error) {
	made := &builtChain{circuits: map[int64]*model.PowerCircuit{}, pdus: map[int64]*model.Device{}}
	var ids []int64
	for _, r := range out.Racks {
		for _, f := range r.Feeds {
			if f.NewPDU {
				ids = append(ids, f.PDU.ID)
			}
			if !f.NewCircuit || made.circuits[f.Circuit.ID] != nil {
				continue
			}
			// With the first new one of a panel all of that panel.
			c, err := s.store.GetPowerCircuit(ctx, store.Seen(tx), f.Circuit.ID)
			if err != nil {
				return nil, err
			}
			list, err := s.store.ListPowerCircuits(ctx, store.Seen(tx), c.PanelID)
			if err != nil {
				return nil, err
			}
			for i := range list {
				made.circuits[list[i].ID] = &list[i]
			}
		}
	}
	for part := range slices.Chunk(ids, 500) {
		list, err := s.store.GetDevices(ctx, store.Seen(tx), part)
		if err != nil {
			return nil, err
		}
		for i := range list {
			made.pdus[list[i].ID] = &list[i]
		}
	}
	return made, nil
}
