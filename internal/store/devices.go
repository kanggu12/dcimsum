package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// DeviceFilter narrows a device list. Zero values do not filter.
type DeviceFilter struct {
	// Q is words to find in the name, addresses, serials, asset tag, description, tags and the
	// hostname and serial collection saw.
	Q      string
	Status []string
	Kind   []string
	RoleID int64
	// TeamID is devices of a team, their own or by their rack, and NoTeam those of none.
	TeamID  int64
	NoTeam  bool
	RoomID  int64
	RackID  int64
	Tag     string
	Drift   bool
	Failing bool
	// Health is devices in one state: critical, warning, ok or unknown. Issue is devices with an
	// open fault of a code.
	Health string
	Issue  string
	// Cluster is devices that are nodes of a cluster, and Node devices that some cluster says are in
	// a state, or with none devices that are no node of any.
	Cluster int64
	Node    string
	// Never is devices that are set to be collected and never were (neverCollected).
	Never bool
	// Unconfirmed is devices whose way of being reached waits for an admin to confirm it.
	Unconfirmed bool
	// CollectOff is devices that are not collected on the schedule.
	CollectOff bool
	// AccessPathID is devices that are reached on a path, they or their BMCs, and GatewayID those of any path that begins
	// at a gateway.
	AccessPathID int64
	GatewayID    int64
	Power        string
	Unplaced     bool
	Mounted      bool
	// WarrantyWithin is devices whose warranty ends from today to that many days on, WarrantyEnded
	// those whose warranty is over, and SupportEnded those whose model's support is over. Today
	// is the installation's day, read from the settings when it is left empty (life.go).
	WarrantyWithin int
	// WarrantyMonth is devices whose warranty ends in a month, as 2027-03: a column of the chart
	// of warranties by month (life.go).
	WarrantyMonth string
	WarrantyEnded bool
	SupportEnded  bool
	Today         string
	IDs           []int64
	// Fields narrow the list by custom fields, all of which have to hold (fields.go).
	Fields []FieldFilter
	// NoFields leaves the values of the custom fields out, for who reads every device and has no use for them.
	NoFields bool
	// Sort is a column name, or field. and the key of a custom field, with "-" in front for the other way.
	Sort   string
	Limit  int
	Offset int
}

// sortColumns are the orders a list can have, each column with its own way; anything else is
// refused so that no text from a request reaches the SQL. In a rack the top unit comes first,
// as a rack is read from the top.
var sortColumns = map[string][]string{
	"name":       {"d.name"},
	"status":     {"d.status"},
	"kind":       {"d.kind"},
	"rack":       {"r.name", "d.position_u DESC"},
	"host_ip":    {"d.host_ip"},
	"team":       {"iif(1 = 1, (SELECT t.name FROM teams t WHERE t.id = " + teamOf + "), NULL)", "d.name"},
	"updated_at": {"d.updated_at"},
	"created_at": {"d.created_at"},
	// How a device is doing. One that was never read comes last either way.
	// A reading of a device that does not answer is not shown, and so stands with those that have
	// none: at the end either way.
	"cpu":    {"iif(n.ssh_ok = 1, n.cpu_busy, NULL)"},
	"memory": {"iif(n.ssh_ok = 1, n.memory_used, NULL)"},
	"disk":   {"iif(n.ssh_ok = 1, n.disk_used, NULL)"},
	"gpu":    {"iif(n.ssh_ok = 1, n.gpu_busy, NULL)"},
	"power":  {"iif(n.power_ok = 1, n.power_watts, NULL)"},
	"inlet":  {"iif(n.bmc_ok = 1, n.inlet_temp, NULL)"},
	// What is wrong with it, the worst first with "-". One that has nothing wrong, or nothing that
	// is not acknowledged, comes last either way.
	"health": {"iif(d.status = 'failed', 2, (SELECT max(iif(i.level = 'critical', 2, 1)) FROM issues i WHERE i.device_id = d.id AND i.closed_at IS NULL AND i.acked_at IS NULL))"},
	// What the clusters say, the worst of it: one in no cluster comes last either way.
	"cluster": {"iif(1 = 1, (SELECT max(CASE " + nodeNow + " WHEN 'down' THEN 5 WHEN 'firing' THEN 4 WHEN 'drained' THEN 3 WHEN 'unknown' THEN 2 ELSE 1 END) FROM " + readNodes + " AND n.device_id = d.id), NULL)"},
	"seen":    {"max(ifnull(n.ssh_seen_at, 0), ifnull(n.bmc_seen_at, 0), ifnull(n.snmp_seen_at, 0))"},
	// The last day of the warranty, and the day its model's support ends: one with none on record
	// comes last either way.
	"warranty": {"d.warranty_ends"},
	"support":  {"iif(1 = 1, (SELECT m.end_of_support FROM device_models m WHERE " + modelOfDevice + " LIMIT 1), NULL)"},
}

// readNodes are the nodes of the clusters that are read, for what follows with AND.
const readNodes = "cluster_nodes n JOIN clusters c ON c.id = n.cluster_id WHERE c.enabled = 1"

// nodeNow is the state of one of them in a list of devices, as model.NodeStateOf has it: what a
// cluster said before it stopped answering is not known to be so now.
const nodeNow = "CASE WHEN c.error <> '' THEN 'unknown' ELSE n.state END"

// sometimes are the columns of these that a device can be without, which puts it last either way.
var sometimes = []string{"r.name", "d.position_u", "d.host_ip", "d.warranty_ends", "o.words", "o.number"}

// orderBy is the ORDER BY of a sort: "-" in front turns every column of the order the other
// way, each from its own way. Adding DESC to the end of each did not: a column that was already
// DESC became "DESC DESC", which SQLite refuses.
func orderBy(sort string) string {
	cols, ok := sortColumns[strings.TrimPrefix(sort, "-")]
	if !ok {
		cols = sortColumns["name"]
	}
	return orderOf(cols, strings.HasPrefix(sort, "-"))
}

// orderOf is the ORDER BY of columns, turned the other way with desc.
func orderOf(cols []string, desc bool) string {
	out := make([]string, 0, len(cols)+1)
	for _, c := range cols {
		col, down := strings.CutSuffix(c, " DESC")
		// The column ends up DESC when exactly one of its own way and the request says so.
		if down != desc {
			col += " DESC"
		}
		if bare := strings.TrimSuffix(col, " DESC"); strings.HasPrefix(bare, "iif(") || slices.Contains(sometimes, bare) {
			// Said this way and not with NULLS LAST, which MySQL does not know.
			out = append(out, "("+bare+") IS NULL")
		}
		out = append(out, col)
	}
	return strings.Join(out, ", ")
}

// teamOf is the SQL for the team a device d is of, with its rack as r: its own, or else its rack's.
const teamOf = "ifnull(d.team_id, r.team_id)"

// deviceColumns are the device's own columns with the d. prefix, for queries that join.
func deviceColumns() string {
	cols := columnsOf(reflect.TypeFor[model.Device]())
	s := make([]string, len(cols))
	for i, c := range cols {
		s[i] = "d." + c.name
	}
	return strings.Join(s, ", ")
}

// where builds the WHERE clause and its arguments for f.
func (f DeviceFilter) where() (string, []any) {
	var conds []string
	var args []any
	if q := strings.TrimSpace(f.Q); q != "" {
		// Every word has to be found somewhere; LIKE with escapes so % and _ are only letters.
		// What was seen is gone through once, with IN, and not for every device, as EXISTS would in an OR.
		for _, w := range strings.Fields(q) {
			like := "%" + likeEscape(w) + "%"
			conds = append(conds, `(d.name LIKE ? ESCAPE '\' OR ifnull(d.host_ip,'') LIKE ? ESCAPE '\' OR ifnull(d.bmc_address,'') LIKE ? ESCAPE '\' OR ifnull(d.snmp_address,'') LIKE ? ESCAPE '\'
				OR d.recorded_serial LIKE ? ESCAPE '\' OR d.recorded_hostname LIKE ? ESCAPE '\' OR d.recorded_model LIKE ? ESCAPE '\'
				OR d.asset_tag LIKE ? ESCAPE '\' OR d.description LIKE ? ESCAPE '\' OR d.tags LIKE ? ESCAPE '\'
				OR d.id IN (SELECT f.device_id FROM facts f WHERE f.key IN ('os.hostname','os.fqdn','system.serial','bmc.system.serial','system.product') AND f.value LIKE ? ESCAPE '\')
				OR d.id IN (SELECT o.device_id FROM observed_addresses o WHERE o.address LIKE ? ESCAPE '\' OR o.mac LIKE ? ESCAPE '\')
				OR d.id IN (SELECT k.device_id FROM cluster_nodes k WHERE k.device_id IS NOT NULL AND k.name LIKE ? ESCAPE '\')
				OR `+inFields(model.OfDevice, "d.id")+")")
			for range 14 {
				args = append(args, like)
			}
			args = append(args, strings.ToLower(like))
		}
	}
	if len(f.Status) > 0 {
		conds = append(conds, "d.status IN ("+marks(len(f.Status))+")")
		for _, s := range f.Status {
			args = append(args, s)
		}
	}
	if len(f.Kind) > 0 {
		conds = append(conds, "d.kind IN ("+marks(len(f.Kind))+")")
		for _, s := range f.Kind {
			args = append(args, s)
		}
	}
	if f.RoleID != 0 {
		conds, args = append(conds, "d.role_id = ?"), append(args, f.RoleID)
	}
	if f.TeamID != 0 {
		conds, args = append(conds, teamOf+" = ?"), append(args, f.TeamID)
	}
	if f.NoTeam {
		conds = append(conds, teamOf+" IS NULL")
	}
	if f.RoomID != 0 {
		conds, args = append(conds, roomOf+" = ?"), append(args, f.RoomID)
	}
	if f.RackID != 0 {
		conds, args = append(conds, "d.rack_id = ?"), append(args, f.RackID)
	}
	if f.Tag != "" {
		conds, args = append(conds, "(SELECT count(*) FROM json_each(d.tags) WHERE value = ?) > 0"), append(args, f.Tag)
	}
	if f.Drift {
		conds = append(conds, "EXISTS (SELECT 1 FROM drift_items x WHERE x.device_id = d.id)")
	}
	if f.Failing {
		// As the front page counts them: the list it links to has to hold the devices it counts.
		conds = append(conds, "d.id IN ("+failing+")")
	}
	if f.Never {
		conds = append(conds, neverCollected)
	}
	if f.Unconfirmed {
		// The same mark the collection checks before it opens a credential, so that the list
		// holds exactly the devices it sends nothing to.
		conds = append(conds, "d.reach_unconfirmed = 1")
	}
	switch f.Health {
	case "critical":
		conds = append(conds, isCritical)
	case "warning":
		conds = append(conds, isWarning)
	case "unknown":
		conds, args = append(conds, "NOT "+isCritical+" AND NOT "+isWarning+" AND d.id NOT IN ("+known+")"), append(args, seenSince())
	case "ok":
		conds, args = append(conds, "NOT "+isCritical+" AND NOT "+isWarning+" AND d.id IN ("+known+")"), append(args, seenSince())
	}
	if f.Issue != "" {
		conds, args = append(conds, "d.id IN (SELECT device_id FROM issues WHERE closed_at IS NULL AND code = ?)"), append(args, f.Issue)
	}
	if f.Cluster != 0 {
		conds, args = append(conds, "d.id IN (SELECT n.device_id FROM cluster_nodes n WHERE n.cluster_id = ? AND n.device_id IS NOT NULL)"), append(args, f.Cluster)
	}
	switch f.Node {
	case "":
		// Only the cluster, as above.
	case "none":
		conds = append(conds, "d.id NOT IN (SELECT n.device_id FROM "+readNodes+" AND n.device_id IS NOT NULL)")
	default:
		// With a cluster asked for as well it is that one's state: another may say something else.
		conds, args = append(conds, "d.id IN (SELECT n.device_id FROM "+readNodes+" AND n.device_id IS NOT NULL AND "+nodeNow+" = ? AND (? = 0 OR n.cluster_id = ?))"), append(args, f.Node, f.Cluster, f.Cluster)
	}
	if f.AccessPathID != 0 {
		conds, args = append(conds, "(d.access_path_id = ? OR d.bmc_access_path_id = ?)"), append(args, f.AccessPathID, f.AccessPathID)
	}
	if f.GatewayID != 0 {
		const through = "IN (SELECT id FROM access_paths WHERE gateway_id = ?)"
		conds, args = append(conds, "(d.access_path_id "+through+" OR d.bmc_access_path_id "+through+")"), append(args, f.GatewayID, f.GatewayID)
	}
	if f.CollectOff {
		conds = append(conds, "d.collect_enabled = 0")
	}
	// The devices of a power state from the facts_power index, not a read of each device's facts:
	// 200 ms over 20,000 devices that way.
	switch f.Power {
	case "on", "off":
		conds, args = append(conds, "d.id IN (SELECT device_id FROM facts WHERE key = 'bmc.power_state' AND value = ?) AND d.id IN ("+powerKnown+")"), append(args, `"`+f.Power+`"`, seenSince())
	case "unknown":
		conds, args = append(conds, "d.id NOT IN (SELECT device_id FROM facts WHERE key = 'bmc.power_state' AND value IN ('\"on\"', '\"off\"') AND device_id IN ("+powerKnown+"))"), append(args, seenSince())
	}
	if f.Unplaced {
		conds = append(conds, "d.rack_id IS NULL")
	}
	// As the wall draws them (wall.go): a number there leads to a list of as many.
	if f.Mounted {
		conds = append(conds, "d.position_u IS NOT NULL AND d.height_u > 0")
	}
	if c, a := f.lifeWhere(); c != nil {
		conds, args = append(conds, c...), append(args, a...)
	}
	if len(f.IDs) == 1 {
		// One device, as GetDevice reads it: the plain lookup.
		conds, args = append(conds, "d.id = ?"), append(args, f.IDs[0])
	} else if len(f.IDs) > 1 {
		// One JSON array, whatever the count: one mark each stopped at SQLite's 32766.
		var ids strings.Builder
		ids.WriteByte('[')
		for i, id := range f.IDs {
			if i > 0 {
				ids.WriteByte(',')
			}
			ids.WriteString(strconv.FormatInt(id, 10))
		}
		ids.WriteByte(']')
		conds, args = append(conds, "d.id IN (SELECT CAST(value AS INTEGER) FROM json_each(?))"), append(args, ids.String())
	}
	if len(conds) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// ListDevices lists devices that match f, with the total that match before the page is cut.
func (s *Store) ListDevices(ctx context.Context, q querier, f DeviceFilter) ([]model.Device, int64, error) {
	if err := f.setToday(ctx, q); err != nil {
		return nil, 0, err
	}
	where, args := f.where()
	conds, more, err := fieldFilters(ctx, q, f.Fields, model.OfDevice, "d.id")
	if err != nil {
		return nil, 0, err
	}
	for _, c := range conds {
		if where == "" {
			where = " WHERE " + c
			continue
		}
		where += " AND " + c
	}
	args = append(args, more...)
	from := " FROM devices d LEFT JOIN racks r ON r.id = d.rack_id LEFT JOIN device_now n ON n.device_id = d.id"
	// By a custom field, the devices that have none come last either way, as in every order.
	join, column, err := sortField(ctx, q, f.Sort, model.OfDevice)
	if err != nil {
		return nil, 0, err
	}
	order := orderBy(f.Sort)
	if column != "" {
		order = orderOf([]string{column}, strings.HasPrefix(f.Sort, "-"))
	}
	if f.Q != "" && f.Limit > 0 {
		return s.foundDevices(ctx, q, f, from, join, where, order, args)
	}
	query := "SELECT " + deviceColumns() + from + join + where + " ORDER BY " + order + ", d.id"
	if f.Limit > 0 {
		query += fmt.Sprintf(" LIMIT %d OFFSET %d", f.Limit, max(f.Offset, 0))
	}
	out, err := queryAll[model.Device](ctx, q, query, args...)
	if err != nil {
		return nil, 0, err
	}
	total, ok := counted(len(out), f.Limit, f.Offset)
	if !ok {
		if err := q.QueryRowContext(ctx, "SELECT count(*)"+from+where, args...).Scan(&total); err != nil {
			return nil, 0, err
		}
	}
	if !f.NoFields {
		if err := fillDeviceFields(ctx, q, out); err != nil {
			return nil, 0, err
		}
	}
	return out, total, fillDevices(ctx, q, out)
}

// foundDevices is a page of the devices that words are found in, and how many there are in all. The words are looked for in all
// that is known of every device, which is most of what a search takes: once for both, as to count them after the page took as
// long again.
func (s *Store) foundDevices(ctx context.Context, q querier, f DeviceFilter, from, join, where, order string, args []any) ([]model.Device, int64, error) {
	rows, err := q.QueryContext(ctx, fmt.Sprintf("SELECT d.id, count(*) OVER ()%s%s%s ORDER BY %s, d.id LIMIT %d OFFSET %d", from, join, where, order, f.Limit, max(f.Offset, 0)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var ids []int64
	var total int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id, &total); err != nil {
			return nil, 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	rows.Close()
	if len(ids) == 0 {
		// Past the last of them there is no row to say how many there are.
		if f.Offset > 0 {
			err = q.QueryRowContext(ctx, "SELECT count(*)"+from+where, args...).Scan(&total)
		}
		return []model.Device{}, total, err
	}
	found, _, err := s.ListDevices(ctx, q, DeviceFilter{IDs: ids, Today: f.Today, NoFields: f.NoFields})
	if err != nil {
		return nil, 0, err
	}
	// In the order of the page. One that was deleted since is left out.
	at := make(map[int64]int, len(ids))
	for i, id := range ids {
		at[id] = i
	}
	slices.SortFunc(found, func(a, b model.Device) int { return cmp.Compare(at[a.ID], at[b.ID]) })
	return found, total, nil
}

// counted is how many there are in all, where a page of them says it: one that is not full is the last. To find
// what a word is in takes as long again for the count as for the page.
func counted(n, limit, offset int) (int64, bool) {
	if limit <= 0 {
		return int64(n), true
	}
	return int64(max(offset, 0) + n), n < limit && (n > 0 || offset <= 0)
}

// GetDevice is one device.
func (s *Store) GetDevice(ctx context.Context, q querier, id int64) (*model.Device, error) {
	out, _, err := s.ListDevices(ctx, q, DeviceFilter{IDs: []int64{id}})
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, ErrNotFound
	}
	return &out[0], nil
}

// GetDevices are several devices, in the order of their ids. A change of many reads them at once, before it and after: one
// after the other they took a quarter of its time, for which everybody else who saves something waits.
func (s *Store) GetDevices(ctx context.Context, q querier, ids []int64) ([]model.Device, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	found, _, err := s.ListDevices(ctx, q, DeviceFilter{IDs: ids})
	if err != nil {
		return nil, err
	}
	at := make(map[int64]int, len(found))
	for i := range found {
		at[found[i].ID] = i
	}
	out := make([]model.Device, len(ids))
	for i, id := range ids {
		j, ok := at[id]
		if !ok {
			return nil, ErrNotFound
		}
		out[i] = found[j]
	}
	return out, nil
}

// GetStoredDevice is a device as it is stored, without the names, the glance at collection and
// the disagreements GetDevice adds: for comparing it with what a file says. Adding them for each
// device of a file took 2.4 s of the preview of 20,000 devices, all of it holding the write.
func (s *Store) GetStoredDevice(ctx context.Context, q querier, id int64) (*model.Device, error) {
	d, err := queryOne[model.Device](ctx, q, "SELECT "+deviceColumns()+" FROM devices d WHERE d.id = ?", id)
	if err != nil {
		return nil, err
	}
	one := []model.Device{*d}
	return &one[0], fillDeviceFields(ctx, q, one)
}

// DeviceIDByName finds a device by its name, as the command line names them.
func (s *Store) DeviceIDByName(ctx context.Context, q querier, name string) (int64, error) {
	var id int64
	err := q.QueryRowContext(ctx, "SELECT id FROM devices WHERE name = ?", name).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, ErrNotFound
	}
	return id, err
}

// glanceKeys are the facts a device list shows. They are written into the query, not bound to it:
// SQLite uses the facts_glance index only for a query that names the keys the index was made
// for, and a bound value it cannot see while planning.
const glanceKeys = `'os.hostname', 'os.name', 'system.manufacturer', 'system.product', 'system.serial', 'cpu.model',
	'memory.total_bytes', 'bmc.system.manufacturer', 'bmc.system.model', 'bmc.system.serial', 'bmc.memory_total_bytes',
	'bmc.cpu_model', 'bmc.power_state', 'bmc.power_watts', 'bmc.inlet_temp_c'`

// fillChunk is how many devices fillDevices looks up per query. Each device is a variable of
// the query, and SQLite takes at most 32766 in one statement: the schedule lists every device.
const fillChunk = 1000

// fillDevices adds the names of what each device points at, a glance at what collection saw, and
// how many disagreements it has.
func fillDevices(ctx context.Context, q querier, devs []model.Device) error {
	for start := 0; start < len(devs); start += fillChunk {
		if err := fillSome(ctx, q, devs[start:min(start+fillChunk, len(devs))]); err != nil {
			return err
		}
	}
	// The days kept for each one's model (life.go).
	return fillModelDates(ctx, q, devs)
}

// fillSome is fillDevices for at most fillChunk devices.
func fillSome(ctx context.Context, q querier, devs []model.Device) error {
	if len(devs) == 0 {
		return nil
	}
	ids := make([]any, len(devs))
	pos := map[int64]int{}
	for i, d := range devs {
		ids[i] = d.ID
		pos[d.ID] = i
	}
	in := "(" + marks(len(ids)) + ")"
	roles, err := namesBy(ctx, q, "SELECT id, name FROM device_roles")
	if err != nil {
		return err
	}
	// The ways that begin at a gateway or go through hosts, where one of them is reached so. For somebody who sees some
	// rooms alone, which paths there are is found among all devices they see: that is not asked for a device that has none.
	var paths, hosts map[int64]string
	var gateways map[int64]model.GatewayRef
	if slices.ContainsFunc(devs, func(d model.Device) bool { return d.AccessPathID != nil || d.BMCAccessPathID != nil }) {
		if paths, err = namesBy(ctx, q, "SELECT id, name FROM access_paths"); err != nil {
			return err
		}
		if gateways, err = gatewaysOfPaths(ctx, q); err != nil {
			return err
		}
		if hosts, err = namesBy(ctx, q, "SELECT DISTINCT path_id, '' FROM access_path_hops"); err != nil {
			return err
		}
	}
	// Rack, room and the room's id in one pass over the racks these devices are in.
	type place struct {
		rack, room string
		roomID     int64
		team       *int64
	}
	teams, err := teamRefs(ctx, q)
	if err != nil {
		return err
	}
	places := map[int64]place{}
	rows, err := q.QueryContext(ctx, `SELECT r.id, r.name, m.id, m.name, r.team_id FROM racks r JOIN rooms m ON m.id = r.room_id
		WHERE r.id IN (SELECT rack_id FROM devices WHERE id IN `+in+`)`, ids...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var p place
		if err := rows.Scan(&id, &p.rack, &p.roomID, &p.room, &p.team); err != nil {
			rows.Close()
			return err
		}
		places[id] = p
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	// The room of one that stands on the floor, in no rack, by the plan it is drawn on (roomOf).
	stands := map[int64]place{}
	rows, err = q.QueryContext(ctx, `SELECT o.device_id, m.id, m.name FROM room_objects o JOIN rooms m ON m.id = o.room_id
		WHERE o.device_id IN `+in+" ORDER BY o.id", ids...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var p place
		if err := rows.Scan(&id, &p.roomID, &p.room); err != nil {
			rows.Close()
			return err
		}
		if _, ok := stands[id]; !ok {
			stands[id] = p
		}
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	for i := range devs {
		d := &devs[i]
		if d.RoleID != nil {
			d.RoleName = roles[*d.RoleID]
		}
		d.Gateways = []model.GatewayRef{}
		if d.AccessPathID != nil {
			d.AccessPathName = paths[*d.AccessPathID]
			if g, ok := gateways[*d.AccessPathID]; ok {
				g.Host = true
				d.Gateways = append(d.Gateways, g)
			}
		}
		if d.BMCAccessPathID != nil {
			d.BMCAccessPathName = paths[*d.BMCAccessPathID]
			_, d.BMCBehindHosts = hosts[*d.BMCAccessPathID]
			if g, ok := gateways[*d.BMCAccessPathID]; ok {
				if len(d.Gateways) == 0 || d.Gateways[0].ID != g.ID {
					d.Gateways = append(d.Gateways, g)
				}
				d.Gateways[len(d.Gateways)-1].BMC = true
			}
		}
		if d.TeamID != nil {
			d.Team = teams[*d.TeamID]
		}
		if d.RackID != nil {
			p := places[*d.RackID]
			if d.TeamID == nil && p.team != nil && teams[*p.team] != nil {
				of := *teams[*p.team]
				of.Inherited = true
				d.Team = &of
			}
			d.RackName, d.RoomName = p.rack, p.room
			roomID := p.roomID
			d.RoomID = &roomID
		} else if p, ok := stands[d.ID]; ok {
			d.RoomID, d.RoomName = &p.roomID, p.room
		}
		if d.Tags == nil {
			d.Tags = model.Tags{}
		}
	}
	// The facts of the glance, for all these devices in one query.
	facts := map[int64]map[string]json.RawMessage{}
	rows, err = q.QueryContext(ctx, "SELECT device_id, key, value FROM facts WHERE device_id IN "+in+" AND key IN ("+glanceKeys+")", ids...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var k, v string
		if err := rows.Scan(&id, &k, &v); err != nil {
			rows.Close()
			return err
		}
		if facts[id] == nil {
			facts[id] = map[string]json.RawMessage{}
		}
		facts[id][k] = json.RawMessage(v)
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	for id, f := range facts {
		g := &devs[pos[id]].Observed
		g.Hostname = factString(f, "os.hostname")
		g.OS = factString(f, "os.name")
		// What the operating system says first, what the BMC says when the system has not been
		// reached: both describe the same machine.
		g.Manufacturer = firstOf(factString(f, "system.manufacturer"), factString(f, "bmc.system.manufacturer"))
		g.Model = firstOf(factString(f, "system.product"), factString(f, "bmc.system.model"))
		g.Serial = firstOf(factString(f, "system.serial"), factString(f, "bmc.system.serial"))
		g.CPU = firstOf(factString(f, "cpu.model"), factString(f, "bmc.cpu_model"))
		g.MemoryBytes = factInt(f, "memory.total_bytes")
		if g.MemoryBytes == 0 {
			g.MemoryBytes = factInt(f, "bmc.memory_total_bytes")
		}
		g.PowerState = factString(f, "bmc.power_state")
		g.InletC = factFloat(f, "bmc.inlet_temp_c")
	}
	// The last run of each way: SSH, SNMP, and the BMC's (Redfish or IPMI, whichever ran last),
	// full ones and short ones apart. One that somebody asked for while the gateway on the way was away says nothing of
	// the device.
	rows, err = q.QueryContext(ctx, `SELECT device_id, source, scope, outcome, error_class, finished_at FROM runs
		WHERE id IN (SELECT max(id) FROM runs WHERE device_id IN `+in+` AND finished_at IS NOT NULL AND error_class <> 'gateway_offline'
		GROUP BY device_id, `+wayOf+`, scope) ORDER BY id`, ids...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var source, scope, class string
		var outcome sql.NullString
		var at sql.NullInt64
		if err := rows.Scan(&id, &source, &scope, &outcome, &class, &at); err != nil {
			rows.Close()
			return err
		}
		g := &devs[pos[id]].Observed
		when := model.Millis(at.Int64)
		// The rows come oldest first, so what is set last is the newest of both scopes.
		full := scope == "full"
		switch source {
		case "ssh":
			g.LastSSH, g.LastSSHAt, g.LastSSHError = outcome.String, &when, class
			if full {
				g.LastSSHFull, g.LastSSHFullAt, g.LastSSHFullError = outcome.String, &when, class
			}
		case "snmp":
			g.LastSNMP, g.LastSNMPAt, g.LastSNMPError = outcome.String, &when, class
			if full {
				g.LastSNMPFull, g.LastSNMPFullAt, g.LastSNMPFullError = outcome.String, &when, class
			}
		default:
			g.LastBMC, g.LastBMCAt, g.LastBMCError = outcome.String, &when, class
			if full {
				g.LastBMCFull, g.LastBMCFullAt, g.LastBMCFullError = outcome.String, &when, class
			}
		}
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	drift, err := countBy(ctx, q, "SELECT device_id, count(*) FROM drift_items WHERE device_id IN "+in+" GROUP BY device_id", ids...)
	if err != nil {
		return err
	}
	for id, n := range drift {
		devs[pos[id]].DriftCount = n
	}
	nodes, err := deviceNodes(ctx, q, "n.device_id IN "+in, ids...)
	if err != nil {
		return err
	}
	for i := range devs {
		if devs[i].Nodes = nodes[devs[i].ID]; devs[i].Nodes == nil {
			devs[i].Nodes = []model.DeviceNode{}
		}
	}
	if err := fillNow(ctx, q, devs, pos, in, ids); err != nil {
		return err
	}
	return dropOldSSH(ctx, q, devs, in, ids)
}

// Placement is where a device takes room in a rack, for the overlap check.
type Placement struct {
	ID        int64
	Name      string
	PositionU int64
	HeightU   int64
	Face      string
	FullDepth bool
	// Bays and Bay are the part of the units' width it takes: bay 2 of 4 is the second quarter
	// from the left.
	Bays int64
	Bay  int64
}

// PlacementOf is where a stored device takes room, and whether it is mounted at a unit at all.
func PlacementOf(d *model.Device) (Placement, bool) {
	if d.RackID == nil || d.PositionU == nil {
		return Placement{}, false
	}
	return Placement{ID: d.ID, Name: d.Name, PositionU: *d.PositionU, HeightU: d.HeightU, Face: d.Face, FullDepth: d.FullDepth, Bays: d.Bays, Bay: d.Bay}, true
}

// Overlaps tells whether two devices would take the same space: the same units, on a face they
// both use, in a part of the width they both use. A device of no height (a vertical PDU) takes
// no units.
func Overlaps(a, b Placement) bool {
	if a.HeightU == 0 || b.HeightU == 0 {
		return false
	}
	if a.PositionU+a.HeightU <= b.PositionU || b.PositionU+b.HeightU <= a.PositionU {
		return false
	}
	if !a.FullDepth && !b.FullDepth && a.Face != b.Face {
		return false
	}
	// The parts of the width are fractions, compared multiplied out so that nothing is rounded:
	// the second third ends where the last third starts, and a half next to a quarter does too.
	return (a.Bay-1)*b.Bays < b.Bay*a.Bays && (b.Bay-1)*a.Bays < a.Bay*b.Bays
}

// maxHeightU is the most units a rack or a device has, as the API takes them.
const maxHeightU = 100

// TopUnit is the highest unit a device at position, height units high, reaches. A device of no
// height (a vertical PDU) is mounted at a unit and reaches it: a rack is not made shorter than
// that unit, as the device could not be saved again.
func TopUnit(position, height int64) int64 {
	return position + max(height, 1) - 1
}

// topUnitSQL is TopUnit in SQL, for a device row.
const topUnitSQL = "position_u + max(height_u, 1) - 1"

// checkPlacement makes sure the device fits in its rack: inside the rack's units, and, unless
// force is set, not in space another device takes. Inside a write it sees the rack as it is now,
// and no other write can change the rack before this one commits.
func checkPlacement(ctx context.Context, tx *sql.Tx, id int64, in *model.DeviceInput, force bool) error {
	if in.RackID == nil || in.PositionU == nil {
		return nil
	}
	var height int64
	err := (seen{tx}).QueryRowContext(ctx, "SELECT height_u FROM racks WHERE id = ?", *in.RackID).Scan(&height)
	if err == sql.ErrNoRows {
		return &FieldError{Code: "not_found", Field: "rack_id", Detail: fmt.Sprintf("there is no rack with id %d", *in.RackID)}
	}
	if err != nil {
		return err
	}
	// The unit and the height are checked before they are added: a unit near the largest
	// number wrapped around to a negative top, which passed.
	if *in.PositionU < 1 || *in.PositionU > height {
		return &FieldError{Code: "out_of_rack", Field: "position_u", Detail: fmt.Sprintf("the rack has units 1 to %d; %d is not one of them", height, *in.PositionU)}
	}
	if in.HeightU < 0 || in.HeightU > maxHeightU {
		return &FieldError{Code: "invalid", Field: "height_u", Detail: fmt.Sprintf("a device is 0 to %d units high", maxHeightU)}
	}
	if top := TopUnit(*in.PositionU, in.HeightU); top > height {
		return &FieldError{Code: "out_of_rack", Field: "position_u", Detail: fmt.Sprintf("the rack has %d units; the device would reach unit %d", height, top)}
	}
	if force {
		// Over one of others that they do not see nobody puts a device: that it stands there is all they know of it.
		if !limited(ctx) {
			return nil
		}
		if was, err := placeOf(ctx, tx, id); err != nil || staysPut(was, in) {
			return err
		}
	}
	me := Placement{ID: id, PositionU: *in.PositionU, HeightU: in.HeightU, Face: in.Face, FullDepth: in.FullDepth, Bays: in.Bays, Bay: in.Bay}
	rows, err := tx.QueryContext(ctx, `SELECT id, name, position_u, height_u, face, full_depth, bays, bay FROM devices
		WHERE rack_id = ? AND position_u IS NOT NULL AND id <> ?`, *in.RackID, id)
	if err != nil {
		return err
	}
	var blockers []Ref
	for rows.Next() {
		var p Placement
		if err := rows.Scan(&p.ID, &p.Name, &p.PositionU, &p.HeightU, &p.Face, &p.FullDepth, &p.Bays, &p.Bay); err != nil {
			rows.Close()
			return err
		}
		if Overlaps(me, p) {
			blockers = append(blockers, Ref{Entity: "device", ID: p.ID, Name: p.Name})
		}
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	if len(blockers) > 0 {
		if blockers, err = unseen(ctx, tx, blockers); err != nil {
			return err
		}
		if force {
			blockers = slices.DeleteFunc(blockers, func(r Ref) bool { return !r.Unseen })
		}
	}
	if len(blockers) > 0 {
		return &FieldError{Code: "overlap", Field: "position_u", Detail: "another device takes these units", Blockers: blockers}
	}
	if force {
		return nil
	}
	// Units somebody reserved for something else are not free either.
	kept, err := keptFrom(ctx, tx, *in.RackID, me)
	if err != nil {
		return err
	}
	if len(kept) > 0 {
		return reservedError(ctx, tx, kept)
	}
	return nil
}

// placeOf is where a device stands, with nothing else of it; nil when there is no such device. One that is set aside
// for a moment, for others to change places with it, stands where it stood before.
func placeOf(ctx context.Context, tx *sql.Tx, id int64) (*model.DeviceInput, error) {
	if r := rearrangingOf(ctx); r != nil && r.was[id].place != nil {
		return r.was[id].place, nil
	}
	var was model.DeviceInput
	err := tx.QueryRowContext(ctx, "SELECT rack_id, position_u, height_u, face, full_depth, bays, bay FROM devices WHERE id = ?", id).
		Scan(&was.RackID, &was.PositionU, &was.HeightU, &was.Face, &was.FullDepth, &was.Bays, &was.Bay)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &was, err
}

// staysPut is whether a write leaves a device in the space it has.
func staysPut(was, in *model.DeviceInput) bool {
	return was != nil && sameID(was.RackID, in.RackID) && sameID(was.PositionU, in.PositionU) && was.HeightU == in.HeightU &&
		was.Face == in.Face && was.FullDepth == in.FullDepth && was.Bays == in.Bays && was.Bay == in.Bay
}

// within is whether a write leaves a device in the space it has or in a part of that, and takes none that it did not have.
func within(was, in *model.DeviceInput) bool {
	if in.RackID == nil || staysPut(was, in) {
		return true
	}
	if was == nil || !sameID(was.RackID, in.RackID) {
		return false
	}
	if in.PositionU == nil {
		return true
	}
	if was.PositionU == nil || *in.PositionU < *was.PositionU || in.HeightU > was.HeightU || TopUnit(*in.PositionU, in.HeightU) > TopUnit(*was.PositionU, was.HeightU) {
		return false
	}
	if !was.FullDepth && (in.FullDepth || in.Face != was.Face) {
		return false
	}
	// The parts of the width as in Overlaps.
	a, b := max(was.Bays, 1), max(in.Bays, 1)
	return (max(in.Bay, 1)-1)*a >= (max(was.Bay, 1)-1)*b && max(in.Bay, 1)*a <= max(was.Bay, 1)*b
}

// sameID is whether two optional numbers are the same: both left out, or both there and equal.
func sameID(a, b *int64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// checkDeviceRefs makes sure what the device points at is there, so the error names the field.
func checkDeviceRefs(ctx context.Context, tx *sql.Tx, in *model.DeviceInput) error {
	for _, c := range []struct {
		table, field string
		id           *int64
	}{
		{"device_roles", "role_id", in.RoleID},
		{"racks", "rack_id", in.RackID},
		{"access_paths", "access_path_id", in.AccessPathID},
		{"access_paths", "bmc_access_path_id", in.BMCAccessPathID},
		{"teams", "team_id", in.TeamID},
	} {
		if err := mustExist(ctx, tx, c.table, c.id, c.field); err != nil {
			return err
		}
	}
	if in.PositionU != nil && in.RackID == nil {
		return &FieldError{Code: "invalid", Field: "position_u", Detail: "a unit needs a rack"}
	}
	if a := in.HostIP; a != nil && *a != "" && !model.CleanIP(*a) {
		return &FieldError{Code: "invalid", Field: "host_ip", Detail: "not an IP address"}
	}
	if a := in.SNMPAddress; a != nil && strings.TrimSpace(*a) != "" {
		if _, _, ok := SNMPEndpoint(*a); !ok {
			return &FieldError{Code: "invalid", Field: "snmp_address", Detail: "not an IP address or a name, with :port for another port than 161"}
		}
	}
	// Checked here and not with the place, as a device in no rack keeps its bay too.
	if in.Bay > in.Bays {
		return &FieldError{Code: "invalid", Field: "bay", Detail: fmt.Sprintf("the units are split into %d bays; there is no bay %d", in.Bays, in.Bay)}
	}
	// Paired ports are a patch panel's alone (patch.go).
	if err := checkPanel(in); err != nil {
		return err
	}
	// The days of its life, also when a file and not the API writes them (life.go).
	return checkLife(&in.DeviceLife)
}

// Standing takes the unit from a device of no height: a PDU that stands along the rack is in none.
// Kept, the unit moved along with the devices picked with it, and held them back at the rack's end.
// An import does it before it compares a device with the one there: else that device was changed by
// every import, to what it is.
func Standing(in *model.DeviceInput) {
	// Written from inside, as by an import, it may not have been said.
	if in.StandSide == "" {
		in.StandSide = "auto"
	}
	if in.HeightU == 0 {
		in.PositionU, in.Bays, in.Bay = nil, 1, 1
	}
}

// CreateDevice adds a device. force mounts it even where another device is.
func (s *Store) CreateDevice(ctx context.Context, tx *sql.Tx, in *model.DeviceInput, force bool) (int64, error) {
	Standing(in)
	if err := checkDeviceRefs(ctx, tx, in); err != nil {
		return 0, err
	}
	if err := mayPutInto(ctx, tx, in.RackID); err != nil {
		return 0, err
	}
	if err := checkPlacement(ctx, tx, 0, in, force); err != nil {
		return 0, err
	}
	if err := checkTaken(ctx, tx, 0, in, "", reach{}); err != nil {
		return 0, err
	}
	id, err := insertRow(ctx, tx, "devices", in)
	if err != nil {
		return 0, err
	}
	if err := setFields(ctx, tx, model.OfDevice, id, in.Fields); err != nil {
		return 0, err
	}
	// A new device with an address is a reach chosen now, by whoever ctx says.
	if err := noteReach(ctx, tx, id, nil, reachOf(in)); err != nil {
		return 0, err
	}
	// One that comes for a reservation takes its units out of it.
	if err := s.arrive(ctx, tx, in, nil); err != nil {
		return 0, err
	}
	// Nothing was seen of it yet that its record could disagree with.
	return id, recheckFaults(ctx, tx, id)
}

// createStanding is CreateDevice for many at once that stand along racks that are there: in no unit, with no address, team
// or field. What else is asked of a new device has nothing to say of those. The ids are in the order of in.
func createStanding(ctx context.Context, tx *sql.Tx, in []*model.DeviceInput) ([]int64, error) {
	racks := make([]int64, len(in))
	for i, d := range in {
		Standing(d)
		if d.RackID == nil || d.PositionU != nil || d.HeightU != 0 || reachOf(d).any() || d.TeamID != nil || d.RoleID != nil || len(d.Fields) > 0 {
			return nil, fmt.Errorf("the device %s is not one that only stands in its rack", d.Name)
		}
		racks[i] = *d.RackID
	}
	slices.Sort(racks)
	racks = slices.Compact(racks)
	if err := mayPutIntoAll(ctx, tx, racks...); err != nil {
		return nil, err
	}
	if err := namesFree(ctx, tx, in); err != nil {
		return nil, err
	}
	if err := insertRows(ctx, tx, "devices", in); err != nil {
		return nil, err
	}
	named := make(map[string]int64, len(in))
	for part := range slices.Chunk(racks, 1000) {
		err := each(ctx, tx, "SELECT id, name FROM devices WHERE rack_id IN ("+inList(slices.Clone(part))+")", nil, func(rows *sql.Rows) error {
			var id int64
			var name string
			err := rows.Scan(&id, &name)
			named[name] = id
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	ids := make([]int64, len(in))
	for i, d := range in {
		if ids[i] = named[strings.TrimSpace(d.Name)]; ids[i] == 0 {
			return nil, fmt.Errorf("the new device %s is not there", d.Name)
		}
	}
	if err := stays(ctx, tx, "devices", ids...); err != nil {
		return nil, err
	}
	// Nothing was seen of a new device yet that its record could disagree with (RecomputeDrift).
	return ids, recomputeIssuesOf(ctx, tx, ids)
}

// namesFree refuses the first of many new devices whose name another has, and says which. The database is asked, as MySQL
// takes names for one that Go tells apart: a full-width letter and a plain one, or hiragana and katakana.
func namesFree(ctx context.Context, tx *sql.Tx, in []*model.DeviceInput) error {
	for part := range slices.Chunk(in, 1000) {
		names := make([]any, len(part))
		for i, d := range part {
			names[i] = strings.TrimSpace(d.Name)
		}
		var taken bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM devices WHERE name IN ("+marks(len(names))+"))", names...).Scan(&taken); err != nil {
			return err
		}
		for i := 0; taken && i < len(part); i++ {
			if err := checkTaken(ctx, tx, 0, part[i], "", reach{}); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkTaken refuses the name and the addresses of another device, and says which one has them: the
// database refuses them as well, and names the column alone. name and before are what the device has
// now. Only what a write changes is looked up, so that one of thousands of devices asks for nothing.
func checkTaken(ctx context.Context, tx *sql.Tx, id int64, in *model.DeviceInput, name string, before reach) error {
	after := reachOf(in)
	for _, c := range []struct {
		field, what, cond string
		args              []any
		same              bool
	}{
		{"name", "name", "name = ?", []any{strings.TrimSpace(in.Name)}, strings.TrimSpace(in.Name) == name},
		{"host_ip", "address", "host_ip = ? AND ifnull(access_path_id, 0) = ?", []any{after.host, after.path}, after.host == before.host && after.path == before.path},
		{"bmc_address", "address of its BMC", "bmc_address = ? AND ifnull(bmc_access_path_id, 0) = ?", []any{after.bmc, after.bmcPath}, after.bmc == before.bmc && after.bmcPath == before.bmcPath},
	} {
		if c.same || c.args[0] == "" {
			continue
		}
		by := Ref{Entity: "device"}
		err := tx.QueryRowContext(ctx, "SELECT id, name FROM devices WHERE "+c.cond+" AND id <> ?", append(c.args, id)...).Scan(&by.ID, &by.Name)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		// Of one that they do not see they are told no more than that it is taken.
		way, err := unseen(ctx, tx, []Ref{by})
		if err != nil {
			return err
		}
		return &FieldError{Code: "taken", Field: c.field, Detail: "another device has this " + c.what, Blockers: way}
	}
	return nil
}

// UpdateDevice replaces a device's fields if it is still at version.
func (s *Store) UpdateDevice(ctx context.Context, tx *sql.Tx, id, version int64, in *model.DeviceInput, force bool) error {
	Standing(in)
	if err := mayChange(ctx, tx, "devices", id); err != nil {
		return err
	}
	if err := checkDeviceRefs(ctx, tx, in); err != nil {
		return err
	}
	// A device that stays where it is takes no space it did not have: one mounted over another on
	// purpose is saved like any other, whatever field the save is about.
	was, err := placeOf(ctx, tx, id)
	if err != nil {
		return err
	}
	if !within(was, in) {
		if err := mayPutInto(ctx, tx, in.RackID); err != nil {
			return err
		}
	}
	put := staysPut(was, in)
	if err := checkPlacement(ctx, tx, id, in, force || put); err != nil {
		return err
	}
	// How the device was reached before, to tell whether this write changes it.
	before, err := storedReach(ctx, tx, id)
	if err != nil {
		return err
	}
	// The devices at the other ends of its cables say its name where what they see disagrees.
	var name, kind, hostname, maker, product, serial string
	var host sql.NullString
	if err := tx.QueryRowContext(ctx, "SELECT name, kind, recorded_hostname, recorded_manufacturer, recorded_model, recorded_serial, host_ip FROM devices WHERE id = ?", id).
		Scan(&name, &kind, &hostname, &maker, &product, &serial, &host); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	// A device that becomes a PDU has outlets for ports, and one outlet takes one cable however it
	// is spelled: two that were recorded as 7 and Outlet 7 before would be one outlet now, and an
	// order through it would cut both devices.
	if in.Kind == "pdu" && kind != "" && kind != "pdu" {
		if err := oneCablePerOutlet(ctx, tx, id); err != nil {
			return err
		}
	}
	// Which credentials it got before, when the write could give it another one unconfirmed:
	// a write by someone who is not an admin, of a device left with an address to send to. An
	// admin's write is the admin choosing, and is not compared. Measured: an operator's edit of
	// 5,000 devices in one write takes 2.2 s with the comparison, 1.0 s without.
	var creds map[string]int64
	if before != nil && !confirms(ctx) && reachOf(in).any() {
		if creds, err = s.credentialsOf(ctx, tx, id); err != nil {
			return err
		}
	}
	if r := rearrangingOf(ctx); r != nil {
		if was, ok := r.was[id]; ok {
			if before = was.reach; creds != nil {
				creds = was.credentials
			}
		}
	}
	if before != nil {
		if err := checkTaken(ctx, tx, id, in, name, *before); err != nil {
			return err
		}
	}
	// A panel whose ports become paired, or stop being so, holds its cables to its ports, and
	// changes the far ends of the ways through it (patch.go).
	ways, err := panelCables(ctx, tx, id, in)
	if err != nil {
		return err
	}
	err = updateRow(ctx, tx, "devices", id, version, in, func() (any, error) { return s.GetDevice(ctx, seen{tx}, id) })
	if err != nil {
		return err
	}
	if err := setFields(ctx, tx, model.OfDevice, id, in.Fields); err != nil {
		return err
	}
	if err := panelChanged(ctx, tx, id, ways); err != nil {
		return err
	}
	if !put {
		// Put into units reserved for it, it takes them out of the reservation.
		var from *Placement
		if was != nil && was.RackID != nil && was.PositionU != nil && sameID(was.RackID, in.RackID) {
			from = &Placement{PositionU: *was.PositionU, HeightU: was.HeightU, Face: was.Face, FullDepth: was.FullDepth, Bays: was.Bays, Bay: was.Bay}
		}
		if err := s.arrive(ctx, tx, in, from); err != nil {
			return err
		}
	}
	if kind != in.Kind {
		// As another kind it leaves the plan, which can be the only place that it has.
		theirs := onTheFloor(ctx, tx, &id)
		if err := s.loosen(ctx, tx, id, in.Kind); err != nil {
			return err
		}
		if err := theirs(); err != nil {
			return err
		}
	}
	if before != nil {
		if err := noteReach(ctx, tx, id, before, reachOf(in)); err != nil {
			return err
		}
		if err := s.carryDevice(ctx, tx, *before, reachOf(in)); err != nil {
			return err
		}
	}
	if creds != nil {
		if _, err := s.noteCredentials(ctx, tx, id, creds); err != nil {
			return err
		}
	}
	if name != in.Name {
		peers, err := cablePeers(ctx, tx, id)
		if err != nil {
			return err
		}
		// And so do the devices beyond the patch panels it is cabled to.
		ways, err := waysThrough(ctx, tx, id)
		if err != nil {
			return err
		}
		for _, p := range append(peers, ways...) {
			if p == id {
				continue
			}
			if err := recheck(ctx, tx, p); err != nil {
				return err
			}
		}
	}
	// What a device is found to be is held against these alone, and against its cables, which look at it again themselves.
	if name == in.Name && kind == in.Kind && hostname == in.RecordedHostname && maker == in.RecordedManufacturer && product == in.RecordedModel && serial == in.RecordedSerial && sameText(host, in.HostIP) {
		return recheckFaults(ctx, tx, id)
	}
	return recheck(ctx, tx, id)
}

// sameText is whether a text is as it is stored.
func sameText(was sql.NullString, is *string) bool {
	return was.Valid == (is != nil) && (is == nil || was.String == *is)
}

// DeviceCables lists the cables with an end at the device.
func (s *Store) DeviceCables(ctx context.Context, q querier, id int64) ([]Ref, error) {
	return refs(ctx, q, "cable", `SELECT c.id, CASE c.label WHEN '' THEN min(e.port) ELSE c.label END FROM cables c
		JOIN cable_ends e ON e.cable_id = c.id WHERE e.device_id = ? GROUP BY c.id, c.label ORDER BY min(e.port)`, id)
}

// DeleteDevice deletes a device if it is still at version. Its cables go with it when withCables
// is set; otherwise a device with cables is refused, naming them, so that nobody loses cabling
// by deleting a device without knowing.
func (s *Store) DeleteDevice(ctx context.Context, tx *sql.Tx, id, version int64, withCables bool) error {
	if err := mayChange(ctx, tx, "devices", id); err != nil {
		return err
	}
	cables, err := s.DeviceCables(ctx, tx, id)
	if err != nil {
		return err
	}
	if len(cables) > 0 && !withCables {
		return &InUseError{Detail: "the device has cables; delete them with it, or first", Blockers: cables}
	}
	cur, err := s.GetDevice(ctx, seen{tx}, id)
	if err != nil {
		return err
	}
	if cur.Version != version {
		return &VersionError{Current: cur}
	}
	// The other ends lose their drift about these cables, so they are worked out again after.
	peers, err := cablePeers(ctx, tx, id)
	if err != nil {
		return err
	}
	// So do the devices beyond the patch panels it is cabled to, or beyond it when it is one.
	ways, err := waysThrough(ctx, tx, id)
	if err != nil {
		return err
	}
	for _, w := range ways {
		if w != id && !slices.Contains(peers, w) {
			peers = append(peers, w)
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM cables WHERE id IN (SELECT cable_id FROM cable_ends WHERE device_id = ?)", id); err != nil {
		return err
	}
	// Its reserved addresses stay and lose it, which is a change of each: without a new version, one
	// who has it open, or a NetBox that is followed, would take it for what it was.
	if _, err := tx.ExecContext(ctx, "UPDATE ip_reservations SET device_id = NULL, version = version + 1, updated_at = ? WHERE device_id = ?", model.Now(), id); err != nil {
		return err
	}
	if err := errors.Join(s.endQuietOf(ctx, tx, "device_id", id), s.leaving(ctx, tx, "device_id", id), leavePlace(ctx, tx, "device", id), s.leaveMeters(ctx, tx, id), s.leaveReliability(ctx, tx, id), loses(ctx, tx, "device", id), forgetDevice(ctx, tx, id)); err != nil {
		return err
	}
	if err := deleteRow(ctx, tx, "devices", id, version, func() (any, error) { return s.GetDevice(ctx, seen{tx}, id) }); err != nil {
		return err
	}
	for _, p := range peers {
		if err := recheck(ctx, tx, p); err != nil {
			return err
		}
	}
	return nil
}

// cablePeers are the devices at the other ends of a device's cables.
func cablePeers(ctx context.Context, q querier, id int64) ([]int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT DISTINCT o.device_id FROM cable_ends e JOIN cable_ends o ON o.cable_id = e.cable_id AND o.side <> e.side
		WHERE e.device_id = ? AND o.device_id <> ?`, id, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var p int64
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// small helpers

// marks is "?, ?, ?" for n values. For none it is NULL, which no value is IN: only SQLite reads an
// empty list.
func marks(n int) string {
	if n <= 0 {
		return "NULL"
	}
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

// likeEscape makes % and _ in a search word plain letters for LIKE ... ESCAPE '\'.
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// firstOf is the first value that is not empty.
func firstOf(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}

// factString reads a fact that holds text; any other value reads as empty.
func factString(f map[string]json.RawMessage, key string) string {
	var s string
	if raw, ok := f[key]; ok && json.Unmarshal(raw, &s) == nil {
		return s
	}
	return ""
}

// factInt reads a fact that holds a whole number.
func factInt(f map[string]json.RawMessage, key string) int64 {
	var n float64
	if raw, ok := f[key]; ok && json.Unmarshal(raw, &n) == nil {
		return int64(n)
	}
	return 0
}

// factFloat reads a fact that holds a number; a missing one is nil, not 0, which would be a value.
func factFloat(f map[string]json.RawMessage, key string) *float64 {
	var n float64
	if raw, ok := f[key]; ok && json.Unmarshal(raw, &n) == nil {
		return &n
	}
	return nil
}
