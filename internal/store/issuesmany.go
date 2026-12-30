package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
)

// The faults of many devices, found with a dozen statements for some hundred of them. One by one it was a dozen for each:
// with a database on a server each is a way there and back, and a change of 500 devices took ten seconds, two of them the
// database's.

// inOneGo is how many devices are read at once. SQLite takes no more than 500 parts of a UNION.
const inOneGo = 200

// recomputeIssuesOf is recomputeIssues for many devices. What one is found to have says nothing of another, so all can be
// read before the first is saved.
func recomputeIssuesOf(ctx context.Context, tx *sql.Tx, ids []int64) error {
	if len(ids) == 1 {
		return recomputeIssues(ctx, tx, ids[0])
	}
	for part := range slices.Chunk(ids, inOneGo) {
		all, err := faultsOfMany(ctx, tx, part)
		if err != nil {
			return err
		}
		for _, id := range part {
			f := all[id]
			if f == nil {
				continue
			}
			if err := saveIssues(ctx, tx, place{device: id}, f.open, health.Check(f.in), asOf(ctx)); err != nil {
				return err
			}
			// A device that is in the list twice is as it is now.
			delete(all, id)
		}
	}
	return nil
}

// ofEach is one statement that asks the same of each device, with its id in the place of the ?. The last two of the runs of
// one are found by an index: those of many, asked for as one, would be numbered over all runs that are kept.
func ofEach(ids []int64, ask string) string {
	var b strings.Builder
	for i, id := range ids {
		if i > 0 {
			b.WriteString(" UNION ALL ")
		}
		fmt.Fprintf(&b, "SELECT * FROM (%s) x%d", strings.Replace(ask, "?", strconv.FormatInt(id, 10), 1), i)
	}
	return b.String()
}

// readRows runs a statement and gives its rows to row, one after the other.
func readRows(ctx context.Context, q querier, query string, args []any, row func(rows *sql.Rows) error) error {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		if err := row(rows); err != nil {
			rows.Close()
			return err
		}
	}
	return closeRows(rows)
}

// faultsOfMany is faultsOf for many devices, by their ids. Those that are not there are not in it.
func faultsOfMany(ctx context.Context, tx *sql.Tx, ids []int64) (map[int64]*faults, error) {
	limits, err := Limits(ctx, tx)
	if err != nil {
		return nil, err
	}
	all := make(map[int64]*faults, len(ids))
	list := inList(slices.Clone(ids))
	// Those that are reached in each way, whose last runs say something.
	var ssh, bmc, snmp []int64
	err = readRows(ctx, tx, "SELECT id, status, collect_enabled, host_ip, bmc_address, bmc_protocol, snmp_enabled, snmp_address FROM devices WHERE id IN ("+list+") ORDER BY id", nil, func(rows *sql.Rows) error {
		f := &faults{in: health.Input{Facts: map[string]json.RawMessage{}, Open: map[string]string{}, Silent: map[string]bool{}, Now: asOf(ctx).Time(), Limits: limits}, open: map[string]openIssue{}}
		var id int64
		var host, bmcAddr, snmpAddr sql.NullString
		var protocol string
		var by bool
		if err := rows.Scan(&id, &f.in.Status, &f.in.Collected, &host, &bmcAddr, &protocol, &by, &snmpAddr); err != nil {
			return err
		}
		all[id] = f
		if host.String != "" {
			ssh = append(ssh, id)
		}
		if bmcAddr.String != "" && protocol != "none" {
			bmc = append(bmc, id)
		}
		if by && (host.String != "" || snmpAddr.String != "") {
			snmp = append(snmp, id)
		}
		return nil
	})
	if err != nil || len(all) == 0 {
		return nil, err
	}

	// The limits of their rooms, and over those their own (limitsOf).
	err = readRows(ctx, tx, `SELECT d.id, p.limits FROM devices d LEFT JOIN racks r ON r.id = d.rack_id
		JOIN place_limits p ON p.device_id = d.id OR p.room_id = `+roomOf+` WHERE d.id IN (`+list+`) ORDER BY d.id, p.device_id IS NOT NULL`, nil, func(rows *sql.Rows) error {
		var id int64
		var v string
		if err := rows.Scan(&id, &v); err != nil {
			return err
		}
		putLimits(&all[id].in.Limits, v)
		return nil
	})
	if err != nil {
		return nil, err
	}

	// What was ordered of their power (powerOrders).
	since := asOf(ctx) - startGrace
	err = readRows(ctx, tx, `SELECT d.id, `+strings.ReplaceAll(powerOrdered, "{id}", "d.id")+` FROM devices d WHERE d.id IN (`+list+`)`, []any{since, since}, func(rows *sql.Rows) error {
		var id int64
		var off, starting, restarting bool
		if err := rows.Scan(&id, &off, &starting, &restarting); err != nil {
			return err
		}
		in := &all[id].in
		in.TurnedOff, in.Starting, in.BMCRestarting = off, starting, restarting
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Their warranty and the support of their models (lifeOf).
	day := ""
	err = readRows(ctx, tx, "SELECT d.id, "+lifeColumns+" FROM devices d WHERE d.id IN ("+list+")", nil, func(rows *sql.Rows) error {
		var id int64
		var l lifeRow
		if err := rows.Scan(&id, &l.warranty, &l.maker, &l.model, &l.support); err != nil {
			return err
		}
		all[id].in.Life = l.life()
		return nil
	})
	if err != nil {
		return nil, err
	}
	owed, err := owedBy(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	for id, f := range all {
		f.in.Life.Returns = owed[id]
		if !dated(f.in.Life) {
			continue
		}
		if day == "" {
			if day, err = today(ctx, tx); err != nil {
				return nil, err
			}
		}
		f.in.Life.Today = day
	}

	args := []any{}
	for _, k := range health.Facts {
		args = append(args, k)
	}
	err = readRows(ctx, tx, "SELECT device_id, key, value FROM facts WHERE device_id IN ("+list+") AND key IN ("+marks(len(health.Facts))+")", args, func(rows *sql.Rows) error {
		var id int64
		var k, v string
		if err := rows.Scan(&id, &k, &v); err != nil {
			return err
		}
		all[id].in.Facts[k] = json.RawMessage(v)
		return nil
	})
	if err != nil {
		return nil, err
	}

	// The last two runs by each way that a device has.
	last := func(way, code string, ids []int64, put func(in *health.Input, r *health.Run)) error {
		if len(ids) == 0 {
			return nil
		}
		runs := map[int64][]health.Run{}
		err := readRows(ctx, tx, ofEach(ids, "SELECT device_id, id, outcome, error_class FROM runs WHERE "+heardOf(way)+" ORDER BY id DESC LIMIT 2")+" ORDER BY device_id, id DESC", nil, func(rows *sql.Rows) error {
			var id, run int64
			var r health.Run
			if err := rows.Scan(&id, &run, &r.Outcome, &r.Class); err != nil {
				return err
			}
			runs[id] = append(runs[id], r)
			return nil
		})
		for id, l := range runs {
			in := &all[id].in
			in.Silent[code] = len(l) == 2 && l[0].Silent() && l[1].Silent()
			put(in, &l[0])
		}
		return err
	}
	if err := last("ssh", health.NoSSH, ssh, func(in *health.Input, r *health.Run) { in.SSH = r }); err != nil {
		return nil, err
	}
	if err := last("bmc", health.NoBMC, bmc, func(in *health.Input, r *health.Run) { in.BMC = r }); err != nil {
		return nil, err
	}
	if err := last("snmp", health.NoSNMP, snmp, func(in *health.Input, r *health.Run) { in.SNMP = r }); err != nil {
		return nil, err
	}
	if len(snmp) > 0 {
		err = readRows(ctx, tx, "SELECT device_id, snmp_seen_at IS NOT NULL FROM device_now WHERE device_id IN ("+inList(slices.Clone(snmp))+")", nil, func(rows *sql.Rows) error {
			var id int64
			var seen bool
			if err := rows.Scan(&id, &seen); err != nil {
				return err
			}
			all[id].in.SNMPAnswered = seen
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	for _, id := range snmp {
		// Seldom: a device that is read over SNMP too, and whose last run over SSH failed.
		if in := &all[id].in; in.SSH != nil && in.SSH.Outcome == "failed" {
			only, err := onlySNMP(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			if only {
				in.SSH = nil
			}
		}
	}

	err = readRows(ctx, tx, "SELECT device_id, port FROM cable_ends WHERE device_id IN ("+list+")", nil, func(rows *sql.Rows) error {
		var id int64
		var port string
		if err := rows.Scan(&id, &port); err != nil {
			return err
		}
		all[id].in.Wired = append(all[id].in.Wired, port)
		return nil
	})
	if err != nil {
		return nil, err
	}
	nodes, err := deviceNodes(ctx, tx, "n.device_id IN ("+list+") AND c.issues = 1")
	if err != nil {
		return nil, err
	}
	for id, f := range all {
		f.in.Nodes = nodes[id]
	}
	// The firmware that is not the wanted one.
	off, err := firmwareOff(ctx, tx, list)
	if err != nil {
		return nil, err
	}
	for id, f := range all {
		f.in.Firmware = off[id]
	}
	// The newest errors of each in the logs (hardwareLog).
	err = readRows(ctx, tx, ofEach(slices.Sorted(maps.Keys(all)), "SELECT device_id, id, at, source, kind, part, level, message FROM device_events WHERE "+hardwareErrors(ctx))+" ORDER BY device_id, at DESC, id DESC", nil, func(rows *sql.Rows) error {
		var id, entry, at int64
		var l health.LogLine
		if err := rows.Scan(&id, &entry, &at, &l.Source, &l.Kind, &l.Part, &l.Level, &l.Message); err != nil {
			return err
		}
		all[id].in.Log = append(all[id].in.Log, l)
		return nil
	})
	if err != nil {
		return nil, err
	}

	args = args[:0]
	for _, c := range health.ApartCodes {
		args = append(args, c)
	}
	gone := map[int64]model.Millis{}
	err = readRows(ctx, tx, "SELECT device_id, "+openColumns+" FROM issues WHERE device_id IN ("+list+") AND closed_at IS NULL AND code NOT IN ("+marks(len(health.ApartCodes))+")", args, func(rows *sql.Rows) error {
		var id int64
		o, i, opened, err := scanOpen(rows, &id)
		if err != nil {
			return err
		}
		all[id].put(o, i)
		if i.Code == health.GPULost {
			gone[id] = opened
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for id, since := range gone {
		if all[id].in.GPUsGone, err = readSince(ctx, tx, id, since); err != nil {
			return nil, err
		}
	}
	return all, nil
}
