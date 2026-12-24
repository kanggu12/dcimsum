package example

import (
	"context"
	"database/sql"
	"iter"
	"runtime"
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
	all := ways(devices)
	// The hour that is not over yet comes with what they say now, as both go into the same row.
	hour := now.Truncate(time.Hour)
	err := st.Write(ctx, func(tx *sql.Tx) error {
		series := map[metrics.Series]uint64{}
		for _, p := range all {
			if err := st.FillSamples(ctx, tx, p.device.ID, p.source, 0, series, w.said(p, hour, now, now)); err != nil {
				return err
			}
			if err := w.run(ctx, st, tx, p.device, p.source, now); err != nil {
				return err
			}
		}
		return date(ctx, st, tx, devices, now)
	})
	if err != nil || w.rest != nil {
		return err
	}
	return w.before(ctx, st, all, hour, now)
}

// Later leaves the weeks before to Fill, which then makes up fewer readings of all but the last day: for a server that has one slow
// processor, and somebody waiting to look. rest is called all the time while that goes on, for whatever else there is
// to do, and by several goroutines at once.
func (w *World) Later(rest func()) {
	// Those of the last day stay as close as a machine is read: a graph of it has a place for each, and would be dots.
	w.farStep, w.rest = 2*farStep, rest
}

// Fill stores what the machines would have said over the weeks until now.
func (w *World) Fill(ctx context.Context, st *store.Store, devices []model.Device, now time.Time) error {
	return w.before(ctx, st, ways(devices), now, now)
}

// ways are the ways that machines among devices can be read, each with nothing said yet.
func ways(devices []model.Device) []*past {
	var all []*past
	for i := range devices {
		for _, source := range sources {
			if d := &devices[i]; Answers(d) && has(d, source) {
				all = append(all, &past{device: d, source: source})
			}
		}
	}
	return all
}

// past is what a machine said one way over some time.
type past struct {
	device *model.Device
	source string
	at     []model.Millis
	said   [][]metrics.Reading
}

// before stores what the machines would have said until a time, one after the other: all of it at once took some
// hundreds of MB.
func (w *World) before(ctx context.Context, st *store.Store, all []*past, until, now time.Time) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	// Working the numbers out takes longer than storing them, and is done side by side for the next few.
	next := make(chan chan *past, min(8, runtime.GOMAXPROCS(0))-1)
	go func() {
		defer close(next)
		for _, p := range all {
			done := make(chan *past, 1)
			select {
			case next <- done:
			case <-ctx.Done():
				return
			}
			go func() {
				p := *p
				for at, said := range w.said(&p, now.Add(-farSpan), until, now) {
					p.at, p.said = append(p.at, at), append(p.said, said)
				}
				done <- &p
			}()
		}
	}()
	// Made up again whenever somebody loads the example, so no write has to wait for the disk.
	quick := store.MayBeLost(ctx)
	for done := range next {
		p := <-done
		err := st.Write(quick, func(tx *sql.Tx) error {
			return st.FillSamples(ctx, tx, p.device.ID, p.source, model.Millis(now.Add(-closeSpan).UnixMilli()), map[metrics.Series]uint64{}, func(yield func(model.Millis, []metrics.Reading) bool) {
				for i := range p.at {
					if !yield(p.at[i], p.said[i]) {
						return
					}
				}
			})
		})
		if err != nil {
			return err
		}
		if w.rest != nil {
			w.rest()
		}
	}
	return ctx.Err()
}

// said goes through what a machine said one way from a time until another.
func (w *World) said(p *past, from, until, now time.Time) iter.Seq2[model.Millis, []metrics.Reading] {
	return func(yield func(model.Millis, []metrics.Reading) bool) {
		for at := from.Truncate(w.farStep); at.Before(until); {
			if w.rest != nil {
				w.rest()
			}
			if f := w.Facts(p.device, p.source, at); f != nil && !at.Before(from) {
				outage(p.device.Name, now.Sub(at), f)
				if !yield(model.Millis(at.UnixMilli()), metrics.From(f)) {
					return
				}
			}
			if at.Before(now.Add(-closeSpan)) {
				at = at.Add(w.farStep)
			} else {
				at = at.Add(w.closeStep)
			}
		}
	}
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
