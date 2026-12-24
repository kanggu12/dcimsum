package model

import (
	"cmp"
	"database/sql/driver"
	"net/url"
	"regexp"
	"strings"
)

// AlertTicket is what the tickets are like that a channel opens. Which of its fields a kind takes: a Jira
// edition, project, type, the priorities by name, assignee, labels, over_state and resolution by name; a
// ServiceNow type (the table), the priorities as impact-urgency, assignee, group, over_state by value and
// resolution. Both take same_hours and fields.
type AlertTicket struct {
	Edition          string `json:"edition,omitempty" enum:"cloud,data_center" doc:"Which Jira it is; left out, cloud for an address under atlassian.net and data_center for any other."`
	Project          string `json:"project,omitempty" maxLength:"100" doc:"The key of the project, as OPS."`
	Type             string `json:"type,omitempty" maxLength:"100" doc:"The type of issue in the project by its name, as Task; for servicenow the table, incident when it is left out."`
	PriorityCritical string `json:"priority_critical,omitempty" maxLength:"100" doc:"The priority of a ticket about a critical issue: its name in the Jira, or impact and urgency from 1 to 3 as 1-2, which a ServiceNow works the priority out of. Left out, the project's own."`
	PriorityWarning  string `json:"priority_warning,omitempty" maxLength:"100" doc:"The same of a ticket about warnings alone."`
	// Two of these have an id that says nothing to a person: the name beside it is only to be shown.
	Assignee     string   `json:"assignee,omitempty" maxLength:"200" doc:"Who gets it: the account id in Jira Cloud, the user name in a Jira Data Center, the user name or sys_id in a ServiceNow."`
	AssigneeName string   `json:"assignee_name,omitempty" maxLength:"200" doc:"The name of the assignee, to be shown."`
	Group        string   `json:"group,omitempty" maxLength:"200" doc:"The assignment group of a ServiceNow, by its name or sys_id."`
	GroupName    string   `json:"group_name,omitempty" maxLength:"200" doc:"The name of the group, to be shown."`
	Labels       []string `json:"labels,omitempty" maxItems:"20" nullable:"false" doc:"Labels of a Jira, which have no spaces in them."`
	OverState    string   `json:"over_state,omitempty" maxLength:"100" doc:"The state a ticket is moved to once all its issues are over: its name in the Jira, as Done, or its value in the ServiceNow, 6 for Resolved. Left out, it is only commented on."`
	Resolution   string   `json:"resolution,omitempty" maxLength:"200" doc:"The resolution that goes with over_state, by its name; a ServiceNow asks for its resolution code."`
	SameHours    int64    `json:"same_hours,omitempty" minimum:"0" maximum:"720" doc:"An issue that is back within so many hours stays the same ticket; 24 when it is left out."`
	// Fields are those a project asks for that dcimsum knows nothing of.
	Fields map[string]any `json:"fields,omitempty" doc:"More fields of a new ticket as the service's API takes them, such as {\"components\": [{\"name\": \"DC\"}]}."`
}

// Value and Scan keep it as JSON.
func (a AlertTicket) Value() (driver.Value, error) { return toJSON(a) }
func (a *AlertTicket) Scan(src any) error          { return fromJSON(src, a) }

// SameFor is for how long an issue that is back stays the same ticket.
func (a *AlertTicket) SameFor() Millis {
	h := a.SameHours
	if h == 0 {
		h = 24
	}
	return Millis(h * 3600 * 1000)
}

// TicketKinds are the kinds of channel that open tickets.
var TicketKinds = []string{"jira", "servicenow"}

// OpensTickets is whether a channel of a kind opens tickets.
func OpensTickets(kind string) bool { return kind == "jira" || kind == "servicenow" }

// OfEach is whether a channel of a kind has something of its own for each issue.
func OfEach(kind string) bool { return kind == "pagerduty" || OpensTickets(kind) }

// ByWebhook is whether all that a kind takes is an address with a key in it.
func ByWebhook(kind string) bool {
	switch kind {
	case "webhook", "slack", "teams", "discord", "googlechat", "mattermost":
		return true
	}
	return false
}

// JiraCloud is whether an address is that of a site of Jira Cloud.
func JiraCloud(server string) bool {
	u, err := url.Parse(server)
	return err == nil && (strings.HasSuffix(strings.ToLower(u.Hostname()), ".atlassian.net") || strings.EqualFold(u.Hostname(), "api.atlassian.com"))
}

// Ticket is a ticket in a Jira or a ServiceNow, as far as dcimsum knows of it.
type Ticket struct {
	ID        int64  `db:"id" json:"id"`
	ChannelID *int64 `db:"channel_id" json:"channel_id" doc:"The channel whose system it is in; null once that channel is deleted, and its state is not read any more."`
	Channel   string `db:"-" json:"channel"`
	Kind      string `db:"kind" json:"kind" enum:"jira,servicenow"`
	// Ref is the mark on the ticket by which it is found again, and RemoteID its id over there.
	Ref      string `db:"ref" json:"-"`
	RemoteID string `db:"remote_id" json:"-"`
	Key      string `db:"ticket_key" json:"key" doc:"As OPS-231 or INC0010042; empty while it is not opened yet."`
	URL      string `db:"url" json:"url"`
	Title    string `db:"title" json:"title"`
	State    string `db:"state" json:"state" doc:"Its state in the words of its system, as In Progress."`
	StateID  string `db:"state_id" json:"-"`
	Phase    string `db:"phase" json:"phase" enum:",new,doing,done" doc:"What that state comes to; empty when it is not known."`
	// BackTo is the state it had before dcimsum moved it.
	BackTo    string  `db:"back_to" json:"-"`
	Gone      bool    `db:"gone" json:"gone" doc:"It is not there any more, or not to be seen by the channel's account."`
	By        string  `db:"created_by" json:"created_by" doc:"Who had it opened or linked; empty when the channel did."`
	CreatedAt Millis  `db:"created_at" json:"created_at"`
	ChangedAt *Millis `db:"changed_at" json:"changed_at" doc:"When its state was first seen to be this one."`
	CheckedAt *Millis `db:"checked_at" json:"checked_at" doc:"When its state was last read."`
	CheckAt   *Millis `db:"check_at" json:"-"`
}

// RefusedTicket is a ticket that takes nothing from dcimsum any more, while its service takes everything else.
type RefusedTicket struct {
	Key    string `json:"key"`
	URL    string `json:"url"`
	Error  string `json:"error" doc:"Why, as the error of a message."`
	Status int64  `json:"status" doc:"What the service answered."`
	Detail string `json:"detail" doc:"And in which words."`
	At     Millis `json:"at" doc:"When it was last tried."`
}

// WorkTicketInput asks for a ticket about a work order.
type WorkTicketInput struct {
	ChannelID int64 `json:"channel_id" minimum:"1" doc:"The channel whose Jira or ServiceNow it is opened in."`
}

var (
	jiraKeys   = regexp.MustCompile(`(?i)^[A-Z][A-Z0-9_]*-[0-9]{1,18}$`)
	jiraIn     = regexp.MustCompile(`(?i)(?:/browse/|/issues/|[?&]selectedIssue=)([A-Z][A-Z0-9_]*-[0-9]{1,18})(?:[/?&#]|$)`)
	snowKeys   = regexp.MustCompile(`(?i)^[A-Z]{2,10}[0-9]{4,20}$`)
	snowRecord = regexp.MustCompile(`(?i)sys_id(?:=|%3D|%253D)([0-9a-f]{32})`)
	snowIn     = regexp.MustCompile(`(?i)number(?:=|%3D|%253D)([A-Z]{2,10}[0-9]{4,20})`)
)

// TicketIn finds which of some channels has the system that a ticket is in, by the ticket's address or by its key
// alone, and gives the ticket as far as that says. It is nil when it is in none of them.
func TicketIn(channels []AlertChannel, text string) *Ticket {
	text = strings.TrimSpace(text)
	at, err := url.Parse(text)
	whole := err == nil && at.Host != ""
	jira, snow := strings.ToUpper(text), strings.ToUpper(text)
	var record string
	if whole {
		jira, snow = "", ""
		if m := jiraIn.FindStringSubmatch(text); m != nil {
			jira = strings.ToUpper(m[1])
		}
		if m := snowRecord.FindStringSubmatch(text); m != nil {
			record = strings.ToLower(m[1])
		} else if m := snowIn.FindStringSubmatch(text); m != nil {
			snow = strings.ToUpper(m[1])
		}
	}
	var found *Ticket
	for i := range channels {
		c := &channels[i]
		if !c.Enabled || !OpensTickets(c.Kind) {
			continue
		}
		if u, err := url.Parse(c.Server); whole && (err != nil || !strings.EqualFold(u.Host, at.Host) || !strings.HasPrefix(at.Path+"/", u.Path+"/")) {
			continue
		}
		t := &Ticket{ChannelID: &c.ID, Channel: c.Name, Kind: c.Kind}
		switch {
		case c.Kind == "jira" && jiraKeys.MatchString(jira):
			t.Key, t.RemoteID, t.URL = jira, jira, c.Server+"/browse/"+jira
			// Of two Jiras a key alone is in the one with its project.
			if strings.HasPrefix(jira, c.Ticket.Project+"-") {
				return t
			}
		case c.Kind == "servicenow" && record != "":
			t.RemoteID, t.URL = record, c.Server+"/nav_to.do?uri="+url.QueryEscape(c.Ticket.Type+".do?sys_id="+record)
		case c.Kind == "servicenow" && snowKeys.MatchString(snow):
			t.Key, t.RemoteID, t.URL = snow, snow, c.Server+"/nav_to.do?uri="+url.QueryEscape(c.Ticket.Type+".do?sysparm_query=number="+snow)
		default:
			continue
		}
		if found == nil {
			found = t
		}
	}
	return found
}

// TicketChoice is something a Jira or a ServiceNow has to choose from.
type TicketChoice struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// TicketChoices are what a channel's fields can be, as its service says. A list that the account may not read is
// empty.
type TicketChoices struct {
	Account    string         `json:"account" doc:"Who the secret signs in as."`
	Targets    []TicketChoice `json:"targets" nullable:"false" doc:"For telegram: the chats that wrote to the bot of late."`
	Projects   []TicketChoice `json:"projects" nullable:"false"`
	Types      []TicketChoice `json:"types" nullable:"false" doc:"Of the project that was given."`
	Priorities []TicketChoice `json:"priorities" nullable:"false"`
	States     []TicketChoice `json:"states" nullable:"false" doc:"Of the project and the type that were given."`
	Resolution []TicketChoice `json:"resolutions" nullable:"false"`
	Assignees  []TicketChoice `json:"assignees" nullable:"false" doc:"The first hundred, or those that find is in."`
	Groups     []TicketChoice `json:"groups" nullable:"false" doc:"The first hundred, or those that find is in."`
}

// SamePlace is whether a channel that opens tickets goes to where another one does: the same server, however its address
// is written, and for a ServiceNow the same table. A ticket is known by its number there, which means another one
// anywhere else.
func (c *AlertChannelFields) SamePlace(o *AlertChannelFields) bool {
	at := func(f *AlertChannelFields) string {
		u, err := url.Parse(strings.TrimSpace(f.Server))
		if err != nil || u.Host == "" {
			return f.Server
		}
		host := strings.ToLower(u.Host)
		for _, port := range []string{":80", ":443"} {
			host = strings.TrimSuffix(host, port)
		}
		s := host + strings.TrimRight(u.Path, "/")
		if f.Kind == "servicenow" {
			s += " " + cmp.Or(f.Ticket.Type, "incident")
		}
		return s
	}
	return at(c) == at(o)
}
