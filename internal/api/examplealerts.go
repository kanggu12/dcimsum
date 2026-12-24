package api

import (
	"context"
	"database/sql"

	"github.com/kanggu12/dcimsum/internal/alerts"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// The example's Jira and the tickets of its work orders in it.
const (
	exampleJira        = "https://jira.example.com"
	exampleTicketNext  = exampleJira + "/browse/OPS-142"
	exampleTicketEnded = exampleJira + "/browse/OPS-117"
)

// exampleAlerts adds the example's alert channels: one of each kind, as the teams of a site have them. Their addresses
// are from the names kept for examples, and the server answers for them itself (app.exampleChannels): nothing is sent.
func (s *Server) exampleAlerts(ctx context.Context, tx *sql.Tx, note func(tx *sql.Tx, entity, action string, id int64, summary string, before, after any) error) error {
	lang := "en"
	if p := principal(ctx); p != nil && p.UserID != 0 {
		if u, err := s.store.GetUser(ctx, store.Seen(tx), p.UserID); err == nil && u.Locale == "ko" {
			lang = u.Locale
		}
	}
	const token = "made-up-for-the-example"
	hook := func(at string) vault.ChannelSecret { return vault.ChannelSecret{Address: at + token} }
	secret := vault.ChannelSecret{Secret: token}
	every := []int64{1, 2, 3, 4, 5, 6, 7}
	for _, c := range []struct {
		model.AlertChannelFields
		secret vault.ChannelSecret
	}{
		{model.AlertChannelFields{Name: "Hardware tickets", Kind: "jira", Groups: model.Tags{"hardware"}, Server: exampleJira,
			Ticket: model.AlertTicket{Project: "OPS", Type: "Task", PriorityCritical: "High", PriorityWarning: "Medium", Labels: []string{"datacenter"}, OverState: "Done"}}, secret},
		{model.AlertChannelFields{Name: "Facilities desk", Kind: "servicenow", Groups: model.Tags{"power"}, Server: "https://servicenow.example.com", Account: "dcimsum",
			Ticket: model.AlertTicket{PriorityCritical: "1-2", PriorityWarning: "2-3", Group: "Facilities", OverState: "6", Resolution: "Solution provided"}}, secret},
		{model.AlertChannelFields{Name: "Operations", Kind: "slack", TellEnded: true, TellAcked: true}, hook("https://hooks.slack.example.com/services/T000/B000/")},
		{model.AlertChannelFields{Name: "On call", Kind: "pagerduty", Level: "critical", Server: "https://events.pagerduty.example.com"}, secret},
		{model.AlertChannelFields{Name: "Night watch", Kind: "telegram", TellEnded: true, Target: "-1001234567890", TargetName: "Ops night watch", Server: "https://api.telegram.example.com",
			Hours: model.AlertHours{Days: every, From: "19:00", To: "08:00", Outside: "critical"}}, secret},
		{model.AlertChannelFields{Name: "Duty phone", Kind: "ntfy", Level: "critical", AfterMinutes: 10, Target: "dcimsum-duty", Server: "https://ntfy.example.com"}, secret},
		{model.AlertChannelFields{Name: "Data center team", Kind: "email", TellEnded: true, Groups: model.Tags{"warranty", "capacity"}, MailHost: "mail.example.com", MailUser: "dcimsum", MailFrom: "dcimsum@example.com", MailTo: model.Tags{"datacenter@example.com"}}, secret},
		{model.AlertChannelFields{Name: "Power and cooling", Kind: "teams", TellEnded: true, Groups: model.Tags{"power"}}, hook("https://teams.example.com/workflows/")},
		{model.AlertChannelFields{Name: "GPU users", Kind: "discord", TellEnded: true, Only: model.AlertDevices{Fields: []string{"cost_center=CC-1300"}}, Codes: model.Tags{"gpu_lost", "gpu_fault", "gpu_ecc", "gpu_link", "gpu_temp"}}, hook("https://discord.example.com/api/webhooks/1000/")},
		{model.AlertChannelFields{Name: "Storage team", Kind: "googlechat", TellEnded: true, Codes: model.Tags{"drive", "array", "raid_controller", "filesystem", "filesystem.hung", "filesystem.filling"}}, hook("https://chat.example.com/v1/spaces/AAAA/messages?key=")},
		{model.AlertChannelFields{Name: "Network team", Kind: "mattermost", TellEnded: true, Only: model.AlertDevices{Kinds: []string{"switch"}}}, hook("https://mattermost.example.com/hooks/")},
		{model.AlertChannelFields{Name: "Status board", Kind: "webhook", TellEnded: true, AliveMinutes: 5}, hook("https://status.example.com/in/")},
	} {
		c.Enabled, c.Language = true, lang
		id, err := s.store.CreateAlertChannel(ctx, tx, &c.AlertChannelFields, true)
		if err != nil {
			return err
		}
		if err := s.storeChannelSecret(ctx, tx, id, c.secret, alerts.Hint(c.secret.Address)); err != nil {
			return err
		}
		if err := note(tx, "alert_channel", "create", id, c.Name, nil, c.AlertChannelFields); err != nil {
			return err
		}
	}
	return nil
}
