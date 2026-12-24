package store

import (
	"context"
	"database/sql"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// A service may take everything but what is said to one of its tickets: that one was archived, closed for good, or moved
// to where dcimsum may not write. Such a refusal is the ticket's and not the channel's. It is told again by itself from
// hour to hour, and what there is to say of other issues does not wait for it. Nothing more is kept for that than the
// log has: a ticket refuses while the last message that was tried at it did not arrive for a reason of its own.

// refusals are the reasons that are of one ticket, and passing the answers that are of the service as a whole although
// they come with one of these: it is busy, or something in front of it has lost it.
var (
	refusals = []string{"permission", "status", "recipient"}
	passing  = []int64{408, 425, 429, 502, 503, 504}
)

// Refusal is whether a message that did not arrive was refused for what it is about. A sign-in that is refused and a
// service that is not there are of the whole channel.
func Refusal(class string, status int64) bool {
	return slices.Contains(refusals, class) && !slices.Contains(passing, status)
}

// refusal is the same in SQL, of a message s.
func refusal(s string) string {
	list := make([]string, len(passing))
	for i, n := range passing {
		list[i] = strconv.FormatInt(n, 10)
	}
	return s + ".error IN ('" + strings.Join(refusals, "', '") + "') AND ifnull(" + s + ".status, 0) NOT IN (" + strings.Join(list, ", ") + ")"
}

// refusing is the SQL for a message s that did not arrive at its ticket k, which has taken nothing since.
var refusing = "s.state = 'failed' AND s.tried_at IS NOT NULL AND k.ticket_key <> '' AND k.gone = 0 AND " + refusal("s") +
	" AND NOT EXISTS (SELECT 1 FROM alert_sends n WHERE n.ticket_id = s.ticket_id AND n.tried_at > s.tried_at)"

// tryRefused is how long such a ticket is left alone.
const tryRefused = hourMS

// rested is the SQL for an issue i with no ticket of a channel that refused something a short while ago.
func rested(channel int64, now model.Millis) string {
	return "NOT EXISTS (SELECT 1 FROM ticket_issues l JOIN tickets k ON k.id = l.ticket_id JOIN alert_sends s ON s.ticket_id = k.id WHERE l.issue_id = i.id AND k.channel_id = " +
		strconv.FormatInt(channel, 10) + " AND s.tried_at > " + strconv.FormatInt(int64(now-tryRefused), 10) + " AND " + refusing + ")"
}

// RefusingTickets are the tickets of a channel that take nothing more, by their ids.
func (s *Store) RefusingTickets(ctx context.Context, q querier, channel int64) (map[int64]bool, error) {
	ids, err := idsOf(ctx, q, "SELECT DISTINCT k.id FROM alert_sends s JOIN tickets k ON k.id = s.ticket_id WHERE k.channel_id = ? AND "+refusing, channel)
	out := map[int64]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out, err
}

// shownRefusals is how many of them a channel names.
const shownRefusals = 20

// refusedTickets are those of a channel that refused something in the last two tries, the last one first.
func refusedTickets(ctx context.Context, q querier, channel int64) ([]model.RefusedTicket, error) {
	out := []model.RefusedTicket{}
	rows, err := q.QueryContext(ctx, "SELECT k.ticket_key, k.url, s.error, ifnull(s.status, 0), s.detail, s.tried_at FROM alert_sends s JOIN tickets k ON k.id = s.ticket_id WHERE k.channel_id = ? AND s.tried_at > ? AND "+
		refusing+" ORDER BY s.tried_at DESC, s.id DESC LIMIT "+itoa(shownRefusals), channel, model.Now()-2*tryRefused)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var r model.RefusedTicket
		if err := rows.Scan(&r.Key, &r.URL, &r.Error, &r.Status, &r.Detail, &r.At); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, r)
	}
	return out, closeRows(rows)
}

// UnlinkTicket takes an issue off a ticket that never heard of it.
func (s *Store) UnlinkTicket(ctx context.Context, tx *sql.Tx, ticket, issue int64) error {
	res, err := tx.ExecContext(ctx, "DELETE FROM ticket_issues WHERE ticket_id = ? AND issue_id = ?", ticket, issue)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	// The ticket was never about it, so that whoever sees the others reads the title. Where the message that was to open
	// the ticket did not arrive as a whole, the title may be about this one, and it goes on counting.
	_, err = tx.ExecContext(ctx, "UPDATE tickets SET linked = linked - 1 WHERE id = ? AND (SELECT s.state FROM alert_sends s WHERE s.ticket_id = ? ORDER BY s.id LIMIT 1) = 'sent'", ticket, ticket)
	return err
}

// refusedLeft is the SQL for a message s about something deleted that was refused for what it is about. It is asked again
// each hour for a week, and that says nothing of how the channel does with everything else.
func refusedLeft(s string) string {
	return "(" + s + ".key LIKE '" + leftKey + "%' AND " + refusal(s) + ")"
}

// refusedAlone is whether a message that was not taken says nothing of its channel: it was refused for what it is about.
// A PagerDuty has no ticket by which that is known, so that two messages that are refused one after the other are the
// channel's: before is the first of them then. Those about something deleted are asked again and again, and do not count.
func refusedAlone(ctx context.Context, tx *sql.Tx, id int64, r *AlertResult) (alone bool, before int64, err error) {
	if !Refusal(r.Error, r.Status) {
		return false, 0, nil
	}
	var channel int64
	var kind string
	var left bool
	var key sql.NullString
	if err := tx.QueryRowContext(ctx, "SELECT c.id, c.kind, s.key LIKE '"+leftKey+"%', k.ticket_key FROM alert_sends s JOIN alert_channels c ON c.id = s.channel_id LEFT JOIN tickets k ON k.id = s.ticket_id WHERE s.id = ?", id).Scan(&channel, &kind, &left, &key); err != nil {
		if err == sql.ErrNoRows {
			err = nil
		}
		return false, 0, err
	}
	if model.OpensTickets(kind) {
		return key.String != "", 0, nil
	}
	if kind != "pagerduty" {
		return false, 0, nil
	}
	if left {
		return true, 0, nil
	}
	var state, class string
	var status int64
	err = tx.QueryRowContext(ctx, "SELECT id, state, error, ifnull(status, 0) FROM alert_sends s WHERE channel_id = ? AND id <> ? AND kind = 'issues' AND tried_at IS NOT NULL AND NOT "+refusedLeft("s")+" ORDER BY tried_at DESC, id DESC LIMIT 1", channel, id).
		Scan(&before, &state, &class, &status)
	if err == sql.ErrNoRows {
		return true, 0, nil
	}
	if state == "failed" && Refusal(class, status) {
		return false, before, err
	}
	return true, 0, err
}
