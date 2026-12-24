package store

import (
	"context"
	"database/sql"
	"testing"
)

// Where something stood that was deleted before anybody noted it is in the audit log, with its end.
func TestLastPlaceOfWhatIsGone(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	write(t, s, func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO audit (at, actor, action, entity, entity_id, summary, before) VALUES (1, 'a', 'device.delete', 'device', 900, 'x', '{\"room_id\":7,\"team_id\":null}'), (2, 'a', 'rack.delete', 'rack', 901, 'y', '{\"room_id\":8,\"team_id\":3}'), (3, 'a', 'device.delete', 'device', 902, 'z', '[1]')"); err != nil {
			return err
		}
		for _, c := range []struct {
			kind       string
			id         int64
			room, team int64
		}{{"device", 900, 7, 0}, {"rack", 901, 8, 3}, {"device", 902, 0, 0}, {"device", 903, 0, 0}} {
			room, team, err := lastPlace(ctx, tx, c.kind, c.id)
			if err != nil {
				return err
			}
			if deref64(room) != c.room || deref64(team) != c.team {
				t.Errorf("%s %d: %v %v", c.kind, c.id, room, team)
			}
		}
		return nil
	})
}

func deref64(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}
