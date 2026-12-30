package store

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store/dialect"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// What becomes of a database that an earlier release made.

// first is a database at the schema of the first release, with nothing after it.
func first(t *testing.T) (*Store, []migration) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "dcimsum.db")
	if !storetest.Server() {
		// An empty file is a database at schema 0.
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := OpenAsIs(ctx, storetest.Where(t, path))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ms, err := loadMigrations(s.folder())
	if err != nil {
		t.Fatal(err)
	}
	if storetest.Server() {
		err = s.migrateServer(ctx, ms[:1])
	} else {
		err = s.migrateWith(ctx, ms[:1])
	}
	if err != nil {
		t.Fatal(err)
	}
	return s, ms
}

// everything is the rows of each table as text, by column, in an order of their own.
func everything(t *testing.T, s *Store, tables map[string][]schemaColumn) map[string][]map[string]string {
	t.Helper()
	out := map[string][]map[string]string{}
	for table, columns := range tables {
		// By name: one added since is not asked for, and PostgreSQL does not answer a SELECT * that
		// it kept from before a column came.
		names := make([]string, len(columns))
		for i, c := range columns {
			names[i] = c.name
		}
		rows, err := s.Read().QueryContext(context.Background(), "SELECT "+strings.Join(names, ", ")+" FROM "+table)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			values, into := make([]any, len(names)), make([]any, len(names))
			for i := range values {
				into[i] = &values[i]
			}
			if err := rows.Scan(into...); err != nil {
				t.Fatal(err)
			}
			row := map[string]string{}
			for i, name := range names {
				v := values[i]
				if b, ok := v.([]byte); ok {
					v = hex.EncodeToString(b)
				}
				row[name] = fmt.Sprint(v)
			}
			out[table] = append(out[table], row)
		}
		if err := closeRows(rows); err != nil {
			t.Fatal(err)
		}
		slices.SortFunc(out[table], func(a, b map[string]string) int { return strings.Compare(fmt.Sprint(a), fmt.Sprint(b)) })
	}
	return out
}

// A database of the first release comes up to date with every row it had, and what is new in it is
// empty.
func TestUpgradeKeepsEverything(t *testing.T) {
	ctx := context.Background()
	s, _ := first(t)
	// The id of the newest fault, which is pruned before the upgrade.
	var pruned int64
	// Written as the first release wrote them, by the columns there were.
	write(t, s, func(tx *sql.Tx) error {
		for _, st := range []string{
			"INSERT INTO sites (id, name, description, created_at, updated_at) VALUES (1, 'Main', 'the first', 1, 2)",
			"INSERT INTO rooms (id, site_id, name, width_mm, depth_mm, tile_mm, created_at, updated_at) VALUES (3, 1, 'Hall A', 12000, 9000, 600, 1, 2)",
			"INSERT INTO racks (id, room_id, name, x_mm, y_mm, height_u, power_budget_w, tags, created_at, updated_at) VALUES (5, 3, 'A01', 600, 1200, 47, 12000, '[\"gpu\"]', 1, 2)",
			"INSERT INTO racks (id, room_id, name, x_mm, y_mm, created_at, updated_at) VALUES (6, 3, 'A02', 1200, 1200, 1, 2)",
			"INSERT INTO device_roles (id, name, color, created_at, updated_at) VALUES (2, 'GPU node', '#32a0c5', 1, 2)",
			"INSERT INTO devices (id, name, kind, role_id, rack_id, position_u, height_u, host_ip, recorded_model, tags, created_at, updated_at) VALUES (9, 'gpu-01', 'server', 2, 5, 1, 8, '192.0.2.9', 'XE9680', '[]', 1, 2)",
			"INSERT INTO devices (id, name, kind, rack_id, height_u, created_at, updated_at) VALUES (10, 'pdu-a', 'pdu', 5, 0, 1, 2)",
			// One deleted from the top of the list, whose id is not given again, and a row of another
			// table that points at a device.
			"INSERT INTO devices (id, name, kind, created_at, updated_at) VALUES (11, 'gone', 'other', 1, 2)",
			"DELETE FROM devices WHERE id = 11",
			`INSERT INTO facts (device_id, key, value, source, run_id, observed_at, changed_at) VALUES (9, 'system.serial', '"S1"', 'ssh', 1, 1, 1)`,
		} {
			if _, err := tx.ExecContext(ctx, st); err != nil {
				return fmt.Errorf("%s: %w", st, err)
			}
		}
		// Faults numbered by the database itself, as collection opens them, and the newest of them
		// pruned (observe.go prunes closed ones past the retention, and a device takes its own with
		// it): its id is in messages and webhooks sent already, and is not given again.
		for _, code := range []string{"ssh", "bmc", "snmp"} {
			if _, err := tx.ExecContext(ctx, "INSERT INTO issues (device_id, code, level, opened_at, closed_at) VALUES (10, ?, 'warning', 1, 2)", code); err != nil {
				return err
			}
		}
		// Asked first and deleted after: MySQL does not delete from a table that its own WHERE reads.
		if err := tx.QueryRowContext(ctx, "SELECT max(id) FROM issues").Scan(&pruned); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM issues WHERE id = ?", pruned); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO room_pictures (id, type, w_px, h_px, hash, x_mm, y_mm, width_mm, created_at, updated_at, data) VALUES (3, 'image/png', 2, 1, 'abc', 0, 0, 5000, 1, 2, ?)", []byte("\x89PNG\r\n\x1a\n\x00\xff"))
		return err
	})
	had := schemaOf(t, s)
	before := everything(t, s, had)
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	after := everything(t, s, had)
	// The number of the schema is a row of meta on a server, and is another one now.
	delete(before, "meta")
	delete(after, "meta")
	if !reflect.DeepEqual(before, after) {
		t.Errorf("was\n%v\nand is\n%v", before, after)
	}
	if len(before["devices"]) != 2 || len(before["room_pictures"]) != 1 || len(before["issues"]) != 2 {
		t.Fatalf("the rows were not read: %v", before)
	}
	// The faults table took faults of racks in 0007, which SQLite has by making the table again, and
	// the servers by changing it in place: in every database the next fault goes on from the pruned one.
	var next int64
	write(t, s, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO issues (device_id, code, level, opened_at) VALUES (10, 'ssh', 'warning', 5)"); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, "SELECT max(id) FROM issues").Scan(&next)
	})
	if next <= pruned {
		t.Errorf("the first fault after the upgrade has id %d, which a pruned one had (%d)", next, pruned)
	}
	// And is worked with as it was.
	rack, err := s.GetRack(ctx, s.Read(), 5)
	if err != nil || rack.Devices != 2 || rack.MaxWeightKG != nil || rack.WeightKG != nil || rack.Unweighed != 2 {
		t.Errorf("%+v, %v", rack, err)
	}
	// What came with the new one works for what was there before.
	write(t, s, func(tx *sql.Tx) error {
		_, err := s.CreatePhoto(ctx, tx, &NewPhoto{RackID: &rack.ID, Data: onePNG})
		return err
	})
	// The devices table took the two kinds of 0005, which SQLite has by making the table again: it
	// keeps the check of the others, the next id and what points at a device.
	write(t, s, func(tx *sql.Tx) error {
		for _, kind := range []string{"ups", "cooling"} {
			if _, err := tx.ExecContext(ctx, "INSERT INTO devices (name, kind, created_at, updated_at) VALUES (?, ?, 1, 2)", "new-"+kind, kind); err != nil {
				return fmt.Errorf("%s: %w", kind, err)
			}
		}
		return nil
	})
	var bad error
	_ = s.Write(ctx, func(tx *sql.Tx) error {
		_, bad = tx.ExecContext(ctx, "INSERT INTO devices (name, kind, created_at, updated_at) VALUES ('odd', 'toaster', 1, 2)")
		return bad
	})
	if bad == nil {
		t.Error("a kind that is none was taken")
	}
	// PostgreSQL's sequence is not moved by rows written with ids of their own, as above, and its
	// table is changed in place: there the next id says nothing of the change.
	var least int64
	if err := s.Read().QueryRowContext(ctx, "SELECT min(id) FROM devices WHERE name LIKE 'new-%'").Scan(&least); err != nil || s.kind != Postgres && least <= 11 {
		t.Errorf("the first new device has id %d, %v", least, err)
	}
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM devices WHERE id = 9")
		return err
	})
	var facts int
	if err := s.Read().QueryRowContext(ctx, "SELECT count(*) FROM facts").Scan(&facts); err != nil || facts != 0 {
		t.Errorf("%d facts of a deleted device, %v", facts, err)
	}
}

// MySQL keeps each statement of a migration as it comes. One that was cut off after the last of them,
// before its number was noted, is run again from the first, and passes over all that is there.
func TestUpgradeAfterACut(t *testing.T) {
	ctx := context.Background()
	if !storetest.Server() {
		t.Skip("a file is changed in one transaction")
	}
	s, ms := first(t)
	if s.kind == Postgres {
		t.Skip("PostgreSQL changes the tables in one transaction")
	}
	for _, m := range ms[1:] {
		for _, st := range s.statements(m) {
			if _, err := s.w.ExecContext(ctx, dialect.Own+st); err != nil {
				t.Fatalf("%s: %v", m.name, err)
			}
		}
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := s.SchemaVersion(ctx); err != nil || n != ms[len(ms)-1].n {
		t.Errorf("at schema %d, %v", n, err)
	}
}

// The table and column of a statement that adds one, which is how it is known whether it was run.
func TestAddedColumn(t *testing.T) {
	for st, want := range map[string][2]string{
		"ALTER TABLE devices ADD COLUMN weight_kg DOUBLE CHECK (weight_kg > 0)": {"devices", "weight_kg"},
		"CREATE TABLE IF NOT EXISTS photos (\n  id BIGINT\n)":                   {},
		"ALTER TABLE devices DROP COLUMN bay":                                   {},
	} {
		if table, column := added(st); table != want[0] || column != want[1] {
			t.Errorf("%s: %q %q", st, table, column)
		}
	}
}

// A channel tells of the same after an upgrade: the kinds of issue that are new since are left out of one that told of
// every kind, where someone can take them in, and what it was told of is not told again.
func TestUpgradeKeepsWhatChannelsTell(t *testing.T) {
	s, ms := first(t)
	ctx := context.Background()
	to := func(n int) {
		t.Helper()
		var err error
		if storetest.Server() {
			err = s.migrateServer(ctx, ms[:n])
		} else {
			err = s.migrateWith(ctx, ms[:n])
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	to(10)
	write(t, s, func(tx *sql.Tx) error {
		for _, q := range []string{
			"INSERT INTO devices (name, kind, created_at, updated_at) VALUES ('cn1', 'server', 1, 1), ('cn2', 'server', 1, 1)",
			"INSERT INTO alert_channels (name, kind, created_at, updated_at) VALUES ('all', 'slack', 1, 1)",
			"INSERT INTO alert_channels (name, kind, level, codes, after_minutes, created_at, updated_at) VALUES ('some', 'webhook', 'critical', '[\"drive\",\"ssh\"]', 5, 1, 1)",
			"INSERT INTO alert_channels (name, kind, codes, created_at, updated_at) VALUES ('sensors', 'webhook', '[\"sensor\"]', 1, 1)",
			"INSERT INTO issues (device_id, code, level, opened_at) VALUES (1, 'drive', 'critical', 1), (2, 'psu', 'warning', 1)",
			"INSERT INTO alert_told (channel_id, issue_id, level, told) VALUES (1, 1, 'critical', 1)",
			"INSERT INTO alert_sends (channel_id, kind, key, title, content, state, next_at, created_at) VALUES (1, 'issues', 'k', 't', '{}', 'waiting', 1, 1)",
		} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return nil
	})
	to(len(ms))
	now := model.Now()
	wants(t, tell(t, s, 1, now), "+cn2 psu warning")
	wants(t, tell(t, s, 2, now), "+cn1 drive critical")
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO issues (code, level, opened_at) VALUES ('backup.failed', 'critical', 1)")
		return err
	})
	wants(t, tell(t, s, 1, now))
	wants(t, tell(t, s, 2, now))
	c, err := s.GetAlertChannel(ctx, s.Read(), 1)
	if err != nil || c.RepeatHours != 0 || c.TellAcked || c.AliveMinutes != 0 || c.PassTo != nil || c.PassedOnly || len(c.Hours.Days) != 0 || c.Waiting != 2 {
		t.Fatalf("%+v %v", c, err)
	}
	// It has nothing of what came for tickets, what waited for it still does, and the table takes the kinds of 0019
	// and none besides.
	if c.Server != "" || c.Account != "" || c.Target != "" || c.Ticket.Project != "" || c.ReadAt != nil {
		t.Errorf("%+v", c)
	}
	waiting, err := s.WaitingOf(ctx, s.Read(), 1)
	if err != nil || len(waiting) == 0 || waiting[0].Key != "k" || waiting[0].TicketID != nil || waiting[0].Step != 0 {
		t.Errorf("%+v %v", waiting, err)
	}
	for kind, taken := range map[string]bool{"jira": true, "ntfy": true, "carrier-pigeon": false} {
		err := s.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec("INSERT INTO alert_channels (name, kind, created_at, updated_at) VALUES (?, ?, 1, 1)", kind, kind)
			return err
		})
		if (err == nil) != taken {
			t.Errorf("a channel to %s: %v", kind, err)
		}
	}
	// Every kind that came with this release is left out, and none that there was: a phase that carries too much
	// and smoke at a PDU's probe were told of as sensors before they had kinds of their own. What came later and
	// says that the hardware is broken is not left out: who wants to hear of everything wants to hear of that.
	broken := []string{"bmc.log", "kernel.hardware", "dimm", "gpu_fault", "bmc.other_machine", "filesystem.hung", "tool.stuck", "pci_link",
		// It stands for all the devices behind a gateway, which were told of as ssh, bmc and snmp each.
		"gateway.offline",
		// Somebody else may have the token of a gateway, and with it secrets of the devices.
		"gateway.elsewhere",
		// There is one only for a model that somebody asked to be told of.
		"life.firmware"}
	fresh := []string{}
	for _, code := range health.Kinds() {
		if slices.Contains(broken, code) {
			continue
		}
		if !slices.Contains([]string{"ssh", "bmc", "snmp", "leak.detected", "power.battery_low", "power_off", "power.on_battery", "cluster_node", "cluster_alert", "cooling.alarm", "drive", "array", "raid_controller", "psu", "gpu_lost", "gpu_ecc", "sensor",
			"snmp.bank_over", "snmp.smoke", "bmc_health", "inlet", "gpu_temp", "power.failover_over", "filesystem", "memory", "link", "ib_port", "gpu_link", "power.single_source", "service", "certificate", "clock", "life.warranty_ending", "life.end_of_support", "check.overdue"}, code) {
			fresh = append(fresh, code)
		}
	}
	left := slices.Clone(c.Except.Codes)
	slices.Sort(fresh)
	slices.Sort(left)
	if !slices.Equal(fresh, left) {
		t.Errorf("left out %q, want %q", left, fresh)
	}
	if c, err := s.GetAlertChannel(ctx, s.Read(), 3); err != nil || !slices.Equal(c.Codes, []string{"sensor", "snmp.bank_over", "snmp.smoke"}) {
		t.Errorf("a channel of sensors tells of %q, %v", c.Codes, err)
	}
	// A channel of some kinds tells of those, and has nothing to leave out.
	if c, err := s.GetAlertChannel(ctx, s.Read(), 2); err != nil || len(c.Except.Codes) != 0 {
		t.Errorf("a channel of some kinds leaves out %+v, %v", c, err)
	}
	// Taken in, they are told of.
	in := c.AlertChannelFields
	in.Except.Codes = nil
	write(t, s, func(tx *sql.Tx) error { return s.UpdateAlertChannel(ctx, tx, 1, c.Version, &in, false) })
	wants(t, tell(t, s, 1, now), "+ backup.failed critical")
}
