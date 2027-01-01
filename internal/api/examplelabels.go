package api

import (
	"context"
	"database/sql"

	"github.com/kanggu12/dcimsum/internal/example"
	"github.com/kanggu12/dcimsum/internal/store"
)

// exampleLabels adds the templates of labels that the example's people made, and the picture of their company's mark.
func (s *Server) exampleLabels(ctx context.Context, tx *sql.Tx, note func(tx *sql.Tx, entity, action string, id int64, summary string, before, after any) error) error {
	data, small, err := store.CleanPhoto(example.Mark())
	if err != nil {
		return err
	}
	// It goes with the templates: a picture that nothing names is deleted in time.
	mark, err := s.store.CreateTextPicture(ctx, tx, data, small, store.ByExample)
	if err != nil {
		return err
	}
	for i, t := range example.Labels() {
		if i == 0 {
			t.Logo = mark.Src
		}
		id, err := s.store.CreateLabelTemplate(ctx, tx, &t)
		if err != nil {
			return err
		}
		if err := note(tx, "label_template", "create", id, t.Name, nil, t); err != nil {
			return err
		}
	}
	return nil
}
