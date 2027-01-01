package store

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/metrics"
	"github.com/kanggu12/dcimsum/internal/model"
)

// The power and the air of places over time: racks, rooms and everything. The readings are kept by
// device, so a graph of a place adds up all of its devices, and one of half a year of 20,000 devices
// took most of a minute. So once an hour is over it is added up for every place and kept in
// place_hours (RollPlaces), at first the hours there are already, the newest of them first. A graph
// reads what is kept and adds up the rest itself: it is the same whether the work is done or not.

// placesKept is where it keeps which hours forgetPlaces left what there was of racks, rooms and teams of, as they stand.
const placesKept = "places.kept"

// placesRolled is where the database keeps which hours are in place_hours: the first and the last,
// with none missing between them. Everything before the first reading there is counts as done.
const placesRolled = "places.rolled"

// hoursChanged is where the database has a mark that is another one after each write that changes readings of hours that are
// over: the example as it comes and goes, and what a gateway brings late. What is added up of such hours is read outside of
// the write that keeps it, and is not kept when the mark is another one by then. The notes of what is added up do not tell:
// a second change finds them empty already, and leaves them so.
const hoursChanged = "hours.changed"

// changeHours sets another mark.
func (s *Store) changeHours(ctx context.Context, tx *sql.Tx) error {
	return s.SetMeta(ctx, tx, hoursChanged, rand.Text())
}

// rolledHours are the first and the last hour in place_hours; with none, the first is past the last.
func (s *Store) rolledHours(ctx context.Context, q querier) (from, to int64, err error) {
	return s.hourSpan(ctx, q, placesRolled)
}

// hourSpan reads the first and the last of some hours that the database keeps under a key.
func (s *Store) hourSpan(ctx context.Context, q querier, key string) (from, to int64, err error) {
	v, err := s.GetMeta(ctx, q, key)
	if err != nil || v == "" {
		return 1, 0, err
	}
	if _, err := fmt.Sscanf(v, "%d %d", &from, &to); err != nil {
		// Not as it was written: added up anew.
		return 1, 0, nil
	}
	return from, to, nil
}

// forgetPlaces drops what is added up of everything, of the example's places and of those that are gone, to be added up
// again: for a write that changes the readings of hours that are over, as the example does when it comes and goes. The other
// racks, rooms and teams had none of it in them and keep their hours as they are: a device that was deleted since took its readings along,
// and a month that a report was made of would have less in it than it had. The hours that are kept for longer than the
// readings they are of (prunePlaces) stay too: nothing is there to add them up of.
func (s *Store) forgetPlaces(ctx context.Context, tx *sql.Tx) error {
	if err := s.changeHours(ctx, tx); err != nil {
		return err
	}
	// The highest of each device is of the same hours (peaks.go).
	if err := s.forgetPeaks(ctx, tx); err != nil {
		return err
	}
	// So are those of the meters, which are read of their devices again.
	if err := reopenMeters(ctx, tx, 0); err != nil {
		return err
	}
	if v, err := s.GetMeta(ctx, tx, placesRolled); err != nil || v == "" {
		return err
	}
	// Those of racks go with the readings, so the first of them is how far these ever went back, also when the devices
	// are gone by now, as those of the example are. With no rack every hour is added up again.
	var racks sql.NullInt64
	if err := tx.QueryRowContext(ctx, "SELECT min(hour) FROM place_hours WHERE kind = 'rack'").Scan(&racks); err != nil {
		return err
	}
	oldest, err := oldestHour(ctx, tx)
	if err != nil {
		return err
	}
	from := int64(0)
	if racks.Valid {
		if from = racks.Int64; oldest.Valid {
			from = min(from, oldest.Int64)
		}
	}
	drop := []string{"kind = 'all'"}
	for _, of := range ownPlaces {
		drop = append(drop, "kind = '"+of.kind+"' AND place_id NOT IN ("+of.ids+")")
	}
	for _, which := range drop {
		if _, err := tx.ExecContext(ctx, "DELETE FROM place_hours WHERE "+which+" AND hour >= ?", from); err != nil {
			return err
		}
	}
	first, last, err := s.rolledHours(ctx, tx)
	if err != nil {
		return err
	}
	// Those that were left the last time are still to be added up where the work had not come to them.
	if lo, hi, err := s.hourSpan(ctx, tx, placesKept); err != nil {
		return err
	} else if lo <= hi {
		first, last = min(first, lo), max(last, hi)
	}
	if err := s.SetMeta(ctx, tx, placesKept, strconv.FormatInt(first, 10)+" "+strconv.FormatInt(last, 10)); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM meta WHERE key = '"+placesRolled+"'")
	return err
}

// ownPlaces are the places whose hours stay as they are when the example comes or goes, by the SQL of their ids: all but its
// own. The weeks of its devices are stored one after the other, and what was added up in between has some of them in it.
var ownPlaces = func() []struct{ kind, ids string } {
	const own = " NOT IN (SELECT id FROM example_items WHERE entity = "
	return []struct{ kind, ids string }{
		{"room", "SELECT id FROM rooms WHERE id" + own + "'room')"},
		{"rack", "SELECT id FROM racks WHERE id" + own + "'rack')"},
		{"team", "SELECT id FROM teams WHERE id" + own + "'team')"},
		// partID of every team in every room.
		{"part", "SELECT t.id * 4294967296 + r.id FROM teams t, rooms r WHERE t.id" + own + "'team') AND r.id" + own + "'room')"},
	}
}()

// keptPlaces are the racks, rooms, teams and their parts that forgetPlaces left in some hours.
func (s *Store) keptPlaces(ctx context.Context, q querier, from, to int64) (map[hourOf]*placeHour, error) {
	first, last, err := s.hourSpan(ctx, q, placesKept)
	if err != nil {
		return nil, err
	}
	if from, to = max(from, first), min(to, last); from > to {
		return nil, nil
	}
	out := map[hourOf]*placeHour{}
	for _, of := range ownPlaces {
		rows, err := q.QueryContext(ctx, "SELECT place_id, hour, watts, peak, devices, metered, inlet, units, present FROM place_hours WHERE kind = ? AND place_id IN ("+of.ids+") AND hour >= ? AND hour <= ?", of.kind, from, to)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			k, v := hourOf{area: area{kind: of.kind}}, &placeHour{}
			if err := rows.Scan(&k.id, &k.hour, &v.watts, &v.peak, &v.devices, &v.metered, &v.inlet, &v.units, &v.present); err != nil {
				rows.Close()
				return nil, err
			}
			out[k] = v
		}
		if err := closeRows(rows); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// keep puts what was kept of some hours in the place of what is added up of the readings that are left, and into
// everything what a room had beyond them. Of several rooms whose readings are gone, the highest of everything is the highest
// of each added up: when in the hour each had it is not known any more, and it was no more than that.
func keep(places, kept map[hourOf]*placeHour) {
	of := func(v *float64) float64 {
		if v == nil {
			return 0
		}
		return *v
	}
	for k, was := range kept {
		now := places[k]
		places[k] = was
		if k.kind != "room" || was.watts == nil && was.inlet == nil {
			continue
		}
		if now == nil {
			now = &placeHour{}
		}
		in := hourOf{area{"all", 0}, k.hour}
		all := places[in]
		if all == nil {
			all = &placeHour{}
			places[in] = all
		}
		if more := of(was.watts) - of(now.watts); was.watts != nil {
			watts := of(all.watts) + more
			peak := max(watts, of(all.peak)+of(was.peak)-of(now.peak))
			all.watts, all.peak = &watts, &peak
		}
		all.devices, all.metered = all.devices+was.devices-now.devices, all.metered+was.metered-now.metered
		if was.inlet != nil && (all.inlet == nil || *was.inlet > *all.inlet) {
			all.inlet = was.inlet
		}
	}
}

// reopenHours has the hours from one on added up again: something was stored in them after they were over.
func (s *Store) reopenHours(ctx context.Context, tx *sql.Tx, hour int64) error {
	if err := s.changeHours(ctx, tx); err != nil {
		return err
	}
	first, last, err := s.rolledHours(ctx, tx)
	if err != nil {
		return err
	}
	if err := errors.Join(reopenMeters(ctx, tx, hour), s.reopenReliability(ctx, tx, hour)); err != nil {
		return err
	}
	if lo, hi, err := s.hourSpan(ctx, tx, placesKept); err != nil {
		return err
	} else if lo <= hi && hour <= hi {
		// What was left of them lacks what came now.
		if err := s.SetMeta(ctx, tx, placesKept, strconv.FormatInt(lo, 10)+" "+strconv.FormatInt(hour-1, 10)); err != nil {
			return err
		}
	}
	switch {
	case first > last || hour > last:
	case hour <= first:
		if _, err := tx.ExecContext(ctx, "DELETE FROM meta WHERE key = '"+placesRolled+"'"); err != nil {
			return err
		}
	default:
		if err := s.SetMeta(ctx, tx, placesRolled, strconv.FormatInt(first, 10)+" "+strconv.FormatInt(hour-1, 10)); err != nil {
			return err
		}
	}
	// The highest of each device, which is looked for in the same hours (peaks.go).
	v, err := s.GetMeta(ctx, tx, peaksRolled)
	if err != nil {
		return err
	}
	if seen, err := strconv.ParseInt(v, 10, 64); err == nil && seen >= hour {
		return s.SetMeta(ctx, tx, peaksRolled, strconv.FormatInt(hour-1, 10))
	}
	return nil
}

// area is a rack, a room or everything (id 0).
type area struct {
	kind string
	id   int64
}

// placeHour is a place in one hour.
type placeHour struct {
	watts, peak, inlet *float64
	devices, metered   int64
	// units and present are of a team: the rack units its devices take and how many there are, while anybody counts.
	units, present *int64
}

type hourOf struct {
	area
	hour int64
}

// Which devices a graph is of: those of a rack, of a room, of a team, or all.
type placeScope struct{ room, rack, team int64 }

// where is the SQL for the devices, as d with its rack as r.
func (p placeScope) where() (string, []any) {
	switch {
	case p.rack != 0:
		return " AND d.rack_id = ?", []any{p.rack}
	case p.room != 0:
		return " AND r.room_id = ?", []any{p.room}
	case p.team != 0:
		return " AND " + ofTeam + " = ?", []any{p.team}
	}
	return "", nil
}

func (p placeScope) area() area {
	switch {
	case p.rack != 0:
		return area{"rack", p.rack}
	case p.room != 0:
		return area{"room", p.room}
	case p.team != 0:
		return area{"team", p.team}
	}
	return area{"all", 0}
}

// stands is where a device is, and whose. shared is of one that has a team and stands in a rack that is not all that
// team's: what such a rack draws is not what its team does, and the device is added up for the team by itself.
type stands struct {
	rack, room, team int64
	shared           bool
}

// partID is what a team has in a room, as a place of its own: what is kept of the two overlaps by it.
func partID(team, room int64) int64 { return team<<32 | room }

// pduShare is how much of what the devices of a rack say its PDUs have to measure to be believed to
// feed all of them. A PDU measures a little more than the BMCs add up to, and a BMC is off by some
// percent; well under it, some of the devices are plugged in elsewhere.
const pduShare = 0.8

// byPDUs tells whether the power of a rack is what its PDUs measure: when all of them do, and they
// carry all there is.
func byPDUs(pdus, read int, measured, said float64) bool {
	return pdus > 0 && read == pdus && measured >= pduShare*said
}

// ofPDUs is the SQL for the PDUs that feed a rack, as d: those in it and in use.
const ofPDUs = "d.kind = 'pdu' AND d.status = 'active' AND d.rack_id IS NOT NULL"

// fedAcross are the racks whose PDUs do not measure what is in them and nothing else, of one rack when only is
// not 0: those with a PDU that feeds a device of another rack, that other rack, and those where a PDU is plugged
// into another one of a rack. What such PDUs measure would count for two racks, or twice for one. A UPS, and a
// PDU that stands in no rack, are what a rack's PDU is plugged into itself, which changes nothing.
func fedAcross(ctx context.Context, q querier, only int64) (map[int64]bool, error) {
	// Also of devices that the person does not see: what comes of it is the ids of racks, and nobody is told them.
	ctx = Everything(ctx)
	// From the PDUs on, as there are few of them, and to the cable last, as there is seldom one: SQLite by itself
	// went through the ends of every cable.
	const (
		ends = "x.cable_id = e.cable_id AND x.side <> e.side"
		away = "CASE o.kind WHEN 'ups' THEN 1 = 0 WHEN 'pdu' THEN o.rack_id IS NOT NULL ELSE o.rack_id IS NULL OR o.rack_id <> p.rack_id END"
		live = " CROSS JOIN cables c ON c.id = e.cable_id AND c.kind = 'power' AND c.status <> 'planned' WHERE p.kind = 'pdu' AND p.status = 'active' AND p.rack_id IS NOT NULL"
	)
	query, args := "SELECT DISTINCT p.rack_id, ifnull(o.rack_id, 0) FROM devices p CROSS JOIN cable_ends e ON e.device_id = p.id CROSS JOIN cable_ends x ON "+ends+
		" CROSS JOIN devices o ON o.id = x.device_id AND "+away+live, []any(nil)
	if only != 0 {
		// Of one rack, from its own devices on, whichever end they are at: all PDUs of the installation took 50 ms
		// with 20,000 devices, for each rack that a page or an import asks for.
		query, args = query+" AND p.rack_id = ? UNION SELECT p.rack_id, ifnull(o.rack_id, 0) FROM devices o CROSS JOIN cable_ends x ON x.device_id = o.id CROSS JOIN cable_ends e ON "+ends+
			" CROSS JOIN devices p ON p.id = e.device_id AND "+away+live+" AND o.rack_id = ?", []any{only, only}
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	out := map[int64]bool{}
	for rows.Next() {
		var a, b int64
		if err := rows.Scan(&a, &b); err != nil {
			rows.Close()
			return nil, err
		}
		out[a], out[b] = true, true
	}
	return out, closeRows(rows)
}

// peakBins is how many parts of an hour the highest power of a place is looked for in: the readings
// of its devices are minutes apart, and added up as they stand at the same time.
const peakBins = 12

// mostPeakHours is the most hours of devices that a graph looks for the highest power in while someone
// waits for it. The hours that are kept have it from RollPlaces, which nobody waits for.
const mostPeakHours = 20000

// ofSystems is the SQL for the devices, as d, that say what they draw to their operating system alone: the BMC of the
// others says it, and there the readings of the system need not be looked through.
const ofSystems = "d.id IN (SELECT device_id FROM device_now WHERE power_from = 'ssh')"

// saidBySystem are the ids of those devices.
func saidBySystem(ctx context.Context, q querier) (map[int64]bool, error) {
	list, err := ids(ctx, q, "SELECT device_id FROM device_now WHERE power_from = 'ssh'")
	out := make(map[int64]bool, len(list))
	for _, id := range list {
		out[id] = true
	}
	return out, err
}

// mostHours is more than there are since 1970.
const mostHours = 1 << 20

// addUpPlaces adds up the hours from one to another of the devices of a scope: every rack among them,
// and the rooms and everything as far as the scope holds all of their devices. peaks looks for the
// highest power as well, in the readings themselves, as far as they are kept.
func (s *Store) addUpPlaces(ctx context.Context, q querier, scope placeScope, from, to int64, peaks bool, most int) (map[hourOf]*placeHour, error) {
	if from > to {
		return nil, nil
	}
	// A place in memory for each hour is taken at once: more than a century of them is a mistake in the asking.
	if to-from < 0 || to-from >= mostHours {
		return nil, fmt.Errorf("the hours from %d to %d are too many to add up", from, to)
	}
	n := int(to - from + 1)
	names, err := seriesNames(ctx, q, []string{"power.draw", "temp.inlet"})
	if err != nil {
		return nil, err
	}
	where, args := scope.where()
	at := map[int64]stands{}
	pdus := map[int64]int{}
	rows, err := q.QueryContext(ctx, "SELECT d.id, ifnull(d.rack_id, 0), ifnull(r.room_id, 0), iif("+ofPDUs+", 1, 0), ifnull("+ofTeam+", 0) FROM devices d LEFT JOIN racks r ON r.id = d.rack_id WHERE 1 = 1"+where, args...)
	if err != nil {
		return nil, err
	}
	// The team that all devices of a rack are of, and 0 for a rack of several or of none. Of a team alone the others in
	// the rack are not read here, and a rack is all its own only when it is the team's.
	whose := map[int64]int64{}
	for rows.Next() {
		var id int64
		var st stands
		var pdu bool
		if err := rows.Scan(&id, &st.rack, &st.room, &pdu, &st.team); err != nil {
			rows.Close()
			return nil, err
		}
		at[id] = st
		if team, ok := whose[st.rack]; !ok {
			whose[st.rack] = st.team
		} else if team != st.team {
			whose[st.rack] = 0
		}
		if pdu {
			pdus[st.rack]++
		}
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	if whose, err = s.soleOwners(ctx, q, scope, whose); err != nil {
		return nil, err
	}
	for id, st := range at {
		st.shared = st.team != 0 && (st.rack == 0 || whose[st.rack] == 0)
		at[id] = st
	}
	if len(pdus) > 0 {
		across, err := fedAcross(ctx, q, scope.rack)
		if err != nil {
			return nil, err
		}
		for rack := range across {
			delete(pdus, rack)
		}
	}
	peaks = peaks && (most == 0 || n*len(at) <= most)

	// What each rack comes to in each hour, by what its devices say and by what its PDUs measure; the
	// rack 0 is the devices in none. bins are the parts of an hour, for the highest.
	type sum struct {
		said, measured float64
		devices, read  int
		inlet          *float64
	}
	sums := map[int64][]sum{}
	of := func(rack int64) []sum {
		if sums[rack] == nil {
			sums[rack] = make([]sum, n)
		}
		return sums[rack]
	}
	// The same of the devices of teams that stand in racks of several, by the team and the room (partID).
	shares := map[int64][]sum{}
	share := func(part int64) []sum {
		if shares[part] == nil {
			shares[part] = make([]sum, n)
		}
		return shares[part]
	}
	// The average power of a device in each hour, for the hours in which its readings are gone.
	avgs := map[string]map[int64][]float32{"bmc": {}, "ssh": {}, "snmp": {}}
	const theirs = " AND device_id IN (SELECT d.id FROM devices d LEFT JOIN racks r ON r.id = d.rack_id WHERE "
	devices := map[string]string{"bmc": theirs + "1 = 1" + where + ")", "ssh": theirs + ofSystems + where + ")", "snmp": theirs + ofPDUs + where + ")"}
	systems, err := saidBySystem(ctx, q)
	if err != nil {
		return nil, err
	}
	told := map[[2]int64]bool{}
	for _, source := range []string{"bmc", "ssh", "snmp"} {
		if source == "snmp" && len(pdus) == 0 || source == "ssh" && len(systems) == 0 {
			continue
		}
		rows, err := q.QueryContext(ctx, "SELECT device_id, hour, data FROM sample_hours WHERE source = '"+source+"' AND hour >= ? AND hour <= ?"+devices[source], append([]any{from, to}, args...)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var dev, hour int64
			var data sql.RawBytes
			if err := rows.Scan(&dev, &hour, &data); err != nil {
				rows.Close()
				return nil, err
			}
			rack := of(at[dev].rack)
			h := &rack[hour-from]
			var t *sum
			if at[dev].shared {
				t = &share(partID(at[dev].team, at[dev].room))[hour-from]
			}
			metrics.EachSpan(data, func(id uint64, sp metrics.Span) {
				switch names[id].Metric {
				case "power.draw":
					// In the hour in which one side took over from the other, both said it.
					if systems[dev] && source == "bmc" {
						told[[2]int64{dev, hour}] = true
					} else if source == "ssh" && told[[2]int64{dev, hour}] {
						return
					}
					if source != "snmp" {
						h.said, h.devices = h.said+sp.Avg(), h.devices+1
						if t != nil {
							t.said, t.devices = t.said+sp.Avg(), t.devices+1
						}
					} else {
						h.measured, h.read = h.measured+sp.Avg(), h.read+1
					}
					if peaks {
						if avgs[source][dev] == nil {
							avgs[source][dev] = slices.Repeat([]float32{float32(math.NaN())}, n)
						}
						avgs[source][dev][hour-from] = float32(sp.Avg())
					}
				case "temp.inlet":
					// A PDU has none: what is in front of the machines is what they take in.
					if hi := float64(sp.Max); source == "bmc" && (h.inlet == nil || hi > *h.inlet) {
						h.inlet = &hi
					}
					if hi := float64(sp.Max); t != nil && source == "bmc" && (t.inlet == nil || hi > *t.inlet) {
						t.inlet = &hi
					}
				}
			})
		}
		if err := closeRows(rows); err != nil {
			return nil, err
		}
	}

	bins := map[string]map[int64][]float64{"bmc": {}, "ssh": {}, "snmp": {}}
	theirBins := map[string]map[int64][]float64{"bmc": {}, "ssh": {}, "snmp": {}}
	seen := make([]bool, n)
	if peaks {
		for source, avg := range avgs {
			if len(avg) == 0 {
				continue
			}
			if err := s.addUpBins(ctx, q, source, devices[source], args, from, n, names, at, avg, bins[source], theirBins[source], seen); err != nil {
				return nil, err
			}
		}
	}

	out := map[hourOf]*placeHour{}
	// The parts of the hours of rooms and everything.
	parts := map[hourOf]*[peakBins]float64{}
	racks := make([]int64, 0, len(sums))
	for rack := range sums {
		racks = append(racks, rack)
	}
	// In one order: a sum of fractions depends on it in its last digits.
	slices.Sort(racks)
	roomOf := map[int64]int64{}
	for _, st := range at {
		roomOf[st.rack] = st.room
	}
	// What is in one part of the places in an hour goes into each of them.
	join := func(hour int64, h sum, watts float64, known, metered bool, mine [peakBins]float64, into ...area) {
		for _, p := range into {
			k := hourOf{p, hour}
			v := out[k]
			if v == nil {
				v = &placeHour{}
				out[k], parts[k] = v, new([peakBins]float64)
			}
			v.devices += int64(h.devices)
			if metered {
				v.metered++
			}
			if known {
				if v.watts == nil {
					v.watts = new(float64)
				}
				*v.watts += watts
			}
			if h.inlet != nil && (v.inlet == nil || *h.inlet > *v.inlet) {
				v.inlet = h.inlet
			}
			for b := range mine {
				parts[k][b] += mine[b]
			}
		}
	}
	for _, rack := range racks {
		for i, h := range sums[rack] {
			if h.devices == 0 && h.read == 0 && h.inlet == nil {
				continue
			}
			hour := from + int64(i)
			metered := rack != 0 && byPDUs(pdus[rack], h.read, h.measured, h.said)
			watts, sources := h.said, []string{"bmc", "ssh"}
			if metered {
				watts, sources = h.measured, []string{"snmp"}
			}
			known := metered || h.devices > 0
			var mine [peakBins]float64
			for _, source := range sources {
				if b := bins[source][rack]; b != nil {
					for j := range mine {
						mine[j] += b[i*peakBins+j]
					}
				}
			}
			into := []area{{"all", 0}}
			if rack != 0 {
				into = []area{{"rack", rack}, {"room", roomOf[rack]}, {"all", 0}}
				if team := whose[rack]; team != 0 {
					into = append(into, area{"team", team}, area{"part", partID(team, roomOf[rack])})
				}
			}
			join(hour, h, watts, known, metered, mine, into...)
		}
	}
	for _, part := range sortedKeys(shares) {
		into := []area{{"team", part >> 32}}
		if part&math.MaxUint32 != 0 {
			into = append(into, area{"part", part})
		}
		for i, h := range shares[part] {
			if h.devices == 0 && h.inlet == nil {
				continue
			}
			var mine [peakBins]float64
			for _, source := range []string{"bmc", "ssh"} {
				if b := theirBins[source][part]; b != nil {
					for j := range mine {
						mine[j] += b[i*peakBins+j]
					}
				}
			}
			join(from+int64(i), h, h.said, h.devices > 0, false, mine, into...)
		}
	}
	for k, v := range out {
		if v.watts != nil && seen[k.hour-from] {
			// Never under the average, which can come out higher where a device was read only once.
			top := max(*v.watts, slices.Max(parts[k][:]))
			v.peak = &top
		}
	}
	return out, nil
}

// soleOwners are the racks that are all of one team, with that team. found is what the devices of the scope say: with
// those of one team only, whether there are others in its racks is asked of the racks.
func (s *Store) soleOwners(ctx context.Context, q querier, scope placeScope, found map[int64]int64) (map[int64]int64, error) {
	if scope.team == 0 && scopeOf(ctx) == nil {
		return found, nil
	}
	mixed, err := ids(Everything(ctx), q, "SELECT r.id FROM racks r JOIN devices d ON d.rack_id = r.id GROUP BY r.id HAVING count(DISTINCT coalesce(d.team_id, r.team_id, 0)) > 1")
	for _, rack := range mixed {
		if found[rack] != 0 {
			found[rack] = 0
		}
	}
	return found, err
}

// addUpBins adds the readings of power of one source up over the parts of each hour, by rack, and into theirs by partID
// those of the devices that are added up for it by themselves. A device
// draws in a part what it said last, or first where it has said nothing yet, and in an hour of which
// only the average is left that. seen are the hours with a reading.
func (s *Store) addUpBins(ctx context.Context, q querier, source, devices string, args []any, from int64, n int, names map[uint64]metrics.Series, at map[int64]stands, avgs map[int64][]float32, into, theirs map[int64][]float64, seen []bool) error {
	const part = hourMS / peakBins
	own := make([]float32, n*peakBins)
	none := float32(math.NaN())
	add := func(dev int64) {
		avg := avgs[dev]
		if avg == nil {
			return
		}
		rack := into[at[dev].rack]
		if rack == nil {
			rack = make([]float64, n*peakBins)
			into[at[dev].rack] = rack
		}
		var team []float64
		if at[dev].shared {
			part := partID(at[dev].team, at[dev].room)
			if team = theirs[part]; team == nil {
				team = make([]float64, n*peakBins)
				theirs[part] = team
			}
		}
		for h := range n {
			if avg[h] != avg[h] {
				continue
			}
			in := own[h*peakBins : (h+1)*peakBins]
			v := avg[h]
			for _, x := range in {
				if x == x {
					v = x
					break
				}
			}
			for b, x := range in {
				if x == x {
					v = x
				}
				rack[h*peakBins+b] += float64(v)
				if team != nil {
					team[h*peakBins+b] += float64(v)
				}
			}
		}
		delete(avgs, dev)
	}
	rows, err := q.QueryContext(ctx, "SELECT device_id, at, data FROM samples WHERE source = '"+source+"' AND at >= ? AND at < ?"+devices+" ORDER BY device_id, at", append([]any{from * hourMS, (from + int64(n)) * hourMS}, args...)...)
	if err != nil {
		return err
	}
	var cur int64
	for rows.Next() {
		var dev, when int64
		var data sql.RawBytes
		if err := rows.Scan(&dev, &when, &data); err != nil {
			rows.Close()
			return err
		}
		if dev != cur {
			add(cur)
			cur = dev
			for i := range own {
				own[i] = none
			}
		}
		metrics.EachValue(data, func(id uint64, v float32) {
			if names[id].Metric != "power.draw" {
				return
			}
			b := (when - from*hourMS) / part
			if own[b] != own[b] || v > own[b] {
				own[b] = v
			}
			seen[b/peakBins] = true
		})
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	add(cur)
	// Those with no reading left: their averages.
	for i := range own {
		own[i] = none
	}
	for _, dev := range sortedKeys(avgs) {
		add(dev)
	}
	return nil
}

func sortedKeys[K cmp.Ordered, V any](m map[K]V) []K {
	out := make([]K, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// hoursOfPlaces are the hours from one to another of the places of a kind in a scope: what is kept,
// and the hours that are not yet, added up here.
func (s *Store) hoursOfPlaces(ctx context.Context, q querier, kind string, scope placeScope, from, to int64) (map[hourOf]*placeHour, error) {
	first, last, err := s.rolledHours(ctx, q)
	if err != nil {
		return nil, err
	}
	out := map[hourOf]*placeHour{}
	lo, hi := max(from, first), min(to, last)
	if sc := scopeOf(ctx); kind == "all" && sc != nil && !sc.noTeams() && !sc.noPlaces() {
		if lo <= hi {
			if out, err = s.hoursOfBoth(ctx, q, lo, hi); err != nil {
				return nil, err
			}
		}
	} else if lo <= hi {
		which, args := "place_id = ?", []any{kind, scope.area().id, lo, hi}
		if kind != scope.area().kind {
			which, args = "place_id IN (SELECT id FROM racks)", []any{kind, lo, hi}
			if kind == "team" {
				which = "place_id IN (SELECT id FROM teams)"
			}
			if scope.room != 0 {
				which, args = "place_id IN (SELECT id FROM racks WHERE room_id = ?)", []any{kind, scope.room, lo, hi}
			}
		}
		rows, err := q.QueryContext(ctx, "SELECT place_id, hour, watts, peak, devices, metered, inlet, units, present FROM place_hours WHERE kind = ? AND "+which+" AND hour >= ? AND hour <= ?", args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			k := hourOf{area: area{kind: kind}}
			v := &placeHour{}
			if err := rows.Scan(&k.id, &k.hour, &v.watts, &v.peak, &v.devices, &v.metered, &v.inlet, &v.units, &v.present); err != nil {
				rows.Close()
				return nil, err
			}
			out[k] = v
		}
		if err := closeRows(rows); err != nil {
			return nil, err
		}
	}
	// The hour that is not over, and those before the work has come to them.
	todo := [][2]int64{{from, to}}
	if first <= last {
		todo = [][2]int64{{from, min(to, first-1)}, {max(from, last+1), to}}
	}
	for _, part := range todo {
		more, err := s.addUpPlaces(ctx, q, scope, part[0], part[1], true, mostPeakHours)
		if err != nil {
			return nil, err
		}
		for k, v := range more {
			if k.kind == kind {
				out[k] = v
			}
		}
	}
	return out, nil
}

// young is for how long an hour may lack devices that were not read in it yet: they are read every few minutes.
const young = 10 * 60_000

// leaveYoung takes the hour that a graph ends in out of the hours of each place, for as long as it has just begun and fewer
// devices were read in it than in the one before. What a few of them draw looked like the power of all, which had
// dropped, at the start of every hour.
func leaveYoung(hours map[hourOf]*placeHour, to model.Millis) {
	last := int64(to) / hourMS
	if int64(to)%hourMS >= young {
		return
	}
	for k, v := range hours {
		if before := hours[hourOf{k.area, last - 1}]; k.hour == last && before != nil && v.devices < before.devices {
			delete(hours, k)
		}
	}
}

// hoursOfBoth are the kept hours, all together, of somebody who has places and teams: of their rooms and of their teams,
// without the part that the teams have in those rooms, which is in both. Each is kept as it was in its hour, so that what
// has come or gone since changes nothing of the hours before.
func (s *Store) hoursOfBoth(ctx context.Context, q querier, from, to int64) (map[hourOf]*placeHour, error) {
	rooms, err := ids(ctx, q, "SELECT id FROM my_rooms")
	if err != nil {
		return nil, err
	}
	teams, err := ids(Wholly(ctx), q, "SELECT id FROM teams")
	if err != nil {
		return nil, err
	}
	var parts []int64
	for _, team := range teams {
		for _, room := range rooms {
			parts = append(parts, partID(team, room))
		}
	}
	// By the ids of what is theirs, as the hours of a place are found by them in the index.
	rows, err := q.QueryContext(Everything(ctx), `SELECT hour, sum(CASE WHEN kind = 'part' THEN -watts ELSE watts END), sum(CASE WHEN kind = 'part' THEN -peak ELSE peak END),
		CAST(sum(CASE WHEN kind = 'part' THEN -devices ELSE devices END) AS INTEGER), CAST(sum(CASE WHEN kind = 'part' THEN -metered ELSE metered END) AS INTEGER), max(inlet) FROM place_hours
		WHERE (kind = 'room' AND place_id IN (`+inList(rooms)+") OR kind = 'team' AND place_id IN ("+inList(teams)+") OR kind = 'part' AND place_id IN ("+inList(parts)+")) AND hour >= ? AND hour <= ? GROUP BY hour", from, to)
	if err != nil {
		return nil, err
	}
	out := map[hourOf]*placeHour{}
	for rows.Next() {
		k := hourOf{area: area{"all", 0}}
		v := &placeHour{}
		if err := rows.Scan(&k.hour, &v.watts, &v.peak, &v.devices, &v.metered, &v.inlet); err != nil {
			rows.Close()
			return nil, err
		}
		// The highest of each is of another moment: never under the average.
		if v.watts != nil && v.peak != nil && *v.peak < *v.watts {
			v.peak = v.watts
		}
		out[k] = v
	}
	return out, closeRows(rows)
}

// settled is how long after the end of an hour nothing is stored in it any more: a run that ended with
// it may still be on its way into the database.
const settled = 3 * time.Minute

// backHours is how many hours RollPlaces adds up at once of those that were there before: a day, which
// is as quick to read as one hour of it.
const backHours = 24

// RollPlaces adds up the hours that are over and not kept yet for every place: the new ones, and then
// one part of those before. more is whether there are any left. now is the time.
func (s *Store) RollPlaces(ctx context.Context, now time.Time) (more bool, err error) {
	over := (now.Add(-settled).UnixMilli())/hourMS - 1
	first, last, err := s.rolledHours(ctx, s.Read())
	if err != nil {
		return false, err
	}
	if first > last {
		first, last = over+1, over
	}
	if last < over {
		to := min(over, last+backHours)
		return true, s.rollPlaces(ctx, last+1, to, first, to, true)
	}
	if first == 0 {
		return false, nil
	}
	oldest, err := oldestHour(ctx, s.Read())
	if err != nil {
		return false, err
	}
	if !oldest.Valid || oldest.Int64 >= first {
		// Nothing before it: all there is is done.
		return false, s.rollPlaces(ctx, 1, 0, 0, last, false)
	}
	from := max(oldest.Int64, first-backHours)
	return true, s.rollPlaces(ctx, from, first-1, from, last, false)
}

// rollPlaces adds up some hours and keeps them, and notes that those from first to last are kept. fresh are hours that
// were over just now, for which the devices of each team are counted as they stand.
func (s *Store) rollPlaces(ctx context.Context, from, to, first, last int64, fresh bool) error {
	// Read outside of the write, which nothing else has to wait for then. The hours are over, so that
	// they are the same in it.
	was, err := s.GetMeta(ctx, s.Read(), placesRolled)
	if err != nil {
		return err
	}
	mark, err := s.GetMeta(ctx, s.Read(), hoursChanged)
	if err != nil {
		return err
	}
	places, err := s.addUpPlaces(ctx, s.Read(), placeScope{}, from, to, true, 0)
	if err != nil {
		return err
	}
	kept, err := s.keptPlaces(ctx, s.Read(), from, to)
	if err != nil {
		return err
	}
	keep(places, kept)
	// The weeks before the example were made up with it, and what its teams have now they had in them.
	var always map[int64]bool
	if !fresh && to >= from {
		made, err := ids(ctx, s.Read(), "SELECT id FROM example_items WHERE entity = 'team'")
		if err != nil {
			return err
		}
		always = make(map[int64]bool, len(made))
		for _, id := range made {
			always[id] = true
		}
	}
	if fresh || len(always) > 0 {
		units, _, devices, err := teamUnits(ctx, s.Read(), "", nil)
		if err != nil {
			return err
		}
		for team, n := range devices {
			if !fresh && !always[team] {
				continue
			}
			for h := from; h <= to; h++ {
				k := hourOf{area{"team", team}, h}
				if places[k] == nil {
					places[k] = &placeHour{}
				}
				u := units[team]
				places[k].units, places[k].present = &u, &n
			}
		}
	}
	// The example may come or go while this is added up, and with it the hours (forgetPlaces).
	changed := func(tx *sql.Tx) (bool, error) {
		if now, err := s.GetMeta(ctx, tx, hoursChanged); err != nil || now != mark {
			return true, err
		}
		now, err := s.GetMeta(ctx, tx, placesRolled)
		return now != was, err
	}
	keys := make([]hourOf, 0, len(places))
	for k := range places {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b hourOf) int {
		return cmp.Or(cmp.Compare(a.kind, b.kind), cmp.Compare(a.id, b.id), cmp.Compare(a.hour, b.hour))
	})
	// Some thousand rows to a write, so that a run that waits to store its own is not held up; what is
	// written before the note says so is only written again.
	for part := range slices.Chunk(keys, 2000) {
		if err := s.Write(ctx, func(tx *sql.Tx) error {
			if gone, err := changed(tx); err != nil || gone {
				return err
			}
			b := batch{tx: tx, into: "INSERT INTO place_hours (kind, place_id, hour, watts, peak, devices, metered, inlet, units, present)",
				after: " ON CONFLICT (kind, place_id, hour) DO UPDATE SET watts = excluded.watts, peak = excluded.peak, devices = excluded.devices, metered = excluded.metered, inlet = excluded.inlet, units = excluded.units, present = excluded.present"}
			for _, k := range part {
				v := places[k]
				if err := b.add(ctx, k.kind, k.id, k.hour, rounded(v.watts), rounded(v.peak), v.devices, v.metered, rounded(v.inlet), v.units, v.present); err != nil {
					return err
				}
			}
			return b.write(ctx)
		}); err != nil {
			return err
		}
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		if gone, err := changed(tx); err != nil || gone {
			return err
		}
		return s.SetMeta(ctx, tx, placesRolled, strconv.FormatInt(first, 10)+" "+strconv.FormatInt(last, 10))
	})
}

func rounded(v *float64) *float64 {
	if v == nil {
		return nil
	}
	r := round3(*v)
	return &r
}

// prunePlaces deletes the hours of places older than a time, and those of racks and rooms that are gone. Those of racks
// go with the readings they are of, before one time, and the others, of which there are few, stay for the reports of a
// year (energy.go), until before another.
func (s *Store) prunePlaces(ctx context.Context, racks, before int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{"DELETE FROM place_hours WHERE kind = 'all' AND place_id = 0 AND hour < ?", []any{before}},
			{"DELETE FROM place_hours WHERE kind = 'room' AND place_id IN (SELECT id FROM rooms) AND hour < ?", []any{before}},
			{"DELETE FROM place_hours WHERE kind = 'rack' AND place_id IN (SELECT id FROM racks) AND hour < ?", []any{racks}},
			{"DELETE FROM place_hours WHERE kind = 'room' AND place_id NOT IN (SELECT id FROM rooms)", nil},
			{"DELETE FROM place_hours WHERE kind = 'rack' AND place_id NOT IN (SELECT id FROM racks)", nil},
			{"DELETE FROM place_hours WHERE kind = 'team' AND place_id IN (SELECT id FROM teams) AND hour < ?", []any{before}},
			{"DELETE FROM place_hours WHERE kind = 'team' AND place_id NOT IN (SELECT id FROM teams)", nil},
			{"DELETE FROM place_hours WHERE kind = 'part' AND hour < ?", []any{before}},
		} {
			if _, err := tx.ExecContext(ctx, q.sql, q.args...); err != nil {
				return err
			}
		}
		return pruneEnergy(ctx, tx, before)
	})
}

// PlaceGraph is the power and the hottest air inlet over the devices of a room or a rack, or of
// everything with neither. Power is added up over the devices and temperature is the highest among
// them.
type PlaceGraph struct {
	From  model.Millis `json:"from"`
	To    model.Millis `json:"to"`
	Step  int64        `json:"step"`
	Count int          `json:"count"`
	// Watts is the power added up over the devices that gave a reading in the step, or of a rack whose
	// PDUs all measure what they measure; Devices is how many those were. A sum that dropped because
	// fewer answered must not look like power saved.
	Watts   []*float64 `json:"watts" nullable:"false" doc:"The average power of each step: what the devices say added up, or for a rack whose PDUs are all metered what those measure. An hour that has just begun is null until as many devices were read in it as in the one before, for ten minutes at the most."`
	Peak    []*float64 `json:"peak" nullable:"false" doc:"The highest the power was at once within the step, as read every few minutes; null where only averages are left, and for steps shorter than an hour."`
	Devices []int      `json:"devices" nullable:"false" doc:"How many devices said what they draw."`
	Metered []int      `json:"metered" nullable:"false" doc:"Of how many racks the power is what their PDUs measured."`
	InletC  []*float64 `json:"inlet_c" nullable:"false"`
	// Units and Present are of a team alone.
	Units   []*int64 `json:"units,omitempty" nullable:"false" doc:"Of a team: how many rack units its devices took; null for the time before they were counted."`
	Present []*int64 `json:"present,omitempty" nullable:"false" doc:"Of a team: how many devices it had."`
}

// closeRack is the longest time the graphs of a rack are drawn from the readings themselves: more of
// them are columns too fine to tell apart, and a rack has too few devices for it to take long.
const closeRack = 12 * hourMS

// placeFrame is the step of a place's graph, where it starts and how many it has. raw is that it is
// drawn from the readings and not from the hours, as the graphs of a rack over a short time are.
func (s *Store) placeFrame(ctx context.Context, q querier, scope placeScope, from, to model.Millis, every int64) (step, start int64, count int, raw bool, err error) {
	span := int64(to - from)
	least := int64(hourMS)
	if scope.rack != 0 && span <= closeRack {
		if raw, err = readingsReach(ctx, q, "source = 'bmc' AND device_id IN (SELECT id FROM devices WHERE rack_id = ?)", []any{scope.rack}, from, to); err != nil {
			return 0, 0, 0, false, err
		}
		if raw {
			raw, err = s.stillThere(ctx, q, scope, int64(from)/hourMS, int64(to)/hourMS)
		}
		if err != nil {
			return 0, 0, 0, false, err
		}
		if raw {
			least = max(every, 60_000)
		}
	}
	zone, err := zoneAhead(ctx, q, to)
	if err != nil {
		return 0, 0, 0, false, err
	}
	step = stepFor(span, least)
	start = startOf(int64(from), step, zone)
	return step, start, stepsTo(start, to, step), raw, nil
}

// stillThere tells whether the devices a rack has now are those it had in some hours: the readings of a
// device that came later are of where it was before, and those of one that is gone are gone with it.
// By what is kept of the hours, which its devices of now have to add up to.
func (s *Store) stillThere(ctx context.Context, q querier, scope placeScope, from, to int64) (bool, error) {
	first, last, err := s.rolledHours(ctx, q)
	if err != nil {
		return false, err
	}
	from, to = max(from, first), min(to, last)
	if from > to {
		return true, nil
	}
	kept, err := s.hoursOfPlaces(ctx, q, "rack", scope, from, to)
	if err != nil {
		return false, err
	}
	now, err := s.addUpPlaces(ctx, q, scope, from, to, false, 0)
	if err != nil {
		return false, err
	}
	for h := from; h <= to; h++ {
		k := hourOf{scope.area(), h}
		a, b := kept[k], now[k]
		if (a == nil) != (b == nil) || a != nil && (a.devices != b.devices || a.metered != b.metered) {
			return false, nil
		}
	}
	return true, nil
}

// readingsReach tells whether the readings themselves go back to a time as far as the hours made of
// them do: they are kept for days, and the hours for months. which is the SQL for whose they are.
func readingsReach(ctx context.Context, q querier, which string, args []any, from, to model.Millis) (bool, error) {
	var older int
	args = append(slices.Clone(args), int64(from)/hourMS, int64(to)/hourMS)
	err := q.QueryRowContext(ctx, `SELECT 1 FROM sample_hours h WHERE `+which+` AND hour >= ? AND hour <= ?
		AND (hour + 1) * 3600000 <= ifnull((SELECT min(at) FROM samples s WHERE s.device_id = h.device_id AND s.source = h.source), 9000000000000000) LIMIT 1`, args...).Scan(&older)
	if err == sql.ErrNoRows {
		return true, nil
	}
	return false, err
}

// GetPlaceGraph is the graph of a room, a rack or, with both 0, everything. every is the time between
// two readings of a device, which a step is no shorter than.
func (s *Store) GetPlaceGraph(ctx context.Context, q querier, roomID, rackID, teamID int64, from, to model.Millis, every int64) (*PlaceGraph, error) {
	scope := placeScope{room: roomID, rack: rackID, team: teamID}
	step, start, count, raw, err := s.placeFrame(ctx, q, scope, from, to, every)
	if err != nil {
		return nil, err
	}
	g := &PlaceGraph{From: model.Millis(start), To: to, Step: step, Count: count}
	g.Watts, g.Peak, g.InletC = make([]*float64, count), make([]*float64, count), make([]*float64, count)
	g.Devices, g.Metered = make([]int, count), make([]int, count)
	if raw {
		return g, s.fillClose(ctx, q, g, rackID, every)
	}
	p := scope.area()
	hours, err := s.hoursOfPlaces(ctx, q, p.kind, scope, start/hourMS, int64(to)/hourMS)
	if err != nil {
		return nil, err
	}
	leaveYoung(hours, to)
	if teamID != 0 {
		g.Units, g.Present = make([]*int64, count), make([]*int64, count)
	}
	read := make([]int, count)
	for h := start / hourMS; h <= int64(to)/hourMS; h++ {
		v, i := hours[hourOf{p, h}], int((h*hourMS-start)/step)
		if v == nil || i < 0 || i >= count {
			continue
		}
		if v.watts != nil {
			if g.Watts[i] == nil {
				g.Watts[i] = new(float64)
			}
			// The average of the hours that have one.
			read[i]++
			*g.Watts[i] += (*v.watts - *g.Watts[i]) / float64(read[i])
		}
		g.Peak[i], g.InletC[i] = higher(g.Peak[i], v.peak), higher(g.InletC[i], v.inlet)
		if teamID != 0 && v.units != nil {
			// As it was at the end of the step.
			g.Units[i], g.Present[i] = v.units, v.present
		}
		g.Devices[i], g.Metered[i] = max(g.Devices[i], int(v.devices)), max(g.Metered[i], int(v.metered))
	}
	for i := range count {
		g.Watts[i], g.Peak[i], g.InletC[i] = rounded(g.Watts[i]), rounded(g.Peak[i]), rounded(g.InletC[i])
	}
	return g, nil
}

// TeamsUsage is what the devices of each team came to over some time, by the hours that are over.
func (s *Store) TeamsUsage(ctx context.Context, q querier, from, to model.Millis) ([]model.TeamUsage, error) {
	teams, err := teamRefs(ctx, q)
	if err != nil {
		return nil, err
	}
	if a := AccessOf(ctx); a != nil && a.Narrow() {
		// Of another team, whose name they see on a rack, there is nothing to tell them.
		mine, err := s.AllIDs(Wholly(ctx), q, "teams")
		if err != nil {
			return nil, err
		}
		maps.DeleteFunc(teams, func(id int64, _ *model.TeamRef) bool { return !mine[id] })
	}
	// Whole hours, those that began in the time asked for. Of what has not begun there are none, and a sum of times near the end
	// of all numbers would have come out before their start.
	to = min(to, model.Now())
	if from >= to {
		to = from
	}
	lo, hi := (int64(from)+hourMS-1)/hourMS, (int64(to)-1)/hourMS
	hours, err := s.hoursOfPlaces(ctx, q, "team", placeScope{}, lo, hi)
	if err != nil {
		return nil, err
	}
	type sum struct {
		model.TeamUsage
		units, present, counted int64
	}
	of := map[int64]*sum{}
	for id, t := range teams {
		of[id] = &sum{TeamUsage: model.TeamUsage{TeamRef: *t}}
	}
	keys := make([]hourOf, 0, len(hours))
	for k := range hours {
		keys = append(keys, k)
	}
	// In one order: a sum of fractions depends on it in its last digits.
	slices.SortFunc(keys, func(a, b hourOf) int { return cmp.Or(cmp.Compare(a.id, b.id), cmp.Compare(a.hour, b.hour)) })
	for _, k := range keys {
		v, t := hours[k], of[k.id]
		if t == nil {
			continue
		}
		if v.watts != nil {
			t.Hours++
			t.KWh += *v.watts / 1000
			t.PeakW = higher(t.PeakW, v.peak)
			t.PeakW = higher(t.PeakW, v.watts)
		}
		if v.units != nil && v.present != nil {
			t.counted++
			t.units, t.present = t.units+*v.units, t.present+*v.present
		}
	}
	out := []model.TeamUsage{}
	for _, id := range sortedKeys(of) {
		t := of[id]
		if t.Hours > 0 {
			w := round3(t.KWh * 1000 / float64(t.Hours))
			t.AverageW = &w
		}
		t.KWh, t.PeakW = round3(t.KWh), rounded(t.PeakW)
		if t.counted > 0 {
			u, n := round3(float64(t.units)/float64(t.counted)), round3(float64(t.present)/float64(t.counted))
			t.UnitsAverage, t.DevicesAverage = &u, &n
		}
		out = append(out, t.TeamUsage)
	}
	slices.SortStableFunc(out, func(a, b model.TeamUsage) int { return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}

// higher is the higher of two that may not be there.
func higher(a, b *float64) *float64 {
	if a == nil || b != nil && *b > *a {
		return b
	}
	return a
}

// deviceCells are the readings of one metric of the devices of a rack in the steps of a graph, by
// device. A device is read once in a step or so: where one falls between two of its readings, it
// is as it was in the step before.
func (s *Store) deviceCells(ctx context.Context, q querier, source, metric string, rackID int64, start, step int64, count int, to model.Millis, raw bool, every int64) (map[int64][]metrics.Span, error) {
	names, err := seriesNames(ctx, q, []string{metric})
	if err != nil {
		return nil, err
	}
	out := map[int64][]metrics.Span{}
	put := func(dev, at int64, sp metrics.Span) {
		i := int((at - start) / step)
		if i < 0 || i >= count {
			return
		}
		if out[dev] == nil {
			out[dev] = make([]metrics.Span, count)
		}
		out[dev][i] = out[dev][i].Join(sp)
	}
	query, lo, hi := "SELECT device_id, hour, data FROM sample_hours WHERE source = ? AND hour >= ? AND hour <= ?", start/hourMS, int64(to)/hourMS
	if raw {
		query, lo, hi = "SELECT device_id, at, data FROM samples WHERE source = ? AND at >= ? AND at <= ?", start, int64(to)
	}
	which := " AND device_id IN (SELECT id FROM devices WHERE rack_id = ?"
	switch source {
	case "snmp":
		which = " AND device_id IN (SELECT d.id FROM devices d WHERE d.rack_id = ? AND " + ofPDUs
	case "ssh":
		which = " AND device_id IN (SELECT d.id FROM devices d WHERE d.rack_id = ? AND " + ofSystems
	}
	rows, err := q.QueryContext(ctx, query+which+")", source, lo, hi, rackID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var dev, at int64
		var data sql.RawBytes
		if err := rows.Scan(&dev, &at, &data); err != nil {
			rows.Close()
			return nil, err
		}
		if raw {
			metrics.EachValue(data, func(id uint64, v float32) {
				if _, ok := names[id]; ok {
					put(dev, at, metrics.Span{N: 1, Min: v, Max: v, Sum: v})
				}
			})
		} else {
			metrics.EachSpan(data, func(id uint64, sp metrics.Span) {
				if _, ok := names[id]; ok {
					put(dev, at*hourMS, sp)
				}
			})
		}
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	if raw {
		// Two readings that were late leave a hole; a device that has fallen silent leaves more.
		most := int((2*every + step - 1) / step)
		for _, c := range out {
			since := most + 1
			for i := range c {
				if c[i].N > 0 {
					since = 0
				} else if since++; since <= most && start+int64(i)*step <= int64(to) {
					c[i] = c[i-since]
				}
			}
		}
	}
	return out, nil
}

// fillClose draws the graph of a rack from the readings themselves.
func (s *Store) fillClose(ctx context.Context, q querier, g *PlaceGraph, rackID, every int64) error {
	cells := func(source, metric string) (map[int64][]metrics.Span, error) {
		return s.deviceCells(ctx, q, source, metric, rackID, int64(g.From), g.Step, g.Count, g.To, true, every)
	}
	said, err := s.saidCells(ctx, q, "power.draw", rackID, int64(g.From), g.Step, g.Count, g.To, true, every)
	if err != nil {
		return err
	}
	air, err := cells("bmc", "temp.inlet")
	if err != nil {
		return err
	}
	measured, err := cells("snmp", "power.draw")
	if err != nil {
		return err
	}
	var pdus int
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM devices d WHERE d.rack_id = ? AND "+ofPDUs, rackID).Scan(&pdus); err != nil {
		return err
	}
	if pdus > 0 {
		across, err := fedAcross(ctx, q, rackID)
		if err != nil {
			return err
		}
		if across[rackID] {
			pdus = 0
		}
	}
	for i := range g.Count {
		sum := func(by map[int64][]metrics.Span) (w float64, n int) {
			for _, dev := range sortedKeys(by) {
				if sp := by[dev][i]; sp.N > 0 {
					w, n = w+sp.Avg(), n+1
				}
			}
			return w, n
		}
		w, n := sum(said)
		m, read := sum(measured)
		g.Devices[i] = n
		if byPDUs(pdus, read, m, w) {
			w, g.Metered[i] = m, 1
		} else if n == 0 {
			continue
		}
		w = round3(w)
		g.Watts[i] = &w
	}
	for _, c := range air {
		for i, sp := range c {
			if sp.N > 0 {
				hi := round3(float64(sp.Max))
				g.InletC[i] = higher(g.InletC[i], &hi)
			}
		}
	}
	return nil
}

// RackDevicesGraph is one measure of each device of a rack over the same steps as the rack's own graph.
type RackDevicesGraph struct {
	From    model.Millis `json:"from"`
	To      model.Millis `json:"to"`
	Step    int64        `json:"step"`
	Count   int          `json:"count"`
	Devices []DeviceLine `json:"devices" nullable:"false" doc:"Those with a reading in the time asked for, from the top of the rack down."`
}

// DeviceLine is a device's values, one for each step; null is a step with no reading.
type DeviceLine struct {
	ID     int64      `json:"id"`
	Name   string     `json:"name"`
	Unit   *int64     `json:"u" doc:"The lowest unit it takes; null for one that stands in none."`
	Values []*float64 `json:"values" nullable:"false" doc:"The highest of a step for the air, the average for the power."`
	Last   *float64   `json:"last" doc:"The newest reading in the time asked for."`
}

// saidCells are the cells of what the devices of a rack say themselves: their BMC, and of the power their operating
// system where the BMC does not.
func (s *Store) saidCells(ctx context.Context, q querier, metric string, rackID int64, start, step int64, count int, to model.Millis, raw bool, every int64) (map[int64][]metrics.Span, error) {
	out, err := s.deviceCells(ctx, q, "bmc", metric, rackID, start, step, count, to, raw, every)
	if err != nil || metric != "power.draw" {
		return out, err
	}
	systems, err := s.deviceCells(ctx, q, "ssh", metric, rackID, start, step, count, to, raw, every)
	for dev, cells := range systems {
		if out[dev] == nil {
			out[dev] = cells
			continue
		}
		for i, sp := range cells {
			if out[dev][i].N == 0 {
				out[dev][i] = sp
			}
		}
	}
	return out, err
}

// GetRackDevicesGraph is a measure (RackGraphMetrics) of each device of a rack over time.
func (s *Store) GetRackDevicesGraph(ctx context.Context, q querier, measure string, rackID int64, from, to model.Millis, every int64) (*RackDevicesGraph, error) {
	step, start, count, raw, err := s.placeFrame(ctx, q, placeScope{rack: rackID}, from, to, every)
	if err != nil {
		return nil, err
	}
	g := &RackDevicesGraph{From: model.Millis(start), To: to, Step: step, Count: count, Devices: []DeviceLine{}}
	cells, err := s.saidCells(ctx, q, RackGraphMetrics[measure], rackID, start, step, count, to, raw, every)
	if err != nil {
		return nil, err
	}
	// The newest reading itself, as an hour's average is not what a device says now.
	last, err := s.saidCells(ctx, q, RackGraphMetrics[measure], rackID, max(start, int64(to)-2*hourMS), 60_000, 121, to, true, 60_000)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, "SELECT id, name, position_u FROM devices WHERE rack_id = ? ORDER BY position_u IS NULL, position_u DESC, bay, name", rackID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		l := DeviceLine{Values: make([]*float64, count)}
		if err := rows.Scan(&l.ID, &l.Name, &l.Unit); err != nil {
			rows.Close()
			return nil, err
		}
		if cells[l.ID] == nil {
			continue
		}
		for i, sp := range cells[l.ID] {
			if sp.N == 0 {
				continue
			}
			v := sp.Avg()
			if measure == "inlet" {
				v = float64(sp.Max)
			}
			l.Values[i] = rounded(&v)
			l.Last = l.Values[i]
		}
		for _, sp := range last[l.ID] {
			if sp.N > 0 {
				v := sp.Avg()
				l.Last = rounded(&v)
			}
		}
		g.Devices = append(g.Devices, l)
	}
	return g, closeRows(rows)
}

// FirstPlaceReading is the time of the first hour kept of a place from a time on, 0 when there is none.
func (s *Store) FirstPlaceReading(ctx context.Context, q querier, roomID, rackID, teamID int64, from model.Millis) (model.Millis, error) {
	scope := placeScope{room: roomID, rack: rackID, team: teamID}
	first, last, err := s.rolledHours(ctx, q)
	if err != nil {
		return 0, err
	}
	at := int64(from) / hourMS
	var hour sql.NullInt64
	if at >= first && at <= last {
		p := scope.area()
		if err := q.QueryRowContext(ctx, "SELECT min(hour) FROM place_hours WHERE kind = ? AND place_id = ? AND hour >= ?", p.kind, p.id, at).Scan(&hour); err != nil || hour.Valid {
			return model.Millis(hour.Int64 * hourMS), err
		}
	}
	where, args := scope.where()
	err = q.QueryRowContext(ctx, `SELECT min(h) FROM (SELECT (SELECT min(hour) FROM sample_hours WHERE device_id = d.id AND source = w.source AND hour >= ?) AS h
		FROM (SELECT 'bmc' AS source UNION ALL SELECT 'ssh') w, devices d LEFT JOIN racks r ON r.id = d.rack_id WHERE 1 = 1`+where+") oldest", append([]any{at}, args...)...).Scan(&hour)
	return model.Millis(hour.Int64 * hourMS), err
}
