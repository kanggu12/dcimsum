package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/kanggu12/dcimsum/internal/model"
)

// neverCollected picks the devices that are set to be collected and never were. One without a way to be read is not of
// them: a patch panel, or a PDU that says nothing over the network, waits for no collection, and neither does one that is
// only planned.
const neverCollected = `d.collect_enabled = 1 AND d.status <> 'planned'
	AND (ifnull(d.host_ip, '') <> '' OR ifnull(d.bmc_address, '') <> '' AND d.bmc_protocol <> 'none' OR ifnull(d.snmp_address, '') <> '' AND d.snmp_enabled = 1)
	AND NOT EXISTS (SELECT 1 FROM runs n WHERE n.device_id = d.id)`

// Overview is the counts the front page shows, read in one go: the page must not fetch every
// device to count them.
type Overview struct {
	Devices int64 `json:"devices"`
	// ByStatus and ByKind count devices; every status and kind is present, zero or not, so that
	// a page draws a stable bar.
	ByStatus map[string]int64 `json:"by_status"`
	ByKind   map[string]int64 `json:"by_kind"`
	// Health counts devices by the worst fault they have: critical, warning, ok, or unknown for
	// those nothing was read of in the last day.
	Health map[string]int64 `json:"health"`
	// Issues counts the open faults nobody has said they know of, by what kind they are.
	Issues map[string]int64 `json:"issues"`
	// Watts is the power drawn now: of the racks whose PDUs all measure it what those measure, and of
	// the other devices what the BMCs say. PowerRead is how many devices say, and PowerMetered how many
	// racks are measured.
	Watts        float64 `json:"watts"`
	PowerRead    int64   `json:"power_read"`
	PowerMetered int64   `json:"power_metered" doc:"How many racks the power is of what their PDUs measure."`
	// InletMaxC is the warmest air a device takes in, of those whose BMC says, and InletMaxDevice
	// that device: one in no rack counts as well, which the racks' figures leave out.
	InletMaxC      *float64 `json:"inlet_max_c,omitempty"`
	InletMaxDevice string   `json:"inlet_max_device,omitempty"`
	// Power counts devices by what their BMC said last: on, off, or unknown. A BMC that no longer
	// answers says nothing.
	Power map[string]int64 `json:"power"`
	// Drift counts devices whose record disagrees with what collection saw.
	Drift int64 `json:"drift"`
	// Failing counts devices in use that did not answer collection the last time, by any way they
	// have. A run refused because the device's connection waits for an admin is not a failure:
	// nothing was tried, and ReachUnconfirmed counts those devices.
	Failing int64 `json:"failing"`
	// NeverCollected counts devices that are set to be collected and never were, of those that have a way to be read.
	NeverCollected int64 `json:"never_collected"`
	// Collected counts devices collection has seen: those it holds any fact of. With none, the
	// record has nothing to be compared with, and no drift means nothing.
	Collected int64 `json:"collected"`
	// CollectOff counts devices that are not collected on the schedule: the example data is
	// all such, and a page that says what was compared has to say what was not.
	CollectOff int64 `json:"collect_off"`
	Unplaced   int64 `json:"unplaced"`
	Racks      int64 `json:"racks"`
	// OverBudget counts racks whose devices draw more now than the rack is allowed.
	OverBudget int64 `json:"over_budget"`
	// OverWeight counts racks whose devices weigh more together than the rack may hold.
	OverWeight int64 `json:"over_weight"`
	// UnitsUsed and UnitsTotal are rack units taken and there are, over all racks.
	UnitsUsed  int64 `json:"units_used"`
	UnitsTotal int64 `json:"units_total"`
	Rooms      int64 `json:"rooms"`
	// KeysChanged counts SSH host keys and BMC certificates that changed and wait for an admin.
	KeysChanged int64 `json:"keys_changed"`
	// ReachUnconfirmed counts devices whose way of being reached waits for an admin to confirm
	// it: collection sends them nothing until then, so they belong with what needs a look.
	ReachUnconfirmed int64 `json:"reach_unconfirmed"`
	// Clusters counts the clusters that are read, and ClustersFailing those that did not answer the last
	// time. Nodes are their nodes by state, every state present, and NodesUnmatched those that no
	// device was found for.
	Clusters        int64            `json:"clusters"`
	ClustersFailing int64            `json:"clusters_failing"`
	Nodes           map[string]int64 `json:"nodes"`
	NodesUnmatched  int64            `json:"nodes_unmatched"`
	// NetBoxesFailing counts the NetBoxes whose last run stored nothing: it could not read them, or
	// something was refused.
	NetBoxesFailing int64 `json:"netboxes_failing"`
	// ChannelsFailing counts the alert channels whose messages do not arrive.
	ChannelsFailing int64 `json:"channels_failing" doc:"Alert channels whose messages do not arrive."`
	// SparesLow counts the spare parts of which a room has fewer than the fewest to keep (life.go).
	SparesLow int64 `json:"spares_low"`
	// ActionsLate counts what was to be done by now so that something does not go wrong again (rca.go).
	ActionsLate int64 `json:"actions_late" doc:"Actions of root cause analyses that should have been done by now."`
	// Example is whether something of the example installation is still there: /example says what,
	// by working out what taking it out would do, which is too much to ask for with every look at
	// the front page.
	Example bool `json:"example" doc:"Whether something of the example installation is still there."`
}

// collectedOnes are the devices that something was ever read of. Nearly every one of them holds one of the facts the
// search looks in, so those come from the search's small index, and only the rest are looked up among all the facts: a
// look for every device took 370 ms of the overview for 20,000 devices, this 70 ms.
const collectedOnes = `FROM devices d
	WHERE d.id IN (SELECT device_id FROM facts WHERE key IN ('os.hostname', 'os.fqdn', 'system.serial', 'bmc.system.serial', 'system.product'))
	OR EXISTS (SELECT 1 FROM facts f WHERE f.device_id = d.id)`

// countCollected counts them. For somebody who sees some places the databases asked for every fact whether its device is
// one of theirs, which took MySQL and MariaDB seconds for 20,000 devices: those of everybody are read, and theirs counted.
func (s *Store) countCollected(ctx context.Context, q querier, o *Overview) error {
	if a := AccessOf(ctx); a == nil || !a.Narrow() {
		return q.QueryRowContext(ctx, "SELECT count(*) "+collectedOnes).Scan(&o.Collected)
	}
	mine, err := s.AllIDs(ctx, q, "devices")
	if err != nil {
		return err
	}
	all, err := ids(Everything(ctx), q, "SELECT d.id "+collectedOnes)
	for _, id := range all {
		if mine[id] {
			o.Collected++
		}
	}
	return err
}

// GetOverview counts.
func (s *Store) GetOverview(ctx context.Context, q querier) (*Overview, error) {
	o := &Overview{ByStatus: map[string]int64{}, ByKind: map[string]int64{}, Power: map[string]int64{"on": 0, "off": 0, "unknown": 0},
		Health: map[string]int64{"critical": 0, "warning": 0, "ok": 0, "unknown": 0}, Issues: map[string]int64{}, Nodes: map[string]int64{}}
	for _, st := range model.NodeStates {
		o.Nodes[st] = 0
	}
	for _, st := range []string{"active", "planned", "staged", "offline", "decommissioning", "failed"} {
		o.ByStatus[st] = 0
	}
	for _, k := range []string{"server", "switch", "storage", "pdu", "patch_panel", "ups", "cooling", "sensor", "other"} {
		o.ByKind[k] = 0
	}
	if err := q.QueryRowContext(ctx, "SELECT "+anyExample).Scan(&o.Example); err != nil {
		return nil, err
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
		FROM facts WHERE key = 'bmc.power_state' AND value IN ('"on"', '"off"') AND device_id IN (`+powerKnown+`) GROUP BY 1`, o.Power, seenSince()); err != nil {
		return nil, err
	}
	if err := groupCount(ctx, q, "SELECT n.state, count(*) FROM "+readNodes+" GROUP BY n.state", o.Nodes); err != nil {
		return nil, err
	}
	if err := groupCount(ctx, q, "SELECT code, count(*) FROM issues WHERE closed_at IS NULL AND acked_at IS NULL GROUP BY code", o.Issues); err != nil {
		return nil, err
	}
	var seen int64
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM ("+known+") k", seenSince()).Scan(&seen); err != nil {
		return nil, err
	}
	if err := q.QueryRowContext(ctx, "SELECT count(power_watts), ifnull(sum(power_watts), 0.0) FROM device_now WHERE power_ok = 1 AND power_seen_at >= ?", seenSince()).Scan(&o.PowerRead, &o.Watts); err != nil {
		return nil, err
	}
	if err := q.QueryRowContext(ctx, `SELECT d.name, n.inlet_temp FROM device_now n JOIN devices d ON d.id = n.device_id
		WHERE n.bmc_ok = 1 AND n.bmc_seen_at >= ? AND n.inlet_temp IS NOT NULL ORDER BY n.inlet_temp DESC, d.name LIMIT 1`, seenSince()).
		Scan(&o.InletMaxDevice, &o.InletMaxC); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	var critical, warning, seenUnwell int64
	if err := q.QueryRowContext(ctx, `SELECT count(iif(level = 1, 1, NULL)), count(iif(level = 0, 1, NULL)), count(iif(device_id IN (`+known+`), 1, NULL))
		FROM (SELECT device_id, max(level) AS level FROM (
			SELECT device_id, iif(level = 'critical', 1, 0) AS level FROM issues WHERE closed_at IS NULL AND acked_at IS NULL AND device_id IS NOT NULL
			UNION ALL SELECT id, 1 FROM devices WHERE status = 'failed') found GROUP BY device_id) worst`, seenSince()).
		Scan(&critical, &warning, &seenUnwell); err != nil {
		return nil, err
	}
	o.Health["critical"], o.Health["warning"], o.Health["ok"] = critical, warning, seen-seenUnwell
	for _, c := range []struct {
		dst *int64
		sql string
	}{
		{&o.Devices, "SELECT count(*) FROM devices"},
		{&o.Drift, "SELECT count(DISTINCT device_id) FROM drift_items"},
		{&o.Failing, "SELECT count(*) FROM (" + failing + ") f"},
		{&o.NeverCollected, "SELECT count(*) FROM devices d WHERE " + neverCollected},
		{&o.CollectOff, "SELECT count(*) FROM devices WHERE collect_enabled = 0"},
		{&o.Unplaced, "SELECT count(*) FROM devices WHERE rack_id IS NULL"},
		{&o.Racks, "SELECT count(*) FROM racks"},
		{&o.UnitsTotal, "SELECT ifnull(sum(height_u), 0) FROM racks"},
		// Units taken: each unit of each rack counts once, however many devices share it.
		{&o.UnitsUsed, `WITH RECURSIVE u(rack_id, n, top) AS (
			SELECT rack_id, position_u, position_u + height_u - 1 FROM devices WHERE rack_id IS NOT NULL AND position_u IS NOT NULL AND height_u > 0
			UNION ALL SELECT rack_id, n + 1, top FROM u WHERE n < top)
			SELECT count(*) FROM (SELECT DISTINCT rack_id, n FROM u) taken`},
		{&o.Rooms, "SELECT count(*) FROM rooms"},
		{&o.KeysChanged, "SELECT (SELECT count(*) FROM host_keys WHERE state = 'changed') + (SELECT count(*) FROM tls_pins WHERE state = 'changed')"},
		{&o.ReachUnconfirmed, "SELECT count(*) FROM devices WHERE reach_unconfirmed = 1"},
		{&o.Clusters, "SELECT count(*) FROM clusters WHERE enabled = 1"},
		{&o.NetBoxesFailing, "SELECT count(*) FROM netboxes WHERE outcome IN ('failed', 'refused')"},
		{&o.ClustersFailing, "SELECT count(*) FROM clusters WHERE enabled = 1 AND error <> ''"},
		{&o.NodesUnmatched, "SELECT count(*) FROM " + readNodes + " AND n.matched IN ('', 'many')"},
		{&o.SparesLow, "SELECT count(*) FROM spares p WHERE " + spareLow},
	} {
		if err := q.QueryRowContext(ctx, c.sql).Scan(c.dst); err != nil {
			return nil, err
		}
	}
	day, err := today(ctx, q)
	if err != nil {
		return nil, err
	}
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM rca_actions a WHERE a.due_on < ? AND "+actionOpen, day).Scan(&o.ActionsLate); err != nil {
		return nil, err
	}
	if err := s.countCollected(ctx, q, o); err != nil {
		return nil, err
	}
	if a := AccessOf(ctx); a != nil && a.Narrow() {
		// The units that devices of others take in their racks are not free either, as in the list of racks.
		mine, err := ids(ctx, q, "SELECT id FROM racks")
		if err != nil {
			return nil, err
		}
		o.UnitsUsed = 0
		for part := range slices.Chunk(mine, 1000) {
			used, err := unitsUsed(Everything(ctx), q, " AND rack_id IN ("+inList(part)+")")
			if err != nil {
				return nil, err
			}
			for _, n := range used {
				o.UnitsUsed += n
			}
		}
	}
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM alert_channels c WHERE "+channelFailing, model.Now()-model.Millis(silentFor.Milliseconds())).Scan(&o.ChannelsFailing); err != nil {
		return nil, err
	}
	draws, err := rackDraws(ctx, q, 0, answering)
	if err != nil {
		return nil, err
	}
	for _, d := range draws {
		if d.metered {
			o.Watts += d.watts - d.said
			o.PowerMetered++
		}
	}
	budgets, err := q.QueryContext(ctx, "SELECT id, power_budget_w FROM racks WHERE power_budget_w > 0")
	if err != nil {
		return nil, err
	}
	for budgets.Next() {
		var rack int64
		var most float64
		if err := budgets.Scan(&rack, &most); err != nil {
			budgets.Close()
			return nil, err
		}
		if d := draws[rack]; d != nil && d.watts > most {
			o.OverBudget++
		}
	}
	if err := closeRows(budgets); err != nil {
		return nil, err
	}
	if o.OverWeight, err = racksOverWeight(ctx, q); err != nil {
		return nil, err
	}
	o.Power["unknown"] = o.Devices - o.Power["on"] - o.Power["off"]
	o.Health["unknown"] = o.Devices - o.Health["critical"] - o.Health["warning"] - o.Health["ok"]
	return o, nil
}

// racksOverWeight counts the racks that hold more than they may. The sums are compared here and not by
// the database, so that they are rounded as the rack itself has them (model.Kilos).
func racksOverWeight(ctx context.Context, q querier) (n int64, err error) {
	rows, err := q.QueryContext(ctx, `SELECT r.max_weight_kg, sum(d.weight_kg) FROM racks r JOIN devices d ON d.rack_id = r.id
		WHERE r.max_weight_kg IS NOT NULL AND d.weight_kg IS NOT NULL GROUP BY r.id, r.max_weight_kg`)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var most, sum float64
		if err := rows.Scan(&most, &sum); err != nil {
			rows.Close()
			return 0, err
		}
		if model.Kilos(sum) > most {
			n++
		}
	}
	return n, closeRows(rows)
}

// groupCount adds the rows of a two-column count query to a map.
func groupCount(ctx context.Context, q querier, query string, into map[string]int64, args ...any) error {
	rows, err := q.QueryContext(ctx, query, args...)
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
