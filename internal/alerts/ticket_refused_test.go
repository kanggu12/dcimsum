package alerts

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/alerts/alertstest"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// refusal has a service answer with one status whatever is asked to be added to one ticket, until it is lifted. Reading
// the ticket works on.
type refusal struct {
	mu     sync.Mutex
	status int
	asked  int
}

func (r *refusal) set(status int) { r.mu.Lock(); defer r.mu.Unlock(); r.status = status }
func (r *refusal) times() int     { r.mu.Lock(); defer r.mu.Unlock(); return r.asked }

func refusing(s *alertstest.Service, id string, status int) *refusal {
	r := &refusal{status: status}
	s.Before(func(w http.ResponseWriter, q *http.Request) bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.status == 0 || q.Method == "GET" || !strings.Contains(q.URL.Path, "/"+id) {
			return false
		}
		r.asked++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(r.status)
		_, _ = io.WriteString(w, `{"errorMessages":["This ticket is archived."],"error":{"message":"This ticket is archived.","detail":""},"errors":{}}`)
		return true
	})
	return r
}

// opensIn is how long the ticket of a new issue took.
func (b *bench) opensIn(s *alertstest.Service, id int64) time.Duration {
	b.t.Helper()
	had := len(s.Issues())
	b.fails(id)
	at := b.now()
	for len(s.Issues()) == had && b.now().Sub(at) < 3*time.Hour {
		b.pass(10 * time.Second)
	}
	return b.now().Sub(at)
}

func (b *bench) see(id int64) *model.AlertChannel {
	b.t.Helper()
	c, err := b.st.GetAlertChannel(context.Background(), b.st.Read(), id)
	if err != nil {
		b.t.Fatal(err)
	}
	return c
}

// A ticket that takes nothing more, as one that was archived or moved to where dcimsum may not write, is tried by itself
// from hour to hour. The tickets of new issues do not wait for it, and the channel says which it is and why.
func TestARefusedTicketHoldsUpNoOther(t *testing.T) {
	refused := func(status int, how string) func(t *testing.T, b *bench, s *alertstest.Service, f model.AlertChannelFields, secret string) {
		return func(t *testing.T, b *bench, s *alertstest.Service, f model.AlertChannelFields, secret string) {
			ids := b.devices(4)
			b.read(true, ids...)
			id := b.service(f, secret, false)
			b.fails(ids[0])
			b.pass(time.Minute)
			first := s.Issues()[0]
			r := refusing(s, first.ID, status)
			switch how {
			case "over":
				b.works(ids[0])
			case "deleted":
				b.drop(ids[0])
			case "worse":
				b.fails(ids[0])
			}
			b.pass(20 * time.Minute)
			for n, dev := range ids[1:] {
				if took := b.opensIn(s, dev); took > 2*time.Minute {
					t.Errorf("issue %d has its ticket after %s", n+1, took)
				}
				b.pass(70 * time.Minute)
			}
			// Four hours: it is asked in each of them, and not every other minute.
			if n := r.times(); n < 3 || n > 30 {
				t.Errorf("the ticket was asked %d times", n)
			}
			c := b.see(id)
			if c.FailedAt != nil || c.LastError != "" {
				t.Errorf("the channel is said to fail: %v %q", c.FailedAt, c.LastError)
			}
			if len(c.Refused) != 1 || c.Refused[0].Key != first.Key || c.Refused[0].Error == "" || !strings.Contains(c.Refused[0].Detail, "archived") || c.Refused[0].Status != int64(status) {
				t.Errorf("it says %+v", c.Refused)
			}
			failed := 0
			for _, l := range b.log() {
				if l.State == "failed" {
					failed++
					if l.Ticket == nil || l.Ticket.Key != first.Key || l.Error == "" {
						t.Errorf("the log says %+v", l)
					}
				}
			}
			if failed == 0 {
				t.Error("the log has nothing of it")
			}
			// What it did not hear it hears once it takes something again, and once.
			r.set(0)
			b.pass(3 * time.Hour)
			now := s.Issues()[0]
			if len(now.Comments) != 1 || how != "worse" && !done(now.Status) {
				t.Errorf("%s %q", now.Status, now.Comments)
			}
			if c := b.see(id); len(c.Refused) != 0 {
				t.Errorf("it still says %+v", c.Refused)
			}
		}
	}
	eachService(t, refused(http.StatusForbidden, "over"))
	for _, c := range []struct {
		status int
		how    string
	}{{http.StatusForbidden, "deleted"}, {http.StatusBadRequest, "worse"}, {http.StatusInternalServerError, "over"}} {
		t.Run(fmt.Sprintf("%d %s", c.status, c.how), func(t *testing.T) {
			j := alertstest.NewJira(t, false)
			refused(c.status, c.how)(t, newBench(t), &j.Service, jiraFields(j, "data_center"), alertstest.JiraToken)
		})
	}
}

// An issue that is back while its ticket takes nothing more gets another ticket: nobody would read of it in the first.
func TestAnIssueThatIsBackOnARefusedTicket(t *testing.T) {
	eachService(t, func(t *testing.T, b *bench, s *alertstest.Service, f model.AlertChannelFields, secret string) {
		ids := b.devices(1)
		b.read(true, ids...)
		b.service(f, secret, false)
		b.fails(ids[0])
		b.pass(time.Minute)
		refusing(s, s.Issues()[0].ID, http.StatusForbidden)
		b.works(ids[0])
		b.pass(30 * time.Minute)
		if took := b.opensIn(s, ids[0]); took > 5*time.Minute {
			t.Fatalf("after %s", took)
		}
		all := b.issues()
		if last := all[len(all)-1]; len(last.Tickets) == 0 || last.Tickets[len(last.Tickets)-1].Key != s.Issues()[1].Key {
			t.Errorf("%+v", last.Tickets)
		}
		b.pass(3 * time.Hour)
		if n := len(s.Issues()); n != 2 {
			t.Errorf("%d tickets", n)
		}
	})
}

// A service that takes nothing at all is another matter: that is the channel's, and it is said so.
func TestAServiceThatTakesNothingFailsTheChannel(t *testing.T) {
	eachService(t, func(t *testing.T, b *bench, s *alertstest.Service, f model.AlertChannelFields, secret string) {
		ids := b.devices(2)
		b.read(true, ids...)
		id := b.service(f, secret, false)
		b.fails(ids[0])
		b.pass(time.Minute)
		s.Before(func(w http.ResponseWriter, _ *http.Request) bool { w.WriteHeader(http.StatusUnauthorized); return true })
		b.works(ids[0])
		b.pass(20 * time.Minute)
		if c := b.see(id); c.FailedAt == nil || c.LastError != "auth" || len(c.Refused) != 0 {
			t.Errorf("%v %q %+v", c.FailedAt, c.LastError, c.Refused)
		}
	})
}

// PagerDuty refuses one event out of many: the others of the message arrive, and so do the next ones. When it refuses
// one message after the other, it is the channel that does not work.
func TestAPagerDutyThatRefusesOneEvent(t *testing.T) {
	p := newPager(t)
	b := newBench(t)
	ids := b.devices(6)
	b.write(func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE devices SET name = 'odd-one' WHERE id = ?", ids[0])
		return err
	})
	b.read(true, ids...)
	id := b.service(model.AlertChannelFields{Name: "pd", Kind: "pagerduty", Server: p.URL}, "key", false)
	p.poison = "odd-one"
	// Three at once, one of which is not taken.
	b.fails(ids[:3]...)
	b.pass(5 * time.Minute)
	if got := p.all(); got != "trigger, trigger" {
		t.Errorf("of three with one that is refused arrived: %s", got)
	}
	if l := b.log()[0]; l.State != "sent" || !strings.Contains(l.Detail, "1 of 3 events were refused") {
		t.Errorf("%+v", l)
	}
	// One that is refused alone holds up nothing after it.
	p.poison = "cn004"
	b.fails(ids[3])
	b.pass(3 * time.Minute)
	if l := b.log()[0]; l.State != "failed" || l.Status == nil || *l.Status != 400 {
		t.Errorf("%+v", l)
	}
	b.fails(ids[4])
	b.pass(3 * time.Minute)
	if got := p.all(); got != "trigger, trigger, trigger" {
		t.Errorf("after one that was refused alone: %s", got)
	}
	if c := b.see(id); c.FailedAt != nil {
		t.Errorf("the channel is said to fail")
	}
	// It is not sent again and again.
	refused := p.refused()
	b.pass(5 * time.Hour)
	if n := p.refused(); n != refused {
		t.Errorf("refused %d times, and %d after five hours", refused, n)
	}
	// Whatever is sent: that is not of one event, and nothing of it is lost once it is put right.
	p.poison = "cn00"
	b.write(func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO issues (device_id, code, level, opened_at) VALUES (?, 'psu', 'warning', ?)", ids[4], b.now().UnixMilli())
		return err
	})
	b.pass(4 * time.Minute)
	b.fails(ids[5])
	b.pass(4 * time.Minute)
	if c := b.see(id); c.FailedAt == nil || c.LastError == "" {
		t.Errorf("a PagerDuty that takes nothing is not said to fail: %v %q", c.FailedAt, c.LastError)
	}
	p.poison = ""
	b.pass(3 * time.Hour)
	if got := p.all(); got != "trigger, trigger, trigger, trigger, trigger" {
		t.Errorf("once it takes them again: %s", got)
	}
}

// A device whose issue is over is deleted while that is on its way to the ticket and the service is away: it is told for
// a week, as nothing here would say it again.
func TestADeviceThatIsDeletedWhileItsEndWaits(t *testing.T) {
	j, p := alertstest.NewJira(t, false), newPager(t)
	b := newBench(t)
	ids := b.devices(1)
	b.read(true, ids...)
	b.service(jiraFields(j, "data_center"), alertstest.JiraToken, false)
	b.service(model.AlertChannelFields{Name: "pd", Kind: "pagerduty", Server: p.URL}, "key", false)
	b.fails(ids[0])
	b.pass(time.Minute)
	var mu sync.Mutex
	away := true
	gone := func(w http.ResponseWriter, _ *http.Request) bool {
		mu.Lock()
		defer mu.Unlock()
		if away {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		return away
	}
	j.Before(gone)
	p.away(true)
	b.works(ids[0])
	b.pass(13 * time.Minute)
	b.drop(ids[0])
	b.pass(30 * time.Hour)
	if i := j.Issues()[0]; !untouched(i.Status) || p.all() != "trigger" {
		t.Fatalf("%s, %s", i.Status, p.all())
	}
	mu.Lock()
	away = false
	mu.Unlock()
	p.away(false)
	b.pass(3 * time.Hour)
	if i := j.Issues()[0]; !done(i.Status) || len(i.Comments) != 1 {
		t.Errorf("%s %q", i.Status, i.Comments)
	}
	if p.all() != "trigger resolve" {
		t.Errorf("PagerDuty has %s", p.all())
	}
}

// Who sees one room alone reads of a ticket about issues in several that it is there, and not what its title names.
func TestWhoSeesOneRoomReadsATicketOfSeveral(t *testing.T) {
	j := alertstest.NewJira(t, false)
	b := newBench(t)
	ids := b.devices(2)
	b.hall()
	b.write(func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE devices SET rack_id = 1 WHERE id = ?", ids[0])
		return err
	})
	b.read(true, ids...)
	b.service(jiraFields(j, "data_center"), alertstest.JiraToken, false)
	b.fails(ids[0])
	b.pass(time.Minute)
	all := b.issues()
	tk := all[0].Tickets[0]
	b.write(func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO issues (device_id, code, level, opened_at) VALUES (?, 'psu', 'warning', 1)", ids[1]); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT INTO ticket_issues (ticket_id, issue_id) SELECT ?, max(id) FROM issues", tk.ID)
		return err
	})
	ctx := store.WithAccess(context.Background(), &store.Access{User: 7, Grants: []store.Grant{{Room: 1, Role: "operator"}}})
	list, _, err := b.st.ListIssues(ctx, b.st.Read(), store.IssueFilter{State: "all"})
	if err != nil || len(list) != 1 || len(list[0].Tickets) != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	if got := list[0].Tickets[0]; got.Key != tk.Key || got.Title != "" || got.Channel != "" {
		t.Errorf("%+v", got)
	}
	// The same in what a write hands back.
	var order int64
	b.write(func(tx *sql.Tx) (err error) {
		if _, err = tx.Exec("INSERT INTO users (id, username, display_name, password_hash, role, everywhere, created_at, updated_at) VALUES (7, 'mina', 'Mina', '', 'viewer', 0, 1, 1)"); err != nil {
			return err
		}
		if order, err = b.st.CreateWorkOrder(context.Background(), tx, &model.WorkOrderInput{Title: "w", Kind: "other", State: "planned"}, "mina"); err != nil {
			return err
		}
		_, err = tx.Exec("UPDATE work_orders SET ticket_id = ?, user_id = 7 WHERE id = ?", tk.ID, order)
		return err
	})
	if err := b.st.Write(ctx, func(tx *sql.Tx) error {
		if err := b.st.UpdateWorkOrder(ctx, tx, order, 1, &model.WorkOrderInput{Title: "w2", Kind: "other", State: "planned"}); err != nil {
			return err
		}
		w, err := b.st.GetWorkOrder(ctx, tx, order)
		if err == nil && (w.Ticket == nil || w.Ticket.Key != tk.Key || w.Ticket.Title != "") {
			t.Errorf("a change answers with %+v", w.Ticket)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// The link in a message about both opens what they see of it.
	key := ""
	for _, l := range b.log() {
		key = l.Key
	}
	told, _, err := b.st.ListIssues(ctx, b.st.Read(), store.IssueFilter{State: "all", Told: key})
	if err != nil || len(told) != 1 || told[0].ID != all[0].ID {
		t.Errorf("the link of a message opens %d issues, %v", len(told), err)
	}
}

// A PagerDuty that does not take the ends of what was deleted: those are asked again each hour, and neither they nor the
// channel are said to fail or hold up what is new.
func TestTheEndOfWhatWasDeletedHoldsUpNothing(t *testing.T) {
	p := newPager(t)
	b := newBench(t)
	ids := b.devices(6)
	b.read(true, ids...)
	id := b.service(model.AlertChannelFields{Name: "pd", Kind: "pagerduty", Server: p.URL}, "key", false)
	poison := func(text string) { p.mu.Lock(); defer p.mu.Unlock(); p.poison = text }
	for _, dev := range ids[:2] {
		b.fails(dev)
		b.pass(5 * time.Minute)
	}
	poison(`"resolve"`)
	// Some minutes apart, so that one of the two is asked in every half hour that follows.
	for _, dev := range ids[:2] {
		b.drop(dev)
		b.pass(20 * time.Minute)
	}
	arrives := func(dev int64, within time.Duration) {
		t.Helper()
		had, at := p.all(), b.now()
		b.fails(dev)
		for p.all() == had && b.now().Sub(at) < within {
			b.pass(10 * time.Second)
		}
		if p.all() == had {
			t.Errorf("a new alert is not there after %s", within)
		}
	}
	for _, dev := range ids[2:4] {
		arrives(dev, 5*time.Minute)
		if c := b.see(id); c.FailedAt != nil || c.LastError != "" {
			t.Errorf("the channel is said to fail: %v %q", c.FailedAt, c.LastError)
		}
		b.pass(100 * time.Minute)
		if c := b.see(id); c.FailedAt != nil || c.LastError != "" {
			t.Errorf("the channel is said to fail while nothing is new: %v %q", c.FailedAt, c.LastError)
		}
	}
	if n := p.refused(); n < 6 || n > 14 {
		t.Errorf("the ends were asked %d times", n)
	}
	// A failure of the channel is tried again after an hour, whatever was asked for the deleted ones in between.
	p.refuses(true)
	b.fails(ids[4])
	b.pass(3 * time.Minute)
	p.refuses(false)
	if c := b.see(id); c.FailedAt == nil {
		t.Error("a key that is not taken is no failure of the channel")
	}
	arrives(ids[5], 70*time.Minute)
	// Once they are taken they arrive, each once.
	poison("")
	b.pass(2 * time.Hour)
	if got := p.all(); got != "trigger resolve, trigger resolve, trigger, trigger, trigger, trigger" && got != "trigger, trigger, trigger, trigger, trigger resolve, trigger resolve" {
		t.Errorf("in the end: %s", got)
	}
}

// Whoever sees one room alone reads the title of a ticket about it, also after an issue was taken off that it never
// heard of.
func TestATicketKeepsItsTitleWithoutAnIssueItNeverHeardOf(t *testing.T) {
	j := alertstest.NewJira(t, false)
	b := newBench(t)
	ids := b.devices(1)
	b.hall()
	b.write(func(tx *sql.Tx) error { _, err := tx.Exec("UPDATE devices SET rack_id = 1"); return err })
	b.read(true, ids...)
	b.service(jiraFields(j, "data_center"), alertstest.JiraToken, false)
	b.fails(ids[0])
	b.pass(time.Minute)
	b.works(ids[0])
	b.pass(20 * time.Minute)
	// It is back, which is said to the same ticket, and that takes nothing more.
	refusing(&j.Service, j.Issues()[0].ID, http.StatusForbidden)
	b.fails(ids[0])
	b.pass(2 * time.Hour)
	if n := len(j.Issues()); n != 2 {
		t.Fatalf("%d tickets", n)
	}
	ctx := store.WithAccess(context.Background(), &store.Access{User: 7, Grants: []store.Grant{{Room: 1, Role: "operator"}}})
	list, _, err := b.st.ListIssues(ctx, b.st.Read(), store.IssueFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, i := range list {
		for _, k := range i.Tickets {
			if seen++; k.Title == "" {
				t.Errorf("issue %d has %s without its title", i.ID, k.Key)
			}
		}
	}
	if seen != 2 {
		t.Errorf("%d tickets are seen", seen)
	}
}

// An issue that a ticket was opened with is in its title. It still counts after it was taken off, as it does when the
// opening went half way and was given up.
func TestAnIssueOfTheTitleCountsWhenItIsTakenOff(t *testing.T) {
	ctx := context.Background()
	for state, want := range map[string]int64{"sent": 1, "failed": 2} {
		t.Run(state, func(t *testing.T) {
			j := alertstest.NewJira(t, false)
			b := newBench(t)
			ids := b.devices(2)
			b.read(true, ids...)
			channel := b.service(jiraFields(j, "data_center"), alertstest.JiraToken, false)
			b.fails(ids...)
			var linked int64
			b.write(func(tx *sql.Tx) error {
				list, _, err := b.st.ListIssues(ctx, tx, store.IssueFilter{State: "all"})
				if err != nil {
					return err
				}
				k := &model.Ticket{ChannelID: &channel, Kind: "jira", Ref: NewRef(""), Key: "OPS-9", Title: "2 new issues", CreatedAt: 1}
				if k.ID, err = b.st.AddTicket(ctx, tx, k, list[0].ID, list[1].ID); err != nil {
					return err
				}
				m := &store.AlertMessage{Content: model.RawJSON("{}"), AlertSend: model.AlertSend{ChannelID: channel, Kind: "issues", Key: NewKey(), CreatedAt: 1, TicketID: &k.ID}}
				id, err := b.st.QueueAlert(ctx, tx, m, &store.AlertNews{})
				if err != nil {
					return err
				}
				if _, err := tx.Exec("UPDATE alert_sends SET state = ?, next_at = NULL, done_at = 1 WHERE id = ?", state, id); err != nil {
					return err
				}
				// Taken off twice, as it is there once.
				for range 2 {
					if err := b.st.UnlinkTicket(ctx, tx, k.ID, list[1].ID); err != nil {
						return err
					}
				}
				return tx.QueryRow("SELECT linked FROM tickets WHERE id = ?", k.ID).Scan(&linked)
			})
			if linked != want {
				t.Errorf("it is about %d issues", linked)
			}
		})
	}
}
