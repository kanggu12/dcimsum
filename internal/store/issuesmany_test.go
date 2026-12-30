package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
)

// sameFaults holds what is read of many devices at once against what is read of each alone, for all that there are, and gives
// what it read. Every test of the store ends with it, on whatever it left there.
func sameFaults(t *testing.T, s *Store) (all map[int64]*faults) {
	t.Helper()
	ctx := context.WithValue(Everything(context.Background()), asOfKey{}, model.Now())
	undo := errors.New("only looked at")
	err := s.Write(ctx, func(tx *sql.Tx) error {
		devs, err := ids(ctx, tx, "SELECT id FROM devices ORDER BY id")
		if err != nil || len(devs) == 0 {
			// A test that closed it, or took its tables away.
			return undo
		}
		all = map[int64]*faults{}
		for part := range slices.Chunk(devs, inOneGo) {
			// One of them is not there, as when it was deleted by the same write.
			some, err := faultsOfMany(ctx, tx, append(slices.Clone(part), 1<<40))
			if err != nil {
				t.Errorf("the faults of %d devices: %v", len(part), err)
				return undo
			}
			for id, f := range some {
				all[id] = f
			}
		}
		if len(all) != len(devs) {
			t.Errorf("%d devices read of %d", len(all), len(devs))
		}
		for _, id := range devs {
			alone, err := faultsOf(ctx, tx, id)
			if err != nil {
				t.Errorf("the faults of device %d: %v", id, err)
				return undo
			}
			for _, f := range []*faults{alone, all[id]} {
				slices.Sort(f.in.Wired)
			}
			if !reflect.DeepEqual(alone, all[id]) {
				t.Errorf("device %d alone\n%+v\nand among others\n%+v", id, alone, all[id])
			}
		}
		return undo
	})
	if err != nil && !errors.Is(err, undo) && !t.Failed() {
		t.Logf("not looked at: %v", err)
	}
	return all
}

// Each of the things that the faults of a device are found from is read of many devices as of one: here they all have some of
// each, no two of them the same.
func TestFaultsOfMany(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	now := int64(model.Now())
	write(t, s, func(tx *sql.Tx) error {
		for _, q := range []string{
			"INSERT INTO sites (id, name, created_at, updated_at) VALUES (1, 'Main', 1, 1)",
			"INSERT INTO rooms (id, site_id, name, width_mm, depth_mm, created_at, updated_at) VALUES (1, 1, 'Hall', 9000, 9000, 1, 1)",
			"INSERT INTO racks (id, room_id, name, x_mm, y_mm, created_at, updated_at) VALUES (1, 1, 'A01', 0, 0, 1, 1)",
			"INSERT INTO device_models (manufacturer, model, end_of_support, created_at, updated_at) VALUES ('Dell', 'R760', '2027-01-31', 1, 1)",
			"INSERT INTO clusters (id, name, kind, created_at, updated_at) VALUES (1, 'gpu', 'slurm', 1, 1)",
			"INSERT INTO clusters (id, name, kind, issues, created_at, updated_at) VALUES (2, 'quiet', 'slurm', 0, 1, 1)",
			// One that is owed for two devices, one for one of them, and one that was sent back.
			"INSERT INTO rmas (id, vendor, case_number, return_due, created_at, updated_at) VALUES (1, 'Example', 'C-1', '2027-01-05', 1, 1)",
			"INSERT INTO rmas (id, vendor, return_due, created_at, updated_at) VALUES (2, 'Example', '2027-02-05', 1, 1)",
			"INSERT INTO rmas (id, vendor, return_due, sent_on, created_at, updated_at) VALUES (3, 'Example', '2027-01-05', '2027-01-02', 1, 1)",
			"INSERT INTO place_limits (room_id, limits, created_at, updated_at) VALUES (1, '{\"disk_warning_percent\": 71, \"inlet_warning_c\": 24}', 1, 1)",
		} {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return fmt.Errorf("%s: %w", q, err)
			}
		}
		return nil
	})
	rack := int64(1)
	var devs []int64
	for i := range 4 {
		devs = append(devs, add(t, s, fmt.Sprintf("n%d", i), "server", func(in *model.DeviceInput) {
			in.HostIP, in.BMCAddress, in.BMCProtocol = ptr(fmt.Sprintf("192.0.2.%d", i+1)), ptr(fmt.Sprintf("192.0.2.%d", i+101)), "redfish"
			in.SNMPEnabled, in.RecordedManufacturer, in.RecordedModel = i != 1, "Dell", "R760"
			if i < 3 {
				in.RackID = &rack
			}
			if i == 1 {
				in.WarrantyEnds = ptr("2027-01-05")
			}
		}))
	}
	// The first is silent over SSH and read over SNMP alone, the second is silent once, and the third over both ways to its BMC.
	ran(t, s, devs[0], "ssh", "ok", &Observation{Facts: map[string]any{"memory.total_bytes": 64}})
	ran(t, s, devs[0], "ssh", "failed", nil)
	ran(t, s, devs[0], "ssh", "failed", nil)
	ran(t, s, devs[1], "ssh", "ok", &Observation{Facts: map[string]any{"os.hostname": "n1"}})
	ran(t, s, devs[1], "ssh", "failed", nil)
	ran(t, s, devs[2], "ssh", "ok", &Observation{Facts: map[string]any{"os.hostname": "n2"}})
	ran(t, s, devs[1], "redfish", "ok", &Observation{Facts: map[string]any{"bmc.power_state": "on"}})
	ran(t, s, devs[2], "ipmi", "failed", nil)
	ran(t, s, devs[2], "redfish", "failed", nil)
	ran(t, s, devs[0], "snmp", "ok", &Observation{Facts: map[string]any{"uptime.seconds": 5}})
	ran(t, s, devs[3], "snmp", "failed", nil)
	write(t, s, func(tx *sql.Tx) error {
		// First, as it has its two devices looked at again.
		_, err := s.CreateCable(ctx, tx, &model.CableInput{Kind: "copper", Status: "connected", A: model.CableEnd{DeviceID: devs[0], Port: "eth0"}, B: &model.CableEnd{DeviceID: devs[1], Port: "eth1"}})
		if err != nil {
			return err
		}
		for i, id := range devs {
			at := func(ago int) int64 { return now - int64(ago)*60_000 }
			for _, q := range []struct {
				of   []int
				sql  string
				args []any
			}{
				// Of a store of secrets that does not answer, which says nothing of the device.
				{[]int{1, 2}, "INSERT INTO runs (device_id, source, scope, started_at, finished_at, outcome, error_class) VALUES (?, 'ssh', 'full', ?, ?, 'failed', 'secret_store')", []any{id, now, now}},
				{[]int{0, 1}, "INSERT INTO place_limits (device_id, limits, created_at, updated_at) VALUES (?, ?, 1, 1)", []any{id, fmt.Sprintf(`{"disk_warning_percent": %d}`, 40+i)}},
				{[]int{0}, "INSERT INTO power_actions (device_id, action, state, created_at, sent_at) VALUES (?, 'restart', 'running', ?, ?)", []any{id, at(2), at(2)}},
				{[]int{1}, "INSERT INTO power_actions (device_id, action, state, created_at, sent_at, finished_at) VALUES (?, 'bmc_restart', 'sent', ?, ?, ?)", []any{id, at(3), at(3), at(2)}},
				{[]int{2}, "INSERT INTO power_actions (device_id, action, state, created_at, sent_at, finished_at) VALUES (?, 'on', 'sent', ?, ?, ?)", []any{id, at(300), at(300), at(299)}},
				{[]int{2}, "UPDATE device_now SET turned_off_at = ? WHERE device_id = ?", []any{at(1), id}},
				{[]int{0, 2}, "INSERT INTO device_events (device_id, source, ref, at, seen_at, kind, level, part, message, fault) VALUES (?, 'bmc', 'a', ?, ?, 'memory', 'critical', ?, 'one', 1)", []any{id, at(30), now, fmt.Sprintf("DIMM %d", i)}},
				{[]int{0, 1}, "INSERT INTO device_events (device_id, source, ref, at, seen_at, kind, level, part, message, fault) VALUES (?, 'os', 'b', ?, ?, 'disk', 'warning', ?, 'two', 1)", []any{id, at(30 - i), now, fmt.Sprintf("sd%d", i)}},
				{[]int{0, 1}, "INSERT INTO device_events (device_id, source, ref, at, seen_at, kind, level, message, fault) VALUES (?, 'os', 'c', ?, ?, 'disk', 'warning', 'long ago', 1)", []any{id, at(60 * 24 * 9), now}},
				{[]int{1}, "INSERT INTO device_events (device_id, source, ref, at, seen_at, kind, level, message) VALUES (?, 'os', 'd', ?, ?, 'disk', 'info', 'no fault')", []any{id, at(5), now}},
				{[]int{0, 1}, "INSERT INTO cluster_nodes (cluster_id, name, device_id, matched, state, since) VALUES (1, ?, ?, 'name', 'down', 5)", []any{fmt.Sprintf("n%d", i), id}},
				{[]int{2}, "INSERT INTO cluster_nodes (cluster_id, name, device_id, matched, state, since) VALUES (2, ?, ?, 'name', 'down', 5)", []any{fmt.Sprintf("n%d", i), id}},
				{[]int{0, 3}, "INSERT INTO issues (device_id, code, subject, level, value, unit, opened_at) VALUES (?, 'gpu_lost', ?, 'critical', ?, '', 1)", []any{id, fmt.Sprintf("GPU %d", i), i}},
				{[]int{1}, "INSERT INTO issues (device_id, code, subject, level, opened_at, closed_at) VALUES (?, 'gpu_lost', 'over', 'critical', 1, 2)", []any{id}},
				{[]int{2}, "INSERT INTO issues (device_id, code, subject, level, opened_at) VALUES (?, ?, 'of all of them', 'warning', 1)", []any{id, health.ApartCodes[0]}},
				{[]int{1, 3}, "INSERT INTO rma_items (rma_id, seq, device_id) VALUES (1, ?, ?)", []any{i, id}},
				{[]int{1}, "INSERT INTO rma_items (rma_id, seq, device_id) VALUES (2, 0, ?)", []any{id}},
				{[]int{0}, "INSERT INTO rma_items (rma_id, seq, device_id) VALUES (3, 0, ?)", []any{id}},
			} {
				if !slices.Contains(q.of, i) {
					continue
				}
				if _, err := tx.ExecContext(ctx, q.sql, q.args...); err != nil {
					return fmt.Errorf("%s: %w", q.sql, err)
				}
			}
		}
		return nil
	})
	all := sameFaults(t, s)
	if len(all) != len(devs) {
		t.Fatalf("%d of %d devices were looked at", len(all), len(devs))
	}
	// What there is of each kind was there to be told apart.
	of := func(i int) health.Input { return all[devs[i]].in }
	for what, ok := range map[string]bool{
		"runs that got no answer": of(0).Silent[health.NoSSH] && !of(1).Silent[health.NoSSH] && of(2).Silent[health.NoBMC],
		"the last runs":           of(0).SSH == nil && of(1).SSH.Outcome == "failed" && of(1).SSH.Class == "timeout" && of(2).SSH.Outcome == "ok" && of(1).BMC.Outcome == "ok" && of(1).SNMP == nil && of(3).BMC == nil && of(3).SNMP != nil,
		"answers over SNMP":       of(0).SNMPAnswered && !of(3).SNMPAnswered,
		"limits":                  of(0).Limits != of(1).Limits && of(1).Limits != of(2).Limits && of(2).Limits != of(3).Limits,
		"orders":                  of(0).Starting && !of(2).Starting && of(1).BMCRestarting && !of(0).BMCRestarting && of(2).TurnedOff,
		"lives":                   of(1).Life.WarrantyEnds != "" && of(0).Life.WarrantyEnds == "" && of(0).Life.SupportEnds != "" && of(0).Life.Today != "",
		"returns":                 len(of(0).Life.Returns) == 0 && len(of(1).Life.Returns) == 2 && len(of(3).Life.Returns) == 1,
		"facts":                   len(of(0).Facts) == 1 && len(of(1).Facts) == 1 && len(of(3).Facts) == 0,
		"cables":                  slices.Equal(of(0).Wired, []string{"eth0"}) && slices.Equal(of(1).Wired, []string{"eth1"}),
		"clusters":                len(of(0).Nodes) == 1 && len(of(1).Nodes) == 1 && len(of(2).Nodes) == 0,
		"logs":                    len(of(0).Log) == 2 && len(of(1).Log) == 1 && len(of(3).Log) == 0,
		"open faults":             len(of(0).Open) > 0 && len(of(3).Open) > 0,
		"GPUs that are gone":      of(0).GPUsGone && !of(3).GPUsGone,
	} {
		if !ok {
			t.Errorf("%s are not told apart", what)
		}
	}
}
