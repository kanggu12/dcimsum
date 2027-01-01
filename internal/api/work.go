package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/alerts"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/outbound"
	"github.com/kanggu12/dcimsum/internal/store"
)

// WorkStepPath is a step of a work order, by the ids of both.
type WorkStepPath struct {
	ID   int64 `path:"id" minimum:"1"`
	Step int64 `path:"step" minimum:"1"`
}

// registerWork declares the work orders: work to be done at the racks, in steps. A step that
// changes the records is planned against the records as they are, and makes its change when it is
// marked done, as if it was made by hand, with its own entry in the audit log.
func (s *Server) registerWork(api huma.API) {
	type WorkListInput struct {
		State    []string `query:"state" enum:"draft,planned,under_way,done,called_off" doc:"Only those in these states."`
		Open     bool     `query:"open" doc:"Only those still to be done: neither done nor called off."`
		Mine     bool     `query:"mine" doc:"Only those the user who asks does."`
		Assignee int64    `query:"assignee" minimum:"0" doc:"Only those this user does."`
		Rack     int64    `query:"rack" minimum:"0" doc:"Only those with a step at this rack."`
		Q        string   `query:"q" maxLength:"200" doc:"Words that are each in the title, the ticket's address or the notes."`
		Limit    int      `query:"limit" minimum:"0" maximum:"1000" default:"200"`
		Offset   int      `query:"offset" minimum:"0"`
	}
	huma.Register(api, op("listWorkOrders", http.MethodGet, "/work-orders", viewer, "List work orders: those to be done first, the soonest first", "Work"),
		func(ctx context.Context, in *WorkListInput) (*List[model.WorkOrder], error) {
			f := store.WorkFilter{States: in.State, Open: in.Open, AssigneeID: in.Assignee, RackID: in.Rack, Query: in.Q, Limit: in.Limit, Offset: in.Offset}
			if in.Mine {
				f.AssigneeID = principal(ctx).UserID
			}
			items, total, err := s.store.ListWorkOrders(ctx, s.store.Read(), f)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &List[model.WorkOrder]{Body: Page[model.WorkOrder]{Items: nonNil(items), Total: total}}, nil
		})

	huma.Register(api, op("listWorkPeople", http.MethodGet, "/work-orders/people", viewer, "List the users a work order can be given to: operators and admins", "Work"),
		func(ctx context.Context, in *struct {
			All bool `query:"all" doc:"Also those whose account is disabled: the names of who made and did what is on record by their user names."`
		}) (*List[model.WorkPerson], error) {
			v, err := s.store.WorkPeople(ctx, s.store.Read(), in.All)
			return listOf(s, ctx, v, err)
		})

	huma.Register(api, op("getWorkOrder", http.MethodGet, "/work-orders/{id}", viewer, "Get a work order with its steps", "Work"),
		func(ctx context.Context, in *IDInput) (*One[model.WorkOrder], error) {
			w, err := s.workOrder(ctx, s.store.Read(), in.ID)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &One[model.WorkOrder]{ETag: etag(w.Version), Body: w}, nil
		})

	create := op("createWorkOrder", http.MethodPost, "/work-orders", operator, "Create a work order", "Work")
	create.DefaultStatus = http.StatusCreated
	huma.Register(api, create, func(ctx context.Context, in *CreateInput[model.WorkOrderInput]) (*One[model.WorkOrder], error) {
		ticket, err := s.checkTicket(ctx, &in.Body)
		if err != nil {
			return nil, err
		}
		var out *model.WorkOrder
		_, err = s.workChange(ctx, func(tx *sql.Tx) (*edit, error) {
			id, err := s.store.CreateWorkOrder(ctx, tx, &in.Body, principal(ctx).Actor())
			if err != nil {
				return nil, err
			}
			if err := s.store.LinkWork(ctx, tx, id, ticket, principal(ctx).Actor()); err != nil {
				return nil, err
			}
			if out, err = s.workOrder(ctx, tx, id); err != nil {
				return nil, err
			}
			return &edit{Action: "create", Entity: "work_order", ID: id, Summary: out.Title, After: out.WorkOrderInput}, nil
		})
		if err != nil {
			return nil, err
		}
		return &One[model.WorkOrder]{ETag: etag(out.Version), Body: out}, nil
	})

	huma.Register(api, op("updateWorkOrder", http.MethodPut, "/work-orders/{id}", operator, "Replace a work order, its steps aside", "Work"),
		func(ctx context.Context, in *WriteInput[model.WorkOrderInput]) (*One[model.WorkOrder], error) {
			version, err := ifMatch(in.IfMatch)
			if err != nil {
				return nil, err
			}
			ticket, err := s.checkTicket(ctx, &in.Body)
			if err != nil {
				return nil, err
			}
			var out *model.WorkOrder
			_, err = s.workChange(ctx, func(tx *sql.Tx) (*edit, error) {
				before, err := s.store.GetWorkOrder(ctx, store.Seen(tx), in.ID)
				if err != nil {
					return nil, err
				}
				if err := s.store.UpdateWorkOrder(ctx, tx, in.ID, version, &in.Body); err != nil {
					return nil, err
				}
				// The ticket it has stays while its address does, also when its channel is gone.
				if before.TicketID == nil || before.TicketURL != in.Body.TicketURL {
					if err := s.store.LinkWork(ctx, tx, in.ID, ticket, principal(ctx).Actor()); err != nil {
						return nil, err
					}
				}
				if out, err = s.workOrder(ctx, tx, in.ID); err != nil {
					return nil, err
				}
				x, y := changedFields(before.WorkOrderInput, out.WorkOrderInput)
				return &edit{Action: "update", Entity: "work_order", ID: in.ID, Summary: out.Title, Before: x, After: y}, nil
			})
			if err != nil {
				return nil, err
			}
			return &One[model.WorkOrder]{ETag: etag(out.Version), Body: out}, nil
		})

	type TicketInput struct {
		IDInput
		Body model.WorkTicketInput
	}
	ot := op("openWorkTicket", http.MethodPost, "/work-orders/{id}/ticket", operator, "Open a ticket for a work order in the Jira or the ServiceNow of an alert channel", "Work")
	ot.Description += " The work order is linked to it. One that has a ticket already gets no other."
	huma.Register(api, ot, func(ctx context.Context, in *TicketInput) (*One[model.WorkOrder], error) {
		if s.alerts == nil {
			return nil, problem(http.StatusConflict, "not_running", "This server does not send alerts.")
		}
		c, err := s.store.GetAlertChannel(ctx, s.store.Read(), in.Body.ChannelID)
		if errors.Is(err, store.ErrNotFound) || err == nil && (!model.OpensTickets(c.Kind) || !c.Enabled) {
			return nil, fieldProblem("channel_id", "invalid", "This is no channel that opens tickets, or it is turned off.")
		}
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		w, err := s.workOrder(ctx, s.store.Read(), in.ID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		if w.TicketURL != "" {
			return nil, problem(http.StatusConflict, "has_ticket", "The work order has a ticket already.")
		}
		t, err := s.alerts.WorkTicket(ctx, c.ID, w, principal(ctx).Actor())
		var refused *alerts.TicketError
		switch {
		case errors.As(err, &refused):
			p := problem(http.StatusBadGateway, "ticket_refused", "The ticket was not opened: "+refused.Error()+".")
			// What it said is for who may see where the channel goes.
			if u := principal(ctx); u == nil || u.Role != admin {
				p.Detail = "The ticket was not opened: " + refused.Result.Error + "."
			}
			return nil, p
		case errors.Is(err, alerts.ErrOpening):
			return nil, problem(http.StatusConflict, "has_ticket", "A ticket is being opened for the work order.")
		case err != nil:
			return nil, s.fail(ctx, err)
		}
		var out *model.WorkOrder
		if _, err := s.change(context.WithoutCancel(ctx), func(tx *sql.Tx) (*edit, error) {
			if out, err = s.workOrder(ctx, tx, in.ID); err != nil {
				return nil, err
			}
			return &edit{Action: "ticket", Entity: "work_order", ID: in.ID, Summary: out.Title + ": " + t.Key}, nil
		}); err != nil {
			return nil, err
		}
		return &One[model.WorkOrder]{ETag: etag(out.Version), Body: out}, nil
	})

	remove := op("deleteWorkOrder", http.MethodDelete, "/work-orders/{id}", operator, "Delete a work order with its steps", "Work")
	remove.DefaultStatus = http.StatusNoContent
	remove.Description += " What the steps that were done changed in the records stays changed."
	huma.Register(api, remove, func(ctx context.Context, in *DeleteInput) (*Empty, error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		_, err = s.workChange(ctx, func(tx *sql.Tx) (*edit, error) {
			before, err := s.workOrder(ctx, tx, in.ID)
			if err != nil {
				return nil, err
			}
			if err := s.store.DeleteWorkOrder(ctx, tx, in.ID, version); err != nil {
				return nil, err
			}
			return &edit{Action: "delete", Entity: "work_order", ID: in.ID, Summary: before.Title, Before: before}, nil
		})
		return nil, err
	})

	type StepCreateInput struct {
		ID      int64 `path:"id" minimum:"1"`
		Cables  bool  `query:"cables" doc:"A move to another rack: plan the steps for the cables of its device too, as planMoveCables does. It does nothing for any other step."`
		RawBody []byte
		Body    model.WorkStepInput
	}
	addStep := op("addWorkStep", http.MethodPost, "/work-orders/{id}/steps", operator, "Plan a step at the end of a work order", "Work")
	addStep.DefaultStatus = http.StatusCreated
	addStep.Description += " It is planned against the records as they are now, and changes nothing until it is marked done."
	huma.Register(api, addStep, func(ctx context.Context, in *StepCreateInput) (*One[model.WorkStep], error) {
		stepSwitches(in.RawBody, &in.Body)
		var out *model.WorkStep
		_, err := s.workChange(ctx, func(tx *sql.Tx) (*edit, error) {
			id, err := s.store.AddWorkStep(ctx, tx, in.ID, &in.Body)
			if err != nil {
				return nil, err
			}
			if out, err = s.store.GetWorkStep(ctx, store.Seen(tx), in.ID, id); err != nil {
				return nil, err
			}
			if in.Cables && len(out.Plugged) > 0 {
				if _, err := s.store.PlanMoveCables(ctx, tx, in.ID, id); err != nil {
					return nil, err
				}
				// Its number is another one now, with the disconnects before it.
				if out, err = s.store.GetWorkStep(ctx, store.Seen(tx), in.ID, id); err != nil {
					return nil, err
				}
			}
			return s.stepEdit(ctx, tx, "create", out, nil, out)
		})
		if err != nil {
			return nil, err
		}
		return &One[model.WorkStep]{ETag: etag(out.Version), Body: out}, nil
	})

	type StepsCreateInput struct {
		ID      int64 `path:"id" minimum:"1"`
		RawBody []byte
		Body    struct {
			Steps []model.WorkStepInput `json:"steps" minItems:"1" maxItems:"500" nullable:"false" doc:"The steps, in the order they are to be done."`
		}
	}
	addSteps := op("addWorkSteps", http.MethodPost, "/work-orders/{id}/steps/batch", operator, "Plan several steps at the end of a work order, all of them or none", "Work")
	addSteps.DefaultStatus = http.StatusCreated
	addSteps.Description += " Each is planned as addWorkStep plans one: ten new servers are ten install steps."
	huma.Register(api, addSteps, func(ctx context.Context, in *StepsCreateInput) (*List[model.WorkStep], error) {
		// Of each step's device, the switches that are on unless said otherwise.
		var raw struct {
			Steps []json.RawMessage `json:"steps"`
		}
		if json.Unmarshal(in.RawBody, &raw) == nil && len(raw.Steps) == len(in.Body.Steps) {
			for i := range raw.Steps {
				stepSwitches(raw.Steps[i], &in.Body.Steps[i])
			}
		}
		out := []model.WorkStep{}
		_, err := s.workChange(ctx, func(tx *sql.Tx) (*edit, error) {
			out = out[:0]
			ids, err := s.store.AddWorkSteps(ctx, tx, in.ID, in.Body.Steps)
			if err != nil {
				return nil, err
			}
			for _, id := range ids {
				st, err := s.store.GetWorkStep(ctx, store.Seen(tx), in.ID, id)
				if err != nil {
					return nil, err
				}
				out = append(out, *st)
			}
			return s.stepsAdded(ctx, tx, in.ID, out)
		})
		if err != nil {
			return nil, err
		}
		return &List[model.WorkStep]{Body: Page[model.WorkStep]{Items: out, Total: int64(len(out))}}, nil
	})

	cables := op("planMoveCables", http.MethodPost, "/work-orders/{id}/steps/{step}/cables", operator, "Plan the steps around a move for the cables its device has", "Work")
	cables.Description += " For a move to another rack that is not done: each cable that no step disconnects yet is disconnected before the move and connected again after it, to the port it was in. A power cable goes to the PDU of the new rack that stands for the one it was in (on the same side of the power, or else the same in their order by name), into its first free outlet; where there is none its far end is left open. The steps are changed as any others where a cable goes elsewhere."
	huma.Register(api, cables, func(ctx context.Context, in *WorkStepPath) (*One[model.WorkOrder], error) {
		var out *model.WorkOrder
		_, err := s.workChange(ctx, func(tx *sql.Tx) (*edit, error) {
			was, err := s.store.WorkSteps(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			if _, err := s.store.PlanMoveCables(ctx, tx, in.ID, in.Step); err != nil {
				return nil, err
			}
			if out, err = s.workOrder(ctx, tx, in.ID); err != nil {
				return nil, err
			}
			had := map[int64]bool{}
			for _, st := range was {
				had[st.ID] = true
			}
			var added []model.WorkStep
			for _, st := range out.StepList {
				if !had[st.ID] {
					added = append(added, st)
				}
			}
			return s.stepsAdded(ctx, tx, in.ID, added)
		})
		if err != nil {
			return nil, err
		}
		return &One[model.WorkOrder]{ETag: etag(out.Version), Body: out}, nil
	})

	type StepWriteInput struct {
		WorkStepPath
		IfMatch string `header:"If-Match" doc:"The version the change is made from: the ETag the step was read with. Required."`
		RawBody []byte
		Body    model.WorkStepInput
	}
	huma.Register(api, op("updateWorkStep", http.MethodPut, "/work-orders/{id}/steps/{step}", operator, "Plan a step again, against the records as they are now", "Work"),
		func(ctx context.Context, in *StepWriteInput) (*One[model.WorkStep], error) {
			version, err := ifMatch(in.IfMatch)
			if err != nil {
				return nil, err
			}
			stepSwitches(in.RawBody, &in.Body)
			var out *model.WorkStep
			_, err = s.workChange(ctx, func(tx *sql.Tx) (*edit, error) {
				before, err := s.store.GetWorkStep(ctx, store.Seen(tx), in.ID, in.Step)
				if err != nil {
					return nil, err
				}
				if err := s.store.UpdateWorkStep(ctx, tx, in.ID, in.Step, version, &in.Body); err != nil {
					return nil, err
				}
				if out, err = s.store.GetWorkStep(ctx, store.Seen(tx), in.ID, in.Step); err != nil {
					return nil, err
				}
				return s.stepEdit(ctx, tx, "update", out, before, out)
			})
			if err != nil {
				return nil, err
			}
			return &One[model.WorkStep]{ETag: etag(out.Version), Body: out}, nil
		})

	type StepTextInput struct {
		WorkStepPath
		IfMatch string `header:"If-Match" doc:"The version the change is made from: the ETag the step was read with. Required."`
		Body    struct {
			Text string `json:"text" maxLength:"10000" doc:"What is to be done, in words: all of a note, and what goes with any other step."`
		}
	}
	words := op("writeWorkStep", http.MethodPut, "/work-orders/{id}/steps/{step}/text", operator, "Change the words of a step that is not done", "Work")
	words.Description += " The rest of the step stays, with what changed in the records since it was planned. This is how a box of a checklist is ticked: `- [ ]` becomes `- [x]`."
	huma.Register(api, words, func(ctx context.Context, in *StepTextInput) (*One[model.WorkStep], error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		var out *model.WorkStep
		_, err = s.workChange(ctx, func(tx *sql.Tx) (*edit, error) {
			before, err := s.store.GetWorkStep(ctx, store.Seen(tx), in.ID, in.Step)
			if err != nil {
				return nil, err
			}
			if err := s.store.WriteWorkStep(ctx, tx, in.ID, in.Step, version, in.Body.Text); err != nil {
				return nil, err
			}
			if out, err = s.store.GetWorkStep(ctx, store.Seen(tx), in.ID, in.Step); err != nil {
				return nil, err
			}
			return s.stepEdit(ctx, tx, "update", out, before, out)
		})
		if err != nil {
			return nil, err
		}
		return &One[model.WorkStep]{ETag: etag(out.Version), Body: out}, nil
	})

	type StepDeleteInput struct {
		WorkStepPath
		IfMatch string `header:"If-Match" doc:"The version being deleted: the ETag the step was read with. Required."`
	}
	delStep := op("deleteWorkStep", http.MethodDelete, "/work-orders/{id}/steps/{step}", operator, "Delete a step that is not done", "Work")
	delStep.DefaultStatus = http.StatusNoContent
	huma.Register(api, delStep, func(ctx context.Context, in *StepDeleteInput) (*Empty, error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		_, err = s.workChange(ctx, func(tx *sql.Tx) (*edit, error) {
			before, err := s.store.GetWorkStep(ctx, store.Seen(tx), in.ID, in.Step)
			if err != nil {
				return nil, err
			}
			if err := s.store.DeleteWorkStep(ctx, tx, in.ID, in.Step, version); err != nil {
				return nil, err
			}
			// With the last one still to do gone, the work order is done.
			if _, err := s.store.FollowWorkOrder(ctx, tx, in.ID, false); err != nil {
				return nil, err
			}
			return s.stepEdit(ctx, tx, "delete", before, before, nil)
		})
		return nil, err
	})

	type StepOrderInput struct {
		ID      int64  `path:"id" minimum:"1"`
		IfMatch string `header:"If-Match" doc:"The version of the work order the order is changed from. Required."`
		Body    struct {
			Steps []int64 `json:"steps" minItems:"1" maxItems:"1000" nullable:"false" doc:"The ids of all the steps, in their new order."`
		}
	}
	huma.Register(api, op("orderWorkSteps", http.MethodPost, "/work-orders/{id}/steps/order", operator, "Put the steps of a work order in another order", "Work"),
		func(ctx context.Context, in *StepOrderInput) (*One[model.WorkOrder], error) {
			version, err := ifMatch(in.IfMatch)
			if err != nil {
				return nil, err
			}
			var out *model.WorkOrder
			_, err = s.workChange(ctx, func(tx *sql.Tx) (*edit, error) {
				before, err := s.store.WorkSteps(ctx, store.Seen(tx), in.ID)
				if err != nil {
					return nil, err
				}
				if err := s.store.OrderWorkSteps(ctx, tx, in.ID, version, in.Body.Steps); err != nil {
					return nil, err
				}
				if out, err = s.workOrder(ctx, tx, in.ID); err != nil {
					return nil, err
				}
				was := make([]int64, len(before))
				for i, st := range before {
					was[i] = st.ID
				}
				return &edit{Action: "update", Entity: "work_order", ID: in.ID, Summary: out.Title, Before: map[string]any{"steps": was}, After: map[string]any{"steps": in.Body.Steps}}, nil
			})
			if err != nil {
				return nil, err
			}
			return &One[model.WorkOrder]{ETag: etag(out.Version), Body: out}, nil
		})

	type StepDoneInput struct {
		WorkStepPath
		IfMatch string `header:"If-Match" doc:"The version of the step as it was read. Required: of two people who mark it at once, the second is told it is done."`
		Body    *struct {
			Anyway bool `json:"anyway,omitempty" doc:"Do it although the records changed since it was planned, and put a device there although another one takes some of those units."`
		}
	}
	do := op("doWorkStep", http.MethodPost, "/work-orders/{id}/steps/{step}/done", operator, "Mark a step done, which makes its change in the records", "Work")
	do.Description += " The change is made as if by hand, with its own entry in the audit log. When the records changed since the step was planned, nothing is done and the answer, records_changed, has the step with what changed in current; anyway does it all the same."
	huma.Register(api, do, func(ctx context.Context, in *StepDoneInput) (*One[model.WorkStep], error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		anyway := in.Body != nil && in.Body.Anyway
		var out *model.WorkStep
		var made []*edit
		err = s.store.Write(ctx, func(tx *sql.Tx) error {
			made = nil
			st, err := s.store.GetWorkStep(ctx, store.Seen(tx), in.ID, in.Step)
			if err != nil {
				return err
			}
			// Not even anyway connects a cable to a device that is not in yet.
			if st.DoneAt == nil && st.Version == version && len(st.WaitsFor) > 0 {
				first := st.WaitsFor[0]
				p := problem(http.StatusConflict, "step_first", fmt.Sprintf("Step %d puts in %s, and is done first. Nothing was done.", first.Seq, first.Name))
				p.Current = st
				return p
			}
			// One that someone else marked a moment ago is not looked at again: the claim says so.
			if st.DoneAt == nil && st.Version == version && len(st.Changes) > 0 && !anyway {
				p := problem(http.StatusConflict, "records_changed", "The records changed since the step was planned: "+changeWords(st.Changes)+" Nothing was done.")
				p.Current = st
				return p
			}
			if err := s.store.ClaimWorkStep(ctx, tx, in.ID, in.Step, version, principal(ctx).Actor()); err != nil {
				return err
			}
			if made, err = s.applyStep(ctx, tx, st, anyway); err != nil {
				return err
			}
			if _, err := s.store.FollowWorkOrder(ctx, tx, in.ID, false); err != nil {
				return err
			}
			if out, err = s.store.GetWorkStep(ctx, store.Seen(tx), in.ID, in.Step); err != nil {
				return err
			}
			done, err := s.stepEdit(ctx, tx, "done", out, nil, nil)
			if err != nil {
				return err
			}
			made = append(made, done)
			for _, e := range made {
				if err := s.audit(ctx, tx, e); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return nil, s.fail(ctx, workProblem(err))
		}
		s.told(in.ID, made)
		return &One[model.WorkStep]{ETag: etag(out.Version), Body: out}, nil
	})

	type StepUndoInput struct {
		WorkStepPath
		IfMatch string `header:"If-Match" doc:"The version of the step as it was read. Required."`
	}
	undo := op("undoWorkStep", http.MethodPost, "/work-orders/{id}/steps/{step}/undo", operator, "Take back a step that is done", "Work")
	undo.Description += " A note is marked not done. A move puts its device back where it stood, and a connect deletes the cable it made, while the records are as the step left them (the step's undoable says so); otherwise the answer is changed_since and nothing is done. Any other step is changed back by hand (cannot_undo). Each change is in the audit log, as by hand."
	huma.Register(api, undo, func(ctx context.Context, in *StepUndoInput) (*One[model.WorkStep], error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		var out *model.WorkStep
		var made []*edit
		err = s.store.Write(ctx, func(tx *sql.Tx) error {
			made = nil
			// The device goes back as the step moved it: written as by someone who is not an admin.
			planned, err := s.asPlanned(ctx, tx, &model.WorkStep{WorkOrderID: in.ID})
			if err != nil {
				return err
			}
			back, err := s.store.UndoWorkStep(planned, tx, in.ID, in.Step, version)
			if err != nil {
				return err
			}
			switch {
			case back.Device != nil:
				a, err := s.store.GetDevice(ctx, store.Seen(tx), back.Device.ID)
				if err != nil {
					return err
				}
				x, y := changedFields(back.Device, a)
				made = append(made, &edit{Action: "move", Entity: "device", ID: a.ID, Summary: a.Name, Before: []any{x}, After: []any{y}})
			case back.Cable != nil:
				made = append(made, &edit{Action: "delete", Entity: "cable", ID: back.Cable.ID, Summary: back.Cable.EndNames(":"), Before: back.Cable})
			}
			if _, err := s.store.FollowWorkOrder(ctx, tx, in.ID, true); err != nil {
				return err
			}
			if out, err = s.store.GetWorkStep(ctx, store.Seen(tx), in.ID, in.Step); err != nil {
				return err
			}
			e, err := s.stepEdit(ctx, tx, "undo", out, nil, nil)
			if err != nil {
				return err
			}
			made = append(made, e)
			for _, e := range made {
				if err := s.audit(ctx, tx, e); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return nil, s.fail(ctx, workProblem(err))
		}
		s.told(in.ID, made)
		return &One[model.WorkStep]{ETag: etag(out.Version), Body: out}, nil
	})
}

// workChange is change for work orders: a change to what is over is a conflict, said as one before
// the error is made a problem.
func (s *Server) workChange(ctx context.Context, fn func(tx *sql.Tx) (*edit, error)) (*edit, error) {
	return s.change(ctx, func(tx *sql.Tx) (*edit, error) {
		e, err := fn(tx)
		return e, workProblem(err)
	})
}

// workOrder is a work order with its steps.
func (s *Server) workOrder(ctx context.Context, q store.Reader, id int64) (*model.WorkOrder, error) {
	w, err := s.store.GetWorkOrder(ctx, q, id)
	if err != nil {
		return nil, err
	}
	if w.StepList, err = s.store.WorkSteps(ctx, q, id); err != nil {
		return nil, err
	}
	return w, nil
}

// stepEdit is the audit entry of a change to a step, under its work order's title.
func (s *Server) stepEdit(ctx context.Context, tx *sql.Tx, action string, st, before, after *model.WorkStep) (*edit, error) {
	w, err := s.store.GetWorkOrder(ctx, store.Seen(tx), st.WorkOrderID)
	if err != nil {
		return nil, err
	}
	e := &edit{Action: action, Entity: "work_step", ID: st.ID, Summary: w.Title + ": " + strconv.FormatInt(st.Seq, 10) + ". " + stepWords(st)}
	if before != nil {
		e.Before = before.WorkStepInput
	}
	if after != nil {
		e.After = after.WorkStepInput
	}
	return e, nil
}

// stepsAdded is the audit entry of several steps planned at once: one, that says each of them.
func (s *Server) stepsAdded(ctx context.Context, tx *sql.Tx, order int64, added []model.WorkStep) (*edit, error) {
	w, err := s.store.GetWorkOrder(ctx, store.Seen(tx), order)
	if err != nil {
		return nil, err
	}
	words := make([]string, len(added))
	for i := range added {
		words[i] = strconv.FormatInt(added[i].Seq, 10) + ". " + stepWords(&added[i])
	}
	return &edit{Action: "update", Entity: "work_order", ID: order, Summary: w.Title, After: map[string]any{"steps_added": words}}, nil
}

// stepWords is a step in a few words, for the audit log and the calendar.
func stepWords(st *model.WorkStep) string {
	switch st.Kind {
	case "note":
		return firstLine(st.Text)
	case "move":
		if st.To != nil {
			return "move " + st.Subject + " to " + placeOf(st.To)
		}
	case "install":
		if st.To != nil {
			return "put in " + st.Subject + " at " + placeOf(st.To)
		}
		return "put in " + st.Subject
	case "remove":
		return "take out " + st.Subject
	case "connect":
		return "connect " + st.Subject
	case "disconnect":
		return "disconnect " + st.Subject
	}
	return st.Kind + " " + st.Subject
}

// placeOf is a place in words, R03 U12.
func placeOf(p *model.StepPlace) string {
	if p.PositionU == nil {
		return p.RackName
	}
	return p.RackName + " U" + strconv.FormatInt(*p.PositionU, 10)
}

// firstLine is the first line of a text, cut to a length a list shows.
func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if r := []rune(s); len(r) > 80 {
		return string(r[:79]) + "..."
	}
	return s
}

// changeWords are the changes of a step in sentences.
func changeWords(list []model.StepChange) string {
	words := make([]string, len(list))
	for i, c := range list {
		words[i] = c.Detail
	}
	return strings.Join(words, " ")
}

// asPlanned is ctx for the writes that a step's plan makes. Anyone who may change the records plans
// a step and changes it, also after an admin looked at it, and an admin who marks it done says
// that the work was done at the rack, not that the addresses of a device it makes are right, nor
// the room it moves one to, which can give the device another credential. So the plan is written
// as by someone who is not an admin: an address in it, or another credential, waits for an admin
// to confirm it on the device, as when an operator writes the device by hand. The device names
// the work order as whose change waits.
func (s *Server) asPlanned(ctx context.Context, tx *sql.Tx, st *model.WorkStep) (context.Context, error) {
	// The work order's title is how people know it; the step has no name of its own.
	w, err := s.store.GetWorkOrder(ctx, store.Seen(tx), st.WorkOrderID)
	if err != nil {
		return nil, err
	}
	// Admin is false: the writer's role is not the planner's, and the planner is not on record.
	return store.WithWriter(ctx, store.Writer{Name: "Work order " + strconv.Quote(w.Title)}), nil
}

// told tells open pages of what a write changed, and that the audit log has new entries.
func (s *Server) told(order int64, list []*edit) {
	for _, e := range list {
		s.events.Changed(e.Entity, e.ID)
		if e.Action == "circuit" {
			// The circuits list their PDUs, and the power page is built of them.
			s.events.Changed("power_circuit", 0)
		}
	}
	s.events.Changed("work_order", order)
	s.audited()
}

// applyStep makes the change of a step in the records, as the person would have made it by hand,
// and gives the audit entries of what it changed. What is gone since the step was planned is not
// there to change: the step is marked done without it, which anyway said to do.
func (s *Server) applyStep(ctx context.Context, tx *sql.Tx, st *model.WorkStep, anyway bool) ([]*edit, error) {
	// The change is the plan's, written as by someone who is not an admin, whoever marks it done.
	ctx, err := s.asPlanned(ctx, tx, st)
	if err != nil {
		return nil, err
	}
	// Its device goes into the units that whoever planned the step reserved for it.
	mine, err := s.store.StepReservations(ctx, tx, st.ID)
	if err != nil {
		return nil, err
	}
	ctx = store.ForReservations(ctx, mine)
	switch st.Kind {
	case "move":
		if st.DeviceID == nil || st.RackID == nil {
			return nil, nil
		}
		d, err := s.store.GetDevice(ctx, store.Seen(tx), *st.DeviceID)
		if err != nil {
			return nil, err
		}
		m := store.Move{ID: d.ID, Version: d.Version, RackID: st.RackID, PositionU: st.PositionU, Face: st.Face, Bays: d.Bays, Bay: d.Bay}
		if err := s.store.MoveDevices(ctx, tx, []store.Move{m}, anyway); err != nil {
			return nil, inStep("", err)
		}
		a, err := s.store.GetDevice(ctx, store.Seen(tx), d.ID)
		if err != nil {
			return nil, err
		}
		x, y := changedFields(d, a)
		return []*edit{{Action: "move", Entity: "device", ID: d.ID, Summary: d.Name, Before: []any{x}, After: []any{y}}}, nil
	case "install":
		if st.Device == nil {
			return nil, nil
		}
		in := *st.Device
		// The rack it was planned for, unless that is gone.
		in.RackID = st.RackID
		if in.RackID == nil {
			in.PositionU = nil
		}
		id, err := s.store.CreateDevice(ctx, tx, &in, anyway)
		if err != nil {
			return nil, inStep("device.", err)
		}
		if err := s.store.SetStepMade(ctx, tx, st.ID, &id, nil); err != nil {
			return nil, err
		}
		out, err := s.store.GetDevice(ctx, store.Seen(tx), id)
		if err != nil {
			return nil, err
		}
		return []*edit{{Action: "create", Entity: "device", ID: id, Summary: out.Name, After: out}}, nil
	case "remove":
		if st.DeviceID == nil {
			return nil, nil
		}
		d, err := s.store.GetDevice(ctx, store.Seen(tx), *st.DeviceID)
		if err != nil {
			return nil, err
		}
		if st.DeleteRecord {
			if err := s.store.DeleteDevice(ctx, tx, d.ID, d.Version, true); err != nil {
				return nil, err
			}
			return []*edit{{Action: "delete", Entity: "device", ID: d.ID, Summary: d.Name, Before: d}}, nil
		}
		// Out of the rack, its cables come out with it: each is deleted as by hand.
		var out []*edit
		refs, err := s.store.DeviceCables(ctx, tx, d.ID)
		if err != nil {
			return nil, err
		}
		for _, r := range refs {
			c, err := s.store.GetCable(ctx, store.Seen(tx), r.ID)
			if err != nil {
				return nil, err
			}
			if err := s.store.DeleteCable(ctx, tx, c.ID, c.Version); err != nil {
				return nil, err
			}
			out = append(out, &edit{Action: "delete", Entity: "cable", ID: c.ID, Summary: c.EndNames(":"), Before: c})
		}
		// A PDU is unplugged too: on the circuit still, it stood there beside the one put in its place.
		circuit, err := s.store.PDUCircuit(ctx, tx, d.ID)
		if err != nil {
			return nil, err
		}
		if circuit != nil {
			if err := s.store.SetPDUCircuit(ctx, tx, d.ID, nil); err != nil {
				return nil, err
			}
			out = append(out, &edit{Action: "circuit", Entity: "device", ID: d.ID, Summary: d.Name,
				Before: map[string]*int64{"circuit_id": circuit}, After: map[string]*int64{"circuit_id": nil}})
		}
		stored, err := s.store.GetStoredDevice(ctx, store.Seen(tx), d.ID)
		if err != nil {
			return nil, err
		}
		in := stored.DeviceInput
		in.RackID, in.PositionU, in.Status = nil, nil, "offline"
		if err := s.store.UpdateDevice(ctx, tx, d.ID, stored.Version, &in, true); err != nil {
			return nil, err
		}
		a, err := s.store.GetDevice(ctx, store.Seen(tx), d.ID)
		if err != nil {
			return nil, err
		}
		x, y := changedFields(d, a)
		return append(out, &edit{Action: "update", Entity: "device", ID: d.ID, Summary: d.Name, Before: x, After: y}), nil
	case "connect":
		if st.Cable == nil {
			return nil, nil
		}
		// A device at one of its ends that is gone leaves nothing to connect: the step is done
		// without the cable, as a disconnect of a cable that is gone is.
		for _, e := range st.Cable.Ends() {
			ok, err := s.store.DeviceThere(ctx, tx, e.DeviceID)
			if err != nil || !ok {
				return nil, err
			}
		}
		id, err := s.store.CreateCable(ctx, tx, st.Cable.Plain())
		if err != nil {
			return nil, inStep("cable.", err)
		}
		if err := s.store.SetStepMade(ctx, tx, st.ID, nil, &id); err != nil {
			return nil, err
		}
		c, err := s.store.GetCable(ctx, store.Seen(tx), id)
		if err != nil {
			return nil, err
		}
		return []*edit{{Action: "create", Entity: "cable", ID: id, Summary: c.EndNames(":"), After: c}}, nil
	case "disconnect":
		if st.CableID == nil {
			return nil, nil
		}
		c, err := s.store.GetCable(ctx, store.Seen(tx), *st.CableID)
		if err != nil {
			return nil, err
		}
		if err := s.store.DeleteCable(ctx, tx, c.ID, c.Version); err != nil {
			return nil, err
		}
		return []*edit{{Action: "delete", Entity: "cable", ID: c.ID, Summary: c.EndNames(":"), Before: c}}, nil
	}
	return nil, nil
}

// inStep names the field of an error from making a step's change as the step's own: the unit of a
// moved device is position_u, the name of a new one device.name.
func inStep(prefix string, err error) error {
	var fe *store.FieldError
	if !errors.As(err, &fe) {
		return err
	}
	c := *fe
	c.Field = prefix + strings.TrimPrefix(c.Field, "items[0].")
	return &c
}

// checkTicket checks the address of a work order's ticket, or the key that stands in its place, and finds the ticket
// when it is in the system of a channel. Any other is only a link: nothing is sent there, so the address of this server
// itself is one too.
func (s *Server) checkTicket(ctx context.Context, in *model.WorkOrderInput) (*model.Ticket, error) {
	in.TicketURL = strings.TrimSpace(in.TicketURL)
	if in.TicketURL == "" {
		return nil, nil
	}
	channels, err := s.store.ListAlertChannels(ctx, s.store.Read())
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	if t := model.TicketIn(channels, in.TicketURL); t != nil {
		in.TicketURL = t.URL
		return t, nil
	}
	if _, err := outbound.CheckURL(in.TicketURL, true); err != nil {
		if !strings.Contains(in.TicketURL, "/") {
			// A key, and none of the channels that are on is to a system that has such keys.
			return nil, fieldProblem("ticket_url", "invalid", "No alert channel that is on opens tickets with such a key. The address of the ticket goes here as well.")
		}
		return nil, fieldProblem("ticket_url", "invalid", err.Error())
	}
	return nil, nil
}

// workProblem says a change to what is over as a conflict; any other error is left as it is.
func workProblem(err error) error {
	var c *store.ClosedError
	if errors.As(err, &c) {
		return problem(http.StatusConflict, "closed", strings.ToUpper(c.Detail[:1])+c.Detail[1:]+".")
	}
	// A step that is not taken back says why, by its own code; written out, which the test of the
	// codes that are listed reads.
	var u *store.UndoError
	if errors.As(err, &u) {
		p := problem(http.StatusConflict, "cannot_undo", strings.ToUpper(u.Detail[:1])+u.Detail[1:]+". Nothing was changed.")
		switch u.Code {
		case "changed_since":
			p.Code = "changed_since"
		case "not_done":
			p.Code = "not_done"
		}
		return p
	}
	return err
}

// stepSwitches turns on the switches of a step's new device that are on unless said otherwise,
// when the request left them out, as switchesOn does for a device of its own.
func stepSwitches(raw []byte, in *model.WorkStepInput) {
	if in.Device == nil {
		return
	}
	var keys map[string]json.RawMessage
	if json.Unmarshal(raw, &keys) != nil {
		return
	}
	switchesOn(keys["device"], in.Device)
}
