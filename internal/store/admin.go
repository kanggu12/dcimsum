package store

import (
	"context"

	"github.com/kanggu12/dcimsum/internal/model"
)

// AuditActor is someone who has entries in the audit log, for the log's "who" filter.
type AuditActor struct {
	UserID int64 `json:"user_id"`
	// Name is the user's name now, or the name the log last wrote for a user who was deleted.
	Name string `json:"name"`
	// Entries counts their entries; LastAt is the newest one.
	Entries int64        `json:"entries"`
	LastAt  model.Millis `json:"last_at"`
}

// ListAuditActors lists everyone who changed something, the most recent first. The users
// list is for admins only, but operators read the audit log too and need to narrow it by
// person; this names only the people the log already names. Entries of the hidden entities
// are not counted, so that whoever may not read them does not learn of them here either.
func (s *Store) ListAuditActors(ctx context.Context, q querier, hidden ...string) ([]AuditActor, error) {
	where, args := "", []any{}
	for _, e := range hidden {
		where, args = where+" AND a.entity <> ?", append(args, e)
	}
	// From the index that holds all it reads. With no kind left out (an admin's list) the planner
	// took the smaller index of people instead and read each entry for its time and name: 420 ms
	// over 360,000 entries, against 34 ms from this one.
	rows, err := q.QueryContext(ctx, `SELECT a.user_id, COALESCE(u.username, max(a.actor)), count(*), max(a.at)
		FROM audit a INDEXED BY audit_actors LEFT JOIN users u ON u.id = a.user_id
		WHERE a.user_id IS NOT NULL`+where+`
		GROUP BY a.user_id ORDER BY max(a.at) DESC, a.user_id`, args...)
	if err != nil {
		return nil, err
	}
	out := []AuditActor{}
	for rows.Next() {
		var a AuditActor
		if err := rows.Scan(&a.UserID, &a.Name, &a.Entries, &a.LastAt); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, a)
	}
	return out, closeRows(rows)
}
