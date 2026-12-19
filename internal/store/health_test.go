package store

import (
	"context"
	"database/sql"
	"fmt"
	"hash/fnv"
	"testing"

	"github.com/kanggu12/dcimsum/internal/metrics"
	"github.com/kanggu12/dcimsum/internal/model"
)

// bothWays gives a device an address for SSH and one for its BMC, made of its name: no two
// devices may have the same.
func bothWays(in *model.DeviceInput, name string) {
	h := fnv.New32a()
	h.Write([]byte(name))
	n := h.Sum32()
	in.HostIP, in.BMCAddress = ptr(fmt.Sprintf("10.1.%d.%d", n>>8&255, n&255)), ptr(fmt.Sprintf("10.2.%d.%d", n>>8&255, n&255))
	in.BMCProtocol, in.CollectEnabled = "auto", true
}

// watched is a device with both ways of being read, and a function that stores a run of it.
func watched(t *testing.T, s *Store, name string) (int64, func(source, scope, outcome, class string, facts map[string]any)) {
	t.Helper()
	ctx := context.Background()
	in := device(name)
	bothWays(&in, name)
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) { id, err = s.CreateDevice(ctx, tx, &in, false); return })
	return id, func(source, scope, outcome, class string, facts map[string]any) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) error {
			run, err := s.StartRun(ctx, tx, id, source, scope, nil)
			if err != nil {
				return err
			}
			var obs *Observation
			if facts != nil {
				obs = &Observation{Facts: facts}
			}
			return s.FinishRun(ctx, tx, run, id, source, obs, outcome, class, "", 10)
		})
	}
}

// readings are a run's numbers for the graphs, and powered a BMC's.
func readings(load float64) []metrics.Reading {
	return metrics.From(map[string]any{"load.avg_1m": load, "cpu.busy_percent": 50.0})
}

func powered(watts, inlet float64) []metrics.Reading {
	return metrics.From(map[string]any{"bmc.power_watts": watts, "bmc.inlet_temp_c": inlet})
}

// get is the device as the lists have it.
func get(t *testing.T, s *Store, id int64) *model.Device {
	t.Helper()
	d, err := s.GetDevice(context.Background(), s.Read(), id)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// A fault opens once, stays through runs that find it again, and is closed when it is gone.
func TestIssueOpensAndCloses(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id, run := watched(t, s, "node-1")
	if d := get(t, s, id); d.Health != "unknown" || len(d.Issues) != 0 {
		t.Fatalf("a device nothing was read of: %s %v", d.Health, d.Issues)
	}
	full := func(used int64) map[string]any {
		return map[string]any{"storage.filesystems": []any{map[string]any{"mount": "/data", "fstype": "xfs", "used_bytes": used, "available_bytes": 100 - used}}}
	}
	run("ssh", "full", "ok", "", full(50))
	if d := get(t, s, id); d.Health != "ok" || d.Observed.DiskUsed == nil || *d.Observed.DiskUsed != 50 || d.Observed.DiskMount != "/data" {
		t.Fatalf("%s %+v", d.Health, d.Observed.Reading)
	}
	run("ssh", "status", "ok", "", full(92))
	first := get(t, s, id)
	run("ssh", "status", "ok", "", full(93))
	d := get(t, s, id)
	if d.Health != "warning" || len(d.Issues) != 1 || d.Issues[0].Code != "filesystem" || d.Issues[0].Subject != "/data" || *d.Issues[0].Value != 93 {
		t.Fatalf("%s %+v", d.Health, d.Issues)
	}
	if d.Issues[0].ID != first.Issues[0].ID || d.Issues[0].OpenedAt != first.Issues[0].OpenedAt {
		t.Fatal("the same fault was opened twice")
	}
	// Someone knows of it: the device no longer counts as unwell. It is news again when it gets
	// worse.
	write(t, s, func(tx *sql.Tx) error { return s.AckIssue(ctx, tx, d.Issues[0].ID, true, "ops", "disk ordered") })
	if d := get(t, s, id); d.Health != "ok" || !d.Issues[0].Acked {
		t.Fatalf("after it was acknowledged: %s %+v", d.Health, d.Issues)
	}
	run("ssh", "status", "ok", "", full(98))
	if d := get(t, s, id); d.Health != "critical" || d.Issues[0].Acked {
		t.Fatalf("after it got worse: %s %+v", d.Health, d.Issues)
	}
	run("ssh", "status", "ok", "", full(10))
	if d := get(t, s, id); d.Health != "ok" || len(d.Issues) != 0 {
		t.Fatalf("after it was put right: %s %+v", d.Health, d.Issues)
	}
	closed, total, err := s.ListIssues(ctx, s.Read(), IssueFilter{State: "closed"})
	if err != nil || total != 1 || closed[0].ClosedAt == nil || closed[0].DeviceName != "node-1" || closed[0].Level != "critical" {
		t.Fatalf("closed %+v, %v", closed, err)
	}
	if open, _, _ := s.ListIssues(ctx, s.Read(), IssueFilter{}); len(open) != 0 {
		t.Fatalf("open %+v", open)
	}
}

// A number that was looked for and not found is not known any more, in the lists and for the
// faults; one the run never came to keeps what it was.
func TestReadingsThatWentAway(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id, run := watched(t, s, "node-1")
	without := func(source string, facts map[string]any, missing ...string) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) error {
			r, err := s.StartRun(ctx, tx, id, source, "status", nil)
			if err != nil {
				return err
			}
			obs := &Observation{Facts: facts, Missing: map[string]string{}}
			for _, k := range missing {
				obs.Missing[k] = "error"
			}
			return s.FinishRun(ctx, tx, r, id, source, obs, "partial", "", "", 10)
		})
	}
	run("redfish", "full", "ok", "", map[string]any{"bmc.power_state": "on", "bmc.power_watts": 600.0, "bmc.inlet_temp_c": 41.0, "bmc.system.serial": "SN1"})
	if d := get(t, s, id); d.Health != "critical" || d.Observed.PowerWatts == nil || *d.Observed.PowerWatts != 600 {
		t.Fatalf("%s %+v", d.Health, d.Observed)
	}
	without("redfish", map[string]any{"bmc.power_state": "on"}, "bmc.power_watts", "bmc.inlet_temp_c", "bmc.system.serial")
	d := get(t, s, id)
	if d.Observed.PowerWatts != nil || d.Observed.InletC != nil || d.Health != "ok" || d.Observed.Serial != "SN1" {
		t.Fatalf("after they were gone: %s %+v", d.Health, d.Observed)
	}
	gpus := map[string]any{"cpu.busy_percent": 5.0, "gpu.state": []any{map[string]any{"index": 0, "busy_percent": 99.0, "temperature_c": 70.0}}}
	run("ssh", "status", "ok", "", gpus)
	if d := get(t, s, id); d.Observed.GPUBusy == nil || *d.Observed.GPUBusy != 99 || d.Observed.ReadingStale {
		t.Fatalf("%+v", d.Observed)
	}
	without("ssh", map[string]any{"load.avg_1m": 1.0}, "gpu.state")
	if d := get(t, s, id); d.Observed.GPUBusy != nil || d.Observed.CPUBusy == nil || *d.Observed.CPUBusy != 5 {
		t.Fatalf("after the GPUs were gone: %+v", d.Observed)
	}
	// Off or out of reach, its readings are of another time.
	run("ssh", "status", "failed", "timeout", nil)
	if d := get(t, s, id); !d.Observed.ReadingStale {
		t.Fatal("the readings of a device that does not answer pass for now")
	}
}

// A limit that was changed holds at once for the devices read before.
func TestRecheckIssues(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id, run := watched(t, s, "node-1")
	run("redfish", "full", "ok", "", map[string]any{"bmc.inlet_temp_c": 30.0})
	if d := get(t, s, id); d.Health != "ok" {
		t.Fatal(d.Health)
	}
	for _, c := range []struct {
		limit, health string
		changed       int
	}{{"28", "warning", 1}, {"28", "warning", 0}, {"32", "ok", 1}} {
		write(t, s, func(tx *sql.Tx) error { return s.SetSetting(ctx, tx, "health.inlet_warning_c", c.limit, "ops") })
		changed, err := s.RecheckIssues(ctx)
		if d := get(t, s, id); err != nil || len(changed) != c.changed || d.Health != c.health {
			t.Fatalf("limit %s: %v changed, %s, %v", c.limit, changed, d.Health, err)
		}
	}
}

// Failing is about the ways a device has now: the failure of a way that was taken away, or of a
// BMC that answers under its other protocol, is over.
func TestFailureEndsWithItsWay(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id, run := watched(t, s, "node-1")
	failing := func() int64 {
		o, err := s.GetOverview(ctx, s.Read())
		if err != nil {
			t.Fatal(err)
		}
		_, n, err := s.ListDevices(ctx, s.Read(), DeviceFilter{Failing: true, Limit: 10})
		if err != nil || n != o.Failing {
			t.Fatalf("the front page says %d, the list %d, %v", o.Failing, n, err)
		}
		return n
	}
	run("redfish", "full", "failed", "timeout", nil)
	if failing() != 1 {
		t.Fatal("a BMC that does not answer is not counted")
	}
	run("ipmi", "full", "ok", "", map[string]any{"bmc.power_state": "on"})
	if n := failing(); n != 0 {
		t.Fatalf("%d failing though the BMC answers over IPMI", n)
	}
	run("ssh", "full", "failed", "unreachable", nil)
	if failing() != 1 {
		t.Fatal("a host that does not answer is not counted")
	}
	d := get(t, s, id)
	in := d.DeviceInput
	in.HostIP = nil
	write(t, s, func(tx *sql.Tx) error { return s.UpdateDevice(ctx, tx, id, d.Version, &in, false) })
	if n := failing(); n != 0 {
		t.Fatalf("%d failing after the host address was taken away", n)
	}
}

// What a BMC said before it stopped answering is not how the machine is now.
func TestPowerOfASilentBMC(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id, run := watched(t, s, "node-1")
	run("redfish", "full", "ok", "", map[string]any{"bmc.power_state": "on", "bmc.power_watts": 400.0})
	o, _ := s.GetOverview(ctx, s.Read())
	if o.Power["on"] != 1 || o.Watts != 400 || o.PowerRead != 1 || get(t, s, id).Observed.PowerStale {
		t.Fatalf("%+v", o)
	}
	run("redfish", "status", "failed", "timeout", nil)
	o, _ = s.GetOverview(ctx, s.Read())
	if o.Power["on"] != 0 || o.Power["unknown"] != 1 || o.Watts != 0 || o.PowerRead != 0 {
		t.Fatalf("a BMC that is silent: %+v", o)
	}
	if d := get(t, s, id); !d.Observed.PowerStale || d.Observed.PowerState != "on" {
		t.Fatalf("%+v", d.Observed)
	}
	for _, c := range []struct {
		power string
		want  int64
	}{{"on", 0}, {"unknown", 1}} {
		if _, n, err := s.ListDevices(ctx, s.Read(), DeviceFilter{Power: c.power, Limit: 10}); err != nil || n != c.want {
			t.Errorf("power %s: %d devices, %v", c.power, n, err)
		}
	}
}

// The state of each device on the front page and in the filters is the one the device shows.
func TestHealthFilters(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, fine := watched(t, s, "fine")
	fine("ssh", "full", "ok", "", map[string]any{"os.hostname": "fine"})
	_, hot := watched(t, s, "hot")
	hot("redfish", "full", "ok", "", map[string]any{"bmc.inlet_temp_c": 35.0, "bmc.power_state": "on"})
	_, broken := watched(t, s, "broken")
	broken("redfish", "full", "ok", "", map[string]any{"bmc.psus": []any{map[string]any{"name": "PSU 1", "state": "critical"}}})
	watched(t, s, "never")
	o, err := s.GetOverview(ctx, s.Read())
	if err != nil {
		t.Fatal(err)
	}
	if o.Issues["psu"] != 1 || o.Issues["inlet"] != 1 {
		t.Errorf("issues %v", o.Issues)
	}
	for state, want := range map[string]string{"ok": "fine", "warning": "hot", "critical": "broken", "unknown": "never"} {
		ds, n, err := s.ListDevices(ctx, s.Read(), DeviceFilter{Health: state, Limit: 10})
		if err != nil || n != 1 || ds[0].Name != want || ds[0].Health != state || o.Health[state] != 1 {
			t.Errorf("%s: %d devices %v, front page %v, %v", state, n, ds, o.Health, err)
		}
	}
	if ds, n, _ := s.ListDevices(ctx, s.Read(), DeviceFilter{Issue: "psu", Limit: 10}); n != 1 || ds[0].Name != "broken" {
		t.Errorf("the devices with a failed power supply: %v", ds)
	}
	// Sorted by a reading, those without one come last, both ways.
	for _, sort := range []string{"inlet", "-inlet"} {
		ds, _, err := s.ListDevices(ctx, s.Read(), DeviceFilter{Sort: sort, Limit: 10})
		if err != nil || ds[0].Name != "hot" {
			t.Errorf("by %s: %v, %v", sort, ds, err)
		}
	}
}

// The graphs hold what the runs read, at the step that fits the time, and leave a gap where
// nothing was read.
func TestGraph(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id, _ := watched(t, s, "node-1")
	now := model.Now() / hourMS * hourMS
	// Two days of a reading every five minutes, with the last hour but one missing.
	write(t, s, func(tx *sql.Tx) error {
		for at := now - 48*hourMS; at < now; at += 5 * 60_000 {
			if at >= now-2*hourMS && at < now-hourMS {
				continue
			}
			load := float64((at/hourMS)%24) + float64(at%hourMS)/hourMS
			if err := s.AddSamples(ctx, tx, id, "ssh", at, readings(load)); err != nil {
				return err
			}
		}
		return nil
	})
	g, err := s.DeviceGraph(ctx, s.Read(), id, now-3*hourMS, now-1, 300_000, []string{"load.1m"})
	if err != nil {
		t.Fatal(err)
	}
	if g.Step != 300_000 || g.Count != 36 || len(g.Lines) != 1 {
		t.Fatalf("step %d, %d points, lines %+v", g.Step, g.Count, g.Lines)
	}
	l := g.Lines[0]
	if l.Avg[0] == nil || l.Avg[12] != nil || l.Avg[23] != nil || l.Avg[24] == nil {
		t.Fatalf("the hour with no reading: %v", l.Avg)
	}
	// A month comes from the hours: the lowest and the highest of each are kept.
	g, err = s.DeviceGraph(ctx, s.Read(), id, now-30*24*hourMS, now-1, 300_000, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Lines) != 2 || g.Step != 2*hourMS || g.Count > maxPoints+1 {
		t.Fatalf("step %d, %d points, %d lines", g.Step, g.Count, len(g.Lines))
	}
	var load *Line
	for i := range g.Lines {
		if g.Lines[i].Metric == "load.1m" {
			load = &g.Lines[i]
		}
	}
	last := g.Count - 1
	if load.Avg[0] != nil || load.Min[last] == nil || *load.Max[last] <= *load.Min[last] || *load.Avg[last] < *load.Min[last] || *load.Avg[last] > *load.Max[last] {
		t.Fatalf("the last point: %v %v %v", load.Min[last], load.Avg[last], load.Max[last])
	}
	// The readings go after their days and the hours after theirs.
	if err := s.PruneSamples(ctx, now-hourMS, now-24*hourMS); err != nil {
		t.Fatal(err)
	}
	var samples, hours int
	s.Read().QueryRow("SELECT count(*) FROM samples").Scan(&samples)
	s.Read().QueryRow("SELECT count(*) FROM sample_hours").Scan(&hours)
	if samples != 12 || hours != 23 {
		t.Fatalf("%d readings and %d hours are left", samples, hours)
	}
}

// The power of a place is the sum over its devices, and says how many of them it is of.
func TestPlaceGraph(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	a, _ := watched(t, s, "a")
	b, _ := watched(t, s, "b")
	now := model.Now() / hourMS * hourMS
	write(t, s, func(tx *sql.Tx) error {
		for i, id := range []int64{a, b} {
			for k := range model.Millis(4) {
				if i == 1 && k == 3 {
					// The second one fell silent in the last hour.
					continue
				}
				if err := s.AddSamples(ctx, tx, id, "bmc", now-(4-k)*hourMS, powered(float64(100*(i+1)), float64(20+i))); err != nil {
					return err
				}
			}
		}
		return nil
	})
	g, err := s.GetPlaceGraph(ctx, s.Read(), 0, 0, now-4*hourMS, now-1)
	if err != nil {
		t.Fatal(err)
	}
	if g.Count != 4 || *g.Watts[0] != 300 || g.Devices[0] != 2 || *g.Watts[3] != 100 || g.Devices[3] != 1 || *g.InletC[0] != 21 {
		t.Fatalf("%+v watts %v %v", g, *g.Watts[0], g.Devices)
	}
	// A rack with nothing in it has no power, and no zero either.
	g, err = s.GetPlaceGraph(ctx, s.Read(), 0, 99, now-4*hourMS, now-1)
	if err != nil || g.Watts[0] != nil {
		t.Fatalf("%v %v", g.Watts, err)
	}
}

// The short reads that went well go after a day; the last one of each way and the failures stay.
func TestPruneStatusRuns(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id, run := watched(t, s, "node-1")
	run("ssh", "full", "ok", "", map[string]any{"os.hostname": "node-1"})
	run("ssh", "status", "ok", "", map[string]any{"load.avg_1m": 1.0})
	run("ssh", "status", "failed", "timeout", nil)
	run("ssh", "status", "ok", "", map[string]any{"load.avg_1m": 2.0})
	run("ssh", "status", "ok", "", map[string]any{"load.avg_1m": 3.0})
	write(t, s, func(tx *sql.Tx) error { return s.PruneStatusRuns(ctx, tx, model.Now()+1000) })
	runs, err := s.ListRuns(ctx, s.Read(), RunFilter{DeviceID: id})
	if err != nil || len(runs) != 3 || runs[0].Scope != "status" || *runs[0].Outcome != "ok" || *runs[1].Outcome != "failed" || runs[2].Scope != "full" {
		t.Fatalf("runs %+v, %v", runs, err)
	}
	last, err := s.ListRuns(ctx, s.Read(), RunFilter{DeviceID: id, Last: true})
	if err != nil || len(last) != 1 || last[0].ID != runs[0].ID {
		t.Fatalf("the last of each way: %+v, %v", last, err)
	}
}
