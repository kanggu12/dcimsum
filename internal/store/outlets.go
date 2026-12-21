package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/kanggu12/dcimsum/internal/model"
)

// PowerOutlets are the outlets of PDUs that the devices' power cables go to, connected ones only, in
// the order of the devices and then of the PDUs and outlets: what an order through outlets switches.
// Each has its state as its PDU said it the last time, while the PDU answers. Whether it can be
// switched is the collector's to say.
func (s *Store) PowerOutlets(ctx context.Context, q querier, deviceIDs []int64) ([]model.PowerOutlet, error) {
	var out []model.PowerOutlet
	for part := range slices.Chunk(deviceIDs, 500) {
		args := make([]any, len(part))
		for i, id := range part {
			args[i] = id
		}
		rows, err := q.QueryContext(ctx, `SELECT e.device_id, d.name, e.port, p.id, p.name, o.port
			FROM cable_ends e JOIN cables c ON c.id = e.cable_id JOIN cable_ends o ON o.cable_id = e.cable_id AND o.side <> e.side
			JOIN devices d ON d.id = e.device_id JOIN devices p ON p.id = o.device_id
			WHERE c.kind = 'power' AND c.status = 'connected' AND p.kind = 'pdu' AND e.device_id IN (`+marks(len(args))+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var o model.PowerOutlet
			if err := rows.Scan(&o.DeviceID, &o.DeviceName, &o.DevicePort, &o.PDUID, &o.PDUName, &o.Outlet); err != nil {
				rows.Close()
				return nil, err
			}
			out = append(out, o)
		}
		if err := closeRows(rows); err != nil {
			return nil, err
		}
	}
	states := map[int64]map[string]string{}
	for i := range out {
		o := &out[i]
		if _, ok := states[o.PDUID]; !ok {
			st, err := outletStates(ctx, q, o.PDUID)
			if err != nil {
				return nil, err
			}
			states[o.PDUID] = st
		}
		o.State = states[o.PDUID][outletKey(o.Outlet)]
	}
	at := map[int64]int{}
	for i, id := range deviceIDs {
		if _, ok := at[id]; !ok {
			at[id] = i
		}
	}
	slices.SortStableFunc(out, func(a, b model.PowerOutlet) int {
		if d := at[a.DeviceID] - at[b.DeviceID]; d != 0 {
			return d
		}
		if a.PDUName != b.PDUName {
			if model.NaturalLess(a.PDUName, b.PDUName) {
				return -1
			}
			return 1
		}
		if model.NaturalLess(a.Outlet, b.Outlet) {
			return -1
		}
		if model.NaturalLess(b.Outlet, a.Outlet) {
			return 1
		}
		return 0
	})
	return out, nil
}

// OutletSharer is the power cable of another device on record in an outlet that a device's own
// cable goes to.
type OutletSharer struct {
	// Cord is the device's own cable to the outlet, as PowerOutlets has it.
	Cord model.PowerOutlet
	// Device and Port are the other device and its inlet; Outlet is the outlet as its cable
	// spells it.
	Device, Port, Outlet string
}

// OutletSharers are the power cables of other devices that are on record in the outlets of cords,
// however each spells the outlet: an order to the outlets would switch those devices too. A PDU's
// cables cannot share an outlet once it is a PDU, but a device made a PDU after its cables were
// recorded may have them, as may records from before that rule.
func (s *Store) OutletSharers(ctx context.Context, q querier, cords []model.PowerOutlet) ([]OutletSharer, error) {
	type end struct {
		device          int64
		name, inlet     string
		outlet, spelled string
	}
	// The ends at each PDU, read once for all the cords to it.
	at := map[int64][]end{}
	for _, c := range cords {
		if _, ok := at[c.PDUID]; ok {
			continue
		}
		rows, err := q.QueryContext(ctx, `SELECT o.device_id, d.name, o.port, e.port
			FROM cable_ends e JOIN cables c ON c.id = e.cable_id JOIN cable_ends o ON o.cable_id = e.cable_id AND o.side <> e.side
			JOIN devices d ON d.id = o.device_id
			WHERE e.device_id = ? AND c.kind = 'power' AND c.status = 'connected'`, c.PDUID)
		if err != nil {
			return nil, err
		}
		list := []end{}
		for rows.Next() {
			var x end
			if err := rows.Scan(&x.device, &x.name, &x.inlet, &x.spelled); err != nil {
				rows.Close()
				return nil, err
			}
			// The outlet in the spelling a PDU's ports compare in: 7, Outlet 7 and outlet-07 are one.
			x.outlet = portKey("pdu", x.spelled)
			list = append(list, x)
		}
		if err := closeRows(rows); err != nil {
			return nil, err
		}
		at[c.PDUID] = list
	}
	var out []OutletSharer
	for _, c := range cords {
		key := portKey("pdu", c.Outlet)
		for _, x := range at[c.PDUID] {
			// The device's own other cables are not another device's.
			if x.device != c.DeviceID && x.outlet == key {
				out = append(out, OutletSharer{Cord: c, Device: x.name, Port: x.inlet, Outlet: x.spelled})
			}
		}
	}
	return out, nil
}

// outletStates are the states of a PDU's outlets by their names in the spelling that compares, as it
// said them the last time it answered SNMP; none when it no longer answers.
func outletStates(ctx context.Context, q querier, pdu int64) (map[string]string, error) {
	var value string
	err := q.QueryRowContext(ctx, `SELECT f.value FROM facts f JOIN device_now n ON n.device_id = f.device_id
		WHERE f.device_id = ? AND f.key = 'pdu.outlets' AND n.snmp_ok = 1 AND n.snmp_seen_at >= ? AND f.observed_at >= n.snmp_seen_at`, pdu, seenSince()).Scan(&value)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return map[string]string{}, nil
		}
		return nil, err
	}
	var outlets []struct {
		Outlet string `json:"outlet"`
		State  string `json:"state"`
	}
	if err := json.Unmarshal([]byte(value), &outlets); err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, o := range outlets {
		if o.State == "on" || o.State == "off" {
			out[outletKey(o.Outlet)] = o.State
		}
	}
	return out, nil
}

// pdusOf are the PDUs whose outlets an order through them switches: the device itself for one outlet
// of a PDU, those at the far end of the devices' power cables otherwise.
func (s *Store) pdusOf(ctx context.Context, q querier, deviceIDs []int64, via string) (map[int64]string, error) {
	out := map[int64]string{}
	if via == model.ViaOutlet {
		names, err := s.DeviceNames(ctx, q, deviceIDs)
		if err != nil {
			return nil, err
		}
		for i, id := range deviceIDs {
			out[id] = names[i]
		}
		return out, nil
	}
	list, err := s.PowerOutlets(ctx, q, deviceIDs)
	if err != nil {
		return nil, err
	}
	for _, o := range list {
		out[o.PDUID] = o.PDUName
	}
	return out, nil
}

// outletsBusy are the names of the PDUs that an order through outlets would switch while another
// order going on switches outlets of theirs too. Two orders at once on one PDU could switch the same
// outlet both ways, and each would read back what the other did.
func (s *Store) outletsBusy(ctx context.Context, tx *sql.Tx, deviceIDs []int64, via string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT device_id, via FROM power_actions WHERE finished_at IS NULL AND via IN ('outlets', 'outlet')")
	if err != nil {
		return nil, err
	}
	open := map[string][]int64{}
	for rows.Next() {
		var id int64
		var way string
		if err := rows.Scan(&id, &way); err != nil {
			rows.Close()
			return nil, err
		}
		open[way] = append(open[way], id)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	if len(open) == 0 {
		return nil, nil
	}
	taken := map[int64]bool{}
	for way, ids := range open {
		pdus, err := s.pdusOf(ctx, tx, ids, way)
		if err != nil {
			return nil, err
		}
		for id := range pdus {
			taken[id] = true
		}
	}
	mine, err := s.pdusOf(ctx, tx, deviceIDs, via)
	if err != nil {
		return nil, err
	}
	var names []string
	for id, name := range mine {
		if taken[id] {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names, nil
}
