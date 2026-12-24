package alerts

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Tickets: what a channel to a Jira or a ServiceNow makes of a message. The first one about a ticket opens it, and
// those after it add a comment, raise its priority and move it. What the two answer comes from outside: a key, an id
// and the name of a state are looked at before they are kept, and an address is made here and never taken from them.

// tickets is what a kind of service does with tickets.
type tickets interface {
	// open opens one.
	open(ctx context.Context, n *draft) (*store.TicketNow, outcome)
	// find looks for the one with a mark on it, nil when there is none.
	find(ctx context.Context, ref string) (*store.TicketNow, outcome)
	// get reads one by its key or its id, nil when there is none.
	get(ctx context.Context, key string) (*store.TicketNow, outcome)
	// steps are the requests that add to one, in their order. A step after the first may come to nothing for good,
	// which its outcome says, and the message has arrived all the same.
	steps(t *model.Ticket, c *change) []func(ctx context.Context) (*store.TicketNow, outcome)
	// read gives the states of several by their ids over there. One that is left out is not there any more.
	read(ctx context.Context, list []model.Ticket) (map[string]*store.TicketNow, outcome)
	// choices are what the fields of the channel can be; find narrows people and groups.
	choices(ctx context.Context, find string) (*model.TicketChoices, outcome)
}

// draft is a ticket that is to be opened.
type draft struct {
	ref, title string
	text       note
	critical   bool
}

// change is what a ticket is to hear.
type change struct {
	text note
	// raise gives it the priority of what is critical; moveTo is the state it is to have, empty for the one it has, and
	// over whether that is because all of it is over.
	raise  bool
	moveTo string
	over   bool
}

// note is a text as paragraphs and items of a list, which each service sets in its own way.
type note []block

type block struct {
	item bool
	runs []run
}

type run struct {
	text string
	bold bool
	link string
}

func para(runs ...run) block { return block{runs: runs} }

// text is a note with nothing but line breaks.
func (n note) text() string {
	var b strings.Builder
	for i, p := range n {
		switch {
		case i > 0 && p.item && n[i-1].item:
			b.WriteString("\n")
		case i > 0:
			b.WriteString("\n\n")
		}
		if p.item {
			b.WriteString("- ")
		}
		for _, r := range p.runs {
			b.WriteString(r.text)
			if r.link != "" {
				b.WriteString(": " + r.link)
			}
		}
	}
	return b.String()
}

// of is the service of a channel.
func (s *Sender) of(d *Delivery) tickets {
	if d.Made {
		return &madeUp{d}
	}
	if d.Channel.Kind == "servicenow" {
		return &serviceNow{s, d}
	}
	return &jira{s, d}
}

// NewRef is a mark for a ticket. what goes in front, for those of one work order.
func NewRef(what string) string {
	b := make([]byte, 8)
	rand.Read(b)
	return "dcimsum-" + what + hex.EncodeToString(b)
}

// ticket sends a message to the ticket it is about.
func (s *Sender) ticket(ctx context.Context, d *Delivery) outcome {
	with := s.of(d)
	if d.Message.Event == "test" {
		return s.testTicket(ctx, d, with)
	}
	t := d.Ticket
	if t == nil {
		return outcome{Error: "protocol", Detail: "the message is about no ticket"}
	}
	if t.Gone {
		return outcome{Detail: goneText, Ticket: &store.TicketNow{Gone: true}}
	}
	if t.Key == "" {
		if len(d.Message.Opened) == 0 {
			// The end of what was never told.
			return outcome{}
		}
		if d.Tried {
			// The try before may have opened it, and the answer been lost.
			if now, out := with.find(ctx, t.Ref); out.Error != "" {
				return out
			} else if now != nil {
				return outcome{Status: out.Status, Ticket: now}
			}
		}
		now, out := with.open(ctx, d.draft(t.Ref))
		out.Ticket = now
		return out
	}
	steps := with.steps(t, d.change(t))
	all := outcome{Step: d.Step}
	for n := d.Step; n < int64(len(steps)); n++ {
		now, out := steps[n](ctx)
		all.Ticket = merge(all.Ticket, now)
		if now != nil && now.Gone {
			return outcome{Status: out.Status, Detail: goneText, Ticket: now}
		}
		if out.Error != "" {
			if n == 0 || out.Again && !(d.Last && out.Status == http.StatusInternalServerError) {
				out.Step, out.Ticket = n, all.Ticket
				return out
			}
			// The comment is there, and the rest will not be: said in the log, and not tried for ever.
			out.Error = ""
		}
		all.Status, all.Step = out.Status, n+1
		if out.Detail != "" {
			all.Detail = strings.TrimPrefix(all.Detail+"; "+out.Detail, "; ")
		}
	}
	return all
}

const goneText = "the ticket is not there any more"

// testTicket opens one that says it is a test, and moves it to where those go that are over.
func (s *Sender) testTicket(ctx context.Context, d *Delivery, with tickets) outcome {
	lang := d.Channel.Language
	words := d.words()
	n := &draft{ref: NewRef("test-"), title: d.Message.Site + ": " + say(lang, "ticket.test"), critical: false,
		text: append(note{para(run{text: say(lang, "ticket.test.body", "name", d.Message.Site)})}, lineBlocks(&words)...)}
	now, out := with.open(ctx, n)
	out.Ticket = now
	to := d.Channel.Ticket.OverState
	if out.Error != "" || now == nil || to == "" {
		return out
	}
	t := &model.Ticket{Key: now.Key, RemoteID: now.RemoteID, State: now.State, StateID: now.StateID, Phase: now.Phase}
	steps := with.steps(t, &change{text: note{para(run{text: say(lang, "ticket.test")})}, moveTo: to, over: true})
	moved, end := steps[len(steps)-1](ctx)
	if end.Error != "" {
		// That it can be opened is known; that it cannot be moved is what the test is for.
		end.Ticket, end.Again = now, false
		return end
	}
	out.Ticket = merge(now, moved)
	if end.Detail != "" {
		out.Detail = end.Detail
	}
	return out
}

// merge puts together what two requests said of one ticket.
func merge(a, b *store.TicketNow) *store.TicketNow {
	if a == nil || b == nil {
		if a == nil {
			return b
		}
		return a
	}
	out := *a
	for _, p := range []struct{ into, from *string }{{&out.RemoteID, &b.RemoteID}, {&out.Key, &b.Key}, {&out.URL, &b.URL}, {&out.Title, &b.Title}, {&out.BackTo, &b.BackTo}} {
		if *p.from != "" {
			*p.into = *p.from
		}
	}
	if b.Read {
		out.Read, out.State, out.StateID, out.Phase = true, b.State, b.StateID, b.Phase
	}
	out.Back, out.Gone = out.Back || b.Back, out.Gone || b.Gone
	return &out
}

// draft is the ticket that a message opens.
func (d *Delivery) draft(ref string) *draft {
	m := &d.Message
	lang := d.Channel.Language
	t := d.words()
	n := &draft{ref: ref, title: t.Title, text: lineBlocks(&t)}
	for i := range m.Opened {
		n.critical = n.critical || m.Opened[i].Level == health.Critical
	}
	if link := m.issuesLink(); link != "" {
		n.text = append(n.text, para(run{text: say(lang, "open"), link: link}))
	}
	n.text = append(n.text, para(run{text: openedBy(lang, m.Site)}))
	return n
}

// openedBy says where a ticket is from. A site that was given no name of its own is called dcimsum.
func openedBy(lang, site string) string {
	if site == "dcimsum" {
		return say(lang, "ticket.from.here")
	}
	return say(lang, "ticket.from", "name", site)
}

// issuesLink opens the issues of a message by their ids, which are there longer than the log of what was sent.
func (m *Message) issuesLink() string {
	if m.URL == "" {
		return ""
	}
	var ids []string
	for i := range m.Opened {
		if len(ids) < 100 {
			ids = append(ids, strconv.FormatInt(m.Opened[i].ID, 10))
		}
	}
	return m.URL + "/issues?id=" + strings.Join(ids, ",")
}

// lineBlocks are the lines of a message: one of them as it is, and several as a list.
func lineBlocks(t *MessageText) note {
	var out note
	many := 0
	for _, p := range t.Parts {
		many += len(p.Lines)
	}
	for _, p := range t.Parts {
		if p.Head != "" {
			out = append(out, para(run{text: p.Head, bold: true}))
		}
		for _, l := range p.Lines {
			var runs []run
			if l.Level != "" {
				runs = append(runs, run{text: l.Level, bold: true}, run{text: " "})
			}
			runs = append(runs, run{text: l.What})
			if many == 1 {
				out = append(out, para(runs...))
				if l.Where != "" {
					out = append(out, para(run{text: l.Where}))
				}
				continue
			}
			if l.Where != "" {
				runs = append(runs, run{text: ", " + l.Where})
			}
			out = append(out, block{item: true, runs: runs})
		}
		if p.Rest != "" {
			out = append(out, para(run{text: p.Rest}))
		}
	}
	return out
}

// change is what a message says to the ticket that is there.
func (d *Delivery) change(t *model.Ticket) *change {
	m := &d.Message
	lang := d.Channel.Language
	// The lines alone say it all, each beginning with what became of its issue.
	words := d.words()
	for i := range words.Parts {
		words.Parts[i].Head = ""
	}
	c := &change{text: lineBlocks(&words)}
	over := len(m.Ended) > 0 && m.TicketOpen == 0
	if m.TicketAll > 1 && len(m.Ended) > 0 {
		s := fill(pick(phrases, lang, "ticket.left", m.TicketOpen), "n", m.TicketOpen, "all", m.TicketAll)
		if over {
			s = say(lang, map[bool]string{false: "ticket.over", true: "ticket.none"}[m.endedAs() == "removed_n"], "all", m.TicketAll)
		}
		c.text = append(c.text, para(run{text: s}))
	}
	returned := false
	for i := range m.Opened {
		f := &m.Opened[i]
		c.raise = c.raise || f.Level == health.Critical && f.Changed == worse
		returned = returned || f.Changed == back
	}
	switch {
	case over && t.Phase != "done":
		c.moveTo, c.over = d.Channel.Ticket.OverState, true
	case returned && t.Phase == "done" && t.BackTo != "":
		c.moveTo = t.BackTo
	}
	return c
}

// parsed reads the JSON a service answered. What is not that says so, and is asked again: something in between
// answered in its place.
func parsed(a *answer, into any) bool {
	if a.out.Error != "" {
		return false
	}
	if err := json.Unmarshal(a.said, into); err != nil {
		a.out = outcome{Error: "protocol", Status: a.out.Status, Again: true, Detail: "the answer cannot be read: " + plain(err.Error())}
		return false
	}
	return true
}

// strange is an answer that can be read and is not one of the service.
func strange(status int) outcome {
	return outcome{Error: "protocol", Status: status, Again: true, Detail: "the answer names no ticket"}
}

// stateText is the name of a state as somebody else wrote it.
func stateText(s string) string { return cut(strings.TrimSpace(plain(s)), 100) }

// TicketError is why a ticket was not opened or found.
type TicketError struct{ Result store.AlertResult }

func (e *TicketError) Error() string { return e.Result.Error + ": " + e.Result.Detail }

// ErrNoTicket is a ticket that is not there.
var ErrNoTicket = errors.New("there is no such ticket")
