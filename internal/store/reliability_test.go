package store

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

const day = 24 * hourMS

var rulesOfTests = model.ReliabilityRules{Target: 99.9, Measure: "answers", Hours: "always", WorkDays: "mon,tue,wed,thu,fri", WorkFrom: "09:00", WorkTo: "18:00", BriefMinutes: 5, Planned: true}

// rolledAll does what the program does every few minutes until there is nothing left to do.
func rolledAll(t *testing.T, s *Store, now model.Millis) {
	t.Helper()
	for range 500 {
		more, err := s.RollReliability(context.Background(), now.Time(), 0)
		if err != nil {
			t.Fatal(err)
		}
		if !more {
			return
		}
	}
	t.Fatal("it never ends")
}

// hadIssue adds an issue that a device had, from one time to another; 0 for not over and for not acknowledged.
func hadIssue(t *testing.T, s *Store, device int64, code, level string, opened, acked, closed int64) (id int64) {
	t.Helper()
	or := func(v int64) any {
		if v == 0 {
			return nil
		}
		return v
	}
	write(t, s, func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO issues (device_id, code, level, opened_at, acked_at, closed_at) VALUES (?, ?, ?, ?, ?, ?)", device, code, level, opened, or(acked), or(closed)); err != nil {
			return err
		}
		return tx.QueryRow("SELECT max(id) FROM issues").Scan(&id)
	})
	return id
}

// heard has a device read in the hours from one time up to another, as if it had been on record all along.
func heard(t *testing.T, s *Store, device int64, from, to int64) {
	t.Helper()
	readFor(t, s, device, "bmc", from/hourMS, to/hourMS, map[string]any{"bmc.power_watts": 100.0})
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE devices SET created_at = ? WHERE id = ? AND created_at > ?", from, device, from)
		return err
	})
}

// lastDays is the report of the last days, without the first and the last part of a day.
func lastDays(t *testing.T, s *Store, ctx context.Context, now int64, days int, change ...func(f *ReliabilityFilter, r *model.ReliabilityRules)) *model.Reliability {
	t.Helper()
	f := ReliabilityFilter{From: time.UnixMilli(now - int64(days)*day).UTC(), To: time.UnixMilli(now).UTC()}
	rules := rulesOfTests
	for _, c := range change {
		c(&f, &rules)
	}
	r, err := s.Reliability(ctx, s.Read(), f, rules, time.UnixMilli(now).UTC())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The month of two rooms: what was away, what was repaired and what was known of, and all of it still the same after the
// readings and the issues are let go of and a device is deleted.
func TestReliability(t *testing.T) {
	inOneHour()
	s := open(t)
	ctx := context.Background()
	site, room, rack := fixture(t, s)
	room2, rack2 := annex(t, s, site, "Hall B")
	now := int64(model.Now())
	one, two := placed(t, s, "server-1", "server", rack, 1), placed(t, s, "server-2", "server", rack2, 1)
	placed(t, s, "never-read", "server", rack2, 5)
	heard(t, s, one, now-40*day, now)
	heard(t, s, two, now-10*day, now)
	const minute = 60_000
	// Before the time of the report, and over its beginning by an hour.
	hadIssue(t, s, one, "ssh", "critical", now-30*day-hourMS, now-30*day-hourMS+5*minute, now-30*day+hourMS)
	away := hadIssue(t, s, one, "ssh", "critical", now-20*day, now-20*day+10*minute, now-20*day+100*minute)
	hadIssue(t, s, one, "power_off", "critical", now-19*day, 0, now-19*day+20*minute)
	hadIssue(t, s, one, "psu", "critical", now-5*day, now-5*day+30*minute, now-4*day)
	hadIssue(t, s, one, "clock", "warning", now-6*day, 0, now-6*day+hourMS)
	// It answered before the second read, and so it was no more than a warning.
	hadIssue(t, s, two, "ssh", "warning", now-3*day, 0, now-3*day+2*minute)
	hadIssue(t, s, two, "drive", "critical", now-2*day, 0, 0)

	check := func(when string, r *model.Reliability) {
		t.Helper()
		a := r.All
		if a.Devices != 2 || a.Issues != 4 || a.Open != 1 || a.Brief != 0 || a.Unacked != 1 {
			t.Errorf("%s: %s", when, text(t, a))
		}
		// An hour at the beginning, 100 minutes and 20.
		if a.DownS != 3*3600 || a.CountedS != 40*86400 {
			t.Errorf("%s: %d s down of %d", when, a.DownS, a.CountedS)
		}
		if a.Availability == nil || math.Abs(*a.Availability-99.6875) > 1e-4 {
			t.Errorf("%s: available for %v", when, a.Availability)
		}
		if a.Repair == nil || a.Repair.Count != 3 || a.Repair.MedianS != 6000 || a.Ack == nil || a.Ack.Count != 2 || a.Ack.MeanS != 20*60 {
			t.Errorf("%s: repaired in %s, known in %s", when, text(t, a.Repair), text(t, a.Ack))
		}
		// 30 days by a thousandth.
		if a.AllowedEachS != 2592 || math.Abs(a.Burn-3.125) > 1e-3 {
			t.Errorf("%s: %v s are let be, used up at %v", when, a.AllowedEachS, a.Burn)
		}
		if len(r.Places) != 3 || r.Places[0].Kind != "site" || r.Places[1].Name != "Hall A" || r.Places[2].Name != "Hall B" || r.Places[2].DownS != 0 || *r.Places[2].Availability != 100 {
			t.Errorf("%s: %s", when, text(t, r.Places))
		}
		if len(r.Parts) != len(r.Starts) || len(r.Places[1].Parts) != len(r.Starts) || r.PartOf != "day" {
			t.Errorf("%s: %d parts from %d", when, len(r.Parts), len(r.Starts))
		}
		if len(r.Outages) != 3 || r.Outages[0].IssueID != away || r.Outages[0].Seconds != 6000 || r.Outages[1].Seconds != 3600 || r.Outages[2].Code != "power_off" {
			t.Errorf("%s: %s", when, text(t, r.Outages))
		}
		if len(r.Kinds) != 4 || r.Kinds[3].Code != "ssh" || r.Kinds[3].Issues != 1 {
			t.Errorf("%s: %s", when, text(t, r.Kinds))
		}
		if r.Filling || r.Since == nil || int64(*r.Since) > now-40*day+hourMS {
			t.Errorf("%s: since %v", when, r.Since)
		}
	}
	rolledAll(t, s, model.Millis(now))
	first := lastDays(t, s, ctx, now, 30)
	check("at first", first)
	if first.Unread != 1 || first.Before == nil || first.Before.DownS != 3600 {
		t.Errorf("%d are not read; before it %s", first.Unread, text(t, first.Before))
	}
	// All issues, and not only what was critical at any time.
	if r := lastDays(t, s, ctx, now, 30, func(f *ReliabilityFilter, _ *model.ReliabilityRules) { f.All = true }); r.All.Issues != 5 || r.All.Brief != 1 || r.Level != "all" {
		t.Errorf("%s", text(t, r.All))
	}
	if r := lastDays(t, s, ctx, now, 30, func(f *ReliabilityFilter, _ *model.ReliabilityRules) { f.RoomID = room2 }); r.All.Devices != 1 || r.All.Issues != 1 || len(r.Places) != 2 {
		t.Errorf("of a room: %s", text(t, r))
	}
	// By any critical issue the power supply and the drive have them down as well.
	if r := lastDays(t, s, ctx, now, 30, func(_ *ReliabilityFilter, r *model.ReliabilityRules) { r.Measure = "critical" }); r.All.DownS != 3*3600+86400+2*86400 {
		t.Errorf("down for %d s", r.All.DownS)
	}

	// Another look finds nothing new.
	rolledAll(t, s, model.Millis(now))
	check("again", lastDays(t, s, ctx, now, 30))
	if err := s.PruneSamples(ctx, model.Millis(now-day), model.Millis(now-2*day), model.Millis(now-2*day)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prune(ctx, Ends{Issues: model.Millis(now - day)}); err != nil {
		t.Fatal(err)
	}
	check("without the readings", lastDays(t, s, ctx, now, 30))
	write(t, s, func(tx *sql.Tx) error { return s.DeleteDevice(ctx, tx, one, 1, false) })
	gone := lastDays(t, s, ctx, now, 30)
	check("without the device", gone)
	if !gone.Outages[0].Gone || gone.Devices[0].Name != "server-1" || !gone.Devices[0].Gone {
		t.Errorf("%s", text(t, gone.Devices))
	}

	// Who has one room alone is told of that, and who has the other of the device that was there.
	for id, want := range map[int64]string{room: "server-1", room2: "server-2"} {
		r := lastDays(t, s, WithAccess(ctx, &Access{User: 1, Grants: []Grant{{Room: id, Role: "viewer"}}}), now, 30)
		if r.All.Devices != 1 || len(r.Devices) != 1 || r.Devices[0].Name != want || len(r.Places) != 2 {
			t.Errorf("for %s: %s", want, text(t, r))
		}
	}
	if err := s.PruneReliability(ctx, model.Millis(now+day)); err != nil {
		t.Fatal(err)
	}
	if r := lastDays(t, s, ctx, now, 30); r.All.Devices != 0 || r.All.Issues != 0 || r.Unread != 2 {
		t.Errorf("after all of it is let go of: %s", text(t, r.All))
	}
}

// Every issue is kept, also those that were new when a device was deleted, whose own come first: of a storm, and of the
// hundreds of thousands that there are when this begins.
func TestReliabilityKeepsAllIssues(t *testing.T) {
	inOneHour()
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	now := int64(model.Now())
	one, two := placed(t, s, "server-1", "server", rack, 1), placed(t, s, "server-2", "server", rack, 3)
	heard(t, s, one, now-10*day, now)
	heard(t, s, two, now-10*day, now)
	rolledAll(t, s, model.Millis(now))
	storm := func(device int64, n int) {
		write(t, s, func(tx *sql.Tx) error {
			for i := range n {
				if _, err := tx.Exec("INSERT INTO issues (device_id, code, level, opened_at, closed_at) VALUES (?, 'ssh', 'critical', ?, ?)", device, now-9*day+int64(i)*600_000, now-9*day+int64(i)*600_000+360_000); err != nil {
					return err
				}
			}
			return nil
		})
	}
	storm(one, 6000)
	storm(two, 300)
	write(t, s, func(tx *sql.Tx) error { return s.DeleteDevice(ctx, tx, two, 1, false) })
	rolledAll(t, s, model.Millis(now))
	kept := func(device int64) (n int) {
		if err := s.Read().QueryRow("SELECT count(*) FROM reliability_issues WHERE device_id = ? AND closed_at IS NOT NULL", device).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if a, b := kept(one), kept(two); a != 6000 || b != 300 {
		t.Errorf("%d and %d are kept", a, b)
	}
	// One of a device that is taken out of use ends by that, and nobody repaired it.
	away := hadIssue(t, s, one, "ssh", "critical", now-hourMS, 0, 0)
	rolledAll(t, s, model.Millis(now))
	write(t, s, func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE devices SET status = 'decommissioning' WHERE id = ?", one); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE issues SET closed_at = ? WHERE id = ?", now, away)
		return err
	})
	rolledAll(t, s, model.Millis(now))
	var gone bool
	if err := s.Read().QueryRow("SELECT gone FROM reliability_issues WHERE id = ?", away).Scan(&gone); err != nil || !gone {
		t.Errorf("it counts as repaired (%v)", err)
	}
}

// A place is called what it is called now, one that is deleted is none any more, and a file has every row.
func TestReliabilityPlacesNow(t *testing.T) {
	inOneHour()
	s := open(t)
	ctx := context.Background()
	site, room, rack := fixture(t, s)
	room2, rack2 := annex(t, s, site, "Hall B")
	now := int64(model.Now())
	one, two, three := placed(t, s, "server-1", "server", rack, 1), placed(t, s, "server-2", "server", rack, 3), placed(t, s, "server-3", "server", rack2, 1)
	for _, id := range []int64{one, two, three} {
		heard(t, s, id, now-10*day, now)
	}
	for i := range int64(60) {
		hadIssue(t, s, one, "ssh", "critical", now-9*day+i*2*hourMS, 0, now-9*day+i*2*hourMS+hourMS)
	}
	rolledAll(t, s, model.Millis(now))
	write(t, s, func(tx *sql.Tx) error {
		for _, id := range []int64{two, three} {
			if err := s.DeleteDevice(ctx, tx, id, 1, false); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("UPDATE rooms SET name = 'Hall East' WHERE id = ?", room); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE sites SET name = 'Seoul 2' WHERE id = ?", site); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM racks WHERE id = ?", rack2); err != nil {
			return err
		}
		return s.DeleteRoom(ctx, tx, room2, 1)
	})
	rolledAll(t, s, model.Millis(now))
	r := lastDays(t, s, ctx, now, 10)
	if len(r.Places) != 2 || r.Places[0].Name != "Seoul 2" || r.Places[1].Name != "Hall East" || r.Places[1].SiteName != "Seoul 2" || r.Places[0].Devices != 3 || r.Places[1].Devices != 2 {
		t.Errorf("the places are %s", text(t, r.Places))
	}
	if r.Devices[0].Room != "Hall East" || len(r.Outages) != 50 {
		t.Errorf("%d outages, of %s", len(r.Outages), text(t, r.Devices))
	}
	if r = lastDays(t, s, ctx, now, 10, func(f *ReliabilityFilter, _ *model.ReliabilityRules) { f.Whole = true }); len(r.Outages) != 60 {
		t.Errorf("a file has %d outages", len(r.Outages))
	}
}

// What is left out of the numbers: quiet times, and when a device was turned off on purpose.
func TestReliabilityLeavesOut(t *testing.T) {
	inOneHour()
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	now := int64(model.Now())
	one := placed(t, s, "server-1", "server", rack, 1)
	heard(t, s, one, now-10*day, now)
	rolledAll(t, s, model.Millis(now-9*day))
	write(t, s, func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO runs (id, device_id, source, started_at, finished_at, outcome) VALUES (7, ?, 'redfish', ?, ?, 'ok')", one, now-9*day, now-9*day); err != nil {
			return err
		}
		// Off for a day, and once more until now: by what its BMC says now and by the changes of that.
		for _, c := range []struct {
			at       int64
			old, new any
		}{{now - 8*day, `"on"`, `"off"`}, {now - 7*day, `"off"`, `"on"`}, {now - 6*hourMS, `"on"`, `"off"`}} {
			if _, err := tx.Exec("INSERT INTO fact_changes (run_id, device_id, key, old_value, new_value, at) VALUES (7, ?, 'bmc.power_state', ?, ?, ?)", one, c.old, c.new, c.at); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("INSERT INTO facts (run_id, device_id, key, value, source, observed_at, changed_at) VALUES (7, ?, 'bmc.power_state', '\"off\"', 'redfish', ?, ?)", one, now, now); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT INTO quiet_times (rack_id, starts_at, ends_at, created_at, updated_at) VALUES (?, ?, ?, 1, 1)", rack, now-3*day, now-3*day+4*hourMS)
		return err
	})
	hadIssue(t, s, one, "ssh", "critical", now-3*day+hourMS, 0, now-3*day+5*hourMS)
	rolledAll(t, s, model.Millis(now))
	r := lastDays(t, s, ctx, now, 10)
	if a := r.All; a.PlannedS != 4*3600 || a.OffS != 86400+6*3600 || a.DownS != 3600 || a.Issues != 0 || a.InPlanned != 1 || a.CountedS != 10*86400-4*3600-86400-6*3600 {
		t.Errorf("%s", text(t, a))
	}
	r = lastDays(t, s, ctx, now, 10, func(_ *ReliabilityFilter, r *model.ReliabilityRules) { r.Planned = false })
	if a := r.All; a.PlannedS != 0 || a.DownS != 4*3600 || a.Issues != 1 {
		t.Errorf("with the quiet time: %s", text(t, a))
	}
}

// Devices that are not read for a while, those that were read before anybody kept it, and what comes late.
func TestReliabilityWatched(t *testing.T) {
	inOneHour()
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	now := int64(model.Now())
	one := placed(t, s, "server-1", "server", rack, 1)
	heard(t, s, one, now-10*day, now-5*day)
	heard(t, s, one, now-4*day, now)
	rolledAll(t, s, model.Millis(now))
	// Two days later, in which it went on for one.
	later := now + 2*day
	readFor(t, s, one, "bmc", now/hourMS, (now+day)/hourMS, map[string]any{"bmc.power_watts": 100.0})
	rolledAll(t, s, model.Millis(later))
	r := lastDays(t, s, ctx, later, 12)
	// Ten days and a half hour less the one in the middle; hours are counted whole.
	if got := r.All.CountedS; got < 10*86400-3600 || got > 10*86400+7200 {
		t.Errorf("watched for %.2f days", float64(got)/86400)
	}
	spans := func() (n int64) {
		if err := s.Read().QueryRow("SELECT count(*) FROM reliability_spans").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if spans() != 2 {
		t.Errorf("%d spans", spans())
	}
	// A gateway that was cut off brings the day in the middle.
	write(t, s, func(tx *sql.Tx) error {
		for h := (now - 5*day) / hourMS; h < (now-4*day)/hourMS; h++ {
			if _, err := tx.Exec("INSERT INTO sample_hours (device_id, source, hour, data) VALUES (?, 'bmc', ?, ?) ON CONFLICT DO NOTHING", one, h, []byte{0}); err != nil {
				return err
			}
		}
		return s.reopenHours(ctx, tx, (now-5*day)/hourMS)
	})
	rolledAll(t, s, model.Millis(later))
	if r := lastDays(t, s, ctx, later, 12); spans() != 1 || r.All.CountedS < 11*86400-3600 {
		t.Errorf("%d spans, %.2f days", spans(), float64(r.All.CountedS)/86400)
	}
	// One that is new is in it at once. A run is there from its beginning on: one of the hour before, which is over and looked
	// at some minutes after its end, would have been in that.
	two := placed(t, s, "server-2", "server", rack, 5)
	write(t, s, func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE devices SET created_at = ? WHERE id = ?", later-20*60_000, two); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT INTO runs (device_id, source, scope, started_at, finished_at, outcome, error_class) VALUES (?, 'ssh', 'status', ?, ?, 'failed', 'timeout')", two, later-1, later)
		return err
	})
	rolledAll(t, s, model.Millis(later))
	if r := lastDays(t, s, ctx, later, 12); r.All.Devices != 2 {
		t.Errorf("%d devices", r.All.Devices)
	}
}

// An issue that is found as a warning and gets worse, and one that is dated anew.
func TestReliabilityIssueFollowed(t *testing.T) {
	v := issueNow{ID: 1, DeviceID: 1, Code: "disk", Level: "warning", Opened: 1000}
	at := model.Millis(1000)
	kept := v.follow(nil, at)
	if kept.Critical != nil {
		t.Error("a warning is critical")
	}
	// Two hours later.
	at += 2 * hourMS
	v.Level, v.Acked = "critical", nil
	kept = v.follow(&kept, at)
	if kept.Critical == nil || *kept.Critical != at || kept.Eased != nil {
		t.Errorf("%+v", kept)
	}
	eased := at + hourMS
	v.Level = "warning"
	kept = v.follow(&kept, eased)
	if kept.Eased == nil || *kept.Eased != eased || *kept.Critical != at {
		t.Errorf("%+v", kept)
	}
	v.Level = "critical"
	if again := v.follow(&kept, eased+hourMS); again.Eased != nil || *again.Critical != at {
		t.Errorf("%+v", again)
	}
	// The second read that failed makes it critical: it was away since the first.
	w := issueNow{ID: 2, DeviceID: 1, Code: "ssh", Level: "warning", Opened: 1000}
	one := w.follow(nil, 1000)
	w.Level = "critical"
	if two := w.follow(&one, 1000+5*60_000); two.Critical == nil || *two.Critical != 1000 {
		t.Errorf("%+v", two)
	}
	// Known once is known, also when it is news again in the list.
	known := model.Millis(3000)
	w.Acked = &known
	one = w.follow(&one, 4000)
	w.Acked = nil
	if two := w.follow(&one, 5000); two.Acked == nil || *two.Acked != known {
		t.Errorf("%+v", two)
	}
	w.Opened = 500
	if two := w.follow(&one, 5000); *two.Critical != 500 {
		t.Errorf("dated anew: %+v", two)
	}
}

func TestReliabilityTargets(t *testing.T) {
	inOneHour()
	s := open(t)
	ctx := context.Background()
	site, room, rack := fixture(t, s)
	room2, rack2 := annex(t, s, site, "Hall B")
	now := int64(model.Now())
	for i, r := range []int64{rack, rack2} {
		heard(t, s, placed(t, s, fmt.Sprintf("server-%d", i+1), "server", r, 1), now-2*day, now)
	}
	rolledAll(t, s, model.Millis(now))
	set := func(in model.ReliabilityTargetInput) (before, after *float64) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) (err error) {
			_, _, _, before, after, err = s.SetReliabilityTarget(ctx, tx, &in)
			return err
		})
		return before, after
	}
	if before, after := set(model.ReliabilityTargetInput{SiteID: &site, Target: 99.5}); before != nil || *after != 99.5 {
		t.Errorf("%v %v", before, after)
	}
	set(model.ReliabilityTargetInput{RoomID: &room, Target: 99})
	if before, after := set(model.ReliabilityTargetInput{RoomID: &room, Target: 99.99}); *before != 99 || *after != 99.99 {
		t.Errorf("%v %v", before, after)
	}
	r := lastDays(t, s, ctx, now, 2)
	got := map[string]float64{}
	for _, p := range r.Places {
		got[fmt.Sprint(p.Name, p.Own)] = p.Target
	}
	if got["Maintrue"] != 99.5 || got["Hall Atrue"] != 99.99 || got["Hall Bfalse"] != 99.5 || r.All.Target != 99.9 {
		t.Errorf("%v, of everything %v", got, r.All.Target)
	}
	if r := lastDays(t, s, ctx, now, 2, func(f *ReliabilityFilter, _ *model.ReliabilityRules) { f.RoomID = room2 }); r.All.Target != 99.5 {
		t.Errorf("of the room alone it is %v", r.All.Target)
	}
	// Who has a room knows what its site is to be.
	if list, err := s.ListReliabilityTargets(WithAccess(ctx, &Access{User: 1, Grants: []Grant{{Room: room2, Role: "viewer"}}}), s.Read()); err != nil || len(list) != 1 || list[0].Name != "Main" {
		t.Errorf("%s %v", text(t, list), err)
	}
	if before, after := set(model.ReliabilityTargetInput{SiteID: &site}); *before != 99.5 || after != nil {
		t.Errorf("%v %v", before, after)
	}
	for _, in := range []model.ReliabilityTargetInput{{Target: 99}, {SiteID: &site, RoomID: &room, Target: 99}} {
		if got := refusedAs(s, ctx, func(tx *sql.Tx) error {
			_, _, _, _, _, err := s.SetReliabilityTarget(ctx, tx, &in)
			return err
		}); got != "invalid site_id" {
			t.Errorf("%q", got)
		}
	}
	if got := refusedAs(s, ctx, func(tx *sql.Tx) error {
		_, _, _, _, _, err := s.SetReliabilityTarget(ctx, tx, &model.ReliabilityTargetInput{RoomID: ptr(int64(999)), Target: 99})
		return err
	}); got != "not_found room_id" {
		t.Errorf("%q", got)
	}
}
