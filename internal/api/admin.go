package api

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// registerAdmin declares what the pages that look after the installation need beyond the plain
// lists: the people the audit log names, for its filter.
func (s *Server) registerAdmin(api huma.API) {
	huma.Register(api, op("listAuditActors", http.MethodGet, "/audit/actors", operator, "Everyone who has entries in the audit log", "System"),
		func(ctx context.Context, _ *struct{}) (*List[store.AuditActor], error) {
			v, err := s.store.ListAuditActors(store.Operating(ctx), s.store.Read(), hiddenAudit(ctx)...)
			return listOf(s, ctx, v, err)
		})
}

// millisOf is a time from a query as Millis; the zero time, a parameter not sent, is 0.
func millisOf(t time.Time) model.Millis {
	if t.IsZero() {
		return 0
	}
	return model.Millis(t.UnixMilli())
}

// millisOrNil is t for an answer, null when it is not set.
func millisOrNil(t time.Time) *model.Millis {
	if t.IsZero() {
		return nil
	}
	m := millisOf(t)
	return &m
}
