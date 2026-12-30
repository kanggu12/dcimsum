package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Records and collected facts are compared across devices: one recorded twice, a cloned name, and
// the one of a group that was left behind in an upgrade.
func TestFleetComparisons(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	_, _, rack := fixture(t, s)
	write(t, s, func(tx *sql.Tx) error {
		role, err := s.CreateRole(ctx, tx, &model.DeviceRoleInput{Name: "Compute", Color: "gray"})
		if err != nil {
			return err
		}
		add := func(name string, facts map[string]any, change func(d *model.DeviceInput)) error {
			d := device(name)
			d.RoleID, d.RecordedModel = &role, "EX-1"
			if change != nil {
				change(&d)
			}
			id, err := s.CreateDevice(ctx, tx, &d, false)
			if err != nil {
				return err
			}
			for k, v := range facts {
				b, err := json.Marshal(v)
				if err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, "INSERT INTO facts (device_id, key, value, source, run_id, observed_at, changed_at) VALUES (?, ?, ?, 'ssh', 1, 1, 1)", id, k, string(b)); err != nil {
					return err
				}
			}
			// As a collection leaves them.
			return keepFirmware(ctx, tx, id)
		}
		for i := 1; i <= 4; i++ {
			facts := map[string]any{"kernel.release": "6.8.0-50", "memory.total_bytes": 540e9 + float64(i), "system.serial": fmt.Sprint("S", i), "os.hostname": fmt.Sprint("n", i)}
			var change func(d *model.DeviceInput)
			switch i {
			case 2:
				// No model on record: it goes by what it says.
				facts["system.product"] = "EX-1"
				change = func(d *model.DeviceInput) { d.RecordedModel = "" }
			case 3:
				facts["bios.version"] = "1.2"
			case 4:
				facts["kernel.release"], facts["memory.total_bytes"], facts["bmc.bios.version"], facts["os.hostname"] = "5.15.0-1", 506e9, "1.1", "n1"
				change = func(d *model.DeviceInput) { d.RackID, d.PositionU = &rack, ptr(int64(7)) }
			}
			if err := add(fmt.Sprint("node", i), facts, change); err != nil {
				return err
			}
		}
		// Of no role: not in their group.
		return add("other", map[string]any{"kernel.release": "4.18"}, func(d *model.DeviceInput) { d.RoleID, d.RecordedSerial = nil, "s-3" })
	})

	dup, err := s.Duplicates(ctx, s.Read())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range dup {
		line := d.Kind + " " + d.Value + ":"
		for _, x := range d.Devices {
			line += " " + x.Name + "(" + strings.Join(x.From, "+") + ")"
		}
		got = append(got, line)
	}
	if s := strings.Join(got, "; "); s != "serial S3: node3(ssh) other(record); hostname n1: node1(ssh) node4(ssh)" {
		t.Errorf("duplicates: %s", s)
	}

	odd, err := s.Outliers(ctx, s.Read())
	if err != nil {
		t.Fatal(err)
	}
	got = nil
	for _, o := range odd {
		got = append(got, fmt.Sprintf("%s/%s %s %s: %v, not %v (%d of %d)", o.Role, o.Model, o.Device.Name, o.Key, o.Value, o.Usual, o.Same, o.Of))
	}
	want := "Compute/EX-1 node4 kernel.release: 5.15.0-1, not 6.8.0-50 (3 of 4); Compute/EX-1 node4 memory.total_bytes: 5.06e+11, not 5.40000000001e+11 (3 of 4)"
	if s := strings.Join(got, "; "); s != want {
		t.Errorf("outliers:\n got %s\nwant %s", s, want)
	}
	if len(odd) > 0 && (odd[0].Device.RackName == "" || odd[0].Device.Position == nil) {
		t.Errorf("no place: %+v", odd[0].Device)
	}
}
