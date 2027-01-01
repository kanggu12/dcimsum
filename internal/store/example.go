package store

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The record of what the example installation created, so that it can be taken out again by
// id: deleting by name would take a thing someone made later under the same name.

// ExampleItem is one thing the example created, and its version when the example was loaded
// (0 for a record from before versions were kept).
type ExampleItem struct {
	Entity  string
	ID      int64
	Version int64
}

// exampleTables are the tables of the things an example creates, by the name an import gives
// each kind. A kind the example records and this has no table for keeps the version 0, which the
// removal reads as never changed: a spare part someone took out would go with the example.
var exampleTables = map[string]string{
	"site": "sites", "room": "rooms", "room_object": "room_objects", "role": "device_roles", "team": "teams",
	"rack": "racks", "credential": "credentials", "access_path": "access_paths", "gateway": "gateways",
	"credential_rule": "credential_rules", "device": "devices", "cable": "cables",
	"prefix": "prefixes", "reservation": "ip_reservations", "cluster": "clusters", "alert_channel": "alert_channels", "work_order": "work_orders",
	"power_source": "power_sources", "power_panel": "power_panels", "power_circuit": "power_circuits",
	// The models' days and the spare parts, so that one someone changed stays and is named.
	"device_model": "device_models", "spare": "spares",
	// The firmware it wants on one of its models.
	"firmware_want": "firmware_wants",
	// The units it reserved.
	"rack_reservation": "rack_reservations",
	// The checks of racks it made up, which go with their racks.
	"rack_check": "rack_checks",
	// The fields that its devices and racks have values in, after which nothing of them is left.
	"custom_field": "custom_fields",
	// The parts that go back to their makers, and the devices that leave.
	"rma": "rmas", "disposal": "disposals", "rca": "rcas",
	// The templates of labels that its people made.
	"label_template": "label_templates",
}

// anyExample is the SQL that says whether anything the example created is still there: the record of
// it stays when people delete its things one by one.
var anyExample = func() string {
	var any []string
	for _, entity := range slices.Sorted(maps.Keys(exampleTables)) {
		any = append(any, "EXISTS (SELECT 1 FROM example_items e JOIN "+exampleTables[entity]+" t ON t.id = e.id WHERE e.entity = '"+entity+"')")
	}
	return strings.Join(any, " OR ")
}()

// AddExampleItem records one thing the example created, in the write that created it.
func (s *Store) AddExampleItem(ctx context.Context, tx *sql.Tx, entity string, id int64) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO example_items (entity, id) VALUES (?, ?) ON CONFLICT DO NOTHING", entity, id)
	return err
}

// SealExampleItems keeps the version each recorded thing is at, at the end of the write that
// loaded the example: the loading itself changes some of what it made (a room grows to hold its
// racks), so the versions are taken once it is done.
func (s *Store) SealExampleItems(ctx context.Context, tx *sql.Tx) error {
	for entity, table := range exampleTables {
		// table is one of the names above, not input.
		_, err := tx.ExecContext(ctx, `UPDATE example_items SET version = ifnull((SELECT t.version FROM `+table+` t
			WHERE t.id = example_items.id), 0) WHERE entity = ?`, entity)
		if err != nil {
			return err
		}
	}
	return nil
}

// ExampleRCA records a root cause analysis that the example made once its machines had said what was wrong with them, as it is
// now, and says when it was settled; 0 for one that is not.
func (s *Store) ExampleRCA(ctx context.Context, tx *sql.Tx, id int64, settled model.Millis) error {
	if settled != 0 {
		if _, err := tx.ExecContext(ctx, "UPDATE rcas SET done_at = ?, created_at = started_at, updated_at = ? WHERE id = ?", settled, settled, id); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO example_items (entity, id, version) SELECT 'rca', id, version FROM rcas WHERE id = ?", id)
	return err
}

// ExampleItems are the things the example created, in no order (removal puts them in one).
func (s *Store) ExampleItems(ctx context.Context, q querier) ([]ExampleItem, error) {
	rows, err := q.QueryContext(ctx, "SELECT entity, id, version FROM example_items")
	if err != nil {
		return nil, err
	}
	var out []ExampleItem
	for rows.Next() {
		var it ExampleItem
		if err := rows.Scan(&it.Entity, &it.ID, &it.Version); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, it)
	}
	return out, closeRows(rows)
}

// exampleHours is where the database keeps which hours of its rooms the example made up: the first and the last.
const exampleHours = "example.hours"

// FillExamplePast makes up what the rooms drew from a time until the first reading of any machine, for the energy report of
// the example to have a year in it. drew is what the machines drew at a time, all of them, of which a room gets the share
// that it has on the first day that was read. An installation that has hours of its own from before that keeps those alone.
func (s *Store) FillExamplePast(ctx context.Context, from time.Time, drew func(at time.Time) float64) error {
	oldest, err := oldestHour(ctx, s.Read())
	if err != nil || !oldest.Valid {
		return err
	}
	first, last := -floorDiv(-from.UnixMilli(), hourMS), oldest.Int64-1
	var has bool
	if err := s.Read().QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM place_hours WHERE hour <= ?)", last).Scan(&has); err != nil || has || first > last {
		return err
	}
	day, err := s.addUpPlaces(Everything(ctx), s.Read(), placeScope{}, oldest.Int64, oldest.Int64+23, false, mostPeakHours)
	if err != nil {
		return err
	}
	at := func(hour int64) time.Time { return time.UnixMilli(hour * hourMS) }
	type share struct{ watts, of float64 }
	shares := map[area]*share{}
	counts := map[area]*placeHour{}
	for k, v := range day {
		if k.kind != "room" && k.kind != "all" || v.watts == nil {
			continue
		}
		if shares[k.area] == nil {
			shares[k.area] = &share{}
		}
		shares[k.area].watts += *v.watts
		shares[k.area].of += drew(at(k.hour))
		counts[k.area] = v
	}
	places := slices.SortedFunc(maps.Keys(shares), func(a, b area) int { return cmp.Or(cmp.Compare(a.kind, b.kind), cmp.Compare(a.id, b.id)) })
	if len(places) == 0 {
		return nil
	}
	// Every few hours is worked out, and the ones between lie between them: a year of all of them is a second of work.
	const every = 3
	low, high := drew(at(first)), 0.0
	for lo := first; lo <= last; lo += every * 500 {
		// Where a run that stores its own waits no longer than for any other write.
		if err := s.Write(MayBeLost(ctx), func(tx *sql.Tx) error {
			b := batch{tx: tx, into: "INSERT INTO place_hours (kind, place_id, hour, watts, peak, devices, metered)", after: " ON CONFLICT (kind, place_id, hour) DO NOTHING"}
			for hour := lo; hour <= last && hour < lo+every*500; hour++ {
				step := (hour - first) % every
				if step == 0 {
					if hour > first {
						low = high
					}
					high = drew(at(hour + every))
				}
				watts := low + (high-low)*float64(step)/every
				for _, p := range places {
					w := round3(watts * shares[p].watts / shares[p].of)
					if err := b.add(ctx, p.kind, p.id, hour, w, round3(w*1.04), counts[p].devices, counts[p].metered); err != nil {
						return err
					}
				}
			}
			if err := b.write(ctx); err != nil {
				return err
			}
			return s.SetMeta(ctx, tx, exampleHours, fmt.Sprintf("%d %d", first, last))
		}); err != nil {
			return err
		}
	}
	return nil
}

// forgetExamplePast deletes the hours that FillExamplePast made up. There were none of anything else among them.
func (s *Store) forgetExamplePast(ctx context.Context, tx *sql.Tx) error {
	v, err := s.GetMeta(ctx, tx, exampleHours)
	if err != nil || v == "" {
		return err
	}
	var first, last int64
	if _, err := fmt.Sscanf(v, "%d %d", &first, &last); err != nil {
		return fmt.Errorf("the hours of the example: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM place_hours WHERE hour >= ? AND hour <= ?", first, last); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM meta WHERE key = '"+exampleHours+"'")
	return err
}

// ClearExampleItems forgets the record, once the example is gone, and the power its machines never drew.
func (s *Store) ClearExampleItems(ctx context.Context, tx *sql.Tx) error {
	if err := s.forgetExamplePast(ctx, tx); err != nil {
		return err
	}
	if err := s.forgetPlaces(ctx, tx); err != nil {
		return err
	}
	if err := s.forgetExampleReliability(ctx, tx); err != nil {
		return err
	}
	// The price of its electricity, unless somebody has put one of their own there.
	if _, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE updated_by = ?", ByExample); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM example_items")
	return err
}

// ByExample is who the settings of the example are by. No user can be called that: their names have no space in them.
const ByExample = "the example"

// DeviceCredential is a credential a device has of its own, for a purpose.
type DeviceCredential struct {
	DeviceID       int64
	DeviceName     string
	Purpose        string
	CredentialID   int64
	CredentialName string
}

// ListDeviceCredentials lists the credentials devices have of their own, rather than by rule.
func (s *Store) ListDeviceCredentials(ctx context.Context, q querier) ([]DeviceCredential, error) {
	rows, err := q.QueryContext(ctx, `SELECT c.device_id, d.name, c.purpose, c.credential_id, k.name FROM device_credentials c
		JOIN devices d ON d.id = c.device_id JOIN credentials k ON k.id = c.credential_id ORDER BY d.name, c.purpose`)
	if err != nil {
		return nil, err
	}
	var out []DeviceCredential
	for rows.Next() {
		var c DeviceCredential
		if err := rows.Scan(&c.DeviceID, &c.DeviceName, &c.Purpose, &c.CredentialID, &c.CredentialName); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, c)
	}
	return out, closeRows(rows)
}

// MadeByExample tells whether a device is one the example created.
func (s *Store) MadeByExample(ctx context.Context, deviceID int64) bool {
	return s.ofExample(ctx, "device", deviceID)
}

// MadeChannelByExample is MadeByExample for an alert channel.
func (s *Store) MadeChannelByExample(ctx context.Context, channelID int64) bool {
	return s.ofExample(ctx, "alert_channel", channelID)
}

// MadeClusterByExample is MadeByExample for a cluster.
func (s *Store) MadeClusterByExample(ctx context.Context, clusterID int64) bool {
	return s.ofExample(ctx, "cluster", clusterID)
}

func (s *Store) ofExample(ctx context.Context, entity string, id int64) bool {
	var yes bool
	err := s.Read().QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM example_items WHERE entity = ? AND id = ?)", entity, id).Scan(&yes)
	return err == nil && yes
}
