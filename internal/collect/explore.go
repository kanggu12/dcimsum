package collect

import (
	"context"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// What a person asks a device over SNMP to find out what it answers: a look at a part of its tree, and a
// definition tried before it is saved. Both are bounded by the reader, and a device has one at a time, never
// beside a reading of the schedule: its card has little to spare.

// Explorer is an SNMPReader that does it. Not every one can, such as those of tests.
type Explorer interface {
	TryDefinition(ctx context.Context, t SNMPTarget, entries []model.SNMPEntry) (*model.SNMPTryResult, error)
	Walk(ctx context.Context, t SNMPTarget, below, after string) (*model.SNMPWalk, error)
}

// StandinAnswers is a Standin that has what the devices of the example would answer.
type StandinAnswers interface {
	SNMPAnswers(d *model.Device, at time.Time) []SNMPAnswer
}

// exploreRest is the least time between the end of one look at a device and the next.
const exploreRest = time.Second

// explored are when the last look at each device ended.
type explored struct {
	mu sync.Mutex
	at map[int64]time.Time
}

// wait waits until a device has had its rest.
func (e *explored) wait(ctx context.Context, device int64) error {
	e.mu.Lock()
	d := exploreRest - time.Since(e.at[device])
	e.mu.Unlock()
	if d <= 0 {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// done notes the end of a look, and forgets those of long ago.
func (e *explored) done(device int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.at == nil || len(e.at) > 1000 {
		e.at = map[int64]time.Time{}
	}
	e.at[device] = time.Now()
}

// TryDefinition tries the entries of a definition on a device. Nothing is stored.
func (m *Manager) TryDefinition(ctx context.Context, device int64, entries []model.SNMPEntry) (out *model.SNMPTryResult, err error) {
	err = m.explore(ctx, device, func(ctx context.Context, e Explorer, t SNMPTarget) (err error) {
		out, err = e.TryDefinition(ctx, t, entries)
		return err
	})
	return out, err
}

// WalkSNMP gives a part of what a device answers below a place in the tree.
func (m *Manager) WalkSNMP(ctx context.Context, device int64, below, after string) (out *model.SNMPWalk, err error) {
	err = m.explore(ctx, device, func(ctx context.Context, e Explorer, t SNMPTarget) (err error) {
		out, err = e.Walk(ctx, t, below, after)
		return err
	})
	return out, err
}

// explore reaches a device with the credential it is read with, and lets f ask it.
func (m *Manager) explore(ctx context.Context, device int64, f func(ctx context.Context, e Explorer, t SNMPTarget) error) error {
	e, ok := m.snmp.(Explorer)
	if !ok {
		return Errorf(Unsupported, "this server cannot ask over SNMP")
	}
	var d *model.Device
	var t SNMPTarget
	var reach error
	if err := m.atOnce(ctx, func(q store.Querier) (err error) {
		reach = nil
		if d, err = m.store.GetDevice(ctx, q, device); err != nil {
			return err
		}
		if m.standin != nil && m.standin.Covers(ctx, d) {
			return nil
		}
		if d.ReachUnconfirmed {
			reach = unconfirmed(d)
			return nil
		}
		t, _, reach = m.resolveSNMP(ctx, q, d)
		return nil
	}); err != nil {
		return err
	}
	if reach != nil {
		return reach
	}
	if m.standin != nil && m.standin.Covers(ctx, d) {
		a, ok := m.standin.(StandinAnswers)
		if !ok {
			return Errorf(Unsupported, "%s is a device of the example, which answers nothing here", d.Name)
		}
		t = SNMPTarget{DeviceID: d.ID, Name: d.Name, Kind: d.Kind, Answers: a.SNMPAnswers(d, time.Now())}
	}
	release, ok := m.claim(ctx, runKey{d.ID, SourceSNMP}, false)
	if !ok {
		return Errorf(Busy, "%s is being read over SNMP now, and has one reading at a time", d.Name)
	}
	defer release()
	if t.Answers == nil {
		if err := m.looks.wait(ctx, d.ID); err != nil {
			return err
		}
		defer m.looks.done(d.ID)
		done, err := m.snmpTurn(ctx)
		if err != nil {
			return err
		}
		defer done()
	}
	return m.guard(d.ID, func() error { return f(ctx, e, t) })
}
