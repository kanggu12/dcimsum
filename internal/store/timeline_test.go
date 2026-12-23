package store

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/metrics"
	"github.com/kanggu12/dcimsum/internal/model"
)

// past adds a fault that is over, or with 0 as its end one that is still open.
func past(t *testing.T, s *Store, id int64, code, level string, opened, closed model.Millis) {
	t.Helper()
	write(t, s, func(tx *sql.Tx) error {
		if err := s.PastIssue(context.Background(), tx, id, health.Issue{Code: code, Subject: code + opened.Time().String(), Level: level}, opened, closed); err != nil || closed != 0 {
			return err
		}
		_, err := tx.Exec("UPDATE issues SET closed_at = NULL WHERE closed_at = 0")
		return err
	})
}

// What is over is listed by when it ended, however bad it was; what is open by how bad it is. A time
// keeps those that began or ended in it.
func TestIssuesOverAreInTheOrderTheyEnded(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id, _ := watched(t, s, "n1")
	now := model.Now()
	past(t, s, id, "drive", "critical", now-12*24*hourMS, now-10*24*hourMS)
	past(t, s, id, "clock", "warning", now-20*hourMS, now-18*hourMS)
	past(t, s, id, "psu", "critical", now-30*hourMS, now-22*hourMS)
	past(t, s, id, "link", "warning", now-2*hourMS, 0)
	past(t, s, id, "memory", "critical", now-5*24*hourMS, 0)
	at := func(ago model.Millis) *model.Millis { return new(now - ago) }
	for _, c := range []struct {
		name string
		f    IssueFilter
		want string
	}{
		{"over", IssueFilter{State: "closed"}, "clock psu drive"},
		{"open", IssueFilter{}, "memory link"},
		{"all", IssueFilter{State: "all"}, "memory link clock psu drive"},
		{"the last day", IssueFilter{State: "all", From: at(24 * hourMS)}, "link clock psu"},
		{"a night", IssueFilter{State: "all", From: at(31 * hourMS), To: at(19 * hourMS)}, "clock psu"},
		{"open since a day", IssueFilter{From: at(24 * hourMS)}, "link"},
		{"long ago", IssueFilter{State: "all", To: at(9 * 24 * hourMS)}, "drive"},
	} {
		got, n, err := s.ListIssues(ctx, s.Read(), c.f)
		if err != nil {
			t.Fatal(err)
		}
		var codes []string
		for _, i := range got {
			codes = append(codes, i.Code)
		}
		if strings.Join(codes, " ") != c.want || int(n) != len(got) {
			t.Errorf("%s: %v of %d, want %s", c.name, codes, n, c.want)
		}
	}
}

// How many began in each step and how many ended, and the days are those of the installation.
func TestIssuesGraph(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id, _ := watched(t, s, "n1")
	write(t, s, func(tx *sql.Tx) error { return s.SetSetting(ctx, tx, "install.timezone", `"Asia/Seoul"`, "ops") })
	now := model.Now()/hourMS*hourMS + 30*60_000
	past(t, s, id, "clock", "warning", now-3*hourMS, now-hourMS)
	past(t, s, id, "psu", "critical", now-3*hourMS, 0)
	past(t, s, id, "drive", "critical", now-40*24*hourMS, now-3*hourMS)
	g, err := s.GetIssuesGraph(ctx, s.Read(), IssueFilter{State: "all"}, now-24*hourMS, now)
	if err != nil {
		t.Fatal(err)
	}
	if g.Step != hourMS || g.Count != 25 || g.Critical[21] != 1 || g.Warning[21] != 1 || g.Closed[21] != 1 || g.Closed[23] != 1 || g.Warning[23] != 0 {
		t.Errorf("a day: %s", text(t, g))
	}
	if g, _ = s.GetIssuesGraph(ctx, s.Read(), IssueFilter{State: "all", Code: "psu"}, now-24*hourMS, now); g.Critical[21] != 1 || g.Warning[21] != 0 {
		t.Errorf("one kind: %s", text(t, g))
	}
	if g, _ = s.GetIssuesGraph(ctx, s.Read(), IssueFilter{State: "closed"}, now-24*hourMS, now); g.Critical[21] != 0 || g.Warning[21] != 1 || g.Closed[21] != 1 {
		t.Errorf("of those that are over: %s", text(t, g))
	}
	g, err = s.GetIssuesGraph(ctx, s.Read(), IssueFilter{State: "all"}, now-30*24*hourMS, now)
	if err != nil {
		t.Fatal(err)
	}
	if at := g.From.Time().UTC(); g.Step != 24*hourMS || at.Hour() != 15 || g.Critical[g.Count-1]+g.Critical[g.Count-2] != 1 {
		t.Errorf("a month begins at %v in steps of %d: %s", at, g.Step, text(t, g))
	}
	// Weeks begin on a Monday.
	if at := model.Millis(startOf(int64(now), 168*hourMS, 9*hourMS) + 9*hourMS).Time().UTC(); at.Weekday() != 1 || at.Hour() != 0 {
		t.Errorf("a week begins at %v", at)
	}
}

// The timeline tells a device that answered from one that failed, one that did so now and then, and one
// that was off, and has the faults of that time.
func TestTimeline(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id, _ := watched(t, s, "n1")
	now := model.Now() / 600_000 * 600_000
	run := func(source, outcome, class string, at model.Millis) {
		write(t, s, func(tx *sql.Tx) error {
			_, err := tx.Exec("INSERT INTO runs (device_id, source, scope, started_at, finished_at, outcome, error_class) VALUES (?, ?, 'status', ?, ?, ?, ?)", id, source, at-1000, at, outcome, class)
			return err
		})
	}
	// Six hours in steps of ten minutes: it answers for an hour, fails, does both, is off for two hours,
	// and answers again.
	write(t, s, func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO facts (device_id, key, value, source, run_id, observed_at, changed_at) VALUES (?, 'bmc.power_state', '\"on\"', 'bmc', 1, ?, ?)", id, now, now); err != nil {
			return err
		}
		for _, c := range []struct {
			old, new string
			at       model.Millis
		}{{`"on"`, `"off"`, now - 3*hourMS}, {`"off"`, `"on"`, now - hourMS}} {
			if _, err := tx.Exec("INSERT INTO fact_changes (device_id, key, old_value, new_value, run_id, at) VALUES (?, 'bmc.power_state', ?, ?, 1, ?)", id, c.old, c.new, c.at); err != nil {
				return err
			}
		}
		for i := model.Millis(0); i < 36; i++ {
			at := now - 6*hourMS + i*600_000 + 60_000
			if err := s.AddSamples(ctx, tx, id, "bmc", at, powered(100, 20)); err != nil {
				return err
			}
			if i < 6 || i == 12 || i >= 30 {
				if err := s.AddSamples(ctx, tx, id, "ssh", at, readings(1)); err != nil {
					return err
				}
			}
		}
		return nil
	})
	for i := model.Millis(6); i < 30; i++ {
		run("ssh", "failed", "timeout", now-6*hourMS+i*600_000+120_000)
	}
	// One that never left the server says nothing of the device.
	run("ssh", "failed", "reach_unconfirmed", now-10*60_000+1000)
	past(t, s, id, "ssh", "critical", now-5*hourMS, now-4*hourMS)
	past(t, s, id, "drive", "critical", now-30*24*hourMS, now-29*24*hourMS)
	past(t, s, id, "psu", "warning", now-30*24*hourMS, 0)
	g, err := s.DeviceTimeline(ctx, s.Read(), id, now-6*hourMS, now-1, 600_000)
	if err != nil {
		t.Fatal(err)
	}
	if g.Step != 600_000 || g.Count != 36 || len(g.Ways) != 2 || g.Ways[0].Source != "ssh" || g.Ways[1].Source != "bmc" {
		t.Fatalf("%s", text(t, g))
	}
	short := func(w TimelineWay) string {
		b := strings.Builder{}
		for _, s := range w.States {
			if s == nil {
				b.WriteByte('.')
			} else {
				b.WriteByte(map[string]byte{"ok": '+', "part": '/', "failed": '-', "off": 'o'}[*s])
			}
		}
		return b.String()
	}
	if got := short(g.Ways[0]); got != "++++++------/-----oooooooooooo++++++" {
		t.Errorf("ssh: %s", got)
	}
	if got := short(g.Ways[1]); got != "++++++++++++++++++oooooooooooo++++++" {
		t.Errorf("bmc: %s", got)
	}
	if len(g.Issues) != 2 || g.Issues[0].Code != "psu" || g.Issues[1].Code != "ssh" {
		t.Errorf("the faults: %s", text(t, g.Issues))
	}
	// By the hour over a week, where the runs that went well are gone.
	g, err = s.DeviceTimeline(ctx, s.Read(), id, now-7*24*hourMS, now-1, 600_000)
	if err != nil || g.Step != hourMS || len(g.Ways) != 2 || g.Ways[0].States[0] != nil {
		t.Errorf("a week: %s %v", text(t, g), err)
	}
}

// A file system that fills up is told when it is full, one that goes up and down is not, and what was
// before somebody made room is left out.
func TestForecast(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id, run := watched(t, s, "n1")
	run("ssh", "status", "ok", "", map[string]any{"load.avg_1m": 1.5})
	now := model.Now() / hourMS * hourMS
	write(t, s, func(tx *sql.Tx) error {
		for h := model.Millis(0); h < 7*24; h++ {
			days := float64(h) / 24
			cleared := 60 + 4*days
			if days >= 4 {
				cleared = 40 + 2*(days-4)
			}
			list := []metrics.Reading{}
			add := func(mount string, v float64) {
				list = append(list, metrics.Reading{Series: metrics.Series{Metric: "filesystem.used", Label: mount}, Value: v})
			}
			add("/data", 80+1.5*days+0.3*math.Sin(float64(h)))
			add("/scratch", 50+20*math.Sin(float64(h)/5))
			add("/still", 12)
			add("/cleared", cleared)
			add("/emptied", 90-3*days)
			if days >= 6 {
				add("/new", 10+20*(days-6))
			}
			if days < 5 {
				add("/gone", 50+5*days)
			}
			if err := s.AddSamples(ctx, tx, id, "ssh", now-7*24*hourMS+h*hourMS, list); err != nil {
				return err
			}
		}
		return nil
	})
	got, err := s.DeviceForecast(ctx, s.Read(), id, now)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Forecast{}
	var order []string
	for _, f := range got {
		by[f.Mount] = f
		order = append(order, f.Mount)
	}
	if strings.Join(order, " ") != "/data /cleared /emptied /new /scratch /still" {
		t.Errorf("in the order %v", order)
	}
	days := func(m string) float64 {
		if by[m].FullAt == nil {
			return 0
		}
		return float64(*by[m].FullAt-now) / (24 * hourMS)
	}
	if d := days("/data"); d < 5.5 || d > 7 || math.Abs(*by["/data"].PerDay-1.5) > 0.1 {
		t.Errorf("/data is full in %.1f days: %s", d, text(t, by["/data"]))
	}
	if d := days("/cleared"); d < 25 || d > 29 || *by["/cleared"].Since < now-3*24*hourMS-hourMS {
		t.Errorf("/cleared is full in %.1f days: %s", d, text(t, by["/cleared"]))
	}
	if f := by["/emptied"]; f.FullAt != nil || f.PerDay == nil || *f.PerDay > -2.9 {
		t.Errorf("/emptied: %s", text(t, f))
	}
	for _, m := range []string{"/scratch", "/new"} {
		if f := by[m]; f.FullAt != nil || f.PerDay != nil {
			t.Errorf("%s: %s", m, text(t, f))
		}
	}
	if f := by["/still"]; f.FullAt != nil || f.PerDay == nil || *f.PerDay != 0 {
		t.Errorf("/still: %s", text(t, f))
	}

	// Of these the one within a week is an issue, and one that does not fill up or has a month is not.
	issues := func() map[string]float64 {
		t.Helper()
		out := map[string]float64{}
		open, err := openPlaced(ctx, s.Read(), []string{health.FilesystemFilling})
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range open[place{device: id}] {
			out[o.subject] = o.value.Float64
		}
		return out
	}
	look := func(n int) {
		t.Helper()
		last, changed, err := s.RecheckFilling(ctx, 0, 50)
		if err != nil || last != id || len(changed) != n {
			t.Fatalf("looked up to %d, %v changed, %v", last, changed, err)
		}
	}
	look(1)
	if got := issues(); len(got) != 1 || got["/data"] < 5 || got["/data"] > 7 {
		t.Errorf("the disks that will be full soon: %v", got)
	}
	// Looked at again nothing changes, and what is read of the device by itself leaves them open.
	look(0)
	write(t, s, func(tx *sql.Tx) error { return recomputeIssues(ctx, tx, id) })
	if got := issues(); len(got) != 1 {
		t.Errorf("after a reading of the device: %v", got)
	}
	// With fewer days than are left it stays while it is only a little past them, and goes with none.
	set := func(days string) {
		write(t, s, func(tx *sql.Tx) error { return s.SetSetting(ctx, tx, "health.disk_full_days", days, "ops") })
	}
	set("5")
	look(1)
	if got := issues(); len(got) != 1 {
		t.Errorf("with 5 days: %v", got)
	}
	// A device that has not been read for a day has its issue still: nobody made room.
	// Moved by more than there is of them and back, as no two of them may be at one hour in between.
	back := func(minutes int, qs ...string) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) error {
			for _, q := range append(qs, fmt.Sprintf("UPDATE device_now SET ssh_seen_at = %d", int64(model.Now())-int64(minutes)*60_000)) {
				if _, err := tx.Exec(q); err != nil {
					return err
				}
			}
			return nil
		})
	}
	// The last reading was in the last minute of an hour that began more than 24 hours ago.
	for _, minutes := range []int{23*60 + 59, 26 * 60} {
		if minutes < 24*60 {
			back(minutes, "UPDATE sample_hours SET hour = hour - 100000", "UPDATE sample_hours SET hour = hour + 99974")
		} else {
			back(minutes)
		}
		look(0)
		if got := issues(); len(got) != 1 {
			t.Errorf("of a device last read %d minutes ago: %v", minutes, got)
		}
	}
	// Turned off, it goes at once, whichever devices have their turn.
	set("0")
	if changed, err := s.RecheckOpenFilling(ctx); err != nil || len(changed) != 1 {
		t.Errorf("turned off: %v, %v", changed, err)
	}
	if got := issues(); len(got) != 0 {
		t.Errorf("turned off: %v", got)
	}
	if last, _, err := s.RecheckFilling(ctx, id, 50); err != nil || last != 0 {
		t.Errorf("past the last device: %d, %v", last, err)
	}
}
