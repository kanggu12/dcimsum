package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
)

// The UPSes and cooling units as they say they are doing, for the page of power, the plan and the
// API, and the tie of a room object on the plan to the device it stands for.

// plantKeys are the facts read of them.
var plantKeys = []string{"ups.on_battery", "ups.output_source", "ups.charge_pct", "ups.runtime_seconds", "ups.load_pct",
	"cooling.mode", "cooling.supply_c", "cooling.return_c", "cooling.inlet_c", "cooling.fan_pct", "cooling.output_watts", "cooling.humidity_pct", "cooling.leak", "cooling.alarms", "env.sensors"}

// objectKinds are the kinds of room object that may stand for a device, with the kinds of device each may
// stand for: a sensor on the plan is a device of its own, or one that is plugged into another.
var objectKinds = map[string][]string{"cooling": {"cooling"}, "ups": {"ups"}, "sensor": {"sensor", "pdu", "ups", "cooling"}}

// checkObjectDevice holds the device of a room object to one that is there, of the object's kind. was is the device that
// the object is now, nil for a new one: one that stays what it is keeps its device, also where that is somebody else's.
func checkObjectDevice(ctx context.Context, q querier, in, was *model.RoomObjectInput) error {
	if in.Probe != "" && (in.DeviceID == nil || in.Kind != "sensor") {
		return &FieldError{Code: "invalid", Field: "probe", Detail: "a probe is one of the sensors of a device that a sensor on the plan stands for"}
	}
	if in.DeviceID == nil {
		return nil
	}
	kinds := objectKinds[in.Kind]
	if len(kinds) == 0 {
		return &FieldError{Code: "invalid", Field: "device_id", Detail: "only a cooling unit, a UPS or a sensor on the plan stands for a device; a " + in.Kind + " does not"}
	}
	same := was != nil && sameID(in.DeviceID, was.DeviceID)
	if same && in.Kind == was.Kind {
		return nil
	}
	if err := mustExist(ctx, q, "devices", in.DeviceID, "device_id"); err != nil {
		return err
	}
	// It stands on the floor of the room then, and is of who has the room: that is for who may take it there.
	if !same {
		if err := mayChange(ctx, q, "devices", *in.DeviceID); err != nil {
			return err
		}
	}
	var kind string
	if err := (seen{q}).QueryRowContext(ctx, "SELECT kind FROM devices WHERE id = ?", *in.DeviceID).Scan(&kind); err != nil {
		return err
	}
	if !slices.Contains(kinds, kind) {
		return &FieldError{Code: "invalid", Field: "device_id", Detail: fmt.Sprintf("a %s on the plan stands for a device of the kind %s, and this one is a %s", in.Kind, strings.Join(kinds, " or "), kind)}
	}
	return nil
}

// KindTies are what a device is held to by its kind, and lets go of when it becomes another: the
// circuit it is plugged into, which only a PDU or a UPS is, and the objects of the plan that stand for
// it, which are of its kind.
type KindTies struct {
	Circuit *int64
	Objects []Ref
}

// TiesLost are those a device loses by becoming another kind. Kept, they counted a server as a PDU,
// refused every later change of the object on the plan, and made a file of the installation that no
// other would take in.
func (s *Store) TiesLost(ctx context.Context, q querier, id int64, kind string) (*KindTies, error) {
	out := &KindTies{}
	if !slices.Contains(pduKinds, kind) {
		var err error
		if out.Circuit, err = s.PDUCircuit(ctx, q, id); err != nil {
			return nil, err
		}
	}
	rows, err := q.QueryContext(ctx, "SELECT id, label, kind FROM room_objects WHERE device_id = ? ORDER BY id", id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		r := Ref{Entity: "room_object"}
		var object string
		if err := rows.Scan(&r.ID, &r.Name, &object); err != nil {
			rows.Close()
			return nil, err
		}
		if !slices.Contains(objectKinds[object], kind) {
			out.Objects = append(out.Objects, r)
		}
	}
	return out, closeRows(rows)
}

// loosen lets go of what a device is held to as a kind it no longer is.
func (s *Store) loosen(ctx context.Context, tx *sql.Tx, id int64, kind string) error {
	lost, err := s.TiesLost(ctx, tx, id, kind)
	if err != nil {
		return err
	}
	if lost.Circuit != nil {
		if _, err := tx.ExecContext(ctx, "DELETE FROM pdu_circuits WHERE device_id = ?", id); err != nil {
			return err
		}
	}
	for _, o := range lost.Objects {
		if _, err := tx.ExecContext(ctx, "UPDATE room_objects SET device_id = NULL, probe = '', version = version + 1, updated_at = ? WHERE id = ?", model.Now(), o.ID); err != nil {
			return err
		}
	}
	return nil
}

// plantFacts are the facts of some devices that their last SNMP reading gave, while they answer:
// what a unit said before it went silent is not how it is doing now. at is when each said them.
func plantFacts(ctx context.Context, q querier, ids []int64) (map[int64]map[string]json.RawMessage, map[int64]model.Millis, error) {
	facts, at := map[int64]map[string]json.RawMessage{}, map[int64]model.Millis{}
	if len(ids) == 0 {
		return facts, at, nil
	}
	args := []any{seenSince()}
	for _, id := range ids {
		args = append(args, id)
	}
	for _, k := range plantKeys {
		args = append(args, k)
	}
	rows, err := q.QueryContext(ctx, `SELECT f.device_id, f.key, f.value, n.snmp_seen_at FROM facts f JOIN device_now n ON n.device_id = f.device_id
		WHERE n.snmp_ok = 1 AND n.snmp_seen_at >= ? AND f.observed_at >= n.snmp_seen_at AND f.device_id IN (`+marks(len(ids))+`) AND f.key IN (`+marks(len(plantKeys))+`)`, args...)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var id int64
		var key, value string
		var seen model.Millis
		if err := rows.Scan(&id, &key, &value, &seen); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if facts[id] == nil {
			facts[id] = map[string]json.RawMessage{}
		}
		facts[id][key], at[id] = json.RawMessage(value), seen
	}
	return facts, at, closeRows(rows)
}

// upsOf is what a UPS's facts say, nil when they say nothing of a UPS.
func upsOf(id int64, name string, f map[string]json.RawMessage, at model.Millis) *model.UPSState {
	u := &model.UPSState{DeviceID: id, DeviceName: name}
	got := false
	read := func(key string, into any) {
		if v, ok := f[key]; ok && json.Unmarshal(v, into) == nil {
			got = true
		}
	}
	read("ups.on_battery", &u.OnBattery)
	read("ups.charge_pct", &u.ChargePct)
	read("ups.load_pct", &u.LoadPct)
	read("ups.output_source", &u.Status)
	var seconds *float64
	read("ups.runtime_seconds", &seconds)
	if seconds != nil {
		m := *seconds / 60
		u.MinutesLeft = &m
	}
	if got {
		u.At = &at
	}
	return u
}

// coolingOf is what a cooling unit's facts say.
func coolingOf(f map[string]json.RawMessage, at model.Millis) *model.CoolingState {
	c := &model.CoolingState{Alarms: []string{}}
	got := false
	read := func(key string, into any) {
		if v, ok := f[key]; ok && json.Unmarshal(v, into) == nil {
			got = true
		}
	}
	read("cooling.mode", &c.Mode)
	read("cooling.supply_c", &c.SupplyC)
	read("cooling.return_c", &c.ReturnC)
	read("cooling.inlet_c", &c.InletC)
	read("cooling.fan_pct", &c.FanPct)
	read("cooling.output_watts", &c.OutputW)
	read("cooling.leak", &c.Leak)
	var alarms []struct {
		Alarm string `json:"alarm"`
	}
	read("cooling.alarms", &alarms)
	for _, a := range alarms {
		c.Alarms = append(c.Alarms, a.Alarm)
	}
	if got {
		c.At = &at
	}
	return c
}

// upsStates are what the UPSes of the given devices say, by device.
func upsStates(ctx context.Context, q querier, names map[int64]string) (map[int64]*model.UPSState, error) {
	ids := make([]int64, 0, len(names))
	for id := range names {
		ids = append(ids, id)
	}
	facts, at, err := plantFacts(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	out := map[int64]*model.UPSState{}
	for id, name := range names {
		out[id] = upsOf(id, name, facts[id], at[id])
	}
	return out, nil
}

// sourceUPS gives the sources of a chain what their UPSes say: at maps a place in the list to the
// source's device.
func sourceUPS(ctx context.Context, q querier, nodes []model.PowerNode, at map[int]int64) error {
	if len(at) == 0 {
		return nil
	}
	names := map[int64]string{}
	for _, id := range at {
		var name string
		if err := q.QueryRowContext(ctx, "SELECT name FROM devices WHERE id = ?", id).Scan(&name); err != nil {
			return err
		}
		names[id] = name
	}
	states, err := upsStates(ctx, q, names)
	if err != nil {
		return err
	}
	for i, id := range at {
		nodes[i].UPS = states[id]
	}
	return nil
}

// roomOf is the SQL for the room a device d is in, with its rack as r: the rack's, or for one that
// stands on the floor the room whose plan it is drawn on (a cooling unit, a UPS). Its faults were
// of no room: a channel for that room was not told of its leak, and a quiet time there did not
// cover it.
const roomOf = "coalesce(r.room_id, (SELECT o.room_id FROM room_objects o WHERE o.device_id = d.id ORDER BY o.id LIMIT 1))"

// readingsOf are what the sensors of the room say that a device has.
func readingsOf(f map[string]json.RawMessage) []model.RoomReading {
	out := []model.RoomReading{}
	if v, ok := f["env.sensors"]; ok {
		_ = json.Unmarshal(v, &out)
	}
	return out
}

// Plant is every UPS, cooling unit and sensor with what it says, of one room when roomID is not 0: those of
// the kinds, the devices of power sources, and those that a sensor on a plan is plugged into.
func (s *Store) Plant(ctx context.Context, q querier, roomID int64) (*model.PlantList, error) {
	rows, err := q.QueryContext(ctx, `SELECT d.id, d.name, d.kind, d.status, d.rack_id, r.room_id FROM devices d LEFT JOIN racks r ON r.id = d.rack_id
		WHERE d.kind IN ('ups', 'cooling', 'sensor') OR d.id IN (SELECT device_id FROM power_sources WHERE device_id IS NOT NULL)
		OR d.id IN (SELECT device_id FROM room_objects WHERE device_id IS NOT NULL) ORDER BY d.name, d.id`)
	if err != nil {
		return nil, err
	}
	var units []*model.PlantUnit
	by := map[int64]*model.PlantUnit{}
	for rows.Next() {
		u := &model.PlantUnit{Objects: []int64{}, Sources: []model.PowerRef{}}
		if err := rows.Scan(&u.DeviceID, &u.Name, &u.Kind, &u.Status, &u.RackID, &u.RoomID); err != nil {
			rows.Close()
			return nil, err
		}
		// The UPS of a source that was recorded as another kind is a UPS here.
		if !slices.Contains([]string{"cooling", "sensor", "pdu"}, u.Kind) {
			u.Kind = "ups"
		}
		units, by[u.DeviceID] = append(units, u), u
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	// The room objects that stand for them, which say the room of one that is in no rack.
	rows, err = q.QueryContext(ctx, "SELECT id, room_id, device_id FROM room_objects WHERE device_id IS NOT NULL ORDER BY id")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, room, device int64
		if err := rows.Scan(&id, &room, &device); err != nil {
			rows.Close()
			return nil, err
		}
		if u := by[device]; u != nil {
			u.Objects = append(u.Objects, id)
			if u.RoomID == nil {
				u.RoomID = &room
			}
		}
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	rows, err = q.QueryContext(ctx, "SELECT id, name, device_id FROM power_sources WHERE device_id IS NOT NULL ORDER BY name, id")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var ref model.PowerRef
		var device int64
		if err := rows.Scan(&ref.ID, &ref.Name, &device); err != nil {
			rows.Close()
			return nil, err
		}
		ref.Level = "source"
		if u := by[device]; u != nil {
			u.Sources = append(u.Sources, ref)
		}
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	if roomID != 0 {
		units = slices.DeleteFunc(units, func(u *model.PlantUnit) bool { return u.RoomID == nil || *u.RoomID != roomID })
	}
	ids := make([]int64, len(units))
	for i, u := range units {
		ids[i] = u.DeviceID
	}
	facts, at, err := plantFacts(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	levels, seen, err := openLevels(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	out := &model.PlantList{Items: make([]model.PlantUnit, 0, len(units))}
	for _, u := range units {
		switch u.Kind {
		case "ups":
			u.UPS = upsOf(u.DeviceID, u.Name, facts[u.DeviceID], at[u.DeviceID])
		case "cooling":
			u.Cooling = coolingOf(facts[u.DeviceID], at[u.DeviceID])
		}
		u.Sensors = readingsOf(facts[u.DeviceID])
		u.Health = health.Worst(levels[u.DeviceID], seen[u.DeviceID], u.Status == "failed")
		out.Items = append(out.Items, *u)
	}
	return out, nil
}

// openLevels are the levels of the open faults of some devices that nobody has acknowledged, and
// whether each was read lately.
func openLevels(ctx context.Context, q querier, ids []int64) (map[int64][]string, map[int64]bool, error) {
	levels, seen := map[int64][]string{}, map[int64]bool{}
	if len(ids) == 0 {
		return levels, seen, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	in := "(" + marks(len(ids)) + ")"
	rows, err := q.QueryContext(ctx, "SELECT device_id, level FROM issues WHERE closed_at IS NULL AND acked_at IS NULL AND device_id IN "+in, args...)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var id int64
		var level string
		if err := rows.Scan(&id, &level); err != nil {
			rows.Close()
			return nil, nil, err
		}
		levels[id] = append(levels[id], level)
	}
	if err := closeRows(rows); err != nil {
		return nil, nil, err
	}
	fresh := seenSince()
	rows, err = q.QueryContext(ctx, "SELECT device_id, max(coalesce(ssh_seen_at, 0), coalesce(bmc_seen_at, 0), coalesce(snmp_seen_at, 0)) FROM device_now WHERE device_id IN "+in, args...)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var id int64
		var at model.Millis
		if err := rows.Scan(&id, &at); err != nil {
			rows.Close()
			return nil, nil, err
		}
		seen[id] = at >= fresh
	}
	return levels, seen, closeRows(rows)
}
