package collect

import (
	"context"
	"time"

	"github.com/kanggu12/dcimsum/internal/facts"
	"github.com/kanggu12/dcimsum/internal/store"
)

// When one side of a machine tells of something, the other side is read at once and not when its turn comes: a
// machine that stopped answering has said why in its BMC's log, and one that started again has a kernel log to read.
// A minute later the same is on the way anyway, so this has a tight limit, for a device and for all of them. When a
// whole row of racks goes dark nobody is helped by a thousand BMCs that are asked at the same moment.
const (
	// wakeEvery is the least time between two of a device.
	wakeEvery = 10 * time.Minute
	// wakesPerMinute is the most of all devices in a minute.
	wakesPerMinute = 30
	// readLately is how fresh a read of the other side may be for another to say nothing new.
	readLately = time.Minute
)

// wake has the other side of a device read when a run found news.
func (m *Manager) wake(ctx context.Context, id int64, runSource string, obs *store.Observation, outcome, class string) {
	var other string
	scope := Status
	first := m.firstSilence(runKey{id, facts.SourceOf(runSource)}, outcome == OutcomeFailed && noAnswer(class))
	switch facts.SourceOf(runSource) {
	case SourceSSH:
		// It stopped answering, started again, or its hardware counted errors.
		if !first && (obs == nil || !obs.News.Any()) {
			return
		}
		other = SourceBMC
	case SourceBMC:
		if obs == nil || obs.News.Bad == 0 || obs.News.Power == "off" {
			// A machine that was turned on takes minutes to answer, and one that is off has nothing to say.
			return
		}
		// The errors of its kernel are in the full read alone.
		other, scope = SourceSSH, Full
	default:
		return
	}
	if m.setting(SettingEnabled, 1) == 0 {
		return
	}
	// Looked at before it is counted: a room of machines without a BMC would use up what there is for the others.
	d, err := m.store.GetDevice(ctx, m.store.Read(), id)
	if err != nil || !d.CollectEnabled || d.Status == "planned" || !hasWay(d, other) || needsPerson(d.Observed.LastSSHError) && other == SourceSSH || needsPerson(d.Observed.LastBMCError) && other == SourceBMC {
		return
	}
	base, ok := m.mayWake(id, other)
	if !ok {
		return
	}
	defer m.wg.Done()
	m.log.Debug("reading the other side of a device at once", "device", d.Name, "told by", runSource, "reading", other)
	m.launch(base, id, other, scope, 0, m.now())
}

// firstSilence keeps whether a side of a device answered, and tells whether it is the first time that it did not: one
// that has been dead for days says nothing new each time. Of the first run since the start of this server that is what
// was stored before it.
func (m *Manager) firstSilence(k runKey, silent bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !silent {
		m.silent[k] = 0
		return false
	}
	if m.silent[k]++; m.silent[k] > 1 {
		return false
	}
	m.wentSilent = append(m.lately(), m.now())
	return true
}

// mayWake tells whether a side of a device may be read at once, and counts it. It adds one to what Stop waits for,
// under the lock that Stop takes first.
func (m *Manager) mayWake(id int64, side string) (context.Context, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	k := runKey{id, side}
	_, busy := m.running[k]
	if m.base == nil || m.base.Err() != nil || busy || now.Sub(m.started[k]) < readLately || now.Sub(m.woken[id]) < wakeEvery {
		return nil, false
	}
	// A slow one is spared here as it is by the schedule.
	if now.Sub(m.started[k]) < spared(m.took[k]) {
		return nil, false
	}
	for len(m.wakes) > 0 && now.Sub(m.wakes[0]) >= time.Minute {
		m.wakes = m.wakes[1:]
	}
	if len(m.wakes) >= wakesPerMinute {
		return nil, false
	}
	m.wakes, m.woken[id] = append(m.wakes, now), now
	m.wg.Add(1)
	return m.base, true
}
