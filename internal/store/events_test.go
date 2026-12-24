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

func countKind(t *testing.T, s *Store, id int64, kind string) int {
	t.Helper()
	var n int
	if err := s.Read().QueryRow("SELECT count(*) FROM device_events WHERE device_id = ? AND kind = ?", id, kind).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestAClockThatDrifts: a machine whose clock runs five seconds a day slow has not started again a month later, and one
// whose clock was set has not either.
func TestAClockThatDrifts(t *testing.T) {
	s := open(t)
	id, _ := watched(t, s, "n1")
	up := 1_000_000.0
	logged(t, s, id, "ssh", map[string]any{"uptime.seconds": up})
	booted := 0
	for day := 1; day <= 30; day++ {
		write(t, s, func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE device_now SET booted_at = booted_at - 86400000, ssh_seen_at = ssh_seen_at - 86400000 WHERE device_id = ?", id)
			return err
		})
		up += 86400 - 5
		if n := logged(t, s, id, "ssh", map[string]any{"uptime.seconds": up}); n.Booted {
			booted++
			t.Logf("day %d: up for %.0f s and still going", day, up)
		}
	}
	if booted > 0 {
		t.Errorf("%d starts of a machine that never did", countKind(t, s, id, "boot"))
	}
	// Started again, it is up for less long.
	if n := logged(t, s, id, "ssh", map[string]any{"uptime.seconds": 60.0}); !n.Booted || countKind(t, s, id, "boot") != 1 {
		t.Errorf("one that did: %+v", n)
	}
}

// TestKernelLinesOfTheUptime: lines that say only how long the machine was up are the same ones however long a read takes.
func TestKernelLinesOfTheUptime(t *testing.T) {
	s := open(t)
	id, _ := watched(t, s, "n1")
	var rows []any
	for i := range 40 {
		when := fmt.Sprintf("%d.5 s", 1000+i*97)
		rows = append(rows, map[string]any{"entry": when, "time": when, "message": fmt.Sprintf("blk_update_request: I/O error, dev sdb, sector %d", i)})
	}
	// The uptime is read first and stored last.
	for _, took := range []float64{3, 9, 20, 5} {
		logged(t, s, id, "ssh", map[string]any{"uptime.seconds": 9000 - took, "kernel.errors": rows})
	}
	if n := countKind(t, s, id, "storage"); n != 40 {
		t.Errorf("40 lines became %d entries", n)
	}
	// It starts again, and the same line comes as many seconds after that.
	ran(t, s, id, "ssh", "ok", &Observation{Facts: map[string]any{"uptime.seconds": 1200.0, "kernel.errors": rows[:1]}, Partial: true, BootID: "a1b2c3d4-0000-4000-8000-000000000002"})
	if n := countKind(t, s, id, "storage"); n != 41 {
		t.Errorf("with one of another start there are %d", n)
	}
}

// TestUndatedEntriesOfAFirstRead: nobody knows of when they are, so they are listed and open no issue; those that come
// later are of now.
func TestUndatedEntriesOfAFirstRead(t *testing.T) {
	s := open(t)
	id, _ := watched(t, s, "n1")
	n := logged(t, s, id, "ipmi", map[string]any{"bmc.power_state": "on"},
		LogEntry{Severity: "critical", Sensor: "DIMM_A3", Message: "Uncorrectable ECC", Ref: "SEL 1"},
		LogEntry{At: time.Unix(700, 0), Severity: "critical", Sensor: "DIMM_B1", Message: "Uncorrectable ECC", Ref: "SEL 2 700"},
		LogEntry{At: time.Now().AddDate(-1, 0, 0), Severity: "critical", Sensor: "DIMM_C1", Message: "Uncorrectable ECC", Ref: "SEL 3 9"})
	issues, _, err := s.ListIssues(context.Background(), s.Read(), IssueFilter{DeviceID: id})
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range issues {
		t.Errorf("an issue: %s %s %s", i.Code, i.Subject, i.Level)
	}
	if n.Bad != 0 {
		t.Errorf("%d were news", n.Bad)
	}
	if got := countKind(t, s, id, "memory"); got != 3 {
		t.Errorf("%d are listed, want all three", got)
	}
	n = logged(t, s, id, "ipmi", map[string]any{"bmc.power_state": "on"}, LogEntry{At: time.Unix(900, 0), Severity: "critical", Sensor: "DIMM_A4", Message: "Uncorrectable ECC", Ref: "SEL 4 900"})
	if issues, _, err = s.ListIssues(context.Background(), s.Read(), IssueFilter{DeviceID: id}); err != nil || len(issues) != 1 || n.Bad != 1 {
		t.Errorf("one that came since: %d news, issues %+v, %v", n.Bad, issues, err)
	}
}

// TestOffIsWrittenOnce: that a machine was turned off is seen in its state and written in the log of its BMC.
func TestOffIsWrittenOnce(t *testing.T) {
	s := open(t)
	id, _ := watched(t, s, "n1")
	logged(t, s, id, "ipmi", map[string]any{"bmc.power_state": "on"})
	logged(t, s, id, "ipmi", map[string]any{"bmc.power_state": "off"},
		LogEntry{At: time.Now().Add(-2 * time.Minute), Severity: "info", Sensor: "Power Unit #0x01", Message: "Power Off / Power Down", Ref: "SEL 12 1"})
	if n := countKind(t, s, id, "off"); n != 1 {
		t.Errorf("%d entries of one:\n%s", n, happened(t, s, EventFilter{DeviceID: id}))
	}
	// The state first, and the log at a later read.
	logged(t, s, id, "ipmi", map[string]any{"bmc.power_state": "on"})
	if n := countKind(t, s, id, "on"); n != 1 {
		t.Errorf("%d entries of its being turned on", n)
	}
	logged(t, s, id, "ipmi", map[string]any{"bmc.power_state": "on"},
		LogEntry{At: time.Now().Add(-time.Minute), Severity: "info", Sensor: "System Boot Initiated #0x09", Message: "Initiated by power up", Ref: "SEL 13 2"})
	if got := happened(t, s, EventFilter{DeviceID: id}); countKind(t, s, id, "on") != 1 || !strings.Contains(got, "Initiated by power up") {
		t.Errorf("the entry of the log should stand for both:\n%s", got)
	}
}

// TestOneLogReadInTwoWays: over IPMI, from inside the machine and over Redfish, as when the BMC did not answer for a
// while. The clock of the BMC is two hours ahead.
func TestOneLogReadInTwoWays(t *testing.T) {
	s := open(t)
	id, _ := watched(t, s, "n1")
	at := time.Now().Add(-3 * time.Hour).Truncate(time.Second)
	const ahead = 2 * time.Hour
	raw := at.Add(ahead).Unix()
	ref := func(n int) string { return fmt.Sprintf("SEL %d %d", n, raw) }
	logged(t, s, id, "ipmi", map[string]any{"bmc.power_state": "on", "bmc.clock_offset_seconds": ahead.Seconds()},
		LogEntry{At: at, Severity: "critical", Sensor: "DIMM_A3", Message: "Uncorrectable ECC", Ref: ref(1)},
		LogEntry{Severity: "info", Sensor: "PSU1", Message: "Presence detected", Ref: "SEL 2"})
	// From inside, the time is that of the BMC's clock.
	logged(t, s, id, "ssh", nil,
		LogEntry{At: at.Add(ahead), Sensor: "Memory DIMM_A3", Message: "Uncorrectable ECC", Ref: ref(1)},
		LogEntry{Sensor: "Power Supply PSU1", Message: "Presence detected", Ref: "SEL 2"},
		LogEntry{At: at.Add(ahead + time.Hour), Sensor: "Fan FAN2", Message: "Lower Critical going low", Severity: "critical", Ref: fmt.Sprintf("SEL 3 %d", raw+3600)})
	if got := happened(t, s, EventFilter{DeviceID: id}); strings.Count(got, "\n") != 2 {
		t.Errorf("three entries came in two ways:\n%s", got)
	}
	logged(t, s, id, "redfish", map[string]any{"bmc.power_state": "on"},
		LogEntry{At: at.Add(2 * time.Second), Severity: "critical", Message: "An uncorrectable memory error was detected in DIMM_A3.", Ref: "1 x An uncorrectable memory error was detected in DIMM_A3."},
		LogEntry{At: at.Add(2 * time.Hour), Severity: "critical", Message: "Power supply 2 failed.", Ref: "4 y Power supply 2 failed."})
	got := happened(t, s, EventFilter{DeviceID: id})
	if strings.Count(got, "\n") != 3 || !strings.Contains(got, "Power supply 2 failed.") || strings.Contains(got, "An uncorrectable") {
		t.Errorf("and the one that is new by Redfish:\n%s", got)
	}
	var when int64
	if err := s.Read().QueryRow("SELECT at FROM device_events WHERE device_id = ? AND kind = 'fan'", id).Scan(&when); err != nil {
		t.Fatal(err)
	}
	if d := time.UnixMilli(when).Sub(at.Add(time.Hour)).Abs(); d > time.Second {
		t.Errorf("the time of an entry read from inside is %v off", d)
	}
}

func opened(t *testing.T, s *Store, id int64) []string {
	t.Helper()
	list, _, err := s.ListIssues(context.Background(), s.Read(), IssueFilter{DeviceID: id})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, i := range list {
		out = append(out, i.Code+" "+i.Subject+" "+i.Level)
	}
	return out
}

// TestUndatedFaultOfAKnownLog: once a log was read, an entry without a time is of now, also where it was read in two ways.
func TestUndatedFaultOfAKnownLog(t *testing.T) {
	s := open(t)
	id, _ := watched(t, s, "n1")
	on := map[string]any{"bmc.power_state": "on"}
	hour := time.Now().Add(-5 * time.Hour)
	logged(t, s, id, "redfish", on, LogEntry{At: hour, Severity: "info", Message: "The system was turned on.", Ref: "1 a"})
	// Read from inside while the network of the BMC was gone.
	logged(t, s, id, "ssh", nil, LogEntry{At: hour.Add(time.Hour), Sensor: "Fan FAN2", Message: "Lower Critical going low", Severity: "critical", Ref: "SEL 7 100"})
	// It is back, and after a power cut the clock of the BMC is in 1970.
	n := logged(t, s, id, "redfish", on, LogEntry{At: time.Unix(700, 0), Severity: "critical", Message: "An uncorrectable memory error was detected in DIMM_A3.", Ref: "9 700 x"})
	if n.Bad != 1 || countKind(t, s, id, "memory") != 1 {
		t.Errorf("%d news, %d listed, issues %v", n.Bad, countKind(t, s, id, "memory"), opened(t, s, id))
	}
}

// TestUndatedFaultAfterAClearedLog: the numbers begin again, and the entries have nothing else to be told apart by.
func TestUndatedFaultAfterAClearedLog(t *testing.T) {
	s := open(t)
	id, _ := watched(t, s, "n1")
	on := map[string]any{"bmc.power_state": "on"}
	logged(t, s, id, "ipmi", on,
		LogEntry{Severity: "info", Sensor: "PSU1", Message: "Presence detected", Ref: "SEL 1"},
		LogEntry{Severity: "info", Sensor: "PSU2", Message: "Presence detected", Ref: "SEL 2"})
	n := logged(t, s, id, "ipmi", on,
		LogEntry{Severity: "info", Sensor: "Event Logging", Message: "Log area reset/cleared", Ref: "SEL 1"},
		LogEntry{Severity: "critical", Sensor: "DIMM_A3", Message: "Uncorrectable ECC", Ref: "SEL 2"})
	if n.Bad != 1 || countKind(t, s, id, "memory") != 1 {
		t.Errorf("%d news, %d listed, issues %v", n.Bad, countKind(t, s, id, "memory"), opened(t, s, id))
	}
}

// TestTwoFaultsWithinSeconds: what happened six seconds after another entry is not that entry read in another way.
func TestTwoFaultsWithinSeconds(t *testing.T) {
	s := open(t)
	id, _ := watched(t, s, "n1")
	on := map[string]any{"bmc.power_state": "on"}
	at := time.Now().Add(-20 * time.Minute)
	logged(t, s, id, "redfish", on, LogEntry{At: at, Severity: "info", Message: "The system was turned on.", Ref: "1 a"})
	n := logged(t, s, id, "ssh", nil,
		LogEntry{At: at.Add(1 * time.Second), Sensor: "System", Message: "Initiated by power up", Ref: "SEL 1 100"},
		LogEntry{At: at.Add(6 * time.Second), Sensor: "Memory DIMM_A3", Message: "Uncorrectable ECC", Severity: "critical", Ref: "SEL 2 105"})
	if n.Bad != 1 || countKind(t, s, id, "memory") != 1 {
		t.Errorf("%d news, %d listed, issues %v", n.Bad, countKind(t, s, id, "memory"), opened(t, s, id))
	}
	// Two of one kind and one moment: each entry of the one way is the twin of one alone.
	at = at.Add(10 * time.Minute)
	logged(t, s, id, "redfish", on, LogEntry{At: at, Severity: "critical", Message: "An uncorrectable memory error was detected in DIMM_B1.", Ref: "2 b"})
	logged(t, s, id, "ssh", nil,
		LogEntry{At: at.Add(time.Second), Sensor: "Memory DIMM_B1", Message: "Uncorrectable ECC", Severity: "critical", Ref: "SEL 3 700"},
		LogEntry{At: at.Add(2 * time.Second), Sensor: "Memory DIMM_B2", Message: "Uncorrectable ECC", Severity: "critical", Ref: "SEL 4 701"})
	if got := happened(t, s, EventFilter{DeviceID: id, Kind: "memory"}); strings.Count(got, "DIMM B1") != 1 || strings.Count(got, "DIMM B2") != 1 {
		t.Errorf("two modules within a second:\n%s", got)
	}
}

// TestOldUndatedFaultOfALongerRead: from inside the last twenty entries are read; those before them are old when the BMC
// itself is asked for all.
func TestOldUndatedFaultOfALongerRead(t *testing.T) {
	s := open(t)
	id, _ := watched(t, s, "n1")
	old := time.Now().AddDate(0, -2, 0)
	var last []LogEntry
	for i := range 20 {
		last = append(last, LogEntry{At: old.Add(time.Duration(i) * time.Hour), Severity: "info", Sensor: "PSU1", Message: "Presence detected", Ref: fmt.Sprintf("SEL %d %d", 30+i, i)})
	}
	logged(t, s, id, "ssh", nil, last...)
	all := append([]LogEntry{{Severity: "critical", Sensor: "DIMM_A3", Message: "Uncorrectable ECC", Ref: "SEL 3"}}, last...)
	n := logged(t, s, id, "ipmi", map[string]any{"bmc.power_state": "on"}, all...)
	if n.Bad != 0 || len(opened(t, s, id)) != 0 {
		t.Errorf("%d news, issues %v", n.Bad, opened(t, s, id))
	}
}

// TestBoots tells a start by the id the kernel gives it, or by the time it is up where there is none.
func TestBoots(t *testing.T) {
	for _, c := range []struct {
		name string
		// was and is are the ids, upThen how long it was up at the read before, passed what went by since then, and up how
		// long it is up now, in seconds.
		was, is            string
		upThen, passed, up float64
		again              bool
	}{
		{"goes on", "", "", 100000, 300, 100300, false},
		{"a read of four minutes", "", "", 100000, 300, 100060, false},
		{"up for six minutes and started again", "", "", 360, 300, 270, true},
		{"the clock here an hour ahead", "", "", 100000, 3900, 100300, false},
		{"the clock here an hour back", "", "", 100000, -3300, 100300, false},
		{"up for one minute and started again", "a1b2c3d4-0000-4000-8000-000000000001", "a1b2c3d4-0000-4000-8000-000000000002", 60, 300, 250, true},
		{"just started, and the clock here an hour ahead", "a1b2c3d4-0000-4000-8000-000000000001", "a1b2c3d4-0000-4000-8000-000000000001", 600, 3900, 900, false},
		{"the first time that the id is read", "", "a1b2c3d4-0000-4000-8000-000000000001", 100000, 300, 100300, false},
	} {
		s := open(t)
		id, _ := watched(t, s, "n1")
		read := func(up float64, boot string) News {
			t.Helper()
			obs := &Observation{Facts: map[string]any{"uptime.seconds": up}, Partial: true, BootID: boot}
			ran(t, s, id, "ssh", "ok", obs)
			return obs.News
		}
		read(c.upThen, c.was)
		write(t, s, func(tx *sql.Tx) error {
			d := int64(c.passed * 1000)
			_, err := tx.Exec("UPDATE device_now SET booted_at = booted_at - ?, ssh_seen_at = ssh_seen_at - ? WHERE device_id = ?", d, d, id)
			return err
		})
		if n := read(c.up, c.is); n.Booted != c.again {
			t.Errorf("%s: started again %v, want %v", c.name, n.Booted, c.again)
		}
	}
}
