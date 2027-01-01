package store

import (
	"context"
	"encoding/json"

	"github.com/kanggu12/dcimsum/internal/masking"
	"github.com/kanggu12/dcimsum/internal/model"
)

// ourWords are the queries for what the installation calls its things: what each finds, what it is called when it is
// masked, and whether the column holds a list in JSON.
var ourWords = []struct {
	kind  masking.Kind
	as    string
	list  bool
	query string
}{
	{masking.Name, "host", false, "SELECT name FROM devices UNION SELECT recorded_hostname FROM devices UNION SELECT name FROM ip_reservations UNION SELECT hostname FROM cluster_nodes UNION SELECT name FROM cluster_nodes UNION SELECT host FROM access_path_hops UNION SELECT host FROM gateways UNION SELECT name FROM servers UNION SELECT device_name FROM rack_reservations UNION SELECT name FROM disposals UNION SELECT device_name FROM rma_items UNION SELECT name FROM energy_meters UNION SELECT name FROM reliability_devices UNION SELECT name FROM rca_things UNION SELECT device_name FROM rca_issues UNION SELECT device_name FROM rca_entries"},
	// What the devices call themselves, and what their neighbours call them.
	{masking.Name, "host", true, "SELECT DISTINCT value FROM facts WHERE key IN ('os.hostname', 'os.fqdn')"},
	{masking.Name, "host", false, "SELECT DISTINCT system_name FROM observed_neighbors"},
	// The machines that a scan found or that were seen at a rack, which are not on record, or not yet.
	{masking.Name, "host", false, "SELECT hostname FROM scan_finds UNION SELECT name FROM scan_finds UNION SELECT name FROM rack_check_items UNION SELECT mail_host FROM alert_channels"},
	{masking.Serial, "", false, "SELECT serial FROM scan_finds UNION SELECT serial FROM rack_check_items"},
	// What went back to its maker and what left, which a log may still name.
	{masking.Serial, "", false, "SELECT serial FROM disposals UNION SELECT asset_tag FROM disposals UNION SELECT serial FROM disposal_disks UNION SELECT device_serial FROM rma_items UNION SELECT asset_tag FROM rma_items UNION SELECT serial FROM rma_items UNION SELECT new_serial FROM rma_items"},
	{masking.Serial, "", false, "SELECT recorded_serial FROM devices UNION SELECT asset_tag FROM devices"},
	{masking.Serial, "", true, "SELECT DISTINCT value FROM facts WHERE key IN ('system.serial', 'chassis.serial', 'baseboard.serial', 'bmc.system.serial', 'bmc.chassis.serial', 'bmc.board.serial')"},
	{masking.Address, "", false, "SELECT host_ip FROM devices UNION SELECT bmc_address FROM devices UNION SELECT snmp_address FROM devices UNION SELECT address FROM ip_reservations"},
	{masking.Name, "site", false, "SELECT name FROM sites UNION SELECT site FROM reliability_devices"},
	{masking.Name, "room", false, "SELECT name FROM rooms UNION SELECT name FROM place_groups UNION SELECT room FROM reliability_devices"},
	{masking.Name, "rack", false, "SELECT name FROM racks UNION SELECT rack FROM reliability_devices"},
	{masking.Name, "user", false, "SELECT username FROM users UNION SELECT display_name FROM users UNION SELECT username FROM credentials UNION SELECT username FROM clusters UNION SELECT username FROM opendcims"},
	{masking.Name, "network", false, "SELECT name FROM prefixes UNION SELECT vlan_name FROM prefixes"},
	{masking.Name, "name", false, "SELECT name FROM credentials UNION SELECT name FROM access_paths UNION SELECT name FROM gateways UNION SELECT name FROM teams UNION SELECT name FROM clusters UNION SELECT name FROM netboxes UNION SELECT name FROM power_sources UNION SELECT name FROM power_panels UNION SELECT support_contract FROM devices UNION SELECT name FROM rack_reservations UNION SELECT name FROM team_groups UNION SELECT contract FROM rmas"},
	{masking.Name, "name", true, "SELECT DISTINCT tags FROM devices UNION SELECT DISTINCT tags FROM racks"},
	{masking.Name, "name", false, "SELECT DISTINCT v.value FROM field_values v JOIN custom_fields f ON f.id = v.field_id WHERE f.kind IN ('text', 'choice', 'link')"},
}

// OurWords are the names, the serial numbers and the addresses of everything on record, for taking them out of a text
// that is shown to others. It reads those of the whole installation, also what the person who asks does not see: a
// name that is left in because they do not know it would be the worst of all. They are told to nobody.
func (s *Store) OurWords(ctx context.Context, q querier) ([]masking.Known, error) {
	ctx = Everything(ctx)
	var out []masking.Known
	for _, w := range ourWords {
		rows, err := q.QueryContext(ctx, w.query)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var v *string
			if err := rows.Scan(&v); err != nil {
				rows.Close()
				return nil, err
			}
			if v == nil || *v == "" {
				continue
			}
			texts := []string{*v}
			if w.list {
				// A fact is one text in JSON, and tags are a list of them.
				var one string
				if texts = nil; json.Unmarshal([]byte(*v), &one) == nil {
					texts = []string{one}
				} else {
					_ = json.Unmarshal([]byte(*v), &texts)
				}
			}
			for _, t := range texts {
				out = append(out, masking.Known{Kind: w.kind, As: w.as, Text: t})
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		rows.Close()
	}
	return out, nil
}

// LastRuns are the last finished runs of a device, one for each source and scope.
func (s *Store) LastRuns(ctx context.Context, q querier, deviceID int64) ([]model.Run, error) {
	return queryAll[model.Run](ctx, q, selectFrom[model.Run]("runs")+` WHERE id IN (SELECT max(id) FROM runs WHERE device_id = ? AND finished_at IS NOT NULL GROUP BY source, scope)`, deviceID)
}
