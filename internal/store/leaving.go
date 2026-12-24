package store

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// A device, a rack or a room that is deleted takes its issues with it, and what the channels were told of them. A
// message in a messenger is of the past by then. A ticket and an alert of a PagerDuty are not: they stay open over
// there, and nothing here would know of them any more. So what they are to hear is put in the queue by the same write
// that deletes the issues.

// Left is an issue that is deleted together with what it was of, while a channel has a ticket or an alert for it.
type Left struct {
	Channel int64
	Kind    string
	// Off is whether the channel is turned off.
	Off bool
	// Ticket is the one it has there, 0 for a PagerDuty.
	Ticket int64
	Issue  model.Issue
}

// leftKey begins the keys of the messages that say so. No issue is left that would have the end told again if one of
// them is lost, so they are kept apart from the others.
const leftKey = "left-"

// leftTries is how often one is tried in all: hourly for a week.
const leftTries = 170

// OnLeft sets who puts the messages into words. It is asked before a write that deleted such issues is stored.
func (s *Store) OnLeft(tell func(ctx context.Context, tx *sql.Tx, list []Left) error) {
	s.onLeft = tell
}

// leaving notes the issues of one thing, before that is deleted, that a ticket or an alert is open for. column is what
// they are of, as device_id.
func (s *Store) leaving(ctx context.Context, tx *sql.Tx, column string, id int64) error {
	if s.onLeft == nil {
		return nil
	}
	if err := s.keepEnds(ctx, tx, column, id); err != nil {
		return err
	}
	// Of a PagerDuty those it was sent, which those that it was made too late for were not; of the others those with a
	// ticket that is there, or that is on its way.
	rows, err := tx.QueryContext(ctx, `SELECT c.id, c.kind, c.enabled = 0, ifnull(k.id, 0), i.id FROM issues i JOIN alert_told t ON t.issue_id = i.id JOIN alert_channels c ON c.id = t.channel_id
		LEFT JOIN ticket_issues l ON l.issue_id = i.id AND l.ticket_id IN (SELECT x.id FROM tickets x WHERE x.channel_id = c.id) LEFT JOIN tickets k ON k.id = l.ticket_id
		WHERE i.`+column+` = ? AND t.told = 1 AND t.lost = 0 AND t.end_send_id IS NULL AND (c.kind = 'pagerduty' AND t.first_at IS NOT NULL
		OR c.kind IN ('jira', 'servicenow') AND k.gone = 0 AND (k.ticket_key <> '' OR EXISTS (SELECT 1 FROM alert_sends w WHERE w.ticket_id = k.id AND w.state = 'waiting')))`, id)
	if err != nil {
		return err
	}
	var found []Left
	for rows.Next() {
		var l Left
		if err := rows.Scan(&l.Channel, &l.Kind, &l.Off, &l.Ticket, &l.Issue.ID); err != nil {
			rows.Close()
			return err
		}
		found = append(found, l)
	}
	if err := closeRows(rows); err != nil || len(found) == 0 {
		return err
	}
	now := model.Now()
	issues, err := scanIssues(ctx, tx, issueQuery+" WHERE i."+column+" = ?", now, now, id)
	if err != nil {
		return err
	}
	for i := range found {
		if n := slices.IndexFunc(issues, func(v model.Issue) bool { return v.ID == found[i].Issue.ID }); n >= 0 {
			found[i].Issue = issues[n]
		}
	}
	s.leftMu.Lock()
	defer s.leftMu.Unlock()
	if s.left == nil {
		s.left = map[*sql.Tx][]Left{}
	}
	s.left[tx] = append(s.left[tx], found...)
	return nil
}

// keepEnds has the messages kept that say already that issues of one thing are over, and that were not taken yet: once
// the issues are deleted, nothing would have that told again if one is given up. One that also tells of something new is
// left as it is, as that would be told a second time with it, and its end is told by a message of its own.
func (s *Store) keepEnds(ctx context.Context, tx *sql.Tx, column string, id int64) error {
	const ends = "SELECT w.id FROM issues i JOIN alert_told t ON t.issue_id = i.id JOIN alert_sends w ON w.id = t.end_send_id JOIN alert_channels c ON c.id = w.channel_id WHERE w.state = 'waiting' AND c.kind IN ('pagerduty', 'jira', 'servicenow')"
	only, err := idsOf(ctx, tx, ends+" AND w.opened = 0 AND w.key NOT LIKE '"+leftKey+"%' AND i."+column+" = ?", id)
	if err != nil {
		return err
	}
	for _, m := range only {
		if _, err := tx.ExecContext(ctx, "UPDATE alert_sends SET key = '"+leftKey+"' || key WHERE id = ? AND key NOT LIKE '"+leftKey+"%'", m); err != nil {
			return err
		}
	}
	mixed, err := idsOf(ctx, tx, ends+" AND w.opened > 0 AND i."+column+" = ?", id)
	if err != nil {
		return err
	}
	for _, m := range mixed {
		if _, err := tx.ExecContext(ctx, "UPDATE alert_told SET end_send_id = NULL WHERE end_send_id = ? AND issue_id IN (SELECT id FROM issues WHERE "+column+" = ?)", m, id); err != nil {
			return err
		}
	}
	return nil
}

// tellLeft has what a write deleted told, all of it at once: the forty devices of a rack are one message to their
// ticket.
func (s *Store) tellLeft(ctx context.Context, tx *sql.Tx) error {
	list := s.forgetLeft(tx)
	if len(list) == 0 {
		return nil
	}
	// A part of the write may have been taken back, and the issues of that are still there.
	var ids []any
	for i := range list {
		ids = append(ids, list[i].Issue.ID)
	}
	still := map[int64]bool{}
	for part := range slices.Chunk(ids, 500) {
		found, err := idsOf(ctx, tx, "SELECT id FROM issues WHERE id IN ("+marks(len(part))+")", part...)
		if err != nil {
			return err
		}
		for _, id := range found {
			still[id] = true
		}
	}
	list = slices.DeleteFunc(list, func(l Left) bool { return still[l.Issue.ID] })
	if len(list) == 0 {
		return nil
	}
	return s.onLeft(ctx, tx, list)
}

// forgetLeft takes what was noted for a write out of the memory, and gives it.
func (s *Store) forgetLeft(tx *sql.Tx) []Left {
	s.leftMu.Lock()
	defer s.leftMu.Unlock()
	list := s.left[tx]
	delete(s.left, tx)
	return list
}

// QueueLeft puts a message about deleted issues in a channel's queue. That of a channel which is off waits in the log
// until the channel is on.
func (s *Store) QueueLeft(ctx context.Context, tx *sql.Tx, v *AlertMessage, off bool) error {
	v.queued()
	v.Key = leftKey + v.Key
	if off {
		v.State, v.Error, v.NextAt, v.DoneAt = "failed", "off", nil, &v.CreatedAt
	}
	_, err := insertAlert(ctx, tx, v)
	return err
}

// OwedAlerts are the messages about deleted issues that a channel was not able to take, and that are to be tried once
// more at now.
func (s *Store) OwedAlerts(ctx context.Context, q querier, channel int64, now model.Millis) ([]int64, error) {
	return idsOf(ctx, q, `SELECT s.id FROM alert_sends s WHERE s.channel_id = ? AND s.state = 'failed' AND s.key LIKE '`+leftKey+`%' AND s.attempts < ? AND (s.tried_at IS NULL OR s.error = 'off' OR s.tried_at <= ?)
		AND NOT EXISTS (SELECT 1 FROM alert_sends r WHERE r.resend_of = s.id)
		AND (s.ticket_id IS NULL OR EXISTS (SELECT 1 FROM tickets k WHERE k.id = s.ticket_id AND k.channel_id = s.channel_id AND k.gone = 0)) ORDER BY s.id`,
		channel, leftTries, now-model.Millis(time.Hour.Milliseconds()))
}

// QueueOwed has those messages wait again.
func (s *Store) QueueOwed(ctx context.Context, tx *sql.Tx, ids []int64, now model.Millis) error {
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, "UPDATE alert_sends SET state = 'waiting', next_at = ?, done_at = NULL WHERE id = ? AND state = 'failed'", now, id); err != nil {
			return err
		}
	}
	return nil
}
