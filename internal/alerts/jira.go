package alerts

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// jira is a Jira: a site of Jira Cloud by version 3 of its API, whose texts are documents, or a Jira Data Center by
// version 2, whose texts have marks in them.
type jira struct {
	s *Sender
	d *Delivery
}

// Answers of a list of states are a few kilobytes; one of people or projects with all their pictures is larger.
const ticketAnswer = 4 << 20

var (
	jiraKey  = regexp.MustCompile(`^[A-Z][A-Z0-9_]*-[0-9]{1,18}$`)
	jiraID   = regexp.MustCompile(`^[0-9]{1,18}$`)
	jiraPath = regexp.MustCompile(`(?i)/browse/([A-Z][A-Z0-9_]*-[0-9]{1,18})`)
	jiraOwn  = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
)

func (j *jira) cloud() bool { return j.d.Channel.Ticket.Edition == "cloud" }

// ask makes one request. The path begins after the version of the API.
func (j *jira) ask(ctx context.Context, method, path string, v any) answer {
	at := j.d.Channel.Server + "/rest/api/2"
	if j.cloud() {
		at = j.d.Channel.Server + "/rest/api/3"
	}
	// An API token goes with the address of its account, and a personal access token alone.
	header := map[string]string{"Accept": "application/json", "Authorization": "Bearer " + j.d.Secret.Secret}
	if j.d.Channel.Account != "" {
		header["Authorization"] = basic(j.d.Channel.Account, j.d.Secret.Secret)
	}
	var body []byte
	if v != nil {
		var err error
		if body, err = json.Marshal(v); err != nil {
			return answer{out: outcome{Error: "protocol", Detail: err.Error()}}
		}
	}
	a := j.s.ask(ctx, j.d.Secret, method, at+path, header, body, ticketAnswer)
	judge(j.d, &a)
	return a
}

// issue is a ticket as the API gives it.
type jiraIssue struct {
	ID     string `json:"id"`
	Key    string `json:"key"`
	Fields struct {
		Status jiraStatus `json:"status"`
	} `json:"fields"`
}

type jiraStatus struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category struct {
		Key string `json:"key"`
	} `json:"statusCategory"`
}

// phase is what a state comes to. A Jira has three categories, whose keys are the same in any language.
func (s *jiraStatus) phase() string {
	switch s.Category.Key {
	case "":
		return ""
	case "new", "undefined":
		return "new"
	case "done":
		return "done"
	}
	return "doing"
}

func (s *jiraStatus) into(n *store.TicketNow) {
	if s.Name == "" || !jiraID.MatchString(s.ID) {
		return
	}
	n.Read, n.State, n.StateID, n.Phase = true, stateText(s.Name), s.ID, s.phase()
}

// now is what an issue says, nil when it is none.
func (j *jira) now(i *jiraIssue) *store.TicketNow {
	if !jiraKey.MatchString(i.Key) || !jiraID.MatchString(i.ID) {
		return nil
	}
	n := &store.TicketNow{RemoteID: i.ID, Key: i.Key, URL: j.d.Channel.Server + "/browse/" + i.Key}
	i.Fields.Status.into(n)
	return n
}

// optional are the fields that a ticket is opened without when the project does not take them: that it is opened is
// what matters.
var optional = []string{"labels", "priority", "assignee"}

// fields are those of a new ticket.
func (j *jira) fields(n *draft) map[string]any {
	t := &j.d.Channel.Ticket
	fields := map[string]any{}
	for k, v := range t.Fields {
		fields[k] = v
	}
	fields["project"] = map[string]any{"key": t.Project}
	fields["issuetype"] = map[string]any{"name": t.Type}
	fields["summary"] = cut(n.title, 255)
	fields["description"] = j.write(n.text)
	labels := append(slices.Clone(t.Labels), n.ref)
	if more, ok := t.Fields["labels"].([]any); ok {
		for _, l := range more {
			if s, ok := l.(string); ok {
				labels = append(labels, s)
			}
		}
	}
	fields["labels"] = labels
	if p := j.priority(n.critical); p != "" {
		fields["priority"] = map[string]any{"name": p}
	}
	if t.Assignee != "" {
		fields["assignee"] = map[string]any{"name": t.Assignee}
		if j.cloud() {
			fields["assignee"] = map[string]any{"id": t.Assignee}
		}
	}
	return fields
}

func (j *jira) open(ctx context.Context, n *draft) (*store.TicketNow, outcome) {
	fields := j.fields(n)
	a := j.ask(ctx, http.MethodPost, "/issue", map[string]any{"fields": fields})
	var without []string
	// A Data Center says one part of what it does not take at a time: a priority first, and the assignee once that is out.
	for range optional {
		if a.out.Status != http.StatusBadRequest {
			break
		}
		var v struct {
			Messages []string          `json:"errorMessages"`
			Errors   map[string]string `json:"errors"`
		}
		_ = json.Unmarshal(a.said, &v)
		drop := len(v.Errors) > 0
		for f := range v.Errors {
			drop = drop && slices.Contains(optional, f) && fields[f] != nil
		}
		if !drop {
			if v.Errors["project"] != "" {
				// There is none of this key, or the account may not see it: the two are answered alike.
				a.out.Error = "recipient"
			}
			break
		}
		without = append(without, a.out.Detail)
		for f := range v.Errors {
			delete(fields, f)
		}
		a = j.ask(ctx, http.MethodPost, "/issue", map[string]any{"fields": fields})
	}
	var made jiraIssue
	if !parsed(&a, &made) {
		return nil, a.out
	}
	now := j.now(&made)
	if now == nil {
		return nil, strange(a.out.Status)
	}
	now.Title = cut(n.title, 255)
	a.out.Detail = ""
	if len(without) > 0 {
		a.out.Detail = "opened without some fields: " + strings.Join(without, " ")
	}
	// The answer has no state in it. One that cannot be read now is read with the others.
	if at, out := j.get(ctx, now.RemoteID); out.Error == "" && at != nil {
		now = merge(now, at)
	}
	return now, a.out
}

func (j *jira) priority(critical bool) string {
	if critical {
		return j.d.Channel.Ticket.PriorityCritical
	}
	return j.d.Channel.Ticket.PriorityWarning
}

// search finds issues by a query of Jira's own language, whose parts were checked.
func (j *jira) search(ctx context.Context, query string, most int) ([]jiraIssue, outcome) {
	body := map[string]any{"jql": query, "fields": []string{"status"}, "maxResults": most}
	path := "/search/jql"
	if !j.cloud() {
		// The id of a ticket that was deleted would have the whole query refused.
		path, body["validateQuery"] = "/search", false
	}
	a := j.ask(ctx, http.MethodPost, path, body)
	var v struct {
		Issues []jiraIssue `json:"issues"`
	}
	if !parsed(&a, &v) {
		return nil, a.out
	}
	return v.Issues, a.out
}

func (j *jira) find(ctx context.Context, ref string) (*store.TicketNow, outcome) {
	list, out := j.search(ctx, `project = "`+j.d.Channel.Ticket.Project+`" AND labels = "`+ref+`"`, 1)
	if out.Error != "" || len(list) == 0 {
		return nil, out
	}
	return j.now(&list[0]), out
}

func (j *jira) get(ctx context.Context, key string) (*store.TicketNow, outcome) {
	if m := jiraPath.FindStringSubmatch(key); m != nil {
		key = m[1]
	}
	if key = strings.ToUpper(strings.TrimSpace(key)); !jiraKey.MatchString(key) && !jiraID.MatchString(key) {
		return nil, outcome{}
	}
	a := j.ask(ctx, http.MethodGet, "/issue/"+key+"?fields=status", nil)
	if a.out.Status == http.StatusNotFound {
		return nil, outcome{Status: a.out.Status}
	}
	var i jiraIssue
	if !parsed(&a, &i) {
		return nil, a.out
	}
	now := j.now(&i)
	if now == nil {
		return nil, strange(a.out.Status)
	}
	return now, a.out
}

// known asks a Jira who it takes this one for, and gives why it does not know them: nothing when it does. One that does
// not know who asks may say of a ticket that it is not there, as of any that they may not see, and of a list that it is
// empty.
func (j *jira) known(ctx context.Context) outcome {
	a := j.ask(ctx, http.MethodGet, "/myself", nil)
	if !a.out.Again && (a.out.Error == "status" || a.out.Error == "recipient") {
		// It answered, and with something else than that it does not know them.
		return outcome{}
	}
	return a.out
}

// gone is what comes of an answer that a ticket is not there: that it was deleted, or that the Jira no longer knows who
// asks for it.
func (j *jira) gone(ctx context.Context, status int) (*store.TicketNow, outcome) {
	if out := j.known(ctx); out.Error != "" {
		return nil, out
	}
	return &store.TicketNow{Gone: true}, outcome{Status: status}
}

func (j *jira) steps(t *model.Ticket, c *change) []func(ctx context.Context) (*store.TicketNow, outcome) {
	at := "/issue/" + t.RemoteID
	out := []func(ctx context.Context) (*store.TicketNow, outcome){func(ctx context.Context) (*store.TicketNow, outcome) {
		a := j.ask(ctx, http.MethodPost, at+"/comment", map[string]any{"body": j.write(c.text)})
		if a.out.Status == http.StatusNotFound {
			return j.gone(ctx, a.out.Status)
		}
		return nil, a.out
	}}
	if p := j.priority(true); c.raise && p != "" && p != j.priority(false) {
		out = append(out, func(ctx context.Context) (*store.TicketNow, outcome) {
			a := j.ask(ctx, http.MethodPut, at, map[string]any{"fields": map[string]any{"priority": map[string]any{"name": p}}})
			if a.out.Error != "" {
				a.out.Detail = "its priority stayed: " + a.out.Detail
			}
			return nil, a.out
		})
	}
	if c.moveTo != "" {
		out = append(out, func(ctx context.Context) (*store.TicketNow, outcome) { return j.move(ctx, t, c) })
	}
	return out
}

// move takes a ticket to a state by the transition that leads there from the one it has.
func (j *jira) move(ctx context.Context, t *model.Ticket, c *change) (*store.TicketNow, outcome) {
	at := "/issue/" + t.RemoteID + "/transitions"
	a := j.ask(ctx, http.MethodGet, at+"?expand=transitions.fields", nil)
	var v struct {
		Transitions []struct {
			ID     string     `json:"id"`
			Name   string     `json:"name"`
			To     jiraStatus `json:"to"`
			Fields map[string]struct {
				Required bool `json:"required"`
				Default  bool `json:"hasDefaultValue"`
				Allowed  []struct {
					Name string `json:"name"`
				} `json:"allowedValues"`
			} `json:"fields"`
		} `json:"transitions"`
	}
	if !parsed(&a, &v) {
		return nil, a.out
	}
	for _, x := range v.Transitions {
		if x.To.ID != c.moveTo && !strings.EqualFold(x.To.Name, c.moveTo) {
			continue
		}
		body := map[string]any{"transition": map[string]any{"id": x.ID}}
		if f, ok := x.Fields["resolution"]; ok {
			name := j.d.Channel.Ticket.Resolution
			if name == "" && f.Required && !f.Default && len(f.Allowed) > 0 {
				// One has to be given, and none was picked: what says that it is done, or else the first.
				name = f.Allowed[0].Name
				for _, r := range f.Allowed {
					if slices.Contains([]string{"Done", "Fixed", "Resolved"}, r.Name) {
						name = r.Name
						break
					}
				}
			}
			if name != "" && c.over {
				body["fields"] = map[string]any{"resolution": map[string]any{"name": name}}
			}
		}
		a = j.ask(ctx, http.MethodPost, at, body)
		if a.out.Error != "" {
			a.out.Detail = "not moved to " + stateText(x.To.Name) + ": " + a.out.Detail
			return nil, a.out
		}
		now := &store.TicketNow{Back: !c.over}
		x.To.into(now)
		if c.over && t.Phase != "done" {
			now.BackTo = t.StateID
		}
		return now, a.out
	}
	// It may be there already, moved by hand since its state was read.
	now, out := j.get(ctx, t.RemoteID)
	if out.Error == "" && now != nil && (now.StateID == c.moveTo || strings.EqualFold(now.State, c.moveTo)) {
		return now, out
	}
	out = outcome{Error: "status", Status: a.out.Status, Detail: "not moved: its workflow has no step to " + c.moveTo + " from where it is"}
	if now != nil && now.State != "" {
		out.Detail = "not moved: its workflow has no step from " + now.State + " to " + c.moveTo
	}
	return now, out
}

func (j *jira) read(ctx context.Context, list []model.Ticket) (map[string]*store.TicketNow, outcome) {
	ids := make([]string, len(list))
	for i := range list {
		ids[i] = list[i].RemoteID
	}
	var found []jiraIssue
	var out outcome
	if j.cloud() {
		// By their ids and not by a search, whose index is behind.
		a := j.ask(ctx, http.MethodPost, "/issue/bulkfetch", map[string]any{"issueIdsOrKeys": ids, "fields": []string{"status"}})
		var v struct {
			Issues []jiraIssue `json:"issues"`
		}
		if !parsed(&a, &v) {
			return nil, a.out
		}
		found, out = v.Issues, a.out
	} else if found, out = j.search(ctx, "id in ("+strings.Join(ids, ", ")+")", len(ids)); out.Error != "" {
		return nil, out
	}
	if len(found) == 0 {
		// All of them at once: rather this one is not known any more than that each was deleted.
		if refused := j.known(ctx); refused.Error != "" {
			return nil, refused
		}
	}
	states := map[string]*store.TicketNow{}
	for i := range found {
		if now := j.now(&found[i]); now != nil {
			// One that was linked by its key alone is known by that so far.
			states[now.RemoteID], states[now.Key] = now, now
		}
	}
	return states, out
}

// named is an entry of one of a Jira's lists.
type named struct {
	ID        string `json:"id"`
	Key       string `json:"key"`
	Name      string `json:"name"`
	Subtask   bool   `json:"subtask"`
	AccountID string `json:"accountId"`
	Display   string `json:"displayName"`
	Email     string `json:"emailAddress"`
}

// mostChoices is how many entries of a list are given on.
const mostChoices = 100

func choicesOf(list []named, value, label func(n *named) string) []model.TicketChoice {
	out := []model.TicketChoice{}
	seen := map[string]bool{}
	for i := range list {
		v, l := plain(value(&list[i])), plain(label(&list[i]))
		if v == "" || seen[v] || len(out) >= mostChoices {
			continue
		}
		seen[v] = true
		out = append(out, model.TicketChoice{Value: v, Label: cmp.Or(l, v)})
	}
	return out
}

func byName(n *named) string { return n.Name }

// noChoices is what there is to choose before anything was asked.
func noChoices() *model.TicketChoices {
	none := []model.TicketChoice{}
	return &model.TicketChoices{Targets: none, Projects: none, Types: none, Priorities: none, States: none, Resolution: none, Assignees: none, Groups: none}
}

func (j *jira) choices(ctx context.Context, find string) (*model.TicketChoices, outcome) {
	out := noChoices()
	var me named
	// A Jira answers those it does not know as well, with what everybody may see: this alone says who asks.
	a := j.ask(ctx, http.MethodGet, "/myself", nil)
	if !parsed(&a, &me) {
		return nil, a.out
	}
	out.Account = plain(cmp.Or(me.Display, me.Name, me.Email))
	// list reads one, in whichever of the forms it comes. What the account may not read stays empty.
	list := func(path string) []named {
		a := j.ask(ctx, http.MethodGet, path, nil)
		if a.out.Error != "" {
			return nil
		}
		var all []named
		if json.Unmarshal(a.said, &all) == nil {
			return all
		}
		var page struct{ Values, IssueTypes []named }
		_ = json.Unmarshal(a.said, &page)
		return append(page.Values, page.IssueTypes...)
	}
	q := url.Values{"maxResults": {strconv.Itoa(mostChoices)}}
	projects, priorities := "/project", "/priority"
	if j.cloud() {
		projects, priorities = "/project/search?orderBy=name&action=create&"+q.Encode(), "/priority/search?"+q.Encode()
	}
	out.Projects = choicesOf(list(projects), func(n *named) string { return n.Key }, func(n *named) string { return n.Name + " (" + n.Key + ")" })
	out.Priorities = choicesOf(list(priorities), byName, byName)
	project := strings.ToUpper(strings.TrimSpace(j.d.Channel.Ticket.Project))
	if !jiraOwn.MatchString(project) {
		return out, outcome{Status: a.out.Status}
	}
	types := list("/issue/createmeta/" + project + "/issuetypes?" + q.Encode())
	out.Types = choicesOf(slices.DeleteFunc(types, func(n named) bool { return n.Subtask }), byName, byName)
	a = j.ask(ctx, http.MethodGet, "/project/"+project+"/statuses", nil)
	var of []struct {
		Name     string  `json:"name"`
		Statuses []named `json:"statuses"`
	}
	if parsed(&a, &of) {
		var states []named
		for _, t := range of {
			if j.d.Channel.Ticket.Type == "" || strings.EqualFold(t.Name, j.d.Channel.Ticket.Type) {
				states = append(states, t.Statuses...)
			}
		}
		out.States = choicesOf(states, byName, byName)
	}
	who := url.Values{"project": {project}, "maxResults": {strconv.Itoa(mostChoices)}}
	if j.cloud() {
		who.Set("query", find)
		out.Assignees = choicesOf(list("/user/assignable/search?"+who.Encode()), func(n *named) string { return n.AccountID }, func(n *named) string { return n.Display })
	} else {
		// Without this the list of a Data Center has everybody whose name has a dot in it.
		who.Set("username", find)
		out.Assignees = choicesOf(list("/user/assignable/search?"+who.Encode()), byName, func(n *named) string { return n.Display })
	}
	out.Resolution = choicesOf(list("/resolution"), byName, byName)
	return out, outcome{Status: http.StatusOK}
}

// write is a text as this Jira takes it: a document, or marks in a text.
func (j *jira) write(n note) any {
	if j.cloud() {
		return n.document()
	}
	return n.wiki()
}

// document is a note in the Atlassian Document Format, in which a text is never read as markup.
func (n note) document() any {
	type obj = map[string]any
	inline := func(p *block) []obj {
		var out []obj
		for _, r := range p.runs {
			if r.text == "" {
				continue
			}
			o := obj{"type": "text", "text": r.text}
			var marks []obj
			if r.bold {
				marks = append(marks, obj{"type": "strong"})
			}
			if r.link != "" {
				marks = append(marks, obj{"type": "link", "attrs": obj{"href": r.link}})
			}
			if marks != nil {
				o["marks"] = marks
			}
			out = append(out, o)
		}
		return out
	}
	content := []obj{}
	for i := range n {
		p := obj{"type": "paragraph", "content": inline(&n[i])}
		if !n[i].item {
			content = append(content, p)
			continue
		}
		item := obj{"type": "listItem", "content": []obj{p}}
		if i > 0 && n[i-1].item {
			last := content[len(content)-1]
			last["content"] = append(last["content"].([]obj), item)
			continue
		}
		content = append(content, obj{"type": "bulletList", "content": []obj{item}})
	}
	return obj{"type": "doc", "version": 1, "content": content}
}

// wiki is a note in the marks of a Jira Data Center.
func (n note) wiki() string {
	var b strings.Builder
	for i, p := range n {
		switch {
		case i > 0 && p.item && n[i-1].item:
			b.WriteString("\n")
		case i > 0:
			b.WriteString("\n\n")
		}
		if p.item {
			b.WriteString("* ")
		}
		for _, r := range p.runs {
			s := wikiText(r.text)
			switch {
			case r.link != "":
				s = "[" + s + "|" + r.link + "]"
			case r.bold:
				s = "*" + s + "*"
			}
			b.WriteString(s)
		}
	}
	return b.String()
}

// wikiText keeps a text from being read as those marks: a name such as [~all] calls nobody, and one such as !x! is no
// picture. A dash is one only at the edge of a word, and the names of devices have them inside.
func wikiText(s string) string {
	// Two backslashes are the end of a line there, so one of the text's own is written by its number.
	s = strings.NewReplacer(`\`, "&#92;", "*", `\*`, "_", `\_`, "{", `\{`, "}", `\}`, "[", `\[`, "]", `\]`, "!", `\!`, "|", `\|`, "^", `\^`, "~", `\~`, "+", `\+`).Replace(s)
	r := []rune(s)
	var b strings.Builder
	for i, c := range r {
		if c == '-' && (i == 0 || r[i-1] == ' ' || i == len(r)-1 || r[i+1] == ' ') {
			b.WriteByte('\\')
		}
		b.WriteRune(c)
	}
	return b.String()
}
