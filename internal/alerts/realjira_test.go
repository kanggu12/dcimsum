//go:build jira

package alerts

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// realJira is a Jira Data Center that was just set up, with a project OPS and the personal access token of its admin.
type realJira struct {
	t          *testing.T
	url, token string
	// revoke ends the token.
	revoke func()
}

func (j *realJira) do(method, path string, body, into any) int {
	j.t.Helper()
	var in io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		in = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, j.url+"/rest/api/2"+path, in)
	req.Header.Set("Authorization", "Bearer "+j.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		j.t.Fatal(err)
	}
	defer res.Body.Close()
	said, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 300 && into != nil {
		j.t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, said)
	}
	if into != nil {
		if err := json.Unmarshal(said, into); err != nil {
			j.t.Fatal(err)
		}
	}
	return res.StatusCode
}

// realIssue is what is looked at of an issue over there.
type realIssue struct {
	Key    string
	Fields struct {
		Summary, Description string
		Labels               []string
		Status, Priority     struct{ Name string }
		Resolution, Assignee *struct{ Name string }
		Comment              struct{ Comments []struct{ Body string } }
	}
}

func (j *realJira) issue(key string) *realIssue {
	j.t.Helper()
	var i realIssue
	j.do("GET", "/issue/"+key, nil, &i)
	return &i
}

func (j *realJira) move(key, state string) {
	j.t.Helper()
	var v struct {
		Transitions []struct {
			ID string
			To struct{ Name string }
		}
	}
	j.do("GET", "/issue/"+key+"/transitions", nil, &v)
	for _, x := range v.Transitions {
		if x.To.Name == state {
			j.do("POST", "/issue/"+key+"/transitions", map[string]any{"transition": map[string]any{"id": x.ID}}, nil)
			return
		}
	}
	j.t.Fatalf("no way to %s: %+v", state, v)
}

// setUp takes a Jira that was never started before through the pages of its setup, makes the project and a token.
func (j *realJira) setUp(license string) {
	j.t.Helper()
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar, Timeout: 5 * time.Minute}
	base, _ := url.Parse(j.url)
	// It starts for a minute or two, and answers its first page for one more.
	started := false
	for range 120 {
		if res, err := browser.Get(j.url + "/"); err == nil {
			res.Body.Close()
			if started = res.StatusCode == 200 && strings.Contains(res.Request.URL.Path, "/Setup"); started {
				break
			}
		}
		time.Sleep(3 * time.Second)
	}
	if !started {
		j.t.Fatal("Jira did not start")
	}
	const password = "made-up-password"
	for _, page := range []struct {
		path, next string
		form       url.Values
	}{
		{"SetupApplicationProperties", "SetupLicense", url.Values{"title": {"Jira"}, "mode": {"private"}, "baseURL": {j.url}, "nextStep": {"true"}}},
		{"SetupLicense", "SetupAdminAccount", url.Values{"setupLicenseKey": {license}}},
		{"SetupAdminAccount", "", url.Values{"fullname": {"Admin"}, "email": {"admin@example.com"}, "username": {"admin"}, "password": {password}, "confirm": {password}}},
		{"SetupMailNotifications", "Welcome", url.Values{"noemail": {"true"}}},
	} {
		for _, c := range jar.Cookies(base) {
			if c.Name == "atlassian.xsrf.token" {
				page.form.Set("atl_token", c.Value)
			}
		}
		res, err := browser.PostForm(j.url+"/secure/"+page.path+".jspa", page.form)
		if err != nil {
			j.t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 200 || !strings.Contains(res.Request.URL.Path, page.next) {
			j.t.Fatalf("%s: %d, at %s", page.path, res.StatusCode, res.Request.URL.Path)
		}
	}
	ask := func(path string, body, into any) {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest("POST", j.url+path, bytes.NewReader(b))
		req.SetBasicAuth("admin", password)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			j.t.Fatal(err)
		}
		defer res.Body.Close()
		said, _ := io.ReadAll(res.Body)
		if res.StatusCode != 201 {
			j.t.Fatalf("%s: %d %s", path, res.StatusCode, said)
		}
		_ = json.Unmarshal(said, into)
	}
	var made struct {
		ID       int64
		RawToken string
	}
	ask("/rest/api/2/project", map[string]any{"key": "OPS", "name": "Operations", "projectTypeKey": "software", "projectTemplateKey": "com.pyxis.greenhopper.jira:basic-software-development-template", "lead": "admin"}, &made)
	ask("/rest/pat/latest/tokens", map[string]any{"name": "dcimsum", "expirationDuration": 1}, &made)
	j.token = made.RawToken
	j.revoke = func() {
		req, _ := http.NewRequest("DELETE", fmt.Sprintf("%s/rest/pat/latest/tokens/%d", j.url, made.ID), nil)
		req.SetBasicAuth("admin", password)
		res, err := http.DefaultClient.Do(req)
		if err != nil || res.StatusCode != 204 {
			j.t.Fatalf("the token was not revoked: %v %v", res, err)
		}
		res.Body.Close()
	}
	var is struct{ Version string }
	j.do("GET", "/serverInfo", nil, &is)
	j.t.Log("Jira", is.Version)
}

// A Jira Data Center of its own, which scripts/jiratest.sh starts: every request that a channel makes of one, and what
// is there afterwards.
func TestRealJira(t *testing.T) {
	j := &realJira{t: t, url: os.Getenv("DCIMSUM_LAB_JIRA")}
	if j.url == "" {
		t.Skip("scripts/jiratest.sh starts one")
	}
	j.setUp(os.Getenv("DCIMSUM_LAB_JIRA_LICENSE"))
	ctx := context.Background()
	b := newBench(t)
	f := model.AlertChannelFields{Name: "tickets", Kind: "jira", Server: j.url, Ticket: model.AlertTicket{Edition: "data_center", Project: "OPS", Type: "Task",
		PriorityCritical: "Highest", PriorityWarning: "Medium", Assignee: "admin", Labels: []string{"dc"}, OverState: "Done"}}
	secret := vault.ChannelSecret{Secret: j.token}

	t.Run("choices", func(t *testing.T) {
		got, r := b.Choices(ctx, &model.AlertChannel{AlertChannelFields: f}, secret, "")
		if r.Error != "" {
			t.Fatalf("%+v", r)
		}
		has := func(l []model.TicketChoice, v string) bool {
			return slices.ContainsFunc(l, func(c model.TicketChoice) bool { return c.Value == v })
		}
		if got.Account == "" || !has(got.Projects, "OPS") || !has(got.Types, "Task") || has(got.Types, "Sub-task") || !has(got.Priorities, "Highest") || !has(got.States, "Done") || !has(got.Assignees, "admin") || !has(got.Resolution, "Done") {
			t.Errorf("%+v", got)
		}
		if _, r = b.Choices(ctx, &model.AlertChannel{AlertChannelFields: f}, vault.ChannelSecret{Secret: "wrong"}, ""); r.Error != "auth" {
			t.Errorf("a wrong token: %+v", r)
		}
	})

	ids := b.devices(3)
	b.read(true, ids...)
	id := b.service(f, j.token, false)
	c, err := b.st.GetAlertChannel(ctx, b.st.Read(), id)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("a test ticket", func(t *testing.T) {
		r := b.Try(ctx, c, secret)
		if r.Error != "" || r.Ticket == nil || r.Detail != "" {
			t.Fatalf("%+v", r)
		}
		if i := j.issue(r.Ticket.Key); i.Fields.Status.Name != "Done" || i.Fields.Priority.Name == "" {
			t.Errorf("%+v", i)
		}
		wrong := *c
		wrong.Ticket.Project = "NOPE"
		if r = b.Try(ctx, &wrong, secret); r.Error != "recipient" {
			t.Errorf("a project that is not there: %+v", r)
		}
		wrong = *c
		wrong.Ticket.PriorityWarning, wrong.Ticket.PriorityCritical, wrong.Ticket.Assignee = "Nope", "Nope", "nobody"
		if r = b.Try(ctx, &wrong, secret); r.Error != "" || !strings.Contains(r.Detail, "opened without some fields") {
			t.Errorf("fields it does not take: %+v", r)
		}
	})

	key := ""
	t.Run("from beginning to end", func(t *testing.T) {
		b.fails(ids[0])
		b.pass(time.Minute)
		issue := b.issues()[0]
		if len(issue.Tickets) != 1 || issue.Tickets[0].State != "To Do" || issue.Tickets[0].Phase != "new" {
			t.Fatalf("%+v, log %+v", issue.Tickets, b.log())
		}
		key = issue.Tickets[0].Key
		i := j.issue(key)
		if i.Fields.Summary != "Warning: cn001 SSH collection failed, Connection failed" || i.Fields.Priority.Name != "Medium" || i.Fields.Assignee == nil || i.Fields.Assignee.Name != "admin" || !slices.Contains(i.Fields.Labels, "dc") || len(i.Fields.Labels) != 2 {
			t.Errorf("%+v", i.Fields)
		}
		b.fails(ids[0])
		b.pass(4 * time.Minute)
		b.ack(issue.ID, "alice")
		b.pass(4 * time.Minute)
		j.move(key, "In Progress")
		b.pass(6 * time.Minute)
		if got := b.issues()[0].Tickets[0]; got.State != "In Progress" || got.Phase != "doing" {
			t.Errorf("read back: %+v", got)
		}
		b.works(ids[0])
		b.pass(15 * time.Minute)
		i = j.issue(key)
		if n := i.Fields.Comment.Comments; len(n) != 3 || !strings.Contains(n[0].Body, "Now critical") || !strings.Contains(n[1].Body, "Acknowledged by alice") || !strings.Contains(n[2].Body, "Resolved") || i.Fields.Status.Name != "Done" || i.Fields.Priority.Name != "Highest" {
			t.Errorf("%+v", i.Fields)
		}
	})

	t.Run("back again", func(t *testing.T) {
		b.fails(ids[0])
		b.pass(2 * time.Minute)
		if i := j.issue(key); i.Fields.Status.Name != "In Progress" || len(i.Fields.Comment.Comments) != 4 {
			t.Errorf("%+v", i.Fields)
		}
		if last := b.issues(); last[len(last)-1].Tickets[0].Key != key {
			t.Errorf("another ticket: %+v", last[len(last)-1].Tickets)
		}
	})

	t.Run("a mark is found, and what was deleted is known", func(t *testing.T) {
		mark := ""
		for _, l := range j.issue(key).Fields.Labels {
			if strings.HasPrefix(l, "dcimsum-") {
				mark = l
			}
		}
		with := b.sender.of(&Delivery{Channel: c, Secret: secret, Zone: time.UTC})
		found, out := with.find(ctx, mark)
		if out.Error != "" || found == nil || found.Key != key {
			t.Errorf("%s: %+v %+v", mark, found, out)
		}
		b.fails(ids[1])
		b.pass(time.Minute)
		all := b.issues()
		other := all[len(all)-1].Tickets[0]
		if code := j.do("DELETE", "/issue/"+other.Key, nil, nil); code != 204 {
			t.Fatalf("not deleted: %d", code)
		}
		b.pass(11 * time.Minute)
		all = b.issues()
		if got := all[len(all)-1].Tickets; len(got) != 1 || !got[0].Gone {
			t.Errorf("a deleted ticket: %+v", got)
		}
		if got := all[len(all)-2].Tickets; got[0].State != "In Progress" {
			t.Errorf("the one beside it: %+v", got)
		}
	})

	t.Run("names are words", func(t *testing.T) {
		text := "cn_01 *x* {code} [a|https://b.example] !pic.png! h1. ~admin @admin \\ -- {color:red}"
		var w *model.WorkOrder
		b.write(func(tx *sql.Tx) (err error) {
			n, err := b.st.CreateWorkOrder(ctx, tx, &model.WorkOrderInput{Title: "Install gpu09", Kind: "install", State: "planned", Notes: text}, "alice")
			if err == nil {
				w, err = b.st.GetWorkOrder(ctx, tx, n)
			}
			return err
		})
		got, err := b.WorkTicket(ctx, id, w, "alice")
		if err != nil {
			t.Fatal(err)
		}
		var i struct {
			RenderedFields struct{ Description string }
		}
		j.do("GET", "/issue/"+got.Key+"?expand=renderedFields", nil, &i)
		said := html.UnescapeString(i.RenderedFields.Description)
		for _, no := range []string{"<b>", "<pre", "<img", "<h1", "<font", "user-hover", "b.example\" "} {
			if strings.Contains(i.RenderedFields.Description, no) {
				t.Errorf("%s in %s", no, said)
			}
		}
		for _, yes := range []string{"cn_01 *x* {code} [a|https://b.example] !pic.png! h1. ~admin @admin \\ -- {color:red}"} {
			if !strings.Contains(said, yes) {
				t.Errorf("no %s in %s", yes, said)
			}
		}
	})
	for _, l := range b.log() {
		if l.State != "sent" || l.Detail != "" {
			t.Errorf("%s", fmt.Sprintf("%+v", l))
		}
	}

	t.Run("a device that is deleted ends its ticket", func(t *testing.T) {
		b.fails(ids[2])
		b.pass(time.Minute)
		all := b.issues()
		key := all[len(all)-1].Tickets[0].Key
		b.drop(ids[2])
		b.pass(2 * time.Minute)
		if i := j.issue(key); i.Fields.Status.Name != "Done" || len(i.Fields.Comment.Comments) != 1 || !strings.Contains(i.Fields.Comment.Comments[0].Body, "Deleted in dcimsum") {
			t.Errorf("%+v", i.Fields)
		}
	})

	// The last, as nothing is asked of it with this token after.
	t.Run("a token that ended", func(t *testing.T) {
		all := b.issues()
		var last model.Issue
		for _, i := range all {
			if len(i.Tickets) == 1 && !i.Tickets[0].Gone && i.Tickets[0].State != "Done" {
				last = i
			}
		}
		if last.ID == 0 {
			t.Fatal("no ticket is open")
		}
		j.revoke()
		for _, path := range []string{"/issue/" + last.Tickets[0].Key, "/myself", "/project", "/search?jql=project=OPS"} {
			t.Logf("GET %s: %d", path, j.do("GET", path, nil, nil))
		}
		b.pass(30 * time.Minute)
		c, _ := b.st.GetAlertChannel(ctx, b.st.Read(), id)
		if tk := b.issues()[slices.IndexFunc(all, func(i model.Issue) bool { return i.ID == last.ID })].Tickets[0]; tk.Gone || c.ReadError != "auth" {
			t.Errorf("gone %v, the channel says %q %q", tk.Gone, c.ReadError, c.ReadDetail)
		}
	})
}
