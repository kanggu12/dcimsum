package api

import (
	"context"
	"database/sql"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/alerts"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/outbound"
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
	// ThisHost is whether alerts may go to this host's own addresses.
	ThisHost() bool
}

// registerAlerts declares the alert channels with their log, and the quiet times.
func (s *Server) registerAlerts(api huma.API) {
	// Channels are for admins alone: an address decides where what is wrong with the site goes,
	// and this server connects to it.
	huma.Register(api, op("listAlertChannels", http.MethodGet, "/alert-channels", admin, "List the alert channels (never their addresses and secrets)", "Alerts"),
		func(ctx context.Context, _ *struct{}) (*List[model.AlertChannel], error) {
			v, err := s.store.ListAlertChannels(ctx, s.store.Read())
			return listOf(s, ctx, v, err)
		})
	(&resource[model.AlertChannelInput, model.AlertChannel]{
		entity: "alert_channel", noun: "AlertChannel", path: "/alert-channels", tag: "Alerts",
		get:     s.store.GetAlertChannel,
		name:    func(v *model.AlertChannel) string { return v.Name },
		version: func(v *model.AlertChannel) int64 { return v.Version },
		read:    admin,
		remove:  s.store.DeleteAlertChannel, del: admin,
	}).register(s, api)

	cc := op("createAlertChannel", http.MethodPost, "/alert-channels", admin, "Add an alert channel", "Alerts")
	cc.DefaultStatus = http.StatusCreated
	cc.Description += " It tells, in one message, of what is wrong already and of what comes after that."
	huma.Register(api, cc, func(ctx context.Context, in *CreateInput[model.AlertChannelInput]) (*One[model.AlertChannel], error) {
		var out *model.AlertChannel
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			id, err := s.store.CreateAlertChannel(ctx, tx, &in.Body.AlertChannelFields)
			if err != nil {
				return nil, err
			}
			if err := s.sealChannel(ctx, tx, id, &in.Body, nil); err != nil {
				return nil, err
			}
			if out, err = s.store.GetAlertChannel(ctx, tx, id); err != nil {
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
	uc.Description += " Turned off, it drops what was waiting to be sent."
	huma.Register(api, uc, func(ctx context.Context, in *WriteInput[model.AlertChannelInput]) (*One[model.AlertChannel], error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		var out *model.AlertChannel
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			before, err := s.store.GetAlertChannel(ctx, tx, in.ID)
			if err != nil {
				return nil, err
			}
			if err := s.store.UpdateAlertChannel(ctx, tx, in.ID, version, &in.Body.AlertChannelFields); err != nil {
				return nil, err
			}
			if err := s.sealChannel(ctx, tx, in.ID, &in.Body, before); err != nil {
				return nil, err
			}
			if out, err = s.store.GetAlertChannel(ctx, tx, in.ID); err != nil {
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
	tc.Description += " It is tried once, also for a channel that is turned off. The answer is 200 whether it arrived or not; state and error say which."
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

	type SendsInput struct {
		Channel int64  `query:"channel" minimum:"0"`
		State   string `query:"state" enum:",waiting,sent,failed"`
		Before  int64  `query:"before" minimum:"0" doc:"Only messages older than the one with this id, for the next page."`
		Limit   int    `query:"limit" minimum:"1" maximum:"1000" default:"100"`
	}
	huma.Register(api, op("listAlertSends", http.MethodGet, "/alert-sends", admin, "The messages that were sent and that are to be, newest first", "Alerts"),
		func(ctx context.Context, in *SendsInput) (*List[model.AlertSend], error) {
			v, err := s.store.ListAlertSends(ctx, s.store.Read(), store.AlertFilter{ChannelID: in.Channel, State: in.State, Before: in.Before, Limit: in.Limit})
			return listOf(s, ctx, v, err)
		})
	type SendDetail struct {
		model.AlertSend
		Message model.RawJSON `json:"message" doc:"What was sent, before it was put in the channel's own form."`
	}
	huma.Register(api, op("getAlertSend", http.MethodGet, "/alert-sends/{id}", admin, "One message with what it said", "Alerts"),
		func(ctx context.Context, in *IDInput) (*struct{ Body *SendDetail }, error) {
			v, err := s.store.GetAlertSend(ctx, s.store.Read(), in.ID)
			if err != nil {
				return nil, s.fail(ctx, err)
			}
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
			if out, err = s.store.GetAlertSend(ctx, tx, id); err != nil {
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
			before, err := s.store.GetQuietTime(ctx, tx, in.ID)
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

// sealChannel checks and stores the address and secret sent for a channel, which was stored with
// the rest of in already. before is the channel as it was, nil for a new one.
func (s *Server) sealChannel(ctx context.Context, tx *sql.Tx, id int64, in *model.AlertChannelInput, before *model.AlertChannel) error {
	thisHost := s.alerts != nil && s.alerts.ThisHost()
	var next vault.ChannelSecret
	if before != nil {
		sealed, err := s.store.AlertSecret(ctx, tx, id)
		if err != nil {
			return err
		}
		// One that cannot be opened (another key) is as good as none: both are asked for again.
		if next, err = s.vault.OpenChannel(id, sealed); err != nil {
			next = vault.ChannelSecret{}
		}
	}
	if in.Kind == "email" {
		return s.sealMail(ctx, tx, id, in, before, next, thisHost)
	}
	if in.Address != nil {
		next.Address = strings.TrimSpace(*in.Address)
	}
	if next.Address == "" {
		return fieldProblem("address", "required", "The webhook's address is missing.")
	}
	if in.Address != nil {
		if _, err := outbound.CheckURL(next.Address, thisHost); err != nil {
			return fieldProblem("address", "invalid", upperFirst(err.Error())+".")
		}
	}
	if in.Secret != nil {
		next.Secret = *in.Secret
	}
	// Slack and Teams take no signature; a secret kept for nothing would look like one that works.
	if in.Kind != "webhook" {
		next.Secret = ""
	}
	return s.storeChannelSecret(ctx, tx, id, next, alerts.Hint(next.Address))
}

// sealMail is sealChannel for mail, whose secret is the password for its server.
func (s *Server) sealMail(ctx context.Context, tx *sql.Tx, id int64, in *model.AlertChannelInput, before *model.AlertChannel, next vault.ChannelSecret, thisHost bool) error {
	field, err := alerts.CheckMail(in.MailHost, in.MailFrom, in.MailTo, thisHost)
	if err != nil {
		return fieldProblem(field, "invalid", upperFirst(err.Error())+".")
	}
	if in.MailUser != "" && in.MailSecurity == "none" {
		return fieldProblem("mail_security", "invalid", "A password is not sent without TLS.")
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
		return fieldProblem("secret", "required", "The password is missing. One for another server or user has to be typed in.")
	}
	next.Address = ""
	return s.storeChannelSecret(ctx, tx, id, next, "")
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
