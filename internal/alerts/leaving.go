package alerts

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// What a ticket and an alert of a PagerDuty hear when what they are about is deleted in dcimsum: that is their end, and
// no issue is left to say so later.

// left puts a message in the queue for each ticket and each PagerDuty that has something of what a write deleted. It is
// part of that write.
func (e *Engine) left(ctx context.Context, tx *sql.Tx, list []store.Left) error {
	at := model.Millis(e.now().UnixMilli())
	type to struct{ channel, ticket int64 }
	parts := map[to][]store.Left{}
	var order []to
	for _, l := range list {
		k := to{l.Channel, l.Ticket}
		if parts[k] == nil {
			order = append(order, k)
		}
		parts[k] = append(parts[k], l)
	}
	for _, k := range order {
		c, err := e.store.GetAlertChannel(ctx, tx, k.channel)
		if err != nil {
			return err
		}
		all := parts[k]
		most := len(all)
		if k.ticket == 0 {
			// An event for each, and only so many in one message.
			most = eachAtOnce
		}
		for some := range slices.Chunk(all, most) {
			m := e.message(ctx, "issues", at)
			issues := make([]model.Issue, len(some))
			for i := range some {
				issues[i] = some[i].Issue
			}
			m.EndedCount, m.Ended = int64(len(issues)), faultsOf(issues, "")
			for i := range m.Ended {
				if m.Ended[i].EndedAt == nil {
					m.Ended[i].EndedAt, m.Ended[i].Changed = &at, removed
				}
			}
			v := &store.AlertMessage{AlertSend: model.AlertSend{ChannelID: k.channel, Kind: m.Event, Key: NewKey(), Ended: m.EndedCount, CreatedAt: at}}
			if k.ticket != 0 {
				if m.TicketOpen, m.TicketAll, err = e.store.OpenOf(ctx, tx, k.ticket, at); err != nil {
					return err
				}
				// Those that are gone were among them until now.
				m.TicketAll += int64(len(issues))
				v.TicketID = &k.ticket
			}
			v.Title = m.title(how{lang: c.Language, title: c.TitleTemplate})
			if v.Content, err = json.Marshal(m); err != nil {
				return err
			}
			if err := e.store.QueueLeft(ctx, tx, v, !c.Enabled); err != nil {
				return err
			}
		}
	}
	e.Wake()
	return nil
}

// owedEvery is how often a channel is asked for the messages about what was deleted that it did not take.
const owedEvery = time.Minute

// queueOwed has a channel's messages about what was deleted tried again: those of a time when it was off, or when its
// service did not take them. The end of an issue that is there is worked out anew each time, and theirs cannot be.
func (e *Engine) queueOwed(ctx context.Context, c *model.AlertChannel, pace store.AlertPace, now time.Time) error {
	if !c.Enabled || !model.OfEach(c.Kind) || pace.Waiting > 0 || now.Sub(e.owed[c.ID]) < owedEvery && now.After(e.owed[c.ID]) {
		return nil
	}
	e.owed[c.ID] = now
	at := model.Millis(now.UnixMilli())
	ids, err := e.store.OwedAlerts(ctx, e.store.Read(), c.ID, at)
	if err != nil || len(ids) == 0 {
		return err
	}
	if err := e.store.Write(ctx, func(tx *sql.Tx) error { return e.store.QueueOwed(ctx, tx, ids, at) }); err != nil {
		return err
	}
	e.changed(c.ID)
	e.Wake()
	return nil
}
