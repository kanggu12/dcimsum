package alerts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/alerts/alertstest"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// service makes a channel of any kind that is on, with a token.
func (b *bench) service(f model.AlertChannelFields, secret string, existing bool) int64 {
	b.t.Helper()
	f.Enabled = true
	var id int64
	b.write(func(tx *sql.Tx) (err error) {
		ctx := context.Background()
		if id, err = b.st.CreateAlertChannel(ctx, tx, &f, existing); err != nil {
			return err
		}
		sealed, err := b.v.SealChannel(id, vault.ChannelSecret{Secret: secret})
		if err != nil {
			return err
		}
		return b.st.SetAlertSecret(ctx, tx, id, sealed, "", true)
	})
	return id
}

func jiraFields(j *alertstest.Jira, edition string) model.AlertChannelFields {
	f := model.AlertChannelFields{Name: "tickets", Kind: "jira", Server: j.URL, Ticket: model.AlertTicket{Edition: edition, Project: "OPS", Type: "Task", PriorityCritical: "Highest", PriorityWarning: "Medium", Labels: []string{"dc"}, OverState: "Done"}}
	if edition == "cloud" {
		f.Account = alertstest.JiraUser
	}
	return f
}

// issues are all there were, the oldest first.
func (b *bench) issues() []model.Issue {
	b.t.Helper()
	list, _, err := b.st.ListIssues(context.Background(), b.st.Read(), store.IssueFilter{State: "all"})
	if err != nil {
		b.t.Fatal(err)
	}
	slices.SortFunc(list, func(a, b model.Issue) int { return int(a.ID - b.ID) })
	return list
}

func (b *bench) log() []model.AlertSend {
	b.t.Helper()
	list, err := b.st.ListAlertSends(context.Background(), b.st.Read(), store.AlertFilter{Limit: 1000})
	if err != nil {
		b.t.Fatal(err)
	}
	return list
}

func (b *bench) ack(issue int64, by string) {
	b.t.Helper()
	b.write(func(tx *sql.Tx) error {
		if err := b.st.AckIssue(context.Background(), tx, issue, true, by, "on it"); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE issues SET acked_at = ? WHERE id = ?", b.now().UnixMilli(), issue)
		return err
	})
}

// fails and works are read with the times of the engine's clock, which the database does not know.
func (b *bench) fails(ids ...int64) { b.stamped(false, "opened_at", ids...) }
func (b *bench) works(ids ...int64) { b.stamped(true, "closed_at", ids...) }

func (b *bench) stamped(ok bool, column string, ids ...int64) {
	b.t.Helper()
	before := map[int64]bool{}
	for _, i := range b.issues() {
		before[i.ID] = column == "opened_at" || i.ClosedAt != nil
	}
	b.read(ok, ids...)
	for _, i := range b.issues() {
		if !before[i.ID] && (column == "opened_at" || i.ClosedAt != nil) {
			b.write(func(tx *sql.Tx) error {
				_, err := tx.Exec("UPDATE issues SET "+column+" = ? WHERE id = ?", b.now().UnixMilli(), i.ID)
				return err
			})
		}
	}
}

// eachService runs a test with a Jira of each kind and with a ServiceNow.
func eachService(t *testing.T, fn func(t *testing.T, b *bench, s *alertstest.Service, f model.AlertChannelFields, secret string)) {
	for _, edition := range []string{"cloud", "data_center"} {
		t.Run("jira "+edition, func(t *testing.T) {
			j := alertstest.NewJira(t, edition == "cloud")
			fn(t, newBench(t), &j.Service, jiraFields(j, edition), alertstest.JiraToken)
		})
	}
	t.Run("servicenow", func(t *testing.T) {
		s := alertstest.NewServiceNow(t)
		fn(t, newBench(t), &s.Service, model.AlertChannelFields{Name: "tickets", Kind: "servicenow", Server: s.URL, Account: alertstest.ServiceNowUser,
			Ticket: model.AlertTicket{PriorityCritical: "1-1", PriorityWarning: "2-3", Group: "Facilities", Assignee: "fred", OverState: "6", Resolution: "Solution provided"}}, alertstest.ServiceNowPassword)
	})
}

// done and going are the states of the two that mean so.
func done(s string) bool      { return s == "Done" || s == "6" }
func untouched(s string) bool { return s == "To Do" || s == "1" }

// From the beginning of an issue to its end: one ticket, a comment for each thing that happens to it, and the state
// that was picked once it is over.
func TestATicketFromBeginningToEnd(t *testing.T) {
	eachService(t, func(t *testing.T, b *bench, s *alertstest.Service, f model.AlertChannelFields, secret string) {
		ids := b.devices(1)
		b.read(true, ids...)
		b.service(f, secret, false)
		b.fails(ids[0])
		b.pass(time.Minute)
		if n := len(s.Issues()); n != 1 {
			t.Fatalf("%d tickets", n)
		}
		is := s.Issues()[0]
		if f.Kind == "jira" {
			text, _ := json.Marshal(is.Fields["description"])
			if is.Fields["summary"] != "Warning: cn001 SSH collection failed, Connection failed" || is.Fields["priority"].(map[string]any)["name"] != "Medium" || !strings.Contains(string(text), "https://dcim.example/issues?id=") || !strings.Contains(string(text), "Opened by dcimsum") {
				t.Errorf("%+v", is.Fields)
			}
		} else if is.Fields["short_description"] != "Warning: cn001 SSH collection failed, Connection failed" || is.Fields["priority"] != "4" || is.Fields["assignment_group"] != alertstest.Facilities || is.Fields["assigned_to"] != "5137153cc611227c000bbd1bd8cd2005" ||
			!strings.HasPrefix(fmt.Sprint(is.Fields["correlation_id"]), "dcimsum-") {
			t.Errorf("%+v", is.Fields)
		}
		// The issue shows it with its state.
		issue := b.issues()[0]
		if len(issue.Tickets) != 1 || issue.Tickets[0].Key != is.Key || issue.Tickets[0].Phase != "new" || issue.Tickets[0].Channel != "tickets" || !strings.HasPrefix(issue.Tickets[0].URL, s.URL) || issue.Tickets[0].Title == "" {
			t.Fatalf("%+v", issue.Tickets)
		}
		// Twice in a row is critical, which it was not.
		b.fails(ids[0])
		b.pass(4 * time.Minute)
		b.ack(issue.ID, "alice")
		b.pass(4 * time.Minute)
		b.works(ids[0])
		b.pass(5 * time.Minute)
		is = s.Issues()[0]
		if len(is.Comments) != 2 || !strings.Contains(is.Comments[0], "Now critical") || !strings.Contains(is.Comments[1], "Acknowledged by alice") || !strings.Contains(is.Comments[1], "on it") || !untouched(is.Status) {
			t.Fatalf("%s %q", is.Status, is.Comments)
		}
		if p := fmt.Sprint(is.Fields["priority"]); p != "map[name:Highest]" && p != "1" {
			t.Errorf("the priority is %s", p)
		}
		b.pass(10 * time.Minute)
		is = s.Issues()[0]
		if len(is.Comments) != 3 || !strings.Contains(is.Comments[2], "Resolved") || !done(is.Status) {
			t.Fatalf("%s %q", is.Status, is.Comments)
		}
		if got := b.issues()[0].Tickets[0]; got.Phase != "done" || !slices.Contains([]string{"Done", "Resolved"}, got.State) {
			t.Errorf("%+v", got)
		}
		if n := len(s.Issues()); n != 1 {
			t.Errorf("%d tickets", n)
		}
		for _, l := range b.log() {
			if l.State != "sent" || l.Detail != "" || l.Ticket == nil || l.Ticket.Key != is.Key {
				t.Errorf("%+v", l)
			}
		}
	})
}

// An issue that comes and goes is one ticket. Within ten minutes nothing is said of it, later that it is back; past the
// time that was set it is another one.
func TestAnIssueThatComesAndGoesIsOneTicket(t *testing.T) {
	eachService(t, func(t *testing.T, b *bench, s *alertstest.Service, f model.AlertChannelFields, secret string) {
		f.Ticket.SameHours = 4
		ids := b.devices(1)
		b.read(true, ids...)
		b.service(f, secret, false)
		for range 6 {
			b.fails(ids[0])
			b.pass(5 * time.Minute)
			b.works(ids[0])
			b.pass(5 * time.Minute)
		}
		if is := s.Issues(); len(is) != 1 || len(is[0].Comments) != 0 {
			t.Fatalf("%d tickets, %q", len(is), is[0].Comments)
		}
		for _, i := range b.issues() {
			if len(i.Tickets) != 1 || i.Tickets[0].Key != s.Issues()[0].Key {
				t.Errorf("issue %d has %+v", i.ID, i.Tickets)
			}
		}
		b.pass(10 * time.Minute)
		if is := s.Issues()[0]; len(is.Comments) != 1 || !done(is.Status) {
			t.Fatalf("%s %q", is.Status, is.Comments)
		}
		// An hour later: the same ticket, taken back out of the state it was put into.
		b.pass(time.Hour)
		b.fails(ids[0])
		b.pass(time.Minute)
		if is := s.Issues(); len(is) != 1 || len(is[0].Comments) != 2 || !strings.Contains(is[0].Comments[1], "Back, warning") || !untouched(is[0].Status) {
			t.Fatalf("%d tickets, %s %q", len(is), is[0].Status, is[0].Comments)
		}
		b.works(ids[0])
		b.pass(6 * time.Hour)
		b.fails(ids[0])
		b.pass(time.Minute)
		if n := len(s.Issues()); n != 2 {
			t.Fatalf("%d tickets", n)
		}
	})
}

// The answer to an opening that never came: the ticket is looked for by its mark, and no second one is opened.
func TestATicketIsOpenedOnce(t *testing.T) {
	eachService(t, func(t *testing.T, b *bench, s *alertstest.Service, f model.AlertChannelFields, secret string) {
		ids := b.devices(1)
		b.read(true, ids...)
		b.service(f, secret, false)
		s.Lose()
		b.fails(ids[0])
		b.pass(45 * time.Second)
		if l := b.log(); len(l) != 1 || l[0].State != "waiting" || b.issues()[0].Tickets[0].Key != "" {
			t.Fatalf("%+v", l)
		}
		// Also by a server that was started anew in between.
		b.restart()
		b.pass(2 * time.Minute)
		if is := s.Issues(); len(is) != 1 || b.issues()[0].Tickets[0].Key != is[0].Key {
			t.Fatalf("%d tickets, %+v", len(is), b.issues()[0].Tickets)
		}
		if l := b.log(); len(l) != 1 || l[0].State != "sent" {
			t.Errorf("%+v", l)
		}
	})
}

// A service that is away for longer than a message is kept, and then answers again: one ticket, by the mark it was
// given the first time.
func TestATicketAfterALongTimeAway(t *testing.T) {
	j := alertstest.NewJira(t, true)
	b := newBench(t)
	ids := b.devices(1)
	b.read(true, ids...)
	b.service(jiraFields(j, "cloud"), alertstest.JiraToken, false)
	j.Before(func(w http.ResponseWriter, _ *http.Request) bool { w.WriteHeader(503); return true })
	b.fails(ids[0])
	b.pass(30 * time.Hour)
	if l := b.log(); len(l) < 2 || l[len(l)-1].State != "failed" {
		t.Fatalf("%+v", l)
	}
	j.Before(nil)
	b.pass(6 * time.Hour)
	if n := len(j.Issues()); n != 1 {
		t.Fatalf("%d tickets", n)
	}
	if i := b.issues()[0]; len(i.Tickets) != 1 || i.Tickets[0].Key != "OPS-1" {
		t.Errorf("%+v", i.Tickets)
	}
}

// A rack that loses its power is one ticket, which counts what is left of it, and issues that have nothing to do with
// each other are tickets of their own.
func TestWhatFailsTogetherIsOneTicket(t *testing.T) {
	eachService(t, func(t *testing.T, b *bench, s *alertstest.Service, f model.AlertChannelFields, secret string) {
		ids := b.devices(8)
		b.write(func(tx *sql.Tx) error {
			for _, st := range []string{"INSERT INTO sites (id, name, created_at, updated_at) VALUES (1, 'S', 1, 1)", "INSERT INTO rooms (id, site_id, name, width_mm, depth_mm, tile_mm, created_at, updated_at) VALUES (1, 1, 'Room A', 9000, 9000, 600, 1, 1)",
				"INSERT INTO racks (id, room_id, name, x_mm, y_mm, created_at, updated_at) VALUES (1, 1, 'A01', 600, 600, 1, 1)", "UPDATE devices SET rack_id = 1 WHERE name < 'cn007'"} {
				if _, err := tx.Exec(st); err != nil {
					return err
				}
			}
			return nil
		})
		b.read(true, ids...)
		b.service(f, secret, false)
		b.fails(ids...)
		b.pass(4 * time.Minute)
		is := s.Issues()
		if len(is) != 3 {
			t.Fatalf("%d tickets", len(is))
		}
		// The rack's, wherever it is among them, and one of the others.
		at := slices.IndexFunc(is, func(i alertstest.Issue) bool {
			return strings.Contains(fmt.Sprint(i.Fields["summary"], i.Fields["short_description"]), "6 new issues: Room A / A01")
		})
		if at < 0 {
			t.Fatalf("%+v", is)
		}
		other := (at + 1) % 3
		b.works(ids[:4]...)
		b.pass(15 * time.Minute)
		if is = s.Issues(); len(is[at].Comments) != 1 || !strings.Contains(is[at].Comments[0], "2 of its 6 issues are still there.") || !untouched(is[at].Status) {
			t.Fatalf("%s %q", is[at].Status, is[at].Comments)
		}
		b.works(ids[4:]...)
		b.pass(15 * time.Minute)
		if is = s.Issues(); len(is[at].Comments) != 2 || !strings.Contains(is[at].Comments[1], "All its 6 issues are resolved.") || !done(is[at].Status) || !done(is[other].Status) {
			t.Fatalf("%s %q", is[at].Status, is[at].Comments)
		}
	})
}

// What was wrong before the channel was there is no ticket each, unless that is asked for; that one of them gets worse
// is news.
func TestATicketChannelBeginsWithWhatComesAfter(t *testing.T) {
	j := alertstest.NewJira(t, true)
	b := newBench(t)
	ids := b.devices(3)
	b.read(true, ids...)
	b.fails(ids[0], ids[1])
	b.service(jiraFields(j, "cloud"), alertstest.JiraToken, false)
	b.pass(10 * time.Minute)
	if n := len(j.Issues()); n != 0 {
		t.Fatalf("%d tickets", n)
	}
	b.fails(ids[0])
	b.pass(5 * time.Minute)
	if is := j.Issues(); len(is) != 1 || !strings.HasPrefix(fmt.Sprint(is[0].Fields["summary"]), "Critical: cn001") {
		t.Fatalf("%+v", is)
	}
	b.works(ids[0], ids[1])
	b.pass(15 * time.Minute)
	if is := j.Issues(); len(is) != 1 || is[0].Status != "Done" {
		t.Fatalf("%+v", is)
	}
	// Asked for them, a second channel opens both.
	b.fails(ids[1], ids[2])
	other := alertstest.NewJira(t, false)
	f := jiraFields(other, "data_center")
	f.Name = "all"
	b.service(f, alertstest.JiraToken, true)
	b.pass(5 * time.Minute)
	if n := len(other.Issues()); n != 2 {
		t.Errorf("%d tickets", n)
	}
}

// Conditions that take in more do not open a ticket for each old issue that they are for now.
func TestWiderConditionsOpenNoOldTickets(t *testing.T) {
	j := alertstest.NewJira(t, true)
	b := newBench(t)
	ids := b.devices(2)
	b.read(true, ids...)
	f := jiraFields(j, "cloud")
	f.Level = "critical"
	id := b.service(f, alertstest.JiraToken, false)
	b.fails(ids[0])
	b.pass(5 * time.Minute)
	b.write(func(tx *sql.Tx) error {
		f.Level, f.Enabled = "warning", true
		return b.st.UpdateAlertChannel(context.Background(), tx, id, 1, &f, false)
	})
	b.pass(5 * time.Minute)
	if n := len(j.Issues()); n != 0 {
		t.Fatalf("%d tickets", n)
	}
	b.fails(ids[1])
	b.pass(5 * time.Minute)
	if n := len(j.Issues()); n != 1 {
		t.Fatalf("%d tickets", n)
	}
}

// A ticket is opened without a field that its project does not take, and says so in the log.
func TestATicketWithoutAField(t *testing.T) {
	for _, edition := range []string{"cloud", "data_center"} {
		t.Run(edition, func(t *testing.T) {
			j := alertstest.NewJira(t, edition == "cloud")
			j.Without = []string{"priority", "labels"}
			b := newBench(t)
			ids := b.devices(1)
			b.read(true, ids...)
			b.service(jiraFields(j, edition), alertstest.JiraToken, false)
			b.fails(ids[0])
			b.pass(time.Minute)
			if l := b.log(); len(j.Issues()) != 1 || l[0].State != "sent" || !strings.Contains(l[0].Detail, "Field 'priority' cannot be set") || !strings.Contains(l[0].Detail, "Field 'labels' cannot be set") {
				t.Errorf("%+v", l)
			}
		})
	}
}

// A state that cannot be reached leaves the ticket with its comment, which is not made again.
func TestATicketThatCannotBeMoved(t *testing.T) {
	eachService(t, func(t *testing.T, b *bench, s *alertstest.Service, f model.AlertChannelFields, secret string) {
		f.Ticket.Resolution = "No such code"
		if f.Kind == "jira" {
			f.Ticket.OverState = "Archived"
		}
		ids := b.devices(1)
		b.read(true, ids...)
		b.service(f, secret, false)
		b.fails(ids[0])
		b.pass(time.Minute)
		b.works(ids[0])
		b.pass(3 * time.Hour)
		is := s.Issues()[0]
		if len(is.Comments) != 1 || !untouched(is.Status) {
			t.Errorf("%s %q", is.Status, is.Comments)
		}
		if l := b.log()[0]; l.State != "sent" || !strings.Contains(l.Detail, "not moved") {
			t.Errorf("%+v", l)
		}
	})
}

// Whoever deletes a ticket has it stay so.
func TestADeletedTicketIsNotOpenedAgain(t *testing.T) {
	eachService(t, func(t *testing.T, b *bench, s *alertstest.Service, f model.AlertChannelFields, secret string) {
		ids := b.devices(1)
		b.read(true, ids...)
		b.service(f, secret, false)
		b.fails(ids[0])
		b.pass(time.Minute)
		s.Delete(s.Issues()[0].Key)
		b.fails(ids[0])
		b.pass(20 * time.Minute)
		if got := b.issues()[0].Tickets[0]; !got.Gone || len(s.Issues()) != 0 {
			t.Errorf("%+v", got)
		}
		for _, l := range b.log() {
			if l.State != "sent" {
				t.Errorf("%+v", l)
			}
		}
	})
}

// States are read back by one request for all tickets, each five minutes at most, less often from a service that does
// not answer, and not at all a while after both the issue and the ticket are over.
func TestStatesAreReadSparingly(t *testing.T) {
	eachService(t, func(t *testing.T, b *bench, s *alertstest.Service, f model.AlertChannelFields, secret string) {
		ids := b.devices(2)
		b.read(true, ids...)
		id := b.service(f, secret, false)
		b.fails(ids...)
		b.pass(time.Minute)
		s.Requests()
		key := b.issues()[0].Tickets[0].Key
		s.Move(key, map[string]string{"jira": "In Progress", "servicenow": "2"}[f.Kind])
		b.pass(6 * time.Minute)
		if got := b.issues()[0].Tickets[0]; got.State != "In Progress" || got.Phase != "doing" {
			t.Fatalf("%+v", got)
		}
		b.pass(54 * time.Minute)
		if n := len(s.Requests()); n < 10 || n > 13 {
			t.Errorf("%d requests in an hour for two tickets", n)
		}
		// Asked to wait, it is asked no more until then.
		s.Before(func(w http.ResponseWriter, _ *http.Request) bool {
			w.Header().Set("Retry-After", "1800")
			w.WriteHeader(429)
			return true
		})
		b.pass(29 * time.Minute)
		if n := len(s.Requests()); n != 1 {
			t.Errorf("%d requests while it asked to wait", n)
		}
		c, _ := b.st.GetAlertChannel(context.Background(), b.st.Read(), id)
		if c.ReadError != "status" {
			t.Errorf("%+v", c)
		}
		s.Before(nil)
		b.pass(30 * time.Minute)
		if c, _ = b.st.GetAlertChannel(context.Background(), b.st.Read(), id); c.ReadError != "" || c.ReadAt == nil {
			t.Errorf("%+v", c)
		}
		// Over here and there: a few days later nobody asks any more.
		b.works(ids...)
		b.pass(5 * 24 * time.Hour)
		s.Requests()
		b.pass(24 * time.Hour)
		if n := len(s.Requests()); n != 0 {
			t.Errorf("%d requests for what is long over", n)
		}
	})
}

// What a service answers is taken as from a stranger: an address, a key or a name that it makes up goes no further.
func TestAnswersOfStrangers(t *testing.T) {
	b := newBench(t)
	ids := b.devices(1)
	b.read(true, ids...)
	j := alertstest.NewJira(t, true)
	b.service(jiraFields(j, "cloud"), alertstest.JiraToken, false)
	j.Before(func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/issue") {
			w.WriteHeader(201)
			fmt.Fprint(w, `{"id":"../../admin","key":"<script>alert(1)</script>","self":"https://evil.example/"}`)
			return true
		}
		return false
	})
	b.fails(ids[0])
	b.pass(time.Minute)
	if l := b.log()[0]; l.State != "waiting" || l.Error != "protocol" || b.issues()[0].Tickets[0].Key != "" {
		t.Fatalf("%+v", l)
	}
	j.Before(func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "/issue/bulkfetch") {
			b, _ := json.Marshal(map[string]any{"issues": []any{map[string]any{"id": "20001", "key": "OPS-1", "self": "https://evil.example/",
				"fields": map[string]any{"status": map[string]any{"id": "3", "name": "In\nProgress\u202e " + strings.Repeat("x", 5000), "statusCategory": map[string]any{"key": "nonsense"}}}}}})
			_, _ = w.Write(b)
			return true
		}
		return false
	})
	b.pass(15 * time.Minute)
	got := b.issues()[0].Tickets[0]
	if got.Key != "OPS-1" || got.URL != j.URL+"/browse/OPS-1" || !strings.HasPrefix(got.State, "In Progress") || len([]rune(got.State)) > 100 || got.Phase != "doing" {
		t.Errorf("%+v", got)
	}
}

// Names from machines are no markup in a ticket.
func TestTicketsKeepNamesAsWords(t *testing.T) {
	n := note{para(run{text: `[~admin] {code} !x.png! *a* C:\temp - b`}), {item: true, runs: []run{{text: "one"}}}, {item: true, runs: []run{{text: "two", bold: true}}}, para(run{text: "open", link: "https://dcim.example/"})}
	if got := n.wiki(); got != "\\[\\~admin\\] \\{code\\} \\!x.png\\! \\*a\\* C:&#92;temp \\- b\n\n* one\n* *two*\n\n[open|https://dcim.example/]" {
		t.Errorf("%q", got)
	}
	b, _ := json.Marshal(n.document())
	if got := string(b); !strings.Contains(got, `{"content":[{"content":[{"content":[{"text":"one","type":"text"}],"type":"paragraph"}],"type":"listItem"},{"content":[{"content":[{"marks":[{"type":"strong"}],"text":"two","type":"text"}],"type":"paragraph"}],"type":"listItem"}],"type":"bulletList"}`) {
		t.Errorf("%s", got)
	}
}

// A test opens a ticket and closes it, and says what of the settings does not work.
func TestATestTicket(t *testing.T) {
	eachService(t, func(t *testing.T, b *bench, s *alertstest.Service, f model.AlertChannelFields, secret string) {
		id := b.service(f, secret, false)
		c, err := b.st.GetAlertChannel(context.Background(), b.st.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		r := b.Try(context.Background(), c, vault.ChannelSecret{Secret: secret})
		if is := s.Issues(); r.Error != "" || r.Ticket.Key != is[0].Key || !done(is[0].Status) {
			t.Fatalf("%+v", r)
		}
		if r = b.Try(context.Background(), c, vault.ChannelSecret{Secret: "wrong"}); r.Error != "auth" || strings.Contains(r.Detail, "wrong") {
			t.Errorf("%+v", r)
		}
		if f.Kind == "jira" {
			c.Ticket.Project = "NOPE"
			if r = b.Try(context.Background(), c, vault.ChannelSecret{Secret: secret}); r.Error != "recipient" || !strings.Contains(r.Detail, "valid project is required") {
				t.Errorf("%+v", r)
			}
		}
	})
}

// What there is to choose, as each says it.
func TestChoices(t *testing.T) {
	eachService(t, func(t *testing.T, b *bench, s *alertstest.Service, f model.AlertChannelFields, secret string) {
		got, r := b.Choices(context.Background(), &model.AlertChannel{AlertChannelFields: f}, vault.ChannelSecret{Secret: secret}, "")
		if r.Error != "" {
			t.Fatalf("%+v", r)
		}
		first := func(l []model.TicketChoice) string {
			if len(l) == 0 {
				return ""
			}
			return l[0].Value + "=" + l[0].Label
		}
		if f.Kind == "servicenow" {
			if got.Account != "dcimsum" || first(got.Groups) != alertstest.Facilities+"=Facilities" || first(got.States) != "1=New" || len(got.States) != 6 || first(got.Resolution) != "Solution provided=Solution provided" || first(got.Assignees) != "5137153cc611227c000bbd1bd8cd2005=Fred Luddy" {
				t.Errorf("%+v", got)
			}
		} else {
			who := map[string]string{"cloud": "5b10ac8d82e05b22cc7d4ef5=Alice", "data_center": "alice=Alice"}[f.Ticket.Edition]
			if got.Account != "dcimsum bot" || first(got.Projects) != "OPS=Operations (OPS)" || first(got.Types) != "Task=Task" || len(got.Types) != 1 || first(got.Priorities) != "Highest=Highest" || len(got.States) != 3 || first(got.Assignees) != who || first(got.Resolution) != "Done=Done" {
				t.Errorf("%+v", got)
			}
		}
		if _, r = b.Choices(context.Background(), &model.AlertChannel{AlertChannelFields: f}, vault.ChannelSecret{Secret: "wrong"}, ""); r.Error != "auth" {
			t.Errorf("%+v", r)
		}
	})
}

// A work order gets one ticket, also when the first answer is lost, and none when it is refused.
func TestAWorkOrdersTicket(t *testing.T) {
	eachService(t, func(t *testing.T, b *bench, s *alertstest.Service, f model.AlertChannelFields, secret string) {
		ctx := context.Background()
		id := b.service(f, secret, false)
		var w *model.WorkOrder
		b.write(func(tx *sql.Tx) (err error) {
			n, err := b.st.CreateWorkOrder(ctx, tx, &model.WorkOrderInput{Title: "Install gpu09 at A08", Kind: "install", State: "planned", Notes: "Two people.\nThe lift is booked."}, "alice")
			if err == nil {
				w, err = b.st.GetWorkOrder(ctx, tx, n)
			}
			return err
		})
		s.Lose()
		var refused *TicketError
		if _, err := b.WorkTicket(ctx, id, w, "alice"); !errors.As(err, &refused) || !slices.Contains([]string{"unreachable", "protocol"}, refused.Result.Error) {
			t.Fatalf("%v", err)
		}
		got, err := b.WorkTicket(ctx, id, w, "alice")
		if err != nil || len(s.Issues()) != 1 || got.Key != s.Issues()[0].Key || got.By != "alice" {
			t.Fatalf("%+v %v", got, err)
		}
		w, _ = b.st.GetWorkOrder(ctx, b.st.Read(), w.ID)
		if w.Ticket == nil || w.Ticket.Key != got.Key || w.TicketURL != got.URL || w.Ticket.State == "" {
			t.Errorf("%+v", w)
		}
		text, _ := json.Marshal(s.Issues()[0].Fields)
		for _, want := range []string{"Install gpu09 at A08", "The lift is booked.", "https://dcim.example/work/"} {
			if !strings.Contains(string(text), want) {
				t.Errorf("no %s in %s", want, text)
			}
		}
		// Its state is read as that of any other.
		s.Move(got.Key, map[string]string{"jira": "In Progress", "servicenow": "2"}[f.Kind])
		b.pass(6 * time.Minute)
		if w, _ = b.st.GetWorkOrder(ctx, b.st.Read(), w.ID); w.Ticket.State != "In Progress" {
			t.Errorf("%+v", w.Ticket)
		}
		// Refused, nothing is left that a later try would look for.
		s.Before(func(rw http.ResponseWriter, _ *http.Request) bool { rw.WriteHeader(403); return true })
		if _, err := b.WorkTicket(ctx, id, &model.WorkOrder{Meta: model.Meta{ID: 99}, WorkOrderInput: model.WorkOrderInput{Title: "x"}}, "alice"); !errors.As(err, &refused) || refused.Result.Error != "permission" {
			t.Errorf("%v", err)
		}
		if t2, _ := b.st.WorkTicketPending(ctx, b.st.Read(), id, "dcimsum-w99-"); t2 != nil {
			t.Errorf("%+v", t2)
		}
	})
}

// A ticket that was linked by its key or its address is read within a minute.
func TestALinkedTicketIsReadSoon(t *testing.T) {
	eachService(t, func(t *testing.T, b *bench, s *alertstest.Service, f model.AlertChannelFields, secret string) {
		ctx := context.Background()
		id := b.service(f, secret, false)
		c, _ := b.st.GetAlertChannel(ctx, b.st.Read(), id)
		if r := b.Try(ctx, c, vault.ChannelSecret{Secret: secret}); r.Error != "" {
			t.Fatalf("%+v", r)
		}
		there := s.Issues()[0]
		b.pass(10 * time.Minute)
		for n, text := range []string{there.Key, strings.ToLower(there.Key), map[string]string{"jira": s.URL + "/browse/" + there.Key + "?focusedId=1", "servicenow": s.URL + "/now/nav/ui/classic/params/target/incident.do%3Fsys_id%3D" + there.ID}[f.Kind]} {
			found := model.TicketIn([]model.AlertChannel{*c}, text)
			if found == nil {
				t.Fatalf("%s is in none", text)
			}
			var order int64
			b.write(func(tx *sql.Tx) (err error) {
				if order, err = b.st.CreateWorkOrder(ctx, tx, &model.WorkOrderInput{Title: "w", Kind: "other", State: "planned", TicketURL: found.URL}, "alice"); err != nil {
					return err
				}
				return b.st.LinkWork(ctx, tx, order, found, "alice")
			})
			b.pass(20 * time.Second)
			if w, _ := b.st.GetWorkOrder(ctx, b.st.Read(), order); w.Ticket == nil || w.Ticket.Key != there.Key || w.Ticket.Phase != "done" {
				t.Errorf("%d, %s: %+v", n, text, w.Ticket)
			}
		}
	})
	for _, text := range []string{"https://other.example/browse/OPS-1", "OPS", "INC1", "javascript:alert(1)//OPS-1", "https://jira.example.evil/browse/OPS-1", "https://jira.example/browse/OPS-1x"} {
		if found := model.TicketIn([]model.AlertChannel{{AlertChannelFields: model.AlertChannelFields{Kind: "jira", Enabled: true, Server: "https://jira.example"}}}, text); found != nil {
			t.Errorf("%s: %+v", text, found)
		}
	}
}
