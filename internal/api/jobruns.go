package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/store"
)

// registerJobRuns declares the list of what a job did on each device. A job's summary is
// whatever its kind of work wrote at the end; the runs are there while it works and say the same
// thing for every kind that collects.
func (s *Server) registerJobRuns(api huma.API) {
	type JobRunsInput struct {
		ID     int64 `path:"id" minimum:"1"`
		Failed bool  `query:"failed" doc:"Only the runs that failed."`
		Limit  int   `query:"limit" minimum:"1" maximum:"1000" default:"100"`
		Offset int   `query:"offset" minimum:"0"`
	}
	huma.Register(api, op("listJobRuns", http.MethodGet, "/jobs/{id}/runs", viewer, "What a job did on each device, the newest first", "System"),
		func(ctx context.Context, in *JobRunsInput) (*List[store.JobRun], error) {
			q := s.store.Read()
			// A job that is not there is a 404, not an empty list: the page then says it is gone.
			if _, err := s.store.GetJob(ctx, q, in.ID); err != nil {
				return nil, s.fail(ctx, err)
			}
			items, total, err := s.store.ListJobRuns(ctx, q, in.ID, store.JobRunFilter{Failed: in.Failed, Limit: in.Limit, Offset: in.Offset})
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &List[store.JobRun]{Body: Page[store.JobRun]{Items: nonNil(items), Total: total}}, nil
		})
}
