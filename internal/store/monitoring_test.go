package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// TestSystemsAndBMCs: each of the two lists has what its own side knows, and nothing of a machine that does not answer
// that side but that it does not.
func TestSystemsAndBMCs(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	a, readA := watched(t, s, "n1")
	_, readB := watched(t, s, "n2")
	sensor := func(name, kind string, v, warning, critical any) map[string]any {
		return map[string]any{"name": name, "kind": kind, "value": v, "status": "ok", "upper_warning": warning, "upper_critical": critical}
	}
	port := func(name string, rx float64) map[string]any {
		return map[string]any{"name": name, "rx_bytes_per_sec": rx, "tx_bytes_per_sec": rx / 2}
	}
	readA("ssh", "status", "ok", "", map[string]any{"cpu.busy_percent": 40.0, "pressure.memory_percent": 12.5, "uptime.seconds": int64(3600),
		"net.traffic": []any{port("eno1", 1000), port("eno2", 500), port("bond0", 1500), port("eno1.200", 700)}})
	readA("redfish", "full", "ok", "", map[string]any{"bmc.power_state": "on", "bmc.health": "warning", "bmc.power_watts": 410.0, "bmc.inlet_temp_c": 24.0, "bmc.firmware": "2.10", "bmc.system.model": "R1",
		"bmc.sensors": []map[string]any{sensor("CPU1 Temp", "temperature", 82.0, 85.0, 95.0), sensor("Inlet", "temperature", 24.0, 38.0, nil), sensor("DIMM", "temperature", 40.0, nil, nil), sensor("FAN1", "fan", 5400.0, nil, nil), sensor("FAN2", "fan", 0.0, nil, nil)},
		"bmc.psus":    []map[string]any{{"name": "PSU1", "state": "ok", "capacity_watts": 800.0}, {"name": "PSU2", "state": "critical", "capacity_watts": 800.0}, {"name": "PSU3", "state": "absent"}}})
	readB("ssh", "status", "failed", "unreachable", nil)
	readB("redfish", "status", "ok", "", map[string]any{"bmc.power_state": "off", "bmc.sensors": []any{sensor("Inlet", "temperature", 22.0, 38.0, nil)}})

	systems, err := s.Systems(ctx, s.Read(), 0)
	if err != nil || len(systems) != 2 {
		t.Fatalf("%+v %v", systems, err)
	}
	if x := systems[0]; !x.Answers || *x.CPU != 40 || *x.StallMemory != 12.5 || x.StallCPU != nil || *x.Rx != 1500 || *x.Tx != 750 || x.BootedAt == nil {
		t.Errorf("n1: %+v, in %v", x, *x.Rx)
	}
	if x := systems[1]; x.Answers || x.CPU != nil {
		t.Errorf("n2 does not answer: %+v", x)
	}
	bmcs, err := s.BMCs(ctx, s.Read(), 0)
	if err != nil || len(bmcs) != 2 {
		t.Fatalf("%+v %v", bmcs, err)
	}
	// The processor has 13 degrees to its limit and the air 14.
	if x := bmcs[0]; !x.Answers || x.Power != "on" || x.Health != "warning" || *x.Watts != 410 || x.PSUs != 2 || x.PSUsOK != 1 || *x.SupplyW != 1600 || x.Fans != 2 || x.FansOK != 1 ||
		x.Sensor != "CPU1 Temp" || *x.MarginC != 13 || *x.SensorC != 82 || x.Firmware != "2.10" || x.Model != "R1" {
		t.Errorf("n1: %+v", x)
	}
	if x := bmcs[1]; !x.Answers || x.Power != "off" || x.MarginC != nil || x.Fans != 0 {
		t.Errorf("n2 is off: %+v", x)
	}
	// Its BMC goes silent: what it is stays, how it is does not.
	readA("redfish", "status", "failed", "unreachable", nil)
	if bmcs, _ = s.BMCs(ctx, s.Read(), 0); bmcs[0].Answers || bmcs[0].Watts != nil || bmcs[0].PSUs != 0 || bmcs[0].Firmware != "2.10" {
		t.Errorf("a silent BMC: %+v", bmcs[0])
	}
	_ = a
}

// TestLastReads: a device counts in the step in which it was read last, by whichever way, and one that did not answer or
// was read before in none.
func TestLastReads(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	a, readA := watched(t, s, "n1")
	b, readB := watched(t, s, "n2")
	_, readC := watched(t, s, "n3")
	readA("ssh", "status", "ok", "", map[string]any{"cpu.busy_percent": 40.0})
	readA("redfish", "status", "ok", "", map[string]any{"bmc.power_state": "on"})
	readB("ssh", "status", "ok", "", map[string]any{"cpu.busy_percent": 10.0})
	readC("ssh", "status", "failed", "unreachable", nil)
	now := model.Now()
	set := func(id int64, column string, ago model.Millis) {
		write(t, s, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, "UPDATE device_now SET "+column+" = ? WHERE device_id = ?", now-ago, id)
			return err
		})
	}
	set(a, "ssh_seen_at", 50_000)
	set(a, "bmc_seen_at", 1_000)
	set(b, "ssh_seen_at", 6_000)
	r, err := s.LastReads(ctx, s.Read(), now)
	if err != nil {
		t.Fatal(err)
	}
	if r.Devices != 2 || len(r.Counts) != 24 || r.Counts[23] != 1 || r.Counts[21] != 1 || r.Counts[4] != 0 {
		t.Errorf("%+v", r)
	}
	if len(r.Last) != 2 || r.Last[0].Name != "n1" || r.Last[0].At != now-1_000 || r.Last[1].ID != b {
		t.Errorf("the last: %+v", r.Last)
	}
	set(b, "ssh_seen_at", 60_000)
	if r, err = s.LastReads(ctx, s.Read(), now); err != nil || r.Devices != 1 {
		t.Errorf("a minute ago: %+v %v", r, err)
	}
}

// TestRackActivity: a switch's ports in the order of their names with those that have a link, and no traffic twice, as that
// of a bond over its ports. One that does not answer is not in it.
func TestRackActivity(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	sw, readSwitch := watched(t, s, "sw1")
	_, readDown := watched(t, s, "n1")
	bonded, readBonded := watched(t, s, "n2")
	var rack int64
	write(t, s, func(tx *sql.Tx) (err error) {
		site, err := s.CreateSite(ctx, tx, &model.SiteInput{Name: "S"})
		if err != nil {
			return err
		}
		room, err := s.CreateRoom(ctx, tx, &model.RoomInput{SiteID: site, Name: "R", WidthMM: 6000, DepthMM: 6000, TileMM: 600})
		if err != nil {
			return err
		}
		if rack, err = s.CreateRack(ctx, tx, &model.RackInput{RoomID: room, Name: "A1", WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active", Tags: model.Tags{}}); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE devices SET rack_id = ?, kind = CASE WHEN id = ? THEN 'switch' ELSE kind END", rack, sw)
		return err
	})
	port := func(name, kind, state string) any { return map[string]any{"name": name, "kind": kind, "state": state} }
	flow := func(name string, v float64) any {
		return map[string]any{"name": name, "rx_bytes_per_sec": v, "tx_bytes_per_sec": v}
	}
	readSwitch("ssh", "full", "ok", "", map[string]any{
		"switch.ports":   []any{map[string]any{"port": "Ethernet10"}, map[string]any{"port": "Ethernet2"}, map[string]any{"port": "Ethernet1"}},
		"net.interfaces": []any{port("Ethernet1", "", "up"), port("Ethernet2", "", "down"), port("Ethernet10", "", "up"), port("bond0", "bond", "up")},
		"net.traffic":    []any{flow("Ethernet1", 100), flow("Ethernet10", 50), flow("bond0", 150)},
	})
	readDown("ssh", "full", "failed", "unreachable", nil)
	// A server's kinds of ports are not known before the first full read of it: then it goes by their names.
	flows := []any{flow("eno1", 20), flow("eno2", 10), flow("bond0", 30), flow("bond0.120", 30)}
	readBonded("ssh", "status", "ok", "", map[string]any{"net.traffic": flows})
	got, err := s.RackActivity(ctx, s.Read(), rack)
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	if a := got[0]; a.DeviceID != sw || a.Links != "101" || a.Traffic == nil || *a.Traffic != 300 {
		t.Errorf("%+v", a)
	}
	if a := got[1]; a.DeviceID != bonded || a.Traffic == nil || *a.Traffic != 60 {
		t.Errorf("%+v", a)
	}
	// And by their kinds after that, as a bond may be called anything.
	flows = append(flows, flow("storage", 30))
	readBonded("ssh", "full", "ok", "", map[string]any{"net.traffic": flows, "net.interfaces": []any{port("eno1", "", "up"), port("eno2", "", "up"),
		port("bond0", "bond", "up"), port("bond0.120", "vlan", "up"), port("storage", "bond", "up")}})
	if got, err = s.RackActivity(ctx, s.Read(), rack); err != nil || len(got) != 2 || *got[1].Traffic != 60 {
		t.Errorf("%+v %v", got, err)
	}
}

// TestEventsGraph counts what logs tell by the step, and only of what is asked for.
func TestEventsGraph(t *testing.T) {
	s := open(t)
	id, _ := watched(t, s, "n1")
	now := model.Now()
	write(t, s, func(tx *sql.Tx) error {
		for i, e := range []struct {
			source, level string
			ago           int64
		}{{"bmc", "critical", 1}, {"bmc", "critical", 2}, {"bmc", "info", 2}, {"os", "warning", 3}, {"bmc", "critical", 100}} {
			if _, err := tx.Exec("INSERT INTO device_events (device_id, source, ref, at, seen_at, kind, level, message) VALUES (?, ?, ?, ?, ?, 'power', ?, '')", id, e.source, fmt.Sprint(i), int64(now)-e.ago*hourMS, now, e.level); err != nil {
				return err
			}
		}
		return nil
	})
	total := func(list []int) (n int) {
		for _, v := range list {
			n += v
		}
		return n
	}
	g, err := s.GetEventsGraph(context.Background(), s.Read(), EventFilter{Source: "bmc"}, now-24*hourMS, now)
	if err != nil || total(g.Critical) != 2 || total(g.Info) != 1 || total(g.Warning) != 0 || len(g.Critical) != g.Count {
		t.Fatalf("%+v %v", g, err)
	}
	if got := happened(t, s, EventFilter{Source: "os"}); !strings.HasPrefix(got, "os warning power") {
		t.Errorf("%s", got)
	}
}
