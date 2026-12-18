package store

import (
	"context"
)

// Overview is the counts the front page shows, read in one go: the page must not fetch every
// device to count them.
type Overview struct {
	Devices int64 `json:"devices"`
	// ByStatus and ByKind count devices; every status and kind is present, zero or not, so that
	// a page draws a stable bar.
	ByStatus map[string]int64 `json:"by_status"`
	ByKind   map[string]int64 `json:"by_kind"`
	// Power counts devices by what their BMC said last: on, off, or unknown.
	Power map[string]int64 `json:"power"`
	// Drift counts devices whose record disagrees with what collection saw.
	Drift int64 `json:"drift"`
	// Failing counts devices whose last collection, of either source, failed. A run refused
	// because the device's connection waits for an admin is not a failure: nothing was tried,
	// and ReachUnconfirmed counts those devices. Counted in both, a device that only waited
	// showed as broken, and a front page of such devices hid the ones that were.
	Failing int64 `json:"failing"`
	// NeverCollected counts devices that are set to be collected and never were.
	NeverCollected int64 `json:"never_collected"`
	// Collected counts devices collection has seen: those it holds any fact of. With none, the
	// record has nothing to be compared with, and no drift means nothing.
	Collected int64 `json:"collected"`
	// CollectOff counts devices that are not collected on the schedule: the example data is
	// all such, and a page that says what was compared has to say what was not.
	CollectOff int64 `json:"collect_off"`
	Unplaced   int64 `json:"unplaced"`
	Racks      int64 `json:"racks"`
	// UnitsUsed and UnitsTotal are rack units taken and there are, over all racks.
	UnitsUsed  int64 `json:"units_used"`
	UnitsTotal int64 `json:"units_total"`
	Rooms      int64 `json:"rooms"`
	// KeysChanged counts SSH host keys and BMC certificates that changed and wait for an admin.
	KeysChanged int64 `json:"keys_changed"`
	// ReachUnconfirmed counts devices whose way of being reached waits for an admin to confirm
	// it: collection sends them nothing until then, so they belong with what needs a look.
	ReachUnconfirmed int64 `json:"reach_unconfirmed"`
}

// GetOverview counts.
func (s *Store) GetOverview(ctx context.Context, q querier) (*Overview, error) {
	o := &Overview{ByStatus: map[string]int64{}, ByKind: map[string]int64{}, Power: map[string]int64{"on": 0, "off": 0, "unknown": 0}}
	for _, st := range []string{"active", "planned", "staged", "offline", "decommissioning", "failed"} {
		o.ByStatus[st] = 0
	}
	for _, k := range []string{"server", "switch", "storage", "pdu", "patch_panel", "other"} {
		o.ByKind[k] = 0
	}
	if err := groupCount(ctx, q, "SELECT status, count(*) FROM devices GROUP BY status", o.ByStatus); err != nil {
		return nil, err
	}
	if err := groupCount(ctx, q, "SELECT kind, count(*) FROM devices GROUP BY kind", o.ByKind); err != nil {
		return nil, err
	}
	// On and off from the index of power states; the rest of the devices are unknown. Reading
	// each device's row of facts instead took 215 ms of the page's 360 for 20,000 devices.
	if err := groupCount(ctx, q, `SELECT CASE value WHEN '"on"' THEN 'on' ELSE 'off' END, count(*)
		FROM facts WHERE key = 'bmc.power_state' AND value IN ('"on"', '"off"') GROUP BY 1`, o.Power); err != nil {
		return nil, err
	}
	for _, c := range []struct {
		dst *int64
		sql string
	}{
		{&o.Devices, "SELECT count(*) FROM devices"},
		{&o.Drift, "SELECT count(DISTINCT device_id) FROM drift_items"},
		// The last run of each device and source, from the runs_source index in one pass; a query
		// for each run that failed took 159 ms over 300,000 runs, this 29 ms. A run held for an
		// admin's confirmation is counted apart, not as a failure.
		{&o.Failing, `SELECT count(DISTINCT device_id) FROM runs
			WHERE id IN (SELECT max(id) FROM runs GROUP BY device_id, source) AND outcome = 'failed' AND error_class <> 'reach_unconfirmed'`},
		{&o.NeverCollected, "SELECT count(*) FROM devices d WHERE collect_enabled = 1 AND NOT EXISTS (SELECT 1 FROM runs r WHERE r.device_id = d.id)"},
		// Nearly every device collected holds one of the facts the search looks in, so those come
		// from the search's small index, and only the rest are looked up among all the facts: a
		// look for every device took 370 ms of this page for 20,000 devices, this 70 ms.
		{&o.Collected, `SELECT count(*) FROM devices d
			WHERE d.id IN (SELECT device_id FROM facts WHERE key IN ('os.hostname', 'os.fqdn', 'system.serial', 'bmc.system.serial', 'system.product'))
			OR EXISTS (SELECT 1 FROM facts f WHERE f.device_id = d.id)`},
		{&o.CollectOff, "SELECT count(*) FROM devices WHERE collect_enabled = 0"},
		{&o.Unplaced, "SELECT count(*) FROM devices WHERE rack_id IS NULL"},
		{&o.Racks, "SELECT count(*) FROM racks"},
		{&o.UnitsTotal, "SELECT ifnull(sum(height_u), 0) FROM racks"},
		// Units taken: each unit of each rack counts once, however many devices share it.
		{&o.UnitsUsed, `WITH RECURSIVE u(rack_id, n, top) AS (
			SELECT rack_id, position_u, position_u + height_u - 1 FROM devices WHERE rack_id IS NOT NULL AND position_u IS NOT NULL AND height_u > 0
			UNION ALL SELECT rack_id, n + 1, top FROM u WHERE n < top)
			SELECT count(*) FROM (SELECT DISTINCT rack_id, n FROM u)`},
		{&o.Rooms, "SELECT count(*) FROM rooms"},
		{&o.KeysChanged, "SELECT (SELECT count(*) FROM host_keys WHERE state = 'changed') + (SELECT count(*) FROM tls_pins WHERE state = 'changed')"},
		{&o.ReachUnconfirmed, "SELECT count(*) FROM devices WHERE reach_unconfirmed = 1"},
	} {
		if err := q.QueryRowContext(ctx, c.sql).Scan(c.dst); err != nil {
			return nil, err
		}
	}
	o.Power["unknown"] = o.Devices - o.Power["on"] - o.Power["off"]
	return o, nil
}

// groupCount adds the rows of a two-column count query to a map.
func groupCount(ctx context.Context, q querier, query string, into map[string]int64) error {
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var n int64
		if err := rows.Scan(&k, &n); err != nil {
			return err
		}
		into[k] += n
	}
	return rows.Err()
}
