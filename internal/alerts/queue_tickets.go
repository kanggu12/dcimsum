package alerts

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// ticketsAtOnce is how many tickets are opened in one go. What there is besides waits for the next message, some
// minutes later: a hundred at once would be nobody's to work on.
const ticketsAtOnce = 20

// near is how far apart two issues may have begun that are taken for one thing that happened: a rack that lost its power
// is found by collections that are minutes apart. What has been wrong since last week is another matter, also when the
// channel hears of both together, as at the beginning of its hours.
const near = 5 * time.Minute

// spell are issues that began one soon after the other, by when the first and the last of them did.
type spell struct{ from, to model.Millis }

// spells puts times into spells, and says of each time which it is in.
func spells(times []model.Millis) []spell {
	slices.Sort(times)
	var out []spell
	for _, at := range times {
		if n := len(out); n > 0 && at-out[n-1].to <= model.Millis(near.Milliseconds()) {
			out[n-1].to = at
			continue
		}
		out = append(out, spell{at, at})
	}
	return out
}

// spellOf is the one that a time is in, -1 for none.
func spellOf(list []spell, at model.Millis) int {
	return slices.IndexFunc(list, func(s spell) bool { return s.from <= at && at <= s.to })
}

// together puts new issues into the groups that get a ticket each. What fails together in a rack, three devices or
// more within minutes, is one thing that happened, and so is what fails in three racks of a room or more that way. All
// other issues are apart, but for those that say in several ways that one device does not answer.
func together(list []model.Issue) [][]model.Issue {
	id := func(p *int64) int64 {
		if p == nil {
			return 0
		}
		return *p
	}
	// When something of each rack began, and the devices of each such spell, the rack itself as device 0.
	began := map[int64][]model.Millis{}
	for i := range list {
		if r := id(list[i].RackID); r != 0 {
			began[r] = append(began[r], list[i].OpenedAt)
		}
	}
	type part struct {
		rack int64
		n    int
	}
	of := map[int64][]spell{}
	for r, times := range began {
		of[r] = spells(times)
	}
	in := func(i *model.Issue) part {
		r := id(i.RackID)
		return part{r, spellOf(of[r], i.OpenedAt)}
	}
	things := map[part]map[int64]bool{}
	room := map[int64]int64{}
	for i := range list {
		if r := id(list[i].RackID); r != 0 {
			p := in(&list[i])
			if things[p] == nil {
				things[p] = map[int64]bool{}
			}
			things[p][list[i].DeviceID], room[r] = true, id(list[i].RoomID)
		}
	}
	// The same of each room, by the spells of its racks in which enough failed.
	ends := map[int64][]model.Millis{}
	for p, t := range things {
		if len(t) >= wave && room[p.rack] != 0 {
			s := of[p.rack][p.n]
			// Its whole length is part of the room's: a rack that went over ten minutes leaves no gap.
			for at := s.from; ; at += model.Millis(near.Milliseconds()) {
				if ends[room[p.rack]] = append(ends[room[p.rack]], min(at, s.to)); at >= s.to {
					break
				}
			}
		}
	}
	halls := map[int64][]spell{}
	for m, times := range ends {
		halls[m] = spells(times)
	}
	hall := func(p part) part {
		m := room[p.rack]
		return part{m, spellOf(halls[m], of[p.rack][p.n].from)}
	}
	racks := map[part]map[int64]bool{}
	for p, t := range things {
		if len(t) >= wave && room[p.rack] != 0 {
			h := hall(p)
			if racks[h] == nil {
				racks[h] = map[int64]bool{}
			}
			racks[h][p.rack] = true
		}
	}
	type key struct {
		what string
		id   int64
		n    int
	}
	var out [][]model.Issue
	at := map[key]int{}
	for i := range list {
		is := &list[i]
		k := key{"issue", is.ID, 0}
		r, m := id(is.RackID), id(is.RoomID)
		p := in(is)
		many := r != 0 && len(things[p]) >= wave
		h := part{m, -1}
		if many && m != 0 {
			h = hall(p)
		} else if r == 0 && is.DeviceID == 0 {
			// Of the room itself, while its racks went.
			h.n = spellOf(halls[m], is.OpenedAt)
		}
		switch {
		case m != 0 && h.n >= 0 && len(racks[h]) >= wave:
			k = key{"room", m, h.n}
		case many:
			k = key{"rack", r, p.n}
		case is.DeviceID != 0 && waysIn[is.Code] != "":
			k = key{"device", is.DeviceID, 0}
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
	refuses, err := e.store.RefusingTickets(ctx, tx, c.ID)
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
			if was, ok := told[i.ID]; refuses[t.ID] && t.Key != "" && ok && was.Lost {
				// It was to be added to one that takes nothing any more, where nobody would read of it.
				if err := e.store.UnlinkTicket(ctx, tx, t.ID, i.ID); err != nil {
					return false, err
				}
				fresh = append(fresh, i)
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
		if b == nil || b.Ticket.Gone || refuses[b.Ticket.ID] {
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
