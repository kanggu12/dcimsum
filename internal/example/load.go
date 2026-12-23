package example

import (
	"context"
	"database/sql"
	"iter"
	"runtime"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/metrics"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// How far back the graphs of a freshly loaded example go: the last day as a server collected
// every five minutes has it, and two weeks by the hour.
const (
	closeSpan = 25 * time.Hour
	closeStep = 5 * time.Minute
	farSpan   = 14 * 24 * time.Hour
	farStep   = 30 * time.Minute
)

// sources are the ways a device is read. SNMP comes after SSH, which tells what both can.
var sources = []string{collect.SourceSSH, collect.SourceBMC, collect.SourceSNMP}

func has(d *model.Device, source string) bool {
	switch source {
	case collect.SourceSSH:
		return text(d.HostIP) != "" && !snmpOnly(d.Kind)
	case collect.SourceSNMP:
		return d.SNMPEnabled
	}
	return text(d.BMCAddress) != ""
}

// Load stores what the machines among devices say now, and what they would have said over the
// weeks before, so that the example comes with its graphs already drawn.
func (w *World) Load(ctx context.Context, st *store.Store, devices []model.Device, now time.Time) error {
	type past struct {
		device  *model.Device
		source  string
		at      []model.Millis
		reading [][]metrics.Reading
	}
	var all []*past
	for i := range devices {
		for _, source := range sources {
			if d := &devices[i]; Answers(d) && has(d, source) {
				all = append(all, &past{device: d, source: source})
			}
		}
	}
	// Working the numbers out takes longer than storing them, and can be done side by side.
	work := make(chan *past)
	var wg sync.WaitGroup
	for range min(8, runtime.GOMAXPROCS(0)) {
		wg.Go(func() {
			for p := range work {
				for at := now.Add(-farSpan).Truncate(farStep); at.Before(now); {
					if f := w.Facts(p.device, p.source, at); f != nil {
						outage(p.device.Name, now.Sub(at), f)
						p.at = append(p.at, model.Millis(at.UnixMilli()))
						p.reading = append(p.reading, metrics.From(f))
					}
					if at.Before(now.Add(-closeSpan)) {
						at = at.Add(farStep)
					} else {
						at = at.Add(closeStep)
					}
				}
			}
		})
	}
	for _, p := range all {
		work <- p
	}
	close(work)
	wg.Wait()
	return st.Write(ctx, func(tx *sql.Tx) error {
		series := map[metrics.Series]uint64{}
		for _, p := range all {
			var each iter.Seq2[model.Millis, []metrics.Reading] = func(yield func(model.Millis, []metrics.Reading) bool) {
				for i := range p.at {
					if !yield(p.at[i], p.reading[i]) {
						return
					}
				}
			}
			if err := st.FillSamples(ctx, tx, p.device.ID, p.source, model.Millis(now.Add(-closeSpan).UnixMilli()), series, each); err != nil {
				return err
			}
			if err := w.run(ctx, st, tx, p.device, p.source, now); err != nil {
				return err
			}
		}
		return date(ctx, st, tx, devices, now)
	})
}

// run stores one full read of a machine.
func (w *World) run(ctx context.Context, st *store.Store, tx *sql.Tx, d *model.Device, source string, now time.Time) error {
	res, rerr := w.Read(d, source, collect.Full, now)
	outcome, obs := collect.Judge(res, rerr, source, false)
	class, detail, times := "", "", 1
	if rerr != nil {
		// Twice, as one that has been gone for a while: once is a network that hiccuped.
		class, detail, times = collect.ClassOf(rerr), rerr.Error(), 2
	}
	for range times {
		id, err := st.StartRun(ctx, tx, d.ID, collect.RunSource(source), collect.Full.String(), nil)
		if err != nil {
			return err
		}
		took := 900 + int64(2600*unit(seedOf(d.Name), ofClock, 3))
		if err := st.FinishRun(ctx, tx, id, d.ID, collect.RunSource(source), obs, outcome, class, detail, took); err != nil {
			return err
		}
	}
	return nil
}
