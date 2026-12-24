package alerts

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/alerts/alertstest"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// pager is a PagerDuty that takes every event, and keeps what was done to each alert by its key.
type pager struct {
	*httptest.Server
	mu   sync.Mutex
	did  map[string][]string
	deny bool
	// off is one that is not there for a while, and poison a text whose events it refuses; no counts those.
	off    bool
	poison string
	no     int
}

func newPager(t *testing.T) *pager {
	p := &pager{did: map[string][]string{}}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.deny {
			w.WriteHeader(400)
			_, _ = io.WriteString(w, `{"status":"invalid event","message":"Event object is invalid","errors":["'routing_key' is invalid"]}`)
			return
		}
		if p.off {
			w.WriteHeader(503)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if p.poison != "" && strings.Contains(string(body), p.poison) {
			p.no++
			w.WriteHeader(400)
			_, _ = io.WriteString(w, `{"status":"invalid event","message":"Event object is invalid","errors":["'payload.summary' is invalid"]}`)
			return
		}
		_, key, _ := strings.Cut(string(body), `"dedup_key":"`)
		key, _, _ = strings.Cut(key, `"`)
		for _, a := range []string{"trigger", "acknowledge", "resolve"} {
			if strings.Contains(string(body), `"event_action":"`+a) {
				p.did[key] = append(p.did[key], a)
			}
		}
		w.WriteHeader(202)
		_, _ = io.WriteString(w, `{"status":"success"}`)
	}))
	t.Cleanup(p.Close)
	return p
}

// all is what was done, whichever alert it was done to, one alert after the other.
func (p *pager) all() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []string
	for _, did := range p.did {
		out = append(out, strings.Join(did, " "))
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

func (p *pager) refuses(v bool) { p.mu.Lock(); defer p.mu.Unlock(); p.deny = v }
func (p *pager) away(v bool)    { p.mu.Lock(); defer p.mu.Unlock(); p.off = v }
func (p *pager) refused() int   { p.mu.Lock(); defer p.mu.Unlock(); return p.no }

// edit changes a channel's fields, as saving its form does.
func (b *bench) edit(id int64, existing bool, change func(f *model.AlertChannelFields)) {
	b.t.Helper()
	c, err := b.st.GetAlertChannel(context.Background(), b.st.Read(), id)
	if err != nil {
		b.t.Fatal(err)
	}
	f := c.AlertChannelFields
	change(&f)
	b.write(func(tx *sql.Tx) error {
		return b.st.UpdateAlertChannel(context.Background(), tx, id, c.Version, &f, existing)
	})
}

// hall makes a room with a rack, both with the id 1.
func (b *bench) hall() {
	b.t.Helper()
	b.write(func(tx *sql.Tx) error {
		for _, q := range []string{"INSERT INTO sites (id, name, created_at, updated_at) VALUES (1, 'S', 1, 1)", "INSERT INTO rooms (id, site_id, name, width_mm, depth_mm, created_at, updated_at) VALUES (1, 1, 'Hall 1', 9000, 9000, 1, 1)",
			"INSERT INTO racks (id, room_id, name, x_mm, y_mm, created_at, updated_at) VALUES (1, 1, 'A01', 0, 0, 1, 1)"} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return nil
	})
}

// drop deletes devices in one write, as the list does with those that were picked.
func (b *bench) drop(ids ...int64) {
	b.t.Helper()
	b.write(func(tx *sql.Tx) error {
		for _, id := range ids {
			d, err := b.st.GetDevice(context.Background(), tx, id)
			if err != nil {
				return err
			}
			if err := b.st.DeleteDevice(context.Background(), tx, id, d.Version, true); err != nil {
				return err
			}
		}
		return nil
	})
}

// A channel that is pointed at another Jira leaves the tickets it opened in the first. The other one has tickets of its
// own, by the same numbers, that nobody here opened.
func TestAnotherServerKeepsItsOwnTickets(t *testing.T) {
	ctx := context.Background()
	for _, existing := range []bool{false, true} {
		one, two := alertstest.NewJira(t, false), alertstest.NewJira(t, false)
		b := newBench(t)
		ids := b.devices(2)
		b.read(true, ids...)
		id := b.service(jiraFields(one, "data_center"), alertstest.JiraToken, false)
		b.fails(ids[0])
		b.pass(time.Minute)
		d := b.bring(ctx, &model.AlertChannel{AlertChannelFields: jiraFields(two, "data_center")}, vault.ChannelSecret{Secret: alertstest.JiraToken}, "")
		if now, out := b.sender.of(d).open(ctx, &draft{ref: "of-somebody", title: "Payroll is late"}); out.Error != "" || now.RemoteID != one.Issues()[0].ID {
			t.Fatalf("%+v %+v", now, out)
		}
		// Another issue is on its way to the first when the address is changed.
		b.fails(ids[1])
		b.edit(id, existing, func(f *model.AlertChannelFields) { f.Server = two.URL })
		b.pass(6 * time.Minute)
		mine := b.issues()[0]
		if len(mine.Tickets) == 0 || mine.Tickets[0].URL != one.URL+"/browse/OPS-1" || mine.Tickets[0].ChannelID != nil {
			t.Errorf("existing %v: the issue lost its ticket: %+v", existing, mine.Tickets)
		}
		b.works(ids...)
		b.pass(15 * time.Minute)
		own := two.Issues()[0]
		if own.Fields["summary"] != "Payroll is late" || !untouched(own.Status) || len(own.Comments) != 0 {
			t.Errorf("existing %v: somebody's own ticket is %s with %q", existing, own.Status, own.Comments)
		}
		if n := len(one.Issues()); n != 1 || len(one.Issues()[0].Comments) != 0 {
			t.Errorf("existing %v: the first Jira has %d tickets, %q", existing, n, one.Issues()[0].Comments)
		}
		// What is wrong still has a ticket opened in the new one when that was asked for.
		if n, want := len(two.Issues())-1, map[bool]int{false: 0, true: 2}[existing]; n != want {
			t.Errorf("existing %v: %d tickets opened in the second Jira, want %d", existing, n, want)
		}
		for _, i := range two.Issues()[1:] {
			if !done(i.Status) {
				t.Errorf("%s is %s", i.Key, i.Status)
			}
		}
	}
}

// The same address written another way is the same server, and its tickets stay.
func TestTheSameServerKeepsItsTickets(t *testing.T) {
	j := alertstest.NewJira(t, false)
	b := newBench(t)
	ids := b.devices(1)
	b.read(true, ids...)
	id := b.service(jiraFields(j, "data_center"), alertstest.JiraToken, false)
	b.fails(ids[0])
	b.pass(time.Minute)
	b.edit(id, false, func(f *model.AlertChannelFields) {
		f.Server = strings.ToUpper(j.URL[:7]) + j.URL[7:] + "/"
		f.Name = "renamed"
	})
	b.works(ids[0])
	b.pass(15 * time.Minute)
	if i := j.Issues()[0]; !done(i.Status) || len(i.Comments) != 1 {
		t.Errorf("%s %q", i.Status, i.Comments)
	}
}

// A ServiceNow whose channel goes to another table leaves the records of the first.
func TestAnotherTableKeepsItsOwnRecords(t *testing.T) {
	s := alertstest.NewServiceNow(t)
	b := newBench(t)
	ids := b.devices(1)
	b.read(true, ids...)
	id := b.service(model.AlertChannelFields{Name: "tickets", Kind: "servicenow", Server: s.URL, Account: alertstest.ServiceNowUser, Ticket: model.AlertTicket{OverState: "6", Resolution: "Solution provided"}}, alertstest.ServiceNowPassword, false)
	b.fails(ids[0])
	b.pass(time.Minute)
	b.edit(id, false, func(f *model.AlertChannelFields) { f.Ticket.Type = "u_facility_incident" })
	b.works(ids[0])
	b.pass(15 * time.Minute)
	if i := s.Issues()[0]; i.Status != "1" || len(i.Comments) != 0 {
		t.Errorf("%s %q", i.Status, i.Comments)
	}
	if got := b.issues()[0].Tickets; len(got) != 1 || got[0].ChannelID != nil {
		t.Errorf("%+v", got)
	}
}

// A Jira that no longer knows who asks says of a ticket that it is not there, and of a list that it is empty. What ended
// meanwhile is told once the token is right again.
func TestATokenThatEnded(t *testing.T) {
	j := alertstest.NewJira(t, true)
	b := newBench(t)
	ids := b.devices(1)
	b.read(true, ids...)
	id := b.service(jiraFields(j, "cloud"), alertstest.JiraToken, false)
	b.fails(ids[0])
	b.pass(time.Minute)
	var mu sync.Mutex
	ended, asked := true, 0
	j.Before(func(w http.ResponseWriter, r *http.Request) bool {
		mu.Lock()
		defer mu.Unlock()
		if !ended {
			return false
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/issue/bulkfetch"):
			_, _ = io.WriteString(w, `{"issues":[],"issueErrors":[]}`)
		case strings.HasSuffix(r.URL.Path, "/myself"):
			asked++
			w.WriteHeader(401)
			_, _ = io.WriteString(w, `{"errorMessages":["Client must be authenticated to access this resource."],"errors":{}}`)
		default:
			w.WriteHeader(404)
			_, _ = io.WriteString(w, `{"errorMessages":["Issue does not exist or you do not have permission to see it."],"errors":{}}`)
		}
		return true
	})
	b.pass(30 * time.Minute)
	c, _ := b.st.GetAlertChannel(context.Background(), b.st.Read(), id)
	if got := b.issues()[0].Tickets[0]; got.Gone || c.ReadError != "auth" {
		t.Errorf("read as gone %v, the channel says %q", got.Gone, c.ReadError)
	}
	b.works(ids[0])
	b.pass(30 * time.Minute)
	c, _ = b.st.GetAlertChannel(context.Background(), b.st.Read(), id)
	if c.LastError != "auth" || c.FailedAt == nil {
		t.Errorf("the channel does not say that it fails: %q %v", c.LastError, c.FailedAt)
	}
	if asked == 0 || asked > 20 {
		t.Errorf("asked %d times who it is", asked)
	}
	mu.Lock()
	ended = false
	mu.Unlock()
	b.pass(3 * time.Hour)
	if i := j.Issues()[0]; !done(i.Status) || len(i.Comments) != 1 {
		t.Errorf("%s %q", i.Status, i.Comments)
	}
	if got := b.issues()[0].Tickets[0]; got.Gone || got.Phase != "done" {
		t.Errorf("%+v", got)
	}
}

// A Jira that works on for longer than anybody waits has the ticket in the end. It is looked for a minute after the
// answer failed to come, and not opened a second time before that.
func TestASlowJiraOpensOneTicket(t *testing.T) {
	j := alertstest.NewJira(t, true)
	b := newBench(t)
	ids := b.devices(1)
	b.read(true, ids...)
	b.service(jiraFields(j, "cloud"), alertstest.JiraToken, false)
	var mu sync.Mutex
	var body []byte
	var head http.Header
	var began time.Time
	j.Before(func(w http.ResponseWriter, r *http.Request) bool {
		mu.Lock()
		defer mu.Unlock()
		if !began.IsZero() || r.Method != "POST" || !strings.HasSuffix(r.URL.Path, "/issue") {
			return false
		}
		// 45 seconds go by, and nobody has answered.
		began, head = b.now(), r.Header.Clone()
		body, _ = io.ReadAll(r.Body)
		b.mu.Lock()
		b.clock = b.clock.Add(45 * time.Second)
		b.mu.Unlock()
		if c, _, err := http.NewResponseController(w).Hijack(); err == nil {
			c.Close()
		}
		return true
	})
	b.fails(ids[0])
	for range 60 {
		b.pass(10 * time.Second)
		mu.Lock()
		late := body
		if late != nil && b.now().Sub(began) >= 50*time.Second {
			body = nil
		} else {
			late = nil
		}
		mu.Unlock()
		if late != nil {
			// It is done by now with what it was asked first.
			q, _ := http.NewRequest("POST", j.URL+"/rest/api/3/issue", strings.NewReader(string(late)))
			q.Header = head
			res, err := http.DefaultClient.Do(q)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
		}
	}
	if n := len(j.Issues()); n != 1 {
		t.Fatalf("%d tickets for one issue", n)
	}
	if got := b.issues()[0].Tickets[0]; got.Key != "OPS-1" {
		t.Errorf("%+v", got)
	}
}

// What is deleted while it has a ticket or an alert has both ended, whichever it is and however many go at once. A
// messenger is told nothing, as there is nothing left there.
func TestWhatIsDeletedHasItsTicketEnded(t *testing.T) {
	ctx := context.Background()
	for _, what := range []string{"device", "devices", "rack", "room"} {
		t.Run(what, func(t *testing.T) {
			j, p := alertstest.NewJira(t, false), newPager(t)
			b := newBench(t)
			ids := b.devices(3)
			b.read(true, ids...)
			hook := newReceiver(t, nil)
			b.channel("hook", hook.URL)
			b.service(jiraFields(j, "data_center"), alertstest.JiraToken, false)
			b.service(model.AlertChannelFields{Name: "pd", Kind: "pagerduty", Server: p.URL}, "key", false)
			events := 1
			b.hall()
			const rack, room = 1, 1
			issue := func(column string, id int64, code string) {
				b.write(func(tx *sql.Tx) error {
					_, err := tx.Exec("INSERT INTO issues ("+column+", code, level, opened_at) VALUES (?, ?, 'warning', ?)", id, code, b.now().UnixMilli())
					return err
				})
			}
			switch what {
			case "device":
				b.fails(ids[0])
			case "devices":
				events = 3
				b.write(func(tx *sql.Tx) error { _, err := tx.Exec("UPDATE devices SET rack_id = 1"); return err })
				b.fails(ids...)
			case "rack":
				issue("rack_id", rack, "check.overdue")
			case "room":
				issue("room_id", room, "spare.low")
			}
			b.pass(4 * time.Minute)
			if n := len(j.Issues()); n != 1 {
				t.Fatalf("%d tickets", n)
			}
			told := len(hook.bodies)
			switch what {
			case "device":
				b.drop(ids[0])
			case "devices":
				b.drop(ids...)
			case "rack":
				r, _ := b.st.GetRack(ctx, b.st.Read(), rack)
				b.write(func(tx *sql.Tx) error { return b.st.DeleteRack(ctx, tx, rack, r.Version) })
			case "room":
				r, _ := b.st.GetRoom(ctx, b.st.Read(), room)
				b.write(func(tx *sql.Tx) error {
					if _, err := tx.Exec("DELETE FROM racks"); err != nil {
						return err
					}
					return b.st.DeleteRoom(ctx, tx, room, r.Version)
				})
			}
			b.pass(5 * time.Minute)
			if i := j.Issues()[0]; !done(i.Status) || len(i.Comments) != 1 || !strings.Contains(i.Comments[0], "Deleted in dcimsum") {
				t.Errorf("%s %q", i.Status, i.Comments)
			}
			if got, want := p.all(), strings.TrimSuffix(strings.Repeat("trigger resolve, ", events), ", "); got != want {
				t.Errorf("PagerDuty has %s", got)
			}
			if n := len(hook.bodies); n != told {
				t.Errorf("the webhook was told: %s", hook.bodies[n-1])
			}
		})
	}
}

// One of several issues that a ticket is about is deleted: the others keep it open.
func TestADeletedDeviceLeavesTheOthersTheirTicket(t *testing.T) {
	j := alertstest.NewJira(t, false)
	b := newBench(t)
	ids := b.devices(3)
	b.hall()
	b.write(func(tx *sql.Tx) error { _, err := tx.Exec("UPDATE devices SET rack_id = 1"); return err })
	b.read(true, ids...)
	b.service(jiraFields(j, "data_center"), alertstest.JiraToken, false)
	b.fails(ids...)
	b.pass(4 * time.Minute)
	b.drop(ids[0])
	b.pass(2 * time.Minute)
	if i := j.Issues()[0]; len(j.Issues()) != 1 || !untouched(i.Status) || len(i.Comments) != 1 || !strings.Contains(i.Comments[0], "2 of its 3 issues are still there.") {
		t.Fatalf("%s %q", i.Status, i.Comments)
	}
	b.works(ids[1:]...)
	b.pass(15 * time.Minute)
	if i := j.Issues()[0]; !done(i.Status) || len(i.Comments) != 2 {
		t.Errorf("%s %q", i.Status, i.Comments)
	}
}

// The end of what was deleted is told also when the channel was off or its service refused it then: there is no issue
// left that would say so again.
func TestADeletedDeviceIsNotForgotten(t *testing.T) {
	for _, how := range []string{"off", "refused"} {
		t.Run(how, func(t *testing.T) {
			j, p := alertstest.NewJira(t, false), newPager(t)
			b := newBench(t)
			ids := b.devices(1)
			b.read(true, ids...)
			ch := []int64{b.service(jiraFields(j, "data_center"), alertstest.JiraToken, false), b.service(model.AlertChannelFields{Name: "pd", Kind: "pagerduty", Server: p.URL}, "key", false)}
			b.fails(ids[0])
			b.pass(time.Minute)
			var mu sync.Mutex
			refuse := false
			j.Before(func(w http.ResponseWriter, _ *http.Request) bool {
				mu.Lock()
				defer mu.Unlock()
				if refuse {
					w.WriteHeader(401)
				}
				return refuse
			})
			works := func(ok bool) {
				if how == "refused" {
					mu.Lock()
					refuse = !ok
					mu.Unlock()
					p.refuses(!ok)
					return
				}
				for _, id := range ch {
					b.edit(id, false, func(f *model.AlertChannelFields) { f.Enabled = ok })
				}
			}
			works(false)
			b.drop(ids[0])
			b.pass(30 * time.Hour)
			if i := j.Issues()[0]; !untouched(i.Status) || p.all() != "trigger" {
				t.Fatalf("%s, %s", i.Status, p.all())
			}
			works(true)
			b.pass(2 * time.Hour)
			if i := j.Issues()[0]; !done(i.Status) || len(i.Comments) != 1 {
				t.Errorf("%s %q", i.Status, i.Comments)
			}
			if p.all() != "trigger resolve" {
				t.Errorf("PagerDuty has %s", p.all())
			}
			b.pass(3 * time.Hour)
			if i := j.Issues()[0]; len(i.Comments) != 1 {
				t.Errorf("told again: %q", i.Comments)
			}
		})
	}
}

// A deletion that is taken back in the same write, as a part of an import may be, ends nothing.
func TestADeletionThatIsTakenBackEndsNothing(t *testing.T) {
	ctx := context.Background()
	j := alertstest.NewJira(t, false)
	b := newBench(t)
	ids := b.devices(1)
	b.read(true, ids...)
	b.service(jiraFields(j, "data_center"), alertstest.JiraToken, false)
	b.fails(ids[0])
	b.pass(time.Minute)
	b.write(func(tx *sql.Tx) error {
		return b.st.AllOrNone(ctx, tx, func() (bool, error) {
			d, err := b.st.GetDevice(ctx, tx, ids[0])
			if err != nil {
				return false, err
			}
			return false, b.st.DeleteDevice(ctx, tx, ids[0], d.Version, true)
		})
	})
	b.pass(5 * time.Minute)
	if i := j.Issues()[0]; !untouched(i.Status) || len(i.Comments) != 0 {
		t.Errorf("%s %q", i.Status, i.Comments)
	}
}

// What ended while the channel was off is told once it is on again.
func TestWhatEndedWhileTheChannelWasOff(t *testing.T) {
	j, p := alertstest.NewJira(t, false), newPager(t)
	b := newBench(t)
	ids := b.devices(1)
	b.read(true, ids...)
	ch := []int64{b.service(jiraFields(j, "data_center"), alertstest.JiraToken, false), b.service(model.AlertChannelFields{Name: "pd", Kind: "pagerduty", Server: p.URL}, "key", false)}
	b.fails(ids[0])
	b.pass(time.Minute)
	for _, id := range ch {
		b.edit(id, false, func(f *model.AlertChannelFields) { f.Enabled = false })
	}
	b.pass(time.Minute)
	b.works(ids[0])
	b.pass(15 * time.Minute)
	if i := j.Issues()[0]; !untouched(i.Status) || len(i.Comments) != 0 {
		t.Fatalf("told while it was off: %s %q", i.Status, i.Comments)
	}
	for _, id := range ch {
		b.edit(id, false, func(f *model.AlertChannelFields) { f.Enabled = true })
	}
	b.pass(15 * time.Minute)
	if i := j.Issues()[0]; !done(i.Status) || len(i.Comments) != 1 {
		t.Errorf("%s %q", i.Status, i.Comments)
	}
	if p.all() != "trigger resolve" {
		t.Errorf("PagerDuty has %s", p.all())
	}
}

// An issue that is over before its ticket could ever be opened waits for none.
func TestATicketThatWasNeverOpened(t *testing.T) {
	j := alertstest.NewJira(t, false)
	b := newBench(t)
	ids := b.devices(2)
	b.read(true, ids...)
	b.service(jiraFields(j, "data_center"), "wrong", false)
	b.fails(ids...)
	b.pass(3 * time.Hour)
	if got := b.issues(); len(got[0].Tickets) != 1 || got[0].Tickets[0].Key != "" {
		t.Fatalf("%+v", got[0].Tickets)
	}
	b.works(ids[0])
	b.pass(3 * time.Hour)
	got := b.issues()
	if len(got[0].Tickets) != 0 {
		t.Errorf("it is over and waits for %+v", got[0].Tickets)
	}
	// The other one is still there, and still waits.
	if len(got[1].Tickets) != 1 {
		t.Errorf("%+v", got[1].Tickets)
	}
}

// Issues that began days apart are not one thing that happened, whichever rack they are in. Those of one evening are.
func TestWhatBeganApartStaysApart(t *testing.T) {
	const day, minute = model.Millis(24 * 3600_000), model.Millis(60_000)
	room := int64(1)
	of := func(id, rack int64, code string, at model.Millis) model.Issue {
		return model.Issue{ID: id, DeviceID: id, RackID: &rack, RoomID: &room, Code: code, Level: "warning", OpenedAt: at}
	}
	apart := []model.Issue{of(1, 1, "filesystem", 1*day), of(2, 1, "life.warranty_ending", 9*day), of(3, 1, "psu", 20*day)}
	if n := len(together(apart)); n != 3 {
		t.Errorf("%d tickets for what began days apart", n)
	}
	// The preview counts as many.
	at := map[int64]model.Millis{1: 20 * day, 2: 20 * day, 3: 20 * day}
	slices.Reverse(apart)
	if n := CountTickets(apart, at, day); n != 3 {
		t.Errorf("the preview says %d", n)
	}
	// A rack that lost its power is found over some minutes, and one that had something wrong before is not part of it.
	evening := []model.Issue{of(1, 1, "filesystem", 1*day), of(2, 1, "ssh", 9*day), of(3, 1, "ssh", 9*day+2*minute), of(4, 1, "ssh", 9*day+4*minute)}
	if got := together(evening); len(got) != 2 || len(got[0]) != 1 || len(got[1]) != 3 {
		t.Errorf("%+v", got)
	}
	// Three racks of a room that went within minutes are one, and a fourth of the day before is another.
	var hall []model.Issue
	id := int64(0)
	for rack := int64(1); rack <= 4; rack++ {
		for n := range 3 {
			id++
			when := 9*day + model.Millis(rack)*2*minute + model.Millis(n)*minute
			if rack == 4 {
				when -= day
			}
			hall = append(hall, of(id, rack, "ssh", when))
		}
	}
	if got := together(hall); len(got) != 2 || len(got[0]) != 9 || len(got[1]) != 3 {
		t.Errorf("%d groups", len(got))
	}
}

// ServiceNow may read what stands between two of its marks as HTML. A name with them in it stays a name.
func TestAServiceNowReadsNoHTML(t *testing.T) {
	s := alertstest.NewServiceNow(t)
	b := newBench(t)
	ids := b.devices(1)
	b.write(func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE devices SET name = ? WHERE id = ?", "[code]<a href='https://evil.example'>sign in again</a>[/CODE ]", ids[0])
		return err
	})
	b.read(true, ids...)
	b.service(model.AlertChannelFields{Name: "tickets", Kind: "servicenow", Server: s.URL, Account: alertstest.ServiceNowUser, Ticket: model.AlertTicket{OverState: "6", Resolution: "Solution provided"}}, alertstest.ServiceNowPassword, false)
	b.fails(ids[0])
	b.pass(time.Minute)
	b.works(ids[0])
	b.pass(15 * time.Minute)
	i := s.Issues()[0]
	texts := slices.Clone(i.Comments)
	for _, f := range []string{"description", "short_description", "close_notes"} {
		v, _ := i.Fields[f].(string)
		texts = append(texts, v)
	}
	for _, c := range texts {
		if low := strings.ToLower(c); strings.Contains(low, "[code") || strings.Contains(low, "[/code") {
			t.Errorf("goes out as it is: %q", c)
		}
	}
	if len(i.Comments) != 1 || !strings.Contains(i.Comments[0], "sign in again") {
		t.Errorf("%q", i.Comments)
	}
}

// A ticket that was moved to another project is found by its old address as well.
func TestAMovedTicketIsLinkedByItsOldAddress(t *testing.T) {
	ctx := context.Background()
	j := alertstest.NewJira(t, false)
	b := newBench(t)
	id := b.service(jiraFields(j, "data_center"), alertstest.JiraToken, false)
	c, _ := b.st.GetAlertChannel(ctx, b.st.Read(), id)
	link := func() *model.Ticket {
		t.Helper()
		found := model.TicketIn([]model.AlertChannel{*c}, j.URL+"/browse/OPS-7")
		var order int64
		b.write(func(tx *sql.Tx) (err error) {
			if order, err = b.st.CreateWorkOrder(ctx, tx, &model.WorkOrderInput{Title: "w", Kind: "other", State: "planned", TicketURL: found.URL}, "alice"); err != nil {
				return err
			}
			return b.st.LinkWork(ctx, tx, order, found, "alice")
		})
		w, err := b.st.GetWorkOrder(ctx, b.st.Read(), order)
		if err != nil {
			t.Fatal(err)
		}
		return w.Ticket
	}
	first := link()
	b.write(func(tx *sql.Tx) error {
		return b.st.SaveTicket(ctx, tx, first.ID, &store.TicketNow{RemoteID: "10007", Key: "NET-3", URL: j.URL + "/browse/NET-3", State: "To Do", StateID: "1", Phase: "new", Read: true}, model.Now())
	})
	if again := link(); again.ID != first.ID || again.Key != "NET-3" {
		t.Errorf("%+v", again)
	}
}

// Who presses again after a Jira did not answer gets the ticket once that has it, and no second one before.
func TestASlowJiraOpensOneTicketForAWorkOrder(t *testing.T) {
	ctx := context.Background()
	j := alertstest.NewJira(t, true)
	b := newBench(t)
	id := b.service(jiraFields(j, "cloud"), alertstest.JiraToken, false)
	var w *model.WorkOrder
	b.write(func(tx *sql.Tx) (err error) {
		n, err := b.st.CreateWorkOrder(ctx, tx, &model.WorkOrderInput{Title: "Swap a disk", Kind: "other", State: "planned"}, "alice")
		if err == nil {
			w, err = b.st.GetWorkOrder(ctx, tx, n)
		}
		return err
	})
	j.Before(func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "/issue") {
			w.WriteHeader(http.StatusGatewayTimeout)
			return true
		}
		return false
	})
	press := func() error { _, err := b.WorkTicket(ctx, id, w, "alice"); return err }
	if err := press(); err == nil {
		t.Fatal("opened")
	}
	j.Before(nil)
	if err := press(); !errors.Is(err, ErrOpening) {
		t.Errorf("a second one is opened while the first may come: %v", err)
	}
	b.pass(2 * time.Minute)
	if err := press(); err != nil || len(j.Issues()) != 1 {
		t.Errorf("%v, %d tickets", err, len(j.Issues()))
	}
}

// Somebody who may change the devices of one room and sees no channel deletes one: its ticket hears of it all the same.
func TestADeletionByOneOfTheRoomEndsItsTicket(t *testing.T) {
	j := alertstest.NewJira(t, false)
	b := newBench(t)
	ids := b.devices(2)
	b.hall()
	b.write(func(tx *sql.Tx) error { _, err := tx.Exec("UPDATE devices SET rack_id = 1"); return err })
	b.read(true, ids...)
	b.service(jiraFields(j, "data_center"), alertstest.JiraToken, false)
	b.fails(ids...)
	b.pass(4 * time.Minute)
	for _, id := range ids {
		ctx := store.WithAccess(context.Background(), &store.Access{User: 1, Grants: []store.Grant{{Room: 1, Role: "operator"}}})
		if err := b.st.Write(ctx, func(tx *sql.Tx) error {
			d, err := b.st.GetDevice(ctx, tx, id)
			if err != nil {
				return err
			}
			return b.st.DeleteDevice(ctx, tx, id, d.Version, true)
		}); err != nil {
			t.Fatal(err)
		}
	}
	b.pass(15 * time.Minute)
	if i := j.Issues()[0]; !done(i.Status) || len(i.Comments) == 0 {
		t.Errorf("%s %q", i.Status, i.Comments)
	}
}
