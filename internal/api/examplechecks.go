package api

import (
	"context"
	"database/sql"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// exampleChecks adds the example's checks of racks at the racks: A06 some forty days ago and A01
// twelve days ago, where every device was as recorded, and A08 three days ago, where the label of
// gpu05 had another serial than its record. That finding is not settled, for the drift page to
// show it.
func (s *Server) exampleChecks(ctx context.Context, tx *sql.Tx, note func(tx *sql.Tx, entity, action string, id int64, summary string, before, after any) error) error {
	// The person who loads the example went through the racks.
	by := "example"
	if p := principal(ctx); p != nil && p.UserID != 0 {
		by = p.Actor()
	}
	zone, err := time.LoadLocation(s.settings.String("install.timezone"))
	if err != nil {
		zone = time.UTC
	}
	now := time.Now().In(zone)
	// A rack by a device in it: the example's racks are named by their devices' places.
	rackOf := func(device string) (int64, int64, error) {
		id, err := s.store.DeviceIDByName(ctx, store.Seen(tx), device)
		if err != nil {
			return 0, 0, err
		}
		d, err := s.store.GetStoredDevice(ctx, store.Seen(tx), id)
		if err != nil || d.RackID == nil {
			return 0, 0, err
		}
		return *d.RackID, id, nil
	}
	for _, c := range []struct {
		device, finding string
		days, hour      int
	}{
		{"cn060", "", 41, 10},
		{"cn001", "", 12, 15},
		{"gpu05", "gpu05", 3, 11},
	} {
		rack, dev, err := rackOf(c.device)
		if err == store.ErrNotFound {
			// Another example, without these machines: it has no checks either.
			return nil
		}
		if err != nil {
			return err
		}
		if rack == 0 {
			continue
		}
		id, _, err := s.store.StartCheck(ctx, tx, rack, by)
		if err != nil {
			return err
		}
		if c.finding != "" {
			m := model.CheckMark{Verdict: "different", Serial: "7HX2K93",
				Note: "The label has another serial than the record: the board was replaced under warranty."}
			if _, err := s.store.MarkDevice(ctx, tx, id, dev, 0, &m, by); err != nil {
				return err
			}
		}
		if err := s.store.EndCheck(ctx, tx, id, "as_recorded", by); err != nil {
			return err
		}
		day := now.AddDate(0, 0, -c.days)
		if err := s.store.DateCheck(ctx, tx, id, model.Millis(time.Date(day.Year(), day.Month(), day.Day(), c.hour, 0, 0, 0, zone).UnixMilli())); err != nil {
			return err
		}
		// Recorded as the example's own: its removal takes these with their racks, and a check
		// someone made of an example rack is told apart from them, and stops it.
		if err := s.store.AddExampleItem(ctx, tx, "rack_check", id); err != nil {
			return err
		}
		got, err := s.store.GetCheck(ctx, store.Seen(tx), id)
		if err != nil {
			return err
		}
		if err := note(tx, "rack_check", "end", id, got.RackName+": "+foundWords(got), nil, map[string]any{
			"as_recorded": got.AsRecorded, "missing": got.Missing, "different": got.Different, "added": got.Added}); err != nil {
			return err
		}
	}
	return nil
}
