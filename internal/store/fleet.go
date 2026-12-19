package store

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/drift"
)

// FleetDevice is a device in a comparison of devices, with where it stands.
type FleetDevice struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Status   string `json:"status" enum:"active,planned,staged,offline,decommissioning,failed"`
	RoomName string `json:"room_name"`
	RackName string `json:"rack_name"`
	Position *int64 `json:"position_u"`
}

// Duplicate is a serial or a hostname that more than one device has: one machine recorded twice, a
// board moved between two, or a system copied with its name.
type Duplicate struct {
	Kind    string            `json:"kind" enum:"serial,hostname"`
	Value   string            `json:"value"`
	Devices []DuplicateDevice `json:"devices" nullable:"false"`
}

// DuplicateDevice is a device that has it.
type DuplicateDevice struct {
	FleetDevice
	// From is who says so: the record, the operating system or the BMC.
	From []string `json:"from" nullable:"false" enum:"record,ssh,bmc"`
}

// Outlier is a device that is not like the others of its role and model in one thing.
type Outlier struct {
	Device FleetDevice `json:"device"`
	Role   string      `json:"role" doc:"The role of its group; empty for devices without one."`
	Model  string      `json:"model"`
	// Key is the fact, by its name in the catalog (/facts), which has its type and unit.
	Key   string `json:"key"`
	Value any    `json:"value"`
	Usual any    `json:"usual" doc:"What most of the group has."`
	Same  int    `json:"same" doc:"How many devices of the group have the usual value."`
	Of    int    `json:"of" doc:"How many devices of the group say anything."`
}

// fleetRow is what both comparisons read of every device.
type fleetRow struct {
	FleetDevice
	role, model, host, serial string
}

// fleet reads every device, by name.
func (s *Store) fleet(ctx context.Context, q querier) ([]fleetRow, map[int64]*fleetRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT d.id, d.name, d.status, ifnull(m.name, ''), ifnull(r.name, ''), d.position_u, ifnull(o.name, ''),
		d.recorded_model, d.recorded_hostname, d.recorded_serial
		FROM devices d LEFT JOIN racks r ON r.id = d.rack_id LEFT JOIN rooms m ON m.id = r.room_id LEFT JOIN device_roles o ON o.id = d.role_id`)
	if err != nil {
		return nil, nil, err
	}
	var out []fleetRow
	for rows.Next() {
		var d fleetRow
		if err := rows.Scan(&d.ID, &d.Name, &d.Status, &d.RoomName, &d.RackName, &d.Position, &d.role, &d.model, &d.host, &d.serial); err != nil {
			rows.Close()
			return nil, nil, err
		}
		out = append(out, d)
	}
	if err := closeRows(rows); err != nil {
		return nil, nil, err
	}
	slices.SortFunc(out, func(a, b fleetRow) int { return naturalCompare(a.Name, b.Name) })
	byID := make(map[int64]*fleetRow, len(out))
	for i := range out {
		byID[out[i].ID] = &out[i]
	}
	return out, byID, nil
}

// factsOf calls fn with every fact of a query that gives a device, a key and a value.
func factsOf(ctx context.Context, q querier, query string, fn func(id int64, key string, v any)) error {
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var key, raw string
		if err := rows.Scan(&id, &key, &raw); err != nil {
			rows.Close()
			return err
		}
		var v any
		if json.Unmarshal([]byte(raw), &v) == nil && v != nil && v != "" {
			fn(id, key, v)
		}
	}
	return closeRows(rows)
}

// identityFacts is the query of the facts that name a machine. The keys are those of the index
// facts_search, written out as glanceKeys are, so that the index alone answers it.
const identityFacts = `SELECT device_id, key, value FROM facts
	WHERE key IN ('os.hostname', 'os.fqdn', 'system.serial', 'bmc.system.serial', 'system.product')`

// Duplicates lists the serials and hostnames that more than one device has.
func (s *Store) Duplicates(ctx context.Context, q querier) ([]Duplicate, error) {
	devs, byID, err := s.fleet(ctx, q)
	if err != nil {
		return nil, err
	}
	named := make([]drift.Named, len(devs))
	at := make(map[int64]int, len(devs))
	for i, d := range devs {
		at[d.ID] = i
		named[i] = drift.Named{ID: d.ID, Serials: map[string]string{"record": d.serial}, Hosts: map[string]string{"record": d.host}}
	}
	err = factsOf(ctx, q, identityFacts, func(id int64, key string, v any) {
		i, ok := at[id]
		text, isText := v.(string)
		if !ok || !isText {
			return
		}
		switch key {
		case "system.serial":
			named[i].Serials["ssh"] = text
		case "bmc.system.serial":
			named[i].Serials["bmc"] = text
		case "os.hostname", "os.fqdn":
			// The one with a domain says more.
			if len(text) > len(named[i].Hosts["ssh"]) && !strings.HasPrefix(strings.ToLower(text), "localhost") {
				named[i].Hosts["ssh"] = text
			}
		}
	})
	if err != nil {
		return nil, err
	}
	out := []Duplicate{}
	for _, t := range drift.Twins(named) {
		d := Duplicate{Kind: t.Kind, Value: t.Value, Devices: []DuplicateDevice{}}
		for _, on := range t.On {
			d.Devices = append(d.Devices, DuplicateDevice{byID[on.ID].FleetDevice, on.How})
		}
		out = append(out, d)
	}
	return out, nil
}

// fleetFacts is the query of the facts compared within a group, answered by the index facts_fleet.
const fleetFacts = `SELECT device_id, key, value FROM facts
	WHERE key IN ('kernel.release', 'os.name', 'bios.version', 'bmc.bios.version', 'gpu.driver_version', 'memory.total_bytes')`

// compared are the facts an outlier can differ in, in the order they are listed.
var compared = []string{"os.name", "kernel.release", "bios.version", "gpu.driver_version", "memory.total_bytes"}

// Outliers lists the devices that differ from the others of their role and model in the operating
// system, the kernel, the BIOS, the GPU driver or the memory.
func (s *Store) Outliers(ctx context.Context, q querier) ([]Outlier, error) {
	devs, byID, err := s.fleet(ctx, q)
	if err != nil {
		return nil, err
	}
	// A device nobody wrote a model for goes by the one it says.
	if err := factsOf(ctx, q, identityFacts, func(id int64, key string, v any) {
		if d := byID[id]; d != nil && key == "system.product" && strings.TrimSpace(d.model) == "" {
			d.model, _ = v.(string)
		}
	}); err != nil {
		return nil, err
	}
	members := make([]drift.Member, 0, len(devs))
	at := make(map[int64]int, len(devs))
	for _, d := range devs {
		if strings.TrimSpace(d.model) == "" {
			continue
		}
		at[d.ID] = len(members)
		members = append(members, drift.Member{ID: d.ID, Group: strings.ToLower(d.role + "\x00" + strings.TrimSpace(d.model)), Values: map[string]any{}})
	}
	if err := factsOf(ctx, q, fleetFacts, func(id int64, key string, v any) {
		i, ok := at[id]
		if !ok {
			return
		}
		// The BIOS the BMC says stands in for a device that is not read over SSH.
		if key == "bmc.bios.version" {
			if key = "bios.version"; members[i].Values[key] != nil {
				return
			}
		}
		// A list or a table has no business under these keys, and could not be counted.
		switch v.(type) {
		case string, float64:
			members[i].Values[key] = v
		}
	}); err != nil {
		return nil, err
	}
	out := []Outlier{}
	for _, o := range drift.Odds(members, compared) {
		d := byID[o.ID]
		out = append(out, Outlier{Device: d.FleetDevice, Role: d.role, Model: strings.TrimSpace(d.model), Key: o.Key, Value: o.Value, Usual: o.Usual, Same: o.Same, Of: o.Of})
	}
	// The devices of a group together, and what one device differs in together.
	slices.SortStableFunc(out, func(a, b Outlier) int {
		return cmp.Or(naturalCompare(a.Role, b.Role), naturalCompare(a.Model, b.Model), naturalCompare(a.Device.Name, b.Device.Name))
	})
	return out, nil
}
