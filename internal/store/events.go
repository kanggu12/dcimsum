package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"math"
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
	// bootSlack is how much the start of a machine may seem to move, by the time a read takes and a clock that
	// is set, without its having started again.
	bootSlack = 2 * 60 * 1000
)

// noteEvents keeps what a run tells of what happened.
func noteEvents(ctx context.Context, tx *sql.Tx, deviceID int64, runSource string, obs *Observation, now model.Millis) error {
	source := facts.SourceOf(runSource)
	var list []model.DeviceEvent
	add := func(from string, at model.Millis, s signs.Sign, message, ref string) {
		if len(list) >= eventsPerRun {
			return
		}
		// A clock that was never set, or that was set wrong when the entry was written, says nothing of when.
		if at > now+10*60*1000 || at < model.Millis(time.Date(2010, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()) {
			at = now
		}
		sum := sha256.Sum256([]byte(ref))
		list = append(list, model.DeviceEvent{Source: from, Ref: hex.EncodeToString(sum[:16]), At: at, SeenAt: now, Kind: s.Kind, Level: s.Level, Part: truncate(s.Part, 120), Message: truncate(message, maxMessage), Fault: s.Fault,
			// What a kernel says can name what the machine is used for.
			Private: from == "os" && message != "" && s.Kind != signs.Boot})
	}
	switch source {
	case "bmc":
		if obs.News.Power != "" {
			add("bmc", now, signs.Sign{Kind: obs.News.Power, Level: signs.Info}, "", "power "+obs.News.Power+" "+strconv.FormatInt(int64(now), 10))
		}
	case "ssh":
		if err := noteBoot(ctx, tx, deviceID, obs, now, add); err != nil {
			return err
		}
		kernelErrors(obs, now, add)
		hardwareCounts(obs, now, add)
	}
	for _, e := range obs.Events {
		at := model.Millis(0)
		if !e.At.IsZero() {
			at = model.Millis(e.At.UnixMilli())
		}
		// IPMI writes "Failure detected" and what of in another place; Redfish writes a sentence that says it.
		message, sign := e.Message, signs.Read(e.Sensor, e.Message, e.Severity)
		if e.Sensor != "" && !strings.HasSuffix(message, ".") && !strings.Contains(strings.ToLower(message), strings.ToLower(e.Sensor)) {
			message = e.Sensor + ": " + message
		}
		add("bmc", at, sign, message, e.Ref)
	}
	if len(list) == 0 {
		return nil
	}
	return saveEvents(ctx, tx, deviceID, list, obs)
}

// saveEvents stores those that are not there yet.
func saveEvents(ctx context.Context, tx *sql.Tx, deviceID int64, list []model.DeviceEvent, obs *Observation) error {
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
	b := batch{tx: tx, into: "INSERT INTO device_events (device_id, source, ref, at, seen_at, kind, level, part, message, fault, private)", after: " ON CONFLICT DO NOTHING"}
	added := 0
	for _, e := range list {
		if have[e.Source+e.Ref] {
			continue
		}
		have[e.Source+e.Ref] = true
		added++
		// The first read of a log has what happened in years: only what is of the last hour is news.
		if e.Level != signs.Info && e.SeenAt-e.At < hourMS {
			obs.News.Bad++
		}
		if err := b.add(ctx, deviceID, e.Source, e.Ref, e.At, e.SeenAt, e.Kind, e.Level, e.Part, sanitize(e.Message), e.Fault, e.Private); err != nil {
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

// noteBoot keeps when the machine started, and that it did so again.
func noteBoot(ctx context.Context, tx *sql.Tx, deviceID int64, obs *Observation, now model.Millis, add func(string, model.Millis, signs.Sign, string, string)) error {
	up, ok := floatIn(obs.Facts["uptime.seconds"])
	if !ok || up < 0 {
		return nil
	}
	at := now - model.Millis(up*1000)
	var last sql.NullInt64
	if err := tx.QueryRowContext(ctx, "SELECT booted_at FROM device_now WHERE device_id = ?", deviceID).Scan(&last); err != nil && err != sql.ErrNoRows {
		return err
	}
	if last.Valid && int64(at) <= last.Int64+bootSlack {
		return nil
	}
	if last.Valid {
		obs.News.Booted = true
		add("os", at, signs.Sign{Kind: signs.Boot, Level: signs.Info}, "", "boot "+strconv.FormatInt(int64(at)/bootSlack, 10))
	}
	_, err := tx.ExecContext(ctx, "UPDATE device_now SET booted_at = ? WHERE device_id = ?", at, deviceID)
	return err
}

// kernelErrors are the errors the kernel logged.
func kernelErrors(obs *Observation, now model.Millis, add func(string, model.Millis, signs.Sign, string, string)) {
	list, _ := obs.Facts["kernel.errors"].([]any)
	up, _ := floatIn(obs.Facts["uptime.seconds"])
	for _, r := range list {
		m, _ := r.(map[string]any)
		when, _ := m["time"].(string)
		message, _ := m["message"].(string)
		at := model.Millis(0)
		if secs, ok := strings.CutSuffix(when, " s"); ok {
			// Of a system without a journal, in seconds since it started.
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
		// Worked out from the uptime a time is another by a second or two at each read.
		ref := when
		if strings.HasSuffix(when, " s") {
			ref = strconv.FormatInt(int64(at)/bootSlack, 10)
		}
		add("os", at, signs.Read("", message, ""), message, ref+" "+message)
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

// hardwareLog are the errors of the hardware in the logs of a device, and that its system stopped, of the last day.
func hardwareLog(ctx context.Context, tx *sql.Tx, deviceID int64) ([]health.LogLine, error) {
	rows, err := tx.QueryContext(ctx, `SELECT source, kind, part, level, message FROM device_events WHERE device_id = ? AND at >= ?
		AND (fault = 1 OR source = 'bmc' AND kind = 'system' AND level = 'critical') ORDER BY at DESC, id DESC LIMIT 500`, deviceID, model.Now()-logSpan)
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
	conds, args := []string{"1 = 1"}, []any{}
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
