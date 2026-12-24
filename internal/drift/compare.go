package drift

import (
	"cmp"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/facts"
)

// Holding a few devices beside each other: what is recorded of them and what was collected, line by
// line, with what is not alike. It answers why one node is slower than the one next to it, so the
// parts of a machine are put side by side by their place (the slot of a memory module, the number
// of a GPU), and what every machine has of its own, such as a serial, never counts as a difference.

// CompareSide is one of the devices.
type CompareSide struct {
	// Record holds what is recorded, by the names of CompareRecord. A field left out or empty is
	// one nobody filled in.
	Record map[string]any
	// Facts are the collected values as JSON by the key of the catalog, and Missing the reasons of
	// those that could not be read.
	Facts   map[string][]byte
	Missing map[string]string
	// Read are the ways the device was ever read (ssh, snmp, bmc): without one of them nothing is
	// known of what it tells.
	Read map[string]bool
	// Fields are the values of its custom fields, by their keys.
	Fields map[string]any
}

// CompareRow is one line: a field of the record, a fact, or one part out of a table of parts.
type CompareRow struct {
	// Group is the part of a device's pages the line belongs on, as facts have it, or "record".
	Group string `json:"group" enum:"record,system,power,cpu,memory,storage,gpu,infiniband,network,software,bmc"`
	Key   string `json:"key" doc:"The fact as the catalog (/facts) names it, or record. with the name of the device's field, and record.fields. with the key of a custom one."`
	Part  string `json:"part,omitempty" doc:"For a table of parts: which one, such as the slot of a memory module."`
	// Differs says that the devices are not alike in it.
	Differs bool `json:"differs"`
	Own     bool `json:"own" doc:"Every machine has its own (a serial, an address), so it is never said to differ."`
	// Cells has one for each device, in their order.
	Cells []CompareCell `json:"cells" nullable:"false"`
}

// CompareCell is what one device has in a line.
type CompareCell struct {
	Value any `json:"value" doc:"The value; for a part, an object of its columns. null when there is none."`
	// Odd is a value that is not the one most of the devices have. Where as many have one as
	// another, it is the first device the others are held against.
	Odd   bool     `json:"odd" doc:"Not what most of the devices have; with no majority, not what the first of them has."`
	OddIn []string `json:"odd_in,omitempty" doc:"For a part that most have as well: the columns in which it is another."`
	Why   string   `json:"why,omitempty" enum:"none,not_collected,needs_root,not_installed,unsupported,error,forbidden" doc:"Why there is no value: none when the device was read and has no such thing, else what kept it from being read. What was not read does not count as a difference."`
}

// CompareRecord is what is compared of a device's record, in the order it is shown. own are those
// every device has of its own.
var CompareRecord = []struct {
	Key string
	Own bool
}{
	{"kind", false}, {"status", false}, {"role", false}, {"team", false}, {"manufacturer", false}, {"model", false}, {"serial", true}, {"asset_tag", true},
	{"hostname", true}, {"height_u", false}, {"weight_kg", false}, {"power_inlets", false}, {"tags", false}, {"host_ip", true}, {"access_path", false}, {"bmc_address", true},
	{"bmc_protocol", false}, {"bmc_access_path", false}, {"bmc_ssh_port", false}, {"snmp_enabled", false}, {"collect_enabled", false}, {"serial_log", false}, {"collect_interval_min", false},
	{"pdu_volts", false}, {"pdu_amps", false}, {"pdu_phases", false}, {"pdu_outlets", false}, {"panel_ports", false},
	{"bought_on", false}, {"warranty_ends", false}, {"support_contract", false}, {"support_number", true}, {"description", true},
}

// compareGroups is the order of the groups, that of the hardware tab with what runs on the machine
// and its BMC behind it.
var compareGroups = []string{"system", "power", "cooling", "room", "cpu", "memory", "storage", "gpu", "infiniband", "network", "software", "bmc"}

// compareLeft are the facts left out: the readings of sensors, which move all the time while the
// table itself is not marked as moving, what the hardware counted since each machine started, and how
// dcimsum got in, which says nothing of the machine.
var compareLeft = []string{"bmc.sensors", "snmp.sensors", "ssh.sudo", "memory.errors", "cpu.throttling", "pci.errors"}

// compareTwins are the facts of a BMC that say what the operating system says too, by the latter.
// One line has both, with the operating system's word where there is one.
var compareTwins = map[string]string{
	"system.manufacturer": "bmc.system.manufacturer", "system.product": "bmc.system.model", "system.serial": "bmc.system.serial",
	"system.uuid": "bmc.system.uuid", "system.sku": "bmc.system.sku", "chassis.serial": "bmc.chassis.serial", "baseboard.serial": "bmc.board.serial",
	"bios.version": "bmc.bios.version", "cpu.model": "bmc.cpu_model", "cpu.sockets": "bmc.cpu_count", "cpu.cores": "bmc.cpu_cores",
	"memory.installed_bytes": "bmc.memory_total_bytes",
}

// ownFacts are the facts every machine has of its own: what it is called, its numbers, its
// addresses and what it is plugged in to.
var ownFacts = []string{
	"system.serial", "system.uuid", "baseboard.serial", "chassis.serial", "chassis.asset_tag", "bmc.system.asset_tag",
	"os.hostname", "os.fqdn", "bmc.ip", "bmc.mac", "system.bmc_ip", "system.bmc_mac", "snmp.location", "lldp.neighbors", "ib.neighbors", "net.routes",
}

// ownColumns are the columns of parts that every part has of its own. They are left out.
var ownColumns = []string{"serial", "mac", "permanent_mac", "uuid", "wwn", "node_guid", "port_guid", "lid", "addresses", "hctl"}

// compareTable is what is particular to a table of parts.
type compareTable struct {
	// by is the column that says which part it is, where that is not the one the catalog tells rows
	// apart by: the number of a GPU and not its UUID, which no other machine has.
	by string
	// hide are more columns to leave out: they say nothing new here, or every machine has its own.
	hide []string
	// part names the part of a row where no column does; an empty name leaves the row out.
	part func(row map[string]any) string
}

// firstPortOnChance is where Linux starts to hand out ports by chance: a service that listens on
// one has another at its next start.
const firstPortOnChance = 32768

// rePerson are the services that systemd runs for a person who is signed in.
var rePerson = regexp.MustCompile(`^(user|user-runtime-dir)@\d+\.service$`)

var compareTables = map[string]compareTable{
	"gpu.devices": {by: "index", hide: []string{"index", "driver_version"}},
	"gpu.state":   {by: "index"},
	"bmc.nics":    {by: "name"},
	// A slot with no module is as one that is not listed: some firmware lists its empty slots.
	"memory.dimms": {hide: []string{"locator", "bank"}, part: func(r map[string]any) string {
		if n, _ := r["size_bytes"].(float64); n == 0 {
			return ""
		}
		return text(r["slot"])
	}},
	"pci.devices": {hide: []string{"class", "class_id", "vendor_id", "device_id", "subsystem_vendor", "subsystem_device"}},
	// The certificate of a service has the machine's own name in it and its own days.
	"tls.certificates": {hide: []string{"subject", "names", "issued", "expires"}},
	"switch.ports":     {hide: []string{"alias"}},
	"pdu.outlets":      {hide: []string{"name"}},
	"storage.volumes":  {hide: []string{"parents", "label"}},
	// What runs here, by its image: the name of a container under Kubernetes is made up anew for
	// every one.
	"containers.running": {hide: []string{"name", "ports", "image"}, part: func(r map[string]any) string { return text(r["image"]) }},
	"services.running": {hide: []string{"description"}, part: func(r map[string]any) string {
		if n := text(r["name"]); !rePerson.MatchString(n) {
			return n
		}
		return ""
	}},
	// By protocol and port: the address can be the machine's own. One that only the machine itself
	// reaches is left out.
	"ports.listening": {hide: []string{"protocol", "address", "port", "endpoint"}, part: func(r map[string]any) string {
		port, _ := r["port"].(float64)
		if a := text(r["address"]); port == 0 || port >= firstPortOnChance || strings.HasPrefix(a, "127.") || a == "::1" || a == "[::1]" {
			return ""
		}
		return fmt.Sprintf("%s %.0f", text(r["protocol"]), port)
	}},
}

// Compare holds the devices beside each other. Every line has a value on one of them at least. order
// puts the names of parts in the order a person counts them.
func Compare(sides []CompareSide, order func(a, b string) int, fields ...string) []CompareRow {
	var out []CompareRow
	add := func(r CompareRow, like func(column string, a, b any) bool) {
		// Nobody says anything: there is no such line.
		if !slices.ContainsFunc(r.Cells, func(c CompareCell) bool { return c.Value != nil }) {
			return
		}
		if !r.Own {
			r.Differs = markOdd(r.Cells, like)
		}
		out = append(out, r)
	}
	for _, f := range CompareRecord {
		r := CompareRow{Group: "record", Key: "record." + f.Key, Own: f.Own, Cells: make([]CompareCell, len(sides))}
		for i, s := range sides {
			r.Cells[i] = CompareCell{Value: worth("", s.Record[f.Key])}
			if r.Cells[i].Value == nil {
				r.Cells[i].Why = "none"
			}
		}
		add(r, func(_ string, a, b any) bool { return alikeIn(f.Key, "", a, b) })
	}
	// The fields that a company has of its own come after those that every device has.
	for _, key := range fields {
		r := CompareRow{Group: "record", Key: "record.fields." + key, Cells: make([]CompareCell, len(sides))}
		for i, s := range sides {
			r.Cells[i] = CompareCell{Value: s.Fields[key]}
			if r.Cells[i].Value == nil {
				r.Cells[i].Why = "none"
			}
		}
		add(r, func(_ string, a, b any) bool { return a == b })
	}
	all := facts.All()
	var rows []CompareRow
	for _, f := range all {
		if f.Volatile || slices.Contains(compareLeft, f.Key) || slices.ContainsFunc(all, func(o facts.Fact) bool { return compareTwins[o.Key] == f.Key }) {
			continue
		}
		if f.Type == facts.Table {
			rows = append(rows, compareParts(f, sides, order)...)
			continue
		}
		r := CompareRow{Group: f.Group, Key: f.Key, Own: slices.Contains(ownFacts, f.Key), Cells: make([]CompareCell, len(sides))}
		for i, s := range sides {
			r.Cells[i] = s.fact(f)
		}
		rows = append(rows, r)
	}
	// Within a group the single values come before the tables, each by its key, and the parts of a
	// table stay in their order.
	slices.SortStableFunc(rows, func(a, b CompareRow) int {
		return cmp.Or(cmp.Compare(slices.Index(compareGroups, a.Group), slices.Index(compareGroups, b.Group)), cmp.Compare(btoi(a.Part != ""), btoi(b.Part != "")))
	})
	for _, r := range rows {
		f, _ := facts.Lookup(r.Key)
		add(r, func(column string, a, b any) bool {
			if i := slices.IndexFunc(f.Columns, func(c facts.Column) bool { return c.Key == column }); i >= 0 {
				return alikeIn(column, f.Columns[i].Unit, a, b)
			}
			return alikeIn(leaf(f.Key), f.Unit, a, b)
		})
	}
	return out
}

// fact is the cell of a single value.
func (s CompareSide) fact(f facts.Fact) CompareCell {
	for _, key := range []string{f.Key, compareTwins[f.Key]} {
		var v any
		if raw, ok := s.Facts[key]; ok && json.Unmarshal(raw, &v) == nil {
			if v = worth(leaf(f.Key), v); v != nil {
				return CompareCell{Value: v}
			}
		}
	}
	return CompareCell{Why: s.why(f)}
}

// why is the reason a device has no value of a fact.
func (s CompareSide) why(f facts.Fact) string {
	if r := s.Missing[f.Key]; r != "" {
		return r
	}
	if s.Read[f.Source] || f.SNMP && s.Read["snmp"] {
		return "none"
	}
	return "not_collected"
}

// compareParts are the lines of a table: one for every part that a device has.
func compareParts(f facts.Fact, sides []CompareSide, order func(a, b string) int) []CompareRow {
	t := compareTables[f.Key]
	by := cmp.Or(t.by, f.Identity)
	own := slices.Contains(ownFacts, f.Key)
	var parts []string
	at := make([]map[string]map[string]any, len(sides))
	for i, s := range sides {
		var rows []map[string]any
		if json.Unmarshal(s.Facts[f.Key], &rows) != nil {
			continue
		}
		at[i] = map[string]map[string]any{}
		for _, row := range rows {
			name := text(row[by])
			if t.part != nil {
				name = t.part(row)
			}
			// No name is a part left out, or one whose name this reader may not see.
			if name == "" || at[i][name] != nil {
				continue
			}
			kept := map[string]any{}
			for _, c := range f.Columns {
				if c.Volatile || c.Key == f.Identity || c.Key == by || slices.Contains(t.hide, c.Key) || slices.Contains(ownColumns, c.Key) {
					continue
				}
				if v := worth(c.Key, row[c.Key]); v != nil {
					kept[c.Key] = v
				}
			}
			at[i][name] = kept
			if !slices.Contains(parts, name) {
				parts = append(parts, name)
			}
		}
	}
	slices.SortFunc(parts, order)
	if f.Key == "config.files" {
		letterContents(at, parts)
	}
	out := make([]CompareRow, 0, len(parts))
	for _, name := range parts {
		r := CompareRow{Group: f.Group, Key: f.Key, Part: name, Own: own, Cells: make([]CompareCell, len(sides))}
		for i, s := range sides {
			switch {
			case at[i] == nil:
				r.Cells[i].Why = s.why(f)
			case at[i][name] == nil:
				r.Cells[i].Why = "none"
			default:
				r.Cells[i].Value = at[i][name]
			}
		}
		out = append(out, r)
	}
	return out
}

// letterContents puts a letter in the place of what a settings file says: the devices with one
// letter have the same file. The files themselves are on the pages of the devices.
func letterContents(at []map[string]map[string]any, parts []string) {
	for _, name := range parts {
		var seen []string
		for _, rows := range at {
			body, ok := rows[name]["content"].(string)
			if !ok {
				continue
			}
			n := slices.Index(seen, body)
			if n < 0 {
				n, seen = len(seen), append(seen, body)
			}
			rows[name]["content"] = string(rune('A' + n))
		}
	}
}

// markOdd marks the cells that are not like the most, and tells whether there are any. A device that
// was read and has no such thing is unlike one that has it; one that was not read is neither.
func markOdd(cells []CompareCell, like func(column string, a, b any) bool) bool {
	said := func(c CompareCell) bool { return c.Value != nil || c.Why == "none" }
	if _, parts := firstValue(cells).(map[string]any); parts {
		differs := oddOnes(cells, said, func(a, b CompareCell) bool { return (a.Value == nil) == (b.Value == nil) }, func(c *CompareCell) { c.Odd = true })
		// The columns, of those that have the part and say something in it.
		columns := map[string]bool{}
		for _, c := range cells {
			row, _ := c.Value.(map[string]any)
			for k := range row {
				columns[k] = true
			}
		}
		for k := range columns {
			in := func(c CompareCell) any { row, _ := c.Value.(map[string]any); return row[k] }
			if oddOnes(cells, func(c CompareCell) bool { return in(c) != nil }, func(a, b CompareCell) bool { return like(k, in(a), in(b)) },
				func(c *CompareCell) { c.Odd, c.OddIn = true, append(c.OddIn, k) }) {
				differs = true
			}
		}
		for i := range cells {
			slices.Sort(cells[i].OddIn)
		}
		return differs
	}
	return oddOnes(cells, said, func(a, b CompareCell) bool {
		if a.Value == nil || b.Value == nil {
			return a.Value == nil && b.Value == nil
		}
		return like("", a.Value, b.Value)
	}, func(c *CompareCell) { c.Odd = true })
}

// firstValue is the first value there is in a line.
func firstValue(cells []CompareCell) any {
	for _, c := range cells {
		if c.Value != nil {
			return c.Value
		}
	}
	return nil
}

// oddOnes puts the cells that count in groups of the same, and marks those outside the largest. Of
// groups of one size the one that begins first is the usual one, which holds the others against the
// first device.
func oddOnes(cells []CompareCell, counts func(CompareCell) bool, like func(a, b CompareCell) bool, mark func(*CompareCell)) bool {
	var groups [][]int
	for i, c := range cells {
		if !counts(c) {
			continue
		}
		g := slices.IndexFunc(groups, func(g []int) bool { return like(cells[g[0]], c) })
		if g < 0 {
			groups = append(groups, nil)
			g = len(groups) - 1
		}
		groups[g] = append(groups[g], i)
	}
	if len(groups) < 2 {
		return false
	}
	usual := 0
	for g := range groups {
		if len(groups[g]) > len(groups[usual]) {
			usual = g
		}
	}
	for g, members := range groups {
		if g == usual {
			continue
		}
		for _, i := range members {
			mark(&cells[i])
		}
	}
	return true
}

// reUUID is an identifier that a disk or a file system was given when it was made.
var reUUID = regexp.MustCompile(`(?i)[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}`)

// alikeIn tells whether two values of a field are the same one: a size within what the kernel keeps
// for itself, a maker and a model by any way they are written, the line the kernel was started with
// but for the disk it names, a list in any order.
func alikeIn(field, unit string, a, b any) bool {
	if x, ok := a.([]any); ok {
		y, ok := b.([]any)
		return ok && slices.Equal(sortedTexts(x), sortedTexts(y))
	}
	if unit == "bytes" || unit == "mhz" {
		return same(a, b)
	}
	x, okx := a.(string)
	y, oky := b.(string)
	if !okx || !oky {
		return a == b
	}
	switch field {
	case "manufacturer", "vendor":
		return sameVendor(x, y)
	case "model", "product":
		return sameModel(x, y)
	case "cmdline":
		return reUUID.ReplaceAllString(x, "") == reUUID.ReplaceAllString(y, "")
	}
	return strings.EqualFold(strings.TrimSpace(x), strings.TrimSpace(y))
}

// firmwareFields are the fields the maker of a machine fills in, or leaves at what the firmware came
// with.
var firmwareFields = []string{"manufacturer", "vendor", "product", "model", "version", "sku", "family", "serial", "asset_tag", "part_number"}

// worth is a value, or nil for one that says nothing: an empty one, and one that the firmware came
// with.
func worth(field string, v any) any {
	switch x := v.(type) {
	case string:
		if strings.TrimSpace(x) == "" || slices.Contains(firmwareFields, field) && !known(x) {
			return nil
		}
	case []any:
		if len(x) == 0 {
			return nil
		}
	}
	return v
}

// leaf is the last word of a fact's key.
func leaf(key string) string { return key[strings.LastIndexByte(key, '.')+1:] }

// text is a value that names a part.
func text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return fmt.Sprintf("%.0f", x)
	}
	return fmt.Sprint(v)
}

func sortedTexts(v []any) []string {
	out := make([]string, len(v))
	for i, x := range v {
		out[i] = text(x)
	}
	slices.Sort(out)
	return out
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}
