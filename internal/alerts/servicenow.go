package alerts

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// serviceNow is a ServiceNow by its Table API. A ticket is a record of the table incident, or of another that is made
// from task as that one is.
type serviceNow struct {
	s *Sender
	d *Delivery
}

var (
	snowID     = regexp.MustCompile(`^[0-9a-f]{32}$`)
	snowNumber = regexp.MustCompile(`^[A-Z]{2,10}[0-9]{4,20}$`)
	snowValue  = regexp.MustCompile(`^-?[0-9A-Za-z_]{1,40}$`)
	// An address of a record has its id in it, once or twice escaped.
	snowPath = regexp.MustCompile(`(?i)sys_id(?:=|%3D|%253D)([0-9a-f]{32})`)
)

// snowFields are what is read of a record.
const snowFields = "sys_id,number,state,active"

func (n *serviceNow) table() string { return cmp.Or(n.d.Channel.Ticket.Type, "incident") }

// ask makes one request to a table.
func (n *serviceNow) ask(ctx context.Context, method, table string, q url.Values, v any) answer {
	// A user has a password, and an API key goes alone, in a header of its own.
	header := map[string]string{"Accept": "application/json", "x-sn-apikey": n.d.Secret.Secret}
	if n.d.Channel.Account != "" {
		header = map[string]string{"Accept": "application/json", "Authorization": basic(n.d.Channel.Account, n.d.Secret.Secret)}
	}
	var body []byte
	if v != nil {
		var err error
		if body, err = json.Marshal(v); err != nil {
			return answer{out: outcome{Error: "protocol", Detail: err.Error()}}
		}
	}
	a := n.s.ask(ctx, n.d.Secret, method, n.d.Channel.Server+"/api/now/table/"+table+"?"+q.Encode(), header, body, ticketAnswer)
	judge(n.d, &a)
	return a
}

// both is a field as it is stored and as it is shown.
type both struct {
	Value string `json:"value"`
	Shown string `json:"display_value"`
}

type snowRecord struct {
	ID     both `json:"sys_id"`
	Number both `json:"number"`
	State  both `json:"state"`
	Active both `json:"active"`
}

// one asks for the fields above, each stored and shown.
func one(q url.Values) url.Values {
	if q == nil {
		q = url.Values{}
	}
	q.Set("sysparm_fields", snowFields)
	q.Set("sysparm_display_value", "all")
	return q
}

// now is what a record says, nil when it is none.
func (n *serviceNow) now(r *snowRecord) *store.TicketNow {
	key := cmp.Or(r.Number.Shown, r.Number.Value)
	if !snowID.MatchString(r.ID.Value) || !snowNumber.MatchString(key) {
		return nil
	}
	out := &store.TicketNow{RemoteID: r.ID.Value, Key: key,
		URL: n.d.Channel.Server + "/nav_to.do?uri=" + url.QueryEscape(n.table()+".do?sys_id="+r.ID.Value)}
	if snowValue.MatchString(r.State.Value) {
		out.Read, out.State, out.StateID, out.Phase = true, stateText(cmp.Or(r.State.Shown, r.State.Value)), r.State.Value, n.phase(r)
	}
	return out
}

// phase is what a state comes to. An incident is resolved (6) for some days before it is closed and no longer active.
func (n *serviceNow) phase(r *snowRecord) string {
	switch {
	case r.Active.Value == "false", r.State.Value == n.d.Channel.Ticket.OverState, n.table() == "incident" && r.State.Value >= "6" && len(r.State.Value) == 1:
		return "done"
	case r.State.Value == "1":
		return "new"
	}
	return "doing"
}

// weigh puts the impact and the urgency into a record, which its priority follows from.
func (n *serviceNow) weigh(into map[string]any, critical bool) {
	p := n.d.Channel.Ticket.PriorityWarning
	if critical {
		p = n.d.Channel.Ticket.PriorityCritical
	}
	if impact, urgency, ok := strings.Cut(p, "-"); ok {
		into["impact"], into["urgency"] = impact, urgency
	}
}

// snowCode is a mark between two of which a ServiceNow takes a note for HTML, unless it is set to leave them alone.
var snowCode = regexp.MustCompile(`(?i)\[(\s*/?\s*code\s*)\]`)

// snowText is a text in which none is left: the name of a device is a name, whatever it holds.
func snowText(s string) string { return snowCode.ReplaceAllString(s, "($1)") }

// inQuery is a text as a value of a query, in which ^ would begin another condition.
func inQuery(s string) string { return strings.ReplaceAll(s, "^", "") }

// lookUp is the id of a group or a user by one of its names, and what is wrong when there is none.
func (n *serviceNow) lookUp(ctx context.Context, table, name string, by ...string) (string, string) {
	if snowID.MatchString(name) {
		return name, ""
	}
	var conds []string
	for _, f := range by {
		conds = append(conds, f+"="+inQuery(name))
	}
	a := n.ask(ctx, http.MethodGet, table, url.Values{"sysparm_query": {strings.Join(conds, "^OR")}, "sysparm_fields": {"sys_id"}, "sysparm_limit": {"1"}}, nil)
	var v struct {
		Result []struct {
			ID string `json:"sys_id"`
		} `json:"result"`
	}
	if !parsed(&a, &v) {
		return "", name + " cannot be looked up: " + cmp.Or(a.out.Detail, a.out.Error)
	}
	if len(v.Result) == 0 || !snowID.MatchString(v.Result[0].ID) {
		return "", "there is no " + name
	}
	return v.Result[0].ID, ""
}

// record is a new ticket but for whom it goes to.
func (n *serviceNow) record(w *draft) map[string]any {
	t := &n.d.Channel.Ticket
	record := map[string]any{}
	for k, v := range t.Fields {
		record[k] = v
	}
	record["short_description"] = snowText(cut(w.title, 160))
	record["description"] = snowText(w.text.text())
	// Made for this: what a record is called in the system that it came from.
	record["correlation_id"], record["correlation_display"] = w.ref, "dcimsum"
	n.weigh(record, w.critical)
	return record
}

func (n *serviceNow) open(ctx context.Context, w *draft) (*store.TicketNow, outcome) {
	t := &n.d.Channel.Ticket
	record := n.record(w)
	var without []string
	for _, who := range []struct {
		field, table, name string
		by                 []string
	}{{"assignment_group", "sys_user_group", t.Group, []string{"name"}}, {"assigned_to", "sys_user", t.Assignee, []string{"user_name", "email"}}} {
		if who.name == "" {
			continue
		}
		id, wrong := n.lookUp(ctx, who.table, who.name, who.by...)
		if wrong != "" {
			without = append(without, wrong)
			continue
		}
		record[who.field] = id
	}
	a := n.ask(ctx, http.MethodPost, n.table(), one(nil), record)
	var v struct {
		Result snowRecord `json:"result"`
	}
	if !parsed(&a, &v) {
		return nil, a.out
	}
	now := n.now(&v.Result)
	if now == nil {
		return nil, strange(a.out.Status)
	}
	now.Title = cut(w.title, 160)
	if without != nil {
		a.out.Detail = "opened for nobody: " + strings.Join(without, "; ")
	}
	return now, a.out
}

// search finds records by a query, whose parts were checked.
func (n *serviceNow) search(ctx context.Context, query string, most int) ([]snowRecord, outcome) {
	a := n.ask(ctx, http.MethodGet, n.table(), one(url.Values{"sysparm_query": {query}, "sysparm_limit": {strconv.Itoa(most)}}), nil)
	if a.out.Status == http.StatusNotFound {
		// It answers so where no record fits.
		return nil, outcome{Status: a.out.Status}
	}
	var v struct {
		Result []snowRecord `json:"result"`
	}
	if !parsed(&a, &v) {
		return nil, a.out
	}
	return v.Result, a.out
}

func (n *serviceNow) find(ctx context.Context, ref string) (*store.TicketNow, outcome) {
	list, out := n.search(ctx, "correlation_id="+inQuery(ref), 1)
	if out.Error != "" || len(list) == 0 {
		return nil, out
	}
	return n.now(&list[0]), out
}

func (n *serviceNow) get(ctx context.Context, key string) (*store.TicketNow, outcome) {
	key = strings.TrimSpace(key)
	query := ""
	if m := snowPath.FindStringSubmatch(key); m != nil {
		query = "sys_id=" + strings.ToLower(m[1])
	} else if snowID.MatchString(key) {
		query = "sys_id=" + key
	} else if key = strings.ToUpper(key); snowNumber.MatchString(key) {
		query = "number=" + key
	} else {
		return nil, outcome{}
	}
	list, out := n.search(ctx, query, 1)
	if out.Error != "" || len(list) == 0 {
		return nil, out
	}
	return n.now(&list[0]), out
}

func (n *serviceNow) steps(t *model.Ticket, c *change) []func(ctx context.Context) (*store.TicketNow, outcome) {
	// All of it is one request, as a record takes several fields at once.
	return []func(ctx context.Context) (*store.TicketNow, outcome){func(ctx context.Context) (*store.TicketNow, outcome) {
		record := map[string]any{"work_notes": snowText(c.text.text())}
		if c.raise {
			n.weigh(record, true)
		}
		if c.moveTo != "" {
			record["state"] = c.moveTo
			if c.over {
				record["close_notes"] = snowText(c.text.text())
				if r := n.d.Channel.Ticket.Resolution; r != "" {
					record["close_code"] = r
				}
			}
		}
		a := n.ask(ctx, http.MethodPatch, n.table()+"/"+t.RemoteID, one(nil), record)
		refused := ""
		if c.moveTo != "" && (a.out.Status == http.StatusBadRequest || a.out.Status == http.StatusForbidden) {
			// A rule of theirs keeps it from that state, such as a code that is missing: what happened is noted all
			// the same.
			refused = "not moved to " + c.moveTo + ": " + a.out.Detail
			for _, f := range []string{"state", "close_notes", "close_code"} {
				delete(record, f)
			}
			a = n.ask(ctx, http.MethodPatch, n.table()+"/"+t.RemoteID, one(nil), record)
		}
		if a.out.Status == http.StatusNotFound {
			return &store.TicketNow{Gone: true}, outcome{Status: a.out.Status}
		}
		var v struct {
			Result snowRecord `json:"result"`
		}
		if !parsed(&a, &v) {
			return nil, a.out
		}
		now := n.now(&v.Result)
		if now == nil {
			return nil, strange(a.out.Status)
		}
		a.out.Detail = refused
		if c.moveTo != "" && refused == "" {
			if now.StateID != c.moveTo {
				a.out.Detail = "not moved to " + c.moveTo + ": it stayed " + now.State
			} else if now.Back = !c.over; c.over && t.Phase != "done" {
				now.BackTo = t.StateID
			}
		}
		return now, a.out
	}}
}

func (n *serviceNow) read(ctx context.Context, list []model.Ticket) (map[string]*store.TicketNow, outcome) {
	// One that was linked by its number alone is known by that so far.
	var ids, numbers, conds []string
	for i := range list {
		if snowID.MatchString(list[i].RemoteID) {
			ids = append(ids, list[i].RemoteID)
		} else if snowNumber.MatchString(list[i].RemoteID) {
			numbers = append(numbers, list[i].RemoteID)
		}
	}
	if ids != nil {
		conds = append(conds, "sys_idIN"+strings.Join(ids, ","))
	}
	if numbers != nil {
		conds = append(conds, "numberIN"+strings.Join(numbers, ","))
	}
	if conds == nil {
		return nil, outcome{}
	}
	found, out := n.search(ctx, strings.Join(conds, "^OR"), len(list))
	if out.Error != "" {
		return nil, out
	}
	states := map[string]*store.TicketNow{}
	for i := range found {
		if now := n.now(&found[i]); now != nil {
			states[now.RemoteID], states[now.Key] = now, now
		}
	}
	return states, out
}

func (n *serviceNow) choices(ctx context.Context, find string) (*model.TicketChoices, outcome) {
	out := noChoices()
	type row struct {
		ID       string `json:"sys_id"`
		Name     string `json:"name"`
		UserName string `json:"user_name"`
		Label    string `json:"label"`
		Value    string `json:"value"`
	}
	list := func(table, query, fields string) ([]row, outcome) {
		a := n.ask(ctx, http.MethodGet, table, url.Values{"sysparm_query": {query}, "sysparm_fields": {fields}, "sysparm_limit": {strconv.Itoa(mostChoices)}}, nil)
		var v struct {
			Result []row `json:"result"`
		}
		if !parsed(&a, &v) {
			return nil, a.out
		}
		return v.Result, a.out
	}
	// The table itself first: whether the account may read it is what the rest hangs on.
	if _, o := n.search(ctx, "ORDERBYDESCsys_created_on", 1); o.Error != "" {
		return nil, o
	}
	// An account that may not read the users is told by its name alone.
	if me, o := list("sys_user", "sys_id=javascript:gs.getUserID()", "sys_id,name,user_name"); o.Error == "" && len(me) == 1 {
		out.Account = plain(cmp.Or(me[0].Name, me[0].UserName))
	}
	choose := func(rows []row, value, label func(r *row) string) []model.TicketChoice {
		all := []model.TicketChoice{}
		for i := range rows {
			if v := plain(value(&rows[i])); v != "" {
				all = append(all, model.TicketChoice{Value: v, Label: cmp.Or(plain(label(&rows[i])), v)})
			}
		}
		return all
	}
	element := func(name string) []model.TicketChoice {
		for _, table := range []string{n.table(), "task"} {
			rows, _ := list("sys_choice", "name="+table+"^element="+name+"^inactive=false^language=en^ORDERBYsequence", "label,value")
			if len(rows) > 0 {
				return choose(rows, func(r *row) string { return r.Value }, func(r *row) string { return r.Label })
			}
		}
		return []model.TicketChoice{}
	}
	out.States, out.Resolution = element("state"), element("close_code")
	like := func(field string) string {
		if find == "" {
			return ""
		}
		return "^" + field + "LIKE" + inQuery(find)
	}
	groups, _ := list("sys_user_group", "active=true"+like("name")+"^ORDERBYname", "sys_id,name")
	out.Groups = choose(groups, func(r *row) string { return r.ID }, func(r *row) string { return r.Name })
	users, _ := list("sys_user", "active=true"+like("name")+"^ORDERBYname", "sys_id,name,user_name")
	out.Assignees = choose(users, func(r *row) string { return r.ID }, func(r *row) string { return r.Name })
	return out, outcome{Status: http.StatusOK}
}
