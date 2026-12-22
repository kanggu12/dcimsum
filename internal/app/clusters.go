package app

import (
	"context"
	"log/slog"

	"github.com/kanggu12/dcimsum/internal/api"
	"github.com/kanggu12/dcimsum/internal/clusters"
	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/example"
	"github.com/kanggu12/dcimsum/internal/secretstore"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// startClusters starts reading the clusters every minute, and gives what the API reads them with and
// what stops it, which can be called more than once. With --no-collect no cluster is read, as no
// device is: the reader is nil then.
func startClusters(ctx context.Context, c *config.Config, st *store.Store, v *vault.Vault, secrets *secretstore.Keeper, ev *events.Broker, world *example.World, collector api.Collector, log *slog.Logger) (api.ClusterReader, func()) {
	if c.NoCollect {
		return nil, func() {}
	}
	e := newClusters(c, st, v, secrets, ev, world, collector, log)
	e.Start(ctx)
	return e, e.Stop
}

// newClusters makes what reads the clusters and does not start it.
func newClusters(c *config.Config, st *store.Store, v *vault.Vault, secrets *secretstore.Keeper, ev *events.Broker, world *example.World, collector api.Collector, log *slog.Logger) *clusters.Engine {
	o := clusters.Options{Store: st, Vault: v, Log: log, Real: secrets.Real, ThisHost: c.AllowThisHost, Changed: func(cluster int64, devices []int64) {
		ev.Changed("cluster", cluster)
		// With the lists of devices and of issues.
		ev.ChangedAll("device", devices)
	}}
	// A Slurm is asked on a device, over the way that collection has to it.
	if a, ok := collector.(interface {
		Ask(ctx context.Context, device int64, script string) ([]byte, error)
	}); ok {
		o.Ask = a.Ask
	}
	if world != nil {
		world.Know(st)
		o.Standin = world
	}
	// The example's nodes are taken out of work in memory, as its machines are switched.
	var _ clusters.StandinWorkload = world
	e := clusters.New(o)
	// Orders that switch a machine off take its nodes out of work through the engine first.
	if m, ok := collector.(interface{ SetWorkload(collect.Workload) }); ok {
		m.SetWorkload(e)
	}
	return e
}
