package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/kanggu12/dcimsum/internal/api"
	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/discover"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/example"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/secretstore"
	"github.com/kanggu12/dcimsum/internal/settings"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// startCollection starts collecting from devices on the schedule and returns what the API starts
// collections with, what it looks for machines with, and a function that stops it and waits for the runs it started.
func startCollection(ctx context.Context, c *config.Config, st *store.Store, v *vault.Vault, secrets *secretstore.Keeper, jm *jobs.Manager,
	ev *events.Broker, sc *settings.Cache, world *example.World, gates *hub, log *slog.Logger) (api.Collector, *discover.Manager, func()) {
	// --no-collect: nothing is collected, on the schedule or by hand. A copy of a database
	// opened to look at must not reach out to the devices it lists.
	if c.NoCollect {
		log.Info("collection is off (--no-collect)")
		return nil, nil, func() {}
	}
	m, scans := newCollector(st, v, secrets, jm, ev, sc, world, log)
	if gates != nil {
		m.SetGateways(gates)
		gates.start(ctx, st, m)
	}
	if secrets != nil {
		secrets.Start(ctx)
	}
	if c.Demo {
		// Some machines every few seconds, so that whoever looks sees that it goes on (store.SpreadReads).
		m.SetPace(10 * time.Second)
	}
	m.Start(ctx)
	return m, scans, m.Stop
}

// newCollector makes what collects from devices and what looks for them, and starts neither.
func newCollector(st *store.Store, v *vault.Vault, secrets *secretstore.Keeper, jm *jobs.Manager, ev *events.Broker, sc *settings.Cache, world *example.World, log *slog.Logger) (*collect.Manager, *discover.Manager) {
	// The manager reads its settings as whole numbers, again at every use, so that a change on
	// the settings page takes effect without a restart; the on-off switch is 1 or 0.
	setting := func(key string, def int) int {
		if key == collect.SettingEnabled {
			if sc.Bool(key) {
				return 1
			}
			return 0
		}
		return sc.Int(key, def)
	}
	ssh, bmcs, snmp := readers(log)
	m := collect.New(st, v, jm, ev, ssh, bmcs, setting)
	m.SetLog(log)
	m.SetSNMP(snmp)
	if secrets != nil {
		m.SetSecrets(secrets)
	}
	if world != nil {
		m.SetStandin(world)
	}
	return m, discover.New(st, jm, ev, m, bmcs, log)
}
