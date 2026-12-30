package store

import (
	"context"
	"database/sql"
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
	"testing"
	"time"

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

// The BMC names a disk by its bay and the system by its device: one disk that fails is one fault,
// by the serial number both read.
func TestOneDiskIsOneIssue(t *testing.T) {
	s := open(t)
	id, run := watched(t, s, "node-1")
	run("redfish", "full", "ok", "", map[string]any{"bmc.drives": []any{map[string]any{"name": "Bay 1", "serial": "S-1", "health": "critical"}}})
	if d := get(t, s, id); len(d.Issues) != 1 || d.Issues[0].Subject != "Bay 1" {
		t.Fatalf("by the BMC alone: %+v", d.Issues)
	}
	run("ssh", "full", "ok", "", map[string]any{
		"storage.disks": []any{map[string]any{"name": "nvme1n1", "serial": "S-1"}},
		"storage.smart": []any{map[string]any{"name": "nvme1n1", "health": "critical"}},
	})
	if d := get(t, s, id); len(d.Issues) != 1 || d.Issues[0].Subject != "nvme1n1" {
		t.Fatalf("by both: %+v", d.Issues)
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
	// Off by its BMC, its readings are of before that, though SSH has not failed yet; on again and
	// read, they are of now.
	run("redfish", "status", "ok", "", map[string]any{"bmc.power_state": "off", "bmc.power_watts": 12.0})
	if d := get(t, s, id); !d.Observed.ReadingStale || d.Observed.PowerStale {
		t.Fatalf("the readings of a device that is off pass for now: %+v", d.Observed)
	}
	run("redfish", "status", "ok", "", map[string]any{"bmc.power_state": "on", "bmc.power_watts": 300.0})
	if d := get(t, s, id); d.Observed.ReadingStale {
		t.Fatalf("on again: %+v", d.Observed)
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
	if err := s.PruneSamples(ctx, now-hourMS, now-24*hourMS, now-24*hourMS); err != nil {
		t.Fatal(err)
	}
	var samples, hours int
	s.Read().QueryRow("SELECT count(*) FROM samples").Scan(&samples)
	s.Read().QueryRow("SELECT count(*) FROM sample_hours").Scan(&hours)
	if samples != 12 || hours != 23 {
		t.Fatalf("%d readings and %d hours are left", samples, hours)
	}
}

// A series goes once no reading of it is left, and one that is read again comes back; what one
// run says is held to a size.
func TestSeriesEnd(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id, _ := watched(t, s, "node-1")
	series := func() (n int) {
		s.Read().QueryRow("SELECT count(*) FROM sample_series").Scan(&n)
		return n
	}
	add := func(list []metrics.Reading) {
		write(t, s, func(tx *sql.Tx) error { return s.AddSamples(ctx, tx, id, "ssh", model.Now(), list) })
	}
	one := func(label string) metrics.Reading {
		return metrics.Reading{Series: metrics.Series{Metric: "disk.used", Label: label}, Value: 1}
	}
	add([]metrics.Reading{one("/"), one("/old"), one(strings.Repeat("x", maxLabel+1))})
	if n := series(); n != 2 {
		t.Fatalf("%d series", n)
	}
	// As if the second had last been read 200 days ago, and the server started since.
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE sample_series SET used_day = used_day - 200 WHERE label = '/old'")
		return err
	})
	if err := s.keepSeries(ctx); err != nil {
		t.Fatal(err)
	}
	now := model.Now()
	if err := s.PruneSamples(ctx, now-7*24*hourMS, now-180*24*hourMS, now-180*24*hourMS); err != nil {
		t.Fatal(err)
	}
	if n := series(); n != 1 {
		t.Fatalf("%d series are left", n)
	}
	add([]metrics.Reading{one("/old")})
	if n := series(); n != 2 {
		t.Fatalf("%d series after it was read again", n)
	}
	many := make([]metrics.Reading, maxReadings+500)
	for i := range many {
		many[i] = one(strconv.Itoa(i))
	}
	if n := len(sane(many)); n != maxReadings {
		t.Fatalf("%d readings of a run are kept", n)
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
	g, err := s.GetPlaceGraph(ctx, s.Read(), 0, 0, 0, now-4*hourMS, now-1, 300_000)
	if err != nil {
		t.Fatal(err)
	}
	if g.Count != 4 || *g.Watts[0] != 300 || g.Devices[0] != 2 || *g.Watts[3] != 100 || g.Devices[3] != 1 || *g.InletC[0] != 21 {
		t.Fatalf("%+v watts %v %v", g, *g.Watts[0], g.Devices)
	}
	// A rack with nothing in it has no power, and no zero either.
	g, err = s.GetPlaceGraph(ctx, s.Read(), 0, 99, 0, now-4*hourMS, now-1, 300_000)
	if err != nil || g.Watts[0] != nil {
		t.Fatalf("%v %v", g.Watts, err)
	}
}

// The racks over time: the hottest inlet of each, and the power of its devices added up; and the
// wall, which has every mounted device with what is known of it now.
func TestRacksOverTimeAndTheWall(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rackID := fixture(t, s)
	a, run := watched(t, s, "a")
	b, _ := watched(t, s, "b")
	away, _ := watched(t, s, "away")
	now := model.Now() / hourMS * hourMS
	write(t, s, func(tx *sql.Tx) error {
		for i, id := range []int64{a, b, away} {
			if id != away {
				if _, err := tx.Exec("UPDATE devices SET rack_id = ?, position_u = ? WHERE id = ?", rackID, 1+2*i, id); err != nil {
					return err
				}
			}
			for k := range model.Millis(3) {
				if err := s.AddSamples(ctx, tx, id, "bmc", now-(3-k)*hourMS, powered(float64(100*(i+1)), float64(20+i))); err != nil {
					return err
				}
			}
		}
		return nil
	})
	for measure, want := range map[string]float64{"inlet": 21, "power": 300} {
		g, err := s.GetRackGraph(ctx, s.Read(), measure, 0, now-3*hourMS, now-1)
		if err != nil {
			t.Fatal(err)
		}
		// The device in no rack adds a line to none.
		if g.Count != 3 || len(g.Racks) != 1 || g.Racks[0].RackID != rackID || *g.Racks[0].Values[0] != want || *g.Racks[0].Values[2] != want {
			t.Fatalf("%s: %+v", measure, g)
		}
		if g, err = s.GetRackGraph(ctx, s.Read(), measure, 999, now-3*hourMS, now-1); err != nil || len(g.Racks) != 0 {
			t.Fatalf("%s of another room: %+v %v", measure, g, err)
		}
	}

	run("redfish", "full", "ok", "", map[string]any{"bmc.power_state": "on", "bmc.power_watts": 321.0, "bmc.inlet_temp_c": 23.0})
	wall, err := s.GetWall(ctx, s.Read(), 0)
	if err != nil || len(wall) != 2 {
		t.Fatalf("%+v %v", wall, err)
	}
	if d := wall[0]; d.Name != "a" || d.PositionU != 1 || d.Health != "ok" || d.PowerState != "on" || d.Watts == nil || *d.Watts != 321 || d.InletC == nil || *d.InletC != 23 || d.Busy != nil {
		t.Fatalf("%+v", d)
	}
	if d := wall[1]; d.Name != "b" || d.Health != "unknown" || d.Watts != nil || d.PowerState != "" {
		t.Fatalf("%+v", d)
	}
	// A BMC that stopped answering says nothing of now.
	run("redfish", "status", "failed", "timeout", nil)
	if wall, err = s.GetWall(ctx, s.Read(), 0); err != nil || wall[0].Watts != nil || wall[0].InletC != nil || wall[0].PowerState != "" {
		t.Fatalf("%+v %v", wall, err)
	}
	if wall, err = s.GetWall(ctx, s.Read(), 999); err != nil || len(wall) != 0 {
		t.Fatalf("another room: %+v %v", wall, err)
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
	if n, err := s.Prune(ctx, Ends{ShortRuns: model.Now() + 1000}); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	runs, err := s.ListRuns(ctx, s.Read(), RunFilter{DeviceID: id})
	if err != nil || len(runs) != 3 || runs[0].Scope != "status" || *runs[0].Outcome != "ok" || *runs[1].Outcome != "failed" || runs[2].Scope != "full" {
		t.Fatalf("runs %+v, %v", runs, err)
	}
	last, err := s.ListRuns(ctx, s.Read(), RunFilter{DeviceID: id, Last: true})
	if err != nil || len(last) != 1 || last[0].ID != runs[0].ID {
		t.Fatalf("the last of each way: %+v, %v", last, err)
	}
}

// An issue says where its device is, down to the unit: whoever reads it goes there.
func TestIssueSaysWhere(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	id, run := watched(t, s, "node-1")
	run("redfish", "full", "ok", "", map[string]any{"bmc.inlet_temp_c": 60.0})
	where := func() *model.Issue {
		list, _, err := s.ListIssues(ctx, s.Read(), IssueFilter{State: "open", Limit: 10})
		if err != nil || len(list) != 1 {
			t.Fatalf("%d issues, %v", len(list), err)
		}
		return &list[0]
	}
	if i := where(); i.PositionU != nil || i.RackName != "" {
		t.Fatalf("it is in no rack: %+v", i)
	}
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE devices SET rack_id = ?, position_u = 7 WHERE id = ?`, rack, id)
		return err
	})
	if i := where(); i.PositionU == nil || *i.PositionU != 7 || i.RackName == "" {
		t.Fatalf("it is at U7: %+v", i)
	}
}

// The front page counts the racks whose devices draw more than the rack is allowed, as long as
// their BMCs answer.
func TestRacksOverBudget(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	id, run := watched(t, s, "node-1")
	over := func() int64 {
		o, err := s.GetOverview(ctx, s.Read())
		if err != nil {
			t.Fatal(err)
		}
		return o.OverBudget
	}
	write(t, s, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE racks SET power_budget_w = 1000 WHERE id = ?`, rack); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE devices SET rack_id = ?, position_u = 1 WHERE id = ?`, rack, id)
		return err
	})
	for _, c := range []struct {
		watts float64
		want  int64
	}{{1000, 0}, {1200, 1}} {
		run("redfish", "full", "ok", "", map[string]any{"bmc.power_watts": c.watts})
		if n := over(); n != c.want {
			t.Errorf("%v W of 1000: %d racks over, want %d", c.watts, n, c.want)
		}
	}
	run("redfish", "status", "failed", "timeout", nil)
	if n := over(); n != 0 {
		t.Errorf("%d racks over by a BMC that is silent", n)
	}
}

// SSH that failed once is a warning also when its BMC is read after it, and critical when it fails again.
func TestOneFailureIsNoOutage(t *testing.T) {
	s := open(t)
	id, run := watched(t, s, "node-1")
	level := func() string {
		t.Helper()
		out := ""
		for _, i := range get(t, s, id).Issues {
			if i.Code == "ssh" {
				out = i.Level
			}
		}
		return out
	}
	bmc := map[string]any{"bmc.power_state": "on"}
	run("ssh", "status", "ok", "", filled(10))
	run("ssh", "status", "failed", "unreachable", nil)
	if l := level(); l != "warning" {
		t.Fatalf("after one failure: %q", l)
	}
	run("redfish", "status", "ok", "", bmc)
	run("redfish", "status", "ok", "", bmc)
	if l := level(); l != "warning" {
		t.Fatalf("after one failure and two reads of its BMC: %q", l)
	}
	run("ssh", "status", "failed", "timeout", nil)
	if l := level(); l != "critical" {
		t.Fatalf("after two failures: %q", l)
	}
	run("redfish", "status", "ok", "", bmc)
	if l := level(); l != "critical" {
		t.Fatalf("after two failures and a read of its BMC: %q", l)
	}
	run("ssh", "status", "ok", "", filled(10))
	run("ssh", "status", "failed", "timeout", nil)
	if l := level(); l != "warning" {
		t.Fatalf("after an answer and one more failure: %q", l)
	}
}

// GPUs that the driver does not list are counted by the reads over SSH, and not by any read.
func TestGPUsGoneInTwoReads(t *testing.T) {
	s := open(t)
	id, run := watched(t, s, "gpu-1")
	card := map[string]any{"vendor_id": "10de", "class_id": "0302", "slot": "0000:1b:00.0"}
	run("ssh", "full", "ok", "", map[string]any{"gpu.count": 1, "pci.devices": []any{card}})
	level := func() string {
		t.Helper()
		for _, i := range get(t, s, id).Issues {
			if i.Code == "gpu_lost" {
				return i.Level
			}
		}
		return ""
	}
	run("redfish", "status", "ok", "", map[string]any{"bmc.power_state": "on"})
	run("ssh", "status", "failed", "auth", nil)
	if l := level(); l != "warning" {
		t.Fatalf("seen in one read: %q", l)
	}
	time.Sleep(2 * time.Millisecond)
	run("ssh", "status", "partial", "", map[string]any{"load.avg_1m": 1.0})
	if l := level(); l != "critical" {
		t.Fatalf("seen in two: %q", l)
	}
}

// What a read brings besides readings is told of it, as the pages that show many devices do not hurry for those: an issue
// that comes, goes, gets worse or better, or is no longer acknowledged for it, and a fact that is another.
func TestReadThatBringsMoreThanReadings(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id, _ := watched(t, s, "node-1")
	read := func(used int64, kernel string) bool {
		t.Helper()
		obs := &Observation{Facts: map[string]any{
			"os.kernel":           kernel,
			"storage.filesystems": []any{map[string]any{"mount": "/data", "fstype": "xfs", "used_bytes": used, "available_bytes": 100 - used}},
		}}
		write(t, s, func(tx *sql.Tx) error {
			run, err := s.StartRun(ctx, tx, id, "ssh", "status", nil)
			if err != nil {
				return err
			}
			return s.FinishRun(ctx, tx, run, id, "ssh", obs, "ok", "", "", 5)
		})
		return obs.News.Else
	}
	for _, c := range []struct {
		what   string
		used   int64
		kernel string
		ack    bool
		more   bool
	}{
		{"the first read", 50, "6.8", false, true},
		{"another load", 51, "6.8", false, false},
		{"another kernel", 51, "6.9", false, true},
		{"a disk that fills", 92, "6.9", false, true},
		{"a disk that is as full", 93, "6.9", false, false},
		{"one that is nearly out of room", 98, "6.9", false, true},
		{"one that is not any more", 91, "6.9", false, true},
		{"one that was acknowledged and is nearly out of room again", 98, "6.9", true, true},
		{"one with room again", 10, "6.9", false, true},
	} {
		if c.ack {
			write(t, s, func(tx *sql.Tx) error { return s.AckIssue(ctx, tx, get(t, s, id).Issues[0].ID, true, "ops", "") })
		}
		if got := read(c.used, c.kernel); got != c.more {
			t.Errorf("%s: more than readings %v, want %v", c.what, got, c.more)
		}
	}
}
