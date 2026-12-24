package api

import (
	"context"
	"database/sql"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// registerViews declares the saved views: the filters of a list under a name, for oneself or for
// everybody. Anyone signed in keeps their own; what is in everybody's list is for an operator to put
// there, and for who saved it or an admin to change.
func (s *Server) registerViews(api huma.API) {
	type ViewsInput struct {
		Page string `query:"page" enum:",devices,racks,issues,audit" doc:"Only the views of this list."`
	}
	huma.Register(api, op("listViews", http.MethodGet, "/views", viewer, "List your saved views and those shared with everybody", "Views"),
		func(ctx context.Context, in *ViewsInput) (*List[model.SavedView], error) {
			v, err := s.store.ListViews(ctx, s.store.Read(), principal(ctx).UserID, in.Page)
			return listOf(s, ctx, v, err)
		})
	huma.Register(api, op("getView", http.MethodGet, "/views/{id}", viewer, "Get a saved view", "Views"),
		func(ctx context.Context, in *IDInput) (*One[model.SavedView], error) {
			v, err := s.store.GetView(ctx, s.store.Read(), principal(ctx).UserID, in.ID)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &One[model.SavedView]{ETag: etag(v.Version), Body: v}, nil
		})

	create := op("createView", http.MethodPost, "/views", viewer, "Save a view", "Views")
	create.DefaultStatus = http.StatusCreated
	huma.Register(api, create, func(ctx context.Context, in *CreateInput[model.SavedViewInput]) (*One[model.SavedView], error) {
		p := principal(ctx)
		if in.Body.Shared && !p.Everywhere(operator) {
			return nil, noSharing()
		}
		var out *model.SavedView
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			id, err := s.store.CreateView(ctx, tx, p.UserID, &in.Body)
			if err != nil {
				return nil, err
			}
			if out, err = s.store.GetView(ctx, store.Seen(tx), p.UserID, id); err != nil {
				return nil, err
			}
			return &edit{Action: "create", Entity: "view", ID: id, Summary: out.Name, After: out}, nil
		})
		if err != nil {
			return nil, err
		}
		return &One[model.SavedView]{ETag: etag(out.Version), Body: out}, nil
	})

	huma.Register(api, op("updateView", http.MethodPut, "/views/{id}", viewer, "Replace a saved view of yours, or as an admin a shared one", "Views"),
		func(ctx context.Context, in *WriteInput[model.SavedViewInput]) (*One[model.SavedView], error) {
			version, err := ifMatch(in.IfMatch)
			if err != nil {
				return nil, err
			}
			p := principal(ctx)
			var out *model.SavedView
			_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
				before, err := s.store.GetView(ctx, store.Seen(tx), p.UserID, in.ID)
				if err != nil {
					return nil, err
				}
				if !mayChange(p, before) {
					return nil, notYours()
				}
				// One that is shared already may keep its place when its owner is no operator any more.
				if in.Body.Shared && !before.Shared && !p.Everywhere(operator) {
					return nil, noSharing()
				}
				if err := s.store.UpdateView(ctx, tx, p.UserID, in.ID, version, &in.Body); err != nil {
					return nil, err
				}
				// Read as its owner: an admin who takes it out of everybody's list has it in theirs no more.
				if out, err = s.store.GetView(ctx, store.Seen(tx), before.UserID, in.ID); err != nil {
					return nil, err
				}
				return &edit{Action: "update", Entity: "view", ID: in.ID, Summary: out.Name, Before: before, After: out}, nil
			})
			if err != nil {
				return nil, err
			}
			return &One[model.SavedView]{ETag: etag(out.Version), Body: out}, nil
		})

	remove := op("deleteView", http.MethodDelete, "/views/{id}", viewer, "Delete a saved view of yours, or as an admin a shared one", "Views")
	remove.DefaultStatus = http.StatusNoContent
	huma.Register(api, remove, func(ctx context.Context, in *DeleteInput) (*Empty, error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		p := principal(ctx)
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			before, err := s.store.GetView(ctx, store.Seen(tx), p.UserID, in.ID)
			if err != nil {
				return nil, err
			}
			if !mayChange(p, before) {
				return nil, notYours()
			}
			if err := s.store.DeleteView(ctx, tx, p.UserID, in.ID, version); err != nil {
				return nil, err
			}
			return &edit{Action: "delete", Entity: "view", ID: in.ID, Summary: before.Name, Before: before}, nil
		})
		return nil, err
	})
}

// mayChange is whether a person may change a view they have in their lists.
func mayChange(p *auth.Principal, v *model.SavedView) bool {
	return v.UserID == p.UserID || v.Shared && p.Can(admin)
}

func notYours() *Problem {
	return problem(http.StatusForbidden, "", "Who saved this view can change it, and an admin.")
}

func noSharing() *Problem {
	return problem(http.StatusForbidden, "", "Sharing a view with everybody takes an operator.")
}
