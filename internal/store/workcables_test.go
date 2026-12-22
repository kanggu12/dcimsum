package store

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The power cables of a server that moves to a rack whose two PDUs are on one side of the power, as
// those of its own are, go into both of them, and not into the first of that side.
func TestMovedCordsKeepTheirPDUs(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, rack := fixture(t, s)
	var next, order, step int64
	pdus := map[string]int64{}
	write(t, s, func(tx *sql.Tx) (err error) {
		if next, err = s.CreateRack(ctx, tx, &model.RackInput{RoomID: room, Name: "A02", XMM: 3000, WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active"}); err != nil {
			return err
		}
		ups, err := s.CreatePowerSource(ctx, tx, &model.PowerSourceInput{Name: "UPS", Kind: "ups", Side: "A"})
		if err != nil {
			return err
		}
		panel, err := s.CreatePowerPanel(ctx, tx, &model.PowerPanelInput{RoomID: room, SourceID: &ups, Name: "PP", Phases: 3})
		if err != nil {
			return err
		}
		for i, at := range []struct {
			name string
			rack int64
		}{{"pdu-a1-1", rack}, {"pdu-a1-2", rack}, {"pdu-a2-1", next}, {"pdu-a2-2", next}} {
			circuit, err := s.CreatePowerCircuit(ctx, tx, &model.PowerCircuitInput{PanelID: panel, Name: fmt.Sprint("C", i), Volts: 230, Amps: 16, Phases: 1})
			if err != nil {
				return err
			}
			in := device(at.name)
			outlets := int64(3)
			in.Kind, in.RackID, in.HeightU, in.PDUOutlets = "pdu", &at.rack, 0, &outlets
			if pdus[at.name], err = s.CreateDevice(ctx, tx, &in, false); err != nil {
				return err
			}
			if err := s.SetPDUCircuit(ctx, tx, pdus[at.name], &circuit); err != nil {
				return err
			}
		}
		order, err = s.CreateWorkOrder(ctx, tx, &model.WorkOrderInput{Title: "Move web1", Kind: "move", State: "planned"}, "otto")
		return err
	})
	web := mount(t, s, rack, "web1", 1, 1, 1, 1)
	plugIn(t, s, web, "PSU1", pdus["pdu-a1-1"], "1")
	plugIn(t, s, web, "PSU2", pdus["pdu-a1-2"], "1")
	plan := func() map[string]string {
		t.Helper()
		write(t, s, func(tx *sql.Tx) (err error) {
			unit := int64(1)
			if step, err = s.AddWorkStep(ctx, tx, order, &model.WorkStepInput{Kind: "move", DeviceID: &web, RackID: &next, PositionU: &unit, Face: "front"}); err != nil {
				return err
			}
			_, err = s.PlanMoveCables(ctx, tx, order, step)
			return err
		})
		steps, err := s.WorkSteps(ctx, s.Read(), order)
		if err != nil {
			t.Fatal(err)
		}
		to := map[string]string{}
		for _, st := range steps {
			if st.Kind == "connect" {
				to[st.Cable.A.Port] = st.Cable.B.DeviceName + " " + st.Cable.B.Port
			}
		}
		return to
	}
	if to := plan(); to["PSU1"] != "pdu-a2-1 1" || to["PSU2"] != "pdu-a2-2 1" {
		t.Errorf("%v", to)
	}
	// Called off, the plan holds no outlet: the next one takes the same.
	write(t, s, func(tx *sql.Tx) error {
		w, err := s.GetWorkOrder(ctx, tx, order)
		if err != nil {
			return err
		}
		if err := s.UpdateWorkOrder(ctx, tx, order, w.Version, &model.WorkOrderInput{Title: w.Title, Kind: w.Kind, State: "called_off"}); err != nil {
			return err
		}
		order, err = s.CreateWorkOrder(ctx, tx, &model.WorkOrderInput{Title: "Move web1 again", Kind: "move", State: "planned"}, "otto")
		return err
	})
	if to := plan(); to["PSU1"] != "pdu-a2-1 1" || to["PSU2"] != "pdu-a2-2 1" {
		t.Errorf("after the first was called off: %v", to)
	}
}
