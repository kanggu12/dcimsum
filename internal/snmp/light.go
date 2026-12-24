package snmp

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gosnmp/gosnmp"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// PDUs, UPSes, cooling units and sensors are read lightly. Their management cards have weak processors,
// drop packets when they are asked much at once, and do more important things than to answer. So a full
// reading, a few times a day, finds out which rows there are and what does not move: names, ratings,
// limits. The short readings in between ask by name for exactly the values that move (watts, amps, states,
// temperatures), a few packets of twenty each, and walk nothing. What is new on the device, as a probe that
// was plugged in, comes with the next full reading, or with one that a person starts.
//
// Between two questions the device has a rest as long as it took over the last answer, so that dcimsum
// has half of its processor at most. A question that got no answer is asked once more and then not again,
// and after a second one without an answer the reading ends.

const (
	// perQuestion is how many values one question of a short reading asks for.
	perQuestion = 20
	// gentleRows is how many rows one question of a full reading asks for, until the number of rows is known.
	gentleRows = 16
	// gentleWait is how long an answer of such a device may take.
	gentleWait = 3 * time.Second
	// maxRest is the longest rest between two questions, and lostRest the one after a lost answer.
	maxRest  = 250 * time.Millisecond
	lostRest = time.Second
	// maxLost is how many answers may be lost before a reading ends.
	maxLost = 2
	// maxRecalled is the most values that a short reading asks for by name. A device with more of them, as a
	// long chain of PDUs, is walked, which takes fewer packets then.
	maxRecalled = 2000
	// maxAge is how old a full reading may be for a short one to go by it.
	maxAge = 25 * time.Hour
)

// lightKinds are the kinds of device that are read lightly.
var lightKinds = []string{"pdu", "ups", "cooling", "sensor"}

// lightMakers are the makers whose devices are, whatever they were recorded as: those that make nothing
// else that answers SNMP.
var lightMakers = []uint32{enterpriseAPC, enterpriseRaritan, 476, 850, 1718, 2606, 3808, 3854, 5528, 19536, 21239, 29462, 38446, 52674}

// memory is what is known of a device from its last full reading.
type memory struct {
	target string
	at     time.Time
	uptime float64
	// columns are the rows of each column that was read, by its place, and values the single values.
	columns map[string]*recalled
	values  map[string]*recalled
	// none are the places with nothing under them, and lists which list the device was found to have.
	none  map[string]bool
	lists map[string]int
}

// recalled is a column with its rows, or a single value.
type recalled struct {
	ix [][]uint32
	// still are the values of one that does not move; it is nil for one that does, which is asked again.
	still []gosnmp.SnmpPDU
	// there is whether the device has the single value.
	there bool
	// used is whether the short reading that goes on now had a use for it.
	used bool
}

// newMemory makes an empty one.
func newMemory(target string, now time.Time) *memory {
	return &memory{target: target, at: now, columns: map[string]*recalled{}, values: map[string]*recalled{}, none: map[string]bool{}, lists: map[string]int{}}
}

// remembered is what the reader knows of a device, taken out while the device is read: two readings of one
// device at a time do not share it.
func (rd *Reader) remembered(t collect.SNMPTarget, now time.Time) *memory {
	if t.DeviceID == 0 {
		return nil
	}
	rd.mu.Lock()
	defer rd.mu.Unlock()
	m := rd.known[t.DeviceID]
	delete(rd.known, t.DeviceID)
	if m == nil || m.target != targetOf(t) || now.Sub(m.at) > maxAge {
		return nil
	}
	return m
}

// remember keeps what a reading found out.
func (rd *Reader) remember(t collect.SNMPTarget, m *memory) {
	if t.DeviceID == 0 || m == nil {
		return
	}
	rd.mu.Lock()
	defer rd.mu.Unlock()
	if rd.known == nil {
		rd.known = map[int64]*memory{}
	}
	rd.known[t.DeviceID] = m
}

// targetOf names what a memory is of: another address, kind or definition is another device.
func targetOf(t collect.SNMPTarget) string {
	return strings.Join([]string{t.Address, t.Kind, definitionsKey(t.Definitions, t.Picked)}, " ")
}

// still marks a column that does not move between two full readings, as a name or a rating.
func still(column int) int { return -column }

// column reads a column of a table that moves: what it had in the last full reading is asked by name in a
// short one.
func (r *run) column(root string, most int, f func(ix []uint32, v gosnmp.SnmpPDU)) error {
	return r.readColumn(root, false, most, f)
}

// fresh reads a column whose rows come and go, as a list of alarms. It is asked every time.
func (r *run) fresh(root string, most int, f func(ix []uint32, v gosnmp.SnmpPDU)) error {
	return r.client.column(root, most, f)
}

// readColumn reads a column out of what is known, or from the device.
func (r *run) readColumn(root string, still bool, most int, f func(ix []uint32, v gosnmp.SnmpPDU)) error {
	return r.pick(root, most, func([]uint32) (use, moves bool) { return true, !still }, f)
}

// pick reads the rows of a column that choose takes, and remembers of each whether it moves. Only those
// are asked for again in a short reading: a unit with a list of a thousand variables has a few that say
// something here.
func (r *run) pick(root string, most int, choose func(ix []uint32) (use, moves bool), f func(ix []uint32, v gosnmp.SnmpPDU)) error {
	if r.recalling {
		if c := r.memory.columns[root]; c != nil {
			c.used = true
			for i, ix := range c.ix {
				v := c.still[i]
				if v.Value == nil {
					var ok bool
					if v, ok = r.answers[root+"."+join(ix)]; !ok {
						// It is gone since: a probe that was pulled.
						continue
					}
				}
				f(ix, v)
			}
			return nil
		}
	}
	kept := &recalled{}
	err := r.client.column(root, most, func(ix []uint32, v gosnmp.SnmpPDU) {
		use, moves := choose(ix)
		if !use {
			return
		}
		kept.ix = append(kept.ix, ix)
		if moves {
			kept.still = append(kept.still, gosnmp.SnmpPDU{})
		} else {
			kept.still = append(kept.still, v)
		}
		f(ix, v)
	})
	if err == nil && r.memory != nil && !r.passing {
		kept.used = true
		r.memory.columns[root] = kept
	}
	return err
}

// once is a part of a full reading that no short one has: nothing of it is remembered.
func (r *run) once(f func() error) func() error {
	return func() error {
		r.passing = true
		defer func() { r.passing = false }()
		return f()
	}
}

// settle forgets what a short reading asked for and had no use for, as the serial number that a full one reads
// from the same table: the next does not ask for it.
func (m *memory) settle() {
	for _, list := range []map[string]*recalled{m.columns, m.values} {
		maps.DeleteFunc(list, func(_ string, c *recalled) bool { return !c.used })
	}
}

// get asks for single values that move, and fixed for those that do not.
func (r *run) get(oids ...string) (map[string]gosnmp.SnmpPDU, error) { return r.values(false, oids) }
func (r *run) fixed(oids ...string) (map[string]gosnmp.SnmpPDU, error) {
	return r.values(true, oids)
}

// values gives single values out of what is known, and asks for the rest.
func (r *run) values(still bool, oids []string) (map[string]gosnmp.SnmpPDU, error) {
	out := map[string]gosnmp.SnmpPDU{}
	var ask []string
	for _, oid := range oids {
		c := (*recalled)(nil)
		if r.recalling {
			if c = r.memory.values[oid]; c != nil {
				c.used = true
			}
		}
		switch {
		case c == nil:
			ask = append(ask, oid)
		case c.there && c.still != nil:
			out[oid] = c.still[0]
		case c.there:
			if v, ok := r.answers[oid]; ok {
				out[oid] = v
			}
		}
	}
	if len(ask) == 0 {
		return out, nil
	}
	got, err := r.client.get(ask...)
	if err != nil {
		return out, err
	}
	for _, oid := range ask {
		v, ok := got[oid]
		if ok {
			out[oid] = v
		}
		if r.memory != nil && !r.passing {
			c := &recalled{there: ok, used: true}
			if ok && still {
				c.still = []gosnmp.SnmpPDU{v}
			}
			r.memory.values[oid] = c
		}
	}
	return out, nil
}

// look asks with one question which of some tables the device has, so that those it has not cost nothing
// more. What is known from before is not asked again.
func (r *run) look(entries ...string) error {
	if r.none == nil {
		r.none = map[string]bool{}
	}
	if r.recalling {
		maps.Copy(r.none, r.memory.none)
		return nil
	}
	for len(entries) > 0 {
		n := min(len(entries), perQuestion)
		some := entries[:n]
		entries = entries[n:]
		have, err := r.there(trimmed(some)...)
		if err != nil {
			return err
		}
		for i, e := range some {
			if !have[i] {
				r.none[e] = true
			}
		}
	}
	if r.memory != nil {
		maps.Copy(r.memory.none, r.none)
	}
	return nil
}

// trimmed are places without the dot at their end.
func trimmed(places []string) []string {
	out := make([]string, len(places))
	for i, p := range places {
		out[i] = strings.TrimSuffix(p, ".")
	}
	return out
}

// recall asks for all values that move of what is known of a device, and tells whether a short reading can
// go by the answers. When it cannot, as after the device restarted with other software, it is read as
// if nothing were known.
func (r *run) recall() (bool, error) {
	m := r.memory
	if m == nil || r.uptime < m.uptime {
		return false, nil
	}
	var ask []string
	for root, c := range m.columns {
		for i, ix := range c.ix {
			if c.still[i].Value == nil {
				ask = append(ask, root+"."+join(ix))
			}
		}
	}
	for oid, c := range m.values {
		if c.there && c.still == nil {
			ask = append(ask, oid)
		}
	}
	if len(ask) == 0 || len(ask) > maxRecalled {
		return false, nil
	}
	// In the order of the tree, which the device finds them in the quickest.
	slices.SortFunc(ask, func(a, b string) int { return compareOIDs(a, b) })
	r.answers = make(map[string]gosnmp.SnmpPDU, len(ask))
	for n := perQuestion; len(ask) > 0; {
		some := ask[:min(n, len(ask))]
		res, err := r.ask(func() (*gosnmp.SnmpPacket, error) { return r.g.Get(some) })
		if err != nil {
			if lost(err) && r.silent {
				return false, errSilent
			}
			if lost(err) {
				// Long answers may be what gets lost.
				n = max(n/4, 1)
				continue
			}
			return false, err
		}
		if res.Error == gosnmp.TooBig && len(some) > 1 {
			n = len(some) / 2
			continue
		}
		if res.Error != gosnmp.NoError || len(res.Variables) == 0 {
			return false, nil
		}
		for _, v := range res.Variables {
			switch v.Type {
			case gosnmp.NoSuchObject, gosnmp.NoSuchInstance, gosnmp.EndOfMibView, gosnmp.Null:
				continue
			}
			r.answers["."+strings.TrimPrefix(v.Name, ".")] = v
		}
		// A device that cuts its answer short is asked for the rest.
		ask = ask[min(len(res.Variables), len(some)):]
	}
	return len(r.answers) > 0, nil
}

// compareOIDs orders names as the tree has them.
func compareOIDs(a, b string) int {
	return slices.Compare(numbersOf(a), numbersOf(b))
}

// numbersOf are the numbers of a name in the tree.
func numbersOf(oid string) []uint32 {
	var out []uint32
	for p := range strings.SplitSeq(strings.Trim(oid, "."), ".") {
		// A name of something that is none is before all others.
		n, _ := strconv.ParseUint(p, 10, 32)
		out = append(out, uint32(n))
	}
	return out
}

// others reads the standard lists of parts and sensors of a device that no list of its maker was found
// for. Of one that has such a list they repeat it: a CMC III has some two hundred sensors there.
func (r *run) others() error {
	if r.found {
		return nil
	}
	var err error
	if r.t.Scope != collect.Status {
		err = r.once(r.inventory)()
	}
	if err == nil && r.readings == nil {
		err = r.sensors()
	}
	return err
}

// gentle has a client ask a device with a weak processor.
func (c *client) gentle() {
	c.weak = true
	c.g.Timeout, c.g.Retries, c.g.ExponentialTimeout = gentleWait, 1, true
	c.rows = gentleRows
}

// restBefore waits until the device has had its rest since the last answer.
func (c *client) restBefore() {
	if !c.weak {
		return
	}
	if d := time.Until(c.rested); d > 0 {
		select {
		case <-c.ctx.Done():
		case <-time.After(d):
		}
	}
}

// restAfter notes how long an answer took, or that there was none.
func (c *client) restAfter(took time.Duration, err error) {
	if !c.weak {
		return
	}
	if err == nil {
		c.rested = time.Now().Add(min(took, maxRest))
		return
	}
	if lost(err) {
		// It is slow, or loses packets: no more of them than needed from here on.
		c.rested = time.Now().Add(lostRest)
		c.g.Retries = 0
		if c.lost++; c.lost >= maxLost {
			c.silent = true
		}
	}
}
