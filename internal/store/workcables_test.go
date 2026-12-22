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

// Where the new rack has no PDU, or none with a free outlet, the far end of a power cable is left
// open. Planned back into the PDU of the old rack, the step said the device was fed from there.
func TestMovedCordsWithNowhereToGo(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, rack := fixture(t, s)
	var bare, pdu, order, step int64
	write(t, s, func(tx *sql.Tx) (err error) {
		if bare, err = s.CreateRack(ctx, tx, &model.RackInput{RoomID: room, Name: "B02", XMM: 3000, WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active"}); err != nil {
			return err
		}
		in := device("pdu-a")
		in.Kind, in.RackID, in.HeightU = "pdu", &rack, 0
		pdu, err = s.CreateDevice(ctx, tx, &in, false)
		return err
	})
	web := mount(t, s, rack, "web1", 1, 1, 1, 1)
	leaf := mount(t, s, rack, "leaf1", 40, 1, 1, 1)
	plugIn(t, s, web, "PSU1", pdu, "6")
	write(t, s, func(tx *sql.Tx) (err error) {
		if _, err = s.CreateCable(ctx, tx, &model.CableInput{Kind: "copper", Status: "connected", A: model.CableEnd{DeviceID: web, Port: "eth0"}, B: &model.CableEnd{DeviceID: leaf, Port: "Ethernet1"}}); err != nil {
			return err
		}
		if order, err = s.CreateWorkOrder(ctx, tx, &model.WorkOrderInput{Title: "Move web1", Kind: "move", State: "planned"}, "otto"); err != nil {
			return err
		}
		unit := int64(1)
		if step, err = s.AddWorkStep(ctx, tx, order, &model.WorkStepInput{Kind: "move", DeviceID: &web, RackID: &bare, PositionU: &unit, Face: "front"}); err != nil {
			return err
		}
		_, err = s.PlanMoveCables(ctx, tx, order, step)
		return err
	})
	steps, err := s.WorkSteps(ctx, s.Read(), order)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, st := range steps {
		if st.Kind != "connect" {
			continue
		}
		seen++
		switch st.Cable.A.Port {
		case "PSU1":
			if st.Cable.B != nil || st.Cable.Kind != "power" {
				t.Errorf("the power cable: %+v to %+v", st.Cable, st.Cable.B)
			}
		case "eth0":
			if st.Cable.B == nil || st.Cable.B.Port != "Ethernet1" {
				t.Errorf("the network cable: %+v", st.Cable)
			}
		}
	}
	if seen != 2 {
		t.Errorf("%d connect steps", seen)
	}
}

// Two cords that are in two PDUs stay in two wherever the new rack has two, whichever sides those are
// on; a cord from a UPS in the old rack goes to a PDU as well; and a PDU that the same work order takes
// along keeps its cords.
func TestMovedCordsStayApart(t *testing.T) {
	type at struct{ name, side string }
	for _, c := range []struct {
		what     string
		old, new []at
		// in are the PDUs of the old rack that the two cords are in, and to where they go.
		in, to [2]string
		// along moves the PDUs of the old rack with the server.
		along bool
	}{
		{"both of side B", []at{{"p1", "A"}, {"p2", "B"}}, []at{{"q1", "B"}, {"q2", "B"}}, [2]string{"p1", "p2"}, [2]string{"q1 1", "q2 1"}, false},
		{"one on no circuit", []at{{"p1", "A"}, {"p2", "B"}}, []at{{"q1", ""}, {"q2", "A"}}, [2]string{"p1", "p2"}, [2]string{"q2 1", "q1 1"}, false},
		{"three of side A", []at{{"p1", "A"}, {"p2", "A"}, {"p3", "A"}}, []at{{"q1", "A"}, {"q2", "A"}}, [2]string{"p1", "p3"}, [2]string{"q1 1", "q2 1"}, false},
		{"one PDU for both", []at{{"p1", "A"}, {"p2", "B"}}, []at{{"q1", "A"}}, [2]string{"p1", "p2"}, [2]string{"q1 1", ""}, false},
		{"a UPS in the rack", []at{{"p1", "A"}, {"ups", ""}}, []at{{"q1", "A"}, {"q2", "B"}}, [2]string{"p1", "ups"}, [2]string{"q1 1", "q2 1"}, false},
		{"the PDUs come along", []at{{"p1", "A"}, {"p2", "B"}}, nil, [2]string{"p1", "p2"}, [2]string{"p1 5", "p2 5"}, true},
	} {
		t.Run(c.what, func(t *testing.T) {
			s := open(t)
			ctx := context.Background()
			_, room, rack := fixture(t, s)
			ids := map[string]int64{}
			var next, order int64
			write(t, s, func(tx *sql.Tx) (err error) {
				if next, err = s.CreateRack(ctx, tx, &model.RackInput{RoomID: room, Name: "A02", XMM: 3000, WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active"}); err != nil {
					return err
				}
				circuits := map[string]int64{}
				for _, side := range []string{"A", "B"} {
					src, err := s.CreatePowerSource(ctx, tx, &model.PowerSourceInput{Name: "UPS-" + side, Kind: "ups", Side: side})
					if err != nil {
						return err
					}
					panel, err := s.CreatePowerPanel(ctx, tx, &model.PowerPanelInput{RoomID: room, SourceID: &src, Name: "PP-" + side, Phases: 3})
					if err != nil {
						return err
					}
					if circuits[side], err = s.CreatePowerCircuit(ctx, tx, &model.PowerCircuitInput{PanelID: panel, Name: "1", Volts: 230, Amps: 32, Phases: 1}); err != nil {
						return err
					}
				}
				for i, all := range [][]at{c.old, c.new} {
					for _, p := range all {
						in := device(p.name)
						in.Kind, in.RackID, in.HeightU = "pdu", []*int64{&rack, &next}[i], 0
						if p.name == "ups" {
							in.Kind, in.HeightU, in.PositionU = "ups", 2, ptr(int64(10))
						}
						if ids[p.name], err = s.CreateDevice(ctx, tx, &in, false); err != nil {
							return err
						}
						if circuit, ok := circuits[p.side]; ok {
							if err := s.SetPDUCircuit(ctx, tx, ids[p.name], &circuit); err != nil {
								return err
							}
						}
					}
				}
				order, err = s.CreateWorkOrder(ctx, tx, &model.WorkOrderInput{Title: "Move", Kind: "move", State: "planned"}, "otto")
				return err
			})
			web := mount(t, s, rack, "web1", 1, 1, 1, 1)
			plugIn(t, s, web, "PSU1", ids[c.in[0]], "5")
			plugIn(t, s, web, "PSU2", ids[c.in[1]], "5")
			write(t, s, func(tx *sql.Tx) error {
				unit := int64(1)
				step, err := s.AddWorkStep(ctx, tx, order, &model.WorkStepInput{Kind: "move", DeviceID: &web, RackID: &next, PositionU: &unit, Face: "front"})
				if err != nil {
					return err
				}
				if c.along {
					for _, p := range c.old {
						id := ids[p.name]
						if _, err := s.AddWorkStep(ctx, tx, order, &model.WorkStepInput{Kind: "move", DeviceID: &id, RackID: &next, Face: "front"}); err != nil {
							return err
						}
					}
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
				if st.Kind != "connect" {
					continue
				}
				to[st.Cable.A.Port] = ""
				if st.Cable.B != nil {
					to[st.Cable.A.Port] = st.Cable.B.DeviceName + " " + st.Cable.B.Port
				}
			}
			if to["PSU1"] != c.to[0] || to["PSU2"] != c.to[1] {
				t.Errorf("%q, want %q", to, c.to)
			}
		})
	}
}
