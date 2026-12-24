// Package alertstest has a Jira and a ServiceNow for tests, which answer as the makers' own descriptions of their APIs
// say: Jira Cloud as its OpenAPI description of version 3 (dac-static.atlassian.com/cloud/jira/platform), Jira Data
// Center as that of 11.1 and its reference for 9.17 (docs.atlassian.com/software/jira/docs/api/REST), and ServiceNow as
// the reference of its Table API for the release Brazil. Neither has been held against the real thing.
package alertstest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

type obj = map[string]any

// Issue is a ticket in one of them.
type Issue struct {
	ID, Key  string
	Fields   obj
	Status   string
	Comments []string
}

// Service is what the two have in common.
type Service struct {
	*httptest.Server
	mu       sync.Mutex
	issues   []*Issue
	requests []string
	// before is asked of each request, and answers it when it gives true.
	before func(w http.ResponseWriter, r *http.Request) bool
	// lose has the answer to the next opening not arrive.
	lose bool
}

// Issues are the tickets there are.
func (s *Service) Issues() []Issue {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Issue, len(s.issues))
	for i, is := range s.issues {
		out[i] = *is
		out[i].Comments = slices.Clone(is.Comments)
	}
	return out
}

// Requests are the requests so far, as "POST /rest/api/3/issue", and none afterwards.
func (s *Service) Requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.requests
	s.requests = nil
	return out
}

// Before has a function look at each request first, and answer it when it gives true.
func (s *Service) Before(fn func(w http.ResponseWriter, r *http.Request) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.before = fn
}

// Lose opens the next ticket and breaks the connection before it is answered.
func (s *Service) Lose() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lose = true
}

// Move puts a ticket into a state, as a person does, and Delete takes one away.
func (s *Service) Move(key, state string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.find(key).Status = state
}

func (s *Service) Delete(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.issues = slices.DeleteFunc(s.issues, func(i *Issue) bool { return i.Key == key })
}

func (s *Service) find(id string) *Issue {
	for _, i := range s.issues {
		if i.ID == id || strings.EqualFold(i.Key, id) {
			return i
		}
	}
	return nil
}

func say(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

// begin notes a request and asks before; it is false when that answered.
func (s *Service) begin(w http.ResponseWriter, r *http.Request) bool {
	s.requests = append(s.requests, r.Method+" "+r.URL.Path)
	return s.before == nil || !s.before(w, r)
}

// lost breaks off a connection when that was asked for.
func (s *Service) lost(w http.ResponseWriter) bool {
	if !s.lose {
		return false
	}
	s.lose = false
	if c, _, err := w.(http.Hijacker).Hijack(); err == nil {
		c.Close()
	}
	return true
}

// Jira is a Jira with the project OPS, whose tickets are Tasks.
type Jira struct {
	Service
	cloud bool
	// Without are fields that its project has on no screen.
	Without []string
}

// The states of a Jira's workflow with their ids and categories, and to which each leads.
var jiraStates = map[string][3]string{"To Do": {"10000", "new"}, "In Progress": {"3", "indeterminate"}, "Done": {"10001", "done"}}

// Priorities are those of the Jira.
var priorities = []string{"Highest", "High", "Medium", "Low", "Lowest"}

// JiraToken signs in to the Jiras, in the cloud with the address JiraUser.
const (
	JiraUser  = "ops@example.com"
	JiraToken = "made-up-jira-token"
)

// NewJira starts one of the cloud or of a data center.
func NewJira(t testing.TB, cloud bool) *Jira {
	j := &Jira{cloud: cloud}
	j.Server = httptest.NewServer(http.HandlerFunc(j.serve))
	t.Cleanup(j.Close)
	return j
}

func wrong(messages []string, fields obj) obj {
	if messages == nil {
		messages = []string{}
	}
	if fields == nil {
		fields = obj{}
	}
	return obj{"errorMessages": messages, "errors": fields}
}

var issuePath = regexp.MustCompile(`^/issue/([A-Za-z0-9-]+)(/comment|/transitions)?$`)

func (j *Jira) serve(w http.ResponseWriter, r *http.Request) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.begin(w, r) {
		return
	}
	version := "2"
	if j.cloud {
		version = "3"
	}
	path, ok := strings.CutPrefix(r.URL.Path, "/rest/api/"+version)
	if !ok {
		say(w, 404, nil)
		return
	}
	user, password, isBasic := r.BasicAuth()
	if j.cloud && (!isBasic || user != JiraUser || password != JiraToken) || !j.cloud && r.Header.Get("Authorization") != "Bearer "+JiraToken {
		say(w, 401, wrong([]string{"You are not authenticated. Authentication required to perform this operation."}, nil))
		return
	}
	var body obj
	if b, _ := io.ReadAll(r.Body); len(b) > 0 {
		if json.Unmarshal(b, &body) != nil || r.Header.Get("Content-Type") != "application/json" {
			say(w, 400, wrong([]string{"Invalid request payload."}, nil))
			return
		}
	}
	if m := issuePath.FindStringSubmatch(path); m != nil && m[1] != "bulkfetch" && m[1] != "createmeta" {
		j.issue(w, r, m[1], m[2], body)
		return
	}
	named := func(names ...string) []obj {
		var out []obj
		for i, n := range names {
			out = append(out, obj{"id": strconv.Itoa(i + 1), "name": n})
		}
		return out
	}
	switch r.Method + " " + path {
	case "POST /issue":
		j.create(w, body)
	case "GET /myself":
		say(w, 200, obj{"accountId": "5b10a2844c20165700ede21g", "name": "dcimsum", "displayName": "dcimsum bot", "active": true})
	case "GET /project":
		if j.cloud {
			say(w, 410, wrong([]string{"This was removed."}, nil))
			return
		}
		say(w, 200, []obj{{"id": "10000", "key": "OPS", "name": "Operations"}, {"id": "10001", "key": "NET", "name": "Network"}})
	case "GET /project/search":
		say(w, 200, obj{"isLast": true, "maxResults": 100, "startAt": 0, "total": 2, "values": []obj{{"id": "10000", "key": "OPS", "name": "Operations"}, {"id": "10001", "key": "NET", "name": "Network"}}})
	case "GET /priority":
		say(w, 200, named(priorities...))
	case "GET /priority/search":
		say(w, 200, obj{"isLast": true, "values": named(priorities...)})
	case "GET /resolution":
		say(w, 200, named("Done", "Won't Do", "Duplicate"))
	case "GET /issue/createmeta/OPS/issuetypes":
		types := []obj{{"id": "10001", "name": "Task", "subtask": false}, {"id": "10002", "name": "Sub-task", "subtask": true}}
		if j.cloud {
			say(w, 200, obj{"issueTypes": types, "maxResults": 50, "startAt": 0, "total": 2})
		} else {
			say(w, 200, obj{"values": types, "last": true, "size": 2, "start": 0, "total": 2})
		}
	case "GET /project/OPS/statuses":
		say(w, 200, []obj{{"id": "10001", "name": "Task", "subtask": false, "statuses": named("To Do", "In Progress", "Done")}})
	case "GET /user/assignable/search":
		say(w, 200, []obj{{"accountId": "5b10ac8d82e05b22cc7d4ef5", "name": "alice", "displayName": "Alice"}})
	case "POST /issue/bulkfetch":
		var found []obj
		for _, id := range body["issueIdsOrKeys"].([]any) {
			if i := j.find(id.(string)); i != nil {
				found = append(found, j.shown(i))
			}
		}
		say(w, 200, obj{"expand": "schema,names", "issueErrors": []obj{}, "issues": found})
	case "POST /search/jql", "POST /search":
		if j.cloud != (path == "/search/jql") {
			say(w, 410, wrong([]string{"The requested API has been removed."}, nil))
			return
		}
		j.search(w, body)
	default:
		say(w, 404, wrong(nil, nil))
	}
}

func (j *Jira) shown(i *Issue) obj {
	st := jiraStates[i.Status]
	return obj{"id": i.ID, "key": i.Key, "self": j.URL + "/rest/api/2/issue/" + i.ID,
		"fields": obj{"status": obj{"id": st[0], "name": i.Status, "statusCategory": obj{"id": 1, "key": st[1], "name": i.Status}}}}
}

var (
	byLabel = regexp.MustCompile(`^project = "OPS" AND labels = "([a-z0-9-]+)"$`)
	byIDs   = regexp.MustCompile(`^id in \(([A-Z0-9, -]+)\)$`)
)

func (j *Jira) search(w http.ResponseWriter, body obj) {
	jql, _ := body["jql"].(string)
	var found []obj
	if m := byLabel.FindStringSubmatch(jql); m != nil {
		for _, i := range j.issues {
			if labels, _ := i.Fields["labels"].([]any); slices.Contains(labels, any(m[1])) {
				found = append(found, j.shown(i))
			}
		}
	} else if m := byIDs.FindStringSubmatch(jql); m != nil {
		for id := range strings.SplitSeq(m[1], ", ") {
			if i := j.find(id); i != nil {
				found = append(found, j.shown(i))
			} else if body["validateQuery"] != false {
				say(w, 400, wrong([]string{fmt.Sprintf("Issue does not exist or you do not have permission to see it: %s", id)}, nil))
				return
			}
		}
	} else {
		say(w, 400, wrong([]string{"Error in the JQL Query: " + jql}, nil))
		return
	}
	say(w, 200, obj{"issues": found, "maxResults": 50, "startAt": 0, "total": len(found)})
}

func name(v any) string {
	m, _ := v.(map[string]any)
	s, _ := m["name"].(string)
	return s
}

func (j *Jira) create(w http.ResponseWriter, body obj) {
	f, _ := body["fields"].(map[string]any)
	bad := obj{}
	if p, _ := f["project"].(map[string]any); p["key"] != "OPS" {
		bad["project"] = "valid project is required"
	}
	if name(f["issuetype"]) != "Task" {
		bad["issuetype"] = "Specify a valid issue type"
	}
	if s, _ := f["summary"].(string); s == "" || len(s) > 255 || strings.Contains(s, "\n") {
		bad["summary"] = "You must specify a summary of the issue."
	}
	doc, isDoc := f["description"].(map[string]any)
	if _, isText := f["description"].(string); j.cloud && (!isDoc || doc["type"] != "doc" || doc["version"] != 1.0) || !j.cloud && !isText {
		bad["description"] = "Operation value must be an Atlassian Document"
	}
	if p, ok := f["priority"]; ok && !slices.Contains(priorities, name(p)) {
		bad["priority"] = "The priority selected is invalid."
	}
	if a, ok := f["assignee"].(map[string]any); ok && (j.cloud && a["id"] != "5b10ac8d82e05b22cc7d4ef5" || !j.cloud && a["name"] != "alice") {
		bad["assignee"] = "Specify a valid value for assignee"
	}
	for _, k := range j.Without {
		if _, ok := f[k]; ok {
			bad[k] = "Field '" + k + "' cannot be set. It is not on the appropriate screen, or unknown."
		}
	}
	if len(bad) > 0 {
		if _, early := bad["priority"]; early && !j.cloud {
			// As a Data Center of 10.3 does: what else is wrong is said once this is right.
			bad = obj{"priority": bad["priority"]}
		}
		say(w, 400, wrong(nil, bad))
		return
	}
	n := len(j.issues) + 1
	i := &Issue{ID: strconv.Itoa(20000 + n), Key: "OPS-" + strconv.Itoa(n), Fields: f, Status: "To Do"}
	j.issues = append(j.issues, i)
	if j.lost(w) {
		return
	}
	say(w, 201, obj{"id": i.ID, "key": i.Key, "self": j.URL + "/rest/api/2/issue/" + i.ID})
}

func (j *Jira) issue(w http.ResponseWriter, r *http.Request, id, part string, body obj) {
	i := j.find(id)
	if i == nil {
		say(w, 404, wrong([]string{"Issue does not exist or you do not have permission to see it."}, nil))
		return
	}
	switch r.Method + " " + part {
	case "GET ":
		say(w, 200, j.shown(i))
	case "PUT ":
		for k, v := range body["fields"].(map[string]any) {
			i.Fields[k] = v
		}
		w.WriteHeader(204)
	case "POST /comment":
		text, isText := body["body"].(string)
		if !isText {
			b, _ := json.Marshal(body["body"])
			text = string(b)
		}
		if j.cloud == isText {
			say(w, 400, wrong([]string{"Comment body is not valid!"}, nil))
			return
		}
		i.Comments = append(i.Comments, text)
		say(w, 201, obj{"id": "10000"})
	case "GET /transitions":
		// From each state to the two others; what is done asks for a resolution.
		var out []obj
		for _, to := range []string{"To Do", "In Progress", "Done"} {
			if to == i.Status {
				continue
			}
			st := jiraStates[to]
			t := obj{"id": "1" + st[0], "name": "Go to " + to, "to": obj{"id": st[0], "name": to, "statusCategory": obj{"key": st[1]}}, "fields": obj{}}
			if to == "Done" {
				t["fields"] = obj{"resolution": obj{"required": true, "hasDefaultValue": false, "allowedValues": []obj{{"name": "Won't Do"}, {"name": "Done"}}}}
			}
			out = append(out, t)
		}
		say(w, 200, obj{"expand": "transitions", "transitions": out})
	case "POST /transitions":
		t, _ := body["transition"].(map[string]any)
		for to, st := range jiraStates {
			if t["id"] != "1"+st[0] || to == i.Status {
				continue
			}
			f, _ := body["fields"].(map[string]any)
			if to == "Done" && name(f["resolution"]) == "" {
				say(w, 400, wrong(nil, obj{"resolution": "Resolution is required."}))
				return
			}
			i.Status = to
			if to == "Done" {
				i.Fields["resolution"] = name(f["resolution"])
			}
			w.WriteHeader(204)
			return
		}
		say(w, 400, wrong([]string{"It seems that you have tried to perform an illegal workflow operation."}, nil))
	default:
		say(w, 405, nil)
	}
}

// ServiceNow is a ServiceNow with incidents.
type ServiceNow struct {
	Service
}

// ServiceNowUser and ServiceNowPassword sign in to it, and so does ServiceNowKey alone.
const (
	ServiceNowUser     = "dcimsum"
	ServiceNowPassword = "made-up-snow-password"
	ServiceNowKey      = "now_made-up-key"
	// Facilities is the id of its one group.
	Facilities = "287ebd7da9fe198100f92cc8d1d2154e"
)

// NewServiceNow starts one.
func NewServiceNow(t testing.TB) *ServiceNow {
	s := &ServiceNow{}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

var snowStates = [][2]string{{"1", "New"}, {"2", "In Progress"}, {"3", "On Hold"}, {"6", "Resolved"}, {"7", "Closed"}, {"8", "Canceled"}}

func refused(message, detail string) obj {
	return obj{"error": obj{"message": message, "detail": detail}, "status": "failure"}
}

// fits is whether a record is one of those a query asks for: conditions that are all to hold, some of them in
// groups of which one has to.
func fits(query string, record func(field string) string) bool {
	for or := range strings.SplitSeq(strings.ReplaceAll(query, "^OR", "\x00"), "^") {
		any := false
		for _, c := range strings.Split(or, "\x00") {
			switch {
			case strings.HasPrefix(c, "ORDERBY"), strings.HasPrefix(c, "DERBY"):
				any = true
			case strings.Contains(c, "LIKE"):
				f, v, _ := strings.Cut(c, "LIKE")
				any = any || strings.Contains(strings.ToLower(record(f)), strings.ToLower(v))
			case strings.Contains(c, "IN") && !strings.Contains(c, "="):
				f, v, _ := strings.Cut(c, "IN")
				any = any || slices.Contains(strings.Split(v, ","), record(f))
			default:
				f, v, _ := strings.Cut(c, "=")
				any = any || record(f) == v
			}
		}
		if !any {
			return false
		}
	}
	return true
}

func (s *ServiceNow) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.begin(w, r) {
		return
	}
	user, password, ok := r.BasicAuth()
	if !(ok && user == ServiceNowUser && password == ServiceNowPassword) && r.Header.Get("x-sn-apikey") != ServiceNowKey {
		say(w, 401, refused("User Not Authenticated", "Required to provide Auth information"))
		return
	}
	table, id, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/api/now/table/"), "/")
	q := r.URL.Query()
	list := func(rows []obj) {
		out := []obj{}
		for _, row := range rows {
			if fits(q.Get("sysparm_query"), func(f string) string { v, _ := row[f].(string); return v }) {
				out = append(out, row)
			}
		}
		say(w, 200, obj{"result": out})
	}
	switch table {
	case "sys_user_group":
		list([]obj{{"sys_id": Facilities, "name": "Facilities", "active": "true"}})
		return
	case "sys_user":
		if q.Get("sysparm_query") == "sys_id=javascript:gs.getUserID()" {
			say(w, 200, obj{"result": []obj{{"sys_id": "6816f79cc0a8016401c5a33be04be441", "name": "dcimsum", "user_name": "dcimsum"}}})
			return
		}
		list([]obj{{"sys_id": "5137153cc611227c000bbd1bd8cd2005", "name": "Fred Luddy", "user_name": "fred", "active": "true"}})
		return
	case "sys_choice":
		var rows []obj
		for _, st := range snowStates {
			rows = append(rows, obj{"name": "incident", "element": "state", "inactive": "false", "language": "en", "value": st[0], "label": st[1]})
		}
		for _, c := range []string{"Solution provided", "Workaround provided"} {
			rows = append(rows, obj{"name": "incident", "element": "close_code", "inactive": "false", "language": "en", "value": c, "label": c})
		}
		list(rows)
		return
	case "incident":
	default:
		say(w, 400, refused("Invalid table "+table, ""))
		return
	}
	var body obj
	if b, _ := io.ReadAll(r.Body); len(b) > 0 {
		if json.Unmarshal(b, &body) != nil {
			say(w, 400, refused("Exception while reading request", ""))
			return
		}
	}
	switch r.Method {
	case "GET":
		out := []obj{}
		most, _ := strconv.Atoi(q.Get("sysparm_limit"))
		for _, i := range s.issues {
			if len(out) < most && fits(q.Get("sysparm_query"), func(f string) string {
				switch f {
				case "sys_id":
					return i.ID
				case "number":
					return i.Key
				}
				v, _ := i.Fields[f].(string)
				return v
			}) {
				out = append(out, s.shown(i))
			}
		}
		if len(out) == 0 {
			// As it answers when no record fits.
			say(w, 404, refused("No Record found", "Record doesn't exist or ACL restricts the record retrieval"))
			return
		}
		say(w, 200, obj{"result": out})
	case "POST":
		n := len(s.issues) + 1
		i := &Issue{ID: fmt.Sprintf("%032x", int64(0xc537bae64f41)+int64(n)), Key: fmt.Sprintf("INC%07d", 10000+n), Fields: obj{}, Status: "1"}
		s.issues = append(s.issues, i)
		s.put(i, body)
		if s.lost(w) {
			return
		}
		say(w, 201, obj{"result": s.shown(i)})
	case "PATCH":
		i := s.find(id)
		if i == nil {
			say(w, 404, refused("No Record found", "Record doesn't exist or ACL restricts the record retrieval"))
			return
		}
		if st, _ := body["state"].(string); st == "6" && (body["close_notes"] == nil || !slices.Contains([]any{"Solution provided", "Workaround provided"}, body["close_code"])) {
			say(w, 403, refused("Operation Failed", "Data Policy Exception: The following fields are mandatory: Resolution code"))
			return
		}
		s.put(i, body)
		say(w, 200, obj{"result": s.shown(i)})
	}
}

// put sets the fields of a record. Its priority follows from its impact and its urgency, and a work note is one of many.
func (s *ServiceNow) put(i *Issue, body obj) {
	for k, v := range body {
		switch k {
		case "work_notes":
			i.Comments = append(i.Comments, v.(string))
		case "state":
			i.Status = v.(string)
		default:
			i.Fields[k] = v
		}
	}
	weight := func(k string) int { n, _ := strconv.Atoi(fmt.Sprint(i.Fields[k])); return n }
	if a, b := weight("impact"), weight("urgency"); a > 0 && b > 0 {
		i.Fields["priority"] = strconv.Itoa(min(max(a+b-1, 1), 4))
	}
}

func (s *ServiceNow) shown(i *Issue) obj {
	label, active := i.Status, "true"
	for _, st := range snowStates {
		if st[0] == i.Status {
			label = st[1]
		}
	}
	if i.Status == "7" || i.Status == "8" {
		active = "false"
	}
	both := func(value, shown string) obj { return obj{"value": value, "display_value": shown} }
	return obj{"sys_id": both(i.ID, i.ID), "number": both(i.Key, i.Key), "state": both(i.Status, label), "active": both(active, active)}
}
