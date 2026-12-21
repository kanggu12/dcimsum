package api

import (
	"context"
	"database/sql"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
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
			d, err := s.store.GetStoredDevice(ctx, tx, in.ID)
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
