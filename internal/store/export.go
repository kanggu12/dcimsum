package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Reads for /metrics: every device in one pass, every rack, and the few numbers about the server
// itself.

// DeviceMetrics is a device as /metrics gives it. A reading is nil when there is none, and when
// the way it comes by failed the last time or is a day old: a graph of a machine that is gone
// would otherwise go on as a straight line at its last value.
type DeviceMetrics struct {
	ID                 int64
	Name, Kind, Status string
	Site, Room, Rack   string
	// Team is whose it is, empty for nobody's.
	Team string
	// Health is ok, warning, critical or unknown, as the lists show it; Issues counts the open
	// faults, acknowledged or not.
	Health                 string
	Issues                 int64
	SSHSeenAt, BMCSeenAt   *model.Millis
	SNMPSeenAt             *model.Millis
	CPUBusy, Load, Memory  *float64
	Disk, CPUTemp          *float64
	GPUBusy, GPUMemory     *float64
	GPUTemp, Watts, InletC *float64
}

// AllDeviceMetrics is every device for /metrics, by name.
func (s *Store) AllDeviceMetrics(ctx context.Context, q querier) ([]DeviceMetrics, error) {
	type faults struct{ open, critical, warning int64 }
	found := map[int64]faults{}
	rows, err := q.QueryContext(ctx, `SELECT device_id, count(*), count(iif(acked_at IS NULL AND level = 'critical', 1, NULL)), count(iif(acked_at IS NULL AND level = 'warning', 1, NULL))
		FROM issues WHERE closed_at IS NULL AND device_id IS NOT NULL GROUP BY device_id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var f faults
		if err := rows.Scan(&id, &f.open, &f.critical, &f.warning); err != nil {
			rows.Close()
			return nil, err
		}
		found[id] = f
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	rows, err = q.QueryContext(ctx, `SELECT d.id, d.name, d.kind, d.status, ifnull(s.name, ''), ifnull(m.name, ''), ifnull(r.name, ''), ifnull(t.name, ''), n.ssh_seen_at, n.bmc_seen_at, n.snmp_seen_at, ifnull(n.ssh_ok, 0), ifnull(n.bmc_ok, 0),
		n.cpu_busy, n.load_1m, n.memory_used, n.disk_used, n.cpu_temp, n.gpu_busy, n.gpu_memory, n.gpu_temp, iif(n.power_ok = 1 AND n.power_seen_at >= ?, n.power_watts, NULL), n.inlet_temp
		FROM devices d LEFT JOIN device_now n ON n.device_id = d.id LEFT JOIN racks r ON r.id = d.rack_id LEFT JOIN rooms m ON m.id = `+roomOf+`
		LEFT JOIN sites s ON s.id = m.site_id LEFT JOIN teams t ON t.id = `+ofTeam+` ORDER BY d.name`, seenSince())
	if err != nil {
		return nil, err
	}
	fresh := seenSince()
	recent := func(at *model.Millis) bool { return at != nil && *at >= fresh }
	out := []DeviceMetrics{}
	for rows.Next() {
		var d DeviceMetrics
		var ssh, bmc bool
		if err := rows.Scan(&d.ID, &d.Name, &d.Kind, &d.Status, &d.Site, &d.Room, &d.Rack, &d.Team, &d.SSHSeenAt, &d.BMCSeenAt, &d.SNMPSeenAt, &ssh, &bmc,
			&d.CPUBusy, &d.Load, &d.Memory, &d.Disk, &d.CPUTemp, &d.GPUBusy, &d.GPUMemory, &d.GPUTemp, &d.Watts, &d.InletC); err != nil {
			rows.Close()
			return nil, err
		}
		if !ssh || !recent(d.SSHSeenAt) {
			d.CPUBusy, d.Load, d.Memory, d.Disk, d.CPUTemp, d.GPUBusy, d.GPUMemory, d.GPUTemp = nil, nil, nil, nil, nil, nil, nil, nil
		}
		if !bmc || !recent(d.BMCSeenAt) {
			d.InletC = nil
		}
		f := found[d.ID]
		d.Issues = f.open
		var levels []string
		switch {
		case f.critical > 0:
			levels = []string{health.Critical}
		case f.warning > 0:
			levels = []string{health.Warning}
		}
		d.Health = health.Worst(levels, recent(d.SSHSeenAt) || recent(d.BMCSeenAt) || recent(d.SNMPSeenAt), d.Status == "failed")
		out = append(out, d)
	}
	return out, closeRows(rows)
}

// plantMetrics are the facts of PDUs, UPSes and cooling units that /metrics gives.
var plantMetrics = []string{"pdu.power_watts", "pdu.current_amps", "ups.charge_pct", "ups.load_pct", "ups.runtime_seconds", "ups.on_battery", "ups.output_watts", "ups.input_watts",
	"cooling.supply_c", "cooling.return_c", "cooling.inlet_c", "cooling.fan_pct", "cooling.output_watts", "cooling.leak", "cooling.humidity_pct", "ups.battery_replace", "ups.temperature_c"}

// partMetrics are the tables of their parts that it gives as well: the phases and breakers of a PDU, and the
// sensors of the room.
var partMetrics = []string{"pdu.loads", "env.sensors"}

// PlantLoad is a phase or a breaker of a PDU for /metrics, and RoomSensor a sensor of the room.
type (
	PlantLoad struct {
		Name    string   `json:"name"`
		Kind    string   `json:"kind"`
		Amps    *float64 `json:"current_amps"`
		Rated   *float64 `json:"rated_amps"`
		Percent *float64 `json:"load_percent"`
	}
	RoomSensor struct {
		Name   string   `json:"name"`
		Kind   string   `json:"kind"`
		Value  *float64 `json:"value"`
		State  string   `json:"state"`
		Status string   `json:"status"`
	}
)

// PlantMetrics is a PDU, a UPS, a cooling unit or a sensor as /metrics gives it: what it said the last time, by the
// key of the fact, a yes as 1 and a no as 0. Of one that does not answer there is nothing.
type PlantMetrics struct {
	Name, Kind string
	Values     map[string]float64
	// RatedW is what a PDU can give, nil when its label is not recorded.
	RatedW *float64
	Loads  []PlantLoad
	Room   []RoomSensor
}

// AllPlantMetrics is every PDU, UPS, cooling unit and sensor for /metrics, by name.
func (s *Store) AllPlantMetrics(ctx context.Context, q querier) ([]PlantMetrics, error) {
	args := []any{seenSince()}
	keys := slices.Concat(plantMetrics, partMetrics)
	for _, k := range keys {
		args = append(args, k)
	}
	rows, err := q.QueryContext(ctx, `SELECT d.id, d.name, d.kind, d.pdu_volts, d.pdu_amps, d.pdu_phases, meter.key, meter.value FROM devices d
		LEFT JOIN device_now n ON n.device_id = d.id AND n.snmp_ok = 1 AND n.snmp_seen_at >= ?
		LEFT JOIN facts meter ON meter.device_id = n.device_id AND meter.observed_at >= n.snmp_seen_at AND meter.key IN (`+marks(len(keys))+`)
		WHERE d.kind IN ('pdu', 'ups', 'cooling', 'sensor') ORDER BY d.name, d.id`, args...)
	if err != nil {
		return nil, err
	}
	out := []PlantMetrics{}
	var last int64
	for rows.Next() {
		var id int64
		var p PlantMetrics
		var in model.DeviceInput
		var key, value sql.NullString
		if err := rows.Scan(&id, &p.Name, &p.Kind, &in.PDUVolts, &in.PDUAmps, &in.PDUPhases, &key, &value); err != nil {
			rows.Close()
			return nil, err
		}
		if id != last {
			p.Values, p.RatedW = map[string]float64{}, ratedWatts(&in)
			out, last = append(out, p), id
		}
		switch key.String {
		case "pdu.loads":
			_ = json.Unmarshal([]byte(value.String), &out[len(out)-1].Loads)
			continue
		case "env.sensors":
			_ = json.Unmarshal([]byte(value.String), &out[len(out)-1].Room)
			continue
		}
		var v any
		if !key.Valid || json.Unmarshal([]byte(value.String), &v) != nil {
			continue
		}
		switch v := v.(type) {
		case float64:
			out[len(out)-1].Values[key.String] = v
		case bool:
			n := 0.0
			if v {
				n = 1
			}
			out[len(out)-1].Values[key.String] = n
		}
	}
	return out, closeRows(rows)
}

// RackMetrics is a rack as /metrics gives it.
type RackMetrics struct {
	Site, Room, Rack string
	// Watts is what it draws: what its PDUs measure when all of them do, or else its devices added up.
	Watts *float64
	// LimitW is the power it may draw, nil when nobody has said.
	LimitW *int64
	// Units is its height and Used how many of them are in use, counted as the rack list does.
	Units, Used int64
	// Reserved is how many units are reserved and hold no device yet.
	Reserved int64
	// MaxKG is the weight it may hold, nil when nobody has said, and KG what the devices in it with a
	// weight weigh together, nil when none has one. Without counts the devices that have none.
	MaxKG, KG *float64
	Without   int64
}

// AllRackMetrics is every rack for /metrics, by site, room and name.
func (s *Store) AllRackMetrics(ctx context.Context, q querier) ([]RackMetrics, error) {
	used, err := unitsUsed(ctx, q, "")
	if err != nil {
		return nil, err
	}
	kept, err := reservedIn(ctx, q, 0)
	if err != nil {
		return nil, err
	}
	heavy, err := rackWeights(ctx, q, "")
	if err != nil {
		return nil, err
	}
	draws, err := rackDraws(ctx, q, 0, answering)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT r.id, s.name, m.name, r.name, r.power_budget_w, r.height_u, r.max_weight_kg
		FROM racks r JOIN rooms m ON m.id = r.room_id JOIN sites s ON s.id = m.site_id ORDER BY s.name, m.name, r.name`)
	if err != nil {
		return nil, err
	}
	out := []RackMetrics{}
	for rows.Next() {
		var id int64
		var r RackMetrics
		if err := rows.Scan(&id, &r.Site, &r.Room, &r.Rack, &r.LimitW, &r.Units, &r.MaxKG); err != nil {
			rows.Close()
			return nil, err
		}
		r.Used, r.Reserved, r.KG, r.Without = used[id], kept[id].units, heavy[id].kg, heavy[id].without
		if d := draws[id]; d != nil {
			r.Watts = &d.watts
		}
		out = append(out, r)
	}
	return out, closeRows(rows)
}

// ServerMetrics are the server's own numbers.
type ServerMetrics struct {
	// JobsQueued and JobsRunning are the jobs that are not done, AlertsWaiting the messages
	// still to be sent.
	JobsQueued, JobsRunning, AlertsWaiting int64
	// Issues counts the open faults by kind and level.
	Issues map[[2]string]int64
}

// GetServerMetrics reads the server's own numbers.
func (s *Store) GetServerMetrics(ctx context.Context, q querier) (*ServerMetrics, error) {
	v := &ServerMetrics{Issues: map[[2]string]int64{}}
	if err := q.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM jobs WHERE state = 'queued'), (SELECT count(*) FROM jobs WHERE state = 'running'),
		(SELECT count(*) FROM alert_sends WHERE state = 'waiting')`).Scan(&v.JobsQueued, &v.JobsRunning, &v.AlertsWaiting); err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, "SELECT code, level, count(*) FROM issues WHERE closed_at IS NULL GROUP BY code, level")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k [2]string
		var n int64
		if err := rows.Scan(&k[0], &k[1], &n); err != nil {
			rows.Close()
			return nil, err
		}
		v.Issues[k] = n
	}
	return v, closeRows(rows)
}
