package store

import (
	"context"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Reads for /metrics: every device in one pass, and the few numbers about the server itself.

// DeviceMetrics is a device as /metrics gives it. A reading is nil when there is none, and when
// the way it comes by failed the last time or is a day old: a graph of a machine that is gone
// would otherwise go on as a straight line at its last value.
type DeviceMetrics struct {
	ID                             int64
	Name, Kind, Status, Room, Rack string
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
	rows, err := q.QueryContext(ctx, `SELECT device_id, count(*), sum(acked_at IS NULL AND level = 'critical'), sum(acked_at IS NULL AND level = 'warning')
		FROM issues WHERE closed_at IS NULL GROUP BY device_id`)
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
	rows, err = q.QueryContext(ctx, `SELECT d.id, d.name, d.kind, d.status, ifnull(m.name, ''), ifnull(r.name, ''), n.ssh_seen_at, n.bmc_seen_at, n.snmp_seen_at, ifnull(n.ssh_ok, 0), ifnull(n.bmc_ok, 0),
		n.cpu_busy, n.load_1m, n.memory_used, n.disk_used, n.cpu_temp, n.gpu_busy, n.gpu_memory, n.gpu_temp, n.power_watts, n.inlet_temp
		FROM devices d LEFT JOIN device_now n ON n.device_id = d.id LEFT JOIN racks r ON r.id = d.rack_id LEFT JOIN rooms m ON m.id = r.room_id ORDER BY d.name`)
	if err != nil {
		return nil, err
	}
	fresh := seenSince()
	recent := func(at *model.Millis) bool { return at != nil && *at >= fresh }
	out := []DeviceMetrics{}
	for rows.Next() {
		var d DeviceMetrics
		var ssh, bmc bool
		if err := rows.Scan(&d.ID, &d.Name, &d.Kind, &d.Status, &d.Room, &d.Rack, &d.SSHSeenAt, &d.BMCSeenAt, &d.SNMPSeenAt, &ssh, &bmc,
			&d.CPUBusy, &d.Load, &d.Memory, &d.Disk, &d.CPUTemp, &d.GPUBusy, &d.GPUMemory, &d.GPUTemp, &d.Watts, &d.InletC); err != nil {
			rows.Close()
			return nil, err
		}
		if !ssh || !recent(d.SSHSeenAt) {
			d.CPUBusy, d.Load, d.Memory, d.Disk, d.CPUTemp, d.GPUBusy, d.GPUMemory, d.GPUTemp = nil, nil, nil, nil, nil, nil, nil, nil
		}
		if !bmc || !recent(d.BMCSeenAt) {
			d.Watts, d.InletC = nil, nil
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
