package store

import (
	"context"
	"database/sql"
	"slices"
	"testing"

	"github.com/kanggu12/dcimsum/internal/metrics"
	"github.com/kanggu12/dcimsum/internal/model"
)

// lateRun is a reading over SSH of a machine whose disk is used by so many percent, made at a time.
func lateRun(n int64, at model.Millis, used int64) LateRun {
	obs := &Observation{Facts: filled(used), Missing: map[string]string{}}
	return LateRun{N: n, Source: "ssh", From: at - 1000, TookMS: 1000, Obs: obs, Outcome: "ok"}
}

// What was read while the line to a gateway was cut is stored as of its time: a fault began when it did, one that began
// and ended meanwhile is told to nobody, and all of it is stored once.
func TestStoreLate(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id, run := watched(t, s, "node-1")
	ch := channel(t, s, nil)
	run("ssh", "full", "ok", "", filled(50))
	wants(t, tell(t, s, ch, model.Now()))
	// The run was a moment ago; those of the gateway came after it, by a clock that the test sets back.
	now := model.Now()
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE runs SET started_at = started_at - 7200000, finished_at = finished_at - 7200000")
		return err
	})
	minute := func(ago int64) model.Millis { return now - model.Millis(ago*60_000) }
	list := []LateRun{
		lateRun(3, minute(60), 50),
		lateRun(4, minute(50), 99),
		lateRun(5, minute(40), 50),
		lateRun(6, minute(30), 90),
		{N: 7, Source: "ssh", From: minute(20), TookMS: 5000, Outcome: "failed", Class: "timeout", Detail: "no answer"},
		lateRun(8, minute(10), 91),
	}
	held := []int64{id}
	s.HoldAlerts(func() []int64 { return held })
	take := func(list []LateRun, last bool) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) error { return s.StoreLate(ctx, tx, "0123456789abcdef", id, "ssh", list, last) })
	}
	take(list[:3], false)
	// Sent again, as after a line that broke before the gateway heard that they had arrived.
	take(list[:5], false)
	wants(t, tell(t, s, ch, model.Now()))
	take(list, true)
	wants(t, tell(t, s, ch, model.Now()))
	held = nil
	// The end of it is told as it is now, and nothing of what came and went.
	wants(t, tell(t, s, ch, model.Now()), "+node-1 filesystem warning")

	all, _, err := s.ListIssues(ctx, s.Read(), IssueFilter{DeviceID: id, State: "all", Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(all, func(a, b model.Issue) int { return int(a.OpenedAt - b.OpenedAt) })
	if len(all) != 3 || all[0].OpenedAt != minute(50) || all[0].ClosedAt == nil || *all[0].ClosedAt != minute(40) || all[1].OpenedAt != minute(30) || all[1].ClosedAt != nil ||
		all[2].Code != "ssh" || all[2].OpenedAt != minute(20)+5000 || all[2].ClosedAt == nil || *all[2].ClosedAt != minute(10) {
		t.Fatalf("%+v", all)
	}
	runs, err := s.ListRuns(ctx, s.Read(), RunFilter{DeviceID: id, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 7 || runs[0].FinishedAt == nil || *runs[0].FinishedAt != minute(10) || runs[1].ErrorClass != "timeout" {
		t.Fatalf("%d runs: %+v", len(runs), runs)
	}
	g, err := s.DeviceGraph(ctx, s.Read(), id, minute(65), minute(5), 60_000, []string{"filesystem.used"})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, l := range g.Lines {
		for _, v := range l.Avg {
			if v != nil {
				n++
			}
		}
	}
	if n != 5 {
		t.Errorf("%d of the readings are in the graph", n)
	}

	// None of them is counted twice in the hours, which would weigh it twice in what is made of them.
	hours := 0
	if err := eachRow(ctx, s.Read(), "SELECT hour, data FROM sample_hours WHERE device_id = ? AND source = ? AND hour >= ? AND hour <= ?", func(_ string, _ int64, data []byte) {
		metrics.EachSpan(data, func(_ uint64, sp metrics.Span) { hours += int(sp.N) })
	}, id, 0, int64(now)); err != nil {
		t.Fatal(err)
	}
	if hours != 6 {
		t.Errorf("%d readings are counted in the hours, of 6", hours)
	}

	// What was read since by another way is newer: an older one is in the graph, and is not how things are.
	run("ssh", "status", "ok", "", filled(40))
	take([]LateRun{lateRun(9, minute(5), 99)}, true)
	d, err := s.GetDevice(ctx, s.Read(), id)
	if err != nil {
		t.Fatal(err)
	}
	if d.Observed.LastSSHAt == nil || *d.Observed.LastSSHAt < now {
		t.Errorf("it was last read %d minutes ago", (now-*d.Observed.LastSSHAt)/60_000)
	}
	wants(t, tell(t, s, ch, model.Now()), "-node-1 filesystem")
	if g, err = s.DeviceGraph(ctx, s.Read(), id, minute(65), model.Now()+60_000, 60_000, []string{"filesystem.used"}); err != nil || len(g.Lines) != 1 || g.Lines[0].Max == nil {
		t.Fatalf("%+v %v", g, err)
	}
	high := 0.0
	for _, v := range g.Lines[0].Max[len(g.Lines[0].Max)-10:] {
		if v != nil {
			high = max(high, *v)
		}
	}
	if high != 99 {
		t.Errorf("the one of five minutes ago is not in the graph: %v", high)
	}

	// Another log has numbers of its own.
	write(t, s, func(tx *sql.Tx) error {
		return s.StoreLate(ctx, tx, "fedcba9876543210", id, "ssh", []LateRun{lateRun(1, model.Now(), 41)}, true)
	})
	if upto, err := s.KeptUpto(ctx, s.Read(), "fedcba9876543210", id, "ssh"); err != nil || upto != 1 {
		t.Errorf("%d %v", upto, err)
	}
	if upto, err := s.KeptUpto(ctx, s.Read(), "0123456789abcdef", id, "ssh"); err != nil || upto != 9 {
		t.Errorf("%d %v", upto, err)
	}
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE gateway_taken SET at = at - 172800001 WHERE stream = '0123456789abcdef'")
		return err
	})
	if err := s.PruneTaken(ctx); err != nil {
		t.Fatal(err)
	}
	if upto, _ := s.KeptUpto(ctx, s.Read(), "0123456789abcdef", id, "ssh"); upto != 0 {
		t.Error("the numbers of a log that is gone are kept")
	}
	if upto, _ := s.KeptUpto(ctx, s.Read(), "fedcba9876543210", id, "ssh"); upto != 1 {
		t.Error("those of one that is not are gone")
	}
}

// Hours that were added up already are added up again when readings come that were made in them.
func TestLateHours(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id := placed(t, s, "far-pdu", "server", 0, 0)
	other := placed(t, s, "near", "server", 0, 0)
	now := model.Now()/hourMS*hourMS + 30*60_000
	for h := model.Millis(1); h <= 6; h++ {
		drew(t, s, other, "bmc", now-h*hourMS, 100, 20)
	}
	roll(t, s, now)
	for range 100 {
		if more, err := s.RollPeaks(ctx, now.Time()); err != nil || !more {
			if err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	watts := func() (out []float64) {
		g, err := s.GetPlaceGraph(ctx, s.Read(), 0, 0, 0, now-6*hourMS, now, 300_000)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range g.Watts {
			if w != nil {
				out = append(out, *w)
			}
		}
		return out
	}
	if w := watts(); slices.Max(w) != 100 {
		t.Fatalf("%v", w)
	}
	var list []LateRun
	for h := int64(3); h > 0; h-- {
		list = append(list, LateRun{N: 4 - h, Source: "redfish", From: now - model.Millis(h*hourMS), TookMS: 100, Outcome: "ok",
			Obs: &Observation{Facts: map[string]any{"bmc.power_watts": 900.0}, Missing: map[string]string{}}})
	}
	write(t, s, func(tx *sql.Tx) error { return s.StoreLate(ctx, tx, "0123456789abcdef", id, "bmc", list, true) })
	count := func() (n int) {
		for _, w := range watts() {
			if w == 1000 {
				n++
			}
		}
		return n
	}
	if n := count(); n != 3 {
		t.Errorf("%d of 3 hours have it before they are added up again: %v", n, watts())
	}
	roll(t, s, now)
	if n := count(); n != 3 {
		t.Errorf("%d of 3 hours have it after: %v", n, watts())
	}
	for range 100 {
		if more, err := s.RollPeaks(ctx, now.Time()); err != nil || !more {
			break
		}
	}
	var peak float64
	if err := s.Read().QueryRowContext(ctx, "SELECT watts FROM device_peaks WHERE device_id = ?", id).Scan(&peak); err != nil || peak != 900 {
		t.Errorf("the highest of the device is %v: %v", peak, err)
	}
}
