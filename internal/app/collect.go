package app

import (
	"context"
	"log/slog"

	"github.com/kanggu12/dcimsum/internal/api"
	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/settings"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// startCollection starts collecting from devices and returns what the API starts collections
// with, and a function that stops it. Collection is not part of this build yet.
func startCollection(ctx context.Context, c *config.Config, st *store.Store, v *vault.Vault, jm *jobs.Manager,
	ev *events.Broker, sc *settings.Cache, log *slog.Logger) (api.Collector, func()) {
	return nil, func() {}
}
