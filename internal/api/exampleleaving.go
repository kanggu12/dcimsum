package api

import (
	"context"
	"database/sql"
	"time"

	"github.com/kanggu12/dcimsum/internal/example"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// exampleLeaving adds the parts of the example that go back to their makers and the devices that leave.
func (s *Server) exampleLeaving(ctx context.Context, tx *sql.Tx, note func(tx *sql.Tx, entity, action string, id int64, summary string, before, after any) error) error {
	if _, err := s.store.DeviceIDByName(ctx, store.Seen(tx), "bastion"); err == store.ErrNotFound {
		// Another example, without these machines.
		return nil
	}
	by := "example"
	if p := principal(ctx); p != nil && p.UserID != 0 {
		by = p.Actor()
	}
	zone, err := time.LoadLocation(s.settings.String("install.timezone"))
	if err != nil {
		zone = time.UTC
	}
	now := time.Now().In(zone)
	for _, r := range example.Returns(now) {
		for i, name := range r.Devices {
			id, err := s.store.DeviceIDByName(ctx, store.Seen(tx), name)
			if err != nil {
				return err
			}
			r.Items[i].DeviceID = &id
		}
		id, err := s.store.CreateRMA(ctx, tx, &r.RMAInput)
		if err != nil {
			return err
		}
		for _, n := range r.Notes {
			at := time.Date(now.Year(), now.Month(), now.Day()-n.Days, n.Hour, n.Minute, 0, 0, zone)
			if at.After(now) {
				at = now
			}
			if err := s.store.ExampleNote(ctx, tx, id, by, model.Millis(at.UnixMilli()), n.Text); err != nil {
				return err
			}
		}
		made, err := s.store.GetRMA(ctx, store.Seen(tx), id)
		if err != nil {
			return err
		}
		if err := note(tx, "rma", "create", id, made.Name, nil, r.RMAInput); err != nil {
			return err
		}
	}
	for _, d := range example.Disposals(now) {
		if d.Device != "" {
			id, err := s.store.DeviceIDByName(ctx, store.Seen(tx), d.Device)
			if err != nil {
				return err
			}
			d.DeviceID = &id
		}
		id, err := s.store.CreateDisposal(ctx, tx, &d.DisposalInput)
		if err != nil {
			return err
		}
		if err := note(tx, "disposal", "create", id, d.Name, nil, d.DisposalInput); err != nil {
			return err
		}
	}
	return nil
}
