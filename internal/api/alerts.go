package api

import (
	"cmp"
	"context"
	"database/sql"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/alerts"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/outbound"
	"github.com/kanggu12/dcimsum/internal/secretstore"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// Alerter sends the alerts; the engine of the alerts package is one.
type Alerter interface {
	// Test sends a test message now and gives its entry in the log.
	Test(ctx context.Context, channel int64, by string) (int64, error)
	// Running is whether what is in the queue is being sent; Wake has it looked at now.
	Running() bool
	Wake()
	Counts() (sent, failed int64)
	// Try sends a test message by a channel that is not stored, and PreviewOf is a message about some faults, or about
	// made up ones, as a channel would send it.
	Try(ctx context.Context, c *model.AlertChannel, secret vault.ChannelSecret) store.AlertResult
	PreviewOf(ctx context.Context, c *model.AlertChannel, open, over []model.Issue) (*alerts.MessagePreview, error)
	// Choices are what the fields of a channel can be, as its service says, and WorkTicket opens a ticket for a work
	// order.
	Choices(ctx context.Context, c *model.AlertChannel, secret vault.ChannelSecret, find string) (*model.TicketChoices, store.AlertResult)
	WorkTicket(ctx context.Context, channel int64, w *model.WorkOrder, by string) (*model.Ticket, error)
	// Rehearse has the channels of the example told of what is wrong with its machines.
	Rehearse(ctx context.Context) error
	// ThisHost is whether alerts may go to this host's own addresses.
	ThisHost() bool
}

// registerAlerts declares the alert channels with their log, and the quiet times.
func (s *Server) registerAlerts(api huma.API) {
	// Channels are changed by admins alone: an address decides where what is wrong with the site goes,
	// and this server connects to it. Operators read what each tells of, without where it goes.
	huma.Register(api, op("listAlertChannels", http.MethodGet, "/alert-channels", operator, "List the alert channels (never their addresses and secrets; for an operator without whom they reach)", "Alerts"),
		func(ctx context.Context, _ *struct{}) (*List[model.AlertChannel], error) {
			v, err := s.store.ListAlertChannels(ctx, s.store.Read())
			for i := range v {
				maskChannel(ctx, &v[i])
			}
			return listOf(s, ctx, v, err)
		})
	(&resource[model.AlertChannelInput, model.AlertChannel]{
		entity: "alert_channel", noun: "AlertChannel", path: "/alert-channels", tag: "Alerts",
		get: func(ctx context.Context, q store.Querier, id int64) (*model.AlertChannel, error) {
			v, err := s.store.GetAlertChannel(ctx, q, id)
			if err == nil {
				maskChannel(ctx, v)
			}
			return v, err
		},
		name:    func(v *model.AlertChannel) string { return v.Name },
		version: func(v *model.AlertChannel) int64 { return v.Version },
		read:    operator,
		remove:  s.store.DeleteAlertChannel, del: admin,
	}).register(s, api)

	cc := op("createAlertChannel", http.MethodPost, "/alert-channels", admin, "Add an alert channel", "Alerts")
	cc.DefaultStatus = http.StatusCreated
	cc.Description += " It tells, in one message, of what is wrong already and of what comes after that; one with something of its own for each issue (pagerduty, jira, servicenow) of what comes after, unless existing asks for the others."
	huma.Register(api, cc, func(ctx context.Context, in *CreateInput[model.AlertChannelInput]) (*One[model.AlertChannel], error) {
		var out *model.AlertChannel
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			id, err := s.store.CreateAlertChannel(ctx, tx, &in.Body.AlertChannelFields, in.Body.Existing)
			if err != nil {
				return nil, err
			}
			if err := s.sealChannel(ctx, tx, id, &in.Body, nil); err != nil {
				return nil, err
			}
			if err := s.keepOpenedAt(ctx, tx); err != nil {
				return nil, err
			}
			if out, err = s.store.GetAlertChannel(ctx, store.Seen(tx), id); err != nil {
				return nil, err
			}
			return &edit{Action: "create", Entity: "alert_channel", ID: id, Summary: out.Name, After: out}, nil
		})
		if err != nil {
			return nil, err
		}
		return &One[model.AlertChannel]{ETag: etag(out.Version), Body: out}, nil
	})

	uc := op("updateAlertChannel", http.MethodPut, "/alert-channels/{id}", admin, "Change an alert channel; its address and secret change only when they are sent", "Alerts")
	uc.Description += " Turned off, it drops what was waiting to be sent; a jira, a servicenow and a pagerduty hear once they are on again of what ended meanwhile. A jira or a servicenow that goes to another server, or to another table, lets go of the tickets it opened, which stay as they are: existing says whether what is still wrong has new ones opened there."
	huma.Register(api, uc, func(ctx context.Context, in *WriteInput[model.AlertChannelInput]) (*One[model.AlertChannel], error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		var out *model.AlertChannel
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			before, err := s.store.GetAlertChannel(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			if err := s.store.UpdateAlertChannel(ctx, tx, in.ID, version, &in.Body.AlertChannelFields, in.Body.Existing); err != nil {
				return nil, err
			}
			if err := s.sealChannel(ctx, tx, in.ID, &in.Body, before); err != nil {
				return nil, err
			}
			if err := s.keepOpenedAt(ctx, tx); err != nil {
				return nil, err
			}
			if out, err = s.store.GetAlertChannel(ctx, store.Seen(tx), in.ID); err != nil {
				return nil, err
			}
			summary := out.Name
			if in.Body.Address != nil {
				summary += " (address replaced)"
			}
			if in.Body.Secret != nil {
				summary += " (secret replaced)"
			}
			return &edit{Action: "update", Entity: "alert_channel", ID: in.ID, Summary: summary, Before: before, After: out}, nil
		})
		if err != nil {
			return nil, err
		}
		return &One[model.AlertChannel]{ETag: etag(out.Version), Body: out}, nil
	})

	type SendOutput struct{ Body *model.AlertSend }
	tc := op("testAlertChannel", http.MethodPost, "/alert-channels/{id}/test", admin, "Send a test message now and say how it went", "Alerts")
	tc.Description += " It is tried once, also for a channel that is turned off. A Jira and a ServiceNow get a test ticket, and a PagerDuty an alert that is resolved at once. The answer is 200 whether it arrived or not; state and error say which."
	huma.Register(api, tc, func(ctx context.Context, in *IDInput) (*SendOutput, error) {
		if s.alerts == nil {
			return nil, problem(http.StatusConflict, "not_running", "This server does not send alerts.")
		}
		id, err := s.alerts.Test(ctx, in.ID, principal(ctx).Actor())
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		v, err := s.store.GetAlertSend(ctx, s.store.Read(), id)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		// The log has who sent it; the audit log says it beside what else they did.
		if _, err := s.change(ctx, func(*sql.Tx) (*edit, error) {
			return &edit{Action: "test", Entity: "alert_channel", ID: in.ID, Summary: v.ChannelName + " (" + v.State + ")"}, nil
		}); err != nil {
			return nil, err
		}
		return &SendOutput{Body: &v.AlertSend}, nil
	})

	s.registerAlertTries(api)

	type SendsInput struct {
		Channel int64  `query:"channel" minimum:"0"`
		State   string `query:"state" enum:",waiting,sent,failed"`
		Before  int64  `query:"before" minimum:"0" doc:"Only messages older than the one with this id, for the next page."`
		Limit   int    `query:"limit" minimum:"1" maximum:"1000" default:"100"`
	}
	huma.Register(api, op("listAlertSends", http.MethodGet, "/alert-sends", operator, "The messages that were sent and that are to be, newest first", "Alerts"),
		func(ctx context.Context, in *SendsInput) (*List[model.AlertSend], error) {
			v, err := s.store.ListAlertSends(ctx, s.store.Read(), store.AlertFilter{ChannelID: in.Channel, State: in.State, Before: in.Before, Limit: in.Limit})
			for i := range v {
				maskSend(ctx, &v[i])
			}
			return listOf(s, ctx, v, err)
		})
	type SendDetail struct {
		model.AlertSend
		Message model.RawJSON `json:"message" doc:"What was sent, before it was put in the channel's own form."`
	}
	huma.Register(api, op("getAlertSend", http.MethodGet, "/alert-sends/{id}", operator, "One message with what it said", "Alerts"),
		func(ctx context.Context, in *IDInput) (*struct{ Body *SendDetail }, error) {
			v, err := s.store.GetAlertSend(ctx, s.store.Read(), in.ID)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			maskSend(ctx, &v.AlertSend)
			return &struct{ Body *SendDetail }{Body: &SendDetail{AlertSend: v.AlertSend, Message: v.Content}}, nil
		})
	ra := op("resendAlert", http.MethodPost, "/alert-sends/{id}/resend", admin, "Put a message in the queue once more", "Alerts")
	ra.DefaultStatus = http.StatusAccepted
	ra.Description += " The answer is its new entry in the log."
	huma.Register(api, ra, func(ctx context.Context, in *IDInput) (*SendOutput, error) {
		if s.alerts == nil || !s.alerts.Running() {
			return nil, problem(http.StatusConflict, "not_running", "This server does not send alerts.")
		}
		var out *store.AlertMessage
		if _, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			id, err := s.store.ResendAlert(ctx, tx, in.ID, alerts.NewKey(), principal(ctx).Actor())
			if err != nil {
				return nil, err
			}
			if out, err = s.store.GetAlertSend(ctx, store.Seen(tx), id); err != nil {
				return nil, err
			}
			return &edit{Action: "resend", Entity: "alert_channel", ID: out.ChannelID, Summary: out.ChannelName + ": " + out.Title}, nil
		}); err != nil {
			return nil, err
		}
		s.events.Changed("alert_send", out.ID)
		s.alerts.Wake()
		return &SendOutput{Body: &out.AlertSend}, nil
	})

	type QuietInput struct {
		Device int64 `query:"device" minimum:"0" doc:"Only those that cover this device: its own, its rack's, its room's and everything's."`
		Past   bool  `query:"past" doc:"Also those that are over."`
		Limit  int   `query:"limit" minimum:"1" maximum:"1000" default:"200"`
	}
	huma.Register(api, op("listQuietTimes", http.MethodGet, "/quiet-times", viewer, "List the quiet times, in which nothing is told of what they cover", "Alerts"),
		func(ctx context.Context, in *QuietInput) (*List[model.QuietTime], error) {
			v, err := s.store.ListQuietTimes(ctx, s.store.Read(), store.QuietFilter{DeviceID: in.Device, Past: in.Past, Limit: in.Limit})
			return listOf(s, ctx, v, err)
		})
	(&resource[model.QuietTimeInput, model.QuietTime]{
		entity: "quiet_time", noun: "QuietTime", path: "/quiet-times", tag: "Alerts",
		get: s.store.GetQuietTime,
		create: func(ctx context.Context, tx *sql.Tx, in *model.QuietTimeInput) (int64, error) {
			return s.store.CreateQuietTime(ctx, tx, in, principal(ctx).Actor())
		},
		update: s.store.UpdateQuietTime, remove: s.store.DeleteQuietTime,
		// What it covers, as the list names it.
		name:    func(v *model.QuietTime) string { return strings.TrimSpace(v.Scope + " " + v.Name) },
		version: func(v *model.QuietTime) int64 { return v.Version },
		read:    viewer, write: operator, del: operator,
	}).register(s, api)
	eq := op("endQuietTime", http.MethodPost, "/quiet-times/{id}/end", operator, "End a quiet time now", "Alerts")
	eq.DefaultStatus = http.StatusNoContent
	eq.Description += " What is still wrong is told then. One that has not started is deleted."
	huma.Register(api, eq, func(ctx context.Context, in *IDInput) (*Empty, error) {
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			before, err := s.store.GetQuietTime(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			if err := s.store.EndQuietTime(ctx, tx, in.ID); err != nil {
				return nil, err
			}
			return &edit{Action: "end", Entity: "quiet_time", ID: in.ID, Summary: strings.TrimSpace(before.Scope + " " + before.Name), Before: before}, nil
		})
		return nil, err
	})
}

// keepOpenedAt keeps the address that an admin has dcimsum open at, for the links in the messages: without --public-url
// the server knows no other, and a message without a link leads nowhere. One of this machine alone leads nobody else.
func (s *Server) keepOpenedAt(ctx context.Context, tx *sql.Tx) error {
	if p := principal(ctx); s.cfg.PublicURL != "" || p == nil || p.TokenID != 0 {
		return nil
	}
	at := s.origin(ctx)
	u, err := url.Parse(at)
	if err != nil || u.Hostname() == "" || u.Hostname() == "localhost" {
		return nil
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && ip.IsLoopback() {
		return nil
	}
	return s.store.SetMeta(ctx, tx, store.AlertsOpenedAt, at)
}

// registerAlertTries declares what is asked of a channel before it is saved.
func (s *Server) registerAlertTries(api huma.API) {
	// taken is a channel out of a form, as it would be once saved, and its address and secret.
	taken := func(ctx context.Context, in *model.AlertTryInput, withSecret bool) (*model.AlertChannel, vault.ChannelSecret, error) {
		var secret vault.ChannelSecret
		q := s.store.Read()
		var before *model.AlertChannel
		if in.ID != 0 {
			var err error
			if before, err = s.store.GetAlertChannel(ctx, q, in.ID); err != nil {
				return nil, secret, s.fail(ctx, err)
			}
			// Its address is of the kind it was made as.
			if before.Kind != in.Kind {
				return nil, secret, fieldProblem("kind", "invalid", "A channel stays of the kind it was made as.")
			}
		}
		if withSecret {
			var err error
			if secret, err = s.channelSecret(ctx, q, in.ID, &in.AlertChannelInput, before); err != nil {
				return nil, secret, s.fail(ctx, err)
			}
		} else {
			// A message can be looked at before anybody is named that it goes to.
			standIns(&in.AlertChannelFields)
		}
		if err := s.store.TidyAlertChannel(ctx, q, in.ID, &in.AlertChannelFields); err != nil {
			return nil, secret, s.fail(ctx, err)
		}
		return &model.AlertChannel{Meta: model.Meta{ID: in.ID}, AlertChannelFields: in.AlertChannelFields}, secret, nil
	}
	type TryInput struct{ Body model.AlertTryInput }
	type TryOutput struct {
		Body struct {
			State  string `json:"state" enum:"sent,failed"`
			Status int64  `json:"status" doc:"What the receiver answered; 0 when it did not."`
			Error  string `json:"error"`
			Detail string `json:"detail"`
			// Of a Jira and a ServiceNow.
			TicketKey string `json:"ticket_key" doc:"The key of the test ticket that was opened, for jira and servicenow."`
			TicketURL string `json:"ticket_url"`
		}
	}
	tr := op("tryAlertChannel", http.MethodPost, "/alert-channels/test", admin, "Send a test message by a channel as it stands in a form, before it is saved", "Alerts")
	tr.Description += " The answer is 200 whether it arrived or not; state and error say which. Nothing is stored but an entry in the audit log."
	huma.Register(api, tr, func(ctx context.Context, in *TryInput) (*TryOutput, error) {
		if s.alerts == nil {
			return nil, problem(http.StatusConflict, "not_running", "This server does not send alerts.")
		}
		c, secret, err := taken(ctx, &in.Body, true)
		if err != nil {
			return nil, err
		}
		r := s.alerts.Try(ctx, c, secret)
		out := &TryOutput{}
		out.Body.State, out.Body.Status, out.Body.Error, out.Body.Detail = "sent", r.Status, r.Error, r.Detail
		if r.Error != "" {
			out.Body.State = "failed"
		}
		if r.Ticket != nil {
			out.Body.TicketKey, out.Body.TicketURL = r.Ticket.Key, r.Ticket.URL
		}
		if _, err := s.change(context.WithoutCancel(ctx), func(*sql.Tx) (*edit, error) {
			return &edit{Action: "test", Entity: "alert_channel", ID: in.Body.ID, Summary: strings.TrimSpace(c.Name + " (" + out.Body.State + ")")}, nil
		}); err != nil {
			return nil, err
		}
		return out, nil
	})

	type ChoicesInput struct {
		Find string `query:"find" maxLength:"100" doc:"Only people and groups with this in their name."`
		Body model.AlertTryInput
	}
	type ChoicesOutput struct {
		Body struct {
			model.TicketChoices
			Error  string `json:"error" doc:"Why the service did not say, as of a message that did not arrive; empty when it did."`
			Status int64  `json:"status"`
			Detail string `json:"detail"`
		}
	}
	ch := op("listAlertChoices", http.MethodPost, "/alert-channels/choices", admin, "What the fields of a channel can be, as its service says: the projects of a Jira, the groups of a ServiceNow, the chats of a Telegram bot", "Alerts")
	ch.Description += " It signs in with what is in the form, and reads. Nothing is stored. The answer is 200 whether the service answered or not; error says which."
	huma.Register(api, ch, func(ctx context.Context, in *ChoicesInput) (*ChoicesOutput, error) {
		if s.alerts == nil {
			return nil, problem(http.StatusConflict, "not_running", "This server does not send alerts.")
		}
		// Before anything is chosen, what is to be chosen is missing: that is no reason to refuse.
		f := &in.Body.AlertChannelFields
		stand := model.AlertChannelFields{Kind: f.Kind, Target: "1", Ticket: model.AlertTicket{Project: "X", Type: "Task"}}
		asked := f.Ticket
		f.Name, f.Target = cmp.Or(f.Name, "-"), cmp.Or(f.Target, stand.Target)
		f.Ticket.Project = cmp.Or(f.Ticket.Project, stand.Ticket.Project)
		if f.Kind == "jira" {
			f.Ticket.Type = cmp.Or(f.Ticket.Type, stand.Ticket.Type)
		}
		c, secret, err := taken(ctx, &in.Body, true)
		if err != nil {
			return nil, err
		}
		c.Ticket.Project = asked.Project
		if c.Kind == "jira" {
			c.Ticket.Type = asked.Type
		}
		got, r := s.alerts.Choices(ctx, c, secret, in.Find)
		out := &ChoicesOutput{}
		if got != nil {
			out.Body.TicketChoices = *got
		}
		out.Body.Error, out.Body.Status, out.Body.Detail = r.Error, r.Status, r.Detail
		for _, l := range []*[]model.TicketChoice{&out.Body.Targets, &out.Body.Projects, &out.Body.Types, &out.Body.Priorities, &out.Body.States, &out.Body.Resolution, &out.Body.Assignees, &out.Body.Groups} {
			if *l == nil {
				*l = []model.TicketChoice{}
			}
		}
		return out, nil
	})

	type WouldIssue struct {
		model.Issue
		ToldAt model.Millis `json:"told_at" doc:"When it would have told of it."`
	}
	type PreviewInput struct {
		Days int64 `query:"days" minimum:"1" maximum:"90" default:"7" doc:"How far back to look for what it would have told."`
		Body model.AlertTryInput
	}
	type PreviewOutput struct {
		Body struct {
			// Would is what it would have told in those days, had it been as it is now.
			Total    int64                  `json:"total" doc:"How many faults it would have told of in those days."`
			Messages int64                  `json:"messages" doc:"And by how many messages, those that say that a fault is over among them; for jira and servicenow, how many tickets that would have been, and for pagerduty how many alerts."`
			Open     int64                  `json:"open" doc:"How many issues there are now that it is for."`
			Issues   []WouldIssue           `json:"issues" nullable:"false" doc:"The newest hundred of them."`
			Preview  *alerts.MessagePreview `json:"preview" doc:"A message as it would send it: about the newest of them, or an example."`
		}
	}
	pv := op("previewAlertChannel", http.MethodPost, "/alert-channels/preview", admin, "What a channel as it stands in a form would have told of late, and how a message of it reads", "Alerts")
	pv.Description += " Nothing is sent or stored."
	huma.Register(api, pv, func(ctx context.Context, in *PreviewInput) (*PreviewOutput, error) {
		if s.alerts == nil {
			return nil, problem(http.StatusConflict, "not_running", "This server does not send alerts.")
		}
		c, _, err := taken(ctx, &in.Body, false)
		if err != nil {
			return nil, err
		}
		now := model.Now()
		w, err := s.store.AlertsWould(ctx, s.store.Read(), c, now-model.Millis(in.Days*24*3600*1000), now)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		out := &PreviewOutput{}
		out.Body.Total, out.Body.Messages, out.Body.Issues = int64(len(w.Issues)), w.Messages, []WouldIssue{}
		switch {
		case model.OpensTickets(c.Kind):
			out.Body.Messages = alerts.CountTickets(w.Issues, w.At, c.Ticket.SameFor())
		case model.OfEach(c.Kind):
			out.Body.Messages = int64(len(w.Issues))
		}
		if out.Body.Open, err = s.store.Scope(ctx, s.store.Read(), c); err != nil {
			return nil, s.fail(ctx, err)
		}
		var open, over []model.Issue
		for _, i := range w.Issues {
			if len(out.Body.Issues) < 100 {
				out.Body.Issues = append(out.Body.Issues, WouldIssue{i, w.At[i.ID]})
			}
			switch {
			case i.ClosedAt == nil && len(open) < 3:
				open = append(open, i)
			case i.ClosedAt != nil && c.TellEnded && len(over) < 1:
				over = append(over, i)
			}
		}
		if out.Body.Preview, err = s.alerts.PreviewOf(ctx, c, open, over); err != nil {
			return nil, s.fail(ctx, err)
		}
		return out, nil
	})
}

// maskSend takes what the receiver of a message or the way to it said out of it for someone who is no admin: it
// has the host's name in it. The kind of failure stays.
func maskSend(ctx context.Context, v *model.AlertSend) {
	if p := principal(ctx); p == nil || p.Role != admin {
		v.Detail = ""
	}
}

// maskChannel takes whom a channel reaches out of it for someone who is no admin.
func maskChannel(ctx context.Context, c *model.AlertChannel) {
	if p := principal(ctx); p != nil && p.Role == admin {
		return
	}
	c.AddressHint, c.MailHost, c.MailUser, c.MailFrom, c.LastDetail = "", "", "", "", ""
	c.Server, c.Account, c.Target, c.ReadDetail = "", "", "", ""
	c.TargetName = ""
	for i := range c.Refused {
		// Which ticket it is and the kind of refusal stay, as in the log.
		c.Refused[i].Detail = ""
	}
	c.Ticket.Assignee, c.Ticket.AssigneeName, c.Ticket.Group, c.Ticket.GroupName, c.Ticket.Fields = "", "", "", "", nil
	to := make(model.Tags, len(c.MailTo))
	for i, a := range c.MailTo {
		// Enough to know one's own by.
		name, domain, _ := strings.Cut(a, "@")
		if r := []rune(name); len(r) > 0 {
			name = string(r[:1])
		}
		to[i] = name + "…@" + strings.Trim(domain, "> ")
	}
	c.MailTo = to
}

// sealChannel checks and stores the address and secret sent for a channel, which was stored with
// the rest of in already. before is the channel as it was, nil for a new one.
func (s *Server) sealChannel(ctx context.Context, tx *sql.Tx, id int64, in *model.AlertChannelInput, before *model.AlertChannel) error {
	next, err := s.channelSecret(ctx, tx, id, in, before)
	if err != nil {
		return err
	}
	return s.storeChannelSecret(ctx, tx, id, next, hintOf(next.Address))
}

// channelSecret is the address and secret of a channel with those that were sent, and what is wrong with them.
func (s *Server) channelSecret(ctx context.Context, q store.Querier, id int64, in *model.AlertChannelInput, before *model.AlertChannel) (vault.ChannelSecret, error) {
	thisHost := s.alerts != nil && s.alerts.ThisHost()
	var next, none vault.ChannelSecret
	if before != nil {
		sealed, err := s.store.AlertSecret(ctx, q, id)
		if err != nil {
			return none, err
		}
		// One that cannot be opened (another key) is as good as none: both are asked for again.
		if next, err = s.vault.OpenChannel(id, sealed); err != nil {
			next = none
		}
	}
	if in.Kind == "email" {
		next, err := mailSecret(in, before, next, thisHost)
		if err == nil {
			next.Secret, err = s.keepRef(ctx, q, "secret", next.Secret)
		}
		return next, err
	}
	if !model.ByWebhook(in.Kind) {
		next, err := serviceSecret(in, before, next, thisHost)
		if err == nil {
			next.Secret, err = s.keepRef(ctx, q, "secret", next.Secret)
		}
		return next, err
	}
	if in.Address != nil {
		next.Address = strings.TrimSpace(*in.Address)
	}
	if next.Address == "" {
		return none, fieldProblem("address", "required", "The webhook's address is missing.")
	}
	var err error
	if next.Address, err = s.keepRef(ctx, q, "address", next.Address); err != nil {
		return none, err
	}
	// One that is in a secret store is looked at when a message goes there.
	if in.Address != nil && !secretstore.IsRef(next.Address) {
		if _, err := outbound.CheckURL(next.Address, thisHost); err != nil {
			return none, fieldProblem("address", "invalid", upperFirst(err.Error())+".")
		}
	}
	if in.Secret != nil {
		next.Secret = *in.Secret
	}
	// The messengers take no signature; a secret kept for nothing would look like one that works.
	if in.Kind != "webhook" {
		next.Secret = ""
	}
	next.Secret, err = s.keepRef(ctx, q, "secret", next.Secret)
	return next, err
}

// standIns fills in what a channel is still without, for a look at a message of it.
func standIns(in *model.AlertChannelFields) {
	switch in.Kind {
	case "email":
		in.MailHost, in.MailFrom, in.MailTo = cmp.Or(in.MailHost, "mail.example.com"), cmp.Or(in.MailFrom, "dcimsum@example.com"), model.Tags{"ops@example.com"}
	case "telegram":
		in.Target = cmp.Or(in.Target, "-1001234567890")
	case "ntfy":
		in.Target = cmp.Or(in.Target, "dcimsum")
	case "jira":
		in.Server, in.Account = cmp.Or(in.Server, "https://example.atlassian.net"), cmp.Or(in.Account, "ops@example.com")
		in.Ticket.Project, in.Ticket.Type = cmp.Or(in.Ticket.Project, "OPS"), cmp.Or(in.Ticket.Type, "Task")
	case "servicenow":
		in.Server = cmp.Or(in.Server, "https://example.service-now.com")
	}
}

// telegramToken is how BotFather writes the token of a bot.
var telegramToken = regexp.MustCompile(`^[0-9]{5,20}:[A-Za-z0-9_-]{20,100}$`)

// serviceSecret is channelSecret for a kind that has a server and a token in place of an address with a key in it.
func serviceSecret(in *model.AlertChannelInput, before *model.AlertChannel, next vault.ChannelSecret, thisHost bool) (vault.ChannelSecret, error) {
	var none vault.ChannelSecret
	in.Server, in.Account = strings.TrimRight(strings.TrimSpace(in.Server), "/"), strings.TrimSpace(in.Account)
	if in.Server != "" {
		u, err := outbound.CheckURL(in.Server, thisHost)
		if err != nil {
			return none, fieldProblem("server", "invalid", upperFirst(err.Error())+".")
		}
		if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return none, fieldProblem("server", "invalid", "Only the address of the server goes here, without a name, a password or a query.")
		}
	} else if model.OpensTickets(in.Kind) {
		return none, fieldProblem("server", "required", "The address of the server is missing.")
	}
	// As with the password of a mail server: the stored one goes only where it was meant for, and as whom.
	if before != nil && (before.Server != in.Server || before.Account != in.Account) {
		next.Secret = ""
	}
	if in.Secret != nil {
		next.Secret = strings.TrimSpace(*in.Secret)
	}
	next.Address = ""
	if next.Secret == "" {
		if in.Kind == "ntfy" {
			// Most topics of one's own server are open to whoever is in the network.
			return next, nil
		}
		return none, fieldProblem("secret", "required", "The token or password is missing. One for another server or account has to be typed in.")
	}
	if in.Kind == "telegram" && in.Secret != nil && !secretstore.IsRef(next.Secret) && !telegramToken.MatchString(next.Secret) {
		return none, fieldProblem("secret", "invalid", "This is not the token of a bot, such as 123456789:AAE...")
	}
	return next, nil
}

// mailSecret is channelSecret for mail, whose secret is the password for its server.
func mailSecret(in *model.AlertChannelInput, before *model.AlertChannel, next vault.ChannelSecret, thisHost bool) (vault.ChannelSecret, error) {
	var none vault.ChannelSecret
	field, err := alerts.CheckMail(in.MailHost, in.MailFrom, in.MailTo, thisHost)
	if err != nil {
		return none, fieldProblem(field, "invalid", upperFirst(err.Error())+".")
	}
	if in.MailUser != "" && in.MailSecurity == "none" {
		return none, fieldProblem("mail_security", "invalid", "A password is not sent without TLS.")
	}
	// The stored password goes only where it was meant for: someone who may change the channel but
	// was never told the password could otherwise have it sent to a server of their own.
	if before != nil && (before.MailHost != in.MailHost || before.MailPort != in.MailPort || before.MailUser != in.MailUser) {
		next.Secret = ""
	}
	if in.Secret != nil {
		next.Secret = *in.Secret
	}
	if in.MailUser == "" {
		next.Secret = ""
	} else if next.Secret == "" {
		return none, fieldProblem("secret", "required", "The password is missing. One for another server or user has to be typed in.")
	}
	next.Address = ""
	return next, nil
}

func (s *Server) storeChannelSecret(ctx context.Context, tx *sql.Tx, id int64, v vault.ChannelSecret, hint string) error {
	sealed, err := s.vault.SealChannel(id, v)
	if err != nil {
		return err
	}
	return s.store.SetAlertSecret(ctx, tx, id, sealed, hint, v.Secret != "")
}

// upperFirst starts a sentence with an error's text, which begins small as Go has it.
func upperFirst(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

// hintOf is what the list shows of an address: the end of it, or where in a secret store it is.
func hintOf(address string) string {
	if r, ok := secretstore.ParseRef(address); ok {
		return r.Path
	}
	return alerts.Hint(address)
}
