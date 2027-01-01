package api

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// exampleWork adds the example's work orders: one planned for tomorrow, which puts a new GPU
// server into A08, and one done last week, which racked and cabled the staged one under it. The
// done one changed nothing the example's records do not already say. Both are given to whoever
// loads the example.
func (s *Server) exampleWork(ctx context.Context, tx *sql.Tx, note func(tx *sql.Tx, entity, action string, id int64, summary string, before, after any) error) error {
	id := func(name string) (int64, error) { return s.store.DeviceIDByName(ctx, store.Seen(tx), name) }
	like, err := id("gpu05")
	if err == store.ErrNotFound {
		// Another example, without these machines: it has no work orders either.
		return nil
	}
	if err != nil {
		return err
	}
	staged, err := id("gpu08")
	if err != nil {
		return err
	}
	leaf, err := id("leaf-a08")
	if err != nil {
		return err
	}
	have, err := s.store.GetStoredDevice(ctx, store.Seen(tx), staged)
	if err != nil {
		return err
	}
	a08 := have.RackID
	if a08 == nil {
		return nil
	}
	sibling, err := s.store.GetStoredDevice(ctx, store.Seen(tx), like)
	if err != nil {
		return err
	}
	// The person who loads the example does the work in it.
	var who *int64
	by := "example"
	if p := principal(ctx); p != nil && p.UserID != 0 {
		who, by = &p.UserID, p.Actor()
	}
	// Days and hours in the installation's own time, which setup has just set.
	zone, err := time.LoadLocation(s.settings.String("install.timezone"))
	if err != nil {
		zone = time.UTC
	}
	now := time.Now().In(zone)
	at := func(t time.Time) *model.Millis { m := model.Millis(t.UnixMilli()); return &m }

	add := func(in model.WorkOrderInput, steps []model.WorkStepInput) (int64, error) {
		id, err := s.store.CreateWorkOrder(ctx, tx, &in, by)
		if err != nil {
			return 0, err
		}
		channels, err := s.store.ListAlertChannels(ctx, store.Seen(tx))
		if err != nil {
			return 0, err
		}
		if err := s.store.LinkWork(ctx, tx, id, model.TicketIn(channels, in.TicketURL), by); err != nil {
			return 0, err
		}
		for i := range steps {
			if _, err := s.store.AddWorkStep(ctx, tx, id, &steps[i]); err != nil {
				return 0, err
			}
		}
		return id, note(tx, "work_order", "create", id, in.Title, nil, in)
	}

	// Tomorrow at ten, for two hours: a server like gpu05 goes in under gpu08.
	from := time.Date(now.Year(), now.Month(), now.Day()+1, 10, 0, 0, 0, zone)
	gpu := model.DeviceInput{Name: "gpu09", Kind: sibling.Kind, Status: "staged", RoleID: sibling.RoleID, RackID: a08, PositionU: ptrOf(int64(17)),
		HeightU: sibling.HeightU, Face: "front", FullDepth: sibling.FullDepth, Bays: 1, Bay: 1, WeightKG: sibling.WeightKG,
		RecordedManufacturer: sibling.RecordedManufacturer, RecordedModel: sibling.RecordedModel, Tags: model.Tags{},
		// What the API fills in for a device form left as it opens: the example is planned past it.
		SSHPort: 22, BMCProtocol: "auto", BMCTLS: "pin", StandSide: "auto", CollectEnabled: true, PDUPhases: 1}
	plan, err := add(model.WorkOrderInput{Title: "Install gpu09 at A08", Kind: "install", State: "planned", AssigneeID: who,
		StartsAt: at(from), EndsAt: at(from.Add(2 * time.Hour)), TicketURL: exampleTicketNext,
		Notes: fmt.Sprintf("[gpu08](/devices/%d) is through its burn-in. gpu09 goes in under it and stays **staged** until its own is done.\n\n"+
			"- [x] Rails and cables are in the store room\n- [ ] Two people for the lift\n- [ ] Burn-in started, and its end in the ticket\n\n"+
			"> [!WARNING]\n> With its GPUs it is too heavy for two people. Use the lift.\n\n"+
			"```bash\ndcimsum check gpu09\n```", staged)}, []model.WorkStepInput{
		{Kind: "note", Text: "Take the rails and a 2 m DAC cable from the store room."},
		{Kind: "install", Device: &gpu},
	})
	if err != nil {
		return err
	}
	// Its cable goes to the device the step before it puts in, which is on record once that is done.
	steps, err := s.store.WorkSteps(ctx, store.Seen(tx), plan)
	if err != nil {
		return err
	}
	if _, err := s.store.AddWorkStep(ctx, tx, plan, &model.WorkStepInput{Kind: "connect", Cable: &model.StepCable{
		CableInput: model.CableInput{Kind: "dac", Status: "connected", LengthM: ptrOf(2.0)},
		A:          model.StepEnd{StepID: steps[1].ID, Port: "eth0"}, B: &model.StepEnd{DeviceID: leaf, Port: "Ethernet5"}}}); err != nil {
		return err
	}

	// Last week: gpu08 came out of the store room, into A08, and onto its leaf switch.
	done, err := add(model.WorkOrderInput{Title: "Rack gpu08 for burn-in", Kind: "install", State: "planned", AssigneeID: who,
		TicketURL: exampleTicketEnded}, []model.WorkStepInput{
		{Kind: "note", Text: "Check the rails of A08 before the server goes in."},
		{Kind: "move", DeviceID: &staged, RackID: a08, PositionU: have.PositionU, Face: have.Face},
		{Kind: "connect", Cable: model.StepOf(&model.CableInput{Kind: "dac", Status: "connected", LengthM: ptrOf(2.0),
			A: model.CableEnd{DeviceID: staged, Port: "eth0"}, B: &model.CableEnd{DeviceID: leaf, Port: "Ethernet4"}})},
	})
	if err != nil {
		return err
	}
	// Its ticket was closed with it.
	if w, err := s.store.GetWorkOrder(ctx, store.Seen(tx), done); err != nil {
		return err
	} else if w.TicketID != nil {
		if err := s.store.SaveTicket(ctx, tx, *w.TicketID, &store.TicketNow{Read: true, State: "Done", StateID: "5", Phase: "done"}, model.Now()); err != nil {
			return err
		}
	}
	week := now.AddDate(0, 0, -6)
	return s.store.ExampleWorkDone(ctx, tx, done, by, model.Millis(time.Date(week.Year(), week.Month(), week.Day(), 14, 0, 0, 0, zone).UnixMilli()))
}

// ptrOf is a pointer to a copy of v.
func ptrOf[T any](v T) *T { return &v }
