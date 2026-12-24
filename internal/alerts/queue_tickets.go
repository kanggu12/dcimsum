package alerts

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// ticketsAtOnce is how many tickets are opened in one go. What there is besides waits for the next message, some
// minutes later: a hundred at once would be nobody's to work on.
const ticketsAtOnce = 20

// together puts new issues into the groups that get a ticket each. What fails together in a rack, three devices or
// more, is one thing that happened, and so is what fails in three racks of a room or more that way. All other issues
// are apart, but for those that say in several ways that one device does not answer.
func together(list []model.Issue) [][]model.Issue {
	rack := func(i *model.Issue) int64 {
		if i.RackID == nil {
			return 0
		}
		return *i.RackID
	}
	room := func(i *model.Issue) int64 {
		if i.RoomID == nil {
			return 0
		}
		return *i.RoomID
	}
	// The devices with something wrong in each rack, the rack itself as device 0.
	things := map[int64]map[int64]bool{}
	in := map[int64]int64{}
	for i := range list {
		if r := rack(&list[i]); r != 0 {
			if things[r] == nil {
				things[r] = map[int64]bool{}
			}
			things[r][list[i].DeviceID], in[r] = true, room(&list[i])
		}
	}
	racks := map[int64]int{}
	for r, t := range things {
		if len(t) >= wave {
			racks[in[r]]++
		}
	}
	type key struct {
		what string
		id   int64
	}
	var out [][]model.Issue
	at := map[key]int{}
	for i := range list {
		is := &list[i]
		k := key{"issue", is.ID}
		switch r, m := rack(is), room(is); {
		case m != 0 && racks[m] >= wave && (len(things[r]) >= wave || r == 0 && is.DeviceID == 0):
			k = key{"room", m}
		case r != 0 && len(things[r]) >= wave:
			k = key{"rack", r}
		case is.DeviceID != 0 && waysIn[is.Code] != "":
			k = key{"device", is.DeviceID}
		}
		n, ok := at[k]
		if !ok {
			n, at[k] = len(out), len(out)
			out = append(out, nil)
		}
		out[n] = append(out[n], *is)
	}
	return out
}

// CountTickets is how many tickets a channel would have opened for some issues, the times at which it would have told
// of each by their ids.
func CountTickets(list []model.Issue, at map[int64]model.Millis, same model.Millis) int64 {
	type thing struct {
		device, rack, room int64
		code, subject      string
	}
	of := func(i *model.Issue) thing {
		t := thing{device: i.DeviceID, code: i.Code, subject: i.Subject}
		if i.DeviceID == 0 && i.RackID != nil {
			t.rack = *i.RackID
		} else if i.DeviceID == 0 && i.RoomID != nil {
			t.room = *i.RoomID
		}
		return t
	}
	last := map[thing]model.Millis{}
	var batch []model.Issue
	var from model.Millis
	n := int64(0)
	// The newest is first in the list. What comes within three minutes is gathered, as the engine does.
	for k := len(list) - 1; k >= 0; k-- {
		i := &list[k]
		ended, was := last[of(i)]
		end := model.Millis(1) << 62
		if i.ClosedAt != nil {
			end = *i.ClosedAt
		}
		last[of(i)] = end
		if was && at[i.ID]-ended <= same {
			continue
		}
		if len(batch) > 0 && at[i.ID]-from > 3*60_000 {
			n += int64(len(together(batch)))
			batch = nil
		}
		if len(batch) == 0 {
			from = at[i.ID]
		}
		batch = append(batch, *i)
	}
	return n + int64(len(together(batch)))
}

// queueTickets puts what a channel is to be told in the queue, as one message for each ticket that it is about, with
// the tickets that are to be opened. It is false when nothing has to be said.
func (e *Engine) queueTickets(ctx context.Context, tx *sql.Tx, c *model.AlertChannel, due *store.AlertNews, at model.Millis) (bool, error) {
	var ids, opened []int64
	for _, l := range [][]model.Issue{due.Opened, due.Acked, due.Ended} {
		for i := range l {
			ids = append(ids, l[i].ID)
		}
	}
	for i := range due.Opened {
		opened = append(opened, due.Opened[i].ID)
	}
	has, err := e.store.ChannelTickets(ctx, tx, c.ID, ids)
	if err != nil {
		return false, err
	}
	told, err := e.store.AlertTold(ctx, tx, c.ID, opened)
	if err != nil {
		return false, err
	}
	var unknown []int64
	for _, id := range opened {
		if has[id] == nil {
			unknown = append(unknown, id)
		}
	}
	before, err := e.store.TicketsBefore(ctx, tx, c.ID, unknown, at-c.Ticket.SameFor())
	if err != nil {
		return false, err
	}
	// part is what one ticket is told.
	type part struct {
		ticket  *model.Ticket
		news    store.AlertNews
		changed map[int64]string
	}
	parts := map[int64]*part{}
	var order []int64
	of := func(t *model.Ticket) *part {
		p := parts[t.ID]
		if p == nil {
			p = &part{ticket: t, news: store.AlertNews{Via: due.Via}, changed: map[int64]string{}}
			parts[t.ID], order = p, append(order, t.ID)
		}
		return p
	}
	var fresh, quiet []model.Issue
	for _, i := range due.Opened {
		if t := has[i.ID]; t != nil {
			if t.Gone {
				// Somebody deleted it: no other one is opened in its place.
				quiet = append(quiet, i)
				continue
			}
			p := of(t)
			p.news.Opened = append(p.news.Opened, i)
			if was, ok := told[i.ID]; t.Key != "" && ok && !was.Lost {
				p.changed[i.ID] = worse
			} else if t.Key != "" {
				p.changed[i.ID] = back
			}
			continue
		}
		b := before[i.ID]
		if b == nil || b.Ticket.Gone {
			fresh = append(fresh, i)
			continue
		}
		if err := e.store.LinkTicket(ctx, tx, b.Ticket.ID, i.ID); err != nil {
			return false, err
		}
		how := back
		if b.Unsaid {
			// It never heard that this was over, and need not hear that it is not.
			if err := e.store.ForgetTold(ctx, tx, c.ID, b.Before); err != nil {
				return false, err
			}
			if how = worse; b.Ticket.Key != "" && (i.Level != health.Critical || b.Level == health.Critical) {
				quiet = append(quiet, i)
				continue
			}
		}
		p := of(b.Ticket)
		p.news.Opened = append(p.news.Opened, i)
		if b.Ticket.Key != "" {
			p.changed[i.ID] = how
		}
	}
	for n, group := range together(fresh) {
		if n >= ticketsAtOnce {
			break
		}
		var about []int64
		for i := range group {
			about = append(about, group[i].ID)
		}
		t := &model.Ticket{ChannelID: &c.ID, Kind: c.Kind, Ref: NewRef(""), CreatedAt: at}
		if t.ID, err = e.store.AddTicket(ctx, tx, t, about...); err != nil {
			return false, err
		}
		of(t).news.Opened = group
	}
	var acked []model.Issue
	for _, i := range due.Acked {
		if t := has[i.ID]; t != nil && t.Key != "" && !t.Gone {
			p := of(t)
			p.news.Acked = append(p.news.Acked, i)
		} else {
			acked = append(acked, i)
		}
	}
	for _, i := range due.Ended {
		if t := has[i.ID]; t != nil && t.Key != "" && !t.Gone {
			p := of(t)
			p.news.Ended = append(p.news.Ended, i)
		} else if err := e.store.ForgetTold(ctx, tx, c.ID, i.ID); err != nil {
			return false, err
		}
	}
	if err := e.store.NoteTold(ctx, tx, c.ID, quiet, at); err != nil {
		return false, err
	}
	if err := e.store.NoteAcked(ctx, tx, c.ID, acked); err != nil {
		return false, err
	}
	for _, id := range order {
		p := parts[id]
		m := e.message(ctx, "issues", at)
		if err := m.fill(ctx, tx, e.store, c.ID, &p.news); err != nil {
			return false, err
		}
		for i := range m.Opened {
			m.Opened[i].Changed = p.changed[m.Opened[i].ID]
		}
		if m.TicketOpen, m.TicketAll, err = e.store.OpenOf(ctx, tx, id, at); err != nil {
			return false, err
		}
		content, err := json.Marshal(m)
		if err != nil {
			return false, err
		}
		if _, err := e.store.QueueAlert(ctx, tx, &store.AlertMessage{Content: content, AlertSend: model.AlertSend{
			ChannelID: c.ID, Kind: m.Event, Key: NewKey(), Title: m.title(how{lang: c.Language, title: c.TitleTemplate}), Opened: m.OpenedCount, Ended: m.EndedCount, CreatedAt: at, TicketID: &id,
		}}, &p.news); err != nil {
			return false, err
		}
	}
	return len(order) > 0, nil
}
