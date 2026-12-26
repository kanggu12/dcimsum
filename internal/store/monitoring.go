package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// How all machines are at once, by each of the two that watch them. Their systems say how busy they are and what they
// wait for; their BMCs how the hardware is, also of a machine that is off or whose system does not answer. Either is a
// list of its own with what that side knows.

// noteBMC keeps the summary of what a BMC says of its machine's hardware, for the page of all of them.
func noteBMC(ctx context.Context, tx *sql.Tx, deviceID int64, obs *Observation) error {
	each := func(key string) (rows []map[string]any, ok bool) {
		switch list := obs.Facts[key].(type) {
		case []map[string]any:
			return list, true
		case []any:
			for _, r := range list {
				if m, ok := r.(map[string]any); ok {
					rows = append(rows, m)
				}
			}
			return rows, true
		}
		return nil, false
	}
	word := func(m map[string]any, k string) string { s, _ := m[k].(string); return s }
	psus, readPSUs := each("bmc.psus")
	sensors, readSensors := each("bmc.sensors")
	if !readPSUs && !readSensors {
		return nil
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO bmc_now (device_id) VALUES (?) ON CONFLICT (device_id) DO NOTHING", deviceID); err != nil {
		return err
	}
	if readPSUs {
		all, ok, watts := 0, 0, 0.0
		for _, p := range psus {
			state := word(p, "state")
			if state == "absent" {
				continue
			}
			all++
			if state != "warning" && state != "critical" {
				ok++
			}
			w, _ := floatIn(p["capacity_watts"])
			watts += w
		}
		var most any
		if watts > 0 {
			most = watts
		}
		if _, err := tx.ExecContext(ctx, "UPDATE bmc_now SET psus = ?, psus_ok = ?, psu_watts = ? WHERE device_id = ?", all, ok, most, deviceID); err != nil {
			return err
		}
	}
	if !readSensors {
		return nil
	}
	fans, spin := 0, 0
	margin, at, name := math.Inf(1), 0.0, ""
	// The air that goes in has limits of its own and a place of its own on the page; it stands here only for a machine
	// that tells of nothing else.
	inside := slices.ContainsFunc(sensors, func(s map[string]any) bool {
		_, limited := floatIn(s["upper_critical"])
		return word(s, "kind") == "temperature" && limited && !reIntake.MatchString(word(s, "name"))
	})
	for _, s := range sensors {
		v, ok := floatIn(s["value"])
		if !ok {
			continue
		}
		bad := word(s, "status") == "warning" || word(s, "status") == "critical"
		switch word(s, "kind") {
		case "fan":
			fans++
			if v > 0 && !bad {
				spin++
			}
		case "temperature":
			if inside && reIntake.MatchString(word(s, "name")) {
				continue
			}
			// Against the maker's own limit: 80 degrees are much for the air and little for a processor.
			limit, ok := floatIn(s["upper_critical"])
			if !ok {
				limit, ok = floatIn(s["upper_warning"])
			}
			if ok && v > 0 && limit > 0 && limit < 200 && limit-v < margin {
				margin, at, name = limit-v, v, word(s, "name")
			}
		}
	}
	var left, read any
	if name != "" {
		left, read = round3(margin), at
	}
	_, err := tx.ExecContext(ctx, "UPDATE bmc_now SET fans = ?, fans_ok = ?, margin_c = ?, margin_sensor = ?, margin_at = ? WHERE device_id = ?", fans, spin, left, truncate(name, 200), read, deviceID)
	return err
}

// reIntake are the names of sensors of the air in front of a machine.
var reIntake = regexp.MustCompile(`(?i)inlet|intake|ambient`)

// SystemRow is a machine as its operating system says it is. Its numbers are null while it does not answer.
type SystemRow struct {
	ID          int64         `json:"id"`
	Name        string        `json:"name"`
	RackID      *int64        `json:"rack_id"`
	Rack        string        `json:"rack"`
	RoomID      *int64        `json:"room_id"`
	Room        string        `json:"room"`
	Role        string        `json:"role"`
	Answers     bool          `json:"answers" doc:"Its system answered the last time it was asked, within a day."`
	SeenAt      *model.Millis `json:"seen_at"`
	BootedAt    *model.Millis `json:"booted_at" doc:"When it started last."`
	CPU         *float64      `json:"cpu" doc:"Percent of its processors in use."`
	Load        *float64      `json:"load"`
	Memory      *float64      `json:"memory" doc:"Percent of its memory in use."`
	Disk        *float64      `json:"disk" doc:"Percent of its fullest file system in use, and disk_mount which one that is."`
	DiskMount   string        `json:"disk_mount"`
	GPU         *float64      `json:"gpu" doc:"Percent of its GPUs in use, averaged."`
	GPUMemory   *float64      `json:"gpu_memory"`
	GPUTemp     *float64      `json:"gpu_temp"`
	StallCPU    *float64      `json:"stall_cpu" doc:"Percent of the time in which something on it waited for a processor; for memory and for a disk in the next two."`
	StallMemory *float64      `json:"stall_memory"`
	StallIO     *float64      `json:"stall_io"`
	Rx          *float64      `json:"rx" doc:"Bytes a second that come in through all its ports."`
	Tx          *float64      `json:"tx"`
}

// BMCRow is a machine as its BMC says it is.
type BMCRow struct {
	ID         int64         `json:"id"`
	Name       string        `json:"name"`
	RackID     *int64        `json:"rack_id"`
	Rack       string        `json:"rack"`
	RoomID     *int64        `json:"room_id"`
	Room       string        `json:"room"`
	Answers    bool          `json:"answers" doc:"Its BMC answered the last time it was asked, within a day."`
	SeenAt     *model.Millis `json:"seen_at"`
	Power      string        `json:"power" enum:",on,off"`
	Health     string        `json:"health" doc:"The BMC's word for the whole machine: ok, warning, critical or empty."`
	Watts      *float64      `json:"watts"`
	SupplyW    *float64      `json:"supply_watts" doc:"What its power supplies can give together."`
	InletC     *float64      `json:"inlet_c"`
	PSUs       int64         `json:"psus"`
	PSUsOK     int64         `json:"psus_ok"`
	Fans       int64         `json:"fans"`
	FansOK     int64         `json:"fans_ok"`
	MarginC    *float64      `json:"margin_c" doc:"How many degrees the sensor nearest to the limit its maker set has left to it, with its name and what it read in the next two."`
	Sensor     string        `json:"sensor"`
	SensorC    *float64      `json:"sensor_c"`
	Model      string        `json:"model"`
	Firmware   string        `json:"firmware" doc:"The version of the BMC's own firmware."`
	BIOS       string        `json:"bios"`
	ClockAhead *float64      `json:"clock_ahead_seconds" doc:"By how much the BMC's clock is ahead of this server's."`
}

// placed is the SQL for where a device is, for the lists here.
const placedFrom = ` FROM devices d LEFT JOIN racks r ON r.id = d.rack_id LEFT JOIN rooms m ON m.id = ` + roomOf + ` LEFT JOIN device_now n ON n.device_id = d.id`

// Systems are the machines whose operating systems are read, by name, of one room when room is not 0.
func (s *Store) Systems(ctx context.Context, q querier, room int64) ([]SystemRow, error) {
	fresh := seenSince()
	where, args := "", []any{}
	if room != 0 {
		where, args = " AND m.id = ?", append(args, room)
	}
	rows, err := q.QueryContext(ctx, `SELECT d.id, d.name, d.rack_id, ifnull(r.name, ''), m.id, ifnull(m.name, ''), ifnull(o.name, ''), ifnull(n.ssh_ok, 0), n.ssh_seen_at, n.booted_at,
		n.cpu_busy, n.load_1m, n.memory_used, n.disk_used, ifnull(n.disk_mount, ''), n.gpu_busy, n.gpu_memory, n.gpu_temp, n.stall_cpu, n.stall_memory, n.stall_io, n.net_rx, n.net_tx`+placedFrom+`
		LEFT JOIN device_roles o ON o.id = d.role_id
		WHERE d.collect_enabled = 1 AND d.status <> 'planned' AND ifnull(d.host_ip, '') <> '' AND (n.ssh_seen_at IS NOT NULL OR d.snmp_enabled = 0)`+where, args...)
	if err != nil {
		return nil, err
	}
	out := []SystemRow{}
	for rows.Next() {
		var x SystemRow
		if err := rows.Scan(&x.ID, &x.Name, &x.RackID, &x.Rack, &x.RoomID, &x.Room, &x.Role, &x.Answers, &x.SeenAt, &x.BootedAt, &x.CPU, &x.Load, &x.Memory, &x.Disk, &x.DiskMount,
			&x.GPU, &x.GPUMemory, &x.GPUTemp, &x.StallCPU, &x.StallMemory, &x.StallIO, &x.Rx, &x.Tx); err != nil {
			rows.Close()
			return nil, err
		}
		if x.Answers = x.Answers && x.SeenAt != nil && *x.SeenAt >= fresh; !x.Answers {
			// What it said before it went silent is not how it is.
			x = SystemRow{ID: x.ID, Name: x.Name, RackID: x.RackID, Rack: x.Rack, RoomID: x.RoomID, Room: x.Room, Role: x.Role, SeenAt: x.SeenAt, BootedAt: x.BootedAt}
		}
		for _, v := range []*float64{x.CPU, x.Memory, x.Disk, x.GPU, x.GPUMemory, x.StallCPU, x.StallMemory, x.StallIO} {
			if v != nil {
				*v = math.Round(*v*10) / 10
			}
		}
		out = append(out, x)
	}
	sort.Slice(out, func(i, j int) bool { return model.NaturalLess(out[i].Name, out[j].Name) })
	return out, closeRows(rows)
}

// bmcFacts are the facts that BMCs shows as words. They are written into the query, as glanceKeys are, so that the index
// facts_bmc alone answers it: looked up one by one in the table, among rows that hold the lists of all parts, they were most
// of the 830 ms that 20,000 machines took.
const bmcFacts = `'bmc.power_state', 'bmc.health', 'bmc.system.model', 'bmc.firmware', 'bmc.bios.version', 'bmc.clock_offset_seconds'`

// BMCs are the machines whose BMCs are read, by name, of one room when room is not 0.
func (s *Store) BMCs(ctx context.Context, q querier, room int64) ([]BMCRow, error) {
	fresh := seenSince()
	where, args := "", []any{}
	if room != 0 {
		where, args = " AND m.id = ?", append(args, room)
	}
	rows, err := q.QueryContext(ctx, `SELECT d.id, d.name, d.rack_id, ifnull(r.name, ''), m.id, ifnull(m.name, ''), ifnull(n.bmc_ok, 0), n.bmc_seen_at,
		iif(n.power_from = 'bmc', n.power_watts, NULL), n.inlet_temp, b.psu_watts, ifnull(b.psus, 0), ifnull(b.psus_ok, 0), ifnull(b.fans, 0), ifnull(b.fans_ok, 0), b.margin_c, ifnull(b.margin_sensor, ''), b.margin_at`+placedFrom+`
		LEFT JOIN bmc_now b ON b.device_id = d.id
		WHERE d.collect_enabled = 1 AND d.status <> 'planned' AND ifnull(d.bmc_address, '') <> '' AND d.bmc_protocol <> 'none'`+where, args...)
	if err != nil {
		return nil, err
	}
	out := []BMCRow{}
	for rows.Next() {
		var x BMCRow
		if err := rows.Scan(&x.ID, &x.Name, &x.RackID, &x.Rack, &x.RoomID, &x.Room, &x.Answers, &x.SeenAt, &x.Watts, &x.InletC, &x.SupplyW, &x.PSUs, &x.PSUsOK, &x.Fans, &x.FansOK, &x.MarginC, &x.Sensor, &x.SensorC); err != nil {
			rows.Close()
			return nil, err
		}
		x.Answers = x.Answers && x.SeenAt != nil && *x.SeenAt >= fresh
		out = append(out, x)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return model.NaturalLess(out[i].Name, out[j].Name) })
	for some := range slices.Chunk(out, fillChunk) {
		if err := fillBMCWords(ctx, q, some); err != nil {
			return nil, err
		}
	}
	for i := range out {
		if x := &out[i]; !x.Answers {
			// What it is stays as it was; how it is nobody knows.
			x.Watts, x.InletC, x.MarginC, x.Sensor, x.SensorC, x.Fans, x.FansOK, x.PSUs, x.PSUsOK = nil, nil, nil, "", nil, 0, 0, 0, 0
		} else if x.Power == "off" {
			// Its fans rest, and the sensors that say anything say how warm the room is.
			x.Fans, x.FansOK, x.MarginC, x.Sensor, x.SensorC = 0, 0, nil, "", nil
		}
	}
	return out, nil
}

// fillBMCWords adds the facts of bmcFacts, of at most fillChunk machines.
func fillBMCWords(ctx context.Context, q querier, list []BMCRow) error {
	ids, pos := make([]any, len(list)), make(map[int64]int, len(list))
	for i := range list {
		ids[i], pos[list[i].ID] = list[i].ID, i
	}
	rows, err := q.QueryContext(ctx, "SELECT device_id, key, value FROM facts WHERE device_id IN ("+marks(len(ids))+") AND key IN ("+bmcFacts+")", ids...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var key string
		var value sql.NullString
		if err := rows.Scan(&id, &key, &value); err != nil {
			rows.Close()
			return err
		}
		x := &list[pos[id]]
		switch key {
		case "bmc.system.model":
			x.Model = plainFact(value)
		case "bmc.firmware":
			x.Firmware = plainFact(value)
		case "bmc.bios.version":
			x.BIOS = plainFact(value)
		}
		// How it is nobody knows of one that does not answer.
		if !x.Answers {
			continue
		}
		switch key {
		case "bmc.power_state":
			x.Power = plainFact(value)
		case "bmc.health":
			x.Health = plainFact(value)
		case "bmc.clock_offset_seconds":
			var ahead float64
			if _, err := fmt.Sscan(value.String, &ahead); err == nil {
				x.ClockAhead = &ahead
			}
		}
	}
	return closeRows(rows)
}

// EventsGraph is how many entries there were in each step of a time, by how bad they are.
type EventsGraph struct {
	From     model.Millis `json:"from"`
	To       model.Millis `json:"to"`
	Step     int64        `json:"step"`
	Count    int          `json:"count"`
	Critical []int        `json:"critical" nullable:"false"`
	Warning  []int        `json:"warning" nullable:"false"`
	Info     []int        `json:"info" nullable:"false"`
}

// GetEventsGraph counts what happened over a time, of what f selects.
func (s *Store) GetEventsGraph(ctx context.Context, q querier, f EventFilter, from, to model.Millis) (*EventsGraph, error) {
	step := steps[len(steps)-1]
	for _, st := range steps {
		if st >= 600_000 && int64(to-from)/st < issueColumns {
			step = st
			break
		}
	}
	zone, err := zoneAhead(ctx, q, to)
	if err != nil {
		return nil, err
	}
	start := startOf(int64(from), step, zone)
	g := &EventsGraph{From: model.Millis(start), To: to, Step: step, Count: stepsTo(start, to, step)}
	g.Critical, g.Warning, g.Info = make([]int, g.Count), make([]int, g.Count), make([]int, g.Count)
	first := model.Millis(start)
	f.From, f.To, f.Before = &first, &to, 0
	where, args := f.where()
	of := eventFrom
	if f.RoomID == 0 && f.RackID == 0 && strings.TrimSpace(f.Q) == "" {
		// Counted from the index alone.
		of = " FROM device_events e"
	}
	rows, err := q.QueryContext(ctx, "SELECT (e.at - ?) - (e.at - ?) % ? AS since, e.level, count(*)"+of+where+" GROUP BY since, e.level", append([]any{start, start, step}, args...)...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var since int64
		var n int
		var level string
		if err := rows.Scan(&since, &level, &n); err != nil {
			rows.Close()
			return nil, err
		}
		i := int(since / step)
		if i < 0 || i >= g.Count {
			continue
		}
		switch level {
		case "critical":
			g.Critical[i] += n
		case "warning":
			g.Warning[i] += n
		default:
			g.Info[i] += n
		}
	}
	return g, closeRows(rows)
}

// portsCarry is what went through all the ports of a machine, in bytes a second: its own ones, and not a bond or a VLAN
// that is made of them, whose traffic is theirs counted again. Where all are of that kind they are all there is.
func portsCarry(obs *Observation) (rx, tx *float64) {
	kinds := map[string]string{}
	told := false
	list, _ := obs.Facts["net.interfaces"].([]any)
	for _, r := range list {
		m, _ := r.(map[string]any)
		name, _ := m["name"].(string)
		kinds[name], _ = m["kind"].(string)
		told = told || kinds[name] != ""
	}
	sum := func(own bool) {
		ports, _ := obs.Facts["net.traffic"].([]any)
		for _, p := range ports {
			m, _ := p.(map[string]any)
			name, _ := m["name"].(string)
			made := madeOf.MatchString(name)
			if kind, ok := kinds[name]; ok && told {
				made = kind != "" && (kind != "ipoib" || strings.Contains(name, "."))
			}
			if own && made {
				continue
			}
			in, _ := floatIn(m["rx_bytes_per_sec"])
			out, _ := floatIn(m["tx_bytes_per_sec"])
			if rx == nil {
				rx, tx = new(float64), new(float64)
			}
			*rx += in
			*tx += out
		}
	}
	if sum(true); rx == nil {
		sum(false)
	}
	return rx, tx
}

// madeOf are the usual names of ports made of others, for a short read, which does not list what each port is. The
// pages go by the same (web/src/lib/traffic.ts).
var madeOf = regexp.MustCompile(`(?i)^(bond|team|br|ovs|vlan)\d|^[^.]*[a-z][^.]*\.\d+$`)

// plainFact is the text of a fact that is a word, empty for one that is not there.
func plainFact(v sql.NullString) string {
	var s string
	if v.Valid {
		_ = json.Unmarshal([]byte(v.String), &s)
	}
	return s
}

// Reads is how many devices were read lately: in each step of the last minute those that were read last in it.
type Reads struct {
	Step    int64        `json:"step" doc:"How long a step is, in milliseconds."`
	Counts  []int64      `json:"counts" nullable:"false" doc:"How many devices were read in each step, the last of which ends now. One that was read twice counts where it was read last."`
	Devices int64        `json:"devices" doc:"How many devices were read in that minute."`
	Last    []ReadDevice `json:"last" nullable:"false" doc:"The devices that were read last, the newest first."`
}

// ReadDevice is a device and when it was read.
type ReadDevice struct {
	ID   int64        `json:"id"`
	Name string       `json:"name"`
	At   model.Millis `json:"at"`
}

const (
	readStep  = 2500
	readSteps = 24
	// readNames is how many of them are named.
	readNames = 8
)

// LastReads is the minute until now.
func (s *Store) LastReads(ctx context.Context, q querier, now model.Millis) (*Reads, error) {
	from := now - readStep*readSteps
	rows, err := q.QueryContext(ctx, `SELECT d.id, d.name, max(ifnull(n.ssh_seen_at, 0), ifnull(n.bmc_seen_at, 0), ifnull(n.snmp_seen_at, 0)) AS seen
		FROM device_now n JOIN devices d ON d.id = n.device_id
		WHERE n.ssh_seen_at > ? OR n.bmc_seen_at > ? OR n.snmp_seen_at > ? ORDER BY seen DESC, d.id`, from, from, from)
	if err != nil {
		return nil, err
	}
	r := &Reads{Step: readStep, Counts: make([]int64, readSteps), Last: []ReadDevice{}}
	for rows.Next() {
		var d ReadDevice
		if err := rows.Scan(&d.ID, &d.Name, &d.At); err != nil {
			rows.Close()
			return nil, err
		}
		// One of a server whose clock is ahead was read now.
		r.Counts[max(0, min(readSteps-1, int((d.At-from)/readStep)))]++
		r.Devices++
		if len(r.Last) < readNames {
			r.Last = append(r.Last, d)
		}
	}
	return r, closeRows(rows)
}

// Activity is what the lights on the front of a device go by, besides how busy it is: what goes through its ports, and
// which of a switch's have a link.
type Activity struct {
	DeviceID int64    `json:"device_id"`
	Traffic  *float64 `json:"traffic" doc:"Bytes per second, in and out of all ports together; null where nothing says so."`
	Links    string   `json:"links,omitempty" doc:"Of a switch, its ports in the order of their names: 1 for one with a link, 0 for one without."`
}

// RackActivity is that of the devices in a rack that answer.
func (s *Store) RackActivity(ctx context.Context, q querier, rackID int64) ([]Activity, error) {
	since := seenSince()
	rows, err := q.QueryContext(ctx, `SELECT d.id, d.kind, f.key, f.value FROM devices d JOIN device_now n ON n.device_id = d.id
		JOIN facts f ON f.device_id = d.id AND (f.key = 'net.traffic' OR d.kind = 'switch' AND f.key IN ('net.interfaces', 'switch.ports'))
		WHERE d.rack_id = ? AND (n.ssh_ok = 1 AND n.ssh_seen_at >= ? OR n.snmp_ok = 1 AND n.snmp_seen_at >= ?) ORDER BY d.id`, rackID, since, since)
	if err != nil {
		return nil, err
	}
	type table = []map[string]any
	out := []Activity{}
	said := map[int64]map[string]table{}
	for rows.Next() {
		var id int64
		var kind, key, value string
		if err := rows.Scan(&id, &kind, &key, &value); err != nil {
			rows.Close()
			return nil, err
		}
		if said[id] == nil {
			said[id] = map[string]table{}
			out = append(out, Activity{DeviceID: id})
		}
		var list table
		// What is not a table, from an older server, says nothing.
		if json.Unmarshal([]byte(value), &list) == nil {
			said[id][key] = list
		}
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	for i := range out {
		of := said[out[i].DeviceID]
		// What is made of other ports would count what goes through those once more.
		made := map[string]bool{}
		up := map[string]bool{}
		for _, r := range of["net.interfaces"] {
			name, _ := r["name"].(string)
			kind, _ := r["kind"].(string)
			made[name] = kind != "" && !socket(name, kind)
			up[name] = r["state"] == "up"
		}
		for _, r := range of["net.traffic"] {
			name, _ := r["name"].(string)
			if made[name] {
				continue
			}
			for _, way := range []string{"rx_bytes_per_sec", "tx_bytes_per_sec"} {
				if v, ok := r[way].(float64); ok {
					if out[i].Traffic == nil {
						out[i].Traffic = new(float64)
					}
					*out[i].Traffic += v
				}
			}
		}
		var ports []string
		for _, r := range of["switch.ports"] {
			if name, _ := r["port"].(string); name != "" && !made[name] {
				ports = append(ports, name)
			}
		}
		slices.SortFunc(ports, naturalCompare)
		links := make([]byte, len(ports))
		for k, name := range ports {
			links[k] = '0'
			if up[name] {
				links[k] = '1'
			}
		}
		out[i].Links = string(links)
	}
	return out, nil
}
