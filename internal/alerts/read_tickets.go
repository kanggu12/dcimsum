package alerts

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/prose"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// The states of tickets are read back, as the two services tell nobody outside of a change by themselves. All that is
// due of a channel goes into one request each few minutes, and a service that does not answer is asked less and less.

const (
	// lookReads is how often it is looked whether something is to be read, and readEvery how often one channel is
	// asked at most.
	lookReads = 15 * time.Second
	readEvery = 5 * time.Minute
	readMost  = time.Hour
	// readAtOnce is how many tickets one request is about, which each of the services takes, and readRounds how many
	// requests follow each other.
	readAtOnce = 100
	readRounds = 3
)

// reading is how the reading of one channel's tickets goes.
type reading struct {
	next   time.Time
	failed int
}

// readAll reads the states that are due until ctx ends.
func (e *Engine) readAll(ctx context.Context) {
	t := time.NewTicker(lookReads)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if err := e.readDue(ctx); err != nil && ctx.Err() == nil {
			e.log.Error("reading the states of tickets", "error", err)
		}
	}
}

// readDue reads what is due of each channel that is on.
func (e *Engine) readDue(ctx context.Context) error {
	channels, err := e.store.ListAlertChannels(ctx, e.store.Read())
	if err != nil {
		return err
	}
	var errs []error
	for i := range channels {
		c := &channels[i]
		if !c.Enabled || !model.OpensTickets(c.Kind) {
			continue
		}
		now := e.now()
		r := e.reads[c.ID]
		if r == nil {
			r = &reading{}
			e.reads[c.ID] = r
		}
		// One that was just linked and never read does not wait for the others, while the service answers.
		at := model.Millis(now.UnixMilli())
		if r.next.After(now) {
			fresh, err := e.store.UnreadTickets(ctx, e.store.Read(), c.ID)
			if err != nil || !fresh || r.failed > 0 {
				errs = append(errs, err)
				continue
			}
		}
		// Those that would be due before the next time come along.
		due := at + model.Millis(readEvery.Milliseconds())/2
		if err := e.readChannel(ctx, c, r, due); err != nil {
			errs = append(errs, err)
		}
	}
	for id := range e.reads {
		if !hasChannel(channels, id) {
			delete(e.reads, id)
		}
	}
	return errors.Join(errs...)
}

// readChannel reads the states of a channel's tickets that are due.
func (e *Engine) readChannel(ctx context.Context, c *model.AlertChannel, r *reading, due model.Millis) error {
	for range readRounds {
		if any, err := e.store.TicketsToRead(ctx, e.store.Read(), c.ID, due, 1); err != nil || len(any) == 0 {
			return err
		}
		now := e.now()
		// The way before the tickets: a channel that is pointed at another server lets go of those it has, and none of
		// them is asked for over there.
		d, out := e.way(ctx, c.ID, "")
		list, err := e.store.TicketsToRead(ctx, e.store.Read(), c.ID, due, readAtOnce)
		if err != nil || len(list) == 0 {
			return err
		}
		var states map[string]*store.TicketNow
		if d != nil {
			ctx, cancel := context.WithTimeout(ctx, sendWait)
			states, out = e.sender.of(d).read(ctx, list)
			cancel()
		}
		if ctx.Err() != nil {
			return nil
		}
		wait := readEvery
		if out.Error != "" {
			// 5, 10, 20 and 40 minutes, then an hour; longer when it was asked for.
			r.failed++
			wait = max(min(readEvery<<min(r.failed-1, 6), readMost), out.After)
			e.log.Info("the states of tickets could not be read", "channel", c.ID, "reason", out.Error, "detail", out.Detail, "next", now.Add(wait))
		} else {
			r.failed = 0
		}
		r.next = now.Add(wait)
		changed := false
		err = e.store.Write(ctx, func(tx *sql.Tx) error {
			changed = false
			at := model.Millis(e.now().UnixMilli())
			other, err := e.store.NoteReading(ctx, tx, c.ID, out.Error, out.Detail, at)
			if err != nil || out.Error != "" {
				changed = other
				return err
			}
			for i := range list {
				t := &list[i]
				s := states[t.RemoteID]
				if s == nil {
					s = &store.TicketNow{Gone: true}
				}
				changed = changed || other || s.Gone != t.Gone || s.State != t.State && !s.Gone || s.Key != "" && s.Key != t.Key || t.CheckedAt == nil
				if err := e.store.SaveTicket(ctx, tx, t.ID, s, at); err != nil && !errors.Is(err, store.ErrNotFound) {
					return err
				}
			}
			return nil
		})
		if changed && err == nil {
			e.changed(c.ID)
			e.ticketed()
		}
		if err != nil || out.Error != "" || len(list) < readAtOnce {
			return err
		}
	}
	return nil
}

// Choices are what the fields of a channel can be, as its service has them; find narrows people and groups.
func (e *Engine) Choices(ctx context.Context, c *model.AlertChannel, secret vault.ChannelSecret, find string) (*model.TicketChoices, store.AlertResult) {
	secret, err := e.realSecret(ctx, secret)
	if err != nil {
		return nil, store.AlertResult{Error: "secret", Detail: err.Error()}
	}
	d := e.bring(ctx, c, secret, "")
	ctx, cancel := context.WithTimeout(ctx, eachWait)
	defer cancel()
	var got *model.TicketChoices
	var out outcome
	switch {
	case c.Kind == "telegram" && d.Made:
		// The chat that is stored: what a form has before one is picked is none.
		cur, err := e.store.GetAlertChannel(ctx, e.store.Read(), c.ID)
		if err != nil {
			return nil, store.AlertResult{Error: "protocol", Detail: err.Error()}
		}
		got = noChoices()
		got.Account, got.Targets = "@dcimsum_bot", []model.TicketChoice{{Value: cur.Target, Label: cmp.Or(cur.TargetName, cur.Name)}}
	case c.Kind == "telegram":
		got, out = e.sender.telegramChats(ctx, d)
	case model.OpensTickets(c.Kind):
		got, out = e.sender.of(d).choices(ctx, find)
	default:
		got = noChoices()
	}
	return got, store.AlertResult{Error: out.Error, Detail: out.Detail, Status: int64(out.Status)}
}

// WorkTicket opens a ticket for a work order and links the two, or links the one that an earlier try opened. The
// error is a *TicketError when the service did not take it.
func (e *Engine) WorkTicket(ctx context.Context, channel int64, w *model.WorkOrder, by string) (*model.Ticket, error) {
	d, out := e.way(ctx, channel, "")
	refused := func(out outcome) error {
		return &TicketError{store.AlertResult{Error: out.Error, Detail: out.Detail, Status: int64(out.Status)}}
	}
	if d == nil {
		return nil, refused(out)
	}
	if !e.begin(w.ID) {
		return nil, ErrOpening
	}
	defer e.done(w.ID)
	mark := "w" + strconv.FormatInt(w.ID, 10) + "-"
	t, err := e.store.WorkTicketPending(ctx, e.store.Read(), channel, "dcimsum-"+mark)
	if err != nil {
		return nil, err
	}
	with := e.sender.of(d)
	d.Ticket = t
	// The page may be closed while it is opened, and the work order is linked to it all the same.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), eachWait)
	defer cancel()
	var now *store.TicketNow
	if t != nil {
		if now, out = with.find(ctx, t.Ref); out.Error != "" {
			return nil, refused(out)
		}
		if now == nil && e.isLate(w.ID) {
			// The service may still be at the first one.
			return nil, ErrOpening
		}
	} else {
		t = &model.Ticket{ChannelID: &channel, Kind: d.Channel.Kind, Ref: NewRef(mark), By: by, CreatedAt: model.Millis(e.now().UnixMilli())}
		if err := e.store.Write(ctx, func(tx *sql.Tx) (err error) { t.ID, err = e.store.AddTicket(ctx, tx, t); return }); err != nil {
			return nil, err
		}
		d.Ticket = t
	}
	if now == nil {
		now, out = with.open(ctx, e.workDraft(ctx, d, w, t.Ref))
	}
	if out.Error != "" || now == nil {
		if out.Error == "" {
			out = strange(out.Status)
		}
		if out.Again && out.Status != http.StatusTooManyRequests {
			e.mu.Lock()
			e.late[w.ID] = e.now().Add(unheard)
			e.mu.Unlock()
		}
		if !out.Again {
			// It was refused: nothing is there to be found the next time.
			if err := e.store.Write(ctx, func(tx *sql.Tx) error { return e.store.DropTicket(ctx, tx, t.ID) }); err != nil {
				return nil, err
			}
		}
		return nil, refused(out)
	}
	err = e.store.Write(ctx, func(tx *sql.Tx) error {
		// Linked first: how often its state is read follows from what it is about.
		if err := e.store.SetWorkTicket(ctx, tx, w.ID, t.ID, now.URL); err != nil {
			return err
		}
		if err := e.store.SaveTicket(ctx, tx, t.ID, now, model.Millis(e.now().UnixMilli())); err != nil {
			return err
		}
		if cur, err := e.store.GetAlertChannel(ctx, tx, channel); err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		} else if err == nil && !cur.SamePlace(&d.Channel.AlertChannelFields) {
			// Pointed at another server meanwhile: this ticket is on the one before.
			if err := e.store.LeaveTicket(ctx, tx, t.ID); err != nil {
				return err
			}
		}
		t, err = e.store.GetTicket(ctx, tx, t.ID)
		return err
	})
	return t, err
}

// ErrOpening is a ticket that somebody else is opening for the same work order.
var ErrOpening = errors.New("a ticket is being opened for this work order")

// begin takes a work order for one opening of a ticket, and done lets it go.
func (e *Engine) begin(order int64) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.working[order] {
		return false
	}
	e.working[order] = true
	return true
}

func (e *Engine) done(order int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.working, order)
}

// isLate is whether a service was asked for the ticket of a work order a moment ago and did not say what came of it.
func (e *Engine) isLate(order int64) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now()
	for id, until := range e.late {
		if !until.After(now) {
			delete(e.late, id)
		}
	}
	_, late := e.late[order]
	return late
}

// workDraft is the ticket of a work order.
func (e *Engine) workDraft(ctx context.Context, d *Delivery, w *model.WorkOrder, ref string) *draft {
	lang := d.Channel.Language
	n := &draft{ref: ref, title: plain(w.Title)}
	add := func(text string) { n.text = append(n.text, para(run{text: text})) }
	for _, p := range prose.Lines(w.Notes) {
		if p = strings.TrimSpace(plain(p)); p != "" && len(n.text) < 40 {
			add(p)
		}
	}
	if w.From != nil {
		add(say(lang, "ticket.work.when", "when", span(lang, *w.From, w.To, d.Zone)))
	}
	if w.Assignee != "" {
		add(say(lang, "ticket.work.who", "who", plain(w.Assignee)))
	}
	for _, s := range w.StepList {
		if text := workStep(lang, &s); text != "" && len(n.text) < 80 {
			n.text = append(n.text, block{item: true, runs: []run{{text: text}}})
		}
	}
	if at := e.address(ctx); at != "" {
		n.text = append(n.text, para(run{text: say(lang, "ticket.work.open"), link: at + "/work/" + strconv.FormatInt(w.ID, 10)}))
	}
	site := e.message(ctx, "", 0).Site
	n.text = append(n.text, para(run{text: openedBy(lang, site)}))
	return n
}

// span is from when to when something is to be done.
func span(lang string, from model.Millis, to *model.Millis, zone *time.Location) string {
	if to == nil {
		return clock(lang, from, zone)
	}
	return when(lang, from, to, zone)
}

// workStep is a step of a work order in one line: what is done to what, and where it goes.
func workStep(lang string, s *model.WorkStep) string {
	if s.Kind == "note" {
		return plain(s.Text)
	}
	place := func(p *model.StepPlace) string {
		if p == nil || p.RackName == "" {
			return ""
		}
		out := p.RackName
		if p.PositionU != nil {
			out += " U" + strconv.FormatInt(*p.PositionU, 10)
		}
		return out
	}
	from, to := place(s.From), place(s.To)
	switch s.Kind {
	case "install":
		from = ""
	case "remove":
		to = ""
	}
	where := strings.Trim(from+" > "+to, "> ")
	return joined(say(lang, "ticket.step."+s.Kind)+": "+plain(s.Subject), plain(where))
}
