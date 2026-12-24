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

// Rehearse has the channels of the example told of the issues of its machines, as of when each began: the log of what
// was sent and the tickets are then those of a site that has been at work. It goes the way of every message, but that
// the example's services answer out of this program.
func (e *Engine) Rehearse(ctx context.Context) error {
	channels, err := e.store.ListAlertChannels(ctx, e.store.Read())
	if err != nil || e.standin == nil {
		return err
	}
	var errs []error
	for i := range channels {
		c := &channels[i]
		if !e.standin.AnswersFor(ctx, c) {
			continue
		}
		if err := e.store.Write(ctx, func(tx *sql.Tx) error { return e.rehearse(ctx, tx, c) }); err != nil {
			errs = append(errs, err)
			continue
		}
		if model.OpensTickets(c.Kind) {
			// Their states as they are by now, those of the work orders' tickets among them.
			errs = append(errs, e.readChannel(ctx, c, &reading{}, model.Millis(e.now().UnixMilli())+model.Millis(readDaily.Milliseconds())))
		}
		e.changed(c.ID)
	}
	e.ticketed()
	return errors.Join(errs...)
}

// readDaily is as long as a ticket waits for its next reading at most.
const readDaily = 24 * time.Hour

// rehearse tells one channel, what began within a few minutes in one message as ever.
func (e *Engine) rehearse(ctx context.Context, tx *sql.Tx, c *model.AlertChannel) error {
	now := model.Millis(e.now().UnixMilli())
	due, err := e.store.AlertsDue(ctx, tx, c, now)
	if err != nil {
		return err
	}
	opened := due.Opened
	slices.SortStableFunc(opened, func(a, b model.Issue) int { return cmp.Compare(a.OpenedAt, b.OpenedAt) })
	if model.OfEach(c.Kind) {
		if err := e.name(ctx, tx); err != nil {
			return err
		}
	}
	for len(opened) > 0 {
		n := 1
		for n < len(opened) && opened[n].OpenedAt-opened[0].OpenedAt < model.Millis(waveMax.Milliseconds()) {
			n++
		}
		at := min(opened[n-1].OpenedAt+model.Millis(settle.Milliseconds()+c.AfterMinutes*60_000), now)
		news := &store.AlertNews{Opened: opened[:n]}
		opened = opened[n:]
		if model.OpensTickets(c.Kind) {
			_, err = e.queueTickets(ctx, tx, c, news, at)
		} else {
			m := e.message(ctx, "issues", at)
			if err = m.fill(ctx, tx, e.store, c.ID, news); err != nil {
				return err
			}
			content, merr := json.Marshal(m)
			if merr != nil {
				return merr
			}
			_, err = e.store.QueueAlert(ctx, tx, &store.AlertMessage{Content: content, AlertSend: model.AlertSend{
				ChannelID: c.ID, Kind: m.Event, Key: NewKey(), Title: m.title(how{lang: c.Language, title: c.TitleTemplate}), Opened: m.OpenedCount, CreatedAt: at,
			}}, news)
		}
		if err != nil {
			return err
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
			if err := e.store.TryAlert(ctx, tx, w.ID, at, at); err != nil {
				return err
			}
			if err := e.store.EndAlert(ctx, tx, w.ID, store.AlertResult{Error: out.Error, Detail: out.Detail, Status: int64(out.Status), Ticket: out.Ticket}, at); err != nil {
				return err
			}
		}
		if err := e.store.DateSends(ctx, tx, c.ID, at); err != nil {
			return err
		}
	}
	return nil
}
