package redfish

import (
	"fmt"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/hw/bmc"
)

// The newest entries of the event log in a short read. The whole log is read once a day, and what a machine's
// hardware says between two of those was known a day late.

const (
	// maxRecent is how many of the newest entries a short read asks for.
	maxRecent = 50
	// logAnyway is how long a short read passes over a log that cannot be asked how many entries it has: such a
	// BMC sends the whole of it each time, which takes some of them ten seconds.
	logAnyway = 15 * time.Minute
	// logPlace is how long it is remembered where a BMC keeps its log, which takes several requests to find.
	logPlace = 24 * time.Hour
)

// logMark is what is remembered of a BMC's log from one short read to the next.
type logMark struct {
	uri   string
	found time.Time
	// size and first are how many entries the log had and the one it began with, as told by a question for a
	// single entry: with both the same, nothing was added. A log that is full stays as long as it is.
	size  int
	first string
	// state is what the BMC said of the machine as a whole when the log was read last, and read when.
	state string
	read  time.Time
	// failed is when reading it failed, zero once it was read.
	failed time.Time
}

// logMarks are those of all BMCs a reader has read, by device and address.
type logMarks struct {
	mu sync.Mutex
	at map[string]logMark
}

func (m *logMarks) get(bmc string) logMark {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.at[bmc]
}

func (m *logMarks) set(bmc string, l logMark) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.at == nil {
		m.at = map[string]logMark{}
	}
	m.at[bmc] = l
}

// recent reads the entries that were added to the event log since the last short read. A log that cannot be
// read takes nothing from the read: the state of the machine is what it is for.
func (rd *reading) recent(marks *logMarks) error {
	// Two devices behind two jump hosts may have one address.
	key := fmt.Sprint(rd.c.t.DeviceID, " ", rd.c.base.Host)
	mark := marks.get(key)
	now := time.Now()
	if now.Sub(mark.found) > logPlace {
		if rd.manager == nil && rd.system != nil {
			// Some keep the log under the BMC and not under the system.
			if list, err := safely(rd.system.ManagedBy); err == nil && len(list) > 0 {
				rd.manager = list[0]
			}
		}
		partial := rd.res.Partial
		uri, err := rd.pickLog()
		// What went wrong here is said by the full read.
		rd.res.Partial = partial
		delete(rd.res.Missing, "bmc.sel")
		if err != nil {
			return err
		}
		mark = logMark{uri: uri, found: now}
	}
	defer func() { marks.set(key, mark) }()
	if mark.uri == "" {
		return nil
	}
	// How long the log is now is kept once its new entries were read: a BMC that was busy is asked for them again.
	size, first := mark.size, mark.first
	state := fmt.Sprint(rd.res.Facts["bmc.power_state"], rd.res.Facts["bmc.health"])
	if rd.c.root.ProtocolFeaturesSupported.TopSkipQuery {
		var one entryPage
		if err := rd.getJSON(withQuery(mark.uri, "$top=1"), &one); err != nil {
			return rd.quietly(err)
		}
		newest := ""
		if len(one.Members) > 0 {
			newest = string(one.Members[0])
		}
		if one.Count != nil {
			if !mark.read.IsZero() && *one.Count == mark.size && newest == mark.first {
				return nil
			}
			size, first = *one.Count, newest
		}
	} else if now.Sub(mark.read) < logAnyway && state == mark.state || now.Sub(mark.failed) < logAnyway {
		return nil
	}
	partial := rd.res.Partial
	entries, err := rd.readEntries(mark.uri, maxRecent)
	rd.res.Partial = partial
	if err != nil {
		mark.failed = now
		return rd.quietly(err)
	}
	mark.read, mark.state, mark.size, mark.first, mark.failed = now, state, size, first, time.Time{}
	if rd.manager == nil && rd.system != nil && len(entries) > 0 {
		if list, err := safely(rd.system.ManagedBy); err == nil && len(list) > 0 {
			rd.manager = list[0]
		}
	}
	if rd.manager != nil {
		rd.ahead, _ = clockOf(rd.manager)
	}
	rd.res.Events = bmc.Handed(entries, rd.ahead)
	return nil
}

// quietly passes over a failure that says nothing of the rest of the read.
func (rd *reading) quietly(err error) error {
	if e := classify(err, "reading the event log"); fatal(e) {
		return e
	}
	rd.c.log.Debug("the newest entries of an event log could not be read", "device", rd.c.t.Name, "err", err)
	return nil
}
