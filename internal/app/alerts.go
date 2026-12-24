package app

import (
	"cmp"
	"context"
	"log/slog"
	"net/url"
	"strings"

	"github.com/kanggu12/dcimsum/internal/alerts"
	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/secretstore"
	"github.com/kanggu12/dcimsum/internal/settings"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
	"github.com/kanggu12/dcimsum/internal/version"
)

// startAlerts makes the alert engine and starts it, and gives what stops it, which can be called
// more than once.
func startAlerts(ctx context.Context, c *config.Config, st *store.Store, v *vault.Vault, secrets *secretstore.Keeper, ev *events.Broker, sc *settings.Cache, log *slog.Logger) (*alerts.Engine, func()) {
	e := newAlerts(c, st, v, secrets, ev, sc, log)
	// A copy of a database opened to look at has the channels of the server it was copied from,
	// and would tell everyone a second time. A test that someone asks for still goes.
	if c.NoCollect {
		return e, func() {}
	}
	// Not with ctx: it ends when the server is told to stop, and the last messages are to be noted
	// before the database is closed. stop is what ends it.
	e.Start(context.WithoutCancel(ctx))
	return e, e.Stop
}

// newAlerts makes the alert engine and does not start it.
func newAlerts(c *config.Config, st *store.Store, v *vault.Vault, secrets *secretstore.Keeper, ev *events.Broker, sc *settings.Cache, log *slog.Logger) *alerts.Engine {
	return alerts.New(alerts.Options{
		Store: st, Vault: v, Settings: sc, Log: log, Real: secrets.Real, URL: strings.TrimRight(c.PublicURL, "/"),
		Sender:   &alerts.Sender{Version: version.String(), ThisHost: c.AllowThisHost},
		Changed:  func(channel int64) { ev.Changed("alert_send", channel) },
		Ticketed: func() { ev.Changed("ticket", 0) },
		Standin:  exampleChannels{st},
	})
}

// exampleChannels are the channels that the example made, at addresses kept for examples: nothing is sent by them.
type exampleChannels struct{ st *store.Store }

// AnswersFor is whether a channel is one of those, and still goes to such an address. One that was given a real one
// since is a real channel.
func (e exampleChannels) AnswersFor(ctx context.Context, c *model.AlertChannel) bool {
	return keptForExamples(c) && e.st.MadeChannelByExample(ctx, c.ID)
}

// keptForExamples is whether a channel goes to a name that is nobody's (RFC 2606).
func keptForExamples(c *model.AlertChannel) bool {
	at := cmp.Or(c.Server, c.AddressHint)
	if c.Kind == "email" {
		at = "smtp://" + c.MailHost
	}
	u, err := url.Parse(at)
	if err != nil {
		return false
	}
	host := "." + strings.ToLower(u.Hostname())
	for _, end := range []string{".example", ".example.com", ".example.net", ".example.org"} {
		if strings.HasSuffix(host, end) {
			return true
		}
	}
	return false
}
