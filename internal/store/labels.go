package store

import (
	"context"
	"database/sql"
	"strings"

	"github.com/kanggu12/dcimsum/internal/labels"
	"github.com/kanggu12/dcimsum/internal/model"
)

// The templates of labels.

// checkLabelTemplate tidies a template, and refuses one that nothing could be drawn from.
func (s *Store) checkLabelTemplate(ctx context.Context, tx *sql.Tx, in *model.LabelTemplateInput) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return &FieldError{Code: "required", Field: "name", Detail: "a template needs a name"}
	}
	labels.Tidy(&in.LabelDesign)
	if w := labels.Check(&in.LabelDesign); w != nil {
		return &FieldError{Code: "invalid", Field: w.Field, Detail: w.Detail}
	}
	if in.Logo != "" {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM text_pictures WHERE name = ?", strings.TrimPrefix(in.Logo, PicturePath)).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return &FieldError{Code: "not_found", Field: "logo", Detail: "there is no such picture"}
		}
	}
	return nil
}

// onlyStandard has no other template of the same things be their standard.
func onlyStandard(ctx context.Context, tx *sql.Tx, id int64, in *model.LabelTemplateInput) error {
	if !in.Standard {
		return nil
	}
	_, err := tx.ExecContext(ctx, "UPDATE label_templates SET standard = 0, version = version + 1, updated_at = ? WHERE entity = ? AND standard = 1 AND id <> ?", model.Now(), in.Entity, id)
	return err
}

// ListLabelTemplates are the stored templates, by what they are for and their names.
func (s *Store) ListLabelTemplates(ctx context.Context, q querier) ([]model.LabelTemplate, error) {
	return queryAll[model.LabelTemplate](ctx, q, selectFrom[model.LabelTemplate]("label_templates")+" ORDER BY entity, name, id")
}

// GetLabelTemplate is one of them.
func (s *Store) GetLabelTemplate(ctx context.Context, q querier, id int64) (*model.LabelTemplate, error) {
	return queryOne[model.LabelTemplate](ctx, q, selectFrom[model.LabelTemplate]("label_templates")+" WHERE id = ?", id)
}

// CreateLabelTemplate keeps a template.
func (s *Store) CreateLabelTemplate(ctx context.Context, tx *sql.Tx, in *model.LabelTemplateInput) (int64, error) {
	if err := s.checkLabelTemplate(ctx, tx, in); err != nil {
		return 0, err
	}
	id, err := insertRow(ctx, tx, "label_templates", in)
	if err != nil {
		return 0, err
	}
	return id, onlyStandard(ctx, tx, id, in)
}

// UpdateLabelTemplate replaces one if it is still at version.
func (s *Store) UpdateLabelTemplate(ctx context.Context, tx *sql.Tx, id, version int64, in *model.LabelTemplateInput) error {
	if err := s.checkLabelTemplate(ctx, tx, in); err != nil {
		return err
	}
	if err := updateRow(ctx, tx, "label_templates", id, version, in, func() (any, error) { return s.GetLabelTemplate(ctx, seen{tx}, id) }); err != nil {
		return err
	}
	return onlyStandard(ctx, tx, id, in)
}

// DeleteLabelTemplate takes one away.
func (s *Store) DeleteLabelTemplate(ctx context.Context, tx *sql.Tx, id, version int64) error {
	return deleteRow(ctx, tx, "label_templates", id, version, func() (any, error) { return s.GetLabelTemplate(ctx, seen{tx}, id) })
}

// The label printers.

func checkLabelPrinter(in *model.LabelPrinterInput) error {
	in.Name, in.Address = strings.TrimSpace(in.Name), strings.TrimSpace(in.Address)
	if in.Name == "" {
		return &FieldError{Code: "required", Field: "name", Detail: "a printer needs a name"}
	}
	if in.DPI == 0 {
		in.DPI = 203
	}
	if labels.PrinterAddress(in.Address) == "" {
		return &FieldError{Code: "invalid", Field: "address", Detail: "the printer's address or name, with :port for one that is not 9100"}
	}
	return nil
}

// ListLabelPrinters are the label printers by name.
func (s *Store) ListLabelPrinters(ctx context.Context, q querier) ([]model.LabelPrinter, error) {
	return queryAll[model.LabelPrinter](ctx, q, selectFrom[model.LabelPrinter]("label_printers")+" ORDER BY name, id")
}

// GetLabelPrinter is one of them.
func (s *Store) GetLabelPrinter(ctx context.Context, q querier, id int64) (*model.LabelPrinter, error) {
	return queryOne[model.LabelPrinter](ctx, q, selectFrom[model.LabelPrinter]("label_printers")+" WHERE id = ?", id)
}

// CreateLabelPrinter adds a printer.
func (s *Store) CreateLabelPrinter(ctx context.Context, tx *sql.Tx, in *model.LabelPrinterInput) (int64, error) {
	if err := checkLabelPrinter(in); err != nil {
		return 0, err
	}
	return insertRow(ctx, tx, "label_printers", in)
}

// UpdateLabelPrinter replaces one if it is still at version.
func (s *Store) UpdateLabelPrinter(ctx context.Context, tx *sql.Tx, id, version int64, in *model.LabelPrinterInput) error {
	if err := checkLabelPrinter(in); err != nil {
		return err
	}
	return updateRow(ctx, tx, "label_printers", id, version, in, func() (any, error) { return s.GetLabelPrinter(ctx, seen{tx}, id) })
}

// DeleteLabelPrinter takes one away.
func (s *Store) DeleteLabelPrinter(ctx context.Context, tx *sql.Tx, id, version int64) error {
	return deleteRow(ctx, tx, "label_printers", id, version, func() (any, error) { return s.GetLabelPrinter(ctx, seen{tx}, id) })
}
