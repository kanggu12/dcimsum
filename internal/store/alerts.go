package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Alerts: the channels that people are told through, what each was told, and the messages to
// them. What to tell is worked out from the open faults and from alert_told, in the same write
// that puts the message in the queue: a server that stops in between has done both or neither,
// so nothing is told twice and nothing is left out.

// ListAlertChannels lists the channels by name, without their addresses and secrets.
func (s *Store) ListAlertChannels(ctx context.Context, q querier) ([]model.AlertChannel, error) {
	out, err := queryAll[model.AlertChannel](ctx, q, selectFrom[model.AlertChannel]("alert_channels")+" ORDER BY name")
	if err != nil {
		return nil, err
	}
	return out, fillAlertChannels(ctx, q, out)
}

// GetAlertChannel is one channel, without its address and secret.
func (s *Store) GetAlertChannel(ctx context.Context, q querier, id int64) (*model.AlertChannel, error) {
	v, err := queryOne[model.AlertChannel](ctx, q, selectFrom[model.AlertChannel]("alert_channels")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	one := []model.AlertChannel{*v}
	err = fillAlertChannels(ctx, q, one)
	return &one[0], err
}

// fillAlertChannels adds the rooms of each channel and how its messages have been going. There
// are a few channels, so a few queries for each are cheap.
func fillAlertChannels(ctx context.Context, q querier, list []model.AlertChannel) error {
	for i := range list {
		c := &list[i]
		c.RoomIDs = []int64{}
		rows, err := q.QueryContext(ctx, "SELECT room_id FROM alert_channel_rooms WHERE channel_id = ? ORDER BY room_id", c.ID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			c.RoomIDs = append(c.RoomIDs, id)
		}
		if err := closeRows(rows); err != nil {
			return err
		}
		if err := q.QueryRowContext(ctx, `SELECT (SELECT max(done_at) FROM alert_sends WHERE channel_id = ? AND state = 'sent'),
			(SELECT count(*) FROM alert_sends WHERE channel_id = ? AND state = 'waiting')`, c.ID, c.ID).Scan(&c.LastSentAt, &c.Waiting); err != nil {
			return err
		}
		// The last one tried, whatever became of it: one that is waiting for its next try failed
		// the last time, and that is what is wrong with the channel now.
		err = q.QueryRowContext(ctx, `SELECT error, detail FROM alert_sends WHERE channel_id = ? AND tried_at IS NOT NULL AND error <> 'off'
			ORDER BY tried_at DESC, id DESC LIMIT 1`, c.ID).Scan(&c.LastError, &c.LastDetail)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		// What a message that did arrive has to say is in the log, and is nothing wrong.
		if c.LastError == "" {
			c.LastDetail = ""
		}
	}
	return nil
}

// tidyChannel checks a channel's fields against each other and empties those its kind has no use
// for, so that a hidden field of a form cannot hold something nobody sees.
func tidyChannel(ctx context.Context, tx *sql.Tx, in *model.AlertChannelFields) error {
	invalid := func(field, detail string) error { return &FieldError{Code: "invalid", Field: field, Detail: detail} }
	for _, c := range in.Codes {
		// The kinds of fault of devices, and that of a rack not checked in time.
		if !slices.Contains(health.Codes, c) && c != model.CheckOverdue {
			return invalid("codes", "there is no kind of fault "+c)
		}
	}
	slices.Sort(in.Codes)
	in.Codes = slices.Compact(in.Codes)
	slices.Sort(in.RoomIDs)
	in.RoomIDs = slices.Compact(in.RoomIDs)
	for _, id := range in.RoomIDs {
		if ok, err := exists(ctx, tx, "rooms", id); err != nil {
			return err
		} else if !ok {
			return &FieldError{Code: "not_found", Field: "room_ids", Detail: "there is no room with id " + itoa(int(id))}
		}
	}
	if in.Language == "" {
		in.Language = "en"
	}
	if in.Level == "" {
		in.Level = health.Warning
	}
	if in.MailSecurity == "" {
		in.MailSecurity = "starttls"
	}
	if in.Kind != "email" {
		in.MailHost, in.MailPort, in.MailSecurity, in.MailUser, in.MailFrom, in.MailTo = "", 0, "starttls", "", "", model.Tags{}
		return nil
	}
	in.MailHost, in.MailUser = strings.TrimSpace(in.MailHost), strings.TrimSpace(in.MailUser)
	switch {
	case in.MailHost == "":
		return invalid("mail_host", "the mail server is missing")
	case in.MailFrom == "":
		return invalid("mail_from", "the sender is missing")
	case len(in.MailTo) == 0:
		return invalid("mail_to", "there is nobody to send to")
	}
	return nil
}

// CreateAlertChannel adds a channel with no address and no secret. The caller seals those with
// the new id bound in and stores them with SetAlertSecret in the same write.
func (s *Store) CreateAlertChannel(ctx context.Context, tx *sql.Tx, in *model.AlertChannelFields) (int64, error) {
	if err := tidyChannel(ctx, tx, in); err != nil {
		return 0, err
	}
	id, err := insertRow(ctx, tx, "alert_channels", in)
	if err != nil {
		return 0, err
	}
	return id, writeChannelRooms(ctx, tx, id, in.RoomIDs)
}

// UpdateAlertChannel replaces a channel's fields, not its address and secret, if it is still at
// version. One that is turned off no longer sends what was waiting: turned on again, it tells of
// what is wrong then.
func (s *Store) UpdateAlertChannel(ctx context.Context, tx *sql.Tx, id, version int64, in *model.AlertChannelFields) error {
	if err := tidyChannel(ctx, tx, in); err != nil {
		return err
	}
	cur, err := s.GetAlertChannel(ctx, tx, id)
	if err != nil {
		return err
	}
	// Its address is of the kind it was made as.
	if cur.Kind != in.Kind {
		return &FieldError{Code: "invalid", Field: "kind", Detail: "a channel stays of the kind it was made as"}
	}
	if err := updateRow(ctx, tx, "alert_channels", id, version, in, func() (any, error) { return s.GetAlertChannel(ctx, tx, id) }); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM alert_channel_rooms WHERE channel_id = ?", id); err != nil {
		return err
	}
	if err := writeChannelRooms(ctx, tx, id, in.RoomIDs); err != nil {
		return err
	}
	if cur.Enabled && !in.Enabled {
		_, err = tx.ExecContext(ctx, "UPDATE alert_sends SET state = 'failed', error = 'off', detail = '', next_at = NULL, done_at = ? WHERE channel_id = ? AND state = 'waiting'", model.Now(), id)
	}
	return err
}

func writeChannelRooms(ctx context.Context, tx *sql.Tx, id int64, rooms []int64) error {
	for _, r := range rooms {
		if _, err := tx.ExecContext(ctx, "INSERT INTO alert_channel_rooms (channel_id, room_id) VALUES (?, ?)", id, r); err != nil {
			return mapError(err)
		}
	}
	return nil
}

// DeleteAlertChannel deletes a channel with its log.
func (s *Store) DeleteAlertChannel(ctx context.Context, tx *sql.Tx, id, version int64) error {
	return deleteRow(ctx, tx, "alert_channels", id, version, func() (any, error) { return s.GetAlertChannel(ctx, tx, id) })
}

// AlertSecret is a channel's sealed address and secret; empty when it has none.
func (s *Store) AlertSecret(ctx context.Context, q querier, channel int64) ([]byte, error) {
	var b []byte
	err := q.QueryRowContext(ctx, "SELECT sealed FROM alert_secrets WHERE channel_id = ?", channel).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return b, err
}

// SetAlertSecret stores a channel's sealed address and secret, with what may be shown of the
// address and whether there is a secret.
func (s *Store) SetAlertSecret(ctx context.Context, tx *sql.Tx, channel int64, sealed []byte, hint string, hasSecret bool) error {
	if _, err := tx.ExecContext(ctx, "INSERT INTO alert_secrets (channel_id, sealed) VALUES (?, ?) ON CONFLICT (channel_id) DO UPDATE SET sealed = excluded.sealed", channel, sealed); err != nil {
		return mapError(err)
	}
	_, err := tx.ExecContext(ctx, "UPDATE alert_channels SET address_hint = ?, has_secret = ? WHERE id = ?", hint, hasSecret, channel)
	return err
}

// channelRule is the SQL for the open faults a channel tells of, by its rules: serious enough,
// lasting long enough, in its rooms, of its kinds and not in a quiet time.
func channelRule(c *model.AlertChannel, now model.Millis) (string, []any) {
	cond := "i.closed_at IS NULL AND i.opened_at <= ? AND NOT EXISTS (SELECT 1 " + quietNow + ")"
	args := []any{now - model.Millis(c.AfterMinutes*time.Minute.Milliseconds()), now, now}
	if c.Level == health.Critical {
		cond += " AND i.level = 'critical'"
	}
	if len(c.RoomIDs) > 0 {
		cond += " AND m.id IN (SELECT room_id FROM alert_channel_rooms WHERE channel_id = ?)"
		args = append(args, c.ID)
	}
	if len(c.Codes) > 0 {
		cond += " AND i.code IN (?" + strings.Repeat(", ?", len(c.Codes)-1) + ")"
		for _, code := range c.Codes {
			args = append(args, code)
		}
	}
	return cond, args
}

// alertOrder puts the worst first and what belongs together side by side.
const alertOrder = " ORDER BY i.level = 'warning', m.name, r.name, d.name, i.id"

// AlertsDue is what a channel is to be told now: the open faults it was not told of yet, or was
// told of as a warning and that are critical since, and the faults that are over of those it
// knows of.
func (s *Store) AlertsDue(ctx context.Context, q querier, c *model.AlertChannel, now model.Millis) (opened, ended []model.Issue, err error) {
	if !c.Enabled {
		return nil, nil, nil
	}
	rule, args := channelRule(c, now)
	// What someone said they know of is not news: only its end is (SettleAlerts).
	opened, err = scanIssues(ctx, q, issueQuery+` LEFT JOIN alert_told t ON t.channel_id = ? AND t.issue_id = i.id
		WHERE i.acked_at IS NULL AND (t.issue_id IS NULL OR t.told = 0 OR t.level = 'warning' AND i.level = 'critical') AND `+rule+alertOrder,
		append([]any{now, now, c.ID}, args...)...)
	if err != nil || !c.TellEnded {
		return opened, nil, err
	}
	ended, err = scanIssues(ctx, q, issueQuery+" JOIN alert_told t ON t.issue_id = i.id WHERE t.channel_id = ? AND i.closed_at IS NOT NULL"+alertOrder, now, now, c.ID)
	return opened, ended, err
}

// SettleAlerts brings what the channels were told in line with what happened without a word to
// them, before AlertsDue is asked.
func (s *Store) SettleAlerts(ctx context.Context, tx *sql.Tx, channels []model.AlertChannel, now model.Millis) error {
	// A quiet time forgets what was told of the devices in it: when it is over, what is still
	// wrong then is told, once, and what ended meanwhile is not. A fault that ended before the
	// quiet time began stays, and its end is told.
	if _, err := tx.ExecContext(ctx, `DELETE FROM alert_told WHERE issue_id IN (
		SELECT i.id`+issueFrom+`
		WHERE i.id IN (SELECT issue_id FROM (SELECT DISTINCT issue_id FROM alert_told) told) AND EXISTS (SELECT 1 `+quietNow+` AND ifnull(i.closed_at, q.starts_at) >= q.starts_at))`, now, now); err != nil {
		return err
	}
	// A channel that is off, or does not tell of ends, drops those that are over.
	if _, err := tx.ExecContext(ctx, `DELETE FROM alert_told WHERE channel_id IN (SELECT id FROM alert_channels WHERE enabled = 0 OR tell_ended = 0)
		AND issue_id IN (SELECT id FROM issues WHERE closed_at IS NOT NULL)`); err != nil {
		return err
	}
	for i := range channels {
		c := &channels[i]
		if !c.Enabled || !c.TellEnded {
			continue
		}
		// Acknowledged before the channel was told: noted as not told, so that its end is.
		rule, args := channelRule(c, now)
		if _, err := tx.ExecContext(ctx, `INSERT INTO alert_told (channel_id, issue_id, level, told)
			SELECT ?, i.id, i.level, 0`+issueFrom+` WHERE i.acked_at IS NOT NULL
			AND NOT EXISTS (SELECT 1 FROM alert_told t WHERE t.channel_id = ? AND t.issue_id = i.id) AND `+rule, append([]any{c.ID, c.ID}, args...)...); err != nil {
			return err
		}
	}
	return nil
}

// QueueAlert puts a message in a channel's queue and notes the faults it tells of as told.
func (s *Store) QueueAlert(ctx context.Context, tx *sql.Tx, v *AlertMessage, opened, ended []model.Issue) (int64, error) {
	told, err := tx.PrepareContext(ctx, "INSERT INTO alert_told (channel_id, issue_id, level, told) VALUES (?, ?, ?, 1) ON CONFLICT (channel_id, issue_id) DO UPDATE SET level = excluded.level, told = 1")
	if err != nil {
		return 0, err
	}
	defer told.Close()
	for _, i := range opened {
		if _, err := told.ExecContext(ctx, v.ChannelID, i.ID, i.Level); err != nil {
			return 0, mapError(err)
		}
	}
	over, err := tx.PrepareContext(ctx, "DELETE FROM alert_told WHERE channel_id = ? AND issue_id = ?")
	if err != nil {
		return 0, err
	}
	defer over.Close()
	for _, i := range ended {
		if _, err := over.ExecContext(ctx, v.ChannelID, i.ID); err != nil {
			return 0, err
		}
	}
	now := model.Now()
	v.State, v.NextAt, v.CreatedAt = "waiting", &now, now
	return insertAlert(ctx, tx, v)
}

// AlertMessage is a row of the queue with the message itself, which the log's lists leave out.
type AlertMessage struct {
	model.AlertSend
	Content model.RawJSON `db:"content"`
}

// insertAlert adds a row as it is. insertRow is for what is edited, with a version.
func insertAlert(ctx context.Context, tx *sql.Tx, v *AlertMessage) (int64, error) {
	cols, args := values(v)
	// The id, which is the first column, is the database's to give.
	return insertID(ctx, tx, "INSERT INTO alert_sends ("+names(cols[1:])+") VALUES (?"+strings.Repeat(", ?", len(cols)-2)+")", args[1:]...)
}

// LogAlert adds a message that was sent, or failed, outside the queue: a test.
func (s *Store) LogAlert(ctx context.Context, tx *sql.Tx, v *AlertMessage) (int64, error) {
	return insertAlert(ctx, tx, v)
}

// LastAlertAt is when a channel's last message about faults was put in the queue; zero when there
// was none.
func (s *Store) LastAlertAt(ctx context.Context, q querier, channel int64) (model.Millis, error) {
	var at model.Millis
	err := q.QueryRowContext(ctx, "SELECT ifnull(max(created_at), 0) FROM alert_sends WHERE channel_id = ? AND kind = 'issues' AND resend_of IS NULL", channel).Scan(&at)
	return at, err
}

// WaitingAlerts is the message each channel is to send next, if its time has come. Only the
// oldest of a channel's is looked at: the others wait behind it, so that the end of a fault never
// arrives before its beginning, and a receiver that is away is asked by one message and not by
// all of them.
func (s *Store) WaitingAlerts(ctx context.Context, q querier, now model.Millis) ([]AlertMessage, error) {
	return queryAll[AlertMessage](ctx, q, selectFrom[AlertMessage]("alert_sends")+
		" WHERE id IN (SELECT min(id) FROM alert_sends WHERE state = 'waiting' GROUP BY channel_id) AND next_at <= ? ORDER BY id", now)
}

// NextAlertAt is when the next message is due to be sent, zero when none is waiting.
func (s *Store) NextAlertAt(ctx context.Context, q querier) (model.Millis, error) {
	var at model.Millis
	err := q.QueryRowContext(ctx, "SELECT ifnull(min(next_at), 0) FROM alert_sends WHERE id IN (SELECT min(id) FROM alert_sends WHERE state = 'waiting' GROUP BY channel_id)").Scan(&at)
	return at, err
}

// TryAlert notes, before a message is sent, that it is being tried, and when to try again if
// nothing more is heard of this try. A server that dies while sending then waits its turn after
// it starts again, and a message that brings it down does not do so without end.
func (s *Store) TryAlert(ctx context.Context, tx *sql.Tx, id int64, now, next model.Millis) error {
	res, err := tx.ExecContext(ctx, "UPDATE alert_sends SET attempts = attempts + 1, tried_at = ?, next_at = ? WHERE id = ? AND state = 'waiting'", now, next, id)
	if err != nil {
		return err
	}
	// Turned off or deleted since it was read.
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrNotFound)
	}
	return nil
}

// AlertResult is how a try went.
type AlertResult struct {
	// Error is one of model.AlertErrors, empty when the message arrived.
	Error  string
	Detail string
	// Status is the HTTP status or SMTP code of the answer, 0 when there was none.
	Status int64
	// NextAt is when to try again; zero when it arrived or is given up.
	NextAt model.Millis
}

// EndAlert stores how a try went.
func (s *Store) EndAlert(ctx context.Context, tx *sql.Tx, id int64, r AlertResult, now model.Millis) error {
	state, next, done := "sent", any(nil), any(now)
	var status any
	if r.Status != 0 {
		status = r.Status
	}
	switch {
	case r.Error != "" && r.NextAt > 0:
		state, next, done = "waiting", r.NextAt, nil
	case r.Error != "":
		state = "failed"
	}
	// A message whose channel was turned off while it was on its way has ended as "off"; what
	// became of it is still worth keeping when it did arrive.
	_, err := tx.ExecContext(ctx, `UPDATE alert_sends SET state = ?, next_at = ?, done_at = ?, status = ?, error = ?, detail = ?
		WHERE id = ? AND (state = 'waiting' OR error = 'off' AND ? = 'sent')`, state, next, done, status, r.Error, r.Detail, id, state)
	return err
}

// AlertFilter selects messages of the log.
type AlertFilter struct {
	ChannelID int64
	State     string
	// Before pages by "older than this id".
	Before int64
	Limit  int
}

// ListAlertSends lists the messages, the newest first.
func (s *Store) ListAlertSends(ctx context.Context, q querier, f AlertFilter) ([]model.AlertSend, error) {
	where, args := " WHERE 1 = 1", []any{}
	if f.ChannelID != 0 {
		where, args = where+" AND channel_id = ?", append(args, f.ChannelID)
	}
	if f.State != "" {
		where, args = where+" AND state = ?", append(args, f.State)
	}
	if f.Before != 0 {
		where, args = where+" AND id < ?", append(args, f.Before)
	}
	out, err := queryAll[model.AlertSend](ctx, q, selectFrom[model.AlertSend]("alert_sends")+where+" ORDER BY id DESC LIMIT "+itoa(pageLimit(f.Limit, 100)), args...)
	if err != nil {
		return nil, err
	}
	return out, fillSends(ctx, q, out)
}

// fillSends adds each message's channel.
func fillSends(ctx context.Context, q querier, list []model.AlertSend) error {
	names, err := namesBy(ctx, q, "SELECT id, name FROM alert_channels")
	if err != nil {
		return err
	}
	kinds, err := namesBy(ctx, q, "SELECT id, kind FROM alert_channels")
	if err != nil {
		return err
	}
	for i := range list {
		list[i].ChannelName, list[i].ChannelKind = names[list[i].ChannelID], kinds[list[i].ChannelID]
	}
	return nil
}

// GetAlertSend is one message of the log with its content.
func (s *Store) GetAlertSend(ctx context.Context, q querier, id int64) (*AlertMessage, error) {
	v, err := queryOne[AlertMessage](ctx, q, selectFrom[AlertMessage]("alert_sends")+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	one := []model.AlertSend{v.AlertSend}
	err = fillSends(ctx, q, one)
	v.AlertSend = one[0]
	return v, err
}

// ResendAlert puts a message in the queue once more, for by. One that did not arrive keeps its
// key, in case it did after all; one that did goes as a new one, or its receiver would drop it.
func (s *Store) ResendAlert(ctx context.Context, tx *sql.Tx, id int64, newKey, by string) (int64, error) {
	v, err := s.GetAlertSend(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	c, err := s.GetAlertChannel(ctx, tx, v.ChannelID)
	if err != nil {
		return 0, err
	}
	switch {
	case v.State == "waiting":
		return 0, &FieldError{Code: "waiting", Detail: "it is still waiting to be sent"}
	case !c.Enabled:
		return 0, &FieldError{Code: "channel_off", Detail: "the channel is turned off"}
	}
	now := model.Now()
	again := AlertMessage{Content: v.Content, AlertSend: model.AlertSend{
		ChannelID: v.ChannelID, Kind: v.Kind, Key: v.Key, Title: v.Title, Opened: v.Opened, Ended: v.Ended,
		State: "waiting", NextAt: &now, ResendOf: &id, By: by, CreatedAt: now,
	}}
	if v.State == "sent" {
		again.Key = newKey
	}
	return insertAlert(ctx, tx, &again)
}

// PruneAlerts deletes the messages that were done with before a time, and the quiet times that
// were over by then. One with a work order in it stays: the work order says by it when it was done,
// and in what window.
func (s *Store) PruneAlerts(ctx context.Context, tx *sql.Tx, before model.Millis) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM alert_sends WHERE done_at IS NOT NULL AND done_at < ?", before); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM quiet_times WHERE ends_at < ? AND id NOT IN (SELECT quiet_time_id FROM work_orders WHERE quiet_time_id IS NOT NULL)", before)
	return err
}
