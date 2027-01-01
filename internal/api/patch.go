package api

// The way a cable takes through patch panels.

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

func (s *Server) registerPatch(api huma.API) {
	type CableTraceInput struct {
		ID int64 `path:"id" minimum:"1"`
	}
	ct := op("traceCable", http.MethodGet, "/cables/{id}/trace", viewer, "Follow a cable through the patch panels it goes through, end to end", "Network")
	ct.Description += " The cables of the way in order, each from its near end to its far end. A patch panel with paired ports takes the way from a port to the other port of its pair; one without stops it."
	huma.Register(api, ct, func(ctx context.Context, in *CableTraceInput) (*One[model.Trace], error) {
		t, err := s.store.TraceCable(ctx, s.store.Read(), in.ID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &One[model.Trace]{Body: t}, nil
	})

	type PortTraceInput struct {
		ID   int64  `path:"id" minimum:"1"`
		Port string `query:"port" required:"true" minLength:"1" maxLength:"100" doc:"The port, in any spelling of its name."`
	}
	pt := op("tracePort", http.MethodGet, "/devices/{id}/trace", viewer, "Follow the cable in a port of a device to the far end of its way", "Network")
	pt.Description += " The way starts at the port. For a port of a patch panel with paired ports that has no cable, it is the way from the other port of the pair."
	huma.Register(api, pt, func(ctx context.Context, in *PortTraceInput) (*One[model.Trace], error) {
		t, err := s.store.TraceFrom(ctx, s.store.Read(), in.ID, in.Port)
		if errors.Is(err, store.ErrNotFound) {
			// The device may be there and the port empty: which of the two is said.
			if _, gone := s.store.GetDevice(ctx, s.store.Read(), in.ID); gone != nil {
				return nil, s.fail(ctx, gone)
			}
			return nil, problem(http.StatusNotFound, "not_found", "No cable is plugged into this port.")
		}
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &One[model.Trace]{Body: t}, nil
	})
}

// first is the first of some texts that is not empty.
func first(texts ...string) string {
	for _, t := range texts {
		if t != "" {
			return t
		}
	}
	return ""
}
