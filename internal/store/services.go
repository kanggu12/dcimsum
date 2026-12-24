package store

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// What the kinds of channel take that go to a service by its own API.

var (
	// A chat by its id, which is negative for a group, or the name of a public one, and a topic of a forum.
	telegramChat = regexp.MustCompile(`^(-?[0-9]{1,20}|@[A-Za-z][A-Za-z0-9_]{3,31})(/[0-9]{1,15})?$`)
	ntfyTopic    = regexp.MustCompile(`^[-_A-Za-z0-9]{1,64}$`)
	jiraProject  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,99}$`)
	snowTable    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,79}$`)
	snowPriority = regexp.MustCompile(`^[1-3]-[1-3]$`)
)

// maxFields is how long the JSON of a ticket's own fields may be.
const maxFields = 8000

// tidyService checks what a kind takes of these fields and empties the others.
func tidyService(in *model.AlertChannelFields) error {
	invalid := func(field, detail string) error { return &FieldError{Code: "invalid", Field: field, Detail: detail} }
	required := func(field, detail string) error { return &FieldError{Code: "required", Field: field, Detail: detail} }
	in.Server = strings.TrimRight(strings.TrimSpace(in.Server), "/")
	in.Account, in.Target = strings.TrimSpace(in.Account), strings.TrimSpace(in.Target)
	if in.TargetName = strings.TrimSpace(in.TargetName); in.Kind != "telegram" || in.TargetName == in.Target {
		in.TargetName = ""
	}
	switch in.Kind {
	case "telegram":
		if in.Target == "" {
			return required("target", "the chat is missing")
		}
		if !telegramChat.MatchString(in.Target) {
			return invalid("target", "a chat is a number such as -1001234567890, or a public name such as @ops")
		}
		in.Account, in.Ticket = "", model.AlertTicket{}
	case "ntfy":
		if in.Target == "" {
			return required("target", "the topic is missing")
		}
		if !ntfyTopic.MatchString(in.Target) {
			return invalid("target", "a topic has letters, digits, - and _, 64 at most")
		}
		in.Account, in.Ticket = "", model.AlertTicket{}
	case "pagerduty":
		in.Account, in.Target, in.Ticket = "", "", model.AlertTicket{}
	case "jira", "servicenow":
		if in.Server == "" {
			return required("server", "the address of the server is missing")
		}
		in.Target = ""
		return tidyTicket(in)
	default:
		in.Server, in.Account, in.Target, in.Ticket = "", "", "", model.AlertTicket{}
	}
	return nil
}

// tidyTicket is tidyService for what the tickets of a Jira and a ServiceNow are like.
func tidyTicket(in *model.AlertChannelFields) error {
	t := &in.Ticket
	invalid := func(field, detail string) error {
		return &FieldError{Code: "invalid", Field: "ticket." + field, Detail: detail}
	}
	for _, s := range []*string{&t.Project, &t.Type, &t.PriorityCritical, &t.PriorityWarning, &t.Assignee, &t.AssigneeName, &t.Group, &t.GroupName, &t.OverState, &t.Resolution} {
		*s = strings.TrimSpace(*s)
		if strings.ContainsFunc(*s, hidden) {
			return invalid("type", "a name has a line break or another character that does not show")
		}
	}
	if t.SameHours == 0 {
		t.SameHours = 24
	}
	if len(t.Fields) > 0 {
		if b, err := json.Marshal(t.Fields); err != nil || len(b) > maxFields {
			return invalid("fields", "the fields are too long")
		}
	}
	if in.Kind == "servicenow" {
		t.Edition, t.Project, t.Labels = "", "", nil
		if t.Type == "" {
			t.Type = "incident"
		}
		if !snowTable.MatchString(t.Type) {
			return invalid("type", "a table has small letters, digits and _")
		}
		for field, p := range map[string]string{"priority_critical": t.PriorityCritical, "priority_warning": t.PriorityWarning} {
			if p != "" && !snowPriority.MatchString(p) {
				return invalid(field, "a priority is impact and urgency from 1 to 3, as 1-2")
			}
		}
		return nil
	}
	if t.Edition == "" {
		t.Edition = "data_center"
		if model.JiraCloud(in.Server) {
			t.Edition = "cloud"
		}
	}
	if t.Edition == "cloud" && in.Account == "" {
		return &FieldError{Code: "required", Field: "account", Detail: "the email address of the account that the API token is of is missing"}
	}
	t.Group, t.GroupName = "", ""
	switch {
	case t.Project == "":
		return &FieldError{Code: "required", Field: "ticket.project", Detail: "the project is missing"}
	case !jiraProject.MatchString(t.Project):
		return invalid("project", "this is not the key of a project, such as OPS")
	case t.Type == "":
		return &FieldError{Code: "required", Field: "ticket.type", Detail: "the type of issue is missing"}
	}
	t.Project = strings.ToUpper(t.Project)
	for i, l := range t.Labels {
		if t.Labels[i] = strings.TrimSpace(l); strings.ContainsAny(t.Labels[i], " \t") || len(l) > 255 {
			return invalid("labels", "a label of a Jira has no spaces in it")
		}
	}
	t.Labels = slices.DeleteFunc(slices.Compact(t.Labels), func(l string) bool { return l == "" })
	return nil
}
