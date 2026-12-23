package app

import (
	"context"
	"log/slog"

	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/store"
)

const (
	// fillingRounds is in how many turns, one each watchEvery, all devices are gone through: four times a day.
	fillingRounds = 360
	// fillingLeast is how many are looked at in a turn at least, so that a small installation is done in minutes.
	fillingLeast = 50
)

// checkFilling looks for the file systems that will be full soon, a few devices at a time, until ctx ends.
func checkFilling(ctx context.Context, st *store.Store, ev *events.Broker, log *slog.Logger) {
	var after int64
	limit := -1.0
	tell := func(changed []int64) {
		ev.ChangedAll("device", changed)
		if len(changed) > 0 {
			ev.Changed("issue", 0)
		}
	}
	for {
		// With another number of days all devices are looked at anew, those with an issue at once.
		if l, err := store.Limits(ctx, st.Read()); err == nil && l.DiskFullDays != limit {
			changed, err := st.RecheckOpenFilling(ctx)
			if err != nil && ctx.Err() == nil {
				log.Warn("looking for file systems that will be full soon", "error", err)
			}
			if err == nil {
				after, limit = 0, l.DiskFullDays
				tell(changed)
			}
		}
		n := fillingLeast
		if all, err := st.CountDevices(ctx, st.Read()); err == nil {
			n = max(n, int(all/fillingRounds)+1)
		}
		last, changed, err := st.RecheckFilling(ctx, after, n)
		if err != nil {
			if ctx.Err() == nil {
				log.Warn("looking for file systems that will be full soon", "error", err)
			}
		} else {
			after = last
			tell(changed)
		}
		if !pause(ctx, watchEvery) {
			return
		}
	}
}
