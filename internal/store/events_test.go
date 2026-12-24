package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
)

// logged stores a run that saw facts and entries of a log, and gives what was news in it.
func logged(t *testing.T, s *Store, id int64, source string, facts map[string]any, entries ...LogEntry) News {
	t.Helper()
	ctx := context.Background()
	obs := &Observation{Facts: facts, Events: entries, Partial: true}
	write(t, s, func(tx *sql.Tx) error {
		run, err := s.StartRun(ctx, tx, id, source, "status", nil)
		if err != nil {
			return err
		}
		return s.FinishRun(ctx, tx, run, id, source, obs, "ok", "", "", 10)
	})
	return obs.News
}

// happened is what is listed, a line each.
func happened(t *testing.T, s *Store, f EventFilter) string {
	t.Helper()
	list, err := s.ListEvents(context.Background(), s.Read(), f)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range list {
		out = append(out, strings.TrimSpace(fmt.Sprintf("%s %s %s %s: %s", e.Source, e.Level, e.Kind, e.Part, e.Message)))
	}
	return strings.Join(out, "\n")
}

// TestEntriesOfALogAreKeptOnce: an entry read again with every read is one, one of an hour ago is news and one of
// last year is not, and an error of the hardware is an issue for a day.
func TestEntriesOfALogAreKeptOnce(t *testing.T) {
	s := open(t)
	id, _ := watched(t, s, "n1")
	now := time.Now()
	old := LogEntry{At: now.AddDate(-1, 0, 0), Severity: "critical", Message: "The power input for power supply 1 is lost.", Ref: "1"}
	fresh := LogEntry{At: now.Add(-5 * time.Minute), Severity: "critical", Message: "Multi-bit memory errors detected on a memory device at location(s) DIMM_A3.", Ref: "2"}
	if n := logged(t, s, id, "redfish", map[string]any{"bmc.power_state": "on"}, old, fresh); n.Bad != 1 {
		t.Errorf("%d entries were news, want the one of just now", n.Bad)
	}
	if n := logged(t, s, id, "redfish", map[string]any{"bmc.power_state": "on"}, old, fresh); n.Any() {
		t.Errorf("read again it is news: %+v", n)
	}
	want := "bmc critical memory DIMM A3: Multi-bit memory errors detected on a memory device at location(s) DIMM_A3.\nbmc critical power PSU 1: The power input for power supply 1 is lost."
	if got := happened(t, s, EventFilter{DeviceID: id}); got != want {
		t.Errorf("got\n%s", got)
	}
	issues, _, err := s.ListIssues(context.Background(), s.Read(), IssueFilter{DeviceID: id})
	if err != nil || len(issues) != 1 || issues[0].Code != health.BMCLog || issues[0].Subject != "DIMM A3" {
		t.Fatalf("issues %+v, %v", issues, err)
	}
	// A day later it is history.
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE device_events SET at = at - ?", logSpan)
		return err
	})
	logged(t, s, id, "redfish", map[string]any{"bmc.power_state": "on"})
	if issues, _, _ := s.ListIssues(context.Background(), s.Read(), IssueFilter{DeviceID: id}); len(issues) != 0 {
		t.Errorf("a day later: %+v", issues)
	}
}

// TestWhatTheSystemTells: that it started again, once, its kernel's errors with the time in either form, and what
// the hardware counted. The words of the kernel are for operators, and nobody else finds an entry by them.
func TestWhatTheSystemTells(t *testing.T) {
	s := open(t)
	id, _ := watched(t, s, "n1")
	kernel := func(list ...string) []any {
		var rows []any
		for i := 0; i < len(list); i += 2 {
			rows = append(rows, map[string]any{"entry": list[i] + " " + list[i+1], "time": list[i], "message": list[i+1]})
		}
		return rows
	}
	if n := logged(t, s, id, "ssh", map[string]any{"uptime.seconds": int64(90000)}); n.Any() {
		t.Errorf("the first read is no restart: %+v", n)
	}
	if n := logged(t, s, id, "ssh", map[string]any{"uptime.seconds": int64(90005)}); n.Any() {
		t.Errorf("the start moved by a few seconds: %+v", n)
	}
	n := logged(t, s, id, "ssh", map[string]any{"uptime.seconds": int64(600),
		"kernel.errors": kernel(time.Now().Add(-3*time.Minute).Format("2006-01-02T15:04:05-0700"), "NVRM: Xid (PCI:0000:3b:00): 79, name=their-model", "480.25 s", "blk_update_request: I/O error, dev sdb, sector 1"),
		"memory.errors": []any{map[string]any{"module": "DIMM_B2", "new_uncorrected": int64(1)}, map[string]any{"module": "DIMM_B3", "new_corrected": int64(4)}}})
	if !n.Booted || !n.Counted || n.Bad != 3 {
		t.Errorf("news %+v", n)
	}
	got := happened(t, s, EventFilter{DeviceID: id})
	for _, want := range []string{"os info boot", "os critical gpu 0000:3b:00.0:", "os warning storage sdb:", "os critical memory DIMM_B2:"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "their-model") || strings.Contains(got, "DIMM_B3") {
		t.Errorf("told too much:\n%s", got)
	}
	if got := happened(t, s, EventFilter{DeviceID: id, Q: "their-model"}); got != "" {
		t.Errorf("found by words that are not shown: %s", got)
	}
	if got := happened(t, s, EventFilter{DeviceID: id, Q: "their-model", Private: true}); !strings.Contains(got, "their-model") {
		t.Errorf("an operator does not find it: %q", got)
	}
	if got := happened(t, s, EventFilter{Source: "bmc"}); got != "" {
		t.Errorf("of the BMC: %s", got)
	}
	issues, _, _ := s.ListIssues(context.Background(), s.Read(), IssueFilter{DeviceID: id, Code: health.KernelLog})
	for _, i := range issues {
		if strings.Contains(i.Detail, "their-model") {
			t.Errorf("the issue has the kernel's words: %+v", i)
		}
	}
	if len(issues) != 3 {
		t.Errorf("%d issues of the kernel's log, want 3: %+v", len(issues), issues)
	}
}

// TestALogHasAnEnd: of one device no more is kept than the limit, the newest, and pages go on where the last ended.
func TestALogHasAnEnd(t *testing.T) {
	s := open(t)
	id, _ := watched(t, s, "n1")
	start := time.Now().Add(-100 * time.Hour)
	for part := 0; part*eventsPerRun < maxEvents+eventsPerRun; part++ {
		var list []LogEntry
		for i := range eventsPerRun {
			n := part*eventsPerRun + i
			list = append(list, LogEntry{At: start.Add(time.Duration(n) * time.Second), Message: fmt.Sprint("entry ", n), Ref: fmt.Sprint(n)})
		}
		logged(t, s, id, "redfish", nil, list...)
	}
	var n int
	if err := s.Read().QueryRow("SELECT count(*) FROM device_events").Scan(&n); err != nil || n > maxEvents || n < maxEvents*8/10 {
		t.Fatalf("%d kept, %v", n, err)
	}
	seen := map[int64]bool{}
	var before int64
	last := model.Millis(1 << 60)
	for {
		list, err := s.ListEvents(context.Background(), s.Read(), EventFilter{DeviceID: id, Before: before, Limit: 200})
		if err != nil {
			t.Fatal(err)
		}
		if len(list) == 0 {
			break
		}
		for _, e := range list {
			if seen[e.ID] || e.At > last {
				t.Fatalf("entry %d twice, or out of order", e.ID)
			}
			seen[e.ID], last, before = true, e.At, e.ID
		}
	}
	if len(seen) != n {
		t.Errorf("the pages have %d of %d", len(seen), n)
	}
}

// TestWattsOfEitherSide: what the BMC measures comes first; the system's own word counts where the BMC has none or
// does not answer.
func TestWattsOfEitherSide(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id, run := watched(t, s, "n1")
	watts := func() string {
		d, err := s.GetDevice(ctx, s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		if d.Observed.PowerWatts == nil {
			return "none"
		}
		return fmt.Sprintf("%.0f %s", *d.Observed.PowerWatts, d.Observed.PowerFrom)
	}
	run("ssh", "status", "ok", "", map[string]any{"system.power_watts": 390.0})
	if got := watts(); got != "390 ssh" {
		t.Errorf("the system alone: %s", got)
	}
	run("redfish", "status", "ok", "", map[string]any{"bmc.power_watts": 412.0})
	run("ssh", "status", "ok", "", map[string]any{"system.power_watts": 391.0})
	if got := watts(); got != "412 bmc" {
		t.Errorf("both: %s", got)
	}
	run("redfish", "status", "failed", "unreachable", nil)
	if got := watts(); got != "none" {
		t.Errorf("the BMC went silent and the system was not read since: %s", got)
	}
	run("ssh", "status", "ok", "", map[string]any{"system.power_watts": 395.0})
	if got := watts(); got != "395 ssh" {
		t.Errorf("the BMC is silent: %s", got)
	}
}
