package alerts

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// told is what one channel of the example was told at a time.
type told struct {
	channel *model.AlertChannel
	issues  []model.Issue
	at      model.Millis
}

// readDaily is as long as a ticket waits for its next reading at most.
const readDaily = 24 * time.Hour

// Rehearse has the channels of the example told of the issues of its machines, as of when each began: the log of what
// was sent and the tickets are then those of a site that has been at work. It goes the way of every message, but that
// the example's services answer out of this program.
func (e *Engine) Rehearse(ctx context.Context) error {
	if e.standin == nil {
		return nil
	}
	list, err := e.store.ListAlertChannels(ctx, e.store.Read())
	if err != nil {
		return err
	}
	channels := slices.DeleteFunc(list, func(c model.AlertChannel) bool { return !e.standin.AnswersFor(ctx, &c) })
	err = e.store.Write(ctx, func(tx *sql.Tx) error {
		if err := e.name(ctx, tx); err != nil {
			return err
		}
		now := model.Millis(e.now().UnixMilli())
		var all []told
		for i := range channels {
			due, err := e.store.AlertsDue(ctx, tx, &channels[i], now)
			if err != nil {
				return err
			}
			all = append(all, batches(&channels[i], due.Opened, now)...)
		}
		// The log is in the order of what was sent, whichever channel that went to.
		slices.SortStableFunc(all, func(a, b told) int { return cmp.Compare(a.at, b.at) })
		for i := range all {
			if err := e.rehearse(ctx, tx, &all[i]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	var errs []error
	for i := range channels {
		if c := &channels[i]; model.OpensTickets(c.Kind) {
			// Their states as they are by now, those of the work orders' tickets among them.
			errs = append(errs, e.readChannel(ctx, c, &reading{}, model.Millis(e.now().Add(readDaily).UnixMilli())))
		}
		e.changed(channels[i].ID)
	}
	e.ticketed()
	return errors.Join(errs...)
}

// batches are the issues that a channel would have been told of together: those that began within a few minutes.
func batches(c *model.AlertChannel, opened []model.Issue, now model.Millis) []told {
	slices.SortStableFunc(opened, func(a, b model.Issue) int { return cmp.Compare(a.OpenedAt, b.OpenedAt) })
	var out []told
	for len(opened) > 0 {
		n := 1
		for n < len(opened) && opened[n].OpenedAt-opened[0].OpenedAt < model.Millis(waveMax.Milliseconds()) {
			n++
		}
		out = append(out, told{c, opened[:n], min(opened[n-1].OpenedAt+model.Millis(settle.Milliseconds()+c.AfterMinutes*60_000), now)})
		opened = opened[n:]
	}
	return out
}

// rehearse tells one channel of some issues.
func (e *Engine) rehearse(ctx context.Context, tx *sql.Tx, t *told) error {
	c, news := t.channel, &store.AlertNews{Opened: t.issues}
	if model.OpensTickets(c.Kind) {
		if _, err := e.queueTickets(ctx, tx, c, news, t.at); err != nil {
			return err
		}
	} else {
		m := e.message(ctx, "issues", t.at)
		if err := m.fill(ctx, tx, e.store, c.ID, news); err != nil {
			return err
		}
		content, err := json.Marshal(m)
		if err != nil {
			return err
		}
		if _, err = e.store.QueueAlert(ctx, tx, &store.AlertMessage{Content: content, AlertSend: model.AlertSend{
			ChannelID: c.ID, Kind: m.Event, Key: NewKey(), Title: m.title(how{lang: c.Language, title: c.TitleTemplate}), Opened: m.OpenedCount, CreatedAt: t.at,
		}}, news); err != nil {
			return err
		}
	}
	waiting, err := e.store.WaitingOf(ctx, tx, c.ID)
	if err != nil {
		return err
	}
	for i := range waiting {
		w := &waiting[i]
		d := &Delivery{Channel: c, Key: w.Key, Zone: e.zone(), Made: true}
		if err := json.Unmarshal(w.Content, &d.Message); err != nil {
			return err
		}
		if w.TicketID != nil {
			if d.Ticket, err = e.store.GetTicket(ctx, tx, *w.TicketID); err != nil {
				return err
			}
		}
		out := e.sender.Send(ctx, d)
		if err := e.store.TryAlert(ctx, tx, w.ID, t.at, t.at); err != nil {
			return err
		}
		if err := e.store.EndAlert(ctx, tx, w.ID, store.AlertResult{Error: out.Error, Detail: out.Detail, Status: int64(out.Status), Ticket: out.Ticket}, t.at); err != nil {
			return err
		}
	}
	return e.store.DateSends(ctx, tx, c.ID, t.at)
}
