package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"maps"
	"regexp"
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

// AlertsOpenedAt is the key in meta of the address at which dcimsum was open when a channel was last saved, for the
// links in messages of a server that was not told its own.
const AlertsOpenedAt = "alerts.opened_at"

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
		c.Refused = []model.RefusedTicket{}
		of := " AND NOT " + refusedLeft("s")
		if model.OpensTickets(c.Kind) {
			// What a ticket of its own refuses is said of that ticket.
			if c.Refused, err = refusedTickets(ctx, q, c.ID); err != nil {
				return err
			}
			of += " AND NOT (" + refusal("s") + " AND EXISTS (SELECT 1 FROM tickets k WHERE k.id = s.ticket_id AND k.ticket_key <> ''))"
		}
		err = q.QueryRowContext(ctx, `SELECT error, detail FROM alert_sends s WHERE channel_id = ? AND tried_at IS NOT NULL AND error <> 'off'`+of+`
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

// AlertTemplates are what may stand in braces in the templates of a channel.
var AlertTemplates = map[string][]string{
	"title_template": {"title", "opened", "ended", "critical", "warning", "site"},
	"line_template":  {"level", "device", "what", "part", "value", "limit", "room", "rack", "since", "url"},
}

var inBraces = regexp.MustCompile(`\{([^{}]*)\}`)

// tidyChannel checks a channel's fields against each other and empties those its kind has no use
// for, so that a hidden field of a form cannot hold something nobody sees. id is the channel's, 0 for a new one.
func tidyChannel(ctx context.Context, q querier, id int64, in *model.AlertChannelFields) error {
	invalid := func(field, detail string) error { return &FieldError{Code: "invalid", Field: field, Detail: detail} }
	for _, c := range slices.Concat(in.Codes, in.Except.Codes) {
		if !health.Known(c) {
			return invalid("codes", "there is no kind of fault "+c)
		}
	}
	for _, g := range slices.Concat(in.Groups, in.Except.Groups) {
		if health.InGroup(g) == nil {
			return invalid("groups", "there is no group of faults "+g)
		}
	}
	tidy := func(list *[]string) {
		for i, v := range *list {
			(*list)[i] = strings.TrimSpace(v)
		}
		slices.Sort(*list)
		*list = slices.DeleteFunc(slices.Compact(*list), func(v string) bool { return v == "" })
	}
	for _, l := range []*[]string{(*[]string)(&in.Codes), (*[]string)(&in.Groups), &in.Only.Tags, &in.Only.Kinds, &in.Only.Names, &in.Except.Tags, &in.Except.Kinds, &in.Except.Names, &in.Except.Groups, &in.Except.Codes} {
		tidy(l)
	}
	for _, l := range []struct {
		list  *[]string
		field string
	}{{&in.Only.Fields, "only.fields"}, {&in.Except.Fields, "except.fields"}} {
		if err := tidyFieldRules(ctx, q, l.list, l.field, id != 0); err != nil {
			return err
		}
	}
	for _, r := range []struct {
		ids          *[]int64
		table, field string
	}{{&in.RoomIDs, "rooms", "room_ids"}, {&in.Except.RoomIDs, "rooms", "except.room_ids"}, {&in.Only.RackIDs, "racks", "only.rack_ids"}, {&in.Except.RackIDs, "racks", "except.rack_ids"},
		{&in.Only.RoleIDs, "device_roles", "only.role_ids"}, {&in.Except.RoleIDs, "device_roles", "except.role_ids"},
		{&in.Only.TeamIDs, "teams", "only.team_ids"}, {&in.Except.TeamIDs, "teams", "except.team_ids"}} {
		slices.Sort(*r.ids)
		*r.ids = slices.Compact(*r.ids)
		for _, v := range *r.ids {
			// A rack, a role or a team that was deleted since stays named: without it, a channel limited to one rack would
			// tell of all of them.
			if ok, err := exists(ctx, q, r.table, v); err != nil {
				return err
			} else if !ok && (id == 0 || r.field == "room_ids") {
				return &FieldError{Code: "not_found", Field: r.field, Detail: "there is none with id " + itoa(int(v))}
			}
		}
	}
	if len(in.Hours.Days) == 0 {
		in.Hours = model.AlertHours{}
	} else {
		slices.Sort(in.Hours.Days)
		in.Hours.Days = slices.Compact(in.Hours.Days)
		if in.Hours.From == "" || in.Hours.To == "" {
			return invalid("hours", "the hours are missing")
		}
		if in.Hours.Outside == "" {
			in.Hours.Outside = "none"
		}
	}
	if in.PassTo == nil || in.PassAfterMinutes == 0 {
		in.PassTo, in.PassAfterMinutes = nil, 0
	} else if *in.PassTo == id {
		return invalid("pass_to", "a channel does not pass on to itself")
	} else if err := mustExist(ctx, q, "alert_channels", in.PassTo, "pass_to"); err != nil {
		return err
	}
	for field, text := range map[string]string{"title_template": in.TitleTemplate, "line_template": in.LineTemplate} {
		for _, m := range inBraces.FindAllStringSubmatch(text, -1) {
			if !slices.Contains(AlertTemplates[field], m[1]) {
				return invalid(field, "{"+m[1]+"} is not one of {"+strings.Join(AlertTemplates[field], "}, {")+"}")
			}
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
	if model.OfEach(in.Kind) {
		tidyEach(in)
	}
	if err := tidyService(in); err != nil {
		return err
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

// TidyAlertChannel checks a channel that is not stored, as one that is tried before it is saved.
func (s *Store) TidyAlertChannel(ctx context.Context, q querier, id int64, in *model.AlertChannelFields) error {
	return tidyChannel(ctx, q, id, in)
}

// CreateAlertChannel adds a channel with no address and no secret. The caller seals those with
// the new id bound in and stores them with SetAlertSecret in the same write. existing is whether one with
// something of its own for each issue is told also of those there are.
func (s *Store) CreateAlertChannel(ctx context.Context, tx *sql.Tx, in *model.AlertChannelFields, existing bool) (int64, error) {
	if err := tidyChannel(ctx, tx, 0, in); err != nil {
		return 0, err
	}
	id, err := insertRow(ctx, tx, "alert_channels", in)
	if err != nil {
		return 0, err
	}
	if err := writeChannelRooms(ctx, tx, id, in.RoomIDs); err != nil {
		return 0, err
	}
	if model.OfEach(in.Kind) && !existing {
		return id, passOver(ctx, tx, &model.AlertChannel{Meta: model.Meta{ID: id}, AlertChannelFields: *in}, nil)
	}
	return id, nil
}

// UpdateAlertChannel replaces a channel's fields, not its address and secret, if it is still at
// version. One that is turned off no longer sends what was waiting: turned on again, it tells of
// what is wrong then. existing is as when it is made, of the issues that it was not for before; one that opens tickets
// and goes to another server from now on was for none.
func (s *Store) UpdateAlertChannel(ctx context.Context, tx *sql.Tx, id, version int64, in *model.AlertChannelFields, existing bool) error {
	if err := tidyChannel(ctx, tx, id, in); err != nil {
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
	// Its tickets are those of the server that it went to.
	moved := model.OpensTickets(in.Kind) && !cur.SamePlace(in)
	apart := model.OfEach(in.Kind) && !existing
	var before map[int64]string
	if apart && !moved {
		if before, err = inScope(ctx, tx, cur); err != nil {
			return err
		}
	}
	if err := updateRow(ctx, tx, "alert_channels", id, version, in, func() (any, error) { return s.GetAlertChannel(ctx, seen{tx}, id) }); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM alert_channel_rooms WHERE channel_id = ?", id); err != nil {
		return err
	}
	if err := writeChannelRooms(ctx, tx, id, in.RoomIDs); err != nil {
		return err
	}
	if moved {
		if err := s.leaveTickets(ctx, tx, id); err != nil {
			return err
		}
	}
	if apart {
		if err := passOver(ctx, tx, &model.AlertChannel{Meta: model.Meta{ID: id}, AlertChannelFields: *in}, before); err != nil {
			return err
		}
	}
	// How the last reading went is of the server and the account that it had.
	if cur.Server != in.Server || cur.Account != in.Account {
		if _, err := tx.ExecContext(ctx, "UPDATE alert_channels SET read_error = '', read_detail = '' WHERE id = ?", id); err != nil {
			return err
		}
	}
	// Whatever was wrong with it may be put right with this: it is tried again at once.
	if _, err := tx.ExecContext(ctx, "UPDATE alert_channels SET failed_at = NULL WHERE id = ?", id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE alert_sends SET tried_at = NULL WHERE channel_id = ? AND state = 'failed' AND (ticket_id IS NOT NULL OR key LIKE '"+leftKey+"%')", id); err != nil {
		return err
	}
	if cur.Enabled && !in.Enabled {
		// What was on its way was not told.
		if err := loseAlerts(ctx, tx, "SELECT id FROM alert_sends WHERE channel_id = ? AND state = 'waiting'", id); err != nil {
			return err
		}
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

// DeleteAlertChannel deletes a channel with its log. Those that pass on to it pass on to nobody.
func (s *Store) DeleteAlertChannel(ctx context.Context, tx *sql.Tx, id, version int64) error {
	if _, err := tx.ExecContext(ctx, "UPDATE alert_channels SET pass_to = NULL, pass_after_minutes = 0 WHERE pass_to = ?", id); err != nil {
		return err
	}
	return deleteRow(ctx, tx, "alert_channels", id, version, func() (any, error) { return s.GetAlertChannel(ctx, seen{tx}, id) })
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

// channelFailing is the SQL for a channel, as c, whose messages do not arrive: one was given up, or has been
// tried for a while. Its argument is the time before which it began.
const channelFailing = "c.enabled = 1 AND c.failed_at IS NOT NULL AND (c.failed_at < ? OR NOT EXISTS (SELECT 1 FROM alert_sends w WHERE w.channel_id = c.id AND w.state = 'waiting'))"

// lastSendError is the SQL for why the last message of channel c did not arrive.
const lastSendError = "ifnull((SELECT w.error FROM alert_sends w WHERE w.channel_id = c.id AND w.tried_at IS NOT NULL AND w.error <> 'off' ORDER BY w.tried_at DESC, w.id DESC LIMIT 1), '')"

// oneOf is the SQL for a value that is one of a list.
func oneOf[T any](value string, list []T, args *[]any) string {
	for _, v := range list {
		*args = append(*args, v)
	}
	return value + " IN (" + marks(len(list)) + ")"
}

// named is the SQL for a name that one of the patterns fits, in which * is any text.
func named(patterns []string, args *[]any) string {
	conds := make([]string, len(patterns))
	for i, p := range patterns {
		conds[i] = `coalesce(d.name, r.name, '') LIKE ? ESCAPE '\'`
		*args = append(*args, strings.ReplaceAll(likeEscape(p), "*", "%"))
	}
	return "(" + strings.Join(conds, " OR ") + ")"
}

// channelScope is the SQL for the faults, as i with their places, that a channel is for: by how serious they are,
// their kind, and what and where they are of. Nothing in it is about time.
func channelScope(c *model.AlertChannel) (string, []any) {
	// It does not say of itself that it does not work.
	conds, args := []string{"NOT (i.code = '" + health.AlertFailed + "' AND i.subject = ?)"}, []any{c.Name}
	add := func(cond string) { conds = append(conds, cond) }
	if c.PassedOnly {
		add("1 = 0")
	}
	if c.Level == health.Critical {
		add("i.level = 'critical'")
	}
	codes := slices.Clone([]string(c.Codes))
	for _, g := range c.Groups {
		codes = append(codes, health.InGroup(g)...)
	}
	if len(codes) > 0 {
		add(oneOf("i.code", codes, &args))
	}
	if len(c.RoomIDs) > 0 {
		add(oneOf("m.id", c.RoomIDs, &args))
	}
	const tags = "(SELECT count(*) FROM json_each(coalesce(d.tags, r.tags, '[]')) WHERE "
	o := c.Only
	if len(o.RackIDs) > 0 {
		add(oneOf("r.id", o.RackIDs, &args))
	}
	if len(o.RoleIDs) > 0 {
		add(oneOf("d.role_id", o.RoleIDs, &args))
	}
	if len(o.TeamIDs) > 0 {
		add(oneOf(teamOf, o.TeamIDs, &args))
	}
	if len(o.Kinds) > 0 {
		add(oneOf("d.kind", o.Kinds, &args))
	}
	if len(o.Tags) > 0 {
		add(tags + oneOf("value", o.Tags, &args) + ") > 0")
	}
	if len(o.Names) > 0 {
		add(named(o.Names, &args))
	}
	for _, r := range fieldRules(o.Fields) {
		add(r.cond(&args))
	}
	x := c.Except
	codes = slices.Clone(x.Codes)
	for _, g := range x.Groups {
		codes = append(codes, health.InGroup(g)...)
	}
	if len(codes) > 0 {
		add("NOT " + oneOf("i.code", codes, &args))
	}
	// One of no room, rack or device is none of those that are left out.
	if len(x.RoomIDs) > 0 {
		add("NOT " + oneOf("ifnull(m.id, 0)", x.RoomIDs, &args))
	}
	if len(x.RackIDs) > 0 {
		add("NOT " + oneOf("ifnull(r.id, 0)", x.RackIDs, &args))
	}
	if len(x.RoleIDs) > 0 {
		add("NOT " + oneOf("ifnull(d.role_id, 0)", x.RoleIDs, &args))
	}
	if len(x.TeamIDs) > 0 {
		add("NOT " + oneOf("ifnull("+teamOf+", 0)", x.TeamIDs, &args))
	}
	if len(x.Kinds) > 0 {
		add("NOT " + oneOf("ifnull(d.kind, '')", x.Kinds, &args))
	}
	if len(x.Tags) > 0 {
		add(tags + oneOf("value", x.Tags, &args) + ") = 0")
	}
	if len(x.Names) > 0 {
		add("NOT " + named(x.Names, &args))
	}
	for _, r := range fieldRules(x.Fields) {
		add("NOT " + r.cond(&args))
	}
	return strings.Join(conds, " AND "), args
}

// HoldAlerts has nothing told of the devices that f gives, for as long as it gives them: what a gateway read of them
// while it was cut off is being stored, and until the last of it is there the faults are those of a time that is over.
func (s *Store) HoldAlerts(f func() []int64) { s.held.Store(&f) }

// notHeld is the SQL that leaves them out, with its AND, and empty where there are none.
func (s *Store) notHeld() string {
	f := s.held.Load()
	if f == nil {
		return ""
	}
	ids := (*f)()
	if len(ids) == 0 {
		return ""
	}
	return " AND ifnull(i.device_id, 0) NOT IN (" + inList(ids) + ")"
}

// channelRule is the SQL for the open faults a channel tells of now, by its rules: those it is for, that last long
// enough and are not in a quiet time.
func channelRule(c *model.AlertChannel, now model.Millis) (string, []any) {
	cond, args := channelScope(c)
	return "i.closed_at IS NULL AND i.opened_at <= ? AND NOT EXISTS (SELECT 1 " + quietNow + ") AND " + cond,
		append([]any{now - model.Millis(c.AfterMinutes*time.Minute.Milliseconds()), now, now}, args...)
}

// alertOrder puts the worst first and what belongs together side by side.
const alertOrder = " ORDER BY i.level = 'warning', m.name, r.name, d.name, i.id"

// AlertNews is what a channel is to be told.
type AlertNews struct {
	// Opened are the open faults it was not told of yet, or was told of as a warning and that are critical since;
	// Again those it was told of a while ago and that are still there; Ended those that are over of those it knows
	// of; and Acked those that someone has said they know of since it was told.
	Opened, Again, Ended, Acked []model.Issue
	// Via are the channels that passed some of Opened on, by the faults' ids.
	Via map[int64]int64
}

// Len is how much there is to tell.
func (n *AlertNews) Len() int { return len(n.Opened) + len(n.Again) + len(n.Ended) + len(n.Acked) }

// AlertsDue is what a channel is to be told now.
func (s *Store) AlertsDue(ctx context.Context, q querier, c *model.AlertChannel, now model.Millis) (*AlertNews, error) {
	news := &AlertNews{Via: map[int64]int64{}}
	if !c.Enabled {
		return news, nil
	}
	// Outside of its hours it tells of nothing, or of what is critical; the rest waits for them.
	and := ""
	if len(c.Hours.Days) > 0 {
		zone, err := zoneOf(ctx, q)
		if err != nil {
			return nil, err
		}
		if !c.Hours.On(now.Time().In(zone)) {
			if c.Hours.Outside != health.Critical {
				return news, nil
			}
			and = " AND i.level = 'critical'"
		}
	}
	held := s.notHeld()
	and += held
	rule, args := channelRule(c, now)
	const told = " LEFT JOIN alert_told t ON t.channel_id = ? AND t.issue_id = i.id"
	// What there is to say to a ticket that takes nothing waits for its next turn.
	rest := ""
	if model.OpensTickets(c.Kind) {
		rest = " AND " + rested(c.ID, now)
	}
	// What someone said they know of is not news: only its end is (SettleAlerts).
	untold := " WHERE i.acked_at IS NULL AND (t.issue_id IS NULL OR t.told = 0 OR t.lost = 1 OR t.level = 'warning' AND i.level = 'critical'" + rest + ")"
	var err error
	if news.Opened, err = scanIssues(ctx, q, issueQuery+told+untold+" AND "+rule+and+alertOrder, append([]any{now, now, c.ID}, args...)...); err != nil {
		return nil, err
	}
	if err := s.passedOn(ctx, q, c, now, news, told+untold+" AND i.closed_at IS NULL AND NOT EXISTS (SELECT 1 "+quietNow+")"+and); err != nil {
		return nil, err
	}
	if c.RepeatHours > 0 {
		scope, args := channelScope(c)
		for _, code := range health.Slow {
			args = append(args, code)
		}
		still := " JOIN alert_told t ON t.issue_id = i.id WHERE t.channel_id = ? AND t.told = 1 AND t.lost = 0 AND t.told_at <= ? AND i.closed_at IS NULL AND i.acked_at IS NULL AND NOT (t.level = 'warning' AND i.level = 'critical')" +
			" AND NOT EXISTS (SELECT 1 " + quietNow + ") AND (t.via IS NOT NULL OR " + scope + ") AND i.code NOT IN (" + marks(len(health.Slow)) + ")" + and + alertOrder
		ask := func(before model.Millis) ([]model.Issue, error) {
			return scanIssues(ctx, q, issueQuery+still, append([]any{now, now, c.ID, before, now, now}, args...)...)
		}
		gap := model.Millis(c.RepeatHours * time.Hour.Milliseconds())
		if news.Again, err = ask(now - gap); err != nil {
			return nil, err
		}
		if len(news.Again) > 0 {
			// With those that would follow before long: told at other times, each would come in a message of its own.
			if news.Again, err = ask(now - gap/2); err != nil {
				return nil, err
			}
		}
	}
	if c.TellEnded {
		// The end of what is in a quiet time is told after it.
		at := held
		if and != held {
			at += " AND t.level = 'critical'"
		}
		args := []any{now, now, c.ID, now, now}
		if model.OpensTickets(c.Kind) {
			at += " AND " + endedLong + rest
			args = append(args, now-overFor)
		}
		if news.Ended, err = scanIssues(ctx, q, issueQuery+" JOIN alert_told t ON t.issue_id = i.id WHERE t.channel_id = ? AND t.lost = 0 AND t.end_send_id IS NULL AND i.closed_at IS NOT NULL AND NOT EXISTS (SELECT 1 "+quietNow+")"+at+alertOrder,
			args...); err != nil {
			return nil, err
		}
	}
	if c.TellAcked {
		since := model.Millis(ackNews)
		if len(c.Hours.Days) > 0 {
			// One of a weekend is told when its hours begin, and so is one of a week whose only hours are on a Monday.
			since = 8 * 24 * hourMS
		}
		if news.Acked, err = scanIssues(ctx, q, issueQuery+" JOIN alert_told t ON t.issue_id = i.id WHERE t.channel_id = ? AND t.told = 1 AND t.lost = 0 AND i.closed_at IS NULL AND i.acked_at >= ? AND ifnull(t.acked_told, 0) <> i.acked_at AND NOT EXISTS (SELECT 1 "+quietNow+")"+rest+and+alertOrder,
			now, now, c.ID, now-since, now, now); err != nil {
			return nil, err
		}
	}
	return news, nil
}

// ackNews is for how long it is news that someone knows of a fault.
const ackNews = hourMS

// passedOn adds the faults that other channels pass on to c: those they were told of, or were to be, and that
// nobody has said they know of in the time they give.
func (s *Store) passedOn(ctx context.Context, q querier, c *model.AlertChannel, now model.Millis, news *AlertNews, where string) error {
	any := false
	if err := q.QueryRowContext(ctx, "SELECT count(*) > 0 FROM alert_channels WHERE pass_to = ? AND enabled = 1", c.ID).Scan(&any); err != nil || !any {
		return err
	}
	const from = " FROM alert_told p JOIN alert_channels o ON o.id = p.channel_id WHERE p.issue_id = i.id AND o.pass_to = ? AND o.enabled = 1 AND p.told = 1 AND p.first_at <= ? - o.pass_after_minutes * 60000"
	list, err := scanIssues(ctx, q, issueQuery+where+" AND EXISTS (SELECT 1"+from+")"+alertOrder, now, now, c.ID, now, now, c.ID, now)
	if err != nil {
		return err
	}
	have := map[int64]bool{}
	for _, i := range news.Opened {
		have[i.ID] = true
	}
	for _, i := range list {
		if have[i.ID] {
			continue
		}
		var by int64
		if err := q.QueryRowContext(ctx, "SELECT min(p.channel_id) FROM alert_told p JOIN alert_channels o ON o.id = p.channel_id WHERE p.issue_id = ? AND o.pass_to = ? AND o.enabled = 1 AND p.told = 1", i.ID, c.ID).Scan(&by); err != nil {
			return err
		}
		news.Opened, news.Via[i.ID] = append(news.Opened, i), by
	}
	return nil
}

// SettleAlerts brings what the channels were told in line with what happened without a word to
// them, before AlertsDue is asked.
func (s *Store) SettleAlerts(ctx context.Context, tx *sql.Tx, channels []model.AlertChannel, now model.Millis) error {
	// A channel that is off, or does not tell of ends, drops those that are over; and any channel those that it
	// never heard of, as the message was given up. One with something of its own for each issue keeps them until it is
	// on again: a ticket is still open then, where a message in a messenger is of the past.
	if _, err := tx.ExecContext(ctx, `DELETE FROM alert_told WHERE end_send_id IS NULL AND (lost = 1 OR channel_id IN (SELECT id FROM alert_channels WHERE enabled = 0 AND kind NOT IN ('pagerduty', 'jira', 'servicenow') OR tell_ended = 0))
		AND issue_id IN (SELECT id FROM issues WHERE closed_at IS NOT NULL)`); err != nil {
		return err
	}
	// Told by a version that did not keep when.
	if _, err := tx.ExecContext(ctx, "UPDATE alert_told SET first_at = ifnull(first_at, ?), told_at = ? WHERE told_at IS NULL", now, now); err != nil {
		return err
	}
	for i := range channels {
		c := &channels[i]
		if !c.Enabled || !c.TellEnded {
			continue
		}
		// Acknowledged before the channel was told: noted as not told, so that its end is.
		rule, args := channelRule(c, now)
		if _, err := tx.ExecContext(ctx, `INSERT INTO alert_told (channel_id, issue_id, level, told, first_at, told_at)
			SELECT ?, i.id, i.level, 0, ?, ?`+issueFrom+` WHERE i.acked_at IS NOT NULL
			AND NOT EXISTS (SELECT 1 FROM alert_told t WHERE t.channel_id = ? AND t.issue_id = i.id) AND `+rule, append([]any{c.ID, now, now, c.ID}, args...)...); err != nil {
			return err
		}
	}
	return nil
}

// QueueAlert puts a message in a channel's queue and notes what it tells of as told, by it: were it given up,
// that is told again.
func (s *Store) QueueAlert(ctx context.Context, tx *sql.Tx, v *AlertMessage, news *AlertNews) (int64, error) {
	now := v.queued()
	id, err := insertAlert(ctx, tx, v)
	if err != nil {
		return 0, err
	}
	told, err := tx.PrepareContext(ctx, `INSERT INTO alert_told (channel_id, issue_id, level, told, first_at, told_at, send_id, send_what, thread, via) VALUES (?, ?, ?, 1, ?, ?, ?, 'new', ?, ?)
		ON CONFLICT (channel_id, issue_id) DO UPDATE SET send_what = CASE WHEN alert_told.told = 1 AND alert_told.lost = 0 THEN 'worse' ELSE 'new' END,
		level = excluded.level, told = 1, lost = 0, first_at = ifnull(alert_told.first_at, excluded.first_at), told_at = excluded.told_at, send_id = excluded.send_id,
		thread = CASE WHEN alert_told.thread = '' THEN excluded.thread ELSE alert_told.thread END, acked_told = NULL`)
	if err != nil {
		return 0, err
	}
	defer told.Close()
	for _, i := range news.Opened {
		if _, err := told.ExecContext(ctx, v.ChannelID, i.ID, i.Level, now, now, id, v.Key, placeID(news.Via[i.ID])); err != nil {
			return 0, mapError(err)
		}
	}
	each := func(query string, list []model.Issue, args func(i *model.Issue) []any) error {
		if len(list) == 0 {
			return nil
		}
		st, err := tx.PrepareContext(ctx, query+" WHERE channel_id = ? AND issue_id = ?")
		if err != nil {
			return err
		}
		defer st.Close()
		for i := range list {
			if _, err := st.ExecContext(ctx, append(args(&list[i]), v.ChannelID, list[i].ID)...); err != nil {
				return err
			}
		}
		return nil
	}
	return id, errors.Join(
		each("UPDATE alert_told SET told_at = ?, send_id = ?, send_what = 'again'", news.Again, func(*model.Issue) []any { return []any{now, id} }),
		each("UPDATE alert_told SET end_send_id = ?", news.Ended, func(*model.Issue) []any { return []any{id} }),
		each("UPDATE alert_told SET acked_told = ?", news.Acked, func(i *model.Issue) []any { return []any{i.AckedAt} }))
}

// QueueAlive puts a sign that dcimsum works in a channel's queue. Only the last of them is in the log: one a minute
// would hide what was told.
func (s *Store) QueueAlive(ctx context.Context, tx *sql.Tx, v *AlertMessage) (int64, error) {
	if _, err := tx.ExecContext(ctx, "DELETE FROM alert_sends WHERE channel_id = ? AND kind = 'alive' AND state <> 'waiting'", v.ChannelID); err != nil {
		return 0, err
	}
	v.queued()
	return insertAlert(ctx, tx, v)
}

// queued makes a message one that waits to be sent, from when it was made on, and gives that time.
func (v *AlertMessage) queued() model.Millis {
	if v.CreatedAt == 0 {
		v.CreatedAt = model.Now()
	}
	now := v.CreatedAt
	v.State, v.NextAt = "waiting", &now
	return now
}

// loseAlerts takes back what messages told, those that the query finds, as they did not arrive: a new fault is told
// once the channel works again, if it is still there, and an end as well.
func loseAlerts(ctx context.Context, tx *sql.Tx, query string, args ...any) error {
	for _, set := range []string{
		"lost = 1 WHERE send_what = 'new' AND send_id",
		"level = 'warning' WHERE send_what = 'worse' AND send_id",
		"told_at = 0 WHERE send_what = 'again' AND send_id",
		"end_send_id = NULL WHERE end_send_id",
	} {
		if _, err := tx.ExecContext(ctx, "UPDATE alert_told SET "+set+" IN ("+query+")", args...); err != nil {
			return err
		}
	}
	return nil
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
	if v.State == "sent" {
		// The channel works, and what waited for that goes at once.
		if _, err := tx.ExecContext(ctx, "UPDATE alert_channels SET failed_at = NULL WHERE id = ? AND failed_at IS NOT NULL", v.ChannelID); err != nil {
			return 0, err
		}
	}
	return insertAlert(ctx, tx, v)
}

// WouldTell is what a channel would have told since a time, had it been as it is.
type WouldTell struct {
	// Issues are the faults, the newest first, and At when it would have told of each, by its id.
	Issues []model.Issue
	At     map[int64]model.Millis
	// Messages is how many messages that would have been, those that say that a fault is over among them.
	Messages int64
}

// AlertsWould is what a channel, stored or not, would have told between two times, from the faults there were. How
// long each lasted, the channel's hours and the quiet times are held against it; that someone said that they knew of
// one before its time is not.
func (s *Store) AlertsWould(ctx context.Context, q querier, c *model.AlertChannel, since, now model.Millis) (*WouldTell, error) {
	zone, err := zoneOf(ctx, q)
	if err != nil {
		return nil, err
	}
	scope, args := channelScope(c)
	after := model.Millis(c.AfterMinutes * time.Minute.Milliseconds())
	args = append([]any{now, now, since, after, now, after, now}, args...)
	list, err := scanIssues(ctx, q, issueQuery+" WHERE i.opened_at >= ? AND i.opened_at + ? <= coalesce(i.closed_at, ?)"+
		// One that began and ended in a quiet time was not told of.
		" AND NOT EXISTS (SELECT 1 FROM quiet_times q WHERE q.starts_at <= i.opened_at + ? AND q.ends_at >= coalesce(i.closed_at, ?) AND "+quietCovers+") AND "+
		scope+" ORDER BY i.opened_at DESC, i.id DESC LIMIT 5000", args...)
	if err != nil {
		return nil, err
	}
	out := &WouldTell{Issues: []model.Issue{}, At: map[int64]model.Millis{}}
	var times []model.Millis
	for _, i := range list {
		at, end := i.OpenedAt+after, now
		if i.ClosedAt != nil {
			end = *i.ClosedAt
		}
		told, ok := c.Hours.First(at.Time().In(zone), end.Time().In(zone), i.Level == health.Critical)
		if !ok {
			continue
		}
		out.Issues, out.At[i.ID] = append(out.Issues, i), model.Millis(told.UnixMilli())
		times = append(times, out.At[i.ID])
		if c.TellEnded && i.ClosedAt != nil {
			times = append(times, *i.ClosedAt)
		}
	}
	// What comes within three minutes is one message, as the engine gathers it.
	slices.Sort(times)
	last := model.Millis(0)
	for _, at := range times {
		if at-last > 3*60_000 {
			out.Messages, last = out.Messages+1, at
		}
	}
	return out, nil
}

// AlertChannelNames are the names of the channels by their ids.
func (s *Store) AlertChannelNames(ctx context.Context, q querier) (map[int64]string, error) {
	return namesBy(ctx, q, "SELECT id, name FROM alert_channels")
}

// AlertThreads are the keys of the messages by which a channel first heard of what it is told more of now, the first
// one first and twenty at most.
func (s *Store) AlertThreads(ctx context.Context, q querier, channel int64, n *AlertNews) ([]string, error) {
	var ids []any
	for _, list := range [][]model.Issue{n.Opened, n.Again, n.Acked, n.Ended} {
		for i := range list {
			ids = append(ids, list[i].ID)
		}
	}
	first := map[string]model.Millis{}
	for part := range slices.Chunk(ids, 500) {
		rows, err := q.QueryContext(ctx, "SELECT thread, min(first_at) FROM alert_told WHERE channel_id = ? AND thread <> '' AND issue_id IN ("+marks(len(part))+") GROUP BY thread", append([]any{channel}, part...)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var key string
			var at model.Millis
			if err := rows.Scan(&key, &at); err != nil {
				rows.Close()
				return nil, err
			}
			if was, ok := first[key]; !ok || at < was {
				first[key] = at
			}
		}
		if err := closeRows(rows); err != nil {
			return nil, err
		}
	}
	keys := slices.SortedFunc(maps.Keys(first), func(a, b string) int { return cmp.Or(cmp.Compare(first[a], first[b]), strings.Compare(a, b)) })
	return keys[:min(len(keys), 20)], nil
}

// OpenIssueCounts are how many faults are open that nobody has said they know of, by how serious they are.
func (s *Store) OpenIssueCounts(ctx context.Context, q querier) (critical, warning int64, err error) {
	err = q.QueryRowContext(ctx, "SELECT count(CASE WHEN level = 'critical' THEN 1 END), count(CASE WHEN level = 'warning' THEN 1 END) FROM issues WHERE closed_at IS NULL AND acked_at IS NULL").Scan(&critical, &warning)
	return critical, warning, err
}

// AlertPace is how a channel's messages have been going, which says when the next one may be made.
type AlertPace struct {
	// Last is when its last message about faults was put in the queue, Alive its last sign that dcimsum works, and
	// Tried when one was last tried, but for those about something deleted that are refused; zero for none.
	Last, Alive, Tried model.Millis
	// Waiting are its messages about faults that are still to be sent, and AliveWaits is whether such a sign is.
	Waiting    int64
	AliveWaits bool
}

// PaceOf is a channel's.
func (s *Store) PaceOf(ctx context.Context, q querier, channel int64) (AlertPace, error) {
	var p AlertPace
	err := q.QueryRowContext(ctx, `SELECT ifnull(max(CASE WHEN kind = 'issues' AND resend_of IS NULL THEN created_at END), 0), ifnull(max(CASE WHEN kind = 'alive' THEN created_at END), 0),
		ifnull(max(CASE WHEN NOT `+refusedLeft("s")+` THEN tried_at END), 0), count(CASE WHEN kind = 'issues' AND state = 'waiting' THEN 1 END), count(CASE WHEN kind = 'alive' AND state = 'waiting' THEN 1 END) > 0
		FROM alert_sends s WHERE channel_id = ?`, channel).Scan(&p.Last, &p.Alive, &p.Tried, &p.Waiting, &p.AliveWaits)
	return p, err
}

// WaitingAlerts is the message each channel is to send next, if its time has come. Only the
// oldest of a channel's is looked at: the others wait behind it, so that the end of a fault never
// arrives before its beginning, and a receiver that is away is asked by one message and not by
// all of them.
func (s *Store) WaitingAlerts(ctx context.Context, q querier, now model.Millis) ([]AlertMessage, error) {
	return queryAll[AlertMessage](ctx, q, selectFrom[AlertMessage]("alert_sends")+
		" WHERE id IN (SELECT min(id) FROM alert_sends WHERE state = 'waiting' GROUP BY channel_id) AND next_at <= ? ORDER BY id", now)
}

// WaitingOf are all messages of a channel that are still to be sent, the oldest first.
func (s *Store) WaitingOf(ctx context.Context, q querier, channel int64) ([]AlertMessage, error) {
	return queryAll[AlertMessage](ctx, q, selectFrom[AlertMessage]("alert_sends")+" WHERE channel_id = ? AND state = 'waiting' ORDER BY id", channel)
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
	// NextAt is when to try again, or to go on with the rest of it; zero when it arrived or is given up.
	NextAt model.Millis
	// Step is how much of it has been taken, and Ticket what was said of its ticket.
	Step   int64
	Ticket *TicketNow
}

// EndAlert stores how a try went.
func (s *Store) EndAlert(ctx context.Context, tx *sql.Tx, id int64, r AlertResult, now model.Millis) error {
	state, next, done := "sent", any(nil), any(now)
	var status any
	if r.Status != 0 {
		status = r.Status
	}
	switch {
	case r.NextAt > 0:
		state, next, done = "waiting", r.NextAt, nil
	case r.Error != "":
		state = "failed"
	}
	// Before the ticket is saved: a refusal to open one is the channel's.
	alone, before, err := refusedAlone(ctx, tx, id, &r)
	if err != nil {
		return err
	}
	if r.Ticket != nil {
		// Also of one that failed half way: what was opened is there.
		var ticket sql.NullInt64
		if err := tx.QueryRowContext(ctx, "SELECT ticket_id FROM alert_sends WHERE id = ?", id).Scan(&ticket); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if ticket.Valid {
			// It is gone when the channel was pointed at another server while the answer was on its way.
			if err := s.SaveTicket(ctx, tx, ticket.Int64, r.Ticket, now); err != nil && !errors.Is(err, ErrNotFound) {
				return err
			}
		}
	}
	// A message whose channel was turned off while it was on its way has ended as "off"; what
	// became of it is still worth keeping when it did arrive.
	res, err := tx.ExecContext(ctx, `UPDATE alert_sends SET state = ?, next_at = ?, done_at = ?, status = ?, error = ?, detail = ?, step = ?
		WHERE id = ? AND (state = 'waiting' OR error = 'off' AND ? = 'sent')`, state, next, done, status, r.Error, r.Detail, r.Step, id, state)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	const itsChannel = "(SELECT channel_id FROM alert_sends WHERE id = ?)"
	if state == "waiting" && r.Error == "" {
		// Taken as far as it went; the tries of the rest are counted from here.
		_, err := tx.ExecContext(ctx, "UPDATE alert_sends SET attempts = 0 WHERE id = ?", id)
		return err
	}
	if state != "sent" {
		if !alone {
			if _, err := tx.ExecContext(ctx, "UPDATE alert_channels SET failed_at = ifnull(failed_at, ?) WHERE id = "+itsChannel, now, id); err != nil {
				return err
			}
		}
		var ticket bool
		if err := tx.QueryRowContext(ctx, "SELECT ticket_id IS NOT NULL FROM alert_sends WHERE id = ?", id).Scan(&ticket); err != nil || state == "waiting" || alone && !ticket {
			// An event that a PagerDuty does not take is not taken the next time either, and stays in the log.
			return err
		}
		if before != 0 {
			// It was not about the one before either.
			if err := loseAlerts(ctx, tx, "?", before); err != nil {
				return err
			}
		}
		return loseAlerts(ctx, tx, "?", id)
	}
	for _, q := range []string{
		"DELETE FROM alert_told WHERE end_send_id = ?",
		// Said to be lost when its channel was turned off, and heard after all.
		"UPDATE alert_told SET lost = 0 WHERE lost = 1 AND send_id = ?",
		"UPDATE alert_channels SET failed_at = NULL WHERE failed_at IS NOT NULL AND id = " + itsChannel,
	} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	return nil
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
	var tickets []int64
	for i := range list {
		list[i].ChannelName, list[i].ChannelKind = names[list[i].ChannelID], kinds[list[i].ChannelID]
		if list[i].TicketID != nil {
			tickets = append(tickets, *list[i].TicketID)
		}
	}
	if len(tickets) == 0 {
		return nil
	}
	found, err := ticketsByID(ctx, q, tickets)
	for i := range list {
		if list[i].TicketID != nil {
			list[i].Ticket = found[*list[i].TicketID]
		}
	}
	return err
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
	case v.Ticket != nil && (v.Ticket.ChannelID == nil || *v.Ticket.ChannelID != v.ChannelID):
		return 0, &FieldError{Code: "other_server", Detail: "its ticket is on a server that the channel no longer goes to"}
	}
	now := model.Now()
	again := AlertMessage{Content: v.Content, AlertSend: model.AlertSend{
		ChannelID: v.ChannelID, Kind: v.Kind, Key: v.Key, Title: v.Title, Opened: v.Opened, Ended: v.Ended,
		State: "waiting", NextAt: &now, ResendOf: &id, By: by, CreatedAt: now, TicketID: v.TicketID, Step: v.Step,
	}}
	if v.State == "sent" {
		again.Key, again.Step = newKey, 0
	}
	next, err := insertAlert(ctx, tx, &again)
	if err != nil || v.State == "sent" {
		return next, err
	}
	// What the lost one said is told by this one, and not once more by the next.
	_, err = tx.ExecContext(ctx, "UPDATE alert_told SET send_id = ?, lost = 0 WHERE send_id = ? AND lost = 1", next, id)
	return next, err
}
