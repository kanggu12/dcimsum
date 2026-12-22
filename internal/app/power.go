package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/store"
)

// The faults of the chain of power (a device whose cords all come one way, a part that would go
// over its rating when its partner fails) follow from all of it at once: the cables, the circuits,
// and what every device draws. They are found again a moment after the chain or a cable changes,
// and at most once a minute while only readings come in, as they do many times a second.

const (
	// soon is how long after a change of the chain it is looked at again: a bulk edit comes as
	// many events, and is looked at once.
	soon = 2 * time.Second
	// readings is how often it is looked at again for what devices draw.
	readings = time.Minute
)

// chainEntities are the things whose change changes the chain.
var chainEntities = map[string]bool{"power_source": true, "power_panel": true, "power_circuit": true, "cable": true, "rack": true}

// checkPower finds the faults of the chain of power again whenever it may have changed, until ctx
// ends. The devices whose faults changed are told to open pages.
func checkPower(ctx context.Context, st *store.Store, ev *events.Broker, log *slog.Logger) {
	changes, stop := ev.Subscribe()
	defer stop()
	// Once at the start: the server may have stopped between a change and its check.
	due := time.NewTimer(soon)
	defer due.Stop()
	tick := time.NewTicker(readings)
	defer tick.Stop()
	var pending, read bool
	run := func() {
		changed, err := st.RecheckPower(ctx)
		if err != nil {
			if ctx.Err() == nil {
				log.Warn("checking the chain of power", "error", err)
			}
			return
		}
		ev.ChangedAll("device", changed)
		if len(changed) > 0 {
			ev.Changed("issue", 0)
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-changes:
			if !ok {
				return
			}
			switch {
			case e.Type == "resync" || e.Type == "changed" && chainEntities[e.Entity]:
				// Its own events are of devices, and wake nothing but the next tick.
				if !pending {
					pending = true
					due.Reset(soon)
				}
			case e.Type == "changed" && e.Entity == "device":
				read = true
			}
		case <-due.C:
			pending, read = false, false
			run()
		case <-tick.C:
			if read {
				read = false
				run()
			}
		}
	}
}
