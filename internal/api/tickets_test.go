package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/examples"
	"github.com/kanggu12/dcimsum/internal/alerts"
	"github.com/kanggu12/dcimsum/internal/alerts/alertstest"
	"github.com/kanggu12/dcimsum/internal/clusters"
	"github.com/kanggu12/dcimsum/internal/example"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

func jiraChannel(j *alertstest.Jira) map[string]any {
	return map[string]any{"name": "tickets", "kind": "jira", "enabled": true, "tell_ended": false, "server": j.URL + "/", "account": alertstest.JiraUser, "secret": alertstest.JiraToken,
		"ticket": map[string]any{"edition": "cloud", "project": "ops", "type": "Task", "priority_critical": "Highest", "over_state": "Done"}}
}

// A channel of each new kind takes what it needs and says what it lacks, and its secret goes in and does not come out.
func TestServiceChannels(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	const token = "123456789:made-up-secret-of-the-bot"
	for kind, more := range map[string]map[string]any{
		"discord":    {"address": "https://discord.com/api/webhooks/1/made-up-secret"},
		"googlechat": {"address": "https://chat.googleapis.com/v1/spaces/A/messages?key=made-up-secret&token=made-up-secret"},
		"mattermost": {"address": "https://chat.example.com/hooks/made-up-secret"},
		"telegram":   {"secret": token, "target": "-1001234567890/7"},
		"pagerduty":  {"secret": "made-up-secret-0123456789abcdef", "server": "https://events.eu.pagerduty.com"},
		"ntfy":       {"target": "dcimsum-duty"},
		"jira":       {"secret": "made-up-secret", "server": "https://team.atlassian.net", "account": "ops@example.com", "ticket": map[string]any{"project": "ops", "type": "Task"}},
		"servicenow": {"secret": "made-up-secret", "server": "https://team.service-now.com", "ticket": map[string]any{"priority_critical": "1-1"}},
	} {
		in := map[string]any{"name": kind, "kind": kind, "enabled": true, "tell_ended": false}
		// Without what it needs.
		a.do("POST", "/alert-channels", in).want(t, 422, "required")
		for k, v := range more {
			in[k] = v
		}
		made := a.do("POST", "/alert-channels", in).want(t, 201)
		each := kind == "pagerduty" || kind == "jira" || kind == "servicenow"
		if made.body["tell_ended"] != each || made.body["has_secret"] != (more["secret"] != nil) {
			t.Errorf("%s: %s", kind, made.raw)
		}
		ticket := made.body["ticket"].(map[string]any)
		if kind == "jira" && (ticket["edition"] != "cloud" || ticket["project"] != "OPS" || ticket["same_hours"] != 24.0) || kind == "servicenow" && ticket["type"] != "incident" || !each && len(ticket) != 0 {
			t.Errorf("%s: %s", kind, made.raw)
		}
		path := fmt.Sprintf("/alert-channels/%v", made.body["id"])
		// It goes with its server and its account: with another one it is asked for again.
		if more["server"] != nil {
			delete(in, "secret")
			a.do("PUT", path, in, "If-Match", `"1"`).want(t, 200)
			in["server"] = "https://elsewhere.example.com"
			a.do("PUT", path, in, "If-Match", `"2"`).want(t, 422, "required")
		}
	}
	for _, p := range []string{"/alert-channels", "/audit?limit=100"} {
		if r := a.do("GET", p, nil).want(t, 200); strings.Contains(string(r.raw), "made-up-secret") {
			t.Errorf("%s: %s", p, r.raw)
		}
	}
	o := e.user(a, "op", "operator")
	if r := o.do("GET", "/alert-channels", nil).want(t, 200); strings.Contains(string(r.raw), "atlassian") || strings.Contains(string(r.raw), "-1001234567890") || strings.Contains(string(r.raw), "dcimsum-duty") || strings.Contains(string(r.raw), "ops@") {
		t.Errorf("an operator reads %s", r.raw)
	}
	o.do("POST", "/alert-channels/choices", map[string]any{"name": "x", "kind": "jira", "enabled": true, "tell_ended": true}).want(t, 403)

	for field, change := range map[string]map[string]any{
		"server":                   {"kind": "ntfy", "server": "http://127.0.0.1:2586", "target": "x"},
		"target":                   {"kind": "ntfy", "target": "with space"},
		"secret":                   {"kind": "telegram", "target": "1", "secret": "not-a-token"},
		"account":                  {"kind": "jira", "server": "https://team.atlassian.net", "secret": "x", "ticket": map[string]any{"project": "OPS", "type": "Task"}},
		"ticket.project":           {"kind": "jira", "server": "https://jira.example.com", "secret": "x", "ticket": map[string]any{"project": `OPS" OR 1=1`, "type": "Task"}},
		"ticket.type":              {"kind": "servicenow", "server": "https://x.service-now.com", "secret": "x", "ticket": map[string]any{"type": "incident/../sys_user"}},
		"ticket.priority_critical": {"kind": "servicenow", "server": "https://x.service-now.com", "secret": "x", "ticket": map[string]any{"priority_critical": "High"}},
		"ticket.labels":            {"kind": "jira", "server": "https://jira.example.com", "secret": "x", "ticket": map[string]any{"project": "OPS", "type": "Task", "labels": []string{"two words"}}},
	} {
		body := map[string]any{"name": "bad " + field, "enabled": true, "tell_ended": false}
		for k, v := range change {
			body[k] = v
		}
		r := a.do("POST", "/alert-channels", body).want(t, 422)
		if f, _ := r.body["fields"].([]any); len(f) != 1 || f[0].(map[string]any)["field"] != field {
			t.Errorf("%s: %s", field, r.raw)
		}
	}
}

// Before it is saved: what there is to choose, how a ticket reads and how many there would have been, and a test.
func TestATicketChannelBeforeItIsSaved(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	e.alerting(false)
	j := alertstest.NewJira(t, true)
	in := jiraChannel(j)
	// With nothing chosen yet but where it is.
	bare := map[string]any{"name": "", "kind": "jira", "enabled": true, "tell_ended": true, "server": j.URL, "account": alertstest.JiraUser, "secret": alertstest.JiraToken, "ticket": map[string]any{"edition": "cloud"}}
	bare["name"] = "-"
	r := a.do("POST", "/alert-channels/choices", bare).want(t, 200)
	if r.body["account"] != "dcimsum bot" || len(r.body["projects"].([]any)) != 2 || len(r.body["types"].([]any)) != 0 || r.body["error"] != "" {
		t.Errorf("%s", r.raw)
	}
	if r = a.do("POST", "/alert-channels/choices", in).want(t, 200); len(r.body["types"].([]any)) != 1 || len(r.body["states"].([]any)) != 3 {
		t.Errorf("%s", r.raw)
	}
	bare["secret"] = "made-up-wrong-token"
	if r = a.do("POST", "/alert-channels/choices", bare).want(t, 200); r.body["error"] != "auth" || strings.Contains(string(r.raw), "wrong-token") {
		t.Errorf("%s", r.raw)
	}
	if r = a.do("POST", "/alert-channels/test", in).want(t, 200); r.body["state"] != "sent" || r.body["ticket_key"] != "OPS-1" || r.body["ticket_url"] != j.URL+"/browse/OPS-1" {
		t.Errorf("%s", r.raw)
	}

	d := a.do("POST", "/devices", map[string]any{"name": "cn01", "kind": "server"}).want(t, 201)
	issue := func(subject string, began, ended time.Duration) {
		if err := e.st.Write(context.Background(), func(tx *sql.Tx) error {
			var over any
			if ended > 0 {
				over = time.Now().Add(-ended).UnixMilli()
			}
			_, err := tx.Exec("INSERT INTO issues (device_id, code, subject, level, detail, opened_at, closed_at) VALUES (?, 'psu', ?, 'critical', '', ?, ?)", d.body["id"], subject, time.Now().Add(-began).UnixMilli(), over)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	// Four times the same one in a day, once more days before, and another one that is still there.
	issue("PSU 1", 100*time.Hour, 99*time.Hour)
	for n := range 4 {
		issue("PSU 1", time.Duration(20-n)*time.Hour, time.Duration(20-n)*time.Hour-30*time.Minute)
	}
	issue("PSU 2", time.Hour, 0)
	delete(in, "secret")
	if r = a.do("POST", "/alert-channels/preview", in).want(t, 200); r.body["total"] != 6.0 || r.body["messages"] != 3.0 || r.body["open"] != 1.0 {
		t.Errorf("%s", r.raw)
	}
	p := r.body["preview"].(map[string]any)
	if fields := p["payload"].(map[string]any)["fields"].(map[string]any); fields["summary"] != "Critical: cn01 Power supply fault, PSU 2" || fields["priority"].(map[string]any)["name"] != "Highest" || p["ack"] != "" {
		t.Errorf("%s", r.raw)
	}
}

// A work order gets a ticket by a press, or has the one whose key or address is typed, and any other address stays a
// link.
func TestWorkOrderTickets(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	e.alerting(true)
	j := alertstest.NewJira(t, true)
	channel := a.do("POST", "/alert-channels", jiraChannel(j)).want(t, 201).body["id"]
	o := e.user(a, "op", "operator")
	look := e.user(a, "look", "viewer")
	w := o.do("POST", "/work-orders", map[string]any{"title": "Swap a disk", "notes": "Slot 3"}).want(t, 201)
	path := fmt.Sprintf("/work-orders/%v", w.body["id"])
	look.do("POST", path+"/ticket", map[string]any{"channel_id": channel}).want(t, 403)
	o.do("POST", path+"/ticket", map[string]any{"channel_id": 99}).want(t, 422, "invalid")
	got := o.do("POST", path+"/ticket", map[string]any{"channel_id": channel}).want(t, 200)
	if tk := got.body["ticket"].(map[string]any); tk["key"] != "OPS-1" || tk["state"] != "To Do" || tk["channel"] != "tickets" || tk["created_by"] != "op" || got.body["ticket_url"] != j.URL+"/browse/OPS-1" {
		t.Fatalf("%s", got.raw)
	}
	o.do("POST", path+"/ticket", map[string]any{"channel_id": channel}).want(t, 409, "has_ticket")
	if n := len(j.Issues()); n != 1 {
		t.Fatalf("%d tickets", n)
	}
	if r := look.do("GET", "/work-orders", nil).want(t, 200); !strings.Contains(string(r.raw), `"key":"OPS-1"`) {
		t.Errorf("%s", r.raw)
	}
	if r := a.do("GET", "/audit?entity=work_order", nil).want(t, 200); !strings.Contains(string(r.raw), "Swap a disk: OPS-1") {
		t.Errorf("%s", r.raw)
	}

	// By its key, in small letters. Its state comes as soon as it was read.
	two := o.do("POST", "/work-orders", map[string]any{"title": "Second", "ticket_url": "ops-1"}).want(t, 201)
	if two.body["ticket_url"] != j.URL+"/browse/OPS-1" || two.body["ticket"].(map[string]any)["state"] != "To Do" {
		t.Errorf("%s", two.raw)
	}
	path = fmt.Sprintf("/work-orders/%v", two.body["id"])
	change := map[string]any{"title": "Second", "ticket_url": "https://tickets.example.net/browse/OPS-1"}
	if r := o.do("PUT", path, change, "If-Match", `"1"`).want(t, 200); r.body["ticket"] != nil || r.body["ticket_url"] != change["ticket_url"] {
		t.Errorf("%s", r.raw)
	}
	change["ticket_url"] = "OPS"
	if r := o.do("PUT", path, change, "If-Match", `"2"`).want(t, 422, "invalid"); !strings.Contains(string(r.raw), "No alert channel") {
		t.Errorf("%s", r.raw)
	}

	// Refused, whoever is no admin hears why in one word, and an admin in the service's.
	j.Without = []string{"summary"}
	three := o.do("POST", "/work-orders", map[string]any{"title": "Third"}).want(t, 201)
	path = fmt.Sprintf("/work-orders/%v/ticket", three.body["id"])
	if r := o.do("POST", path, map[string]any{"channel_id": channel}).want(t, 502, "ticket_refused"); strings.Contains(string(r.raw), "appropriate screen") {
		t.Errorf("%s", r.raw)
	}
	if r := a.do("POST", path, map[string]any{"channel_id": channel}).want(t, 502, "ticket_refused"); !strings.Contains(string(r.raw), "appropriate screen") {
		t.Errorf("%s", r.raw)
	}
	// The ticket stays named when its channel is gone, and nothing is read of it any more.
	a.do("DELETE", fmt.Sprintf("/alert-channels/%v", channel), nil, "If-Match", `"1"`).want(t, 204)
	if r := o.do("GET", "/work-orders/1", nil).want(t, 200); r.body["ticket"].(map[string]any)["channel_id"] != nil || r.body["ticket"].(map[string]any)["key"] != "OPS-1" {
		t.Errorf("%s", r.raw)
	}
}

// The example has a channel of each kind, with what each was told and the tickets that were opened, and nothing left
// this server for any of it.
func TestExampleAlerts(t *testing.T) {
	e := newEnv(t)
	world, err := example.New(examples.Example, e.st.MadeByExample)
	if err != nil {
		t.Fatal(err)
	}
	world.Know(e.st)
	e.srv.cfg.Example, e.srv.cfg.Machines = examples.Example, world
	e.srv.clusters = clusters.New(clusters.Options{Store: e.st, Vault: e.srv.vault, Log: slog.New(slog.DiscardHandler), Standin: world})
	e.srv.alerts = alerts.New(alerts.Options{Store: e.st, Vault: e.srv.vault, Settings: e.srv.settings, Log: slog.New(slog.DiscardHandler), Sender: &alerts.Sender{}, Standin: byExample{e.st.MadeChannelByExample}})
	a := e.client()
	r := a.do("POST", "/setup/admin", map[string]any{"code": testCode, "username": "admin", "password": "correct horse battery"}).want(t, 200)
	a.csrf = r.body["csrf"].(string)
	a.do("POST", "/setup/finish", map[string]any{"start": "example"}).want(t, 200)
	list := a.do("GET", "/alert-channels", nil).want(t, 200)
	kinds := map[string]bool{}
	for _, v := range list.body["items"].([]any) {
		c := v.(map[string]any)
		kinds[c["kind"].(string)] = true
		if c["last_error"] != "" || c["read_error"] != "" || c["waiting"] != 0.0 {
			t.Errorf("%v", c)
		}
		if p := a.do("POST", fmt.Sprintf("/alert-channels/%v/test", c["id"]), nil).want(t, 200); p.body["state"] != "sent" {
			t.Errorf("%s: %s", c["name"], p.raw)
		}
	}
	if len(kinds) != len(model.AlertKinds) {
		t.Errorf("%v", kinds)
	}
	var issues struct{ Items []model.Issue }
	if err := json.Unmarshal(a.do("GET", "/issues?limit=1000", nil).want(t, 200).raw, &issues); err != nil {
		t.Fatal(err)
	}
	with, phases := 0, map[string]bool{}
	for _, i := range issues.Items {
		for _, k := range i.Tickets {
			with++
			phases[k.Phase] = true
			if k.Key == "" || k.State == "" || !strings.Contains(k.URL, ".example.com/") {
				t.Errorf("%+v", k)
			}
		}
	}
	if with < 5 || !phases["doing"] {
		t.Errorf("%d issues with a ticket, %v", with, phases)
	}
	var sends struct{ Items []model.AlertSend }
	if err := json.Unmarshal(a.do("GET", "/alert-sends?limit=1000", nil).want(t, 200).raw, &sends); err != nil {
		t.Fatal(err)
	}
	old := 0
	for _, s := range sends.Items {
		if s.State != "sent" {
			t.Errorf("%+v", s)
		}
		if s.DoneAt != nil && time.Since(s.DoneAt.Time()) > time.Hour {
			old++
		}
	}
	if len(sends.Items) < 20 || old < 10 {
		t.Errorf("%d messages, %d of them an hour ago or longer", len(sends.Items), old)
	}
	if w := a.do("GET", "/work-orders", nil).want(t, 200); !strings.Contains(string(w.raw), `"key":"OPS-142"`) || !strings.Contains(string(w.raw), `"state":"Done"`) {
		t.Errorf("%s", w.raw)
	}
	if r := a.do("POST", "/example/remove", nil).want(t, 200); r.body["applied"] != true {
		t.Fatalf("%s", r.raw)
	}
	var left int
	if err := e.st.Read().QueryRowContext(context.Background(), "SELECT (SELECT count(*) FROM tickets) + (SELECT count(*) FROM alert_channels)").Scan(&left); err != nil || left != 0 {
		t.Errorf("%d tickets and channels stayed, %v", left, err)
	}
}

// byExample stands in for the channels that the example made.
type byExample struct {
	made func(ctx context.Context, id int64) bool
}

func (b byExample) AnswersFor(ctx context.Context, c *model.AlertChannel) bool {
	return b.made(ctx, c.ID)
}

// A channel that goes to another Jira lets go of the tickets of the first, which the pages go on showing as they were.
func TestAChannelThatGoesToAnotherServer(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	e.alerting(false)
	one, two := alertstest.NewJira(t, true), alertstest.NewJira(t, true)
	c := a.do("POST", "/alert-channels", jiraChannel(one)).want(t, 201)
	w := a.do("POST", "/work-orders", map[string]any{"title": "one", "kind": "other", "state": "planned", "ticket_url": "OPS-1"}).want(t, 201)
	path := fmt.Sprintf("/alert-channels/%v", c.body["id"])
	order := func(id any) map[string]any {
		tk, _ := a.do("GET", fmt.Sprintf("/work-orders/%v", id), nil).want(t, 200).body["ticket"].(map[string]any)
		return tk
	}
	// Its name alone changes nothing of that.
	in := jiraChannel(one)
	in["name"] = "renamed"
	r := a.do("PUT", path, in, "If-Match", c.header.Get("ETag")).want(t, 200)
	if tk := order(w.body["id"]); tk["channel_id"] != c.body["id"] {
		t.Fatalf("%v", tk)
	}
	a.do("PUT", path, jiraChannel(two), "If-Match", r.header.Get("ETag")).want(t, 200)
	if tk := order(w.body["id"]); tk["channel_id"] != nil || tk["key"] != "OPS-1" || tk["url"] != one.URL+"/browse/OPS-1" {
		t.Errorf("%v", tk)
	}
	// The same key is another ticket in the second one.
	n := a.do("POST", "/work-orders", map[string]any{"title": "two", "kind": "other", "state": "planned", "ticket_url": "OPS-1"}).want(t, 201)
	if tk := order(n.body["id"]); tk["channel_id"] != c.body["id"] || tk["url"] != two.URL+"/browse/OPS-1" {
		t.Errorf("%v", tk)
	}
}

// Whom a channel reaches is for admins: an operator reads what it tells of.
func TestOperatorsDoNotReadWhoGetsTickets(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	a.do("POST", "/alert-channels", map[string]any{"name": "t", "kind": "servicenow", "enabled": true, "tell_ended": true, "server": "https://desk.example.com", "account": "dcimsum", "secret": "made-up-secret",
		"ticket": map[string]any{"assignee": "5137153cc611227c000bbd1bd8cd2005", "assignee_name": "Kim Person", "group": "d625dccec0a8016700a222a0f7900d06", "group_name": "Night Crew", "fields": map[string]any{"location": "Cellar"}}}).want(t, 201)
	a.do("POST", "/alert-channels", map[string]any{"name": "g", "kind": "telegram", "enabled": true, "tell_ended": true, "target": "-100123", "target_name": "Crew chat", "secret": "123456789:made-up-secret-of-the-bot"}).want(t, 201)
	mine := string(a.do("GET", "/alert-channels", nil).want(t, 200).raw)
	theirs := string(e.user(a, "o", "operator").do("GET", "/alert-channels", nil).want(t, 200).raw)
	for _, s := range []string{"Kim Person", "Night Crew", "5137153c", "d625dcce", "Cellar", "desk.example.com", "Crew chat", "-100123"} {
		if !strings.Contains(mine, s) {
			t.Errorf("an admin does not read %s", s)
		}
		if strings.Contains(theirs, s) {
			t.Errorf("an operator reads %s", s)
		}
	}
}

// A ticket that was moved to another project over there is linked by its old address a second time.
func TestATicketByItsOldAddress(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	e.alerting(false)
	j := alertstest.NewJira(t, true)
	a.do("POST", "/alert-channels", jiraChannel(j)).want(t, 201)
	w := map[string]any{"title": "one", "kind": "other", "state": "planned", "ticket_url": j.URL + "/browse/OPS-7"}
	first := a.do("POST", "/work-orders", w).want(t, 201)
	id := first.body["ticket"].(map[string]any)["id"]
	if err := e.st.Write(t.Context(), func(tx *sql.Tx) error {
		return e.st.SaveTicket(t.Context(), tx, int64(id.(float64)), &store.TicketNow{RemoteID: "10007", Key: "NET-3", URL: j.URL + "/browse/NET-3", State: "To Do", StateID: "1", Phase: "new", Read: true}, model.Now())
	}); err != nil {
		t.Fatal(err)
	}
	w["title"] = "two"
	if tk := a.do("POST", "/work-orders", w).want(t, 201).body["ticket"].(map[string]any); tk["id"] != id || tk["key"] != "NET-3" {
		t.Errorf("%v", tk)
	}
}
