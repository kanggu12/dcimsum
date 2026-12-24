package alerts

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// madeUp is the Jira and the ServiceNow of the example: it answers out of this program as those would, and nothing is
// sent. What it says of a ticket follows from the ticket and the time alone, so that it is the same after a restart.
type madeUp struct{ d *Delivery }

// The states that the example's tickets go through, by their ids.
var madeStates = map[string][3]store.TicketNow{
	"jira":       {{StateID: "1", State: "To Do", Phase: "new"}, {StateID: "3", State: "In Progress", Phase: "doing"}, {StateID: "5", State: "Done", Phase: "done"}},
	"servicenow": {{StateID: "1", State: "New", Phase: "new"}, {StateID: "2", State: "In Progress", Phase: "doing"}, {StateID: "6", State: "Resolved", Phase: "done"}},
}

// taken is how long a ticket of the example waits until somebody works on it.
const taken = 10 * time.Minute

func (m *madeUp) state(n int) *store.TicketNow {
	s := madeStates[m.d.Channel.Kind][n]
	s.Read = true
	return &s
}

// key is the key of a ticket by what it is counted by.
func (m *madeUp) key(n int64) string {
	if m.d.Channel.Kind == "servicenow" {
		return "INC00" + strconv.FormatInt(10400+n, 10)
	}
	return m.d.Channel.Ticket.Project + "-" + strconv.FormatInt(230+n, 10)
}

func (m *madeUp) at(n int64) *store.TicketNow {
	now := m.state(0)
	now.Key, now.RemoteID = m.key(n), strconv.FormatInt(10000+n, 10)
	now.URL = m.d.Channel.Server + "/browse/" + now.Key
	if m.d.Channel.Kind == "servicenow" {
		now.URL = m.d.Channel.Server + "/nav_to.do?uri=incident.do?sysparm_query=number=" + now.Key
	}
	return now
}

func (m *madeUp) open(_ context.Context, n *draft) (*store.TicketNow, outcome) {
	id := int64(0)
	if m.d.Ticket != nil {
		id = m.d.Ticket.ID
	}
	now := m.at(id)
	now.Title = cut(n.title, 255)
	return now, outcome{Status: http.StatusCreated}
}

func (m *madeUp) find(context.Context, string) (*store.TicketNow, outcome) {
	return nil, outcome{Status: http.StatusOK}
}

func (m *madeUp) get(context.Context, string) (*store.TicketNow, outcome) {
	return nil, outcome{Status: http.StatusNotFound}
}

func (m *madeUp) steps(t *model.Ticket, c *change) []func(ctx context.Context) (*store.TicketNow, outcome) {
	return []func(ctx context.Context) (*store.TicketNow, outcome){func(context.Context) (*store.TicketNow, outcome) {
		out := outcome{Status: http.StatusOK}
		if c.moveTo == "" {
			return nil, out
		}
		for i := range madeStates[m.d.Channel.Kind] {
			s := m.state(i)
			if s.StateID == c.moveTo || strings.EqualFold(s.State, c.moveTo) {
				if s.Back = !c.over; c.over {
					s.BackTo = t.StateID
				}
				return s, out
			}
		}
		return nil, out
	}}
}

func (m *madeUp) read(_ context.Context, list []model.Ticket) (map[string]*store.TicketNow, outcome) {
	out := map[string]*store.TicketNow{}
	for i := range list {
		t := &list[i]
		now := m.state(0)
		switch {
		case t.Phase == "done":
			now = m.state(2)
		case t.Phase == "doing", time.Since(t.CreatedAt.Time()) > taken:
			now = m.state(1)
		}
		now.RemoteID, now.Key, now.URL, now.Title = t.RemoteID, t.Key, t.URL, t.Title
		out[t.RemoteID] = now
	}
	return out, outcome{Status: http.StatusOK}
}

func (m *madeUp) choices(context.Context, string) (*model.TicketChoices, outcome) {
	out := noChoices()
	of := func(list ...string) []model.TicketChoice {
		var all []model.TicketChoice
		for _, l := range list {
			value, label, ok := strings.Cut(l, "=")
			if !ok {
				label = value
			}
			all = append(all, model.TicketChoice{Value: value, Label: label})
		}
		return all
	}
	out.Account = "dcimsum"
	if m.d.Channel.Kind == "servicenow" {
		out.States = of("1=New", "2=In Progress", "3=On Hold", "6=Resolved", "7=Closed", "8=Canceled")
		out.Resolution = of("Solution provided", "Workaround provided", "No resolution provided")
		out.Groups = of("Facilities", "Network", "Hardware")
		out.Assignees = of("lee=Lee", "alice=Alice")
		return out, outcome{Status: http.StatusOK}
	}
	out.Projects = of("OPS=Operations (OPS)", "NET=Network (NET)")
	out.Types = of("Task", "Incident", "Service request")
	out.Priorities = of("Highest", "High", "Medium", "Low", "Lowest")
	out.States = of("To Do", "In Progress", "Done")
	out.Resolution = of("Done", "Won't Do", "Duplicate")
	out.Assignees = of("alice=Alice", "lee=Lee")
	// What is stored is among them, whatever it is.
	if a := m.d.Channel.Ticket.Assignee; a != "" && !slices.ContainsFunc(out.Assignees, func(c model.TicketChoice) bool { return c.Value == a }) {
		out.Assignees = append(out.Assignees, model.TicketChoice{Value: a, Label: a})
	}
	return out, outcome{Status: http.StatusOK}
}
