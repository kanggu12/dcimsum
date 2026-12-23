package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// A step marked done by mistake is taken back while the records are as it left them: a move puts
// its device back where it stood, a connect deletes the cable it made, a note is only marked not
// done. Once the records changed since, it is refused and nothing changes; a disconnect, and a step
// the example marked done without making its change, are changed back by hand.
func TestUndoWorkStep(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, a01 := fixture(t, s)
	var a02, web, sw int64
	write(t, s, func(tx *sql.Tx) (err error) {
		if a02, err = s.CreateRack(ctx, tx, &model.RackInput{RoomID: room, Name: "A02", WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active", Tags: model.Tags{}}); err != nil {
			return err
		}
		d := device("web1")
		d.RackID, d.PositionU = &a01, ptr(int64(10))
		if web, err = s.CreateDevice(ctx, tx, &d, false); err != nil {
			return err
		}
		d = device("sw1")
		d.Kind, d.RackID, d.PositionU = "switch", &a01, ptr(int64(40))
		sw, err = s.CreateDevice(ctx, tx, &d, false)
		return err
	})
	// plan makes a work order of the steps.
	plan := func(title string, steps ...model.WorkStepInput) (order int64) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) (err error) {
			if order, err = s.CreateWorkOrder(ctx, tx, &model.WorkOrderInput{Title: title, Kind: "move", State: "planned"}, "otto"); err != nil {
				return err
			}
			for i := range steps {
				if _, err := s.AddWorkStep(ctx, tx, order, &steps[i]); err != nil {
					return err
				}
			}
			return nil
		})
		return order
	}
	steps := func(order int64) []model.WorkStep {
		t.Helper()
		list, err := s.WorkSteps(ctx, s.Read(), order)
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	// done marks step n done as the API does: claimed, and its change made in the same write.
	done := func(order int64, n int) {
		t.Helper()
		st := steps(order)[n]
		write(t, s, func(tx *sql.Tx) error {
			if err := s.ClaimWorkStep(ctx, tx, order, st.ID, st.Version, "otto"); err != nil {
				return err
			}
			switch st.Kind {
			case "move":
				d, err := s.GetDevice(ctx, tx, *st.DeviceID)
				if err != nil {
					return err
				}
				return s.MoveDevices(ctx, tx, []Move{{ID: d.ID, Version: d.Version, RackID: st.RackID, PositionU: st.PositionU, Face: st.Face, Bays: d.Bays, Bay: d.Bay}}, false)
			case "connect":
				id, err := s.CreateCable(ctx, tx, st.Cable.Plain())
				if err != nil {
					return err
				}
				return s.SetStepMade(ctx, tx, st.ID, nil, &id)
			case "disconnect":
				c, err := s.GetCable(ctx, tx, *st.CableID)
				if err != nil {
					return err
				}
				return s.DeleteCable(ctx, tx, c.ID, c.Version)
			}
			_, err := s.FollowWorkOrder(ctx, tx, order, false)
			return err
		})
	}
	// undo takes step n back, from the version it has now or from version when that is not 0.
	undo := func(order int64, n int, version int64) (*StepUndone, error) {
		st := steps(order)[n]
		if version == 0 {
			version = st.Version
		}
		var out *StepUndone
		err := s.Write(ctx, func(tx *sql.Tx) (err error) {
			out, err = s.UndoWorkStep(ctx, tx, order, st.ID, version)
			return err
		})
		return out, err
	}
	refused := func(err error, code string) {
		t.Helper()
		var ue *UndoError
		if !errors.As(err, &ue) || ue.Code != code {
			t.Fatalf("want %s, got %v", code, err)
		}
	}
	at := func(id int64) (rack int64, unit int64) {
		t.Helper()
		d, err := s.GetDevice(ctx, s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		if d.RackID == nil || d.PositionU == nil {
			return 0, 0
		}
		return *d.RackID, *d.PositionU
	}

	order := plan("Move web1",
		model.WorkStepInput{Kind: "move", DeviceID: &web, RackID: &a02, PositionU: ptr(int64(3)), Face: "front"},
		model.WorkStepInput{Kind: "connect", Cable: model.StepOf(&model.CableInput{Kind: "copper", Status: "connected", A: model.CableEnd{DeviceID: web, Port: "eno1"}, B: &model.CableEnd{DeviceID: sw, Port: "Ethernet1"}})},
		model.WorkStepInput{Kind: "note", Text: "Label both ends."},
	)

	// A move not done is not taken back.
	_, err := undo(order, 0, 0)
	refused(err, "not_done")
	done(order, 0)
	if r, u := at(web); r != a02 || u != 3 {
		t.Fatalf("moved to %d U%d", r, u)
	}
	if st := steps(order)[0]; !st.Undoable {
		t.Fatalf("a move just done cannot be taken back: %+v", st)
	}
	// From the version it had before it was done: someone else's step, refused as one.
	var ve *VersionError
	if _, err := undo(order, 0, steps(order)[0].Version-1); !errors.As(err, &ve) {
		t.Fatalf("taken back from an old version: %v", err)
	}
	back, err := undo(order, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if back.Device == nil || back.Device.ID != web || back.Device.RackID == nil || *back.Device.RackID != a02 {
		t.Fatalf("what was put back: %+v", back)
	}
	if r, u := at(web); r != a01 || u != 10 {
		t.Fatalf("put back at %d U%d", r, u)
	}
	if st := steps(order)[0]; st.DoneAt != nil || st.DoneBy != "" || st.Undoable || len(st.Changes) != 0 {
		t.Fatalf("taken back: %+v", st)
	}

	// Moved by someone else since: the records changed, and it stays as it is.
	done(order, 0)
	write(t, s, func(tx *sql.Tx) error {
		d, err := s.GetDevice(ctx, tx, web)
		if err != nil {
			return err
		}
		return s.MoveDevices(ctx, tx, []Move{{ID: web, Version: d.Version, RackID: &a02, PositionU: ptr(int64(20)), Face: "front", Bays: 1, Bay: 1}}, false)
	})
	if steps(order)[0].Undoable {
		t.Fatal("a move whose device was moved since can be taken back")
	}
	_, err = undo(order, 0, 0)
	refused(err, "changed_since")
	if r, u := at(web); r != a02 || u != 20 || steps(order)[0].DoneAt == nil {
		t.Fatalf("after a refusal: %d U%d, done %v", r, u, steps(order)[0].DoneAt)
	}
	// Back where the step put it, but with another device where it stood: refused, and nothing
	// of the write stays.
	write(t, s, func(tx *sql.Tx) error {
		d, err := s.GetDevice(ctx, tx, web)
		if err != nil {
			return err
		}
		if err := s.MoveDevices(ctx, tx, []Move{{ID: web, Version: d.Version, RackID: &a02, PositionU: ptr(int64(3)), Face: "front", Bays: 1, Bay: 1}}, false); err != nil {
			return err
		}
		in := device("db1")
		in.RackID, in.PositionU = &a01, ptr(int64(10))
		_, err = s.CreateDevice(ctx, tx, &in, false)
		return err
	})
	_, err = undo(order, 0, 0)
	refused(err, "changed_since")
	if r, u := at(web); r != a02 || u != 3 || steps(order)[0].DoneAt == nil {
		t.Fatalf("after a refused move back: %d U%d, done %v", r, u, steps(order)[0].DoneAt)
	}

	// A connect: the cable it made is deleted, and the step names none again.
	done(order, 1)
	made := *steps(order)[1].CableID
	if _, err := undo(order, 1, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetCable(ctx, s.Read(), made); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the cable it made: %v", err)
	}
	if st := steps(order)[1]; st.DoneAt != nil || st.CableID != nil {
		t.Fatalf("connect taken back: %+v", st)
	}
	// Changed since it was made: refused, and the cable stays.
	done(order, 1)
	made = *steps(order)[1].CableID
	write(t, s, func(tx *sql.Tx) error {
		c, err := s.GetCable(ctx, tx, made)
		if err != nil {
			return err
		}
		in := c.CableInput
		in.Label = "WEB-SW"
		return s.UpdateCable(ctx, tx, made, c.Version, &in)
	})
	_, err = undo(order, 1, 0)
	refused(err, "changed_since")
	if _, err := s.GetCable(ctx, s.Read(), made); err != nil {
		t.Fatalf("the cable after a refusal: %v", err)
	}
	// Deleted since: refused too.
	write(t, s, func(tx *sql.Tx) error {
		c, err := s.GetCable(ctx, tx, made)
		if err != nil {
			return err
		}
		return s.DeleteCable(ctx, tx, made, c.Version)
	})
	_, err = undo(order, 1, 0)
	refused(err, "changed_since")

	// A note is marked not done.
	done(order, 2)
	if _, err := undo(order, 2, 0); err != nil || steps(order)[2].DoneAt != nil {
		t.Fatalf("note: %v", err)
	}

	// A disconnect is changed back by hand.
	var cable int64
	write(t, s, func(tx *sql.Tx) (err error) {
		cable, err = s.CreateCable(ctx, tx, &model.CableInput{Kind: "copper", Status: "connected", A: model.CableEnd{DeviceID: sw, Port: "Ethernet9"}})
		return err
	})
	cut := plan("Cut", model.WorkStepInput{Kind: "disconnect", CableID: &cable})
	done(cut, 0)
	if steps(cut)[0].Undoable {
		t.Fatal("a disconnect can be taken back")
	}
	_, err = undo(cut, 0, 0)
	refused(err, "cannot_undo")

	// The example's done steps made no change, and kept nothing to take it back with.
	shown := plan("Example", model.WorkStepInput{Kind: "move", DeviceID: &sw, RackID: &a02, PositionU: ptr(int64(40)), Face: "front"})
	write(t, s, func(tx *sql.Tx) error { return s.ExampleWorkDone(ctx, tx, shown, "example", model.Now()) })
	if steps(shown)[0].Undoable {
		t.Fatal("the example's move can be taken back")
	}
	_, err = undo(shown, 0, 0)
	refused(err, "cannot_undo")

	// Nothing is taken back of a work order called off.
	write(t, s, func(tx *sql.Tx) error {
		w, err := s.GetWorkOrder(ctx, tx, order)
		if err != nil {
			return err
		}
		return s.UpdateWorkOrder(ctx, tx, order, w.Version, &model.WorkOrderInput{Title: w.Title, Kind: w.Kind, State: "called_off"})
	})
	var ce *ClosedError
	if _, err := undo(order, 0, 0); !errors.As(err, &ce) {
		t.Fatalf("of a work order called off: %v", err)
	}
}
