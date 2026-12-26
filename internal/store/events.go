package store

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/facts"
	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/signs"
)

// What happened to a device, as its BMC's log tells it and as its own system does. Each is read as it is written, and
// says which of the two it is of.

// LogEntry is an entry of a BMC's log. At is by the clock of this server, and zero where the BMC did not know;
// Ref tells it from every other entry.
type LogEntry struct {
	At                        time.Time
	Severity, Sensor, Message string
	Ref                       string
}

// News is what a run found that was not known before it.
type News struct {
	// Power is on or off when the BMC says another one than before, and Booted that the machine started again.
	Power  string
	Booted bool
	// Bad is how many entries that are more than information were added, and Counted that the hardware
	// counted errors of its own.
	Bad     int
	Counted bool
	// Else is whether more than its readings is another than before: a fact, an entry of its log, or an issue that came
	// or went.
	Else bool
}

// Any tells whether there is something the other side of the machine may know more of.
func (n News) Any() bool { return n.Power != "" || n.Booted || n.Bad > 0 || n.Counted }

const (
	// maxEvents is the most that is kept of one device: a disk that fails can fill a log by the minute.
	maxEvents = 3000
	// eventsPerRun is the most one run adds.
	eventsPerRun = 250
	// maxMessage is as long as an entry is kept.
	maxMessage = 600
	// manyCorrected is how many corrected memory errors of one module between two reads are more than the odd
	// one that every machine has: a module that has so many is on its way out.
	manyCorrected = 100
	// bootMoves is how much the start of a machine may seem to move before it is written down anew, and bootSlack how
	// much it may by the time that a read takes. readSlack is that of the slowest read somebody may allow.
	bootMoves = 30 * 1000
	bootSlack = 2 * 60 * 1000
	readSlack = 5 * 60 * 1000
)

// What an entry of a BMC's log was read by, as its ref begins: the log itself over IPMI, also from inside the machine,
// where an entry has its number and its time, or Redfish, which writes the same entries in words of its own.
const (
	readByIPMI    = "i:"
	readByRedfish = "r:"
	// selRef is how the ref of an entry begins that was read as IPMI has it: its number and its time by the BMC's own
	// clock follow (collect.SELRef).
	selRef = "SEL "
)

// entry is what a run tells and is not stored yet.
type entry struct {
	model.DeviceEvent
	// undated is an entry of a log that does not say when it was, and twin one that is there already as it was read in
	// another way: kept for its name alone, so that it is known the next time.
	undated, twin bool
	// num is its number in the log, as IPMI has it.
	num int64
}

// noteEvents keeps what a run tells of what happened. seen is when the side it is of answered last before this run, 0 for
// the first time.
func noteEvents(ctx context.Context, tx *sql.Tx, deviceID int64, runSource string, obs *Observation, seen, now model.Millis) error {
	source := facts.SourceOf(runSource)
	var list []entry
	add := func(from string, at model.Millis, s signs.Sign, message, ref string) {
		if len(list) >= eventsPerRun {
			return
		}
		// A clock that was never set, or that was set wrong when the entry was written, says nothing of when.
		undated := at > now+10*60*1000 || at < model.Millis(time.Date(2010, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli())
		if undated {
			at = now
		}
		way, num := "", int64(0)
		if from == "bmc" && message != "" {
			way = readByRedfish
			if rest, ok := strings.CutPrefix(ref, selRef); ok {
				way = readByIPMI
				first, _, _ := strings.Cut(rest, " ")
				num, _ = strconv.ParseInt(first, 10, 64)
			}
		}
		sum := sha256.Sum256([]byte(ref))
		list = append(list, entry{DeviceEvent: model.DeviceEvent{Source: from, Ref: way + hex.EncodeToString(sum[:16]), At: at, SeenAt: now, Kind: s.Kind, Level: s.Level, Part: truncate(s.Part, 120), Message: truncate(message, maxMessage), Fault: s.Fault,
			// What a kernel says can name what the machine is used for.
			Private: from == "os" && message != "" && s.Kind != signs.Boot}, undated: undated, num: num})
	}
	// In a log read from inside the times are of the BMC's clock, and how far off that is only the BMC itself says.
	ahead := model.Millis(0)
	if source == "ssh" {
		boot, err := noteBoot(ctx, tx, deviceID, obs, seen, now, add)
		if err != nil {
			return err
		}
		kernelErrors(obs, boot, now, add)
		hardwareCounts(obs, now, add)
		if len(obs.Events) > 0 {
			if ahead, err = clockAhead(ctx, tx, deviceID); err != nil {
				return err
			}
		}
	}
	for _, e := range obs.Events {
		at := model.Millis(0)
		if !e.At.IsZero() {
			at = model.Millis(e.At.UnixMilli()) - ahead
		}
		// IPMI writes "Failure detected" and what of in another place; Redfish writes a sentence that says it.
		message, sign := e.Message, signs.Read(e.Sensor, e.Message, e.Severity)
		if e.Sensor != "" && !strings.HasSuffix(message, ".") && !strings.Contains(strings.ToLower(message), strings.ToLower(e.Sensor)) {
			message = e.Sensor + ": " + message
		}
		// That the system stopped is no error of the hardware, and is to be looked at all the same.
		sign.Fault = sign.Fault || sign.Kind == signs.System && sign.Level == signs.Critical
		ref := e.Ref
		if e.At.IsZero() {
			// Without a time a number says nothing of which entry it is once the log was cleared.
			ref += " " + sign.Kind
		}
		add("bmc", at, sign, message, ref)
	}
	if source == "bmc" && obs.News.Power != "" {
		add("bmc", now, signs.Sign{Kind: obs.News.Power, Level: signs.Info}, "", "power "+obs.News.Power+" "+strconv.FormatInt(int64(now), 10))
	}
	if len(list) == 0 {
		return nil
	}
	return saveEvents(ctx, tx, deviceID, list, obs)
}

// clockAhead is by how much the clock of a device's BMC is ahead, as the BMC said when it was read last.
func clockAhead(ctx context.Context, tx *sql.Tx, deviceID int64) (model.Millis, error) {
	var v sql.NullString
	if err := tx.QueryRowContext(ctx, "SELECT value FROM facts WHERE device_id = ? AND key = 'bmc.clock_offset_seconds'", deviceID).Scan(&v); err != nil && err != sql.ErrNoRows {
		return 0, err
	}
	secs, err := strconv.ParseFloat(v.String, 64)
	if err != nil {
		return 0, nil
	}
	return model.Millis(secs * 1000), nil
}

// sameMoment is how far apart the times of one entry of a BMC's log may be that was read in two ways: how far off its
// clock is was measured at each.
const sameMoment = 10 * 1000

// sameSwitch is how far apart the entry of a log that a machine was turned on or off may be from the moment at which
// its BMC was first seen to say so.
const sameSwitch = 15 * 60 * 1000

// saveEvents stores those that are not there yet.
func saveEvents(ctx context.Context, tx *sql.Tx, deviceID int64, list []entry, obs *Observation) error {
	args := []any{deviceID}
	for _, e := range list {
		args = append(args, e.Ref)
	}
	have := map[string]bool{}
	rows, err := tx.QueryContext(ctx, "SELECT source, ref FROM device_events WHERE device_id = ? AND ref IN ("+marks(len(list))+")", args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var source, ref string
		if err := rows.Scan(&source, &ref); err != nil {
			rows.Close()
			return err
		}
		have[source+ref] = true
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	// Up to which number the log is known: what is before it and says no time is not of now.
	known := int64(0)
	list = slices.DeleteFunc(list, func(e entry) bool {
		if !have[e.Source+e.Ref] {
			return false
		}
		known = max(known, e.num)
		return true
	})
	if list, err = notTwice(ctx, tx, deviceID, list, known); err != nil {
		return err
	}
	b := batch{tx: tx, into: "INSERT INTO device_events (device_id, source, ref, at, seen_at, kind, level, part, message, fault, private, twin)", after: " ON CONFLICT DO NOTHING"}
	added := 0
	for _, e := range list {
		if have[e.Source+e.Ref] {
			continue
		}
		have[e.Source+e.Ref] = true
		added++
		// The first read of a log has what happened in years: only what is of the last hour is news.
		if e.Level != signs.Info && e.SeenAt-e.At < hourMS && !e.undated && !e.twin {
			obs.News.Bad++
		}
		if err := b.add(ctx, deviceID, e.Source, e.Ref, e.At, e.SeenAt, e.Kind, e.Level, e.Part, sanitize(e.Message), e.Fault && !e.twin, e.Private, e.twin); err != nil {
			return err
		}
	}
	if err := b.write(ctx); err != nil || added == 0 {
		return err
	}
	// The oldest go when there are too many. Some more at once, so that it is not done with every entry.
	var n int64
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM device_events WHERE device_id = ?", deviceID).Scan(&n); err != nil || n <= maxEvents {
		return err
	}
	var before int64
	if err := tx.QueryRowContext(ctx, "SELECT at FROM device_events WHERE device_id = ? ORDER BY at DESC LIMIT 1 OFFSET ?", deviceID, maxEvents*9/10).Scan(&before); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM device_events WHERE device_id = ? AND at <= ?", deviceID, before)
	return err
}

// apart is how long lies between two moments.
func apart(a, b model.Millis) model.Millis { return max(a-b, b-a) }

// logged is an entry of a BMC's log that is stored.
type loggedEntry struct {
	way, kind, part string
	at              model.Millis
	id              int64
	// taken is one that has its twin already.
	taken bool
}

// sameEntry tells whether two entries that were read in two ways can be one: of one moment, and of one thing as far as
// both say it. Two faults of one second are two.
func sameEntry(o *loggedEntry, kind, part string, at model.Millis) bool {
	return apart(o.at, at) <= sameMoment && (o.kind == kind || o.kind == signs.Other || kind == signs.Other) &&
		(o.part == "" || part == "" || o.part == part || signs.SameModule(o.part, part))
}

// notTwice finds what is there already under another name. One log can be read over Redfish, over IPMI and from inside the
// machine, as when its network interface did not answer for a while; and that a machine was turned off is seen in its
// state as well as written in its log. known is up to which number the log was read before.
func notTwice(ctx context.Context, tx *sql.Tx, deviceID int64, list []entry, known int64) ([]entry, error) {
	first, last := model.Millis(math.MaxInt64), model.Millis(0)
	for _, e := range list {
		if e.Source == "bmc" {
			first, last = min(first, e.At), max(last, e.At)
		}
	}
	if last == 0 {
		return list, nil
	}
	var there []*loggedEntry
	rows, err := tx.QueryContext(ctx, "SELECT id, ref, kind, part, at FROM device_events WHERE device_id = ? AND source = 'bmc' AND at >= ? AND at <= ? ORDER BY at, id", deviceID, first-sameSwitch, last+sameSwitch)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		o := &loggedEntry{}
		var ref string
		if err := rows.Scan(&o.id, &ref, &o.kind, &o.part, &o.at); err != nil {
			rows.Close()
			return nil, err
		}
		o.way = wayRead(ref)
		there = append(there, o)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	// In which ways the log was read before.
	var ways []string
	for _, way := range []string{readByIPMI, readByRedfish} {
		var any bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM device_events WHERE device_id = ? AND source = 'bmc' AND ref LIKE ?)", deviceID, way+"%").Scan(&any); err != nil {
			return nil, err
		}
		if any {
			ways = append(ways, way)
		}
	}
	// twinOf takes the entry of the other way that is nearest in time. Each is the twin of one alone.
	twinOf := func(way, kind, part string, at model.Millis) bool {
		var best *loggedEntry
		for _, o := range there {
			if o.way == "" || o.way == way || o.taken || !sameEntry(o, kind, part, at) {
				continue
			}
			if best == nil || apart(o.at, at) < apart(best.at, at) {
				best = o
			}
		}
		if best == nil {
			return false
		}
		best.taken = true
		return true
	}
	if len(ways) == 2 {
		for _, o := range there {
			if o.way == readByRedfish && !o.taken {
				o.taken = twinOf(o.way, o.kind, o.part, o.at)
			}
		}
	}
	var out []entry
	var instead []int64
	for _, e := range list {
		way := wayRead(e.Ref)
		switch {
		case e.Source != "bmc":
		case way == "":
			// The state alone: the log says the same with more words, there already or read with this.
			if slices.ContainsFunc(there, func(o *loggedEntry) bool {
				return o.kind == e.Kind && o.way != "" && apart(o.at, e.At) <= sameSwitch
			}) || slices.ContainsFunc(list, func(o entry) bool {
				return o.Source == "bmc" && o.Kind == e.Kind && wayRead(o.Ref) != "" && apart(o.At, e.At) <= sameSwitch
			}) {
				continue
			}
		case e.undated:
			// The first read of a log has entries of years ago, and of one that has no time nobody knows that it is. Read
			// in another way before, it is there under another name.
			seen := slices.Contains(ways, way)
			if old := !seen || e.num != 0 && e.num < known; old {
				e.Fault, e.twin = false, !seen && len(ways) > 0
			} else {
				e.undated = false
			}
		default:
			e.twin = twinOf(way, e.Kind, e.Part, e.At)
			if e.Kind == signs.On || e.Kind == signs.Off {
				for _, o := range there {
					if o.kind == e.Kind && o.way == "" && apart(o.at, e.At) <= sameSwitch {
						instead = append(instead, o.id)
					}
				}
			}
		}
		out = append(out, e)
	}
	if len(instead) > 0 {
		if _, err := tx.ExecContext(ctx, "DELETE FROM device_events WHERE id IN ("+marks(len(instead))+")", anys(instead)...); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// wayRead is what an entry was read by, empty for one that is of no log.
func wayRead(ref string) string {
	if strings.HasPrefix(ref, readByIPMI) || strings.HasPrefix(ref, readByRedfish) {
		return ref[:2]
	}
	return ""
}

// noteBoot keeps when the machine started, and that it did so again: a Linux gives each start an id of its own, which it
// gives back. Of one that does not, it is up for less long than it was the last time, or started after that. That its
// start seems to move says nothing by itself: a clock that runs a few seconds a day off moves it by minutes in a month,
// and one that is set by any time at once.
func noteBoot(ctx context.Context, tx *sql.Tx, deviceID int64, obs *Observation, seen, now model.Millis, add func(string, model.Millis, signs.Sign, string, string)) (boot string, err error) {
	var last sql.NullInt64
	var id string
	if err := tx.QueryRowContext(ctx, "SELECT booted_at, boot_id FROM device_now WHERE device_id = ?", deviceID).Scan(&last, &id); err != nil && err != sql.ErrNoRows {
		return "", err
	}
	boot = cmp.Or(obs.BootID, id)
	up, ok := floatIn(obs.Facts["uptime.seconds"])
	if !ok || up < 0 {
		return boot, nil
	}
	at := now - model.Millis(up*1000)
	was := model.Millis(last.Int64)
	if last.Valid && apart(at, was) < bootMoves && boot == id {
		return boot, nil
	}
	again := false
	if obs.BootID != "" && id != "" {
		again = obs.BootID != id
	} else if last.Valid && seen > 0 && obs.BootID == "" {
		// How long it was up the last time. One that had only just started then is told by its being up for less alone: a
		// read that takes a minute moves the start by as much.
		upThen := seen - was
		again = now-at < upThen-readSlack || at > seen+bootSlack/2 || at > seen && upThen > bootSlack
	}
	if again {
		obs.News.Booted = true
		add("os", at, signs.Sign{Kind: signs.Boot, Level: signs.Info}, "", cmp.Or(boot, "boot "+strconv.FormatInt(int64(at)/bootSlack, 10)))
	}
	_, err = tx.ExecContext(ctx, "UPDATE device_now SET booted_at = ?, boot_id = ? WHERE device_id = ?", at, boot, deviceID)
	return boot, err
}

// kernelErrors are the errors the kernel logged.
func kernelErrors(obs *Observation, boot string, now model.Millis, add func(string, model.Millis, signs.Sign, string, string)) {
	list, _ := obs.Facts["kernel.errors"].([]any)
	up, _ := floatIn(obs.Facts["uptime.seconds"])
	for _, r := range list {
		m, _ := r.(map[string]any)
		when, _ := m["time"].(string)
		message, _ := m["message"].(string)
		at := model.Millis(0)
		ref := when + " " + message
		if secs, ok := strings.CutSuffix(when, " s"); ok {
			// Of a system without a journal, in seconds since it started. It is told apart by those: worked out from the
			// uptime the time is another by some seconds at each read. Of another start the same seconds are others.
			ref = boot + " " + ref
			if n, err := strconv.ParseFloat(secs, 64); err == nil {
				at = now - model.Millis((up-n)*1000)
			}
		} else {
			for _, form := range []string{"2006-01-02T15:04:05-0700", time.RFC3339} {
				if t, err := time.Parse(form, when); err == nil {
					at = model.Millis(t.UnixMilli())
					break
				}
			}
		}
		add("os", at, signs.Read("", message, ""), message, ref)
	}
}

// hardwareCounts are the errors that the hardware counted and that needed no root to read: those that were not corrected,
// and corrected ones when they come in numbers.
func hardwareCounts(obs *Observation, now model.Millis, add func(string, model.Millis, signs.Sign, string, string)) {
	each := func(key string, f func(m map[string]any)) {
		list, _ := obs.Facts[key].([]any)
		for _, r := range list {
			if m, ok := r.(map[string]any); ok {
				f(m)
			}
		}
	}
	ref := func(what string) string { return what + " " + strconv.FormatInt(int64(now), 10) }
	each("memory.errors", func(m map[string]any) {
		part, _ := m["module"].(string)
		if n, _ := floatIn(m["new_uncorrected"]); n > 0 {
			obs.News.Counted = true
			add("os", now, signs.Sign{Kind: signs.Memory, Part: part, Level: signs.Critical, Fault: true}, fmt.Sprintf("Uncorrected memory errors counted: %d", int64(n)), ref("ue "+part))
		} else if n, _ := floatIn(m["new_corrected"]); n >= manyCorrected {
			obs.News.Counted = true
			add("os", now, signs.Sign{Kind: signs.Memory, Part: part, Level: signs.Warning, Fault: true}, fmt.Sprintf("Corrected memory errors counted: %d", int64(n)), ref("ce "+part))
		}
	})
	each("pci.errors", func(m map[string]any) {
		if n, _ := floatIn(m["new_uncorrected"]); n > 0 {
			slot, _ := m["slot"].(string)
			obs.News.Counted = true
			add("os", now, signs.Sign{Kind: signs.PCI, Part: slot, Level: signs.Critical, Fault: true}, fmt.Sprintf("Uncorrected PCI errors counted: %d", int64(n)), ref("pci "+slot))
		}
	})
}

// logSpan is how long an error of the hardware stays an issue after the last entry that says it: a module that had one
// at night is still to be looked at in the morning, and one of last week that came once is history.
const logSpan = 24 * hourMS

// hardwareLog are the errors in the logs of a device that somebody has to look at, of the last day.
func hardwareLog(ctx context.Context, tx *sql.Tx, deviceID int64) ([]health.LogLine, error) {
	rows, err := tx.QueryContext(ctx, "SELECT source, kind, part, level, message FROM device_events WHERE "+hardwareErrors(ctx), deviceID)
	if err != nil {
		return nil, err
	}
	var out []health.LogLine
	for rows.Next() {
		var l health.LogLine
		if err := rows.Scan(&l.Source, &l.Kind, &l.Part, &l.Level, &l.Message); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, l)
	}
	return out, closeRows(rows)
}

// hardwareErrors is the SQL for the entries that hardwareLog reads, of the device ?.
func hardwareErrors(ctx context.Context) string {
	return fmt.Sprintf("device_id = ? AND at >= %d AND fault = 1 ORDER BY at DESC, id DESC LIMIT 500", asOf(ctx)-logSpan)
}

// floatIn is a number of a fact, in whichever form its parser left it.
func floatIn(v any) (float64, bool) {
	switch n := v.(type) {
	case int64:
		return float64(n), true
	case int:
		return float64(n), true
	case float64:
		return n, !math.IsNaN(n) && !math.IsInf(n, 0)
	}
	return 0, false
}

// EventFilter selects what happened.
type EventFilter struct {
	DeviceID, RoomID, RackID int64
	// Source is bmc or os, Kind one of signs.Kinds, and Bad keeps what is more than information.
	Source, Kind string
	Bad          bool
	From, To     *model.Millis
	Q            string
	// Before pages by "older than this one".
	Before int64
	Limit  int
	// Private gives the words of a kernel too, which are not for everybody.
	Private bool
}

// eventFrom is where an entry's device and place come from.
const eventFrom = " FROM device_events e JOIN devices d ON d.id = e.device_id LEFT JOIN racks r ON r.id = d.rack_id"

func (f EventFilter) where() (string, []any) {
	conds, args := []string{"e.twin = 0"}, []any{}
	add := func(c string, a ...any) { conds, args = append(conds, c), append(args, a...) }
	if f.DeviceID != 0 {
		add("e.device_id = ?", f.DeviceID)
	}
	if f.RoomID != 0 {
		add(roomOf+" = ?", f.RoomID)
	}
	if f.RackID != 0 {
		add("d.rack_id = ?", f.RackID)
	}
	if f.Source != "" {
		add("e.source = ?", f.Source)
	}
	if f.Kind != "" {
		add("e.kind = ?", f.Kind)
	}
	if f.Bad {
		add("e.level <> 'info'")
	}
	if f.From != nil {
		add("e.at >= ?", *f.From)
	}
	if f.To != nil {
		add("e.at <= ?", *f.To)
	}
	if t := strings.TrimSpace(f.Q); t != "" {
		like := "%" + likeEscape(t) + "%"
		if f.Private {
			add(`(d.name LIKE ? ESCAPE '\' OR e.part LIKE ? ESCAPE '\' OR e.message LIKE ? ESCAPE '\')`, like, like, like)
		} else {
			// Finding by words that are not shown would show them.
			add(`(d.name LIKE ? ESCAPE '\' OR e.part LIKE ? ESCAPE '\' OR e.private = 0 AND e.message LIKE ? ESCAPE '\')`, like, like, like)
		}
	}
	if f.Before != 0 {
		// By time and then by id, as entries are read in another order than they happened.
		add("(e.at < (SELECT at FROM device_events WHERE id = ?) OR e.at = (SELECT at FROM device_events WHERE id = ?) AND e.id < ?)", f.Before, f.Before, f.Before)
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// ListEvents lists what happened, the newest first.
func (s *Store) ListEvents(ctx context.Context, q querier, f EventFilter) ([]model.DeviceEvent, error) {
	where, args := f.where()
	rows, err := q.QueryContext(ctx, `SELECT e.id, e.device_id, d.name, d.rack_id, ifnull(r.name, ''), d.position_u, e.source, e.at, e.seen_at, e.kind, e.level, e.part, e.message, e.fault, e.private`+
		eventFrom+where+" ORDER BY e.at DESC, e.id DESC LIMIT "+itoa(pageLimit(f.Limit, 100)), args...)
	if err != nil {
		return nil, err
	}
	out := []model.DeviceEvent{}
	for rows.Next() {
		var e model.DeviceEvent
		if err := rows.Scan(&e.ID, &e.DeviceID, &e.DeviceName, &e.RackID, &e.RackName, &e.PositionU, &e.Source, &e.At, &e.SeenAt, &e.Kind, &e.Level, &e.Part, &e.Message, &e.Fault, &e.Private); err != nil {
			rows.Close()
			return nil, err
		}
		if e.Private && !f.Private {
			e.Message = ""
		}
		out = append(out, e)
	}
	return out, closeRows(rows)
}
