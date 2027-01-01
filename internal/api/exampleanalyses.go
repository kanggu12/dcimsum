package api

import (
	"context"
	"database/sql"

	"github.com/kanggu12/dcimsum/internal/example"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// ExampleAnalyses writes down the root cause analyses of the example, once its machines have said what is wrong with them
// and what was: each is of issues that are there. They go with the example as all that it made.
func (s *Server) ExampleAnalyses(ctx context.Context) error {
	issues, _, err := s.store.ListIssues(ctx, s.store.Read(), store.IssueFilter{State: "all"})
	if err != nil {
		return err
	}
	returns, err := s.store.ListRMAs(ctx, s.store.Read(), store.RMAFilter{})
	if err != nil {
		return err
	}
	by := "example"
	if p := principal(ctx); p != nil && p.UserID != 0 {
		by = p.Actor()
	}
	for _, a := range example.Analyses(issues, s.zone()) {
		for _, r := range returns {
			if a.Return != "" && r.CaseNumber == a.Return {
				a.Actions[0].RMAID = &r.ID
			}
		}
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			id, err := s.store.CreateRCA(ctx, tx, &a.RCAInput)
			if err != nil {
				return nil, err
			}
			for _, l := range a.Lines {
				if err := s.store.AddRCAEntry(ctx, tx, id, *a.StartedAt+model.Millis(l.After.Milliseconds()), by, l.Text); err != nil {
					return nil, err
				}
			}
			made, err := s.writtenRCA(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			yes := true
			for _, e := range made.Entries {
				if e.Kind == "issue_opened" && e.DeviceName == a.First || e.Kind == "note" {
					if err := s.store.ChangeRCAEntry(ctx, tx, id, e.ID, store.RCAEntryChange{Pinned: &yes}); err != nil {
						return nil, err
					}
				}
			}
			if err := s.store.ExampleRCA(ctx, tx, id, a.Settled); err != nil {
				return nil, err
			}
			return &edit{Action: "create", Entity: "rca", ID: id, Summary: "example: " + made.Title, After: loggedRCA(made)}, nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
