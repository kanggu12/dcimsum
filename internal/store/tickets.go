package store

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Tickets: what channels opened in a Jira or a ServiceNow, which issues each is about, and the state it was
// last seen in. A ticket is put here in the same write that queues the message which opens it, so that an
// issue has one ticket however often the opening is tried.

var ticketQuery = selectFrom[model.Ticket]("tickets")

// fillTickets adds the names of their channels.
func fillTickets(ctx context.Context, q querier, list []model.Ticket) error {
	if len(list) == 0 {
		return nil
	}
	names, err := namesBy(ctx, q, "SELECT id, name FROM alert_channels")
	if err != nil {
		return err
	}
	for i := range list {
		if list[i].ChannelID != nil {
			list[i].Channel = names[*list[i].ChannelID]
		}
	}
	return nil
}

// GetTicket is one ticket.
func (s *Store) GetTicket(ctx context.Context, q querier, id int64) (*model.Ticket, error) {
	v, err := queryOne[model.Ticket](ctx, q, ticketQuery+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	one := []model.Ticket{*v}
	err = fillTickets(ctx, q, one)
	return &one[0], err
}

// ticketsByID are the tickets with some ids.
func ticketsByID(ctx context.Context, q querier, ids []int64) (map[int64]*model.Ticket, error) {
	out := map[int64]*model.Ticket{}
	slices.Sort(ids)
	for part := range slices.Chunk(slices.Compact(ids), 500) {
		args := make([]any, len(part))
		for i, id := range part {
			args[i] = id
		}
		list, err := queryAll[model.Ticket](ctx, q, ticketQuery+" WHERE id IN ("+marks(len(args))+")", args...)
		if err != nil {
			return nil, err
		}
		if err := fillTickets(ctx, q, list); err != nil {
			return nil, err
		}
		for i := range list {
			out[list[i].ID] = &list[i]
		}
	}
	return out, nil
}

// issueTickets are the tickets that are about some issues, by the issues' ids, the oldest first.
func issueTickets(ctx context.Context, q querier, issues []any) (map[int64][]model.Ticket, error) {
	type link struct{ ticket, issue int64 }
	var links []link
	for part := range slices.Chunk(issues, 500) {
		rows, err := q.QueryContext(ctx, "SELECT ticket_id, issue_id FROM ticket_issues WHERE issue_id IN ("+marks(len(part))+") ORDER BY ticket_id", part...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var l link
			if err := rows.Scan(&l.ticket, &l.issue); err != nil {
				rows.Close()
				return nil, err
			}
			links = append(links, l)
		}
		if err := closeRows(rows); err != nil {
			return nil, err
		}
	}
	if len(links) == 0 {
		return nil, nil
	}
	tickets := make([]int64, len(links))
	for i, l := range links {
		tickets[i] = l.ticket
	}
	// As the person sees them, also in what a write hands back: a title names issues of other places.
	found, err := ticketsByID(ctx, seen{q}, tickets)
	if err != nil {
		return nil, err
	}
	out := map[int64][]model.Ticket{}
	for _, l := range links {
		if t := found[l.ticket]; t != nil {
			out[l.issue] = append(out[l.issue], *t)
		}
	}
	return out, nil
}

// fillIssueTickets adds to issues the tickets that are about them.
func fillIssueTickets(ctx context.Context, q querier, list []model.Issue) error {
	ids := make([]any, len(list))
	for i := range list {
		ids[i] = list[i].ID
	}
	found, err := issueTickets(ctx, q, ids)
	for i := range list {
		if list[i].Tickets = found[list[i].ID]; list[i].Tickets == nil {
			list[i].Tickets = []model.Ticket{}
		}
	}
	return err
}

// AddTicket puts a ticket that is to be opened, or one there is, with the issues it is about.
func (s *Store) AddTicket(ctx context.Context, tx *sql.Tx, t *model.Ticket, issues ...int64) (int64, error) {
	cols, args := values(t)
	id, err := insertID(ctx, tx, "INSERT INTO tickets ("+names(cols[1:])+") VALUES (?"+strings.Repeat(", ?", len(cols)-2)+")", args[1:]...)
	if err != nil {
		return 0, err
	}
	return id, s.LinkTicket(ctx, tx, id, issues...)
}

// LinkTicket notes that a ticket is about more issues.
func (s *Store) LinkTicket(ctx context.Context, tx *sql.Tx, ticket int64, issues ...int64) error {
	about := func() (n int64, err error) {
		err = tx.QueryRowContext(ctx, "SELECT count(*) FROM ticket_issues WHERE ticket_id = ?", ticket).Scan(&n)
		return n, err
	}
	before, err := about()
	if err != nil {
		return err
	}
	for _, i := range issues {
		if _, err := tx.ExecContext(ctx, "INSERT INTO ticket_issues (ticket_id, issue_id) VALUES (?, ?) ON CONFLICT DO NOTHING", ticket, i); err != nil {
			return mapError(err)
		}
	}
	now, err := about()
	if err != nil || now == before {
		return err
	}
	// How many it was ever about: an issue that goes with its device leaves no trace in ticket_issues, and the title may be
	// about it.
	_, err = tx.ExecContext(ctx, "UPDATE tickets SET linked = linked + ? WHERE id = ?", now-before, ticket)
	return err
}

// ChannelTickets are the tickets of a channel that are about some issues, by the issues' ids.
func (s *Store) ChannelTickets(ctx context.Context, q querier, channel int64, issues []int64) (map[int64]*model.Ticket, error) {
	of := map[int64]int64{}
	for part := range slices.Chunk(issues, 500) {
		args := []any{channel}
		for _, id := range part {
			args = append(args, id)
		}
		// The newest, were there two: the older one is then what somebody unlinked.
		found, err := countBy(ctx, q, "SELECT l.issue_id, max(l.ticket_id) FROM ticket_issues l JOIN tickets t ON t.id = l.ticket_id WHERE t.channel_id = ? AND l.issue_id IN ("+marks(len(part))+") GROUP BY l.issue_id", args...)
		if err != nil {
			return nil, err
		}
		for issue, ticket := range found {
			of[issue] = ticket
		}
	}
	var ids []int64
	for _, t := range of {
		ids = append(ids, t)
	}
	tickets, err := ticketsByID(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	out := map[int64]*model.Ticket{}
	for issue, t := range of {
		out[issue] = tickets[t]
	}
	return out, nil
}

// sameThing is the SQL for two issues, as a and b, that are of the same thing: the same kind on the same part of the
// same device, rack or room. An issue that is back is a new one.
func sameThing(a, b string) string {
	conds := []string{a + ".code = " + b + ".code", a + ".subject = " + b + ".subject"}
	for _, c := range []string{"device_id", "rack_id", "room_id"} {
		conds = append(conds, "ifnull("+a+"."+c+", 0) = ifnull("+b+"."+c+", 0)")
	}
	return strings.Join(conds, " AND ")
}

// Back is a ticket about the same thing as an issue that has none.
type Back struct {
	Ticket *model.Ticket
	// Before is the issue it was about, which is over, and Unsaid whether the ticket was not told so yet: then
	// nothing has to be said of its being back either. Level is how serious it was told as.
	Before int64
	Unsaid bool
	Level  string
}

// thing is what an issue is of, by which one that is back is known.
type thing struct {
	code, subject      string
	device, rack, room int64
}

// TicketsBefore are the tickets of a channel about the issues that some new ones are the return of, by the new ones' ids:
// of those that were over no earlier than since, the last. The issues that ended since then are read once, for all of
// the new ones: a hall that goes down is thousands of them, and each would otherwise go through every ticket there is.
func (s *Store) TicketsBefore(ctx context.Context, q querier, channel int64, issues []int64, since model.Millis) (map[int64]*Back, error) {
	if len(issues) == 0 {
		return nil, nil
	}
	const of = "i.id, i.code, i.subject, ifnull(i.device_id, 0), ifnull(i.rack_id, 0), ifnull(i.room_id, 0)"
	read := func(query string, args []any, take func(id int64, t thing, ticket int64)) error {
		rows, err := q.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id, ticket int64
			var t thing
			if err := rows.Scan(&id, &t.code, &t.subject, &t.device, &t.rack, &t.room, &ticket); err != nil {
				rows.Close()
				return err
			}
			take(id, t, ticket)
		}
		return closeRows(rows)
	}
	type past struct{ issue, ticket int64 }
	last := map[thing]past{}
	// By the time they ended first, which has an index, and only then by whose ticket it is.
	if err := read("SELECT "+of+`, (SELECT max(l.ticket_id) FROM ticket_issues l JOIN tickets t ON t.id = l.ticket_id WHERE l.issue_id = i.id AND t.channel_id = ?) FROM issues i
		WHERE i.closed_at >= ? AND EXISTS (SELECT 1 FROM ticket_issues l JOIN tickets t ON t.id = l.ticket_id WHERE l.issue_id = i.id AND t.channel_id = ?) ORDER BY i.closed_at, i.id`,
		[]any{channel, since, channel}, func(id int64, t thing, ticket int64) { last[t] = past{id, ticket} }); err != nil || len(last) == 0 {
		return nil, err
	}
	found := map[int64]past{}
	var before, tickets []int64
	for part := range slices.Chunk(issues, 500) {
		args := make([]any, len(part))
		for i, id := range part {
			args[i] = id
		}
		if err := read("SELECT "+of+", 0 FROM issues i WHERE i.id IN ("+marks(len(part))+")", args, func(id int64, t thing, _ int64) {
			if p, ok := last[t]; ok && p.issue != id {
				found[id] = p
				before, tickets = append(before, p.issue), append(tickets, p.ticket)
			}
		}); err != nil {
			return nil, err
		}
	}
	byID, err := ticketsByID(ctx, q, tickets)
	if err != nil {
		return nil, err
	}
	levels, err := s.unsaid(ctx, q, channel, before)
	if err != nil {
		return nil, err
	}
	out := map[int64]*Back{}
	for id, p := range found {
		if t := byID[p.ticket]; t != nil {
			level, unsaid := levels[p.issue]
			// Each its own: what is said of one ticket here is not said of the others.
			own := *t
			out[id] = &Back{Ticket: &own, Before: p.issue, Unsaid: unsaid, Level: level}
		}
	}
	return out, nil
}

// unsaid are the issues out of some whose end a channel was not told of, with how serious it was told that each is.
func (s *Store) unsaid(ctx context.Context, q querier, channel int64, issues []int64) (map[int64]string, error) {
	out := map[int64]string{}
	for part := range slices.Chunk(issues, 500) {
		args := []any{channel}
		for _, id := range part {
			args = append(args, id)
		}
		levels, err := namesBy(ctx, q, "SELECT issue_id, level FROM alert_told WHERE channel_id = ? AND end_send_id IS NULL AND issue_id IN ("+marks(len(part))+")", args...)
		if err != nil {
			return nil, err
		}
		maps.Copy(out, levels)
	}
	return out, nil
}

// ToldAs is how a channel was told of an issue.
type ToldAs struct {
	Level string
	// Lost is whether it was not, as the message was given up.
	Lost bool
}

// AlertTold are the issues out of some that a channel was told of, by their ids.
func (s *Store) AlertTold(ctx context.Context, q querier, channel int64, issues []int64) (map[int64]ToldAs, error) {
	out := map[int64]ToldAs{}
	for part := range slices.Chunk(issues, 500) {
		args := []any{channel}
		for _, id := range part {
			args = append(args, id)
		}
		rows, err := q.QueryContext(ctx, "SELECT issue_id, level, lost FROM alert_told WHERE channel_id = ? AND told = 1 AND issue_id IN ("+marks(len(part))+")", args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var t ToldAs
			if err := rows.Scan(&id, &t.Level, &t.Lost); err != nil {
				rows.Close()
				return nil, err
			}
			out[id] = t
		}
		if err := closeRows(rows); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// NoteTold notes issues as told to a channel without a message.
func (s *Store) NoteTold(ctx context.Context, tx *sql.Tx, channel int64, issues []model.Issue, now model.Millis) error {
	for i := range issues {
		if _, err := tx.ExecContext(ctx, `INSERT INTO alert_told (channel_id, issue_id, level, told, first_at, told_at) VALUES (?, ?, ?, 1, ?, ?)
			ON CONFLICT (channel_id, issue_id) DO UPDATE SET level = excluded.level, told = 1, lost = 0, told_at = excluded.told_at`, channel, issues[i].ID, issues[i].Level, now, now); err != nil {
			return mapError(err)
		}
	}
	return nil
}

// NoteAcked notes that a channel need not hear who knows of some issues.
func (s *Store) NoteAcked(ctx context.Context, tx *sql.Tx, channel int64, issues []model.Issue) error {
	for i := range issues {
		if _, err := tx.ExecContext(ctx, "UPDATE alert_told SET acked_told = ? WHERE channel_id = ? AND issue_id = ?", issues[i].AckedAt, channel, issues[i].ID); err != nil {
			return err
		}
	}
	return nil
}

// ForgetTold takes issues that are over off what a channel knows of, without a message.
func (s *Store) ForgetTold(ctx context.Context, tx *sql.Tx, channel int64, issues ...int64) error {
	for _, id := range issues {
		if _, err := tx.ExecContext(ctx, "DELETE FROM alert_told WHERE channel_id = ? AND issue_id = ?", channel, id); err != nil {
			return err
		}
	}
	return nil
}

// inScope are the open issues that a channel is for.
func inScope(ctx context.Context, q querier, c *model.AlertChannel) (map[int64]string, error) {
	scope, args := channelScope(c)
	return namesBy(ctx, q, "SELECT i.id, i.level"+issueFrom+" WHERE i.closed_at IS NULL AND "+scope, args...)
}

// passOver notes the open issues that a channel is for as known to it, but for those that it was for before, so that
// nothing is opened for each of them. They have no time at which it heard of them, so that they are not passed on
// either.
func passOver(ctx context.Context, tx *sql.Tx, c *model.AlertChannel, before map[int64]string) error {
	now, err := inScope(ctx, tx, c)
	if err != nil {
		return err
	}
	at := model.Now()
	for id, level := range now {
		if _, had := before[id]; had {
			continue
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO alert_told (channel_id, issue_id, level, told, told_at) VALUES (?, ?, ?, 1, ?) ON CONFLICT DO NOTHING", c.ID, id, level, at); err != nil {
			return mapError(err)
		}
	}
	return nil
}

// OpenOf is how many of the issues of a ticket are still there, those that ended just now among them: the ticket hears
// of their end when they have been over for a while.
func (s *Store) OpenOf(ctx context.Context, q querier, ticket int64, now model.Millis) (open, all int64, err error) {
	err = q.QueryRowContext(ctx, "SELECT count(CASE WHEN i.closed_at IS NULL OR i.closed_at > ? THEN 1 END), count(*) FROM ticket_issues l JOIN issues i ON i.id = l.issue_id WHERE l.ticket_id = ?", now-overFor, ticket).Scan(&open, &all)
	return open, all, err
}

// NeverOpened are the tickets that were to be opened for issues which are all over, and that nothing waits to open.
func (s *Store) NeverOpened(ctx context.Context, q querier) ([]int64, error) {
	return idsOf(ctx, q, `SELECT t.id FROM tickets t WHERE t.ticket_key = '' AND EXISTS (SELECT 1 FROM ticket_issues l WHERE l.ticket_id = t.id)
		AND NOT EXISTS (SELECT 1 FROM ticket_issues l JOIN issues i ON i.id = l.issue_id WHERE l.ticket_id = t.id AND i.closed_at IS NULL)
		AND NOT EXISTS (SELECT 1 FROM alert_sends w WHERE w.ticket_id = t.id AND w.state = 'waiting')`)
}

// DropTicket takes away one that was to be opened and will not be.
func (s *Store) DropTicket(ctx context.Context, tx *sql.Tx, id int64) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM tickets WHERE id = ? AND ticket_key = ''", id)
	return err
}

// TicketNow is what a service said of a ticket. What is empty was not said, and stays as it was.
type TicketNow struct {
	RemoteID, Key, URL string
	Title              string
	// State is in the service's words, StateID by its id and Phase what it comes to; Read says that they were read.
	State, StateID, Phase string
	Read                  bool
	// BackTo is the state that dcimsum moved it from, and Back that it was moved back there.
	BackTo string
	Back   bool
	Gone   bool
}

// The paces at which states are read. A ticket that somebody works on changes within the hour; one that is done
// while its issue is over is of the past.
const (
	readOften  = 5 * 60_000
	readHourly = hourMS
	readDaily  = 24 * hourMS
)

// SaveTicket notes what a service said of a ticket, and when to ask again.
func (s *Store) SaveTicket(ctx context.Context, tx *sql.Tx, id int64, n *TicketNow, now model.Millis) error {
	t, err := s.GetTicket(ctx, tx, id)
	if err != nil {
		return err
	}
	set := func(into *string, v string) {
		if v != "" {
			*into = v
		}
	}
	set(&t.RemoteID, n.RemoteID)
	set(&t.Key, n.Key)
	set(&t.URL, n.URL)
	set(&t.Title, n.Title)
	set(&t.BackTo, n.BackTo)
	if n.Back {
		t.BackTo = ""
	}
	t.Gone = n.Gone
	if n.Read {
		if t.State != n.State || t.Phase != n.Phase {
			t.ChangedAt = &now
		}
		t.State, t.StateID, t.Phase = n.State, n.StateID, n.Phase
	}
	if n.Read || n.Gone {
		t.CheckedAt = &now
	}
	if t.CheckAt, err = s.nextRead(ctx, tx, t, now); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE tickets SET remote_id = ?, ticket_key = ?, url = ?, title = ?, state = ?, state_id = ?, phase = ?, back_to = ?, gone = ?, changed_at = ?, checked_at = ?, check_at = ? WHERE id = ?",
		t.RemoteID, t.Key, t.URL, t.Title, t.State, t.StateID, t.Phase, t.BackTo, t.Gone, t.ChangedAt, t.CheckedAt, t.CheckAt, id)
	return err
}

// nextRead is when a ticket's state is to be read next: often while something of it is still to be done here or
// there, and not any more a month after both were over.
func (s *Store) nextRead(ctx context.Context, q querier, t *model.Ticket, now model.Millis) (*model.Millis, error) {
	if t.RemoteID == "" || t.ChannelID == nil {
		return nil, nil
	}
	var open bool
	var last model.Millis
	// The issues and the work orders that are not over, and when the last of the others was.
	if err := q.QueryRowContext(ctx, `SELECT count(CASE WHEN i.closed_at IS NULL THEN 1 END) > 0, ifnull(max(i.closed_at), 0) FROM ticket_issues l JOIN issues i ON i.id = l.issue_id WHERE l.ticket_id = ?`, t.ID).Scan(&open, &last); err != nil {
		return nil, err
	}
	var work bool
	var done model.Millis
	if err := q.QueryRowContext(ctx, "SELECT count(CASE WHEN w.state NOT IN "+closedStates+" THEN 1 END) > 0, ifnull(max(ifnull(w.done_at, w.updated_at)), 0) FROM work_orders w WHERE w.ticket_id = ?", t.ID).Scan(&work, &done); err != nil {
		return nil, err
	}
	since := now - max(last, done, t.CreatedAt)
	gap := model.Millis(readOften)
	switch over := t.Phase == "done" || t.Gone; {
	case (open || work) && !over:
	case open || work || !over && since < readDaily:
		// Done there and not here, or the other way round: somebody may still turn to it.
		gap = readHourly
	case over && since > readDaily*2, since > 30*readDaily:
		return nil, nil
	default:
		gap = readDaily
	}
	at := now + gap
	return &at, nil
}

// TicketsToRead are the tickets of a channel whose states are to be read, those that waited longest first.
func (s *Store) TicketsToRead(ctx context.Context, q querier, channel int64, now model.Millis, limit int) ([]model.Ticket, error) {
	return queryAll[model.Ticket](ctx, q, ticketQuery+" WHERE channel_id = ? AND check_at <= ? AND remote_id <> '' ORDER BY check_at, id LIMIT "+itoa(limit), channel, now)
}

// UnreadTickets is whether a channel has a ticket that was never read, as one that somebody linked just now.
func (s *Store) UnreadTickets(ctx context.Context, q querier, channel int64) (bool, error) {
	var any bool
	err := q.QueryRowContext(ctx, "SELECT count(*) > 0 FROM tickets WHERE channel_id = ? AND check_at IS NOT NULL AND checked_at IS NULL AND remote_id <> ''", channel).Scan(&any)
	return any, err
}

// NoteReading notes how a reading of a channel's tickets went; class is empty when it was answered. It is false when
// the pages show the same as before.
func (s *Store) NoteReading(ctx context.Context, tx *sql.Tx, channel int64, class, detail string, now model.Millis) (bool, error) {
	var was string
	if err := tx.QueryRowContext(ctx, "SELECT read_error FROM alert_channels WHERE id = ?", channel).Scan(&was); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	_, err := tx.ExecContext(ctx, "UPDATE alert_channels SET read_at = ?, read_error = ?, read_detail = ? WHERE id = ?", now, class, detail, channel)
	return was != class, err
}

// LinkWork links a work order to the ticket at its address, when that is in the system of one of the channels: t, as
// model.TicketIn found it, or nil. The state of one that is new here is read soon.
func (s *Store) LinkWork(ctx context.Context, tx *sql.Tx, order int64, t *model.Ticket, by string) error {
	if t == nil {
		_, err := tx.ExecContext(ctx, "UPDATE work_orders SET ticket_id = NULL WHERE id = ?", order)
		return err
	}
	// Its mark has the address that it was linked by in it: a Jira still knows a ticket by that after it was moved to
	// another project and has another key.
	ref := "linked-" + t.Kind + "-" + itoa(int(*t.ChannelID)) + "-" + t.RemoteID
	have, err := queryOne[model.Ticket](ctx, tx, ticketQuery+" WHERE channel_id = ? AND (ticket_key <> '' AND ticket_key = ? OR remote_id = ? OR ref = ?) ORDER BY ref = ?, id DESC LIMIT 1", *t.ChannelID, t.Key, t.RemoteID, ref, ref)
	id := int64(0)
	switch {
	case errors.Is(err, ErrNotFound):
		n := *t
		now := model.Now()
		n.Ref, n.By, n.CreatedAt, n.CheckAt = ref, by, now, &now
		if id, err = s.AddTicket(ctx, tx, &n); err != nil {
			return err
		}
	case err != nil:
		return err
	default:
		id = have.ID
	}
	_, err = tx.ExecContext(ctx, "UPDATE work_orders SET ticket_id = ? WHERE id = ?", id, order)
	return err
}

// SetWorkTicket links a work order to a ticket that was opened for it, and has its address be the ticket's.
func (s *Store) SetWorkTicket(ctx context.Context, tx *sql.Tx, order, ticket int64, url string) error {
	res, err := tx.ExecContext(ctx, "UPDATE work_orders SET ticket_id = ?, ticket_url = ?, version = version + 1, updated_at = ? WHERE id = ?", ticket, url, model.Now(), order)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrNotFound)
	}
	return nil
}

// leaveTickets lets go of the tickets of a channel that goes to another server from now on: they are still where they
// are, and what has the same number in the other one is somebody else's. What was waiting to be sent to them is not, and
// the channel knows of no issue any more.
func (s *Store) leaveTickets(ctx context.Context, tx *sql.Tx, channel int64) error {
	now := model.Now()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{"UPDATE alert_sends SET state = 'failed', error = 'off', detail = 'the channel goes to another server now', next_at = NULL, done_at = ? WHERE channel_id = ? AND state = 'waiting' AND ticket_id IS NOT NULL", []any{now, channel}},
		{"DELETE FROM alert_told WHERE channel_id = ?", []any{channel}},
		{"DELETE FROM tickets WHERE channel_id = ? AND ticket_key = ''", []any{channel}},
		// Their marks are given up as well: a ticket of the other server may be linked by the same key.
		{"UPDATE tickets SET channel_id = NULL, check_at = NULL, ref = '" + leftKey + "' || id WHERE channel_id = ?", []any{channel}},
	} {
		if _, err := tx.ExecContext(ctx, q.sql, q.args...); err != nil {
			return mapError(err)
		}
	}
	return nil
}

// LeaveTicket lets go of one that was opened while its channel was pointed at another server.
func (s *Store) LeaveTicket(ctx context.Context, tx *sql.Tx, id int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE tickets SET channel_id = NULL, check_at = NULL WHERE id = ?", id)
	return err
}

// DropChannelTickets takes away the tickets of a channel that opened none in truth, as those of the example.
func (s *Store) DropChannelTickets(ctx context.Context, tx *sql.Tx, channel int64) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM tickets WHERE channel_id = ?", channel)
	return err
}

// DateSends gives the messages of a channel that were made at a time a try and an end of then, as the example does
// for what it says it told.
func (s *Store) DateSends(ctx context.Context, tx *sql.Tx, channel int64, made model.Millis) error {
	_, err := tx.ExecContext(ctx, "UPDATE alert_sends SET tried_at = ?, done_at = ? WHERE channel_id = ? AND created_at = ?", made+800, made+1200, channel, made)
	return err
}

// Scope is how many open issues a channel, stored or not, is for.
func (s *Store) Scope(ctx context.Context, q querier, c *model.AlertChannel) (int64, error) {
	list, err := inScope(ctx, q, c)
	return int64(len(list)), err
}

// WorkTicketPending is a ticket that was to be opened for a work order and whose key never came: the next try goes
// on with it, and finds what the first one may have opened. ref is the mark that all of the order's have in front.
func (s *Store) WorkTicketPending(ctx context.Context, q querier, channel int64, ref string) (*model.Ticket, error) {
	v, err := queryOne[model.Ticket](ctx, q, ticketQuery+` WHERE channel_id = ? AND ticket_key = '' AND ref LIKE ? ESCAPE '\' ORDER BY id DESC LIMIT 1`, channel, likeEscape(ref)+"%")
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return v, err
}

// fillWorkTickets adds their tickets to work orders.
func fillWorkTickets(ctx context.Context, q querier, list []model.WorkOrder) error {
	var ids []int64
	for i := range list {
		if list[i].TicketID != nil {
			ids = append(ids, *list[i].TicketID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	found, err := ticketsByID(ctx, seen{q}, ids)
	for i := range list {
		if list[i].TicketID != nil {
			list[i].Ticket = found[*list[i].TicketID]
		}
	}
	return err
}

// overFor is how long an issue has to be over before its ticket is told: one that comes and goes would have a comment
// for each time.
const overFor = 10 * 60_000

// endedLong is the SQL, with the time before which they ended as its argument, for the issues as i that have been over
// for a while and are not back.
var endedLong = "i.closed_at <= ? AND NOT EXISTS (SELECT 1 FROM issues o WHERE o.closed_at IS NULL AND " + sameThing("o", "i") + ")"

// tidyEach settles what a channel with something of its own for each issue is told of: it always hears of the end and
// of who knows of one, it is not told again of what it has, and it has no use for a sign that dcimsum works.
func tidyEach(in *model.AlertChannelFields) {
	in.TellEnded, in.TellAcked, in.RepeatHours, in.AliveMinutes = true, true, 0, 0
}
